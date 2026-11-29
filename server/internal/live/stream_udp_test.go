package live

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
)

// C10 of the review of stage H: the hint multicast_no_packets expires noPacketsKeep after the last
// attempt without a datagram, not after the first; a deleted or disabled channel loses it at once.
func TestNoPacketsHintExpiry(t *testing.T) {
	s, _ := offline(t, 2, nil)
	now := time.Unix(1_900_000_000, 0)
	s.now = func() time.Time { return now }
	fail := func(channelID int64) {
		st := &stream{s: s, channelID: channelID, ch: Channel{ID: channelID, Name: "Testsender"}}
		s.mu.Lock()
		s.noteUDPLocked(st, Entry{SourceID: 1, SourceName: "Heimnetz"}, true, ingest.UDPStats{}, ingest.CodeTimeout, now)
		s.mu.Unlock()
	}
	fail(1)
	first := now
	now = now.Add(20 * time.Hour)
	fail(1) // still nothing
	now = now.Add(20 * time.Hour)
	n := s.NoPackets()
	if len(n) != 1 || !n[0].Since.Equal(first) {
		t.Fatalf("hint 20 h after the last attempt: %+v", n)
	}
	now = now.Add(5 * time.Hour)
	if n := s.NoPackets(); len(n) != 0 {
		t.Errorf("hint 25 h after the last attempt: %+v", n)
	}
	fail(1)
	fail(2)
	s.ChannelChanged(1, false)
	if n := s.NoPackets(); len(n) != 1 || n[0].ChannelID != 2 {
		t.Errorf("after the deletion of channel 1: %+v", n)
	}
}
