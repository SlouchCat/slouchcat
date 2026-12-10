package live

import (
	"sync"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// sourceSlots is how many receptions one HTTP source may have open at once: the default of 5.6
// for HTTP sources. Package 1 has no setting for it (plan A.3 no. 8).
const sourceSlots = 1

// errSlotsBusy: the source, or in sandbox mode the installation, has no free reception slot
// (409 live_slots_busy).
var errSlotsBusy = model.ErrLiveSlotsBusy

// slots counts the receptions per source and, in sandbox mode, in total (5.6, 5.11 point 2, plan
// A.3 no. 9). A slot is taken before a connection opens and given back when it is closed; it stays
// taken during recovery.
type slots struct {
	sandbox    bool
	sandboxCap int // in sandbox mode: receptions of all sources together; 0 refuses every one

	mu        sync.Mutex
	perSource map[int64]int
	total     int
}

func newSlots(sandbox bool, sandboxCap int) *slots {
	return &slots{sandbox: sandbox, sandboxCap: sandboxCap, perSource: map[int64]int{}}
}

// acquire takes a slot of the source: model.ErrSandbox in sandbox mode without slots,
// errSlotsBusy when the source or the sandbox cap is full.
func (s *slots) acquire(sourceID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.freeLocked(sourceID); err != nil {
		return err
	}
	s.perSource[sourceID]++
	s.total++
	return nil
}

// check reports what acquire would answer now, without taking a slot: step 3 of the admission
// (5.8) answers before the limits are read, the slot is taken only when the reception starts.
func (s *slots) check(sourceID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.freeLocked(sourceID)
}

func (s *slots) freeLocked(sourceID int64) error {
	if s.sandbox && s.sandboxCap <= 0 {
		return model.ErrSandbox
	}
	if s.perSource[sourceID] >= sourceSlots || (s.sandbox && s.total >= s.sandboxCap) {
		return errSlotsBusy
	}
	return nil
}

// release gives a slot of the source back.
func (s *slots) release(sourceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.perSource[sourceID] == 0 {
		return
	}
	s.perSource[sourceID]--
	if s.perSource[sourceID] == 0 {
		delete(s.perSource, sourceID)
	}
	s.total--
}

// inUse returns the slots taken in total.
func (s *slots) inUse() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total
}
