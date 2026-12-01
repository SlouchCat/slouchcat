package live

import (
	"context"
)

// The start of the server (architecture 5.3 «Serverneustart» 4 and 5; LTV-002.12, AK-L-065,
// AK-L-280): the permanent channels and the scheduled ones inside a window start by themselves,
// in the order of their channel number, at most two starts a second and never two at once on the
// same source. The start runs on the reception clock in the background, so /healthz answers
// before the last one. Those the caps do not carry are deferred, and the administrator gets one
// report with their number. «Automatisch» and preloading come from use alone; what the server
// learned from patterns A and B is forgotten (E-28-69 (a)): the runtime state of the sources
// lives in memory only. Recordings that continue (step 3, 11 3.7) do not wait for this clock: the
// planner of package dvr sets their holds «Aufnahme» before Run starts it (main wires it so), each at
// once and without staggering, at the level of a viewer (recording_holds.go); the durable channels
// then start beside them, and one that finds no place is deferred (AK-L-065).

// bootDone ends the first pass once every durable channel wanted at the start has been tried: it
// is held, deferred, or waits on its extended ladder. Then it reports the deferred ones.
func (r *reception) bootDone(ctx context.Context, starts []startReq) {
	s := r.s
	s.mu.Lock()
	if r.planAt.IsZero() {
		s.mu.Unlock()
		return // no plan read yet
	}
	for _, req := range starts {
		if !req.kind.durable() {
			continue
		}
		if r.held[req.channelID] == nil && r.deferred[req.channelID] == nil && r.outage[req.channelID] == nil {
			s.mu.Unlock()
			return // not tried yet
		}
	}
	r.booted = true
	n := 0
	for _, d := range r.deferred {
		if !d.resuming {
			n++
		}
	}
	s.mu.Unlock()
	if n > 0 {
		s.alerts.DeferredAtStart(ctx, n)
	}
}
