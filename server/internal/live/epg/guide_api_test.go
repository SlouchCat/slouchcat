package epg

import (
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The guide behind the generated server of the contract 1.49.0 (getLiveGuide,
// listLiveChannelProgrammes, getLiveProgramme, searchLiveProgrammes, getLiveProgrammeImage): the
// answers carry only the fields of the contract (actions watch and remind, mine only reminderId),
// a hidden channel never shows, and without the right every operation is the same 404.

// guideAuth resolves the session cookies of the test.
type guideAuth struct {
	api.AuthService
	sessions map[string]model.Session
}

func (a guideAuth) Resolve(_ context.Context, token string) (model.Session, bool, error) {
	s, ok := a.sessions[token]
	if !ok {
		return model.Session{}, false, model.ErrUnauthenticated
	}
	s.ExpiresAt = time.Now().Add(time.Hour)
	return s, false, nil
}

func TestGuideThroughTheAPI(t *testing.T) {
	t.Parallel()
	h := newGuideHarness(t, guideNow)
	icon := "https://bilder.example.invalid/api.png"
	h.fetch = &guideImages{bodies: map[string][]byte{icon: guidePNG(t, 320, 180)}, calls: map[string]int{}}
	h.add(h.epgA, guideProg{Start: guideNow.Add(-10 * time.Minute), Stop: guideNow.Add(50 * time.Minute), Title: "Magazin", Subtitle: "Heute",
		Desc: "Erfunden.", Categories: []string{"Info"}, EpisodeNS: "0.1.", Icon: icon, New: true})
	h.add(h.epgB, guideProg{Start: guideNow.Add(time.Hour), Stop: guideNow.Add(2 * time.Hour), Title: "Magazin"})
	handler := api.NewHandler(api.Options{Logger: guideLog(), Version: "test", Auth: guideAuth{sessions: map[string]model.Session{
		"adult": h.adult, "notv": h.noRight}}, LiveProgrammes: h.g})
	get := func(token, path string) (int, []byte, http.Header) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, api.BasePath+path, nil)
		req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes(), rec.Header()
	}
	from := guideNow.Truncate(time.Hour)
	ref := guideRef(h.a, guideNow.Add(-10*time.Minute).UnixMilli(), "magazin")
	paths := map[string]string{
		"guide":    fmt.Sprintf("/live/guide?from=%d&to=%d", from.UnixMilli(), from.Add(3*time.Hour).UnixMilli()),
		"day":      fmt.Sprintf("/live/channels/%d/programmes?day=2026-11-30&tz=%s", h.a, url.QueryEscape("Europe/Zurich")),
		"details":  "/live/programmes/" + ref,
		"search":   "/live/programmes?q=magaz",
		"genre":    "/live/programmes?genre=Info",
		"hostile":  "/live/programmes?q=" + url.QueryEscape(`"magaz" OR NEAR(`),
		"hiddench": fmt.Sprintf("/live/channels/%d/programmes?day=2026-11-30&tz=UTC", h.hidden),
	}
	for name, p := range paths {
		code, body, _ := get("notv", p)
		if code != http.StatusNotFound {
			t.Errorf("%s without the right = %d %s", name, code, body)
		}
	}
	code, body, _ := get("adult", paths["guide"])
	if code != http.StatusOK {
		t.Fatalf("guide = %d %s", code, body)
	}
	var guide struct {
		Rows []struct {
			Channel struct {
				ID int64 `json:"id"`
			} `json:"channel"`
			Programmes []map[string]any `json:"programmes"`
			EpgAsOf    int64            `json:"epgAsOf"`
		} `json:"rows"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(body, &guide); err != nil {
		t.Fatal(err)
	}
	if guide.Total != 4 || len(guide.Rows) != 4 || len(guide.Rows[0].Programmes) != 1 || guide.Rows[3].Programmes == nil {
		t.Fatalf("guide = %s", body)
	}
	if p := guide.Rows[0].Programmes[0]; p["ref"] != ref || p["subtitle"] != "Heute" || p["image"] != nil {
		t.Errorf("guide programme = %v", p)
	}
	if strings.Contains(string(body), fmt.Sprintf(`"id":%d,`, h.hidden)) {
		t.Error("the hidden channel is in the guide")
	}
	code, body, _ = get("adult", paths["details"])
	if code != http.StatusOK {
		t.Fatalf("details = %d %s", code, body)
	}
	var details map[string]any
	if err := json.Unmarshal(body, &details); err != nil {
		t.Fatal(err)
	}
	actions, _ := details["actions"].(map[string]any)
	if len(actions) != 2 || actions["watch"] != true || actions["remind"] != false || details["state"] != "live" || details["mine"] != nil {
		t.Errorf("actions %v state %v mine %v", actions, details["state"], details["mine"])
	}
	for _, absent := range []string{"rating", "ageRating", "certification", "url", "iconUrl"} {
		if _, ok := details[absent]; ok {
			t.Errorf("details carry %q", absent)
		}
	}
	img, _ := details["image"].(map[string]any)
	imgURL, _ := img["url"].(string)
	if !strings.HasPrefix(imgURL, api.BasePath+"/live/images/programme/") || strings.Contains(string(body), "example.invalid") {
		t.Fatalf("image = %v (the foreign address must not reach the client)", img)
	}
	code, body, hdr := get("adult", strings.TrimPrefix(imgURL, api.BasePath))
	if code != http.StatusOK || hdr.Get("Content-Type") != "image/jpeg" || !strings.Contains(hdr.Get("Cache-Control"), "immutable") {
		t.Fatalf("image = %d %v", code, hdr)
	}
	if cfg, err := jpeg.DecodeConfig(strings.NewReader(string(body))); err != nil || cfg.Width != 320 && cfg.Width != 640 {
		t.Errorf("image config = %+v, %v", cfg, err)
	}
	if code, _, _ := get("notv", strings.TrimPrefix(imgURL, api.BasePath)); code != http.StatusNotFound {
		t.Errorf("image without the right = %d", code)
	}
	guideExec(t, h.db.Write, `INSERT INTO live_reminders (id, profile_id, account_id, remind_at, channel_id, prog_start_utc, prog_title,
		prog_title_norm, created_at, updated_at) VALUES ('01JC0000000000000000000000', 2, 2, 1, ?, ?, 'Magazin', 'magazin', 1, 1)`,
		h.b, guideNow.Add(time.Hour).UnixMilli())
	code, body, _ = get("adult", "/live/programmes/"+guideRef(h.b, guideNow.Add(time.Hour).UnixMilli(), "magazin"))
	if err := json.Unmarshal(body, &details); code != http.StatusOK || err != nil {
		t.Fatalf("upcoming = %d %s", code, body)
	}
	mine, _ := details["mine"].(map[string]any)
	if len(mine) != 1 || mine["reminderId"] != "01JC0000000000000000000000" || details["actions"].(map[string]any)["remind"] != true {
		t.Errorf("mine = %v, actions %v", mine, details["actions"])
	}
	for _, name := range []string{"search", "genre", "hostile"} {
		code, body, _ := get("adult", paths[name])
		var page struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"items"`
			Total   int `json:"total"`
			Missing int `json:"missingEpgChannels"`
		}
		if err := json.Unmarshal(body, &page); code != http.StatusOK || err != nil {
			t.Fatalf("%s = %d %s", name, code, body)
		}
		want := map[string]int{"search": 2, "genre": 1, "hostile": 0}[name]
		if page.Total != want || page.Missing != 1 {
			t.Errorf("%s = %s", name, body)
		}
	}
	code, body, _ = get("adult", paths["day"])
	if code != http.StatusOK || !strings.Contains(string(body), `"hasEpg":true`) || !strings.Contains(string(body), `"tz":"Europe/Zurich"`) {
		t.Errorf("day = %d %s", code, body)
	}
	for name, p := range map[string]string{
		"unknown ref": "/live/programmes/" + guideRef(h.a, 1, "magazin"), "bad ref": "/live/programmes/abc",
		"hidden ref": "/live/programmes/" + guideRef(h.hidden, guideNow.Add(-10*time.Minute).UnixMilli(), "magazin"),
		"hidden day": paths["hiddench"], "bad image": "/live/images/programme/0123456789abcdef/w640",
	} {
		if code, body, _ := get("adult", p); code != http.StatusNotFound {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	for name, p := range map[string]string{
		"window": fmt.Sprintf("/live/guide?from=%d&to=%d", from.UnixMilli(), from.Add(7*time.Hour).UnixMilli()),
		"tz":     fmt.Sprintf("/live/channels/%d/programmes?day=2026-11-30&tz=Nowhere", h.a),
		"short":  "/live/programmes?q=m",
	} {
		if code, body, _ := get("adult", p); code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	h.epgErr = model.ErrLiveEPGRebuilding
	if code, body, _ := get("adult", paths["guide"]); code != http.StatusServiceUnavailable || !strings.Contains(string(body), "live_epg_rebuilding") {
		t.Errorf("rebuilding = %d %s", code, body)
	}
	if code, _, _ := get("notv", paths["guide"]); code != http.StatusNotFound {
		t.Errorf("without the right while rebuilding = %d, want 404 first", code)
	}
}
