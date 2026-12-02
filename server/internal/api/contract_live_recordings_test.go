package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/storage"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Contract tests of the recordings of live TV, concept 28 stage 5 (contract 1.52.0, 08 2.4, 2.10 to
// 2.12, 3.5): the registry entries of the 13 new operations (merged into the live registries and
// into accountRegistry, so TestContractCoversEveryOperation and the access tests cover them), the
// shape of the contract (AK-L-286 only additive, AK-L-173 no operation that shares, publishes or
// assigns a recording, nothing of stage 6, Z-1, X-1), x-visibility and x-clients (rule 7), and the
// handlers against the real services of the fixture (dvr.Service, storage.Recordings; wired as in
// main by wireRecordings): the same 404 without the right and for a foreign row, A-12, the
// idempotent create (contract part of AK-L-330), the problems 409, 422, 503 and 507, the role
// recordings of the storage, the orphan files and the update guard. The fixture streams never
// connect, so a recording that runs is the work of TestLiveRecordingsSim (tag livetest).

func init() {
	// Only into the general registries: the cross tests of live_cross_test.go assume «no right, no
	// answer», which A-12 breaks on purpose for LS-14; package P12 adds the cross tests of stage 5.
	maps.Copy(profileRegistry, liveRecordingProfileRegistry)
	maps.Copy(adminRegistry, liveRecordingAdminRegistry)
	accountRegistry["getProfileLiveUsage"] = accountCall{contract: "GET /profiles/{id}/live-usage", path: "/profiles/{profile}/live-usage",
		want: map[string]int{"primary": http.StatusOK, "none": http.StatusForbidden, "guest": http.StatusOK}}
}

// liveRecUnknown is a well-formed recording id that no row has.
const liveRecUnknown = "01JFAKEREC9999999999999999"

// liveRecordAllowed reports whether a profile of the fixture has the right «Aufnahmen» as package
// auth loads it from the database (07 4.2).
func liveRecordAllowed(f *vistest.Fixture, p model.Profile) bool {
	var aTV, pTV, aRec, pRec bool
	err := f.DB.Read.QueryRow(`SELECT a.can_live_tv, p.can_live_tv, a.can_live_record, p.can_live_record FROM profiles p
		JOIN accounts a ON a.id = p.account_id WHERE p.id = ?`, p.ID).Scan(&aTV, &pTV, &aRec, &pRec)
	return err == nil && model.LiveRecordOf(aTV, pTV, aRec, pRec)
}

// liveProfileRecordingsAllowed reports whether a profile is the primary profile of an account with
// another profile with an age limit (LS-14).
func liveProfileRecordingsAllowed(f *vistest.Fixture, p model.Profile) bool {
	var n int
	err := f.DB.Read.QueryRow(`SELECT count(*) FROM profiles me JOIN profiles o ON o.account_id = me.account_id AND o.id <> me.id
		JOIN accounts a ON a.id = me.account_id WHERE me.id = ? AND me.is_default = 1 AND min(o.max_rating, a.max_rating) < 18`, p.ID).Scan(&n)
	return err == nil && n > 0
}

func liveRecStatus(code int) func(*vistest.Fixture, model.Profile) int {
	return func(f *vistest.Fixture, p model.Profile) int {
		if liveRecordAllowed(f, p) {
			return code
		}
		return http.StatusNotFound
	}
}

// liveRecordingProfileRegistry covers the scoped operations of stage 5. Calls that would change a
// row use an unknown id or programme (404 for everybody); the reading ones answer 200 with the
// right «Aufnahmen» and 404 without it; LS-14 answers the primary profiles with a profile with an
// age limit. TestLiveRecordingFlow walks the rows.
var liveRecordingProfileRegistry = map[string]profileCall{
	"listLiveRecordings": {contract: "GET /live/recordings", path: "/live/recordings?view=library&state=completed&kind=manual&sort=newest&limit=20",
		want: liveRecStatus(http.StatusOK)},
	"getLiveRecordingUsage": {contract: "GET /live/recordings/usage", path: "/live/recordings/usage", want: liveRecStatus(http.StatusOK)},
	"previewLiveRecording": {contract: "POST /live/recordings/preview", path: "/live/recordings/preview",
		body: `{"kind":"single","programmeRef":"` + liveNextRef + `"}`, want: liveRecStatus(http.StatusOK)},
	"createLiveRecording": {contract: "POST /live/recordings", path: "/live/recordings",
		body: `{"kind":"single","programmeRef":"9-1893456000000-00000000"}`, want: radioStatus(http.StatusNotFound)},
	"deleteLiveRecordings": {contract: "POST /live/recordings/delete", path: "/live/recordings/delete", body: `{"ids":["` + liveRecUnknown + `"]}`,
		want: func(f *vistest.Fixture, p model.Profile) int {
			if liveRecordAllowed(f, p) || liveProfileRecordingsAllowed(f, p) { // A-12: LS-14 deletes too
				return http.StatusOK
			}
			return http.StatusNotFound
		}},
	"getLiveRecording": {contract: "GET /live/recordings/{recordingId}", path: "/live/recordings/" + liveRecUnknown,
		want: radioStatus(http.StatusNotFound)},
	"updateLiveRecording": {contract: "PATCH /live/recordings/{recordingId}", path: "/live/recordings/" + liveRecUnknown, body: `{"keep":true}`,
		want: radioStatus(http.StatusNotFound)},
	"deleteLiveRecording": {contract: "DELETE /live/recordings/{recordingId}", path: "/live/recordings/" + liveRecUnknown,
		want: radioStatus(http.StatusNotFound)},
	"stopLiveRecording": {contract: "POST /live/recordings/{recordingId}/stop", path: "/live/recordings/" + liveRecUnknown + "/stop",
		want: radioStatus(http.StatusNotFound)},
	"listLiveRecordingWarnings": {contract: "GET /live/warnings", path: "/live/warnings", want: liveRecStatus(http.StatusOK)},
	"listProfileLiveRecordings": {contract: "GET /live/profile-recordings", path: "/live/profile-recordings?limit=10",
		want: func(f *vistest.Fixture, p model.Profile) int {
			if liveProfileRecordingsAllowed(f, p) {
				return http.StatusOK
			}
			return http.StatusNotFound
		}},
}

// liveRecordingAdminRegistry: the orphan files without a location «Aufnahmen» (409 no_location,
// nothing is deleted).
var liveRecordingAdminRegistry = map[string]adminCall{
	"deleteLiveOrphanRecordingFiles": {contract: "DELETE /admin/live/storage/orphans", path: "/admin/live/storage/orphans?confirm=99",
		ownerStatus: http.StatusConflict},
}

// The 13 operations of stage 5 with their visibility (08 2.4, 2.10, 2.11; rule 7).
var liveRecordingOps = map[string]string{
	"listLiveRecordings": "scoped", "getLiveRecordingUsage": "scoped", "previewLiveRecording": "scoped", "createLiveRecording": "scoped",
	"getLiveRecording": "scoped", "updateLiveRecording": "scoped", "stopLiveRecording": "scoped", "deleteLiveRecording": "scoped",
	"deleteLiveRecordings": "scoped", "listLiveRecordingWarnings": "scoped", "listProfileLiveRecordings": "scoped",
	"getProfileLiveUsage": "account", "deleteLiveOrphanRecordingFiles": "admin",
}

func TestLiveRecordingContractShape(t *testing.T) {
	t.Parallel()
	doc, _ := liveContract(t)
	all := map[string]map[string]any{}
	for path, item := range doc["paths"].(map[string]any) {
		for method, raw := range item.(map[string]any) {
			op, ok := raw.(map[string]any)
			if !ok || op["operationId"] == nil {
				continue
			}
			op["x-path"], op["x-method"] = path, method
			all[fmt.Sprint(op["operationId"])] = op
		}
	}
	// Rule 7, ADR 0040: x-visibility and x-clients of every new operation; 426 where apps call.
	for id, vis := range liveRecordingOps {
		op := all[id]
		if op == nil {
			t.Errorf("operation %s missing", id)
			continue
		}
		responses, _ := op["responses"].(map[string]any)
		_, has426 := responses["426"]
		clients := clientList(op)
		switch {
		case fmt.Sprint(op["x-visibility"]) != vis:
			t.Errorf("%s: x-visibility %v, want %s", id, op["x-visibility"], vis)
		case vis == "admin" && (op["x-clients"] != nil || responses["403"].(map[string]any)["$ref"] != "#/components/responses/AdminOnly"):
			t.Errorf("%s: admin needs no x-clients and 403 AdminOnly", id)
		case vis != "admin" && (!slices.Equal(clients, []string{clientApp, clientTV}) || !has426):
			t.Errorf("%s: x-clients %v, 426 %v; want [app tv] and 426", id, clients, has426)
		}
	}
	// Contract part of AK-L-330: the same create again answers 200 with the existing row; the instant
	// recording alone is refused (507, 503).
	responses := all["createLiveRecording"]["responses"].(map[string]any)
	for _, code := range []string{"200", "201", "404", "422", "503", "507"} {
		if responses[code] == nil {
			t.Errorf("createLiveRecording has no answer %s", code)
		}
	}
	for id, code := range map[string]string{"deleteLiveRecording": "409", "updateLiveRecording": "409", "stopLiveRecording": "409",
		"deleteLiveOrphanRecordingFiles": "409"} {
		if all[id]["responses"].(map[string]any)[code] == nil {
			t.Errorf("%s has no answer %s", id, code)
		}
	}
	// AK-L-173: no operation shares, publishes, invites, assigns or moves a recording, none takes it
	// into the library or offers it for download (E-28-62), no catch-up or archive (rule 11).
	for id, op := range all {
		words := strings.Join(slices.Concat(nameWords(id), nameWords(fmt.Sprint(op["x-path"]))), " ")
		if !strings.Contains(words, "recording") {
			continue
		}
		for _, w := range []string{"share", "publish", "invite", "assign", "transfer", "move", "library", "download", "offline", "archive",
			"catchup", "export"} {
			if strings.Contains(words, w) {
				t.Errorf("operation %s (%s) names %q", id, op["x-path"], w)
			}
		}
	}
	schema := func(name string) map[string]any {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if s == nil {
			t.Fatalf("schema %s missing", name)
		}
		return s
	}
	// Since contract 1.53.0 the parts of stage 6 are there (18 4.9, the rule fields and values of
	// the recordings); X-1 of stage 5 stays: no fixed minutes, no rerun flag of a recording.
	var names []string
	for _, n := range []string{"LiveRecordingBrief", "LiveRecording", "LiveRecordingCreate", "LiveRecordingUpdate", "LiveRecordingPage",
		"LiveRecordingRetention", "LiveProgramme", "LiveProfileRecordings", "LiveRecordingPreview"} {
		names = append(names, propertyNames(doc, schema(n), 0)...)
	}
	for _, forbidden := range []string{"minutes", "isRerun"} {
		if slices.Contains(names, forbidden) {
			t.Errorf("a recording schema has the field %s (X-1)", forbidden)
		}
	}
	for _, since153 := range []string{"ruleId", "ruleKind", "ruleName", "episodeReliable", "series", "rules", "recordSeries", "keepLast"} {
		if !slices.Contains(names, since153) {
			t.Errorf("the recording schemas lack the field %s of contract 1.53.0", since153)
		}
	}
	enums := fmt.Sprint(schema("LiveRecordingKind")["enum"], schema("LiveRecordingRetention")["properties"].(map[string]any)["mode"],
		schema("LiveRecordingBrief")["properties"].(map[string]any)["cancelReason"], schema("LiveRecordingCreate")["properties"].(map[string]any)["until"])
	hasValue := func(v string) bool {
		return strings.Contains(enums, " "+v+" ") || strings.Contains(enums, "["+v+" ") || strings.Contains(enums, " "+v+"]")
	}
	for _, v := range []string{"rule", "keep_last", "skipped", "merged"} {
		if !hasValue(v) {
			t.Errorf("value %s of contract 1.53.0 (merged: 1.52.0) missing in %s", v, enums)
		}
	}
	if hasValue("minutes") {
		t.Errorf("until has the value minutes (X-1): %s", enums)
	}
	params := map[string][]string{}
	for _, id := range []string{"listLiveRecordings", "deleteLiveRecording"} {
		for _, raw := range asList(all[id]["parameters"]) {
			if p, _ := raw.(map[string]any); p["name"] != nil {
				params[id] = append(params[id], fmt.Sprint(p["name"]))
			}
		}
	}
	if !slices.Contains(params["listLiveRecordings"], "ruleId") || !slices.Contains(params["deleteLiveRecording"], "skip") {
		t.Errorf("parameters %v; want ruleId on listLiveRecordings and skip on deleteLiveRecording (contract 1.53.0)", params)
	}
	if slices.Contains(params["listLiveRecordings"], "series") {
		t.Error("listLiveRecordings has a parameter series; the stack is ruleId (LS-08 ?series= is the route of the client)")
	}
	// AK-L-286: every new field an app reads or sends is optional; no required field changes.
	for name, fields := range map[string][]string{"LiveSession": {"recording", "outOfStreamTracks"}, "LiveSessionRequest": {"recordingId"},
		"LiveHeartbeatRequest": {"positionMs"}, "LiveSessionActions": {"record"}, "LiveRights": {"recordings", "profileRecordings"},
		"Profile": {"canLiveRecord"}, "ProfileRequest": {"canLiveRecord"}, "ProfileUpdate": {"canLiveRecord"},
		"LiveHome": {"counts"}, "AccountLiveRights": {"recordings", "quotaBytes", "usedBytes", "recordingsCount", "overQuota"},
		"AccountLiveRightsUpdate": {"recordings", "quotaBytes"}, "NotificationLive": {"profileName"}} {
		s := schema(name)
		props, _ := s["properties"].(map[string]any)
		for _, field := range fields {
			if _, ok := props[field]; !ok {
				t.Errorf("%s has no field %s", name, field)
			}
			if slices.Contains(asList(s["required"]), any(field)) {
				t.Errorf("%s.%s is required; a field of stage 5 must be optional", name, field)
			}
		}
	}
	if got := fmt.Sprint(schema("LiveSession")["required"]); got != "[id kind tune playlistUrl heartbeatSeconds state decision tracks]" {
		t.Errorf("LiveSession required %s; stage 5 adds no required field", got)
	}
	progActions := schema("LiveProgramme")["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)["actions"].(map[string]any)
	if got := fmt.Sprint(progActions["required"]); got != "[watch remind]" {
		t.Errorf("LiveProgramme.actions required %s, want [watch remind] (record is optional)", got)
	}
	// RD-06, SM-45: a receiver names recordings as a number only, never with account or profile.
	ingest, _ := schema("LiveIngest")["properties"].(map[string]any)
	if r, _ := ingest["recordings"].(map[string]any); r["minimum"] != 2 {
		t.Errorf("LiveIngest.recordings %v, want minimum 2", r)
	}
	for _, n := range propertyNames(doc, schema("LiveStorageAccount"), 0) {
		if strings.Contains(strings.ToLower(n), "profile") || strings.Contains(strings.ToLower(n), "title") ||
			strings.Contains(strings.ToLower(n), "channel") {
			t.Errorf("LiveStorageAccount names %s (07 5.1)", n)
		}
	}
}

// recordingFixture is the profile fixture with the right «Aufnahmen» for P18 and PA2, as the factory
// setting gives it to an administrator without an age limit.
func recordingFixture(t *testing.T) (profileFixture, http.Handler) {
	t.Helper()
	pf := liveFixture(t)
	for _, q := range []string{`UPDATE accounts SET can_live_record = 1 WHERE id IN (?, ?)`, `UPDATE profiles SET can_live_record = 1 WHERE id IN (?, ?)`} {
		args := []any{pf.f.Account.ID, pf.f.Admin2.ID}
		if strings.Contains(q, "profiles") {
			args = []any{pf.f.P18.ID, pf.f.PA2.ID}
		}
		if _, err := pf.f.DB.Write.ExecContext(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	return pf, pf.h
}

// seedRecording stores a manual recording of a profile on channel 1 (state, bytes, start in the
// future for an appointment, in the past otherwise) as the planner would have left it.
func seedRecording(t *testing.T, pf profileFixture, id string, profile model.Profile, state string, bytes int64, start time.Time) {
	t.Helper()
	limited := 0
	if model.AgeLimited(profile.MaxRating, pf.f.Account.MaxRating) {
		limited = 1
	}
	end := start.Add(time.Hour)
	if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id,
		channel_name, core_start, core_end, pre_minutes, post_minutes, title, state, expected_bytes, bytes, position_ms, created_at,
		updated_at, started_at, ended_at)
		VALUES (?, 'manual', ?, ?, ?, ?, 'Fiktiv Eins', ?, ?, 0, 0, 'Testsendung Beta', ?, 1000, ?, CASE WHEN ? > 0 THEN 60000 END, 1, 1,
		CASE WHEN ? NOT IN ('scheduled', 'suspended') THEN ? END, CASE WHEN ? IN ('completed', 'incomplete') THEN ? END)`,
		id, profile.ID, profile.AccountID, limited, liveChannel1, start.UnixMilli(), end.UnixMilli(), state, bytes, bytes, state,
		start.UnixMilli(), state, end.UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

// recordingLocation sets up the location «Aufnahmen» on the further mounted folder of the fixture
// (a candidate on every machine) and returns its path.
func recordingLocation(t *testing.T, pf profileFixture) string {
	t.Helper()
	if _, err := pf.live.recStorage.SetLocation(context.Background(), pf.live.storageOther, ""); err != nil {
		t.Fatalf("set the location «Aufnahmen»: %v", err)
	}
	return pf.live.storageOther
}

// The walk of an appointment: manual appointment (201, again 200 with the same row), list, preview,
// change with an old rev (409 changed with rev), stop of an appointment (409), delete. Another
// profile, a profile without the right and an unknown id get the same 404.
func TestLiveRecordingFlow(t *testing.T) {
	t.Parallel()
	_, h := recordingFixture(t)
	start := time.Date(2030, 1, 2, 19, 0, 0, 0, time.UTC)
	manual := fmt.Sprintf(`{"kind":"manual","channelId":%d,"start":%d,"end":%d,"name":"Testsendung Alpha"}`, liveChannel1,
		start.UnixMilli(), start.Add(time.Hour).UnixMilli())

	rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", manual, nil)
	var created gen.LiveRecordingCreated
	decode(t, rec, &created)
	if rec.Code != http.StatusCreated || created.Recording.Kind != gen.LiveRecordingKindManual || created.Recording.State != gen.LiveRecordingStateScheduled ||
		deref(created.Recording.PreMinutes) != 0 || !created.Recording.Actions.Edit || created.Recording.Actions.Play ||
		created.Recording.Title != "Testsendung Alpha" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id, rev := created.Recording.Id, created.Recording.Rev
	rec = send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", manual, nil)
	var again gen.LiveRecordingCreated
	decode(t, rec, &again)
	if rec.Code != http.StatusOK || again.Recording.Id != id {
		t.Errorf("create again (RD-10): %d %s, want 200 with %s", rec.Code, rec.Body.String(), id)
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/recordings?view=upcoming", "p18", "", nil)
	var page gen.LiveRecordingPage
	decode(t, rec, &page)
	if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != id || page.Counts.All != 1 {
		t.Errorf("upcoming: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/live/recordings/preview", "p18", manual, nil)
	var preview gen.LiveRecordingPreview
	decode(t, rec, &preview)
	if rec.Code != http.StatusOK || preview.Start != start.UnixMilli() || preview.ExpectedBytes == nil || preview.Warnings == nil {
		t.Errorf("preview: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPatch, BasePath+"/live/recordings/"+id, "p18", fmt.Sprintf(`{"rev":%d,"postMinutes":5}`, rev+7), nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_conflict" || deref(p.Reason) != "changed" || p.Extensions == nil ||
		(*p.Extensions)["rev"] != rev {
		t.Errorf("update with an old rev: %d %s, want 409 changed with rev %d", rec.Code, rec.Body.String(), rev)
	}
	rec = send(t, h, http.MethodPatch, BasePath+"/live/recordings/"+id, "p18", fmt.Sprintf(`{"rev":%d,"postMinutes":5}`, rev), nil)
	var upd gen.LiveRecording
	decode(t, rec, &upd)
	if rec.Code != http.StatusOK || upd.Rev != rev+1 || deref(upd.PostMinutes) != 5 || upd.Gaps == nil {
		t.Errorf("update: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPost, BasePath+"/live/recordings/"+id+"/stop", "p18", "", nil); rec.Code != http.StatusConflict {
		t.Errorf("stop of an appointment: %d %s, want 409", rec.Code, rec.Body.String())
	}

	// The same 404 for another profile, a profile without the right and an unknown id (08 3.1).
	var bodies []string
	for _, c := range []struct{ token, id string }{{"pa2", id}, {"p12", id}, {"pg18", id}, {"p18", liveRecUnknown}} {
		for _, call := range []struct{ method, path, body string }{
			{http.MethodGet, "/live/recordings/" + c.id, ""},
			{http.MethodPatch, "/live/recordings/" + c.id, `{"keep":true}`},
			{http.MethodDelete, "/live/recordings/" + c.id, ""},
			{http.MethodPost, "/live/recordings/" + c.id + "/stop", ""},
		} {
			rec := send(t, h, call.method, BasePath+call.path, c.token, call.body, nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s as %s: %d %s, want 404", call.method, call.path, c.token, rec.Code, rec.Body.String())
				continue
			}
			var p gen.Problem
			decode(t, rec, &p)
			p.Instance = nil
			b, _ := json.Marshal(p)
			bodies = append(bodies, string(b))
		}
	}
	if len(slices.Compact(slices.Clone(bodies))) != 1 {
		t.Errorf("the 404 bodies differ: %v", slices.Compact(bodies))
	}
	// Without the right the values are not looked at: 404, never 422 (08 3.1).
	for _, token := range []string{"p12", "pg18"} {
		if rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", token, `{"kind":"manual"}`, nil); rec.Code != http.StatusNotFound {
			t.Errorf("invalid create as %s: %d, want 404", token, rec.Code)
		}
		if rec := send(t, h, http.MethodGet, BasePath+"/live/recordings?limit=500", token, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("invalid list as %s: %d, want 404", token, rec.Code)
		}
	}
	// With the right: 422 for a wrong shape, for the past and without programme data.
	for body, want := range map[string]string{
		`{"kind":"manual","channelId":1}`:                                                      "validation_failed",
		`{"kind":"single","programmeRef":"` + liveNextRef + `","channelId":1}`:                 "validation_failed",
		`{"kind":"single","programmeRef":"` + livePastRef + `"}`:                               "live_programme_past",
		fmt.Sprintf(`{"kind":"instant","channelId":%d,"until":"programme_end"}`, liveChannel2): "live_no_epg",
	} {
		rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", body, nil)
		if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != want {
			t.Errorf("create %s: %d %s, want 422 %s", body, rec.Code, rec.Body.String(), want)
		}
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/recordings?limit=500", "p18", "", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("list with limit 500: %d", rec.Code)
	}
	rec = send(t, h, http.MethodPost, BasePath+"/live/recordings/delete", "p18", `{"ids":["`+liveRecUnknown+`"]}`, nil)
	var del gen.LiveRecordingsDeleted
	decode(t, rec, &del)
	if rec.Code != http.StatusOK || del.Deleted != 0 || len(del.Skipped) != 1 || del.Skipped[0].Reason != "not_found" {
		t.Errorf("delete many: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPost, BasePath+"/live/recordings/delete", "p18", `{"ids":[]}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("delete many without ids: %d", rec.Code)
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/recordings/"+id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete %s: %d %s", id, rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/recordings/"+id, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("get after delete: %d", rec.Code)
	}
}

// The instant recording alone is refused at once (08 3.5): 503 live_storage_unavailable with
// Retry-After without a location (Z-3, Z-24), 507 live_storage_full at its reserve; an appointment
// is stored despite them and despite a full quota (E-4). The refusal live_quota_full of an instant
// recording needs a stream (TestLiveRecordingsSim).
func TestLiveRecordingRefusals(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	instant := fmt.Sprintf(`{"kind":"instant","channelId":%d,"until":"until_stopped"}`, liveChannel1)
	if rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", instant, nil); rec.Code != http.StatusServiceUnavailable ||
		problemCode(t, rec) != "live_storage_unavailable" || rec.Header().Get("Retry-After") == "" {
		t.Errorf("no location: %d %s", rec.Code, rec.Body.String())
	}
	recordingLocation(t, pf)
	pf.live.free.Store(1 << 30) // below the reserve of 50 GB (5 % of 1000 GB)
	if rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", instant, nil); rec.Code != http.StatusInsufficientStorage ||
		problemCode(t, rec) != "live_storage_full" {
		t.Errorf("storage full: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pf.f.DB.Write.Exec(`UPDATE accounts SET live_quota_bytes = 1 WHERE id = ?`, pf.f.Account.ID); err != nil {
		t.Fatal(err)
	}
	seedRecording(t, pf, "01JFAKEREC0000000000000401", pf.f.P18, model.LiveRecStateCompleted, 5<<20, time.Now().Add(-48*time.Hour))
	if rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", `{"kind":"single","programmeRef":"`+liveNextRef+`"}`, nil); rec.Code != http.StatusCreated {
		t.Errorf("appointment with a full quota and a full location: %d %s, want 201 (E-4)", rec.Code, rec.Body.String())
	}
	pf.live.free.Store(liveStorageFree)
}

// A-12 and E-28-43 (B): the primary profile sees, measures and deletes the recordings of a profile
// of its account with an age limit, also without its own «Live-TV»; it never changes or stops them,
// sees their appointments only read and only with «Live-TV», and the progress of the other profile
// stays hidden (DR-21). Another account and a profile without an age limit are 404.
func TestLiveRecordingPrimaryProfile(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	done, planned := "01JFAKEREC0000000000000101", "01JFAKEREC0000000000000102"
	seedRecording(t, pf, done, pf.f.P12, model.LiveRecStateCompleted, 5<<20, time.Now().Add(-48*time.Hour))
	seedRecording(t, pf, planned, pf.f.P12, model.LiveRecStateScheduled, 0, time.Now().Add(48*time.Hour))

	rec := send(t, h, http.MethodGet, BasePath+"/live/recordings/"+done, "p18", "", nil)
	var r gen.LiveRecording
	decode(t, rec, &r)
	if rec.Code != http.StatusOK || r.OwnedByOtherProfile == nil || r.OwnedByOtherProfile.ProfileId != pf.f.P12.ID || r.Progress != nil ||
		!r.Actions.Delete || !r.Actions.Play || r.Actions.Edit || r.Actions.Stop || r.Actions.Retention {
		t.Errorf("recording of P12 for P18: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/recordings/"+planned, "p18", "", nil)
	decode(t, rec, &r)
	if rec.Code != http.StatusOK || r.Actions != (gen.LiveRecordingActions{}) {
		t.Errorf("appointment of P12 for P18 (read only): %d %s", rec.Code, rec.Body.String())
	}
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPatch, "/live/recordings/" + done, `{"keep":true}`},
		{http.MethodPost, "/live/recordings/" + done + "/stop", ""},
		{http.MethodDelete, "/live/recordings/" + planned, ""},
	} {
		if rec := send(t, h, call.method, BasePath+call.path, "p18", call.body, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as the primary profile: %d, want 404", call.method, call.path, rec.Code)
		}
	}
	rec = send(t, h, http.MethodGet, fmt.Sprintf("%s/live/recordings?profileId=%d", BasePath, pf.f.P12.ID), "p18", "", nil)
	var page gen.LiveRecordingPage
	decode(t, rec, &page)
	if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != done {
		t.Errorf("library of P12: %d %s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{fmt.Sprintf("/live/recordings?profileId=%d", pf.f.P16.ID+1000), fmt.Sprintf("/live/recordings?profileId=%d", pf.f.PA2K.ID),
		fmt.Sprintf("/live/recordings/usage?profileId=%d", pf.f.PG.ID)} {
		if rec := send(t, h, http.MethodGet, BasePath+path, "p18", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, rec.Code)
		}
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/profile-recordings", "p18", "", nil)
	var profiles gen.LiveProfileRecordingsPage
	decode(t, rec, &profiles)
	var p12 *gen.LiveProfileRecordings
	for i := range profiles.Items {
		if profiles.Items[i].ProfileId == pf.f.P12.ID {
			p12 = &profiles.Items[i]
		}
	}
	if rec.Code != http.StatusOK || p12 == nil || p12.Count != 1 || p12.Bytes != 5<<20 || deref(p12.Scheduled) != 1 {
		t.Errorf("LS-14: %d %s", rec.Code, rec.Body.String())
	}
	if js, _ := json.Marshal(profiles); strings.Contains(string(js), "Testsendung") {
		t.Errorf("LS-14 names a title: %s", js)
	}

	// Without its own «Live-TV» (A-12): still list, read and delete the recordings, not the appointments.
	if _, err := pf.f.DB.Write.Exec(`UPDATE profiles SET can_live_tv = 0 WHERE id = ?`, pf.f.P18.ID); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/live/recordings?profileId=%d&view=upcoming", BasePath, pf.f.P12.ID), "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("appointments without Live-TV: %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/recordings/"+planned, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an appointment without Live-TV: %d, want 404", rec.Code)
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/recordings/"+done, "p18", "", nil)
	decode(t, rec, &r)
	if rec.Code != http.StatusOK || r.Actions.Play || !r.Actions.Delete {
		t.Errorf("recording without Live-TV: %d %s, want delete but no play", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/profile-recordings", "p18", "", nil); rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), "scheduled") {
		t.Errorf("LS-14 without Live-TV: %d %s, want 200 without scheduled", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/recordings/"+done, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete without Live-TV: %d %s", rec.Code, rec.Body.String())
	}
	// The deletion by the primary profile tells the profile in its bell (live_recording_deleted).
	var bell int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM notifications WHERE profile_id = ? AND kind = 'live_recording_deleted'`,
		pf.f.P12.ID).Scan(&bell); err != nil || bell != 1 {
		t.Errorf("bell entries live_recording_deleted of P12: %d %v, want 1", bell, err)
	}
	// A profile that is not the primary one has no LS-14.
	if rec := send(t, h, http.MethodGet, BasePath+"/live/profile-recordings", "p12", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("LS-14 for P12: %d", rec.Code)
	}
}

// getProfileLiveUsage: numbers only for the primary profile, 403 for another one, 404 for a profile
// of another account.
func TestLiveRecordingProfileUsage(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	seedRecording(t, pf, "01JFAKEREC0000000000000201", pf.f.P12, model.LiveRecStateCompleted, 7<<20, time.Now().Add(-48*time.Hour))
	rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/profiles/%d/live-usage", BasePath, pf.f.P12.ID), "p18", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"bytes":7340032,"recordings":1}`+"\n" {
		t.Errorf("usage: %d %q", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/profiles/%d/live-usage", BasePath, pf.f.P12.ID), "p12", "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("as P12: %d, want 403", rec.Code)
	}
	if rec := send(t, h, http.MethodGet, fmt.Sprintf("%s/profiles/%d/live-usage", BasePath, pf.f.PG.ID), "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("profile of another account: %d, want 404", rec.Code)
	}
}

// createLiveSession: exactly one of channelId and recordingId (08 3.4); both or neither is 422
// with the right «Live-TV» and the same 404 without it.
func TestLiveRecordingSessionRequest(t *testing.T) {
	t.Parallel()
	_, h := recordingFixture(t)
	for _, body := range []string{`{}`, `{"channelId":1,"recordingId":"` + liveRecUnknown + `"}`} {
		if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", body, nil); rec.Code != http.StatusUnprocessableEntity ||
			problemCode(t, rec) != "validation_failed" {
			t.Errorf("%s as P18: %d %s, want 422", body, rec.Code, rec.Body.String())
		}
		if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p12", body, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s as P12: %d, want 404", body, rec.Code)
		}
	}
	// A recording of the profile that is only an appointment does not play (no bytes): the same 404.
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", `{"recordingId":"`+liveRecUnknown+`"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("session of an unknown recording: %d, want 404", rec.Code)
	}
}

// The role recordings reaches its service (since 1.52.0, no longer 404): the candidates of the role,
// no location until one is chosen (Z-3), getLiveStorage adds its location, the orphan files and the
// use per account; the orphan files go only with their number (409 orphans_changed with files).
func TestLiveRecordingStorageRole(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/storage/candidates?role=recordings", "p18", "", nil)
	var cands []gen.LiveStorageCandidate
	decode(t, rec, &cands)
	if rec.Code != http.StatusOK || !slices.ContainsFunc(cands, func(c gen.LiveStorageCandidate) bool { return c.Path == pf.live.storageOther }) {
		t.Errorf("candidates of the role recordings: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/storage/candidates?role=startbuffer", "p18", "", nil); rec.Code != http.StatusNotFound &&
		rec.Code != http.StatusBadRequest {
		t.Errorf("candidates of the start buffer: %d, want 404 (or 400 for the value outside the enum)", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/storage/recordings/check", "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("check without a location (Z-3): %d %s, want 404", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/storage/recordings/validate", "p18", `{"path":"`+pf.live.storageOther+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("validate recordings: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPut, BasePath+"/admin/live/storage/recordings", "p18", `{"path":"`+pf.live.storageOther+`"}`, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role":"recordings"`) {
		t.Fatalf("set recordings: %d %s", rec.Code, rec.Body.String())
	}
	// A folder of the own pattern without a recording row is an orphan; it is only counted.
	orphan := filepath.Join(pf.live.storageOther, "01JFAKEREC00000000000000ZZ")
	if err := os.Mkdir(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "000000.ts"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/storage/recordings/check", "p18", "", nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"role":"recordings"`) {
		t.Errorf("check recordings: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/storage", "p18", "", nil)
	var st gen.LiveStorage
	decode(t, rec, &st)
	var roles []string
	for _, l := range st.Locations {
		roles = append(roles, string(l.Role))
	}
	if rec.Code != http.StatusOK || !slices.Equal(roles, []string{"timeshift", "recordings"}) || deref(st.Orphans.RecordingFiles) != 1 ||
		st.Accounts == nil {
		t.Errorf("storage: %v %s", roles, rec.Body.String())
	}
	rec = send(t, h, http.MethodPatch, BasePath+"/admin/live/storage/recordings", "p18", `{"capBytes":500000000000}`, nil)
	var loc gen.LiveStorageLocation
	decode(t, rec, &loc)
	if rec.Code != http.StatusOK || loc.CapBytes != 500_000_000_000 || loc.Role != gen.LiveStorageRoleRecordings {
		t.Errorf("cap of recordings: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/storage/timeshift", "p18", `{"capBytes":1}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("cap on timeshift: %d %s, want 422", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/storage/recordings/check", "p12", "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("check as P12: %d, want 403", rec.Code)
	}
	rec = send(t, h, http.MethodDelete, BasePath+"/admin/live/storage/orphans?confirm=2", "p18", "", nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || deref(p.Reason) != "orphans_changed" || p.Extensions == nil || (*p.Extensions)["files"] != 1 {
		t.Errorf("orphans with a wrong number: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Errorf("a refused deletion removed the orphan: %v", err)
	}
	rec = send(t, h, http.MethodDelete, BasePath+"/admin/live/storage/orphans?confirm=1", "p18", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"bytes":1048576,"files":1}`+"\n" {
		t.Errorf("orphans: %d %s", rec.Code, rec.Body.String())
	}
}

// Sandbox mode (Z-2, rule 13, ADR 0057): the only candidate of the role recordings is
// <cache>/live/recordings, another folder answers 409 sandbox and gets no probe.
func TestLiveRecordingStorageSandbox(t *testing.T) {
	t.Parallel()
	pf, _ := recordingFixture(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	free := &atomic.Int64{}
	free.Store(liveStorageFree)
	sbx := storage.NewRecordings(pf.f.DB, liveStorageOptions(t, pf.f, base, free, true))
	if err := sbx.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sbx.Close)
	o := pf.opts
	o.LiveRecordingStorage = sbx
	h := NewHandler(o)
	rec := send(t, h, http.MethodGet, BasePath+"/admin/live/storage/candidates?role=recordings", "p18", "", nil)
	var cands []gen.LiveStorageCandidate
	decode(t, rec, &cands)
	want := filepath.Join(base, "cache", "live", "recordings")
	if rec.Code != http.StatusOK || len(cands) != 1 || cands[0].Path != want {
		t.Errorf("candidates in sandbox mode: %d %s, want only %s", rec.Code, rec.Body.String(), want)
	}
	other := filepath.Join(base, "fiktiv-ssd")
	for _, call := range []struct{ method, path string }{{http.MethodPost, "/admin/live/storage/recordings/validate"},
		{http.MethodPut, "/admin/live/storage/recordings"}} {
		if rec := send(t, h, call.method, BasePath+call.path, "p18", `{"path":"`+other+`"}`, nil); rec.Code != http.StatusConflict ||
			problemCode(t, rec) != "sandbox" {
			t.Errorf("%s %s outside the cache: %d %s, want 409 sandbox", call.method, call.path, rec.Code, rec.Body.String())
		}
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 {
		t.Errorf("sandbox mode wrote into %s: %v", other, entries)
	}
}

// E-28-48 (a), 04 14.8: installUpdate asks for confirmLiveRecordings while recordings run or start
// within 15 minutes (409 live_recordings_running with the numbers); the overview names them.
func TestLiveRecordingUpdateGuard(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/update/install", "p18", "", nil); rec.Code == http.StatusConflict &&
		problemCode(t, rec) == "live_recordings_running" {
		t.Errorf("install without recordings refused: %s", rec.Body.String())
	}
	seedRecording(t, pf, "01JFAKEREC0000000000000501", pf.f.P18, model.LiveRecStateRecording, 1<<20, time.Now().Add(-10*time.Minute))
	seedRecording(t, pf, "01JFAKEREC0000000000000502", pf.f.P18, model.LiveRecStateScheduled, 0, time.Now().Add(10*time.Minute))
	seedRecording(t, pf, "01JFAKEREC0000000000000503", pf.f.P18, model.LiveRecStateScheduled, 0, time.Now().Add(time.Hour))
	rec := send(t, h, http.MethodPost, BasePath+"/admin/update/install", "p18", "", nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_recordings_running" || p.Extensions == nil ||
		(*p.Extensions)["running"] != 1 || (*p.Extensions)["startingWithin15Min"] != 1 {
		t.Errorf("install while recording: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/update/install?confirmLiveRecordings=true", "p18", "", nil); rec.Code == http.StatusConflict &&
		problemCode(t, rec) == "live_recordings_running" {
		t.Errorf("confirmed install still refused: %s", rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil)
	var o gen.LiveOverview
	decode(t, rec, &o)
	if rec.Code != http.StatusOK || o.UpdateImpact == nil || o.UpdateImpact.Running != 1 || o.UpdateImpact.StartingWithin15Min != 1 {
		t.Errorf("overview: %d %s", rec.Code, rec.Body.String())
	}
}

// The mapping of the stage 5 fields: a recording session, the receiver numbers (one only as
// recordingsActive, SM-45), the settings, the account and the detail of a recording.
func TestLiveRecordingMapping(t *testing.T) {
	t.Parallel()
	js := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	brief := model.LiveRecordingBrief{ID: "01JFAKEREC0000000000000301", Kind: model.LiveRecordingSingle, State: model.LiveRecStateIncomplete,
		Title: "Testsendung Gamma", ChannelName: "Fiktiv Eins", Start: time.UnixMilli(1893456000000), End: time.UnixMilli(1893459600000),
		FailReason: "", MatchState: model.LiveRecMatchMovedAuto, Retention: model.LiveRecordingRetention{Mode: model.LiveRetentionDays, Days: 14,
			DeleteAt: time.UnixMilli(1894665600000)}, OutOfStreamTracks: []model.LiveOutOfStreamTrack{{Kind: "subtitles", Language: "de"}}}
	ls := toLiveSession(model.LiveSession{ID: "01J9FAKE00000000000000000X", Tune: 1, Kind: model.LiveSessionKindRecording,
		State: model.LiveStateRecordingDone, Recording: &brief, Actions: &model.LiveSessionActions{Record: true}})
	if ls.Kind != gen.LiveSessionKindRecording || ls.State != gen.LiveSessionStateRecordingDone || ls.Recording == nil ||
		ls.Recording.Id != brief.ID || !deref(ls.Actions.Record) {
		t.Errorf("recording session %s", js(ls))
	}
	if live := js(toLiveSession(model.LiveSession{ID: "x", Tune: 1, State: "live"})); !strings.Contains(live, `"kind":"live"`) ||
		strings.Contains(live, "recording") || strings.Contains(live, "outOfStreamTracks") {
		t.Errorf("live session %s", live)
	}
	full, err := toLiveRecording(model.LiveRecording{LiveRecordingBrief: brief, Gaps: []model.LiveRecordingGap{{From: time.UnixMilli(1893457000000),
		To: time.UnixMilli(1893457060000), Reason: model.LiveRecGapSourceInterrupted}}, SourceSwitches: []time.Time{time.UnixMilli(1893457060000)}})
	if err != nil || full.Id != brief.ID || full.MatchState == nil || *full.MatchState != "moved_auto" || len(full.Gaps) != 1 ||
		full.Retention.Days == nil || *full.Retention.Days != 14 || full.OutOfStreamTracks == nil || full.SourceSwitches == nil {
		t.Errorf("detail %s %v", js(full), err)
	}
	for n, want := range map[int]string{0: `{}`, 1: `{"active":true}`, 3: `{"active":true,"n":3}`} {
		active, count := toLiveIngestRecordings(n)
		got := map[string]any{}
		if active != nil {
			got["active"] = *active
		}
		if count != nil {
			got["n"] = *count
		}
		if js(got) != want {
			t.Errorf("ingest recordings %d: %s, want %s", n, js(got), want)
		}
	}
	if c := toLiveConfig(model.LiveConfig{}); c.Recordings != nil {
		t.Errorf("settings of a service before stage 5 name recordings: %s", js(c))
	}
	c := toLiveConfig(model.LiveConfig{Recordings: &model.LiveRecordingConfig{PreMinutes: 2, PostMinutes: 10, InstantMaxHours: 4, FollowEPG: true,
		WarmupSeconds: 30, DefaultQuotaBytes: 20e9, ServerTimeZone: "Europe/Zurich"}})
	if c.Recordings == nil || c.Recordings.MaxConcurrent != 0 || c.Recordings.RetentionSuggestionDays != 0 || c.Recordings.DefaultQuotaBytes != 20e9 {
		t.Errorf("settings %s", js(c))
	}
	days, maxRec := gen.LiveRetentionSuggestion(30), 3
	u := fromLiveConfigUpdate(gen.LiveConfigUpdate{Recordings: &gen.LiveRecordingConfigUpdate{RetentionSuggestionDays: &days, MaxConcurrent: &maxRec}})
	if u.Recordings == nil || deref(u.Recordings.RetentionSuggestionDays) != 30 || deref(u.Recordings.MaxConcurrent) != 3 || u.Recordings.PreMinutes != nil {
		t.Errorf("settings update %+v", u.Recordings)
	}
	quota := int64(5e9)
	a := toAccountLiveRights(model.AdminAccount{LiveTV: true, LiveRecord: true,
		LiveRecordings: &model.AccountLiveRecordings{QuotaBytes: &quota, UsedBytes: 6e9, Count: 4, OverQuota: true}})
	if !deref(a.Recordings) || deref(a.QuotaBytes) != 5e9 || deref(a.UsedBytes) != 6e9 || deref(a.RecordingsCount) != 4 || !deref(a.OverQuota) {
		t.Errorf("account %s", js(a))
	}
	if a := js(toAccountLiveRights(model.AdminAccount{LiveTV: true})); strings.Contains(a, "quotaBytes") || strings.Contains(a, "usedBytes") {
		t.Errorf("account without reported recordings %s", a)
	}
}
