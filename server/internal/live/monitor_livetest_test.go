//go:build livetest

package live

import (
	"context"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// Every test of this file runs in parallel with the others: each has its own simulator, service and
// knobs, and most of its time is waiting for scaled thresholds, not CPU (internal/live took 420 of the
// 600 s Go allows a package in the livetest run). The checks for leaked goroutines stay in serial
// tests (stream_livetest_test.go, preload_livetest_test.go), which never run beside these.

// The monitoring runs ten times faster than real time: the thresholds of 15 s and 30 s become
// 1.5 s and 3 s, long against the 500 ms in which the distributor copies its per-track figures.
const monSpeed = 10

// monSlack is how much earlier than its threshold a missing track may be found: the last data of a
// track is copied every 500 ms of arrival time.
const monSlack = 600 * time.Millisecond

// monSettle lets the signal of a new connection take its first look (the watch ticks every
// 1/speed s) before a test changes the stream.
const monSettle = 300 * time.Millisecond

// monEnv is a simulator environment with the monitoring, channel 1 «a» on source 1 with loop l.
func monEnv(t *testing.T, obs *monObs, l *livetest.Loop, fn func(*monKnobs)) *env {
	t.Helper()
	e := newEnv(t, monSpeed, monWith(monSpeed, obs, fn))
	e.channel(1, "a", 1, livetest.Channel{Burst: true, Loop: l}, time.Second)
	return e
}

// monWithin checks that ev came between lo and hi after start. The upper bound stays as it is on a
// machine that keeps up; it grows only by the time the machine did not run a timer of the test that
// was due (monLag), so a loaded machine is not a late event (review of stage 3, L13).
func monWithin(t *testing.T, what string, ev monEv, start time.Time, lo, hi time.Duration) {
	t.Helper()
	lag := monLag.between(start, ev.at)
	if d := ev.at.Sub(start); d < lo || d > hi+lag {
		t.Fatalf("%s after %v, want %v to %v (the machine was late by %v)", what, d, lo, hi, lag)
	}
}

// TestMonitorNoAudio is AK-L-095: announced sound without data warns after 15 s and counts as a
// stall after 60 s (a reconnect); a channel without sound in its PMT (Q-K) is healthy; a channel
// marked «hat keinen Ton» expects nothing; a sound track that goes from the PMT is a change of the
// parameters, no outage.
func TestMonitorNoAudio(t *testing.T) {
	t.Parallel()
	t.Run("missing", func(t *testing.T) {
		obs := &monObs{}
		e := monEnv(t, obs, nil, nil)
		h := e.acquire(1, "s1")
		readSome(t, h, 100_000)
		k := e.svc.k.mon
		start := time.Now()
		_ = e.sim.SetFault("a", livetest.Fault{NoAudio: true})
		warn := obs.wait(t, 5*time.Second, 1, EventNoAudio, "warning")
		monWithin(t, "warning", warn, start, k.warnMissing-monSlack, k.warnMissing+time.Second)
		if n := len(e.attemptsOf(1)); n != 1 {
			t.Fatalf("%d connections after the warning", n)
		}
		stall := obs.wait(t, 10*time.Second, 1, EventNoAudio, "stall")
		monWithin(t, "stall", stall, start, k.stallMissing-monSlack, k.stallMissing+time.Second)
		eventually(t, 5*time.Second, "a reconnect", func() bool { return len(e.attemptsOf(1)) >= 2 })
	})
	t.Run("q-k", func(t *testing.T) {
		obs := &monObs{}
		e := monEnv(t, obs, monLoop(t, "a", 0, true), nil)
		h := e.acquire(1, "s1")
		readSome(t, h, 100_000)
		time.Sleep(2 * e.svc.k.mon.warnMissing)
		if n := obs.count(1, EventNoAudio); n != 0 {
			t.Fatalf("%d sound warnings for a channel without sound", n)
		}
	})
	t.Run("marked", func(t *testing.T) {
		obs := &monObs{}
		st := &monStore{noAudio: map[int64]bool{1: true}}
		e := monEnv(t, obs, nil, func(k *monKnobs) { k.store = st })
		h := e.acquire(1, "s1")
		readSome(t, h, 100_000)
		_ = e.sim.SetFault("a", livetest.Fault{NoAudio: true})
		time.Sleep(2 * e.svc.k.mon.warnMissing)
		if n := obs.count(1, EventNoAudio); n != 0 {
			t.Fatalf("%d sound warnings for a channel marked without sound", n)
		}
	})
	t.Run("removed", func(t *testing.T) {
		obs := &monObs{}
		e := monEnv(t, obs, nil, nil)
		h := e.acquire(1, "s1")
		readSome(t, h, 100_000)
		time.Sleep(monSettle) // the signal knows the parameters
		before := sections(h)
		_ = e.sim.SetFault("a", livetest.Fault{StripAudio: true})
		obs.wait(t, 3*time.Second, 1, EventParamsChanged, "audio_removed")
		time.Sleep(2 * e.svc.k.mon.warnMissing)
		if n := obs.count(1, EventNoAudio); n != 0 || len(e.attemptsOf(1)) != 1 || sections(h) <= before {
			t.Fatalf("%d sound warnings, %d connections, sections %d → %d", n, len(e.attemptsOf(1)), before, sections(h))
		}
	})
}

// TestMonitorNoVideo is the picture part of streaming 9.2: an announced picture without data warns
// after 15 s and counts as a stall after 60 s, while the clock goes on (no stall of the clock).
func TestMonitorNoVideo(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := monEnv(t, obs, nil, nil)
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	k := e.svc.k.mon
	start := time.Now()
	_ = e.sim.SetFault("a", livetest.Fault{NoVideo: true})
	warn := obs.wait(t, 5*time.Second, 1, EventNoVideo, "warning")
	monWithin(t, "warning", warn, start, k.warnMissing-monSlack, k.warnMissing+time.Second)
	stall := obs.wait(t, 10*time.Second, 1, EventNoVideo, "stall")
	monWithin(t, "stall", stall, start, k.stallMissing-monSlack, k.stallMissing+time.Second)
	if ev, ok := obs.first(1, EventFrozen, ""); ok && ev.at.Before(stall.at) {
		t.Fatalf("the clock stood: %+v", ev)
	}
}

// TestMonitorLowBitrate is the bitrate part of AK-L-096: the bitrate falls to 5 % of the picture;
// the warning comes after 30 s below 20 % of the mean, without a reconnect.
func TestMonitorLowBitrate(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := monEnv(t, obs, monLoop(t, "a", 2_000_000, false), nil)
	h := e.acquire(1, "s1")
	readSome(t, h, 300_000)
	time.Sleep(2 * e.svc.k.mon.rateSpan) // the usual rate
	k := e.svc.k.mon
	start := time.Now()
	_ = e.sim.SetFault("a", livetest.Fault{VideoShare: 0.05})
	ev := obs.wait(t, 10*time.Second, 1, EventLowBitrate, "warning")
	monWithin(t, "warning", ev, start, k.lowWindow, k.lowWindow+k.rateSpan+time.Second)
	if n := len(e.attemptsOf(1)); n != 1 || obs.count(1, EventCCErrors) != 0 {
		t.Fatalf("%d connections, %d continuity warnings", n, obs.count(1, EventCCErrors))
	}
}

// TestMonitorCCErrors is the continuity part of AK-L-096: 2 % of the packets are lost; the warning
// comes after 30 s above 1 %, and the stream switches to no fallback by itself.
func TestMonitorCCErrors(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := newEnv(t, monSpeed, monWith(monSpeed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	time.Sleep(e.svc.k.mon.rateSpan)
	k := e.svc.k.mon
	start := time.Now()
	_ = e.sim.SetFault("a", livetest.Fault{LossEvery: 50})
	ev := obs.wait(t, 10*time.Second, 1, EventCCErrors, "warning")
	monWithin(t, "warning", ev, start, k.ccWindow, k.ccWindow+k.rateSpan+time.Second)
	time.Sleep(k.ccWindow)
	if n := len(e.attemptsOf(1)); n != 1 || e.rank(1) != 1 || obs.count(1, EventSourceSwitched) != 0 {
		t.Fatalf("%d connections, rank %d", n, e.rank(1))
	}
}

// TestMonitorParams is the parameter part of AK-L-096: the codec changes in the middle of the
// stream; at once a new section, the event and a new probe of the parameters, without a reconnect.
func TestMonitorParams(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := monEnv(t, obs, nil, nil)
	hevc, err := livetest.ParseLoop("a-hevc", livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
		Video: livetest.TypeHEVC}))
	if err != nil {
		t.Fatal(err)
	}
	h := e.acquire(1, "s1")
	readSome(t, h, 100_000)
	time.Sleep(monSettle)
	before := sections(h)
	start := time.Now()
	if err := e.sim.Switch("a", hevc); err != nil {
		t.Fatal(err)
	}
	ev := obs.wait(t, 3*time.Second, 1, EventParamsChanged, "tracks")
	monWithin(t, "change", ev, start, 0, time.Second)
	if sections(h) <= before || len(e.attemptsOf(1)) != 1 {
		t.Fatalf("sections %d → %d, %d connections", before, sections(h), len(e.attemptsOf(1)))
	}
	e.svc.mu.Lock()
	probe := e.svc.streams[1].paramsSince
	e.svc.mu.Unlock()
	if probe.Before(start) {
		t.Fatalf("no new probe: %v", probe)
	}
}

// TestMonitorStillPicture is AK-L-094 (d) in stage 3: the picture packets shrink below 5 % for
// 60 s; that is a suspicion in the diagnosis only, no switch.
func TestMonitorStillPicture(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := monEnv(t, obs, monLoop(t, "a", 2_000_000, false), nil)
	h := e.acquire(1, "s1")
	readSome(t, h, 300_000)
	time.Sleep(2 * e.svc.k.mon.rateSpan)
	k := e.svc.k.mon
	start := time.Now()
	_ = e.sim.SetFault("a", livetest.Fault{VideoShare: 0.02})
	ev := obs.wait(t, 15*time.Second, 1, EventStillPicture, "suspicion")
	monWithin(t, "suspicion", ev, start, k.stillWindow, k.stillWindow+k.rateSpan+time.Second)
	if n := len(e.attemptsOf(1)); n != 1 {
		t.Fatalf("%d connections", n)
	}
}

// TestMonitorStall is AK-L-094 (a) and (c): no data on HTTP-TS, an HLS list that does not advance;
// both are a stall after the limit (HLS: the larger of 10 s and 1.5 target durations) and a
// reconnect.
func TestMonitorStall(t *testing.T) {
	t.Parallel()
	t.Run("ts", func(t *testing.T) {
		obs := &monObs{}
		e := monEnv(t, obs, nil, nil)
		h := e.acquire(1, "s1")
		readSome(t, h, 100_000)
		start := time.Now()
		_ = e.sim.SetFault("a", livetest.Fault{Stall: true})
		ev := obs.wait(t, 5*time.Second, 1, EventFrozen, "no_data")
		monWithin(t, "stall", ev, start, e.svc.k.stall, e.svc.k.stall+500*time.Millisecond)
		eventually(t, 5*time.Second, "a reconnect", func() bool { return len(e.attemptsOf(1)) >= 2 })
	})
	t.Run("hls", func(t *testing.T) {
		obs := &monObs{}
		e := monEnv(t, obs, nil, nil)
		e.monHLS(1, "a", 1)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		h, err := e.svc.Acquire(ctx, 1, "s1")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Wait(ctx); err != nil {
			t.Fatal(err)
		}
		readSome(t, h, 50_000)
		start := time.Now()
		_ = e.sim.SetFault("a", livetest.Fault{FreezePlaylist: true})
		ev := obs.wait(t, 10*time.Second, 1, EventFrozen, "no_data")
		// The target duration of the simulator (2 s) is stream time the receiver takes as it is:
		// the limit is 1.5 × 2 s = 3 s here, not 10 s divided by the speed; the clock that stands
		// with the list is no stall of its own.
		monWithin(t, "stall", ev, start, 2*time.Second, 5*time.Second)
		if n := obs.count(1, EventFrozen); n != 1 {
			t.Fatalf("%d stalls", n)
		}
	})
}

// TestMonitorOutage is the report of AK-L-099 that the monitoring makes: a permanent channel
// without reception for 10 minutes (here 1 s) is reported once per source and hour.
func TestMonitorOutage(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	alerts := &monAlerts{}
	e := newEnv(t, speed, rcpWith(rcpPermanent(1), speed), monWith(speed, obs, func(k *monKnobs) {
		k.outageAfter, k.outageEvery = time.Second, time.Hour
	}), func(o *Options) { o.Alerts = alerts })
	e.channel(1, "a", 1, burst, time.Second)
	eventually(t, 10*time.Second, "the permanent channel runs", func() bool { return e.rcpReasons(1) != nil })
	_ = e.sim.SetFault("a", livetest.Fault{Status: 503})
	cut := time.Now()
	e.sim.Drop("a")
	eventually(t, 5*time.Second, "an outage report", func() bool { return len(alerts.list()) == 1 })
	o := alerts.list()[0]
	if o.ch != 1 || o.src != 1 || o.since.Before(cut.Add(-time.Second)) || time.Since(cut) < time.Second {
		t.Fatalf("report %+v after %v, since-cut %v", o, time.Since(cut), o.since.Sub(cut))
	}
	time.Sleep(1500 * time.Millisecond)
	if n := len(alerts.list()); n != 1 {
		t.Fatalf("%d reports within the hour", n)
	}
	_ = e.sim.SetFault("a", livetest.Fault{})
}

// TestMonitorPermanentInMemory is AK-L-171, shortened with the clock (here a simulated half hour)
// and the part of AK-L-087 the monitoring sees: permanent channels without a viewer keep their
// start buffer in memory only, no file is opened for them, and the ring holds at most its length
// (15 s for these segments) within the byte budget; the stream time does not pile up behind.
func TestMonitorPermanentInMemory(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	e := newEnv(t, speed, rcpWith(rcpPermanent(1, 2), speed), monWith(speed, obs, nil))
	for i, n := range []string{"a", "b"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	eventually(t, 10*time.Second, "two permanent channels run", func() bool {
		return e.rcpReasons(1) != nil && e.rcpReasons(2) != nil
	})
	files := openFiles()
	time.Sleep(30 * time.Minute / speed / 20) // 90 s of stream time at speed 20
	if n := openFiles(); n > files+2 {
		t.Fatalf("open files %d, before %d", n, files)
	}
	budget := int64(e.res.cfg.EffectiveRingBudgetMB) << 20
	if r := e.rings(); r <= 0 || r > budget {
		t.Fatalf("rings %d of the budget %d", r, budget)
	}
	for id := int64(1); id <= 2; id++ {
		st := e.svc.streamOf(id).hub.Stats()
		if st.Length > 15*time.Second || st.Buffered > st.Length+2*time.Second {
			t.Fatalf("channel %d: ring length %v, holds %v", id, st.Length, st.Buffered)
		}
	}
	if n := obs.count(0, EventFrozen) + obs.count(0, EventNoAudio) + obs.count(0, EventLowBitrate); n != 0 {
		t.Fatalf("%d alarms on healthy channels", n)
	}
}
