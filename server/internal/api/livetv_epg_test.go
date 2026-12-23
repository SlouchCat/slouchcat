package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// liveEpgFixture is the profile fixture with a live service of its own whose every dial is refused
// and a list uploaded as a file whose url-tvg carries credentials like an Xtream xmltv.php.
func liveEpgFixture(t *testing.T) (*profileFixture, *live.Service, http.Handler) {
	t.Helper()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb), live.WithCacheDir(t.TempDir()),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	body := "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nListe\r\n" +
		"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
		"Content-Type: audio/x-mpegurl\r\n\r\n" +
		"#EXTM3U url-tvg=\"https://198.51.100.20/xmltv.php?username=xuser-FAKE&password=pw-FAKE\"\n" +
		"#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttps://198.51.100.7/eins.ts\n\r\n--registry--\r\n"
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var created gen.LiveSource
	decodeJSON(t, rec.Body.Bytes(), &created)
	offerLiveList(t, h, created.Id)
	return &pf, svc, h
}

// TestEpgLoadProblemOverHTTP: a failed load of programme data shows its class in listLiveEpg,
// listLiveSources and getLiveStatus, and no answer carries the credentials of its address (rule 10).
func TestEpgLoadProblemOverHTTP(t *testing.T) {
	t.Parallel()
	_, svc, h := liveEpgFixture(t)
	if err := svc.LoadGuides(t.Context(), true); err == nil {
		t.Fatal("the load did not fail")
	}
	var epg struct {
		Sources []struct {
			ID        int64 `json:"id"`
			LastFetch struct {
				Result  string `json:"result"`
				Problem string `json:"problem"`
			} `json:"lastFetch"`
		} `json:"sources"`
	}
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/epg", "p18", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("epg: status %d (%s)", rec.Code, rec.Body.String())
	}
	decodeJSON(t, rec.Body.Bytes(), &epg)
	if len(epg.Sources) != 1 || epg.Sources[0].LastFetch.Result != "failed" || epg.Sources[0].LastFetch.Problem == "" {
		t.Fatalf("epg sources: %s", rec.Body.String())
	}
	class := epg.Sources[0].LastFetch.Problem
	bodies := []string{rec.Body.String()}
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/sources", "p18", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"problem":"`+class+`"`) {
		t.Fatalf("sources: status %d (%s)", rec.Code, rec.Body.String())
	}
	bodies = append(bodies, rec.Body.String())
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/status", "p18", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"guide_failed"`) ||
		!strings.Contains(rec.Body.String(), `"detail":"`+class+`"`) {
		t.Fatalf("status: status %d (%s)", rec.Code, rec.Body.String())
	}
	bodies = append(bodies, rec.Body.String())
	for _, b := range bodies {
		if strings.Contains(b, "pw-FAKE") || strings.Contains(b, "xuser-FAKE") || strings.Contains(b, "xmltv.php") {
			t.Fatalf("the credentials left the service: %s", b)
		}
	}
}

// TestEpgSearchOverHTTP: searchLiveEpgChannels finds the stored channels of the programme data by
// name and by id, keeps to the limit, answers an empty list and 422 for a short query; it is for
// administrators only.
func TestEpgSearchOverHTTP(t *testing.T) {
	t.Parallel()
	pf, _, h := liveEpgFixture(t)
	var guide int64
	if err := pf.f.DB.Read.QueryRow(`SELECT id FROM live_sources WHERE kind = 'guide'`).Scan(&guide); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"eins.de", `["Eins HD"]`}, {"zwei.de", `["Zwei"]`}, {"einsplus.de", `["Eins +1"]`}} {
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (?, ?, ?)`,
			guide, c[0], c[1]); err != nil {
			t.Fatal(err)
		}
	}
	type hits struct {
		Channels []struct {
			SourceID   int64  `json:"sourceId"`
			SourceName string `json:"sourceName"`
			ID         string `json:"id"`
			Name       string `json:"name"`
		} `json:"channels"`
	}
	search := func(query string) hits {
		t.Helper()
		rec := send(t, h, http.MethodGet, BasePath+"/admin/live/epg/channels?"+query, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d (%s)", query, rec.Code, rec.Body.String())
		}
		var out hits
		decodeJSON(t, rec.Body.Bytes(), &out)
		return out
	}
	if got := search("q=eins"); len(got.Channels) != 2 || got.Channels[0].ID != "eins.de" || got.Channels[0].Name != "Eins HD" ||
		got.Channels[0].SourceID != guide || got.Channels[0].SourceName != "Liste" || got.Channels[1].ID != "einsplus.de" {
		t.Fatalf("by name: %+v", got)
	}
	if got := search("q=zwei.de&sourceId=" + strconv.FormatInt(guide, 10)); len(got.Channels) != 1 || got.Channels[0].ID != "zwei.de" {
		t.Fatalf("by id: %+v", got)
	}
	if got := search("q=de&limit=1"); len(got.Channels) != 1 {
		t.Fatalf("limit: %+v", got)
	}
	if got := search("q=nirgends"); got.Channels == nil || len(got.Channels) != 0 {
		t.Fatalf("empty: %+v", got)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/epg/channels?q=e", "p18", "", nil); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "too_short") {
		t.Fatalf("short query: status %d (%s)", rec.Code, rec.Body.String())
	}
	for _, token := range []string{"pg", "p6"} {
		if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/epg/channels?q=eins", token, "", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", token, rec.Code)
		}
	}
}
