package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Contract tests of the reception of live TV, concept 28 stage 3 (contract 1.50.0): the shape of
// the additive fields (AK-L-286: the app fields are optional, the hold reasons only with their
// producer, ADR 0009), the header Server-Timing, the schedule operations of the catalogue and the
// switch to the next source of the stream management on the real services of the fixture, and the
// mapping of the stage 3 fields.

// kotlinKeywords are the hard keywords of Kotlin; the Android generator needs a workaround for a
// property or parameter with such a name (android/tools TrimOpenApi), so the contract avoids them.
var kotlinKeywords = []string{"as", "break", "class", "continue", "do", "else", "false", "for", "fun", "if", "in", "interface",
	"is", "null", "object", "package", "return", "super", "this", "throw", "true", "try", "typealias", "typeof", "val", "var",
	"when", "while"}

func TestLiveReceptionContractShape(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	schema := func(name string) map[string]any {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if s == nil {
			t.Fatalf("schema %s missing", name)
		}
		return s
	}
	// The apps send the new fields only when the server is 1.50.0: every one is optional.
	for name, field := range map[string]string{"LiveSessionRequest": "zapList", "LiveTuneRequest": "direction",
		"LiveHeartbeatRequest": "zapUiOpen"} {
		s := schema(name)
		props, _ := s["properties"].(map[string]any)
		if _, ok := props[field]; !ok {
			t.Errorf("%s has no field %s", name, field)
		}
		if slices.Contains(asList(s["required"]), any(field)) {
			t.Errorf("%s.%s is required; an app field of stage 3 must be optional", name, field)
		}
	}
	if got := fmt.Sprint(schema("LiveTuneRequest")["required"]); got != "[channelId]" {
		t.Errorf("LiveTuneRequest required %s, want [channelId]", got)
	}
	// ADR 0009, Z-5: the hold reasons that stage 3 produces, recording since stage 5 (contract 1.52.0).
	if got := fmt.Sprint(schema("LiveHoldReason")["enum"]); got != "[viewer permanent scheduled automatic preload check recording]" {
		t.Errorf("LiveHoldReason %s", got)
	}
	// Rule 11, E-28-02 (b): per source only the switch, no number.
	props, _ := schema("LiveSource")["properties"].(map[string]any)
	if p, _ := props["preloadEnabled"].(map[string]any); p["type"] != "boolean" {
		t.Errorf("LiveSource.preloadEnabled %v, want a boolean", p)
	}
	// 05 8.5: Server-Timing on the answers of createLiveSession and tuneLiveSession.
	for id, status := range map[string]string{"createLiveSession": "201", "tuneLiveSession": "200"} {
		responses, _ := ops[id]["responses"].(map[string]any)
		r, _ := responses[status].(map[string]any)
		headers, _ := r["headers"].(map[string]any)
		if _, ok := headers["Server-Timing"]; !ok {
			t.Errorf("%s %s has no header Server-Timing", id, status)
		}
	}
	// No further Kotlin keyword as a parameter or property name of live TV; the parameter when of
	// searchLiveProgrammes (contract 1.49.0) is the one the generator workaround renames.
	_, params, _, names := liveNames(doc, ops)
	for _, n := range slices.Concat(params, names) {
		if slices.Contains(kotlinKeywords, n) && n != "when" {
			t.Errorf("live name %q is a Kotlin keyword", n)
		}
	}
}

// The schedules of LA-09 through the handlers on the catalogue: windows as «HH:MM» with 24:00 and
// over midnight, 422 for a time outside the form, the default schedule (the one of the default
// strategy scheduled) cannot be deleted, a deleted one names the channels that fell back to the
// default.
func TestLiveReceptionSchedules(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	var list []gen.LiveSchedule
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/schedules", "p18", "", nil)
	decode(t, rec, &list)
	if rec.Code != http.StatusOK || len(list) != 0 {
		t.Fatalf("schedules of a fresh server: %d %s", rec.Code, rec.Body.String())
	}
	create := func(body string) gen.LiveSchedule {
		t.Helper()
		rec := send(t, h, http.MethodPost, BasePath+"/admin/live/schedules", "p18", body, nil)
		var sc gen.LiveSchedule
		decode(t, rec, &sc)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		return sc
	}
	evening := create(`{"name":"Fiktiv-Abends","timeZone":"Europe/Zurich","windows":[{"weekdays":[1,2,3,4,5],"from":"18:00","to":"23:30"},` +
		`{"weekdays":[6,7],"from":"22:00","to":"02:00"}]}`)
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/config", "p18",
		fmt.Sprintf(`{"reception":{"defaultStrategy":"scheduled","defaultScheduleId":%d}}`, evening.Id), nil); rec.Code != http.StatusOK {
		t.Fatalf("default schedule: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPatch, BasePath+fmt.Sprint("/admin/live/channels/", liveChannel2), "p18",
		fmt.Sprintf(`{"strategy":"scheduled","scheduleId":%d}`, evening.Id), nil); rec.Code != http.StatusOK {
		t.Fatalf("channel on the schedule: %d %s", rec.Code, rec.Body.String())
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/schedules", "p18", "", nil), &list)
	if len(list) != 1 || list[0].Id != evening.Id || !list[0].IsDefault || list[0].ChannelCount != 1 || len(list[0].Windows) != 2 ||
		list[0].Windows[0].From != "18:00" || list[0].Windows[0].To != "23:30" || list[0].Windows[1].From != "22:00" || list[0].Windows[1].To != "02:00" {
		t.Fatalf("schedules %+v", list)
	}
	sc := create(`{"name":"Fiktiv-Nacht","timeZone":"Europe/Zurich","windows":[{"weekdays":[5,6],"from":"20:00","to":"24:00"}]}`)
	if sc.Name != "Fiktiv-Nacht" || sc.TimeZone != "Europe/Zurich" || sc.IsDefault || len(sc.Windows) != 1 || sc.Windows[0].To != "24:00" ||
		!slices.Equal(sc.Windows[0].Weekdays, []int{5, 6}) {
		t.Fatalf("create %+v", sc)
	}
	for name, body := range map[string]string{
		"start at 24:00":    `{"name":"A","windows":[{"weekdays":[1],"from":"24:00","to":"01:00"}]}`,
		"end at 00:00":      `{"name":"A","windows":[{"weekdays":[1],"from":"23:00","to":"00:00"}]}`,
		"no clock":          `{"name":"A","windows":[{"weekdays":[1],"from":"8:00","to":"09:00"}]}`,
		"start is the end":  `{"name":"A","windows":[{"weekdays":[1],"from":"09:00","to":"09:00"}]}`,
		"without a window":  `{"name":"A","windows":[]}`,
		"name of another":   `{"name":"fiktiv-abends","windows":[{"weekdays":[1],"from":"08:00","to":"09:00"}]}`,
		"unknown time zone": `{"name":"A","timeZone":"Mars/Olympus","windows":[{"weekdays":[1],"from":"08:00","to":"09:00"}]}`,
		"weekday 8":         `{"name":"A","windows":[{"weekdays":[8],"from":"08:00","to":"09:00"}]}`,
	} {
		if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/schedules", "p18", body, nil); rec.Code != http.StatusUnprocessableEntity ||
			problemCode(t, rec) != "validation_failed" {
			t.Errorf("%s: %d %s, want 422 validation_failed", name, rec.Code, rec.Body.String())
		}
	}
	path := fmt.Sprint(BasePath, "/admin/live/schedules/", sc.Id)
	rec = send(t, h, http.MethodPatch, path, "p18", `{"windows":[{"weekdays":[7],"from":"23:00","to":"01:00"}]}`, nil)
	decode(t, rec, &sc)
	if rec.Code != http.StatusOK || sc.Name != "Fiktiv-Nacht" || len(sc.Windows) != 1 || sc.Windows[0].From != "23:00" || sc.Windows[0].To != "01:00" {
		t.Errorf("update: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodDelete, fmt.Sprint(BasePath, "/admin/live/schedules/", evening.Id), "p18", "", nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_conflict" || p.Reason == nil || *p.Reason != model.LiveConflictDefaultSchedule {
		t.Errorf("delete the default schedule: %d %s, want 409 default_schedule", rec.Code, rec.Body.String())
	}
	// Channel 1 on «Fiktiv-Nacht»: the delete sets it back to the default in its transaction.
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels/"+liveCh1, "p18",
		fmt.Sprintf(`{"strategy":"scheduled","scheduleId":%d}`, sc.Id), nil); rec.Code != http.StatusOK {
		t.Fatalf("channel 1 on the schedule: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodDelete, path, "p18", "", nil)
	var deleted gen.LiveScheduleDeleted
	decode(t, rec, &deleted)
	if rec.Code != http.StatusOK || deleted.ChannelsReset != 1 {
		t.Errorf("delete: %d %s, want 200 with one channel reset", rec.Code, rec.Body.String())
	}
	var ch gen.AdminLiveChannel
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels/"+liveCh1, "p18", "", nil), &ch)
	if ch.Strategy == nil || *ch.Strategy != gen.LiveChannelStrategy(model.LiveStrategyDefault) || ch.ScheduleId != nil {
		t.Errorf("channel 1 after the delete: strategy %v schedule %v, want the default", ch.Strategy, ch.ScheduleId)
	}
	if rec := send(t, h, http.MethodPatch, path, "p18", `{"name":"Weg"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("update of a deleted schedule: %d, want 404", rec.Code)
	}
}

// switchLiveIngestSource of a channel without a running receiver is 404 (the fixture's streams
// never connect; 409 no_other_source (W-2) and the switch itself run against the simulator in
// TestLiveReceptionSim); without the reception services the five operations answer 501.
func TestLiveReceptionSwitchAndWithoutServices(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	if rec := send(t, pf.h, http.MethodPost, BasePath+"/admin/live/ingests/"+liveCh1+"/next-source", "p18", "", nil); rec.Code != http.StatusNotFound ||
		problemCode(t, rec) != "not_found" {
		t.Errorf("switch without a receiver: %d %s, want 404", rec.Code, rec.Body.String())
	}
	o := pf.opts
	o.LiveSchedules, o.LiveSourceSwitch = nil, nil
	h := NewHandler(o)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/admin/live/schedules", ""},
		{http.MethodPost, "/admin/live/schedules", `{"name":"A","windows":[{"weekdays":[1],"from":"08:00","to":"09:00"}]}`},
		{http.MethodPatch, "/admin/live/schedules/1", `{"name":"A"}`},
		{http.MethodDelete, "/admin/live/schedules/1", ""},
		{http.MethodPost, "/admin/live/ingests/1/next-source", ""},
	} {
		if rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: %d, want 501", c.method, c.path, rec.Code)
		}
	}
}

// The administration (LA-05, LA-06) over HTTP: every enabled channel of the fixture points to the
// loopback address, which no target confirms. The filter status=not_permitted finds it and
// status=disturbed does not, the counts have the value, and row and detail show it.
func TestLiveAdminNotPermitted(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	get := func(path string, out any) {
		t.Helper()
		rec := send(t, pf.h, http.MethodGet, BasePath+path, "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		decode(t, rec, out)
	}
	var page, disturbed gen.AdminLiveChannelPage
	get("/admin/live/channels?status=not_permitted", &page)
	get("/admin/live/channels?status=disturbed", &disturbed)
	if len(page.Items) == 0 || len(page.Items) != page.Counts.ByStatus["not_permitted"] || len(disturbed.Items) != 0 {
		t.Fatalf("not_permitted %d, disturbed %d, counts %v", len(page.Items), len(disturbed.Items), page.Counts.ByStatus)
	}
	for _, r := range page.Items {
		if r.Status != gen.AdminLiveChannelStatusNotPermitted || deref(r.NotPermittedStreams) != r.StreamCount || r.ActiveSourceName != nil {
			t.Errorf("row %+v", r)
		}
		var d gen.AdminLiveChannel
		get(fmt.Sprintf("/admin/live/channels/%d", r.Id), &d)
		if d.Status != gen.AdminLiveChannelStatusNotPermitted || d.State != gen.LiveChannelStateNotPermitted || d.DisturbedSince != nil {
			t.Errorf("detail %s, %s, disturbed since %v", d.Status, d.State, d.DisturbedSince)
		}
	}
	// S-12: the preview names the rows of the blocked entries, absent without any.
	rows := []model.LiveLocalNotAllowed{{Network: "233.252.0.0/24", Port: 5000, Scheme: "udp", Entries: 3}}
	if got := toLiveSourceTest(model.LiveSourceTest{Result: "playlist", LocalNotAllowed: rows}).LocalNotAllowed; got == nil ||
		len(*got) != 1 || (*got)[0].Network != "233.252.0.0/24" || (*got)[0].Port != 5000 || *(*got)[0].Scheme != "udp" || (*got)[0].Entries != 3 {
		t.Errorf("localNotAllowed of a preview: %+v", got)
	}
	if got := toLiveSourceTest(model.LiveSourceTest{Result: "playlist"}).LocalNotAllowed; got != nil {
		t.Errorf("localNotAllowed without blocked entries: %+v", *got)
	}
	// S-11: the decision of source_not_permitted per source, always present.
	for _, c := range []struct {
		src  model.LiveSource
		want bool
	}{
		{model.LiveSource{Enabled: true, NotPermitted: 2, Offered: 4}, true},
		{model.LiveSource{Enabled: true, NotPermitted: 1, Offered: 3}, false},
		{model.LiveSource{Enabled: true}, false},
		{model.LiveSource{NotPermitted: 4, Offered: 4}, false},
	} {
		if got := toLiveSource(c.src).NotPermittedAttention; got == nil || *got != c.want {
			t.Errorf("notPermittedAttention of %d of %d (on: %v): %v, want %v", c.src.NotPermitted, c.src.Offered, c.src.Enabled, got, c.want)
		}
	}
	if !gen.LiveIngestState("not_permitted").Valid() || !gen.LiveDisturbanceKind("not_permitted").Valid() {
		t.Error("not_permitted is missing in LiveIngestState or LiveDisturbance.kind")
	}
}

// The partial times render as Server-Timing with fixed names and milliseconds only (rule 10).
func TestLiveServerTiming(t *testing.T) {
	t.Parallel()
	admin := model.Session{Account: model.Account{Role: model.RoleAdmin}, Profile: model.Profile{ID: 1, IsPrimary: true}}
	if got := liveServerTiming(admin, nil); got != nil {
		t.Errorf("no parts: %q, want no header", *got)
	}
	parts := []model.LiveTiming{{Name: model.LiveTimingAdmit, Duration: 1500 * time.Microsecond},
		{Name: model.LiveTimingSegment, Duration: 412 * time.Millisecond}, {Name: model.LiveTimingTotal, Duration: 414 * time.Millisecond}}
	got := liveServerTiming(admin, parts)
	if got == nil || *got != "admit;dur=1.5, segment;dur=412, total;dur=414" {
		t.Errorf("Server-Timing %v", got)
	}
	// Only for the main profile of an administrator (review of stage 3, S2); both routes with every
	// kind of profile: TestLiveReceptionServerTiming.
	for what, s := range map[string]model.Session{
		"a user":                              {Account: model.Account{Role: model.RoleUser}, Profile: model.Profile{ID: 1, IsPrimary: true}},
		"another profile of an administrator": {Account: admin.Account, Profile: model.Profile{ID: 2}},
		"an administrator without a profile":  {Account: admin.Account},
	} {
		if got := liveServerTiming(s, parts); got != nil {
			t.Errorf("Server-Timing for %s: %q", what, *got)
		}
	}
}

// The stage 3 fields pass both ways between the contract and the model: strategy and schedule of a
// channel, the bulk action set_strategy with the filter, the reception and monitoring settings
// (absent before stage 3), the deferral of a receiver and the zap list of a session.
func TestLiveReceptionMapping(t *testing.T) {
	t.Parallel()
	// «Ziel im Heimnetz nicht freigegeben»: the state of the channel, the start error, the counts
	// and the entry of «Braucht Aufmerksamkeit».
	if c := toLiveChannel(model.LiveChannel{ID: 1, State: "not_permitted"}); c.State != gen.LiveChannelStateNotPermitted {
		t.Errorf("channel state %s", c.State)
	}
	if e := toLiveStartError("live_channel_not_permitted"); e == nil || !e.Code.Valid() {
		t.Errorf("start error %+v is not in the contract", e)
	}
	blocked := 242
	ov := toLiveOverview(model.LiveOverview{NotPermitted: &blocked, Attention: []model.LiveAttention{
		{Kind: "source_not_permitted", SourceID: 3, SourceName: "Heimnetz", Count: &blocked}}})
	if deref(ov.Counts.ChannelsNotPermitted) != 242 || deref(ov.Attention[0].SourceId) != 3 || deref(ov.Attention[0].Count) != 242 {
		t.Errorf("overview %+v", ov)
	}
	if src := toLiveSource(model.LiveSource{ID: 3, NotPermitted: blocked}); deref(src.Counts.NotPermitted) != 242 {
		t.Errorf("source counts %+v", src.Counts)
	}
	scheduled, sid := gen.LiveChannelStrategy(model.LiveStrategyScheduled), int64(4)
	u := fromLiveChannelUpdate(gen.LiveChannelUpdate{Strategy: &scheduled, ScheduleId: &sid})
	if u.Strategy == nil || *u.Strategy != model.LiveStrategyScheduled || u.ScheduleID == nil || *u.ScheduleID != 4 {
		t.Errorf("channel update %+v", u)
	}
	custom := []gen.LiveStrategyFilter{"custom"}
	b, err := fromLiveBulkRequest(gen.LiveBulkRequest{Action: gen.LiveBulkRequestAction(model.LiveBulkSetStrategy),
		Filter: &gen.LiveBulkFilter{Strategy: &custom}, Value: optString(model.LiveStrategyScheduled), ScheduleId: &sid})
	if err != nil || b.Action != model.LiveBulkSetStrategy || b.ScheduleID != 4 || b.Filter == nil ||
		!slices.Equal(b.Filter.Strategies, []string{model.LiveStrategyCustom}) {
		t.Errorf("bulk %+v %v", b, err)
	}
	row := toAdminLiveChannelRow(model.AdminLiveChannelRow{ID: 1, Strategy: model.LiveStrategyScheduled, ScheduleID: 4})
	if row.Strategy == nil || *row.Strategy != scheduled || row.ScheduleId == nil || *row.ScheduleId != 4 {
		t.Errorf("row %+v", row)
	}
	if old := toLiveConfig(model.LiveConfig{GraceSeconds: 30}); old.Reception.DefaultStrategy != nil || old.Monitoring.IdleCheckHours != nil {
		t.Errorf("a config before stage 3 names the reception: %+v", old)
	}
	cfg := toLiveConfig(model.LiveConfig{DefaultStrategy: model.LiveStrategyOnDemand, Preload: true, PreloadPerDirection: 1, PreloadMax: 4,
		AutomaticKeep: 3, AutomaticFavorites: true})
	if cfg.Reception.DefaultStrategy == nil || *cfg.Reception.DefaultStrategy != gen.LiveStrategy(model.LiveStrategyOnDemand) ||
		cfg.Reception.DefaultScheduleId != nil || !*cfg.Reception.Preload || *cfg.Reception.PreloadMax != 4 || *cfg.Reception.AutomaticKeep != 3 ||
		cfg.Monitoring.IdleCheckHours == nil || *cfg.Monitoring.IdleCheckHours != 0 || *cfg.Monitoring.CheckOthers {
		t.Errorf("config %+v %+v", cfg.Reception, cfg.Monitoring)
	}
	var body gen.LiveConfigUpdate
	if err := json.Unmarshal([]byte(`{"reception":{"defaultStrategy":"permanent"},"monitoring":{"idleCheckHours":24}}`), &body); err != nil {
		t.Fatal(err)
	}
	cu := fromLiveConfigUpdate(body)
	if cu.DefaultStrategy == nil || *cu.DefaultStrategy != model.LiveStrategyPermanent || cu.IdleCheckHours == nil || *cu.IdleCheckHours != 24 {
		t.Errorf("config update %+v", cu)
	}
	since := time.UnixMilli(1_700_000_000_000)
	in := toLiveIngest(model.LiveIngest{ChannelID: 1, State: "deferred", Reasons: []string{"permanent"}, ScheduleName: "Fiktiv-Abends",
		Deferred: &model.LiveDeferral{Cause: model.LiveDeferredYielded, Since: since, Attempts: 2}})
	if in.Deferred == nil || in.Deferred.Cause != gen.LiveDeferralCause(model.LiveDeferredYielded) || in.Deferred.Since != since.UnixMilli() ||
		in.Deferred.Attempts != 2 || in.Deferred.NextAttempt != nil || in.ScheduleName == nil || *in.ScheduleName != "Fiktiv-Abends" {
		t.Errorf("ingest %+v", in)
	}
	group := int64(7)
	if z := fromLiveZapList(&gen.LiveZapList{Kind: gen.LiveZapListKindGroup, GroupId: &group}); z == nil || z.Kind != model.LiveZapGroup || z.GroupID != 7 {
		t.Errorf("zap list %+v", z)
	}
	if src := toLiveSource(model.LiveSource{ID: 1, PreloadEnabled: true, Hint: model.LiveSourceHintSingleConnection}); src.Hint == nil ||
		*src.Hint != gen.LiveSourceHint(model.LiveSourceHintSingleConnection) || src.PreloadEnabled == nil || !*src.PreloadEnabled {
		t.Errorf("source %+v", src)
	}
}
