//go:build livetest

package live

import (
	"errors"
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

// TestCheckRestingChannels proves these parts of AK-L-092 against the simulator: at most one check at
// a time with the pause (5 s, scaled) between two; 0 check connections to a source a stream receives
// from and to one whose precautionary reception rests; a favourite is checked, a channel that
// deserves no check is not, and with the other channels turned on one of them once.
//
// The numbers of a whole day, also over restarts, with a list of 10'000 channels and after an import
// are TestCheckWholeDay; the channel before its window is TestCheckBeforeWindow. Two parts of the
// criterion have no proof, so it is not fulfilled as a whole: «jede höchstens 10 s» contradicts
// streaming 9.5 and architecture 5.3 (the deadlines of the start instead, TestCheckFailure), and
// channels with a recording come with stage 5.
func TestCheckRestingChannels(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	st := &monStore{favs: []int64{1, 2, 3}, all: []int64{1, 2, 3, 4, 5}}
	e := newEnv(t, speed, monWith(speed, obs, func(k *monKnobs) {
		k.store = st
		k.checkNight = [2]int{0, 24}
	}))
	for i, n := range []string{"a", "b", "c", "d"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	e.channel(5, "e", 3, burst, time.Second) // channel 3 and 5 share source 3
	e.acquire(5, "viewer")
	e.svc.mu.Lock()
	e.svc.sourceLocked(2).restingUntil = time.Now().Add(time.Hour) // pattern A on source 2
	e.svc.mu.Unlock()

	// concurrent connections of channels 1 to 4 (5 is the viewer)
	var mu sync.Mutex
	peak := 0
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			e.mu.Lock()
			n := e.open[1] + e.open[2] + e.open[3] + e.open[4]
			e.mu.Unlock()
			mu.Lock()
			peak = max(peak, n)
			mu.Unlock()
		}
	})
	defer func() {
		close(stop)
		wg.Wait()
	}()

	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 6 })
	e.svc.Reconcile(nil)
	ok := obs.wait(t, 5*time.Second, 1, EventCheckOK, checkFavorite)
	time.Sleep(10 * e.svc.k.mon.checkPause)
	for _, id := range []int64{2, 3, 4} {
		if n := len(e.attemptsOf(id)); n != 0 {
			t.Fatalf("channel %d: %d check connections", id, n)
		}
	}
	if n := obs.count(1, EventCheckOK); n != 1 {
		t.Fatalf("channel 1 checked %d times", n)
	}
	eventually(t, 5*time.Second, "the check stream ends", func() bool { return e.streams() == 1 })

	// The other channels: channel 4 once, after the pause; 2 and 3 still not.
	e.res.setConfig(func(c *model.LiveConfig) { c.CheckOthers = true })
	e.svc.Reconcile(nil)
	other := obs.wait(t, 5*time.Second, 4, EventCheckOK, checkOther)
	if d := other.at.Sub(ok.at); d < e.svc.k.mon.checkPause {
		t.Fatalf("second check %v after the first, pause %v", d, e.svc.k.mon.checkPause)
	}
	time.Sleep(10 * e.svc.k.mon.checkPause)
	if n := obs.count(4, EventCheckOK); n != 1 {
		t.Fatalf("channel 4 checked %d times in a day", n)
	}
	for _, id := range []int64{2, 3} {
		if n := len(e.attemptsOf(id)); n != 0 {
			t.Fatalf("channel %d: %d check connections", id, n)
		}
	}
	if n := obs.count(1, EventCheckOK) + obs.count(1, EventCheckFailed); n != 1 {
		t.Fatalf("channel 1 checked %d times", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if peak != 1 {
		t.Fatalf("%d checks at once", peak)
	}
	for _, id := range []int64{1, 4} {
		if n := len(e.attemptsOf(id)); n != 1 {
			t.Fatalf("channel %d: %d connections", id, n)
		}
	}
}

// TestCheckFailure: a check of a channel whose source answers 503 ends with check_failed after one
// attempt, without a ladder; idle_check_hours 0 checks nothing.
func TestCheckFailure(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	st := &monStore{favs: []int64{1}}
	e := newEnv(t, speed, monWith(speed, obs, func(k *monKnobs) { k.store = st }))
	e.channel(1, "a", 1, burst, time.Second)
	time.Sleep(500 * time.Millisecond)
	if n := len(e.attemptsOf(1)); n != 0 {
		t.Fatalf("checks are off: %d connections", n)
	}
	_ = e.sim.SetFault("a", livetest.Fault{Status: 503})
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 24 })
	e.svc.Reconcile(nil)
	start := time.Now()
	ev := obs.wait(t, 5*time.Second, 1, EventCheckFailed, "")
	if d, max := ev.at.Sub(start), e.svc.k.firstByte+e.svc.k.runningDeadline(0); d > max {
		t.Fatalf("check failed after %v, deadline %v", d, max)
	}
	time.Sleep(10 * e.svc.k.ladder[len(e.svc.k.ladder)-1])
	if n := e.sim.Stats("/ts/a").Requests; n != 1 {
		t.Fatalf("%d requests of a failed check", n)
	}
}

// TestCheckBeforeWindow: a channel with the strategy «zeitgesteuert» is checked once before its
// window, also when it is no favourite.
func TestCheckBeforeWindow(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	rs := rcpPermanent()
	now := time.Now().UTC()
	start := (now.Hour()*60 + now.Minute() + 10) % minutesPerDay
	end := (start + 5) % minutesPerDay
	if end == 0 {
		end = minutesPerDay
	}
	rs.set(func(p *receptionPlan) {
		p.Schedules[7] = Schedule{ID: 7, Name: "Abend", Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 0x7F, Start: start, End: end}}}
	})
	rs.strategy(1, StrategyScheduled, 7)
	e := newEnv(t, speed, rcpWith(rs, speed), monWith(speed, obs, func(k *monKnobs) { k.store = &monStore{} }))
	e.channel(1, "a", 1, burst, time.Second)
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 24 })
	e.svc.Reconcile(nil)
	obs.wait(t, 5*time.Second, 1, EventCheckOK, checkSchedule)
	time.Sleep(10 * e.svc.k.mon.checkPause)
	if n := obs.count(1, EventCheckOK); n != 1 {
		t.Fatalf("checked %d times before the window", n)
	}
}

// TestCheckIgnoresSourceSwitch is NF-1, DR-29 and LTV-017.04 (confirmed by Marco on 29 November
// 2026; part of AK-L-358): the switch «Vorladen für Sender dieser Quelle» does not apply to the
// checks. With the switch of every source off a favourite, a channel before its window and another
// resting channel are checked, while a preload and «automatisch» make 0 connections.
func TestCheckIgnoresSourceSwitch(t *testing.T) {
	t.Parallel()
	obs := &monObs{}
	rs := rcpPermanent()
	now := time.Now().UTC()
	start := (now.Hour()*60 + now.Minute() + 10) % minutesPerDay
	end := (start + 5) % minutesPerDay
	if end == 0 {
		end = minutesPerDay
	}
	rs.set(func(p *receptionPlan) {
		p.AutomaticKeep = 3
		p.Schedules[7] = Schedule{ID: 7, Name: "Abend", Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 0x7F, Start: start, End: end}}}
	})
	rs.strategy(2, StrategyScheduled, 7)
	rs.strategy(4, StrategyAutomatic, 0)
	st := &monStore{favs: []int64{1}, all: []int64{1, 2, 3}}
	e := newEnv(t, speed, rcpWith(rs, speed), monWith(speed, obs, func(k *monKnobs) {
		k.store = st
		k.checkNight = [2]int{0, 24}
	}))
	for i, n := range []string{"a", "b", "c", "d", "e"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
		if e.res.chans[int64(i+1)].entries[0].PreloadEnabled {
			t.Fatal("the switch of the source is on")
		}
	}
	release, err := e.svc.AdmitSession(t.Context()) // somebody watches: «automatisch» would run
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours, c.CheckOthers = 6, true })
	e.svc.Reconcile(nil)
	obs.wait(t, 10*time.Second, 1, EventCheckOK, checkFavorite)
	obs.wait(t, 10*time.Second, 2, EventCheckOK, checkSchedule)
	obs.wait(t, 10*time.Second, 3, EventCheckOK, checkOther)
	if _, err := e.svc.acquireKind(t.Context(), 5, holdPreload, "s1"); !errors.Is(err, ErrPrecautionRefused) {
		t.Fatalf("a preload from a source with the switch off: %v", err)
	}
	for _, id := range []int64{4, 5} {
		if n := len(e.attemptsOf(id)); n != 0 {
			t.Fatalf("channel %d: %d precautionary connections with the switch off", id, n)
		}
	}
}
