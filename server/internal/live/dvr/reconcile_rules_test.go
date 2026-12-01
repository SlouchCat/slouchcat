package dvr_test

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-138 and AK-L-115 (parts of the rules), 11 2.1 RD-09: a programme moved by 5 minutes moves the
// appointment of the series, which takes the key of its new start in the same step; expand then
// finds it and plans no second appointment. Moving back gives the old key again.
func TestReconcileRuleMovedTakesNewKey(t *testing.T) {
	r := newDvgRig(t)
	rule := r.rule(dvxRule{})
	a := dvxAiring(1, at(0, 23, 0), 45)
	r.air(a)
	r.expand(rule)
	before := r.rows(rule)
	if len(before) != 1 || before[0].key != dvgKey(a) {
		t.Fatalf("planned %+v, want one row with %s", before, dvgKey(a))
	}
	rev := r.column(before[0].id, "rev").String

	b := moved(a, 5*time.Minute)
	r.air(b)
	r.reconcile()
	got := r.rows(rule)
	if len(got) != 1 || got[0].id != before[0].id || got[0].state != dvr.StateScheduled || !got[0].start.Equal(b.Start) ||
		got[0].key != dvgKey(b) || r.column(got[0].id, "rev").String == rev {
		t.Fatalf("after the move %+v (rev %v), want %s at %v with %s", got, r.column(got[0].id, "rev"), before[0].id, b.Start, dvgKey(b))
	}
	if err := r.svc.Expand(r.t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.rows(rule); len(got) != 1 || got[0].id != before[0].id {
		t.Fatalf("expand after the move: %+v, want only %s", got, before[0].id)
	}

	r.air(a)
	r.reconcile()
	if got := r.rows(rule); len(got) != 1 || got[0].key != dvgKey(a) || !got[0].start.Equal(a.Start) {
		t.Fatalf("moved back: %+v", got)
	}
}

// 11 2.1 RD-09 (AK-L-196, part of reconcile): an appointment the profile left out follows its moved
// programme with its key, so the moved airing stays left out and expand plans nothing for it.
func TestReconcileRuleSkippedStaysOut(t *testing.T) {
	r := newDvgRig(t)
	rule := r.rule(dvxRule{})
	a := dvxAiring(1, at(0, 23, 0), 45)
	r.air(a)
	r.appointment("01KDVG00000000000000SKIP01", rule, a, dvr.StateCancelled, 1)

	b := moved(a, 5*time.Minute)
	r.air(b)
	r.reconcile()
	if err := r.svc.Expand(r.t.Context()); err != nil {
		t.Fatal(err)
	}
	got := r.rows(rule)
	if len(got) != 1 || got[0].state != dvr.StateCancelled || got[0].cancel != string(dvr.CancelSkipped) || got[0].key != dvgKey(b) ||
		!got[0].start.Equal(b.Start) {
		t.Fatalf("left out and moved: %+v, want only the left out row at %v with %s", got, b.Start, dvgKey(b))
	}
}

// Review M-5 of the plan of stage 6: when the new key of a moved appointment is the key of another
// row of the rule, no unique index stops the run. Of two appointments the older stays; the younger is
// cancelled with the reason merged (rev + 1) and gives its key back; a row whose key bars nothing (a
// failed one) gives it back and the move goes on; against a running row the moving appointment goes.
func TestReconcileRuleKeyCollision(t *testing.T) {
	a := dvxAiring(1, at(0, 23, 0), 45)
	b := moved(a, 5*time.Minute)
	const old, young = "01KDVG000000000000000OLD01", "01KDVG00000000000000YOUNG1"
	for name, c := range map[string]struct {
		oldAt, otherState string // the row of the old start; the other row is at the new start
		otherFirst        bool   // the row at the new start is the older one
		wantOld, wantNew  string // the states after the run
		wantOldKey        string
	}{
		"the moving appointment is older": {dvr.StateScheduled, dvr.StateScheduled, false, dvr.StateScheduled, dvr.StateCancelled, dvgKey(b)},
		"the other appointment is older":  {dvr.StateScheduled, dvr.StateScheduled, true, dvr.StateCancelled, dvr.StateScheduled, dvgKey(a)},
		"the other one failed":            {dvr.StateScheduled, dvr.StateFailed, false, dvr.StateScheduled, dvr.StateFailed, dvgKey(b)},
		"the other one records":           {dvr.StateScheduled, dvr.StateRecording, false, dvr.StateCancelled, dvr.StateRecording, dvgKey(a)},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDvgRig(t)
			rule := r.rule(dvxRule{})
			oldID, newID := old, young
			created := [2]int64{1, 2}
			if c.otherFirst {
				created = [2]int64{2, 1}
			}
			r.appointment(oldID, rule, a, c.oldAt, created[0])
			r.appointment(newID, rule, b, dvr.StateScheduled, created[1])
			if c.otherState != dvr.StateScheduled {
				r.exec(`UPDATE live_recordings SET state = ?, ended_at = CASE WHEN ? = 'failed' THEN 1 END,
					fail_reason = CASE WHEN ? = 'failed' THEN 'source_unreachable' END WHERE id = ?`, c.otherState, c.otherState, c.otherState, newID)
			}
			r.air(b)
			r.reconcile()
			if s := r.stateOf(oldID); s != c.wantOld {
				t.Errorf("the moving row is %s, want %s", s, c.wantOld)
			}
			if s := r.stateOf(newID); s != c.wantNew {
				t.Errorf("the other row is %s, want %s", s, c.wantNew)
			}
			if k := r.column(oldID, "rule_key").String; k != c.wantOldKey {
				t.Errorf("key of the moving row %s, want %s", k, c.wantOldKey)
			}
			for _, id := range []string{oldID, newID} {
				if r.stateOf(id) == dvr.StateCancelled && r.column(id, "cancel_reason").String != "merged" {
					t.Errorf("%s cancelled with %v, want merged", id, r.column(id, "cancel_reason"))
				}
			}
			if c.wantNew == dvr.StateCancelled && r.column(newID, "rule_key").String != "r:"+newID {
				t.Errorf("the cancelled double keeps %v", r.column(newID, "rule_key"))
			}
			if c.wantNew == dvr.StateFailed && r.column(newID, "rule_key").String != "r:"+newID {
				t.Errorf("the failed row keeps %v", r.column(newID, "rule_key"))
			}
		})
	}
}

// Z-6 (11 2.1 against 2.3): an appointment of a series whose programme left the guide is neither
// marked nor told (no K-5); expand then removes it without a message. A single recording of the same
// kind of loss stays marked (stage 5).
func TestReconcileRuleMissingGoesSilently(t *testing.T) {
	r := newDvgRig(t)
	rule := r.rule(dvxRule{})
	a := dvxAiring(1, at(0, 23, 0), 45)
	r.air(a)
	r.expand(rule)
	rows := r.rows(rule)
	if len(rows) != 1 {
		t.Fatalf("planned %+v", rows)
	}
	other := dvxAiring(1, at(0, 22, 30), 120, func(x *dvr.SeriesAiring) { x.Title, x.TitleNorm = "Testsendung Andere", "testsendung andere" })
	r.air(other)
	r.reconcile()
	if m := r.column(rows[0].id, "prog_match_state").String; m != model.LiveRecMatchExact {
		t.Fatalf("the appointment of the rule was marked %q", m)
	}
	if k := r.noteKinds(rows[0].id); len(k) != 0 {
		t.Fatalf("the profile was told %v", k)
	}
	if err := r.svc.Expand(r.t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.rows(rule); len(got) != 0 {
		t.Fatalf("expand kept %+v", got)
	}
	if k := r.noteKinds(rows[0].id); slices.Contains(k, dvr.NoteConflict) {
		t.Fatalf("a conflict was told %v", k)
	}
}

// 11 2.1, interpretation Z-24: after its run reconcile queues livetv.dvr.expand (key dvr-expand), so
// the rules plan the new programme data after the keys of the moved appointments are set.
func TestReconcileRuleQueuesExpand(t *testing.T) {
	r := newDvgRig(t)
	q := jobs.NewQueue(r.db.Write, r.clock.Now)
	svc := dvr.NewService(dvr.ServiceOptions{DB: r.db, Recorder: r.rec, Streams: r.streams, Space: r.space, Notifier: r.notes,
		Channels: r.channels, Programmes: r.guide, Series: r.series, Clock: r.clock, Logger: slog.New(slog.DiscardHandler),
		Location: dvwZurich, Queue: q})
	t.Cleanup(svc.Close)
	count := func() int {
		var n int
		if err := r.db.Read.QueryRowContext(t.Context(), `SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`,
			model.JobLiveDVRExpand).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("%d expand jobs before the run", n)
	}
	for range 2 {
		if err := svc.Reconcile(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("%d expand jobs after two runs, want one", n)
	}
}
