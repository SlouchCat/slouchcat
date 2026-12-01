package dvr_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// AK-L-115 (part 1), 11 2.3: an appointment from the guide keeps the raw features of its programme
// and follows a programme the import moved without the profile doing anything: the core times
// follow, pre- and post-roll stay, the start before stays for LS-11, the planner writes at the new
// time and the bell says «verschoben» once. A changed programme id at the same start and title is
// still the same programme; a new title found by its dd_progid at the same start is taken silently.
func TestReconcileRecordingFollowsMovedProgramme(t *testing.T) {
	r := newDvcRig(t)
	r.start()
	alpha := dvcProg(dvwT0.Add(2*time.Hour), 45*time.Minute, "Testsendung Alpha")
	alpha.ExtID = "EP000000010001"
	r.guide.set(1, alpha)
	id := r.single(alpha, 2, 10)
	if r.column(id, "prog_ext_id").String != "EP000000010001" || r.column(id, "prog_match_state").String != model.LiveRecMatchExact {
		t.Fatalf("raw features not stored: %v %v", r.column(id, "prog_ext_id"), r.column(id, "prog_match_state"))
	}
	rev := r.column(id, "rev").String

	moved := alpha
	moved.Start, moved.Stop = alpha.Start.Add(30*time.Minute), alpha.Stop.Add(40*time.Minute)
	r.guide.set(1, dvcProg(dvwT0.Add(time.Hour), time.Hour, "Testsendung Beta"), moved)
	r.reconcile()
	if got := r.ms(id, "core_start"); !got.Equal(moved.Start) {
		t.Fatalf("core start %v, want %v", got, moved.Start)
	}
	if got := r.ms(id, "core_end"); !got.Equal(moved.Stop) {
		t.Fatalf("core end %v, want %v", got, moved.Stop)
	}
	if got := r.ms(id, "prev_core_start"); !got.Equal(alpha.Start) {
		t.Fatalf("start before %v", got)
	}
	if r.column(id, "pre_minutes").String != "2" || r.column(id, "post_minutes").String != "10" ||
		r.column(id, "prog_match_state").String != model.LiveRecMatchMovedAuto || r.column(id, "rev").String == rev {
		t.Fatalf("pre %v post %v match %v rev %v", r.column(id, "pre_minutes"), r.column(id, "post_minutes"),
			r.column(id, "prog_match_state"), r.column(id, "rev"))
	}
	write, end, _, ok := r.svc.PlanOf(id)
	if !ok || !write.Equal(moved.Start.Add(-2*time.Minute)) || !end.Equal(moved.Stop.Add(10*time.Minute)) {
		t.Fatalf("planner %v–%v (%v), want %v–%v", write, end, ok, moved.Start.Add(-2*time.Minute), moved.Stop.Add(10*time.Minute))
	}
	ns := r.notesOf(id, dvr.NoteScheduleMoved)
	if len(ns) != 1 || !ns[0].Start.Equal(moved.Start) || !ns[0].PreviousStart.Equal(alpha.Start) {
		t.Fatalf("moved notes %+v", ns)
	}

	// The next import with the same data and one with a new programme id: nothing changes.
	rev = r.column(id, "rev").String
	again := moved
	again.ExtID = "EP000000019999"
	r.guide.set(1, again)
	r.reconcile()
	r.reconcile()
	if r.column(id, "rev").String != rev || len(r.notesOf(id, dvr.NoteScheduleMoved)) != 1 ||
		r.column(id, "prog_match_state").String != model.LiveRecMatchMovedAuto {
		t.Fatalf("an unchanged programme changed the appointment: rev %v, notes %d, match %v", r.column(id, "rev"),
			len(r.notesOf(id, dvr.NoteScheduleMoved)), r.column(id, "prog_match_state"))
	}

	// A new title at the same start found by its dd_progid: taken, nobody is told.
	renamed := again
	renamed.Title, renamed.TitleNorm, renamed.ExtID = "Testsendung Alpha Spezial", "testsendung alpha spezial", alpha.ExtID
	r.guide.set(1, renamed)
	r.reconcile()
	if r.column(id, "prog_title_norm").String != "testsendung alpha spezial" || !r.ms(id, "core_start").Equal(moved.Start) ||
		len(r.notesOf(id, dvr.NoteScheduleMoved)) != 1 {
		t.Fatalf("renamed: title %v start %v notes %d", r.column(id, "prog_title_norm"), r.ms(id, "core_start"),
			len(r.notesOf(id, dvr.NoteScheduleMoved)))
	}
}

// AK-L-115 (part 2): nothing is guessed. Among 20 similar titles the programme of the appointment
// is not found: it stays at its time, marked «nicht mehr im Programm» (K-5, the conflict in the
// bell), and no recording of another programme comes about. Two candidates with its title: it
// stays at its time, marked «nicht eindeutig», with one message in the bell.
func TestReconcileRecordingNeverGuesses(t *testing.T) {
	r := newDvcRig(t)
	r.start()
	x := dvcProg(dvwT0.Add(3*time.Hour), time.Hour, "Testsendung Alpha")
	r.guide.set(1, x)
	id := r.single(x, 2, 10)

	var similar []dvr.Programme
	for i := 1; i <= 20; i++ {
		similar = append(similar, dvcProg(dvwT0.Add(time.Duration(i)*30*time.Minute), 30*time.Minute, fmt.Sprintf("Testsendung Alpha %02d", i)))
	}
	r.guide.set(1, similar...)
	r.reconcile()
	if r.column(id, "prog_match_state").String != model.LiveRecMatchMissing || !r.ms(id, "core_start").Equal(x.Start) ||
		!r.ms(id, "core_end").Equal(x.Stop) || r.column(id, "prog_title_norm").String != "testsendung alpha" {
		t.Fatalf("missing: match %v start %v end %v title %v", r.column(id, "prog_match_state"), r.ms(id, "core_start"),
			r.ms(id, "core_end"), r.column(id, "prog_title_norm"))
	}
	var n int
	if err := r.db.Read.QueryRowContext(t.Context(), `SELECT count(*) FROM live_recordings WHERE prog_title_norm <> 'testsendung alpha'
		OR core_start <> ?`, x.Start.UnixMilli()).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d recordings of another programme (%v)", n, err)
	}
	if len(r.notesOf(id, dvr.NoteConflict)) != 1 || len(r.notesOf(id, dvr.NoteScheduleMoved)) != 0 {
		t.Fatalf("notes %v", r.noteKinds(id))
	}
	if _, _, _, ok := r.svc.PlanOf(id); !ok {
		t.Fatal("a missing programme left the planner: it must record at the old time")
	}

	r.guide.set(1, dvcProg(x.Start.Add(-2*time.Hour), time.Hour, x.Title), dvcProg(x.Start.Add(5*time.Hour), time.Hour, x.Title))
	r.reconcile()
	r.reconcile()
	if r.column(id, "prog_match_state").String != model.LiveRecMatchAmbiguous || !r.ms(id, "core_start").Equal(x.Start) {
		t.Fatalf("ambiguous: match %v start %v", r.column(id, "prog_match_state"), r.ms(id, "core_start"))
	}
	if len(r.notesOf(id, dvr.NoteScheduleUnclear)) != 1 || len(r.notesOf(id, dvr.NoteScheduleMoved)) != 0 {
		t.Fatalf("notes %v", r.noteKinds(id))
	}
}

// AK-L-138, 11 2.3, 15 LA-14: the behaviour as a table. A running recording is extended when its
// programme (exact) ends later, at most to 24 hours from its start (09 4, M-3), never shortened,
// never moved; a programme found elsewhere, not
// unique or gone leaves it as it is, and so does the switch «an Programmänderungen anpassen» off.
func TestReconcileRecordingRunningTable(t *testing.T) {
	start, end := dvwT0.Add(-30*time.Minute), dvwT0.Add(30*time.Minute)
	x := dvcProg(start, end.Sub(start), "Testsendung Alpha")
	for _, c := range []struct {
		name   string
		guide  []dvr.Programme
		follow bool
		want   time.Time
	}{
		{"exact, later end", []dvr.Programme{dvcProg(start, time.Hour+30*time.Minute, x.Title)}, true, start.Add(time.Hour + 30*time.Minute)},
		{"exact, earlier end", []dvr.Programme{dvcProg(start, 40*time.Minute, x.Title)}, true, end},
		{"exact, same end", []dvr.Programme{x}, true, end},
		{"exact, end past 24 hours", []dvr.Programme{dvcProg(start, 24*time.Hour+time.Minute, x.Title)}, true, end},
		{"moved", []dvr.Programme{dvcProg(start.Add(10*time.Minute), 2*time.Hour, x.Title)}, true, end},
		{"ambiguous", []dvr.Programme{dvcProg(start.Add(time.Hour), time.Hour, x.Title), dvcProg(start.Add(3*time.Hour), time.Hour, x.Title)}, true, end},
		{"missing", []dvr.Programme{dvcProg(start, 2*time.Hour, "Testsendung Beta")}, true, end},
		{"no programme data", nil, true, end},
		{"switch off, later end", []dvr.Programme{dvcProg(start, 2*time.Hour, x.Title)}, false, end},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newDvcRig(t)
			r.exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, core_start, core_end,
				pre_minutes, post_minutes, title, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_match_state, state,
				started_at, created_at, updated_at)
				VALUES ('01KDVC0000000000000000RUN1', 'single', 1, 1, 0, 1, 'Fiktiv Eins', ?, ?, 0, 0, ?, ?, ?, ?, ?, 'exact', 'recording', ?, 1, 1)`,
				start.UnixMilli(), end.UnixMilli(), x.Title, start.UnixMilli(), end.UnixMilli(), x.Title, x.TitleNorm, start.UnixMilli())
			if !c.follow {
				r.exec(`UPDATE live_config SET dvr_follow_epg = 0`)
			}
			r.guide.set(1, c.guide...)
			r.reconcile()
			id := "01KDVC0000000000000000RUN1"
			if got := r.ms(id, "core_end"); !got.Equal(c.want) {
				t.Errorf("core end %v, want %v", got, c.want)
			}
			if !r.ms(id, "core_start").Equal(start) || r.column(id, "state").String != model.LiveRecStateRecording ||
				r.column(id, "prog_match_state").String != model.LiveRecMatchExact {
				t.Errorf("start %v state %v match %v", r.ms(id, "core_start"), r.column(id, "state"), r.column(id, "prog_match_state"))
			}
			if len(r.notes.Notes()) != 0 {
				t.Errorf("notes %+v", r.notes.Notes())
			}
		})
	}
}

// AK-L-138 with the planner: the extension of a running recording acts on its writer, which goes
// on past the old end and stops at the new one (no silent stop, no cut).
func TestReconcileRecordingExtendsRunningWriter(t *testing.T) {
	r := newDvcRig(t)
	r.start()
	x := dvcProg(dvwT0.Add(time.Minute), 2*time.Minute, "Testsendung Alpha")
	r.guide.set(1, x)
	id := r.single(x, 0, 0)
	r.feed(time.Minute)
	dvwWait(t, "the writer", func() bool { return r.rec.Running(id) })
	longer := dvcProg(x.Start, 4*time.Minute, x.Title)
	r.guide.set(1, longer)
	r.reconcile()
	if _, end, _, _ := r.svc.PlanOf(id); !end.Equal(longer.Stop) {
		t.Fatalf("planner end %v, want %v", end, longer.Stop)
	}
	r.feed(3 * time.Minute) // past the old end (03:00), before the new one (05:00)
	if st := r.stateOf(id); st != model.LiveRecStateRecording {
		t.Fatalf("state after the old end %s", st)
	}
	r.feed(90 * time.Second)
	r.waitState(id, model.LiveRecStateCompleted)
	if got := r.ms(id, "ended_at"); !got.Equal(longer.Stop) {
		t.Fatalf("ended at %v, want %v", got, longer.Stop)
	}
}

// 11 2.3: an appointment found at its start and title takes a new end of its programme before its
// pre-roll (in both directions, it does not run yet), without a message; the planner follows.
// The switch off leaves it alone.
func TestReconcileRecordingAppointmentEnd(t *testing.T) {
	r := newDvcRig(t)
	r.start()
	x := dvcProg(dvwT0.Add(2*time.Hour), time.Hour, "Testsendung Alpha")
	r.guide.set(1, x)
	id := r.single(x, 2, 10)
	for _, d := range []time.Duration{90 * time.Minute, 50 * time.Minute} {
		p := dvcProg(x.Start, d, x.Title)
		r.guide.set(1, p)
		r.reconcile()
		if got := r.ms(id, "core_end"); !got.Equal(p.Stop) {
			t.Fatalf("core end %v, want %v", got, p.Stop)
		}
		if _, end, _, _ := r.svc.PlanOf(id); !end.Equal(p.Stop.Add(10 * time.Minute)) {
			t.Fatalf("planner end %v", end)
		}
	}
	r.exec(`UPDATE live_config SET dvr_follow_epg = 0`)
	r.guide.set(1, dvcProg(x.Start.Add(time.Hour), time.Hour, x.Title))
	r.reconcile()
	if !r.ms(id, "core_start").Equal(x.Start) || r.column(id, "prog_match_state").String != model.LiveRecMatchExact {
		t.Fatalf("switch off moved it: %v %v", r.ms(id, "core_start"), r.column(id, "prog_match_state"))
	}
	if len(r.notes.Notes()) != 0 {
		t.Fatalf("notes %+v", r.notes.Notes())
	}
}

// 09 6.3: while the EPG channel of a mapping is not known yet nothing is concluded; a channel without
// programme data any more leaves its appointments at their time, marked missing (K-5); while epg.db
// is rebuilt the run ends with model.ErrLiveEPGRebuilding and changes nothing.
func TestReconcileRecordingUnknownGuide(t *testing.T) {
	r := newDvcRig(t)
	x := dvcProg(dvwT0.Add(2*time.Hour), time.Hour, "Testsendung Alpha")
	r.guide.set(1, x)
	id := r.single(x, 2, 10)
	r.guide.set(1, dvcProg(x.Start.Add(time.Hour), time.Hour, x.Title))
	r.guide.fail(1, dvr.ErrGuideUnknown)
	r.reconcile()
	if !r.ms(id, "core_start").Equal(x.Start) || r.column(id, "prog_match_state").String != model.LiveRecMatchExact {
		t.Fatalf("unknown guide: %v %v", r.ms(id, "core_start"), r.column(id, "prog_match_state"))
	}
	r.guide.fail(1, model.ErrLiveEPGRebuilding)
	if err := r.svc.Reconcile(t.Context()); !errors.Is(err, model.ErrLiveEPGRebuilding) {
		t.Fatalf("rebuilding: %v", err)
	}
	if !r.ms(id, "core_start").Equal(x.Start) || r.column(id, "prog_match_state").String != model.LiveRecMatchExact {
		t.Fatalf("rebuilding changed it: %v %v", r.ms(id, "core_start"), r.column(id, "prog_match_state"))
	}
	r.guide.fail(1, nil)
	r.guide.set(1)
	r.reconcile()
	if !r.ms(id, "core_start").Equal(x.Start) || r.column(id, "prog_match_state").String != model.LiveRecMatchMissing {
		t.Fatalf("no programme data: %v %v", r.ms(id, "core_start"), r.column(id, "prog_match_state"))
	}
}

// A programme moved onto one the profile has an appointment of already: the moved appointment has
// no data and goes without a message (its double records the programme); the other stays.
func TestReconcileRecordingMovedOntoDouble(t *testing.T) {
	r := newDvcRig(t)
	r.start()
	early := dvcProg(dvwT0.Add(2*time.Hour), time.Hour, "Testsendung Alpha")
	late := dvcProg(dvwT0.Add(5*time.Hour), time.Hour, "Testsendung Alpha")
	r.guide.set(1, early)
	a := r.single(early, 2, 10)
	r.guide.set(1, late)
	b := r.single(late, 2, 10)
	r.reconcile() // early is gone, late is the one candidate of its title: it would move there
	if st := r.stateOf(a); st != "" {
		t.Fatalf("the double stays as %s", st)
	}
	if _, _, _, ok := r.svc.PlanOf(a); ok {
		t.Fatal("the double stays in the planner")
	}
	if r.stateOf(b) != model.LiveRecStateScheduled || !r.ms(b, "core_start").Equal(late.Start) || len(r.notes.Notes()) != 0 {
		t.Fatalf("other %s %v notes %+v", r.stateOf(b), r.ms(b, "core_start"), r.notes.Notes())
	}
}

// 07 10.4: the tombstone of a channel. An appointment the catalogue moved to the channel that stays
// is planned there; one it cancelled leaves the planner; a recording that runs on the deleted
// channel ends now, keeps its part and is «completed».
func TestReconcileRecordingChannelGone(t *testing.T) {
	r := newDvcRig(t)
	r.channel(2, "Fiktiv Zwei", 0)
	r.start()
	s := r.session(1)
	run := r.manual(s, dvwT0.Add(time.Minute), dvwT0.Add(time.Hour), 0, 0).Recording.ID
	moved := r.manual(s, dvwT0.Add(2*time.Hour), dvwT0.Add(3*time.Hour), 0, 0).Recording.ID
	cancelled := r.manual(s, dvwT0.Add(4*time.Hour), dvwT0.Add(5*time.Hour), 0, 0).Recording.ID
	r.feed(time.Minute)
	dvwWait(t, "the writer", func() bool { return r.rec.Running(run) })
	r.feed(30 * time.Second)
	r.exec(`UPDATE live_recordings SET channel_id = 2, rev = rev + 1 WHERE id = ?`, moved)
	r.exec(`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'channel_deleted', rev = rev + 1 WHERE id = ?`, cancelled)
	r.exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1, deleted_at = 1 WHERE id = 1`)
	r.svc.ChannelGone(t.Context(), 1)
	r.waitState(run, model.LiveRecStateCompleted)
	if parts := r.parts(run); len(parts) != 1 || parts[0].Bytes == 0 {
		t.Fatalf("parts %+v", parts)
	}
	dvwWait(t, "the moved appointment planned on channel 2", func() bool {
		_, _, ch, ok := r.svc.PlanOf(moved)
		return ok && ch == 2
	})
	dvwWait(t, "the cancelled appointment out of the planner", func() bool {
		_, _, _, ok := r.svc.PlanOf(cancelled)
		return !ok
	})
}
