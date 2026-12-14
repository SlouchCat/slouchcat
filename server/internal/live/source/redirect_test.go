package source_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// A playlist's relative addresses resolve against where it was answered from, after redirects
// (RFC 8216 section 4.1, RFC 3986 section 5.1.3); every request stays behind the dial guard.

// via routes the connections of the named addresses to the fake providers, seen by the dial guard
// as the named address; every other address is seen as itself and dialled nowhere.
func via(routes map[string]*livetest.Upstream) source.Option {
	return source.WithTestDialer(func(a string) (string, string) {
		if u, ok := routes[a]; ok {
			return a, addr(u)
		}
		return a, "127.0.0.1:1"
	})
}

// redirecting is a fake provider: redirects maps a path to its Location, bodies a path to its
// answer; every request is counted by its path.
type redirecting struct {
	sniffProvider
	redirects map[string]string
	bodies    map[string][]byte
}

func newRedirecting(redirects map[string]string, bodies map[string][]byte) (*redirecting, *livetest.Upstream) {
	r := &redirecting{redirects: redirects, bodies: bodies}
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		if r.calls == nil {
			r.calls = map[string]int{}
		}
		r.calls[req.URL.Path]++
		r.mu.Unlock()
		if loc, ok := r.redirects[req.URL.Path]; ok {
			http.Redirect(w, req, loc, http.StatusFound)
			return
		}
		b, ok := r.bodies[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(b)
	}))
	return r, u
}

func detectingWith(t *testing.T, address string, opts ...source.Option) *source.Detecting {
	t.Helper()
	h, err := source.NewHTTP(address, opts...)
	if err != nil {
		t.Fatal(err)
	}
	d, err := source.NewDetecting(h, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// TestHLSRelativeAfterRedirect: /play?id=1 redirects to a playlist at another path, on the same
// host and on another host; its relative segments are fetched next to it and the TS arrives.
func TestHLSRelativeAfterRedirect(t *testing.T) {
	want := append(segTS(1), segTS(2)...)
	list := vod("#EXTINF:2,", "seg/1.ts", "#EXTINF:2,", "seg/2.ts")

	t.Run("same host", func(t *testing.T) {
		p, u := newRedirecting(map[string]string{"/play": "/cdn/a/b/list"},
			map[string][]byte{"/cdn/a/b/list": list, "/cdn/a/b/seg/1.ts": segTS(1), "/cdn/a/b/seg/2.ts": segTS(2)})
		t.Cleanup(u.Close)
		d := detectingWith(t, u.URL+"/play?id=1", allow(addr(u)))
		if got := readAll(t, d); !bytes.Equal(got, want) {
			t.Fatalf("stream of %d bytes, want %d", len(got), len(want))
		}
		if n := p.count("/seg/1.ts") + p.count("/play/seg/1.ts"); n != 0 {
			t.Fatalf("a segment was resolved against the asked address (%d requests)", n)
		}
	})

	t.Run("other host", func(t *testing.T) {
		_, entry := newRedirecting(map[string]string{"/play": "http://203.0.113.21/cdn/tok-FAKE-1/list"}, nil)
		t.Cleanup(entry.Close)
		cdn, cu := newRedirecting(nil, map[string][]byte{"/cdn/tok-FAKE-1/list": list,
			"/cdn/tok-FAKE-1/seg/1.ts": segTS(1), "/cdn/tok-FAKE-1/seg/2.ts": segTS(2)})
		t.Cleanup(cu.Close)
		d := detectingWith(t, "http://203.0.113.20/play?id=1",
			via(map[string]*livetest.Upstream{"203.0.113.20:80": entry, "203.0.113.21:80": cu}))
		if got := readAll(t, d); !bytes.Equal(got, want) {
			t.Fatalf("stream of %d bytes, want %d", len(got), len(want))
		}
		if n := cdn.count("/cdn/tok-FAKE-1/seg/2.ts"); n != 1 {
			t.Fatalf("segment 2 fetched %d times on the other host", n)
		}
	})
}

// TestHLSMasterAfterRedirect: a master playlist behind a redirect names a relative variant; it is
// resolved against where the master was answered from, its segments against the variant's answer.
func TestHLSMasterAfterRedirect(t *testing.T) {
	master := []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\nlow/index\n#EXT-X-STREAM-INF:BANDWIDTH=5000\nhigh/index\n")
	_, u := newRedirecting(map[string]string{"/play": "/cdn/x/master", "/cdn/x/high/index": "/edge/7/media"},
		map[string][]byte{"/cdn/x/master": master, "/edge/7/media": vod("#EXTINF:2,", "s1.ts"), "/edge/7/s1.ts": segTS(1)})
	t.Cleanup(u.Close)
	d := detectingWith(t, u.URL+"/play?id=1", allow(addr(u)))
	if got := readAll(t, d); !bytes.Equal(got, segTS(1)) {
		t.Fatalf("stream of %d bytes, want the segment of the high variant", len(got))
	}
}

// TestHLSReloadAsksAgain: the reload asks the configured address again, not the redirect target (a
// token link hands out a new target each time), and the segments of each answer resolve against
// that answer's address.
func TestHLSReloadAsksAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		const target = 2
		var f *fakeHLS
		f = &fakeHLS{answer: func(path string) (int, []byte, string) {
			if path == "/play" {
				return 302, nil, fmt.Sprintf("/cdn/t%d/list", f.count("/play"))
			}
			var tok, n int64
			if _, err := fmt.Sscanf(path, "/cdn/t%d/list", &tok); err == nil && strings.HasSuffix(path, "/list") {
				return 200, livePlaylist(start, time.Now(), target, 100), ""
			}
			if _, err := fmt.Sscanf(path, "/cdn/t%d/seg/%d.ts", &tok, &n); err == nil {
				return 200, segTS(n), ""
			}
			return 404, nil, ""
		}}
		time.Sleep(10 * target * time.Second)
		s, err := newHLS(t, f, "http://198.51.100.10/play?id=1", nil).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 3*188)
		for range 6 {
			if _, err := io.ReadFull(s, buf); err != nil {
				t.Fatal(err)
			}
		}
		_ = s.Close()
		if n := f.count("/play"); n < 2 {
			t.Fatalf("the configured address was asked %d times, want a reload there", n)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		later := 0
		for p, c := range f.calls {
			switch {
			case p == "/play", strings.HasPrefix(p, "/cdn/t"):
				if strings.Contains(p, "/seg/") && !strings.HasPrefix(p, "/cdn/t1/") {
					later += c
				}
			default:
				t.Errorf("%s asked %d times: resolved against the wrong address", p, c)
			}
		}
		if later == 0 {
			t.Errorf("no segment was resolved against a reload's answer: %v", f.calls)
		}
	})
}

// TestHLSRedirectGuarded: a redirect of the playlist to a local address without a grant is
// refused, and so is a segment whose address, resolved against a redirected base, is local; the
// local target never sees a request, and no error text names the redirected path.
func TestHLSRedirectGuarded(t *testing.T) {
	target, tu := newRedirecting(nil, map[string][]byte{"/list": vod("#EXTINF:2,", "s.ts"), "/x/1.ts": segTS(1)})
	t.Cleanup(tu.Close)

	t.Run("playlist redirected home", func(t *testing.T) {
		_, entry := newRedirecting(map[string]string{"/play": "http://10.0.0.9:8080/list"}, nil)
		t.Cleanup(entry.Close)
		d := detectingWith(t, "http://203.0.113.20/play?id=1", via(map[string]*livetest.Upstream{"203.0.113.20:80": entry, "10.0.0.9:8080": tu}))
		body, err := d.Open(context.Background())
		if err == nil {
			_ = body.Close()
		}
		if !errors.Is(err, netguard.ErrRefused) {
			t.Fatalf("Open = %v, want refused", err)
		}
	})

	t.Run("segment resolved home", func(t *testing.T) {
		_, entry := newRedirecting(map[string]string{"/play": "http://203.0.113.21/cdn/tok-FAKE-2/list"}, nil)
		t.Cleanup(entry.Close)
		_, cu := newRedirecting(nil, map[string][]byte{"/cdn/tok-FAKE-2/list": vod("#EXTINF:2,", "//10.0.0.9:8080/x/1.ts")})
		t.Cleanup(cu.Close)
		d := detectingWith(t, "http://203.0.113.20/play?id=1",
			via(map[string]*livetest.Upstream{"203.0.113.20:80": entry, "203.0.113.21:80": cu, "10.0.0.9:8080": tu}))
		body, err := d.Open(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.ReadAll(body)
		_ = body.Close()
		if !errors.Is(err, netguard.ErrRefused) {
			t.Fatalf("Read = %v, want refused", err)
		}
		if strings.Contains(err.Error(), "tok-FAKE") || strings.Contains(err.Error(), "/x/1.ts") {
			t.Fatalf("the error names a path: %v", err)
		}
	})

	if n := target.total(); n != 0 {
		t.Fatalf("the local target saw %d requests", n)
	}
}
