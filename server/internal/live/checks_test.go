package live

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// chkStore is a monitorStore with fixed favourites.
type chkStore struct{ favs []int64 }

func (chkStore) trackFlags(context.Context, int64) (bool, bool, error) { return false, false, nil }
func (f chkStore) favorites(context.Context, time.Time) ([]int64, error) {
	return slices.Clone(f.favs), nil
}
func (chkStore) channels(context.Context) ([]int64, error) { return nil, nil }

// chkEnv is a reception environment with n channels, channel i on source i, whose checks are
// counted; favs are the favourites.
func chkEnv(t *testing.T, n int, favs ...int64) (e *rcpEnv, run func(ticks int), got func() map[int64]int) {
	t.Helper()
	e = rcpNew(t, n, 8)
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 6 })
	var mu sync.Mutex
	checked := map[int64]int{}
	e.s.k.mon.store = chkStore{favs: favs}
	e.s.k.mon.observe = func(ch int64, kind, _ string) {
		if kind == EventCheckOK || kind == EventCheckFailed {
			mu.Lock()
			checked[ch]++
			mu.Unlock()
		}
	}
	c := e.s.mon.(*monitor).chk
	c.byID = true
	run = func(ticks int) {
		for range ticks {
			e.tick(6 * time.Second)
			rcpEventually(t, "the check is done", func() bool {
				e.s.mu.Lock()
				defer e.s.mu.Unlock()
				return !c.busy
			})
		}
	}
	return e, run, func() map[int64]int {
		mu.Lock()
		defer mu.Unlock()
		return maps.Clone(checked)
	}
}

// TestCheckCapRotates (review of stage 3, S1): at most checkCap checks per cycle of
// idle_check_hours, the one checked longest ago first, so every favourite gets its turn; with the
// other channels turned on each of the two has half of the cap, so neither takes all turns. The
// order of channels never checked differs between two starts of the server.
func TestCheckCapRotates(t *testing.T) {
	e, run, got := chkEnv(t, 5, 1, 2, 3, 4, 5)
	e.s.k.mon.checkCap = 2
	for _, want := range []map[int64]int{{1: 1, 2: 1}, {1: 1, 2: 1, 3: 1, 4: 1}, {1: 2, 2: 1, 3: 1, 4: 1, 5: 1}} {
		run(20)
		if g := got(); !maps.Equal(g, want) {
			t.Fatalf("checks %v, want %v", g, want)
		}
		e.clock.Add(int64(6 * time.Hour))
	}

	c := e.s.mon.(*monitor).chk
	c.cfg.CheckOthers = true
	e.s.k.mon.checkCap = 20
	if f, o, w := c.capOf(checkFavorite), c.capOf(checkOther), c.cycleN[checkSchedule]; f != 10 || o != 10 || w != 0 {
		t.Fatalf("caps %d and %d", f, o)
	}
	order := func() (out []bool) {
		x := newChecker(e.s.mon.(*monitor))
		for id := int64(1); id < 64; id++ {
			out = append(out, x.before(id, id+1))
		}
		return out
	}
	if slices.Equal(order(), order()) {
		t.Fatal("the same order after each start of the server")
	}
}

// TestCheckSourceGap (review of stage 3, S1): at least 10 minutes between two checks of favourites
// at one source; the channel that waits keeps its turn. A check before a window does not wait:
// five channels of one source are all checked in the 30 minutes before it.
func TestCheckSourceGap(t *testing.T) {
	e, run, got := chkEnv(t, 2, 1, 2)
	e.res.chans[2].entries[0].SourceID = 1
	run(95) // 9.5 minutes
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("checks within the gap: %v", g)
	}
	run(10)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1, 2: 1}) {
		t.Fatalf("checks after the gap: %v", g)
	}

	e, run, got = chkEnv(t, 5)
	e.store.set(func(p *receptionPlan) { // rcpStart is Monday 12:00
		p.Schedules[5] = Schedule{ID: 5, Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 127, Start: 12*60 + 25, End: 13 * 60}}}
	})
	for id := int64(1); id <= 5; id++ {
		e.res.chans[id].entries[0].SourceID = 1
		e.store.strategy(id, StrategyScheduled, 5)
	}
	e.s.Reconcile(nil)
	run(100)
	if g := got(); len(g) != 5 {
		t.Fatalf("checked before the window: %v, want all five channels of the source", g)
	}
}

// TestCheckGivesWay (review of stage 3, H1, S1): a check that gives way to a viewer is no result,
// and the channel keeps its turn.
func TestCheckGivesWay(t *testing.T) {
	e, run, got := chkEnv(t, 2, 1)
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 1 })
	e.setMode(1, "wait")
	e.tick(6 * time.Second)
	rcpEventually(t, "the check connects", func() bool { return e.running()[1] != nil })
	h := e.viewer(2, "s2")
	e.gone(1)
	run(5)
	if g := got(); len(g) != 0 {
		t.Fatalf("a check that gave way is a result: %v", g)
	}
	h.Release(EndOther)
	e.gone(2)
	e.setMode(1, "")
	run(105)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("after the viewer left: %v, want one check of channel 1", g)
	}
}

// TestCheckZone (review of stage 3, L6): the night window of the checks counts in the zone of the
// job windows of the server, not in the zone of the process.
func TestCheckZone(t *testing.T) {
	z := time.FixedZone("Jobs", -5*3600)
	s := New(Options{Resolver: newFakeRes(), Location: func() *time.Location { return z }})
	if got := s.mon.(*monitor).chk.zone(); got != z {
		t.Fatalf("zone of the night window %v, want the zone of the job windows", got)
	}
}
