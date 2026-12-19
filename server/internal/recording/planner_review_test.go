package recording

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The findings of the review of package 3b part 1 in the planner.

// given back unwritten, and the recording does not run.
func TestPlannerAdmissionAfterAFolderChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		p := e.programme(chOne, "Tatort", time.Now().Add(10*time.Minute), time.Hour)
		id := e.order(pPrimary, chOne, p)
		before := e.store
		e.engine.set(func(f *fakeEngine) {
			f.onBegin = func(Job) {
				e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.store'`, newKey(e.t))
				f.onBegin = nil
			}
		})
		e.start()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if w, s := e.engine.run(t, 0).counts(); w != 0 || s != 1 {
			t.Fatalf("the run of the old store was written %d times and stopped %d times, want 0 and 1", w, s)
		}
		if r := e.row(id); r.state == model.RecordingRunning || r.store == before || r.started != 0 {
			t.Fatalf("after the folder change: %+v", r)
		}
	})
}

// synctest bubble go idle.
func TestPlannerStopWaitsForABeginUnderWay(t *testing.T) {
	e := newPlanEnv(t, false)
	e.svc.Start(e.engine)
	// The planner takes s.begin in its rounds too: the first one (without a recording) ends first,
	// so the loop waits for its alarm and the begin below is one of an order.
	time.Sleep(200 * time.Millisecond)
	e.svc.begin.Lock() // a begin under way
	stopped := make(chan struct{})
	go func() {
		e.svc.Stop()
		close(stopped)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for engine, _ := e.svc.planner(); engine != nil && time.Now().Before(deadline); engine, _ = e.svc.planner() {
		time.Sleep(time.Millisecond)
	}
	if engine, _ := e.svc.planner(); engine != nil {
		t.Fatal("the planner still begins while it stops")
	}
	select {
	case <-stopped:
		t.Fatal("Stop returned while a begin was under way")
	case <-time.After(100 * time.Millisecond):
	}
	e.svc.begin.Unlock()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return after the begin")
	}
}

// opened.
func TestPlannerResumeChecksTheRightAndTheChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		noRight := e.insert(1, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour),
			map[string]any{"account_id": 2, "profile_id": pGuest})
		gone := e.insert(2, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Hour), map[string]any{"channel_id": chTwo})
		e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = 2`)
		e.live.setChannel(chTwo, live.RecordingChannel{Name: "Zwei"})
		e.engine.set(func(f *fakeEngine) { f.settle = Result{Data: true, Missing: 30 * time.Minute} })
		e.start()
		synctest.Wait()
		if r := e.row(noRight); r.state != model.RecordingIncomplete || r.reason != model.RecordingNoRight {
			t.Errorf("resume without the TV right: %+v", r)
		}
		if r := e.row(gone); r.state != model.RecordingIncomplete || r.reason != model.RecordingChannelGone {
			t.Errorf("resume of a switched-off channel: %+v", r)
		}
		if n, s := e.engine.calls(); n != 0 || s != 2 {
			t.Errorf("%d begins and %d settles, want 0 and 2", n, s)
		}
	})
}

// signal, and at the end of its window it is settled after K32-T-21 (C-4).
func TestPlannerResumeWithoutASlotEndsWithItsWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		time.Sleep(24 * time.Hour)
		now := time.Now()
		id := e.insert(1, model.RecordingRunning, now.Add(-time.Hour), now.Add(time.Minute), nil)
		e.engine.set(func(f *fakeEngine) {
			f.refuse = model.RecordingNoSlot
			f.settle = Result{Data: true, Missing: 20 * time.Minute, Seams: 1}
		})
		e.start()
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		e.svc.SlotAvailable()
		synctest.Wait()
		if n, s := e.engine.calls(); n != 5 || s != 0 || e.row(id).state != model.RecordingRunning {
			t.Fatalf("%d begins and %d settles, state %s; want 5 attempts (start, three of 10 s, the signal)", n, s, e.row(id).state)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if r := e.row(id); r.state != model.RecordingIncomplete || r.reason != model.RecordingGap || r.ended != now.Add(time.Minute).UnixMilli() {
			t.Fatalf("at the end of the window: %+v, want incomplete gap", r)
		}
		if _, s := e.engine.calls(); s != 1 {
			t.Fatalf("%d settles, want 1", s)
		}
	})
}
