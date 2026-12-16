package live

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/logo"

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
		// A trusted proxy that names no device: its own address says nothing about the device.
		{"trusted proxy without X-Forwarded-For", req("10.9.0.2:5000"), false},
		{"trusted proxy with only Forwarded", req("10.9.0.2:5000", "Forwarded", "for=192.168.1.21"), false},
		{"trusted proxy, home device", req("10.9.0.2:5000", "X-Forwarded-For", "192.168.1.21"), true},
		// Entries left of the first untrusted hop are the device's own words: the right-most untrusted
		// address counts, behind two trusted hops as well.
		{"trusted proxies, spoofed home entry", req("10.9.0.2:5000", "X-Forwarded-For", "192.168.1.5, 203.0.113.1, 10.9.0.3"), false},
		{"trusted proxies, spoofed away entry", req("10.9.0.2:5000", "X-Forwarded-For", "203.0.113.1, 192.168.1.21, 10.9.0.3"), true},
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

// TestOnlyAtHomeOwnNetworks (security review K31, finding 1): without home networks in the
// settings, a device in the networks of the server's own interfaces (the Docker bridge's gateway
// that docker-proxy uses for IPv6 clients) or on loopback counts as away; entered home networks
// decide alone.
func TestOnlyAtHomeOwnNetworks(t *testing.T) {
	e := newEnv(t, false, WithTrustedProxies([]netip.Prefix{netip.MustParsePrefix("172.18.0.5/32")}))
	e.start()
	e.s.own = []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16"), netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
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
		{"bridge gateway", req("172.18.0.1:5000"), false},
		{"bridge gateway as mapped IPv6", req("[::ffff:172.18.0.1]:5000"), false},
		{"loopback", req("127.0.0.1:5000"), false},
		{"IPv6 loopback", req("[::1]:5000"), false},
		{"device of the home", req("192.168.1.20:5000"), true},
		{"other private network", req("172.19.0.7:5000"), true},
		{"trusted proxy in the bridge, device at home", req("172.18.0.5:5000", "X-Forwarded-For", "192.168.1.20"), true},
		{"trusted proxy in the bridge, device is the gateway", req("172.18.0.5:5000", "X-Forwarded-For", "172.18.0.1"), false},
	} {
		if got := e.s.atHome(c.r); got != c.home {
			t.Errorf("%s: at home %v, want %v", c.name, got, c.home)
		}
	}
	// Entered networks decide alone, also for the server's own networks.
	nets := []string{"172.18.0.0/16"}
	if _, err := e.s.UpdateSettings(t.Context(), model.LiveSettingsInput{HomeNetworks: &nets}); err != nil {
		t.Fatal(err)
	}
	if !e.s.atHome(req("172.18.0.1:5000")) || e.s.atHome(req("127.0.0.1:5000")) || e.s.atHome(req("192.168.1.20:5000")) {
		t.Fatal("the networks of the settings do not decide alone")
	}
}

// TestOnlyAtHomeViewerOperations: every viewer operation agrees with the stream (5.8, 8.6). Away
// from home, also through a proxy that is not trusted, a channel «Nur im Heimnetz» is not listed,
// has no guide row, no logo and cannot be marked; its favourite is kept and shows again at home.
func TestOnlyAtHomeViewerOperations(t *testing.T) {
	cache := t.TempDir()
	e := newEnv(t, false, WithTrustedProxies([]netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}), WithCacheDir(cache))
	e.start()
	e.seedViewer()
	home := e.insertChannels(model.LiveSourceList, 0, 1, 1)
	open := e.insertChannels(model.LiveSourceList, 0, 1, 5)
	for _, q := range []string{
		`UPDATE live_sources SET only_home = 1 WHERE id = (SELECT source_id FROM live_channels WHERE id = ?)`,
		`UPDATE live_channels SET logo_state = 'ok', logo_hash = 'abc' WHERE id = ?`,
	} {
		if _, err := e.db.Write.Exec(q, home[0]); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(cache, logo.Dir(home[0])), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, logo.File(home[0], "abc")), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	viewer := viewerSession(1, 1, 10)
	req := func(remote string, header ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/live/channels", nil)
		r.RemoteAddr = remote
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		return r
	}
	atHome := req("192.168.1.20:5000")
	if err := e.s.PutFavorite(t.Context(), atHome, viewer, home[0]); err != nil {
		t.Fatal(err)
	}
	// «Heim» holds only the channel «Nur im Heimnetz», «Offen» both (package 10, D10).
	group := func(name string, ids ...int64) {
		g, err := e.s.CreateGroup(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.UpdateChannels(t.Context(), model.LiveChannelsInput{IDs: ids, AddGroupID: &g.ID}); err != nil {
			t.Fatal(err)
		}
	}
	group("Heim", home[0])
	group("Offen", open[0], home[0])
	listed := func(r *http.Request) map[int64]bool {
		chs, err := e.channels(t.Context(), r, viewer)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]bool{}
		for _, c := range chs {
			out[c.ID] = c.Favorite
		}
		return out
	}
	for _, c := range []struct {
		name string
		r    *http.Request
		home bool
	}{
		{"from home", atHome, true},
		{"through a trusted proxy from home", req("10.9.0.2:5000", "X-Forwarded-For", "192.168.1.21"), true},
		{"from outside", req("203.0.113.9:5000"), false},
		{"through an untrusted proxy", req("192.168.1.20:5000", "X-Forwarded-For", "192.168.1.21"), false},
		{"without a request", nil, false},
	} {
		got := listed(c.r)
		if fav, ok := got[home[0]]; ok != c.home || (ok && !fav) {
			t.Errorf("%s: channel «Nur im Heimnetz» listed %v (favourite %v), want listed %v as favourite", c.name, ok, fav, c.home)
		}
		if _, ok := got[open[0]]; !ok {
			t.Errorf("%s: the other channel is missing", c.name)
		}
		shown, err := e.s.ListChannels(t.Context(), c.r, viewer)
		if err != nil {
			t.Fatal(err)
		}
		var groups []string
		for _, g := range shown.Groups {
			groups = append(groups, g.Name)
		}
		if want := map[bool]string{true: "Heim,Offen", false: "Offen"}[c.home]; strings.Join(groups, ",") != want {
			t.Errorf("%s: groups %v, want %s (no group name gives away a hidden channel)", c.name, groups, want)
		}
		guide, err := e.s.Guide(t.Context(), c.r, viewer, model.LiveGuideWindow{})
		if err != nil {
			t.Fatal(err)
		}
		inGuide := false
		for _, g := range guide {
			inGuide = inGuide || g.ChannelID == home[0]
		}
		if inGuide != c.home {
			t.Errorf("%s: guide row %v, want %v", c.name, inGuide, c.home)
		}
		rec := httptest.NewRecorder()
		lr := httptest.NewRequest(http.MethodGet, "/api/v1/live/channels/1/logo", nil)
		if c.r != nil {
			lr.RemoteAddr, lr.Header = c.r.RemoteAddr, c.r.Header
		} else {
			lr.RemoteAddr = "203.0.113.9:5000"
		}
		err = e.s.ServeLogo(rec, lr, viewer, home[0])
		if c.home && (err != nil || rec.Code != http.StatusOK) {
			t.Errorf("%s: logo %d %v, want 200", c.name, rec.Code, err)
		}
		if !c.home && (!isNotFound(err) || rec.Body.Len() != 0) {
			t.Errorf("%s: logo %v (%d bytes), want 404", c.name, err, rec.Body.Len())
		}
		for _, op := range []func(context.Context, *http.Request, model.Session, int64) error{e.s.PutFavorite, e.s.DeleteFavorite} {
			if err := op(t.Context(), c.r, viewer, home[0]); !c.home && !isNotFound(err) {
				t.Errorf("%s: favourite change %v, want 404", c.name, err)
			}
		}
		if c.home { // the loop's Delete took it away at home: mark it again
			if err := e.s.PutFavorite(t.Context(), atHome, viewer, home[0]); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The favourite survived every request from away.
	var n int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_favorites WHERE profile_id = 10 AND channel_id = ?`, home[0]).Scan(&n); err != nil || n != 1 {
		t.Fatalf("favourite rows %d (%v), want 1", n, err)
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
		if err := e.s.PutFavorite(ctx, nil, viewer, ids[0]); err != nil {
			t.Fatal(err)
		}
	}
	favs := func() map[int64]bool {
		chs, err := e.channels(ctx, nil, viewer)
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
	if err := e.s.DeleteFavorite(ctx, nil, viewer, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteFavorite(ctx, nil, viewer, ids[1]); err != nil {
		t.Fatal(err)
	}
	if f := favs(); f[ids[0]] {
		t.Fatalf("after delete: %v", f)
	}
	if err := e.s.PutFavorite(ctx, nil, viewer, 9999); !isNotFound(err) {
		t.Fatalf("unknown channel: %v", err)
	}
	noRight := viewer
	noRight.Account.LiveTV = false
	if err := e.s.PutFavorite(ctx, nil, noRight, ids[0]); !isNotFound(err) {
		t.Fatalf("without the right: %v", err)
	}
}
