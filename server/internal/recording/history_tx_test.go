package recording

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The end state and the row of the history are written in one transaction (W-4 of the review of
// package 4c): when the history fails, the end state stays as it was, and both come with the next
// end.
func TestHistoryAndEndStateInOneTransaction(t *testing.T) {
	e := newPlanEnv(t, false)
	now := time.Now()
	failing := errors.New("history refused")
	outcome := func(id int64) string {
		return e.text(`SELECT COALESCE((SELECT COALESCE(outcome, 'none') FROM recording_history WHERE recording_id = ?), 'no row')`, id)
	}

	// A recording that never began fails.
	planned := e.insert(1, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), nil)
	pid := e.row(planned).id
	row, err := recordingq.New(e.db.Read).GetRecording(e.ctx, pid)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.historyHook = func() error { return failing }
	e.svc.fail(e.ctx, row, model.RecordingSourceRefused)
	if r := e.row(planned); r.state != model.RecordingPlanned || outcome(pid) != "no row" {
		t.Errorf("after a failed history: state %s, history %s", r.state, outcome(pid))
	}
	e.svc.historyHook = nil
	e.svc.fail(e.ctx, row, model.RecordingSourceRefused)
	if r := e.row(planned); r.state != model.RecordingFailed || outcome(pid) != model.RecordingFailed {
		t.Errorf("after the end: state %s, history %s", r.state, outcome(pid))
	}

	// A recording that ran ends.
	running := e.insert(2, model.RecordingRunning, now.Add(-time.Hour), now.Add(-time.Minute), nil)
	rid := e.row(running).id
	if err := recordingq.New(e.db.Write).RecordHistory(e.ctx, recordingq.RecordHistoryParams{Now: 1, ID: rid}); err != nil {
		t.Fatal(err)
	}
	res := Result{Data: true, Bytes: 188, Duration: time.Hour, Whole: true}
	e.svc.historyHook = func() error { return failing }
	e.svc.conclude(e.ctx, rid, res, false, false)
	if r := e.row(running); r.state != model.RecordingRunning || outcome(rid) != "none" {
		t.Errorf("after a failed history: state %s, history %s", r.state, outcome(rid))
	}
	e.svc.historyHook = nil
	e.svc.conclude(e.ctx, rid, res, false, false)
	if r := e.row(running); r.state != model.RecordingCompleted || outcome(rid) != model.RecordingCompleted {
		t.Errorf("after the end: state %s, history %s", r.state, outcome(rid))
	}
}

// The daily job repairs a row of the history without an outcome whose recording has ended, and
// removes one whose recording no longer exists (W-4).
func TestMaintainRepairsTheHistory(t *testing.T) {
	e := newPlanEnv(t, false)
	id, _ := e.stored(1, pPrimary, 188, nil)
	rid := e.row(id).id
	e.exec(`UPDATE recording_history SET outcome = NULL, ended_at = NULL WHERE recording_id = ?`, rid)
	e.exec(`INSERT INTO recording_history (account_id, recording_id, channel_name, kind, created_at, updated_at) VALUES (1, 999999, 'Eins', 'single', 1, 1)`)
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT COALESCE(outcome, 'none') FROM recording_history WHERE recording_id = ?`, rid); got != model.RecordingCompleted {
		t.Errorf("repaired outcome %q, want completed", got)
	}
	if n := e.count(`SELECT count(*) FROM recording_history WHERE recording_id = 999999`); n != 0 {
		t.Errorf("%d rows without their recording and outcome stay", n)
	}
}

// The repair of the history touches only recordings of the running mode (rest 6 of the review of
// package 4c, section 17.2): on a copy the row of a recording of the other mode keeps no outcome.
func TestMaintainRepairsOnlyTheHistoryOfTheRunningMode(t *testing.T) {
	e := newPlanEnv(t, true)
	own, _ := e.stored(1, pPrimary, 188, map[string]any{"sandbox_origin": 1})
	foreign, _ := e.stored(2, pPrimary, 188, map[string]any{"sandbox_origin": 0})
	e.exec(`UPDATE recording_history SET outcome = NULL, ended_at = NULL`)
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Fatal(err)
	}
	outcome := func(id string) string {
		return e.text(`SELECT COALESCE(h.outcome, 'none') FROM recording_history AS h JOIN recordings AS r ON r.id = h.recording_id WHERE r.public_id = ?`, id)
	}
	if got := outcome(own); got != model.RecordingCompleted {
		t.Errorf("own recording: %q, want completed", got)
	}
	if got := outcome(foreign); got != "none" {
		t.Errorf("recording of the other mode: %q, want none", got)
	}
}
