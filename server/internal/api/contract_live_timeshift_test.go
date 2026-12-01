package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Contract tests of the personal timeshift of live TV, concept 28 stage 4 (contract 1.51.0): the
// shape of the additive fields (AK-L-286: every field an app reads or sends is optional,
// LiveSession.timeshift too, W-5), no operation that shares, invites or opens a buffer by an id
// (contract part of AK-L-172), the storage role timeshift only (W-6) with 404 for every other role,
// 409 sandbox for another folder in sandbox mode (W-3), 501 without the services, and the mapping
// of the stage 4 fields. The answers come from the real services as main wires them: the location
// «Timeshift» (storage.Manager) below the cache of the fixture with a test free space and a further
// mounted folder, and the pool of session buffers (contract_live_fixture_test.go).

func TestLiveTimeshiftContractShape(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	schema := func(name string) map[string]any {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if s == nil {
			t.Fatalf("schema %s missing", name)
		}
		return s
	}
	// AK-L-286: the apps read and send the new fields only from a 1.51.0 server; every one is
	// optional, so an app works with an older server and an older app with this one.
	for name, fields := range map[string][]string{"LiveSession": {"timeshift", "actions"}, "LiveHeartbeat": {"windowStart"},
		"LiveRights": {"timeshift"}, "Profile": {"canLiveTimeshift"}, "ProfileRequest": {"canLiveTimeshift"},
		"ProfileUpdate": {"canLiveTimeshift"}, "AccountLiveRights": {"timeshift"}, "AccountLiveRightsUpdate": {"timeshift"},
		"LiveIngestViewer": {"shifted"}, "LiveOverview": {"timeshiftStorage"}, "LiveConfig": {"timeshift"},
		"LiveConfigUpdate": {"timeshift"}, "LiveStorageLocation": {"reserve"}} {
		s := schema(name)
		props, _ := s["properties"].(map[string]any)
		for _, field := range fields {
			if _, ok := props[field]; !ok {
				t.Errorf("%s has no field %s", name, field)
			}
			if slices.Contains(asList(s["required"]), any(field)) {
				t.Errorf("%s.%s is required; a field of stage 4 must be optional", name, field)
			}
		}
	}
	if got := fmt.Sprint(schema("LiveSession")["required"]); got != "[id kind tune playlistUrl heartbeatSeconds state decision tracks]" {
		t.Errorf("LiveSession required %s; stage 4 adds no required field", got)
	}
	if got := fmt.Sprint(schema("LiveSeekRequest")["required"]); got != "[positionDateTime]" {
		t.Errorf("LiveSeekRequest required %s", got)
	}
	if got := fmt.Sprint(schema("LiveTimeshift")["required"]); got != "[enabled]" {
		t.Errorf("LiveTimeshift required %s", got)
	}
	// W-6: the API knows only the role timeshift; no start buffer location (E-28-10 (b)).
	// Since contract 1.52.0 also recordings (stage 5); never a start buffer location.
	if got := fmt.Sprint(schema("LiveStorageRole")["enum"]); got != "[timeshift recordings]" {
		t.Errorf("LiveStorageRole %s, want [timeshift recordings]", got)
	}
	if got := fmt.Sprint(schema("LiveSessionState")["enum"]); got != "[starting start_failed live reconnecting shifted paused recording_live recording_done]" {
		t.Errorf("LiveSessionState %s", got)
	}
	props, _ := schema("LiveHeartbeat")["properties"].(map[string]any)
	notices, _ := props["notices"].(map[string]any)
	items, _ := notices["items"].(map[string]any)
	for _, n := range []string{"timeshift_shortened", "timeshift_unavailable"} {
		if !slices.Contains(asList(items["enum"]), any(n)) {
			t.Errorf("LiveHeartbeat.notices lacks %s", n)
		}
	}
	// ADR 0009, Z-9: pause since stage 4, the record action of the instant recording since stage 5.
	props, _ = schema("LiveSessionActions")["properties"].(map[string]any)
	if len(props) != 2 || props["pause"] == nil || props["record"] == nil {
		t.Errorf("LiveSessionActions %v, want pause and record", props)
	}
	// The answers of the 7 operations: 429 for the seek (2 in 10 s), 409 sandbox where a folder is
	// probed or set (W-3), 403 AdminOnly for the administration (W-9).
	status := func(id, code string) map[string]any {
		responses, _ := ops[id]["responses"].(map[string]any)
		r, _ := responses[code].(map[string]any)
		return r
	}
	for _, code := range []string{"200", "404", "410", "422", "426", "429", "503"} {
		if status("seekLiveSession", code) == nil {
			t.Errorf("seekLiveSession has no answer %s", code)
		}
	}
	for _, id := range []string{"getLiveStorage", "listLiveStorageCandidates", "validateLiveStorageLocation", "setLiveStorageLocation",
		"updateLiveStorageLocation", "checkLiveStorageLocation", "cleanupLiveStorage"} {
		if r := status(id, "403"); r == nil || r["$ref"] != "#/components/responses/AdminOnly" {
			t.Errorf("%s 403 %v, want AdminOnly", id, r)
		}
	}
	for _, id := range []string{"validateLiveStorageLocation", "setLiveStorageLocation"} {
		if status(id, "409") == nil || status(id, "422") == nil {
			t.Errorf("%s needs 409 sandbox and 422", id)
		}
	}
	// AK-L-172 (contract part): no operation shares, invites or opens a buffer by an id; a buffer
	// is reached only through the own session and its token.
	for id, op := range ops {
		words := strings.Join(slices.Concat(nameWords(id), nameWords(fmt.Sprint(op["x-path"]))), " ")
		for _, w := range []string{"share", "invite", "buffer", "archive", "catchup"} {
			if strings.Contains(words, w) {
				t.Errorf("operation %s (%s) names %q", id, op["x-path"], w)
			}
		}
		for _, raw := range asList(op["parameters"]) {
			p, _ := raw.(map[string]any)
			if ref, ok := p["$ref"].(string); ok {
				p, _ = resolve(doc, ref).(map[string]any)
			}
			if name := strings.ToLower(fmt.Sprint(p["name"])); strings.Contains(name, "buffer") {
				t.Errorf("operation %s has the parameter %s", id, p["name"])
			}
		}
	}
}

// W-6: every role but timeshift and, since stage 5, recordings (TestLiveRecordingStorageRole) is the
// same 404 at the three operations with a role, before the service is asked; timeshift reaches the
// service.
func TestLiveTimeshiftStorageRoles(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	other := pf.live.storageOther
	for _, role := range []string{"startbuffer", "Recordings", "Timeshift", "x"} {
		var bodies []string
		for _, call := range []struct{ method, path, body string }{
			{http.MethodPost, "/admin/live/storage/" + role + "/validate", `{"path":"` + other + `"}`},
			{http.MethodPut, "/admin/live/storage/" + role, `{"path":"` + other + `"}`},
			{http.MethodPost, "/admin/live/storage/" + role + "/check", ""},
		} {
			rec := send(t, pf.h, call.method, BasePath+call.path, "p18", call.body, nil)
			if rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
				t.Errorf("%s %s: %d %s, want 404 not_found", call.method, call.path, rec.Code, rec.Body.String())
			}
			var p gen.Problem
			decode(t, rec, &p)
			p.Instance = nil
			b, _ := json.Marshal(p)
			bodies = append(bodies, string(b))
		}
		if len(slices.Compact(slices.Clone(bodies))) != 1 {
			t.Errorf("role %s: the 404 bodies differ: %v", role, bodies)
		}
	}
	var v gen.LiveStorageValidation
	rec := send(t, pf.h, http.MethodPost, BasePath+"/admin/live/storage/timeshift/validate", "p18", `{"path":"`+other+`"}`, nil)
	decode(t, rec, &v)
	if rec.Code != http.StatusOK || !v.Ok || len(v.Checks) != 6 || v.Renewal != nil {
		t.Fatalf("validate: %d %s", rec.Code, rec.Body.String())
	}
	// Rule 4: only a path of the candidates.
	rec = send(t, pf.h, http.MethodPost, BasePath+"/admin/live/storage/timeshift/validate", "p18", `{"path":"/media/filme"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not_candidate") {
		t.Errorf("validate outside the candidates: %d %s, want 422 not_candidate", rec.Code, rec.Body.String())
	}
	var loc gen.LiveStorageLocation
	rec = send(t, pf.h, http.MethodPut, BasePath+"/admin/live/storage/timeshift", "p18", `{"path":"`+other+`"}`, nil)
	decode(t, rec, &loc)
	if rec.Code != http.StatusOK || loc.Path != other || loc.Role != gen.LiveStorageRoleTimeshift || loc.Health != gen.LiveStorageHealthReady {
		t.Errorf("set: %d %s", rec.Code, rec.Body.String())
	}
	// The location in use fails the check not_same, so moving it there again is 422 (P3).
	rec = send(t, pf.h, http.MethodPut, BasePath+"/admin/live/storage/timeshift", "p18", `{"path":"`+other+`"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not_same") {
		t.Errorf("set again: %d %s, want 422 not_same", rec.Code, rec.Body.String())
	}
}

// W-3: in sandbox mode the location stays below the cache: another folder is refused with 409
// sandbox at validate and set, the folder below the cache is checked as usual.
func TestLiveTimeshiftStorageSandbox(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	// A server start in sandbox mode on the same database and folders (W-3, ADR 0057).
	free := &atomic.Int64{}
	free.Store(liveStorageFree)
	m := newLiveStorage(t, pf.f, pf.live.storageBase, free, true)
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	factory := filepath.Join(pf.live.storageBase, "cache", "live", "timeshift")
	opts := pf.opts
	opts.LiveStorage = m
	h := NewHandler(opts)
	for _, call := range []struct{ method, path string }{
		{http.MethodPost, "/admin/live/storage/timeshift/validate"},
		{http.MethodPut, "/admin/live/storage/timeshift"},
	} {
		rec := send(t, h, call.method, BasePath+call.path, "p18", `{"path":"`+pf.live.storageOther+`"}`, nil)
		if rec.Code != http.StatusConflict || problemCode(t, rec) != "sandbox" {
			t.Errorf("%s %s: %d %s, want 409 sandbox", call.method, call.path, rec.Code, rec.Body.String())
		}
	}
	var st gen.LiveStorage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil), &st)
	if len(st.Locations) != 1 || st.Locations[0].Path != factory {
		t.Errorf("sandbox moved the location: %+v", st.Locations)
	}
	if entries, err := os.ReadDir(pf.live.storageOther); err != nil || len(entries) != 0 {
		t.Errorf("sandbox wrote into the other folder: %v %v", entries, err)
	}
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/storage/timeshift/validate", "p18", `{"path":"`+factory+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("validate below the cache: %d %s", rec.Code, rec.Body.String())
	}
	var list []gen.LiveStorageCandidate
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/storage/candidates", "p18", "", nil)
	decode(t, rec, &list)
	if len(list) != 1 || list[0].Path != factory || !list[0].Current {
		t.Errorf("candidates in sandbox mode %+v", list)
	}
}

// A server without the services of stage 4 answers 501 on the seek and the storage operations.
func TestLiveTimeshiftWithoutServices(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	opts := pf.opts
	opts.LiveSeek, opts.LiveStorage = nil, nil
	h := NewHandler(opts)
	for _, call := range []struct{ method, path, token, body string }{
		{http.MethodGet, "/admin/live/storage", "p18", ""},
		{http.MethodPost, "/admin/live/storage/cleanup", "p18", ""},
		{http.MethodPatch, "/admin/live/storage/timeshift", "p18", `{"reserve":{"pct":5}}`},
		{http.MethodPost, "/live/sessions/" + liveUnknownSession + "/seek", "p18", `{"positionDateTime":1764500000000}`},
	} {
		if rec := send(t, h, call.method, BasePath+call.path, call.token, call.body, nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: %d %s, want 501", call.method, call.path, rec.Code, rec.Body.String())
		}
	}
}

// The mapping of the stage 4 fields: absent stays absent (W-5, a service before stage 4), present
// values arrive as the contract names them.
func TestLiveTimeshiftMapping(t *testing.T) {
	t.Parallel()
	js := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tune := time.UnixMilli(1764500000000)
	before := js(toLiveSession(model.LiveSession{ID: "01J9FAKE00000000000000000X", Tune: 1, State: "live"}))
	if strings.Contains(before, `"timeshift"`) || strings.Contains(before, `"actions"`) {
		t.Errorf("a session without timeshift names it: %s", before)
	}
	ls := toLiveSession(model.LiveSession{ID: "01J9FAKE00000000000000000X", Tune: 1, State: model.LiveStateShifted,
		Timeshift: &model.LiveTimeshift{Enabled: true, MaxMinutes: 60, WindowStart: tune}, Actions: &model.LiveSessionActions{Pause: true}})
	if ls.State != gen.LiveSessionStateShifted || ls.Timeshift == nil || !ls.Timeshift.Enabled || ls.Timeshift.Reason != nil ||
		deref(ls.Timeshift.WindowStart) != tune.UnixMilli() || ls.Timeshift.MaxMinutes == nil || *ls.Timeshift.MaxMinutes != 60 ||
		ls.Actions == nil || !deref(ls.Actions.Pause) {
		t.Errorf("session with timeshift %s", js(ls))
	}
	ls = toLiveSession(model.LiveSession{Timeshift: &model.LiveTimeshift{Reason: model.LiveTimeshiftNoRight}, Actions: &model.LiveSessionActions{}})
	if ls.Timeshift.Enabled || ls.Timeshift.Reason == nil || *ls.Timeshift.Reason != gen.LiveTimeshiftReasonNoRight || deref(ls.Actions.Pause) {
		t.Errorf("session without the right %s", js(ls))
	}
	hb := toLiveHeartbeat("01J9FAKE00000000000000000X", model.LiveHeartbeat{State: model.LiveStatePaused, WindowStart: tune,
		Notices: []string{model.LiveNoticeTimeshiftShortened}})
	if hb.State != gen.LiveSessionStatePaused || deref(hb.WindowStart) != tune.UnixMilli() || hb.Notices == nil ||
		(*hb.Notices)[0] != gen.LiveHeartbeatNoticesTimeshiftShortened {
		t.Errorf("heartbeat %s", js(hb))
	}
	if hb := js(toLiveHeartbeat("x", model.LiveHeartbeat{State: "live"})); strings.Contains(hb, "windowStart") {
		t.Errorf("heartbeat without a buffer %s", hb)
	}
	if c := toLiveConfig(model.LiveConfig{}); c.Timeshift != nil {
		t.Errorf("settings of a service before stage 4 name timeshift: %s", js(c))
	}
	c := toLiveConfig(model.LiveConfig{TimeshiftMaxMinutes: 120, EffectiveTimeshiftCapBytes: 50e9})
	if c.Timeshift == nil || c.Timeshift.MaxMinutes != 120 || c.Timeshift.CapBytes != 0 || deref(c.Timeshift.EffectiveCapBytes) != 50e9 {
		t.Errorf("settings %s", js(c))
	}
	minutes, capBytes := gen.LiveTimeshiftMinutes(240), int64(10e9)
	u := fromLiveConfigUpdate(gen.LiveConfigUpdate{Timeshift: &gen.LiveTimeshiftConfigUpdate{MaxMinutes: &minutes, CapBytes: &capBytes}})
	if deref(u.TimeshiftMaxMinutes) != 240 || deref(u.TimeshiftCapBytes) != 10e9 {
		t.Errorf("update %+v", u)
	}
	bytes, buffers := int64(3e9), 2
	o := toLiveOverview(model.LiveOverview{TimeshiftBytes: &bytes, TimeshiftBuffers: &buffers, TimeshiftStorage: model.LiveStorageFull})
	if o.Resources == nil || deref(o.Resources.TimeshiftBytes) != bytes || deref(o.Resources.TimeshiftBuffers) != 2 ||
		o.TimeshiftStorage == nil || *o.TimeshiftStorage != gen.LiveStorageHealthFull {
		t.Errorf("overview %s", js(o))
	}
	if o := js(toLiveOverview(model.LiveOverview{})); strings.Contains(o, "timeshift") {
		t.Errorf("overview of a service before stage 4 %s", o)
	}
	if r := toLiveRights(model.LiveRights{TV: true, Timeshift: true}); !deref(r.Timeshift) {
		t.Errorf("rights %s", js(r))
	}
	p := toProfile(model.Profile{CanLiveTV: true, CanLiveTimeshift: true, LiveCapped: []string{model.LiveCappedTimeshift}})
	if !deref(p.CanLiveTimeshift) || p.LiveCapped == nil || (*p.LiveCapped)[0] != gen.ProfileLiveCappedTimeshift {
		t.Errorf("profile %s", js(p))
	}
	in := toLiveIngest(model.LiveIngest{ViewersDetail: []model.LiveIngestViewer{{Mode: "original", Shifted: true}, {Mode: "original"}}})
	if v := *in.ViewersDetail; !deref(v[0].Shifted) || v[1].Shifted != nil {
		t.Errorf("viewers %s", js(v))
	}
}
