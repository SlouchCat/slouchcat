package live

import (
	"sync"
	"time"
)

// Operating counters of the administration (concept 31 sections 5.7 and 17.3): per channel the
// generations and the access points without an IDR picture in the last hour, in memory only. No
// measuring tool (17.3): the counters the overview and the channel table need anyway.

// unsteadyPerHour is the threshold of «unruhige Quelle» (5.7): a channel with this many
// generations in the last hour.
const unsteadyPerHour = 6

// hourly counts events in the last hour in buckets of one minute.
type hourly struct {
	n     [60]int
	stamp [60]int64 // the minute (Unix) a bucket counts
}

func (h *hourly) add(now time.Time) {
	m := now.Unix() / 60
	i := m % 60
	if h.stamp[i] != m {
		h.stamp[i], h.n[i] = m, 0
	}
	h.n[i]++
}

func (h *hourly) total(now time.Time) int {
	m := now.Unix() / 60
	t := 0
	for i, st := range h.stamp {
		if m-st < 60 {
			t += h.n[i]
		}
	}
	return t
}

// chanCounts are the counters of one channel; a nil one counts nothing.
type chanCounts struct {
	mu         sync.Mutex
	now        func() time.Time
	gens, rapX hourly
}

func (c *chanCounts) generation() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.gens.add(c.now())
	c.mu.Unlock()
}

func (c *chanCounts) withoutIDR() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.rapX.add(c.now())
	c.mu.Unlock()
}

// read returns the generations and the access points without IDR of the last hour.
func (c *chanCounts) read() (gens, withoutIDR int) {
	if c == nil {
		return 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	return c.gens.total(now), c.rapX.total(now)
}

// countsOf returns the counters of a channel, made at its first reception.
func (s *Service) countsOf(channelID int64) *chanCounts {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	c := s.counts[channelID]
	if c == nil {
		c = &chanCounts{now: s.now}
		s.counts[channelID] = c
	}
	return c
}

// countsRead returns the counters of a channel without making them.
func (s *Service) countsRead(channelID int64) (gens, withoutIDR int) {
	s.cmu.Lock()
	c := s.counts[channelID]
	s.cmu.Unlock()
	return c.read()
}
