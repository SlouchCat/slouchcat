package live

import (
	"context"
	"sort"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// «Zurückgestellt» (architecture 5.1, 5.3; E-28-30 (a)): the hold of a durable channel stays, but
// there is no connection and no ring, and it takes no place. It comes two ways: a durable channel
// cannot start (cause capacity, memory, source_rejected), or a running one without a consumer gave
// way to a viewer (yielded, admission.go step 5). It comes back by itself:
//
//   - capacity, memory, yielded: when the admission would have succeeded for 60 s without a break
//     (checked at every tick of the clock, so at every release and at least once a minute);
//   - source_rejected (the source refused, or a viewer needed its connection): when no other
//     connection to its source was open for 60 s;
//   - the longest deferred first, at most two starts a second;
//   - a restart counts like a precautionary attempt (5.3 rule 2, AK-L-337): it frees nothing,
//     does not retry at once and opens no second connection in single-stream operation, so it
//     never disturbs a viewer. So that nothing precautionary keeps it away, no preload,
//     «automatisch» or check starts while it waits for something they would take, and
//     «automatisch» pauses; a preload or check that runs already goes on to its own end. For the
//     cause source_rejected that holds for its source only, and not while another durable channel
//     is connected there; a channel that does not fit beside the other durable ones keeps nothing
//     away (deferralWaitsLocked; review of stage 3, M3; second review, finding 4);
//   - a restart that gives way before it runs leaves the channel deferred as it was;
//   - after a failed restart it stays deferred, the next try after 60 s, 5 min, then every 15 min,
//     whatever made it fail (review of stage 3, M2);
//   - a viewer who tunes to the channel starts it as for any viewer, and the durable hold hangs
//     itself on that stream (attachLocked).
//
// It is never stored (interpretation Z-9): a restart of the server computes it anew.

// Deferral is a deferred durable channel (LiveIngest.deferred, LiveDiagnostics.deferred).
type Deferral struct {
	ChannelID   int64
	Reason      string // the hold reason: permanent or scheduled
	Cause       string // DeferCapacity, DeferSourceRejected, DeferMemory, DeferYielded
	Since       time.Time
	Attempts    int       // failed restarts
	NextAttempt time.Time // the earliest restart; zero: as soon as the criterion holds 60 s

	sourceID  int64     // the source that refused or whose connection it gave up (source_rejected)
	ring      int64     // the ring it had, for the criterion (0: the least ring)
	fitSince  time.Time // since when the criterion holds; zero: it does not
	resuming  bool      // a restart runs
	alertedAt time.Time
}

// deferLocked defers a durable channel, or notes a failed restart of one that is deferred.
func (r *reception) deferLocked(ch int64, kind holdKind, cause string, sourceID, ring int64, now time.Time) {
	d := r.deferred[ch]
	if d != nil && d.resuming {
		d.resuming = false
		d.Attempts++
		d.NextAttempt = now.Add(step(r.k.resumeRetry, d.Attempts-1))
		d.Cause, d.sourceID, d.fitSince = cause, sourceID, time.Time{}
		if ring > 0 {
			d.ring = ring
		}
		r.event(ch, EventResumeFailed, cause, map[string]any{"attempts": d.Attempts})
		return
	}
	if d != nil {
		return
	}
	r.deferred[ch] = &Deferral{ChannelID: ch, Reason: string(kind), Cause: cause, Since: now, sourceID: sourceID, ring: ring}
	delete(r.outage, ch)
	r.event(ch, EventDeferred, cause, nil)
}

// resumedLocked notes that a deferred channel runs again.
func (r *reception) resumedLocked(ch int64, d *Deferral) {
	delete(r.deferred, ch)
	r.event(ch, EventResumed, d.Cause, map[string]any{"attempts": d.Attempts})
}

// yieldLocked defers the durable channel of st, which gives way to a viewer (8.2 step 5). sourceID
// is the source whose connection it gives up (giveWayLocked, then the cause is the source, 04 5.3),
// 0 when it gives up its place.
func (s *Service) yieldLocked(st *stream, sourceID int64) {
	r := s.rcp
	if r == nil {
		return
	}
	for h := range st.holds {
		if h.kind.durable() && h.owner == receptionOwner {
			cause := DeferYielded
			if sourceID != 0 {
				cause = DeferSourceRejected
			}
			if d := r.deferred[st.channelID]; d != nil && d.resuming {
				d.resuming = false
				if !st.isReady() {
					// A restart that gives way before it runs: the channel was not received in
					// between, so it stays deferred since then and is reported (E-28-32; second
					// review of stage 3, finding 9). It is no failed restart (5.3 rule 3), so the
					// log says it was deferred again (third review, N4).
					d.Cause, d.sourceID, d.ring, d.fitSince = cause, sourceID, st.ring, time.Time{}
					r.event(st.channelID, EventDeferred, cause, nil)
					return
				}
				r.resumedLocked(st.channelID, d) // it ran: giving way now is a new deferral
			}
			r.deferLocked(st.channelID, h.kind, cause, sourceID, st.ring, s.now())
			return
		}
	}
}

// ringLocked is the ring the restart needs.
func (d *Deferral) ringLocked() int64 {
	if d.ring > 0 {
		return d.ring
	}
	return hub.Reservation(0, hub.MinLength)
}

// deferralWaitsLocked reports whether a deferred channel waits for what a precautionary start would
// take: its source (sourceID, for the cause source), or a place it gets once the viewers leave. A
// channel that does not fit beside the other durable ones waits for nothing and blocks nothing, and
// neither does one whose source another durable channel is connected to: its criterion cannot hold
// (second review of stage 3, finding 4). sourceID 0: only the place (the pause of «automatisch»).
func (s *Service) deferralWaitsLocked(sourceID int64) bool {
	if s.rcp == nil || len(s.rcp.deferred) == 0 {
		return false
	}
	ingests, rings := 0, s.buffers
	for _, st := range s.streams {
		if !st.ending && st.durableLocked() {
			ingests++
			rings += st.ring
		}
	}
	for _, d := range s.rcp.deferred {
		if d.Cause == DeferSourceRejected {
			if sourceID != 0 && d.sourceID == sourceID && !s.sourceLocked(sourceID).durableOpenLocked() {
				return true
			}
			continue
		}
		if ingests < s.limits.maxIngests && float64(rings-s.buffers+d.ringLocked()) <= ringShare*float64(s.limits.budget) &&
			rings+d.ringLocked() <= s.limits.budget {
			return true
		}
	}
	return false
}

// durableOpenLocked reports a durable channel with an open connection to the source.
func (src *source) durableOpenLocked() bool {
	for st := range src.open {
		if !st.ending && st.durableLocked() {
			return true
		}
	}
	return false
}

// resumeDueLocked updates the criterion of a deferral and reports whether its restart is due.
func (r *reception) resumeDueLocked(d *Deferral, now time.Time) bool {
	if d.resuming {
		return false
	}
	s := r.s
	var holds bool
	if d.Cause == DeferSourceRejected {
		src := s.sources[d.sourceID]
		holds = src == nil || len(src.open) == 0
	} else {
		holds = s.fitsLocked(s.limits, d.ringLocked(), levelPrecaution)
	}
	switch {
	case !holds:
		d.fitSince = time.Time{}
		return false
	case d.fitSince.IsZero():
		d.fitSince = now
	}
	return now.Sub(d.fitSince) >= r.k.resumeFit && !now.Before(d.NextAttempt)
}

// sortResumes orders the restarts: the longest deferred first.
func sortResumes(reqs []startReq, deferred map[int64]*Deferral) {
	sort.SliceStable(reqs, func(i, j int) bool {
		return deferred[reqs[i].channelID].Since.Before(deferred[reqs[j].channelID].Since)
	})
}

// event writes an event of the reception for a channel without a stream of its own.
func (r *reception) event(ch int64, kind, code string, detail map[string]any) {
	r.s.event(&stream{channelID: ch}, kind, code, detail)
}

// alert reports the channels deferred for more than 10 minutes, each again after an hour while it
// stays deferred (E-28-32 (A); notify debounces per channel and hour as well). The reports of one
// tick go as one bundle, and a deferral counts as reported only once the bundle was taken (review
// of stage 3, S3).
func (r *reception) alert(ctx context.Context, now time.Time) {
	s := r.s
	var out []DeferredReport
	var ds []*Deferral
	s.mu.Lock()
	for ch, d := range r.deferred {
		if now.Sub(d.Since) < r.k.alertAfter || (!d.alertedAt.IsZero() && now.Sub(d.alertedAt) < r.k.alertEvery) {
			continue
		}
		out = append(out, DeferredReport{ChannelID: ch, Cause: d.Cause, Since: d.Since})
		ds = append(ds, d)
	}
	s.mu.Unlock()
	if len(out) == 0 || !s.alerts.Deferred(ctx, out) {
		return
	}
	s.mu.Lock()
	for _, d := range ds {
		d.alertedAt = now
	}
	s.mu.Unlock()
}

// Deferrals returns the deferred channels (listLiveIngests, getLiveDiagnostics, getLiveOverview),
// the longest deferred first. A channel whose restart runs is not deferred.
func (s *Service) Deferrals() []Deferral {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rcp == nil {
		return nil
	}
	out := make([]Deferral, 0, len(s.rcp.deferred))
	for _, d := range s.rcp.deferred {
		if !d.resuming {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].ChannelID < out[j].ChannelID
	})
	return out
}

// waitingLocked returns the durable channels without a receiver as rows of listLiveIngests: the
// deferred ones (state deferred) and those on their extended ladder after an outage (state
// disturbed) or without a confirmed target (state not_permitted); the caller adds names and numbers.
func (s *Service) waitingLocked() []model.LiveIngest {
	r := s.rcp
	if r == nil {
		return nil
	}
	var out []model.LiveIngest
	for ch, d := range r.deferred {
		if d.resuming || s.streams[ch] != nil {
			continue
		}
		out = append(out, model.LiveIngest{ChannelID: ch, State: StateDeferred, Reasons: []string{d.Reason},
			Since: d.Since, ScheduleName: s.scheduleNameLocked(ch),
			Deferred: &model.LiveDeferral{Cause: d.Cause, Since: d.Since, Attempts: d.Attempts, NextAttempt: d.NextAttempt}})
	}
	for ch, o := range r.outage {
		if s.streams[ch] != nil {
			continue
		}
		kind := r.want[ch]
		state := StateDisturbed
		if o.code == CodeNotPermitted {
			state = StateNotPermitted
		}
		out = append(out, model.LiveIngest{ChannelID: ch, State: state, Reasons: []string{string(kind)},
			Since: o.since, Error: o.code, Attempt: o.attempts, ScheduleName: s.scheduleNameLocked(ch)})
	}
	return out
}

// scheduleNameLocked returns the name of the schedule that holds the channel in its window now
// (LiveIngest.scheduleName), "" otherwise.
func (s *Service) scheduleNameLocked(ch int64) string {
	r := s.rcp
	if r == nil || r.want[ch] != holdScheduled {
		return ""
	}
	for _, c := range r.plan.Channels {
		if c.ID == ch {
			return r.plan.Schedules[c.ScheduleID].Name
		}
	}
	return ""
}
