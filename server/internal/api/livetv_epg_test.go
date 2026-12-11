package api

import (
	"context"
	"net/http"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// liveEpgFixture is the profile fixture with a live service of its own whose every dial is refused
// and a list uploaded as a file whose url-tvg carries credentials like an Xtream xmltv.php.
func liveEpgFixture(t *testing.T) (*live.Service, http.Handler) {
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
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"}); rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d (%s), want 201", rec.Code, rec.Body.String())
	}
	return svc, h
}

// TestEpgLoadProblemOverHTTP: a failed load of programme data shows its class in listLiveEpg,
// listLiveSources and getLiveStatus, and no answer carries the credentials of its address (rule 10).
func TestEpgLoadProblemOverHTTP(t *testing.T) {
	t.Parallel()
	svc, h := liveEpgFixture(t)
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
