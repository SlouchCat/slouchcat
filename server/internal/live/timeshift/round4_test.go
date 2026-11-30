package timeshift

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// newest is the bytes of the newest d of stream in b (whole segments, from the live edge back).
func newest(b *Buffer, d time.Duration) (n int64) {
	var got time.Duration
	segs := b.Segments()
	for i := len(segs) - 1; i >= 0 && got < d; i-- {
		n += segs[i].Length
		got += segs[i].Duration
	}
	return n
}

// keepUp writes d of stream in steps of 2 s and waits after each until every buffer kept up or
// waits for room.
func (r *rig) keepUp(d time.Duration, bs ...*Buffer) {
	r.t.Helper()
	for ; d > 0; d -= 2 * time.Second {
		r.write(2 * time.Second)
		for _, b := range bs {
			waitFor(r.t, "the writer to keep up or to wait", func() bool {
				b.mu.Lock()
				up := !b.liveEndLocked().Before(r.now.Add(-8 * time.Second))
				b.mu.Unlock()
				return up || b.stalled() || b.isEnded()
			})
		}
	}
}

// TestTimeshiftSpikeEndsNothing: a short spike of the bitrate lies in the window, but the newest
// MinKeep of every buffer fits under the cap: that is the case between (no room for the next
// piece), and nothing ends there (review H-A). The measure is the bytes of the newest MinKeep, not
// the highest rate of a piece.
func TestTimeshiftSpikeEndsNothing(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	r.advance(60*time.Second, a, b)
	r.g.SetFrameBytes(150_000, 50_000)
	r.advance(6*time.Second, a, b)
	r.g.SetFrameBytes(60_000, 20_000)
	r.advance(14*time.Second, a, b)
	r.settings(60, int64(float64(newest(a, 30*time.Second)+newest(b, 30*time.Second))*1.05))
	r.keepUp(60*time.Second, a, b)
	if a.isEnded() || b.isEnded() {
		t.Fatalf("ended: A %v, B %v", a.Err(), b.Err())
	}
}

// TestTimeshiftEndRacesShortening: a lower cap shortens a buffer while it ends: the deletion of a
// dropped piece never runs beside the end, and every byte comes off the pool (review H-B; the race
// detector found it).
func TestTimeshiftEndRacesShortening(t *testing.T) {
	for range 20 {
		r := newRig(t, nil)
		r.write(5 * time.Second)
		b := r.open(sessA, 1)
		r.advance(60*time.Second, b)
		r.quiet(b)
		var wg sync.WaitGroup
		wg.Go(func() {
			for b.shrink(0) {
			}
		})
		wg.Go(b.Close)
		wg.Wait()
		<-b.Deleted()
		r.idle()
		if got := r.pool.Stats().Bytes; got != 0 || exists(filepath.Join(r.dir, b.dir)) {
			t.Fatalf("%d bytes counted after the end, files %v", got, files(t, r.dir))
		}
	}
}

// TestTimeshiftWaitingWriterGivesBack: a writer that waits for room longer than edgeLimit gives its
// backlog back to the shared budget, and once room comes it does not write that old data but goes
// on with a discontinuity (review M-C).
func TestTimeshiftWaitingWriterGivesBack(t *testing.T) {
	bud := &fakeBudget{}
	r := newRig(t, func(o *Options) { o.Budget = bud })
	r.g.SetFrameBytes(60_000, 20_000)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(20*time.Second, b)
	// Room for 15 s more above the reserve: then MinKeep fits, the next piece not.
	base := 1<<30 + r.pool.Stats().Bytes + int64(15*perSecond(b))
	r.space.set(func(s *fakeSpace) { s.base, s.reserve = base, 1<<30 })
	r.write(30 * time.Second)
	waitFor(t, "the writer to wait", b.stalled)
	waitFor(t, "a backlog", func() bool { return bud.inUse() > 2<<20 })
	if b.isEnded() {
		t.Fatalf("ended: %v", b.Err())
	}
	last := b.Segments()[len(b.Segments())-1].Seq
	waitFor(t, "the limit", func() bool { return g.fire(edgeLimit) == 1 })
	if n := bud.inUse(); n > 2<<20 {
		t.Fatalf("%d bytes of the budget held by a waiting writer", n)
	}
	r.space.set(func(s *fakeSpace) { s.base, s.reserve = 0, 0 })
	waitFor(t, "the writer to ask again", func() bool {
		g.fire(r.pool.o.Tick)
		return !b.stalled()
	})
	r.write(8 * time.Second)
	r.advance(12*time.Second, b)
	gap := false
	for _, s := range b.Segments() {
		gap = gap || s.Seq > last && s.Discontinuity
	}
	if !gap {
		t.Fatal("no discontinuity where the backlog went")
	}
}

// TestTimeshiftNoSecondEndUntilFreed: a buffer ended for want of space whose files cannot be
// deleted frees nothing; no second buffer ends for that (mayEnd, review M-B m03).
func TestTimeshiftNoSecondEndUntilFreed(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	bufs := []*Buffer{r.open(sessA, 1), r.open(sessB, 1), r.open(sessC, 1)}
	r.advance(40*time.Second, bufs...)
	r.quiet(bufs...)
	for _, b := range bufs {
		dir := filepath.Join(r.dir, b.dir)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}
	r.settings(60, int64(40*perSecond(bufs[0]))) // MinKeep of one fits
	ended := 0
	for _, b := range bufs {
		if b.isEnded() {
			<-b.Deleted()
			ended++
		}
	}
	r.pool.enforceCap()
	r.idle()
	n := 0
	for _, b := range bufs {
		if b.isEnded() {
			n++
		}
	}
	if ended != 1 || n != 1 {
		t.Fatalf("%d and then %d ended, want 1: nothing came free", ended, n)
	}
}

// TestTimeshiftRevoke: a lower cap takes back what is promised to running pieces over it
// (review M-B m04, AK-L-152).
func TestTimeshiftRevoke(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(20*time.Second, a) // younger than MinKeep: nothing to shorten
	r.quiet(a)
	bytes := a.Bytes()
	r.pool.grant(a, 4*bytes)
	r.settings(60, 4*bytes) // holds MinKeep (30 s of about 15 s here), not the promise
	r.pool.at(a.place, func(u *usage) {
		if u.bytes+u.grant > 4*bytes || a.isEnded() {
			t.Fatalf("%d bytes and %d promised over the cap %d (ended %v)", u.bytes, u.grant, 4*bytes, a.Err())
		}
	})
}

// TestTimeshiftGuardReserve: others fill the volume after a promise: the promise above what is
// left over the reserve is taken back (review M-B m05, AK-L-152).
func TestTimeshiftGuardReserve(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(20*time.Second, a)
	r.quiet(a)
	r.pool.grant(a, 50_000)
	r.space.set(func(s *fakeSpace) { s.fixed, s.reserve = 1<<20+10_000, 1<<20 })
	r.pool.guardReserve()
	r.pool.at(a.place, func(u *usage) {
		if u.grant+u.block > 10_000 {
			t.Fatalf("%d promised, %d left over the reserve", u.grant, 10_000)
		}
	})
}

// TestTimeshiftLossRestartsWait: every loss starts the 60 s anew (review M8, M-B m08).
func TestTimeshiftLossRestartsWait(t *testing.T) {
	recovered := 0
	r := newRig(t, func(o *Options) { o.OnRecover = func() { recovered++ } })
	at := func(d time.Duration) {
		r.mu.Lock()
		r.clock = t0.Add(d)
		r.mu.Unlock()
	}
	r.pool.lost(ErrStorageMissing, 0)
	r.pool.tick(t0.Add(30 * time.Second))
	at(40 * time.Second)
	r.pool.lost(ErrStorageMissing, 0)
	r.pool.tick(t0.Add(61 * time.Second))
	if recovered != 0 {
		t.Fatal("recovered 60 s after the first loss, not the last")
	}
	r.pool.tick(t0.Add(100 * time.Second))
	if recovered != 1 {
		t.Fatalf("OnRecover %d times", recovered)
	}
}

// TestTimeshiftFitsCountsLeft: what could not be deleted counts against the cap of a new buffer
// (review M1, M-B m13).
func TestTimeshiftFitsCountsLeft(t *testing.T) {
	r := newRig(t, nil)
	pl, _ := r.space.Place()
	r.pool.capBytes = 1 << 30
	if err := r.pool.fits(pl, 1<<20); err != nil {
		t.Fatal(err)
	}
	r.pool.at(pl, func(u *usage) { u.left["x"] = 1 << 30; u.bytes += 1 << 30 })
	if err := r.pool.fits(pl, 1<<20); !errors.Is(err, errCap) {
		t.Fatalf("fits beside what could not be deleted: %v", err)
	}
}

// TestTimeshiftAdmitLeast: a new buffer needs its least window (MinKeep and two pieces), not just
// MinKeep; and a refused tune gets its buffer back only once that fits (review M-B m17, m18).
func TestTimeshiftAdmitLeast(t *testing.T) {
	recovered := 0
	r := newRig(t, func(o *Options) { o.OnRecover = func() { recovered++ } })
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(40*time.Second, a)
	r.quiet(a)
	other := newRig(t, nil)
	other.write(5 * time.Second)
	probe := &Buffer{p: r.pool, h: other.h}
	r.pool.capBytes = a.least() + probe.minimum() + (probe.least()-probe.minimum())/2
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, other.h, other.now); !errors.Is(err, errCap) {
		t.Fatalf("open with room for MinKeep only: %v", err)
	}
	r.pool.tick(t0.Add(time.Hour))
	r.pool.tick(t0.Add(2 * time.Hour))
	if recovered != 0 {
		t.Fatal("recovered without room for the least window of the refused tune")
	}
}
