//go:build livetest

package live

import (
	"time"
)

// Helpers of the reception tests against the simulator (prefix rcp; stream_helpers_livetest_test.go
// stays as it is).

// rcpScaledKnobs divides the timings of the reception by f like scaledKnobs does for the stream
// management.
func rcpScaledKnobs(f float64) *rcpKnobs {
	k := defaultRcpKnobs()
	d := func(v time.Duration) time.Duration { return time.Duration(float64(v) / f) }
	k.planEvery, k.autoEvery, k.autoTail, k.resumeFit = d(k.planEvery), d(k.autoEvery), d(k.autoTail), d(k.resumeFit)
	for i := range k.resumeRetry {
		k.resumeRetry[i] = d(k.resumeRetry[i])
	}
	k.outageFirst, k.outageEvery, k.outageLate = d(k.outageFirst), d(k.outageEvery), d(k.outageLate)
	k.alertAfter, k.alertEvery = d(k.alertAfter), d(k.alertEvery)
	return &k
}

// rcpWith gives the service of a simulator environment a reception on store.
func rcpWith(store *rcpStore, f float64) envOpt {
	return func(o *Options) {
		o.reception = store
		o.rcpKnobs = rcpScaledKnobs(f)
	}
}

// rcpPermanent returns a store with the channels ids permanent.
func rcpPermanent(ids ...int64) *rcpStore {
	st := &rcpStore{p: receptionPlan{PreloadGlobal: true, Schedules: map[int64]Schedule{}}}
	for _, id := range ids {
		st.strategy(id, StrategyPermanent, 0)
	}
	return st
}

// rcpReasons returns the reasons of the stream of the channel, nil without one.
func (e *env) rcpReasons(id int64) []string {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	if st := e.svc.streams[id]; st != nil && !st.ending && st.isReady() {
		return st.reasonsLocked()
	}
	return nil
}

// rcpDeferral returns the deferral of the channel, nil without one.
func (e *env) rcpDeferral(id int64) *Deferral {
	for _, d := range e.svc.Deferrals() {
		if d.ChannelID == id {
			return &d
		}
	}
	return nil
}
