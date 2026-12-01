package live

import (
	"cmp"
	"context"
	"errors"
	"hash/maphash"
	"slices"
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
// run as part of the reception clock (interpretation Z-3), and only for channels that deserve them:
//
//   - the favourites of any profile, every idle_check_hours (24 as shipped, or 6; 0 turns every
//     check off);
//   - a channel with the strategy «zeitgesteuert» before its window (checkLead, 30 min);
//   - every other visible channel only when the administrator turned idle_check_others on, then at
//     most once a day per channel in the night window (02:00 to 05:00, interpretation Z-7);
//   - since stage 5 a channel with a recording that starts writing within 24 hours (AK-L-092 (2),
//     interpretation Z-14): like a favourite, with its interval and under the same caps. Its check
//     is stored with the reason favorite (live_channel_checks.reason knows no other value; the
//     table is the one of stage 3).
//
// A channel is never checked again before idle_check_hours passed since its last check, whatever
// the reason, and the other channels never before 24 hours. So with the factory value every channel
// is checked at most once in any 24 hours, and the checks in 24 hours never outnumber the channels
// that deserve one (AK-L-092). A channel with a window in that time waits for the check before its
// window instead of one as a favourite or another channel, unless that check did not come for two
// intervals. The last check of each channel is stored before it connects (live_channel_checks), so
// all of this holds over a restart. A check that connected counts, also when it gave way; one that
// made no connection does not.
//
// At most one check at a time with at least 5 s between two. The brakes of the review of stage 3
// (S1; a time, never a number of connections per source, rule 11): at most 20 checks of favourites
// and other channels together in any idle_check_hours, however many favourites a viewer marks, half
// of them for each while the others are turned on, so neither takes all turns; at least 10 minutes
// before such a check at a source that was checked, and at every source after the start of the
// server. A check before a window is bound by neither: more than three channels of one source
// would not fit into its 30 minutes. It only waits for a minute after the start of the server.
//
// The sources take turns: next comes the one checked longest ago whose 10 minutes are over, and of
// its channels the one checked longest ago. Channels never checked start in another order after
// each start of the server. The switch «Vorladen für Sender dieser Quelle» does not
// apply to checks (NF-1, DR-29, LTV-017.04). Never for a channel that runs or that the reception
// wants, never at a source a stream receives from right now (the provider's limit is unknown, a
// check could take a viewer's connection), never at a source whose precautionary reception rests
// (pattern A or B) or which is in «Zugang prüfen». An import checks nothing.

// checkOwner is the owner of the holds of the checks.
const checkOwner = "check"

// Why a channel is checked (the code of the event check_ok, live_channel_checks.reason).
const (
	checkSchedule = "schedule"
	checkFavorite = "favorite"
	checkOther    = "other"
)

// checkChannel is a channel that may deserve a check and the source it would most likely connect
// to, 0 when that is not known.
type checkChannel struct{ id, source int64 }

// checkMark is the last check of a channel.
type checkMark struct {
	id  int64
	at  time.Time
	why string
}

// checker runs the checks; the monitor ticks it. While busy, only the goroutine of the check uses
// the fields below it, otherwise only the clock goroutine: choosing among 10'000 channels never
// holds Service.mu.
type checker struct {
	m     *monitor
	dirty atomic.Bool // read the candidates at the next tick
	busy  atomic.Bool // a check runs
	wg    sync.WaitGroup

	started time.Time // the start of the server
	planAt  time.Time
	stored  bool // the stored checks were read; none runs before
	cfg     model.LiveConfig
	favs    []checkChannel
	others  []checkChannel
	// recs are the channels with a recording soon and when it starts writing (stage 5), under
	// recMu: the monitor reads them beside the checks.
	recMu sync.Mutex
	recs  []recordingChannel

	// the next start of a window per schedule, computed once per plan of the reception and again
	// when it passed (review of stage 3, S5)
	startsOf  time.Time // the plan of the reception the starts belong to
	nextStart map[int64]time.Time

	endedAt   time.Time           // the end of the last check that connected
	last      map[int64]checkMark // the last check of a channel
	sourceAt  map[int64]time.Time // the last check at a source
	notBefore map[int64]time.Time // a channel that could not be checked waits
	real      map[int64]int64     // the source a channel really connects to, as the resolver said
	seed      maphash.Seed        // the order of the channels never checked, new at each start
	byID      bool                // that order is the id (tests)
}

func newChecker(m *monitor) *checker {
	c := &checker{m: m, started: m.s.now(), last: map[int64]checkMark{}, sourceAt: map[int64]time.Time{},
		notBefore: map[int64]time.Time{}, nextStart: map[int64]time.Time{}, real: map[int64]int64{},
		seed: maphash.MakeSeed()}
	c.dirty.Store(true)
	return c
}

// before orders channels checked at the same time (or never).
func (c *checker) before(a, b int64) bool {
	if c.byID {
		return a < b
	}
	return maphash.Comparable(c.seed, a) < maphash.Comparable(c.seed, b)
}

// capOf is the number of checks of why in any interval: the whole cap for the favourites, half for
// each while the other channels are checked too; a check before a window has none.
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

// interval is the least time between two checks of a channel, the second one for why.
func (c *checker) interval(why string) time.Duration {
	hours := c.cfg.IdleCheckHours
	if why == checkOther {
		hours = max(hours, 24)
	}
	d := time.Duration(hours) * time.Hour
	if s := c.m.s.k.scale; s > 1 {
		d = time.Duration(float64(d) / s)
	}
	return d
}

// dueIn reports whether the interval of the channel for why passed.
func (c *checker) dueIn(id int64, why string, now time.Time) bool {
	last, ok := c.last[id]
	return !ok || now.Sub(last.at) >= c.interval(why)
}

// gapEnd is when the next check of a favourite or another channel may run at the source.
func (c *checker) gapEnd(source int64) time.Time {
	at, ok := c.sourceAt[source]
	if !ok {
		at = c.started
	}
	return at.Add(c.m.s.k.mon.checkSourceGap)
}

// candidate is a channel due for a check.
type candidate struct {
	checkChannel
	why  string
	prio int
}

func (c *checker) tick(now time.Time) {
	k := c.m.s.k.mon
	if c.busy.Load() || c.m.ctx.Err() != nil || (!c.endedAt.IsZero() && now.Sub(c.endedAt) < k.checkPause) {
		return
	}
	if c.dirty.Swap(false) || now.Sub(c.planAt) >= k.checkPlan {
		c.load(now)
	}
	if c.cfg.IdleCheckHours <= 0 || !c.stored {
		return
	}
	next, ok := c.next(now, c.view(now))
	if !ok {
		return
	}
	c.busy.Store(true)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer c.busy.Store(false)
		if c.run(next) {
			c.endedAt = c.m.s.now()
		}
	}()
}

// starts returns the next start of a window of every schedule after now, computed once for a plan
// of the reception and again for a schedule whose start passed (review of stage 3, S5: not 30
// looks at the windows per channel and second under Service.mu). On the clock goroutine.
func (c *checker) starts(now time.Time, scheds map[int64]Schedule) map[int64]time.Time {
	if at := c.m.s.rcp.planAt; !at.Equal(c.startsOf) {
		c.startsOf = at
		clear(c.nextStart)
	}
	for id, sc := range scheds {
		if at, ok := c.nextStart[id]; ok && now.Before(at) {
			continue
		}
		c.nextStart[id] = sc.NextStart(now)
	}
	return c.nextStart
}

// load reads the settings and the candidates: the favourites, and at night with the other
// channels turned on every visible channel; once the stored checks.
func (c *checker) load(now time.Time) {
	s := c.m.s
	ctx := c.m.ctx
	c.planAt = now
	clear(c.real)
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
	var recs []recordingChannel
	if rs, ok := st.(recordingCheckStore); ok {
		if recs, err = rs.recordings(ctx, now, now.Add(recordingCheckAhead)); err != nil && ctx.Err() == nil {
			s.log.Warn("live check recordings", "err", err)
		}
		c.recMu.Lock()
		c.recs = recs
		c.recMu.Unlock()
	}
	if cfg.IdleCheckHours <= 0 || st == nil {
		return
	}
	if !c.stored {
		marks, err := st.checks(ctx)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("live stored checks", "err", err)
			}
			return
		}
		for _, m := range marks {
			if m.at.After(now) {
				m.at = now // the clock was ahead
			}
			c.last[m.id] = m
		}
		c.stored = true
	}
	if c.favs, err = st.favorites(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("live check favourites", "err", err)
	}
	c.favs = withRecordings(c.favs, recs)
	if cfg.CheckOthers && c.night(now) {
		if c.others, err = st.channels(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("live check channels", "err", err)
		}
	}
}

// recordingCheckAhead is how far ahead a recording makes its channel deserve a check (AK-L-092 (2)).
const recordingCheckAhead = 24 * time.Hour

// withRecordings adds the channels with a recording soon to the favourites, each once, in the order
// of their id like the favourites.
func withRecordings(favs []checkChannel, recs []recordingChannel) []checkChannel {
	if len(recs) == 0 {
		return favs
	}
	have := map[int64]bool{}
	for _, f := range favs {
		have[f.id] = true
	}
	for _, r := range recs {
		if !have[r.id] && r.source != 0 {
			have[r.id] = true
			favs = append(favs, r.checkChannel)
		}
	}
	slices.SortFunc(favs, func(a, b checkChannel) int { return cmp.Compare(a.id, b.id) })
	return favs
}

// soon returns the channels whose recording starts writing within recordingSoon or runs past its
// start (the outage report of 11 11), from the last read of the candidates.
func (c *checker) soon(now time.Time) map[int64]bool {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	out := map[int64]bool{}
	for _, r := range c.recs {
		if r.start.Sub(now) <= recordingSoon {
			out[r.id] = true
		}
	}
	return out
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

// checkView is what the choice of the next check needs of the stream management.
type checkView struct {
	taken  map[int64]bool // channels that do not rest
	shut   map[int64]bool // sources without checks now
	plan   receptionPlan
	starts map[int64]time.Time
}

// view copies what the choice needs; only this part holds Service.mu.
func (c *checker) view(now time.Time) checkView {
	s := c.m.s
	v := checkView{taken: map[int64]bool{}, shut: map[int64]bool{}}
	s.mu.Lock()
	for id, st := range s.streams {
		v.taken[id] = true
		if !st.ending {
			v.shut[st.cur.SourceID] = true
		}
	}
	for id, src := range s.sources {
		if src.shutLocked(now) {
			v.shut[id] = true
		}
	}
	if r := s.rcp; r != nil {
		for id := range r.want {
			v.taken[id] = true
		}
		for id := range r.deferred {
			v.taken[id] = true
		}
		v.plan = r.plan // replaced as a whole, never changed
	}
	s.mu.Unlock()
	delete(v.shut, 0)
	if s.rcp != nil {
		v.starts = c.starts(now, v.plan.Schedules)
	}
	return v
}

// next returns the channel to check now: a schedule before its window first, then the favourites,
// then the others; of these the source checked longest ago, and of its channels the one checked
// longest ago. A source within its 10 minutes is left out before the choice, so its channels take
// no turn of another source (second review of stage 3, finding 9).
func (c *checker) next(now time.Time, v checkView) (candidate, bool) {
	k := c.m.s.k.mon
	var best candidate
	found := false
	consider := func(ch checkChannel, why string, prio int) {
		if v.taken[ch.id] || now.Before(c.notBefore[ch.id]) || !c.dueIn(ch.id, why, now) {
			return
		}
		if src, ok := c.real[ch.id]; ok {
			ch.source = src
		}
		if v.shut[ch.source] || (why != checkSchedule && now.Before(c.gapEnd(ch.source))) {
			return
		}
		if cd := (candidate{checkChannel: ch, why: why, prio: prio}); !found || c.sooner(cd, best) {
			best, found = cd, true
		}
	}

	soon := map[int64]time.Time{} // when a channel is checked before its window
	for _, ch := range v.plan.Channels {
		sc, ok := v.plan.Schedules[ch.ScheduleID]
		at := v.starts[ch.ScheduleID]
		if ch.Strategy != StrategyScheduled || !ok || at.IsZero() {
			continue
		}
		soon[ch.ID] = at.Add(-k.checkLead)
		if now.Before(soon[ch.ID]) || sc.Active(now) || now.Sub(c.started) < k.checkStart {
			continue
		}
		consider(checkChannel{ch.ID, ch.FirstSource}, checkSchedule, 0)
	}
	if found {
		return best, true
	}

	used := map[string]int{}
	for _, m := range c.last {
		if now.Sub(m.at) < c.interval(checkFavorite) {
			used[m.why]++
		}
	}
	// The cap holds for both together, also when the others are turned on within an interval.
	if used[checkFavorite]+used[checkOther] >= k.checkCap {
		return candidate{}, false
	}
	list := func(chans []checkChannel, why string, prio int) {
		if used[why] >= c.capOf(why) {
			return
		}
		for _, ch := range chans {
			if at, ok := soon[ch.id]; ok && at.Sub(now) < c.interval(why) && now.Sub(c.lastOrStart(ch.id)) < 2*c.interval(why) {
				continue // it is checked before its window
			}
			consider(ch, why, prio)
		}
	}
	list(c.favs, checkFavorite, 1)
	if !found && c.cfg.CheckOthers && c.night(now) {
		list(c.others, checkOther, 2)
	}
	return best, found
}

// lastOrStart is the last check of the channel, the start of the server without one.
func (c *checker) lastOrStart(id int64) time.Time {
	if m, ok := c.last[id]; ok {
		return m.at
	}
	return c.started
}

// sooner reports whether a is checked before b (next).
func (c *checker) sooner(a, b candidate) bool {
	if a.prio != b.prio {
		return a.prio < b.prio
	}
	for _, t := range [][2]time.Time{
		{c.sourceAt[a.source], c.sourceAt[b.source]},
		{c.last[a.id].at, c.last[b.id].at},
		{c.notBefore[a.id], c.notBefore[b.id]}, // one that could not be checked comes after the others
	} {
		if !t[0].Equal(t[1]) {
			return t[0].Before(t[1])
		}
	}
	return c.before(a.id, b.id)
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

// shutLocked reports a source without checks now: something is connected to it, or its
// precautionary reception rests.
func (src *source) shutLocked(now time.Time) bool {
	return len(src.open) > 0 || now.Before(src.restingUntil) || src.single(now)
}

// wait lets a channel that was not checked wait until until.
func (c *checker) wait(id int64, until time.Time) { c.notBefore[id] = until }

// note stores the check cd at source, which is about to connect. undo takes it back for a check
// that made no connection after all. Without a stored mark no check runs: the limits would not
// hold over a restart.
func (c *checker) note(ctx context.Context, cd candidate, source int64, now time.Time) (undo func(), err error) {
	st := c.m.s.k.mon.store
	prev, had := c.last[cd.id]
	at, seen := c.sourceAt[source]
	m := checkMark{id: cd.id, at: now, why: cd.why}
	if err := st.saveCheck(ctx, m); err != nil {
		return nil, err
	}
	c.last[cd.id], c.sourceAt[source] = m, now
	return func() {
		var err error
		if had {
			err = st.saveCheck(ctx, prev)
		} else {
			err = st.dropCheck(ctx, cd.id)
		}
		if err != nil {
			if ctx.Err() == nil {
				c.m.s.log.Warn("live check", "channel_id", cd.id, "err", err)
			}
			return // it counts
		}
		if had {
			c.last[cd.id] = prev
		} else {
			delete(c.last, cd.id)
		}
		if seen {
			c.sourceAt[source] = at
		} else {
			delete(c.sourceAt, source)
		}
	}, nil
}

// run checks one channel; it reports whether it connected (the pause counts from its end).
func (c *checker) run(cd candidate) (connected bool) {
	s := c.m.s
	ctx := c.m.ctx
	k := s.k.mon
	for id, t := range c.notBefore { // marks that passed long ago
		if s.now().Sub(t) > k.checkSourceGap {
			delete(c.notBefore, id)
		}
	}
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
	s.mu.Unlock()
	if !ok {
		c.wait(cd.id, now.Add(later))
		return false
	}
	c.real[cd.id] = e.SourceID
	if end := c.gapEnd(e.SourceID); cd.why != checkSchedule && now.Before(end) {
		c.wait(cd.id, end)
		return false
	}
	undo, err := c.note(ctx, cd, e.SourceID, now)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("live check", "channel_id", cd.id, "err", err)
		}
		c.wait(cd.id, now.Add(later))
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
		undo()
		c.wait(cd.id, now.Add(later))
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
	gaveWay := kind == EventCheckFailed && (h.st.endCause == causeGaveWay || h.st.endCause == causePlace)
	connected = !h.st.since.IsZero()
	if !gaveWay {
		s.monEvent(h.st, kind, code, map[string]any{"reason": cd.why, "ms": s.now().Sub(start).Milliseconds()})
	}
	s.mu.Unlock()
	if gaveWay && !connected {
		// It gave way to a viewer or a durable channel before it connected: no check. One that
		// was connected counts as one, but says nothing about the channel.
		undo()
		c.wait(cd.id, s.now().Add(later))
	}
	return connected || !gaveWay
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
		if src.shutLocked(now) {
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
