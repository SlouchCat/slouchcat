package live

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// TestDeferredBehindDurableBlocksNothing (second review of stage 3, finding 4; 04 5.3): a channel
// deferred because its source gave no connection waits until no other connection is open there. While
// another durable channel keeps one open, that never comes, so it keeps no preload and no «automatisch»
// of the source away (one rule for both, holdKind.precautionary). Once that channel is gone it does
// again (M3), until it is back itself. A check is refused beside channel 1 all the same, for another
// reason: the source is received (N8). The test does not tell the two reasons apart.
func TestDeferredBehindDurableBlocksNothing(t *testing.T) {
	e := rcpNew(t, 4, 8)
	for id := int64(1); id <= 4; id++ {
		e.res.chans[id].entries[0].SourceID = 1
	}
	e.rcpFill(1)
	e.store.strategy(2, StrategyPermanent, 0)
	e.s.mu.Lock()
	e.s.rcp.deferLocked(2, holdPermanent, DeferSourceRejected, 1, 0, e.now())
	e.s.mu.Unlock()
	e.s.Reconcile(nil)
	start := e.now()
	for e.now().Sub(start) < 48*time.Hour {
		e.tick(time.Minute)
	}
	if d := e.deferral(2); d == nil || d.Attempts != 0 {
		t.Fatalf("channel 2 beside channel 1: deferral %+v", d)
	}
	for _, kind := range []holdKind{holdPreload, holdAutomatic} {
		h, err := e.s.acquireKind(t.Context(), 3, kind, "p")
		if err != nil {
			t.Fatalf("%s after 48 h: %v", kind, err)
		}
		h.Release(EndOther)
		e.gone(3)
	}
	// A check stays away from the source while channel 1 receives from it (AK-L-092, third review of
	// stage 3, N8). That refusal is the same error as the one of a deferral, so this line does not show
	// that the deferral keeps the check away; it shows only that no check starts here.
	if _, err := e.s.acquireKind(t.Context(), 3, holdCheck, "p"); !errors.Is(err, ErrPrecautionRefused) {
		t.Fatalf("a check beside channel 1 on its source: %v", err)
	}
	e.store.strategy(1, StrategyOnDemand, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	e.gone(1)
	if _, err := e.s.acquireKind(t.Context(), 3, holdPreload, "p"); !errors.Is(err, ErrPrecautionRefused) {
		t.Fatalf("a preload while channel 2 waits for its source: %v", err)
	}
	e.ticks(62)
	e.settle()
	if e.deferral(2) != nil || e.running()[2] == nil {
		t.Fatalf("channel 2 did not come back: %v, %+v", e.running(), e.deferral(2))
	}
}

// TestDisplacedRestartIsReported (second review of stage 3, finding 9; E-28-32 (A), 04 5.3 rule 3):
// a deferred channel whose restarts give way to viewers again and again before they run was never
// received in between. It has been deferred since the first time, keeps its number of failed
// restarts, is logged as deferred again (not as a failed restart), and is reported after 10 minutes.
// A restart that ran ends the deferral: giving way after that is a new one.
func TestDisplacedRestartIsReported(t *testing.T) {
	e := rcpNew(t, 3, 1)
	e.rcpFill(1)
	v := e.viewer(2, "v")
	e.gone(1)
	first := e.deferral(1)
	if first == nil {
		t.Fatal("channel 1 is not deferred")
	}
	e.s.mu.Lock()
	e.s.rcp.deferred[1].Attempts = 2
	e.s.mu.Unlock()
	e.setMode(1, "wait")
	displaced := 0
	for e.now().Sub(first.Since) < 13*time.Minute {
		v.Release(EndOther)
		e.gone(2)
		for range 70 {
			e.tick(time.Second)
			if e.running()[1] != nil {
				displaced++
				break
			}
		}
		v = e.viewer(2, "v")
		e.gone(1)
		d := e.deferral(1)
		if d == nil || !d.Since.Equal(first.Since) || d.Attempts != 2 || d.Cause != DeferYielded {
			t.Fatalf("after %d restarts that gave way: %+v, want since %v and 2 failed restarts", displaced, d, first.Since)
		}
	}
	// The log calls it what it is: the channel gave way again, no restart failed (third review of
	// stage 3, N4).
	e.s.mu.Lock()
	_, failed := e.s.ev.last[eventKey{channel: 1, kind: EventResumeFailed}]
	again := e.s.ev.last[eventKey{channel: 1, kind: EventDeferred}]
	e.s.mu.Unlock()
	if failed || !again.After(first.Since) {
		t.Fatalf("events: resume_failed %v, last deferred %v, want no failed restart and a deferral after %v", failed, again, first.Since)
	}
	e.tick(time.Second)
	e.alerts.mu.Lock()
	reports := slices.Clone(e.alerts.deferred)
	e.alerts.mu.Unlock()
	if displaced < 5 || !slices.Equal(reports, []int64{1}) {
		t.Fatalf("%d restarts gave way, reports %v, want one of channel 1", displaced, reports)
	}

	e.setMode(1, "")
	v.Release(EndOther)
	e.gone(2)
	for range 70 {
		e.tick(time.Second)
		if e.running()[1] != nil {
			break
		}
	}
	e.settle()
	v = e.viewer(2, "v") // before the next tick notes that channel 1 runs
	e.gone(1)
	if d := e.deferral(1); d == nil || d.Since.Equal(first.Since) || d.Attempts != 0 {
		t.Fatalf("after a restart that ran: %+v, want a new deferral", d)
	}
	v.Release(EndOther)
}
