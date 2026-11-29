//go:build livetest

package livetest

import (
	"bytes"
	"crypto/tls"
	"errors"
	"image/png"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestRedirects(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	hops := 0
	c := &http.Client{CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		hops = len(via)
		if len(via) >= 10 {
			return errors.New("too many")
		}
		return nil
	}}
	do := func(url string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodHead, url, nil)
		return c.Do(req)
	}
	resp, err := do(s.URL("/redirect/3/hls/a/index.m3u8"))
	if err != nil || resp.StatusCode != http.StatusOK || hops != 3 || resp.Request.URL.Path != "/hls/a/index.m3u8" {
		t.Fatalf("chain: %v, %d hops, at %v", err, hops, resp.Request.URL)
	}
	resp.Body.Close()
	for _, p := range []string{"/redirect/loop", "/redirect/pingpong/a"} {
		resp, err := do(s.URL(p))
		if err == nil {
			resp.Body.Close()
		}
		if err == nil || hops != 10 {
			t.Errorf("%s: %v after %d hops", p, err, hops)
		}
	}
	// One hop to a forbidden target, and to any URL with any code.
	for kind, target := range PrivateTargets {
		r, _ := get(t, s.URL("/redirect/private/"+kind))
		if r.StatusCode != http.StatusFound || r.Header.Get("Location") != target {
			t.Errorf("private/%s: %d %q", kind, r.StatusCode, r.Header.Get("Location"))
		}
	}
	r, _ := get(t, s.URL("/redirect/to?url=file%3A%2F%2F%2Fetc%2Fpasswd&code=301"))
	if r.StatusCode != http.StatusMovedPermanently || r.Header.Get("Location") != "file:///etc/passwd" {
		t.Errorf("to: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	// https to http.
	tc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: s.CertPool(), MinVersion: tls.VersionTLS12}}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.TLSURL("/redirect/downgrade/hls/a/index.m3u8"), nil)
	resp, err = tc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Scheme != "http" || len(s.Requests("/redirect/downgrade/hls/a/index.m3u8")) != 1 || !s.Requests("/redirect/downgrade/hls/a/index.m3u8")[0].TLS {
		t.Errorf("downgrade ended at %v", resp.Request.URL)
	}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL("/redirect/upgrade/hls/a/index.m3u8"), nil)
	if resp, err = tc.Do(req); err != nil || resp.Request.URL.Scheme != "https" {
		t.Errorf("upgrade: %v", err)
	} else {
		resp.Body.Close()
	}
}

// The target sensor stops every forbidden address at the dialer and lets loopback through.
func TestSensor(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	sensor := NewSensor(nil)
	d := sensor.Dialer()
	for _, addr := range []string{"10.0.0.1:1", "192.168.1.1:80", "169.254.169.254:80", "[fd00::1]:80", "[::ffff:10.0.0.1]:80", "100.64.0.1:80"} {
		if _, err := d.DialContext(t.Context(), "tcp", addr); !errors.Is(err, ErrForbiddenTarget) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	if sensor.Count() != 6 || sensor.Attempts()[0].Address != "10.0.0.1:1" {
		t.Errorf("attempts %v", sensor.Attempts())
	}
	conn, err := d.DialContext(t.Context(), "tcp", s.Addr())
	if err != nil {
		t.Fatalf("loopback refused: %v", err)
	}
	conn.Close()
	// Through an HTTP client: the redirect to a private target never connects.
	sensor.Reset()
	c := &http.Client{Transport: &http.Transport{DialContext: d.DialContext}}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL("/redirect/private/rfc1918"), nil)
	resp, err := c.Do(req)
	if err == nil {
		resp.Body.Close()
	}
	if !errors.Is(err, ErrForbiddenTarget) {
		t.Errorf("redirect: %v", err)
	}
	if a := sensor.Attempts(); len(a) != 1 || a[0].Address != "10.0.0.1:1" {
		t.Errorf("attempts %v", a)
	}
	// A stricter rule refuses loopback too.
	strict := NewSensor(func(ap netip.AddrPort) bool { return ap.Addr().IsLoopback() })
	if _, err := strict.Dialer().DialContext(t.Context(), "tcp", s.Addr()); !errors.Is(err, ErrForbiddenTarget) {
		t.Errorf("strict: %v", err)
	}
}

// A name that resolves to a public address first and to a private one next (DNS rebinding).
func TestDNSRebinding(t *testing.T) {
	d, err := StartDNS(netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("fd00::1"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	r := d.Resolver()
	var got []string
	for range 3 {
		addrs, err := r.LookupNetIP(t.Context(), "ip4", "rebind.example.invalid")
		if err != nil || len(addrs) != 1 {
			t.Fatalf("lookup: %v %v", addrs, err)
		}
		got = append(got, addrs[0].String())
	}
	if strings.Join(got, " ") != "203.0.113.10 10.0.0.1 203.0.113.10" {
		t.Errorf("A answers %v", got)
	}
	addrs, err := r.LookupNetIP(t.Context(), "ip6", "rebind.example.invalid")
	if err != nil || len(addrs) != 1 || addrs[0].String() != "2001:db8::1" {
		t.Errorf("AAAA answer %v %v", addrs, err)
	}
	if d.Queries() < 4 {
		t.Errorf("%d queries", d.Queries())
	}
}

func TestLogoAndStatus(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	resp, b := get(t, s.URL("/logo/7.png"))
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || resp.Header.Get("Content-Type") != "image/png" || img.Bounds().Dx() != 64 {
		t.Errorf("logo: %v %q", err, resp.Header.Get("Content-Type"))
	}
	if r, _ := get(t, s.URL("/status/502")); r.StatusCode != http.StatusBadGateway {
		t.Errorf("status: %d", r.StatusCode)
	}
	if r, _ := get(t, s.URL("/nothing")); r.StatusCode != http.StatusNotFound {
		t.Errorf("unknown path: %d", r.StatusCode)
	}
}
