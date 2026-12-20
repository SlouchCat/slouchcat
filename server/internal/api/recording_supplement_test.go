package api

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	recsvc "github.com/slouchcat/slouchcat/server/internal/recording"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The supplements of the contract for the surfaces (concept 32 section 13.4, package 6 step A): the
// fields V-1, V-2, V-5 and V-6 in the answers, present and absent, and the parameters q and media of
// listLiveRecordings (V-3, V-4) with their refusals and the rules of the list (section 9).

// supplementJSON is what the tests read of a LiveRecording and a LiveRecordingRule: the new fields as
// pointers, so an absent one is told apart.
type supplementJSON struct {
	ID, Kind         string
	CreatedByProfile *string
	SeriesKey        *string
}

var hexKey = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (e *recordingEnv) profileName(id int64) string {
	e.t.Helper()
	var name string
	if err := e.pf.f.DB.Read.QueryRow(`SELECT name FROM profiles WHERE id = ?`, id).Scan(&name); err != nil {
		e.t.Fatal(err)
	}
	return name
}

func (e *recordingEnv) supplements(token, path string) []supplementJSON {
	e.t.Helper()
	rec := send(e.t, e.h, http.MethodGet, path, token, "", nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s reads %s: status %d (%s)", token, path, rec.Code, rec.Body.String())
	}
	var out struct{ Items []supplementJSON }
	decodeJSON(e.t, rec.Body.Bytes(), &out)
	return out.Items
}

// guideCanEdit reads canEdit of the marks of the guide on the channel «Eins» by programme start: of
// the recording ("r") and of the rule ("s"); a mark without the field reads "absent".
func (e *recordingEnv) guideCanEdit(token string) map[time.Time]string {
	e.t.Helper()
	rec := send(e.t, e.h, http.MethodGet, BasePath+"/live/guide", token, "", nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s reads the guide: status %d", token, rec.Code)
	}
	type mark struct{ CanEdit *bool }
	var g struct {
		Channels []struct {
			ID         int64
			Programmes []struct {
				Start      time.Time
				Recording  *mark
				SeriesRule *mark
			}
		}
	}
	decodeJSON(e.t, rec.Body.Bytes(), &g)
	word := func(m *mark) string {
		switch {
		case m == nil:
			return "-"
		case m.CanEdit == nil:
			return "absent"
		case *m.CanEdit:
			return "true"
		}
		return "false"
	}
	out := map[time.Time]string{}
	for _, c := range g.Channels {
		for _, p := range c.Programmes {
			if c.ID == e.open && (p.Recording != nil || p.SeriesRule != nil) {
				out[p.Start.UTC()] = "r " + word(p.Recording) + ", s " + word(p.SeriesRule)
			}
		}
	}
	return out
}

// TestRecordingSupplementFields: createdByProfile at the recording and the rule names the profile
// that created it and is absent once that profile is gone (V-1); seriesKey at the rule is the key of
// its recordings (V-2); canEdit at the marks of the guide follows section 9.2 for the creating
// profile, the primary profile and another profile (V-6).
func TestRecordingSupplementFields(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	e.setFolder()
	px, p18 := e.profileName(e.pf.f.PX.ID), e.profileName(e.pf.f.P18.ID)
	code, rule := e.createRule("px", e.open, e.next)
	if code != http.StatusCreated {
		t.Fatalf("rule: status %d", code)
	}
	later := e.mustOrder("p18", singleOrder(e.open, e.later))

	byID := map[string]supplementJSON{}
	for _, r := range e.supplements("p18", recordingsPath+"?view=upcoming") {
		byID[r.ID] = r
	}
	ofRule := byID[rule.Next.ID]
	if ofRule.CreatedByProfile == nil || *ofRule.CreatedByProfile != px || ofRule.SeriesKey == nil {
		t.Errorf("recording of the rule: %+v, want created by %q with a key", ofRule, px)
	}
	if r := byID[later.ID]; r.CreatedByProfile == nil || *r.CreatedByProfile != p18 {
		t.Errorf("single recording: %+v, want created by %q", r, p18)
	}
	rules := e.supplements("p18", rulesPath)
	if len(rules) != 1 || rules[0].CreatedByProfile == nil || *rules[0].CreatedByProfile != px || rules[0].SeriesKey == nil ||
		!hexKey.MatchString(*rules[0].SeriesKey) || ofRule.SeriesKey == nil || *rules[0].SeriesKey != *ofRule.SeriesKey {
		t.Errorf("rule: %+v, want created by %q with the key of its recording %+v", rules, px, ofRule)
	}

	// canEdit: the creator and the primary profile may, another adult profile of the account may not.
	e.exec(`UPDATE profiles SET live_tv = 1, max_rating = 18 WHERE id = ?`, e.pf.f.P0.ID)
	for token, want := range map[string]map[time.Time]string{
		"px":  {e.next: "r true, s true", e.later: "r false, s -"},
		"p18": {e.next: "r true, s true", e.later: "r true, s -"},
		"p0":  {e.next: "r false, s false", e.later: "r false, s -"},
	} {
		got := e.guideCanEdit(token)
		for start, w := range want {
			if got[start] != w {
				t.Errorf("%s: marks at %s: %q, want %q", token, start.Format(time.TimeOnly), got[start], w)
			}
		}
	}

	// The creator is gone: the field is absent at the recording and at the rule.
	e.exec(`DELETE FROM profiles WHERE id = ?`, e.pf.f.PX.ID)
	for _, r := range e.supplements("p18", recordingsPath+"?view=upcoming") {
		if r.ID == rule.Next.ID && r.CreatedByProfile != nil {
			t.Errorf("recording of a gone profile: %+v", r)
		}
	}
	if rules := e.supplements("p18", rulesPath); len(rules) != 1 || rules[0].CreatedByProfile != nil || rules[0].SeriesKey == nil {
		t.Errorf("rule of a gone profile: %+v", rules)
	}

}

// libraryRecording adds an ended recording of the account and the profile on the channel, with a
// title and an age rating (nil = unknown), and returns its public id.
func (e *recordingEnv) libraryRecording(account, profile, channel int64, homeOnly int, title string, age any, hour int) string {
	e.t.Helper()
	id, err := recstore.NewKey()
	if err != nil {
		e.t.Fatal(err)
	}
	start := time.Now().Add(-time.Duration(100-hour) * time.Hour).UnixMilli()
	e.exec(`INSERT INTO recordings (public_id, account_id, profile_id, kind, sandbox_origin, channel_id, channel_name, home_only, title,
		air_start, air_end, window_start, window_end, state, age_rating, created_at, updated_at)
		VALUES (?, ?, ?, 'instant', 0, ?, 'Kanal', ?, ?, ?, ?, ?, ?, 'completed', ?, 1, 1)`,
		id, account, profile, channel, homeOnly, title, start, start+3_600_000, start, start+3_600_000, age)
	return id
}

// findIDs lists the view library with the query given (already encoded) from the device address.
func (e *recordingEnv) findIDs(remote, token, query string) ([]string, int) {
	e.t.Helper()
	rec := e.from(remote, http.MethodGet, recordingsPath+"?view=library&"+query, token, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s lists %s: status %d (%s)", token, query, rec.Code, rec.Body.String())
	}
	var out recordingListJSON
	decodeJSON(e.t, rec.Body.Bytes(), &out)
	ids := []string{}
	for _, r := range out.Items {
		ids = append(ids, r.ID)
	}
	return ids, out.Total
}

// TestRecordingSearchThroughTheContract (V-3, V-4, section 18 DVR-006): q and media only in the view
// library, q of 2 to 100 characters, media of three values (422 validation_failed otherwise, as for
// series out of place); the search finds and counts only what the list shows without it: a profile
// with an age limit finds no recording above it, another account's recording is no hit, a recording
// of a source «Nur im Heimnetz» is found at home and not away. Without the parameters the list is
// unchanged.
func TestRecordingSearchThroughTheContract(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	e.setFolder()
	owner, guest := e.pf.f.Account.ID, e.pf.f.Guest.ID
	hidden := e.libraryRecording(owner, e.pf.f.P18.ID, e.open, 0, "Geheimakte 100%", nil, 1)
	open := e.libraryRecording(owner, e.pf.f.P18.ID, e.open, 0, "Geheimakte Kinder", 6, 2)
	foreign := e.libraryRecording(guest, e.pf.f.PG.ID, e.open, 0, "Geheimakte", 6, 3) // the guest account has the limit 12
	home := e.libraryRecording(owner, e.pf.f.P18.ID, e.homeOnly, 1, "Heimkino Geheimakte", nil, 4)

	q := "q=" + url.QueryEscape("geheimakte")
	if ids, total := e.findIDs(recHome, "p18", q); !slices.Equal(ids, []string{home, open, hidden}) || total != 3 {
		t.Errorf("primary profile at home: %v of %d", ids, total)
	}
	if ids, total := e.findIDs("192.0.2.1:5000", "p18", q); !slices.Equal(ids, []string{open, hidden}) || total != 2 {
		t.Errorf("primary profile away: %v of %d, want without %s", ids, total, home)
	}
	if ids, total := e.findIDs(recHome, "p12", q); !slices.Equal(ids, []string{open}) || total != 1 {
		t.Errorf("profile 12: %v of %d, want only %s", ids, total, open)
	}
	if ids, total := e.findIDs(recHome, "pg", q); !slices.Equal(ids, []string{foreign}) || total != 1 {
		t.Errorf("guest account: %v of %d, want only %s", ids, total, foreign)
	}
	if ids, total := e.findIDs(recHome, "p18", "q="+url.QueryEscape("0%")); !slices.Equal(ids, []string{hidden}) || total != 1 {
		t.Errorf("%% as a character: %v of %d", ids, total)
	}
	if ids, total := e.findIDs(recHome, "p18", "media=programme&q="+url.QueryEscape("kinder")); !slices.Equal(ids, []string{open}) || total != 1 {
		t.Errorf("q and media: %v of %d", ids, total)
	}
	if ids, total := e.findIDs(recHome, "p18", "media=movie"); len(ids) != 0 || total != 0 {
		t.Errorf("media movie without matches: %v of %d", ids, total)
	}
	if ids, total := e.findIDs(recHome, "p18", "limit=50"); !slices.Equal(ids, []string{home, open, hidden}) || total != 3 {
		t.Errorf("the list without the parameters: %v of %d", ids, total)
	}

	for _, query := range []string{
		"view=upcoming&q=geheim", "view=running&media=movie", "view=library&q=g", "view=library&q=" + url.QueryEscape("  g  "),
		"view=library&q=" + strings.Repeat("a", 101), "view=library&media=film",
		"view=library&series=" + strings.Repeat("a", 32) + "&q=geheim",
	} {
		wantProblem(t, query, send(t, e.h, http.MethodGet, recordingsPath+"?"+query, "p18", "", nil), http.StatusUnprocessableEntity, "validation_failed")
	}
	// Without the TV right 404 before the checks of the input.
	wantProblem(t, "without the right", send(t, e.h, http.MethodGet, recordingsPath+"?view=upcoming&q=g", "p16", "", nil),
		http.StatusNotFound, "not_found")
}

// V-5: running in the stock of getStats counts the recordings that run now in the store set, as the
// rest of the stock (section 16.3).
func TestStatsRecordingsRunning(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	recordings := recsvc.New(pf.f.DB, vistest.Logger())
	t.Cleanup(recordings.Stop)
	pf.admin.WithRecordings(recordings)
	store, err := recstore.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	running := func() *int {
		t.Helper()
		rec := send(t, pf.h, http.MethodGet, BasePath+"/admin/stats?days=7", "p18", "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("stats: status %d (%s)", rec.Code, rec.Body.String())
		}
		var st struct {
			Recordings *struct{ Stock struct{ Running *int } }
		}
		decodeJSON(t, rec.Body.Bytes(), &st)
		if st.Recordings == nil {
			t.Fatal("no section recordings")
		}
		return st.Recordings.Stock.Running
	}
	if n := running(); n == nil || *n != 0 {
		t.Errorf("without recordings: running %v, want 0", n)
	}
	now := time.Now().UnixMilli()
	insert := func(id, state, storeID string) {
		t.Helper()
		if _, err := pf.f.DB.Write.Exec(`INSERT INTO recordings (public_id, account_id, kind, sandbox_origin, store_id, channel_name, home_only,
			air_start, air_end, window_start, window_end, state, started_at, bytes, created_at, updated_at)
			VALUES (?, ?, 'instant', 0, ?, 'Eins', 0, ?, ?, ?, ?, ?, ?, 100, 1, 1)`,
			id, pf.f.Account.ID, storeID, now-60_000, now+3_600_000, now-60_000, now+3_600_000, state, now-60_000); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pf.f.DB.Write.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('recording.store', ?, 1)`, store); err != nil {
		t.Fatal(err)
	}
	other, err := recstore.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	insert("01JRUNNING0000000000000001", "recording", store)
	insert("01JRUNNING0000000000000002", "completed", store)
	insert("01JRUNNING0000000000000003", "recording", other) // an earlier store
	if n := running(); n == nil || *n != 1 {
		t.Errorf("one running recording in the store set: running %v, want 1", n)
	}
}
