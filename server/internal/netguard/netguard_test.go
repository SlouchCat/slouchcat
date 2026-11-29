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
		"2a00:1450:4001::1": false,
		// Concept 28 (security 4.4, SM-03, E-28-64 (a)): local-use NAT64, Teredo, IPv4-translated,
		// IETF protocol assignments, reserved and limited broadcast.
		"64:ff9b:1::1": true, "64:ff9b:1::c0a8:101": true, "64:ff9b:1:ffff::1": true, "64:ff9b:2::1": false,
		"2001:0:4136:e378:8000:63bf:3fff:fdd2": true, "2001::1": true, "2001:1::1": false, "2001:4860::8888": false,
		"::ffff:0:c0a8:101": true, "::ffff:0:808:808": true,
		"192.0.0.1": true, "192.0.0.170": true, "192.0.1.1": false, "192.0.2.1": false,
		"240.0.0.1": true, "250.1.2.3": true, "255.255.255.255": true, "239.0.0.1": true, "223.255.255.255": false,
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
