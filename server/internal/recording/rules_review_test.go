package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The corrections of the review of package 3b part 2 at the rules (W-2, H-2, H-3, H-4, H-8).

// hookLive is the fake TV service with a step that runs once while a rule reads its programmes:
// between the first read of the rule and its write transaction.
type hookLive struct {
	*fakeLive
	once   sync.Once
	before func()
}

func (h *hookLive) ChannelProgrammes(ctx context.Context, id int64, from, until time.Time) ([]live.ChannelProgramme, error) {
	h.once.Do(h.before)
	return h.fakeLive.ChannelProgrammes(ctx, id, from, until)
}

// A rule deleted while it is applied plans nothing: the write transaction reads it again (W-2).
func TestRuleDeletedWhileApplied(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	u := e.rule(pPrimary, chOne, p1)
	e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	e.svc.UseLive(&hookLive{fakeLive: e.live, before: func() {
		if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), u.ID); err != nil {
			t.Errorf("delete: %v", err)
		}
	}})
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recording_rules`); n != 0 {
		t.Fatalf("%d rules, want the rule deleted", n)
	}
	if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
		t.Errorf("%d recordings after the delete, want none (rows of a deleted rule)", n)
	}
	// A new rule never gets the id of the deleted one.
	e.svc.UseLive(e.live)
	again := e.rule(pPrimary, chOne, p1)
	if n := e.count(`SELECT count(*) FROM recording_rules WHERE public_id = ? AND id > 1`, again.ID); n != 1 {
		t.Error("the id of the deleted rule came back")
	}
}

// A switched-off channel shows «Sender fehlt» like a channel that is gone, with its id (H-2).
func TestRuleChannelSwitchedOff(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	p := e.episodeAt(chOne, "Die Reporter", time.Now().Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pPrimary, chOne, p)
	e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins", Number: 1, Enabled: false})
	rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
	if err != nil || len(rules) != 1 || !rules[0].ChannelMissing || rules[0].ChannelID != chOne {
		t.Fatalf("rules %+v, %v", rules, err)
	}
}

// The hint «Grenze erreicht» goes when the rule plans nothing: its channel is off, or its account
// has no TV right (H-3).
func TestRuleLimitHintGoesWhenItNoLongerHolds(t *testing.T) {
	t.Parallel()
	for _, rest := range []string{"channel off", "no right"} {
		e := newPlanEnv(t, false)
		p := e.episodeAt(chOne, "Die Reporter", time.Now().Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		e.rule(pPrimary, chOne, p)
		e.exec(`UPDATE recording_rules SET limit_reached = 1`)
		switch rest {
		case "channel off":
			e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins", Number: 1, Enabled: false})
		case "no right":
			e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = 1`)
		}
		e.svc.GuidesLoaded(e.ctx, nil)
		if n := e.count(`SELECT limit_reached FROM recording_rules`); n != 0 {
			t.Errorf("%s: the hint stays", rest)
		}
	}
}

// The markers whose window is over go after the hook of the programme data, at most once a minute,
// and not in the rounds of the planner (H-4).
func TestRuleMarkersDropAtMostOnceAMinute(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	clock := time.Now().UTC().Truncate(time.Millisecond)
	e.svc.now = func() time.Time { return clock }
	marker := func() string {
		return e.insert(0, model.RecordingCancelled, clock.Add(-2*time.Hour), clock.Add(-time.Hour), map[string]any{
			"kind": "series", "reason": model.RecordingStoppedByUser, "cancelled_marker": 1, "ended_at": clock.Add(-2 * time.Hour).UnixMilli()})
	}
	first := marker()
	e.svc.round(e.ctx)
	if !e.row(first).found {
		t.Fatal("a round of the planner removed the marker")
	}
	e.svc.GuidesLoaded(e.ctx, nil)
	if e.row(first).found {
		t.Fatal("the hook did not remove the marker")
	}
	second := marker()
	clock = clock.Add(30 * time.Second)
	e.svc.GuidesLoaded(e.ctx, nil)
	if !e.row(second).found {
		t.Fatal("removed twice within a minute")
	}
	clock = clock.Add(31 * time.Second)
	e.svc.GuidesLoaded(e.ctx, nil)
	if e.row(second).found {
		t.Fatal("not removed after a minute")
	}
}

// A rule remembers «Nur im Heimnetz» of its channel: when the channel is gone, it still does not
// show away from home, in the list, the delete and the mark of the guide (H-8, section 9.5).
func TestRuleRemembersHomeOnly(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p := e.episodeAt(chHome, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	u := e.rule(pPrimary, chHome, p)
	if n := e.count(`SELECT home_only FROM recording_rules`); n != 1 {
		t.Fatal("the rule did not remember «Nur im Heimnetz»")
	}
	e.live.mu.Lock()
	delete(e.live.channels, chHome)
	e.live.mu.Unlock()
	e.live.setAway(true)
	if rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary)); err != nil || len(rules) != 0 {
		t.Errorf("away: rules %+v, %v", rules, err)
	}
	if marks, err := e.svc.RuleMarks(e.ctx, nil, session(pPrimary), now, now.Add(3*time.Hour)); err != nil || len(marks) != 0 {
		t.Errorf("away: marks %+v, %v", marks, err)
	}
	if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("away: delete %v, want not found", err)
	}
	e.live.setAway(false)
	if rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary)); err != nil || len(rules) != 1 || !rules[0].ChannelMissing {
		t.Errorf("at home: rules %+v, %v", rules, err)
	}
}

// Every query on the rules either comes from a viewer and carries visible_recording_rules, the
// account and the rule «Nur im Heimnetz», or is named here with the reason it needs no profile (H-10,
// the companion of TestRecordingQueriesCarryTheRules for the table recording_rules).
func TestRecordingRuleQueriesCarryTheRules(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "queries", "recordings", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("query files: %v, %v", files, err)
	}
	unscoped := map[string]string{
		"InsertRecordingRule":          "writes; the answer is read through GetVisibleRecordingRule",
		"ListChannelRecordingRules":    "creating a rule: finds the rule of the series inside the transaction; one that exists is answered through GetVisibleRecordingRule",
		"CountRecordingRules":          "the protection limit of the account, a number that no answer carries",
		"ListRecordingRules":           "applying the rules after the programme data, inside the server",
		"GetRecordingRule":             "applying a rule by row id, inside the server",
		"SetRecordingRuleLimit":        "applying a rule, a change by row id",
		"DeleteRecordingRule":          "deleting a rule after GetVisibleRecordingRule found it",
		"CountRecordingRulesByAccount": "numbers per account for the administration, no title",
		"HandRecordingRulesOver":       "the deletion of a profile, inside the transaction of auth",
	}
	name := regexp.MustCompile(`(?m)^-- name: (\w+) :\w+$`)
	table := regexp.MustCompile(`\brecording_rules\b`)
	space := regexp.MustCompile(`\s+`)
	seen := map[string]bool{}
	viewers := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		marks := name.FindAllSubmatchIndex(raw, -1)
		for i, m := range marks {
			end := len(raw)
			if i+1 < len(marks) {
				end = marks[i+1][0]
			}
			query := string(raw[m[2]:m[3]])
			var lines []string
			for _, line := range strings.Split(string(raw[m[1]:end]), "\n") {
				if !strings.HasPrefix(strings.TrimSpace(line), "--") {
					lines = append(lines, line)
				}
			}
			sql := space.ReplaceAllString(strings.Join(lines, " "), " ")
			if !table.MatchString(sql) {
				continue
			}
			seen[query] = true
			if _, ok := unscoped[query]; ok {
				if strings.Contains(query, "Visible") {
					t.Errorf("%s is a query of a viewer and cannot be excused", query)
				}
				if strings.Contains(query, "ByAccount") && (strings.Contains(sql, "title") || strings.Contains(sql, "SELECT *")) {
					t.Errorf("%s: a query of the administration selects titles", query)
				}
				continue
			}
			viewers++
			for _, want := range []string{
				"FROM recording_rules AS u JOIN visible_recording_rules AS v ON v.rule_id = u.id AND v.profile_id = @profile_id",
				"u.account_id = @account_id",
				"(CAST(@away AS INTEGER) = 0 OR (u.home_only = 0 AND",
				"u.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j)",
			} {
				if !strings.Contains(sql, want) {
					t.Errorf("%s reads recording_rules without %q and is not named as a query without a profile", query, want)
				}
			}
		}
	}
	for query := range unscoped {
		if !seen[query] {
			t.Errorf("%s is named as a query without a profile, but there is no such query", query)
		}
	}
	if viewers != 2 {
		t.Errorf("%d queries of viewers on the rules, want 2: one rule and the list", viewers)
	}
}
