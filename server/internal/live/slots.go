package live

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Times of the slots (concept 31 section 5.6).
const (
	// lockFirst is the first lock time a login learns when its provider refuses a connection
	// for its limit although a slot was free; every further refusal doubles it up to lockMax.
	lockFirst = time.Second
	lockMax   = 30 * time.Second
	// restartHold: after a start of the server, kept-warm channels of limited logins open only
	// after this long (a provider counts hard-cut connections for a while).
	restartHold = 60 * time.Second
)

var (
	// errSlotsBusy: the login has no free reception slot (409 live_slots_busy).
	errSlotsBusy = model.ErrLiveSlotsBusy
	// errRestartHold: a slot without a viewer of a limited login is refused right after a start.
	errRestartHold = errors.New("live: kept-warm channels wait after a start")
	// errTapGrace: a slot of the login was given back less than tapGrace ago (K32-T-52).
	errTapGrace = errors.New("live: a slot given back is kept for a viewer")
)

// purpose is what a slot is taken for (5.6: every fetch of a stream address takes one).
type purpose int

const (
	forViewer purpose = iota // a fetch of a viewer
	forWarm                  // a channel received without a viewer (keep warm, neighbour)
	forProbe                 // the probe of an address, a list fetch
	forTap                   // the tap of a recording, outside the grace of a viewer who switches
)

// slots counts the reception slots per login (5.6); sandbox mode changes nothing here (decision
// of 14 December 2026). A slot is taken before a connection opens and given back when it is
// closed; it stays taken during recovery. Logins with a limit open one connection at a time,
// in the order of arrival, and after the lock time that follows a closed connection.
type slots struct {
	started time.Time
	// learned, if not nil, stores a lock time the login learned (in the sources of the login).
	learned func(key loginKey, lock time.Duration)
	storeMu sync.Mutex // one store of a learned lock at a time (store)
	// freed, if not nil, is told outside the lock that a slot was given back or that the number of
	// slots of a login changed (concept 32, K32-T-05: the hint «Platz verfügbar»). It must not block.
	freed func()

	mu     sync.Mutex
	logins map[loginKey]*loginSlots
}

// loginSlots is the state of one login.
type loginSlots struct {
	capacity int
	limited  bool
	pool     loginKey // the login whose slots bound this one as well, "" = none
	lock     time.Duration
	inUse    int
	lastFree time.Time
	queue    []chan struct{} // connection setups in the order of arrival; queue[0] runs
	// freedAt is when a slot was given back last, opened or not (settled).
	freedAt time.Time
	// yield, if not nil, ends the attempt of a reception that holds on for a recording and has the
	// queue now (openHeld): no other setup of the login waits for it. heldRefused is when the
	// provider last refused such an attempt for its limit: only the next of them waits after it.
	yield       func()
	heldRefused time.Time
}

func newSlots() *slots {
	return &slots{started: time.Now(), logins: map[loginKey]*loginSlots{}}
}

// configure brings the logins in line with the catalog. A login that is gone stays while slots
// of it are in use.
func (s *slots) configure(specs map[loginKey]*loginSpec) {
	changed := false
	defer func() { // runs after the unlock below
		if changed && s.freed != nil {
			s.freed()
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, sp := range specs {
		l := s.loginLocked(k)
		changed = changed || l.capacity != sp.capacity || l.pool != sp.pool
		l.capacity, l.limited, l.lock = sp.capacity, sp.limited, time.Duration(sp.lockMS)*time.Millisecond
		l.pool = sp.pool
	}
	for k, l := range s.logins {
		if _, ok := specs[k]; !ok && l.inUse == 0 && len(l.queue) == 0 {
			delete(s.logins, k)
		}
	}
}

// loginLocked returns the state of a login; an unknown one has one limited slot.
func (s *slots) loginLocked(k loginKey) *loginSlots {
	l := s.logins[k]
	if l == nil {
		l = &loginSlots{capacity: defaultSlotsHTTP, limited: true}
		s.logins[k] = l
	}
	return l
}

// acquire takes a slot of the login: errSlotsBusy when the login is full, errRestartHold for a slot without a viewer of a limited login right after a start.
// For the tap of a recording it is errTapGrace inside the grace of K32-T-52, decided in the same step as
// the slot is taken: a viewer who switches may give its slot back at any moment.
func (s *slots) acquire(k loginKey, p purpose) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.loginLocked(k)
	if p == forTap && !s.settledLocked(k, tapGrace) {
		return errTapGrace
	}
	if err := s.freeLocked(k, l, p); err != nil {
		return err
	}
	l.inUse++
	return nil
}

// check reports what acquire would answer now for a viewer, without taking a slot: step 3 of the
// admission (5.8) answers before the limits are read.
func (s *slots) check(k loginKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.freeLocked(k, s.loginLocked(k), forViewer)
}

func (s *slots) freeLocked(k loginKey, l *loginSlots, p purpose) error {
	if p == forWarm && l.limited && time.Since(s.started) < restartHold {
		return errRestartHold
	}
	// The bound: the login itself with the logins it bounds, or its pool with all of them.
	b, bk := l, k
	if pl := s.logins[l.pool]; l.pool != "" && pl != nil {
		b, bk = pl, l.pool
	}
	if l.inUse >= l.capacity || s.boundUseLocked(bk) >= b.capacity {
		return errSlotsBusy
	}
	return nil
}

// boundUseLocked returns the slots taken of the login k together with the logins it bounds (its
// pool members).
func (s *slots) boundUseLocked(k loginKey) int {
	n := 0
	for key, l := range s.logins {
		if key == k || l.pool == k {
			n += l.inUse
		}
	}
	return n
}

// release gives a slot of the login back. opened tells that the slot had an open connection to the
// provider: only then does the lock time run from now. A slot whose setup never got a connection
// (a viewer that left while it waited for the lock) leaves the lock where it was, or every retry
// inside the lock would push it on and the channel would never start.
func (s *slots) release(k loginKey, opened bool) {
	if s.freed != nil {
		defer s.freed() // runs after the unlock below
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.logins[k]
	if l == nil || l.inUse == 0 {
		return
	}
	l.inUse--
	l.freedAt = time.Now()
	if opened {
		l.lastFree = time.Now()
	}
}

// lockLeft returns how long the next connection of a limited login still waits for the lock time
// after its last closed connection; 0 for a login without a limit or without a lock.
func (s *slots) lockLeft(k loginKey) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.logins[k]
	if l == nil || !l.limited {
		return 0
	}
	return max(0, time.Until(l.lastFree.Add(l.lock)))
}

// setup waits until the connection of a limited login may be set up: the setups before it in the
// order of arrival are done and the lock time since the last closed connection passed. done ends
// the setup; refusedByLimit tells that the provider refused it for its limit, so the login learns
// a longer lock time. A cancelled wait leaves the queue (an abandoned setup counts as closed,
// K31-F-13). Logins without a limit set up side by side.
func (s *slots) setup(ctx context.Context, k loginKey) (func(refusedByLimit bool), error) {
	s.mu.Lock()
	l := s.loginLocked(k)
	if !l.limited {
		s.mu.Unlock()
		return func(bool) {}, nil
	}
	turn := make(chan struct{})
	l.queue = append(l.queue, turn)
	if len(l.queue) == 1 {
		close(turn)
	}
	if l.yield != nil {
		l.yield() // the attempt of a held reception gives the queue up (concept 32, openHeld)
	}
	s.mu.Unlock()

	leave := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, q := range l.queue {
			if q == turn {
				l.queue = append(l.queue[:i], l.queue[i+1:]...)
				if i == 0 && len(l.queue) > 0 {
					close(l.queue[0])
				}
				return
			}
		}
	}
	select {
	case <-turn:
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
	for {
		s.mu.Lock()
		wait := time.Until(l.lastFree.Add(l.lock))
		s.mu.Unlock()
		if wait <= 0 {
			break
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			leave()
			return nil, ctx.Err()
		}
	}
	return func(refusedByLimit bool) {
		if refusedByLimit {
			s.learn(l)
		}
		leave()
		if refusedByLimit {
			s.store(k) // after leave: the queue does not wait for the database
		}
	}, nil
}

// learn doubles the lock time of a login after a refusal for its limit (first lockFirst, at most
// lockMax); the next setup waits for it from now.
func (s *slots) learn(l *loginSlots) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learnLocked(l)
}

// learnLocked is learn under the lock of the slots.
func (s *slots) learnLocked(l *loginSlots) {
	switch {
	case l.lock <= 0:
		l.lock = lockFirst
	default:
		l.lock = min(2*l.lock, lockMax)
	}
	l.lastFree = time.Now()
}

// store hands the current lock time of a login to learned. Stores run one at a time and each
// hands the value of its moment, so the last one stored is the current one.
func (s *slots) store(k loginKey) {
	if s.learned == nil {
		return
	}
	s.storeMu.Lock()
	defer s.storeMu.Unlock()
	s.learned(k, s.lockOf(k))
}

// inUse returns the slots taken in total.
func (s *slots) inUse() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, l := range s.logins {
		n += l.inUse
	}
	return n
}

// usage returns the slots of a login and how many are taken, those of the logins it bounds
// included.
func (s *slots) usage(k loginKey) (capacity, inUse int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.logins[k]; l != nil {
		return l.capacity, s.boundUseLocked(k)
	}
	return defaultSlotsHTTP, 0
}

// lockOf returns the current lock time of a login.
func (s *slots) lockOf(k loginKey) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.logins[k]; l != nil {
		return l.lock
	}
	return 0
}
