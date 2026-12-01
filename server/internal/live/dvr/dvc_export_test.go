package dvr

import "time"

// The internals the reconcile tests of package dvr_test look at (P11).

// PlanOf is what the planner holds of a recording: the start and the end of writing and the
// channel; ok is false without an entry.
func (s *Service) PlanOf(recordingID string) (write, end time.Time, channelID int64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[recordingID]
	if !ok {
		return time.Time{}, time.Time{}, 0, false
	}
	return e.writeAt, e.endAt, e.rec.ChannelID, true
}
