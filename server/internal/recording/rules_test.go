package recording

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The series rules (concept 32 section 7.6, 9.2, 9.3 and 17.2, package 3b part 2).

// episodeAt puts a programme of a series with its episode data on a channel of the fake TV service.
func (e *planEnv) episodeAt(channel int64, title string, start time.Time, season, number int, episodeID, seriesID string) live.ChannelProgramme {
	p := live.ChannelProgramme{Start: start.UTC().Truncate(time.Millisecond), Title: title, Season: season, Episode: number,
		EpisodeID: episodeID, SeriesID: seriesID, EPGSourceID: 1, EPGChannelID: "eins.example"}
	p.End = p.Start.Add(45 * time.Minute)
	e.live.mu.Lock()
	e.live.programmes[channel] = append(e.live.programmes[channel], p)
	e.live.mu.Unlock()
	return p
}

// rule creates the series rule of a programme for the profile and returns it.
func (e *planEnv) rule(profile, channel int64, p live.ChannelProgramme) model.RecordingRule {
	e.t.Helper()
	u, created, err := e.svc.CreateRule(e.ctx, nil, session(profile), model.RecordingRuleInput{ChannelID: channel, ProgrammeStart: p.Start})
	if err != nil || u == nil || !created {
		e.t.Fatalf("rule: %+v, created %v, %v", u, created, err)
	}
	return *u
}

// ruleStarts returns the programme starts of the rows of rules in a state, by start.
func (e *planEnv) ruleStarts(state string) []int64 {
	e.t.Helper()
	rows, err := e.db.Write.QueryContext(e.ctx, `SELECT programme_start FROM recordings WHERE rule_id IS NOT NULL AND state = ? ORDER BY programme_start`, state)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func starts(ps ...live.ChannelProgramme) []int64 {
	out := make([]int64, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Start.UnixMilli())
	}
	return out
}

// A rule plans every future programme of its series on its channel, each episode once, and nothing
// of another series; a second rule of the same series is the one that exists.
func TestRulePlansEachEpisodeOnce(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	p2 := e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	e.episodeAt(chOne, "Die Reporter", now.Add(3*time.Hour), 1, 1, "EP01234567.0001", "EP01234567") // a repeat
	p4 := e.episodeAt(chOne, "Reporter (Wh.)", now.Add(4*time.Hour), 1, 3, "EP01234567.0003", "SH01234567")
	e.episodeAt(chOne, "Nachrichten", now.Add(5*time.Hour), 0, 0, "", "")
	e.episodeAt(chTwo, "Die Reporter", now.Add(time.Hour), 1, 4, "EP01234567.0004", "EP01234567") // another channel
	e.episodeAt(chOne, "Die Reporter", now.Add(-10*time.Minute), 1, 5, "EP01234567.0005", "EP01234567")
	e.episodeAt(chOne, "Die Reporter", now.Add(49*time.Hour), 1, 6, "EP01234567.0006", "EP01234567") // after the window

	u := e.rule(pSecond, chOne, p2)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p1, p2, p4); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want %v", got, want)
	}
	if u.ChannelID != chOne || u.ChannelName != "Eins" || u.Title != "Die Reporter" || !u.CanEdit || u.NotRunHere ||
		u.ChannelMissing || u.LimitReached || u.Resting || u.Next == nil || !u.Next.Start.Equal(p1.Start) ||
		u.Next.State != model.RecordingPlanned || u.Recordings != 0 {
		t.Fatalf("rule %+v", u)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE rule_id IS NOT NULL AND kind = 'series' AND profile_id = ? AND series_key IS NOT NULL`, pSecond); n != 3 {
		t.Errorf("%d recordings of the rule with kind, profile and group key, want 3", n)
	}
	// Again: the rule that exists, nothing planned twice.
	again, created, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p4.Start})
	if err != nil || created || again == nil || again.ID != u.ID {
		t.Fatalf("second rule of the series: %+v, created %v, %v", again, created, err)
	}
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings WHERE rule_id IS NOT NULL`); n != 3 {
		t.Errorf("%d recordings after a programme load, want 3", n)
	}
	if n := e.count(`SELECT count(*) FROM recording_rules`); n != 1 {
		t.Errorf("%d rules, want 1", n)
	}
	// The other channel is a rule of its own.
	other := e.rule(pPrimary, chTwo, live.ChannelProgramme{Start: p1.Start})
	if other.ID == u.ID || other.ChannelID != chTwo {
		t.Fatalf("rule of the other channel %+v", other)
	}
	// A programme that does not start there, or ended, makes no rule.
	if _, _, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p1.Start.Add(time.Minute)}); !errors.Is(err, model.ErrProgrammeChanged) {
		t.Errorf("rule of no programme: %v", err)
	}
	if _, _, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: 99, ProgrammeStart: p1.Start}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("rule of an unknown channel: %v", err)
	}
}

// Only an episode completed with the whole programme and a file counts as there (K32-T-35), on any
// channel; one that is incomplete, without its file or being deleted is planned again.
func TestRuleSkipsOnlyWholeEpisodes(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	var ps []live.ChannelProgramme
	for i := 1; i <= 5; i++ {
		ps = append(ps, e.episodeAt(chOne, "Die Reporter", now.Add(time.Duration(i)*time.Hour), 1, i, fmt.Sprintf("EP01234567.%04d", i), "EP01234567"))
	}
	past := now.Add(-48 * time.Hour)
	kept := map[int]map[string]any{
		1: {"state": "completed", "whole_programme": 1},
		2: {"state": "completed", "whole_programme": 0},
		3: {"state": "completed", "whole_programme": 1, "file_missing": 1},
		4: {"state": "completed", "whole_programme": 1, "deleting": 1},
		5: {"state": "incomplete", "reason": "gap", "whole_programme": 0},
	}
	for i, set := range kept {
		set["channel_id"], set["channel_name"] = chTwo, "Zwei" // K32-T-35: every channel counts
		set["title"], set["season"], set["episode"], set["series_id"] = "Die Reporter", 1, i, "SH01234567"
		e.insert(i, set["state"].(string), past, past.Add(time.Hour), set)
	}
	e.rule(pPrimary, chOne, ps[0])
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(ps[1:]...); !slices.Equal(got, want) {
		t.Fatalf("planned %v, want %v (only episode 1 is there whole)", got, want)
	}
}

// The marker «abgesagt»: a profile that cancels a planned recording of a rule leaves the marker, the
// rule does not plan the airing again, no list shows the marker, and it goes after its window.
func TestRuleMarkerBlocksTheAiring(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		e.rule(pPrimary, chOne, p1)
		id := e.text(`SELECT public_id FROM recordings WHERE rule_id IS NOT NULL`)
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil {
			t.Fatal(err)
		}
		if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND state = 'cancelled' AND reason = 'stopped_by_user' AND cancelled_marker = 1`, id); n != 1 {
			t.Fatal("the cancelled recording of a rule is no marker")
		}
		e.svc.GuidesLoaded(e.ctx, nil)
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
			t.Fatalf("%d rows after a programme load, want only the marker", n)
		}
		for _, view := range []string{"upcoming", "running", "library"} {
			list, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), view, "", 0)
			if err != nil || len(list.Items) != 0 || list.Total != 0 {
				t.Errorf("view %s shows the marker: %+v, %v", view, list, err)
			}
		}
		if _, err := e.svc.Recording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("the marker answers: %v", err)
		}
		// A single recording of another programme stays a plain cancel: no marker.
		p2 := e.programme(chTwo, "Tatort", now.Add(2*time.Hour), time.Hour)
		single := e.order(pPrimary, chTwo, p2)
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), single); err != nil || e.row(single).found {
			t.Fatalf("cancelled single recording: %+v, %v", e.row(single), err)
		}
		time.Sleep(time.Hour + 50*time.Minute + time.Millisecond)
		e.svc.GuidesLoaded(e.ctx, nil)
		if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
			t.Errorf("%d rows after the window of the marker, want 0", n)
		}
	})
}

// Deleting a rule cancels what has not begun and keeps what runs or has data, without its rule; the
// creator and the primary profile may, another profile gets 403, another account 404 (section 9.2).
func TestDeleteRule(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	u := e.rule(pSecond, chOne, p1)
	var ruleID int64
	if err := e.db.Write.QueryRowContext(e.ctx, `SELECT id FROM recording_rules`).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	e.insert(1, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour), map[string]any{"rule_id": ruleID, "kind": "series"})
	e.insert(2, model.RecordingCompleted, now.Add(-48*time.Hour), now.Add(-47*time.Hour), map[string]any{"rule_id": ruleID, "kind": "series"})
	e.insert(3, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"rule_id": ruleID, "kind": "series",
		"channel_id": chTwo})

	if err := e.svc.DeleteRule(e.ctx, nil, session(pTwelve), u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a profile that does not see the rule: %v", err)
	}
	if err := e.svc.DeleteRule(e.ctx, nil, session(pGuest), u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("another account: %v", err)
	}
	if err := e.svc.DeleteRule(e.ctx, nil, session(pSecond+100), u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("an unknown profile: %v", err)
	}
	e.exec(`INSERT INTO profiles (id, account_id, name, max_rating, is_default, live_tv, created_at, updated_at) VALUES (14, 1, 'Dritt', 18, 0, 1, 1, 1)`)
	if err := e.svc.DeleteRule(e.ctx, nil, session(14), u.ID); !errors.Is(err, model.ErrRecordingNotYours) {
		t.Errorf("another profile of the account: %v", err)
	}
	if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), u.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recording_rules`); n != 0 {
		t.Errorf("%d rules after the delete", n)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE state IN ('planned', 'waiting')`); n != 0 {
		t.Errorf("%d planned or waiting recordings of the deleted rule remain", n)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE state IN ('recording', 'completed') AND rule_id IS NULL AND kind = 'series'`); n != 2 {
		t.Errorf("%d running and kept recordings without their rule, want 2", n)
	}
	if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), u.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("a second delete: %v", err)
	}
	// The creator may delete its own rule.
	own := e.rule(pSecond, chOne, p1)
	if err := e.svc.DeleteRule(e.ctx, nil, session(pSecond), own.ID); err != nil {
		t.Errorf("the creator: %v", err)
	}
}

// At most 100 rules per account (K32-S-15); the limit counts for a rule the profile may not see as
// for a new one.
func TestRuleLimitPerAccount(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	p := e.episodeAt(chOne, "Die Reporter", time.Now().Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	for i := range MaxRules {
		e.exec(`INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_id, channel_name, title, series_key, created_at, updated_at)
			VALUES (?, 1, ?, 0, ?, 'Zwei', ?, ?, 1, 1)`, fmt.Sprintf("01KR%022d", i), pPrimary, chTwo, fmt.Sprintf("Serie %d", i), fmt.Sprintf("%032d", i))
	}
	_, _, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p.Start})
	wantValidation(t, "the 101st rule", err, "programmeStart", "rule_limit_reached")
	if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
		t.Errorf("%d recordings planned by a refused rule", n)
	}
	// Another account has its own limit.
	if _, created, err := e.svc.CreateRule(e.ctx, nil, session(pGuest), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p.Start}); err != nil || !created {
		t.Errorf("rule of the guest: %v", err)
	}
}

// At the limit of 500 planned recordings a rule plans what fits and shows the hint; the next
// application with room clears it (section 7.6).
func TestRuleStopsAtThePlannedLimit(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	far := now.Add(24 * time.Hour)
	for i := range MaxPlanned - 1 {
		e.insert(i, model.RecordingPlanned, far, far.Add(time.Hour), map[string]any{"channel_id": chTwo, "programme_start": far.UnixMilli() + int64(i)})
	}
	u := e.rule(pPrimary, chOne, p1)
	if got := e.ruleStarts(model.RecordingPlanned); len(got) != 1 || !u.LimitReached {
		t.Fatalf("planned %v, rule %+v; want one and the hint", got, u)
	}
	e.exec(`DELETE FROM recordings WHERE rule_id IS NULL AND public_id IN (SELECT public_id FROM recordings WHERE rule_id IS NULL LIMIT 10)`)
	e.svc.GuidesLoaded(e.ctx, nil)
	rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
	if err != nil || len(rules) != 1 || rules[0].LimitReached || len(e.ruleStarts(model.RecordingPlanned)) != 2 {
		t.Fatalf("after room: %+v, %v, planned %v", rules, err, e.ruleStarts(model.RecordingPlanned))
	}
}

// «Sender fehlt»: a rule whose channel is gone or off plans nothing and says so; a rule of an account
// without the TV right rests.
func TestRuleWithoutItsChannel(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pPrimary, chOne, p1)
	e.exec(`DELETE FROM recordings`)
	e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins", Number: 1, Enabled: false})
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
		t.Fatalf("a rule of a switched-off channel planned %d", n)
	}
	e.live.mu.Lock()
	delete(e.live.channels, chOne)
	e.live.mu.Unlock()
	e.svc.GuidesLoaded(e.ctx, nil)
	rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
	if err != nil || len(rules) != 1 || !rules[0].ChannelMissing || rules[0].ChannelID != 0 || rules[0].ChannelName != "Eins" {
		t.Fatalf("rule of a channel that is gone: %+v, %v", rules, err)
	}
	if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
		t.Fatalf("a rule of a channel that is gone planned %d", n)
	}
	e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins", Number: 1, Enabled: true})
	e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = 1`)
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
		t.Fatalf("a rule of an account without the TV right planned %d", n)
	}
	e.exec(`UPDATE accounts SET live_tv = 1 WHERE id = 1`)
	e.svc.GuidesLoaded(e.ctx, nil)
	if n := e.count(`SELECT count(*) FROM recordings`); n != 1 {
		t.Fatalf("with channel and right again: %d planned, want 1", n)
	}
}

// A profile with an age limit sees a rule only through a recording of it it may see (section 9.3);
// a rule it creates is answered like a hidden one, and the guide marks follow the same rule.
func TestRuleVisibility(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	u, created, err := e.svc.CreateRule(e.ctx, nil, session(pTwelve), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p1.Start})
	if err != nil || u != nil || created {
		t.Fatalf("rule of a profile that may not see it: %+v, %v, %v", u, created, err)
	}
	if n := e.count(`SELECT count(*) FROM recording_rules WHERE profile_id = ?`, pTwelve); n != 1 {
		t.Fatal("the rule was not stored")
	}
	// An existing hidden rule answers the same.
	again, created, err := e.svc.CreateRule(e.ctx, nil, session(pTwelve), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: p1.Start})
	if err != nil || again != nil || created {
		t.Fatalf("the hidden rule again: %+v, %v, %v", again, created, err)
	}
	for _, p := range []int64{pTwelve, pSix} {
		if rules, err := e.svc.Rules(e.ctx, nil, session(p)); err != nil || len(rules) != 0 {
			t.Errorf("profile %d sees %+v, %v", p, rules, err)
		}
		if marks, err := e.svc.RuleMarks(e.ctx, nil, session(p), now, now.Add(48*time.Hour)); err != nil || len(marks) != 0 {
			t.Errorf("profile %d has marks %+v, %v", p, marks, err)
		}
	}
	marks, err := e.svc.RuleMarks(e.ctx, nil, session(pPrimary), now, now.Add(48*time.Hour))
	if err != nil || len(marks) != 1 || marks[0].ChannelID != chOne || !marks[0].ProgrammeStart.Equal(p1.Start) {
		t.Fatalf("marks of the primary profile %+v, %v", marks, err)
	}
	e.exec(`UPDATE recordings SET age_rating = 12`)
	rules, err := e.svc.Rules(e.ctx, nil, session(pTwelve))
	if err != nil || len(rules) != 1 || rules[0].Next == nil || rules[0].CanEdit != true {
		t.Fatalf("profile 12 after the rating: %+v, %v", rules, err)
	}
	if rules, _ := e.svc.Rules(e.ctx, nil, session(pSix)); len(rules) != 0 {
		t.Errorf("profile 6 sees %+v", rules)
	}
	// Another account never sees it, and a rule of a channel «Nur im Heimnetz» is hidden away.
	if rules, _ := e.svc.Rules(e.ctx, nil, session(pGuest)); len(rules) != 0 {
		t.Errorf("the guest sees %+v", rules)
	}
	ph := e.episodeAt(chHome, "Daheim", now.Add(time.Hour), 1, 1, "EP09999999.0001", "EP09999999")
	e.rule(pPrimary, chHome, ph)
	e.live.setAway(true)
	if rules, _ := e.svc.Rules(e.ctx, nil, session(pPrimary)); len(rules) != 1 {
		t.Errorf("away from home: %d rules, want 1", len(rules))
	}
	if _, _, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: chHome, ProgrammeStart: ph.Start}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("rule of a channel «Nur im Heimnetz» away: %v", err)
	}
}

// A recording of a rule that ends other than completed applies the rule again: the episode is planned
// at its next airing (section 7.6).
func TestRuleAfterAFailedEpisode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		p2 := e.episodeAt(chOne, "Die Reporter", now.Add(5*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		e.rule(pPrimary, chOne, p1)
		if got := e.ruleStarts(model.RecordingPlanned); !slices.Equal(got, starts(p1)) {
			t.Fatalf("planned %v, want only the first airing", got)
		}
		e.engine.refuse = model.RecordingSourceRefused
		e.start()
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if got := e.ruleStarts(model.RecordingFailed); !slices.Equal(got, starts(p1)) {
			t.Fatalf("failed %v, want the first airing", got)
		}
		if got := e.ruleStarts(model.RecordingPlanned); !slices.Equal(got, starts(p2)) {
			t.Fatalf("planned after the failure %v, want the repeat", got)
		}
	})
}

// E-M11: «Serie aufnehmen» on a running programme creates the rule and then an instant recording of
// the running episode. Begun in the middle, that recording ends completed but without the whole
// programme (section 7.1), so for the rule the episode is not there (K32-T-35): a later airing of
// the same episode is recorded again (section 7.7).
func TestRuleRecordsAgainAfterAnInstantEpisode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		now := time.Now()
		running := e.episodeAt(chOne, "Die Reporter", now.Add(-10*time.Minute), 1, 1, "EP01234567.0001", "EP01234567")
		e.rule(pPrimary, chOne, running)
		if got := e.ruleStarts(model.RecordingPlanned); len(got) != 0 {
			t.Fatalf("planned %v, want nothing: the episode runs already", got)
		}
		// The writer measures the programme from its start: begun ten minutes late, not whole.
		e.engine.set(func(f *fakeEngine) { f.result = Result{Data: true, Bytes: 1000, Whole: false} })
		e.start()
		rec, created, err := e.instant(pPrimary, chOne, nil)
		if err != nil || !created || rec == nil || rec.Programme == nil {
			t.Fatalf("instant recording: %+v, %v, %v", rec, created, err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND kind = 'instant' AND state = 'completed'
			AND whole_programme = 0 AND episode_id = 'EP01234567.0001'`, rec.ID); n != 1 {
			t.Fatalf("the instant recording did not end completed without the whole programme: %+v", e.row(rec.ID))
		}
		repeat := e.episodeAt(chOne, "Die Reporter", time.Now().Add(4*time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		e.svc.GuidesLoaded(e.ctx, nil)
		if got := e.ruleStarts(model.RecordingPlanned); !slices.Equal(got, starts(repeat)) {
			t.Errorf("planned %v, want the later airing of the same episode", got)
		}
	})
}

// TestSandboxRecordingForeignRuleNeverPlans (K32-S-17): a rule of the other mode is never applied, on
// creation of the copy, after a programme load or after an end; its rows stay as they are.
func TestSandboxRecordingForeignRuleNeverPlans(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{true, false} {
		e := newPlanEnv(t, sandbox)
		now := time.Now()
		e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		e.exec(`INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_id, channel_name, title, series_id, series_key, created_at, updated_at)
			VALUES ('01KR0000000000000000000001', 1, ?, ?, ?, 'Eins', 'Die Reporter', 'EP01234567', ?, ?, ?)`,
			pPrimary, flag(!sandbox), chOne, seriesKey("EP01234567", "Die Reporter"), now.UnixMilli(), now.UnixMilli())
		e.svc.GuidesLoaded(e.ctx, nil)
		if err := e.svc.applyRule(e.ctx, 1); err != nil {
			t.Fatal(err)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 0 {
			t.Errorf("sandbox %v: a rule of the other mode planned %d", sandbox, n)
		}
		rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
		if err != nil || len(rules) != 1 || !rules[0].NotRunHere {
			t.Errorf("sandbox %v: rule %+v, %v", sandbox, rules, err)
		}
		if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), "01KR0000000000000000000001"); !errors.Is(err, model.ErrSandbox) {
			t.Errorf("sandbox %v: delete of a rule of the other mode: %v", sandbox, err)
		}
		// The own rule of the series on the channel is another rule.
		if u, created, err := e.svc.CreateRule(e.ctx, nil, session(pPrimary), model.RecordingRuleInput{ChannelID: chOne, ProgrammeStart: now.Add(time.Hour).UTC().Truncate(time.Millisecond)}); err != nil || !created || u.NotRunHere {
			t.Errorf("sandbox %v: own rule %+v, %v, %v", sandbox, u, created, err)
		}
	}
}

// TestSandboxRecordingRuleRestsAfter48Hours (K32-S-23): a rule created in sandbox mode plans only in
// its first 48 hours, then rests and says so.
func TestSandboxRecordingRuleRestsAfter48Hours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, true)
		now := time.Now()
		p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
		u := e.rule(pPrimary, chOne, p1)
		if u.Resting || len(e.ruleStarts(model.RecordingPlanned)) != 1 {
			t.Fatalf("new rule of sandbox mode: %+v", u)
		}
		time.Sleep(SandboxRuleLife - time.Hour)
		p2 := e.episodeAt(chOne, "Die Reporter", time.Now().Add(time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
		e.svc.GuidesLoaded(e.ctx, nil)
		if got := e.ruleStarts(model.RecordingPlanned); !slices.Contains(got, p2.Start.UnixMilli()) {
			t.Fatalf("within 48 hours: planned %v", got)
		}
		time.Sleep(time.Hour)
		p3 := e.episodeAt(chOne, "Die Reporter", time.Now().Add(time.Hour), 1, 3, "EP01234567.0003", "EP01234567")
		e.svc.GuidesLoaded(e.ctx, nil)
		if got := e.ruleStarts(model.RecordingPlanned); slices.Contains(got, p3.Start.UnixMilli()) {
			t.Fatalf("after 48 hours: planned %v", got)
		}
		rules, err := e.svc.Rules(e.ctx, nil, session(pPrimary))
		if err != nil || len(rules) != 1 || !rules[0].Resting {
			t.Fatalf("rule after 48 hours: %+v, %v", rules, err)
		}
	})
}

// The view library groups a series (K32-T-55): one entry for its newest recording with the number of
// episodes the profile sees, and listLiveRecordings with series lists them by season and episode.
func TestLibraryGroupsSeries(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	past := time.Now().Add(-72 * time.Hour)
	key := seriesKey("EP01234567", "Die Reporter")
	out := e.svc.outKey(1, key) // the key leaves the server signed for the account (W-3)
	var ids []string
	for i, ep := range []int{3, 1, 2} {
		start := past.Add(time.Duration(i) * time.Hour)
		ids = append(ids, e.insert(i, model.RecordingCompleted, start, start.Add(time.Hour), map[string]any{"kind": "series", "series_key": key,
			"season": 1, "episode": ep, "title": "Die Reporter", "age_rating": 12}))
	}
	alone := e.insert(9, model.RecordingCompleted, past.Add(10*time.Hour), past.Add(11*time.Hour), map[string]any{"title": "Film"})
	hidden := e.insert(10, model.RecordingCompleted, past.Add(4*time.Hour), past.Add(5*time.Hour), map[string]any{"kind": "series",
		"series_key": key, "season": 2, "episode": 1, "title": "Die Reporter", "age_rating": 16})

	list, err := e.svc.Recordings(e.ctx, nil, session(pPrimary), "library", "", 0)
	if err != nil || list.Total != 2 || len(list.Items) != 2 || list.Items[0].ID != alone || list.Items[1].ID != hidden ||
		list.Items[1].SeriesKey != out || list.Items[1].Episodes != 4 || list.Items[0].SeriesKey != "" || list.Items[0].Episodes != 0 {
		t.Fatalf("library of the primary profile: %+v, %v", list, err)
	}
	list, err = e.svc.Recordings(e.ctx, nil, session(pTwelve), "library", "", 0)
	if err != nil || list.Total != 1 || list.Items[0].ID != ids[2] || list.Items[0].Episodes != 3 {
		t.Fatalf("library of profile 12 (the film without a rating is hidden): %+v, %v", list, err)
	}
	// The episodes of the series by season and episode, page by page.
	series, err := e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), out, "", 2)
	if err != nil || series.Total != 4 || len(series.Items) != 2 || series.Items[0].ID != ids[1] || series.Items[1].ID != ids[2] || series.NextCursor == "" {
		t.Fatalf("first page of the series: %+v, %v", series, err)
	}
	series, err = e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), out, series.NextCursor, 2)
	if err != nil || len(series.Items) != 2 || series.Items[0].ID != ids[0] || series.Items[1].ID != hidden || series.NextCursor != "" {
		t.Fatalf("second page of the series: %+v, %v", series, err)
	}
	if series, err := e.svc.SeriesRecordings(e.ctx, nil, session(pTwelve), out, "", 0); err != nil || series.Total != 3 {
		t.Errorf("series for profile 12: %+v, %v", series, err)
	}
	if series, err := e.svc.SeriesRecordings(e.ctx, nil, session(pGuest), out, "", 0); err != nil || series.Total != 0 || len(series.Items) != 0 {
		t.Errorf("series of another account: %+v, %v", series, err)
	}
	for _, bad := range []string{"", "x", out[:31], out + "0", "ZZ" + out[2:]} {
		_, err := e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), bad, "", 0)
		wantValidation(t, "series key "+bad, err, "series", "invalid_value")
	}
	_, err = e.svc.SeriesRecordings(e.ctx, nil, session(pPrimary), out, "bad", 0)
	wantValidation(t, "bad cursor", err, "cursor", "invalid_value")
}

// The deletion of a profile hands its recordings and rules to the primary profile (section 9.4).
func TestProfileDeletingHandsOver(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	e.rule(pSecond, chOne, p1)
	single := e.order(pSecond, chTwo, e.programme(chTwo, "Tatort", now.Add(time.Hour), time.Hour))
	guest := e.order(pGuest, chTwo, e.programme(chTwo, "Krimi", now.Add(3*time.Hour), time.Hour))
	tx, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ProfileDeleting(e.ctx, 1, pSecond, tx); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(e.ctx, `DELETE FROM profiles WHERE id = ?`, pSecond); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE profile_id = ? AND account_id = 1`, pPrimary); n != 2 {
		t.Errorf("%d recordings of the primary profile, want 2", n)
	}
	if n := e.count(`SELECT count(*) FROM recording_rules WHERE profile_id = ?`, pPrimary); n != 1 {
		t.Errorf("%d rules of the primary profile, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE public_id = ? AND profile_id = ?`, guest, pGuest); n != 1 {
		t.Error("the recording of another account changed")
	}
	if rec, err := e.svc.Recording(e.ctx, nil, session(pPrimary), single); err != nil || !rec.CanEdit {
		t.Errorf("the primary profile and the handed-over recording: %+v, %v", rec, err)
	}
}

// EndAccount ends the runs of the account and only those, and waits for their end state (section 9.4).
func TestEndAccountEndsItsRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		own := e.order(pPrimary, chOne, e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour))
		other := e.order(pGuest, chTwo, e.programme(chTwo, "Krimi", time.Now().Add(10*time.Minute), time.Hour))
		e.start()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if e.row(own).state != model.RecordingRunning || e.row(other).state != model.RecordingRunning {
			t.Fatal("the recordings do not run")
		}
		if err := e.svc.EndAccount(e.ctx, 2); err != nil {
			t.Fatal(err)
		}
		if r := e.row(other); r.state == model.RecordingRunning || r.ended == 0 {
			t.Errorf("the run of the account: %+v", r)
		}
		if e.row(own).state != model.RecordingRunning {
			t.Error("the run of another account ended")
		}
		after, err := e.svc.AccountDeleting(e.ctx, 2, nil)
		if err != nil || after == nil {
			t.Fatalf("hook: %v", err)
		}
		after(e.ctx)
		if e.row(own).state != model.RecordingRunning {
			t.Error("the after function ended a run of another account")
		}
	})
}

// concept 32 section 18, DVR-003: «Regel steht nach Neustart». A rule and what it planned are rows of
// the database: a new service on the same database, as after a restart of the server, has the one
// rule, plans nothing twice at the next programme load and plans a new episode of the series.
func TestRuleSurvivesRestart(t *testing.T) {
	t.Parallel()
	e := newPlanEnv(t, false)
	now := time.Now()
	p1 := e.episodeAt(chOne, "Die Reporter", now.Add(time.Hour), 1, 1, "EP01234567.0001", "EP01234567")
	p2 := e.episodeAt(chOne, "Die Reporter", now.Add(2*time.Hour), 1, 2, "EP01234567.0002", "EP01234567")
	u := e.rule(pSecond, chOne, p1)
	e.svc.GuidesLoaded(e.ctx, nil)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p1, p2); !slices.Equal(got, want) {
		t.Fatalf("before the restart: planned %v, want %v", got, want)
	}
	const ids = `SELECT group_concat(public_id, ',') FROM (SELECT public_id FROM recordings ORDER BY public_id)`
	before := e.text(ids)

	// The next start of the server.
	next := New(e.db, e.svc.log, WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
		WithServerFolders(e.base+"/config", e.base+"/cache", e.base+"/cache/live-pause"))
	next.space = e.svc.space
	next.UseLive(e.live)
	next.GuidesLoaded(e.ctx, nil)
	rules, err := next.Rules(e.ctx, nil, session(pSecond))
	if err != nil || len(rules) != 1 || rules[0].ID != u.ID || rules[0].ChannelID != chOne || rules[0].Title != "Die Reporter" {
		t.Fatalf("rules after the restart: %+v, %v; want the rule %s", rules, err, u.ID)
	}
	if n := e.count(`SELECT count(*) FROM recording_rules`); n != 1 {
		t.Fatalf("%d rules after the restart, want 1", n)
	}
	if after := e.text(ids); after != before {
		t.Fatalf("recordings after the restart %q, want the same %q", after, before)
	}
	// A new episode in the programme data is planned by the rule after the restart, once.
	p3 := e.episodeAt(chOne, "Die Reporter", now.Add(3*time.Hour), 1, 3, "EP01234567.0003", "EP01234567")
	next.GuidesLoaded(e.ctx, nil)
	next.GuidesLoaded(e.ctx, nil)
	if got, want := e.ruleStarts(model.RecordingPlanned), starts(p1, p2, p3); !slices.Equal(got, want) {
		t.Fatalf("after the restart and a new episode: planned %v, want %v", got, want)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE rule_id = (SELECT id FROM recording_rules WHERE public_id = ?)`, u.ID); n != 3 {
		t.Fatalf("%d recordings of the rule, want 3", n)
	}
}
