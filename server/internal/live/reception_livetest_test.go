//go:build livetest

package live

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// TestReceptionPermanentSim is the CI part of AK-L-005 against the simulator: three permanent
// channels run without any session; the simulator cuts channel 1 once, it connects again after the
// first step of the ladder; every other channel keeps its one connection.
func TestReceptionPermanentSim(t *testing.T) {
	e := newEnv(t, speed, rcpWith(rcpPermanent(1, 2, 3), speed))
	for i, n := range []string{"a", "b", "c"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	eventually(t, 10*time.Second, "three permanent channels run", func() bool {
		for id := int64(1); id <= 3; id++ {
			if !slices.Equal(e.rcpReasons(id), []string{ReasonPermanent}) {
				return false
			}
		}
		return true
	})
	if n := e.sim.Drop("a"); n != 1 {
		t.Fatalf("dropped %d connections", n)
	}
	eventually(t, 5*time.Second, "channel 1 connects again", func() bool {
		return len(e.attemptsOf(1)) == 2 && e.rcpReasons(1) != nil
	})
	at := e.attemptsOf(1)
	if g, step := at[1].Sub(at[0]), e.svc.k.ladder[0]; g < step {
		t.Fatalf("reconnect after %v, before the first step %v", g, step)
	}
	time.Sleep(60 * time.Second / speed) // «60 s (CI)»
	for id := int64(1); id <= 3; id++ {
		want := 1
		if id == 1 {
			want = 2
		}
		if n := len(e.attemptsOf(id)); n != want || e.rcpReasons(id) == nil {
			t.Fatalf("channel %d: %d connections, running %v", id, n, e.rcpReasons(id))
		}
	}
}

// TestReceptionYieldsOnOneConnection (review of stage 3, H1): a permanent channel gives the one
// connection of its source to a viewer (pattern A) and is deferred. While the viewer watches it
// never tries the source again, however much room the server has; it comes back by itself once the
// connection was free for 60 s.
func TestReceptionYieldsOnOneConnection(t *testing.T) {
	e := newEnv(t, speed, rcpWith(rcpPermanent(1), speed))
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 1})
	for i, n := range []string{"a", "b"} {
		e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	}
	eventually(t, 10*time.Second, "the permanent channel runs", func() bool { return e.rcpReasons(1) != nil })
	h := e.acquire(2, "s2")
	if d := e.rcpDeferral(1); d == nil || d.Cause != DeferSourceRejected {
		t.Fatalf("deferral %+v, want the source as cause (04 5.3)", d)
	}
	attempts, rejected := len(e.attemptsOf(1)), e.sim.AccessStats("acc").Rejected
	// What must not happen within the time of three restart criteria has no condition to wait for.
	time.Sleep(3 * e.svc.rcp.k.resumeFit)
	if n, r := len(e.attemptsOf(1)), e.sim.AccessStats("acc").Rejected; n != attempts || r != rejected {
		t.Fatalf("%d attempts and %d refusals while the viewer watches", n-attempts, r-rejected)
	}
	if h.Err() != nil {
		t.Fatalf("the viewer was ended: %v", h.Err())
	}
	h.Release(EndOther)
	eventually(t, 10*time.Second, "the permanent channel comes back", func() bool {
		return e.rcpReasons(1) != nil && e.rcpDeferral(1) == nil
	})
}

// TestReceptionSingleStreamYields is the single-stream part of AK-L-359 (pattern B, a provider
// that cuts the older connection): a permanent channel without a consumer gives the one
// connection to a viewer of another channel of the same access and is deferred (source
// rejected); the viewer watches on; once no other connection was open for 60 s it comes back by
// itself.
func TestReceptionSingleStreamYields(t *testing.T) {
	e := newEnv(t, speed, rcpWith(rcpPermanent(1), speed))
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.DropOlder, Max: 1})
	for i, n := range []string{"a", "b"} {
		e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	}
	eventually(t, 10*time.Second, "the permanent channel runs", func() bool { return e.rcpReasons(1) != nil })
	h := e.acquire(2, "s2")
	eventually(t, 5*time.Second, "deferred", func() bool {
		d := e.rcpDeferral(1)
		return d != nil && d.Cause == DeferSourceRejected
	})
	readSome(t, h, 200_000)
	if h.Err() != nil {
		t.Fatalf("the viewer was ended: %v", h.Err())
	}
	if rt := e.runtime(1); rt == nil || rt.SingleUntil.IsZero() {
		t.Fatalf("no single-stream operation: %+v", rt)
	}
	h.Release(EndOther)
	start := time.Now()
	eventually(t, 10*time.Second, "the permanent channel comes back", func() bool { return e.rcpReasons(1) != nil })
	if d := time.Since(start); d < e.svc.rcp.k.resumeFit {
		t.Fatalf("back after %v, before %v", d, e.svc.rcp.k.resumeFit)
	}
	if e.rcpDeferral(1) != nil {
		t.Fatal("deferral stays")
	}
}
