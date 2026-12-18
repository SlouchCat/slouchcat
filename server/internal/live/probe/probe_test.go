package probe

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

func code(err error) string {
	var pe *model.LiveProbeError
	if errors.As(err, &pe) {
		return pe.Code
	}
	var ve *model.ValidationError
	if errors.As(err, &ve) {
		return "field:" + ve.Fields[0].Field + "=" + ve.Fields[0].Code
	}
	if err != nil {
		return "other:" + err.Error()
	}
	return ""
}

// TestScheme is step 1 and 2 of 9.1 from the address alone.
func TestScheme(t *testing.T) {
	for _, tc := range []struct {
		address string
		kind    string
		xtream  bool
		code    string
	}{
		{"udp://@239.1.1.1:1234", model.LiveProbeMulticast, false, ""},
		{"rtp://198.51.100.1@232.1.1.1:5000", model.LiveProbeMulticast, false, ""},
		{"rtsp://198.51.100.7/live", "", false, model.LiveProbeRTSPNotSupported},
		{"rtmp://198.51.100.7/app", "", false, model.LiveProbeRTSPNotSupported},
		{"mms://198.51.100.7/x", "", false, model.LiveProbeRTSPNotSupported},
		{"ftp://198.51.100.7/x", "", false, "field:address=" + model.LiveAddressSchemeNotSupported},
		{"nonsense", "", false, "field:address=" + model.LiveAddressInvalid},
		{"http://198.51.100.7/list.m3u", "", false, ""},
		{"http://198.51.100.7:8080/get.php?username=u&password=pw-FAKE&type=m3u", "", true, ""},
		{"http://198.51.100.7:8080/player_api.php", "", true, ""},
		{"http://198.51.100.7/xmltv.php", "", true, ""},
		{"http://198.51.100.7/x?username=u&password=pw-FAKE", "", true, ""},
		{"http://198.51.100.7/live/u/pw-FAKE/12.ts", "", true, ""},
		{"http://198.51.100.7/live/stream.ts", "", false, ""},
	} {
		kind, xtream, err := Scheme(tc.address)
		if kind != tc.kind || xtream != tc.xtream || code(err) != tc.code {
			t.Errorf("%s: kind %q xtream %v err %q", tc.address, kind, xtream, code(err))
		}
	}
}

func tsHead() []byte {
	s := livetest.NewStream()
	return append(s.Tables(), s.Frames(3)...)
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

// TestRunKinds: one made-up answer per kind; RTSP, a web page and XMLTV have codes of their own,
// and an HLS playlist is never a list.
func TestRunKinds(t *testing.T) {
	list := "#EXTM3U\n#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n"
	hls := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:6,\nseg1.ts\n"
	for _, tc := range []struct {
		name, body, kind, code string
		content                string
	}{
		{"list", list, model.LiveProbeList, "", list},
		{"list with BOM and no header", "\ufeff\r\n#EXTINF:-1,Eins\r\nhttp://198.51.100.7/1.ts\r\n", model.LiveProbeList, "", ""},
		{"gzip list", string(gz([]byte(list))), model.LiveProbeList, "", list},
		{"hls media playlist", hls, model.LiveProbeHLS, "", ""},
		{"hls master playlist", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nlow.m3u8\n", model.LiveProbeHLS, "", ""},
		{"hls with EXTINF is no list", "#EXTM3U\n#EXTINF:6,\n#EXT-X-MEDIA-SEQUENCE:7\nseg.ts\n", model.LiveProbeHLS, "", ""},
		{"encrypted hls", hls + "#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n", "", model.LiveProbeEncryptedHLS, ""},
		{"session key", "#EXTM3U\n#EXT-X-SESSION-KEY:METHOD=SAMPLE-AES,URI=\"k\"\n#EXT-X-STREAM-INF:BANDWIDTH=1\na.m3u8\n", "", model.LiveProbeEncryptedHLS, ""},
		{"hls key none", hls + "#EXT-X-KEY:METHOD=NONE\n", model.LiveProbeHLS, "", ""},
		{"separate audio", "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"a.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=1,AUDIO=\"a\"\nv.m3u8\n", "", model.LiveProbeSeparateAudio, ""},
		{"xmltv", "<?xml version=\"1.0\"?>\n<!DOCTYPE tv SYSTEM \"xmltv.dtd\">\n<tv generator-info-name=\"x\"><channel id=\"a\"/></tv>", model.LiveProbeGuide, "", ""},
		{"gzip xmltv", string(gz([]byte("<tv></tv>"))), model.LiveProbeGuide, "", "<tv></tv>"},
		{"mpeg-ts", string(tsHead()), model.LiveProbeStream, "", ""},
		{"mpeg-ts after garbage", "xyz" + string(tsHead()), model.LiveProbeStream, "", ""},
		{"web page", "<!DOCTYPE html><html><body>Login</body></html>", "", model.LiveProbeHTMLPage, ""},
		{"bare html", "  <html lang=\"de\">", "", model.LiveProbeHTMLPage, ""},
		{"json error", `{"user_info":{"auth":0}}`, "", model.LiveProbeNotTVData, ""},
		{"empty", "", "", model.LiveProbeNotTVData, ""},
		{"other xml", "<?xml version=\"1.0\"?><rss/>", "", model.LiveProbeNotTVData, ""},
		{"broken gzip", "\x1f\x8bnot gzip", "", model.LiveProbeNotTVData, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open := func(context.Context) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(tc.body)), nil }
			var kind, content string
			err := Run(t.Context(), open, func(k string, r io.Reader) error {
				kind = k
				b, err := io.ReadAll(r)
				content = string(b)
				return err
			})
			if kind != tc.kind || code(err) != tc.code {
				t.Fatalf("kind %q err %q, want %q %q", kind, code(err), tc.kind, tc.code)
			}
			if tc.content != "" && content != tc.content {
				t.Fatalf("content %q, want %q", content, tc.content)
			}
		})
	}
}

// TestRunReadsAtMostTheHead: an endless stream is decided after HeadBytes and its connection is
// closed before use runs; nothing more is read.
func TestRunReadsAtMostTheHead(t *testing.T) {
	r := &countingTS{}
	closed := false
	open := func(context.Context) (io.ReadCloser, error) {
		return readCloser{Reader: r, close: func() { closed = true }}, nil
	}
	err := Run(t.Context(), open, func(k string, _ io.Reader) error {
		if k != model.LiveProbeStream || !closed {
			t.Fatalf("kind %q, closed %v", k, closed)
		}
		return nil
	})
	if err != nil || r.n > HeadBytes {
		t.Fatalf("err %v, %d bytes read", err, r.n)
	}
}

// TestRunFetchErrors: the classes of a failed fetch, never its text.
func TestRunFetchErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("dial: %w", netguard.ErrRefused), model.LiveProbeLocalNotAllowed},
		{fmt.Errorf("dial tcp 198.51.100.7:80: %w", syscall.ECONNREFUSED), model.LiveProbeUnreachable},
		{fmt.Errorf("source: %w", context.DeadlineExceeded), model.LiveProbeTimeout},
		{errors.New("source answered HTTP 500 <secret page text>"), model.LiveProbeUnreachable},
	} {
		err := Run(t.Context(), func(context.Context) (io.ReadCloser, error) { return nil, tc.err }, nil)
		if code(err) != tc.code || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v: %q", tc.err, err)
		}
	}
}

// TestRunTimeouts: a source that opens but sends nothing ends after HeadTimeout, and a list that
// stops in the middle ends after ContentTimeout, both as timeout (synctest clock).
func TestRunTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pr, pw := io.Pipe()
		defer pw.Close()
		start := time.Now()
		err := Run(t.Context(), func(context.Context) (io.ReadCloser, error) { return pr, nil }, nil)
		if code(err) != model.LiveProbeTimeout || time.Since(start) != HeadTimeout {
			t.Fatalf("silent source: %q after %v", code(err), time.Since(start))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		pr, pw := io.Pipe()
		go func() {
			_, _ = pw.Write([]byte("#EXTM3U\n#EXTINF:-1,Eins\n"))
			_, _ = pw.Write(bytes.Repeat([]byte("#\n"), HeadBytes))
		}()
		defer pw.Close()
		start := time.Now()
		err := Run(t.Context(), func(context.Context) (io.ReadCloser, error) { return pr, nil }, func(_ string, r io.Reader) error {
			_, err := io.ReadAll(r)
			return err
		})
		if code(err) != model.LiveProbeTimeout || time.Since(start) != ContentTimeout {
			t.Fatalf("stalled list: %q after %v", code(err), time.Since(start))
		}
	})
}

// countingTS delivers MPEG-TS without end and counts what was read.
type countingTS struct {
	n   int
	buf []byte
}

func (c *countingTS) Read(p []byte) (int, error) {
	if len(c.buf) == 0 {
		c.buf = tsHead()
	}
	k := copy(p, c.buf)
	c.buf = c.buf[k:]
	c.n += k
	return k, nil
}

type readCloser struct {
	io.Reader
	close func()
}

func (r readCloser) Close() error { r.close(); return nil }
