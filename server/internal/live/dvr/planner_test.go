package dvr_test

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-012, AK-L-135: a planned recording runs without a signed-in user. The hold «Aufnahme» is
// set 30 s before the pre-roll (the warm-up), writing begins at the pre-roll, ends after the
// post-roll, and the state goes scheduled → waiting/recording → completed with the message «fertig».
// Nothing of a session is used after the create.
func TestDvrPlanRunsWithoutUser(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	start := dvwT0.Add(2 * time.Minute)
	c := r.manual(r.session(1), start, start.Add(2*time.Minute), 1, 1)
	id := c.Recording.ID
	if !c.Created || c.Recording.State != model.LiveRecStateScheduled || c.Recording.PreMinutes != 1 || c.Recording.PostMinutes != 1 {
		t.Fatalf("created %+v", c.Recording.LiveRecordingBrief)
	}
	r.feed(29 * time.Second) // the warm-up begins at 00:30 (pre-roll 01:00 minus 30 s)
	if r.held(id) {
		t.Fatal("hold set before the warm-up")
	}
	r.feed(time.Second)
	dvwWait(t, "the hold at the warm-up", func() bool { return r.held(id) })
	if r.stateOf(id) != model.LiveRecStateScheduled {
		t.Fatalf("state before the pre-roll %s", r.stateOf(id))
	}
	r.feed(30 * time.Second) // the pre-roll begins at 01:00
	dvwWait(t, "the writer at the pre-roll", func() bool { return r.rec.Running(id) })
	r.feed(4 * time.Minute) // core 02:00–04:00, post-roll to 05:00
	r.waitState(id, model.LiveRecStateCompleted)
	if g := r.gaps(id); len(g) != 0 {
		t.Fatalf("gaps %+v", g)
	}
	parts := r.parts(id)
	if len(parts) != 1 || parts[0].Bytes == 0 {
		t.Fatalf("parts %+v", parts)
	}
	first := time.UnixMilli(parts[0].StartedAt).UTC()
	if d := first.Sub(start.Add(-time.Minute)); d > 2*time.Second || d < -2*time.Second {
		t.Fatalf("first part at %v, pre-roll at %v", first, start.Add(-time.Minute))
	}
	if ended := r.column(id, "ended_at"); ended.String != itoa(start.Add(3*time.Minute).UnixMilli()) {
		t.Fatalf("ended_at %v", ended)
	}
	dvwWait(t, "the message", func() bool { return len(r.noteKinds(id)) > 0 })
	if k := r.noteKinds(id); len(k) != 1 || k[0] != dvr.NoteDone {
		t.Fatalf("notes %v", k)
	}
	if r.st.Released() == 0 {
		t.Fatal("hold not released at the end (no grace after a recording, T-17)")
	}
	dvwWait(t, "the ended recording leaves the planner", func() bool { return !r.svc.Planned(id) })
}

// AK-L-135: a change of the post-roll of a running recording acts on the future only (the end
// moves later), the pre-roll of a running one is refused.
func TestDvrPlanChangeRunningActsOnFuture(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	s := r.session(1)
	c := r.manual(s, dvwT0.Add(time.Minute), dvwT0.Add(2*time.Minute), 0, 0)
	id := c.Recording.ID
	r.feed(time.Minute)
	dvwWait(t, "the writer", func() bool { return r.rec.Running(id) })
	pre, post := 1, 2
	if _, err := r.svc.Update(t.Context(), s, id, model.LiveRecordingUpdate{PreMinutes: &pre}); !isValidation(err, "preMinutes") {
		t.Fatalf("pre-roll of a running recording: %v", err)
	}
	if _, err := r.svc.Update(t.Context(), s, id, model.LiveRecordingUpdate{PostMinutes: &post}); err != nil {
		t.Fatal(err)
	}
	r.feed(90 * time.Second) // 02:30: the old end (02:00) passed, the new one is 04:00
	if st := r.stateOf(id); st != model.LiveRecStateRecording {
		t.Fatalf("state after the old end %s", st)
	}
	r.feed(90 * time.Second)
	r.waitState(id, model.LiveRecStateCompleted)
	if ended := r.column(id, "ended_at"); ended.String != itoa(dvwT0.Add(4*time.Minute).UnixMilli()) {
		t.Fatalf("ended_at %v", ended)
	}
}

// AK-L-278: a jump of the wall clock by +5 and −5 minutes is found within a minute (more than 2 s
// away from the monotonic clock) and the list is rebuilt; the appointment starts once, at its wall
// time, never twice and never missed.
func TestDvrPlanClockJump(t *testing.T) {
	for _, jump := range []time.Duration{5 * time.Minute, -5 * time.Minute} {
		t.Run(jump.String(), func(t *testing.T) {
			r := newDvpRig(t, mpegtstest.Config{}, nil)
			r.start()
			c := r.manual(r.session(1), dvwT0.Add(10*time.Minute), dvwT0.Add(11*time.Minute), 0, 0)
			id := c.Recording.ID
			r.clock.Jump(jump)
			r.pass(time.Minute)
			dvwWait(t, "the rebuilt list", func() bool { return r.svc.Reloads() == 1 })
			wall := func() time.Time { return r.clock.Now() }
			for wall().Before(dvwT0.Add(10*time.Minute - 31*time.Second)) {
				r.pass(time.Second)
				if r.held(id) {
					t.Fatalf("hold at wall %v, before the warm-up", wall())
				}
			}
			r.pass(2 * time.Second)
			dvwWait(t, "the hold at its wall time", func() bool { return r.held(id) })
			r.pass(10 * time.Minute)
			n := 0
			for _, h := range r.streams.Holds() {
				if h == id {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("%d holds, want 1", n)
			}
		})
	}
}

// AK-L-145: the four situations of 11 3.7 after a restart.
func TestDvrPlanRestart(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	now := dvwT0
	const (
		runFuture = "01KB0000000000000000000R01"
		runPast   = "01KB0000000000000000000R02"
		missed    = "01KB0000000000000000000R03"
		late      = "01KB0000000000000000000R04"
	)
	// running, end in the future: continues at once with a gap «server_not_running».
	r.row(runFuture, 1, 1, "recording", now.Add(-time.Hour), now.Add(3*time.Minute), "")
	// running, end over: one closed part, then a gap to the end, «incomplete».
	r.row(runPast, 1, 1, "recording", now.Add(-3*time.Hour), now.Add(-time.Hour), `INSERT INTO live_recording_parts (recording_id,
		seq, storage_id, started_at, ended_at, bytes, state) VALUES (?, 1, 1, ?, ?, 4000, 'closed')`, runPast,
		now.Add(-3*time.Hour).UnixMilli(), now.Add(-2*time.Hour).UnixMilli())
	// scheduled, start over, end in the future: records from now with a gap from its start.
	r.row(missed, 1, 1, "scheduled", now.Add(-10*time.Minute), now.Add(3*time.Minute), "")
	// scheduled, end over: «failed» with «server_not_running» and a message.
	r.row(late, 1, 1, "scheduled", now.Add(-2*time.Hour), now.Add(-time.Hour), "")
	r.start()
	if st := r.stateOf(late); st != model.LiveRecStateFailed || r.column(late, "fail_reason").String != string(dvr.FailServerNotRunning) {
		t.Fatalf("late: %s %v", st, r.column(late, "fail_reason"))
	}
	if k := r.noteKinds(late); len(k) != 1 || k[0] != dvr.NoteFailed {
		t.Fatalf("late notes %v", k)
	}
	if st := r.stateOf(runPast); st != model.LiveRecStateIncomplete {
		t.Fatalf("run past: %s", st)
	}
	if g := r.gaps(runPast); len(g) != 1 || g[0].reason != string(dvr.GapServerNotRunning) ||
		!g[0].from.Equal(now.Add(-2*time.Hour)) || !g[0].to.Equal(now.Add(-time.Hour)) {
		t.Fatalf("run past gaps %+v", g)
	}
	r.feed(5 * time.Second)
	dvwWait(t, "both writers", func() bool { return r.rec.Running(runFuture) && r.rec.Running(missed) })
	r.feed(5 * time.Second)
	for _, id := range []string{runFuture, missed} {
		r.waitState(id, model.LiveRecStateRecording)
		g := r.gaps(id)
		if len(g) != 1 || g[0].reason != string(dvr.GapServerNotRunning) || g[0].running {
			t.Fatalf("%s gaps %+v", id, g)
		}
	}
	if g := r.gaps(missed); !g[0].from.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("missed gap from %v", g[0].from)
	}
	r.feed(3 * time.Minute)
	r.waitState(missed, model.LiveRecStateIncomplete)
	r.waitState(runFuture, model.LiveRecStateIncomplete)
}

// O-1 (wire review): two Replan at once where the older read arrives last keep the newer rev in
// the planner (RD-15).
func TestDvrPlanReplanKeepsNewerRev(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	ctx := t.Context()
	s := r.session(1)
	c := r.manual(s, dvwT0.Add(time.Hour), dvwT0.Add(2*time.Hour), 0, 0)
	post := 5
	u, err := r.svc.Update(ctx, s, c.Recording.ID, model.LiveRecordingUpdate{PostMinutes: &post})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.PutStale(ctx, c.Recording.ID, int64(c.Recording.Rev)); err != nil {
		t.Fatal(err)
	}
	if got := r.svc.PlannedRev(c.Recording.ID); got != int64(u.Rev) {
		t.Fatalf("planned rev %d, want the newer %d", got, u.Rev)
	}
}

// O-1 (wire review): an entry whose row changed meanwhile (another rev, new times, the Replan of
// the change lost) finds that at «Empfang öffnen» and plans the row anew: the appointment runs at
// its new time instead of not at all.
func TestDvrPlanStaleOpenReplans(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	start := dvwT0.Add(5 * time.Minute)
	c := r.manual(r.session(1), start, start.Add(time.Hour), 0, 0)
	moved := dvwT0.Add(8 * time.Minute)
	r.exec(`UPDATE live_recordings SET core_start = ?, core_end = ?, rev = rev + 1 WHERE id = ?`, moved.UnixMilli(),
		moved.Add(time.Hour).UnixMilli(), c.Recording.ID)
	for r.clock.Now().Before(moved) {
		r.pass(10 * time.Second)
		// The stale open drops its entry and plans the row anew in the same action: wait for both.
		dvwWait(t, "the actions of the planner", func() bool { return !r.svc.Busy() && r.svc.PlannedRev(c.Recording.ID) != -1 })
		if r.held(c.Recording.ID) && r.clock.Now().Before(moved.Add(-time.Minute)) {
			t.Fatalf("held at %v, before the new time", r.clock.Now())
		}
	}
	dvwWait(t, "the hold at the new time", func() bool { return r.held(c.Recording.ID) })
	r.waitState(c.Recording.ID, model.LiveRecStateWaiting)
}

// M-1 and its follow-up (review of the amendments): an appointment that cannot start (here its
// channel is disabled) fails; when even that write fails (the database refuses), the planner tries
// again after a pause (blockedRetry), never on every tick, and once the database takes it the
// appointment ends «failed» with its message.
func TestDvrPlanFailedStartNoLoop(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	r.start()
	c := r.manual(r.session(1), dvwT0.Add(time.Minute), dvwT0.Add(time.Hour), 0, 0)
	r.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 1`)
	r.exec(`CREATE TRIGGER dvp_refuse_failed BEFORE UPDATE OF state ON live_recordings WHEN NEW.state = 'failed'
		BEGIN SELECT RAISE(ABORT, 'refused by the test'); END`)
	r.pass(time.Minute)
	dvwWait(t, "the actions of the planner", func() bool { return !r.svc.Busy() })
	for range 20 {
		r.pass(time.Second)
		dvwWait(t, "the actions of the planner", func() bool { return !r.svc.Busy() })
	}
	if n := r.svc.Opens(); n < 2 || n > 6 {
		t.Fatalf("%d opens in 20 s of an appointment that cannot start, want a retry every 5 s", n)
	}
	if st := r.stateOf(c.Recording.ID); st != model.LiveRecStateScheduled {
		t.Fatalf("state %s", st)
	}
	r.exec(`DROP TRIGGER dvp_refuse_failed`)
	r.pass(5 * time.Second)
	r.waitState(c.Recording.ID, model.LiveRecStateFailed)
	dvwWait(t, "the message", func() bool { return len(r.noteKinds(c.Recording.ID)) > 0 })
	if k := r.noteKinds(c.Recording.ID); k[len(k)-1] != dvr.NoteFailed {
		t.Fatalf("notes %v", k)
	}
}

// O-A (review of the amendments): a recording that ran when the server stopped and cannot continue
// (its channel is gone) ends at once with a gap «server_not_running» from its saved stand and its
// message, instead of staying «recording» without a writer.
func TestDvrPlanResumeFailsCleanly(t *testing.T) {
	r := newDvpRig(t, mpegtstest.Config{}, nil)
	now := dvwT0
	const (
		withPart = "01KB0000000000000000000R05"
		noPart   = "01KB0000000000000000000R06"
	)
	r.row(withPart, 1, 1, "recording", now.Add(-time.Hour), now.Add(time.Hour), `INSERT INTO live_recording_parts (recording_id,
		seq, storage_id, started_at, ended_at, bytes, state) VALUES (?, 1, 1, ?, ?, 4000, 'closed')`, withPart,
		now.Add(-time.Hour).UnixMilli(), now.Add(-10*time.Minute).UnixMilli())
	r.row(noPart, 1, 1, "recording", now.Add(-time.Hour).Add(time.Second), now.Add(time.Hour), "")
	r.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 1`)
	r.start()
	r.pass(time.Second)
	r.waitState(withPart, model.LiveRecStateIncomplete)
	r.waitState(noPart, model.LiveRecStateFailed)
	if g := r.gaps(withPart); len(g) != 1 || g[0].reason != string(dvr.GapServerNotRunning) || !g[0].from.Equal(now.Add(-10*time.Minute)) || g[0].running {
		t.Fatalf("gaps %+v", g)
	}
	if got := r.column(noPart, "fail_reason").String; got != string(dvr.FailChannelUnavailable) {
		t.Fatalf("fail reason %s", got)
	}
	dvwWait(t, "the messages", func() bool { return len(r.noteKinds(withPart)) > 0 && len(r.noteKinds(noPart)) > 0 })
	if k := r.noteKinds(withPart); k[0] != dvr.NoteIncomplete {
		t.Fatalf("notes %v", k)
	}
	var n int
	if err := r.db.Read.QueryRow(`SELECT count(*) FROM live_recordings WHERE state IN ('waiting', 'recording', 'recording_gap')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows still running", n)
	}
}
