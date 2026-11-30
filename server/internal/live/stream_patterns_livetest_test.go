//go:build livetest

package live

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Every test of this file runs in parallel with the others: each has its own simulator, service and
// knobs, and most of its time is waiting for scaled thresholds, not CPU (internal/live took 420 of the
// 600 s Go allows a package in the livetest run). The checks for leaked goroutines stay in serial
// tests (stream_livetest_test.go, preload_livetest_test.go), which never run beside these.

// gaps returns the distances between the attempts from index from on.
func gaps(ts []time.Time, from int) []time.Duration {
	var out []time.Duration
	for i := from + 1; i < len(ts); i++ {
		out = append(out, ts[i].Sub(ts[i-1]))
	}
	return out
}

// TestLadder is AK-L-093 for a stream that only viewers hold: after a break the reconnects follow
// the ladder 1, 2, 5, 10, 20 s (scaled), never a loop without a wait, and after the last step the
// stream ends with an error code.
func TestLadder(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	h := e.acquire(1, "s1")
	if err := e.sim.SetFault("a", livetest.Fault{Abort: true}); err != nil {
		t.Fatal(err)
	}
	e.sim.Drop("a")
	if c := waitHoldEnd(t, h, 10*time.Second); c != CodeUnreachable {
		t.Fatalf("code %q, want %q", c, CodeUnreachable)
	}
	at := e.attemptsOf(1)
	// attempt 0 is the start, attempt 1 the first after the break
	if len(at) != 1+len(e.svc.k.ladder) {
		t.Fatalf("attempts %d, want %d (no loop)", len(at), 1+len(e.svc.k.ladder))
	}
	for i, g := range gaps(at, 1) {
		want := e.svc.k.ladder[i+1]
		if g < want-want/10 || g > want+150*time.Millisecond {
			t.Fatalf("wait before attempt %d: %v, want %v", i+3, g, want)
		}
	}
	e.idle(2 * time.Second)
}

// TestLadderResetsAfterHealthyRun: a connection that ran 60 s without a break starts the ladder
// again, so every break after a healthy run waits only the first step (AK-L-093 last part).
func TestLadderResetsAfterHealthyRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	if err := e.sim.SetFault("a", livetest.Fault{CutAfter: 70 * time.Second}); err != nil {
		t.Fatal(err)
	}
	h := e.acquire(1, "s1")
	eventually(t, 20*time.Second, "three breaks", func() bool { return len(e.attemptsOf(1)) >= 4 })
	if h.Err() != nil {
		t.Fatalf("hold ended: %v", h.Err())
	}
	h.Release(EndOther)
	e.idle(2 * time.Second)
	at := e.attemptsOf(1)
	healthy := e.svc.k.healthy
	for i, g := range gaps(at, 0)[:3] {
		if g < healthy || g > healthy+e.svc.k.ladder[0]+healthy/4 {
			t.Fatalf("run %d lasted %v: the ladder did not start again", i, g)
		}
	}
}

// TestStartDeadlines is AK-L-339 (a, b) and the cold start over GOPs of 1 to 12 s: deadline 1
// is 15 s to the first byte, deadline 2 the stored GOP plus 5 s (15 to 45 s), and the cold start
// succeeds for every GOP; a source that sends bytes but no picture ends with its own code.
func TestStartDeadlines(t *testing.T) {
	t.Parallel()
	if RunningDeadline(0) != 30*time.Second || RunningDeadline(2*time.Second) != 15*time.Second ||
		RunningDeadline(12*time.Second) != 17*time.Second || RunningDeadline(50*time.Second) != 45*time.Second {
		t.Fatal("deadline 2")
	}
	if SegmentDeadline(2*time.Second, false) != 10*time.Second || SegmentDeadline(6*time.Second, false) != 11*time.Second ||
		SegmentDeadline(2*time.Second, true) != 20*time.Second {
		t.Fatal("deadline 3")
	}
	e := newEnv(t, speed)
	for i, gop := range []time.Duration{1, 2, 4, 6, 8, 12} {
		id := int64(i + 1)
		name := "g" + itoa(int64(gop))
		e.channel(id, name, id, livetest.Channel{}, gop*time.Second)
		e.res.mu.Lock()
		e.res.chans[id].entries[0].GOP = gop * time.Second
		e.res.mu.Unlock()
		h := e.acquire(id, "s")
		if n := len(e.attemptsOf(id)); n != 1 {
			t.Fatalf("GOP %v s: %d attempts, want one", gop, n)
		}
		h.Release(EndOther)
	}
	// (a) the first byte after 14 s comes within deadline 1
	e.channel(10, "late", 10, livetest.Channel{}, time.Second)
	if err := e.sim.SetFault("late", livetest.Fault{FirstByte: 14 * time.Second}); err != nil {
		t.Fatal(err)
	}
	h := e.acquire(10, "s")
	if n := len(e.attemptsOf(10)); n != 1 {
		t.Fatalf("late first byte: %d attempts", n)
	}
	h.Release(EndOther)
	// (b) bytes without a picture: deadline 2, then the ladder, then its own code
	e.channel(11, "frozen", 11, livetest.Channel{}, time.Second)
	if err := e.sim.SetFault("frozen", livetest.Fault{Freeze: true}); err != nil {
		t.Fatal(err)
	}
	h, err := e.svc.Acquire(t.Context(), 11, "s")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h, 30*time.Second); c != CodeNoPicture {
		t.Fatalf("no picture: code %q", c)
	}
	e.idle(2 * time.Second)
}

// TestPatternA is AK-L-101 and AK-L-335 with a simulator that allows one connection and refuses
// the next with 403: ten switches in ten seconds all succeed, no source is locked; a second viewer
// beside a running one gets «Quelle lehnt eine weitere Verbindung ab» after three attempts in
// 5 s, and the running viewer is never ended; precautionary reception rests 30 minutes.
func TestPatternA(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 1})
	names := []string{"a", "b", "c", "d", "e"}
	for i, n := range names {
		e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	}
	start := time.Now()
	var h *Hold
	for i := range 10 {
		if h != nil {
			h.Release(EndOther) // switching: the old tune ends first
		}
		h = e.acquire(int64(i%len(names)+1), "s1")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("ten switches took %v", d)
	}
	h.Release(EndOther)
	e.idle(2 * time.Second)
	e.checkNoLock(t, 1)

	// A second viewer on another channel of the same access.
	h1 := e.acquire(1, "s1")
	before := e.sim.AccessStats("acc").Rejected
	t0 := time.Now()
	h2, err := e.svc.Acquire(t.Context(), 2, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h2, 5*time.Second); c != CodeRejected {
		t.Fatalf("second viewer: %q", c)
	}
	// «Three attempts in 5 s» is the span of the attempts themselves (scaled), not the wall clock
	// of the whole call: a loaded machine or -race adds to the start and to the end of the hold,
	// not to the waits between the attempts (review of stage 1a, finding 17).
	if at := e.attemptsOf(2); len(at) < 3 || at[len(at)-1].Sub(at[len(at)-3]) > 5*time.Second/speed {
		t.Fatalf("attempts of the second viewer at %v: not three within %v", at, 5*time.Second/speed)
	}
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("the refusal of the second viewer took %v", d)
	}
	if n := e.sim.AccessStats("acc").Rejected - before; n != 3 {
		t.Fatalf("attempts of the second viewer: %d, want 3", n)
	}
	if h1.Err() != nil {
		t.Fatal("the running viewer was ended")
	}
	e.checkNoLock(t, 1)
	rt := e.runtime(1)
	if rt == nil || rt.RestingPattern != patternRejection || rt.RestingUntil.Sub(rt.RestingSince) != e.svc.k.resting[0] {
		t.Fatalf("precaution resting %+v", rt)
	}
	h1.Release(EndOther)
	e.idle(2 * time.Second)
}

// TestPatternALateRelease: a provider that frees a place only 3 s after the close: the switch
// succeeds on the third attempt, without a lock (04 8.5 test 2).
func TestPatternALateRelease(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 1, ReleaseDelay: 3 * time.Second})
	e.channel(1, "a", 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	e.channel(2, "b", 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	h := e.acquire(1, "s1")
	h.Release(EndOther)
	e.idle(time.Second)
	h = e.acquire(2, "s1")
	if n := len(e.attemptsOf(2)); n != 3 {
		t.Fatalf("attempts %d, want 3", n)
	}
	h.Release(EndOther)
	e.idle(time.Second)
	e.checkNoLock(t, 1)
}

// TestAccessCheck is AK-L-335 for 401/403 without another connection: two rejections in a row at
// least 10 s apart set «Zugang prüfen» as a quarantine with a next attempt; a use outside of
// Slouchcat that ends clears it by itself; a vorsorglich attempt does not exist in stage 1a. 429
// without another connection is the ladder, no lock.
func TestAccessCheck(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed, func(o *Options) {
		o.knobs.accessRetry = []time.Duration{time.Second, 2 * time.Second, 3 * time.Second}
	})
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 1, Foreign: true})
	e.channel(1, "a", 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	h, err := e.svc.Acquire(t.Context(), 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h, 10*time.Second); c != CodeRejected {
		t.Fatalf("code %q", c)
	}
	at := e.attemptsOf(1)
	if span := at[len(at)-1].Sub(at[0]); span < e.svc.k.accessGap {
		t.Fatalf("check after %v, want ≥ %v", span, e.svc.k.accessGap)
	}
	e.svc.mu.Lock()
	src := e.svc.sources[1]
	checks, until := src.accessChecks, src.accessUntil
	e.svc.mu.Unlock()
	if checks != 1 || until.Sub(at[len(at)-1]) < e.svc.k.accessRetry[0]-50*time.Millisecond {
		t.Fatalf("access check %d until %v", checks, until)
	}
	// In quarantine the source is skipped: no connection.
	n := len(e.attemptsOf(1))
	h, err = e.svc.Acquire(t.Context(), 1, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h, 2*time.Second); c != CodeUnavailable || len(e.attemptsOf(1)) != n {
		t.Fatalf("in quarantine: %q, attempts %d → %d", c, n, len(e.attemptsOf(1)))
	}
	// The use outside ends; after the next attempt time the source works again by itself.
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 1})
	time.Sleep(time.Until(until))
	h = e.acquire(1, "s3")
	e.svc.mu.Lock()
	checks = src.accessChecks
	e.svc.mu.Unlock()
	if checks != 0 {
		t.Fatal("access check not cleared")
	}
	h.Release(EndOther)
	e.idle(time.Second)

	// 429 without another connection: the ladder, then the code, no lock.
	time.Sleep(e.svc.k.patternWindow)
	if err := e.sim.SetFault("a", livetest.Fault{Status: http.StatusTooManyRequests}); err != nil {
		t.Fatal(err)
	}
	before := len(e.attemptsOf(1))
	h, err = e.svc.Acquire(t.Context(), 1, "s4")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h, 10*time.Second); c != CodeRejected {
		t.Fatalf("429: %q", c)
	}
	if n := len(e.attemptsOf(1)) - before; n != 1+len(e.svc.k.ladder) {
		t.Fatalf("429: %d attempts", n)
	}
	e.checkNoLock(t, 1)
	e.idle(time.Second)
}

// TestPatternB is AK-L-336: a provider that cuts the older connection when a second one comes.
// The break within 10 s after the other connection is pattern B; at most one change: the stream
// with the viewer reconnects once at once, the newer one gives way with «Quelle lehnt eine
// weitere Verbindung ab»; then single-stream operation: a third viewer gets the code without a
// connection; no loop (at most 4 connections in 10 min of the source).
func TestPatternB(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.DropOlder, Max: 1})
	for i, n := range []string{"a", "b", "c"} {
		e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
	}
	h1 := e.acquire(1, "s1")
	h2, err := e.svc.Acquire(t.Context(), 2, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h2, 3*time.Second); c != CodeRejected {
		t.Fatalf("newer viewer: %q", c)
	}
	readSome(t, h1, 200_000)
	if h1.Err() != nil {
		t.Fatal("the first viewer was ended")
	}
	if n := len(e.attemptsOf(1)); n != 2 {
		t.Fatalf("first stream connected %d times, want 2 (one change)", n)
	}
	rt := e.runtime(1)
	if rt == nil || rt.SingleUntil.IsZero() || rt.RestingPattern != patternDisplacement {
		t.Fatalf("single-stream operation %+v", rt)
	}
	adm := e.sim.AccessStats("acc").Admitted
	h3, err := e.svc.Acquire(t.Context(), 3, "s3")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h3, 2*time.Second); c != CodeRejected || e.sim.AccessStats("acc").Admitted != adm {
		t.Fatalf("third viewer: %q, connections %d → %d", c, adm, e.sim.AccessStats("acc").Admitted)
	}
	time.Sleep(500 * time.Millisecond)
	if a := e.sim.AccessStats("acc").Admitted; a > 4 {
		t.Fatalf("%d connections: a loop", a)
	}
	if h1.Err() != nil {
		t.Fatal("the first viewer was ended")
	}
	h1.Release(EndOther)
	e.idle(2 * time.Second)
	e.checkNoLock(t, 1)
}

// TestPatternViewerTakesTheConnection (review of stage 3, H1): a source that allows one connection
// gives it to a viewer; what ranks below him in 8.2 gives way instead of the viewer being refused.
// Pattern A (the source refuses the second connection): a check or a permanent channel without a
// consumer holds the connection, the first attempt of the viewer is refused, the lower stream ends
// and the viewer connects. Pattern B (single-stream operation after an earlier displacement): the
// permanent channel holds the connection, the viewer's stream ends it before it connects.
func TestPatternViewerTakesTheConnection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mode   livetest.AccessMode
		kind   holdKind
		single bool
	}{
		{"A check", livetest.RejectNext, holdCheck, false},
		{"A permanent", livetest.RejectNext, holdPermanent, false},
		{"B permanent", livetest.DropOlder, holdPermanent, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, speed)
			e.sim.SetAccess("acc", livetest.Access{Mode: c.mode, Max: 1})
			e.channel(1, "a", 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
			e.channel(2, "b", 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
			low, err := e.svc.acquireKind(t.Context(), 1, c.kind, "low")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if err := low.Wait(ctx); err != nil {
				t.Fatalf("the %s stream: %v", c.kind, err)
			}
			if c.single {
				e.svc.mu.Lock()
				e.svc.markPatternLocked(e.svc.sourceLocked(1), e.svc.streams[1], patternDisplacement, e.svc.now())
				e.svc.mu.Unlock()
			}
			h := e.acquire(2, "s2")
			if code := waitHoldEnd(t, low, 3*time.Second); code != CodeRejected {
				t.Fatalf("the %s stream ended with %q, want %q", c.kind, code, CodeRejected)
			}
			readSome(t, h, 200_000)
			if h.Err() != nil {
				t.Fatalf("the viewer was ended: %v", h.Err())
			}
			if n := e.sim.AccessStats("acc").Open; n != 1 {
				t.Fatalf("%d connections open, want the viewer's", n)
			}
			h.Release(EndOther)
			e.idle(2 * time.Second)
			e.checkNoLock(t, 1)
		})
	}
}

// TestPatternAGivesWayInOrder (H1; NF-3; the parts of AK-L-334 (b) and AK-L-335 at a source): a
// source allows two connections, a permanent channel and a check have them. A viewer takes the one of
// the check, the permanent channel stays; a second viewer takes the one of the permanent channel,
// last of all. Each viewer makes at most three attempts. It holds when the source frees a place at
// once and when it frees it only between the second and the third attempt (2 s after the close; 3 s
// with a set clock in TestPlacesLateRelease). The order of 8.2 under the caps of the server is
// TestReceptionRankOrder.
func TestPatternAGivesWayInOrder(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		speed float64
		delay time.Duration
	}{
		"frees at once": {speed: speed},
		// Slower, so that the place becomes free 200 ms away from both attempts.
		"frees late": {speed: 5, delay: 2 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, c.speed)
			e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 2, ReleaseDelay: c.delay})
			for i, n := range []string{"a", "b", "c", "d"} {
				e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
			}
			held := map[holdKind]*Hold{}
			// The check first: none starts beside a stream of its source (AK-L-092, third review
			// of stage 3, N8), a durable channel starts beside a check.
			for _, c := range []struct {
				id   int64
				kind holdKind
			}{{2, holdCheck}, {1, holdPermanent}} {
				h, err := e.svc.acquireKind(t.Context(), c.id, c.kind, "low")
				if err != nil {
					t.Fatal(err)
				}
				if err := h.Wait(t.Context()); err != nil {
					t.Fatal(err)
				}
				held[c.kind] = h
			}
			v1 := e.acquire(3, "s1")
			if held[holdCheck].Err() == nil || held[holdPermanent].Err() != nil {
				t.Fatalf("after the first viewer: check %v, permanent %v", held[holdCheck].Err(), held[holdPermanent].Err())
			}
			v2 := e.acquire(4, "s2")
			if held[holdPermanent].Err() == nil || v1.Err() != nil {
				t.Fatalf("after the second viewer: permanent %v, first viewer %v", held[holdPermanent].Err(), v1.Err())
			}
			for _, id := range []int64{3, 4} {
				if n := len(e.attemptsOf(id)); n > 3 || (c.delay > 0 && n != 3) {
					t.Fatalf("channel %d: %d attempts, want at most 3, and 3 when the place comes late", id, n)
				}
			}
			e.checkNoLock(t, 1)
			v1.Release(EndOther)
			v2.Release(EndOther)
			e.idle(2 * time.Second)
		})
	}
}

// TestPatternALateReleaseKeepsDurable (second review of stage 3, finding 1) against the simulator: a
// source allows two connections and frees a place 2 s after its connection closed. (a) Two permanent
// channels have them: one gives way, the one started last. (c) A permanent channel and a viewer have
// them, and the viewer switches: his own old place is enough.
func TestPatternALateReleaseKeepsDurable(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		other holdKind
		ends  bool
	}{
		"two permanent channels": {other: holdPermanent, ends: true},
		"a switch":               {other: holdViewer},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, 5)
			e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 2, ReleaseDelay: 2 * time.Second})
			for i, n := range []string{"a", "b", "c"} {
				e.channel(int64(i+1), n, 1, livetest.Channel{Burst: true, Access: "acc"}, time.Second)
			}
			var hs []*Hold
			for id, kind := range []holdKind{holdPermanent, c.other} {
				h, err := e.svc.acquireKind(t.Context(), int64(id+1), kind, "low"+itoa(int64(id)))
				if err != nil {
					t.Fatal(err)
				}
				if err := h.Wait(t.Context()); err != nil {
					t.Fatal(err)
				}
				hs = append(hs, h)
			}
			if c.other == holdViewer {
				hs[1].Release(EndOther)
			}
			v := e.acquire(3, "s1")
			if hs[0].Err() != nil || (hs[1].Err() != nil) != c.ends {
				t.Fatalf("after the viewer connected: first %v, second %v", hs[0].Err(), hs[1].Err())
			}
			if n := len(e.attemptsOf(3)); n != 3 {
				t.Fatalf("%d attempts, want 3", n)
			}
			e.checkNoLock(t, 1)
			v.Release(EndOther)
		})
	}
}

// TestChannelDisabled is AK-L-313 (without recordings): disabling a channel ends nothing that
// runs, takes no new viewer and no grace; endLiveChannelNow asks for the number of viewers and
// ends them within 1 s.
func TestChannelDisabled(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	h1 := e.acquire(1, "s1")
	h2 := e.acquire(1, "s2")
	e.res.setVisible(1, false)
	e.svc.ChannelChanged(1, false)
	if _, err := e.svc.Acquire(t.Context(), 1, "s3"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("new viewer on a disabled channel: %v", err)
	}
	readSome(t, h1, 200_000)
	if h1.Err() != nil || h2.Err() != nil || e.sim.ChannelStats("a").Requests != 1 {
		t.Fatal("disabling ended a viewer")
	}
	var ce *model.LiveConflictError
	if _, err := e.svc.EndChannelNow(t.Context(), 1, nil); !errors.As(err, &ce) || ce.Reason != model.LiveConflictChanged || ce.Viewers != 2 {
		t.Fatalf("without confirm: %v", err)
	}
	one := 1
	if _, err := e.svc.EndChannelNow(t.Context(), 1, &one); !errors.As(err, &ce) || ce.Viewers != 2 {
		t.Fatalf("wrong confirm: %v", err)
	}
	two := 2
	t0 := time.Now()
	n, err := e.svc.EndChannelNow(t.Context(), 1, &two)
	if err != nil || n != 2 {
		t.Fatalf("end now: %d %v", n, err)
	}
	for _, h := range []*Hold{h1, h2} {
		if c := waitHoldEnd(t, h, time.Second); c != CodeEndedNow {
			t.Fatalf("code %q", c)
		}
	}
	e.idle(time.Second)
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("ended after %v", d)
	}
	e.res.setVisible(1, true)
	if _, err := e.svc.EndChannelNow(t.Context(), 1, &two); !errors.As(err, &ce) || ce.Reason != model.LiveConflictActive {
		t.Fatalf("visible channel: %v", err)
	}
	// The last viewer of a disabled channel leaves: no grace.
	h := e.acquire(1, "s4")
	e.res.setVisible(1, false)
	e.svc.ChannelChanged(1, false)
	h.Release(EndByViewer)
	e.idle(time.Second)
}

// TestSourceChanged is AK-L-340 (a to c): removing a source or changing its rules ends every
// receiver of the source within 5 s; a held stream connects again with the new rules only (the
// simulator sees only the new header), and without a source the viewers get «Sender nicht
// verfügbar».
func TestSourceChanged(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	e.channel(2, "b", 1, burst, time.Second)
	h1 := e.acquire(1, "s1")
	h2 := e.acquire(2, "s2")
	// (b, c) new rules: revision 2 with another header
	e.res.setEntries(1, []Entry{e.entry(1, "a", 1, 2)})
	e.res.setEntries(2, []Entry{e.entry(2, "b", 1, 2)})
	t0 := time.Now()
	e.svc.SourceChanged(1, 2, false)
	eventually(t, 5*time.Second, "reconnected with the new rules", func() bool {
		for _, n := range []string{"a", "b"} {
			rs := e.sim.Requests("/ts/" + n)
			if len(rs) < 2 || rs[len(rs)-1].Header.Get("X-Rev") != "2" || e.sim.ChannelStats(n).Open != 1 {
				return false
			}
		}
		return true
	})
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("after %v", d)
	}
	for _, n := range []string{"a", "b"} {
		for _, r := range e.sim.Requests("/ts/" + n)[1:] {
			if r.Header.Get("X-Rev") != "2" {
				t.Fatalf("a connection with the old rules after the change")
			}
		}
	}
	if h1.Err() != nil || h2.Err() != nil {
		t.Fatal("a held stream ended on a change")
	}
	// (a) removed: no entry left
	e.res.setEntries(1, nil)
	e.res.setEntries(2, nil)
	t0 = time.Now()
	e.svc.SourceChanged(1, 2, true)
	for _, h := range []*Hold{h1, h2} {
		if c := waitHoldEnd(t, h, 5*time.Second); c != CodeUnavailable {
			t.Fatalf("removed source: %q", c)
		}
	}
	e.idle(5 * time.Second)
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("after %v", d)
	}
}

// An entry resolved before its source was removed never connects again (T-29; review of stage 1a,
// finding 5: the client of the source cleared the mark of the removal): the resolver still hands
// out the old entry, as a pick just before the removal would have it, and the hold ends with
// «Sender nicht verfügbar» without a further connection to the simulator.
func TestRemovedSourceStaysRemoved(t *testing.T) {
	t.Parallel()
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	h := e.acquire(1, "s1")
	before := len(e.sim.Requests("/ts/a"))
	e.svc.SourceChanged(1, 1, true) // the entries of the resolver stay as they were
	if c := waitHoldEnd(t, h, 5*time.Second); c != CodeUnavailable {
		t.Fatalf("hold on a removed source: %q, want %q", c, CodeUnavailable)
	}
	if n := len(e.sim.Requests("/ts/a")); n != before {
		t.Fatalf("%d connections to the removed source after its removal", n-before)
	}
	e.idle(5 * time.Second)
}

// TestReconcile is AK-L-075: the administration shows exactly the holds; the reconciliation
// removes a hold whose owner is gone and logs it as an error, and the stream does not stay without
// a hold.
func TestReconcile(t *testing.T) {
	t.Parallel()
	owners := &fakeOwners{alive: map[string]bool{"s1": true, "s2": true}}
	e := newEnv(t, speed, func(o *Options) { o.Owners = owners })
	e.channel(1, "a", 1, burst, time.Second)
	h1 := e.acquire(1, "s1")
	h2 := e.acquire(1, "s2")
	ins, _ := e.svc.Ingests(t.Context(), model.LiveIngestQuery{})
	if len(ins) != 1 || ins[0].Viewers != 2 || len(ins[0].ViewersDetail) != 2 || ins[0].Direct != 2 {
		t.Fatalf("ingests %+v", ins)
	}
	owners.set("s2", false)
	if c := waitHoldEnd(t, h2, 2*e.svc.k.sweep+time.Second); c != CodeOwnerGone {
		t.Fatalf("orphan: %q", c)
	}
	if !strings.Contains(e.logs.String(), "live hold without owner removed") || !strings.Contains(e.logs.String(), "level=ERROR") {
		t.Fatal("orphan not logged as an error")
	}
	if v := e.svc.ChannelViewers(1); v != 1 || h1.Err() != nil {
		t.Fatalf("viewers %d", v)
	}
	owners.set("s1", false)
	waitHoldEnd(t, h1, 2*e.svc.k.sweep+time.Second)
	e.idle(time.Second)
}

type fakeOwners struct {
	mu    sync.Mutex
	alive map[string]bool
}

func (o *fakeOwners) set(k string, v bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.alive[k] = v
}

func (o *fakeOwners) Alive(k string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.alive[k]
}

func (o *fakeOwners) Viewer(k string) (model.LiveIngestViewer, bool) {
	return model.LiveIngestViewer{AccountEmail: k + "@example.invalid", ProfileName: k, Mode: PathOriginal}, true
}

// runtime returns what the server learned of a source.
func (e *env) runtime(id int64) *model.LiveSourceRuntime {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	if src := e.svc.sources[id]; src != nil {
		return src.runtime(e.svc.now())
	}
	return nil
}

// checkNoLock: the source is not in «Zugang prüfen».
func (e *env) checkNoLock(t *testing.T, id int64) {
	t.Helper()
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	if src := e.svc.sources[id]; src != nil && src.accessChecks != 0 {
		t.Fatal("source locked («Zugang prüfen»)")
	}
}
