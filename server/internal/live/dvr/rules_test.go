package dvr_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-330 (service part), RD-10: the same series twice is one rule (200 with the existing one, the
// number of rows stays); the same title on one channel and on all channels are two rules. The series
// is named after its programme, keeps the zone of the server (m-3) and the pre- and post-roll of the
// administration (Z-9), and plans its appointments in the request.
func TestDvrRuleCreateSeriesOnce(t *testing.T) {
	r := newDvqRig(t)
	first := r.create(1, dvqSeries())
	if !first.Created || first.Rule.Name != dvxTitle || first.Rule.TZ != "Europe/Zurich" || first.Rule.PreMinutes != 2 ||
		first.Rule.PostMinutes != 10 || first.Rule.ChannelID != 1 || first.Rule.ChannelName != "Fiktiv Eins" || first.Rule.AllChannels {
		t.Fatalf("first create %+v", first)
	}
	if first.Rule.Counts.Scheduled != 2 || len(first.Rule.Upcoming) != 2 || !first.Rule.EpisodesDetectable || first.Rule.Next == nil ||
		first.Rule.Next.RuleID != first.Rule.ID || first.Rule.Next.RuleKind != model.LiveRuleSeries {
		t.Fatalf("appointments of the new series %+v", first.Rule)
	}
	again := r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.FirstRunOnly = true }))
	if again.Created || again.Rule.ID != first.Rule.ID || again.Rule.FirstRunOnly {
		t.Fatalf("second create %+v, want the existing rule unchanged", again)
	}
	all := r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.AllChannels = true }))
	if !all.Created || all.Rule.ID == first.Rule.ID || all.Rule.ChannelID != 0 || all.Rule.ChannelName != "" {
		t.Fatalf("series on all channels %+v", all.Rule)
	}
	if n := r.count(`SELECT count(*) FROM live_recording_rules`); n != 2 {
		t.Fatalf("%d rules, want 2", n)
	}
	rec := r.create(1, dvqRecurring())
	if rec.Rule.PreMinutes != 0 || rec.Rule.PostMinutes != 0 || rec.Rule.StartLocal != "18:00" || rec.Rule.DurationMinutes != 30 ||
		!slices.Equal(rec.Rule.Weekdays, []int{1, 2, 3, 4, 5}) || rec.Rule.Name != "Testkanal am Abend" || rec.Rule.EpisodesDetectable {
		t.Fatalf("recurring rule %+v", rec.Rule)
	}
	if again := r.create(1, dvqRecurring()); again.Created || again.Rule.ID != rec.Rule.ID {
		t.Fatalf("the same recurring rule again %+v", again)
	}
}

// AK-L-178 (service part): a series comes only from a chosen programme, never from a free text: a
// name is refused (422), so is a series without programme; an unknown programme is 404, one that is
// over live_programme_past. The right comes before the values (RT-12): without «Aufnahmen» even a
// wrong request is the same 404.
func TestDvrRuleCreateRefuses(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	_, err := r.rules.Create(ctx, s, dvqSeries(func(c *model.LiveRuleCreate) { c.Name = "Testserie" }))
	invalid(t, "a series with a name", "name", err)
	_, err = r.rules.Create(ctx, s, dvqSeries(func(c *model.LiveRuleCreate) { c.ProgrammeRef = "" }))
	invalid(t, "a series without programme", "programmeRef", err)
	_, err = r.rules.Create(ctx, s, dvqSeries(func(c *model.LiveRuleCreate) { c.ProgrammeRef = "1-dvq-unknown" }))
	notFound(t, "an unknown programme", err)
	if _, err = r.rules.Create(ctx, s, dvqSeries(func(c *model.LiveRuleCreate) { c.ProgrammeRef = dvqPastRef })); !errors.Is(err, model.ErrLiveProgrammePast) {
		t.Errorf("a programme that is over: %v", err)
	}
	_, err = r.rules.Create(ctx, s, dvqRecurring(func(c *model.LiveRuleCreate) { c.ChannelID = 9 }))
	notFound(t, "an invisible channel", err)
	r.exec(`UPDATE profiles SET can_live_record = 0 WHERE id = 1`)
	_, err = r.rules.Create(ctx, r.session(1), dvqSeries(func(c *model.LiveRuleCreate) { c.Name = "Testserie" }))
	notFound(t, "a wrong request without the right", err)
	if n := r.count(`SELECT count(*) FROM live_recording_rules`); n != 0 {
		t.Fatalf("%d rules stored", n)
	}
}

// AK-L-364 (rule parts), AK-L-164 (column «Serienregel»), A-12: the primary profile reads the rules of
// a profile with an age limit of its account only with its own «Live-TV», every action false and the
// owner named; every change of it is the same 404 as an unknown rule. The rule of an adult profile,
// of another account and an unknown one are 404 for everybody else.
func TestDvrRuleAccess(t *testing.T) {
	r := newDvqRig(t)
	ctx := t.Context()
	child := r.create(3, dvqSeries()).Rule.ID
	adult := r.create(2, dvqSeries()).Rule.ID
	foreign := r.create(4, dvqSeries()).Rule.ID
	primary := r.session(1)

	got, err := r.rules.Rule(ctx, primary, child)
	if err != nil || got.Actions != (model.LiveRuleActions{}) || got.OwnedBy == nil || got.OwnedBy.ProfileID != 3 ||
		got.OwnedBy.ProfileName != "Kind" || len(got.Upcoming) != 2 || got.Upcoming[0].Actions != (model.LiveRecordingActions{}) {
		t.Fatalf("the primary profile reads the rule of «Kind»: %+v, %v", got, err)
	}
	page, err := r.rules.Rules(ctx, primary, model.LiveRuleQuery{ProfileID: 3})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != child || page.Items[0].Actions.Edit {
		t.Fatalf("the list of «Kind» for the primary profile: %+v, %v", page, err)
	}
	if own, err := r.rules.Rule(ctx, r.session(3), child); err != nil || !own.Actions.Edit || !own.Actions.Delete ||
		!own.Actions.ClearEpisodes || own.OwnedBy != nil {
		t.Fatalf("the own rule of «Kind»: %+v, %v", own, err)
	}

	unknown := "01KB0000000000000000NOPE01"
	for _, id := range []string{child, adult, foreign, unknown} {
		_, err := r.rules.Update(ctx, primary, id, model.LiveRuleUpdate{KeepLast: new(3)})
		notFound(t, "update "+id, err)
		notFound(t, "delete "+id, r.rules.Delete(ctx, primary, id, true))
		notFound(t, "clear "+id, r.rules.ClearEpisodes(ctx, primary, id))
		_, err = r.rules.Preview(ctx, primary, id, dvqSeries())
		notFound(t, "preview "+id, err)
	}
	for _, id := range []string{adult, foreign, unknown} {
		_, err := r.rules.Rule(ctx, primary, id)
		notFound(t, "read "+id, err)
	}
	for _, p := range []int64{2, 4, 99} {
		_, err := r.rules.Rules(ctx, primary, model.LiveRuleQuery{ProfileID: p})
		notFound(t, "the list of profile "+string(rune('0'+p)), err)
	}
	_, err = r.rules.Rule(ctx, r.session(2), child)
	notFound(t, "another adult profile reads «Kind»", err)

	r.exec(`UPDATE profiles SET can_live_tv = 0 WHERE id = 1`)
	_, err = r.rules.Rule(ctx, r.session(1), child)
	notFound(t, "the primary profile without «Live-TV»", err)
	_, err = r.rules.Rules(ctx, r.session(1), model.LiveRuleQuery{ProfileID: 3})
	notFound(t, "the list without «Live-TV»", err)
	r.exec(`UPDATE profiles SET can_live_tv = 1 WHERE id = 1`)
	r.exec(`UPDATE profiles SET max_rating = 18 WHERE id = 3`)
	_, err = r.rules.Rule(ctx, r.session(1), child)
	notFound(t, "«Kind» without an age limit today", err)
	if n := r.count(`SELECT count(*) FROM live_recording_rules`); n != 3 {
		t.Fatalf("%d rules after the refused changes, want 3", n)
	}
}

// AK-L-139 (server part): the tabs of LS-11 list the own series and the own recurring rules by name,
// with their numbers.
func TestDvrRuleList(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	series := r.create(1, dvqSeries()).Rule.ID
	rec := r.create(1, dvqRecurring()).Rule.ID
	r.create(3, dvqSeries())
	for kind, want := range map[string][]string{"": {rec, series}, model.LiveRuleSeries: {series}, model.LiveRuleRecurring: {rec}} {
		page, err := r.rules.Rules(ctx, s, model.LiveRuleQuery{Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, it := range page.Items {
			ids = append(ids, it.ID)
			if it.Upcoming != nil || it.Skipped != nil {
				t.Errorf("list item with upcoming or skipped: %+v", it)
			}
		}
		if page.Total != len(want) || !slices.Equal(ids, want) {
			t.Errorf("kind %q: %v of %d, want %v", kind, ids, page.Total, want)
		}
	}
	if page, err := r.rules.Rules(ctx, s, model.LiveRuleQuery{Kind: model.LiveRuleSeries}); err != nil ||
		page.Items[0].Counts.Scheduled != 2 || page.Items[0].Next == nil {
		t.Fatalf("numbers of the series %+v, %v", page, err)
	}
	_, err := r.rules.Rules(ctx, s, model.LiveRuleQuery{Kind: "keyword"})
	invalid(t, "an unknown kind", "kind", err)
}

// listLiveRecordings with a rule (m-11) and the fields of stage 6 on a recording: the own rule
// filters, a foreign or unknown one is 404; the library carries the stacks of the rules (LS-08); a
// recording of a series names its rule, kind, name, whether its episode is reliable and «Behalte
// die letzten N»; once the rule ended, the rule is absent.
func TestDvrRuleRecordings(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	rule := r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.KeepLast = new(3) })).Rule.ID
	foreign := r.create(4, dvqSeries()).Rule.ID
	r.row("01KB0000000000000000MANU01", 1, 1, "completed", at(-3, 20, 0), at(-3, 21, 0), "")
	r.ruleRow("01KB0000000000000000DONE01", rule, "ns:1:0.2.", at(-2, 20, 15), "exact", "0.2.")
	r.exec(`UPDATE live_recordings SET state = 'completed', bytes = 5000, ended_at = ? WHERE id = '01KB0000000000000000DONE01'`,
		at(-2, 21, 0).UnixMilli())

	page, err := r.svc.Recordings(ctx, s, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, RuleID: rule, Limit: 50})
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "01KB0000000000000000DONE01" {
		t.Fatalf("the recordings of the rule: %+v, %v", page, err)
	}
	b := page.Items[0]
	if b.RuleID != rule || b.RuleKind != model.LiveRuleSeries || b.RuleName != dvxTitle || b.EpisodeReliable == nil || !*b.EpisodeReliable ||
		b.Retention.Mode != model.LiveRetentionKeepLast || b.Retention.KeepLast != 3 {
		t.Fatalf("brief of a recording of a series %+v", b)
	}
	all, err := r.svc.Recordings(ctx, s, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, Limit: 50})
	if err != nil || all.Total != 2 || len(all.Series) != 1 || all.Series[0].RuleID != rule || all.Series[0].Title != dvxTitle ||
		all.Series[0].Count != 1 || all.Series[0].KeepLast != 3 || all.Series[0].NewCount == nil || *all.Series[0].NewCount != 1 {
		t.Fatalf("library with the stacks %+v, %v", all, err)
	}
	for _, id := range []string{foreign, "01KB0000000000000000NOPE01"} {
		_, err := r.svc.Recordings(ctx, s, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, RuleID: id, Limit: 50})
		notFound(t, "the recordings of rule "+id, err)
	}
	// The rule must belong to the profile the list reads: the own rule in the list of «Kind» and the
	// rule of «Kind» in the own list are 404 as well.
	child := r.create(3, dvqSeries()).Rule.ID
	_, err = r.svc.Recordings(ctx, s, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, ProfileID: 3, RuleID: rule, Limit: 50})
	notFound(t, "the own rule in the list of «Kind»", err)
	_, err = r.svc.Recordings(ctx, s, model.LiveRecordingQuery{View: model.LiveRecViewLibrary, RuleID: child, Limit: 50})
	notFound(t, "the rule of «Kind» in the own list", err)
	if err := r.rules.Delete(ctx, s, rule, false); err != nil {
		t.Fatal(err)
	}
	got, err := r.svc.Recording(ctx, s, "01KB0000000000000000DONE01")
	if err != nil || got.RuleID != "" || got.RuleName != "" || got.RuleKind != "" || got.Retention.Mode != model.LiveRetentionUnlimited ||
		got.Kind != model.LiveRecordingRule {
		t.Fatalf("recording of an ended rule %+v, %v", got.LiveRecordingBrief, err)
	}
}

// LS-14: the primary profile with its own «Live-TV» sees the number of rules of each profile with an
// age limit, also of one with only rules; without it the number is absent.
func TestDvrRuleProfileRecordings(t *testing.T) {
	r := newDvqRig(t)
	r.create(3, dvqSeries())
	r.create(3, dvqRecurring())
	list, _, err := r.svc.ProfileRecordings(t.Context(), r.session(1), 0, 10)
	if err != nil || len(list) != 1 || list[0].ProfileID != 3 || list[0].Rules == nil || *list[0].Rules != 2 {
		t.Fatalf("profiles with recordings %+v, %v", list, err)
	}
	r.exec(`UPDATE profiles SET can_live_tv = 0 WHERE id = 1`)
	list, _, err = r.svc.ProfileRecordings(t.Context(), r.session(1), 0, 10)
	if err != nil || len(list) != 1 || list[0].Rules != nil {
		t.Fatalf("profiles without «Live-TV» %+v, %v", list, err)
	}
}

// Z-10, Z-25: a change with an old updatedAt is 409 changed; a change that makes the rule equal to
// another own one is 409 rule_exists naming it and changes nothing; kind and programme cannot change;
// a series on all channels cannot go back to one channel (it has none). A changed post-roll reaches
// the scheduled appointments of the series; a filter that no longer fits removes them.
func TestDvrRuleUpdate(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	created := r.create(1, dvqSeries()).Rule
	other := r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.AllChannels = true })).Rule

	old := created.UpdatedAt.Add(-time.Second)
	var c *model.LiveRuleConflictError
	_, err := r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{PostMinutes: new(20), UpdatedAt: &old})
	if !errors.As(err, &c) || c.Reason != model.LiveConflictRecordingChanged || !c.UpdatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("change with an old updatedAt: %v", err)
	}
	_, err = r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{AllChannels: new(true)})
	if !errors.As(err, &c) || c.Reason != model.LiveConflictRuleExists || c.RuleID != other.ID {
		t.Fatalf("change into the other rule: %v", err)
	}
	_, err = r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{Kind: model.LiveRuleRecurring})
	invalid(t, "a change of the kind", "kind", err)
	_, err = r.rules.Update(ctx, s, other.ID, model.LiveRuleUpdate{AllChannels: new(false)})
	invalid(t, "all channels back to one", "allChannels", err)

	got, err := r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{PostMinutes: new(20), UpdatedAt: &created.UpdatedAt})
	if err != nil || got.PostMinutes != 20 || !got.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("change of the post-roll %+v, %v", got, err)
	}
	if n := r.count(`SELECT count(*) FROM live_recordings WHERE rule_id = ? AND state = 'scheduled' AND post_minutes = 20 AND rev = 1`,
		created.ID); n != 2 {
		t.Fatalf("%d appointments with the new post-roll, want 2", n)
	}
	// Only Wednesdays: the appointment on Wednesday (in two days) stays, Thursday's goes.
	got, err = r.rules.Update(ctx, s, created.ID, model.LiveRuleUpdate{Weekdays: &[]int{3}})
	if err != nil || !slices.Equal(got.Weekdays, []int{3}) || got.Counts.Scheduled != 1 {
		t.Fatalf("change of the weekdays %+v, %v", got, err)
	}
	if rows := r.rows(created.ID); len(rows) != 1 || !rows[0].start.Equal(at(1, 20, 15)) {
		t.Fatalf("appointments after the change %+v", rows)
	}
}

// Z-8: ending a rule with «behalten» takes its appointments that have not begun and leaves its
// recordings without rule and with their retention; with «löschen» an ended recording goes to
// deleting (the purge removes its files) and a running one stays.
func TestDvrRuleDelete(t *testing.T) {
	for _, del := range []bool{false, true} {
		r := newDvqRig(t)
		ctx, s := t.Context(), r.session(1)
		rule := r.create(1, dvqSeries()).Rule.ID
		r.ruleRow("01KB0000000000000000DONE01", rule, "ns:1:0.2.", at(-2, 20, 15), "exact", "0.2.")
		r.exec(`UPDATE live_recordings SET state = 'completed', bytes = 5000, retention_days = 30 WHERE id = '01KB0000000000000000DONE01'`)
		r.ruleRow("01KB0000000000000000RUN001", rule, "ns:1:0.3.", dvwT0.Add(-10*time.Minute), "exact", "0.3.")
		r.exec(`UPDATE live_recordings SET state = 'recording' WHERE id = '01KB0000000000000000RUN001'`)
		if err := r.rules.Delete(ctx, s, rule, del); err != nil {
			t.Fatal(err)
		}
		done := "completed"
		if del {
			done = "deleting"
		}
		if got := r.strings(`SELECT id || ':' || state || ':' || ifnull(rule_id, '-') || ':' || ifnull(retention_days, 0) FROM live_recordings
			WHERE kind = 'rule' ORDER BY id`); !slices.Equal(got, []string{"01KB0000000000000000DONE01:" + done + ":-:30",
			"01KB0000000000000000RUN001:recording:-:0"}) {
			t.Errorf("delete %v: rows %v", del, got)
		}
		if n := r.count(`SELECT count(*) FROM live_recording_rules`); n != 0 {
			t.Errorf("delete %v: %d rules left", del, n)
		}
	}
}

// «Gedächtnis leeren» (11 2.4): the memory of the series empties and the rule plans the episode
// again where it airs.
func TestDvrRuleClearEpisodes(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	rule := r.create(1, dvqSeries()).Rule.ID
	r.exec(`DELETE FROM live_recordings WHERE rule_id = ?`, rule)
	r.exec(`INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES (?, 1, 'xmltv_ns', '0.4.', 1)`, rule)
	r.expand(rule)
	if got, err := r.rules.Rule(ctx, s, rule); err != nil || got.Counts.Scheduled != 1 || len(got.Skipped) != 1 ||
		got.Skipped[0].Reason != model.LiveRuleSkipAlreadyRecorded || got.Skipped[0].Episode == nil ||
		*got.Skipped[0].Episode != (model.LiveRuleEpisode{Label: "S1 F5", Reliable: true}) || got.Skipped[0].ChannelName != "Fiktiv Eins" {
		t.Fatalf("rule with a recorded episode %+v, %v", got, err)
	}
	if err := r.rules.ClearEpisodes(ctx, s, rule); err != nil {
		t.Fatal(err)
	}
	if n := r.count(`SELECT count(*) FROM live_rule_episodes`); n != 0 {
		t.Fatalf("%d episodes left", n)
	}
	if rows := r.rows(rule); len(rows) != 2 {
		t.Fatalf("appointments after clearing %+v", rows)
	}
}

// The preview stores nothing and names what the rule would plan, its channels and whether episodes
// can be told; for a change, dropsOnKeepLast counts the recordings a smaller N deletes (Z-26).
func TestDvrRulePreview(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	p, err := r.rules.Preview(ctx, s, "", dvqSeries())
	if err != nil || len(p.Upcoming) != 2 || p.Upcoming[0].Episode == nil || p.Upcoming[0].Episode.Label != "S1 F5" ||
		p.Upcoming[0].ChannelName != "Fiktiv Eins" || p.Upcoming[0].ExpectedBytes == nil || !p.EpisodesDetectable ||
		len(p.Channels) != 1 || p.Channels[0] != (model.LiveRuleChannel{ID: 1, Name: "Fiktiv Eins"}) || p.DropsOnKeepLast != nil {
		t.Fatalf("preview %+v, %v", p, err)
	}
	if n := r.count(`SELECT count(*) FROM live_recording_rules`) + r.count(`SELECT count(*) FROM live_recordings`); n != 0 {
		t.Fatalf("the preview stored %d rows", n)
	}
	rule := r.create(1, dvqSeries()).Rule.ID
	for i, day := range []int{-5, -4, -3} {
		id := "01KB0000000000000000DONE0" + string(rune('1'+i))
		r.ruleRow(id, rule, "ns:1:0."+string(rune('1'+i))+".", at(day, 20, 15), "exact", "")
		r.exec(`UPDATE live_recordings SET state = 'completed', bytes = 5000 WHERE id = ?`, id)
	}
	// The change sees the rows of the rule: the appointment the profile left out stays out.
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped' WHERE rule_id = ? AND core_start = ?`, rule,
		at(2, 20, 15).UnixMilli())
	change := dvqSeries(func(c *model.LiveRuleCreate) { c.ProgrammeRef, c.KeepLast = "", new(1) })
	p, err = r.rules.Preview(ctx, s, rule, change)
	if err != nil || p.DropsOnKeepLast == nil || *p.DropsOnKeepLast != 2 || len(p.Upcoming) != 1 || len(p.Skipped) != 1 ||
		p.Skipped[0].Reason != model.LiveRuleSkipByProfile {
		t.Fatalf("preview of a change %+v, %v", p, err)
	}
	change.ProgrammeRef = dvqRef // the same with the programme sent again
	if p, err = r.rules.Preview(ctx, s, rule, change); err != nil || len(p.Upcoming) != 1 || len(p.Skipped) != 1 {
		t.Fatalf("preview of a change with the programme %+v, %v", p, err)
	}
	_, err = r.rules.Preview(ctx, s, rule, dvqRecurring())
	invalid(t, "a change into another kind", "kind", err)
}

// 11 3.5: a recurring appointment in the gap of the spring change starts at 03:00 and the preview
// warns dst_gap once.
func TestDvrRulePreviewDSTGap(t *testing.T) {
	r := newDvqRig(t)
	r.clock.Advance(time.Date(2027, 3, 26, 12, 0, 0, 0, time.UTC).Sub(r.clock.Now()))
	p, err := r.rules.Preview(t.Context(), r.session(1), "", dvqRecurring(func(c *model.LiveRuleCreate) {
		c.Weekdays, c.StartLocal = []int{7}, "02:30"
	}))
	if err != nil {
		t.Fatal(err)
	}
	gaps := 0
	for _, w := range p.Warnings {
		if w.Kind == model.LiveWarnDSTGap {
			gaps++
		}
	}
	if gaps != 1 || len(p.Upcoming) == 0 || !p.Upcoming[0].Start.Equal(time.Date(2027, 3, 28, 3, 0, 0, 0, dvwZurich)) {
		t.Fatalf("preview over the spring change %+v", p)
	}
}

// Review N-3: when a series ends or changes, the other series of the profile with the same title
// plan at once what the ended one held (two equal series plan each episode once, AK-L-330).
func TestDvrRuleSameTitleReplans(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	a := r.create(1, dvqSeries()).Rule.ID
	b := r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.AllChannels = true })).Rule.ID
	if n := len(r.rows(b)); n != 0 {
		t.Fatalf("the second series holds %d appointments beside the first, want 0", n)
	}
	if _, err := r.rules.Update(ctx, s, a, model.LiveRuleUpdate{Weekdays: &[]int{3}}); err != nil {
		t.Fatal(err)
	}
	if rows := r.rows(b); len(rows) != 1 || !rows[0].start.Equal(at(2, 20, 15)) {
		t.Fatalf("after the change of the first: appointments of the second %+v", rows)
	}
	if err := r.rules.Delete(ctx, s, a, false); err != nil {
		t.Fatal(err)
	}
	if n := len(r.rows(b)); n != 2 {
		t.Fatalf("after the end of the first: %d appointments of the second, want 2", n)
	}
}

// Review N-5: a zone that cannot be loaded (the zone of the server is no name of the zone database,
// or the stored zone of a rule is gone) is 422 for tz in create, preview and change, never a server
// error; the rule is still read.
func TestDvrRuleUnknownZone(t *testing.T) {
	r := newDvqRigWith(t, func(o *dvr.ServiceOptions) { o.Location = time.FixedZone("Testzone", 3600) })
	ctx, s := t.Context(), r.session(1)
	_, err := r.rules.Create(ctx, s, dvqRecurring())
	invalid(t, "create in a zone without name", "tz", err)
	_, err = r.rules.Preview(ctx, s, "", dvqSeries())
	invalid(t, "preview in a zone without name", "tz", err)
	id := r.rule(dvxRule{kind: dvr.RuleRecurring, channel: 2, weekdays: 31, startMinute: 18 * 60, dur: 30, tz: "Gone/Zone"})
	_, err = r.rules.Update(ctx, s, id, model.LiveRuleUpdate{PostMinutes: new(5)})
	invalid(t, "change of a rule whose zone is gone", "tz", err)
	_, err = r.rules.Preview(ctx, s, id, dvqRecurring())
	invalid(t, "preview of a change of a rule whose zone is gone", "tz", err)
	if got, err := r.rules.Rule(ctx, s, id); err != nil || got.TZ != "Gone/Zone" || got.PostMinutes != 10 {
		t.Fatalf("read the rule %+v, %v", got, err)
	}
	if n := r.count(`SELECT count(*) FROM live_recording_rules`); n != 1 {
		t.Fatalf("%d rules, want 1", n)
	}
}

// Security review M-1 (07 4.3, E-28-07 part A (b)): the primary profile sees of the rule of a profile
// with an age limit only what was made while the limit was there: the appointments planned while the
// profile was adult stay hidden, in the numbers, the next appointment, the list and the skipped ones.
func TestDvrRuleAgeLimitLater(t *testing.T) {
	r := newDvqRig(t)
	ctx := t.Context()
	rule := r.create(2, dvqSeries()).Rule.ID
	r.exec(`UPDATE profiles SET max_rating = 6 WHERE id = 2`)
	got, err := r.rules.Rule(ctx, r.session(1), rule)
	if err != nil {
		t.Fatal(err)
	}
	if got.Counts != (model.LiveRuleCounts{}) || got.Next != nil || len(got.Upcoming) != 0 || len(got.Skipped) != 0 {
		t.Fatalf("the primary profile sees the time before the limit: %+v", got)
	}
	page, err := r.rules.Rules(ctx, r.session(1), model.LiveRuleQuery{ProfileID: 2})
	if err != nil || len(page.Items) != 1 || page.Items[0].Counts != (model.LiveRuleCounts{}) || page.Items[0].Next != nil {
		t.Fatalf("the list of the primary profile %+v, %v", page, err)
	}
	if own, err := r.rules.Rule(ctx, r.session(2), rule); err != nil || own.Counts.Scheduled != 2 || len(own.Upcoming) != 2 {
		t.Fatalf("the owner sees its appointments: %+v, %v", own, err)
	}
}

// Security review M-3: a profile has at most dvr.MaxRulesPerProfile rules (interpretation of the build
// session; 422 too_many_rules like too_many_profiles), and the list asks the guide once, not once per
// rule; its flags come from the rows of the rules and the channels that mark reruns.
func TestDvrRuleLimitAndCheapList(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	r.series.Add(dvxAiring(1, at(3, 20, 15), 45, ns(0, 6), rerun))
	r.create(1, dvqSeries())
	r.create(1, dvqSeries(func(c *model.LiveRuleCreate) { c.AllChannels = true }))
	before := r.series.Calls()
	page, err := r.rules.Rules(ctx, s, model.LiveRuleQuery{})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("list %+v, %v", page, err)
	}
	if n := r.series.Calls() - before; n != 0 {
		t.Errorf("the list asked the guide for airings %d times, want 0", n)
	}
	for _, it := range page.Items {
		if !it.EpisodesDetectable || !it.FirstRunDetectable || it.LimitReached {
			t.Errorf("flags of a listed series %+v", it)
		}
	}
	for i := range dvr.MaxRulesPerProfile - 2 {
		r.rule(dvxRule{id: fmt.Sprintf("01KB000000000000000RUL%04d", i), kind: dvr.RuleRecurring, channel: 2, weekdays: 1,
			startMinute: i, dur: 5})
	}
	_, err = r.rules.Create(ctx, s, dvqRecurring())
	invalid(t, "one rule above the most", "kind", err)
	if _, err := r.rules.Create(ctx, r.session(3), dvqRecurring()); err != nil {
		t.Errorf("another profile may still create: %v", err)
	}
}

// Security review N-2: «Regel beenden» with «löschen» leaves a recording marked «Immer behalten».
func TestDvrRuleDeleteKeepsKept(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	rule := r.create(1, dvqSeries()).Rule.ID
	r.ruleRow("01KB0000000000000000KEPT01", rule, "ns:1:0.2.", at(-2, 20, 15), "exact", "0.2.")
	r.exec(`UPDATE live_recordings SET state = 'completed', bytes = 5000, keep = 1 WHERE id = '01KB0000000000000000KEPT01'`)
	if err := r.rules.Delete(ctx, s, rule, true); err != nil {
		t.Fatal(err)
	}
	if got := r.stateOf("01KB0000000000000000KEPT01"); got != "completed" {
		t.Fatalf("a kept recording went to %s", got)
	}
}

// Security review N-4: the name of a recurring rule is trimmed; only white space or a control
// character is 422.
func TestDvrRuleName(t *testing.T) {
	r := newDvqRig(t)
	ctx, s := t.Context(), r.session(1)
	for _, name := range []string{"   ", "Abend\x07", "Abend\nNacht"} {
		_, err := r.rules.Create(ctx, s, dvqRecurring(func(c *model.LiveRuleCreate) { c.Name = name }))
		invalid(t, fmt.Sprintf("create with the name %q", name), "name", err)
	}
	got := r.create(1, dvqRecurring(func(c *model.LiveRuleCreate) { c.Name = "  Testkanal am Abend  " })).Rule
	if got.Name != "Testkanal am Abend" {
		t.Fatalf("name %q, want it trimmed", got.Name)
	}
	_, err := r.rules.Update(ctx, s, got.ID, model.LiveRuleUpdate{Name: new("\t")})
	invalid(t, "change to white space", "name", err)
	changed, err := r.rules.Update(ctx, s, got.ID, model.LiveRuleUpdate{Name: new(" Spät ")})
	if err != nil || changed.Name != "Spät" {
		t.Fatalf("changed name %q, %v", changed.Name, err)
	}
}
