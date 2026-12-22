package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestLiveListsSupportOverHTTP walks the operations around the channel lists of concept 34 with the real
// live service, whose every dial is refused: a list for the guided steps, the known programme source,
// the probe, the logo of an entry, the mapping before saving, the switch of the quality and the interface
// of the grants.
func TestLiveListsSupportOverHTTP(t *testing.T) {
	t.Parallel()
	const logoAddress = "http://198.51.100.21/eins.png"
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb), live.WithCacheDir(cache),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	var bodies strings.Builder // every answer, for the search of addresses at the end
	call := func(method, path, body string, want int, v any) {
		t.Helper()
		b := liveCall(t, h, method, path, body, want)
		bodies.Write(b)
		if v != nil {
			decodeJSON(t, b, v)
		}
	}
	text := func(sql string, args ...any) string {
		t.Helper()
		var s string
		if err := pf.f.DB.Read.QueryRow(sql, args...).Scan(&s); err != nil {
			t.Fatal(sql, err)
		}
		return s
	}

	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18",
		"--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nListe\r\n"+
			"--registry\r\nContent-Disposition: form-data; name=\"setup\"\r\n\r\ntrue\r\n"+
			"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n"+
			"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"eins.de\" tvg-logo=\""+logoAddress+"\",Eins HD\nhttps://liste.example/eins-hd.ts\n"+
			"#EXTINF:-1 tvg-id=\"eins.de\",Eins FHD\nhttps://liste.example/eins-fhd.ts\n"+
			"#EXTINF:-1 tvg-id=\"zwei.de\",Zwei\nhttps://liste.example/zwei.ts\n"+
			"#EXTINF:-1,Gruppe\nudp://@239.192.0.1:5000\n\r\n--registry--\r\n",
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d (%s)", rec.Code, rec.Body.String())
	}
	var src gen.LiveSource
	decodeJSON(t, rec.Body.Bytes(), &src)
	if src.Setup == nil || !*src.Setup || text(`SELECT count(*) FROM live_channels`) != "0" {
		t.Fatalf("created %s", rec.Body.String())
	}
	var guide gen.LiveSource
	call(http.MethodPost, "/admin/live/sources", `{"name":"TV7 EPG","guideHint":"tv7"}`, http.StatusCreated, &guide)
	var again gen.LiveSource
	call(http.MethodPost, "/admin/live/sources", `{"name":"TV7 EPG","guideHint":"tv7"}`, http.StatusCreated, &again)
	if guide.Kind != "guide" || again.Id != guide.Id {
		t.Fatalf("guide %+v, again %d", guide, again.Id)
	}

	// A unique local address: one of the machine's own networks is never granted (K31-S-08), and that
	// may be any private IPv4 network where the test runs.
	const local = "http://[fd51:c0a7:9::9]/liste.m3u"
	var probe gen.LiveProbe
	call(http.MethodPost, "/admin/live/sources/probe", `{"address":"`+local+`"}`, http.StatusOK, &probe)
	if probe.LocalRead == nil || !*probe.LocalRead {
		t.Fatalf("probe of a local address %+v", probe)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/sources", `{"name":"x","address":"`+local+`","setup":true}`,
		http.StatusUnprocessableEntity, "validation_failed", "address")

	entry := func(name string) string { return text(`SELECT id FROM live_source_entries WHERE name = ?`, name) }
	hd, fhd, zwei := entry("Eins HD"), entry("Eins FHD"), entry("Zwei")
	logoPath := func(id string) string { return "/admin/live/entries/" + id + "/logo" }
	refusedWith(t, h, http.MethodGet, logoPath(zwei), "", http.StatusNotFound, "not_found", "")
	refusedWith(t, h, http.MethodGet, logoPath(hd), "", http.StatusNotFound, "not_found", "")
	file := filepath.Join(cache, logo.EntryFile(logoAddress))
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("RIFF-webp"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = send(t, h, http.MethodGet, BasePath+logoPath(hd), "p18", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/webp" || rec.Body.String() != "RIFF-webp" {
		t.Fatalf("logo: %d %v", rec.Code, rec.Header())
	}

	for id, names := range map[string]string{"eins.guide": `["Eins"]`, "zwei.a": `["Zwei"]`, "zwei.b": `["Zwei HD"]`} {
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (?, ?, ?)`, guide.Id, id, names); err != nil {
			t.Fatal(err)
		}
	}
	var matches gen.LiveEntryMatches
	call(http.MethodPost, "/admin/live/epg/match", fmt.Sprintf(`{"refs":[{"entryId":%s},{"entryId":%s},{"entryId":9999}],"guideSourceId":%d}`, zwei, hd, guide.Id),
		http.StatusOK, &matches)
	if len(matches.Matches) != 2 || !matches.NeedsLoad || matches.Matches[0].Mode != gen.LiveEntryMatchNone || len(matches.Matches[0].Candidates) != 2 ||
		matches.Matches[1].Mode != gen.LiveEntryMatchByName || matches.Matches[1].Hit == nil || matches.Matches[1].Hit.EpgChannelId != "eins.guide" {
		b, _ := json.Marshal(matches)
		t.Fatalf("matches %s", b)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/epg/match", fmt.Sprintf(`{"refs":[{"entryId":%s}],"guideSourceId":%d}`, hd, src.Id),
		http.StatusUnprocessableEntity, "validation_failed", "guideSourceId")

	base := fmt.Sprintf("/admin/live/sources/%d", src.Id)
	// The draft names a multicast group: shown, not decidable.
	if _, err := pf.f.DB.Write.Exec(`UPDATE live_sources SET setup = ? WHERE id = ?`,
		`{"step":4,"changes":{"lists":[{"key":"a","name":"A","add":[{"entryId":`+entry("Gruppe")+`}]}]}}`, src.Id); err != nil {
		t.Fatal(err)
	}
	var grants gen.LiveGrantOverview
	call(http.MethodGet, "/admin/live/grants", "", http.StatusOK, &grants)
	if len(grants.Proposals) != 1 || grants.Proposals[0].SourceId != src.Id || grants.Proposals[0].Draft == nil || !*grants.Proposals[0].Draft ||
		len(grants.Proposals[0].Items) != 1 || grants.Proposals[0].Items[0].Target != "239.192.0.1" {
		t.Fatalf("grants of a draft %+v", grants)
	}
	refusedWith(t, h, http.MethodPost, base+"/grants", `{"kind":"multicast","decision":"grant"}`, http.StatusUnprocessableEntity, "validation_failed", "kind")

	// Saving ends the draft.
	call(http.MethodPost, "/admin/live/lists", fmt.Sprintf(`{"sourceId":%d,"changes":{"lists":[{"key":"n","name":"Alle","add":[{"entryId":%s},{"entryId":%s}]}]}}`,
		src.Id, hd, zwei), http.StatusOK, nil)
	refusedWith(t, h, http.MethodDelete, base+"?onlySetup=true", "", http.StatusConflict, "live_setup_done", "")
	channel := func(entry string) string { return text(`SELECT id FROM live_channels WHERE entry_id = ?`, entry) }
	eins := channel(hd)
	var ch gen.LiveAdminChannel
	call(http.MethodPatch, "/admin/live/channels/"+eins, `{"entryId":`+fhd+`}`, http.StatusOK, &ch)
	if ch.Name != "Eins FHD" || ch.Qualities == nil || len(*ch.Qualities) != 2 || channel(fhd) != eins {
		t.Fatalf("switched %+v", ch)
	}
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels/"+eins, `{"entryId":`+zwei+`}`, http.StatusUnprocessableEntity, "validation_failed", "entryId")
	call(http.MethodPost, "/admin/live/lists", fmt.Sprintf(`{"changes":{"lists":[{"key":"n","name":"Zweite","add":[{"entryId":%s}]}]}}`, hd), http.StatusOK, nil)
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels/"+eins, `{"entryId":`+hd+`}`, http.StatusConflict, "live_quality_in_use", "")

	var check gen.LiveChannelCheck
	call(http.MethodPost, "/admin/live/channels/"+eins+"/check", "", http.StatusAccepted, &check)
	var status gen.LiveStatus
	call(http.MethodGet, "/admin/live/status", "", http.StatusOK, &status)
	if check.Id == 0 || strconv.FormatInt(check.ChannelId, 10) != eins || check.RequestedAt.IsZero() || status.Checks == nil || len(*status.Checks) != 1 ||
		(*status.Checks)[0].Id != check.Id || status.OpenGrants != 0 {
		t.Fatalf("check %+v, status %+v", check, status)
	}

	refusedWith(t, h, http.MethodPut, base+"/grants/interface", `{"interface":"eth1"}`, http.StatusUnprocessableEntity, "validation_failed", "interface")

	for _, secret := range []string{"liste.example", "198.51.100.21", "tv7_epg"} {
		if strings.Contains(bodies.String(), secret) {
			t.Errorf("an answer names %s", secret)
		}
	}
}
