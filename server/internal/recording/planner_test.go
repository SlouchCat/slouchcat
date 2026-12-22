package recording

import (
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The planner under a controlled clock (testing/synctest) with the fake engine: concept 32 section
// 7.3 and the criteria of section 18 for DVR-011, DVR-012 and DVR-002.

// A planned recording begins exactly at the start of its window, not before, with one begin of
// the engine and the admission; it ends at the end of its window with what the engine measured
// (K32-T-22, K32-T-23, K32-T-26).
func TestPlannerBeginsAtTheWindowAndEndsAtItsEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(time.Hour), 90*time.Minute)
		id := e.order(pPrimary, chOne, p)
		if r := e.row(id); r.state != model.RecordingPlanned || r.windowStart != p.Start.Add(-5*time.Minute).UnixMilli() ||
			r.windowEnd != p.End.Add(5*time.Minute).UnixMilli() || r.airStart != p.Start.UnixMilli() || r.airEnd != p.End.UnixMilli() {
			t.Fatalf("planned row %+v", r)
		}
		time.Sleep(55*time.Minute - time.Millisecond)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 0 || e.row(id).state != model.RecordingPlanned {
			t.Fatalf("a millisecond before the window: %d begins, state %s", n, e.row(id).state)
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		r := e.row(id)
		if n, _ := e.engine.calls(); n != 1 || r.state != model.RecordingRunning || r.reason != "" || r.store != e.store ||
			r.started != time.Now().UnixMilli() {
			t.Fatalf("at the start of the window: %d begins, row %+v", n, r)
		}
		run := e.engine.run(t, 0)
		if w, s := run.counts(); w != 1 || s != 0 {
			t.Fatalf("the run was written %d times and stopped %d times, want 1 and 0", w, s)
		}
		if run.job.RecordingID != id || run.job.AccountID != 1 || run.job.ChannelID != chOne || run.job.StoreID != e.store ||
			!run.job.AirStart.Equal(p.Start) || !run.job.AirEnd.Equal(p.End) || !run.job.ProgrammeStart.Equal(p.Start) || run.job.Resume {
			t.Fatalf("job %+v", run.job)
		}
		run.setResult(Result{Data: true, Bytes: 4 << 30, Duration: 100 * time.Minute, Seams: 2, Missing: 9 * time.Second,
			Whole: true, RelPath: "accounts/KEY/" + id})
		time.Sleep(100*time.Minute - time.Millisecond)
		synctest.Wait()
		if _, s := run.counts(); s != 0 || e.row(id).state != model.RecordingRunning {
			t.Fatal("the run ended before the end of the window")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		r = e.row(id)
		if _, s := run.counts(); s == 0 {
			t.Fatal("the run was not stopped at the end of the window")
		}
		if r.state != model.RecordingCompleted || r.reason != "" || r.bytes != 4<<30 || r.duration != 6000000 || r.seams != 2 ||
			r.missing != 9000 || !r.whole || r.rel != "accounts/KEY/"+id || r.ended != time.Now().UnixMilli() {
			t.Fatalf("after the window: %+v", r)
		}
		if n, s := e.engine.calls(); n != 1 || s != 0 {
			t.Fatalf("%d begins and %d settles, want one begin", n, s)
		}
	})
}

// K32-T-21, every cell, and the order of the reasons of section 7.1.
func TestEndState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		res              Result
		byUser, downtime bool
		state, reason    string
		remove           bool
	}{
		{name: "window, no entry point", res: Result{}, state: "failed", reason: "source_failed"},
		{name: "window, data, nothing missing", res: Result{Data: true}, state: "completed"},
		{name: "window, data, exactly 10 s missing", res: Result{Data: true, Missing: 10 * time.Second}, state: "completed"},
		{name: "window, data, more missing", res: Result{Data: true, Missing: 10*time.Second + time.Millisecond}, state: "incomplete", reason: "gap"},
		{name: "profile, no entry point", res: Result{}, byUser: true, state: "cancelled", reason: "stopped_by_user", remove: true},
		{name: "profile, data, 10 s missing (a stop in the lag)", res: Result{Data: true, Missing: 10 * time.Second}, byUser: true, state: "completed"},
		{name: "profile, data, more missing", res: Result{Data: true, Missing: time.Minute}, byUser: true, state: "cancelled", reason: "stopped_by_user"},
		// The order of the reasons: what ended the recording, then missed and source_failed, then gap
		// and late_start.
		{name: "failure without data", res: Result{Reason: "disk_full"}, state: "failed", reason: "disk_full"},
		{name: "failure without data after a downtime", res: Result{Reason: "write_error"}, downtime: true, state: "failed", reason: "write_error"},
		{name: "no data after a downtime", res: Result{}, downtime: true, state: "failed", reason: "missed"},
		{name: "failure with data", res: Result{Data: true, Missing: time.Minute, Late: time.Minute, Reason: "storage_unavailable"}, state: "incomplete", reason: "storage_unavailable"},
		{name: "failure in the lag: everything is there", res: Result{Data: true, Missing: time.Second, Reason: "source_refused"}, state: "completed"},
		{name: "a late start only", res: Result{Data: true, Missing: time.Minute, Late: time.Minute}, state: "incomplete", reason: "late_start"},
		{name: "a late start and a small gap", res: Result{Data: true, Missing: 65 * time.Second, Late: time.Minute}, state: "incomplete", reason: "late_start"},
		{name: "a late start and a gap", res: Result{Data: true, Missing: 2 * time.Minute, Late: time.Minute}, state: "incomplete", reason: "gap"},
		{name: "two small parts over the tolerance together", res: Result{Data: true, Missing: 12 * time.Second, Late: 6 * time.Second}, state: "incomplete", reason: "gap"},
		{name: "after a downtime with data", res: Result{Data: true, Missing: 20 * time.Minute}, downtime: true, state: "incomplete", reason: "gap"},
		{name: "a run that ended by itself was not ended by the profile", res: Result{Data: true, Missing: time.Minute, Reason: "channel_gone"}, byUser: true, state: "incomplete", reason: "channel_gone"},
		{name: "a run that failed without data was not cancelled", res: Result{Reason: "source_refused"}, byUser: true, state: "failed", reason: "source_refused"},
	} {
		state, reason, remove := endState(tc.res, tc.byUser, tc.downtime)
		if state != tc.state || reason != tc.reason || remove != tc.remove {
			t.Errorf("%s: %s, %q, remove %v; want %s, %q, remove %v", tc.name, state, reason, remove, tc.state, tc.reason, tc.remove)
		}
	}
}

// The end states through the planner: the end of the window, a run that ends by itself and a
// profile that stops, each with and without data (K32-T-21). «Abgebrochen» without data removes
// the row.
func TestPlannerEndStates(t *testing.T) {
	for _, tc := range []struct {
		name          string
		res           Result
		end           string // window, profile, or the reason the run ends with by itself
		state, reason string
		gone          bool
	}{
		{name: "window without data", res: Result{}, end: "window", state: "failed", reason: "source_failed"},
		{name: "window complete", res: Result{Data: true, Missing: 3 * time.Second}, end: "window", state: "completed"},
		{name: "window with a gap", res: Result{Data: true, Missing: 5 * time.Minute, Seams: 1}, end: "window", state: "incomplete", reason: "gap"},
		{name: "window with a late start", res: Result{Data: true, Missing: 5 * time.Minute, Late: 5 * time.Minute}, end: "window", state: "incomplete", reason: "late_start"},
		{name: "profile without data", res: Result{}, end: "profile", gone: true},
		{name: "profile complete", res: Result{Data: true, Missing: 2 * time.Second}, end: "profile", state: "completed"},
		{name: "profile with data", res: Result{Data: true, Missing: 40 * time.Minute}, end: "profile", state: "cancelled", reason: "stopped_by_user"},
		{name: "disk full with data", res: Result{Data: true, Missing: 30 * time.Minute}, end: "disk_full", state: "incomplete", reason: "disk_full"},
		{name: "write error without data", res: Result{}, end: "write_error", state: "failed", reason: "write_error"},
		{name: "source refused", res: Result{}, end: "source_refused", state: "failed", reason: "source_refused"},
		{name: "channel gone with data", res: Result{Data: true, Missing: time.Hour}, end: "channel_gone", state: "incomplete", reason: "channel_gone"},
		{name: "folder gone with data", res: Result{Data: true, Missing: time.Hour}, end: "storage_unavailable", state: "incomplete", reason: "storage_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newPlanEnv(t, false)
				e.start()
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
				id := e.order(pPrimary, chOne, p)
				time.Sleep(20 * time.Minute)
				synctest.Wait()
				if e.row(id).state != model.RecordingRunning {
					t.Fatalf("state %s, want recording", e.row(id).state)
				}
				run := e.engine.run(t, 0)
				run.setResult(tc.res)
				ended := time.Now()
				switch tc.end {
				case "window":
					ended = p.End.Add(Lag)
					time.Sleep(2 * time.Hour)
				case "profile":
					if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil {
						t.Fatal(err)
					}
				default:
					run.end(tc.end)
				}
				synctest.Wait()
				r := e.row(id)
				if tc.gone {
					if r.found {
						t.Fatalf("the row is still there: %+v", r)
					}
					return
				}
				if r.state != tc.state || r.reason != tc.reason || r.ended != ended.UnixMilli() {
					t.Fatalf("row %+v, want %s %q ended at %d", r, tc.state, tc.reason, ended.UnixMilli())
				}
				if n, _ := e.engine.calls(); n != 1 {
					t.Fatalf("%d begins, want 1", n)
				}
				// It has ended for good: nothing begins again, also not in the open window.
				time.Sleep(time.Minute)
				synctest.Wait()
				if n, s := e.engine.calls(); n != 1 || s != 0 || e.row(id).state != tc.state {
					t.Fatalf("after the end: %d begins, %d settles, state %s", n, s, e.row(id).state)
				}
			})
		})
	}
}

// A start that is triggered twice begins once: one call of the engine, one row, one run
// (K32-T-24).
func TestPlannerDoubleStartBeginsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		time.Sleep(5 * time.Minute)
		e.start()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				e.svc.SlotAvailable()
				e.svc.round(t.Context())
			})
		}
		wg.Wait()
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 1 {
			t.Fatalf("%d begins, want 1", n)
		}
		if w, s := e.engine.run(t, 0).counts(); w != 1 || s != 0 {
			t.Fatalf("the run was written %d times and stopped %d times", w, s)
		}
		if n := e.count(`SELECT count(*) FROM recordings`); n != 1 || e.row(id).state != model.RecordingRunning {
			t.Fatalf("%d rows, state %s", n, e.row(id).state)
		}
		// The second half of the admission alone: only one of two wins.
		other := e.row(e.insert(1, model.RecordingPlanned, time.Now().Add(-time.Minute), time.Now().Add(time.Hour), nil)).id
		results := make(chan bool, 2)
		for range 2 {
			wg.Go(func() {
				admitted, _, err := e.svc.admit(t.Context(), other, 1, e.store)
				if err != nil {
					t.Error(err)
				}
				results <- admitted
			})
		}
		wg.Wait()
		if a, b := <-results, <-results; a == b {
			t.Fatalf("two admissions of one recording: %v and %v, want exactly one", a, b)
		}
	})
}

// K32-T-25: what the planner finds at its start. Every row of the table.
func TestPlannerRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		open, over := now.Add(time.Hour), now.Add(-time.Hour)
		before := now.Add(-3 * time.Hour)
		runningOpen := e.insert(1, model.RecordingRunning, before, open, nil)
		runningOver := e.insert(2, model.RecordingRunning, before, over, nil)
		runningOver2 := e.insert(3, model.RecordingRunning, before, over, map[string]any{"channel_id": chTwo})
		plannedOpen := e.insert(4, model.RecordingPlanned, before, open, nil)
		waitingOpen := e.insert(5, model.RecordingWaiting, before, open, map[string]any{"reason": "quota"})
		plannedOver := e.insert(6, model.RecordingPlanned, before, over, nil)
		waitingOver := e.insert(7, model.RecordingWaiting, before, over, map[string]any{"reason": "disk_full"})
		// The quota is reached: a recording that ran is resumed all the same (K32-T-38), what did
		// not run yet waits.
		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		e.exec(`UPDATE recordings SET bytes = ? WHERE public_id = ?`, int64(1)<<30, runningOpen)
		e.engine.set(func(f *fakeEngine) { f.settle = Result{Data: true, Bytes: 100, Missing: 40 * time.Minute, Seams: 1} })
		e.start()
		synctest.Wait()

		begins, settles := e.engine.calls()
		if begins != 1 || settles != 2 {
			t.Fatalf("%d begins and %d settles, want 1 and 2", begins, settles)
		}
		run := e.engine.run(t, 0)
		if !run.job.Resume || run.job.RecordingID != runningOpen || run.job.StoreID != e.store {
			t.Fatalf("resumed job %+v", run.job)
		}
		if w, _ := run.counts(); w != 1 {
			t.Fatal("the resumed run does not write")
		}
		for id, want := range map[string][2]string{
			runningOpen:  {"recording", ""},
			runningOver:  {"incomplete", "gap"},
			runningOver2: {"incomplete", "gap"},
			plannedOpen:  {"waiting", "quota"},
			waitingOpen:  {"waiting", "quota"},
			plannedOver:  {"failed", "missed"},
			waitingOver:  {"failed", "disk_full"},
		} {
			if r := e.row(id); r.state != want[0] || r.reason != want[1] {
				t.Errorf("row %d: %s %q, want %s %q", r.id, r.state, r.reason, want[0], want[1])
			}
		}
		if r := e.row(runningOver); r.bytes != 100 || r.missing != 2400000 || r.seams != 1 {
			t.Errorf("settled row %+v", r)
		}

		// With room in the quota the planned and the waiting one begin now, late.
		e.exec(`UPDATE accounts SET recording_quota_gb = 10 WHERE id = 1`)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if begins, _ := e.engine.calls(); begins != 3 {
			t.Fatalf("%d begins, want 3", begins)
		}
		for _, id := range []string{plannedOpen, waitingOpen} {
			if r := e.row(id); r.state != model.RecordingRunning || r.started != time.Now().UnixMilli() {
				t.Errorf("row %d: %+v, want recording since now", r.id, r)
			}
		}
		for i := 1; i <= 2; i++ {
			if e.engine.run(t, i).job.Resume {
				t.Errorf("run %d resumes, want a begin", i)
			}
		}
	})
}

// A recording that was found running without data after its window is «Fehlgeschlagen» with the
// reason missed; one that cannot be resumed because its channel is gone ends with that reason.
func TestPlannerRestoreWithoutDataAndWithoutChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		empty := e.insert(1, model.RecordingRunning, now.Add(-3*time.Hour), now.Add(-time.Hour), nil)
		gone := e.insert(2, model.RecordingRunning, now.Add(-3*time.Hour), now.Add(time.Hour), nil)
		e.engine.set(func(f *fakeEngine) { f.refuse = model.RecordingChannelGone })
		e.start()
		synctest.Wait()
		if r := e.row(empty); r.state != model.RecordingFailed || r.reason != model.RecordingMissed {
			t.Errorf("without data after the window: %+v", r)
		}
		if r := e.row(gone); r.state != model.RecordingFailed || r.reason != model.RecordingChannelGone {
			t.Errorf("channel gone at the resume: %+v", r)
		}
	})
}

// A recording that cannot be resumed for want of a slot keeps its state and tries again every
// 10 s and at the signal; a profile can end it meanwhile, and the engine reports what is on disk.
func TestPlannerResumeWaitsForASlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		a := e.insert(1, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour), nil)
		b := e.insert(2, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour), map[string]any{"channel_id": chTwo})
		e.engine.set(func(f *fakeEngine) { f.refuse = model.RecordingNoSlot })
		e.start()
		synctest.Wait()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 4 || e.row(a).state != model.RecordingRunning {
			t.Fatalf("%d begins, state %s; want two attempts each and the state recording", n, e.row(a).state)
		}
		e.engine.set(func(f *fakeEngine) { f.settle = Result{Data: true, Missing: 90 * time.Minute} })
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), b); err != nil {
			t.Fatal(err)
		}
		if r := e.row(b); r.state != model.RecordingCancelled || r.reason != model.RecordingStoppedByUser {
			t.Fatalf("stopped without a run: %+v", r)
		}
		e.engine.set(func(f *fakeEngine) { f.refuse = "" })
		e.svc.SlotAvailable()
		synctest.Wait()
		if r := e.row(a); r.state != model.RecordingRunning || !e.engine.run(t, 0).job.Resume {
			t.Fatalf("after the signal: %+v", r)
		}
	})
}

// The order of the checks before a begin (K32-T-26): the right and the channel end the recording,
// the storage and the quota let it wait without a call of the engine, the engine's answer lets it
// wait or end, and an admission that fails gives the reception back at once.
func TestPlannerCheckOrder(t *testing.T) {
	type env = *planEnv
	for _, tc := range []struct {
		name          string
		prepare       func(e env)
		state, reason string
		begins        int
	}{
		{name: "no TV right of the account", prepare: func(e env) { e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = 1`) },
			state: "failed", reason: "no_right"},
		{name: "the right comes before the channel", prepare: func(e env) {
			e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = 1`)
			e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins"})
		}, state: "failed", reason: "no_right"},
		{name: "channel switched off", prepare: func(e env) { e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins"}) },
			state: "failed", reason: "channel_gone"},
		{name: "channel removed", prepare: func(e env) { e.exec(`DELETE FROM live_channels WHERE id = 1`) },
			state: "failed", reason: "channel_gone"},
		{name: "channel unknown to the TV service", prepare: func(e env) {
			e.live.mu.Lock()
			delete(e.live.channels, chOne)
			e.live.mu.Unlock()
		}, state: "failed", reason: "channel_gone"},
		{name: "the channel comes before the storage", prepare: func(e env) {
			e.live.setChannel(chOne, live.RecordingChannel{Name: "Eins"})
			*e.free = 1
		}, state: "failed", reason: "channel_gone"},
		{name: "folder not available", prepare: func(e env) { e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.store'`, newKey(e.t)) },
			state: "waiting", reason: "storage_unavailable"},
		{name: "disk below the reserve", prepare: func(e env) { *e.free = 2<<30 - 1 }, state: "waiting", reason: "disk_full"},
		{name: "the storage comes before the quota", prepare: func(e env) {
			*e.free = 0
			e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
			e.insert(9, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
				map[string]any{"store_id": e.store, "bytes": int64(5) << 30})
		}, state: "waiting", reason: "disk_full"},
		{name: "quota reached", prepare: func(e env) {
			e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
			e.insert(9, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
				map[string]any{"store_id": e.store, "bytes": int64(1) << 30})
		}, state: "waiting", reason: "quota"},
		{name: "no slot", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "no_slot" }) },
			state: "waiting", reason: "no_slot", begins: 1},
		{name: "the engine cannot reach the folder", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "storage_unavailable" }) },
			state: "waiting", reason: "storage_unavailable", begins: 1},
		{name: "the engine finds the disk full", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "disk_full" }) },
			state: "waiting", reason: "disk_full", begins: 1},
		{name: "an unknown reason of the engine waits", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "something_else" }) },
			state: "waiting", reason: "no_slot", begins: 1},
		{name: "the source refuses", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "source_refused" }) },
			state: "failed", reason: "source_refused", begins: 1},
		{name: "the engine finds the channel gone", prepare: func(e env) { e.engine.set(func(f *fakeEngine) { f.refuse = "channel_gone" }) },
			state: "failed", reason: "channel_gone", begins: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newPlanEnv(t, false)
				p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
				id := e.order(pPrimary, chOne, p)
				tc.prepare(e)
				e.start()
				time.Sleep(5 * time.Minute)
				synctest.Wait()
				r := e.row(id)
				if n, _ := e.engine.calls(); r.state != tc.state || r.reason != tc.reason || n != tc.begins {
					t.Fatalf("at the window: %s %q with %d begins; want %s %q with %d", r.state, r.reason, n, tc.state, tc.reason, tc.begins)
				}
				if tc.state != model.RecordingWaiting {
					return
				}
				// It waits until the end of its window, then it is «Fehlgeschlagen» with its wait reason.
				time.Sleep(70*time.Minute - time.Millisecond)
				synctest.Wait()
				if r := e.row(id); r.state != model.RecordingWaiting {
					t.Fatalf("a millisecond before the end of the window: %s", r.state)
				}
				if n, _ := e.engine.calls(); tc.begins == 0 && n != 0 {
					t.Fatalf("%d begins while the storage or the quota stands in the way, want none", n)
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if r := e.row(id); r.state != model.RecordingFailed || r.reason != tc.reason || r.ended != time.Now().UnixMilli() {
					t.Fatalf("at the end of the window: %+v, want failed %q", r, tc.reason)
				}
			})
		})
	}
}

// A waiting recording tries again every 10 s, at the signal «Platz verfügbar» and when room is
// made in the quota; a recording that begins late is measured by the engine (K32-T-26, 5.3).
func TestPlannerWaitingTriesAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.engine.set(func(f *fakeEngine) { f.refuse = model.RecordingNoSlot })
		e.start()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 1 || e.row(id).state != model.RecordingWaiting {
			t.Fatalf("%d begins, state %s", n, e.row(id).state)
		}
		updated := e.row(id).updatedAt
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 4 {
			t.Fatalf("%d begins after 30 s of waiting, want 4 (one every 10 s)", n)
		}
		if e.row(id).updatedAt != updated {
			t.Error("a recording that waits with the same reason was written again")
		}
		// The signal: at once, not at the next 10 s.
		time.Sleep(3 * time.Second)
		e.engine.set(func(f *fakeEngine) { f.refuse = "" })
		e.svc.SlotAvailable()
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 5 || e.row(id).state != model.RecordingRunning || e.row(id).started != time.Now().UnixMilli() {
			t.Fatalf("after the signal: %d begins, row %+v", n, e.row(id))
		}
		// The signal never blocks, also without a planner that listens.
		for range 100 {
			e.svc.SlotAvailable()
		}
	})
}

// While the quota is reached the engine is never called; when room is made the recording begins
// late. An admission that fails after the engine began gives the reception back at once, and the
// recording waits (K32-T-26 checks 3 and 5, K32-T-38, K32-T-39).
func TestPlannerQuotaAndAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		old := e.insert(9, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
			map[string]any{"store_id": e.store, "bytes": int64(1) << 30})
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.start()
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 0 || e.row(id).state != model.RecordingWaiting || e.row(id).reason != model.RecordingQuota {
			t.Fatalf("at the quota: %d begins, row %+v", n, e.row(id))
		}
		// One byte below the quota: the pre-check passes. The engine begins, and in between the
		// account reaches its quota: the admission fails, the run is stopped and never written.
		e.exec(`UPDATE recordings SET bytes = bytes - 1 WHERE public_id = ?`, old)
		e.engine.set(func(f *fakeEngine) {
			f.onBegin = func(Job) { e.exec(`UPDATE recordings SET bytes = bytes + 1 WHERE public_id = ?`, old) }
		})
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 1 {
			t.Fatalf("%d begins, want 1", n)
		}
		if w, s := e.engine.run(t, 0).counts(); w != 0 || s != 1 {
			t.Fatalf("the run that was not admitted was written %d times and stopped %d times, want 0 and 1", w, s)
		}
		if r := e.row(id); r.state != model.RecordingWaiting || r.reason != model.RecordingQuota || r.started != 0 || r.store != "" {
			t.Fatalf("after the failed admission: %+v", r)
		}
		// Room is made: it begins at the next attempt.
		e.engine.set(func(f *fakeEngine) { f.onBegin = nil })
		e.exec(`UPDATE recordings SET deleting = 1 WHERE public_id = ?`, old)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingRunning {
			t.Fatalf("with room in the quota: %+v", r)
		}
		// It runs: the quota never ends it, however far it is exceeded or lowered.
		e.exec(`UPDATE recordings SET bytes = ? WHERE public_id = ?`, int64(50)<<30, id)
		e.exec(`UPDATE recordings SET deleting = 0 WHERE public_id = ?`, old)
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if _, s := e.engine.run(t, 1).counts(); s != 0 || e.row(id).state != model.RecordingRunning {
			t.Fatalf("a running recording was ended over the quota: %+v", e.row(id))
		}
	})
}

// The quota is exact: one byte below it a recording begins, at it none. Two recordings of an
// account that begin while it is below both run (K32-T-38); the own value of an account wins over
// the default.
func TestPlannerQuotaLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{QuotaDefaultGb: intp(2)}); err != nil {
			t.Fatal(err)
		}
		for account, bytes := range map[int]int64{1: 2<<30 - 1, 2: 2 << 30} {
			e.insert(10+account, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
				map[string]any{"store_id": e.store, "bytes": bytes, "account_id": account, "profile_id": nil})
		}
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		q := e.programme(chTwo, "Sport", time.Now().Add(10*time.Minute), time.Hour)
		below1, below2 := e.order(pPrimary, chOne, p), e.order(pSecond, chTwo, q)
		at := e.order(pGuest, chOne, p)
		e.start()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if a, b := e.row(below1), e.row(below2); a.state != model.RecordingRunning || b.state != model.RecordingRunning {
			t.Fatalf("one byte below the quota: %s and %s, want both recording", a.state, b.state)
		}
		if r := e.row(at); r.state != model.RecordingWaiting || r.reason != model.RecordingQuota {
			t.Fatalf("exactly at the quota: %+v", r)
		}
		// An own value of the guest above its use: it begins.
		if _, err := e.svc.SetQuota(e.ctx, 2, intp(3)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if r := e.row(at); r.state != model.RecordingRunning {
			t.Fatalf("with an own quota of 3 GB: %+v", r)
		}
	})
}

// Stopping the server closes every run and leaves the state recording; the next start resumes
// (K32-T-25, last paragraph).
func TestPlannerStopKeepsTheState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		e.svc.Start(e.engine)
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		e.svc.Stop()
		e.svc.Stop()
		if _, s := e.engine.run(t, 0).counts(); s != 1 {
			t.Fatalf("the run was stopped %d times, want 1", s)
		}
		if r := e.row(id); r.state != model.RecordingRunning || r.ended != 0 {
			t.Fatalf("after the stop of the server: %+v", r)
		}
		// A profile that ends it now gets no false success: the recording keeps its state.
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err == nil || e.row(id).state != model.RecordingRunning {
			t.Fatalf("stop by a profile while the server stops: %v, state %s", err, e.row(id).state)
		}
		// A recording ordered while the planner is stopped stays as it is, and nothing begins.
		e.svc.SlotAvailable()
		time.Sleep(time.Minute)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 1 {
			t.Fatalf("%d begins after the stop, want 1", n)
		}
		// The next start of the server.
		next := New(e.db, e.svc.log, WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
			WithServerFolders(e.base+"/config", e.base+"/cache", e.base+"/cache/live-pause"))
		next.space = e.svc.space
		next.UseLive(e.live)
		next.Start(e.engine)
		t.Cleanup(next.Stop)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != 2 || !e.engine.run(t, 1).job.Resume || e.row(id).state != model.RecordingRunning {
			t.Fatalf("after the restart: %d begins, state %s", n, e.row(id).state)
		}
	})
}

// A profile cancels a planned and a waiting recording: the row goes («Abgebrochen» without data),
// and the planner never begins it. The stop of a recording that has ended changes nothing.
func TestPlannerCancelBeforeTheBegin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.engine.set(func(f *fakeEngine) { f.refuse = model.RecordingNoSlot })
		e.start()
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		q := e.programme(chTwo, "Sport", time.Now().Add(time.Minute), time.Hour)
		planned, waiting := e.order(pPrimary, chOne, p), e.order(pPrimary, chTwo, q)
		synctest.Wait()
		if r := e.row(waiting); r.state != model.RecordingWaiting {
			t.Fatalf("row %+v, want waiting", r)
		}
		for _, id := range []string{planned, waiting} {
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), id); err != nil {
				t.Fatal(err)
			}
			if e.row(id).found {
				t.Errorf("the cancelled recording %s is still there", id)
			}
		}
		synctest.Wait() // an attempt that ran beside the cancel has given its reception back
		e.engine.set(func(f *fakeEngine) { f.refuse = "" })
		begins, _ := e.engine.calls()
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		if n, _ := e.engine.calls(); n != begins {
			t.Fatalf("%d begins after the cancel, want %d", n, begins)
		}
		ended := e.insert(1, model.RecordingCompleted, time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour), nil)
		if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), ended); err != nil || e.row(ended).state != model.RecordingCompleted {
			t.Fatalf("stop of an ended recording: %v, state %s", err, e.row(ended).state)
		}
	})
}

// Windows are pairs of UTC instants (K32-T-22): over midnight and over the night of a clock
// change the planner begins and ends at the same instants as on any other day.
func TestPlannerWindowsOverMidnightAndClockChange(t *testing.T) {
	for _, start := range []time.Time{
		time.Date(2000, 1, 1, 23, 30, 0, 0, time.UTC),                         // over midnight
		time.Date(2000, 3, 26, 0, 30, 0, 0, time.UTC),                         // Europe changes to summer time at 01:00 UTC
		time.Date(2000, 10, 29, 0, 30, 0, 0, time.UTC),                        // and back at 01:00 UTC
		time.Date(2000, 10, 28, 22, 30, 0, 0, time.FixedZone("CEST", 2*3600)), // given in local time
	} {
		t.Run(start.Format(time.RFC3339), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newPlanEnv(t, false)
				p := e.programme(chOne, "Nachtfilm", start, 2*time.Hour)
				id := e.order(pPrimary, chOne, p)
				r := e.row(id)
				if r.windowStart != start.Add(-5*time.Minute).UnixMilli() || r.windowEnd != start.Add(125*time.Minute).UnixMilli() {
					t.Fatalf("window %d to %d", r.windowStart, r.windowEnd)
				}
				// The planner starts an hour before the window: months of its safety check prove nothing.
				time.Sleep(time.Until(start.Add(-65 * time.Minute)))
				e.start()
				time.Sleep(time.Hour - time.Millisecond)
				synctest.Wait()
				if e.row(id).state != model.RecordingPlanned {
					t.Fatalf("before the window: %s", e.row(id).state)
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if e.row(id).state != model.RecordingRunning {
					t.Fatalf("at the window: %s", e.row(id).state)
				}
				time.Sleep(130*time.Minute - time.Millisecond)
				synctest.Wait()
				if e.row(id).state != model.RecordingRunning {
					t.Fatalf("a millisecond before the end: %s", e.row(id).state)
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if r := e.row(id); r.state != model.RecordingCompleted || r.ended != start.Add(125*time.Minute).UnixMilli() {
					t.Fatalf("at the end: %+v", r)
				}
			})
		})
	}
}

// TestSandboxRecordingForeignNeverBegins (section 17.2, K32-S-17, K32-T-26 check 1): a planned and
// a waiting recording that were ordered in the other mode never begin. While their window is open
// their row is untouched; after it they are «Abgebrochen» without data, so the row goes. Both
// directions: production rows on a sandbox copy and sandbox rows in production.
func TestSandboxRecordingForeignNeverBegins(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			e := newPlanEnv(t, sandbox)
			foreign := 1
			if sandbox {
				foreign = 0
			}
			now := time.Now()
			planned := e.insert(1, model.RecordingPlanned, now.Add(time.Minute), now.Add(time.Hour), map[string]any{"sandbox_origin": foreign})
			waiting := e.insert(2, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour),
				map[string]any{"sandbox_origin": foreign, "channel_id": chTwo})
			past := e.insert(3, model.RecordingPlanned, now.Add(-2*time.Hour), now.Add(-time.Hour),
				map[string]any{"sandbox_origin": foreign, "channel_id": chTwo})
			own := e.insert(4, model.RecordingPlanned, now.Add(time.Minute), now.Add(time.Hour), map[string]any{"sandbox_origin": 1 - foreign})
			e.start()
			synctest.Wait()
			if e.row(past).found {
				t.Error("a foreign recording whose window has passed is still there")
			}
			time.Sleep(59 * time.Minute)
			e.svc.SlotAvailable()
			synctest.Wait()
			for _, id := range []string{planned, waiting} {
				if r := e.row(id); !r.found || r.updatedAt != 1 || r.started != 0 || r.store != "" {
					t.Errorf("a foreign recording was touched in its open window: %+v", r)
				}
			}
			if n, s := e.engine.calls(); n != 1 || s != 0 || e.engine.run(t, 0).job.RecordingID != own {
				t.Fatalf("%d begins and %d settles, want one begin: the recording of this mode", n, s)
			}
			// A profile cannot change it either: 409 sandbox.
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), planned); !errors.Is(err, model.ErrSandbox) {
				t.Errorf("stop of a foreign recording: %v, want ErrSandbox", err)
			}
			rec, err := e.svc.Recording(e.ctx, nil, session(pPrimary), planned)
			if err != nil || !rec.NotRunHere {
				t.Errorf("the hint of a foreign recording: %+v, %v", rec, err)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			if e.row(planned).found || e.row(waiting).found {
				t.Error("a foreign recording is still there after its window")
			}
			if n, s := e.engine.calls(); n != 1 || s != 0 {
				t.Fatalf("%d begins and %d settles after the windows, want one begin", n, s)
			}
		})
	}
}

// TestSandboxRecordingForeignNeverResumes (section 17.2, K32-T-25): a recording of the other mode
// that the copy holds as running is never resumed, and the engine is never asked about its file,
// not at the start of the server and not later. While its window is open the row is untouched;
// after it the recording is «Abgebrochen» with data, reason sandbox, in the database only.
func TestSandboxRecordingForeignNeverResumes(t *testing.T) {
	for _, sandbox := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			e := newPlanEnv(t, sandbox)
			foreign := 1
			if sandbox {
				foreign = 0
			}
			time.Sleep(24 * time.Hour)
			now := time.Now()
			open := e.insert(1, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour),
				map[string]any{"sandbox_origin": foreign, "bytes": 1000, "rel_path": "accounts/KEY/REC"})
			over := e.insert(2, model.RecordingRunning, now.Add(-3*time.Hour), now.Add(-time.Hour),
				map[string]any{"sandbox_origin": foreign, "channel_id": chTwo, "bytes": 2000})
			e.start()
			synctest.Wait()
			if r := e.row(open); r.state != model.RecordingRunning || r.updatedAt != 1 {
				t.Errorf("a foreign running recording was touched in its open window: %+v", r)
			}
			if r := e.row(over); r.state != model.RecordingCancelled || r.reason != model.RecordingSandbox || r.bytes != 2000 ||
				r.ended != now.UnixMilli() {
				t.Errorf("a foreign running recording after its window: %+v", r)
			}
			if err := e.svc.StopRecording(e.ctx, nil, session(pPrimary), open); !errors.Is(err, model.ErrSandbox) {
				t.Errorf("stop of a foreign running recording: %v, want ErrSandbox", err)
			}
			time.Sleep(30 * time.Minute)
			e.svc.SlotAvailable()
			synctest.Wait()
			if r := e.row(open); r.state != model.RecordingRunning || r.updatedAt != 1 {
				t.Errorf("a foreign running recording was touched later in its window: %+v", r)
			}
			time.Sleep(30 * time.Minute)
			synctest.Wait()
			if r := e.row(open); r.state != model.RecordingCancelled || r.reason != model.RecordingSandbox || r.bytes != 1000 ||
				r.rel != "accounts/KEY/REC" {
				t.Errorf("a foreign running recording at the end of its window: %+v", r)
			}
			if n, s := e.engine.calls(); n != 0 || s != 0 {
				t.Fatalf("the engine was asked %d times to begin and %d times to settle, want never", n, s)
			}
		})
	}
}

// Two admissions of two recordings of one account at the same moment (K32-T-39): they are checked
// one after the other on the one write connection, the result does not depend on the order of the
// goroutines and there is never a half state. Below the quota both begin (K32-T-38, no
// reservation); at the quota none does, and neither row changes.
func TestPlannerConcurrentAdmissions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
		old := e.insert(9, model.RecordingCompleted, time.Now().Add(-48*time.Hour), time.Now().Add(-47*time.Hour),
			map[string]any{"store_id": e.store, "bytes": int64(1)<<30 - 1})
		admitBoth := func(a, b string) [2]bool {
			t.Helper()
			var out [2]bool
			var wg sync.WaitGroup
			for i, id := range []string{a, b} {
				wg.Go(func() {
					admitted, _, err := e.svc.admit(t.Context(), e.row(id).id, 1, e.store)
					if err != nil {
						t.Error(err)
					}
					out[i] = admitted
				})
			}
			wg.Wait()
			return out
		}
		now := time.Now()
		a := e.insert(1, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), nil)
		b := e.insert(2, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"channel_id": chTwo})
		if got := admitBoth(a, b); got != [2]bool{true, true} {
			t.Fatalf("one byte below the quota: admitted %v, want both", got)
		}
		for _, id := range []string{a, b} {
			if r := e.row(id); r.state != model.RecordingRunning || r.store != e.store || r.started != now.UnixMilli() {
				t.Fatalf("admitted row %+v", r)
			}
		}
		e.exec(`UPDATE recordings SET bytes = bytes + 1 WHERE public_id = ?`, old)
		c := e.insert(3, model.RecordingPlanned, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"channel_id": chHome})
		d := e.insert(4, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour),
			map[string]any{"programme_start": now.Add(4 * time.Minute).UnixMilli()})
		if got := admitBoth(c, d); got != [2]bool{false, false} {
			t.Fatalf("at the quota: admitted %v, want none", got)
		}
		if r := e.row(c); r.state != model.RecordingPlanned || r.started != 0 || r.store != "" {
			t.Fatalf("refused row %+v", r)
		}
		if r := e.row(d); r.state != model.RecordingWaiting || r.started != 0 || r.store != "" {
			t.Fatalf("refused row %+v", r)
		}
	})
}

// concept 32 section 18, DVR-012: «Beim Start des Servers endet keine Aufnahme mit channel_gone,
// bevor die Sender geladen sind» (section 5.4: «Sender nicht gefunden» is final only once the TV
// service loaded its channels). The planner starts while the TV service has not loaded them and
// knows no channel: a planned recording whose window opened and a running one (resumed after the
// restart) keep their state, and nothing begins. Once the channels are loaded the planned one
// begins and the running one resumes; those of a channel that is gone after the load end with
// channel_gone.
func TestPlannerWaitsUntilTheChannelsAreLoaded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		planned := e.order(pPrimary, chOne, e.programme(chOne, "Tatort", now.Add(10*time.Minute), time.Hour))
		running := e.insert(1, model.RecordingRunning, now.Add(-10*time.Minute), now.Add(time.Hour), nil)
		gonePlanned := e.insert(2, model.RecordingPlanned, now.Add(5*time.Minute), now.Add(time.Hour),
			map[string]any{"channel_id": chTwo, "channel_name": "Zwei"})
		goneRunning := e.insert(3, model.RecordingRunning, now.Add(-10*time.Minute), now.Add(time.Hour),
			map[string]any{"channel_id": chTwo, "channel_name": "Zwei"})
		e.live.setLoaded(false)
		e.start()
		time.Sleep(15 * time.Minute) // the windows of the planned ones opened 5 and 10 minutes ago
		synctest.Wait()
		for id, state := range map[string]string{planned: model.RecordingPlanned, running: model.RecordingRunning,
			gonePlanned: model.RecordingPlanned, goneRunning: model.RecordingRunning} {
			if r := e.row(id); r.state != state || r.reason != "" || r.ended != 0 {
				t.Errorf("before the channels are loaded: %+v, want %s", r, state)
			}
		}
		if begins, settles := e.engine.calls(); begins != 0 || settles != 0 {
			t.Fatalf("before the channels are loaded: %d begins, %d settles; want none", begins, settles)
		}
		// The TV service loads its channels; channel 2 is not among them any more.
		e.live.mu.Lock()
		delete(e.live.channels, chTwo)
		e.live.mu.Unlock()
		e.live.setLoaded(true)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if r := e.row(planned); r.state != model.RecordingRunning {
			t.Errorf("the planned one after the load: %+v, want recording", r)
		}
		if r := e.row(running); r.state != model.RecordingRunning {
			t.Errorf("the running one after the load: %+v, want recording", r)
		}
		if n, _ := e.engine.calls(); n != 2 || e.engine.run(t, 0).job.Resume == e.engine.run(t, 1).job.Resume {
			t.Fatalf("%d begins after the load, want a begin and a resume", n)
		}
		for _, id := range []string{gonePlanned, goneRunning} {
			if r := e.row(id); r.state != model.RecordingFailed || r.reason != model.RecordingChannelGone {
				t.Errorf("on the channel gone after the load: %+v, want failed with channel_gone", r)
			}
		}
	})
}
