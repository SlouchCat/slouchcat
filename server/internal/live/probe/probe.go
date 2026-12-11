// Package probe tells what an address or a file of live TV is (concept 31 section 9.1, steps 1 to
// 3): the scheme first, then the marks of an Xtream login (only recognised here; the login itself
// is asked by the Xtream client of package 5), then the first bytes, never the Content-Type alone.
// Every fetch has a time limit and reads at most HeadBytes to decide, because a stream address
// delivers without end. A failure is a model.LiveProbeError with a code only, never a text of the
// other side (K31-S-03). The package fetches nothing itself: the caller passes the opener (the
// source's guarded HTTP receiver, behind a reception slot).
package probe

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Limits of a probe (9.1).
const (
	// HeadBytes is the most a probe reads to decide.
	HeadBytes = 64 << 10
	// HeadTimeout bounds the fetch up to the decision.
	HeadTimeout = 10 * time.Second
	// ContentTimeout bounds the read of a whole list or guide after the decision.
	ContentTimeout = 2 * time.Minute
)

// tsPacket is the size of an MPEG-TS packet; tsSync its first byte.
const (
	tsPacket = 188
	tsSync   = 0x47
)

// Opener opens one connection to the address and returns its body.
type Opener func(ctx context.Context) (io.ReadCloser, error)

// fail returns the probe error of code.
func fail(code string) error { return &model.LiveProbeError{Code: code} }

// Scheme decides step 1 of 9.1 and the Xtream marks of step 2 from the address alone: kind
// multicast for udp:// and rtp://, "" for http(s) (the first bytes decide), rtsp_not_supported for
// RTSP, RTMP, MMS and SRT. Any other scheme is the field error scheme_not_supported.
func Scheme(address string) (kind string, xtreamMarks bool, err error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme == "" {
		return "", false, (&model.ValidationError{}).Add("address", model.LiveAddressInvalid)
	}
	switch strings.ToLower(u.Scheme) {
	case "udp", "rtp":
		return model.LiveProbeMulticast, false, nil
	case "rtsp", "rtsps", "rtmp", "rtmps", "rtmpe", "mms", "mmsh", "mmst", "srt":
		return "", false, fail(model.LiveProbeRTSPNotSupported)
	case "http", "https":
		if u.Host == "" {
			return "", false, (&model.ValidationError{}).Add("address", model.LiveAddressInvalid)
		}
		return "", XtreamMarks(u), nil
	}
	return "", false, (&model.ValidationError{}).Add("address", model.LiveAddressSchemeNotSupported)
}

// XtreamMarks reports the marks of an Xtream login in an address (9.1 step 2): player_api.php,
// get.php or xmltv.php, username= together with password=, or a path /live/<user>/<password>/<n>.
func XtreamMarks(u *url.URL) bool {
	p := strings.ToLower(u.Path)
	for _, script := range []string{"/player_api.php", "/get.php", "/xmltv.php"} {
		if strings.HasSuffix(p, script) {
			return true
		}
	}
	q := u.Query()
	if q.Get("username") != "" && q.Get("password") != "" {
		return true
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	return len(segs) == 4 && segs[0] == "live" && segs[1] != "" && segs[2] != "" && segs[3] != ""
}

// Run opens the address, reads its first bytes (at most HeadBytes, within HeadTimeout) and tells
// what it is. For a list or a guide, use gets the whole content (gzip unpacked, the head included)
// while the connection is open, within ContentTimeout; for the other kinds use gets nothing to
// read (an empty reader) and the connection is closed first. A failure of the fetch is a
// model.LiveProbeError (timeout, local_not_allowed, unreachable); a failure of use is returned as
// it is.
func Run(ctx context.Context, open Opener, use func(kind string, content io.Reader) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var expired atomic.Bool
	timer := time.AfterFunc(HeadTimeout, func() { expired.Store(true); cancel() })
	defer timer.Stop()
	body, err := open(ctx)
	if err != nil {
		return fetchError(err, expired.Load())
	}
	defer func() { _ = body.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = body.Close() })
	defer stop()

	kind, content, err := Detect(body)
	if err != nil {
		var pe *model.LiveProbeError
		if errors.As(err, &pe) {
			return err
		}
		return fetchError(err, expired.Load())
	}
	if kind != model.LiveProbeList && kind != model.LiveProbeGuide {
		_ = body.Close()
		return use(kind, bytes.NewReader(nil))
	}
	timer.Stop()
	expired.Store(false)
	timer.Reset(ContentTimeout)
	err = use(kind, &timedReader{r: content, expired: &expired})
	if expired.Load() {
		return fail(model.LiveProbeTimeout)
	}
	return err
}

// timedReader turns the read error of a body that was closed because ContentTimeout passed into
// a timeout.
type timedReader struct {
	r       io.Reader
	expired *atomic.Bool
}

func (t *timedReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && t.expired.Load() {
		return n, fail(model.LiveProbeTimeout)
	}
	return n, err
}

// fetchError maps an error of the fetch to its class; expired means the time limit closed it.
func fetchError(err error, expired bool) error {
	var ne net.Error
	switch {
	case expired, errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return fail(model.LiveProbeTimeout)
	case errors.Is(err, netguard.ErrRefused):
		return fail(model.LiveProbeLocalNotAllowed)
	}
	return fail(model.LiveProbeUnreachable)
}

// Detect reads at most HeadBytes of body (a gzip body unpacked) and tells what it is (9.1 step
// 3). It returns a reader that yields the whole content again, head included, unpacked. A read
// error before anything was decided is returned as it is.
func Detect(body io.Reader) (string, io.Reader, error) {
	head, err := readHead(body)
	if err != nil {
		return "", nil, err
	}
	content := io.MultiReader(bytes.NewReader(head), body)
	if len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b {
		zr, err := gzip.NewReader(content)
		if err != nil {
			return "", nil, fail(model.LiveProbeNotTVData)
		}
		br := bufio.NewReaderSize(zr, HeadBytes)
		head, err = br.Peek(HeadBytes)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
			if len(head) == 0 {
				return "", nil, fail(model.LiveProbeNotTVData)
			}
		}
		content = br
	}
	kind, err := Sniff(head)
	if err != nil {
		return "", nil, err
	}
	return kind, content, nil
}

// readHead reads until HeadBytes or the end of body.
func readHead(body io.Reader) ([]byte, error) {
	head := make([]byte, HeadBytes)
	n, err := io.ReadFull(body, head)
	switch {
	case err == nil, errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return head[:n], nil
	}
	if n > 0 {
		return head[:n], nil
	}
	return nil, err
}

// Sniff tells from the first bytes what they are: an HLS playlist (refused when encrypted or with
// a separate audio track), a channel list, programme data, MPEG-TS, or an error page.
func Sniff(head []byte) (string, error) {
	if isTS(head) {
		return model.LiveProbeStream, nil
	}
	text := strings.TrimLeft(strings.TrimPrefix(string(head), "\ufeff"), " \t\r\n")
	upper := strings.ToUpper(text)
	switch {
	case strings.HasPrefix(upper, "#EXTM3U") || strings.HasPrefix(upper, "#EXTINF"):
		if isHLS(upper) {
			return hlsKind(upper)
		}
		return model.LiveProbeList, nil
	case strings.HasPrefix(text, "<"):
		switch tag := firstTag(text); {
		case tag == "tv":
			return model.LiveProbeGuide, nil
		case tag == "html" || tag == "head" || tag == "body" || tag == "!doctype html":
			return "", fail(model.LiveProbeHTMLPage)
		}
	}
	return "", fail(model.LiveProbeNotTVData)
}

// isTS reports three sync bytes in the 188-byte grid of head.
func isTS(head []byte) bool {
	for k := 0; k < tsPacket && k+2*tsPacket < len(head); k++ {
		if head[k] == tsSync && head[k+tsPacket] == tsSync && head[k+2*tsPacket] == tsSync {
			return true
		}
	}
	return false
}

// isHLS reports a tag only an HLS playlist has (9.1 step 3).
func isHLS(upper string) bool {
	for _, tag := range []string{"#EXT-X-STREAM-INF", "#EXT-X-TARGETDURATION", "#EXT-X-MEDIA-SEQUENCE"} {
		if strings.Contains(upper, tag) {
			return true
		}
	}
	return false
}

// hlsKind refuses an encrypted playlist (EXT-X-KEY or EXT-X-SESSION-KEY with a method other than
// NONE, 9.4) and one with a separate audio track (EXT-X-MEDIA TYPE=AUDIO with a URI, 5.3).
func hlsKind(upper string) (string, error) {
	for line := range strings.Lines(upper) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-KEY:"), strings.HasPrefix(line, "#EXT-X-SESSION-KEY:"):
			if !strings.Contains(line, "METHOD=NONE") {
				return "", fail(model.LiveProbeEncryptedHLS)
			}
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			if strings.Contains(line, "TYPE=AUDIO") && strings.Contains(line, "URI=") {
				return "", fail(model.LiveProbeSeparateAudio)
			}
		}
	}
	return model.LiveProbeHLS, nil
}

// firstTag returns the lower-case name of the first element after the XML prolog and comments
// ("!doctype html" for an HTML doctype).
func firstTag(text string) string {
	for {
		i := strings.IndexByte(text, '<')
		if i < 0 {
			return ""
		}
		text = text[i:]
		lower := strings.ToLower(text)
		switch {
		case strings.HasPrefix(lower, "<!doctype html"):
			return "!doctype html"
		case strings.HasPrefix(lower, "<?"), strings.HasPrefix(lower, "<!"):
			end := strings.IndexByte(text, '>')
			if end < 0 {
				return ""
			}
			text = text[end+1:]
			continue
		}
		name := lower[1:]
		if end := strings.IndexAny(name, " \t\r\n>/"); end >= 0 {
			name = name[:end]
		}
		return name
	}
}
