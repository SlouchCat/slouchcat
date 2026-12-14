package source_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
)

// sniffProvider is a fake provider on loopback: answer gives the body per path; every request is
// counted by its path.
type sniffProvider struct {
	mu     sync.Mutex
	calls  map[string]int
	answer func(path string) []byte
}

func (p *sniffProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	if p.calls == nil {
		p.calls = map[string]int{}
	}
	p.calls[r.URL.Path]++
	p.mu.Unlock()
	_, _ = w.Write(p.answer(r.URL.Path))
}

func (p *sniffProvider) count(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[path]
}

func (p *sniffProvider) total() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, c := range p.calls {
		n += c
	}
	return n
}

// detecting returns the receiver of address on the fake provider u.
func detecting(t *testing.T, u *livetest.Upstream, address string) *source.Detecting {
	t.Helper()
	h, err := source.NewHTTP(address, allow(addr(u)), source.WithUserAgent("Slouchcat/test"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := source.NewDetecting(h, nil, source.WithHLSUserAgent("Slouchcat/test"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// readAll opens the receiver once and reads the whole stream.
func readAll(t *testing.T, d *source.Detecting) []byte {
	t.Helper()
	body, err := d.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = body.Close() }()
	b, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestDetectingPlaylist: an address without .m3u8 that answers with an HLS playlist (also after a
// byte order mark and white space) is received through its segments; the receiver keeps the
// decision, so the next connection asks for the playlist only once, for the HLS receiver.
func TestDetectingPlaylist(t *testing.T) {
	for name, prefix := range map[string]string{"plain": "", "bom": "\xef\xbb\xbf\r\n  "} {
		t.Run(name, func(t *testing.T) {
			p := &sniffProvider{answer: func(path string) []byte {
				switch path {
				case "/play":
					return append([]byte(prefix), vod("#EXTINF:2,", "seg/1.ts", "#EXTINF:2,", "seg/2.ts")...)
				case "/seg/1.ts":
					return segTS(1)
				case "/seg/2.ts":
					return segTS(2)
				}
				return nil
			}}
			u := livetest.NewUpstream(p)
			t.Cleanup(u.Close)
			d := detecting(t, u, u.URL+"/play?id=1")

			want := append(segTS(1), segTS(2)...)
			if got := readAll(t, d); !bytes.Equal(got, want) {
				t.Fatalf("stream of %d bytes, want the %d bytes of both segments", len(got), len(want))
			}
			if n := p.count("/play"); n != 2 {
				t.Fatalf("first connection asked for the playlist %d times, want 2 (the answer, then the HLS receiver)", n)
			}
			if got := readAll(t, d); !bytes.Equal(got, want) {
				t.Fatalf("second connection: stream of %d bytes", len(got))
			}
			if n := p.count("/play"); n != 3 {
				t.Fatalf("after the second connection the playlist was asked %d times, want 3", n)
			}
		})
	}
}

// TestDetectingOther: an address that delivers MPEG-TS stays at exactly one request per
// connection, and an answer that is neither (a web page, nothing) reaches the caller unchanged.
func TestDetectingOther(t *testing.T) {
	st := livetest.NewStream()
	tsBody := append(st.Tables(), st.Frames(3)...)
	for name, body := range map[string][]byte{
		"ts":    tsBody,
		"html":  []byte("<!DOCTYPE html>\n<html><body>Wartung</body></html>\n"),
		"json":  []byte(`{"error":"x"}`),
		"empty": nil,
		"short": []byte("#EXT"),
	} {
		t.Run(name, func(t *testing.T) {
			p := &sniffProvider{answer: func(string) []byte { return body }}
			u := livetest.NewUpstream(p)
			t.Cleanup(u.Close)
			d := detecting(t, u, u.URL+"/live/1")
			for i := range 2 {
				if got := readAll(t, d); !bytes.Equal(got, body) {
					t.Fatalf("connection %d: %d bytes, want the %d bytes of the answer", i, len(got), len(body))
				}
				if n := p.total(); n != i+1 {
					t.Fatalf("connection %d: %d requests, want %d", i, n, i+1)
				}
			}
		})
	}
}
