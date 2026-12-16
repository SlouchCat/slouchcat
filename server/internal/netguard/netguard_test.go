package netguard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestLocal(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "127.8.9.10": true, "::1": true, "10.1.2.3": true, "172.16.0.1": true, "172.31.255.255": true,
		"192.168.1.43": true, "169.254.169.254": true, "fe80::1": true, "fd00::1": true, "0.0.0.0": true, "::": true,
		"::ffff:192.168.1.1": true, "::ffff:127.0.0.1": true,
		"203.0.113.5": false, "8.8.8.8": false, "172.32.0.1": false, "2001:db8::1": false,
		// Carrier-grade NAT and Tailscale, benchmarking, "this network", multicast.
		"100.64.0.1": true, "100.127.255.254": true, "100.128.0.1": false, "198.18.0.1": true, "198.19.255.255": true,
		"198.20.0.1": false, "0.1.2.3": true, "224.0.0.1": true, "239.255.255.250": true, "ff02::1": true, "ff05::2": true,
		// IPv6 prefixes that embed an IPv4 address (NAT64, IPv4-compatible, 6to4) and site-local.
		"64:ff9b::7f00:1": true, "64:ff9b::808:808": true, "::127.0.0.1": true, "::c0a8:101": true,
		"2002:c0a8:101::1": true, "2002:808:808::1": true, "fec0::1": true, "feff::1": true,
		// Local-use NAT64 (RFC 8215), Teredo and discard-only (security review K31, finding 6).
		"64:ff9b:1::1": true, "64:ff9b:1:ffff:7f00:1::": true, "2001:0:4136:e378:8000:63bf:3fff:fdd2": true, "100::1": true,
		"2a00:1450:4001::1": false, "64:ff9b:2::1": false, "2001:1::1": false, "100:0:0:1::1": false,
	} {
		if got := Local(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Local(%s) = %v, want %v", addr, got, want)
		}
	}
}

func TestLocalHost(t *testing.T) {
	ctx := context.Background()
	for raw, want := range map[string]bool{
		"http://127.0.0.1:8095/f/abc/feed.xml": true, "http://192.168.1.10/podcast.rss": true, "http://[::1]:80/x": true,
		"http://localhost:8080/feed": true, "https://203.0.113.5/feed.xml": false, "not a url\x00": false, "": false,
	} {
		if got := LocalHost(ctx, raw); got != want {
			t.Errorf("LocalHost(%q) = %v, want %v", raw, got, want)
		}
	}
}

// A feed on the loopback address (the household's own, like the e2e mock feed) may fetch from the
// loopback address; a fetch on behalf of a public feed is refused after DNS resolution, also when a
// redirect leads there.
func TestClientsFor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/episode.mp3", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("audio"))
	}))
	defer srv.Close()
	ctx := context.Background()
	c := NewClients(http.Client{}, 0)
	get := func(client *http.Client, url string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		return resp.Body.Close()
	}
	if err := get(c.For(ctx, srv.URL+"/feed.xml", "admin"), srv.URL+"/redirect"); err != nil {
		t.Errorf("loopback feed: %v", err)
	}
	// The same loopback feed read from a file on the media share (ADR 0015) gets no LAN
	// exception: a metadata.json must not make the server reach into the household's network.
	if err := get(c.For(ctx, srv.URL+"/feed.xml", FeedOriginFile), srv.URL+"/redirect"); !errors.Is(err, ErrRefused) {
		t.Errorf("loopback feed from a file: %v, want refused", err)
	}
	public := c.For(ctx, "https://203.0.113.5/feed.xml?token=abc", "admin")
	for _, path := range []string{"/episode.mp3", "/redirect"} {
		if err := get(public, srv.URL+path); !errors.Is(err, ErrRefused) {
			t.Errorf("public feed, local enclosure %s: %v", path, err)
		}
	}
	// A host name resolving to the loopback address is refused as well.
	if err := get(public, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)); !errors.Is(err, ErrRefused) {
		t.Errorf("public feed, localhost: %v", err)
	}
}

// Fetch errors keep scheme and host only: path, query and user info of a private feed carry its
// credentials.
func TestClean(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/feeds/s3cr3t-path.xml?auth=s3cr3t-query", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("closed server answered")
	}
	wrapped := fmt.Errorf("fetch podcast: %w", Clean(err))
	if msg := wrapped.Error(); strings.Contains(msg, "s3cr3t") || !strings.Contains(msg, srv.URL) {
		t.Errorf("cleaned error %q", msg)
	}
	if Clean(nil) != nil {
		t.Error("Clean(nil) is not nil")
	}
	if got := Site("https://user:pw@feeds.example.org:8443/a/b?token=x"); got != "https://feeds.example.org:8443" {
		t.Errorf("Site = %q", got)
	}
}

func TestNeverGrantable(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "127.8.9.10": true, "::1": true, "::ffff:127.0.0.1": true, "169.254.169.254": true,
		"::ffff:169.254.169.254": true, "fe80::1": true, "0.0.0.0": true, "::": true, "0.1.2.3": true,
		"224.0.0.251": true, "ff02::fb": true, "ff01::1": true, "64:ff9b::7f00:1": true, "::127.0.0.1": true,
		"2002:7f00:1::1": true, "64:ff9b:1::7f00:1": true, "2001:0:4136:e378:8000:63bf:3fff:fdd2": true,
		// Grantable: private, unique-local, site multicast, shared address space.
		"10.0.0.5": false, "192.168.1.10": false, "::ffff:192.168.1.10": false, "fd00::5": false,
		"239.192.0.1": false, "ff05::2": false, "100.64.0.1": false, "203.0.113.5": false,
	} {
		if got := NeverGrantable(netip.MustParseAddr(addr)); got != want {
			t.Errorf("NeverGrantable(%s) = %v, want %v", addr, got, want)
		}
	}
	if !NeverGrantable(netip.Addr{}) {
		t.Error("the zero address is grantable")
	}
}

// RefuseLocalUnless lets through exactly the local addresses allow grants, never a NeverGrantable
// one, and every public address like RefuseLocal.
func TestRefuseLocalUnless(t *testing.T) {
	granted := map[netip.AddrPort]bool{}
	for _, a := range []string{"10.0.0.5:8080", "127.0.0.1:80", "169.254.169.254:80", "[::1]:80", "0.0.0.0:80", "[fd00::5]:443"} {
		granted[netip.MustParseAddrPort(a)] = true
	}
	var seen []netip.AddrPort
	allow := func(ap netip.AddrPort) bool { seen = append(seen, ap); return granted[ap] }
	control := RefuseLocalUnless(allow)
	for address, ok := range map[string]bool{
		"10.0.0.5:8080": true, "[::ffff:10.0.0.5]:8080": true, "[fd00::5]:443": true,
		"10.0.0.5:8081": false, "10.0.0.6:8080": false,
		// Never grantable, though allow says yes.
		"127.0.0.1:80": false, "[::ffff:127.0.0.1]:80": false, "169.254.169.254:80": false, "[::1]:80": false, "0.0.0.0:80": false,
		// Public addresses need no grant.
		"203.0.113.5:443": true, "[2001:db8::1]:80": true,
		"not an address": false,
	} {
		err := control("tcp", address, nil)
		if ok != (err == nil) || (err != nil && !errors.Is(err, ErrRefused)) {
			t.Errorf("%s: %v, want allowed %v", address, err, ok)
		}
	}
	for _, ap := range seen {
		if ap.Addr().Is4In6() {
			t.Errorf("allow saw the mapped address %s", ap)
		}
		if NeverGrantable(ap.Addr()) {
			t.Errorf("allow was asked about the never grantable %s", ap)
		}
	}
	if err := RefuseLocalUnless(nil)("tcp", "10.0.0.5:8080", nil); !errors.Is(err, ErrRefused) {
		t.Errorf("nil allow: %v, want refused", err)
	}
}
