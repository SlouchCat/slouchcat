package live

import (
	"context"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
)

// The stream management of the recordings (concept 28 stage 5, 11-dvr.md 3.3 and 3.3a, T-17,
// T-19): the hold «Aufnahme» and the byte budget of the writers. This is the seam of P4 for P6,
// which builds both here and in admission.go; until then a recording gets no stream and its writer
// only the least part of its backlog.

// RecordingStreams returns the stream management for the recordings (dvr.Streams).
func (s *Service) RecordingStreams() dvr.Streams { return recordingStreams{s: s} }

// RecordingBudget returns the byte budget of the writers of the recordings (dvr.Budget).
func (s *Service) RecordingBudget() dvr.Budget { return recordingBudget{s: s} }

type recordingStreams struct{ s *Service }

// Hold refuses until P6 builds the hold «Aufnahme».
func (recordingStreams) Hold(_ context.Context, _ string, channelID int64) (dvr.Stream, error) {
	return nil, fmt.Errorf("live: channel %d: no hold «Aufnahme» yet: %w", channelID, dvr.ErrChannelUnavailable)
}

// Reserve reserves nothing until P6 builds the reservation.
func (recordingStreams) Reserve(string, int64) func() { return func() {} }

type recordingBudget struct{ s *Service }

func (recordingBudget) Join() func()           { return func() {} }
func (recordingBudget) TakeBacklog(int64) bool { return false }
func (recordingBudget) GiveBacklog(int64)      {}
