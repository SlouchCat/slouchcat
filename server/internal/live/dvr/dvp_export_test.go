package dvr

import "context"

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

// PutStale plans the row of a recording as a Replan that read it at rev would (with its times now):
// the late arrival of an older read.
func (s *Service) PutStale(ctx context.Context, recordingID string, rev int64) error {
	row, err := s.read.DvpGet(ctx, recordingID)
	if err != nil {
		return err
	}
	cfg, err := s.config(ctx)
	if err != nil {
		return err
	}
	row.Rev = rev
	s.put(s.entryOf(recordingOf(row), cfg), true)
	return nil
}

// PlannedRev is the rev of the planned entry of a recording, -1 without one.
func (s *Service) PlannedRev(recordingID string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[recordingID]; ok {
		return e.rec.Rev
	}
	return -1
}

// Opens is how often the planner ran «Empfang öffnen».
func (s *Service) Opens() int64 { return s.opens.Load() }
