package dvr_test

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Rule part of AK-L-143 (11 8.2, interpretation Z-11): «Behalte die letzten 2» deletes the oldest
// outside the N by the start of the broadcast; completed and incomplete ones count, a failed one and
// one with the mark keep do not; a played one counts and stays; a rule without N, another rule
// with its N not reached and a recording of an ended rule are not touched.
func TestDvrKeepLastDeletesOldest(t *testing.T) {
	r := newDvxRig(t, nil)
	rule := r.rule(dvxRule{})
	r.dvkKeepLast(rule, 2)
	other := r.rule(dvxRule{id: "01KB0000000000000000RULE02", titleNorm: "testserie gamma"})
	r.dvkKeepLast(other, 3)
	none := r.rule(dvxRule{id: "01KB0000000000000000RULE03", titleNorm: "testserie delta"})
	day := func(d int) time.Time { return dvwT0.Add(time.Duration(-d) * 24 * time.Hour) }
	const (
		oldest   = "01KB000000000000000000K001"
		played   = "01KB000000000000000000K002"
		failed   = "01KB000000000000000000K003"
		kept     = "01KB000000000000000000K004"
		partial  = "01KB000000000000000000K005"
		newest   = "01KB000000000000000000K006"
		foreign1 = "01KB000000000000000000K007"
		foreign2 = "01KB000000000000000000K008"
		foreign3 = "01KB000000000000000000K009"
		ended    = "01KB000000000000000000K010"
	)
	r.dvkRow(oldest, rule, "completed", day(9), "")
	r.dvkRow(played, rule, "completed", day(8), "")
	r.exec(`INSERT INTO live_sessions (id, account_id, profile_id, channel_id, started_at, last_seen_at, kind, recording_id)
		VALUES ('01KB00000000000000000SESS1', 1, 1, NULL, 1, 1, 'recording', ?)`, played)
	r.dvkRow(failed, rule, "failed", day(2), "", `UPDATE live_recordings SET bytes = 5000 WHERE id = ?`, failed)
	r.dvkRow(kept, rule, "completed", day(3), "", `UPDATE live_recordings SET keep = 1 WHERE id = ?`, kept)
	r.dvkRow(partial, rule, "incomplete", day(5), "")
	r.dvkRow(newest, rule, "completed", day(4), "")
	for i, id := range []string{foreign1, foreign2, foreign3} {
		r.dvkRow(id, other, "completed", day(20+i), "")
	}
	withoutN := []string{"01KB000000000000000000K020", "01KB000000000000000000K021", "01KB000000000000000000K022"}
	for i, id := range withoutN {
		r.dvkRow(id, none, "completed", day(40+i), "")
	}
	r.dvkRow(ended, rule, "completed", day(30), "", `UPDATE live_recordings SET rule_id = NULL WHERE id = ?`, ended)
	n, err := r.svc.Retention(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || r.stateOf(oldest) != model.LiveRecStateDeleting {
		t.Fatalf("%d deleted, the oldest is %s", n, r.stateOf(oldest))
	}
	for _, id := range append([]string{played, failed, kept, partial, newest, foreign1, foreign2, foreign3, ended}, withoutN...) {
		if r.stateOf(id) == model.LiveRecStateDeleting {
			t.Fatalf("%s deleted", id)
		}
	}
	// The session ends: the next run deletes the played one, the rule is at N again.
	r.exec(`UPDATE live_sessions SET ended_at = 2, ended_by = 'client'`)
	if n, err := r.svc.Retention(t.Context()); err != nil || n != 1 || r.stateOf(played) != model.LiveRecStateDeleting {
		t.Fatalf("second run: %d %v, played %s", n, err, r.stateOf(played))
	}
	if n, err := r.svc.Retention(t.Context()); err != nil || n != 0 {
		t.Fatalf("third run: %d %v", n, err)
	}
}

// Rule part of AK-L-143 and Z-4: an appointment of a rule that ends completed puts its episode into
// the memory of the rule in the transaction of its end and applies the N of its rule at once,
// without the hourly run; its key stays.
func TestDvrKeepLastAfterRuleRecording(t *testing.T) {
	r := newDvxRig(t, nil)
	rule := r.rule(dvxRule{pre: 0, post: 1})
	r.dvkKeepLast(rule, 1)
	const (
		older = "01KB000000000000000000K101"
		appt  = "01KB000000000000000000K102"
	)
	r.dvkRow(older, rule, "completed", dvwT0.Add(-48*time.Hour), "0.1.")
	r.dvkRow(appt, rule, "scheduled", dvwT0.Add(time.Minute), "0.2.",
		`UPDATE live_recordings SET core_end = ?, pre_minutes = 0, post_minutes = 0 WHERE id = ?`, dvwT0.Add(2*time.Minute).UnixMilli(), appt)
	r.start()
	r.feed(time.Minute)
	dvwWait(t, "the writer", func() bool { return r.rec.Running(appt) })
	r.feed(90 * time.Second)
	r.waitState(appt, model.LiveRecStateCompleted)
	if got := r.strings(`SELECT system || '=' || value FROM live_rule_episodes WHERE rule_id = ? AND epg_source_id = 1`, rule); !slices.Equal(got, []string{"xmltv_ns=0.2."}) {
		t.Fatalf("memory %v", got)
	}
	if st := r.stateOf(older); st != model.LiveRecStateDeleting {
		t.Fatalf("older recording %s", st)
	}
	if k := r.column(appt, "rule_key").String; k != "ns:1:0.2." {
		t.Fatalf("key %s", k)
	}
}

// Z-3, 11 2.4: an appointment of a rule that ends failed (the server did not run, the quota is full)
// or incomplete hands its key back in the transaction of its end (r:<id>), so a later airing of the
// episode can be planned; nothing goes into the memory.
func TestDvrRuleEndHandsKeyBack(t *testing.T) {
	r := newDvxRig(t, nil)
	rule := r.rule(dvxRule{})
	now := dvwT0
	const (
		runPast = "01KB000000000000000000K201"
		late    = "01KB000000000000000000K202"
		full    = "01KB000000000000000000K203"
	)
	r.dvkRow(runPast, rule, "recording", now.Add(-3*time.Hour), "0.1.", `INSERT INTO live_recording_parts (recording_id, seq,
		storage_id, started_at, ended_at, bytes, state) VALUES (?, 1, 1, ?, ?, 4000, 'closed')`, runPast,
		now.Add(-3*time.Hour).UnixMilli(), now.Add(-150*time.Minute).UnixMilli())
	r.dvkRow(late, rule, "scheduled", now.Add(-2*time.Hour), "0.2.")
	r.dvkRow(full, rule, "scheduled", now.Add(time.Minute), "0.3.",
		`UPDATE live_recordings SET core_end = ?, pre_minutes = 0, post_minutes = 0, expected_bytes = 1000 WHERE id = ?`,
		now.Add(2*time.Minute).UnixMilli(), full)
	r.exec(`UPDATE accounts SET live_quota_bytes = 1 WHERE id = 1`)
	r.start()
	if st := r.stateOf(runPast); st != model.LiveRecStateIncomplete {
		t.Fatalf("run past %s", st)
	}
	if st := r.stateOf(late); st != model.LiveRecStateFailed {
		t.Fatalf("late %s", st)
	}
	r.feed(time.Minute)
	r.waitState(full, model.LiveRecStateFailed)
	if got := r.column(full, "fail_reason").String; got != string(dvr.FailQuotaFull) {
		t.Fatalf("fail reason %s", got)
	}
	for _, id := range []string{runPast, late, full} {
		if k := r.column(id, "rule_key").String; k != "r:"+id {
			t.Fatalf("%s key %s", id, k)
		}
	}
	if got := r.strings(`SELECT value FROM live_rule_episodes WHERE rule_id = ?`, rule); len(got) != 0 {
		t.Fatalf("memory %v", got)
	}
}

// Z-7, part of AK-L-196: deleting an appointment of a rule leaves it out (cancelled, skipped), also
// without skip; it stays until its end, so expand does not plan it again, and the daily run removes
// it afterwards. A single appointment still goes at once.
func TestDvrSkipRuleAppointment(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45, ns(0, 1)), dvxAiring(1, at(2, 20, 15), 45, ns(0, 2)))
	rule := r.rule(dvxRule{})
	r.expand(rule)
	rows := r.rows(rule)
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	s := r.session(1)
	if err := r.svc.Delete(t.Context(), s, rows[0].id); err != nil {
		t.Fatal(err)
	}
	r.exec(`UPDATE live_recordings SET state = 'suspended' WHERE id = ?`, rows[1].id)
	if err := r.svc.Delete(t.Context(), s, rows[1].id); err != nil {
		t.Fatal(err)
	}
	for _, x := range r.rows(rule) {
		if x.state != dvr.StateCancelled || x.cancel != string(dvr.CancelSkipped) {
			t.Fatalf("left out %+v", x)
		}
	}
	r.expand(rule)
	if again := r.rows(rule); len(again) != 2 || again[0].state != dvr.StateCancelled || again[1].state != dvr.StateCancelled {
		t.Fatalf("after expand %+v", again)
	}
	single := r.manual(s, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0).Recording.ID
	if err := r.svc.Delete(t.Context(), s, single); err != nil || r.stateOf(single) != "" {
		t.Fatalf("single: %v, %s", err, r.stateOf(single))
	}
	r.clock.Jump(3 * 24 * time.Hour)
	if err := r.svc.Expand(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := r.rows(rule); len(left) != 0 {
		t.Fatalf("after the end %+v", left)
	}
}

// createLiveRecording with kind rule is 422: appointments of a rule come only from a rule.
func TestDvrCreateKindRuleRefused(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45))
	r.progs.add("dvk-ref", dvr.ProgrammeTarget{ChannelID: 1, EPGSourceID: 1, XMLTVID: "testkanal.invalid",
		Programme: dvxAiring(1, at(1, 20, 15), 45).Programme})
	_, err := r.svc.Create(t.Context(), r.session(1), model.LiveRecordingCreate{Kind: model.LiveRecordingRule, ProgrammeRef: "dvk-ref"})
	if !isValidation(err, "kind") {
		t.Fatalf("create kind rule: %v", err)
	}
	if n := r.strings(`SELECT id FROM live_recordings`); len(n) != 0 {
		t.Fatalf("rows %v", n)
	}
}

// 14 LS-12 «Doppelt geplant», part of AK-L-197: a single recording of a programme a rule already
// plans on the same channel is a duplicate (not an overlap), in the preview and on LS-12; the card of
// the appointment of the rule names its rule.
func TestDvrRuleDuplicateWarning(t *testing.T) {
	r := newDvxRig(t, nil)
	a := dvxAiring(1, at(1, 20, 15), 45, ns(0, 1))
	r.series.Set(a)
	rule := r.rule(dvxRule{})
	r.expand(rule)
	appt := r.rows(rule)[0].id
	r.progs.add("dvk-ref", dvr.ProgrammeTarget{ChannelID: 1, EPGSourceID: 1, XMLTVID: "testkanal.invalid", Programme: a.Programme})
	s := r.session(1)
	c := model.LiveRecordingCreate{Kind: model.LiveRecordingSingle, ProgrammeRef: "dvk-ref"}
	p, err := r.svc.Preview(t.Context(), s, c)
	if err != nil {
		t.Fatal(err)
	}
	kinds := func(ws []model.LiveWarning) map[string]string {
		out := map[string]string{}
		for _, w := range ws {
			out[w.Kind] = w.OtherRecordingID
		}
		return out
	}
	if k := kinds(p.Warnings); k[model.LiveWarnDuplicate] != appt || k[model.LiveWarnOverlap] != "" {
		t.Fatalf("preview warnings %v", k)
	}
	created, err := r.svc.Create(t.Context(), s, c)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := r.svc.Warnings(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	var seenSingle, seenRule bool
	for _, w := range ws {
		k := kinds(w.Warnings)
		switch w.Recording.ID {
		case created.Recording.ID:
			seenSingle = k[model.LiveWarnDuplicate] == appt && k[model.LiveWarnOverlap] == ""
		case appt:
			seenRule = k[model.LiveWarnDuplicate] == created.Recording.ID && w.Recording.RuleID == rule &&
				w.Recording.RuleKind == string(dvr.RuleSeries) && w.Recording.RuleName == dvxTitle
		}
	}
	if !seenSingle || !seenRule {
		t.Fatalf("LS-12 %+v", ws)
	}
}

// Rule part of AK-L-029 (E-28-41 (a)): without the right «Aufnahmen» the rules of the profile rest
// and plan nothing; with it again they are active and plan what came up meanwhile. A rule whose
// channel went stays so.
func TestDvrRuleRestsWithoutRight(t *testing.T) {
	r := newDvxRig(t, nil)
	r.series.Set(dvxAiring(1, at(1, 20, 15), 45, ns(0, 1)))
	rule := r.rule(dvxRule{})
	gone := r.rule(dvxRule{id: "01KB0000000000000000RULE02", titleNorm: "testserie gamma", state: dvr.RuleChannelGone})
	r.expand(rule)
	ctx := t.Context()
	r.exec(`UPDATE profiles SET can_live_record = 0`)
	if err := r.svc.RecordChanged(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if st := r.dvkRuleState(rule); st != dvr.RuleSuspended {
		t.Fatalf("rule without the right %s", st)
	}
	r.series.Add(dvxAiring(1, at(2, 20, 15), 45, ns(0, 2)))
	if err := r.svc.Expand(ctx); err != nil {
		t.Fatal(err)
	}
	if rows := r.rows(rule); len(rows) != 1 || rows[0].state != dvr.StateSuspended {
		t.Fatalf("rows without the right %+v", rows)
	}
	r.exec(`UPDATE profiles SET can_live_record = 1`)
	if err := r.svc.RecordChanged(ctx, 1, 1); err != nil {
		t.Fatal(err)
	}
	if st := r.dvkRuleState(rule); st != dvr.RuleActive {
		t.Fatalf("rule with the right %s", st)
	}
	rows := r.rows(rule)
	if len(rows) != 2 || rows[0].state != dvr.StateScheduled || rows[1].state != dvr.StateScheduled ||
		!rows[1].start.Equal(at(2, 20, 15)) {
		t.Fatalf("rows with the right %+v", rows)
	}
	if st := r.dvkRuleState(gone); st != dvr.RuleChannelGone {
		t.Fatalf("rule of a gone channel %s", st)
	}
}
