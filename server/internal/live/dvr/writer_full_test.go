package dvr_test

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// AK-L-027 (b), eighth addendum to question 37 (1 December 2026): during a gap for a full disk the
// writer checks the room every second, so the gap ends at most one GOP and 1 s after the room is
// free; a missing location is still checked every 30 s (11 5.4).
func TestDvrWriterStorageFullGapEndsSoon(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.space.SetFull(1, true)
	r.write(11 * time.Second) // the next sync finds the reserve reached
	r.settle(w)
	for range 20 { // full for 20 s, in steps of a second as the writer's clock goes
		r.write(time.Second)
		r.settle(w)
	}
	r.space.SetFull(1, false)
	free := r.now
	for range 6 {
		r.write(time.Second)
		r.settle(w)
	}
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts != 2 || len(g) != 1 || g[0].reason != string(dvr.GapStorageFull) || g[0].running ||
		!within(g[0].to, free, gop+time.Second) {
		t.Fatalf("result %+v, gaps %+v; free from %v", res, g, free)
	}
}

// The other gaps of the location keep the check every 30 s (11 5.4): a missing location is not
// asked every second.
func TestDvrWriterStorageMissingChecksEvery30s(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.space.SetMissing(1, true)
	r.write(11 * time.Second)
	r.settle(w)
	before := r.space.Rooms()
	for range 20 {
		r.write(time.Second)
		r.settle(w)
	}
	if n := r.space.Rooms() - before; n > 1 {
		t.Fatalf("%d checks of a missing location in 20 s, want at most one", n)
	}
	r.stop(w)
}
