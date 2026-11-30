package live

import (
	"context"
	"database/sql"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// source is the runtime state of one source (an entry of the source administration, one access):
// its client for the current rule revision, the connections open to it, and what the server
// learned from patterns A and B. It lives in memory only; a restart forgets it (E-28-69 (a)).
// All fields but rev and removed are under Service.mu.
type source struct {
	id      int64
	rev     atomic.Int64 // rule revision in force
	removed atomic.Bool

	client    *ingest.Client
	clientRev int64

	// open holds the streams with a connection to the source right now and when it was built.
	open map[*stream]time.Time
	// closes are the recent ends of connections to the source and whose they were; lastConnect
	// is when the last one was built and by whom.
	closes        []closeMark
	lastConnect   time.Time
	lastConnector *stream

	// Patterns A and B (architecture 5.3): precautionary reception rests until restingUntil;
	// with pattern B single-stream operation holds until singleUntil. patterns counts the
	// periods for the escalation 30 min, 6 h, 24 h; lastPattern restarts it after 7 quiet days.
	restingSince, restingUntil time.Time
	restingPattern             string // rejection, displacement
	singleSince, singleUntil   time.Time
	patterns                   int
	lastPattern                time.Time

	// «Zugang prüfen»: the first rejection 401 or 403 without another connection, and the
	// quarantine with its next attempt and the count of the escalation.
	firstAuthReject time.Time
	accessUntil     time.Time
	accessChecks    int
}

// sourceLocked returns the runtime state of a source, created on first use.
func (s *Service) sourceLocked(id int64) *source {
	src := s.sources[id]
	if src == nil {
		src = &source{id: id, open: map[*stream]time.Time{}}
		s.sources[id] = src
	}
	return src
}

// current reports whether rev is still the rule revision of the source (asked by the receiver
// before every request, security 4.2).
func (src *source) current(rev int64) bool { return !src.removed.Load() && src.rev.Load() == rev }

// clientLocked returns the client of the source for the revision of e, made anew when the
// revision changed. ok false: e is older than what the source is known to have, or the source was
// removed (a race with a change: the entry was resolved before it): the caller resolves again. A
// removed source stays removed; source ids are never used again (AUTOINCREMENT), T-29.
func (s *Service) clientLocked(src *source, e Entry) (*ingest.Client, bool) {
	if src.removed.Load() || e.RulesRev < src.rev.Load() {
		return nil, false
	}
	if e.RulesRev > src.rev.Load() {
		src.rev.Store(e.RulesRev)
	}
	if src.client != nil && src.clientRev != e.RulesRev {
		src.client.Close()
		src.client = nil
	}
	if src.client == nil {
		rev := e.RulesRev
		src.client = s.newClient(ingest.Config{Current: func() bool { return src.current(rev) }, Rules: e.Rules})
		src.clientRev = rev
	}
	return src.client, true
}

// usersLocked counts the streams that use the source now.
func (s *Service) usersLocked(src *source) int {
	n := 0
	for _, st := range s.streams {
		if st.cur.SourceID == src.id {
			n++
		}
	}
	return n
}

// releaseClientLocked closes the client of the source when no stream uses it any more, so that
// no idle connection outlives its streams.
func (s *Service) releaseClientLocked(src *source) {
	if src.client != nil && s.usersLocked(src) == 0 {
		src.client.Close()
		src.client = nil
	}
}

// otherOpenOrRecent: another stream's connection to the source is open, or one closed within the
// window (pattern A). The stream's own previous connection does not count: a source that fails
// after a break is a case for the ladder.
func (src *source) otherOpenOrRecent(st *stream, now time.Time, window time.Duration) bool {
	for o := range src.open {
		if o != st {
			return true
		}
	}
	for _, c := range src.closes {
		if c.st != st && now.Sub(c.at) <= window {
			return true
		}
	}
	return false
}

// closeMark is the end of a connection to a source.
type closeMark struct {
	at time.Time
	st *stream
	// place: the source had taken the connection, so a place becomes free there, at some providers
	// only a few seconds later (5.3). An attempt the source refused has none.
	place bool
	// by is the viewer's stream the place counts for (claimPlaceLocked).
	by *stream
}

// closedLocked records the end of the connection of st; place: the source had taken it. Marks
// older than the window go, except a place a viewer still waits for.
func (src *source) closedLocked(st *stream, place bool, now time.Time, window time.Duration) {
	delete(src.open, st)
	kept := src.closes[:0]
	for _, c := range src.closes {
		if now.Sub(c.at) <= window || c.by.waitsLocked() {
			kept = append(kept, c)
		}
	}
	by := st.placeFor
	st.placeFor = nil
	if !place {
		by = nil
	}
	src.closes = append(kept, closeMark{at: now, st: st, place: place, by: by})
}

// The places a viewer waits for (pattern A, 5.3 «Manche Anbieter geben einen Platz erst kurz nach
// dem Schliessen frei»; second review of stage 3, finding 1). While a connection that closed within
// the window, or closes now, still becomes free for him, no durable channel gives way for him. Each
// such place counts for one viewer only. The source's number of places stays unknown: these are the
// ends of our own connections, in memory, and nothing is reserved at the provider (LTV-017).

// waitsLocked reports a stream that has a consumer and does not end: only for it a place counts.
func (st *stream) waitsLocked() bool { return st != nil && !st.ending && st.consumersLocked() > 0 }

// claimPlaceLocked reports whether a place becomes free for st: the one it counts on already, or
// else the oldest one that counts for nobody, which counts for st from now on.
func (src *source) claimPlaceLocked(st *stream, now time.Time, window time.Duration) bool {
	for o := range src.open {
		if o.ending && o.placeFor == st {
			return true
		}
	}
	free := -1
	for i, c := range src.closes {
		switch {
		case c.place && c.by == st:
			return true
		case free < 0 && c.place && now.Sub(c.at) <= window && !c.by.waitsLocked():
			free = i
		}
	}
	if free >= 0 {
		src.closes[free].by = st
		return true
	}
	for o := range src.open {
		if o != st && o.ending && !o.placeFor.waitsLocked() {
			o.placeFor = st
			return true
		}
	}
	return false
}

// dropPlaceLocked ends the wait of st: the place it counted on counts for another viewer again.
func (src *source) dropPlaceLocked(st *stream) {
	for o := range src.open {
		if o.placeFor == st {
			o.placeFor = nil
		}
	}
	for i := range src.closes {
		if src.closes[i].by == st {
			src.closes[i].by = nil
		}
	}
}

// takePlaceLocked notes that the source took the connection of st. One place that became free is
// gone with it: the one st counted on, else the one of its own last connection, else the oldest one
// that counts for nobody, else the oldest one another viewer waits for (third review of stage 3,
// N1): that viewer no longer counts on it, so a durable channel gives way at his next refusal.
func (src *source) takePlaceLocked(st *stream) {
	taken, claimed := -1, -1
	for i, c := range src.closes {
		switch {
		case !c.place:
		case c.by == st:
			src.closes[i].place, src.closes[i].by = false, nil
			return
		case c.by.waitsLocked():
			if claimed < 0 {
				claimed = i
			}
		case taken < 0, c.st == st && src.closes[taken].st != st:
			taken = i
		}
	}
	for o := range src.open {
		if o.placeFor == st {
			o.placeFor = nil // another place became free first: this one counts for the next viewer
			return
		}
	}
	switch {
	case taken >= 0:
		src.closes[taken].place = false
	case claimed >= 0:
		src.closes[claimed].place, src.closes[claimed].by = false, nil
	}
}

// recentConnector returns another stream that built a connection to the source within the window
// before now (pattern B), and whether there was such a connection at all (the stream may have
// ended since).
func (src *source) recentConnector(st *stream, now time.Time, window time.Duration) (*stream, bool) {
	var best *stream
	var at time.Time
	for o, t := range src.open {
		if o != st && now.Sub(t) <= window && t.After(at) {
			best, at = o, t
		}
	}
	if best != nil {
		return best, true
	}
	recent := src.lastConnector != nil && src.lastConnector != st && now.Sub(src.lastConnect) <= window
	return nil, recent
}

// single reports single-stream operation (pattern B).
func (src *source) single(now time.Time) bool { return now.Before(src.singleUntil) }

// otherConnected returns another stream with an open connection to the source.
func (src *source) otherConnected(st *stream) *stream {
	for o := range src.open {
		if o != st {
			return o
		}
	}
	return nil
}

// markPatternLocked records pattern A (rejection) or B (displacement): precautionary reception
// rests for 30 minutes, after the period ran out and the pattern came again 6 hours, then
// 24 hours; it starts again at 30 minutes after 7 days without a pattern or a change of the
// source. Pattern B also starts single-stream operation for the same period.
func (s *Service) markPatternLocked(src *source, st *stream, pattern string, now time.Time) {
	if !src.lastPattern.IsZero() && now.Sub(src.lastPattern) > s.k.restingReset {
		src.patterns = 0
	}
	src.lastPattern = now
	if now.After(src.restingUntil) {
		d := step(s.k.resting, src.patterns)
		src.patterns++
		src.restingSince, src.restingUntil, src.restingPattern = now, now.Add(d), pattern
		s.event(st, "precaution_resting", pattern, map[string]any{"until": src.restingUntil.UnixMilli()})
	}
	if pattern == patternDisplacement && !src.single(now) {
		src.singleSince, src.singleUntil = now, src.restingUntil
		src.restingPattern = pattern
		s.event(st, "single_stream", "", map[string]any{"until": src.singleUntil.UnixMilli()})
	}
}

// Names of the patterns in the diagnosis (LiveSourceRuntime).
const (
	patternRejection    = "rejection"
	patternDisplacement = "displacement"
)

// accessRejectLocked handles a rejection 401 or 403 for a holder while no other connection of the
// source is open: the first one is a failed attempt on the ladder, the second in a row at least
// 10 s later sets «Zugang prüfen» (a quarantine with a next attempt after 5 min, 30 min, then
// hourly). A rejection on the attempt after a quarantine sets it again with the next step. It
// reports whether the source is in quarantine now.
func (s *Service) accessRejectLocked(src *source, st *stream, rev int64, now time.Time) bool {
	switch {
	case src.accessChecks > 0:
	case src.firstAuthReject.IsZero():
		src.firstAuthReject = now
		return false
	case now.Sub(src.firstAuthReject) < s.k.accessGap:
		return false
	}
	d := step(s.k.accessRetry, src.accessChecks)
	src.accessChecks++
	src.accessUntil = now.Add(d)
	src.firstAuthReject = time.Time{}
	s.event(st, "access_check", "auth_rejected", map[string]any{"retry": src.accessUntil.UnixMilli()})
	s.dbAccess(src.id, func(ctx context.Context, q *liveq.Queries) error {
		_, err := q.SetLiveSourceAccessCheck(ctx, liveq.SetLiveSourceAccessCheckParams{
			ID: src.id, RulesRev: rev, Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true},
			RetryAt: sql.NullInt64{Int64: src.accessUntil.UnixMilli(), Valid: true},
		})
		return err
	})
	return true
}

// accessOKLocked clears the rejections of the source after a connection that delivered.
func (s *Service) accessOKLocked(src *source) {
	src.firstAuthReject = time.Time{}
	if src.accessChecks == 0 {
		return
	}
	src.accessChecks, src.accessUntil = 0, time.Time{}
	s.dbAccess(src.id, func(ctx context.Context, q *liveq.Queries) error {
		_, err := q.ClearLiveSourceAccess(ctx, src.id)
		return err
	})
}

// resetLearnedLocked forgets the patterns and the quarantine of a source the administrator
// changed (04 5.3: the resting period starts again at 30 minutes, «Zugang prüfen» is tried at
// once).
func (src *source) resetLearnedLocked() {
	src.restingSince, src.restingUntil, src.restingPattern = time.Time{}, time.Time{}, ""
	src.singleSince, src.singleUntil = time.Time{}, time.Time{}
	src.patterns, src.lastPattern = 0, time.Time{}
	src.firstAuthReject, src.accessUntil, src.accessChecks = time.Time{}, time.Time{}, 0
}

// runtime is the diagnosis of the source (LiveSourceRuntime); nil when nothing is learned now.
func (src *source) runtime(now time.Time) *model.LiveSourceRuntime {
	if !now.Before(src.restingUntil) && !src.single(now) {
		return nil
	}
	r := &model.LiveSourceRuntime{}
	if now.Before(src.restingUntil) {
		r.RestingSince, r.RestingUntil, r.RestingPattern = src.restingSince, src.restingUntil, src.restingPattern
	}
	if src.single(now) {
		r.SingleSince, r.SingleUntil = src.singleSince, src.singleUntil
	}
	return r
}
