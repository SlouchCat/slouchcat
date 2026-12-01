package ingest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// Limits of HLS (streaming 2.3, security 4.7 and 7.4; assumptions until measured).
const (
	maxPlaylistBytes = 1 << 20
	maxPlaylistLine  = 64 << 10
	maxVariants      = 32
	maxSegments      = 10_000
	// maxDepth is how many sublist levels a master may have below it.
	maxDepth          = 3
	maxTargetDuration = 60 * time.Second
	minReload         = time.Second
	// startSegments is how many segments from the end the first load takes.
	startSegments = 3
	// maxJump is the largest step of the media sequence followed segment by segment; a longer
	// one starts again at the end (pattern radio/hlssrc.go).
	maxJump = 10
	// maxSegmentFailures in a row end the receive.
	maxSegmentFailures = 3
)

// The most subtitle groups and lists per group a master playlist is read for (U-16): a list that
// names more is hostile, not a channel.
const (
	maxSubtitleGroups = 16
	maxSubtitleTracks = 32
)

// subtitleLanguage keeps a language tag of EXT-X-MEDIA as the contract shows it: letters, digits
// and hyphens, at most 35 characters (BCP 47); anything else is "".
func subtitleLanguage(v string) string {
	if len(v) > 35 {
		return ""
	}
	for _, c := range v {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		default:
			return ""
		}
	}
	return v
}

// segmentLimit is the largest segment, 64 MiB (a variable only so the tests can make it
// smaller).
var segmentLimit int64 = 64 << 20

// playlist is a parsed HLS playlist (master or media).
type playlist struct {
	master    bool
	variants  []variant
	audioURIs map[string]bool // groups of EXT-X-MEDIA TYPE=AUDIO with their own playlist
	// subtitles are the languages of the EXT-X-MEDIA TYPE=SUBTITLES with their own playlist, by
	// group: tracks outside the TS that a recording does not keep (U-16).
	subtitles   map[string][]string
	sessionKeys []map[string]string
	target      time.Duration
	hasTarget   bool
	seq         int64
	segments    []segment
	keys        []map[string]string
	hasMap      bool
	ended       bool
}

type variant struct {
	uri       string
	bandwidth int64
	audio     string
	subtitles string // the group of its subtitle lists
}

type segment struct {
	seq  int64
	uri  string
	disc bool
}

// last returns the media sequence of the last segment (seq-1 without segments).
func (pl *playlist) last() int64 { return pl.seq + int64(len(pl.segments)) - 1 }

// parsePlaylist reads an HLS playlist within the limits.
func parsePlaylist(b []byte) (*playlist, Code) {
	if len(b) > maxPlaylistBytes {
		return nil, CodeTooLarge
	}
	pl := &playlist{audioURIs: map[string]bool{}, subtitles: map[string][]string{}}
	rd := bufio.NewReaderSize(bytes.NewReader(trimBOM(b)), 4096)
	first := true
	var pending *variant
	disc := false
	for {
		line, err := readLine(rd)
		if errors.Is(err, errLongLine) {
			return nil, CodePlaylistInvalid
		}
		if line == "" && err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if first {
			if line != "#EXTM3U" {
				return nil, CodeNotAStream
			}
			first = false
			continue
		}
		tag, val, _ := strings.Cut(line, ":")
		switch {
		case line == "":
		case tag == "#EXT-X-STREAM-INF":
			pl.master = true
			a := attrs(val)
			bw, _ := strconv.ParseInt(a["BANDWIDTH"], 10, 64)
			pending = &variant{bandwidth: bw, audio: a["AUDIO"], subtitles: a["SUBTITLES"]}
		case tag == "#EXT-X-MEDIA":
			a := attrs(val)
			if strings.EqualFold(a["TYPE"], "AUDIO") && a["URI"] != "" {
				pl.audioURIs[a["GROUP-ID"]] = true
			}
			if strings.EqualFold(a["TYPE"], "SUBTITLES") && a["URI"] != "" && len(pl.subtitles) < maxSubtitleGroups {
				g := a["GROUP-ID"]
				if len(pl.subtitles[g]) < maxSubtitleTracks {
					pl.subtitles[g] = append(pl.subtitles[g], subtitleLanguage(a["LANGUAGE"]))
				}
			}
		case tag == "#EXT-X-SESSION-KEY":
			pl.sessionKeys = append(pl.sessionKeys, attrs(val))
		case tag == "#EXT-X-KEY":
			pl.keys = append(pl.keys, attrs(val))
		case tag == "#EXT-X-MAP":
			pl.hasMap = true
		case tag == "#EXT-X-TARGETDURATION":
			s, perr := strconv.ParseFloat(val, 64)
			if perr != nil || s < 0 || s > 1e6 {
				return nil, CodePlaylistInvalid
			}
			pl.target, pl.hasTarget = time.Duration(s*float64(time.Second)), true
		case tag == "#EXT-X-MEDIA-SEQUENCE":
			n, perr := strconv.ParseInt(val, 10, 64)
			if perr != nil || n < 0 {
				return nil, CodePlaylistInvalid
			}
			pl.seq = n
		case tag == "#EXT-X-DISCONTINUITY":
			disc = true
		case tag == "#EXT-X-ENDLIST":
			pl.ended = true
		case strings.HasPrefix(line, "#"):
		case pending != nil:
			pending.uri = line
			pl.variants = append(pl.variants, *pending)
			pending = nil
			if len(pl.variants) > maxVariants {
				return nil, CodePlaylistInvalid
			}
		default:
			pl.segments = append(pl.segments, segment{uri: line, disc: disc})
			disc = false
			if len(pl.segments) > maxSegments {
				return nil, CodePlaylistInvalid
			}
		}
		if err != nil {
			break
		}
	}
	if first {
		return nil, CodeNotAStream
	}
	for i := range pl.segments {
		pl.segments[i].seq = pl.seq + int64(i)
	}
	return pl, ""
}

var errLongLine = errors.New("line too long")

// readLine reads one line of at most maxPlaylistLine bytes.
func readLine(rd *bufio.Reader) (string, error) {
	var b []byte
	for {
		chunk, isPrefix, err := rd.ReadLine()
		b = append(b, chunk...)
		if len(b) > maxPlaylistLine {
			return "", errLongLine
		}
		if err != nil || !isPrefix {
			return string(b), err
		}
	}
}

// attrs parses an attribute list (KEY=value,KEY="quoted, value").
func attrs(s string) map[string]string {
	a := map[string]string{}
	for s != "" {
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				v, rest = rest[1:], ""
			} else {
				v, rest = rest[1:1+end], rest[2+end:]
			}
			rest = strings.TrimPrefix(rest, ",")
		} else {
			v, rest, _ = strings.Cut(rest, ",")
		}
		a[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
		s = rest
	}
	return a
}

// keyVerdict applies the DRM rule of streaming 2.5 to one EXT-X-KEY or EXT-X-SESSION-KEY: ""
// for clear, CodeDRM for DRM, CodeUnsupported for transport encryption with an open key
// (AES-128 belongs to stage W, test plan 17 section 2.4). Nothing of a key is ever fetched.
func keyVerdict(a map[string]string) Code {
	method := strings.ToUpper(a["METHOD"])
	if method == "" || method == "NONE" {
		return ""
	}
	format := a["KEYFORMAT"]
	scheme := ""
	if u, err := url.Parse(a["URI"]); err == nil {
		scheme = strings.ToLower(u.Scheme)
	}
	switch {
	case strings.HasPrefix(method, "SAMPLE-AES"):
		return CodeDRM
	case format != "" && format != "identity":
		return CodeDRM
	case scheme == "skd" || scheme == "data":
		return CodeDRM
	case method == "AES-128" && (scheme == "" || scheme == "http" || scheme == "https"):
		return CodeUnsupported
	}
	return CodeDRM
}

// keysVerdict is the strongest verdict of a list of keys: DRM before unsupported.
func keysVerdict(keys []map[string]string) Code {
	var out Code
	for _, k := range keys {
		switch keyVerdict(k) {
		case CodeDRM:
			return CodeDRM
		case CodeUnsupported:
			out = CodeUnsupported
		}
	}
	return out
}

// readPlaylist reads the rest of a playlist answer whose first bytes are head.
func readPlaylist(ctx context.Context, body io.Reader, head []byte, rerr error, site string) ([]byte, error) {
	b := head
	if rerr == nil {
		rest, err := io.ReadAll(io.LimitReader(body, maxPlaylistBytes+1-int64(len(head))))
		if err != nil {
			return nil, classify(ctx, err, site, true, false)
		}
		b = append(b, rest...)
	} else if !errors.Is(rerr, io.EOF) {
		return nil, classify(ctx, rerr, site, true, false)
	}
	if len(b) > maxPlaylistBytes {
		return nil, &Error{Code: CodeTooLarge, Site: site}
	}
	return b, nil
}

// fetchPlaylist loads the playlist at u; hops are the levels used above it.
func (ru *run) fetchPlaylist(u *url.URL, hops int) (*playlist, *url.URL, error) {
	a, err := ru.c.get(ru.ctx, ru.p, u, hops)
	if err != nil {
		return nil, nil, err
	}
	defer a.close()
	body := newStallReader(a.Body, ru.o.Stall, func() { a.cancel(errStall) }, false)
	defer body.stop()
	head, rerr := readHead(body)
	if sniff(head) != FormatHLS {
		if len(head) == 0 && rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, nil, classify(a.ctx, rerr, siteOf(u), true, false)
		}
		return nil, nil, &Error{Code: CodeNotAStream, Site: siteOf(u)}
	}
	b, err := readPlaylist(a.ctx, body, head, rerr, siteOf(u))
	if err != nil {
		return nil, nil, err
	}
	pl, code := parsePlaylist(b)
	if code != "" {
		return nil, nil, &Error{Code: code, Site: siteOf(u)}
	}
	return pl, a.Request.URL, nil
}

// hls follows an HLS source whose first playlist (body b, answered from final) was already
// read: masters down to a media playlist, then the media playlist live.
func (ru *run) hls(b []byte, final *url.URL) error {
	pl, code := parsePlaylist(b)
	if code != "" {
		return &Error{Code: code, Site: ru.site}
	}
	if !pl.master && !pl.hasTarget {
		// #EXTM3U without variants and target duration: a channel list, not a stream.
		return &Error{Code: CodeNotAStream, Site: ru.site}
	}
	visited := map[string]bool{ru.p.url.String(): true, final.String(): true}
	media := ru.p.url
	depth := 0
	for pl.master {
		if v := keysVerdict(pl.sessionKeys); v != "" {
			return &Error{Code: v, Site: siteOf(final)}
		}
		if len(pl.variants) == 0 {
			return &Error{Code: CodeNotAStream, Site: siteOf(final)}
		}
		best := pl.variants[0]
		for _, v := range pl.variants[1:] {
			if v.bandwidth > best.bandwidth {
				best = v
			}
		}
		if best.audio != "" && pl.audioURIs[best.audio] {
			// A separate audio playlist is path W (stage W).
			return &Error{Code: CodeUnsupported, Site: siteOf(final)}
		}
		if langs := pl.subtitles[best.subtitles]; best.subtitles != "" && len(langs) > 0 {
			if f := ru.o.Events.Subtitles; f != nil {
				f(slices.Clone(langs))
			}
		}
		depth++
		if depth > maxDepth {
			return &Error{Code: CodePlaylistInvalid, Site: siteOf(final)}
		}
		u, err := final.Parse(best.uri)
		if err != nil {
			return &Error{Code: CodePlaylistInvalid, Site: siteOf(final)}
		}
		if visited[u.String()] {
			return &Error{Code: CodeRedirectLoop, Site: siteOf(u)}
		}
		visited[u.String()] = true
		media = u
		pl, final, err = ru.fetchPlaylist(u, depth)
		if err != nil {
			return err
		}
		visited[final.String()] = true
	}
	return ru.live(pl, media, final, depth)
}

// checkMedia applies the rules every load of a media playlist must meet.
func checkMedia(pl *playlist, site string) error {
	if v := keysVerdict(pl.keys); v != "" {
		return &Error{Code: v, Site: site}
	}
	if pl.hasMap {
		return &Error{Code: CodeUnsupported, Site: site}
	}
	if !pl.hasTarget || pl.target < time.Second || pl.target > maxTargetDuration {
		return &Error{Code: CodePlaylistInvalid, Site: site}
	}
	return nil
}

// live reads the media playlist at media (last answered from final) segment by segment and
// reloads it, at the earliest after max(1 s, half the target duration).
func (ru *run) live(pl *playlist, media, final *url.URL, depth int) error {
	site := siteOf(media)
	if err := checkMedia(pl, site); err != nil {
		return err
	}
	next := max(pl.seq, pl.last()-startSegments+1)
	progress := time.Now()
	failures := 0
	var lastErr error
	for {
		for _, s := range pl.segments {
			if s.seq < next {
				continue
			}
			if s.disc {
				ru.f.discontinuity()
			}
			err := ru.segment(final, s, depth)
			next = s.seq + 1
			progress = time.Now()
			if err != nil {
				// The end of the run (deadline, caller, source changed) and broken data end the
				// receive; any other failure skips to the next segment.
				if c := CodeOf(err); ru.ctx.Err() != nil || c == CodeSourceChanged || c == CodeInvalidData || c == CodeStopped {
					return err
				}
				failures++
				lastErr = err
				ru.lastErr = err
				if failures >= maxSegmentFailures {
					return lastErr
				}
				continue
			}
			failures = 0
		}
		if pl.ended {
			return &Error{Code: CodeEnded, Site: site, AfterData: ru.gotByte}
		}
		stall := max(ru.o.Stall, pl.target*3/2)
		if time.Since(progress) > stall {
			return &Error{Code: CodeStalled, Site: site, AfterData: ru.gotByte}
		}
		if err := ru.sleep(max(minReload, pl.target/2)); err != nil {
			return err
		}
		var err error
		pl, final, err = ru.fetchPlaylist(media, depth)
		if err != nil {
			return err
		}
		if err := checkMedia(pl, site); err != nil {
			return err
		}
		switch first, last := pl.seq, pl.last(); {
		case len(pl.segments) == 0:
		case first > next+maxJump || last < next-1-maxJump:
			// A jump or a restart of the sequence: start again at the end.
			next = max(first, last-startSegments+1)
			ru.f.discontinuity()
		case first > next:
			next = first
			ru.f.discontinuity()
		}
		if time.Since(progress) > stall {
			return &Error{Code: CodeStalled, Site: site, AfterData: ru.gotByte}
		}
	}
}

// sleep waits for d or the end of the run.
func (ru *run) sleep(d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ru.ctx.Done():
		return classify(ru.ctx, ru.ctx.Err(), ru.site, false, ru.gotByte)
	}
}

// segment fetches one media segment (its own request, its own hop budget below depth) and
// writes it into the hub as it arrives.
func (ru *run) segment(base *url.URL, s segment, depth int) error {
	u, err := base.Parse(s.uri)
	if err != nil {
		return &Error{Code: CodePlaylistInvalid, Site: siteOf(base)}
	}
	site := siteOf(u)
	a, err := ru.c.get(ru.ctx, ru.p, u, depth)
	if err != nil {
		return err
	}
	defer a.close()
	if a.ContentLength > segmentLimit {
		return &Error{Code: CodeTooLarge, Site: site}
	}
	body := newStallReader(io.LimitReader(a.Body, segmentLimit+1), ru.o.Stall, func() { a.cancel(errStall) }, false)
	defer body.stop()
	head, rerr := readHead(body)
	if tsStart(head) < 0 {
		switch {
		case isFMP4(head):
			return &Error{Code: CodeUnsupported, Site: site}
		case len(head) == 0 && rerr != nil && !errors.Is(rerr, io.EOF):
			return classify(a.ctx, rerr, site, true, false)
		case errors.Is(rerr, io.EOF) && len(head) > 0 && len(head)%mpegts.PacketSize == 0 && head[0] == mpegts.SyncByte:
			// a short segment of whole packets
		default:
			return &Error{Code: CodeNotAStream, Site: site}
		}
	}
	ru.gotFirstByte()
	if err := ru.f.write(head); err != nil {
		return err
	}
	n := int64(len(head))
	buf := make([]byte, readChunk)
	for rerr == nil {
		var k int
		k, rerr = body.Read(buf)
		n += int64(k)
		if n > segmentLimit {
			return &Error{Code: CodeTooLarge, Site: site}
		}
		if k > 0 {
			if err := ru.f.write(buf[:k]); err != nil {
				return err
			}
		}
	}
	if !errors.Is(rerr, io.EOF) {
		return classify(a.ctx, rerr, site, true, true)
	}
	return ru.f.endSegment()
}
