package live

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestOnlyAtHome is plan B.29 and K31-S-10: a channel of a source «Nur im Heimnetz» is 404 for a
// device away from home, in the order of 5.8; what counts is the address after the trusted
// proxies, and a request through a proxy that is not entered counts as away.
func TestOnlyAtHome(t *testing.T) {
	e := newEnv(t, false, WithTrustedProxies([]netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}))
	e.start()
	req := func(remote string, header ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/live/channels/1/stream", nil)
		r.RemoteAddr = remote
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		return r
	}
	for _, c := range []struct {
		name string
		r    *http.Request
		home bool
	}{
		{"private address", req("192.168.1.20:5000"), true},
		{"public address", req("203.0.113.9:5000"), false},
		{"untrusted proxy", req("192.168.1.20:5000", "X-Forwarded-For", "192.168.1.21"), false},
		{"untrusted Forwarded", req("192.168.1.20:5000", "Forwarded", "for=192.168.1.21"), false},
		{"trusted proxy, device at home", req("10.9.0.2:5000", "X-Forwarded-For", "203.0.113.1, 192.168.1.21"), true},
		{"trusted proxy, device away", req("10.9.0.2:5000", "X-Forwarded-For", "203.0.113.1"), false},
		{"trusted proxy, broken chain", req("10.9.0.2:5000", "X-Forwarded-For", "nonsense"), false},
	} {
		if got := e.s.atHome(c.r); got != c.home {
			t.Errorf("%s: at home %v, want %v", c.name, got, c.home)
		}
	}
	// The networks of the settings replace the private ranges.
	nets := []string{"203.0.113.0/24"}
	if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{HomeNetworks: &nets}); err != nil {
		t.Fatal(err)
	}
	if !e.s.atHome(req("203.0.113.9:5000")) || e.s.atHome(req("192.168.1.20:5000")) {
		t.Fatal("the networks of the settings do not apply")
	}

	ids := e.insertChannels(model.LiveSourceList, 0, 1, 1)
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET only_home = 1`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	viewer := viewerSession(1, 1, 10)
	away := req("192.168.1.20:5000")
	if _, err := e.s.admitChannel(away, viewer, ids[0]); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("away from home: %v", err)
	}
	if _, err := e.s.admitChannel(req("203.0.113.9:5000"), viewer, ids[0]); err != nil {
		t.Fatalf("at home: %v", err)
	}
	if err := e.refused(viewer, ids[0]); !isNotFound(err) { // the device of e.fetch is not in 203.0.113.0/24
		t.Fatalf("stream away from home: %v", err)
	}
}

// TestUserAgent: the User-Agent a provider sees is never empty; a source may set its own, an
// empty one goes back to the server's.
func TestUserAgent(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	src := e.addSource("Eins", testAddress(1))
	if src.UserAgent != defaultUserAgent {
		t.Fatalf("default: %q", src.UserAgent)
	}
	uaOf := func() string { return e.s.channelOf(src.ChannelID).userAgent }
	own := "Kodi/21.0"
	got, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{UserAgent: &own})
	if err != nil || got.UserAgent != own || uaOf() != own {
		t.Fatalf("own: %+v %q %v", got.UserAgent, uaOf(), err)
	}
	blank := "   "
	got, err = e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{UserAgent: &blank})
	if err != nil || got.UserAgent != defaultUserAgent || uaOf() != defaultUserAgent {
		t.Fatalf("blank: %+v %q %v", got.UserAgent, uaOf(), err)
	}
	if New(e.db, e.s.keys, discardLog(), WithUserAgent("")).o.userAgent != defaultUserAgent {
		t.Fatal("an empty option leaves the User-Agent empty")
	}
}

// TestFavourite is K31-F-52: a profile marks channels it sees; the channel list says which; an
// unknown or invisible channel is 404.
func TestFavourite(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.seedViewer()
	ids := e.insertChannels(model.LiveSourceList, 0, 2, 1)
	viewer := viewerSession(1, 1, 10)
	ctx := context.Background()
	for range 2 { // twice: idempotent
		if err := e.s.PutFavorite(ctx, viewer, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	favs := func() map[int64]bool {
		chs, err := e.s.ListChannels(ctx, viewer)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]bool{}
		for _, c := range chs {
			out[c.ID] = c.Favorite
		}
		return out
	}
	if f := favs(); !f[ids[0]] || f[ids[1]] {
		t.Fatalf("favourites: %v", f)
	}
	if err := e.s.DeleteFavorite(ctx, viewer, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteFavorite(ctx, viewer, ids[1]); err != nil {
		t.Fatal(err)
	}
	if f := favs(); f[ids[0]] {
		t.Fatalf("after delete: %v", f)
	}
	if err := e.s.PutFavorite(ctx, viewer, 9999); !isNotFound(err) {
		t.Fatalf("unknown channel: %v", err)
	}
	noRight := viewer
	noRight.Account.LiveTV = false
	if err := e.s.PutFavorite(ctx, noRight, ids[0]); !isNotFound(err) {
		t.Fatalf("without the right: %v", err)
	}
}
