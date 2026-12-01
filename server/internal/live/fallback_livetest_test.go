//go:build livetest

package live

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestFallbackBreak is AK-L-024 (a) and the CI part of AK-L-102: the source of rank 1 breaks off
// while a viewer watches; the stream goes on with the source of rank 2 after the first step of the
// ladder, in the same stream (one connection at a time, the viewer keeps his hold), and the pause of
// the picture stays within the time of AK-L-024 plus a GOP.
func TestFallbackBreak(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	gaps := monGaps(t, h)
	_ = e.sim.SetFault("a", livetest.Fault{Status: 503}) // a stays away
	cut := time.Now()
	if n := e.sim.Drop("a"); n != 1 {
		t.Fatalf("dropped %d", n)
	}
	eventually(t, 5*time.Second, "running on rank 2", func() bool { return e.rank(1) == 2 && e.state(1) == StateRunning })
	took := time.Since(cut)
	readSome(t, h, 100_000)
	limit := 3*time.Second/speed + 300*time.Millisecond // «erstes Bild von B ≤ 3 s»
	if took > limit {
		t.Fatalf("on the fallback after %v, want ≤ %v", took, limit)
	}
	if gap, max := gaps(cut), limit+time.Second/speed; gap > max {
		t.Fatalf("picture paused %v, want ≤ %v", gap, max)
	}
	if h.Err() != nil || h.SourceSwitches() != 1 || !h.OnFallback() {
		t.Fatalf("hold %v, switches %d, on fallback %v", h.Err(), h.SourceSwitches(), h.OnFallback())
	}
	if _, ok := obs.first(1, EventQuarantine, ""); !ok {
		t.Fatal("no quarantine of rank 1")
	}
	obs.wait(t, time.Second, 1, EventSourceSwitched, switchFallback)
	if a, b := e.sim.Stats("/ts/a"), e.sim.Stats("/ts/b"); a.Requests != 1 || a.Closed != 1 || b.Requests != 1 || b.Open != 1 {
		t.Fatalf("simulator a %+v, b %+v", a, b)
	}
	if p := e.peak[1]; p != 1 {
		t.Fatalf("%d receivers of the channel at once", p)
	}
}

// TestFallbackRejected is AK-L-024 (c): the source of rank 1 answers 403; the stream starts on
// rank 2 without a second open connection.
func TestFallbackRejected(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	_ = e.sim.SetFault("a", livetest.Fault{Status: 403})
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	if e.rank(1) != 2 || h.SourceSwitches() != 1 {
		t.Fatalf("rank %d, switches %d", e.rank(1), h.SourceSwitches())
	}
	if a, b := e.sim.Stats("/ts/a"), e.sim.Stats("/ts/b"); a.Rejected != 1 || a.Requests != 1 || b.Requests != 1 || b.MaxOpen != 1 {
		t.Fatalf("simulator a %+v, b %+v", a, b)
	}
	if p := e.peak[1]; p != 1 {
		t.Fatalf("%d receivers of the channel at once", p)
	}
}

// TestFallbackFrozen is AK-L-024 (b) and AK-L-094 (b): bytes flow, the clock stands; the stall is
// found after the stall limit (10 s) and the stream goes on with rank 2 (13 s at the latest).
func TestFallbackFrozen(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	// The clock stands from its last advance on, and that came with data that arrived before the
	// fault (the stall limit counts from it, hub.Stats.ClockAdvance); the lower bound counts from
	// the last advance before the fault, the upper one from the fault.
	advanced := e.svc.streamOf(1).hub.Stats().ClockAdvance
	if advanced.IsZero() {
		t.Fatal("the clock never advanced")
	}
	start := time.Now()
	_ = e.sim.SetFault("a", livetest.Fault{Freeze: true})
	ev := obs.wait(t, 5*time.Second, 1, EventFrozen, "clock")
	stall := e.svc.k.stall
	if d, early := ev.at.Sub(start), ev.at.Sub(advanced); early < stall || d > stall+500*time.Millisecond {
		t.Fatalf("stall found after %v (%v after the clock last advanced), want %v (+ 0.5 s)", d, early, stall)
	}
	eventually(t, 5*time.Second, "running on rank 2", func() bool { return e.rank(1) == 2 && e.state(1) == StateRunning })
	if d, max := time.Since(start), 13*time.Second/speed+500*time.Millisecond; d > max {
		t.Fatalf("on the fallback after %v, want ≤ %v", d, max)
	}
	readSome(t, h, 100_000)
	if h.Err() != nil {
		t.Fatalf("hold ended: %v", h.Err())
	}
}

// TestFallbackReturn is AK-L-024 (d): with a viewer the stream never goes back to rank 1 by itself;
// without one (a permanent hold stays) it goes back after returnAfter (10 min, here 1 s), outside
// the quarantine.
func TestFallbackReturn(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, func(k *monKnobs) { k.returnAfter = time.Second }))
	e.monTwo(1, "a", "b", 1, 2)
	perm, err := e.svc.acquireKind(t.Context(), 1, holdPermanent, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer perm.Release(EndOther)
	v := e.acquire(1, "s1")
	_ = e.sim.SetFault("a", livetest.Fault{Status: 503})
	e.sim.Drop("a")
	sw := obs.wait(t, 5*time.Second, 1, EventSourceSwitched, switchFallback)
	_ = e.sim.SetFault("a", livetest.Fault{})
	back := e.svc.k.mon.returnAfter
	time.Sleep(2 * max(back, e.svc.k.mon.quarantine[0]))
	if e.rank(1) != 2 || obs.count(1, EventSourceSwitched) != 1 {
		t.Fatalf("with a viewer: rank %d, %d switches", e.rank(1), obs.count(1, EventSourceSwitched))
	}
	v.Release(EndOther)
	ret := obs.wait(t, 5*time.Second, 1, EventSourceSwitched, switchReturn)
	if d := ret.at.Sub(sw.at); d < back {
		t.Fatalf("back after %v, before %v", d, back)
	}
	eventually(t, 5*time.Second, "running on rank 1", func() bool { return e.rank(1) == 1 && e.state(1) == StateRunning })
	if perm.Err() != nil {
		t.Fatalf("permanent hold ended: %v", perm.Err())
	}
}

// TestFallbackCommand is switchLiveIngestSource (LA-12): the next entry in rank, round to the first
// one; 409 no_other_source with one entry or with the other one in quarantine; 404 without a
// receiver.
func TestFallbackCommand(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	e.channel(2, "c", 3, burst, time.Second)
	e.channel(3, "d", 4, burst, time.Second)
	h := e.acquire(1, "s1")
	ctx := t.Context()
	if err := e.svc.SwitchIngestSource(ctx, 1); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "on rank 2", func() bool { return e.rank(1) == 2 && e.state(1) == StateRunning })
	if err := e.svc.SwitchIngestSource(ctx, 1); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "back on rank 1", func() bool { return e.rank(1) == 1 && e.state(1) == StateRunning })
	if n := obs.count(1, EventSourceSwitched); n != 2 || h.Err() != nil {
		t.Fatalf("%d switches, hold %v", n, h.Err())
	}
	if _, ok := obs.first(1, EventSourceSwitched, switchAdmin); !ok {
		t.Fatal("no switch by command")
	}
	// rank 2 fails: it is in quarantine, and the command has nowhere to go.
	_ = e.sim.SetFault("b", livetest.Fault{Status: 503})
	if err := e.svc.SwitchIngestSource(ctx, 1); err != nil {
		t.Fatal(err)
	}
	obs.wait(t, 5*time.Second, 1, EventQuarantine, "")
	eventually(t, 5*time.Second, "back on rank 1", func() bool { return e.rank(1) == 1 && e.state(1) == StateRunning })
	var ce *model.LiveConflictError
	if err := e.svc.SwitchIngestSource(ctx, 1); !errors.As(err, &ce) || ce.Reason != model.LiveConflictNoOtherSource {
		t.Fatalf("rank 2 in quarantine: %v", err)
	}
	e.acquire(2, "s2")
	if err := e.svc.SwitchIngestSource(ctx, 2); !errors.As(err, &ce) || ce.Reason != model.LiveConflictNoOtherSource {
		t.Fatalf("one entry: %v", err)
	}
	if err := e.svc.SwitchIngestSource(ctx, 3); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("no receiver: %v", err)
	}
}
