package dvrtest

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
)

// --- SeriesGuide -----------------------------------------------------------------------------

// Series is the programme guide of the series rules with the airings the test sets.
type Series struct {
	mu      sync.Mutex
	airings []dvr.SeriesAiring
	err     error
	calls   int
}

var _ dvr.SeriesGuide = (*Series)(nil)

// Set replaces the airings, as a new import of the programme data does.
func (s *Series) Set(airings ...dvr.SeriesAiring) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.airings = slices.Clone(airings)
}

// Add adds airings.
func (s *Series) Add(airings ...dvr.SeriesAiring) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.airings = append(s.airings, airings...)
}

// Fail makes every call fail with err (nil: answer again).
func (s *Series) Fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

// Calls returns how often Airings was asked.
func (s *Series) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Airings implements dvr.SeriesGuide: the airings with the title in full on one of the channels that
// start in [from, to), by start and channel.
func (s *Series) Airings(_ context.Context, titleNorm string, channelIDs []int64, from, to time.Time) ([]dvr.SeriesAiring, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	var out []dvr.SeriesAiring
	for _, a := range s.airings {
		if a.TitleNorm == titleNorm && slices.Contains(channelIDs, a.ChannelID) && !a.Start.Before(from) && a.Start.Before(to) {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b dvr.SeriesAiring) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.ChannelID, b.ChannelID)
	})
	return out, nil
}

// MarksReruns implements dvr.SeriesGuide: the channels with at least one airing marked as a rerun.
func (s *Series) MarksReruns(_ context.Context, channelIDs []int64) (map[int64]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	out := map[int64]bool{}
	for _, a := range s.airings {
		if a.Rerun && slices.Contains(channelIDs, a.ChannelID) {
			out[a.ChannelID] = true
		}
	}
	return out, nil
}
