package live

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The reception core of stage 3 (concept 28, architecture 5 and 6; interpretation Z-3): the
// strategies run as a clock inside the live service, not as job kinds. The clock ticks once a
// second; each tick drives the reception, the preloading (P4) and the monitoring (P5). A change
// of the catalogue or the settings takes effect within 5 s through Reconcile.
//
// The reception holds its streams like a viewer, through holds of the kinds permanent, scheduled
// and automatic with the owner receptionOwner: the stream management does not know strategies.
// Each tick compares what the strategies want with the holds it has: it lets go of what is no
// longer wanted (at once, without grace: end of a window, strategy changed, off the list
// «automatisch»), starts what is wanted, and keeps the durable channels that cannot run as
// deferred («zurückgestellt», reception_defer.go). Everything is in memory; a restart computes it
// anew (interpretation Z-9).

// receptionOwner is the owner of the holds of the reception.
const receptionOwner = "reception"

// receptionStore reads what the reception needs (queries/live/reception.sql); the tests use a
// fake.
type receptionStore interface {
	plan(ctx context.Context) (receptionPlan, error)
	// useDays: per channel the days since since with at least min shown, and when it was shown last.
	useDays(ctx context.Context, since, now time.Time, min time.Duration) ([]channelUse, error)
	// watchingFavorites: the favourites of the profiles with an open live session, in order.
	watchingFavorites(ctx context.Context) ([]int64, error)
}

// receptionPlan is the reception as configured: the settings and the visible channels whose
// strategy in force is not on demand, in channel number order.
type receptionPlan struct {
	PreloadGlobal      bool
	AutomaticKeep      int
	AutomaticFavorites bool
	Channels           []planChannel
	Schedules          map[int64]Schedule
}

// planChannel is a channel of the plan.
type planChannel struct {
	ID, Number int64
	Strategy   Strategy // in force: permanent, scheduled or automatic
	ScheduleID int64
	// Switched: an entry of the channel comes from a source with the switch on.
	Switched bool
	// FirstSource is the source of its first entry (the staggered start).
	FirstSource int64
}

// rcpKnobs are the timings of the reception (architecture 5.3, 6.2, 14.1, 14.2); the tests set
// them shorter.
type rcpKnobs struct {
	planEvery   time.Duration   // the plan is read again at least this often (and on Reconcile)
	autoEvery   time.Duration   // the list «automatisch» at most this often (1 min)
	autoTail    time.Duration   // «automatisch» ends this long after the last live session (10 min)
	useWindow   time.Duration   // the use of the last 14 days
	useMin      time.Duration   // a day counts with 30 s shown
	resumeFit   time.Duration   // the restart criterion holds this long without a break (60 s)
	resumeRetry []time.Duration // after a failed restart: 60 s, 5 min, then every 15 min
	// outage: after the ladder of a durable channel ran out, the next attempts: 60 s, then every
	// 5 min, from the first hour on every 15 min (5.3 «Wiederverbindung»).
	outageFirst, outageEvery, outageLate, outageHour time.Duration
	alertAfter, alertEvery                           time.Duration // «zurückgestellt» reported after 10 min, then hourly
	startsPerSecond                                  int           // at most 2 starts a second
}

func defaultRcpKnobs() rcpKnobs {
	return rcpKnobs{
		planEvery: time.Minute, autoEvery: time.Minute, autoTail: 10 * time.Minute,
		useWindow: 14 * 24 * time.Hour, useMin: 30 * time.Second,
		resumeFit: time.Minute, resumeRetry: []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute},
		outageFirst: time.Minute, outageEvery: 5 * time.Minute, outageLate: 15 * time.Minute, outageHour: time.Hour,
		alertAfter: 10 * time.Minute, alertEvery: time.Hour,
		startsPerSecond: 2,
	}
}

// reception is the state of the reception core. plan, want, auto, held, deferred and outage are
// under Service.mu; the rest belongs to the clock goroutine.
type reception struct {
	s     *Service
	store receptionStore
	k     rcpKnobs
	dirty atomic.Bool // Reconcile: read the plan at the next tick

	planAt   time.Time
	autoAt   time.Time
	starts   []time.Time // the starts of the last second
	booted   bool        // the first pass after the start of the server is done
	autoFail map[int64]time.Time

	// under Service.mu
	plan     receptionPlan
	want     map[int64]holdKind
	auto     []int64
	held     map[int64]*Hold
	deferred map[int64]*Deferral
	outage   map[int64]*outageMark
}

// outageMark is a durable channel whose stream ended with an error (its ladder ran out, or no
// usable entry): the reception starts it again after the extended ladder.
type outageMark struct {
	since, next time.Time
	attempts    int
	code        string
	// skipped: no entry could be connected to (StreamError.skipped): it waits for a change of the
	// catalogue, a confirmation, an interface or a source turned on (recheckSkipped).
	skipped bool
}

func newReception(s *Service, store receptionStore, k rcpKnobs) *reception {
	r := &reception{s: s, store: store, k: k, autoFail: map[int64]time.Time{},
		want: map[int64]holdKind{}, held: map[int64]*Hold{}, deferred: map[int64]*Deferral{},
		outage: map[int64]*outageMark{}}
	r.dirty.Store(true)
	return r
}

// clockEvery is the period of the reception clock under the knobs (the tests speed it up).
func (s *Service) clockEvery() time.Duration {
	return max(time.Duration(float64(time.Second)/s.k.scale), 10*time.Millisecond)
}

// runClock ticks until stop is closed.
func (s *Service) runClock(stop <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-stop
		cancel()
	}()
	t := time.NewTicker(s.clockEvery())
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.clockTick(ctx, s.now())
		}
	}
}

// clockTick is one tick of the reception clock.
func (s *Service) clockTick(ctx context.Context, now time.Time) {
	s.refreshSwitches(ctx)
	if s.rcp != nil {
		s.rcp.tick(ctx, now)
	}
	s.pre.tick(now)
	s.mon.tick(now)
}

// Reconcile is told by the catalogue after a change that touches the reception: a strategy or a
// schedule of channels, the default, the switch of a source, the settings of preloading and
// monitoring (P6). nil means every channel. The change takes effect within 5 s (the next tick of
// the clock); Reconcile does not block.
func (s *Service) Reconcile(channelIDs []int64) {
	s.entriesChanged()
	s.pre.reconcile(channelIDs)
	s.mon.reconcile(channelIDs)
}

// entriesChanged has the next tick of the clock read the plan, the switches of the sources and the
// channels that wait for a confirmation again; an attempt under way reads its entries again (pick).
func (s *Service) entriesChanged() {
	s.switchRev.Add(1)
	if s.rcp != nil {
		s.rcp.dirty.Store(true)
	}
}

// SourceTouched is told by the catalogue after the administrator changed a source without
// changing its rules (its switch «Vorladen für Sender dieser Quelle») or tested it: what the
// server learned from patterns A and B is forgotten, so the resting period starts again at
// 30 minutes, and «Zugang prüfen» is tried again at once (architecture 5.3). Running receivers
// stay.
func (s *Service) SourceTouched(sourceID int64) {
	s.entriesChanged()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceLocked(sourceID).resetLearnedLocked()
}

// tick is one step of the reception: read the plan when due, compute the list «automatisch» when
// due, compare what is wanted with what is held, start what is due.
func (r *reception) tick(ctx context.Context, now time.Time) {
	s := r.s
	plan, fresh := r.loadPlan(ctx, now)
	if fresh {
		// The caps of the admission as configured now: the criterion of a deferral reads them,
		// and a raised cap must bring deferred channels back without another request.
		if _, err := s.config(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("live reception config", "err", err)
		}
		r.recheckSkipped(ctx)
	}
	s.mu.Lock()
	if fresh {
		r.plan = plan
	}
	plan = r.plan
	watching := s.watchingLocked(now, r.k.autoTail)
	s.mu.Unlock()

	auto, autoFresh := r.loadAutomatic(ctx, plan, watching, fresh, now)

	s.mu.Lock()
	if autoFresh {
		r.auto = auto
	}
	r.want = wantOf(r.plan, r.auto, now)
	starts := r.compareLocked(now)
	s.mu.Unlock()

	r.startDue(ctx, starts, now)
	r.alert(ctx, now)
}

// recheckSkipped forgets the wait of the channels that had no entry to connect to and have one now,
// so that they connect at once (5.3 «verbindet … sofort neu»; second review of stage 3, finding 8):
// a confirmed target, a chosen interface, a source turned on. One whose reason changed tries again
// as well, so that its state is right. It asks the resolver beside the starts: a channel that still
// waits takes none of the two starts a second. A channel with an entry to connect to keeps its
// extended ladder. It runs with every plan, so also after SourceChanged, SourceTouched and
// Reconcile, and at least once a minute for a list whose import changed an address.
func (r *reception) recheckSkipped(ctx context.Context) {
	s := r.s
	s.mu.Lock()
	waiting := map[int64]string{}
	for ch, o := range r.outage {
		if o.skipped {
			waiting[ch] = o.code
		}
	}
	s.mu.Unlock()
	for ch, code := range waiting {
		entries, err := s.res.Entries(ctx, ch)
		if err != nil {
			continue
		}
		if now := unusable(entries); now.skipped && now.Code == code {
			continue
		}
		s.mu.Lock()
		if o := r.outage[ch]; o != nil && o.skipped && o.code == code {
			delete(r.outage, ch)
		}
		s.mu.Unlock()
	}
}

// loadPlan reads the plan when Reconcile asked for it or a minute passed. fresh false: keep the
// one in force (also when the read failed: the reception never stops for a database error).
func (r *reception) loadPlan(ctx context.Context, now time.Time) (receptionPlan, bool) {
	if !r.dirty.Load() && !r.planAt.IsZero() && now.Sub(r.planAt) < r.k.planEvery {
		return receptionPlan{}, false
	}
	r.dirty.Store(false)
	p, err := r.store.plan(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.s.log.Warn("live reception plan", "err", err)
		}
		return receptionPlan{}, false
	}
	r.planAt = now
	r.autoAt = time.Time{} // a new plan computes the list again
	return p, true
}

// loadAutomatic computes the list «automatisch» at most once a minute while someone watches; it is
// empty otherwise (the hold ends 10 minutes after the last session, 6.2).
func (r *reception) loadAutomatic(ctx context.Context, plan receptionPlan, watching, fresh bool, now time.Time) ([]int64, bool) {
	if !watching {
		r.autoAt = time.Time{}
		return nil, true
	}
	if !fresh && !r.autoAt.IsZero() && now.Sub(r.autoAt) < r.k.autoEvery {
		return nil, false
	}
	auto, err := r.automaticList(ctx, plan, now)
	if err != nil {
		if ctx.Err() == nil {
			r.s.log.Warn("live reception automatic", "err", err)
		}
		return nil, false
	}
	r.autoAt = now
	return auto, true
}

// wantOf returns the hold each channel should have now: permanent, scheduled inside a window,
// automatic on the list.
func wantOf(plan receptionPlan, auto []int64, now time.Time) map[int64]holdKind {
	want := map[int64]holdKind{}
	for _, c := range plan.Channels {
		switch c.Strategy {
		case StrategyPermanent:
			want[c.ID] = holdPermanent
		case StrategyScheduled:
			if sc, ok := plan.Schedules[c.ScheduleID]; ok && sc.Active(now) {
				want[c.ID] = holdScheduled
			}
		}
	}
	for _, id := range auto {
		if _, ok := want[id]; !ok {
			want[id] = holdAutomatic
		}
	}
	return want
}

// startReq is a start the clock makes after compareLocked.
type startReq struct {
	channelID int64
	kind      holdKind
	level     int
	resume    bool // the restart of a deferred channel
	source    int64
}

// compareLocked lets go of the holds that are no longer wanted, notes how held streams ended,
// attaches wanted holds to streams that run anyway and returns the starts that are due, in order:
// durable channels (the longest deferred first, then by channel number), then «automatisch» in
// the order of its list.
func (r *reception) compareLocked(now time.Time) []startReq {
	s := r.s
	for ch, h := range r.held {
		kind, wanted := r.want[ch]
		if h.gone {
			delete(r.held, ch)
			if wanted && kind.durable() {
				r.endedLocked(ch, kind, h, now)
			}
			continue
		}
		switch {
		case !wanted || kind != h.kind:
			// End of a window, strategy changed, off the list «automatisch»: at once (5.3).
			delete(r.held, ch)
			h.gone = true
			s.dropHoldLocked(h, EndOther)
		case kind == holdAutomatic && s.precautionPausedLocked(h.st):
			// Precautionary reception of the source rests, or a deferred channel waits: the
			// automatic hold ends at once and comes back by its own rule.
			delete(r.held, ch)
			h.gone = true
			s.dropHoldLocked(h, EndOther)
		case h.st.isReady():
			delete(r.outage, ch)
			if d := r.deferred[ch]; d != nil && d.resuming {
				r.resumedLocked(ch, d)
			}
		}
	}
	for ch := range r.deferred {
		if k, ok := r.want[ch]; !ok || !k.durable() {
			delete(r.deferred, ch)
		}
	}
	for ch := range r.outage {
		if k, ok := r.want[ch]; !ok || !k.durable() {
			delete(r.outage, ch)
		}
	}
	for ch, until := range r.autoFail {
		if now.After(until) {
			delete(r.autoFail, ch)
		}
	}

	var durable, resume, auto []startReq
	for _, c := range r.plan.Channels {
		kind, ok := r.want[c.ID]
		if !ok || !kind.durable() || r.held[c.ID] != nil {
			continue
		}
		if r.attachLocked(c.ID, kind) {
			continue
		}
		req := startReq{channelID: c.ID, kind: kind, level: levelDurable, source: c.FirstSource}
		if d := r.deferred[c.ID]; d != nil {
			if !r.resumeDueLocked(d, now) {
				continue
			}
			req.level, req.resume = levelPrecaution, true
			resume = append(resume, req)
			continue
		}
		if o := r.outage[c.ID]; o != nil && now.Before(o.next) {
			continue
		}
		durable = append(durable, req)
	}
	sortResumes(resume, r.deferred)
	for _, id := range r.auto {
		if r.want[id] != holdAutomatic || r.held[id] != nil || !r.autoFail[id].IsZero() {
			continue
		}
		if r.attachLocked(id, holdAutomatic) {
			continue
		}
		auto = append(auto, startReq{channelID: id, kind: holdAutomatic, level: levelPrecaution})
	}
	return append(append(resume, durable...), auto...)
}

// attachLocked hangs the wanted hold of the channel on its stream when one runs anyway (a viewer
// started it): no second connection, and a deferred channel runs again (5.3 restart rule 4).
// «Automatisch» hangs itself only on a stream it may keep (switchedAllowedLocked), and not while it
// pauses (precautionPausedLocked): otherwise it would end the grace of 5.3 «Freigabe» when the viewer
// leaves (second review of stage 3, finding 5).
func (r *reception) attachLocked(channelID int64, kind holdKind) bool {
	s := r.s
	st := s.streams[channelID]
	if st == nil || st.ending || st.hidden ||
		(kind.switched() && (!st.switchedAllowedLocked() || s.precautionPausedLocked(st))) {
		return false
	}
	r.held[channelID] = s.addHoldLocked(st, kind, receptionOwner)
	if d := r.deferred[channelID]; d != nil {
		r.resumedLocked(channelID, d)
	}
	return true
}

// attachViewerLocked is called by the stream management after a viewer hold was added: a wanted
// hold of the reception that has no stream hangs itself on this one at once.
func (s *Service) attachViewerLocked(st *stream) {
	r := s.rcp
	if r == nil || st.hidden {
		return
	}
	kind, ok := r.want[st.channelID]
	if h := r.held[st.channelID]; !ok || (h != nil && !h.gone) {
		return
	}
	r.attachLocked(st.channelID, kind)
}

// endedLocked notes how the stream of a durable channel ended that is still wanted: deferred when
// the source refused it or it gave way (yieldLocked noted that already), on the extended ladder
// after an outage, started again at once after a stop by the administrator.
func (r *reception) endedLocked(ch int64, kind holdKind, h *Hold, now time.Time) {
	code := codeOfErr(h.err)
	d := r.deferred[ch]
	switch {
	case d != nil && !d.resuming:
		return // deferred while it ran (yielded)
	case code == CodeShutdown || code == CodeStopped || code == CodeOwnerGone || code == "":
		delete(r.deferred, ch)
		return // the server shuts down, or the administrator stopped it: it starts again at once
	case code == CodeRejected:
		r.deferLocked(ch, kind, DeferSourceRejected, h.st.cur.SourceID, h.st.ring, now)
	case code == CodeCapacity:
		r.deferLocked(ch, kind, DeferCapacity, 0, h.st.ring, now)
	default:
		delete(r.deferred, ch)
		o := r.outage[ch]
		if o == nil || (o.code == CodeNotPermitted) != (code == CodeNotPermitted) {
			// A missing confirmation is no outage: what comes after it counts from now.
			o = &outageMark{since: now}
			r.outage[ch] = o
		}
		o.code = code
		o.next = now.Add(r.outageWait(o, now))
		o.attempts++
		if o.skipped = h.st.endErr != nil && h.st.endErr.skipped; o.skipped {
			// The change it waits for may have come since the attempt read its entries: ask once more.
			r.dirty.Store(true)
		}
	}
}

// outageWait is the next wait of the extended ladder of a durable channel: 60 s, then every
// 5 minutes, from the first hour on every 15 minutes.
func (r *reception) outageWait(o *outageMark, now time.Time) time.Duration {
	switch {
	case o.attempts == 0:
		return r.k.outageFirst
	case now.Sub(o.since) < r.k.outageHour:
		return r.k.outageEvery
	}
	return r.k.outageLate
}

func codeOfErr(err error) string {
	var se *StreamError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// startDue makes the due starts, at most startsPerSecond a second. Until the first pass after the
// start of the server is done, two channels of the same source never start at once (5.3
// «Serverneustart» 4): a channel waits while another start on its first source has not run yet.
func (r *reception) startDue(ctx context.Context, starts []startReq, now time.Time) {
	kept := r.starts[:0]
	for _, t := range r.starts {
		if now.Sub(t) < time.Second {
			kept = append(kept, t)
		}
	}
	r.starts = kept
	busy := map[int64]bool{}
	if !r.booted {
		busy = r.startingSources()
	}
	for _, req := range starts {
		if len(r.starts) >= r.k.startsPerSecond {
			return
		}
		if !r.booted && req.source != 0 {
			if busy[req.source] {
				continue
			}
			busy[req.source] = true
		}
		r.starts = append(r.starts, now)
		r.start(ctx, req, now)
	}
	if !r.booted {
		r.bootDone(ctx, starts)
	}
}

// startingSources returns the sources on which a start of the reception has not run yet.
func (r *reception) startingSources() map[int64]bool {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int64]bool{}
	for _, h := range r.held {
		if !h.gone && !h.st.isReady() && !h.st.ending && h.st.cur.SourceID != 0 {
			out[h.st.cur.SourceID] = true
		}
	}
	return out
}

// start makes one start of the reception.
func (r *reception) start(ctx context.Context, req startReq, now time.Time) {
	s := r.s
	h, err := s.acquireAs(ctx, req.channelID, req.kind, receptionOwner, req.level)
	// A durable channel that cannot start keeps the reservation of its real ring for the criterion
	// of its restart, not the least ring (review of stage 3, M2).
	var ring int64
	if err != nil && req.kind.durable() && ctx.Err() == nil {
		if es, rerr := s.res.Entries(ctx, req.channelID); rerr == nil {
			_, ring = ringFor(es)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		if r.want[req.channelID] != req.kind || r.held[req.channelID] != nil {
			if r.held[req.channelID] != h {
				h.gone = true
				s.dropHoldLocked(h, EndOther)
			}
			return
		}
		r.held[req.channelID] = h
		if d := r.deferred[req.channelID]; d != nil {
			d.resuming = true
		}
		return
	}
	if !req.kind.durable() {
		// «automatisch» that cannot start ends without a word and is tried with the next list.
		r.autoFail[req.channelID] = now.Add(r.k.autoEvery)
		return
	}
	var ce *model.LiveCapacityError
	capacity := errors.As(err, &ce)
	cause := DeferCapacity
	var me *ringMemoryError
	if errors.As(err, &me) {
		cause = DeferMemory
	}
	if d := r.deferred[req.channelID]; req.resume && d != nil && !errors.Is(err, ErrShuttingDown) && ctx.Err() == nil {
		// A restart that failed, for whatever reason, stays deferred and waits for the next step
		// of its backoff, never for the next tick (review of stage 3, M2).
		if !capacity {
			cause = d.Cause
		}
		if errors.Is(err, model.ErrNotFound) {
			r.dirty.Store(true)
		} else if !capacity {
			s.log.Warn("live reception restart", "channel_id", req.channelID, "err", err)
		}
		d.resuming = true
		r.deferLocked(req.channelID, req.kind, cause, d.sourceID, ring, now)
		return
	}
	switch {
	case capacity:
		r.deferLocked(req.channelID, req.kind, cause, 0, ring, now)
	case errors.Is(err, model.ErrNotFound):
		r.dirty.Store(true) // the channel went away: the plan is stale
	case errors.Is(err, ErrShuttingDown) || ctx.Err() != nil:
	default:
		s.log.Warn("live reception start", "channel_id", req.channelID, "err", err)
		o := r.outage[req.channelID]
		if o == nil {
			o = &outageMark{since: now}
			r.outage[req.channelID] = o
		}
		o.next = now.Add(r.outageWait(o, now))
		o.attempts++
	}
}

// sqlReceptionStore is the receptionStore over the database (queries/live/reception.sql).
type sqlReceptionStore struct {
	q   *liveq.Queries
	loc func() *time.Location // the zone of the job windows: the fallback of an unknown zone
}

func (st sqlReceptionStore) plan(ctx context.Context) (receptionPlan, error) {
	cfg, err := st.q.GetLiveReceptionConfig(ctx)
	if err != nil {
		return receptionPlan{}, fmt.Errorf("get live reception config: %w", err)
	}
	p := receptionPlan{PreloadGlobal: cfg.PreloadGlobal == 1, AutomaticKeep: int(cfg.AutomaticKeep),
		AutomaticFavorites: cfg.AutomaticFavorites == 1, Schedules: map[int64]Schedule{}}
	chans, err := st.q.ListLiveReceptionChannels(ctx)
	if err != nil {
		return receptionPlan{}, fmt.Errorf("list live reception channels: %w", err)
	}
	for _, c := range chans {
		p.Channels = append(p.Channels, planChannel{ID: c.ID, Number: c.Number, Strategy: Strategy(c.Strategy),
			ScheduleID: c.ScheduleID, Switched: c.Switched == 1, FirstSource: c.FirstSourceID})
	}
	scheds, err := st.q.ListLiveReceptionSchedules(ctx)
	if err != nil {
		return receptionPlan{}, fmt.Errorf("list live reception schedules: %w", err)
	}
	for _, sc := range scheds {
		p.Schedules[sc.ID] = Schedule{ID: sc.ID, Name: sc.Name, Zone: loadZone(sc.Tz, st.loc())}
	}
	wins, err := st.q.ListLiveReceptionWindows(ctx)
	if err != nil {
		return receptionPlan{}, fmt.Errorf("list live reception windows: %w", err)
	}
	for _, w := range wins {
		sc, ok := p.Schedules[w.ScheduleID]
		if !ok {
			continue
		}
		win := ScheduleWindow{Weekdays: uint8(w.Weekdays & 127), Start: int(w.StartMinute), End: int(w.EndMinute)}
		if win.Valid() {
			sc.Windows = append(sc.Windows, win)
			p.Schedules[w.ScheduleID] = sc
		}
	}
	return p, nil
}

func (st sqlReceptionStore) useDays(ctx context.Context, since, now time.Time, min time.Duration) ([]channelUse, error) {
	rows, err := st.q.ListLiveChannelUseDays(ctx, liveq.ListLiveChannelUseDaysParams{
		Since: since.UnixMilli(), Now: now.UnixMilli(), MinMs: min.Milliseconds()})
	if err != nil {
		return nil, err
	}
	out := make([]channelUse, 0, len(rows))
	for _, r := range rows {
		out = append(out, channelUse{ChannelID: r.ChannelID, Days: int(r.Days), LastShown: time.UnixMilli(r.LastShown)})
	}
	return out, nil
}

func (st sqlReceptionStore) watchingFavorites(ctx context.Context) ([]int64, error) {
	rows, err := st.q.ListLiveWatchingFavorites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ChannelID)
	}
	return out, nil
}

// SourceHint is the hint of the administration at a source (LiveSource.hint, E-28-02 (b), 15
// LA-02): HintSingleConnection while what the server learned from pattern A or B holds
// (precautionary reception rests, or single-stream operation), "" otherwise. The catalogue shows
// it only where the switch «Vorladen für Sender dieser Quelle» is on.
func (s *Service) SourceHint(sourceID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.sources[sourceID]
	if src == nil || src.runtime(s.now()) == nil {
		return ""
	}
	return HintSingleConnection
}
