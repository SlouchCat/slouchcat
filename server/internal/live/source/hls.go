package source

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Limits of the HLS receiver (concept 31 section 5.3, K31-S-13).
const (
	// MaxHLSPlaylist and MaxHLSEntries bound one playlist: its size and its segments (or variants).
	MaxHLSPlaylist = 1 << 20
	MaxHLSEntries  = 1000
	// MaxHLSSegment and hlsSegmentTimeout bound one segment: its size and the time to fetch it.
	MaxHLSSegment     = 32 << 20
	hlsSegmentTimeout = 30 * time.Second
	// hlsPlaylistTimeout bounds the fetch of a playlist.
	hlsPlaylistTimeout = 10 * time.Second
	// hlsMinReload is the shortest time between two fetches of the playlist; the reload follows
	// half the target duration, never faster.
	hlsMinReload = time.Second
	// hlsStartDurations is how many target durations before the end of the playlist the
	// reception starts (RFC 8216 section 6.3.3).
	hlsStartDurations = 3
)

// Errors of the HLS receiver. None carries text of the source or an address.
var (
	// ErrHLSPlaylist: the playlist is no usable HLS playlist (no #EXTM3U, no target duration,
	// byte ranges, a master playlist where a media playlist must be, no variant).
	ErrHLSPlaylist = errors.New("hls playlist unusable")
	// ErrHLSLimit: a playlist or a segment is over the limits of K31-S-13.
	ErrHLSLimit = errors.New("hls playlist or segment over the limit")
	// ErrHLSEncrypted: EXT-X-KEY or EXT-X-SESSION-KEY with a method other than NONE; never
	// decrypted (section 9.4, model.LiveUnplayableEncryptedHLS).
	ErrHLSEncrypted = errors.New("hls source encrypted")
	// ErrHLSSeparateAudio: every variant needs a separate sound rendition (EXT-X-MEDIA TYPE=AUDIO
	// with URI), which the first version does not support (model.LiveUnplayableSeparateAudio).
	ErrHLSSeparateAudio = errors.New("hls source with separate audio")
	// ErrHLSContent: a segment is neither MPEG-TS nor fMP4 (model.LiveUnplayableNotMPEGTS).
	ErrHLSContent = errors.New("hls segment is no mpeg-ts and no fmp4")
	// ErrHLSFMP4: the source is fMP4 and the receiver has no repack.
	ErrHLSFMP4 = errors.New("hls source in fmp4 without repack")
)

// RepackProcess is one running repack «HLS-fMP4 → TS»: transcode.LiveRepack in production. Write
// takes the init part and the fragments, TS is the MPEG-TS (it ends with io.EOF after Close), Close
// ends the process.
type RepackProcess interface {
	Write(p []byte) (int, error)
	TS() io.Reader
	Close() error
}

// StartRepack starts a repack (a closure over transcode.Runner.StartLiveRepack); os/exec stays in
// package transcode (rule 3).
type StartRepack func(ctx context.Context) (RepackProcess, error)

// HLSOption configures an HLS receiver.
type HLSOption func(*HLS)

// WithHLSUserAgent sets the User-Agent of every request.
func WithHLSUserAgent(ua string) HLSOption { return func(h *HLS) { h.userAgent = ua } }

// HLS receives an HLS source: the server is the client here (section 5.3). It reads the
// playlist, takes the best variant, starts three target durations before the end and loads
// segment after segment, the playlist at most every half target duration (at least 1 s). TS
// segments pass unchanged, fMP4 segments go through the repack. Every address of a playlist goes
// through the client the caller hands in (the guarded transport of the source with its grants,
// K31-S-02), at most five redirects, only http and https, never a Referer (K31-S-01 c).
type HLS struct {
	address   string
	client    *http.Client
	repack    StartRepack
	userAgent string

	mu     sync.Mutex
	closed bool
}

// NewHLS returns the receiver of the playlist at address. client is the guarded client of the
// source; repack nil refuses fMP4 sources with ErrHLSFMP4.
func NewHLS(address string, client *http.Client, repack StartRepack, opts ...HLSOption) (*HLS, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%w: unparsable address", ErrScheme)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrScheme
	}
	c := *client // the same transport, with the redirect rules of the receiver
	c.CheckRedirect = checkRedirect
	h := &HLS{address: address, client: &c, repack: repack}
	for _, o := range opts {
		o(h)
	}
	return h, nil
}

// Close ends the receiver: Open fails from now on. Open streams end when their reader closes them.
func (h *HLS) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
}

// Open reads the playlist (and the media playlist of the best variant) and returns the MPEG-TS
// of the source. The errors of the first playlist come from Open; later ones end Read. The
// stream ends with io.EOF after EXT-X-ENDLIST.
func (h *HLS) Open(ctx context.Context) (io.ReadCloser, error) {
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	media, base, pl, err := h.mediaPlaylist(ctx)
	if err != nil {
		return nil, err
	}
	if pl.fmp4() && h.repack == nil {
		return nil, ErrHLSFMP4
	}
	ctx, cancel := context.WithCancel(ctx)
	pr, pw := io.Pipe()
	s := &hlsStream{h: h, ctx: ctx, cancel: cancel, media: media, base: base, pr: pr, pw: pw, lastSeq: -1, target: pl.target}
	go s.run(pl)
	return s, nil
}

// mediaPlaylist fetches the playlist at the address; for a master playlist it picks the best
// variant and fetches its media playlist. media is the address the media playlist is asked at (and
// asked again at every reload); base is where it was answered from, after redirects, against which
// its relative addresses resolve (RFC 8216 section 4.1, RFC 3986 section 5.1.3). The variant
// resolves against where the master playlist was answered from.
func (h *HLS) mediaPlaylist(ctx context.Context) (media, base *url.URL, pl *hlsPlaylist, err error) {
	addr, _ := url.Parse(h.address)
	pl, final, err := h.playlist(ctx, addr)
	if err != nil {
		return nil, nil, nil, err
	}
	if !pl.master {
		return addr, final, pl, nil
	}
	v, err := pl.bestVariant()
	if err != nil {
		return nil, nil, nil, err
	}
	media, err = final.Parse(v)
	if err != nil || (media.Scheme != "http" && media.Scheme != "https") {
		return nil, nil, nil, ErrHLSPlaylist
	}
	mpl, mfinal, err := h.playlist(ctx, media)
	if err != nil {
		return nil, nil, nil, err
	}
	if mpl.master {
		return nil, nil, nil, ErrHLSPlaylist
	}
	return media, mfinal, mpl, nil
}

// playlist fetches and parses the playlist at u; final is where it was answered from.
func (h *HLS) playlist(ctx context.Context, u *url.URL) (*hlsPlaylist, *url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, hlsPlaylistTimeout)
	defer cancel()
	b, final, err := h.get(ctx, u.String(), MaxHLSPlaylist)
	if err != nil {
		return nil, nil, err
	}
	pl, err := parseHLS(b)
	if err != nil {
		return nil, nil, err
	}
	return pl, final, nil
}

// get fetches u and returns its body, at most limit bytes (ErrHLSLimit beyond), and the address
// that answered after redirects. Errors name an address only by scheme and host (netguard.Clean),
// also the address of a redirect target.
func (h *HLS) get(ctx context.Context, u string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, netguard.Clean(err)
	}
	if h.userAgent != "" {
		req.Header.Set("User-Agent", h.userAgent)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && strings.Contains(ue.Err.Error(), "Location header") {
			ue.Err = errRedirectTarget
		}
		return nil, nil, netguard.Clean(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, nil, ErrAuthRejected
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, nil, &StatusError{Code: resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("hls read: %w", netguard.Clean(err))
	}
	if int64(len(b)) > limit {
		return nil, nil, ErrHLSLimit
	}
	final := *resp.Request.URL // the last request of the redirects
	return b, &final, nil
}

// hlsStream is one reception of an HLS source: run fetches into the pipe, Read reads from it.
type hlsStream struct {
	h      *HLS
	ctx    context.Context
	cancel context.CancelFunc
	media  *url.URL // the address of the media playlist, asked again at every reload
	base   *url.URL // where the media playlist was last answered from: its relative addresses resolve against it
	pr     *io.PipeReader
	pw     *io.PipeWriter

	target    time.Duration
	lastSeq   int64 // media sequence number of the last segment handed on, -1 before the first
	lastFetch time.Time

	// fMP4: the running repack, the init part it was started with, and its copier.
	proc     RepackProcess
	procInit string
	copied   chan struct{}

	closeOnce sync.Once
}

func (s *hlsStream) Read(p []byte) (int, error) { return s.pr.Read(p) }

// TargetDuration is the target duration of the media playlist the stream started with.
func (s *hlsStream) TargetDuration() time.Duration { return s.target }

// Close ends the reception.
func (s *hlsStream) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		_ = s.pr.CloseWithError(ErrClosed)
	})
	return nil
}

// run hands on the segments of pl and of every reload until the stream ends.
func (s *hlsStream) run(pl *hlsPlaylist) {
	s.lastFetch = time.Now()
	err := s.loop(pl)
	if cerr := s.endRepack(); err == nil && cerr != nil {
		err = cerr
	}
	s.cancel()
	if err == nil {
		err = io.EOF
	}
	_ = s.pw.CloseWithError(err)
}

func (s *hlsStream) loop(pl *hlsPlaylist) error {
	for {
		if err := s.handOn(pl); err != nil {
			return err
		}
		if pl.endList {
			return nil
		}
		wait := max(pl.target/2, hlsMinReload)
		t := time.NewTimer(time.Until(s.lastFetch.Add(wait)))
		select {
		case <-s.ctx.Done():
			t.Stop()
			return s.ctx.Err()
		case <-t.C:
		}
		s.lastFetch = time.Now()
		next, final, err := s.h.playlist(s.ctx, s.media)
		if err != nil {
			return err
		}
		s.base = final
		if next.master {
			return ErrHLSPlaylist
		}
		if next.fmp4() && s.h.repack == nil {
			return ErrHLSFMP4
		}
		pl = next
	}
}

// handOn fetches and hands on the segments of pl after the last one handed on. On the first
// playlist it starts three target durations before the end, and so it does again when the
// reception fell behind the playlist (its first segment is past the next one) or the sequence went
// back by more than a playlist (the source restarted).
func (s *hlsStream) handOn(pl *hlsPlaylist) error {
	n := int64(len(pl.segments))
	first := pl.mediaSeq
	if s.lastSeq < 0 || first > s.lastSeq+1 || first+2*n <= s.lastSeq {
		s.lastSeq = first + int64(pl.startIndex()) - 1
	}
	for i, seg := range pl.segments {
		seq := first + int64(i)
		if seq <= s.lastSeq {
			continue
		}
		if err := s.segment(seg); err != nil {
			return err
		}
		s.lastSeq = seq
	}
	return nil
}

// segment fetches one segment, checks its content and hands it on. A segment that is gone (404,
// 410) is skipped: the gap counter of the reception sees it.
func (s *hlsStream) segment(seg hlsSegment) error {
	u, err := s.base.Parse(seg.uri)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ErrHLSPlaylist
	}
	ctx, cancel := context.WithTimeout(s.ctx, hlsSegmentTimeout)
	b, _, err := s.h.get(ctx, u.String(), MaxHLSSegment)
	cancel()
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone) {
		return nil
	}
	if err != nil {
		return s.ctxErr(err)
	}
	if seg.mapURI == "" {
		if !isTS(b) {
			return ErrHLSContent
		}
		if err := s.endRepack(); err != nil {
			return err
		}
		_, err := s.pw.Write(b)
		return err
	}
	if !isFMP4(b, "styp", "moof", "sidx", "prft", "emsg") {
		return ErrHLSContent
	}
	if s.proc == nil || s.procInit != seg.mapURI {
		if err := s.startRepack(seg.mapURI); err != nil {
			return err
		}
	}
	if _, err := s.proc.Write(b); err != nil {
		return s.ctxErr(err)
	}
	return nil
}

// startRepack ends a running repack (a new init part is a new generation of the source) and
// starts one fed with the init part at mapURI.
func (s *hlsStream) startRepack(mapURI string) error {
	if err := s.endRepack(); err != nil {
		return err
	}
	u, err := s.base.Parse(mapURI)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ErrHLSPlaylist
	}
	ctx, cancel := context.WithTimeout(s.ctx, hlsSegmentTimeout)
	init, _, err := s.h.get(ctx, u.String(), MaxHLSSegment)
	cancel()
	if err != nil {
		return s.ctxErr(err)
	}
	if !isFMP4(init, "ftyp") {
		return ErrHLSContent
	}
	proc, err := s.h.repack(s.ctx)
	if err != nil {
		return err
	}
	s.proc, s.procInit, s.copied = proc, mapURI, make(chan struct{})
	go func(proc RepackProcess, done chan struct{}) {
		defer close(done)
		if _, err := io.Copy(s.pw, proc.TS()); err != nil {
			_, _ = io.Copy(io.Discard, proc.TS()) // read on to the end, so the process can exit
		}
	}(proc, s.copied)
	if _, err := proc.Write(init); err != nil {
		return s.ctxErr(err)
	}
	return nil
}

// endRepack ends a running repack and waits until its output is handed on.
func (s *hlsStream) endRepack() error {
	if s.proc == nil {
		return nil
	}
	err := s.proc.Close()
	<-s.copied
	s.proc = nil
	return err
}

// ctxErr prefers the end of the reception over the error it caused.
func (s *hlsStream) ctxErr(err error) error {
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	return err
}

// isTS says the data starts with MPEG-TS: the sync byte in the 188-byte raster, three times when
// the data is that long.
func isTS(b []byte) bool {
	if len(b) < 188 {
		return false
	}
	for off := 0; off < 3*188 && off < len(b); off += 188 {
		if b[off] != tsSync {
			return false
		}
	}
	return true
}

// isFMP4 says the data starts with an ISO BMFF box of one of the types.
func isFMP4(b []byte, types ...string) bool {
	if len(b) < 8 {
		return false
	}
	if size := binary.BigEndian.Uint32(b); size != 1 && size < 8 {
		return false
	}
	for _, t := range types {
		if string(b[4:8]) == t {
			return true
		}
	}
	return false
}

// hlsPlaylist is a parsed playlist.
type hlsPlaylist struct {
	master   bool
	variants []hlsVariant
	// audioURI: the AUDIO groups with a rendition that has its own URI (separate sound).
	audioURI map[string]bool

	target   time.Duration
	mediaSeq int64
	segments []hlsSegment
	endList  bool
}

type hlsVariant struct {
	uri       string
	bandwidth int64
	audio     string
}

type hlsSegment struct {
	uri      string
	duration time.Duration
	mapURI   string // the init part of an fMP4 segment, "" for TS
}

func (p *hlsPlaylist) fmp4() bool {
	for _, s := range p.segments {
		if s.mapURI != "" {
			return true
		}
	}
	return false
}

// bestVariant is the URI of the variant with the highest bandwidth among those whose sound is
// not separate.
func (p *hlsPlaylist) bestVariant() (string, error) {
	best, bw, separate := "", int64(-1), false
	for _, v := range p.variants {
		if v.audio != "" && p.audioURI[v.audio] {
			separate = true
			continue
		}
		if v.bandwidth > bw {
			best, bw = v.uri, v.bandwidth
		}
	}
	switch {
	case best != "":
		return best, nil
	case separate:
		return "", ErrHLSSeparateAudio
	}
	return "", ErrHLSPlaylist
}

// startIndex is the segment three target durations before the end (the last one whose remaining
// duration reaches it), 0 when the playlist is shorter.
func (p *hlsPlaylist) startIndex() int {
	var rest time.Duration
	for i := len(p.segments) - 1; i >= 0; i-- {
		rest += p.segments[i].duration
		if rest >= hlsStartDurations*p.target {
			return i
		}
	}
	return 0
}

// parseHLS reads a master or media playlist (RFC 8216). Encryption is ErrHLSEncrypted, more than
// MaxHLSEntries segments or variants ErrHLSLimit.
func parseHLS(b []byte) (*hlsPlaylist, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), MaxHLSPlaylist)
	p := &hlsPlaylist{audioURI: map[string]bool{}}
	first := true
	var dur time.Duration
	var mapURI, streamInf string
	inf, inStream := false, false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			if line == "" {
				continue // white space before the header, as an address without .m3u8 is told by (sniff.go)
			}
			if line != "#EXTM3U" {
				return nil, ErrHLSPlaylist
			}
			first = false
			continue
		}
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "#") {
			switch {
			case inStream:
				v := hlsVariant{uri: line}
				attrs := hlsAttrs(streamInf)
				v.bandwidth, _ = strconv.ParseInt(attrs["BANDWIDTH"], 10, 64)
				v.audio = attrs["AUDIO"]
				p.variants = append(p.variants, v)
				inStream = false
			case inf:
				p.segments = append(p.segments, hlsSegment{uri: line, duration: dur, mapURI: mapURI})
				inf = false
			}
			if len(p.segments) > MaxHLSEntries || len(p.variants) > MaxHLSEntries {
				return nil, ErrHLSLimit
			}
			continue
		}
		tag, value, _ := strings.Cut(line, ":")
		switch tag {
		case "#EXT-X-STREAM-INF":
			p.master, inStream, streamInf = true, true, value
		case "#EXT-X-MEDIA":
			a := hlsAttrs(value)
			if a["TYPE"] == "AUDIO" && a["URI"] != "" {
				p.audioURI[a["GROUP-ID"]] = true
			}
		case "#EXT-X-KEY", "#EXT-X-SESSION-KEY":
			if m := hlsAttrs(value)["METHOD"]; m != "" && m != "NONE" {
				return nil, ErrHLSEncrypted
			}
		case "#EXT-X-TARGETDURATION":
			n, err := strconv.ParseInt(value, 10, 32)
			if err != nil || n <= 0 {
				return nil, ErrHLSPlaylist
			}
			p.target = time.Duration(n) * time.Second
		case "#EXT-X-MEDIA-SEQUENCE":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 0 {
				return nil, ErrHLSPlaylist
			}
			p.mediaSeq = n
		case "#EXTINF":
			d, _, _ := strings.Cut(value, ",")
			f, err := strconv.ParseFloat(strings.TrimSpace(d), 64)
			if err != nil || f < 0 || math.IsNaN(f) || f > 3600 {
				return nil, ErrHLSPlaylist
			}
			dur, inf = time.Duration(f*float64(time.Second)), true
		case "#EXT-X-MAP":
			a := hlsAttrs(value)
			if a["URI"] == "" || a["BYTERANGE"] != "" {
				return nil, ErrHLSPlaylist
			}
			mapURI = a["URI"]
		case "#EXT-X-BYTERANGE":
			return nil, ErrHLSPlaylist
		case "#EXT-X-ENDLIST":
			p.endList = true
		}
	}
	if err := sc.Err(); err != nil || first {
		return nil, ErrHLSPlaylist
	}
	if p.master {
		if len(p.segments) > 0 {
			return nil, ErrHLSPlaylist
		}
		return p, nil
	}
	if p.target <= 0 {
		return nil, ErrHLSPlaylist
	}
	return p, nil
}

// hlsAttrs reads an attribute list (KEY=VALUE,KEY="quoted, value").
func hlsAttrs(s string) map[string]string {
	m := map[string]string{}
	for s != "" {
		key, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		key = strings.TrimSpace(key)
		var val string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				break
			}
			val, rest = rest[1:1+end], rest[2+end:]
			_, rest, _ = strings.Cut(rest, ",")
		} else {
			val, rest, _ = strings.Cut(rest, ",")
		}
		m[key] = strings.TrimSpace(val)
		s = rest
	}
	return m
}
