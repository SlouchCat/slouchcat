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

// TestPermissionTakesEffectAtOnce (second review of stage 3, finding 8; 04 5.3 «verbindet … sofort
// neu»): a permanent channel has waited for hours for the confirmation of its target, its next try
// is up to 15 minutes away. Whatever tells the live service about the confirmation, the channel
// connects within 5 s. A channel that still waits makes no start of it.
func TestPermissionTakesEffectAtOnce(t *testing.T) {
	for name, tell := range map[string]func(s *Service){
		"SourceChanged": func(s *Service) { s.SourceChanged(1, 2, false) },
		"SourceTouched": func(s *Service) { s.SourceTouched(1) },
		"Reconcile":     func(s *Service) { s.Reconcile(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			const channels = 12
			e := rcpNew(t, channels, 16)
			e.res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 512 })
			var open []Entry
			for id := int64(1); id <= channels; id++ {
				es := slices.Clone(e.res.chans[id].entries)
				es[0].SourceID = 1
				if id == channels {
					open = slices.Clone(es)
				}
				es[0].Skip = "local_not_allowed"
				e.res.setEntries(id, es)
				e.store.strategy(id, StrategyPermanent, 0)
			}
			e.s.Reconcile(nil)
			waiting := func() (n int) {
				e.s.mu.Lock()
				defer e.s.mu.Unlock()
				for _, o := range e.s.rcp.outage {
					if o.code == CodeNotPermitted {
						n++
					}
				}
				return n
			}
			for end := e.now().Add(3 * time.Hour); e.now().Before(end); {
				e.tick(30 * time.Second)
				for id := int64(1); id <= channels; id++ {
					e.gone(id)
				}
			}
			if n := waiting(); n != channels || e.connects.Load() != 0 {
				t.Fatalf("%d channels wait, %d connections", n, e.connects.Load())
			}
			open[0].RulesRev = 2
			e.res.setEntries(channels, open)
			calls := e.res.channelCalls(1)
			tell(e.s)
			e.within5s("the confirmed channel connects", func() bool { return e.running()[channels] != nil })
			if n := e.res.channelCalls(1) - calls; n != 0 {
				t.Errorf("%d starts of a channel that still waits", n)
			}
			if n := waiting(); n != channels-1 {
				t.Errorf("%d channels wait, want %d", n, channels-1)
			}
		})
	}
}

// TestPermissionDuringTheAttempt (finding 8): the confirmation comes while the start of a waiting
// channel has read its entries and not used them yet. It connects within 5 s all the same.
func TestPermissionDuringTheAttempt(t *testing.T) {
	e := rcpNew(t, 1, 4)
	open := slices.Clone(e.res.chans[1].entries)
	open[0].RulesRev = 2
	blocked := slices.Clone(e.res.chans[1].entries)
	blocked[0].Skip = "local_not_allowed"
	e.res.setEntries(1, blocked)
	e.store.strategy(1, StrategyPermanent, 0)
	reads, used := 0, make(chan struct{})
	e.res.mu.Lock()
	e.res.read = func(int64) {
		e.res.mu.Lock()
		reads++
		second := reads == 2 // the first is the admission, the second the attempt of the stream
		e.res.mu.Unlock()
		if second {
			e.res.setEntries(1, open)
			e.s.SourceChanged(1, 2, false)
			close(used)
		}
	}
	e.res.mu.Unlock()
	e.s.Reconcile(nil)
	e.tick(time.Second)
	<-used
	e.within5s("the channel connects", func() bool { return e.connects.Load() > 0 })
}
