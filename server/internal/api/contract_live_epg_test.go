package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Contract tests of the programme guide, concept 28 stage 2 (contract 1.49.0): the shape of the
// additive values (only the notification kinds stage 2 produces, Z-3), the right before the
// values (404 before 422, 08 3.1), the live problems of stage 2, the reminders through the
// handlers, the mapping of the answers and 501 without the services. The services are the real
// ones of the fixture (contract_live_epg_fixture_test.go); the registry entries are in
// contract_live_test.go.

// Only the kinds and events with a producer in stage 2 are in the contract (ADR 0009, plan Z-3):
// the three reminder kinds of the bell and the event live_reminder; the recording kinds of
// stages 5 and 6 and profile_pin_changed come with their producers.
func TestLiveEPGContractValues(t *testing.T) {
	t.Parallel()
	doc, _ := liveContract(t)
	kind := resolve(doc, "#/components/schemas/Notification").(map[string]any)["properties"].(map[string]any)["kind"].(map[string]any)
	var live []string
	for _, v := range asList(kind["enum"]) {
		if s := fmt.Sprint(v); strings.HasPrefix(s, "live_") || s == "profile_pin_changed" {
			live = append(live, s)
		}
	}
	// Since contract 1.52.0 the kinds of the recordings (stage 5, 11 11) and profile_pin_changed.
	if want := []string{"live_reminder", "live_reminder_dropped", "live_schedule_moved", "live_recording_done", "live_recording_incomplete",
		"live_recording_failed", "live_recording_rejected", "live_quota_rejected_profile", "live_schedule_unclear", "live_schedule_conflict",
		"live_recording_deleted", "live_channel_gone", "profile_pin_changed"}; !slices.Equal(live, want) {
		t.Errorf("NotificationKind live values %v, want %v", live, want)
	}
	var events []string
	for _, v := range asList(resolve(doc, "#/components/schemas/EventType").(map[string]any)["enum"]) {
		if s := fmt.Sprint(v); strings.HasPrefix(s, "live_") {
			events = append(events, s)
		}
	}
	if !slices.Equal(events, []string{"live_reminder", "live_recording_done", "live_recording_failed"}) {
		t.Errorf("EventType live values %v, want [live_reminder live_recording_done live_recording_failed]", events)
	}
	upload := resolve(doc, "#/paths/~1admin~1live~1uploads~1{kind}/put").(map[string]any)
	param := asList(upload["parameters"])[0].(map[string]any)
	if got := fmt.Sprint(param["schema"].(map[string]any)["enum"]); got != "[m3u xmltv]" {
		t.Errorf("uploadLiveFile kind %s, want [m3u xmltv]", got)
	}
	// Programmes carry no age rating and the viewers' programme operations no age filter
	// (E-28-28 (A), LTV-015).
	for _, name := range []string{"LiveProgramme", "LiveProgrammeBrief", "LiveProgrammeCard"} {
		for _, p := range propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0) {
			if slices.ContainsFunc(nameWords(p), func(w string) bool { return w == "rating" || w == "age" || w == "fsk" || w == "parental" }) {
				t.Errorf("%s has the field %q (no age rating on programmes)", name, p)
			}
		}
	}
}

// Without the right every programme and reminder operation answers the same 404, also for a
// value the contract refuses (the right comes before the values, 08 3.1); with the right the same
// values are 422.
func TestLiveEPGRightBeforeValues(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	from := liveEPGNow.UnixMilli()
	for _, call := range []struct{ method, path, body string }{
		{http.MethodGet, fmt.Sprintf("/live/guide?from=%d&to=%d", from, from+7*int64(time.Hour/time.Millisecond)), ""},
		{http.MethodGet, fmt.Sprintf("/live/guide?from=%d&to=%d", from, from), ""},
		{http.MethodGet, "/live/programmes?q=x", ""},
		{http.MethodGet, "/live/programmes", ""},
		{http.MethodGet, "/live/channels/" + liveCh1 + "/programmes?day=" + liveEPGDay + "&tz=%20", ""},
		{http.MethodGet, "/live/reminders?limit=201", ""},
		{http.MethodPost, "/live/reminders", `{"programmeRef":"` + liveNextRef + `","leadMinutes":10}`},
	} {
		for _, token := range []string{"p12", "pg"} {
			if rec := send(t, pf.h, call.method, BasePath+call.path, token, call.body, nil); rec.Code != http.StatusNotFound ||
				problemCode(t, rec) != "not_found" {
				t.Errorf("%s %s as %s: %d %s, want 404 not_found", call.method, call.path, token, rec.Code, rec.Body.String())
			}
		}
		if rec := send(t, pf.h, call.method, BasePath+call.path, "p18", call.body, nil); rec.Code != http.StatusUnprocessableEntity ||
			problemCode(t, rec) != "validation_failed" {
			t.Errorf("%s %s with the right: %d %s, want 422 validation_failed", call.method, call.path, rec.Code, rec.Body.String())
		}
	}
	// An invisible channel and an unknown programme are the same 404 as no right.
	for _, path := range []string{"/live/channels/" + fmt.Sprint(liveHidden) + "/programmes?day=" + liveEPGDay + "&tz=UTC",
		"/live/programmes/" + liveProgrammeRefOf(liveChannel1, liveEPGNow, "00000000"), "/live/images/programme/ffffffffffffffff/w640",
		"/live/images/programme/" + liveEPGImageKey + "/w99", "/live/images/programme/NOT-A-KEY/w640"} {
		if rec := send(t, pf.h, http.MethodGet, BasePath+path, "p18", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s, want 404", path, rec.Code, rec.Body.String())
		}
	}
}

// The reminders of a profile through the handlers: created once (201), the same programme again
// is the open one (200), a past programme 422 live_programme_past, a reminder of another profile
// the same 404 as an unknown one (AK-L-266), delete 204 and then 404.
func TestLiveEPGReminders(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	body := `{"programmeRef":"` + liveNextRef + `"}`
	rec := send(t, h, http.MethodPost, BasePath+"/live/reminders", "p18", body, nil)
	var r gen.LiveReminder
	decode(t, rec, &r)
	if rec.Code != http.StatusCreated || r.LeadMinutes != 5 || r.State != gen.LiveReminderStatePlanned || r.Programme.Ref != liveNextRef ||
		r.Channel.Id != liveChannel1 || r.RemindAt != liveNextStart.Add(-5*time.Minute).UnixMilli() {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	again := send(t, h, http.MethodPost, BasePath+"/live/reminders", "p18", body, nil)
	var r2 gen.LiveReminder
	decode(t, again, &r2)
	if again.Code != http.StatusOK || r2.Id != r.Id {
		t.Errorf("create again: %d %s, want 200 with %s", again.Code, again.Body.String(), r.Id)
	}
	past := send(t, h, http.MethodPost, BasePath+"/live/reminders", "p18", `{"programmeRef":"`+livePastRef+`"}`, nil)
	if past.Code != http.StatusUnprocessableEntity || problemCode(t, past) != "live_programme_past" {
		t.Errorf("past programme: %d %s", past.Code, past.Body.String())
	}
	var page gen.LiveReminderPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/reminders", "p18", "", nil), &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Id != r.Id {
		t.Errorf("list: %+v", page)
	}
	one := BasePath + "/live/reminders/" + r.Id
	foreign := send(t, h, http.MethodPatch, one, "pg18", `{"leadMinutes":30}`, nil)
	unknown := send(t, h, http.MethodPatch, BasePath+"/live/reminders/"+liveUnknownReminder, "pg18", `{"leadMinutes":30}`, nil)
	if foreign.Code != http.StatusNotFound || unknown.Code != http.StatusNotFound || problemCode(t, foreign) != problemCode(t, unknown) {
		t.Errorf("reminder of another profile: %d %s, unknown %d %s", foreign.Code, foreign.Body.String(), unknown.Code, unknown.Body.String())
	}
	if rec := send(t, h, http.MethodPatch, one, "p18", `{"leadMinutes":7}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("lead 7: %d, want 422", rec.Code)
	}
	upd := send(t, h, http.MethodPatch, one, "p18", `{"leadMinutes":30}`, nil)
	decode(t, upd, &r2)
	if upd.Code != http.StatusOK || r2.LeadMinutes != 30 {
		t.Errorf("update: %d %s", upd.Code, upd.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, one, "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete by another profile: %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodDelete, one, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, one, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", rec.Code)
	}
}

// The answers of the programme operations: the details with the server's decisions and the image
// through the server, the guide with a channel without data, the day with its gap, the search, the
// image itself; no answer names a host outside the server.
func TestLiveEPGProgrammeAnswers(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	rec := send(t, h, http.MethodGet, BasePath+"/live/programmes/"+liveRunningRef, "p18", "", nil)
	var p gen.LiveProgramme
	decode(t, rec, &p)
	if rec.Code != http.StatusOK || p.Ref != liveRunningRef || p.Title != liveEPGTitle || p.State != gen.LiveProgrammeStateLive ||
		!p.Actions.Watch || p.Actions.Remind || p.Image == nil || p.Image.Url != BasePath+"/live/images/programme/"+liveEPGImageKey+"/w640" ||
		p.Episode == nil || deref(p.Episode.Season) != 1 || p.EpgAsOf == nil {
		t.Errorf("programme: %d %s", rec.Code, rec.Body.String())
	}
	img := send(t, h, http.MethodGet, p.Image.Url, "p18", "", nil)
	if img.Code != http.StatusOK || img.Header().Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(img.Body.Bytes(), []byte{0xff, 0xd8, 0xff}) ||
		!strings.Contains(img.Header().Get("Cache-Control"), "immutable") || img.Header().Get("Vary") != "Accept" {
		t.Errorf("image: %d %v", img.Code, img.Header())
	}
	var g gen.LiveGuide
	rec = send(t, h, http.MethodGet, BasePath+liveGuidePath, "p18", "", nil)
	decode(t, rec, &g)
	if rec.Code != http.StatusOK || g.Total != 2 || len(g.Rows) != 2 || len(g.Rows[0].Programmes) != 2 || len(g.Rows[1].Programmes) != 0 ||
		g.Rows[1].Programmes == nil || g.Rows[0].Channel.HasEpg == nil || !*g.Rows[0].Channel.HasEpg {
		t.Errorf("guide: %d %s", rec.Code, rec.Body.String())
	}
	var d gen.LiveDayProgramme
	rec = send(t, h, http.MethodGet, BasePath+"/live/channels/"+liveCh1+"/programmes?day="+liveEPGDay+"&tz=Europe%2FZurich", "p18", "", nil)
	decode(t, rec, &d)
	// The day of the running programme holds it; between the past programme and it lies a gap of
	// three hours when both start on that day.
	running, gap := false, false
	for _, e := range d.Entries {
		running = running || (e.Programme != nil && e.Programme.Ref == liveRunningRef)
		gap = gap || (e.Programme == nil && e.GapFrom != nil && e.GapTo != nil)
	}
	sameDay := livePastStart.In(liveZurich()).Format(time.DateOnly) == liveEPGDay
	if rec.Code != http.StatusOK || !d.HasEpg || d.Tz != "Europe/Zurich" || d.Day.Format(time.DateOnly) != liveEPGDay || !running ||
		(sameDay && !gap) {
		t.Errorf("day: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/channels/"+liveCh1+"/programmes?day="+liveEPGDay+"&tz=Mars%2FOlympus", "p18", "", nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown time zone: %d %s", rec.Code, rec.Body.String())
	}
	var sp gen.LiveProgrammeSearchPage
	rec = send(t, h, http.MethodGet, BasePath+"/live/programmes?q=fiktivs", "p18", "", nil)
	decode(t, rec, &sp)
	if rec.Code != http.StatusOK || sp.Total != 1 || sp.Items[0].Ref != liveRunningRef || sp.Items[0].Channel.Id != liveChannel1 ||
		sp.MissingEpgChannels != 1 || len(sp.Genres) != 1 {
		t.Errorf("search: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/programmes?genre=Serie", "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("by genre: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/programmes?q=Fi&offset=100", "p18", "", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("offset beyond 100 hits: %d", rec.Code)
	}
}

// The additive fields of stage 2 on operations of earlier stages: hasEpg on every channel and
// the rows of the start page (absent without programme data), liveTitles in getMyChannels only
// with an active profile that has the right, epg in the live settings.
func TestLiveEPGAdditiveFields(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	var page gen.LiveChannelPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/channels?now=true", "p18", "", nil), &page)
	for _, c := range page.Items {
		if c.HasEpg == nil {
			t.Errorf("channel %d without hasEpg", c.Id)
		}
	}
	var home gen.LiveHome
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/home", "p18", "", nil), &home)
	if home.EpgAvailable == nil || (!*home.EpgAvailable && (home.Now != nil || home.Soon != nil || home.Genres != nil)) {
		t.Errorf("home: %+v", home)
	}
	var ch gen.ChannelSettings
	decode(t, send(t, h, http.MethodGet, BasePath+"/me/channels", "p18", "", nil), &ch)
	if ch.LiveTitles == nil || ch.LiveTitles.Enabled {
		t.Errorf("channels of P18: liveTitles %+v, want present and off", ch.LiveTitles)
	}
	ch = gen.ChannelSettings{}
	decode(t, send(t, h, http.MethodGet, BasePath+"/me/channels", "p12", "", nil), &ch)
	if ch.LiveTitles != nil {
		t.Errorf("channels of P12 without the right: liveTitles %+v, want absent", ch.LiveTitles)
	}
	var cfg gen.LiveConfig
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/config", "p18", "", nil)
	decode(t, rec, &cfg)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"epg":{`) {
		t.Errorf("live config: %d %s", rec.Code, rec.Body.String())
	}
	// The EPG answers carry no address of a source (T-28).
	for _, path := range []string{"/admin/live/epg/sources", "/admin/live/epg/mappings", "/admin/live/epg/channels?q=fiktiv"} {
		rec := send(t, h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "http") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

// The live problems of stage 2 map to their status and code (08 3.1).
func TestLiveEPGProblemMapping(t *testing.T) {
	t.Parallel()
	p := problems{log: vistest.Logger()}
	for _, c := range []struct {
		err    error
		status int
		code   string
		retry  string
	}{
		{model.ErrLiveNoEPG, http.StatusUnprocessableEntity, "live_no_epg", ""},
		{fmt.Errorf("reminder: %w", model.ErrLiveProgrammePast), http.StatusUnprocessableEntity, "live_programme_past", ""},
		{model.ErrLiveEPGRebuilding, http.StatusServiceUnavailable, "live_epg_rebuilding", "30"},
		{&model.LiveConflictError{Reason: model.LiveConflictNotHeld}, http.StatusConflict, "live_conflict", ""},
	} {
		rec := httptest.NewRecorder()
		p.mapLiveError(rec, httptest.NewRequest(http.MethodGet, BasePath+"/live/guide", nil), c.err)
		var body gen.Problem
		decode(t, rec, &body)
		if rec.Code != c.status || body.Code != c.code || rec.Header().Get("Retry-After") != c.retry {
			t.Errorf("%v: %d %s Retry-After %q", c.err, rec.Code, body.Code, rec.Header().Get("Retry-After"))
		}
	}
}

// The mappings of the additive request and answer fields: take.epg of a merge, the live block of
// an inbox entry, the body limit of an XMLTV upload.
func TestLiveEPGMappings(t *testing.T) {
	t.Parallel()
	epg := int64(7)
	if got := fromLiveMergeRequest(gen.LiveMergeRequest{KeepId: 1, MergeIds: []int64{2}, Take: &struct {
		CountryLanguageCategories *int64 `json:"countryLanguageCategories,omitempty"`
		Epg                       *int64 `json:"epg,omitempty"`
		Logo                      *int64 `json:"logo,omitempty"`
		Name                      *int64 `json:"name,omitempty"`
		Number                    *int64 `json:"number,omitempty"`
	}{Epg: &epg}}); got.TakeEPG != 7 {
		t.Errorf("take.epg: %+v", got)
	}
	if toNotificationLive(nil) != nil {
		t.Error("an entry without live has a live block")
	}
	lead, at := 5, time.UnixMilli(1_800_000_000_000)
	l := toNotificationLive(&model.NotificationLive{Ref: liveUnknownReminder, Title: "Fiktiv", ChannelID: 1, ChannelName: "Fiktiv Eins",
		At: at, LeadMinutes: &lead, Reason: "moved", PreviousAt: at.Add(-time.Hour)})
	if l.Ref != liveUnknownReminder || deref(l.Title) != "Fiktiv" || deref(l.At) != at.UnixMilli() || l.LeadMinutes == nil ||
		*l.LeadMinutes != 5 || deref(l.PreviousAt) != at.Add(-time.Hour).UnixMilli() || deref(l.Reason) != "moved" {
		t.Errorf("live block %+v", l)
	}
	if got := bodyLimit(http.MethodPut + " " + BasePath + "/admin/live/uploads/xmltv"); got != MaxLiveXMLTVUploadBodyBytes {
		t.Errorf("xmltv upload limit %d, want %d", got, MaxLiveXMLTVUploadBodyBytes)
	}
	if got := bodyLimit(http.MethodPut + " " + BasePath + "/admin/live/uploads/m3u"); got != MaxLiveUploadBodyBytes {
		t.Errorf("m3u upload limit %d, want %d", got, MaxLiveUploadBodyBytes)
	}
}

// Without the services of stage 2 their operations answer 501 and getMyChannels leaves
// liveTitles out.
func TestLiveEPGWithoutServices(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	o := pf.opts
	o.LiveProgrammes, o.LiveReminders, o.LiveNotifyTitle, o.LiveEPGSources, o.LiveEPGMappings = nil, nil, nil, nil, nil
	h := NewHandler(o)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, liveGuidePath, ""},
		{http.MethodGet, "/live/programmes/" + liveRunningRef, ""},
		{http.MethodGet, "/live/images/programme/" + liveEPGImageKey + "/w640", ""},
		{http.MethodGet, "/live/reminders", ""},
		{http.MethodGet, "/admin/live/epg/sources", ""},
		{http.MethodGet, "/admin/live/epg/mappings", ""},
	} {
		if rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: %d %s, want 501", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	var ch gen.ChannelSettings
	decode(t, send(t, h, http.MethodGet, BasePath+"/me/channels", "p18", "", nil), &ch)
	if ch.LiveTitles != nil {
		t.Errorf("liveTitles without the service: %+v", ch.LiveTitles)
	}
}
