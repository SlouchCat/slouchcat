package live

import (
	"errors"
	"testing"
	"time"
)

// TestDeferredBehindDurableBlocksNothing (second review of stage 3, finding 4; 04 5.3): a channel
// deferred because its source gave no connection waits until no other connection is open there. While
// another durable channel keeps one open, that never comes, so it keeps no preload, «automatisch» or
// check of the source away. Once that channel is gone it does again (M3), until it is back itself.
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
	for _, kind := range []holdKind{holdPreload, holdAutomatic, holdCheck} {
		h, err := e.s.acquireKind(t.Context(), 3, kind, "p")
		if err != nil {
			t.Fatalf("%s after 48 h: %v", kind, err)
		}
		h.Release(EndOther)
		e.gone(3)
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
