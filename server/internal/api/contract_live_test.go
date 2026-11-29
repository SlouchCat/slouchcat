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
// the test double of livefake_test.go (404 without the right, lt routes 404 instead of 401, the
// session flow, the live problems, 501 without the services).

func init() {
	maps.Copy(profileRegistry, liveProfileRegistry)
	maps.Copy(adminRegistry, liveAdminRegistry)
}

// liveAllowed reports whether a profile of the fixture has the right «Live-TV» in the test double.
func liveAllowed(f *vistest.Fixture, p model.Profile) bool {
	return p.ID == f.P18.ID || p.ID == f.PG18.ID || p.ID == f.PA2.ID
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
	liveCh1      = fmt.Sprint(liveFakeChannel1)
	livePlayBase = "/live/play/" + liveFakeSession + "/1/"
	livePlayLT   = "?lt=" + url.QueryEscape(liveFakeToken)
)

// liveProfileRegistry covers the scoped live operations. The operations run in name order per
// profile: addLiveFavorite and removeLiveFavorite leave only the fixture favourite of P18
// (channel 2), so its setLiveFavoriteOrder with an empty order is 422. Tune, heartbeat, output and
// end use a session id the fake never holds (404 for everybody, like the radio registry);
// TestLiveSessionFlow walks a real session. The lt routes use the fake's session of P18 with its
// token: the token alone authorises them, whoever calls.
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
	"tuneLiveSession": {contract: "POST /live/sessions/{sessionId}/tune", path: "/live/sessions/" + liveFakeUnknownSession + "/tune",
		body: `{"channelId":` + liveCh1 + `}`, want: radioStatus(http.StatusNotFound)},
	"heartbeatLiveSession": {contract: "POST /live/sessions/{sessionId}/heartbeat", path: "/live/sessions/" + liveFakeUnknownSession + "/heartbeat",
		body: `{"playing":true}`, want: radioStatus(http.StatusNotFound)},
	"setLiveSessionOutput": {contract: "PUT /live/sessions/{sessionId}/output", path: "/live/sessions/" + liveFakeUnknownSession + "/output",
		body: `{"quality":"auto"}`, want: radioStatus(http.StatusNotFound)},
	"endLiveSession": {contract: "DELETE /live/sessions/{sessionId}", path: "/live/sessions/" + liveFakeUnknownSession,
		want: radioStatus(http.StatusNotFound)},
	"getLivePlayMaster": {contract: "GET /live/play/{sessionId}/{tune}/index.m3u8", path: livePlayBase + "index.m3u8" + livePlayLT,
		want: radioStatus(http.StatusOK)},
	"getLivePlayMedia": {contract: "GET /live/play/{sessionId}/{tune}/media.m3u8", path: livePlayBase + "media.m3u8" + livePlayLT,
		want: radioStatus(http.StatusOK)},
	"getLivePlaySegment": {contract: "GET /live/play/{sessionId}/{tune}/seg/{gen}/{n}", path: livePlayBase + "seg/0/0" + livePlayLT,
		want: radioStatus(http.StatusOK)},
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
	"getLiveSource": {contract: "GET /admin/live/sources/{sourceId}", path: fmt.Sprint("/admin/live/sources/", liveFakeSource), ownerStatus: http.StatusOK},
	"updateLiveSource": {contract: "PATCH /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"deleteLiveSource":  {contract: "DELETE /admin/live/sources/{sourceId}", path: "/admin/live/sources/9999?confirm=0", ownerStatus: http.StatusNotFound},
	"refreshLiveSource": {contract: "POST /admin/live/sources/{sourceId}/refresh", path: "/admin/live/sources/9999/refresh", ownerStatus: http.StatusNotFound},
	"listLiveSourceImports": {contract: "GET /admin/live/sources/{sourceId}/imports", path: fmt.Sprint("/admin/live/sources/", liveFakeSource, "/imports"),
		ownerStatus: http.StatusOK},
	"getLiveSourceImport": {contract: "GET /admin/live/imports/{importId}", path: fmt.Sprint("/admin/live/imports/", liveFakeImport), ownerStatus: http.StatusOK},
	"listLiveSourceImportItems": {contract: "GET /admin/live/imports/{importId}/items", path: fmt.Sprint("/admin/live/imports/", liveFakeImport, "/items?kind=faulty"),
		ownerStatus: http.StatusOK},
	"uploadLiveFile": {contract: "PUT /admin/live/uploads/{kind}", path: "/admin/live/uploads/m3u", body: "#EXTM3U\n#EXTINF:-1,Fiktiv\nhttp://iptv.invalid/1.ts\n",
		header: map[string]string{"Content-Type": "application/octet-stream"}, ownerStatus: http.StatusCreated},
	"listAdminLiveChannels": {contract: "GET /admin/live/channels", path: "/admin/live/channels?status=available&sort=name&limit=50", ownerStatus: http.StatusOK},
	"getAdminLiveChannel":   {contract: "GET /admin/live/channels/{channelId}", path: fmt.Sprint("/admin/live/channels/", liveFakeHidden), ownerStatus: http.StatusOK},
	"updateLiveChannel": {contract: "PATCH /admin/live/channels/{channelId}", path: "/admin/live/channels/9999", body: `{"name":"Neu"}`,
		ownerStatus: http.StatusNotFound},
	"endLiveChannelNow": {contract: "POST /admin/live/channels/{channelId}/end-now", path: "/admin/live/channels/" + liveCh1 + "/end-now?confirm=0",
		ownerStatus: http.StatusConflict},
	"deleteLiveChannel": {contract: "DELETE /admin/live/channels/{channelId}", path: "/admin/live/channels/" + liveCh1, ownerStatus: http.StatusConflict},
	"setLiveChannelStreams": {contract: "PUT /admin/live/channels/{channelId}/streams", path: "/admin/live/channels/9999/streams",
		body: `{"streamIds":[1]}`, ownerStatus: http.StatusNotFound},
	"testLiveChannelStream": {contract: "POST /admin/live/streams/{streamId}/test", path: fmt.Sprint("/admin/live/streams/", liveFakeStream, "/test"),
		ownerStatus: http.StatusOK},
	"getLiveConfig":    {contract: "GET /admin/live/config", path: "/admin/live/config", ownerStatus: http.StatusOK},
	"updateLiveConfig": {contract: "PATCH /admin/live/config", path: "/admin/live/config", body: `{"reception":{"graceSeconds":5}}`, ownerStatus: http.StatusUnprocessableEntity},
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
// binaryRoutes; viewers scoped with x-clients [app, tv] and 426, the administration admin without
// x-clients; tags live and live-admin; contract version 1.46.0.
func TestLiveContractOperations(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	if v := fmt.Sprint(resolve(doc, "#/info").(map[string]any)["version"]); v != "1.46.0" {
		t.Errorf("info.version %s, want 1.46.0", v)
	}
	if len(ops) != 45 {
		t.Errorf("%d live operations, want 45 (08 2.13 stage 1a)", len(ops))
	}
	binary := 0
	for route := range binaryRoutes {
		if _, path, _ := strings.Cut(route, " "); strings.HasPrefix(path, BasePath+"/live/") || strings.HasPrefix(path, BasePath+"/admin/live/") {
			binary++
		}
	}
	if binary != 5 {
		t.Errorf("%d live binary routes, want 5", binary)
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
	// ADR 0009: no operation of a later stage (1b, 2, 3, H, 4, 5, 6) is described before its producer.
	for _, later := range []string{"seekLiveSession", "switchLiveIngestSource", "applyHeldLiveSourceImport", "resolveLiveNetTarget",
		"bulkUpdateLiveChannels", "splitLiveChannelStream", "previewLiveChannelMerge", "mergeLiveChannels", "listLiveDuplicates",
		"dismissLiveDuplicate", "uploadLiveChannelLogo", "listLiveGroups", "createLiveGroup", "getLiveGuide", "listLiveChannelProgrammes",
		"getLiveProgramme", "searchLiveProgrammes", "getLiveProgrammeImage", "listLiveRecordings", "createLiveRecording",
		"listLiveRecordingRules", "listLiveReminders", "listLiveSchedules", "listLiveEpgSources", "getLiveStorage", "getProfileLiveUsage"} {
		if _, ok := ops[later]; ok {
			t.Errorf("operation %s belongs to a later stage", later)
		}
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

	// AK-L-170: no operation, parameter or field with catchup, archive, utc, lutc or timeshift (as
	// a word of the name: «outcome» is no «utc»).
	for _, n := range all {
		w := nameWords(n)
		joined := strings.Join(w, "")
		if strings.Contains(joined, "catchup") || strings.Contains(joined, "timeshift") ||
			slices.ContainsFunc(w, func(x string) bool { return x == "utc" || x == "lutc" || x == "archive" || x == "seek" }) {
			t.Errorf("catch-up: %q (list of exclusions, concept 28)", n)
		}
	}
	// AK-L-174: one channel, no multi-view, picture in picture or second player.
	checkNoNames(t, "multi-view", all, regexp.MustCompile(`(?i)multi.?view|pip|picture.?in|second.?player|mosaic`))
	for _, name := range []string{"LiveSessionRequest", "LiveTuneRequest"} {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		props, _ := s["properties"].(map[string]any)
		ch, _ := props["channelId"].(map[string]any)
		if ch["type"] != "integer" || fmt.Sprint(s["required"]) != "[channelId]" {
			t.Errorf("%s: channelId %v, required %v; want exactly one required integer channel id", name, ch, s["required"])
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
	// AK-L-184: exactly the switch «Live-TV»; groups are display only; no allowed channels or groups.
	rights, _ := resolve(doc, "#/components/schemas/LiveRights").(map[string]any)
	if got := slices.Sorted(maps.Keys(rights["properties"].(map[string]any))); !slices.Equal(got, []string{"reason", "tv"}) {
		t.Errorf("LiveRights properties %v, want [reason tv]", got)
	}
	for _, name := range []string{"AccountLiveRights", "AccountLiveRightsUpdate"} {
		s, _ := resolve(doc, "#/components/schemas/"+name).(map[string]any)
		if got := slices.Sorted(maps.Keys(s["properties"].(map[string]any))); !slices.Equal(got, []string{"tv"}) {
			t.Errorf("%s properties %v, want [tv]", name, got)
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
	if want := []string{"canLiveTv", "canLiveTv", "canLiveTv", "live", "live", "live", "live", "live", "liveCapped"}; !slices.Equal(liveRightProps, want) {
		t.Errorf("live rights fields %v, want %v", liveRightProps, want)
	}
}

// 08 1.4 (T-28): secrets of a source are write-only in every request schema, and no response
// schema of live TV has a field for an address, a user, a password, a header value or a user agent.
func TestLiveContractSecretsWriteOnly(t *testing.T) {
	t.Parallel()
	doc, ops := liveContract(t)
	secret := regexp.MustCompile(`^(url|username|password|userAgent|value)$`)
	for _, name := range []string{"LiveSourceWrite", "LiveSourceHeaderWrite", "LiveChannelUpdate"} {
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
	write := map[string]bool{"LiveSourceWrite": true, "LiveSourceHeaderWrite": true, "LiveChannelUpdate": true, "LiveSourceTestRequest": true}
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

// liveFixture is the profile fixture with the live test double.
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
	if rec := send(t, pf.h, http.MethodGet, BasePath+"/live/channels/"+fmt.Sprint(liveFakeHidden), "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("disabled channel for PG18: %d", rec.Code)
	}
	logo := BasePath + "/live/images/channel/" + fmt.Sprint(liveFakeHidden) + "/w96"
	if rec := send(t, pf.h, http.MethodGet, logo, "pg18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("logo of a disabled channel for PG18: %d", rec.Code)
	}
	if rec := send(t, pf.h, http.MethodGet, logo, "p18", "", map[string]string{"Accept": "image/webp"}); rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Type") != "image/webp" || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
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

// A live session from start to end (08 3.4, 4.2): the playlist URL carries lt, the routes take no
// cookie and answer 404 (never 401) for a bad, foreign, old or missing token; a tune makes a new
// token; another profile's session is 404; the own ended session is 410 at the heartbeat.
func TestLiveSessionFlow(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", `{"channelId":`+liveCh1+`,"capabilities":`+
		`{"video":["h264","mpeg2video"],"audio":["aac","mp2","aac_latm"],"hls":"mse","interlacedOk":true,"subtitles":["dvb_subtitle"]}}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	if ls.Kind != gen.LiveSessionKindLive || ls.Tune != 1 || ls.HeartbeatSeconds != 10 || ls.Channel == nil || ls.Channel.Id != liveFakeChannel1 ||
		!strings.HasPrefix(ls.PlaylistUrl, BasePath+"/live/play/"+ls.Id+"/1/index.m3u8?lt=") {
		t.Fatalf("session %+v", ls)
	}
	if ls.Channel.Logo.Hash == nil || !strings.Contains(ls.Channel.Logo.Url, "?v=") {
		t.Errorf("channel logo %+v", ls.Channel.Logo)
	}
	master := sendPlain(t, h, ls.PlaylistUrl, nil)
	if master.Code != http.StatusOK || master.Header().Get("Content-Type") != mediaTypeHLS || master.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("master: %d %v", master.Code, master.Header())
	}
	u, _ := url.Parse(ls.PlaylistUrl)
	lt := u.Query().Get("lt")
	base := BasePath + "/live/play/" + ls.Id + "/1/"
	if rec := sendPlain(t, h, base+"media.m3u8?lt="+url.QueryEscape(lt), nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), "#EXT-X-DISCONTINUITY-SEQUENCE") || !strings.Contains(rec.Body.String(), "#EXT-X-PROGRAM-DATE-TIME") {
		t.Errorf("media: %d %s", rec.Code, rec.Body.String())
	}
	seg := sendPlain(t, h, base+"seg/0/1?lt="+url.QueryEscape(lt), map[string]string{"Range": "bytes=0-9"})
	if seg.Code != http.StatusPartialContent || seg.Header().Get("Content-Type") != mediaTypeMPEGTS || seg.Body.Len() != 10 ||
		seg.Body.Bytes()[0] != 0x47 || seg.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("segment range: %d %v %d", seg.Code, seg.Header(), seg.Body.Len())
	}
	for name, path := range map[string]string{
		"no token":         base + "index.m3u8",
		"forged token":     base + "index.m3u8?lt=forged",
		"other tune":       BasePath + "/live/play/" + ls.Id + "/2/index.m3u8?lt=" + url.QueryEscape(lt),
		"bad tune":         BasePath + "/live/play/" + ls.Id + "/01/index.m3u8?lt=" + url.QueryEscape(lt),
		"unknown session":  BasePath + "/live/play/" + liveFakeUnknownSession + "/1/index.m3u8?lt=" + url.QueryEscape(lt),
		"outside the ring": base + "seg/0/7?lt=" + url.QueryEscape(lt),
		"bad segment":      base + "seg/0/x?lt=" + url.QueryEscape(lt),
	} {
		if rec := sendPlain(t, h, path, nil); rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s: %d %s, want 404 not_found (never 401)", name, rec.Code, rec.Body.String())
		}
	}
	hbPath := BasePath + "/live/sessions/" + ls.Id + "/heartbeat"
	if rec := send(t, h, http.MethodPost, hbPath, "p18", `{"playing":false,"positionDateTime":1790000000000}`, nil); rec.Code != http.StatusOK {
		t.Errorf("heartbeat: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, hbPath, "pg18", `{}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("heartbeat on another profile's session: %d %s, want 404", rec.Code, rec.Body.String())
	}
	tune := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/tune", "p18", `{"channelId":`+fmt.Sprint(liveFakeChannel2)+`}`, nil)
	var tuned gen.LiveSession
	decode(t, tune, &tuned)
	if tune.Code != http.StatusOK || tuned.Id != ls.Id || tuned.Tune != 2 || tuned.PlaylistUrl == ls.PlaylistUrl {
		t.Fatalf("tune: %d %+v", tune.Code, tuned)
	}
	if rec := sendPlain(t, h, ls.PlaylistUrl, nil); rec.Code != http.StatusNotFound {
		t.Errorf("token of the old tune: %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/tune", "p18", `{"channelId":[9101,9102]}`, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("tune with two channels: %d %s, want 400 (AK-L-174)", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPut, BasePath+"/live/sessions/"+ls.Id+"/output", "p18", `{"audioTrack":3}`, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("output with a missing track: %d %s, want 422", rec.Code, rec.Body.String())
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
	if rec := sendPlain(t, h, tuned.PlaylistUrl, nil); rec.Code != http.StatusNotFound {
		t.Errorf("playlist after the end: %d, want 404", rec.Code)
	}
	// The channel watched last.
	var recent []gen.LiveChannel
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/recent", "p18", "", nil), &recent)
	if len(recent) == 0 || recent[0].Id != liveFakeChannel1 {
		t.Errorf("recent %+v", recent)
	}
}

// The live problems of 08 3.1 through the administration: the confirmation of a source change,
// «sofort beenden» on an enabled channel and with a changed number, an upload that is no list.
func TestLiveAdminProblems(t *testing.T) {
	t.Parallel()
	pf := liveFixture(t)
	h := pf.h
	source := BasePath + "/admin/live/sources/" + fmt.Sprint(liveFakeSource)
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
	hidden := BasePath + "/admin/live/channels/" + fmt.Sprint(liveFakeHidden) + "/end-now"
	rec = send(t, h, http.MethodPost, hidden+"?confirm=3", "p18", "", nil)
	decode(t, rec, &p)
	if rec.Code != http.StatusConflict || p.Reason == nil || *p.Reason != "changed" {
		t.Errorf("end-now with a changed number: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPost, hidden+"?confirm=0", "p18", "", nil); rec.Code != http.StatusOK {
		t.Errorf("end-now on a disabled channel: %d %s", rec.Code, rec.Body.String())
	}
	upload := BasePath + "/admin/live/uploads/m3u"
	if rec = send(t, h, http.MethodPut, upload, "p18", "no list", map[string]string{"Content-Type": "application/octet-stream"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("upload of no list: %d %s", rec.Code, rec.Body.String())
	}
	if rec = send(t, h, http.MethodPut, BasePath+"/admin/live/uploads/xmltv", "p18", "#EXTM3U", nil); rec.Code != http.StatusNotFound {
		t.Errorf("upload of a later kind: %d, want 404", rec.Code)
	}
	// AK-L-175: an address with a tuner scheme is «Protokoll nicht unterstützt», no source.
	for _, scheme := range []string{"hdhomerun://tuner.invalid/1", "satip://tuner.invalid/", "dvb://0"} {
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
