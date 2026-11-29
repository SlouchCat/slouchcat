package live

import (
	"context"
	"errors"
	"sort"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The admission of live TV (T-19, architecture 8.1, 8.2 and 8.5): four quantities in one place.
// The stream management counts the receivers and the byte budget (rings reserved at the start,
// the buffers of a transcode reserved at its admission) and the live sessions; the transcode
// units are counted by transcode.Manager (ReserveLive, P7). The space of the storage places comes
// with stage 4. The caps hold regardless of an empty stream limit of an account.
//
// Shortage frees in the order of 8.2; in stage 1a only step 0 exists: streams without a hold
// (grace, an aborted connection), the oldest first. They do not count as taken at all. Streams
// with a viewer are never freed; if freeing is not enough, the new request is refused with
// «Der Server ist ausgelastet» (step 6).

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

// freeableLocked lists the streams without a hold, the oldest idle first (8.2 step 0).
func (s *Service) freeableLocked(except *stream) []*stream {
	var out []*stream
	for _, st := range s.streams {
		if st != except && !st.ending && len(st.holds) == 0 {
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].idleSince.Before(out[j].idleSince) })
	return out
}

// makeRoomLocked ends streams without a hold, the oldest idle first, until fits holds once the
// rings of the ending streams are back (fits gets those bytes as credit). It reports whether there
// is room now, and otherwise the ends to wait for when there will be.
func (s *Service) makeRoomLocked(except *stream, fits func(credit int64) bool) (now bool, wait []<-chan struct{}) {
	if fits(0) {
		return true, nil
	}
	credit, _ := s.endingLocked()
	for _, st := range s.freeableLocked(except) {
		if fits(credit) {
			break
		}
		s.endLocked(st, &StreamError{Code: CodeCapacity}, "place")
		credit += st.ring
	}
	if !fits(credit) {
		return false, nil
	}
	_, wait = s.endingLocked()
	return false, wait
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

// admitStreamLocked admits a new receiver with a ring of ring bytes, freeing streams without a
// hold if needed. The error is a *model.LiveCapacityError with the cap reached, or a *roomPending
// when the ring fits once streams that end are gone.
func (s *Service) admitStreamLocked(l limits, ring int64) error {
	ingests, _ := s.usageLocked()
	if ingests >= l.maxIngests {
		// Streams without a hold do not count as receivers: freeing them makes no place here.
		return &model.LiveCapacityError{Limit: l.maxIngests}
	}
	fits := func(credit int64) bool {
		_, rings := s.usageLocked()
		rings += ring - credit
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	now, wait := s.makeRoomLocked(nil, fits)
	switch {
	case now:
		return nil
	case wait != nil:
		return &roomPending{wait: wait, err: &model.LiveCapacityError{}}
	}
	return &model.LiveCapacityError{}
}

// growLocked asks whether the ring of st may grow to bytes (a bitrate above the reservation,
// T-7): streams without a hold give way; otherwise, and while their rings are not back yet, the
// stream keeps its ring (the watch asks again a second later). A stream that ends never grows.
func (s *Service) growLocked(st *stream, bytes int64, l limits) bool {
	if st.ending {
		return false
	}
	fits := func(credit int64) bool {
		_, rings := s.usageLocked()
		rings += bytes - st.ring - credit
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	now, _ := s.makeRoomLocked(st, fits)
	return now
}

// AdmitSession admits a live session under the cap max_sessions (default 20). release gives the
// place back; it is idempotent. The error is a *model.LiveCapacityError.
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
	return s.onceLocked(func() { s.sessions-- }), nil
}

// ReserveBuffer reserves the buffers of one transcode without timeshift (TranscodeBufferBytes)
// from the part of the byte budget beside the rings, freeing streams without a hold if needed.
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
		fits := func(credit int64) bool {
			_, rings := s.usageLocked()
			return rings-credit+s.buffers+TranscodeBufferBytes <= l.budget
		}
		now, wait := s.makeRoomLocked(nil, fits)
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
