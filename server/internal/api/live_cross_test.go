package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of live TV stage 1a (concept 28, build step 1.11): answers without secrets
// (AK-L-245), the same 404 without the right in every state (AK-L-266, -267, -346), CSRF and
// CORS (AK-L-269), revocation, logout and the end by the administration (AK-L-029, -161, -265,
// -289), a deletion of a profile with three live sessions (part of AK-L-322), the live job types
// (AK-L-288) and the structure of the deployment (AK-L-185, -333). They run against the real live
// services of the fixture (contract_live_fixture_test.go); the playback of a running stream is in
// contract_live_sim_livetest_test.go.

// liveCall is one request of a live operation with the profile it runs as.
type liveCall struct{ method, path, body string }

// liveCalls lists one request per live operation of the registries (viewer and administration).
func liveCalls() (viewer, admin []liveCall) {
	for _, c := range liveProfileRegistry {
		viewer = append(viewer, liveCall{strings.Fields(c.contract)[0], c.path, c.body})
	}
	for _, c := range liveAdminRegistry {
		admin = append(admin, liveCall{strings.Fields(c.contract)[0], c.path, c.body})
	}
	sortCalls := func(cs []liveCall) {
		slices.SortFunc(cs, func(a, b liveCall) int { return strings.Compare(a.method+a.path, b.method+b.path) })
	}
	sortCalls(viewer)
	sortCalls(admin)
	return viewer, admin
}

// liveSecrets are values of the fixture source that no answer may carry: user, password, header
// value, and the path and query of the list and of the entries (T-28). Scheme, host and port of a
// source (site, origins) are shown by design (contract AdminLiveStream.site, LiveSource.origins).
var liveSecrets = []string{liveFixtureSecret, "nutzer-", "/eins.ts", "/zwei.ts", "/aus.ts", "list.m3u", "token="}

// AK-L-245: no answer of a live operation, the viewers' and the administration's (also the
// diagnosis, the log and the import items), carries a value of the address, the path, the
// password or a header value of a source; for the header X-Fake the API names only the name.
func TestLiveAnswersCarryNoSecret(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	viewer, admin := liveCalls()
	check := func(who string, c liveCall, body string) {
		for _, s := range liveSecrets {
			if strings.Contains(body, s) {
				t.Errorf("%s %s as %s carries %q: %.300s", c.method, c.path, who, s, body)
			}
		}
	}
	for _, c := range viewer {
		for _, token := range []string{"p18", "pg18", "p12"} {
			check(token, c, send(t, pf.h, c.method, BasePath+c.path, token, c.body, nil).Body.String())
		}
	}
	for _, c := range admin {
		check("p18", c, send(t, pf.h, c.method, BasePath+c.path, "p18", c.body, nil).Body.String())
	}
	// The source answers with the header's name and that it has credentials, never their values.
	rec := send(t, pf.h, http.MethodGet, fmt.Sprintf("%s/admin/live/sources/%d", BasePath, liveSource), "p18", "", nil)
	var src gen.LiveSource
	decode(t, rec, &src)
	if !src.HasCredentials || !slices.Equal(src.HeaderNames, []string{"X-Fake"}) {
		t.Errorf("source %s", rec.Body.String())
	}
	for _, path := range []string{"/admin/live/diagnostics", "/admin/live/events?limit=100", "/admin/live/ingests",
		fmt.Sprintf("/admin/live/imports/%d/items?limit=100", liveImport), "/admin/dashboard", "/admin/streams", "/admin/backups"} {
		check("p18", liveCall{http.MethodGet, path, ""}, send(t, pf.h, http.MethodGet, BasePath+path, "p18", "", nil).Body.String())
	}
}

// liveProblemBody is a problem without its instance, to compare the bodies of two 404 answers.
func liveProblemBody(t *testing.T, body []byte) string {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("problem %q: %v", body, err)
	}
	delete(p, "instance")
	b, _ := json.Marshal(p)
	return string(b)
}

// AK-L-266, -267, -346: a profile without the right gets the same 404 as an unknown channel from
// every viewer operation and route, also while a profile with the right is throttled and while
// the server cap is full; with the right those states answer 429 and 503. A foreign session and an
// unknown id are 404, never 403 or 410.
func TestLiveWithoutRightSame404InEveryState(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/channels/9999", "p18", "", nil).Body.Bytes())
	viewer, _ := liveCalls()
	without := func(state string) {
		t.Helper()
		for _, c := range viewer {
			for _, token := range []string{"p12", "p6", "pg"} {
				rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
				if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
					t.Errorf("%s: %s %s as %s = %d %s, want the 404 of an unknown channel", state, c.method, c.path, token, rec.Code, rec.Body.String())
				}
			}
		}
		// A page size out of range, too: the right comes before the values (08 3.1).
		if rec := send(t, h, http.MethodGet, BasePath+"/live/channels?limit=99999", "p12", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: a bad value without the right = %d, want 404", state, rec.Code)
		}
	}
	without("idle")

	// Throttled: the search of P18 is limited (08 8); without the right still 404.
	throttled := false
	for i := 0; i < 50 && !throttled; i++ {
		rec := send(t, h, http.MethodGet, BasePath+"/live/channels?q=Fiktiv", "p18", "", nil)
		throttled = rec.Code == http.StatusTooManyRequests
	}
	if !throttled {
		t.Fatal("the search of a profile with the right was never throttled")
	}
	without("throttled")

	// The server cap: one session at most; a second profile with the right gets 503, none 404.
	one := 1
	if _, err := pf.live.cat.UpdateConfig(context.Background(), model.LiveConfigUpdate{MaxSessions: &one}); err != nil {
		t.Fatal(err)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", `{"channelId":`+liveCh1+`}`, nil); rec.Code != http.StatusCreated {
		t.Fatalf("first session: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "pg18", `{"channelId":`+liveCh1+`}`, nil); rec.Code != http.StatusServiceUnavailable ||
		problemCode(t, rec) != "live_capacity" {
		t.Errorf("second session over the cap: %d %s, want 503 live_capacity", rec.Code, rec.Body.String())
	}
	without("cap full")

	// The administration of live TV stays the administration's: 403 forbidden (not 404) for a
	// profile that is no administrator, as every admin operation (contract_access_test.go).
	if rec := send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "pg18", "", nil); rec.Code != http.StatusForbidden {
		t.Errorf("overview for a viewer: %d, want 403", rec.Code)
	}
}

// AK-L-269: a state-changing live request without the CSRF header, or from another origin, is
// refused with the 403 of the CSRF protection and changes nothing; no answer opens CORS.
func TestLiveCSRF(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	count := func() int {
		var n int
		if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	// A page of another origin cannot send the header without a CORS preflight, which the server
	// never grants; what it can send is the request without it.
	for name, header := range map[string]map[string]string{
		"without the header": {CSRFHeader: ""},
		"other origin":       {CSRFHeader: "", "Origin": "https://evil.invalid", "Sec-Fetch-Site": "cross-site"},
	} {
		for _, c := range []liveCall{
			{http.MethodPost, "/live/sessions", `{"channelId":` + liveCh1 + `}`},
			{http.MethodPut, "/live/favorites/" + liveCh1, ""},
			{http.MethodPatch, "/admin/live/config", `{"reception":{"graceSeconds":30}}`},
			{http.MethodPost, fmt.Sprintf("/admin/live/sources/%d/refresh", liveSource), ""},
		} {
			rec := send(t, pf.h, c.method, BasePath+c.path, "p18", c.body, header)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s = %d %s, want 403", name, c.method, c.path, rec.Code, rec.Body.String())
			}
			if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
				t.Errorf("%s: %s %s opens CORS: %q", name, c.method, c.path, v)
			}
		}
	}
	preflight := send(t, pf.h, http.MethodOptions, BasePath+"/live/sessions", "", "", map[string]string{"Origin": "https://evil.invalid",
		"Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": CSRFHeader})
	for _, k := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Headers", "Access-Control-Allow-Methods"} {
		if v := preflight.Header().Get(k); v != "" {
			t.Errorf("preflight from another origin answers %s: %q", k, v)
		}
	}
	if after := count(); after != before {
		t.Errorf("live sessions %d -> %d: a refused request changed something", before, after)
	}
	var favs int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, liveChannel1).Scan(&favs); err != nil || favs != 0 {
		t.Errorf("favourites of channel 1: %d %v", favs, err)
	}
}

// createLive starts a live session for token and returns its id.
func createLive(t *testing.T, h http.Handler, token string) string {
	t.Helper()
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", token, `{"channelId":`+liveCh1+`}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession as %s: %d %s", token, rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	return ls.Id
}

// endedBy waits up to within for the live session row to end and returns ended_by.
func endedBy(t *testing.T, pf profileFixture, id string, within time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		var by *string
		if err := pf.f.DB.Read.QueryRow(`SELECT ended_by FROM live_sessions WHERE id = ?`, id).Scan(&by); err != nil {
			t.Fatal(err)
		}
		if by != nil {
			return *by
		}
		if time.Now().After(deadline) {
			t.Fatalf("live session %s still open after %s", id, within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// AK-L-029, -161, -265: taking the right away ends the playback at once (the hook, within 10 s;
// at once here), at the account and at the profile; logout ends the sessions of the sign-in;
// afterwards the heartbeat answers 404 like every live request without the right. AK-L-289: a live
// playback stands in the stream overview and ends there.
func TestLiveRevocationEndsSessions(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	hb := func(id, token string) int {
		return send(t, h, http.MethodPost, BasePath+"/live/sessions/"+id+"/heartbeat", token, `{}`, nil).Code
	}

	// The account's switch goes off: the guest's adult profile loses live TV.
	guest := createLive(t, h, "pg18")
	if rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/accounts/%d", BasePath, pf.f.Guest.ID), "p18", `{"live":{"tv":false}}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("account live off: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, pf, guest, 10*time.Second); by != "revoked" {
		t.Errorf("guest session ended by %q, want revoked", by)
	}
	if code := hb(guest, "pg18"); code != http.StatusNotFound {
		t.Errorf("heartbeat after the account's switch: %d, want 404", code)
	}

	// The primary profile takes the profile's switch away.
	second := createLive(t, h, "pa2")
	if rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/profiles/%d", BasePath, pf.f.PA2.ID), "pa2", `{"canLiveTv":false}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("profile live off: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, pf, second, 10*time.Second); by != "revoked" {
		t.Errorf("profile session ended by %q, want revoked", by)
	}

	// The administration ends a playback in the stream overview (AK-L-289, W-6).
	owner := createLive(t, h, "p18")
	var streams []gen.AdminStream
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/streams", "p18", "", nil), &streams)
	if !slices.ContainsFunc(streams, func(s gen.AdminStream) bool {
		return s.Id == owner && s.Kind == gen.AdminStreamKindLive && s.LiveChannel != nil && s.LiveChannel.Id == liveChannel1
	}) {
		t.Errorf("stream overview without the live session %s: %+v", owner, streams)
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/admin/streams/"+owner, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("stopStream: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, pf, owner, time.Second); by != "admin" {
		t.Errorf("stopped session ended by %q, want admin", by)
	}
	if code := hb(owner, "p18"); code != http.StatusGone {
		t.Errorf("heartbeat after stopStream: %d, want 410", code)
	}

	// Logout ends the sessions of the sign-in at once (AK-L-265).
	again := createLive(t, h, "p18")
	if rec := send(t, h, http.MethodPost, BasePath+"/auth/logout", "p18", "", nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body.String())
	}
	if by := endedBy(t, pf, again, time.Second); by != "logout" {
		t.Errorf("session after logout ended by %q, want logout", by)
	}
}

// Part of AK-L-322 (stage 1a, the sessions; the recordings are stage 5): a profile with three live
// sessions is deleted within 30 s while other requests run: the sessions end before the
// transaction, no new one of the profile starts, nothing hangs (run under -race in task
// server:test).
func TestLiveDeleteProfileWithSessions(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	ids := []string{createLive(t, h, "pg18")}
	for _, name := range []string{"pg18-b", "pg18-c"} {
		pf.newSession(t, name, pf.f.PG18)
		ids = append(ids, createLive(t, h, name))
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var others sync.Map
	for _, token := range []string{"p18", "pa2"} {
		wg.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				rec := send(t, h, http.MethodGet, BasePath+"/live/home", token, "", nil)
				others.Store(fmt.Sprint(token, i), rec.Code)
				_ = send(t, h, http.MethodPut, BasePath+"/live/favorites/"+liveCh1, token, "", nil)
			}
		})
	}
	start := time.Now()
	done := make(chan int, 1)
	go func() {
		done <- send(t, h, http.MethodDelete, fmt.Sprintf("%s/profiles/%d", BasePath, pf.f.PG18.ID), "pg", "", nil).Code
	}()
	select {
	case code := <-done:
		if code != http.StatusNoContent {
			t.Errorf("deleteProfile: %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("deleting a profile with three live sessions did not end within 30 s")
	}
	elapsed := time.Since(start)
	close(stop)
	wg.Wait()
	// The sessions ended before the transaction; their rows went with the profile.
	for _, s := range pf.live.sess.ActiveSessions() {
		if slices.Contains(ids, s.ID) {
			t.Errorf("session %s still open after the deletion", s.ID)
		}
	}
	var left int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_sessions WHERE profile_id = ?`, pf.f.PG18.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("live session rows of the deleted profile: %d %v", left, err)
	}
	others.Range(func(k, v any) bool {
		if v.(int) != http.StatusOK {
			t.Errorf("request %v during the deletion: %v", k, v)
		}
		return true
	})
	var rows int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM profiles WHERE id = ?`, pf.f.PG18.ID).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("profile rows %d %v", rows, err)
	}
	t.Logf("deleted in %s", elapsed)
}

// AK-L-288: the live job types are livetv.sources.refresh and livetv.logo.fetch (stage 1a, R-2),
// the planner livetv.sources.poll (stage 1b) and, since stage 2 (AK-L-224), livetv.epg.poll,
// livetv.epg.import (pool epg), livetv.epg.reconcile and livetv.reminder.fire; pausing one breaks
// no playback.
func TestLiveJobTypes(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	var page struct {
		Types []struct {
			Type string `json:"type"`
		} `json:"types"`
	}
	decode(t, send(t, pf.h, http.MethodGet, BasePath+"/admin/job-types", "p18", "", nil), &page)
	var live []string
	for _, jt := range page.Types {
		if strings.HasPrefix(jt.Type, "livetv.") {
			live = append(live, jt.Type)
		}
	}
	slices.Sort(live)
	// Stage 5 adds exactly livetv.dvr.retention and livetv.dvr.purge (15 LA-23, interpretation Z-18),
	// stage 6 livetv.dvr.expand (X-6: AK-L-288 checks the types of 15 LA-23, not a count).
	want := []string{"livetv.dvr.expand", "livetv.dvr.purge", "livetv.dvr.retention", "livetv.epg.import", "livetv.epg.poll", "livetv.epg.reconcile",
		"livetv.logo.fetch", "livetv.reminder.fire", "livetv.sources.poll", "livetv.sources.refresh"}
	if !slices.Equal(live, want) {
		t.Errorf("live job types %v, want %v", live, want)
	}
	for _, jt := range live {
		if rec := send(t, pf.h, http.MethodPost, BasePath+"/admin/job-types/"+jt+"/pause", "p18", "", nil); rec.Code >= 300 {
			t.Fatalf("pause %s: %d %s", jt, rec.Code, rec.Body.String())
		}
	}
	createLive(t, pf.h, "p18")
}

// AK-L-185, -333: live TV needs no further service. The default compose file keeps one service
// for the server (the optional HTTPS front end aside, the updater companion has its own file); no
// code or compose file names a broker, a database server, a Node service or an IPTV middleware;
// the contract and live_config hold no address of such a service; no task builds a .deb or Fire TV
// target.
func TestLiveNeedsNoFurtherService(t *testing.T) {
	t.Parallel()
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	compose := read("../../../deploy/compose.yaml")
	services := regexp.MustCompile(`(?m)^  ([a-z][a-z0-9_-]*):\s*$`).FindAllStringSubmatch(compose[strings.Index(compose, "\nservices:"):strings.Index(compose, "\nvolumes:")], -1)
	var names []string
	for _, s := range services {
		names = append(names, s[1])
	}
	if !slices.Equal(names, []string{"slouchcat", "caddy"}) {
		t.Errorf("compose services %v, want [slouchcat caddy]", names)
	}
	env := regexp.MustCompile(`SLOUCHCAT_[A-Z0-9_]*(NODE|BROKER|REDIS|POSTGRES|MIDDLEWARE|TVHEADEND|XTEVE|THREADFIN)[A-Z0-9_]*`)
	for _, p := range []string{"../../../deploy/compose.yaml", "../config/config.go", "../../../docs/INSTALLATION.md"} {
		if m := env.FindString(read(p)); m != "" {
			t.Errorf("%s names %s", p, m)
		}
	}
	// The settings of live TV have no field for an address (the contract and the table).
	doc, _ := liveContract(t)
	for _, name := range []string{"LiveConfig", "LiveConfigUpdate"} {
		for _, p := range propertyNames(doc, resolve(doc, "#/components/schemas/"+name), 0) {
			if regexp.MustCompile(`(?i)url|host|address|endpoint|middleware|proxy`).MatchString(p) {
				t.Errorf("%s has the field %q", name, p)
			}
		}
	}
	migration := strings.ToLower(read("../../migrations/00087_live_catalog.sql"))
	table := migration[strings.Index(migration, "create table live_config"):]
	table = table[:strings.Index(table, ") strict;")]
	if strings.Contains(table, "url") || strings.Contains(table, "host") || strings.Contains(table, "address") {
		t.Errorf("live_config holds an address:\n%s", table)
	}
	for _, p := range []string{"../../../Taskfile.yml", "../../Taskfile.yml", "../../../android/Taskfile.yml"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		low := strings.ToLower(string(b))
		if strings.Contains(low, ".deb") || strings.Contains(low, "firetv") || strings.Contains(low, "fire-tv") || strings.Contains(low, "amazon") {
			t.Errorf("%s builds a .deb or Fire TV target", p)
		}
	}
}
