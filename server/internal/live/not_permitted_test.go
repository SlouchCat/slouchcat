package live

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestNotPermittedIsNoOutage: a permanent and a scheduled channel whose targets in the home network
// are not confirmed raise no outage report and no disturbance, also after hours; once the target is
// confirmed and the source then fails, the outage counts from that time.
func TestNotPermittedIsNoOutage(t *testing.T) {
	e := rcpNew(t, 3, 4)
	e.store.set(func(p *receptionPlan) {
		p.Schedules[5] = Schedule{ID: 5, Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 127, Start: 0, End: 1440}}}
	})
	open := map[int64][]Entry{}
	for _, id := range []int64{1, 2} {
		open[id] = slices.Clone(e.res.chans[id].entries)
		blocked := slices.Clone(open[id])
		blocked[0].Skip = "local_not_allowed"
		e.res.setEntries(id, blocked)
	}
	e.store.strategy(1, StrategyPermanent, 0)
	e.store.strategy(2, StrategyScheduled, 5)
	e.s.Reconcile(nil)
	code := func(id int64) string {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		if o := e.s.rcp.outage[id]; o != nil {
			return o.code
		}
		return ""
	}
	reports := func() int {
		e.alerts.mu.Lock()
		defer e.alerts.mu.Unlock()
		return len(e.alerts.outages)
	}
	e.tick(time.Second)
	for _, id := range []int64{1, 2} {
		e.gone(id)
	}
	e.tick(time.Second)
	for range 60 {
		e.tick(2 * time.Minute)
		e.gone(1)
		e.gone(2)
	}
	if code(1) != CodeNotPermitted || code(2) != CodeNotPermitted || reports() != 0 {
		t.Fatalf("codes %q and %q, %d outage reports", code(1), code(2), reports())
	}
	// LA-12 and LA-13 name the missing confirmation instead of an outage.
	ins, err := e.s.Ingests(t.Context(), model.LiveIngestQuery{States: []string{StateNotPermitted}})
	if err != nil || len(ins) != 2 || ins[0].Error != CodeNotPermitted {
		t.Fatalf("ingests not_permitted: %+v, %v", ins, err)
	}
	if ins, _ := e.s.Ingests(t.Context(), model.LiveIngestQuery{States: []string{StateDisturbed}}); len(ins) != 0 {
		t.Fatalf("disturbed: %+v", ins)
	}
	d, err := e.s.Diagnostics(t.Context())
	if err != nil || len(d.Now) != 2 {
		t.Fatalf("diagnosis: %+v, %v", d.Now, err)
	}
	for _, x := range d.Now {
		if x.Kind != model.LiveHealthNotPermitted || !x.NextAttempt.IsZero() {
			t.Fatalf("diagnosis: %+v, want not_permitted without a next attempt", x)
		}
	}
	// Confirmed, but the source gives nothing: an outage from now on, after its 10 minutes.
	e.setMode(1, "reject")
	e.res.setEntries(1, open[1])
	for range 20 {
		e.tick(time.Minute)
		e.gone(1)
		if c := code(1); c != "" && c != CodeNotPermitted {
			break
		}
	}
	if reports() != 0 {
		t.Fatal("an outage report counts the time without a confirmation")
	}
	for range 12 {
		e.tick(time.Minute)
		e.gone(1)
	}
	if n := reports(); n != 1 {
		t.Fatalf("%d reports of the real outage, want 1", n)
	}
}
