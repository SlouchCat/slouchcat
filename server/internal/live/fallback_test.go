package live

import (
	"testing"
	"time"
)

// TestFallbackQuarantineSteps is AK-L-100 with the clock set by the test: a failed entry is skipped
// for 30 s, 5 min, 30 min; a healthy run resets it; while every entry is in quarantine the stream
// stays where it is, so it never switches between A and B in step (at most one switch per
// quarantine period); an error that a retry does not heal leaves the entry for good; with one entry
// there is no quarantine.
func TestFallbackQuarantineSteps(t *testing.T) {
	s := New(Options{Resolver: newFakeRes()})
	st := &stream{s: s, channelID: 1, holds: map[*Hold]struct{}{}}
	a := Entry{StreamID: 11, SourceID: 1, Rank: 1}
	b := Entry{StreamID: 12, SourceID: 2, Rank: 2}
	usable := []Entry{a, b}
	st.known = usable
	t0 := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	s.mu.Lock()
	defer s.mu.Unlock()
	choose := func(at time.Duration) int64 {
		t.Helper()
		e, ok := st.chooseLocked(usable, t0.Add(at))
		if !ok {
			t.Fatalf("no entry at %v", at)
		}
		st.cur = e
		return e.StreamID
	}
	fail := func(at time.Duration, healthy, dead bool) time.Duration {
		t.Helper()
		st.failedLocked("dropped", healthy, dead, t0.Add(at))
		return st.quar[st.cur.StreamID].until.Sub(t0.Add(at))
	}
	steps := []struct {
		at      time.Duration
		want    int64
		fail    bool
		healthy bool
		period  time.Duration
	}{
		{0, 11, true, false, 30 * time.Second},                // A fails: 30 s
		{time.Second, 12, true, false, 30 * time.Second},      // B fails too: 30 s
		{2 * time.Second, 12, false, false, 0},                // every entry in quarantine: stays on B
		{29 * time.Second, 12, false, false, 0},               // still
		{31 * time.Second, 11, true, false, 5 * time.Minute},  // A is out: A again, fails: 5 min
		{32 * time.Second, 12, true, false, 5 * time.Minute},  // B out: fails: 5 min
		{4 * time.Minute, 12, false, false, 0},                // stays
		{6 * time.Minute, 11, true, false, 30 * time.Minute},  // A: 30 min
		{7 * time.Minute, 12, true, false, 30 * time.Minute},  // B: 30 min
		{40 * time.Minute, 11, true, false, 30 * time.Minute}, // the last step stays
		{41 * time.Minute, 12, true, true, 30 * time.Second},  // a healthy run resets B: 30 s
		{71 * time.Minute, 11, false, false, 0},               // A is first in rank again
	}
	for _, x := range steps {
		if got := choose(x.at); got != x.want {
			t.Fatalf("at %v: entry %d, want %d", x.at, got, x.want)
		}
		if x.fail {
			if p := fail(x.at, x.healthy, false); p != x.period {
				t.Fatalf("at %v: quarantine %v, want %v", x.at, p, x.period)
			}
		}
	}
	// A dead entry is never taken again, even after its period.
	choose(80 * time.Minute)
	fail(80*time.Minute, false, true)
	for _, at := range []time.Duration{81 * time.Minute, 5 * time.Hour} {
		if got := choose(at); got != 12 {
			t.Fatalf("at %v: entry %d after a permanent error of A", at, got)
		}
	}
	// One entry: nothing to switch to, no quarantine.
	one := &stream{s: s, channelID: 2, holds: map[*Hold]struct{}{}, known: []Entry{a}, cur: a}
	one.failedLocked("dropped", false, false, t0)
	if len(one.quar) != 0 {
		t.Fatalf("quarantine with one entry: %v", one.quar)
	}
}
