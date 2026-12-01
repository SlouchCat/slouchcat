package dvr

// The internals the planner tests of package dvr_test look at.

// Reloads is how often the planner rebuilt its list after a jump of the clock.
func (s *Service) Reloads() int64 { return s.reloads.Load() }

// Planned reports whether the planner holds an entry of the recording.
func (s *Service) Planned(recordingID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.entries[recordingID]
	return ok
}

// WriterOf is the running writer of a recording, nil without one.
func (r *Recorder) WriterOf(recordingID string) *Writer { return r.writer(recordingID) }

// Busy reports whether an action of the planner runs.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.busy {
			return true
		}
	}
	return false
}
