package live

import (
	"context"
	"errors"
	"hash/maphash"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The checks of resting channels (concept 28 stage 3; streaming 9.5, architecture 5.2, 5.3, 14.2;
// LTV-011.01, .18, .19; AK-L-092). A channel that is received is watched by its signal
// (monitor.go) and needs no check. A resting channel gets a short reception with the hold reason
// check: connect, wait for the tables and the first keyframe, close. The deadline is the one of the
// start (deadlines 1 and 2), and the stream of a check has one attempt, no ladder (5.3). Checks
// run as part of the reception clock (interpretation Z-3), in memory (Z-9), and only for channels
// that deserve them:
//
//   - the favourites of any profile, every idle_check_hours (6 or 24; 0 turns every check off);
//   - a channel with the strategy «zeitgesteuert» once before its window (checkLead, 30 min);
//   - every other visible channel only when the administrator turned idle_check_others on, then at
//     most once a day per channel in the night window (02:00 to 05:00, interpretation Z-7).
//
// At most one check at a time with at least 5 s between two. The brakes of the review of stage 3
// (S1; a time, never a number of connections per source, rule 11): at most 20 checks of favourites
// and other channels together per cycle of idle_check_hours, however many favourites a viewer
// marks, half of them for each while the others are turned on, so neither takes all turns; at least 10 minutes before such a check at a source that
// was checked. A check before a window is bound by neither: more than three channels of one source
// would not fit into its 30 minutes. The one checked longest ago is next, a channel that could not
// be checked keeps its turn, and channels never checked start in another order after each start of
// the server: none is left out for good. The switch «Vorladen für Sender dieser Quelle» does not
// apply to checks (NF-1, DR-29, LTV-017.04). Never for a channel that runs or that the reception
// wants, never at a source a stream receives from right now (the provider's limit is unknown, a
// check could take a viewer's connection), never at a source whose precautionary reception rests
// (pattern A or B) or which is in «Zugang prüfen». An import checks nothing.

// checkOwner is the owner of the holds of the checks.
const checkOwner = "check"

// Why a channel is checked (the code of the event check_ok).
const (
	checkSchedule = "schedule"
	checkFavorite = "favorite"
	checkOther    = "other"
)

// checker runs the checks; the monitor ticks it.
type checker struct {
	m     *monitor
	dirty atomic.Bool // read the candidates at the next tick
	wg    sync.WaitGroup

	// the clock goroutine only
	planAt time.Time
	cfg    model.LiveConfig
	favs   []int64
	others []int64

	// the next start of a window per schedule, computed once per plan of the reception and again
	// when it passed (review of stage 3, S5)
	startsOf  time.Time // the plan of the reception the starts belong to
	nextStart map[int64]time.Time

	// under Service.mu
	busy      bool
	endedAt   time.Time           // the end of the last check that connected
	last      map[int64]time.Time // the last check of a channel
	sourceAt  map[int64]time.Time // the last check at a source
	notBefore map[int64]time.Time // a channel waits for the gap of its source
	cycleAt   time.Time           // the start of the cycle of idle_check_hours
	cycleN    map[string]int      // the checks in the cycle, by why (favorite, other)
	seed      maphash.Seed        // the order of the channels never checked, new at each start
	byID      bool                // that order is the id (tests)
}

// before orders channels checked at the same time (or never).
func (c *checker) before(a, b int64) bool {
	if c.byID {
		return a < b
	}
	return maphash.Comparable(c.seed, a) < maphash.Comparable(c.seed, b)
}

// capOf is the number of checks of why per cycle: the whole cap for the favourites, half for each
// while the other channels are checked too; a check before a window has none.
func (c *checker) capOf(why string) int {
	n := c.m.s.k.mon.checkCap
	switch {
	case why == checkOther:
		return n / 2
	case c.cfg.CheckOthers:
		return n - n/2
	}
	return n
}

func newChecker(m *monitor) *checker {
	c := &checker{m: m, last: map[int64]time.Time{}, sourceAt: map[int64]time.Time{},
		notBefore: map[int64]time.Time{}, nextStart: map[int64]time.Time{}, cycleN: map[string]int{},
		seed: maphash.MakeSeed()}
	c.dirty.Store(true)
	return c
}

// candidate is a channel due for a check.
type candidate struct {
	id   int64
	why  string
	prio int
	last time.Time
}

func (c *checker) tick(now time.Time) {
	s := c.m.s
	k := s.k.mon
	s.mu.Lock()
	idle := !c.busy && (c.endedAt.IsZero() || now.Sub(c.endedAt) >= k.checkPause)
	s.mu.Unlock()
	if !idle || c.m.ctx.Err() != nil {
		return
	}
	if c.dirty.Swap(false) || now.Sub(c.planAt) >= k.checkPlan {
		c.load(now)
	}
	if c.cfg.IdleCheckHours <= 0 {
		return
	}
	starts := c.starts(now)
	s.mu.Lock()
	next, ok := c.nextLocked(now, starts)
	prev, had := c.last[next.id]
	if ok {
		c.busy = true
		c.last[next.id] = now
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		connected, waits := c.run(next)
		s.mu.Lock()
		c.busy = false
		if connected {
			c.endedAt = s.now()
		}
		if waits && c.last[next.id].Equal(now) {
			// It was not checked: the channel keeps its turn for later (notBefore).
			if had {
				c.last[next.id] = prev
			} else {
				delete(c.last, next.id)
			}
		}
		s.mu.Unlock()
	}()
}

// starts returns the next start of a window of every schedule after now, computed once for a plan
// of the reception and again for a schedule whose start passed (review of stage 3, S5: not 30
// looks at the windows per channel and second under Service.mu). On the clock goroutine.
func (c *checker) starts(now time.Time) map[int64]time.Time {
	s := c.m.s
	r := s.rcp
	if r == nil {
		return nil
	}
	if !r.planAt.Equal(c.startsOf) {
		c.startsOf = r.planAt
		clear(c.nextStart)
	}
	s.mu.Lock()
	scheds := r.plan.Schedules
	s.mu.Unlock()
	for id, sc := range scheds {
		if at, ok := c.nextStart[id]; ok && now.Before(at) {
			continue
		}
		c.nextStart[id] = sc.NextStart(now)
	}
	return c.nextStart
}

// load reads the settings and the candidates: the favourites, and at night with the other
// channels turned on every visible channel.
func (c *checker) load(now time.Time) {
	s := c.m.s
	ctx := c.m.ctx
	c.planAt = now
	cfg, err := s.res.Config(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("live check config", "err", err)
		}
		return
	}
	c.cfg = cfg
	c.favs, c.others = nil, nil
	st := s.k.mon.store
	if cfg.IdleCheckHours <= 0 || st == nil {
		return
	}
	if c.favs, err = st.favorites(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("live check favourites", "err", err)
	}
	if cfg.CheckOthers && c.night(now) {
		if c.others, err = st.channels(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("live check channels", "err", err)
		}
	}
}

// night reports whether now is in the night window of the check of the other channels.
func (c *checker) night(now time.Time) bool {
	k := c.m.s.k.mon
	h := now.In(c.zone()).Hour()
	return h >= k.checkNight[0] && h < k.checkNight[1]
}

// zone is the time zone of the night window: the zone of the job windows of the server (review of
// stage 3, L6), or the one the tests set.
func (c *checker) zone() *time.Location {
	if z := c.m.s.k.mon.checkZone; z != nil {
		return z
	}
	return c.m.s.location()
}

// nextLocked returns the channel to check now: a schedule before its window first, then the
// favourites, then the others, each the one checked longest ago first. The favourites and the
// others count against the cap of the cycle; starts are the next window starts of the schedules.
func (c *checker) nextLocked(now time.Time, starts map[int64]time.Time) (candidate, bool) {
	s := c.m.s
	k := s.k.mon
	every := time.Duration(c.cfg.IdleCheckHours) * time.Hour
	if s.k.scale > 1 {
		every = time.Duration(float64(every) / s.k.scale)
	}
	if c.cycleAt.IsZero() || now.Sub(c.cycleAt) >= every {
		c.cycleAt = now
		clear(c.cycleN)
	}
	// The cap holds for both together, also when the others are turned on within a cycle.
	cycle := c.cycleN[checkFavorite] + c.cycleN[checkOther]
	var cands []candidate
	add := func(id int64, why string, prio int, due func(last time.Time, ok bool) bool) {
		last, ok := c.last[id]
		if (prio > 0 && (c.cycleN[why] >= c.capOf(why) || cycle >= k.checkCap)) || now.Before(c.notBefore[id]) {
			return
		}
		if due(last, ok) && c.restingLocked(id) {
			cands = append(cands, candidate{id: id, why: why, prio: prio, last: last})
		}
	}
	if r := s.rcp; r != nil {
		for _, ch := range r.plan.Channels {
			sc, ok := r.plan.Schedules[ch.ScheduleID]
			at := starts[ch.ScheduleID]
			if ch.Strategy != StrategyScheduled || !ok || at.IsZero() || at.Sub(now) > k.checkLead || sc.Active(now) {
				continue
			}
			add(ch.ID, checkSchedule, 0, func(last time.Time, ok bool) bool { return !ok || now.Sub(last) >= k.checkLead })
		}
	}
	for _, id := range c.favs {
		add(id, checkFavorite, 1, func(last time.Time, ok bool) bool { return !ok || now.Sub(last) >= every })
	}
	if c.cfg.CheckOthers && c.night(now) {
		zone := c.zone()
		for _, id := range c.others {
			add(id, checkOther, 2, func(last time.Time, ok bool) bool {
				if !ok {
					return true
				}
				y1, m1, d1 := last.In(zone).Date()
				y2, m2, d2 := now.In(zone).Date()
				return y1 != y2 || m1 != m2 || d1 != d2
			})
		}
	}
	if len(cands) == 0 {
		return candidate{}, false
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.prio != b.prio {
			return a.prio < b.prio
		}
		if !a.last.Equal(b.last) {
			return a.last.Before(b.last)
		}
		return c.before(a.id, b.id)
	})
	return cands[0], true
}

// restingLocked reports a channel that rests: no stream runs on it and the reception neither wants
// it nor keeps it deferred.
func (c *checker) restingLocked(id int64) bool {
	s := c.m.s
	if s.streams[id] != nil {
		return false
	}
	if r := s.rcp; r != nil {
		if _, ok := r.want[id]; ok {
			return false
		}
		if r.deferred[id] != nil {
			return false
		}
	}
	return true
}

// waitLocked lets a channel that was not checked wait until until; it keeps its turn. Marks that
// passed go.
func (c *checker) waitLocked(id int64, until, now time.Time) {
	for other, t := range c.notBefore {
		if !now.Before(t) {
			delete(c.notBefore, other)
		}
	}
	c.notBefore[id] = until
}

// run checks one channel; it reports whether it connected (the pause counts from its end) and
// whether the channel waits (it was not checked and keeps its turn).
func (c *checker) run(cd candidate) (connected, waits bool) {
	s := c.m.s
	ctx := c.m.ctx
	k := s.k.mon
	// A check that could not run comes again after the gap, one before a window after checkPlan.
	later := k.checkSourceGap
	if cd.why == checkSchedule {
		later = k.checkPlan
	}
	entries, err := s.res.Entries(ctx, cd.id)
	s.mu.Lock()
	now := s.now()
	var e Entry
	ok := err == nil
	if ok {
		e, ok = c.allowedLocked(cd.id, entries, now)
	}
	if !ok {
		c.waitLocked(cd.id, now.Add(later), now)
		s.mu.Unlock()
		return false, true
	}
	if at, seen := c.sourceAt[e.SourceID]; cd.why != checkSchedule && seen && now.Sub(at) < k.checkSourceGap {
		c.waitLocked(cd.id, at.Add(k.checkSourceGap), now)
		s.mu.Unlock()
		return false, true
	}
	s.mu.Unlock()
	start := s.now()
	h, err := s.acquireKind(ctx, cd.id, holdCheck, checkOwner)
	if err != nil {
		// No room, a channel gone, the shutdown: a check gives way early and says nothing.
		if !errors.Is(err, ErrPrecautionRefused) && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			var ce *model.LiveCapacityError
			if !errors.As(err, &ce) && !errors.Is(err, model.ErrNotFound) {
				s.log.Warn("live check", "channel_id", cd.id, "err", err)
			}
		}
		s.mu.Lock()
		c.waitLocked(cd.id, now.Add(later), now)
		s.mu.Unlock()
		return false, true
	}
	defer h.Release(EndOther)
	s.mu.Lock()
	c.sourceAt[e.SourceID] = now
	c.cycleN[cd.why]++
	s.mu.Unlock()
	t := time.NewTimer(s.k.firstByte + s.k.runningDeadline(e.GOP) + s.k.endWait)
	defer t.Stop()
	kind, code := EventCheckOK, cd.why
	select {
	case <-h.Ready():
	case <-h.Done():
		kind, code = EventCheckFailed, codeOfErr(h.Err())
	case <-t.C:
		kind, code = EventCheckFailed, "timeout"
	case <-ctx.Done():
		return true, false
	}
	if code == "" {
		code = CodeUnreachable
	}
	s.mu.Lock()
	if end := h.st.endCause; kind == EventCheckFailed && (end == causeGaveWay || end == causePlace) {
		// It gave way to a viewer or a durable channel: no word about the channel, and it keeps
		// its turn.
		c.waitLocked(cd.id, s.now().Add(later), s.now())
		s.mu.Unlock()
		return true, true
	}
	s.monEvent(h.st, kind, code, map[string]any{"reason": cd.why, "ms": s.now().Sub(start).Milliseconds()})
	s.mu.Unlock()
	return true, false
}

// allowedLocked returns the entry a check would connect to (the first usable one, like a new
// stream) and whether the check may run: the channel still rests, its source is not received from
// right now, its precautionary reception does not rest, it is not in «Zugang prüfen».
func (c *checker) allowedLocked(id int64, entries []Entry, now time.Time) (Entry, bool) {
	s := c.m.s
	if !c.restingLocked(id) {
		return Entry{}, false
	}
	for _, e := range entries {
		if e.Skip != "" || now.Before(e.AccessRetryAt) {
			continue
		}
		src := s.sourceLocked(e.SourceID)
		if now.Before(src.accessUntil) {
			continue
		}
		if now.Before(src.restingUntil) || src.single(now) || len(src.open) > 0 {
			return Entry{}, false
		}
		for _, st := range s.streams {
			if !st.ending && st.cur.SourceID == e.SourceID {
				return Entry{}, false
			}
		}
		return e, true
	}
	return Entry{}, false
}
