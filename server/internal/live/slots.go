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
	// errSlotsBusy: the login, or in sandbox mode the installation, has no free reception slot
	// (409 live_slots_busy).
	errSlotsBusy = model.ErrLiveSlotsBusy
	// errRestartHold: a slot without a viewer of a limited login is refused right after a start.
	errRestartHold = errors.New("live: kept-warm channels wait after a start")
)

// purpose is what a slot is taken for (5.6: every fetch of a stream address takes one).
type purpose int

const (
	forViewer purpose = iota // a fetch of a viewer
	forWarm                  // a channel received without a viewer (keep warm, neighbour)
	forProbe                 // the probe of an address, a list fetch
)

// slots counts the reception slots per login and, in sandbox mode, those of the limited logins
// together (5.6, 5.11 point 2). A slot is taken before a connection opens and given back when it
// is closed; it stays taken during recovery. Logins with a limit open one connection at a time,
// in the order of arrival, and after the lock time that follows a closed connection.
type slots struct {
	sandbox    bool
	sandboxCap int // in sandbox mode: slots of all limited logins together; 0 refuses every one
	started    time.Time
	// learned, if not nil, stores a lock time the login learned (in the sources of the login).
	learned func(key loginKey, lock time.Duration)

	mu     sync.Mutex
	logins map[loginKey]*loginSlots
	total  int // slots of limited logins in use
}

// loginSlots is the state of one login.
type loginSlots struct {
	capacity int
	limited  bool
	lock     time.Duration
	inUse    int
	lastFree time.Time
	queue    []chan struct{} // connection setups in the order of arrival; queue[0] runs
}

func newSlots(sandbox bool, sandboxCap int) *slots {
	return &slots{sandbox: sandbox, sandboxCap: sandboxCap, started: time.Now(), logins: map[loginKey]*loginSlots{}}
}

// configure brings the logins in line with the catalog. A login that is gone stays while slots
// of it are in use.
func (s *slots) configure(specs map[loginKey]*loginSpec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, sp := range specs {
		l := s.loginLocked(k)
		l.capacity, l.limited, l.lock = sp.capacity, sp.limited, time.Duration(sp.lockMS)*time.Millisecond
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

// acquire takes a slot of the login: model.ErrSandbox in sandbox mode without slots (and for
// every slot without a viewer, 5.11 point 1), errSlotsBusy when the login or the sandbox cap is
// full, errRestartHold for a slot without a viewer of a limited login right after a start.
func (s *slots) acquire(k loginKey, p purpose) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.loginLocked(k)
	if err := s.freeLocked(l, p); err != nil {
		return err
	}
	l.inUse++
	if l.limited {
		s.total++
	}
	return nil
}

// check reports what acquire would answer now for a viewer, without taking a slot: step 3 of the
// admission (5.8) answers before the limits are read.
func (s *slots) check(k loginKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.freeLocked(s.loginLocked(k), forViewer)
}

func (s *slots) freeLocked(l *loginSlots, p purpose) error {
	if s.sandbox && l.limited && (s.sandboxCap <= 0 || p == forWarm) {
		return model.ErrSandbox
	}
	if p == forWarm && l.limited && time.Since(s.started) < restartHold {
		return errRestartHold
	}
	if l.inUse >= l.capacity || (s.sandbox && l.limited && s.total >= s.sandboxCap) {
		return errSlotsBusy
	}
	return nil
}

// release gives a slot of the login back.
func (s *slots) release(k loginKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.logins[k]
	if l == nil || l.inUse == 0 {
		return
	}
	l.inUse--
	l.lastFree = time.Now()
	if l.limited {
		s.total--
	}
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
			s.learn(k, l)
		}
		leave()
	}, nil
}

// learn doubles the lock time of a login after a refusal for its limit (first lockFirst, at most
// lockMax) and stores it.
func (s *slots) learn(k loginKey, l *loginSlots) {
	s.mu.Lock()
	switch {
	case l.lock <= 0:
		l.lock = lockFirst
	default:
		l.lock = min(2*l.lock, lockMax)
	}
	l.lastFree = time.Now()
	lock, learned := l.lock, s.learned
	s.mu.Unlock()
	if learned != nil {
		learned(k, lock)
	}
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

// usage returns the slots of a login and how many are taken.
func (s *slots) usage(k loginKey) (capacity, inUse int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.logins[k]; l != nil {
		return l.capacity, l.inUse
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
