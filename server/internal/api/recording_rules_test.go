package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The series rules through the contract (concept 32 package 3b part 2, sections 7.6, 9.2, 9.3 and
// 13.1), with the environment of the recordings of the viewers.

const rulesPath = recordingsPath + "/rules"

// ruleJSON is a LiveRecordingRule as a test reads it.
type ruleJSON struct {
	ID, ChannelName, Title                                     string
	ChannelID                                                  int64 `json:"channelId"`
	CanEdit, NotRunHere, ChannelMissing, LimitReached, Resting bool
	Next                                                       *struct {
		ID    string
		Start time.Time
		State string
	}
	Recordings int
}

func (e *recordingEnv) createRule(token string, channel int64, start time.Time) (int, ruleJSON) {
	e.t.Helper()
	rec := send(e.t, e.h, http.MethodPost, rulesPath, token, singleOrder(channel, start), nil)
	var out ruleJSON
	if rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		decodeJSON(e.t, rec.Body.Bytes(), &out)
	} else if rec.Code == http.StatusAccepted && rec.Body.Len() != 0 {
		e.t.Fatalf("202 carries a body: %s", rec.Body.String())
	}
	return rec.Code, out
}

func (e *recordingEnv) rules(token string) []ruleJSON {
	e.t.Helper()
	rec := send(e.t, e.h, http.MethodGet, rulesPath, token, "", nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s lists the rules: status %d (%s)", token, rec.Code, rec.Body.String())
	}
	var out struct{ Items []ruleJSON }
	decodeJSON(e.t, rec.Body.Bytes(), &out)
	return out.Items
}

// ruleMarks reads the marks «Serie wird aufgenommen» of the guide and of next in the channel list.
func (e *recordingEnv) ruleMarks(token string) (guide map[time.Time]string, next string) {
	e.t.Helper()
	type mark struct{ ID string }
	rec := send(e.t, e.h, http.MethodGet, BasePath+"/live/guide", token, "", nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s reads the guide: status %d", token, rec.Code)
	}
	var g struct {
		Channels []struct {
			ID         int64
			Programmes []struct {
				Start      time.Time
				SeriesRule *mark
			}
		}
	}
	decodeJSON(e.t, rec.Body.Bytes(), &g)
	guide = map[time.Time]string{}
	for _, c := range g.Channels {
		for _, p := range c.Programmes {
			if c.ID == e.open && p.SeriesRule != nil {
				guide[p.Start.UTC()] = p.SeriesRule.ID
			}
		}
	}
	rec = send(e.t, e.h, http.MethodGet, BasePath+"/live/channels", token, "", nil)
	var l struct {
		Channels []struct {
			ID   int64
			Next *struct{ SeriesRule *mark }
		}
	}
	decodeJSON(e.t, rec.Body.Bytes(), &l)
	for _, c := range l.Channels {
		if c.ID == e.open && c.Next != nil && c.Next.SeriesRule != nil {
			next = c.Next.SeriesRule.ID
		}
	}
	return guide, next
}

// TestRecordingRuleViewers walks the series rules: the status codes of createLiveRecordingRule (201,
// 200, 202, 404, 409, 422), the list, the marks, the groups of the library, the number of rules in the
// administration, and the rights of section 9.2 for deleting: the creator and the primary profile
// may, another profile of the account gets 403 recording_not_yours, another account 404.
func TestRecordingRuleViewers(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	wantProblem(t, "rule without a folder", send(t, e.h, http.MethodPost, rulesPath, "px", singleOrder(e.open, e.next), nil),
		http.StatusConflict, "recording_storage_unavailable")
	e.setFolder()

	code, rule := e.createRule("px", e.open, e.next)
	if code != http.StatusCreated || len(rule.ID) != 26 || rule.ChannelID != e.open || rule.ChannelName != "Eins" || rule.Title != recTitleNext ||
		!rule.CanEdit || rule.NotRunHere || rule.ChannelMissing || rule.LimitReached || rule.Resting || rule.Next == nil ||
		!rule.Next.Start.Equal(e.next) || rule.Next.State != "planned" {
		t.Fatalf("new rule: status %d, %+v", code, rule)
	}
	if code, again := e.createRule("p18", e.open, e.next); code != http.StatusOK || again.ID != rule.ID || !again.CanEdit {
		t.Errorf("the primary profile creates the rule again: status %d, %+v", code, again)
	}
	if rules := e.rules("p18"); len(rules) != 1 || rules[0].ID != rule.ID {
		t.Errorf("the primary profile lists %+v", rules)
	}
	up := e.list("p18", "upcoming")
	if up.Total != 1 || up.Items[0].Kind != "series" || up.Items[0].ID != rule.Next.ID {
		t.Errorf("the planned recording of the rule: %+v", up)
	}
	if guide, next := e.ruleMarks("p18"); guide[e.next] != rule.ID || next != rule.ID || guide[e.later] != "" {
		t.Errorf("rule marks of the primary profile: %v, next %q", guide, next)
	}

	// The inputs and the state.
	wantProblem(t, "no programme starts there", send(t, e.h, http.MethodPost, rulesPath, "p18", singleOrder(e.open, e.next.Add(time.Minute)), nil),
		http.StatusConflict, "programme_changed")
	wantProblem(t, "unknown channel", send(t, e.h, http.MethodPost, rulesPath, "p18", singleOrder(99999, e.next), nil),
		http.StatusNotFound, "not_found")
	wantProblem(t, "a channel «Nur im Heimnetz» away", send(t, e.h, http.MethodPost, rulesPath, "p18", singleOrder(e.homeOnly, e.homeNext), nil),
		http.StatusNotFound, "not_found")

	// Rights: another profile of the account 403, another account and a profile without the right
	// 404, a profile that may not see the rule 404 and 202 for its own.
	wantProblem(t, "another profile deletes", send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "p0", "", nil), http.StatusNotFound, "not_found")
	e.exec(`UPDATE profiles SET live_tv = 1 WHERE id = ?`, e.pf.f.P0.ID)
	e.exec(`UPDATE profiles SET max_rating = 18 WHERE id = ?`, e.pf.f.P0.ID)
	wantProblem(t, "another adult profile deletes", send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "p0", "", nil),
		http.StatusForbidden, "recording_not_yours")
	wantProblem(t, "another account deletes", send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "pg", "", nil), http.StatusNotFound, "not_found")
	if rules := e.rules("pg"); len(rules) != 0 {
		t.Errorf("another account lists %+v", rules)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "", ""}, {http.MethodPost, "", singleOrder(e.open, e.next)}, {http.MethodDelete, "/" + rule.ID, ""},
	} {
		wantProblem(t, "p16 "+c.method, send(t, e.h, c.method, rulesPath+c.path, "p16", c.body, nil), http.StatusNotFound, "not_found")
	}
	if code, _ := e.createRule("p12", e.open, e.next); code != http.StatusAccepted {
		t.Errorf("the limited profile creates the rule that exists: status %d, want 202", code)
	}
	if code, _ := e.createRule("p12", e.open, e.later); code != http.StatusAccepted {
		t.Errorf("the limited profile creates a rule: status %d, want 202", code)
	}
	if rules := e.rules("p12"); len(rules) != 0 {
		t.Errorf("the limited profile lists %+v", rules)
	}
	wantProblem(t, "the limited profile deletes", send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "p12", "", nil), http.StatusNotFound, "not_found")
	if guide, next := e.ruleMarks("p12"); len(guide) != 0 || next != "" {
		t.Errorf("rule marks of the limited profile: %v, %q", guide, next)
	}
	// The other mode does not delete it.
	rec := send(t, e.sandbox, http.MethodDelete, rulesPath+"/"+rule.ID, "p18", "", nil)
	wantProblem(t, "sandbox deletes a rule of production", rec, http.StatusConflict, "sandbox")

	// The administration counts the rules, without a title.
	rec = send(t, e.h, http.MethodGet, BasePath+"/admin/live/recordings/accounts", "p18", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), recTitleNext) || strings.Contains(rec.Body.String(), recTitleLater) {
		t.Fatalf("accounts: status %d (%s)", rec.Code, rec.Body.String())
	}
	var accounts []struct {
		AccountID int64 `json:"accountId"`
		Rules     int
	}
	decodeJSON(t, rec.Body.Bytes(), &accounts)
	for _, a := range accounts {
		want := map[int64]int{e.pf.f.P18.AccountID: 2}[a.AccountID]
		if a.Rules != want {
			t.Errorf("account %d has %d rules, want %d", a.AccountID, a.Rules, want)
		}
	}

	// The series parameter of the list: only with the view library.
	key := strings.Repeat("ab", 16)
	wantProblem(t, "series with another view", send(t, e.h, http.MethodGet, recordingsPath+"?view=upcoming&series="+key, "p18", "", nil),
		http.StatusUnprocessableEntity, "validation_failed")
	if rec := send(t, e.h, http.MethodGet, recordingsPath+"?view=library&series="+key, "p18", "", nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"total":0`) {
		t.Errorf("an unknown series: status %d (%s)", rec.Code, rec.Body.String())
	}

	// 100 rules per account.
	for i := range 100 {
		e.exec(`INSERT INTO recording_rules (public_id, account_id, sandbox_origin, channel_name, title, series_key, created_at, updated_at)
			VALUES (?, ?, 0, 'Weg', 'Serie', ?, 1, 1)`, fmt.Sprintf("01KR%022d", i), e.pf.f.Guest.ID, fmt.Sprintf("%032d", i))
	}
	rec = send(t, e.h, http.MethodPost, rulesPath, "pg", singleOrder(e.open, e.next), nil)
	wantProblem(t, "the 101st rule", rec, http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(rec.Body.String(), "rule_limit_reached") {
		t.Errorf("the 101st rule: %s", rec.Body.String())
	}

	// The creator deletes: the planned recording goes, the rule too.
	if rec := send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "px", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("the creator deletes: status %d (%s)", rec.Code, rec.Body.String())
	}
	if l := e.list("p18", "upcoming"); l.Total != 1 {
		t.Errorf("after the delete: %+v, want only the recording of the other rule", l)
	}
	wantProblem(t, "a second delete", send(t, e.h, http.MethodDelete, rulesPath+"/"+rule.ID, "p18", "", nil), http.StatusNotFound, "not_found")
}
