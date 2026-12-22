package recording

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// markDeletingAll puts n stored recordings on the delete list without a pass and returns their
// folders.
func (e *planEnv) markDeletingAll(n int) []string {
	e.t.Helper()
	var dirs []string
	for i := 1; i <= n; i++ {
		id, dir := e.stored(i, pPrimary, 188, nil)
		ok, err := e.svc.markDeleting(e.ctx, e.row(id).id)
		if err != nil || !ok {
			e.t.Fatalf("mark %s: %v, %v", id, ok, err)
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

// Stop ends a pass of the delete list (W-2 of the review of package 4c): after Stop no entry is
// begun, the pass does not start again, and nothing of the entries is deleted any more.
func TestStopEndsThePassOfTheDeleteList(t *testing.T) {
	e := newPlanEnv(t, false)
	dirs := e.markDeletingAll(3)
	entered, release := make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	calls := 0
	e.svc.sweepEntryHook = func() {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			close(entered)
			<-release
		}
	}
	e.svc.kickSweep()
	<-entered
	e.svc.kickSweep() // a kick under way: one more pass, which Stop must not begin
	stopped := make(chan struct{})
	go func() {
		e.svc.Stop()
		close(stopped)
	}()
	for !e.svc.sweepStopped() {
		time.Sleep(time.Millisecond)
	}
	close(release)
	<-stopped
	e.svc.sweeps.Wait()
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Errorf("%d entries begun, want only the one under way at Stop", calls)
	}
	for _, d := range dirs {
		if gone(t, d) {
			t.Errorf("%s deleted after Stop", d)
		}
	}
	if n := e.count(`SELECT count(*) FROM recording_deletions`); n != 3 {
		t.Errorf("%d entries on the list, want 3", n)
	}
}

// Stop has one deadline (W-1 of the review of package 4c): with a pass of the delete list that
// hangs, the first call waits at most shutdownWait in all, and a second call (main stops on shutdown
// and when it returns) only for the rest of it.
func TestStopHasOneDeadlineForTheDeleteList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPlanEnv(t, false)
		e.markDeletingAll(1)
		entered, release := make(chan struct{}), make(chan struct{})
		e.svc.sweepEntryHook = func() {
			close(entered)
			<-release // a pass that hangs (a disk that does not answer)
		}
		e.svc.Start(e.engine)
		e.svc.kickSweep()
		<-entered
		begin := time.Now()
		e.svc.Stop()
		e.svc.Stop()
		if took := time.Since(begin); took > shutdownWait {
			t.Errorf("two Stops took %v, want at most %v", took, shutdownWait)
		}
		close(release)
		e.svc.sweeps.Wait()
	})
}
