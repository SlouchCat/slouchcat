package timeshift

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The rules of the cap and the reserve, all at once (10 9, 10.3; 04 8.3, 10.10, 14.6; DR-07;
// AK-L-128, AK-L-152): the largest buffer loses its oldest piece first, none falls below MinKeep,
// none goes wholly, the bytes stay at most the cap, the free space at least the reserve, and live
// runs. The streams are large enough (220 KB/s, pieces of 2 MB) that the rounding to blocks and
// file sizes does not decide. What no set of rules can meet at once (a cap below what the least
// windows need, a foreign use below the reserve, a bitrate that outgrows the cap) is reported and
// has no test here; see room and squeeze in pool.go.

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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
	c.check("lowered")
	if !b.WindowStart().Equal(before) || content(b) < 40*time.Second {
		t.Fatal("the smaller buffer was shortened first, or could not be")
	}
	if w := content(a); w < 60*time.Second || w > 90*time.Second {
		t.Fatalf("the largest has %s: not shortened, or further than the cap asks for", w)
	}
	c.run("after", 90*time.Second)
}

// TestTimeshiftRulesCapBelowLeast: a cap below what the least windows need shortens every buffer
// to its least window and not further, ends none, and no new buffer starts. (What the next piece
// of these buffers does is squeeze, and not decided.)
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
	had := content(young)
	r.pool.SetSettings(60, 1)
	for _, x := range []*Buffer{a, b} {
		if w := content(x); x.isEnded() || w < 30*time.Second || w > 42*time.Second {
			t.Fatalf("buffer %s has %s (%v)", x.dir, w, x.Err())
		}
	}
	if w := content(young); young.isEnded() || w != had {
		t.Fatalf("the young buffer has %s, had %s", w, had)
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
		if err := r.pool.room(b, 101); !errors.Is(err, ErrStorageFull) || errors.Is(err, errCap) {
			t.Fatalf("%s: room beside %d of %d bytes: %v", name, spare-100, spare, err)
		}
		if err := r.pool.room(b, 100); err != nil {
			t.Fatalf("%s: room for the rest: %v", name, err)
		}
		r.pool.settle(b)
		count(100 - spare)
	}
	r.space.set(func(s *fakeSpace) { s.fixed = 0 })
	r.pool.capBytes = r.pool.Stats().Bytes + spare
	r.pool.grant(a, spare-100)
	if err := r.pool.room(b, 101); !errors.Is(err, errCap) {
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
	r.pool.SetSettings(60, c.cap)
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
	r.pool.SetSettings(60, c.cap)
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

// TestTimeshiftRoomWaits: room waits for an ended buffer that is being deleted instead of
// answering that there is none, and gives up after its limit.
func TestTimeshiftRoomWaits(t *testing.T) {
	r := bigRig(t)
	g := r.gate()
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	r.advance(20*time.Second, a, b)
	r.quiet(a, b)
	r.pool.capBytes = a.Bytes() + b.Bytes()
	need := a.Bytes()
	if err := r.pool.room(b, need); !errors.Is(err, errCap) || g.pending(freeLimit) != 0 {
		t.Fatalf("room with nothing to wait for: %v", err)
	}
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.space.set(func(s *fakeSpace) { s.onDo = func() { <-gate } })
	a.Close()
	res := make(chan error, 1)
	room := func() { res <- r.pool.room(b, need) }
	go room()
	waitFor(t, "room to wait", func() bool { return g.fire(freeLimit) == 1 })
	if err := <-res; !errors.Is(err, errCap) {
		t.Fatalf("after the limit: %v", err)
	}
	go room()
	waitFor(t, "room to wait again", func() bool { return g.pending(freeLimit) == 1 })
	open()
	if err := <-res; err != nil {
		t.Fatalf("after the deletion: %v", err)
	}
	if w := content(b); w == 0 || b.isEnded() {
		t.Fatalf("B was shortened to %s", w)
	}
}
