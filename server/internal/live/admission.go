package live

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The admission of live TV (T-19, architecture 8.1, 8.2 and 8.5): four quantities in one place.
// The stream management counts the receivers and the byte budget (rings reserved at the start,
// the buffers of a transcode reserved at its admission) and the live sessions; the transcode
// units are counted by transcode.Manager (ReserveLive, P7). The space of the storage places comes
// with stage 4. The caps hold regardless of an empty stream limit of an account.
//
// Shortage frees in the order of 8.2 (stage 3, E-28-30 (a)), in one place, rankLocked:
//
//	0 streams without a hold (grace, an aborted connection), the oldest first; they do not count
//	  as taken at all
//	1 preloaded channels, the youngest first
//	2 channels held «automatisch», the last of the rank list first
//	3 checks of resting channels
//	4 offline downloads and deferrable jobs: only transcode units, by the existing preemption of
//	  transcode.Manager (interpretation Z-6); a receiver or a ring never waits on them
//	5 durable channels (permanent, scheduled in their window) without a consumer, the last started
//	  first, and only for a viewer: they are deferred («zurückgestellt», cause yielded)
//	6 the new request is refused: a viewer sees «Der Server ist ausgelastet», a durable channel
//	  that wants to start is deferred (capacity), a precautionary one ends without a word
//
// Who may free what is the level of the request: a viewer frees steps 0 to 5, a durable channel
// that starts steps 0 to 3 (never another durable channel), a precautionary request and the
// restart of a deferred channel only step 0 (they give way, 5.3). While a deferred channel waits,
// nothing precautionary starts (deferralWaitsLocked), so it is not kept away for good (review of
// stage 3, M3). A stream with a viewer is never freed, and neither is a durable channel for
// anything but a viewer.

// TranscodeBufferBytes is the reservation of one transcode without timeshift: feeder and output
// pieces, 16.8 MB (04 8.1, 14.3).
const TranscodeBufferBytes = 16_800_000

// ringShare is the part of the byte budget rings may take together: three quarters (04 8.1).
const ringShare = 0.75

// limits are the caps of live_config.
type limits struct {
	maxIngests  int
	maxSessions int
	budget      int64 // byte budget
}

func limitsOf(c model.LiveConfig) limits {
	mb := c.EffectiveRingBudgetMB
	if mb <= 0 {
		mb = c.RingBudgetMB
	}
	return limits{maxIngests: c.MaxIngests, maxSessions: c.MaxSessions, budget: int64(mb) << 20}
}

// ErrBufferBudget is the refusal of a transcode buffer: the byte budget beside the rings is used
// up (the transcode is refused «ausgelastet», never a recording).
var ErrBufferBudget = &model.LiveCapacityError{}

// usageLocked returns the receivers with a hold and the bytes of all rings. A ring counts until its
// stream has finished and left the registry: a stream that ends still holds its memory for a
// moment, and new rings beside it would go over the budget.
func (s *Service) usageLocked() (ingests int, rings int64) {
	for _, st := range s.streams {
		rings += st.ring
		if !st.ending && len(st.holds) > 0 {
			ingests++
		}
	}
	return ingests, rings
}

// endingLocked returns the rings of the streams that end and when each is gone.
func (s *Service) endingLocked() (bytes int64, done []<-chan struct{}) {
	for _, st := range s.streams {
		if st.ending {
			bytes += st.ring
			done = append(done, st.done)
		}
	}
	return bytes, done
}

// Steps of the rank order (8.2) a stream belongs to, and the levels of requests: a request of
// level n may free the streams of the steps below n.
const (
	stepNoHold    = 0
	stepPreload   = 1
	stepAutomatic = 2
	stepCheck     = 3
	stepDurable   = 5
	stepConsumer  = 7 // never freed

	levelPrecaution = stepPreload     // frees only streams without a hold
	levelDurable    = stepDurable - 1 // frees steps 0 to 3
	levelViewer     = stepDurable + 1 // frees steps 0 to 5
)

// stepLocked returns the step of the rank order the stream belongs to: the highest of its holds.
func (st *stream) stepLocked() int {
	step := stepNoHold
	for h := range st.holds {
		var k int
		switch {
		case h.kind.consumer():
			k = stepConsumer
		case h.kind.durable():
			k = stepDurable
		case h.kind == holdCheck:
			k = stepCheck
		case h.kind == holdAutomatic:
			k = stepAutomatic
		default:
			k = stepPreload
		}
		step = max(step, k)
	}
	return step
}

// levelLocked is the level of a request for the stream st itself (a ring that grows): what its
// holds may free.
func (st *stream) levelLocked() int {
	switch st.stepLocked() {
	case stepConsumer:
		return levelViewer
	case stepDurable:
		return levelDurable
	}
	return levelPrecaution
}

// newestLocked is when the stream got its most recent hold of a kind for which the youngest
// gives way first (preload, durable: the last started first).
func (st *stream) newestLocked(durable bool) time.Time {
	var t time.Time
	for h := range st.holds {
		if h.kind.durable() == durable && h.at.After(t) {
			t = h.at
		}
	}
	return t
}

// freeableLocked lists the streams a request of level may free, in the order of 8.2.
func (s *Service) freeableLocked(except *stream, level int) []*stream {
	type cand struct {
		st   *stream
		step int
	}
	var out []cand
	for _, st := range s.streams {
		if st == except || st.ending {
			continue
		}
		if step := st.stepLocked(); step < level {
			out = append(out, cand{st, step})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.step != b.step {
			return a.step < b.step
		}
		switch a.step {
		case stepPreload:
			return a.st.newestLocked(false).After(b.st.newestLocked(false))
		case stepAutomatic:
			return s.automaticRankLocked(a.st.channelID) > s.automaticRankLocked(b.st.channelID)
		case stepDurable:
			return a.st.newestLocked(true).After(b.st.newestLocked(true))
		}
		return a.st.idleSince.Before(b.st.idleSince)
	})
	sts := make([]*stream, len(out))
	for i, c := range out {
		sts[i] = c.st
	}
	return sts
}

// Causes of the end of a stream that gave way: for room on the server, for a connection of its
// source.
const (
	causePlace   = "place"
	causeGaveWay = "yielded"
)

// freeLocked ends a stream for room. A durable channel is deferred (yielded) first, so that its
// hold stays and it comes back by itself.
func (s *Service) freeLocked(st *stream) {
	if st.stepLocked() == stepDurable {
		s.yieldLocked(st, 0)
	}
	s.endLocked(st, &StreamError{Code: CodeCapacity}, causePlace)
}

// makeRoomLocked frees what a request of level may free, in the order of 8.2, until a place under
// the cap of receivers is free (needSlot) and fits holds once the rings of the ending streams are
// back (fits gets those bytes as credit). It plans first and frees only when that is enough: a
// request that is refused anyway ends nothing and defers nothing. It reports whether there is
// room now, and otherwise the ends to wait for when there will be.
func (s *Service) makeRoomLocked(except *stream, level int, needSlot bool, maxIngests int,
	fits func(credit int64) bool,
) (now bool, wait []<-chan struct{}) {
	pick, ok := s.planRoomLocked(except, level, needSlot, maxIngests, fits)
	if !ok {
		return false, nil
	}
	for _, st := range pick {
		s.freeLocked(st)
	}
	if fits(0) {
		return true, nil
	}
	_, wait = s.endingLocked()
	return false, wait
}

// planRoomLocked is the plan of makeRoomLocked without freeing anything: the streams it would end,
// and whether that makes room (also once the streams that end now are gone).
func (s *Service) planRoomLocked(except *stream, level int, needSlot bool, maxIngests int,
	fits func(credit int64) bool,
) (pick []*stream, ok bool) {
	ingests, _ := s.usageLocked()
	slot := func(freed int) bool { return !needSlot || ingests-freed < maxIngests }
	if slot(0) && fits(0) {
		return nil, true
	}
	credit, _ := s.endingLocked()
	freed := 0
	for _, st := range s.freeableLocked(except, level) {
		if slot(freed) && fits(credit) {
			break
		}
		if len(st.holds) == 0 && fits(credit) {
			continue // takes no place, and its ring is not needed
		}
		pick = append(pick, st)
		credit += st.ring
		if len(st.holds) > 0 {
			freed++
		}
	}
	return pick, slot(freed) && fits(credit)
}

// roomPending is the refusal of an admission that fits once the streams that end are gone; the
// caller waits for them (at most endWait) and tries once more, or returns err.
type roomPending struct {
	wait []<-chan struct{}
	err  error
}

func (e *roomPending) Error() string { return e.err.Error() }
func (e *roomPending) Unwrap() error { return e.err }

// waitRoom waits for the ends of a roomPending, each at most endWait.
func (s *Service) waitRoom(ctx context.Context, rp *roomPending) {
	for _, d := range rp.wait {
		waitDone(ctx, d, s.k.endWait)
	}
}

// admitStreamLocked admits a new receiver for the channel with a ring of ring bytes for a request
// of level, freeing what that level may free (8.2). The places reserved for recordings on other
// channels count as taken (reservedLocked). The error is a *model.LiveCapacityError with the cap
// reached, or a *roomPending when the ring fits once streams that end are gone.
func (s *Service) admitStreamLocked(l limits, ring int64, level int, channelID int64) error {
	resN, resRing := s.reservedLocked(channelID)
	fits := func(credit int64) bool {
		_, rings := s.usageLocked()
		rings += ring + resRing - credit
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	now, wait := s.makeRoomLocked(nil, level, true, l.maxIngests-resN, fits)
	switch {
	case now:
		return nil
	case wait != nil:
		return &roomPending{wait: wait, err: &model.LiveCapacityError{}}
	}
	if ingests, _ := s.usageLocked(); ingests+resN >= l.maxIngests {
		return &model.LiveCapacityError{Limit: l.maxIngests}
	}
	return &model.LiveCapacityError{}
}

// fitsLocked reports whether a new receiver with a ring of ring bytes would be admitted now for a
// request of level, freeing what that level may free (a dry run of admitStreamLocked; the criterion
// of the restart of a deferred channel, 5.3, at levelPrecaution: it frees nothing that is held).
func (s *Service) fitsLocked(l limits, ring int64, level int) bool {
	resN, resRing := s.reservedLocked(0)
	fits := func(credit int64) bool {
		_, rings := s.usageLocked()
		rings += ring + resRing - credit
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	_, ok := s.planRoomLocked(nil, level, true, l.maxIngests-resN, fits)
	return ok
}

// growLocked asks whether the ring of st may grow to bytes (a bitrate above the reservation,
// T-7): streams without a hold give way; otherwise, and while their rings are not back yet, the
// stream keeps its ring (the watch asks again a second later). A stream that ends never grows.
func (s *Service) growLocked(st *stream, bytes int64, l limits) bool {
	if st.ending {
		return false
	}
	_, resRing := s.reservedLocked(0)
	fits := func(credit int64) bool {
		_, rings := s.usageLocked()
		rings += bytes - st.ring + resRing - credit
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	now, _ := s.makeRoomLocked(st, st.levelLocked(), false, 0, fits)
	return now
}

// AdmitSession admits a live session under the cap max_sessions (default 20). release gives the
// place back; it is idempotent. The error is a *model.LiveCapacityError. The admitted sessions are
// «jemand schaut Live-TV» of the strategy «automatisch» (6.2).
func (s *Service) AdmitSession(ctx context.Context) (release func(), err error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	l := limitsOf(cfg)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrShuttingDown
	}
	if s.sessions >= l.maxSessions {
		return nil, &model.LiveCapacityError{Limit: l.maxSessions}
	}
	s.sessions++
	return s.onceLocked(func() {
		s.sessions--
		if s.sessions == 0 {
			s.lastSession = s.now()
		}
	}), nil
}

// ReserveBuffer reserves the buffers of one transcode without timeshift (TranscodeBufferBytes)
// from the part of the byte budget beside the rings, freeing what a viewer may free if needed
// (steps 0 to 5 of 8.2: the transcode serves a viewer). The least parts of the running recordings
// (recMin) are not its to take (11 5.3).
// The error is ErrBufferBudget (errors.Is model.ErrLiveCapacity).
func (s *Service) ReserveBuffer(ctx context.Context) (release func(), err error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	l := limitsOf(cfg)
	for waited := false; ; waited = true {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrShuttingDown
		}
		_, resRing := s.reservedLocked(0)
		fits := func(credit int64) bool {
			_, rings := s.usageLocked()
			return rings+resRing-credit+s.buffers+s.recMin+TranscodeBufferBytes <= l.budget
		}
		now, wait := s.makeRoomLocked(nil, levelViewer, false, 0, fits)
		if now {
			s.buffers += TranscodeBufferBytes
			release = s.onceLocked(func() { s.buffers -= TranscodeBufferBytes })
			s.mu.Unlock()
			return release, nil
		}
		s.mu.Unlock()
		if wait == nil || waited {
			return nil, ErrBufferBudget
		}
		s.waitRoom(ctx, &roomPending{wait: wait})
	}
}

// TakeBacklog implements timeshift.Budget: the backlog of the writer of a session buffer counts
// against the byte budget while it is in use (04 8.1, T-8), beside the rings and the buffers of the
// transcodes. Nothing gives way for it: false when it does not fit, and the writer drops the data
// up to the next keyframe (the ring is never held up). The least parts of the running recordings
// (recMin) and the rings reserved for recordings are not its to take.
func (s *Service) TakeBacklog(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	_, resRing := s.reservedLocked(0)
	if _, rings := s.usageLocked(); rings+resRing+s.buffers+s.recMin+n > s.limits.budget {
		return false
	}
	s.buffers += n
	return true
}

// GiveBacklog implements timeshift.Budget: n bytes taken before go back.
func (s *Service) GiveBacklog(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buffers -= n
}

// onceLocked wraps fn (run under s.mu) into an idempotent release that takes the lock.
func (s *Service) onceLocked(fn func()) func() {
	done := false
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !done {
			done = true
			fn()
		}
	}
}

// ErrShuttingDown refuses new holds, sessions and buffers once the shutdown began.
var ErrShuttingDown = errors.New("live: shutting down")
