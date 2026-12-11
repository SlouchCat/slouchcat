package source_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
)

// fakeHLS is a synthetic HLS provider as a RoundTripper (no network, so synctest can move the
// clock): answer gives status, body and Location per path; every call is counted.
type fakeHLS struct {
	mu       sync.Mutex
	calls    map[string]int
	referers []string
	answer   func(path string) (int, []byte, string)
}

func (f *fakeHLS) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[r.URL.Path]++
	if ref := r.Header.Get("Referer"); ref != "" {
		f.referers = append(f.referers, ref)
	}
	f.mu.Unlock()
	code, body, loc := f.answer(r.URL.Path)
	h := http.Header{}
	if loc != "" {
		h.Set("Location", loc)
	}
	return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func (f *fakeHLS) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[path]
}

func (f *fakeHLS) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

// segTS is a TS segment of three packets that carries its number.
func segTS(n int64) []byte {
	b := make([]byte, 3*188)
	for i := range 3 {
		b[i*188] = 0x47
	}
	copy(b[4:], fmt.Sprintf("S%06d", n))
	return b
}

func segNum(b []byte) string { return string(b[4:11]) }

// livePlaylist is a sliding window of six segments of target seconds each, the newest one being
// the one whose time has come at now (segment n starts at n*target after start).
func livePlaylist(start, now time.Time, target int, base int64) []byte {
	newest := base + int64(now.Sub(start)/(time.Duration(target)*time.Second))
	first := max(base, newest-5)
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n", target, first)
	for n := first; n <= newest; n++ {
		fmt.Fprintf(&b, "#EXTINF:%d.000,\nseg/%d.ts\n", target, n)
	}
	return []byte(b.String())
}

func newHLS(t *testing.T, f *fakeHLS, addr string, repack source.StartRepack) *source.HLS {
	t.Helper()
	h, err := source.NewHLS(addr, &http.Client{Transport: f}, repack, source.WithHLSUserAgent("Slouchcat/test"))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// TestHLSLive: the reception starts three target durations before the end, hands on every
// segment once and in order, and fetches the playlist at most every half target duration.
func TestHLSLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		const target = 4
		f := &fakeHLS{answer: func(path string) (int, []byte, string) {
			if path == "/tv/live.m3u8" {
				return 200, livePlaylist(start, time.Now(), target, 100), ""
			}
			var n int64
			if _, err := fmt.Sscanf(path, "/tv/seg/%d.ts", &n); err != nil {
				return 404, nil, ""
			}
			return 200, segTS(n), ""
		}}
		// The provider runs for ten segments before the reception opens.
		time.Sleep(10 * target * time.Second)
		opened := time.Now()
		h := newHLS(t, f, "http://198.51.100.10/tv/live.m3u8", nil)
		s, err := h.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		// The window at open is 105..110; three target durations before the end is 108.
		var got []string
		buf := make([]byte, 3*188)
		for len(got) < 18 {
			if _, err := io.ReadFull(s, buf); err != nil {
				t.Fatalf("after %v: %v", got, err)
			}
			got = append(got, segNum(buf))
		}
		for i, g := range got {
			if want := fmt.Sprintf("S%06d", 108+i); g != want {
				t.Fatalf("segment %d = %s, want %s (all %v)", i, g, want, got)
			}
		}
		// Segment 125 appears 15 target durations (60 s) after the open; one fetch per 2 s at most.
		elapsed := time.Since(opened)
		if fetches, limit := f.count("/tv/live.m3u8"), int(elapsed/(target*time.Second/2))+1; fetches > limit {
			t.Errorf("%d playlist fetches in %v, at most %d", fetches, elapsed, limit)
		}
		if len(f.referers) != 0 {
			t.Errorf("referers sent: %v", f.referers)
		}
	})
}

// TestHLSReloadAtLeastOneSecond: with a target duration of 1 s the playlist is still fetched at
// most once a second.
func TestHLSReloadAtLeastOneSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pl := []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:7\n#EXTINF:1,\na.ts\n")
		f := &fakeHLS{answer: func(path string) (int, []byte, string) {
			if path == "/p.m3u8" {
				return 200, pl, ""
			}
			return 200, segTS(7), ""
		}}
		s, err := newHLS(t, f, "http://198.51.100.10/p.m3u8", nil).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 3*188)
		if _, err := io.ReadFull(s, buf); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10*time.Second + time.Millisecond)
		synctest.Wait()
		if n := f.count("/p.m3u8"); n > 11 {
			t.Errorf("%d playlist fetches in 10 s", n)
		}
		if n := f.count("/a.ts"); n != 1 {
			t.Errorf("the one segment was fetched %d times", n)
		}
		_ = s.Close()
	})
}

func vod(lines ...string) []byte {
	return []byte("#EXTM3U\n#EXT-X-TARGETDURATION:2\n" + strings.Join(lines, "\n") + "\n#EXT-X-ENDLIST\n")
}

// TestHLSPlaylists: the cases of section 9.4 and K31-S-13 against the fake; the limits hold and
// nothing is fetched that the rules refuse.
func TestHLSPlaylists(t *testing.T) {
	ts := segTS(1)
	huge := append(append([]byte(nil), ts...), make([]byte, source.MaxHLSSegment)...)
	many := []string{}
	for i := range source.MaxHLSEntries + 1 {
		many = append(many, "#EXTINF:2,", fmt.Sprintf("s%d.ts", i))
	}
	cases := []struct {
		name    string
		files   map[string][]byte
		status  map[string]int
		openErr error
		readErr error
		want    []byte   // the stream up to its end
		never   []string // paths that must not be fetched
	}{
		{name: "vod ts", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "a.ts", "#EXTINF:2,", "b.ts"), "/a.ts": ts, "/b.ts": segTS(2)},
			want: append(append([]byte(nil), ts...), segTS(2)...)},
		{name: "key none", files: map[string][]byte{"/p.m3u8": vod("#EXT-X-KEY:METHOD=NONE", "#EXTINF:2,", "a.ts"), "/a.ts": ts}, want: ts},
		{name: "aes key", files: map[string][]byte{"/p.m3u8": vod(`#EXT-X-KEY:METHOD=AES-128,URI="k.bin"`, "#EXTINF:2,", "a.ts")},
			openErr: source.ErrHLSEncrypted, never: []string{"/k.bin", "/a.ts"}},
		{name: "sample aes later", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "a.ts", `#EXT-X-KEY:METHOD=SAMPLE-AES,URI="k"`, "#EXTINF:2,", "b.ts")},
			openErr: source.ErrHLSEncrypted},
		{name: "session key", files: map[string][]byte{"/p.m3u8": []byte("#EXTM3U\n#EXT-X-SESSION-KEY:METHOD=AES-128,URI=\"k\"\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n")},
			openErr: source.ErrHLSEncrypted, never: []string{"/v.m3u8"}},
		{name: "separate audio", files: map[string][]byte{"/p.m3u8": []byte("#EXTM3U\n" +
			`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="de",URI="de.m3u8"` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=5000000,AUDIO="aud"` + "\nhi.m3u8\n")},
			openErr: source.ErrHLSSeparateAudio, never: []string{"/hi.m3u8", "/de.m3u8"}},
		{name: "best muxed variant", files: map[string][]byte{"/p.m3u8": []byte("#EXTM3U\n" +
			`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="de",URI="de.m3u8"` + "\n" +
			`#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="mux",NAME="de",DEFAULT=YES` + "\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=9000000,AUDIO="aud"` + "\nsep.m3u8\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=800000,CODECS="avc1.4d401f,mp4a.40.2"` + "\nlo/v.m3u8\n" +
			`#EXT-X-STREAM-INF:BANDWIDTH=3000000,AUDIO="mux"` + "\nhd/v.m3u8\n"),
			"/hd/v.m3u8": vod("#EXTINF:2,", "a.ts"), "/hd/a.ts": ts},
			want: ts, never: []string{"/sep.m3u8", "/lo/v.m3u8", "/de.m3u8"}},
		{name: "html", files: map[string][]byte{"/p.m3u8": []byte("<html>login</html>")}, openErr: source.ErrHLSPlaylist},
		{name: "no target duration", files: map[string][]byte{"/p.m3u8": []byte("#EXTM3U\n#EXTINF:2,\na.ts\n")}, openErr: source.ErrHLSPlaylist},
		{name: "byte range", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "#EXT-X-BYTERANGE:100@0", "a.ts")}, openErr: source.ErrHLSPlaylist},
		{name: "playlist over 1 MiB", files: map[string][]byte{"/p.m3u8": append([]byte("#EXTM3U\n"), bytes.Repeat([]byte("#c\n"), source.MaxHLSPlaylist/3+1)...)},
			openErr: source.ErrHLSLimit},
		{name: "over 1000 segments", files: map[string][]byte{"/p.m3u8": vod(many...)}, openErr: source.ErrHLSLimit, never: []string{"/s0.ts"}},
		{name: "403", status: map[string]int{"/p.m3u8": 403}, openErr: source.ErrAuthRejected},
		{name: "segment not ts", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "a.ts"), "/a.ts": []byte("<html>" + strings.Repeat(" ", 600))},
			readErr: source.ErrHLSContent},
		{name: "segment over 32 MB", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "a.ts", "#EXTINF:2,", "b.ts"), "/a.ts": huge, "/b.ts": ts},
			readErr: source.ErrHLSLimit, never: []string{"/b.ts"}},
		{name: "segment gone is skipped", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "a.ts", "#EXTINF:2,", "b.ts"), "/b.ts": ts}, want: ts},
		{name: "file segment", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "file:///etc/passwd")}, readErr: source.ErrHLSPlaylist},
		{name: "gopher segment", files: map[string][]byte{"/p.m3u8": vod("#EXTINF:2,", "gopher://198.51.100.10/x")}, readErr: source.ErrHLSPlaylist},
		{name: "fmp4 without repack", files: map[string][]byte{"/p.m3u8": vod(`#EXT-X-MAP:URI="init.mp4"`, "#EXTINF:2,", "a.m4s")},
			openErr: source.ErrHLSFMP4, never: []string{"/init.mp4", "/a.m4s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeHLS{answer: func(path string) (int, []byte, string) {
				if c, ok := tc.status[path]; ok {
					return c, nil, ""
				}
				if b, ok := tc.files[path]; ok {
					return 200, b, ""
				}
				return 404, nil, ""
			}}
			s, err := newHLS(t, f, "http://198.51.100.10/p.m3u8", nil).Open(context.Background())
			if !errors.Is(err, tc.openErr) {
				t.Fatalf("Open = %v, want %v", err, tc.openErr)
			}
			if err == nil {
				got, err := io.ReadAll(s)
				_ = s.Close()
				if !errors.Is(err, tc.readErr) {
					t.Fatalf("Read = %v, want %v", err, tc.readErr)
				}
				if tc.readErr == nil && !bytes.Equal(got, tc.want) {
					t.Fatalf("stream of %d bytes, want %d", len(got), len(tc.want))
				}
			}
			for _, p := range tc.never {
				if n := f.count(p); n != 0 {
					t.Errorf("%s fetched %d times", p, n)
				}
			}
			if n := f.total(); n > 3 {
				t.Errorf("%d requests", n)
			}
		})
	}
}

// TestHLSRedirect: a redirect of a segment is followed without a Referer; a sixth one is refused.
func TestHLSRedirect(t *testing.T) {
	ts := segTS(1)
	f := &fakeHLS{answer: func(path string) (int, []byte, string) {
		switch path {
		case "/p.m3u8":
			return 200, vod("#EXTINF:2,", "a.ts", "#EXTINF:2,", "loop0.ts"), ""
		case "/a.ts":
			return 302, nil, "http://203.0.113.5/cdn/a.ts"
		case "/cdn/a.ts":
			return 200, ts, ""
		}
		var n int
		if _, err := fmt.Sscanf(path, "/loop%d.ts", &n); err == nil {
			return 302, nil, fmt.Sprintf("/loop%d.ts", n+1)
		}
		return 404, nil, ""
	}}
	s, err := newHLS(t, f, "https://198.51.100.10/p.m3u8?token=s3cret-test", nil).Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(s)
	if err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("Read = %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-test") || strings.Contains(err.Error(), "loop") {
		t.Errorf("error names the address: %v", err)
	}
	if !bytes.Equal(got, ts) {
		t.Errorf("stream of %d bytes", len(got))
	}
	if len(f.referers) != 0 {
		t.Errorf("referers sent: %v", f.referers)
	}
	if n := f.count("/loop6.ts"); n != 0 {
		t.Errorf("followed a sixth redirect")
	}
}

// fakeRepack copies what it is fed to its output, like a repack that turns nothing; starts
// counts the processes.
type fakeRepack struct {
	mu     sync.Mutex
	starts int
}

type fakeProc struct {
	pr *io.PipeReader
	pw *io.PipeWriter
}

func (p *fakeProc) Write(b []byte) (int, error) { return p.pw.Write(b) }
func (p *fakeProc) TS() io.Reader               { return p.pr }
func (p *fakeProc) Close() error                { return p.pw.Close() }

func (r *fakeRepack) start(context.Context) (source.RepackProcess, error) {
	r.mu.Lock()
	r.starts++
	r.mu.Unlock()
	pr, pw := io.Pipe()
	return &fakeProc{pr: pr, pw: pw}, nil
}

func box(typ string, payload string) []byte {
	b := []byte{0, 0, 0, byte(8 + len(payload))}
	return append(append(b, typ...), payload...)
}

// TestHLSFMP4: fMP4 segments go through the repack after their init part; a new init part is a
// new process; a segment that is no fMP4 ends the reception.
func TestHLSFMP4(t *testing.T) {
	files := map[string][]byte{
		"/p.m3u8": vod(`#EXT-X-MAP:URI="i1.mp4"`, "#EXTINF:2,", "a.m4s", "#EXTINF:2,", "b.m4s",
			`#EXT-X-MAP:URI="i2.mp4"`, "#EXTINF:2,", "c.m4s"),
		"/i1.mp4": box("ftyp", "one"), "/i2.mp4": box("ftyp", "two"),
		"/a.m4s": box("moof", "a"), "/b.m4s": box("styp", "b"), "/c.m4s": box("moof", "c"),
	}
	f := &fakeHLS{answer: func(path string) (int, []byte, string) {
		if b, ok := files[path]; ok {
			return 200, b, ""
		}
		return 404, nil, ""
	}}
	r := &fakeRepack{}
	s, err := newHLS(t, f, "http://198.51.100.10/p.m3u8", r.start).Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(s)
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Join([][]byte{files["/i1.mp4"], files["/a.m4s"], files["/b.m4s"], files["/i2.mp4"], files["/c.m4s"]}, nil)
	if !bytes.Equal(got, want) {
		t.Errorf("stream %q, want %q", got, want)
	}
	if r.starts != 2 {
		t.Errorf("%d repack processes, want 2", r.starts)
	}

	files["/b.m4s"] = []byte("<html>not a box</html>")
	s, err = newHLS(t, f, "http://198.51.100.10/p.m3u8", r.start).Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(s); !errors.Is(err, source.ErrHLSContent) {
		t.Errorf("Read = %v, want ErrHLSContent", err)
	}
}

// TestHLSClose: closing the stream ends the reception; a closed receiver opens nothing.
func TestHLSClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		f := &fakeHLS{answer: func(path string) (int, []byte, string) {
			if path == "/live.m3u8" {
				return 200, livePlaylist(start, time.Now(), 2, 0), ""
			}
			return 200, segTS(0), ""
		}}
		h := newHLS(t, f, "http://198.51.100.10/live.m3u8", nil)
		s, err := h.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 3*188)
		if _, err := io.ReadFull(s, buf); err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		synctest.Wait() // the fetching goroutine ends: synctest fails on a leak
		n := f.total()
		time.Sleep(time.Minute)
		if f.total() != n {
			t.Error("requests after Close")
		}
		h.Close()
		if _, err := h.Open(t.Context()); !errors.Is(err, source.ErrClosed) {
			t.Errorf("Open after Close = %v", err)
		}
	})
}
