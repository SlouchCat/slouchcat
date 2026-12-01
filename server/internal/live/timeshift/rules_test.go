package timeshift

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
)

// The rules of the cap and the reserve, all at once (10 9, 10.3; 04 8.3, 10.10, 14.6; DR-07;
// AK-L-128, AK-L-152): the largest buffer loses its oldest piece first, none falls below MinKeep,
// none goes wholly, the bytes stay at most the cap, the free space at least the reserve, and live
// runs. The streams are large enough (220 KB/s, pieces of 2 MB) that the rounding to blocks and
// file sizes does not decide. Where the space does not hold MinKeep of every buffer, buffers end
// (Marco's decision of 30 November 2026); where it holds MinKeep but not the next piece, the piece
// waits. Both are in room.go and have tests at the end of this file.

// rules checks every rule for bufs after each step.
type rules struct {
	r       *rig
	cap     int64 // 0 = none
	total   int64 // size of the volume with nothing on it; 0 = unlimited
	foreign int64 // used by others
	reserve int64
	bufs    []*Buffer
	most    map[*Buffer]time.Duration // the longest window seen

}

func newRules(r *rig, bufs ...*Buffer) *rules {
	return &rules{r: r, bufs: bufs, most: map[*Buffer]time.Duration{}}
}

func (c *rules) check(what string) {
	t := c.r.t
	t.Helper()
	bytes, disk := c.r.pool.Stats().Bytes, diskBytes(t, c.r.dir)
	if c.cap > 0 && (bytes > c.cap || disk > c.cap) {
		t.Fatalf("%s: %d bytes (%d on disk) over the cap %d", what, bytes, disk, c.cap)
	}
	if free := c.total - c.foreign - disk; c.total > 0 && free < c.reserve {
		t.Fatalf("%s: %d bytes free, below the reserve %d", what, free, c.reserve)
	}
	keep := c.r.pool.o.MinKeep
	for _, b := range c.bufs {
		segs := b.Segments()
		if b.isEnded() || len(segs) == 0 {
			t.Fatalf("%s: buffer %s ended or emptied: %v", what, b.dir, b.Err())
		}
		d, most := content(b), c.most[b]
		if d < min(most, keep) {
			t.Fatalf("%s: buffer %s shortened to %s, had %s", what, b.dir, d, most)
		}
		c.most[b] = max(most, d)
		if live := segs[len(segs)-1].End(); live.Before(c.r.now.Add(-8 * time.Second)) {
			t.Fatalf("%s: the live edge of %s stands at %s, now %s", what, b.dir, live, c.r.now)
		}
	}
}

// run writes d of stream and checks every rule after each 2 s.
func (c *rules) run(what string, d time.Duration) {
	c.r.t.Helper()
	for ; d > 0; d -= 2 * time.Second {
		c.r.advance(2*time.Second, c.bufs...)
		c.check(what)
	}
}

// bigRig is a rig with a stream of about 220 KB/s.
func bigRig(t *testing.T) *rig {
	r := newRig(t, nil)
	r.g.SetFrameBytes(60_000, 20_000)
	return r
}

// perSecond is the byte rate of the stream in the buffer b.
func perSecond(b *Buffer) float64 { return float64(b.Bytes()) / content(b).Seconds() }

// TestTimeshiftRulesNextPiece: three buffers whose pieces start at the same keyframe, at the cap
// that holds the least window and what the next pieces need: every one goes on at its least
// window, none is shortened below it, and together they never pass the cap.
func TestTimeshiftRulesNextPiece(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b, d := r.open(sessA, 1), r.open(sessB, 1), r.open(sessC, 1)
	c := newRules(r, a, b, d)
	c.run("grow", 20*time.Second)
	c.cap = int64(3 * 55 * perSecond(a))
	r.settings(60, c.cap)
	c.run("at the cap", 2*time.Minute)
	var sum time.Duration
	heard := false
	for _, x := range c.bufs {
		sum += content(x)
		heard = hasNotice(x.Notices(), NoticeShortened) || heard
	}
	if sum > 3*55*time.Second || !heard {
		t.Fatalf("%s together, shortened heard: %t", sum, heard)
	}
}

// TestTimeshiftRulesNewSession: a new buffer is refused when the least windows of all buffers and
// their next pieces would not fit, although a piece would; the refusal shortens nobody. With room
// for both it starts and takes it from the largest.
func TestTimeshiftRulesNewSession(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	c := newRules(r, a)
	c.run("alone", 80*time.Second)
	rate := perSecond(a)
	c.cap = int64(75 * rate)
	r.settings(60, c.cap)
	c.check("shortened")
	before := a.Segments()[0].Seq
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("open without room for two least windows: %v", err)
	}
	if got := a.Segments()[0].Seq; got != before || exists(filepath.Join(r.dir, sessB+"-1")) {
		t.Fatal("the refusal shortened the running buffer or left a folder")
	}
	c.run("after the refusal", 30*time.Second)

	c.cap = int64(115 * rate)
	r.settings(60, c.cap)
	c.run("a larger cap", 60*time.Second)
	b := r.open(sessB, 1)
	before = a.Segments()[0].Seq
	c.bufs = append(c.bufs, b)
	r.advance(6*time.Second, a, b)
	c.run("two", 90*time.Second)
	if a.Segments()[0].Seq <= before {
		t.Fatal("the largest buffer was not shortened")
	}
}

// TestTimeshiftRulesYoung: the cap takes from the long buffer and never from one that is younger
// than the least window, also when the young one is the larger in bytes.
func TestTimeshiftRulesYoung(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	c := newRules(r, a)
	c.run("alone", 70*time.Second)
	c.cap = int64(120 * perSecond(a))
	r.settings(60, c.cap)
	b := r.open(sessB, 1)
	c.bufs = append(c.bufs, b)
	r.advance(6*time.Second, a, b)
	start := b.WindowStart()
	c.run("young", 22*time.Second)
	if !b.WindowStart().Equal(start) {
		t.Fatal("the young buffer was shortened")
	}
	c.run("both grown", 90*time.Second)
}

// TestTimeshiftRulesBitrate: the bitrate doubles in the middle of a piece, with a cap that holds
// the least windows at the new rate: the running piece never carries the sum over the cap.
func TestTimeshiftRulesBitrate(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	c := newRules(r, a, b)
	c.run("single", 40*time.Second)
	c.cap = int64(2 * 110 * perSecond(a))
	r.settings(60, c.cap)
	c.run("at the cap", 100*time.Second)
	r.g.SetFrameBytes(120_000, 40_000)
	c.run("double", 2*time.Minute)
}

// TestTimeshiftRulesCapLowered: a lowered cap acts at once and by the rule: the largest loses its
// oldest pieces, down to the cap and not further, and the running pieces do not pass it.
func TestTimeshiftRulesCapLowered(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	c := newRules(r, a)
	c.run("alone", 60*time.Second)
	b := r.open(sessB, 1)
	c.bufs = append(c.bufs, b)
	r.advance(6*time.Second, a, b)
	c.run("two", 50*time.Second)
	rate, before := perSecond(a), b.WindowStart()
	c.cap = int64(155 * rate)
	r.settings(60, c.cap)
	c.check("lowered")
	if !b.WindowStart().Equal(before) || content(b) < 40*time.Second {
		t.Fatal("the smaller buffer was shortened first, or could not be")
	}
	if w := content(a); w < 60*time.Second || w > 90*time.Second {
		t.Fatalf("the largest has %s: not shortened, or further than the cap asks for", w)
	}
	c.run("after", 90*time.Second)
}

// TestTimeshiftRulesCapBelowLeast: a cap below MinKeep of every buffer (Marco's decision of 30
// November 2026, «Puffer beenden»): the buffers are shortened by the rule first, then end one at
// a time, the largest first, each only after the one before is deleted; each says so (storage_full,
// timeshift_unavailable), and no new buffer starts.
func TestTimeshiftRulesCapBelowLeast(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(60*time.Second, a)
	b := r.open(sessB, 1)
	r.advance(60*time.Second, a, b)
	young := r.open(sessC, 1)
	r.advance(16*time.Second, a, b, young)
	r.quiet(a, b, young)
	// The order is read while the deletion of the buffer that ended last is held: a goroutine woken
	// by Done may run after the next buffer ended (seen on a loaded CI runner, 1 December 2026).
	all := []*Buffer{a, b, young}
	ended := func() (out []*Buffer) {
		for _, x := range all {
			select {
			case <-x.Done():
				out = append(out, x)
			default:
			}
		}
		return out
	}
	var mu sync.Mutex
	freed := 0 // how many ended buffers may be deleted
	mayDelete := func(n int) {
		mu.Lock()
		defer mu.Unlock()
		freed = n
	}
	t.Cleanup(func() { mayDelete(len(all)) })
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			for {
				mu.Lock()
				held := len(ended()) > freed
				mu.Unlock()
				if !held {
					return
				}
				time.Sleep(time.Millisecond)
			}
		}
	})
	r.pool.SetSettings(60, 1)
	var order []*Buffer
	for i := range all {
		waitFor(t, "the next buffer to end", func() bool { return len(ended()) > i })
		now := ended()
		if len(now) != i+1 {
			t.Fatalf("%d buffers ended before the deletion of the one before", len(now)-i)
		}
		for _, x := range now {
			if !slices.Contains(order, x) {
				order = append(order, x)
			}
		}
		mayDelete(i + 1)
	}
	r.idle()
	if order[2] != young { // the young one is the smallest, and it was not shortened
		t.Fatalf("ended in the order %s %s %s", order[0].dir, order[1].dir, order[2].dir)
	}
	for _, x := range order {
		if !errors.Is(x.Err(), ErrStorageFull) || ReasonOf(x.Err()) != ReasonStorageFull || !hasNotice(x.Notices(), NoticeUnavailable) {
			t.Fatalf("buffer %s: %v", x.dir, x.Err())
		}
	}
	other := newRig(t, nil)
	if _, err := r.pool.Open(Owner{Session: sessD, Tune: 1}, other.h, r.now); !errors.Is(err, errCap) {
		t.Fatalf("open: %v", err)
	}
}

// TestTimeshiftPromises: what is promised to a running piece and what it holds in its block count
// against the reserve and the cap like bytes on the disk.
func TestTimeshiftPromises(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	r.advance(12*time.Second, a, b) // too young to be shortened
	r.quiet(a, b)
	const spare = 10_000
	r.space.set(func(s *fakeSpace) { s.reserve, s.fixed = 1<<20, 1<<20+spare })
	for name, count := range map[string]func(n int64){
		"promise": func(n int64) { r.pool.grant(a, n) },
		"block":   func(n int64) { r.pool.at(a.place, func(u *usage) { u.block += n }) },
	} {
		count(spare - 100)
		if err := r.pool.promise(b, 101); !errors.Is(err, ErrStorageFull) || errors.Is(err, errCap) {
			t.Fatalf("%s: room beside %d of %d bytes: %v", name, spare-100, spare, err)
		}
		if err := r.pool.promise(b, 100); err != nil {
			t.Fatalf("%s: room for the rest: %v", name, err)
		}
		r.pool.settle(b)
		count(100 - spare)
	}
	r.space.set(func(s *fakeSpace) { s.fixed = 0 })
	r.pool.capBytes = r.pool.Stats().Bytes + spare
	r.pool.grant(a, spare-100)
	if err := r.pool.promise(b, 101); !errors.Is(err, errCap) {
		t.Fatalf("room below the cap beside a promise: %v", err)
	}
}

// TestTimeshiftRulesForeignUse: another program fills the volume; as long as the least windows
// fit above the reserve, shortening keeps the free space at the reserve with every piece.
func TestTimeshiftRulesForeignUse(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	c := newRules(r, a, b)
	c.run("alone", 80*time.Second)
	rate := perSecond(a)
	c.total, c.reserve = int64(1000*rate), int64(500*rate)
	use := func(seconds float64) {
		c.foreign = int64(seconds * rate)
		r.space.set(func(s *fakeSpace) {
			s.free, s.reserve = func() int64 { return c.total - c.foreign - diskBytes(t, r.dir) }, c.reserve
		})
	}
	use(250)
	c.run("much left", 20*time.Second)
	// The buffers hold about 200 s; room stays for 130 s. The write of the other program itself
	// takes the space below the reserve, so the rule holds from the next check of each buffer on.
	use(370)
	r.advance(24*time.Second, a, b)
	c.run("little left", 90*time.Second)
	if _, err := r.pool.Open(Owner{Session: sessC, Tune: 1}, r.h, r.now); !errors.Is(err, ErrStorageFull) {
		t.Fatalf("open without room above the reserve: %v", err)
	}
	c.run("after the refusal", 30*time.Second)
}

// TestTimeshiftRulesBreaks: breaks of the stream end pieces early, so the pieces of a window no
// longer add up to the least window and it reaches up to a piece beyond it. The room that admit
// keeps for that is enough; five minutes and one piece would not be.
func TestTimeshiftRulesBreaks(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	c := newRules(r, a, b)
	c.run("grow", 20*time.Second)
	// What admit asks for, without the margin for the keyframes of the longest piece.
	c.cap = int64(2 * 50 * 1.02 * perSecond(a))
	r.settings(60, c.cap)
	for i := range 12 {
		c.run("break", time.Duration(12+4*(i%3))*time.Second)
		r.h.Discontinuity()
	}
}

// TestTimeshiftRulesSwitch: a viewer switches the channel near the cap: the new buffer starts and
// waits for the space of the old one, which is still being deleted. Meanwhile nothing passes the
// cap, and the other viewer loses nothing below the least window.
func TestTimeshiftRulesSwitch(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	c := newRules(r, a, b)
	c.run("grow", 60*time.Second)
	c.cap = int64(112 * perSecond(a))
	r.settings(60, c.cap)
	c.run("at the cap", 40*time.Second)

	in, gate := make(chan struct{}), make(chan struct{})
	open, hold := sync.OnceFunc(func() { close(gate) }), sync.OnceFunc(func() { close(in) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			if a.isEnded() {
				hold()
				<-gate
			}
		}
	})
	a.Close()
	<-in // the deletion hangs in its first step
	opened := make(chan *Buffer, 1)
	go func() { opened <- r.open(sessA, 2) }()
	open()
	n := <-opened
	c.bufs = []*Buffer{b, n}
	r.advance(6*time.Second, b, n)
	c.run("switched", 90*time.Second)
}

// TestTimeshiftRoomWaits: room waits for an ended buffer that is being deleted for as long as the
// deletion runs, also longer than the 20 s it once gave up after, and shortens nobody meanwhile
// (review H2: space counts once it is deleted).
func TestTimeshiftRoomWaits(t *testing.T) {
	r := bigRig(t)
	g := r.gate()
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	r.advance(20*time.Second, a, b)
	r.quiet(a, b)
	r.pool.capBytes = a.Bytes() + b.Bytes()
	need := a.Bytes()
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) { s.onDo = func() { <-gate } })
	first, window := b.Segments()[0].Seq, content(b)
	a.Close()
	res := make(chan error, 1)
	go func() { res <- r.pool.room(b, need) }()
	waitFor(t, "the deletion to start", func() bool {
		r.pool.useMu.Lock()
		defer r.pool.useMu.Unlock()
		return r.pool.use[r.dir].freeing > 0
	})
	// Any limit of 20 s runs out, while room is waiting.
	for range 50 {
		g.fire(20 * time.Second)
		select {
		case err := <-res:
			t.Fatalf("room gave up while the deletion runs: %v", err)
		case <-time.After(2 * time.Millisecond):
		}
	}
	if b.Segments()[0].Seq != first || content(b) != window {
		t.Fatal("B was shortened while A was being deleted")
	}
	open()
	if err := <-res; err != nil {
		t.Fatalf("after the deletion: %v", err)
	}
}

// TestTimeshiftPromisesReturn: a buffer that ends before its piece got a file gives its promise
// back (review H1): what is promised to nobody would shrink every window that follows.
func TestTimeshiftPromisesReturn(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	open := g.hold("create", b)
	r.write(4 * time.Second)
	<-g.in
	b.Close()
	open()
	<-b.Deleted()
	r.pool.at(b.place, func(u *usage) {
		if u.grant != 0 || u.bytes != 0 {
			t.Fatalf("%d bytes promised and %d counted after the end", u.grant, u.bytes)
		}
	})
}

// TestTimeshiftLeftCounted: what an ended buffer could not delete stays counted until a sweep
// deletes it (review M1): the cap and the reserve count the disk, not the hope.
func TestTimeshiftLeftCounted(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(30*time.Second, b)
	r.quiet(b)
	dir := filepath.Join(r.dir, b.dir)
	size, disk := r.pool.Stats().Bytes, diskBytes(t, r.dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	b.Close()
	<-b.Deleted()
	if got := r.pool.Stats().Bytes; got < disk || got > size {
		t.Fatalf("%d bytes counted, %d on the disk", got, disk)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := r.pool.Stats().Bytes; got != 0 || exists(dir) {
		t.Fatalf("%d bytes counted after the sweep", got)
	}
}

// TestTimeshiftDeleteFails: a piece that cannot be deleted stops the shortening (review M2): the
// buffer loses that one piece and no more, the location is not blamed for one folder (review M-A),
// and the room waits.
func TestTimeshiftDeleteFails(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(80*time.Second, a)
	b := r.open(sessB, 1)
	r.advance(12*time.Second, a, b)
	r.quiet(a, b)
	dir := filepath.Join(r.dir, a.dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	before := content(a)
	r.pool.capBytes = r.pool.Stats().Bytes
	res := make(chan error, 1)
	go func() { res <- r.pool.room(b, b.pieceNeed()) }()
	waitFor(t, "the deletion to fail", a.stuck)
	waitFor(t, "room to wait", b.stalled)
	r.space.mu.Lock()
	failed := len(r.space.failed)
	r.space.mu.Unlock()
	if failed != 0 {
		t.Fatalf("one folder that cannot be written blames the location: %d", failed) // review M-A
	}
	if got := content(a); got < before-12*time.Second || a.isEnded() {
		t.Fatalf("A shortened from %s to %s without any space coming free (%v)", before, got, a.Err())
	}
	b.Close()
	if err := <-res; !errors.Is(err, ErrClosed) {
		t.Fatalf("room: %v", err)
	}
}

// TestTimeshiftSettingsDoNotWait: new settings take effect without waiting for a location that
// hangs (review M7): the administration answers, and the buffers follow in the background.
func TestTimeshiftSettingsDoNotWait(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(80*time.Second, b)
	r.quiet(b)
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) { s.onDo = func() { <-gate } })
	done := make(chan struct{})
	go func() {
		r.pool.SetSettings(15, 1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SetSettings waits for the location")
	}
	if s := r.pool.Stats(); s.MaxMinutes != 15 || s.CapBytes != 1 {
		t.Fatalf("stats %+v", s)
	}
	open()
	r.idle()
	if w := content(b); w > 42*time.Second {
		t.Fatalf("the cap did not shorten the buffer: %s", w)
	}
}

// TestTimeshiftRulesInBetween: the cap holds MinKeep of every buffer, but not the next piece on
// top of each (the example of 1300 MB with four buffers, scaled down). That case is not Marco's
// decision: no buffer ends, none falls below MinKeep, no piece passes the cap; a writer without
// room waits, and its session plays live from the ring meanwhile (a question to Marco).
func TestTimeshiftRulesInBetween(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	bufs := []*Buffer{r.open(sessA, 1), r.open(sessB, 1), r.open(sessC, 1), r.open(sessD, 1)}
	c := newRules(r, bufs...)
	c.run("grow", 20*time.Second)
	// The cap holds the least windows (MinKeep 30 s and two pieces of 10 s) and some more; after
	// the bitrate doubles it holds MinKeep of each, but not the next pieces.
	c.cap = int64(4 * 65 * perSecond(bufs[0]))
	r.settings(60, c.cap)
	c.run("at the cap", 60*time.Second)
	r.g.SetFrameBytes(120_000, 40_000)
	waited := false
	for range 60 {
		r.write(2 * time.Second)
		for _, b := range bufs {
			waitFor(t, "the writer to keep up or to wait", func() bool {
				b.mu.Lock()
				up := !b.liveEndLocked().Before(r.now.Add(-8 * time.Second))
				b.mu.Unlock()
				return up || b.stalled()
			})
			waited = waited || b.stalled()
		}
		bytes, disk := r.pool.Stats().Bytes, diskBytes(t, r.dir)
		if bytes > c.cap || disk > c.cap {
			t.Fatalf("%d bytes (%d on disk) over the cap %d", bytes, disk, c.cap)
		}
		for _, b := range bufs {
			if b.isEnded() {
				t.Fatalf("buffer %s ended: %v", b.dir, b.Err())
			}
			if d := content(b); d < min(c.most[b], r.pool.o.MinKeep) {
				t.Fatalf("buffer %s shortened to %s, had %s", b.dir, d, c.most[b])
			}
			c.most[b] = max(c.most[b], content(b))
		}
	}
	if !waited {
		t.Fatal("no writer waited: the cap was not tight")
	}
}

// TestTimeshiftEndsTheLarger: of two buffers the larger ends, and only one: what is left holds
// MinKeep under the cap (Marco's decision; the order of DR-07).
func TestTimeshiftEndsTheLarger(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(50*time.Second, a)
	b := r.open(sessB, 1) // younger than MinKeep: never shortened, and smaller than A at its least
	r.advance(20*time.Second, a, b)
	r.quiet(a, b)
	r.settings(60, int64(45*perSecond(a)))
	r.idle()
	if !a.isEnded() || b.isEnded() || !errors.Is(a.Err(), ErrStorageFull) {
		t.Fatalf("A ended %v (%v), B ended %v (%v)", a.isEnded(), a.Err(), b.isEnded(), b.Err())
	}
	if w := content(b); w < 18*time.Second {
		t.Fatalf("B has %s", w)
	}
}

// TestTimeshiftVictimOrder: the largest first, of equal ones the one that began last.
func TestTimeshiftVictimOrder(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a, b, c := r.open(sessA, 1), r.open(sessB, 1), r.open(sessC, 1)
	r.quiet(a, b, c)
	set := func(x *Buffer, n int64) {
		x.mu.Lock()
		x.pieces = []*piece{{n: 1, size: n}}
		x.mu.Unlock()
	}
	set(a, 100)
	set(b, 100)
	set(c, 50)
	r.pool.capBytes = 1
	if v := r.pool.victim(a.place, true); v != b {
		t.Fatalf("victim %v, want B", v)
	}
}

// TestTimeshiftEndsOneAtATime: a second buffer ends only once the first is deleted, so a deletion
// that hangs ends no more than one.
func TestTimeshiftEndsOneAtATime(t *testing.T) {
	r := bigRig(t)
	r.write(5 * time.Second)
	bufs := []*Buffer{r.open(sessA, 1), r.open(sessB, 1), r.open(sessC, 1)}
	r.advance(50*time.Second, bufs...)
	r.quiet(bufs...)
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			for _, b := range bufs {
				if b.isEnded() {
					<-gate
					return
				}
			}
		}
	})
	r.pool.SetSettings(60, int64(40*perSecond(bufs[0]))) // room for MinKeep of one
	ended := func() (n int) {
		for _, b := range bufs {
			if b.isEnded() {
				n++
			}
		}
		return n
	}
	waitFor(t, "the first to end", func() bool { return ended() == 1 })
	time.Sleep(50 * time.Millisecond)
	if n := ended(); n != 1 {
		t.Fatalf("%d ended while the first one is not deleted", n)
	}
	open()
	waitFor(t, "the second to end", func() bool { return ended() == 2 })
	r.idle()
	if n := ended(); n != 2 {
		t.Fatalf("%d ended, want 2", n)
	}
}

// TestTimeshiftUnknownBitrate: before the hub measured anything a buffer plans with what the ring of
// its channel was reserved for (the stored peak bitrate, T-7), not with 8 Mbit/s (review M6).
func TestTimeshiftUnknownBitrate(t *testing.T) {
	r := newRig(t, nil)
	h, err := hub.New(hub.Config{Bytes: hub.Reservation(25_000_000, hub.MinLength), Length: hub.MinLength})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	b := &Buffer{p: r.pool, h: h}
	if rate, _ := b.pace(); rate < 25_000_000/8*0.99 || rate > 25_000_000/8*1.01 {
		t.Fatalf("plans with %.0f bytes a second", rate)
	}
}
