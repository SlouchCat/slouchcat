package live

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Preloading of neighbours (concept 28 stage 3; streaming 6, architecture 5.2, 5.3, 6.3 and 8.2;
// E-28-02 (b), E-28-29 (b)): while a viewer switches through a list, the streams of the
// neighbours of his channel run into their rings, without a session buffer and without a
// transcode (LTV-010.X-01), so that the next switch starts from the ring. A preload is a hold of
// the kind preload whose owner is the live session; it never starts an ffmpeg.
//
//   - Which: the neighbours in the list the client named (all by number, a group, the favourites),
//     the direction of the last switch first, then the channel seen before (preload_select.go);
//     at most preload_per_direction per direction and preload_max on the server.
//   - When: once the viewer stayed 2 s on a channel and it plays; who switches quickly preloads
//     nothing for the channels he passes. The preloads end 3 minutes after the last switch of the session; the
//     channel list or the zap overlay open (zapUiOpen in the heartbeat) starts them again, but only
//     within 10 minutes after the last switch: an overlay left open holds no connections for good
//     (review of stage 3, S4).
//   - Where not: the global switch off (live_config.preload_global), a channel without an entry
//     of a source with the switch «Vorladen für Sender dieser Quelle» on, a source whose
//     precautionary reception rests after pattern A or B: nothing, silently (acquireKind refuses
//     with ErrPrecautionRefused). The switch is a switch, never a number (rule 11).
//   - Ends: no longer a neighbour (at once, without grace), 3 minutes, the end of the session, the
//     switch of the source off or the channel hidden (Reconcile), lack of room (the admission
//     frees preloads first), the source resting. A preload that failed or was refused is not tried
//     again for the session while its zapping lasts.

// preKnobs are the timings of the preloading (architecture 14.2); the tests set them shorter.
type preKnobs struct {
	dwell time.Duration // a session stays this long on a channel before its neighbours load (2 s)
	hold  time.Duration // the preloads end this long after the last switch or zapUiOpen (3 min)
	retry time.Duration // a channel whose preload failed waits this long for the session (3 min)
	uiMax time.Duration // zapUiOpen extends the preloads only this long after the last switch (10 min)
}

func defaultPreKnobs(scale float64) preKnobs {
	k := preKnobs{dwell: 2 * time.Second, hold: 3 * time.Minute, uiMax: 10 * time.Minute}
	if scale > 1 {
		k.dwell = time.Duration(float64(k.dwell) / scale)
		k.hold = time.Duration(float64(k.hold) / scale)
		k.uiMax = time.Duration(float64(k.uiMax) / scale)
	}
	k.retry = k.hold
	return k
}

func init() {
	newPrecaution = func(s *Service) precaution { return newPreloader(s) }
}

// zap is what a live session reports of a switch: it is on channel now (dir the direction of the
// switch), list is the list it switches through. seq is the number of its tune: one that was
// overtaken while it acquired its stream may report later than the newer one.
type zap struct {
	session string
	seq     int
	channel int64
	dir     string
	list    zapList
}

// zapper is the side of the stream management the live sessions report their zapping to; the
// Service implements it (Sessions.streams). All calls return at once.
type zapper interface {
	zapped(z zap)
	zapUIOpen(session string)
	zapEnded(session string)
}

func (s *Service) zapped(z zap) {
	if p, ok := s.pre.(*preloader); ok {
		p.zapped(z)
	}
}

func (s *Service) zapUIOpen(session string) {
	if p, ok := s.pre.(*preloader); ok {
		p.zapUIOpen(session)
	}
}

func (s *Service) zapEnded(session string) {
	if p, ok := s.pre.(*preloader); ok {
		p.zapEnded(session)
	}
}

var _ zapper = (*Service)(nil)

// preloader is the precaution of the stream management (reception_kinds.go).
type preloader struct {
	s      *Service
	ctx    context.Context
	cancel context.CancelFunc

	wg sync.WaitGroup // the plans and checks under way; stop waits for them

	mu       sync.Mutex
	k        preKnobs
	sessions map[string]*zapState
	recheck  map[int64]bool // Reconcile: the channels to check at the next tick
	all      bool           // Reconcile(nil): check every preload
	checking bool
	stopped  bool
	// pending counts the preloads a plan is acquiring now, by channel: they count against
	// preload_max before their hold exists (review of stage 3, M5).
	pending map[int64]int
	// noRoom counts the preloads that stayed away because a cap of the server left no room
	// (receivers, byte budget, memory), since the start of the server: the counter «Vorladen
	// mangels Platz unterlassen» of LA-01 (AK-L-361, X-3 of the eighth addendum to question 37).
	noRoom atomic.Int64
}

// PreloadsSkippedForRoom is the number of preloads that stayed away for lack of room since the
// start of the server; no channel is kept.
func (s *Service) PreloadsSkippedForRoom() int64 {
	if p, ok := s.pre.(*preloader); ok {
		return p.noRoom.Load()
	}
	return 0
}

// preloadOverview adds the counter of preloads skipped for lack of room to the overview (LA-01).
func (s *Service) preloadOverview(out *model.LiveOverview) {
	n := s.PreloadsSkippedForRoom()
	out.PreloadsSkippedForRoom = &n
}

// zapState is the zapping of one session.
type zapState struct {
	id        string
	seq       int // the number of the last tune
	cur, prev int64
	dir       string
	list      zapList
	zappedAt  time.Time // the last switch
	armedAt   time.Time // the last switch or zapUiOpen
	expired   bool      // the hold ran out; only a switch or zapUiOpen starts it again
	gen       int       // rises with every switch (and zapUiOpen after the end, and Reconcile)
	planned   int       // the gen of the last plan
	planning  bool
	// cancelPlan ends the plan under way when its gen goes stale (a switch, the end of the session),
	// so that it does not wait for the start of a neighbour no longer wanted (review of stage 3, L7).
	cancelPlan context.CancelFunc
	holds      map[int64]*Hold
	failed     map[int64]time.Time // a preload that failed or was refused, and when
	// the list and the caps of the last plan: the neighbours of the next switch before its plan
	cached        []int64
	cachedKey     string
	perDir, limit int
}

func newPreloader(s *Service) *preloader {
	ctx, cancel := context.WithCancel(context.Background())
	return &preloader{s: s, ctx: ctx, cancel: cancel, k: defaultPreKnobs(s.k.scale),
		sessions: map[string]*zapState{}, recheck: map[int64]bool{}, pending: map[int64]int{}}
}

// bump makes the plans of the session stale: gen rises and a plan under way ends. Under p.mu.
func (st *zapState) bump() {
	st.gen++
	st.stopPlan()
}

// stopPlan ends a plan under way. Under p.mu.
func (st *zapState) stopPlan() {
	if st.cancelPlan != nil {
		st.cancelPlan()
	}
}

// setKnobs replaces the timings (tests).
func (p *preloader) setKnobs(k preKnobs) {
	p.mu.Lock()
	p.k = k
	p.mu.Unlock()
}

func releaseAll(hs []*Hold) {
	for _, h := range hs {
		h.Release(EndOther)
	}
}

// zapped notes a switch of a session. What is no longer a neighbour of the new channel goes at
// once (with the list of the last plan, when the session switches through the same list), the
// preload of the channel it switched to goes too (its viewer hold came first); new neighbours
// wait for the dwell.
func (p *preloader) zapped(z zap) {
	now := p.s.now()
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	st := p.sessions[z.session]
	if st == nil {
		st = &zapState{id: z.session, planned: -1, holds: map[int64]*Hold{}, failed: map[int64]time.Time{}}
		p.sessions[z.session] = st
	}
	if z.seq < st.seq {
		p.mu.Unlock()
		return
	}
	st.seq = z.seq
	if st.cur != 0 && st.cur != z.channel {
		st.prev = st.cur
	}
	st.cur, st.dir, st.list = z.channel, z.dir, z.list
	st.zappedAt, st.armedAt, st.expired = now, now, false
	st.bump()
	var keep []int64
	if st.cachedKey == z.list.key {
		keep = neighbours(st.cached, st.cur, st.prev, st.dir, st.perDir, st.limit)
	}
	var drop []*Hold
	for ch, h := range st.holds {
		if !slices.Contains(keep, ch) {
			drop = append(drop, h)
			delete(st.holds, ch)
		}
	}
	p.mu.Unlock()
	releaseAll(drop)
}

// zapUIOpen notes that the session shows the channel list or the zap overlay: the 3 minutes start
// again, and preloads that had ended load again; not later than 10 minutes after the last switch.
func (p *preloader) zapUIOpen(session string) {
	now := p.s.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.sessions[session]
	if st == nil || p.stopped || now.Sub(st.zappedAt) >= p.k.uiMax {
		return
	}
	st.armedAt = now
	if st.expired {
		st.expired = false
		st.bump()
	}
}

// zapEnded ends the preloads of a session that ended.
func (p *preloader) zapEnded(session string) {
	p.mu.Lock()
	st := p.sessions[session]
	delete(p.sessions, session)
	var drop []*Hold
	if st != nil {
		st.stopPlan()
		for _, h := range st.holds {
			drop = append(drop, h)
		}
		clear(st.holds)
	}
	p.mu.Unlock()
	releaseAll(drop)
}

// reconcile implements precaution: the preloads of the channels are checked at the next tick.
func (p *preloader) reconcile(channelIDs []int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if channelIDs == nil {
		p.all = true
		return
	}
	for _, id := range channelIDs {
		p.recheck[id] = true
	}
}

// stop implements precaution: every preload ends, no new one starts, and it returns once the plans
// and checks under way are done (review of stage 3, L10).
func (p *preloader) stop() {
	p.mu.Lock()
	p.stopped = true
	var drop []*Hold
	for _, st := range p.sessions {
		for _, h := range st.holds {
			drop = append(drop, h)
		}
		clear(st.holds)
	}
	clear(p.sessions)
	p.mu.Unlock()
	p.cancel()
	releaseAll(drop)
	p.wg.Wait()
}

// planJob is a plan of the neighbours of a session for one gen of its zapping; ctx ends when the
// gen goes stale.
type planJob struct {
	st  *zapState
	gen int
	ctx context.Context
}

// tick implements precaution: the ends of preloads (the session is gone, a hold ended, the
// 3 minutes ran out, the source rests), the plans of the sessions whose dwell passed, and the check
// after Reconcile.
func (p *preloader) tick(now time.Time) {
	s := p.s
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	var drop []*Hold
	var plans []planJob
	for id, st := range p.sessions {
		if s.owners != nil && !s.owners.Alive(id) {
			for _, h := range st.holds {
				drop = append(drop, h)
			}
			st.stopPlan()
			delete(p.sessions, id)
			continue
		}
		for ch, h := range st.holds {
			select {
			case <-h.Done():
				delete(st.holds, ch)
				if h.moved {
					// The switch of its source went off: no failure, the neighbours are planned again.
					st.planned = -1
					continue
				}
				// Ended by the server: the stream failed, gave way or its channel went. No retry.
				st.failed[ch] = now
			default:
			}
		}
		for ch, at := range st.failed {
			if now.Sub(at) >= p.k.retry {
				delete(st.failed, ch)
			}
		}
		if now.Sub(st.armedAt) >= p.k.hold {
			for ch, h := range st.holds {
				drop = append(drop, h)
				delete(st.holds, ch)
			}
			st.expired = true
			continue
		}
		if !st.expired && !st.planning && st.planned != st.gen && now.Sub(st.zappedAt) >= p.k.dwell && s.runsNow(st.cur) {
			ctx, cancel := context.WithCancel(p.ctx)
			st.planning, st.cancelPlan = true, cancel
			plans = append(plans, planJob{st: st, gen: st.gen, ctx: ctx})
		}
	}
	drop = append(drop, p.restingLocked(now)...)
	var check []int64
	all, startCheck := false, false
	if !p.checking && (p.all || len(p.recheck) > 0) {
		p.checking, all, startCheck = true, p.all, true
		for id := range p.recheck {
			check = append(check, id)
		}
		p.all = false
		clear(p.recheck)
	}
	// Added under p.mu while not stopped: stop waits for every goroutine started here.
	p.wg.Add(len(plans))
	if startCheck {
		p.wg.Add(1)
	}
	p.mu.Unlock()
	releaseAll(drop)
	for _, j := range plans {
		go p.plan(j)
	}
	if startCheck {
		go p.check(check, all)
	}
}

// runsNow reports that the stream of the channel runs (tables and a first keyframe): the
// neighbours load only beside a channel that plays, never against its start (a source with one
// connection would cut the start of the viewer). It takes s.mu under p.mu.
func (s *Service) runsNow(channelID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	return st != nil && !st.ending && st.isReady()
}

// restingLocked takes the preloads off streams whose source rests after pattern A or B: the
// precautionary streams of the source end (architecture 5.3, AK-L-316). Under p.mu.
func (p *preloader) restingLocked(now time.Time) []*Hold {
	s := p.s
	var drop []*Hold
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range p.sessions {
		for ch, h := range st.holds {
			if h.gone {
				continue
			}
			src := s.sources[h.st.cur.SourceID]
			if h.st.cur.SourceID != 0 && src != nil && now.Before(src.restingUntil) {
				drop = append(drop, h)
				delete(st.holds, ch)
				st.failed[ch] = now
			}
		}
	}
	return drop
}

// staleLocked reports that the plan j no longer fits its session (it ended, switched, Reconcile).
func (p *preloader) staleLocked(j planJob) bool {
	return p.stopped || p.sessions[j.st.id] != j.st || j.st.gen != j.gen
}

// preloadedLocked counts the channels with a preload of any session, or one a plan is acquiring
// now (preload_max is the cap of the server, architecture 6.3 «Vorgeladene Sender insgesamt»).
func (p *preloader) preloadedLocked() map[int64]bool {
	out := map[int64]bool{}
	for _, st := range p.sessions {
		for ch := range st.holds {
			out[ch] = true
		}
	}
	for ch := range p.pending {
		out[ch] = true
	}
	return out
}

// plan chooses the neighbours of a session after its dwell and takes their holds one by one, each
// after the one before runs: what is no longer wanted goes, what failed lately is left out, and no
// new preload goes over preload_max on the server. A refused or failed acquire is dropped silently.
func (p *preloader) plan(j planJob) {
	s, st := p.s, j.st
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		st.planning = false
		st.stopPlan()
		st.cancelPlan = nil
		p.mu.Unlock()
	}()
	ctx := j.ctx
	// A read that fails waits for the next switch, zapUiOpen or Reconcile, not for the next tick.
	failed := func() {
		p.mu.Lock()
		if !p.staleLocked(j) {
			st.planned = j.gen
		}
		p.mu.Unlock()
	}
	cfg, err := s.config(ctx)
	if err != nil {
		failed()
		return
	}
	p.mu.Lock()
	if p.staleLocked(j) {
		p.mu.Unlock()
		return
	}
	list, cur, prev, dir := st.list, st.cur, st.prev, st.dir
	p.mu.Unlock()
	perDir := min(max(cfg.PreloadPerDirection, 0), preloadPerDirectionMax)
	limit := min(max(cfg.PreloadMax, 0), preloadMaxMax)
	var ids []int64
	if cfg.Preload && limit > 0 && list.channels != nil {
		if ids, err = list.channels(ctx); err != nil {
			if ctx.Err() == nil {
				s.log.Warn("live preload list", "err", err)
			}
			failed()
			return
		}
	}
	var want []int64
	if cfg.Preload {
		want = neighbours(ids, cur, prev, dir, perDir, limit)
	}
	p.mu.Lock()
	if p.staleLocked(j) {
		p.mu.Unlock()
		return
	}
	st.cached, st.cachedKey, st.perDir, st.limit = ids, list.key, perDir, limit
	st.planned = j.gen
	var drop []*Hold
	for ch, h := range st.holds {
		if !slices.Contains(want, ch) {
			drop = append(drop, h)
			delete(st.holds, ch)
		}
	}
	p.mu.Unlock()
	releaseAll(drop)
	for _, ch := range want {
		p.mu.Lock()
		if p.staleLocked(j) {
			p.mu.Unlock()
			return
		}
		_, held := st.holds[ch]
		_, failed := st.failed[ch]
		pre := p.preloadedLocked()
		full := !pre[ch] && len(pre) >= limit
		if !held && !failed && !full {
			p.pending[ch]++ // the place under preload_max is this plan's until its acquire returns
		}
		p.mu.Unlock()
		if held || failed {
			continue
		}
		if full {
			return // the cap of the server: nothing more, silently
		}
		h, err := s.acquireKind(ctx, ch, holdPreload, st.id)
		p.mu.Lock()
		if p.pending[ch]--; p.pending[ch] <= 0 {
			delete(p.pending, ch)
		}
		switch {
		case err != nil:
			if !errors.Is(err, ErrShuttingDown) && ctx.Err() == nil {
				st.failed[ch] = s.now() // refused (switch, resting), no room, no channel: silently
				if errors.Is(err, model.ErrLiveCapacity) {
					p.noRoom.Add(1)
				}
			}
			p.mu.Unlock()
			continue
		case p.staleLocked(j):
			p.mu.Unlock()
			h.Release(EndOther)
			return
		}
		st.holds[ch] = h
		p.mu.Unlock()
		// One connection at a time: the next preload waits until this one runs or ended, so that a
		// source that refuses (pattern A) or cuts the older connection (pattern B) is known as
		// resting before a second precautionary connection goes to it.
		wait := time.NewTimer(s.k.firstByte)
		select {
		case <-h.Ready():
		case <-h.Done():
		case <-wait.C:
		case <-ctx.Done():
		}
		wait.Stop()
	}
}

// check runs after Reconcile: with the global switch off or no preloads allowed every preload
// ends; otherwise the preloads of the channels (all: of every channel) that are hidden or have no
// entry of a source with the switch on any more end, and those over a lowered preload_max. Every
// session plans again, failed preloads included, so that a switch turned on preloads at once.
func (p *preloader) check(ids []int64, all bool) {
	s := p.s
	ctx := p.ctx
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		p.checking = false
		p.mu.Unlock()
	}()
	cfg, err := s.config(ctx)
	if err != nil {
		return
	}
	limit := min(max(cfg.PreloadMax, 0), preloadMaxMax)
	p.mu.Lock()
	var held []int64
	for ch := range p.preloadedLocked() {
		if all || slices.Contains(ids, ch) {
			held = append(held, ch)
		}
	}
	p.mu.Unlock()
	off := map[int64]bool{}
	for _, ch := range held {
		if !cfg.Preload || limit == 0 || !p.allowed(ctx, ch) {
			off[ch] = true
		}
	}
	p.mu.Lock()
	var drop []*Hold
	for _, st := range p.sessions {
		for ch, h := range st.holds {
			if off[ch] {
				drop = append(drop, h)
				delete(st.holds, ch)
			}
		}
	}
	// Over a lowered cap: the channels with the highest ids go (a fixed order; a later plan of
	// each session fills up to the cap again).
	pre := p.preloadedLocked()
	over := len(pre) - limit
	if over > 0 {
		chans := make([]int64, 0, len(pre))
		for ch := range pre {
			chans = append(chans, ch)
		}
		slices.Sort(chans)
		cut := chans[len(chans)-over:]
		for _, st := range p.sessions {
			for ch, h := range st.holds {
				if slices.Contains(cut, ch) {
					drop = append(drop, h)
					delete(st.holds, ch)
				}
			}
		}
	}
	for _, st := range p.sessions {
		st.bump()
		clear(st.failed) // a changed catalogue or setting is a new chance (a resting source still refuses)
	}
	p.mu.Unlock()
	releaseAll(drop)
}

// allowed reports whether the channel may still be preloaded: visible, with a usable entry of a
// source with the switch on. A read error keeps the preload.
func (p *preloader) allowed(ctx context.Context, channelID int64) bool {
	ch, err := p.s.res.Channel(ctx, channelID)
	if errors.Is(err, model.ErrNotFound) {
		return false
	}
	if err != nil {
		return true
	}
	if !ch.Visible {
		return false
	}
	entries, err := p.s.res.Entries(ctx, channelID)
	if err != nil {
		return !errors.Is(err, model.ErrNotFound)
	}
	for _, e := range entries {
		if e.Skip == "" && e.PreloadEnabled {
			return true
		}
	}
	return false
}
