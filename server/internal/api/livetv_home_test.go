package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestOnlyAtHomeViewerOperations is K31-S-10 through the contract: a channel of a source «Nur im
// Heimnetz» is hidden from a device away from home in every viewer operation, from outside and
// through a proxy that is not trusted alike. listLiveChannels leaves it and its group out,
// getLiveGuide has no row for it, getLiveChannelLogo, the favourites, the stream and the HLS
// playlist answer 404; a favourite is kept and listed again at home.
func TestOnlyAtHomeViewerOperations(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	trusted := []netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb), live.WithCacheDir(cache), live.WithTrustedProxies(trusted),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	// Entered home networks: without them the networks of the machine that runs the test would
	// count as away (security review K31, finding 1), and 192.168.1.0/24 may be one of them.
	homeNets := []string{"192.168.0.0/16"}
	if _, err := svc.UpdateSettings(context.Background(), model.LiveSettingsInput{HomeNetworks: &homeNets}); err != nil {
		t.Fatal(err)
	}
	o := pf.opts
	o.Live = svc
	o.TrustedProxies = trusted
	h := NewHandler(o)

	upload := func(name, group string, host int) int64 {
		t.Helper()
		body := "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\n" + name + "\r\n" +
			"--registry\r\nContent-Disposition: form-data; name=\"take\"\r\n\r\nall\r\n" +
			"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
			"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n#EXTINF:-1 group-title=\"" + group + "\"," + name + "\n" +
			"https://198.51.100." + strconv.Itoa(host) + "/eins.ts\n\r\n--registry--\r\n"
		rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
			map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: status %d (%s), want 201", name, rec.Code, rec.Body.String())
		}
		var created struct {
			ID int64 `json:"id"`
		}
		decodeJSON(t, rec.Body.Bytes(), &created)
		return created.ID
	}
	homeSource := upload("Heim", "Heimgruppe", 7)
	upload("Offen", "Offengruppe", 8)
	var homeID int64
	if err := pf.f.DB.Read.QueryRow(`SELECT id FROM live_channels WHERE source_id = ?`, homeSource).Scan(&homeID); err != nil {
		t.Fatal(err)
	}
	// A logo in the cache, then the switch: the PATCH reloads the catalog with both.
	if _, err := pf.f.DB.Write.Exec(`UPDATE live_channels SET logo_state = 'ok', logo_hash = 'abc' WHERE id = ?`, homeID); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cache, logo.Dir(homeID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, logo.File(homeID, "abc")), []byte("RIFF"), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/sources/"+strconv.FormatInt(homeSource, 10), "p18",
		`{"onlyAtHome":true}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("switch on: status %d (%s)", rec.Code, rec.Body.String())
	}

	from := func(method, path, remote string, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		req.Header.Set(CSRFHeader, CSRFHeaderValue)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: "p18"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	id := strconv.FormatInt(homeID, 10)
	if rec := from(http.MethodPut, BasePath+"/live/favorites/"+id, "192.168.1.20:5000"); rec.Code != http.StatusNoContent {
		t.Fatalf("favourite at home: status %d (%s)", rec.Code, rec.Body.String())
	}
	for _, c := range []struct {
		name   string
		remote string
		header []string
		home   bool
	}{
		{"from home", "192.168.1.20:5000", nil, true},
		{"through a trusted proxy from home", "10.9.0.2:5000", []string{"X-Forwarded-For", "192.168.1.21"}, true},
		{"from outside", "203.0.113.9:5000", nil, false},
		{"through an untrusted proxy", "192.168.1.20:5000", []string{"X-Forwarded-For", "192.168.1.21"}, false},
		{"from a trusted proxy that names no device", "10.9.0.2:5000", nil, false},
	} {
		rec := from(http.MethodGet, BasePath+"/live/channels", c.remote, c.header...)
		var list struct {
			Channels []struct {
				ID       int64 `json:"id"`
				Favorite bool  `json:"favorite"`
			} `json:"channels"`
			Groups []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"groups"`
		}
		decodeJSON(t, rec.Body.Bytes(), &list)
		listed, fav := false, false
		for _, ch := range list.Channels {
			if ch.ID == homeID {
				listed, fav = true, ch.Favorite
			}
		}
		var names []string
		for _, g := range list.Groups {
			names = append(names, g.Name)
		}
		groups := strings.Join(names, ",")
		if rec.Code != http.StatusOK || listed != c.home || (c.home && !fav) || len(list.Channels) != map[bool]int{true: 2, false: 1}[c.home] {
			t.Errorf("%s: list %d %s, want the channel listed %v as favourite", c.name, rec.Code, rec.Body.String(), c.home)
		}
		if want := map[bool]string{true: "Heimgruppe,Offengruppe", false: "Offengruppe"}[c.home]; groups != want {
			t.Errorf("%s: groups %q, want %q", c.name, groups, want)
		}
		rec = from(http.MethodGet, BasePath+"/live/guide", c.remote, c.header...)
		if inGuide := strings.Contains(rec.Body.String(), `"id":`+id+`,`); rec.Code != http.StatusOK || inGuide != c.home {
			t.Errorf("%s: guide %d %s, want the row %v", c.name, rec.Code, rec.Body.String(), c.home)
		}
		wantGone := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[c.home]
		if rec := from(http.MethodGet, BasePath+"/live/channels/"+id+"/logo", c.remote, c.header...); rec.Code != wantGone {
			t.Errorf("%s: logo %d, want %d", c.name, rec.Code, wantGone)
		}
		if !c.home {
			for _, m := range []string{http.MethodPut, http.MethodDelete} {
				if rec := from(m, BasePath+"/live/favorites/"+id, c.remote, c.header...); rec.Code != http.StatusNotFound {
					t.Errorf("%s: %s favourite %d, want 404", c.name, m, rec.Code)
				}
			}
			for _, p := range []string{"/stream", "/hls/index.m3u8"} {
				if rec := from(http.MethodGet, BasePath+"/live/channels/"+id+p, c.remote, c.header...); rec.Code != http.StatusNotFound {
					t.Errorf("%s: %s %d, want 404", c.name, p, rec.Code)
				}
			}
		}
	}
	var n int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, homeID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("favourite rows %d (%v), want the one kept", n, err)
	}

	// The overview reports the request through the untrusted proxy and the one from the trusted
	// proxy without X-Forwarded-For once each, without a source, an address or a header value (8.6).
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/status", "p18", "", nil)
	var st struct {
		Problems []struct {
			Kind     string `json:"kind"`
			SourceID *int64 `json:"sourceId"`
			Channels int    `json:"channels"`
		} `json:"problems"`
	}
	decodeJSON(t, rec.Body.Bytes(), &st)
	if rec.Code != http.StatusOK || len(st.Problems) != 2 || strings.Contains(rec.Body.String(), "192.168.1.2") ||
		strings.Contains(rec.Body.String(), "10.9.0.2") {
		t.Fatalf("status %d %s, want two problems", rec.Code, rec.Body.String())
	}
	for i, kind := range []string{"proxy_names_no_device", "untrusted_proxy"} {
		if p := st.Problems[i]; p.Kind != kind || p.SourceID != nil || p.Channels != 1 {
			t.Errorf("problem %d: %+v, want %s without a source for one channel", i, p, kind)
		}
	}
}
