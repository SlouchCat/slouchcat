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
//   - source_rejected: when no connection of a viewer or another durable channel to its source
//     was open for 60 s; yielded for the one connection of a source: both;
//   - the longest deferred first, at most two starts a second;
//   - a restart frees only what a durable channel may free, preloads, «automatisch» and checks
//     (steps 0 to 3 of 8.2, the dry run of the criterion at the same level; review of stage 3,
//     M3), never a viewer or another durable channel, so it never disturbs a viewer;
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

	sourceID  int64     // the source that refused, or whose one connection it gave up; 0: none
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
// is the source whose one connection it gives up (giveWayLocked), 0 when it gives up its place.
func (s *Service) yieldLocked(st *stream, sourceID int64) {
	r := s.rcp
	if r == nil {
		return
	}
	for h := range st.holds {
		if h.kind.durable() && h.owner == receptionOwner {
			if d := r.deferred[st.channelID]; d != nil && d.resuming {
				d.resuming = false // a restart that runs and yields is a new deferral
				delete(r.deferred, st.channelID)
			}
			r.deferLocked(st.channelID, h.kind, DeferYielded, sourceID, st.ring, s.now())
			return
		}
	}
}

// resumeDueLocked updates the criterion of a deferral and reports whether its restart is due.
func (r *reception) resumeDueLocked(d *Deferral, now time.Time) bool {
	if d.resuming {
		return false
	}
	s := r.s
	holds := true
	if src := s.sources[d.sourceID]; d.sourceID != 0 && src != nil {
		for o := range src.open {
			if o.stepLocked() >= stepDurable { // precautionary connections give way to it
				holds = false
			}
		}
	}
	if holds && d.Cause != DeferSourceRejected {
		ring := d.ring
		if ring <= 0 {
			ring = hub.Reservation(0, hub.MinLength)
		}
		holds = s.fitsLocked(s.limits, ring, levelDurable)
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
// disturbed); the caller adds names and numbers.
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
		out = append(out, model.LiveIngest{ChannelID: ch, State: StateDisturbed, Reasons: []string{string(kind)},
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
