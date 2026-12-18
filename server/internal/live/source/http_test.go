package source_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// allow is a dial guard that lets the given loopback addresses of fake providers through and
// refuses everything else local, like production.
func allow(addrs ...string) source.Option {
	return source.WithDialControl(func(network, address string, c syscall.RawConn) error {
		if slices.Contains(addrs, address) {
			return nil
		}
		return netguard.RefuseLocal(network, address, c)
	})
}

func addr(u *livetest.Upstream) string { return u.Listener.Addr().String() }

func ok() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(livetest.Null()) })
}

func redirectTo(target string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target, http.StatusFound) })
}

func open(t *testing.T, address string, opts ...source.Option) error {
	t.Helper()
	h, err := source.NewHTTP(address, opts...)
	if err != nil {
		return err
	}
	defer h.Close()
	body, err := h.Open(context.Background())
	if err == nil {
		_, _ = io.Copy(io.Discard, body)
		_ = body.Close()
	}
	return err
}

// TestSSRF is K31-S-02 for package 1: every local target, directly or by redirect, and every
// scheme but http and https is refused, and the target never sees a request.
func TestSSRF(t *testing.T) {
	target := livetest.NewUpstream(ok())
	defer target.Close()

	t.Run("direct", func(t *testing.T) {
		for _, a := range []string{
			target.URL + "/stream.ts", // 127.0.0.1
			"http://localhost:" + target.URL[strings.LastIndex(target.URL, ":")+1:] + "/x.ts", // a name resolving to loopback
			"http://10.0.0.5:8080/a.ts",                // private
			"http://192.168.1.10/a.ts",                 // private
			"http://169.254.169.254/latest/meta-data/", // link-local (cloud metadata)
			"http://[::1]:9/a.ts",                      // IPv6 loopback
			"http://100.64.0.1/a.ts",                   // shared address space
		} {
			if err := open(t, a); !errors.Is(err, netguard.ErrRefused) {
				t.Errorf("%s: %v, want refused", a, err)
			}
		}
	})
	t.Run("schemes", func(t *testing.T) {
		for _, a := range []string{"file:///etc/passwd", "gopher://example.org/1", "udp://239.0.0.1:1234", "rtsp://example.org/s", "ftp://example.org/a.ts", "not a url"} {
			if err := open(t, a); !errors.Is(err, source.ErrScheme) {
				t.Errorf("%s: %v, want ErrScheme", a, err)
			}
		}
	})
	t.Run("redirect", func(t *testing.T) {
		for _, to := range []string{target.URL + "/b.ts", "http://169.254.169.254/", "http://10.0.0.5:8080/a.ts", "file:///etc/passwd", "gopher://example.org/1"} {
			front := livetest.NewUpstream(redirectTo(to))
			err := open(t, front.URL+"/a.ts", allow(addr(front)))
			front.Close()
			if err == nil {
				t.Errorf("redirect to %s followed", to)
			}
			if front.Requests() != 1 {
				t.Errorf("redirect to %s: front saw %d requests", to, front.Requests())
			}
		}
	})
	if target.Requests() != 0 || target.Connections() != 0 {
		t.Fatalf("target saw %d requests on %d connections", target.Requests(), target.Connections())
	}
}

// TestRedirectDropsReferer is K31-S-01 (c): the target of a redirect sees neither a Referer nor
// the path or query of the first address.
func TestRedirectDropsReferer(t *testing.T) {
	var seen *http.Request
	b := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(context.Background())
		_, _ = w.Write(livetest.Null())
	}))
	defer b.Close()
	a := livetest.NewUpstream(redirectTo(b.URL + "/stream.ts"))
	defer a.Close()
	if err := open(t, a.URL+"/live/user42/secretpw/7.ts?token=tok123", allow(addr(a), addr(b))); err != nil {
		t.Fatal(err)
	}
	if seen == nil {
		t.Fatal("redirect not followed")
	}
	dump := seen.URL.String() + " " + fmt.Sprint(seen.Header)
	if seen.Header.Get("Referer") != "" {
		t.Fatalf("Referer sent: %q", seen.Header.Get("Referer"))
	}
	for _, secret := range []string{"user42", "secretpw", "tok123"} {
		if strings.Contains(dump, secret) {
			t.Fatalf("target saw %q in %s", secret, dump)
		}
	}
}

// TestRedirectLimit: five redirects are followed, six are not.
func TestRedirectLimit(t *testing.T) {
	for _, tc := range []struct {
		hops int
		ok   bool
	}{{5, true}, {6, false}} {
		final := livetest.NewUpstream(ok())
		chain := []*livetest.Upstream{final}
		for range tc.hops {
			chain = append(chain, livetest.NewUpstream(redirectTo(chain[len(chain)-1].URL+"/next.ts")))
		}
		var addrs []string
		for _, u := range chain {
			addrs = append(addrs, addr(u))
		}
		err := open(t, chain[len(chain)-1].URL+"/start.ts", allow(addrs...))
		for _, u := range chain {
			u.Close()
		}
		if (err == nil) != tc.ok {
			t.Fatalf("%d redirects: %v", tc.hops, err)
		}
	}
}

// TestReceiveStatus: 401 and 403 are a rejected login (final, K31-N-05), other errors a status.
func TestReceiveStatus(t *testing.T) {
	for _, tc := range []struct {
		code int
		want func(error) bool
	}{
		{http.StatusUnauthorized, func(err error) bool { return errors.Is(err, source.ErrAuthRejected) }},
		{http.StatusForbidden, func(err error) bool { return errors.Is(err, source.ErrAuthRejected) }},
		{http.StatusNotFound, func(err error) bool { var s *source.StatusError; return errors.As(err, &s) && s.Code == 404 }},
		{http.StatusBadGateway, func(err error) bool { var s *source.StatusError; return errors.As(err, &s) && s.Code == 502 }},
	} {
		u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.code) }))
		err := open(t, u.URL+"/a.ts", allow(addr(u)))
		u.Close()
		if !tc.want(err) {
			t.Errorf("HTTP %d: %v", tc.code, err)
		}
		if u.Requests() != 1 {
			t.Errorf("HTTP %d: %d requests", tc.code, u.Requests())
		}
	}
}

// TestReceiveUserAgent: the receiver sends its own User-Agent.
func TestReceiveUserAgent(t *testing.T) {
	var ua string
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ua = r.UserAgent(); _, _ = w.Write(livetest.Null()) }))
	defer u.Close()
	if err := open(t, u.URL+"/a.ts", allow(addr(u)), source.WithUserAgent("Slouchcat/1.58.0")); err != nil {
		t.Fatal(err)
	}
	if ua != "Slouchcat/1.58.0" {
		t.Fatalf("User-Agent %q", ua)
	}
}

// TestReceiveReferrer: the http-referrer of a list entry goes with the first request only, never
// to the target of a redirect (K31-S-01 c).
func TestReceiveReferrer(t *testing.T) {
	var first, second string
	b := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		second = r.Header.Get("Referer")
		_, _ = w.Write(livetest.Null())
	}))
	defer b.Close()
	a := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first = r.Header.Get("Referer")
		http.Redirect(w, r, b.URL+"/stream.ts", http.StatusFound)
	}))
	defer a.Close()
	if err := open(t, a.URL+"/a.ts", allow(addr(a), addr(b)), source.WithReferrer("https://portal.example/watch")); err != nil {
		t.Fatal(err)
	}
	if first != "https://portal.example/watch" || second != "" {
		t.Fatalf("Referer first %q, after the redirect %q", first, second)
	}
}

// TestReceiveTransportPerSource is K31-S-12: two sources on the same address do not share a
// connection; closing a source closes its idle connections, and it opens nothing afterwards.
func TestReceiveTransportPerSource(t *testing.T) {
	u := livetest.NewUpstream(ok())
	defer u.Close()
	read := func(h *source.HTTP) error {
		body, err := h.Open(context.Background())
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, body)
		return body.Close()
	}
	a, _ := source.NewHTTP(u.URL+"/a.ts", allow(addr(u)))
	b, _ := source.NewHTTP(u.URL+"/a.ts", allow(addr(u)))
	defer b.Close()
	for range 2 {
		if err := read(a); err != nil {
			t.Fatal(err)
		}
	}
	if u.Connections() != 1 {
		t.Fatalf("source A used %d connections for two reads, want 1 (reuse within a source)", u.Connections())
	}
	if err := read(b); err != nil {
		t.Fatal(err)
	}
	if u.Connections() != 2 {
		t.Fatalf("%d connections, want 2: source B must not reuse the connection of A", u.Connections())
	}
	a.CloseIdle()
	if err := read(a); err != nil {
		t.Fatal(err)
	}
	if u.Connections() != 3 {
		t.Fatalf("%d connections, want 3: an idle connection was reused after CloseIdle", u.Connections())
	}
	a.Close()
	if err := read(a); !errors.Is(err, source.ErrClosed) {
		t.Fatalf("open after Close: %v", err)
	}
	if u.Connections() != 3 || u.Requests() != 4 {
		t.Fatalf("after Close: %d connections, %d requests", u.Connections(), u.Requests())
	}
}

// TestOpenBadLocationNotQuoted (review finding 11): a Location header the client cannot parse is
// reported as an unusable redirect target, without its raw value (which can carry credentials).
func TestOpenBadLocationNotQuoted(t *testing.T) {
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://loc-user-FAKE:loc-pw-FAKE@%zz/live/7.ts")
		w.WriteHeader(http.StatusFound)
	}))
	defer u.Close()
	err := open(t, "http://"+addr(u)+"/start", allow(addr(u)))
	if err == nil || !strings.Contains(err.Error(), "redirect target unusable") {
		t.Fatalf("open: %v", err)
	}
	for _, secret := range []string{"loc-user-FAKE", "loc-pw-FAKE", "%zz"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error text holds %q: %v", secret, err)
		}
	}
}
