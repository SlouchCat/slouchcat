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

// usageLocked returns the receivers with a hold, the bytes of all rings and of the transcode
// buffers. Streams that end do not count.
func (s *Service) usageLocked() (ingests int, rings int64) {
	for _, st := range s.streams {
		if st.ending {
			continue
		}
		if len(st.holds) > 0 {
			ingests++
		}
		rings += st.ring
	}
	return ingests, rings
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

// admitStreamLocked admits a new receiver with a ring of ring bytes, freeing streams without a
// hold if needed. The error is a *model.LiveCapacityError with the cap reached.
func (s *Service) admitStreamLocked(l limits, ring int64) error {
	fits := func() (bool, int) {
		ingests, rings := s.usageLocked()
		if ingests >= l.maxIngests {
			return false, l.maxIngests
		}
		if float64(rings+ring) > ringShare*float64(l.budget) || rings+ring+s.buffers > l.budget {
			return false, 0
		}
		return true, 0
	}
	ok, limit := fits()
	for _, st := range s.freeableLocked(nil) {
		if ok {
			break
		}
		s.endLocked(st, &StreamError{Code: CodeCapacity}, "place")
		ok, limit = fits()
	}
	if !ok {
		return &model.LiveCapacityError{Limit: limit}
	}
	return nil
}

// growLocked asks whether the ring of st may grow to bytes (a bitrate above the reservation,
// T-7): streams without a hold give way; otherwise the stream keeps its ring.
func (s *Service) growLocked(st *stream, bytes int64, l limits) bool {
	fits := func() bool {
		_, rings := s.usageLocked()
		rings += bytes - st.ring
		return float64(rings) <= ringShare*float64(l.budget) && rings+s.buffers <= l.budget
	}
	ok := fits()
	for _, o := range s.freeableLocked(st) {
		if ok {
			break
		}
		s.endLocked(o, &StreamError{Code: CodeCapacity}, "place")
		ok = fits()
	}
	return ok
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrShuttingDown
	}
	fits := func() bool {
		_, rings := s.usageLocked()
		return rings+s.buffers+TranscodeBufferBytes <= l.budget
	}
	ok := fits()
	for _, st := range s.freeableLocked(nil) {
		if ok {
			break
		}
		s.endLocked(st, &StreamError{Code: CodeCapacity}, "place")
		ok = fits()
	}
	if !ok {
		return nil, ErrBufferBudget
	}
	s.buffers += TranscodeBufferBytes
	return s.onceLocked(func() { s.buffers -= TranscodeBufferBytes }), nil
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
