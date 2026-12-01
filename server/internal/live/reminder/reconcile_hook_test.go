package reminder

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Stage 5 (P11, 09 6.3, Z-23): the run livetv.epg.reconcile reconciles the recordings through the
// hook OnReconcile once per run, after the reminders; an error of the hook fails the run, the
// rebuild of epg.db skips it.
func TestReconcileRecordingHookAfterReminders(t *testing.T) {
	t.Parallel()
	h := newRemHarness(t, remNow)
	start := remNow.Add(3 * time.Hour)
	h.add(h.epgA, remProg{Start: start, Stop: start.Add(time.Hour), Title: "Wandert", ExtID: "EP0001"})
	moved := h.create(h.adult, ref(h.a, start, "Wandert"), 5)
	h.clear(h.epgA)
	h.add(h.epgA, remProg{Start: start.Add(20 * time.Minute), Stop: start.Add(80 * time.Minute), Title: "Wandert", ExtID: "EP0001"})

	var calls []string
	var fail error
	h.s.OnReconcile(func(context.Context) error {
		_, match, _, _ := h.row(moved.ID)
		calls = append(calls, match)
		return fail
	})
	h.s.Imported(h.ctx, h.source)
	h.now = h.now.Add(3 * time.Second)
	if n := h.runJobs(); n != 1 {
		t.Fatalf("%d runs", n)
	}
	if len(calls) != 1 || calls[0] != MatchMovedAuto {
		t.Fatalf("hook calls %v, want one after the reminder moved", calls)
	}

	run := func() (*jobs.Recorder, error) {
		h.s.Imported(h.ctx, h.source)
		h.now = h.now.Add(3 * time.Second)
		j, err := h.queue.Claim(h.ctx, "test", []string{JobReconcile})
		if err != nil || j == nil {
			t.Fatalf("claim: %v %v", j, err)
		}
		rec := &jobs.Recorder{}
		err = h.s.handleReconcile(jobs.WithRecorder(h.ctx, rec), j)
		if cerr := h.queue.Complete(h.ctx, "test", j.ID); cerr != nil {
			t.Fatal(cerr)
		}
		return rec, err
	}
	fail = errors.New("recordings failed")
	if _, err := run(); !errors.Is(err, fail) {
		t.Fatalf("hook error: %v", err)
	}
	fail = model.ErrLiveEPGRebuilding
	if rec, err := run(); err != nil || !rec.Skipped {
		t.Fatalf("rebuilding: %v skipped %v", err, rec.Skipped)
	}
	if len(calls) != 3 {
		t.Fatalf("%d hook calls, want 3", len(calls))
	}
}
