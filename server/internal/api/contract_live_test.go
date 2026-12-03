package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Contract tests of live TV, concept 28 stage 1a (contract 1.46.0): the registry entries of the 45
// operations (merged into profileRegistry and adminRegistry, so TestContractCoversEveryOperation
// and the access tests cover them), the shape of the contract (AK-L-170, -174, -175, -180, -184,
// secrets write-only, x-clients and 426, no operation of a later stage) and the handlers against
// the live services of the fixture (404 without the right, lt routes 404 instead of 401, the
// session start, the live problems, 501 without the services). The fixture runs the real live
// services (contract_live_fixture_test.go); the flow against a running stream is in
// contract_live_sim_livetest_test.go (tag livetest, source simulator).

func init() {
	maps.Copy(profileRegistry, liveProfileRegistry)
	maps.Copy(adminRegistry, liveAdminRegistry)
}

// liveStatus is the want of a viewer entry: code with the right, the same 404 without it.
func liveStatus(code int) func(*vistest.Fixture, model.Profile) int {
	return func(f *vistest.Fixture, p model.Profile) int {
		if liveAllowed(f, p) {
			return code
		}
		return http.StatusNotFound
	}
}

var (
	liveCh1 = fmt.Sprint(liveChannel1)
	// livePlayBase and livePlayLT are a tune of a session that does not exist with a forged
	// token: 404 for everybody, whoever calls (the token alone authorises the lt routes); the
	// lt routes with a valid token are TestLiveSessionFlowSim.
	livePlayBase = "/live/play/" + liveUnknownSession + "/1/"
	livePlayLT   = "?lt=" + url.QueryEscape("forged-live-token")
)

// liveProfileRegistry covers the scoped live operations. The operations run in name order per
// profile: addLiveFavorite and removeLiveFavorite leave only the fixture favourite of P18
// (channel 2), so its setLiveFavoriteOrder with an empty order is 422. Tune, heartbeat, output and
// end use a session id that no session has (404 for everybody, like the radio registry); the lt
// routes a forged token of such a session. createLiveSession starts a real session whose channel
// has only a stream on loopback: it fails at once and answers 201 with state start_failed.
// TestLiveSessionFlowSim walks a session against the source simulator.
var liveProfileRegistry = map[string]profileCall{
	"getLiveHome": {contract: "GET /live/home", path: "/live/home", want: liveStatus(http.StatusOK)},
	"listLiveChannels": {contract: "GET /live/channels", path: "/live/channels?country=CH&country=DE&category=news&category=sports&sort=name&limit=50",
		want: liveStatus(http.StatusOK)},
	"getLiveChannelFacets": {contract: "GET /live/channels/facets", path: "/live/channels/facets?country=CH", want: liveStatus(http.StatusOK)},
	"getLiveChannel":       {contract: "GET /live/channels/{channelId}", path: "/live/channels/" + liveCh1, want: liveStatus(http.StatusOK)},
	"listLiveFavorites":    {contract: "GET /live/favorites", path: "/live/favorites", want: liveStatus(http.StatusOK)},
	"setLiveFavoriteOrder": {contract: "PUT /live/favorites", path: "/live/favorites", body: `{"channelIds":[]}`,
		want: func(f *vistest.Fixture, p model.Profile) int {
			if p.ID == f.P18.ID {
				return http.StatusUnprocessableEntity // the order lacks channel 2
			}
			return liveStatus(http.StatusNoContent)(f, p)
		}},
	"addLiveFavorite":         {contract: "PUT /live/favorites/{channelId}", path: "/live/favorites/" + liveCh1, want: liveStatus(http.StatusNoContent)},
	"removeLiveFavorite":      {contract: "DELETE /live/favorites/{channelId}", path: "/live/favorites/" + liveCh1, want: liveStatus(http.StatusNoContent)},
	"listLiveRecentChannels":  {contract: "GET /live/recent", path: "/live/recent", want: liveStatus(http.StatusOK)},
	"clearLiveRecentChannels": {contract: "DELETE /live/recent", path: "/live/recent", want: liveStatus(http.StatusNoContent)},
	"getLiveChannelLogo": {contract: "GET /live/images/channel/{id}/{size}", path: "/live/images/channel/" + liveCh1 + "/w256",
		want: liveStatus(http.StatusOK)},
	"createLiveSession": {contract: "POST /live/sessions", path: "/live/sessions", body: `{"channelId":` + liveCh1 + `}`,
		want: liveStatus(http.StatusCreated)},
	"tuneLiveSession": {contract: "POST /live/sessions/{sessionId}/tune", path: "/live/sessions/" + liveUnknownSession + "/tune",
		body: `{"channelId":` + liveCh1 + `}`, want: radioStatus(http.StatusNotFound)},
	"heartbeatLiveSession": {contract: "POST /live/sessions/{sessionId}/heartbeat", path: "/live/sessions/" + liveUnknownSession + "/heartbeat",
		body: `{"playing":true}`, want: radioStatus(http.StatusNotFound)},
	"setLiveSessionOutput": {contract: "PUT /live/sessions/{sessionId}/output", path: "/live/sessions/" + liveUnknownSession + "/output",
		body: `{"quality":"auto"}`, want: radioStatus(http.StatusNotFound)},
	"endLiveSession": {contract: "DELETE /live/sessions/{sessionId}", path: "/live/sessions/" + liveUnknownSession,
		want: radioStatus(http.StatusNotFound)},
	// Stage 4 (contract 1.51.0) through the fake of livetimeshiftfake_test.go: a session without a
	// session buffer is the same 404 as an unknown one.
	"seekLiveSession": {contract: "POST /live/sessions/{sessionId}/seek", path: "/live/sessions/" + liveUnknownSession + "/seek",
		body: `{"positionDateTime":1764500000000}`, want: radioStatus(http.StatusNotFound)},
	"getLivePlayMaster": {contract: "GET /live/play/{sessionId}/{tune}/index.m3u8", path: livePlayBase + "index.m3u8" + livePlayLT,
		want: radioStatus(http.StatusNotFound)},
	"getLivePlayMedia": {contract: "GET /live/play/{sessionId}/{tune}/media.m3u8", path: livePlayBase + "media.m3u8" + livePlayLT,
		want: radioStatus(http.StatusNotFound)},
	"getLivePlaySegment": {contract: "GET /live/play/{sessionId}/{tune}/seg/{gen}/{n}", path: livePlayBase + "seg/0/0" + livePlayLT,
		want: radioStatus(http.StatusNotFound)},
	// Stage 2 (contract 1.49.0) on the real programme guide of the fixture
	// (contract_live_epg_fixture_test.go): the guide, the day of channel 1, the running fixture
	// programme, a search, its image; a reminder of the next programme (201 per profile, reminders
	// are private to a profile), update and delete of an unknown reminder (404 for everybody).
	"getLiveGuide": {contract: "GET /live/guide", path: liveGuidePath, want: liveStatus(http.StatusOK)},
	"listLiveChannelProgrammes": {contract: "GET /live/channels/{channelId}/programmes",
		path: "/live/channels/" + liveCh1 + "/programmes?day=" + liveEPGDay + "&tz=Europe%2FZurich", want: liveStatus(http.StatusOK)},
	"getLiveProgramme":     {contract: "GET /live/programmes/{programmeRef}", path: "/live/programmes/" + liveRunningRef, want: liveStatus(http.StatusOK)},
	"searchLiveProgrammes": {contract: "GET /live/programmes", path: "/live/programmes?q=Fi&when=week&limit=20", want: liveStatus(http.StatusOK)},
	"getLiveProgrammeImage": {contract: "GET /live/images/programme/{id}/{size}", path: "/live/images/programme/" + liveEPGImageKey + "/w640",
		want: liveStatus(http.StatusOK)},
	"listLiveReminders": {contract: "GET /live/reminders", path: "/live/reminders?limit=50", want: liveStatus(http.StatusOK)},
	"createLiveReminder": {contract: "POST /live/reminders", path: "/live/reminders", body: `{"programmeRef":"` + liveNextRef + `","leadMinutes":15}`,
		want: liveStatus(http.StatusCreated)},
	"updateLiveReminder": {contract: "PATCH /live/reminders/{reminderId}", path: "/live/reminders/" + liveUnknownReminder, body: `{"leadMinutes":5}`,
		want: radioStatus(http.StatusNotFound)},
	"deleteLiveReminder": {contract: "DELETE /live/reminders/{reminderId}", path: "/live/reminders/" + liveUnknownReminder,
		want: radioStatus(http.StatusNotFound)},
}

// liveAdminRegistry covers the live administration with calls that change nothing the other
// entries read: unknown ids answer 404, an unsupported scheme 422, the conflicts of 08 3.7 and 3.8
// 409.
var liveAdminRegistry = map[string]adminCall{
	"getLiveOverview":     {contract: "GET /admin/live/overview", path: "/admin/live/overview", ownerStatus: http.StatusOK},
	"listLiveIngests":     {contract: "GET /admin/live/ingests", path: "/admin/live/ingests?reason=viewer&state=running", ownerStatus: http.StatusOK},
	"reconnectLiveIngest": {contract: "POST /admin/live/ingests/{channelId}/reconnect", path: "/admin/live/ingests/9999/reconnect", ownerStatus: http.StatusNotFound},
	"stopLiveIngest":      {contract: "DELETE /admin/live/ingests/{channelId}", path: "/admin/live/ingests/9999", ownerStatus: http.StatusNotFound},
	"getLiveDiagnostics":  {contract: "GET /admin/live/diagnostics", path: "/admin/live/diagnostics", ownerStatus: http.StatusOK},
	"listLiveEvents":      {contract: "GET /admin/live/events", path: "/admin/live/events?kind=disturbed&limit=10", ownerStatus: http.StatusOK},
	"listLiveSources":     {contract: "GET /admin/live/sources", path: "/admin/live/sources", ownerStatus: http.StatusOK},
	"createLiveSource": {contract: "POST /admin/live/sources", path: "/admin/live/sources",
		body: `{"kind":"m3u_url","name":"Tuner","url":"satip://tuner.invalid/"}`, ownerStatus: http.StatusUnprocessableEntity},
	"testLiveSource": {contract: "POST /admin/live/source-tests", path: "/admin/live/source-tests",
		body: `{"kind":"m3u_url","name":"Test","url":"https://iptv.invalid/list.m3u"}`, ownerStatus: http.StatusOK},
	"getLiveSource": {contract: "GET /admin/live/sources/{sourceId}", path: fmt.Sprint("/admin/live/sources/", liveSource), ownerStatus: http.StatusOK},
	"updateLiveSource": {contract: "PATCH /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"deleteLiveSource": {contract: "DELETE /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999?confirm=0", ownerStatus: http.StatusNotFound},
	// Contract 1.55.0 (ninth addendum to question 37): the proposal of the fixture's source reads
	// only; a token of another source is 422 token invalid before the source is looked up.
	"getLiveNetTargetProposal": {contract: "GET /admin/live/sources/{sourceId}/net-target-proposal",
		path: fmt.Sprint("/admin/live/sources/", liveSource, "/net-target-proposal"), ownerStatus: http.StatusOK},
	"acceptLiveNetTargetProposal": {contract: "POST /admin/live/sources/{sourceId}/net-target-proposal/accept",
		path: "/admin/live/sources/9999/net-target-proposal/accept?confirm=0", body: `{"token":"AQ"}`, ownerStatus: http.StatusUnprocessableEntity},
	"refreshLiveSource": {contract: "POST /admin/live/sources/{sourceId}/refresh", path: "/admin/live/sources/9999/refresh", ownerStatus: http.StatusNotFound},
	"listLiveSourceImports": {contract: "GET /admin/live/sources/{sourceId}/imports", path: fmt.Sprint("/admin/live/sources/", liveSource, "/imports"),
		ownerStatus: http.StatusOK},
	"getLiveSourceImport": {contract: "GET /admin/live/imports/{importId}", path: fmt.Sprint("/admin/live/imports/", liveImport), ownerStatus: http.StatusOK},
	"listLiveSourceImportItems": {contract: "GET /admin/live/imports/{importId}/items", path: fmt.Sprint("/admin/live/imports/", liveImport, "/items?kind=faulty"),
		ownerStatus: http.StatusOK},
	"uploadLiveFile": {contract: "PUT /admin/live/uploads/{kind}", path: "/admin/live/uploads/m3u", body: "#EXTM3U\n#EXTINF:-1,Fiktiv\nhttp://iptv.invalid/1.ts\n",
		header: map[string]string{"Content-Type": "application/octet-stream"}, ownerStatus: http.StatusCreated},
	"listAdminLiveChannels": {contract: "GET /admin/live/channels", path: "/admin/live/channels?status=available&sort=name&limit=50", ownerStatus: http.StatusOK},
	"getAdminLiveChannel":   {contract: "GET /admin/live/channels/{channelId}", path: fmt.Sprint("/admin/live/channels/", liveHidden), ownerStatus: http.StatusOK},
	"updateLiveChannel": {contract: "PATCH /admin/live/channels/{channelId}", path: "/admin/live/channels/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"endLiveChannelNow": {contract: "POST /admin/live/channels/{channelId}/end-now", path: "/admin/live/channels/" + liveCh1 + "/end-now?confirm=0",
		ownerStatus: http.StatusConflict},
	"deleteLiveChannel": {contract: "DELETE /admin/live/channels/{channelId}", path: "/admin/live/channels/" + liveCh1, ownerStatus: http.StatusConflict},
	"setLiveChannelStreams": {contract: "PUT /admin/live/channels/{channelId}/streams", path: "/admin/live/channels/9999/streams",
		body: `{"streamIds":[1]}`, ownerStatus: http.StatusNotFound},
	"testLiveChannelStream": {contract: "POST /admin/live/streams/{streamId}/test", path: fmt.Sprint("/admin/live/streams/", liveStream, "/test"),
		ownerStatus: http.StatusOK},
	"getLiveConfig": {contract: "GET /admin/live/config", path: "/admin/live/config", ownerStatus: http.StatusOK},
	// Stage 1b (contract 1.48.0) through the catalogue: the fixture import is not held, the group
	// of the fixture source cannot be deleted, a merge without confirm and an order of another set
	// are refused.
	"applyHeldLiveSourceImport": {contract: "POST /admin/live/imports/{importId}/apply", path: fmt.Sprint("/admin/live/imports/", liveImport, "/apply"),
		ownerStatus: http.StatusConflict},
	"bulkUpdateLiveChannels": {contract: "POST /admin/live/channels/bulk", path: "/admin/live/channels/bulk",
		body: `{"ids":[` + liveCh1 + `],"action":"set_language","value":"de"}`, ownerStatus: http.StatusOK},
	"splitLiveChannelStream": {contract: "POST /admin/live/channels/{channelId}/streams/{streamId}/split",
		path: "/admin/live/channels/9999/streams/1/split?confirm=0", ownerStatus: http.StatusNotFound},
	"previewLiveChannelMerge": {contract: "POST /admin/live/channels/merge/preview", path: "/admin/live/channels/merge/preview",
		body: fmt.Sprintf(`{"keepId":%d,"mergeIds":[%d]}`, liveChannel1, liveHidden), ownerStatus: http.StatusOK},
	"mergeLiveChannels": {contract: "POST /admin/live/channels/merge", path: "/admin/live/channels/merge",
		body: fmt.Sprintf(`{"keepId":%d,"mergeIds":[%d]}`, liveChannel1, liveHidden), ownerStatus: http.StatusConflict},
	"listLiveDuplicates": {contract: "GET /admin/live/duplicates", path: "/admin/live/duplicates?limit=20", ownerStatus: http.StatusOK},
	"dismissLiveDuplicate": {contract: "POST /admin/live/duplicates/dismiss", path: "/admin/live/duplicates/dismiss",
		body: `{"channelIds":[9998,9999]}`, ownerStatus: http.StatusNotFound},
	"uploadLiveChannelLogo": {contract: "PUT /admin/live/channels/{channelId}/logo", path: "/admin/live/channels/9999/logo", body: liveTestPNG,
		header: map[string]string{"Content-Type": "image/png"}, ownerStatus: http.StatusNotFound},
	"listLiveGroups":  {contract: "GET /admin/live/groups", path: "/admin/live/groups", ownerStatus: http.StatusOK},
	"createLiveGroup": {contract: "POST /admin/live/groups", path: "/admin/live/groups", body: `{"name":"Eigene"}`, ownerStatus: http.StatusCreated},
	"updateLiveGroup": {contract: "PATCH /admin/live/groups/{groupId}", path: "/admin/live/groups/9999", body: `{"visible":false}`,
		ownerStatus: http.StatusNotFound},
	"deleteLiveGroup": {contract: "DELETE /admin/live/groups/{groupId}", path: fmt.Sprint("/admin/live/groups/", liveGroupNews),
		ownerStatus: http.StatusConflict},
	"setLiveGroupOrder": {contract: "PUT /admin/live/groups/order", path: "/admin/live/groups/order", body: `{"groupIds":[]}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"updateLiveConfig": {contract: "PATCH /admin/live/config", path: "/admin/live/config", body: `{"reception":{"graceSeconds":5}}`, ownerStatus: http.StatusUnprocessableEntity},
	// Stage 2 (contract 1.49.0) on the real EPG services of the fixture: unknown EPG sources and
	// channels answer 404, the fixture source is not held, an order of another set and an
	// acceptance without channels or rank are refused.
	"listLiveEpgSources": {contract: "GET /admin/live/epg/sources", path: "/admin/live/epg/sources", ownerStatus: http.StatusOK},
	"testLiveEpgSource": {contract: "POST /admin/live/epg/source-tests", path: "/admin/live/epg/source-tests",
		body: `{"kind":"url","name":"Test","url":"https://epg.invalid/guide.xml.gz"}`, ownerStatus: http.StatusOK},
	"createLiveEpgSource": {contract: "POST /admin/live/epg/sources", path: "/admin/live/epg/sources", body: `{"kind":"url"}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"updateLiveEpgSource": {contract: "PATCH /admin/live/epg/sources/{epgSourceId}", path: "/admin/live/epg/sources/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"deleteLiveEpgSource":  {contract: "DELETE /admin/live/epg/sources/{epgSourceId}", path: "/admin/live/epg/sources/9999", ownerStatus: http.StatusNotFound},
	"refreshLiveEpgSource": {contract: "POST /admin/live/epg/sources/{epgSourceId}/refresh", path: "/admin/live/epg/sources/9999/refresh", ownerStatus: http.StatusNotFound},
	"acceptHeldLiveEpgImport": {contract: "POST /admin/live/epg/sources/{epgSourceId}/accept-held",
		path: fmt.Sprint("/admin/live/epg/sources/", liveEPGSource, "/accept-held"), ownerStatus: http.StatusConflict},
	"setLiveEpgSourceOrder": {contract: "PUT /admin/live/epg/sources/order", path: "/admin/live/epg/sources/order", body: `{"epgSourceIds":[]}`,
		ownerStatus: http.StatusUnprocessableEntity},
	"listLiveEpgImports": {contract: "GET /admin/live/epg/sources/{epgSourceId}/imports",
		path: fmt.Sprint("/admin/live/epg/sources/", liveEPGSource, "/imports"), ownerStatus: http.StatusOK},
	"listLiveEpgMappings": {contract: "GET /admin/live/epg/mappings", path: "/admin/live/epg/mappings?mode=missing&mode=orphaned&limit=50",
		ownerStatus: http.StatusOK},
	"setLiveEpgMapping": {contract: "PUT /admin/live/epg/mappings/{channelId}", path: "/admin/live/epg/mappings/9999", body: `{"mode":"none"}`,
		ownerStatus: http.StatusNotFound},
	"removeLiveEpgMapping": {contract: "DELETE /admin/live/epg/mappings/{channelId}", path: "/admin/live/epg/mappings/9999",
		ownerStatus: http.StatusNotFound},
	"acceptLiveEpgSuggestions": {contract: "POST /admin/live/epg/mappings/accept-suggestions", path: "/admin/live/epg/mappings/accept-suggestions",
		body: `{}`, ownerStatus: http.StatusUnprocessableEntity},
	"runLiveEpgAutoMapping": {contract: "POST /admin/live/epg/mappings/auto", path: "/admin/live/epg/mappings/auto", ownerStatus: http.StatusOK},
	"searchLiveEpgChannels": {contract: "GET /admin/live/epg/channels", path: "/admin/live/epg/channels?q=fiktiv&limit=10", ownerStatus: http.StatusOK},
	// Stage 3 (contract 1.50.0) through the catalogue and the stream management: a new schedule,
	// an unknown schedule and a channel without a running receiver answer 404 (the default
	// schedule's 409 is in TestLiveReceptionSchedules).
	"listLiveSchedules": {contract: "GET /admin/live/schedules", path: "/admin/live/schedules", ownerStatus: http.StatusOK},
	"createLiveSchedule": {contract: "POST /admin/live/schedules", path: "/admin/live/schedules",
		body: `{"name":"Fiktiv-Morgens","windows":[{"weekdays":[1,2,3,4,5],"from":"06:00","to":"09:00"}]}`, ownerStatus: http.StatusCreated},
	"updateLiveSchedule": {contract: "PATCH /admin/live/schedules/{scheduleId}", path: "/admin/live/schedules/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"deleteLiveSchedule": {contract: "DELETE /admin/live/schedules/{scheduleId}", path: "/admin/live/schedules/9999",
		ownerStatus: http.StatusNotFound},
	"switchLiveIngestSource": {contract: "POST /admin/live/ingests/{channelId}/next-source", path: "/admin/live/ingests/9999/next-source",
		ownerStatus: http.StatusNotFound},
	// Stage 4 (contract 1.51.0) through the location «Timeshift» (storage.Manager) and the pool of
	// session buffers of the fixture, as in main: a folder outside the candidates is 422 at the
	// check and at the move, and nothing changes (rule 4: no free typing); the checks of a candidate
	// are TestLiveTimeshiftStorageRoles.
	"getLiveStorage":            {contract: "GET /admin/live/storage", path: "/admin/live/storage", ownerStatus: http.StatusOK},
	"listLiveStorageCandidates": {contract: "GET /admin/live/storage/candidates", path: "/admin/live/storage/candidates", ownerStatus: http.StatusOK},
	"validateLiveStorageLocation": {contract: "POST /admin/live/storage/{role}/validate", path: "/admin/live/storage/timeshift/validate",
		body: `{"path":"/mnt/fiktiv-nirgends/timeshift"}`, ownerStatus: http.StatusUnprocessableEntity},
	"setLiveStorageLocation": {contract: "PUT /admin/live/storage/{role}", path: "/admin/live/storage/timeshift",
		body: `{"path":"/mnt/fiktiv-nirgends/timeshift"}`, ownerStatus: http.StatusUnprocessableEntity},
	"updateLiveStorageLocation": {contract: "PATCH /admin/live/storage/{role}", path: "/admin/live/storage/timeshift",
		body: `{"reserve":{"pct":5}}`, ownerStatus: http.StatusOK},
	"checkLiveStorageLocation": {contract: "POST /admin/live/storage/{role}/check", path: "/admin/live/storage/timeshift/check",
		ownerStatus: http.StatusOK},
	"cleanupLiveStorage": {contract: "POST /admin/live/storage/cleanup", path: "/admin/live/storage/cleanup", ownerStatus: http.StatusOK},
}

// liveContract returns the parsed contract and its live operations (paths below /live and
// /admin/live) by operationId.
func liveContract(t *testing.T) (map[string]any, map[string]map[string]any) {
	t.Helper()
	data, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	doc := parseYAML(t, data)
	ops := map[string]map[string]any{}
	paths, _ := doc["paths"].(map[string]any)
	for path, item := range paths {
		if !strings.HasPrefix(path, "/live/") && !strings.HasPrefix(path, "/admin/live/") {
			continue
		}
		methods, _ := item.(map[string]any)
		for _, m := range httpMethods {
			if op, ok := methods[m].(map[string]any); ok {
				op["x-path"], op["x-method"] = path, m
				ops[fmt.Sprint(op["operationId"])] = op
			}
		}
	}
	return doc, ops
}

// liveSchemas returns the names of the schemas the live operations reach through $ref, and the
// schemas of contract 1.46.0 that start with Live or AdminLive.
func liveSchemas(doc map[string]any, ops map[string]map[string]any) []string {
	seen := map[string]bool{}
	var walk func(node any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if ref, ok := n["$ref"].(string); ok && strings.HasPrefix(ref, "#/components/schemas/") {
				name := strings.TrimPrefix(ref, "#/components/schemas/")
				if !seen[name] {
					seen[name] = true
					walk(resolve(doc, ref))
				}
			}
			for k, v := range n {
				if k != "$ref" {
					walk(v)
				}
			}
		case []any:
			for _, v := range n {
				walk(v)
			}
		}
	}
	for _, op := range ops {
		walk(op)
	}
	schemas, _ := resolve(doc, "#/components/schemas").(map[string]any)
	for name := range schemas {
		if strings.HasPrefix(name, "Live") || strings.HasPrefix(name, "AdminLive") {
			if !seen[name] {
				seen[name] = true
				walk(schemas[name])
			}
		}
	}
	out := slices.Collect(maps.Keys(seen))
	sort.Strings(out)
	return out
}

// propertyNames returns every property name of a schema, through allOf, items and nested objects.
func propertyNames(doc map[string]any, node any, depth int) []string {
	if depth > 8 {
		return nil
	}
	m, _ := node.(map[string]any)
	if m == nil {
		return nil
	}
	var out []string
	if ref, ok := m["$ref"].(string); ok && depth > 0 {
		_ = ref // a referenced schema is checked on its own
		return nil
	}
	if props, ok := m["properties"].(map[string]any); ok {
		for k, v := range props {
			out = append(out, k)
			out = append(out, propertyNames(doc, v, depth+1)...)
		}
	}
	for _, part := range asList(m["allOf"]) {
		out = append(out, propertyNames(doc, part, depth+1)...)
	}
	if items, ok := m["items"]; ok {
		out = append(out, propertyNames(doc, items, depth+1)...)
	}
	return out
}

// The live operations of stage 1a: exactly 45 (08 2.13), five of them binary routes in
// binaryRoutes, resolveLiveNetTarget of stage H (contract 1.47.0, 18 4.6), the 13 of stage 1b
// (contract 1.48.0, 18 4.3), uploadLiveChannelLogo a binary route too, and the 24 of stage 2
// (contract 1.49.0, 18 4.4: programme 5 with the binary route getLiveProgrammeImage, reminders 4,
// EPG administration 15), the 5 of stage 3 (contract 1.50.0, 18 4.5: switchLiveIngestSource and
// the four schedule operations, admin) and the 7 of stage 4 (contract 1.51.0, 18 4.7:
// seekLiveSession, scoped, and the six storage operations, admin) and the 12 below /live and
// /admin/live of stage 5 (contract 1.52.0, 18 4.8: the 11 recording operations, scoped, and
// deleteLiveOrphanRecordingFiles, admin; the 13th, getProfileLiveUsage, lies below /profiles) and
// the 7 rule operations of stage 6 (contract 1.53.0, 18 4.9, 08 2.5, scoped); viewers scoped with
// x-clients [app, tv] and 426, the administration admin without x-clients; tags live and
// live-admin; contract version 1.56.0 (1.54.0, seventh addendum to question 37: source_off and
// interfaceMissing, no new operation; 1.55.0, ninth addendum: summary rows per /28 and the two
// operations of the proposal of fixed targets, admin; 1.56.0, tenth addendum: the bulk action
// delete, no new operation).
func TestLiveContractOperations(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	if v := fmt.Sprint(resolve(doc, "#/info").(map[string]any)["version"]); v != "1.56.0" {
		t.Errorf("info.version %s, want 1.56.0", v)
	}
	if len(ops) != 117 {
		t.Errorf("%d live operations, want 117 (08 2.13 stage 1a, 18 4.6 stage H, 18 4.3 stage 1b, 18 4.4 stage 2, 18 4.5 stage 3, 18 4.7 stage 4, 18 4.8 stage 5, 18 4.9 stage 6, ninth addendum)", len(ops))
	}
	binary := 0
	for route := range binaryRoutes {
		if _, path, _ := strings.Cut(route, " "); strings.HasPrefix(path, BasePath+"/live/") || strings.HasPrefix(path, BasePath+"/admin/live/") {
			binary++
		}
	}
	if binary != 7 {
		t.Errorf("%d live binary routes, want 7", binary)
	}
	for id, op := range ops {
		path := fmt.Sprint(op["x-path"])
		vis, tags := fmt.Sprint(op["x-visibility"]), fmt.Sprint(op["tags"])
		responses, _ := op["responses"].(map[string]any)
		_, has426 := responses["426"]
		switch {
		case strings.HasPrefix(path, "/live/"):
			if vis != "scoped" || !slices.Equal(clientList(op), []string{clientApp, clientTV}) || tags != "[live]" || !has426 {
				t.Errorf("%s: x-visibility %s, x-clients %v, tags %s, 426 %v; want scoped, [app tv], [live], 426", id, vis, clientList(op), tags, has426)
			}
		default:
			if vis != "admin" || op["x-clients"] != nil || tags != "[live-admin]" {
				t.Errorf("%s: x-visibility %s, x-clients %v, tags %s; want admin without x-clients, [live-admin]", id, vis, op["x-clients"], tags)
			}
		}
	}
	// Stage 6 (18 4.9, 08 2.5): the seven rule operations; the planning of the appointments is a
	// job (livetv.dvr.expand), no operation.
	for _, id := range liveRuleOps {
		if _, ok := ops[id]; !ok {
			t.Errorf("operation %s of stage 6 missing", id)
		}
	}
	if _, ok := ops["expandLiveRecordingRule"]; ok {
		t.Error("expandLiveRecordingRule: the appointments are planned by the job livetv.dvr.expand, no operation")
	}
}

// nameWords splits a name of the contract into lower-case words at case changes and at every
// character that is no letter or digit (getLivePlayMaster → get live play master).
func nameWords(name string) []string {
	var words []string
	cur := []rune{}
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			flush()
			cur = append(cur, r)
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return words
}

// checkNoNames reports every name that matches a word of the list of exclusions.
func checkNoNames(t *testing.T, what string, names []string, forbidden *regexp.Regexp) {
	t.Helper()
	for _, n := range names {
		if forbidden.MatchString(n) {
			t.Errorf("%s: %q (list of exclusions, concept 28)", what, n)
		}
	}
}

// liveNames lists the operation ids, parameter names, schema names and property names of live TV.
func liveNames(doc map[string]any, ops map[string]map[string]any) (opNames, params, schemaNames, props []string) {
	for id, op := range ops {
		opNames = append(opNames, id, fmt.Sprint(op["x-path"]))
		for _, raw := range asList(op["parameters"]) {
			p, _ := raw.(map[string]any)
			if ref, ok := p["$ref"].(string); ok {
				p, _ = resolve(doc, ref).(map[string]any)
			}
			params = append(params, fmt.Sprint(p["name"]))
		}
	}
	schemaNames = liveSchemas(doc, ops)
	for _, name := range schemaNames {
		props = append(props, propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0)...)
	}
	return
}

// AK-L-170 (no catch-up, no archive), AK-L-174 (exactly one channel per tune, no multi-view),
// AK-L-175 (exactly the source kinds of LTV-003, no tuner), AK-L-180 (no limit, subscription,
// expiry or consumption per source), AK-L-184 (exactly the switch «Live-TV», no rights per channel
// or group): negative checks on the names of the contract.
func TestLiveContractExclusions(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	opNames, params, schemaNames, props := liveNames(doc, ops)
	all := slices.Concat(opNames, params, schemaNames, props)

	// AK-L-170: no operation, parameter or field with catchup, archive, utc or lutc (as a word of
	// the name: «outcome» is no «utc»). Since stage 4 (contract 1.51.0) timeshift and seek are
	// allowed: the personal timeshift of one tune, never an archive of the server (rule 11).
	for _, n := range all {
		w := nameWords(n)
		joined := strings.Join(w, "")
		if strings.Contains(joined, "catchup") ||
			slices.ContainsFunc(w, func(x string) bool { return x == "utc" || x == "lutc" || x == "archive" }) {
			t.Errorf("catch-up: %q (list of exclusions, concept 28)", n)
		}
	}
	// AK-L-174: one channel, no multi-view, picture in picture or second player.
	checkNoNames(t, "multi-view", all, regexp.MustCompile(`(?i)multi.?view|pip|picture.?in|second.?player|mosaic`))
	// Since stage 5 a session plays exactly one channel or one recording (08 3.4): LiveSessionRequest
	// has no required field, the handler answers 422 for both or neither (TestLiveRecordingSessionRequest).
	for _, name := range []string{"LiveSessionRequest", "LiveTuneRequest"} {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		props, _ := s["properties"].(map[string]any)
		ch, _ := props["channelId"].(map[string]any)
		want := "[channelId]"
		if name == "LiveSessionRequest" {
			want = "<nil>"
		}
		if ch["type"] != "integer" || fmt.Sprint(s["required"]) != want {
			t.Errorf("%s: channelId %v, required %v; want exactly one integer channel id, required %s", name, ch, s["required"], want)
		}
		for k := range props {
			if strings.Contains(strings.ToLower(k), "channel") && k != "channelId" {
				t.Errorf("%s has a further channel field %q", name, k)
			}
		}
	}
	// AK-L-175: exactly the kinds of LTV-003; no tuner, SAT>IP, DVB, HDHomeRun, TVHeadend.
	kind, _ := resolve(doc, "#/components/schemas/LiveSourceKind").(map[string]any)
	if got := fmt.Sprint(kind["enum"]); got != "[m3u_url m3u_file xtream single]" {
		t.Errorf("LiveSourceKind %s, want [m3u_url m3u_file xtream single]", got)
	}
	for _, n := range all {
		w := nameWords(n)
		joined := strings.Join(w, "")
		if strings.Contains(joined, "satip") || strings.Contains(joined, "hdhomerun") || strings.Contains(joined, "tvheadend") ||
			slices.ContainsFunc(w, func(x string) bool {
				return x == "tuner" || x == "tuners" || x == "dvb" || x == "frontend" || x == "discover"
			}) {
			t.Errorf("tuner: %q (list of exclusions, concept 28)", n)
		}
	}
	// AK-L-180: no connection limit, subscription, expiry, consumption or reservation per source.
	var sourceProps []string
	for _, name := range []string{"LiveSource", "LiveSourceWrite", "LiveSourceTestRequest", "LiveSourceTest", "AdminLiveStream", "LiveSourceRuntime"} {
		sourceProps = append(sourceProps, propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0)...)
	}
	checkNoNames(t, "limit per source", sourceProps,
		regexp.MustCompile(`(?i)limit|connection|subscri|abo|expir|valid.?until|consum|usage|quota|reserv|max`))
	for _, name := range []string{"LiveImportState", "LiveAccessState", "LiveIngestState"} {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if strings.Contains(fmt.Sprint(s["enum"]), "limit") {
			t.Errorf("%s stores a state «limit»: %v", name, s["enum"])
		}
	}
	// AK-L-184: exactly the switch «Live-TV», since stage 4 «Timeshift» and since stage 5 «Aufnahmen»
	// with the quota of the account; groups are display only; no allowed channels or groups.
	rights, _ := resolve(doc, "#/components/schemas/LiveRights").(map[string]any)
	if got := slices.Sorted(maps.Keys(rights["properties"].(map[string]any))); !slices.Equal(got,
		[]string{"profileRecordings", "reason", "recordings", "timeshift", "tv"}) {
		t.Errorf("LiveRights properties %v, want [profileRecordings reason recordings timeshift tv]", got)
	}
	for name, want := range map[string][]string{
		"AccountLiveRights":       {"overQuota", "quotaBytes", "recordings", "recordingsCount", "timeshift", "tv", "usedBytes"},
		"AccountLiveRightsUpdate": {"quotaBytes", "recordings", "timeshift", "tv"}} {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if got := slices.Sorted(maps.Keys(s["properties"].(map[string]any))); !slices.Equal(got, want) {
			t.Errorf("%s properties %v, want %v", name, got, want)
		}
	}
	var rightsProps []string
	for _, name := range []string{"Profile", "ProfileRequest", "ProfileUpdate", "AdminAccount", "AccountAccessUpdate", "Invitation",
		"InvitationRequest", "SessionInfo", "LiveRights", "AccountLiveRights"} {
		rightsProps = append(rightsProps, propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0)...)
	}
	checkNoNames(t, "rights per channel", rightsProps, regexp.MustCompile(`(?i)allowed|channelIds|groupIds|liveChannels|liveGroups`))
	var liveRightProps []string
	for _, p := range rightsProps {
		if strings.Contains(strings.ToLower(p), "live") {
			liveRightProps = append(liveRightProps, p)
		}
	}
	slices.Sort(liveRightProps)
	if want := []string{"canLiveRecord", "canLiveRecord", "canLiveRecord", "canLiveTimeshift", "canLiveTimeshift", "canLiveTimeshift",
		"canLiveTv", "canLiveTv", "canLiveTv", "live", "live", "live", "live", "live", "liveCapped"}; !slices.Equal(liveRightProps, want) {
		t.Errorf("live rights fields %v, want %v", liveRightProps, want)
	}
}

// 08 1.4 (T-28): secrets of a source are write-only in every request schema, and no response
// schema of live TV has a field for an address, a user, a password, a header value or a user agent.
func TestLiveContractSecretsWriteOnly(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	secret := regexp.MustCompile(`^(url|username|password|userAgent|value)$`)
	for _, name := range []string{"LiveSourceWrite", "LiveSourceHeaderWrite", "LiveChannelUpdate", "LiveEpgSourceWrite"} {
		var check func(node any, path string)
		check = func(node any, path string) {
			m, _ := node.(map[string]any)
			props, _ := m["properties"].(map[string]any)
			for k, v := range props {
				pm, _ := v.(map[string]any)
				if secret.MatchString(k) && pm["writeOnly"] != true {
					t.Errorf("%s.%s%s is not writeOnly", name, path, k)
				}
				check(v, path+k+".")
			}
		}
		check(resolve(doc, "#/components/schemas/"+name), "")
	}
	// LiveBulkRequest.value is a country, language or category of a bulk change, no secret.
	write := map[string]bool{"LiveSourceWrite": true, "LiveSourceHeaderWrite": true, "LiveChannelUpdate": true, "LiveSourceTestRequest": true,
		"LiveBulkRequest": true, "LiveEpgSourceWrite": true, "LiveEpgSourceTestRequest": true}
	for _, name := range liveSchemas(doc, ops) {
		if write[name] {
			continue
		}
		for _, p := range propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0) {
			allowed := (p == "url" && name == "LiveImageRef") || (p == "value" && name == "LiveFacetCount")
			if regexp.MustCompile(`(?i)^(url|username|password|useragent|headers|headervalues?|value)$`).MatchString(p) && !allowed {
				t.Errorf("response schema %s has the field %q (T-28)", name, p)
			}
		}
	}
}

// liveFixture is the profile fixture with the live services.
func liveFixture(t *testing.T) profileFixture {
	t.Helper()
	return newProfileFixture(t)
}

// Without the right every viewer operation answers the same 404 as an unknown channel, and a
// session without a chosen profile 403 profile_required (the middleware, 08 3.1).
func TestLiveWithoutRight404(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	for _, call := range []struct{ method, path, body string }{
		{http.MethodGet, "/live/home", ""},
		{http.MethodGet, "/live/channels", ""},
		{http.MethodGet, "/live/channels/" + liveCh1, ""},
		{http.MethodGet, "/live/channels/9999", ""},
		{http.MethodPost, "/live/sessions", `{"channelId":` + liveCh1 + `}`},
		{http.MethodGet, "/live/images/channel/" + liveCh1 + "/w256", ""},
	} {
		var bodies []string
		for _, token := range []string{"p12", "p6", "pg"} {
			rec := send(t, pf.h, call.method, BasePath+call.path, token, call.body, nil)
			if rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
				t.Errorf("%s %s as %s: %d %s, want 404 not_found", call.method, call.path, token, rec.Code, rec.Body.String())
			}
			var p gen.Problem
			decode(t, rec, &p)
			p.Instance = nil
			b, _ := json.Marshal(p)
			bodies = append(bodies, string(b))
		}
		// Same body for «no right» and «unknown channel» (08 3.1).
		unknown := send(t, pf.h, http.MethodGet, BasePath+"/live/channels/9999", "p18", "", nil)
		var p gen.Problem
		decode(t, unknown, &p)
		p.Instance = nil
		b, _ := json.Marshal(p)
		if bodies[0] != string(b) {
			t.Errorf("%s: body without the right %s differs from an unknown channel %s", call.path, bodies[0], b)
		}
		rec := send(t, pf.h, call.method, BasePath+call.path, "none", call.body, nil)
		if rec.Code != http.StatusForbidden || problemCode(t, rec) != "profile_required" {
			t.Errorf("%s without a profile: %d %s, want 403 profile_required", call.path, rec.Code, rec.Body.String())
		}
	}
	// A disabled channel is invisible for a viewer with the right; its logo too, but not for an
	// administrator with the primary profile (S-4).
	if rec := send(t, pf.h, http.MethodGet, BasePath+"/live/channels/"+fmt.Sprint(liveHidden), "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("disabled channel for PG18: %d", rec.Code)
	}
	logo := BasePath + "/live/images/channel/" + fmt.Sprint(liveHidden) + "/w96"
	if rec := send(t, pf.h, http.MethodGet, logo, "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("logo of a disabled channel for PG18: %d", rec.Code)
	}
	// The catalogue stores PNG only (live/catalog logo.go): a request that accepts WebP gets PNG.
	if rec := send(t, pf.h, http.MethodGet, logo, "p18", "", map[string]string{"Accept": "image/webp"}); rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Type") != "image/png" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") ||
		rec.Body.String() != string(liveFixtureLogo) {
		t.Errorf("logo of a disabled channel for the administrator: %d %v", rec.Code, rec.Header())
	}
}

// sendPlain sends a request without cookie and CSRF header, as a player does on the lt routes.
func sendPlain(t *testing.T, h http.Handler, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// A live session on a channel whose only stream the catalogue never connects (loopback, «Ziel im
// Heimnetz nicht freigegeben»): createLiveSession answers 201 with state start_failed and the
// stable start error, the session stays open and may tune again, another profile's heartbeat on
// it is 404, the own ended one 410; the lt routes answer 404 (never 401) for a forged or missing
// token, and the playlist of a failed tune is 404 too. The flow with a running stream is
// TestLiveSessionFlowSim (tag livetest).
func TestLiveSessionStartFailed(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", `{"channelId":`+liveCh1+`}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	if ls.Kind != gen.LiveSessionKindLive || ls.Tune != 1 || ls.HeartbeatSeconds != 10 || ls.Channel == nil || ls.Channel.Id != liveChannel1 ||
		!strings.HasPrefix(ls.PlaylistUrl, BasePath+"/live/play/"+ls.Id+"/1/index.m3u8?lt=") {
		t.Fatalf("session %+v", ls)
	}
	// A missing confirmation is not an outage (contract 1.50.0): a start error and a channel state of
	// their own.
	if ls.State != gen.LiveSessionStateStartFailed || ls.StartError == nil || ls.StartError.Code != gen.LiveChannelNotPermitted {
		t.Errorf("state %s, start error %+v; want start_failed with live_channel_not_permitted", ls.State, ls.StartError)
	}
	var list gen.LiveChannelPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/channels", "p18", "", nil), &list)
	if len(list.Items) == 0 {
		t.Error("no channels in the list")
	}
	for _, c := range list.Items {
		if c.State != gen.LiveChannelStateNotPermitted {
			t.Errorf("channel %d: state %s, want not_permitted", c.Id, c.State)
		}
	}
	if strings.Contains(rec.Body.String(), liveFixtureSecret) || strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Errorf("session answer carries an address: %s", rec.Body.String())
	}
	u, _ := url.Parse(ls.PlaylistUrl)
	lt := u.Query().Get("lt")
	base := BasePath + "/live/play/" + ls.Id + "/1/"
	for name, path := range map[string]string{
		"no token":        base + "index.m3u8",
		"forged token":    base + "index.m3u8?lt=forged",
		"other tune":      BasePath + "/live/play/" + ls.Id + "/2/index.m3u8?lt=" + url.QueryEscape(lt),
		"bad tune":        BasePath + "/live/play/" + ls.Id + "/01/index.m3u8?lt=" + url.QueryEscape(lt),
		"unknown session": BasePath + "/live/play/" + liveUnknownSession + "/1/index.m3u8?lt=" + url.QueryEscape(lt),
		"bad segment":     base + "seg/0/x?lt=" + url.QueryEscape(lt),
	} {
		if rec := sendPlain(t, h, path, nil); rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s: %d %s, want 404 not_found (never 401)", name, rec.Code, rec.Body.String())
		}
	}
	hbPath := BasePath + "/live/sessions/" + ls.Id + "/heartbeat"
	var hb gen.LiveHeartbeat
	beat := send(t, h, http.MethodPost, hbPath, "p18", `{"playing":false}`, nil)
	decode(t, beat, &hb)
	if beat.Code != http.StatusOK || hb.State != gen.LiveSessionStateStartFailed || hb.ExpiresInSeconds != 60 {
		t.Errorf("heartbeat: %d %s", beat.Code, beat.Body.String())
	}
	if rec := send(t, h, http.MethodPost, hbPath, "pg18", `{}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("heartbeat on another profile's session: %d %s, want 404", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/tune", "p18", `{"channelId":[1,2]}`, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("tune with two channels: %d %s, want 400 (AK-L-174)", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/sessions/"+ls.Id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("end: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/live/sessions/"+ls.Id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Errorf("end again: %d, want 204 (idempotent)", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, hbPath, "p18", `{}`, nil); rec.Code != http.StatusGone || problemCode(t, rec) != "live_session_gone" {
		t.Errorf("heartbeat after the end: %d %s, want 410 live_session_gone", rec.Code, rec.Body.String())
	}
	// A foreign ended session is 404, not 410 (AK-L-346).
	if rec := send(t, h, http.MethodPost, hbPath, "pg18", `{}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("heartbeat on another profile's ended session: %d, want 404", rec.Code)
	}
}

// The live problems of 08 3.1 through the administration: the confirmation of a source change,
// «sofort beenden» on an enabled channel and with a changed number, an upload that is no list.
func TestLiveAdminProblems(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	source := BasePath + "/admin/live/sources/" + fmt.Sprint(liveSource)
	rec := send(t, h, http.MethodPatch, source, "p18", `{"url":"https://iptv.invalid/neu.m3u","password":"geheim"}`, nil)
	var p gen.Problem
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Code != "live_conflict" || p.Reason == nil || *p.Reason != "confirm_running" ||
		p.Extensions == nil || (*p.Extensions)["viewers"] != 0 {
		t.Errorf("source change without confirm: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPatch, source+"?confirm=0", "p18", `{"url":"https://iptv.invalid/neu.m3u","password":"geheim"}`, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "geheim") || strings.Contains(rec.Body.String(), "neu.m3u") {
		t.Errorf("source change with confirm: %d %s (no secret in the answer)", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/channels/"+liveCh1+"/end-now?confirm=0", "p18", "", nil)
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Reason == nil || *p.Reason != "active" {
		t.Errorf("end-now on an enabled channel: %d %s", rec.Code, rec.Body.String())
	}
	hidden := BasePath + "/admin/live/channels/" + fmt.Sprint(liveHidden) + "/end-now"
	rec = send(t, h, http.MethodPost, hidden+"?confirm=3", "p18", "", nil)
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Reason == nil || *p.Reason != "changed" {
		t.Errorf("end-now with a changed number: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPost, hidden+"?confirm=0", "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("end-now on a disabled channel: %d %s", rec.Code, rec.Body.String())
	}
	upload := BasePath + "/admin/live/uploads/m3u"
	// The upload stores any content for an hour; the import recognises the list by its content
	// and fails with not_a_playlist (07 7.3).
	if rec = send(t, h, http.MethodPut, upload, "p18", "no list", map[string]string{"Content-Type": "application/octet-stream"}); rec.Code != http.StatusCreated {
		t.Errorf("upload of no list: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPut, BasePath+"/admin/live/uploads/csv", "p18", "#EXTM3U", nil); rec.Code != http.StatusNotFound {
		t.Errorf("upload of an unknown kind: %d, want 404", rec.Code)
	}
	// AK-L-175: an address with a tuner scheme is «Protokoll nicht unterstützt», no source.
	for i, scheme := range []string{"hdhomerun://tuner.invalid/1", "satip://tuner.invalid/", "dvb://0"} {
		if i > 0 {
			time.Sleep(1100 * time.Millisecond) // one test of a source per second (08 8)
		}
		rec = send(t, h, http.MethodPost, BasePath+"/admin/live/source-tests", "p18", `{"kind":"single","name":"T","url":"`+scheme+`"}`, nil)
		var test gen.LiveSourceTest
		decode(t, rec, &test)
		if rec.Code != http.StatusOK || test.Result != gen.LiveSourceTestResultError || test.Error == nil || *test.Error != gen.LiveSourceTestErrorUnsupportedScheme {
			t.Errorf("test of %s: %d %s", scheme, rec.Code, rec.Body.String())
		}
	}
	var sources []gen.LiveSource
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/sources", "p18", "", nil), &sources)
	if len(sources) != 1 || !sources[0].HasCredentials || !slices.Equal(sources[0].HeaderNames, []string{"X-Fake"}) {
		t.Errorf("sources %+v", sources)
	}
}

// The live problems that only a running service produces map to their status, code, header and
// extensions (08 3.1).
func TestLiveProblemMapping(t *testing.T) {
	t.Parallel()
	p := problems{log: vistest.Logger()}
	for _, c := range []struct {
		err    error
		status int
		code   string
		retry  string
		ext    map[string]int
	}{
		{&model.LiveTooFastError{RetryAfter: 1500 * time.Millisecond}, http.StatusTooManyRequests, "live_too_fast", "2", nil},
		{model.ErrLiveTooFast, http.StatusTooManyRequests, "live_too_fast", "1", nil},
		{&model.LiveCapacityError{Limit: 8}, http.StatusServiceUnavailable, "live_capacity", "30", map[string]int{"limit": 8}},
		{model.ErrLiveSuperseded, http.StatusConflict, "live_superseded", "", nil},
		{model.ErrLiveImportRunning, http.StatusConflict, "live_import_running", "", nil},
		{model.ErrLiveSessionGone, http.StatusGone, "live_session_gone", "", nil},
		{&model.LiveConflictError{Reason: model.LiveConflictHasSource}, http.StatusConflict, "live_conflict", "", nil},
		{&model.StreamLimitError{MaxStreams: 1, ActiveStreams: 1}, http.StatusConflict, "stream_limit_reached", "", map[string]int{"maxStreams": 1, "activeStreams": 1}},
		{model.ErrTranscodeBusy, http.StatusServiceUnavailable, "transcode_busy", "30", nil},
		{model.ErrNotFound, http.StatusNotFound, "not_found", "", nil},
	} {
		rec := httptest.NewRecorder()
		p.mapLiveError(rec, httptest.NewRequest(http.MethodPost, BasePath+"/live/sessions", nil), c.err)
		var body gen.Problem
		decode(t, rec, &body)
		if rec.Code != c.status || body.Code != c.code || rec.Header().Get("Retry-After") != c.retry {
			t.Errorf("%v: %d %s Retry-After %q", c.err, rec.Code, body.Code, rec.Header().Get("Retry-After"))
		}
		if c.ext != nil && (body.Extensions == nil || !maps.Equal(*body.Extensions, c.ext)) {
			t.Errorf("%v: extensions %v, want %v", c.err, body.Extensions, c.ext)
		}
	}
}

// Without the live services the JSON operations, the logo and the upload answer 501 and the lt
// routes 404.
func TestLiveWithoutServices(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	o := pf.opts
	o.Live, o.LiveAdmin = nil, nil
	h := NewHandler(o)
	for _, c := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/live/home", "", http.StatusNotImplemented},
		{http.MethodPost, "/live/sessions", `{"channelId":1}`, http.StatusNotImplemented},
		{http.MethodGet, "/live/images/channel/1/w96", "", http.StatusNotImplemented},
		{http.MethodGet, "/admin/live/sources", "", http.StatusNotImplemented},
		{http.MethodPut, "/admin/live/uploads/m3u", "#EXTM3U", http.StatusNotImplemented},
		{http.MethodGet, livePlayBase + "index.m3u8" + livePlayLT, "", http.StatusNotFound},
		{http.MethodGet, livePlayBase + "seg/0/0" + livePlayLT, "", http.StatusNotFound},
	} {
		if rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, nil); rec.Code != c.status {
			t.Errorf("%s %s: %d %s, want %d", c.method, c.path, rec.Code, rec.Body.String(), c.status)
		}
	}
}

// Contract 1.54.0 (seventh addendum to question 37, points 7 and 8) on the wire: the viewers see
// source_off for a channel whose only source the administrator turned off, the administration
// lists, filters and counts it under source_off, and a source shows interfaceMissing. A source with
// a confirmed udp target and without a listening interface is stored when it is off, but turning it
// on answers 422 with the field enabled and the code interface_missing; with an interface it turns
// on.
func TestLiveContractSourceOffAndInterfaceMissing(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	doc, _ := liveContract(t)
	for schema, value := range map[string]string{"LiveChannelState": "source_off", "AdminLiveChannelStatus": "source_off"} {
		enum := fmt.Sprint(resolve(doc, "#/components/schemas/"+schema).(map[string]any)["enum"])
		if !strings.Contains(enum, value) {
			t.Errorf("%s %s, want %s", schema, enum, value)
		}
	}
	props := resolve(doc, "#/components/schemas/LiveSource").(map[string]any)["properties"].(map[string]any)
	if p, ok := props["interfaceMissing"].(map[string]any); !ok || p["type"] != "boolean" {
		t.Errorf("LiveSource.interfaceMissing %v, want a boolean", props["interfaceMissing"])
	}

	source := BasePath + "/admin/live/sources/" + fmt.Sprint(liveSource)
	var src gen.LiveSource
	decode(t, send(t, h, http.MethodGet, source, "p18", "", nil), &src)
	if src.InterfaceMissing == nil || *src.InterfaceMissing {
		t.Errorf("a source without targets: interfaceMissing %v, want false", src.InterfaceMissing)
	}
	if rec := send(t, h, http.MethodPatch, source+"?confirm=0", "p18", `{"enabled":false}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("turn the source off: %d %s", rec.Code, rec.Body.String())
	}
	var list gen.LiveChannelPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/channels", "p18", "", nil), &list)
	if len(list.Items) != 2 {
		t.Errorf("%d channels with the source off, want 2 (they stay visible)", len(list.Items))
	}
	for _, c := range list.Items {
		if c.State != gen.LiveChannelStateSourceOff {
			t.Errorf("channel %d: state %s, want source_off", c.Id, c.State)
		}
	}
	var page gen.AdminLiveChannelPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels?status=source_off", "p18", "", nil), &page)
	if len(page.Items) != 2 || page.Counts.ByStatus["source_off"] != 2 || page.Counts.ByStatus["inactive"] != 1 {
		t.Errorf("filter source_off: %d rows, counts %v; want 2 and the disabled channel inactive", len(page.Items), page.Counts.ByStatus)
	}
	for _, r := range page.Items {
		if r.Status != gen.AdminLiveChannelStatusSourceOff {
			t.Errorf("row %d: %s, want source_off", r.Id, r.Status)
		}
	}
	var d gen.AdminLiveChannel
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels/"+liveCh1, "p18", "", nil), &d)
	if d.Status != gen.AdminLiveChannelStatusSourceOff || d.State != gen.LiveChannelStateSourceOff {
		t.Errorf("detail %s and %s, want source_off twice", d.Status, d.State)
	}

	udp := resolveTarget(t, h, `{"protocol":"udp","host":"192.168.1.20","portFrom":9981}`)
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18", fmt.Sprintf(`{"kind":"m3u_url","name":"Heimnetz",`+
		`"url":"https://list.example.invalid/l.m3u","enabled":false,`+
		`"localTargets":[{"protocol":"udp","address":"192.168.1.20","portFrom":9981,"confirmToken":%q}]}`, *udp.ConfirmToken), nil)
	var created gen.LiveSource
	decode(t, rec, &created)
	if rec.Code != http.StatusCreated || created.Enabled || created.InterfaceMissing == nil || !*created.InterfaceMissing {
		t.Fatalf("a source that is off with a udp target: %d %s, want 201 with interfaceMissing", rec.Code, rec.Body.String())
	}
	own := BasePath + "/admin/live/sources/" + fmt.Sprint(created.Id)
	rec = send(t, h, http.MethodPatch, own+"?confirm=0", "p18", `{"enabled":true}`, nil)
	if want := `{"code":"interface_missing","field":"enabled"}`; rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), want) {
		t.Errorf("turn it on without an interface: %d %s, want 422 with %s", rec.Code, rec.Body.String(), want)
	}
	rec = send(t, h, http.MethodPatch, own+"?confirm=0", "p18", `{"enabled":true,"listenInterface":"eth0"}`, nil)
	var on gen.LiveSource
	decode(t, rec, &on)
	if rec.Code != http.StatusOK || !on.Enabled || on.InterfaceMissing == nil || *on.InterfaceMissing {
		t.Errorf("turn it on with an interface: %d %s", rec.Code, rec.Body.String())
	}
}
