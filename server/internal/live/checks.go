package live

import (
	"context"
	"errors"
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
// At most one check at a time with at least 5 s between two; never for a channel that runs or that
// the reception wants, never at a source a stream receives from right now (the provider's limit is
// unknown, a check could take a viewer's connection), never at a source whose precautionary
// reception rests (pattern A or B) or which is in «Zugang prüfen». An import checks nothing.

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

	// under Service.mu
	busy    bool
	endedAt time.Time           // the end of the last check that connected
	last    map[int64]time.Time // the last check of a channel
}

func newChecker(m *monitor) *checker {
	c := &checker{m: m, last: map[int64]time.Time{}}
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
	s.mu.Lock()
	next, ok := c.nextLocked(now)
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
		connected := c.run(next)
		s.mu.Lock()
		c.busy = false
		if connected {
			c.endedAt = s.now()
		}
		s.mu.Unlock()
	}()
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
	h := now.In(k.checkZone).Hour()
	return h >= k.checkNight[0] && h < k.checkNight[1]
}

// nextLocked returns the channel to check now: a schedule before its window first, then the
// favourites, then the others, each the one checked longest ago first.
func (c *checker) nextLocked(now time.Time) (candidate, bool) {
	s := c.m.s
	k := s.k.mon
	every := time.Duration(c.cfg.IdleCheckHours) * time.Hour
	if s.k.scale > 1 {
		every = time.Duration(float64(every) / s.k.scale)
	}
	var cands []candidate
	add := func(id int64, why string, prio int, due func(last time.Time, ok bool) bool) {
		last, ok := c.last[id]
		if due(last, ok) && c.restingLocked(id) {
			cands = append(cands, candidate{id: id, why: why, prio: prio, last: last})
		}
	}
	if r := s.rcp; r != nil {
		for _, ch := range r.plan.Channels {
			sc, ok := r.plan.Schedules[ch.ScheduleID]
			if ch.Strategy != StrategyScheduled || !ok || sc.Active(now) || !startsWithin(sc, now, k.checkLead) {
				continue
			}
			add(ch.ID, checkSchedule, 0, func(last time.Time, ok bool) bool { return !ok || now.Sub(last) >= k.checkLead })
		}
	}
	for _, id := range c.favs {
		add(id, checkFavorite, 1, func(last time.Time, ok bool) bool { return !ok || now.Sub(last) >= every })
	}
	if c.cfg.CheckOthers && c.night(now) {
		zone := k.checkZone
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
		return a.id < b.id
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

// startsWithin reports whether a window of sc starts within lead after now.
func startsWithin(sc Schedule, now time.Time, lead time.Duration) bool {
	step := min(time.Minute, max(lead/30, time.Second))
	for d := step; d <= lead; d += step {
		if sc.Active(now.Add(d)) {
			return true
		}
	}
	return false
}

// run checks one channel; it reports whether it connected (the pause counts from its end).
func (c *checker) run(cd candidate) bool {
	s := c.m.s
	ctx := c.m.ctx
	entries, err := s.res.Entries(ctx, cd.id)
	if err != nil {
		return false
	}
	s.mu.Lock()
	e, ok := c.allowedLocked(cd.id, entries, s.now())
	s.mu.Unlock()
	if !ok {
		return false
	}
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
		return false
	}
	defer h.Release(EndOther)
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
		return true
	}
	if code == "" {
		code = CodeUnreachable
	}
	s.mu.Lock()
	s.monEvent(h.st, kind, code, map[string]any{"reason": cd.why, "ms": s.now().Sub(start).Milliseconds()})
	s.mu.Unlock()
	return true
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
