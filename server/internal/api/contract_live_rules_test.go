package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Contract tests of the rules of live TV, concept 28 stage 6 (contract 1.53.0, 08 2.5, 3.5, 3.6):
// the registry entries of the 7 new operations (merged into profileRegistry, so
// TestContractCoversEveryOperation and TestContractChildProfiles cover them), the shape of the
// contract (AK-L-286 only additive, AK-L-178 no search word, person, team or free title, the
// conflict rule_exists), x-visibility and x-clients (rule 7), and the handlers against the real rule
// service as main wires it (wireRecordings: dvr.Service.Rules on the fixture EPG): the same 404
// without the right and for a foreign rule, the primary profile reading only, the idempotent create
// (contract part of AK-L-330), 409 changed and rule_exists, 422 after the right.

func init() {
	maps.Copy(profileRegistry, liveRuleProfileRegistry)
}

// liveRuleUnknown is a well-formed rule id that no rule has.
const liveRuleUnknown = "01JFAKERVXE999999999999999"

// liveRuleTitle is the title of the rule in TestLiveRuleFieldsMapping.
const liveRuleTitle = "Testserie Beta"

// liveRuleProfileRegistry covers the scoped operations of stage 6. Calls that would change a row
// use an unknown id or programme (404 for everybody); the reading ones and the preview of the next
// programme of the fixture answer 200 with the right «Aufnahmen» and 404 without it.
// TestLiveRuleFlow walks the rows.
var liveRuleProfileRegistry = map[string]profileCall{
	"listLiveRecordingRules": {contract: "GET /live/rules", path: "/live/rules?kind=series&limit=20", want: liveRecStatus(http.StatusOK)},
	"previewLiveRecordingRule": {contract: "POST /live/rules/preview", path: "/live/rules/preview",
		body: `{"kind":"series","programmeRef":"` + liveNextRef + `"}`, want: liveRecStatus(http.StatusOK)},
	"createLiveRecordingRule": {contract: "POST /live/rules", path: "/live/rules",
		body: `{"kind":"series","programmeRef":"9-1893456000000-00000000"}`, want: radioStatus(http.StatusNotFound)},
	"getLiveRecordingRule": {contract: "GET /live/rules/{ruleId}", path: "/live/rules/" + liveRuleUnknown,
		want: radioStatus(http.StatusNotFound)},
	"updateLiveRecordingRule": {contract: "PATCH /live/rules/{ruleId}", path: "/live/rules/" + liveRuleUnknown, body: `{"keepLast":2}`,
		want: radioStatus(http.StatusNotFound)},
	"deleteLiveRecordingRule": {contract: "DELETE /live/rules/{ruleId}", path: "/live/rules/" + liveRuleUnknown + "?recordings=keep",
		want: radioStatus(http.StatusNotFound)},
	"clearLiveRuleEpisodes": {contract: "DELETE /live/rules/{ruleId}/episodes", path: "/live/rules/" + liveRuleUnknown + "/episodes",
		want: radioStatus(http.StatusNotFound)},
}

// liveRuleOps are the 7 operations of stage 6 (08 2.5), all scoped with x-clients [app, tv].
var liveRuleOps = []string{"listLiveRecordingRules", "previewLiveRecordingRule", "createLiveRecordingRule", "getLiveRecordingRule",
	"updateLiveRecordingRule", "deleteLiveRecordingRule", "clearLiveRuleEpisodes"}

func TestLiveRuleContractShape(t *testing.T) {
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
	// Rule 7, ADR 0040: x-visibility, x-clients and 426 of every new operation, tag live.
	for _, id := range liveRuleOps {
		op := all[id]
		if op == nil {
			t.Errorf("operation %s missing", id)
			continue
		}
		responses, _ := op["responses"].(map[string]any)
		_, has426 := responses["426"]
		if op["x-visibility"] != "scoped" || !slices.Equal(clientList(op), []string{clientApp, clientTV}) || !has426 ||
			fmt.Sprint(op["tags"]) != "[live]" {
			t.Errorf("%s: x-visibility %v, x-clients %v, 426 %v, tags %v; want scoped, [app tv], 426, [live]", id, op["x-visibility"],
				clientList(op), has426, op["tags"])
		}
	}
	for id, codes := range map[string][]string{
		"createLiveRecordingRule":  {"200", "201", "404", "422"}, // contract part of AK-L-330: the same rule again answers 200
		"updateLiveRecordingRule":  {"200", "404", "409", "422"},
		"deleteLiveRecordingRule":  {"204", "404"},
		"clearLiveRuleEpisodes":    {"204", "404"},
		"previewLiveRecordingRule": {"200", "404", "422"},
		"listLiveRecordingRules":   {"200", "404", "422"},
		"getLiveRecordingRule":     {"200", "404"},
	} {
		for _, code := range codes {
			if all[id]["responses"].(map[string]any)[code] == nil {
				t.Errorf("%s has no answer %s", id, code)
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
	// AK-L-178 (contract part): no search word, person, team, ads or recommendation, no free title;
	// a series comes from a programme (programmeRef), never from a text.
	var words []string
	for _, n := range []string{"LiveRuleCreate", "LiveRuleUpdate", "LiveRule", "LiveRulePreview"} {
		words = append(words, propertyNames(doc, schema(n), 0)...)
	}
	for _, id := range liveRuleOps {
		for _, raw := range asList(all[id]["parameters"]) {
			if p, _ := raw.(map[string]any); p["name"] != nil {
				words = append(words, fmt.Sprint(p["name"]))
			}
		}
	}
	for _, w := range words {
		lw := strings.ToLower(w)
		for _, bad := range []string{"keyword", "actor", "person", "team", "ads", "recommend", "suggest", "search", "query"} {
			if strings.Contains(lw, bad) {
				t.Errorf("a rule schema or parameter names %s (AK-L-178)", w)
			}
		}
		// Regression AK-L-183: a rule never compares with the library (09 7.1, DR-10).
		for _, bad := range []string{"item", "librar", "media"} {
			if strings.Contains(lw, bad) {
				t.Errorf("a rule schema or parameter names %s: no link to the library (AK-L-183)", w)
			}
		}
		if w == "q" || w == "title" || w == "titleNorm" {
			t.Errorf("a rule schema or parameter has the free title field %s (AK-L-178)", w)
		}
	}
	create := schema("LiveRuleCreate")["properties"].(map[string]any)
	if _, ok := create["programmeRef"]; !ok {
		t.Error("LiveRuleCreate has no programmeRef: a series starts from a chosen programme (09 7.3)")
	}
	for _, f := range []string{"tz", "endDate", "endAfter", "notTwice", "similar"} {
		if _, ok := create[f]; ok {
			t.Errorf("LiveRuleCreate has %s: no zone from the client (08 3.6), no end of the repetition, no «Folgen nicht doppelt» (14.1a)", f)
		}
	}
	if got := fmt.Sprint(schema("LiveRuleKind")["enum"]); got != "[series recurring]" {
		t.Errorf("LiveRuleKind %s, want [series recurring]", got)
	}
	reasons := fmt.Sprint(schema("LiveRuleSkipped")["properties"].(map[string]any)["reason"].(map[string]any)["enum"])
	if reasons != "[already_recorded already_scheduled other_channel rule_limit by_profile no_end]" {
		t.Errorf("LiveRuleSkipped.reason %s", reasons)
	}
	// AK-L-286: every field stage 6 adds to an existing schema is optional; no required list changes.
	for name, fields := range map[string][]string{"LiveRecordingBrief": {"ruleId", "ruleKind", "ruleName", "episodeReliable", "programmeRef"},
		"LiveRecordingRetention": {"keepLast"}, "LiveRecordingPage": {"series"}, "LiveProfileRecordings": {"rules"},
		"LiveChannelUsage": {"rules"}, "Problem": {"ruleId"},
		"LiveRecordingSeries": {"bytes", "latestStart", "newCount", "incompleteCount", "keepLast", "channelId", "channelName",
			"channelNumber", "image", "channelLogo"}} {
		s := schema(name)
		props, _ := s["properties"].(map[string]any)
		for _, field := range fields {
			if _, ok := props[field]; !ok {
				t.Errorf("%s has no field %s", name, field)
			}
			if slices.Contains(asList(s["required"]), any(field)) {
				t.Errorf("%s.%s is required; a field of stage 6 must be optional", name, field)
			}
		}
	}
	for name, want := range map[string]string{"LiveRecordingBrief": "[id kind state rev title channelName start createdAt actions retention]",
		"LiveRecordingPage": "[items total offset counts]", "LiveProfileRecordings": "[profileId name count bytes]",
		"LiveChannelUsage": "[favorites]", "LiveRecordingRetention": "[mode]", "LiveRecordingSeries": "[ruleId title count]"} {
		if got := fmt.Sprint(schema(name)["required"]); got != want {
			t.Errorf("%s required %s, want %s (stage 6 adds no required field)", name, got, want)
		}
	}
	prog := schema("LiveProgramme")["allOf"].([]any)[1].(map[string]any)["properties"].(map[string]any)
	actions := prog["actions"].(map[string]any)
	if got := fmt.Sprint(actions["required"]); got != "[watch remind]" {
		t.Errorf("LiveProgramme.actions required %s, want [watch remind] (recordSeries is optional)", got)
	}
	if _, ok := actions["properties"].(map[string]any)["recordSeries"]; !ok {
		t.Error("LiveProgramme.actions has no recordSeries")
	}
	if _, ok := prog["mine"].(map[string]any)["properties"].(map[string]any)["ruleId"]; !ok {
		t.Error("LiveProgramme.mine has no ruleId")
	}
	// listLiveRecordings takes the four kinds; deleteLiveRecordingRule keeps the recordings by default.
	for _, raw := range asList(all["listLiveRecordings"]["parameters"]) {
		if p, _ := raw.(map[string]any); p["name"] == "kind" && fmt.Sprint(p["schema"].(map[string]any)["maxItems"]) != "4" {
			t.Errorf("listLiveRecordings kind maxItems %v, want 4", p["schema"].(map[string]any)["maxItems"])
		}
	}
	for _, raw := range asList(all["deleteLiveRecordingRule"]["parameters"]) {
		if p, _ := raw.(map[string]any); p["name"] == "recordings" {
			if s := p["schema"].(map[string]any); fmt.Sprint(s["enum"]) != "[keep delete]" || s["default"] != "keep" {
				t.Errorf("deleteLiveRecordingRule recordings %v, want [keep delete] with default keep", s)
			}
		}
	}
}

// ruleFixture is the profile fixture with the right «Aufnahmen» for P18 and PA2 and the real rule
// service; P16 (age limit, no «Live-TV») has a recurring rule the primary profile P18 may read,
// stored as the service would have left it (P16 cannot create one without the right).
func ruleFixture(t *testing.T) (profileFixture, http.Handler, string) {
	t.Helper()
	pf, h := recordingFixture(t)
	const child = "01JFAKERVXE000000000000016"
	now := time.Now().UnixMilli()
	if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, name, weekdays,
		start_minute, duration_minutes, tz, pre_minutes, post_minutes, created_at, updated_at)
		VALUES (?, 'recurring', ?, ?, ?, 'Fiktiv Eins, Sa 09:00', 32, 540, 30, 'Europe/Zurich', 0, 0, ?, ?)`,
		child, pf.f.P16.ID, pf.f.P16.AccountID, liveChannel1, now, now); err != nil {
		t.Fatal(err)
	}
	return pf, h, child
}

// problemBodyOf is the problem of a response without its instance, to compare 404 bodies.
func problemBodyOf(t *testing.T, raw []byte) string {
	t.Helper()
	var p gen.Problem
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("problem: %v", err)
	}
	p.Instance = nil
	b, _ := json.Marshal(p)
	return string(b)
}

// The walk of a series: create (201, again 200 with the same rule), preview, list, get, change with
// an old updatedAt (409 changed with updatedAt), a change to an equal rule (409 rule_exists with its
// id), end (204), then 404. Without the right, for another profile and for an unknown id the same
// 404; a series with a name and a window with equal ends 422 after the right.
func TestLiveRuleFlow(t *testing.T) {
	t.Parallel()
	_, h, _ := ruleFixture(t)
	series := `{"kind":"series","programmeRef":"` + liveNextRef + `","keepLast":5}`

	rec := send(t, h, http.MethodPost, BasePath+"/live/rules", "p18", series, nil)
	var created gen.LiveRule
	decode(t, rec, &created)
	if rec.Code != http.StatusCreated || created.Kind != gen.LiveRuleKindSeries || created.Name != "Fiktiv danach" ||
		created.State != gen.LiveRuleStateActive || deref(created.KeepLast) != 5 || !created.Actions.Edit ||
		created.Upcoming == nil || len(*created.Upcoming) != 1 || (*created.Upcoming)[0].Kind != gen.LiveRecordingKindRule ||
		deref(created.ChannelId) != liveChannel1 || created.Tz != "Europe/Zurich" {
		t.Fatalf("create: %d %s, want the series with the next programme planned", rec.Code, rec.Body.String())
	}
	// «Zur Sendung» (14 LS-11): the appointment names the programme it was planned from.
	if got := deref((*created.Upcoming)[0].ProgrammeRef); got != liveNextRef {
		t.Errorf("the appointment of the series names the programme %q, want %s", got, liveNextRef)
	}
	rec = send(t, h, http.MethodPost, BasePath+"/live/rules", "p18", series, nil)
	var again gen.LiveRule
	decode(t, rec, &again)
	if rec.Code != http.StatusOK || again.Id != created.Id {
		t.Errorf("create again (RD-10): %d %s, want 200 with %s", rec.Code, rec.Body.String(), created.Id)
	}
	recurring := fmt.Sprintf(`{"kind":"recurring","channelId":%d,"weekdays":[1,2,3,4,5],"startLocal":"19:30","durationMinutes":25,"name":"Abend"}`,
		liveChannel1)
	rec = send(t, h, http.MethodPost, BasePath+"/live/rules", "p18", recurring, nil)
	var other gen.LiveRule
	decode(t, rec, &other)
	for _, b := range deref(other.Upcoming) {
		if b.ProgrammeRef != nil {
			t.Errorf("an appointment of a recurring rule names the programme %s, want none", *b.ProgrammeRef)
		}
	}
	if rec.Code != http.StatusCreated || other.Kind != gen.LiveRuleKindRecurring || deref(other.StartLocal) != "19:30" ||
		deref(other.DurationMinutes) != 25 || deref(other.Weekdays)[4] != 5 {
		t.Fatalf("create recurring: %d %s", rec.Code, rec.Body.String())
	}

	rec = send(t, h, http.MethodPost, BasePath+"/live/rules/preview?ruleId="+created.Id, "p18", `{"kind":"series","keepLast":3}`, nil)
	var pv gen.LiveRulePreview
	decode(t, rec, &pv)
	if rec.Code != http.StatusOK || len(pv.Upcoming) != 1 || pv.Upcoming[0].Title != "Fiktiv danach" ||
		pv.Upcoming[0].Start != liveNextStart.UnixMilli() || len(pv.Channels) != 1 || pv.Channels[0].Id != liveChannel1 ||
		deref(pv.DropsOnKeepLast) != 0 {
		t.Errorf("preview of a change: %d %s, want the next programme on channel 1", rec.Code, rec.Body.String())
	}

	rec = send(t, h, http.MethodGet, BasePath+"/live/rules?kind=series", "p18", "", nil)
	var page gen.LiveRulePage
	decode(t, rec, &page)
	if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != created.Id || page.Items[0].Upcoming != nil {
		t.Errorf("list series: %d %s, want the series without upcoming", rec.Code, rec.Body.String())
	}

	stale := fmt.Sprintf(`{"keepLast":2,"updatedAt":%d}`, created.UpdatedAt-1)
	rec = send(t, h, http.MethodPatch, BasePath+"/live/rules/"+created.Id, "p18", stale, nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_conflict" || deref(p.Reason) != "changed" || p.Extensions == nil ||
		int64((*p.Extensions)["updatedAt"]) != created.UpdatedAt {
		t.Errorf("change with an old updatedAt: %d %s, want 409 changed with updatedAt %d", rec.Code, rec.Body.String(), created.UpdatedAt)
	}
	rec = send(t, h, http.MethodPost, BasePath+"/live/rules", "p18",
		fmt.Sprintf(`{"kind":"recurring","channelId":%d,"weekdays":[6],"startLocal":"19:30","durationMinutes":25,"name":"Samstag"}`,
			liveChannel1), nil)
	var sat gen.LiveRule
	decode(t, rec, &sat)
	rec = send(t, h, http.MethodPatch, BasePath+"/live/rules/"+sat.Id, "p18", `{"weekdays":[1,2,3,4,5]}`, nil)
	p = gen.Problem{}
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || deref(p.Reason) != model.LiveConflictRuleExists || deref(p.RuleId) != other.Id {
		t.Errorf("change to an equal rule (Z-25): %d %s, want 409 rule_exists with %s", rec.Code, rec.Body.String(), other.Id)
	}
	rec = send(t, h, http.MethodPatch, BasePath+"/live/rules/"+created.Id, "p18",
		fmt.Sprintf(`{"keepLast":2,"updatedAt":%d}`, created.UpdatedAt), nil)
	var changed gen.LiveRule
	decode(t, rec, &changed)
	if rec.Code != http.StatusOK || deref(changed.KeepLast) != 2 || changed.UpdatedAt <= created.UpdatedAt {
		t.Errorf("change: %d %s", rec.Code, rec.Body.String())
	}

	// 422 after the right (08 3.1): a series with a name (m-7), equal ends of the window (m-6), a
	// change of the kind, an unknown way to end it.
	for _, c := range []struct{ method, path, body, field string }{
		{http.MethodPost, "/live/rules", `{"kind":"series","programmeRef":"` + liveNextRef + `","name":"Testserie Beta"}`, "name"},
		{http.MethodPost, "/live/rules", `{"kind":"series","programmeRef":"` + liveNextRef + `","windowFrom":"20:00","windowTo":"20:00"}`, "windowTo"},
		{http.MethodPost, "/live/rules/preview", `{"kind":"recurring","channelId":1,"weekdays":[1],"startLocal":"07:00","durationMinutes":5,"name":"x","firstRunOnly":true}`, "firstRunOnly"},
		{http.MethodPatch, "/live/rules/" + created.Id, `{"kind":"recurring"}`, "kind"},
		{http.MethodDelete, "/live/rules/" + created.Id + "?recordings=archive", "", ""},
	} {
		rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, nil)
		var p gen.Problem
		decode(t, rec, &p)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s %s %s: %d %s, want 422", c.method, c.path, c.body, rec.Code, rec.Body.String())
			continue
		}
		if c.field != "" && (p.Errors == nil || !slices.ContainsFunc(*p.Errors, func(e gen.FieldError) bool { return e.Field == c.field })) {
			t.Errorf("%s %s: errors %v, want %s", c.method, c.path, p.Errors, c.field)
		}
	}
	noEPG := liveProgrammeRefOf(liveChannel2, liveNextStart, "0a1b2c3d") // channel 2 has no programme data
	for ref, code := range map[string]string{livePastRef: "live_programme_past", noEPG: "live_no_epg"} {
		rec := send(t, h, http.MethodPost, BasePath+"/live/rules", "p18", `{"kind":"series","programmeRef":"`+ref+`"}`, nil)
		if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != code {
			t.Errorf("series of %s: %d %s, want 422 %s", ref, rec.Code, rec.Body.String(), code)
		}
	}

	// The same 404 for an unknown rule, a foreign rule (PA2 of the other account) and without the
	// right (P12, also for the 422 a request with the right would get).
	unknown := send(t, h, http.MethodGet, BasePath+"/live/rules/"+liveRuleUnknown, "p18", "", nil)
	want := problemBodyOf(t, unknown.Body.Bytes())
	for _, c := range []struct{ method, path, token, body string }{
		{http.MethodGet, "/live/rules/" + created.Id, "pa2", ""},
		{http.MethodPatch, "/live/rules/" + created.Id, "pa2", `{"keepLast":1}`},
		{http.MethodDelete, "/live/rules/" + created.Id, "pa2", ""},
		{http.MethodDelete, "/live/rules/" + created.Id + "/episodes", "pa2", ""},
		{http.MethodPost, "/live/rules/preview?ruleId=" + created.Id, "pa2", `{"kind":"series"}`},
		{http.MethodGet, "/live/rules", "p12", ""},
		{http.MethodGet, "/live/rules?limit=500", "p12", ""},
		{http.MethodPost, "/live/rules", "p12", series},
		{http.MethodPost, "/live/rules", "p12", `{"kind":"series","name":"x"}`},
		{http.MethodDelete, "/live/rules/" + created.Id + "?recordings=archive", "p12", ""},
	} {
		rec := send(t, h, c.method, BasePath+c.path, c.token, c.body, nil)
		if rec.Code != http.StatusNotFound || problemBodyOf(t, rec.Body.Bytes()) != want {
			t.Errorf("%s %s as %s: %d %s, want the 404 of an unknown rule %s", c.method, c.path, c.token, rec.Code, rec.Body.String(), want)
		}
	}

	rec = send(t, h, http.MethodDelete, BasePath+"/live/rules/"+created.Id+"/episodes", "p18", "", nil)
	if rec.Code != http.StatusNoContent {
		t.Errorf("clear the memory: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodDelete, BasePath+"/live/rules/"+created.Id+"?recordings=delete", "p18", "", nil)
	if rec.Code != http.StatusNoContent {
		t.Errorf("end: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/rules/"+created.Id, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("ended rule: %d, want 404", rec.Code)
	}
}

// E-28-43 (B), contract part of AK-L-364: the primary profile reads the rule of a profile of its
// account with an age limit with ownedByOtherProfile and no action, in the list with profileId and
// alone; every change is the same 404 as for an unknown rule; another profile id is 404.
func TestLiveRulePrimaryReadsOnly(t *testing.T) {
	t.Parallel()
	pf, h, child := ruleFixture(t)
	rec := send(t, h, http.MethodGet, BasePath+"/live/rules/"+child, "p18", "", nil)
	var r gen.LiveRule
	decode(t, rec, &r)
	if rec.Code != http.StatusOK || r.OwnedByOtherProfile == nil || r.OwnedByOtherProfile.ProfileId != pf.f.P16.ID ||
		r.Actions != (gen.LiveRuleActions{}) {
		t.Errorf("primary reads the child's rule: %d %s, want 200 read only", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, fmt.Sprintf("%s/live/rules?profileId=%d", BasePath, pf.f.P16.ID), "p18", "", nil)
	var page gen.LiveRulePage
	decode(t, rec, &page)
	if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != child || page.Items[0].OwnedByOtherProfile == nil {
		t.Errorf("list of the child's rules: %d %s", rec.Code, rec.Body.String())
	}
	unknown := send(t, h, http.MethodGet, BasePath+"/live/rules/"+liveRuleUnknown, "p18", "", nil)
	want := problemBodyOf(t, unknown.Body.Bytes())
	for _, c := range []struct{ method, path, token, body string }{
		{http.MethodPatch, "/live/rules/" + child, "p18", `{"keepLast":1}`},
		{http.MethodDelete, "/live/rules/" + child, "p18", ""},
		{http.MethodDelete, "/live/rules/" + child + "/episodes", "p18", ""},
		{http.MethodPost, "/live/rules/preview?ruleId=" + child, "p18", `{"kind":"recurring"}`},
		{http.MethodGet, fmt.Sprintf("/live/rules?profileId=%d", pf.f.PA2.ID), "p18", ""},
		{http.MethodGet, fmt.Sprintf("/live/rules?profileId=%d", pf.f.P16.ID), "pa2", ""},
		{http.MethodGet, "/live/rules/" + child, "pa2", ""},
	} {
		rec := send(t, h, c.method, BasePath+c.path, c.token, c.body, nil)
		if rec.Code != http.StatusNotFound || problemBodyOf(t, rec.Body.Bytes()) != want {
			t.Errorf("%s %s as %s: %d %s, want the 404 of an unknown rule", c.method, c.path, c.token, rec.Code, rec.Body.String())
		}
	}
	// Its own id is its own list (the service of P3), never the rules of another profile.
	rec = send(t, h, http.MethodGet, fmt.Sprintf("%s/live/rules?profileId=%d", BasePath, pf.f.P18.ID), "p18", "", nil)
	page = gen.LiveRulePage{}
	decode(t, rec, &page)
	if rec.Code != http.StatusOK || page.Total != 0 {
		t.Errorf("list with the own profile id: %d %s, want the own (empty) list", rec.Code, rec.Body.String())
	}
	// Without its own «Live-TV» the primary profile does not read the rules (A-12 is for recordings).
	if _, err := pf.f.DB.Write.Exec(`UPDATE profiles SET can_live_tv = 0 WHERE id = ?`, pf.f.P18.ID); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/rules/"+child, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("primary without «Live-TV» reads the child's rule: %d, want 404", rec.Code)
	}
}

// The rule fields of a recording, the stacks, the rules of a profile, «Serie aufnehmen» and the
// usage of a channel reach the wire as the services give them (contract 1.53.0).
func TestLiveRuleFieldsMapping(t *testing.T) {
	t.Parallel()
	reliable := true
	b := toLiveRecordingBrief(model.LiveRecordingBrief{ID: "01JFAKEREC0000000000000001", Kind: model.LiveRecordingRule, RuleID: "01JFAKERVXE000000000000001",
		RuleKind: model.LiveRuleSeries, RuleName: liveRuleTitle, EpisodeReliable: &reliable,
		Retention: model.LiveRecordingRetention{Mode: model.LiveRetentionKeepLast, KeepLast: 5}, CancelReason: model.LiveRecCancelSkipped})
	if b.Kind != gen.LiveRecordingKindRule || deref(b.RuleId) == "" || b.RuleKind == nil || *b.RuleKind != gen.LiveRuleKindSeries ||
		deref(b.RuleName) != liveRuleTitle || !deref(b.EpisodeReliable) || b.Retention.Mode != gen.LiveRecordingRetentionModeKeepLast ||
		deref(b.Retention.KeepLast) != 5 || b.CancelReason == nil || *b.CancelReason != gen.LiveRecordingBriefCancelReasonSkipped {
		t.Errorf("brief of a rule appointment: %+v", b)
	}
	if b := toLiveRecordingBrief(model.LiveRecordingBrief{Kind: model.LiveRecordingSingle, ProgrammeRef: liveNextRef}); deref(b.ProgrammeRef) != liveNextRef {
		t.Errorf("brief with a programme: programmeRef %v, want %s", b.ProgrammeRef, liveNextRef)
	}
	plain := toLiveRecordingBrief(model.LiveRecordingBrief{Kind: model.LiveRecordingSingle})
	if plain.RuleId != nil || plain.RuleKind != nil || plain.RuleName != nil || plain.EpisodeReliable != nil || plain.Retention.KeepLast != nil ||
		plain.ProgrammeRef != nil {
		t.Errorf("brief of a single recording carries rule fields: %+v", plain)
	}
	p := toLiveProgramme(model.LiveProgramme{CanRecordSeries: true, RuleID: "01JFAKERVXE000000000000001"})
	if !deref(p.Actions.RecordSeries) || p.Mine == nil || deref(p.Mine.RuleId) == "" {
		t.Errorf("programme: actions %+v mine %+v", p.Actions, p.Mine)
	}
	if p := toLiveProgramme(model.LiveProgramme{}); p.Actions.RecordSeries != nil || p.Mine != nil {
		t.Errorf("programme without a series: actions %+v mine %+v", p.Actions, p.Mine)
	}
	r := toLiveRule(model.LiveRule{ID: "01JFAKERVXE000000000000001", Kind: model.LiveRuleSeries, AllChannels: true, ChannelID: liveChannel1,
		ChannelName: "Fiktiv Eins", RetentionDays: 30})
	if r.ChannelId != nil || r.ChannelName != nil || r.Weekdays != nil || r.Upcoming != nil || r.Skipped != nil ||
		r.RetentionDays == nil || *r.RetentionDays != 30 || r.KeepLast != nil {
		t.Errorf("series on all channels: %+v", r)
	}
}

// «Zur Sendung» (14 LS-11, contract 1.53.0): a single recording names the programme it was planned
// from, and the reference opens LS-06; a manual recording has none.
func TestLiveRecordingProgrammeRef(t *testing.T) {
	t.Parallel()
	_, h := recordingFixture(t)
	rec := send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", `{"kind":"single","programmeRef":"`+liveNextRef+`"}`, nil)
	var single gen.LiveRecordingCreated
	decode(t, rec, &single)
	if rec.Code != http.StatusCreated || deref(single.Recording.ProgrammeRef) != liveNextRef {
		t.Fatalf("single recording: %d %s, want programmeRef %s", rec.Code, rec.Body.String(), liveNextRef)
	}
	if rec := send(t, h, http.MethodGet, BasePath+"/live/programmes/"+deref(single.Recording.ProgrammeRef), "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("the programme of the recording: %d %s, want 200", rec.Code, rec.Body.String())
	}
	var page gen.LiveRecordingPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/recordings?view=upcoming", "p18", "", nil), &page)
	if len(page.Items) != 1 || deref(page.Items[0].ProgrammeRef) != liveNextRef {
		t.Errorf("list of the appointments: %+v, want the single one with programmeRef %s", page.Items, liveNextRef)
	}
	start := liveNextStart.Add(48 * time.Hour)
	rec = send(t, h, http.MethodPost, BasePath+"/live/recordings", "p18", fmt.Sprintf(
		`{"kind":"manual","channelId":%d,"start":%d,"end":%d,"name":"Testsendung Alpha"}`, liveChannel1, start.UnixMilli(),
		start.Add(time.Hour).UnixMilli()), nil)
	var manual gen.LiveRecordingCreated
	decode(t, rec, &manual)
	if rec.Code != http.StatusCreated || manual.Recording.ProgrammeRef != nil {
		t.Errorf("manual recording: %d %s, want no programmeRef", rec.Code, rec.Body.String())
	}
}

// The stack of a series in LS-08 (14 3.8, mockups viewer-b-2.js vbStackCard, pages-2.js hpStackRow):
// the size of its recordings, the start of the newest one with data, the finished ones never
// watched («Neu»), the incomplete ones, «Behalte die letzten N» and the channel and picture of the
// newest; a failed recording counts but is no cover. The primary profile looking at a profile with an
// age limit (LS-14) gets no «Neu»: the progress is that profile's.
func TestLiveRecordingSeriesStack(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	now := time.Now()
	day := 24 * time.Hour
	const own, child = "01JFAKERVXE0000000000STK01", "01JFAKERVXE0000000000STK02"
	for _, r := range []struct {
		id      string
		profile model.Profile
		keep    any
	}{{own, pf.f.P18, 5}, {child, pf.f.P12, nil}} {
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, name,
			title_norm, tz, pre_minutes, post_minutes, keep_last, created_at, updated_at)
			VALUES (?, 'series', ?, ?, 1, 'Testserie Beta', ?, 'Europe/Zurich', 0, 0, ?, 1, 1)`,
			r.id, r.profile.ID, r.profile.AccountID, "testserie beta "+r.id, r.keep); err != nil {
			t.Fatal(err)
		}
	}
	key := strings.Repeat("ab", 32)
	for i, e := range []struct {
		rule, state       string
		profile           model.Profile
		limited           int
		start             time.Time
		bytes             int64
		watched, position any
		channel           int64
		name              string
		image             any
	}{
		{own, "completed", pf.f.P18, 0, now.Add(-3 * day), 1000, 1, nil, 1, "Fiktiv Eins", nil},
		{own, "incomplete", pf.f.P18, 0, now.Add(-2 * day), 2000, 0, nil, 1, "Fiktiv Eins", nil},
		{own, "completed", pf.f.P18, 0, now.Add(-day), 3000, 0, 60000, 2, "Fiktiv Zwei", key},
		{own, "failed", pf.f.P18, 0, now.Add(-12 * time.Hour), 0, 0, nil, 1, "Fiktiv Eins", nil},
		{child, "completed", pf.f.P12, 1, now.Add(-day), 4000, 0, nil, 1, "Fiktiv Eins", nil},
	} {
		id := fmt.Sprintf("01JFAKEREC00000000000STK%02d", i)
		fail := any(nil)
		if e.state == "failed" {
			fail = "source_unreachable"
		}
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recordings (id, kind, rule_id, rule_key, profile_id, account_id,
			owner_age_limited, channel_id, channel_name, channel_number, core_start, core_end, pre_minutes, post_minutes, title, state,
			fail_reason, bytes, watched, position_ms, image_key, created_at, updated_at, started_at, ended_at)
			VALUES (?, 'rule', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 'Testserie Beta', ?, ?, ?, ?, ?, ?, 1, 1, ?, ?)`,
			id, e.rule, "r:"+id, e.profile.ID, e.profile.AccountID, e.limited, e.channel, e.name, e.channel, e.start.UnixMilli(),
			e.start.Add(time.Hour).UnixMilli(), e.state, fail, e.bytes, e.watched, e.position, e.image, e.start.UnixMilli(),
			e.start.Add(time.Hour).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	var page gen.LiveRecordingPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/recordings?view=library&limit=50", "p18", "", nil), &page)
	if page.Series == nil || len(*page.Series) != 1 {
		t.Fatalf("stacks of P18: %+v, want one", page.Series)
	}
	s := (*page.Series)[0]
	newest := now.Add(-day).UnixMilli()
	if s.RuleId != own || s.Count != 4 || deref(s.Bytes) != 6000 || deref(s.LatestStart) != newest || deref(s.NewCount) != 1 ||
		deref(s.IncompleteCount) != 1 || deref(s.KeepLast) != 5 || deref(s.ChannelId) != 2 || deref(s.ChannelName) != "Fiktiv Zwei" ||
		deref(s.ChannelNumber) != 2 || s.Image == nil || deref(s.Image.Hash) != key {
		b, _ := json.Marshal(s)
		t.Errorf("stack of the series: %s, want 4 recordings, 6000 bytes, newest %d on channel 2 with its picture, 1 new, 1 incomplete, keep 5",
			b, newest)
	}
	// The logo of the channel as LiveChannel.logo has it: channel 2 has none (no hash, the initials).
	if s.ChannelLogo == nil || s.ChannelLogo.Url != fmt.Sprintf("%s/live/images/channel/2/w256", BasePath) || s.ChannelLogo.Hash != nil {
		t.Errorf("logo of a channel without one: %+v, want the address without v and no hash", s.ChannelLogo)
	}
	page = gen.LiveRecordingPage{}
	decode(t, send(t, h, http.MethodGet, fmt.Sprintf("%s/live/recordings?view=library&limit=50&profileId=%d", BasePath, pf.f.P12.ID), "p18",
		"", nil), &page)
	// Channel 1 has a logo (seedLive): its hash, and the address carries it as v.
	if page.Series != nil && len(*page.Series) == 1 {
		if l := (*page.Series)[0].ChannelLogo; l == nil || deref(l.Hash) != "00000000000000a1" ||
			l.Url != fmt.Sprintf("%s/live/images/channel/1/w256?v=00000000000000a1", BasePath) {
			t.Errorf("logo of channel 1 in the stack: %+v, want its hash as v", l)
		}
	}
	if page.Series == nil || len(*page.Series) != 1 || (*page.Series)[0].RuleId != child || (*page.Series)[0].NewCount != nil ||
		(*page.Series)[0].KeepLast != nil || deref((*page.Series)[0].Bytes) != 4000 {
		b, _ := json.Marshal(page.Series)
		t.Errorf("stack of the child for the primary profile: %s, want 4000 bytes, no «Neu», no N", b)
	}
}
