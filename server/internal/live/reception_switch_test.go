package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// twoSources gives channel id two entries: rank 1 on source 21 and rank 2 on source 22, with their
// switches «Vorladen für Sender dieser Quelle».
func (e *rcpEnv) twoSources(id int64, firstOn, secondOn bool) {
	e.t.Helper()
	a := e.res.chans[id].entries[0]
	b := a
	a.StreamID, a.SourceID, a.PreloadEnabled = id*100+21, 21, firstOn
	b.StreamID, b.SourceID, b.Rank, b.PreloadEnabled = id*100+22, 22, 2, secondOn
	e.res.setEntries(id, []Entry{a, b})
}

// sourceOf returns the source the stream of the channel receives from, 0 without one that runs.
func (e *rcpEnv) sourceOf(id int64) int64 {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	if st := e.s.streams[id]; st != nil && !st.ending && st.isReady() {
		return st.cur.SourceID
	}
	return 0
}

// zap lets a session switch to channel cur in the list of the channels 1 to n, with the preloading on.
func (e *rcpEnv) zap(session string, cur, n int64) {
	e.t.Helper()
	e.res.setConfig(func(c *model.LiveConfig) { c.Preload, c.PreloadPerDirection, c.PreloadMax = true, 1, 4 })
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	e.s.zapped(zap{session: session, channel: cur, dir: model.LiveTuneNext,
		list: zapList{key: model.LiveZapAll, channels: func(context.Context) ([]int64, error) { return ids, nil }}})
}

// within ticks the clock a second at a time until cond holds, at most 5 times (5.3: a change takes
// effect within 5 s); the preloading works beside the clock, so each tick gives it time.
func (e *rcpEnv) within5s(what string, cond func() bool) {
	e.t.Helper()
	for range 5 {
		e.tick(time.Second)
		deadline := time.Now().Add(500 * time.Millisecond)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	e.t.Fatalf("not within 5 s of the set clock: %s; running %v", what, e.running())
}

// TestSwitchOffMovesPrecaution (second review of stage 3, finding 2; E-28-02 (b), NF-2, 04 5.3 and
// 6.1, AK-L-358): a channel with entries of the sources A and B, both with the switch on, is held
// «automatisch» or preloaded through A. A's switch goes off: the hold leaves A within 5 s and runs
// through B. A viewer keeps A; what is precautionary leaves with him. Without another source with
// the switch on it ends.
func TestSwitchOffMovesPrecaution(t *testing.T) {
	kinds := map[string]func(e *rcpEnv){
		ReasonAutomatic: func(e *rcpEnv) {
			release, err := e.s.AdmitSession(e.t.Context())
			if err != nil {
				e.t.Fatal(err)
			}
			e.t.Cleanup(release)
			e.store.strategy(2, StrategyAutomatic, 0)
			e.s.Reconcile(nil)
		},
		ReasonPreload: func(e *rcpEnv) {
			e.viewer(1, "zapper")
			e.zap("zapper", 1, 2)
		},
	}
	for reason, start := range kinds {
		t.Run(reason, func(t *testing.T) {
			e := rcpNew(t, 2, 8)
			e.twoSources(2, true, true)
			start(e)
			e.within5s("held through source 21", func() bool {
				return e.sourceOf(2) == 21 && slices.Equal(e.running()[2], []string{reason})
			})

			e.twoSources(2, false, true)
			e.s.SourceTouched(21)
			e.s.Reconcile(nil)
			e.within5s("held through source 22", func() bool {
				return e.sourceOf(2) == 22 && slices.Equal(e.running()[2], []string{reason})
			})

			e.twoSources(2, false, false)
			e.s.SourceTouched(22)
			e.s.Reconcile(nil)
			e.within5s("held through no source", func() bool { return e.running()[2] == nil })
		})

		t.Run(reason+" beside a viewer", func(t *testing.T) {
			e := rcpNew(t, 2, 8)
			e.twoSources(2, true, true)
			start(e)
			e.within5s("held through source 21", func() bool { return e.sourceOf(2) == 21 })
			v := e.viewer(2, "v")
			e.twoSources(2, false, true)
			e.s.SourceTouched(21)
			e.s.Reconcile(nil)
			for range 5 {
				e.tick(time.Second)
			}
			if v.Err() != nil || e.sourceOf(2) != 21 {
				t.Fatalf("the viewer lost his source: %v, source %d", v.Err(), e.sourceOf(2))
			}
			v.Release(EndOther)
			e.within5s("held through source 22", func() bool {
				return e.sourceOf(2) == 22 && slices.Equal(e.running()[2], []string{reason})
			})
		})
	}
}

// TestSwitchOffDuringAttempt (finding 2): a switch that goes off between the read of the entries of
// an attempt and their use counts for that attempt too.
func TestSwitchOffDuringAttempt(t *testing.T) {
	e := rcpNew(t, 1, 8)
	e.twoSources(1, true, true)
	reads, used := 0, make(chan struct{})
	e.res.mu.Lock()
	e.res.read = func(int64) {
		e.res.mu.Lock()
		reads++
		second := reads == 2 // the first is the admission, the second the attempt of the stream
		e.res.mu.Unlock()
		if second {
			e.twoSources(1, false, true)
			e.s.Reconcile(nil)
			e.s.refreshSwitches(t.Context()) // the tick of the clock comes before the attempt goes on
			close(used)
		}
	}
	e.res.mu.Unlock()
	if _, err := e.s.acquireKind(t.Context(), 1, holdPreload, "s1"); err != nil {
		t.Fatal(err)
	}
	<-used
	rcpEventually(t, "the preload runs", func() bool { return e.sourceOf(1) != 0 })
	if got := e.sourceOf(1); got != 22 {
		t.Fatalf("preloaded through source %d, want 22", got)
	}
}

// stateOf returns the state of the stream of the channel, "" without one that does not end.
func (e *rcpEnv) stateOf(id int64) string {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	if st := e.s.streams[id]; st != nil && !st.ending {
		return st.state
	}
	return ""
}

// TestGraceOutlivesRefusedPrecaution (second review of stage 3, finding 5; 04 5.3 «Freigabe»): a
// viewer left a channel on a source with the switch off, its stream stays in grace. A preload or
// «automatisch» that is refused (the switch is off, the other source rests, a deferred channel
// waits, no room) ends nothing. One that may start through the other source takes its place.
func TestGraceOutlivesRefusedPrecaution(t *testing.T) {
	for name, c := range map[string]struct {
		secondOn bool
		prepare  func(e *rcpEnv)
		moves    bool
	}{
		"the switch is off everywhere": {},
		"the other source rests": {secondOn: true, prepare: func(e *rcpEnv) {
			e.s.mu.Lock()
			defer e.s.mu.Unlock()
			e.s.sourceLocked(22).restingUntil = e.now().Add(time.Hour)
		}},
		"a deferred channel waits": {secondOn: true, prepare: func(e *rcpEnv) {
			e.s.mu.Lock()
			defer e.s.mu.Unlock()
			e.s.rcp.deferLocked(2, holdPermanent, DeferCapacity, 0, 0, e.now())
		}},
		"no room": {secondOn: true, prepare: func(e *rcpEnv) {
			e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 1 })
			e.viewer(3, "other")
		}},
		"allowed": {secondOn: true, moves: true},
	} {
		for _, kind := range []holdKind{holdPreload, holdAutomatic} {
			t.Run(name+", "+string(kind), func(t *testing.T) {
				e := rcpNew(t, 3, 8)
				e.twoSources(1, false, c.secondOn)
				v := e.viewer(1, "v")
				v.Release(EndByViewer)
				if c.prepare != nil {
					c.prepare(e)
				}
				h, err := e.s.acquireKind(t.Context(), 1, kind, "p")
				if !c.moves {
					if err == nil || e.stateOf(1) != StateGrace {
						t.Fatalf("after a refused %s (%v): state %q, want %q", kind, err, e.stateOf(1), StateGrace)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				rcpEventually(t, "it runs through the other source", func() bool { return e.sourceOf(1) == 22 })
				h.Release(EndOther)
			})
		}
	}
}

// TestPausedAutomaticLeavesTheGrace (finding 5): while «automatisch» pauses (a deferred channel
// waits for a place) or its source rests, it does not hang itself on the stream of a viewer again
// and again: when the viewer leaves, the stream stays in grace.
func TestPausedAutomaticLeavesTheGrace(t *testing.T) {
	for name, pause := range map[string]func(e *rcpEnv){
		"a deferred channel waits": func(e *rcpEnv) {
			e.s.rcp.deferLocked(2, holdPermanent, DeferCapacity, 0, 0, e.now())
		},
		"the source rests": func(e *rcpEnv) {
			e.s.sourceLocked(1).restingUntil = e.now().Add(time.Hour)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := rcpNew(t, 3, 8)
			release, err := e.s.AdmitSession(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			e.store.strategy(1, StrategyAutomatic, 0)
			if name == "a deferred channel waits" {
				e.store.strategy(2, StrategyPermanent, 0)
			}
			e.s.mu.Lock()
			pause(e)
			e.s.mu.Unlock()
			v := e.viewer(1, "v")
			for range 5 {
				e.tick(time.Second)
				if got := e.running()[1]; !slices.Equal(got, []string{ReasonViewer}) {
					t.Fatalf("with the viewer: %v", got)
				}
			}
			v.Release(EndByViewer)
			for range 5 {
				e.tick(time.Second)
				if got := e.stateOf(1); got != StateGrace {
					t.Fatalf("after the viewer left: state %q, want %q", got, StateGrace)
				}
			}
		})
	}
}
