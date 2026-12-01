package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/reminder"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of live TV stage 2 (concept 28, plan of stage 2 P10) against the real
// programme guide of the fixture (contract_live_epg_fixture_test.go): the same 404 without the
// right at the nine programme and reminder operations (AK-L-266), 403 for accounts without the
// administration at the fifteen EPG operations, answers without the address of an EPG source,
// a disabled channel that never shows programme data, the overview of LA-01 with the programme
// data, a new read after a change of the guide window, and the switch liveTitles.

// liveEPGViewerOps are the nine programme and reminder operations of the viewers.
var liveEPGViewerOps = []string{"getLiveGuide", "listLiveChannelProgrammes", "getLiveProgramme", "searchLiveProgrammes",
	"getLiveProgrammeImage", "listLiveReminders", "createLiveReminder", "updateLiveReminder", "deleteLiveReminder"}

// liveEPGAdminOps returns the fifteen EPG operations of the administration (registry names with
// "Epg").
func liveEPGAdminOps() []string {
	var out []string
	for name := range liveAdminRegistry {
		if strings.Contains(name, "Epg") {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// problemWithoutInstance is the problem body without its instance (the path of the request).
func problemWithoutInstance(t *testing.T, body []byte) string {
	t.Helper()
	var p gen.Problem
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("problem %s: %v", body, err)
	}
	p.Instance = nil
	b, _ := json.Marshal(p)
	return string(b)
}

// AK-L-266 at the API: without the right every programme and reminder operation answers the same
// 404 as an unknown programme with the right, a reminder of another profile is the same 404 as
// an unknown one, and the administration's EPG operations are 403 for an account without the
// administration (the convention of the live administration, 08 3.1).
func TestLiveEPG404Matrix(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	unknown := send(t, pf.h, http.MethodGet, BasePath+"/live/programmes/"+liveProgrammeRefOf(liveChannel1, liveEPGNow, "00000000"), "p18", "", nil)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown programme: %d %s", unknown.Code, unknown.Body.String())
	}
	want := problemWithoutInstance(t, unknown.Body.Bytes())
	if len(liveEPGViewerOps) != 9 {
		t.Fatalf("%d viewer operations, want 9", len(liveEPGViewerOps))
	}
	for _, name := range liveEPGViewerOps {
		c, ok := liveProfileRegistry[name]
		if !ok {
			t.Fatalf("%s is not in the registry", name)
		}
		method := strings.Fields(c.contract)[0]
		for _, token := range []string{"p12", "p6", "pg"} {
			rec := send(t, pf.h, method, BasePath+c.path, token, c.body, nil)
			if rec.Code != http.StatusNotFound || problemWithoutInstance(t, rec.Body.Bytes()) != want {
				t.Errorf("%s as %s without the right: %d %s, want the 404 of an unknown programme %s", name, token, rec.Code,
					rec.Body.String(), want)
			}
		}
	}
	// A reminder of P18 is the same 404 for the other profiles with the right as an unknown one.
	rec := send(t, pf.h, http.MethodPost, BasePath+"/live/reminders", "p18", `{"programmeRef":"`+liveNextRef+`"}`, nil)
	var r gen.LiveReminder
	decode(t, rec, &r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	for _, token := range []string{"pg18", "pa2"} {
		for _, call := range []struct{ method, body string }{{http.MethodPatch, `{"leadMinutes":30}`}, {http.MethodDelete, ""}} {
			own := send(t, pf.h, call.method, BasePath+"/live/reminders/"+r.Id, token, call.body, nil)
			other := send(t, pf.h, call.method, BasePath+"/live/reminders/"+liveUnknownReminder, token, call.body, nil)
			if own.Code != http.StatusNotFound || problemWithoutInstance(t, own.Body.Bytes()) != problemWithoutInstance(t, other.Body.Bytes()) {
				t.Errorf("%s of the reminder of P18 as %s: %d %s, unknown %d %s", call.method, token, own.Code, own.Body.String(),
					other.Code, other.Body.String())
			}
		}
		var page gen.LiveReminderPage
		decode(t, send(t, pf.h, http.MethodGet, BasePath+"/live/reminders", token, "", nil), &page)
		if page.Total != 0 {
			t.Errorf("reminders of %s: %+v, want none", token, page)
		}
	}
	admin := liveEPGAdminOps()
	if len(admin) != 15 {
		t.Fatalf("%d EPG operations of the administration %v, want 15", len(admin), admin)
	}
	for _, name := range admin {
		c := liveAdminRegistry[name]
		method := strings.Fields(c.contract)[0]
		for _, token := range []string{"pg18", "pg"} {
			if rec := send(t, pf.h, method, BasePath+c.path, token, c.body, nil); rec.Code != http.StatusForbidden {
				t.Errorf("%s as %s (no administrator): %d %s, want 403", name, token, rec.Code, rec.Body.String())
			}
		}
	}
}

// T-28 for EPG sources: the address of a url source (with a token in the query) appears in no
// answer of the EPG operations, of the overview or of the job page; only its site is shown.
func TestLiveEPGAnswersCarryNoAddress(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	const secret = "epg-geheim-4c1d"
	body := `{"kind":"url","name":"Fiktiv-URL","url":"https://epg-fixture.invalid/pfad-` + secret + `/guide.xml.gz?token=` + secret + `"}`
	rec := send(t, pf.h, http.MethodPost, BasePath+"/admin/live/epg/sources", "p18", body, nil)
	var src gen.LiveEpgSource
	decode(t, rec, &src)
	if rec.Code != http.StatusCreated || deref(src.Site) != "https://epg-fixture.invalid" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{"/admin/live/epg/sources", fmt.Sprint("/admin/live/epg/sources/", src.Id, "/imports"),
		"/admin/live/epg/mappings", "/admin/live/epg/channels?q=fiktiv", "/admin/live/overview", "/admin/live/config",
		"/admin/job-types", "/admin/jobs?state=queued&type=livetv.epg.import&limit=50"} {
		rec := send(t, pf.h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		for _, s := range []string{secret, "pfad-", "token=", "guide.xml"} {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("%s carries %q: %s", path, s, rec.Body.String())
			}
		}
	}
	var stored string
	if err := pf.f.DB.Read.QueryRow(`SELECT url_enc FROM live_epg_sources WHERE id = ?`, src.Id).Scan(&stored); err != nil ||
		strings.Contains(stored, secret) || !strings.HasPrefix(stored, "v2:") {
		t.Errorf("stored address %q %v, want sealed", stored, err)
	}
}

// A disabled channel never shows programme data: mapped to the same EPG channel as channel 1, its
// programmes answer the same 404 as an unknown one, no reminder can be set on them, and the guide,
// the day and the search never name it.
func TestLiveEPGHiddenChannelNeverLeaks(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	xmltvID, srcID := liveEPGXMLTVID, liveEPGSource
	if _, err := pf.live.mapping.SetEPGMapping(context.Background(), liveHidden,
		model.LiveEPGMappingWrite{Mode: "manual", EPGSourceID: &srcID, XMLTVID: &xmltvID}); err != nil {
		t.Fatal(err)
	}
	ref := liveEPGRef(liveHidden, liveRunningStart, liveEPGTitle)
	unknown := problemWithoutInstance(t, send(t, pf.h, http.MethodGet, BasePath+"/live/programmes/"+
		liveProgrammeRefOf(liveChannel1, liveEPGNow, "00000000"), "p18", "", nil).Body.Bytes())
	for _, call := range []struct{ method, path, body string }{
		{http.MethodGet, "/live/programmes/" + ref, ""},
		{http.MethodGet, fmt.Sprint("/live/channels/", liveHidden, "/programmes?day=", liveEPGDay, "&tz=UTC"), ""},
		{http.MethodPost, "/live/reminders", `{"programmeRef":"` + liveEPGRef(liveHidden, liveNextStart, "Fiktiv danach") + `"}`},
	} {
		rec := send(t, pf.h, call.method, BasePath+call.path, "p18", call.body, nil)
		if rec.Code != http.StatusNotFound || problemWithoutInstance(t, rec.Body.Bytes()) != unknown {
			t.Errorf("%s %s: %d %s, want the 404 of an unknown programme", call.method, call.path, rec.Code, rec.Body.String())
		}
	}
	hidden := fmt.Sprintf(`"id":%d,`, liveHidden)
	for _, path := range []string{liveGuidePath, "/live/programmes?q=fiktiv", "/live/programmes?genre=Serie", "/live/home",
		"/live/channels?now=true"} {
		rec := send(t, pf.h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), hidden) || strings.Contains(rec.Body.String(), ref) {
			t.Errorf("%s: %d names the disabled channel: %s", path, rec.Code, rec.Body.String())
		}
	}
	// The administration sees the mapping of the disabled channel.
	var page gen.LiveEpgMappingPage
	decode(t, send(t, pf.h, http.MethodGet, BasePath+"/admin/live/epg/mappings?mode=manual", "p18", "", nil), &page)
	if page.Total != 1 || page.Items[0].ChannelId != liveHidden {
		t.Errorf("manual mappings %+v", page)
	}
}

// The overview of LA-01 with the programme data (contract 1.49.0): the number of EPG sources and
// of enabled channels without programme data, the card «Programmdaten», a failed run, the
// channels without programme data and a paused livetv.reminder.fire in «Braucht Aufmerksamkeit».
func TestLiveEPGOverview(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	read := func() gen.LiveOverview {
		var o gen.LiveOverview
		rec := send(t, pf.h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil)
		decode(t, rec, &o)
		if rec.Code != http.StatusOK {
			t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
		}
		return o
	}
	kinds := func(o gen.LiveOverview) []string {
		var out []string
		for _, a := range o.Attention {
			out = append(out, a.Kind)
		}
		slices.Sort(out)
		return out
	}
	o := read()
	if deref(o.Counts.EpgSources) != 1 || deref(o.Counts.ChannelsWithoutEpg) != 1 || !deref(o.Setup.HasEpg) || o.Epg == nil ||
		o.Epg.Sources != 1 || o.Epg.Warnings != 0 || o.Epg.AsOf == nil || o.Epg.Until == nil {
		t.Errorf("overview with the fixture source: %+v %+v %+v", o.Counts, o.Setup, o.Epg)
	}
	// Every channel of the fixture points to the loopback address, which no target confirms: the
	// source is in the list too (contract 1.50.0), with its id, its name and its number.
	// Stage 5: no location «Aufnahmen» is set up in the fixture (Z-3), storage_problem not_set_up.
	if got := kinds(o); !slices.Equal(got, []string{"channels_without_epg", "source_not_permitted", "storage_problem"}) {
		t.Errorf("attention %v, want [channels_without_epg source_not_permitted storage_problem]", got)
	}
	for _, a := range o.Attention {
		if a.Kind == "source_not_permitted" && (deref(a.SourceId) == 0 || deref(a.SourceName) == "" || deref(a.Count) == 0) {
			t.Errorf("source_not_permitted %+v, want the source and the number", a)
		}
		if a.Kind == "channels_without_epg" && deref(a.Count) != 1 {
			t.Errorf("channels_without_epg count %v, want 1 (channel 2)", a.Count)
		}
	}
	if _, err := pf.f.DB.Write.Exec(`UPDATE live_epg_sources SET state = 'failed', state_reason = 'unreachable' WHERE id = ?`,
		liveEPGSource); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, pf.h, http.MethodPost, BasePath+"/admin/job-types/"+reminder.JobFire+"/pause", "p18", "", nil); rec.Code >= 300 {
		t.Fatalf("pause %s: %d %s", reminder.JobFire, rec.Code, rec.Body.String())
	}
	o = read()
	if got := kinds(o); !slices.Equal(got, []string{"channels_without_epg", "epg_import_failed", "reminders_paused", "source_not_permitted",
		"storage_problem"}) {
		t.Errorf("attention %v", got)
	}
	for _, a := range o.Attention {
		if a.Kind == "epg_import_failed" && (deref(a.EpgSourceId) != liveEPGSource || deref(a.EpgSourceName) != "Fiktiv-XMLTV" ||
			deref(a.Code) != "unreachable") {
			t.Errorf("epg_import_failed %+v", a)
		}
	}
	if o.Epg == nil || o.Epg.Warnings != 1 {
		t.Errorf("card %+v, want one warning", o.Epg)
	}
}

// The settings of the guide are stored (09 2.6, 2.7, 9), and a change of the guide window (days
// ahead or hours back) reads every EPG source again: one import of the fixture source waits;
// another change of a setting queues none; a value out of range is 422.
func TestLiveEPGWindowChangeReimports(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	waiting := func() int {
		var n int
		if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM jobs WHERE type = 'livetv.epg.import' AND state = 'queued'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := waiting(); n != 0 {
		t.Fatalf("%d imports wait after the fixture", n)
	}
	if rec := send(t, pf.h, http.MethodPatch, BasePath+"/admin/live/config", "p18", `{"epg":{"programmeImages":false}}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("images off: %d %s", rec.Code, rec.Body.String())
	}
	if n := waiting(); n != 0 {
		t.Errorf("%d imports after a change of the images, want 0", n)
	}
	if rec := send(t, pf.h, http.MethodPatch, BasePath+"/admin/live/config", "p18", `{"epg":{"days":3,"lookbackHours":48}}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("window: %d %s", rec.Code, rec.Body.String())
	}
	if n := waiting(); n != 1 {
		t.Errorf("%d imports after a change of the window, want 1", n)
	}
	var cfg gen.LiveConfig
	decode(t, send(t, pf.h, http.MethodGet, BasePath+"/admin/live/config", "p18", "", nil), &cfg)
	if cfg.Epg.Days != 3 || cfg.Epg.LookbackHours != 48 || cfg.Epg.ProgrammeImages {
		t.Errorf("stored epg settings %+v", cfg.Epg)
	}
	for _, body := range []string{`{"epg":{"days":15}}`, `{"epg":{"lookbackHours":5}}`} {
		if rec := send(t, pf.h, http.MethodPatch, BasePath+"/admin/live/config", "p18", body, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s, want 422", body, rec.Code, rec.Body.String())
		}
	}
}

// The switch liveTitles of updateMyChannel (SM-56): a profile with the right that is not the
// primary one sets it with the channel as stored, and gets 403 primary_profile_required when it
// changes the channel; a profile without the right gets 422 liveTitles not_allowed, a session
// without a profile 422 liveTitles profile_required.
func TestLiveEPGNotifyTitles(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	channel := func(token string) gen.ChannelSetting {
		var ch gen.ChannelSettings
		decode(t, send(t, pf.h, http.MethodGet, BasePath+"/me/channels", token, "", nil), &ch)
		return ch.Channels[0] // email
	}
	stored := channel("pg18")
	events, _ := json.Marshal(stored.Events)
	same := fmt.Sprintf(`{"enabled":%t,"events":%s,"liveTitles":true}`, stored.Enabled, events)
	if rec := send(t, pf.h, http.MethodPut, BasePath+"/me/channels/email", "pg18", same, nil); rec.Code != http.StatusOK {
		t.Errorf("liveTitles of PG18 with the stored channel: %d %s", rec.Code, rec.Body.String())
	}
	var ch gen.ChannelSettings
	decode(t, send(t, pf.h, http.MethodGet, BasePath+"/me/channels", "pg18", "", nil), &ch)
	if ch.LiveTitles == nil || !ch.LiveTitles.Enabled {
		t.Errorf("liveTitles of PG18 after the change: %+v", ch.LiveTitles)
	}
	changed := fmt.Sprintf(`{"enabled":%t,"events":%s,"liveTitles":false}`, !stored.Enabled, events)
	if rec := send(t, pf.h, http.MethodPut, BasePath+"/me/channels/email", "pg18", changed, nil); rec.Code != http.StatusForbidden ||
		problemCode(t, rec) != "primary_profile_required" {
		t.Errorf("PG18 changes the channel: %d %s, want 403 primary_profile_required", rec.Code, rec.Body.String())
	}
	for _, c := range []struct{ token, code string }{{"pg", "not_allowed"}, {"none", "profile_required"}} {
		stored := channel(c.token)
		events, _ := json.Marshal(stored.Events)
		body := fmt.Sprintf(`{"enabled":%t,"events":%s,"liveTitles":true}`, stored.Enabled, events)
		rec := send(t, pf.h, http.MethodPut, BasePath+"/me/channels/email", c.token, body, nil)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"liveTitles"`) ||
			!strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("liveTitles as %s: %d %s, want 422 liveTitles %s", c.token, rec.Code, rec.Body.String(), c.code)
		}
	}
}
