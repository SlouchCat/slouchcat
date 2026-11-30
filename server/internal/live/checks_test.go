package live

import (
	"context"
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

// TestCheckBounds (review of stage 3, S1): the checks of resting channels follow the switch
// «Vorladen für Sender dieser Quelle», keep at least 10 minutes between two checks at the same
// source and stay under the cap of checks per cycle of idle_check_hours; a time and a switch,
// never a number of connections per source.
func TestCheckBounds(t *testing.T) {
	e := rcpNew(t, 6, 8)
	e.res.chans[2].entries[0].SourceID = 1           // channels 1 and 2 share source 1
	e.res.chans[3].entries[0].PreloadEnabled = false // source 3 has the switch off
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 6 })
	var mu sync.Mutex
	checked := map[int64][]time.Time{}
	e.s.k.mon.store = chkStore{favs: []int64{1, 2, 3, 4, 5, 6}}
	e.s.k.mon.checkCap = 2
	e.s.k.mon.observe = func(ch int64, kind, _ string) {
		if kind == EventCheckOK || kind == EventCheckFailed {
			mu.Lock()
			checked[ch] = append(checked[ch], e.now())
			mu.Unlock()
		}
	}
	c := e.s.mon.(*monitor).chk
	idle := func() {
		rcpEventually(t, "the check is done", func() bool {
			e.s.mu.Lock()
			defer e.s.mu.Unlock()
			return !c.busy
		})
	}
	run := func(n int) {
		for range n {
			e.tick(6 * time.Second)
			idle()
		}
	}
	got := func() map[int64]int {
		mu.Lock()
		defer mu.Unlock()
		out := map[int64]int{}
		for ch, ts := range checked {
			out[ch] = len(ts)
		}
		return out
	}
	run(20)
	if g := got(); len(g) != 2 || g[1] != 1 || g[4] != 1 {
		t.Fatalf("first cycle: checks %v, want channels 1 and 4 (2 waits for its source, 3 has the switch off, cap 2)", g)
	}
	e.tick(6 * time.Hour)
	idle()
	run(20)
	g := got()
	if g[3] != 0 {
		t.Fatalf("a channel of a source with the switch off was checked: %v", g)
	}
	if g[2] != 1 || g[5] != 1 || len(g) != 4 {
		t.Fatalf("second cycle: checks %v, want 2 and 5 more", g)
	}
	mu.Lock()
	defer mu.Unlock()
	if d := checked[2][0].Sub(checked[1][0]); d < e.s.k.mon.checkSourceGap {
		t.Fatalf("two checks at source 1 within %v", d)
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
