package api

import (
	"crypto/rand"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Cross-cutting tests of the rules of live TV (concept 28 stage 6, contract 1.53.0) over the
// services as main wires them (wireRecordings: dvr.Service.Rules): the column «Serienregel» of the
// access matrix SM-37 (12 9.3, AK-L-164) per requester, the order of the checks (AK-L-346: session,
// CSRF, right, object, only then the values) and the identifiers (ULIDs that nobody guesses).

// liveRuleObjects stores one rule of P18 and one of PA2 through the service and one of P12 (age
// limit) and one of PX (adult) as the service would have left them (they have no right to create
// one), and returns their ids by owner.
func liveRuleObjects(t *testing.T, pf profileFixture, h http.Handler) map[int64]string {
	t.Helper()
	out := map[int64]string{}
	for token, p := range map[string]model.Profile{"p18": pf.f.P18, "pa2": pf.f.PA2} {
		rec := send(t, h, http.MethodPost, BasePath+"/live/rules", token, fmt.Sprintf(
			`{"kind":"recurring","channelId":%d,"weekdays":[1,2,3,4,5],"startLocal":"06:30","durationMinutes":20,"name":"Fiktiv Eins, Mo-Fr"}`,
			liveChannel1), nil)
		var r gen.LiveRule
		decode(t, rec, &r)
		if rec.Code != http.StatusCreated {
			t.Fatalf("rule of %s: %d %s", token, rec.Code, rec.Body.String())
		}
		out[p.ID] = r.Id
	}
	now := time.Now()
	for _, p := range []model.Profile{pf.f.P12, pf.f.PX} {
		id := ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, name, weekdays,
			start_minute, duration_minutes, tz, pre_minutes, post_minutes, created_at, updated_at)
			VALUES (?, 'recurring', ?, ?, ?, 'Fiktiv Eins, Sa 09:00', 32, 540, 30, 'Europe/Zurich', 0, 0, ?, ?)`,
			id, p.ID, p.AccountID, liveChannel1, now.UnixMilli(), now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		out[p.ID] = id
	}
	return out
}

// TestLiveRulesAccessMatrix is SM-37 for the rules (12 9.3, 07 4.3, AK-L-164, AK-L-364): per rule
// (of the own profile, of a profile of the account with an age limit, of an adult profile of the
// account, of another account) and per requester (the owner, the primary profile, other profiles of
// the account, the other administrator, the guest) every operation on one rule and every list
// answers as the rule says: the owner with «Aufnahmen» reads and changes it, the primary profile
// with its own «Live-TV» only reads the rule of a profile with an age limit; every other cell is the
// same 404 as an unknown rule, never 403, and changes nothing. An allowed list holds exactly the own
// rules.
func TestLiveRulesAccessMatrix(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	rules := liveRuleObjects(t, pf, h)
	owners := map[string]model.Profile{}
	for id, r := range rules {
		for _, p := range []model.Profile{pf.f.P18, pf.f.PA2, pf.f.P12, pf.f.PX} {
			if p.ID == id {
				owners[r] = p
			}
		}
	}
	tokens := map[string]model.Profile{"p18": pf.f.P18, "pa2": pf.f.PA2, "p12": pf.f.P12, "px": pf.f.PX, "p16": pf.f.P16,
		"pg": pf.f.PG, "pg18": pf.f.PG18, "pa2k": pf.f.PA2K}
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/rules/"+liveRuleUnknown, "p18", "", nil).Body.Bytes())
	refused := func(what string, code int, body []byte) {
		t.Helper()
		if code != http.StatusNotFound || liveProblemBody(t, body) != want {
			t.Errorf("%s: %d %s, want the 404 of an unknown rule", what, code, body)
		}
	}
	read := func(me model.Profile, rule string) bool {
		o := owners[rule]
		switch {
		case me.ID == o.ID:
			return liveRecordAllowed(pf.f, me)
		case me.ID == pf.f.P18.ID && o.ID == pf.f.P12.ID: // E-28-43 (B): read only, with its own «Live-TV»
			return liveAllowed(pf.f, me)
		}
		return false
	}
	for token, me := range tokens {
		for rule, o := range owners {
			what := fmt.Sprintf("%s on the rule of %s", token, o.Name)
			rec := send(t, h, http.MethodGet, BasePath+"/live/rules/"+rule, token, "", nil)
			if read(me, rule) {
				var r gen.LiveRule
				decode(t, rec, &r)
				own := me.ID == o.ID
				if rec.Code != http.StatusOK || r.Id != rule || (r.OwnedByOtherProfile == nil) != own || r.Actions.Edit != own {
					t.Errorf("GET %s: %d %s, want 200 with this rule (own %v)", what, rec.Code, rec.Body.String(), own)
				}
			} else {
				refused("GET "+what, rec.Code, rec.Body.Bytes())
			}
			if me.ID == o.ID && liveRecordAllowed(pf.f, me) {
				continue // the own rule changes: TestLiveRuleFlow
			}
			for _, c := range []liveCall{
				{http.MethodPatch, "/live/rules/" + rule, `{"keepLast":1}`},
				{http.MethodPost, "/live/rules/preview?ruleId=" + rule, `{"kind":"recurring"}`},
				{http.MethodDelete, "/live/rules/" + rule + "/episodes", ""},
				{http.MethodDelete, "/live/rules/" + rule + "?recordings=delete", ""},
			} {
				rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
				refused(c.method+" "+c.path+" as "+token, rec.Code, rec.Body.Bytes())
			}
		}
		// The lists: the own list holds exactly the own rules; another profile only for the primary
		// profile and a profile of its account with an age limit.
		rec := send(t, h, http.MethodGet, BasePath+"/live/rules", token, "", nil)
		if liveRecordAllowed(pf.f, me) {
			var page gen.LiveRulePage
			decode(t, rec, &page)
			if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != rules[me.ID] {
				t.Errorf("own list of %s: %d %s, want exactly its rule %s", token, rec.Code, rec.Body.String(), rules[me.ID])
			}
		} else {
			refused("own list as "+token, rec.Code, rec.Body.Bytes())
		}
		for _, p := range []model.Profile{pf.f.P12, pf.f.PX, pf.f.PA2, pf.f.P18, pf.f.PG18} {
			if p.ID == me.ID {
				continue
			}
			path := fmt.Sprintf("/live/rules?profileId=%d", p.ID)
			rec := send(t, h, http.MethodGet, BasePath+path, token, "", nil)
			if me.ID == pf.f.P18.ID && p.ID == pf.f.P12.ID {
				var page gen.LiveRulePage
				decode(t, rec, &page)
				if rec.Code != http.StatusOK || page.Total != 1 || page.Items[0].Id != rules[pf.f.P12.ID] {
					t.Errorf("%s as p18: %d %s, want exactly the rule of P12", path, rec.Code, rec.Body.String())
				}
				continue
			}
			refused(path+" as "+token, rec.Code, rec.Body.Bytes())
		}
	}
	// Nothing changed: four rules, each with its keep_last unset, P12's and PX's without appointments
	// the refused calls could have touched.
	var n, changed int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*), count(keep_last) FROM live_recording_rules`).Scan(&n, &changed); err != nil ||
		n != 4 || changed != 0 {
		t.Errorf("rules after the refused calls: %d, %d changed, %v; want 4 unchanged", n, changed, err)
	}
}

// AK-L-346 for the rules: the checks run in the order session, CSRF, right, object and only then the
// values. Without a session 401, without the CSRF header 403 (also without the right), without the
// right the same 404 as an unknown rule even with a wrong value, a foreign rule the same 404 even with
// a wrong value; only the own rule answers 422 to it.
func TestLiveRulesCheckOrder(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	rules := liveRuleObjects(t, pf, h)
	own, foreign := rules[pf.f.P18.ID], rules[pf.f.PA2.ID]
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/rules/"+liveRuleUnknown, "p18", "", nil).Body.Bytes())
	bad := []liveCall{
		{http.MethodGet, "/live/rules?limit=99999", ""},
		{http.MethodPost, "/live/rules", `{"kind":"series","name":"Testserie Beta"}`},
		{http.MethodPost, "/live/rules/preview", `{"kind":"recurring","firstRunOnly":true}`},
		{http.MethodPatch, "/live/rules/" + foreign, `{"kind":"series"}`},
		{http.MethodDelete, "/live/rules/" + foreign + "?recordings=archive", ""},
	}
	for _, c := range bad {
		if rec := send(t, h, c.method, BasePath+c.path, "", c.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d, want 401", c.method, c.path, rec.Code)
		}
		if c.method != http.MethodGet {
			if rec := send(t, h, c.method, BasePath+c.path, "p12", c.body, map[string]string{CSRFHeader: ""}); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s without CSRF and without the right: %d, want 403 (CSRF before the right)", c.method, c.path, rec.Code)
			}
		}
		for _, token := range []string{"p12", "pg18"} { // no right «Aufnahmen»
			rec := send(t, h, c.method, BasePath+c.path, token, c.body, nil)
			if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
				t.Errorf("%s %s as %s: %d %s, want the 404 of an unknown rule (right before values)", c.method, c.path, token, rec.Code,
					rec.Body.String())
			}
		}
	}
	// With the right: the foreign rule is 404 before its wrong values, the own rule 422.
	for _, c := range []liveCall{{http.MethodPatch, "/live/rules/%s", `{"kind":"series"}`},
		{http.MethodDelete, "/live/rules/%s?recordings=archive", ""},
		{http.MethodPost, "/live/rules/preview?ruleId=%s", `{"kind":"series","firstRunOnly":true}`}} {
		rec := send(t, h, c.method, BasePath+fmt.Sprintf(c.path, foreign), "p18", c.body, nil)
		if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
			t.Errorf("%s on a foreign rule with a wrong value: %d %s, want the 404 (object before values)", c.method, rec.Code, rec.Body.String())
		}
		if rec := send(t, h, c.method, BasePath+fmt.Sprintf(c.path, own), "p18", c.body, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s on the own rule with a wrong value: %d %s, want 422", c.method, rec.Code, rec.Body.String())
		}
	}
}

// AK-L-164, identifiers: a rule id is a ULID (time and 80 random bits, never a counter); 10'000 ids
// made like those of the service around the time of the rules collide with none and none of them
// reaches a rule: every request answers the 404 of an unknown rule.
func TestLiveRuleIDsAreNotGuessable(t *testing.T) {
	t.Parallel()
	pf, h := recordingFixture(t)
	rules := liveRuleObjects(t, pf, h)
	seen := map[string]bool{}
	var times []time.Time
	for _, id := range rules {
		u, err := ulid.ParseStrict(id)
		if err != nil {
			t.Fatalf("rule id %q is no ULID: %v", id, err)
		}
		seen[id] = true
		times = append(times, ulid.Time(u.Time()))
	}
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/rules/"+liveRuleUnknown, "pa2", "", nil).Body.Bytes())
	tokens := []string{"pa2", "p18"}
	hits, collisions := 0, 0
	for i := range 10_000 {
		at := times[i%len(times)].Add(time.Duration(i%5-2) * time.Millisecond)
		id := ulid.MustNew(ulid.Timestamp(at), rand.Reader).String()
		if seen[id] {
			collisions++
			continue
		}
		seen[id] = true
		token := tokens[i%2]
		rec := send(t, h, http.MethodGet, BasePath+"/live/rules/"+id, token, "", nil)
		if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
			hits++
			if hits < 5 {
				t.Errorf("guessed id %s as %s: %d %s", id, token, rec.Code, rec.Body.String())
			}
		}
	}
	if collisions != 0 || hits != 0 {
		t.Errorf("10'000 guessed ids: %d collisions, %d hits; want 0 and 0", collisions, hits)
	}
	ids := slices.Sorted(maps.Values(rules))
	for i := 1; i < len(ids); i++ {
		if ids[i][10:] == ids[i-1][10:] {
			t.Errorf("rule ids %s and %s share their random part", ids[i-1], ids[i])
		}
	}
}
