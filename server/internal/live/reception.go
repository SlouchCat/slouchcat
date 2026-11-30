package live

import (
	"time"
)

// The reception core of stage 3 (concept 28, architecture 5 and 6; interpretation Z-3): the
// strategies run as a clock inside the live service, not as job kinds. The clock ticks once a
// second; each tick drives the reception, the preloading (P4) and the monitoring (P5). A change
// of the catalogue or the settings takes effect within 5 s through Reconcile.

// clockEvery is the period of the reception clock under the knobs (the tests speed it up).
func (s *Service) clockEvery() time.Duration {
	return max(time.Duration(float64(time.Second)/s.k.scale), 10*time.Millisecond)
}

// runClock ticks until stop is closed.
func (s *Service) runClock(stop <-chan struct{}) {
	t := time.NewTicker(s.clockEvery())
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.clockTick(s.now())
		}
	}
}

// clockTick is one tick of the reception clock.
func (s *Service) clockTick(now time.Time) {
	s.pre.tick(now)
	s.mon.tick(now)
}

// Reconcile is told by the catalogue after a change that touches the reception: a strategy or a
// schedule of channels, the default, the switch of a source, the settings of preloading and
// monitoring (P6). nil means every channel. The change takes effect within 5 s; Reconcile does
// not block.
func (s *Service) Reconcile(channelIDs []int64) {
	s.pre.reconcile(channelIDs)
	s.mon.reconcile(channelIDs)
}

// SourceTouched is told by the catalogue after the administrator changed a source without
// changing its rules (its switch «Vorladen für Sender dieser Quelle») or tested it: what the
// server learned from patterns A and B is forgotten, so the resting period starts again at
// 30 minutes, and «Zugang prüfen» is tried again at once (architecture 5.3). Running receivers
// stay.
func (s *Service) SourceTouched(sourceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceLocked(sourceID).resetLearnedLocked()
}
