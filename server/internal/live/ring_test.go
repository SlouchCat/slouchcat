package live

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

func testPacket() []byte {
	p := ts.NullPacket()
	p[1], p[2] = 0x01, 0x00 // any PID; the ring does not read packets
	return p[:]
}

// TestRingStaysWithinBytes writes three times the byte bound at a standing stream clock (so the span
// rule never trims): the ring never holds more than ringMaxBytes (K31-N-03).
func TestRingStaysWithinBytes(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	total := 3 * ringMaxBytes / ts.PacketSize
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range total {
		r.appendLocked(pkt, 0)
		if i%1000 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
		if r.sizeLocked() > ringMaxBytes {
			t.Fatalf("after %d packets the ring holds %d bytes", i+1, r.sizeLocked())
		}
	}
	if got := r.head - r.tail; got > ringMaxBytes/ts.PacketSize || got < ringMaxBytes/ts.PacketSize-blockPackets {
		t.Fatalf("ring holds %d packets", got)
	}
	for _, a := range r.raps {
		if a.num < r.tail {
			t.Fatalf("access point %d before tail %d", a.num, r.tail)
		}
	}
}

// TestRingIndexStaysWithinBound marks every packet as an access point.
func TestRingIndexStaysWithinBound(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	r.mu.Lock()
	defer r.mu.Unlock()
	for range 3 * ringMaxRAPs {
		r.appendLocked(pkt, 0)
		r.markRAPLocked(0, ts.RAPIDR, false)
	}
	if len(r.raps) != ringMaxRAPs {
		t.Fatalf("%d access points kept, want %d", len(r.raps), ringMaxRAPs)
	}
}

// TestRingSpan: at one access point per second the ring keeps about ringSpan of stream.
func TestRingSpan(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	r.mu.Lock()
	defer r.mu.Unlock()
	at := time.Duration(0)
	for i := range 60_000 { // 30 s at 2 ms per packet
		at = time.Duration(i) * 2 * time.Millisecond
		r.appendLocked(pkt, at)
		if i%500 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
	}
	span := r.now - r.blocks[0].at
	if span > ringSpan || span < ringSpan-time.Duration(blockPackets)*2*time.Millisecond {
		t.Fatalf("ring spans %v", span)
	}
}

// TestRingKeepsTheOnlyAccessPoint: with a GOP longer than the ring only one access point fits,
// and it stays (5.4) until the byte bound forces it out.
func TestRingKeepsTheOnlyAccessPoint(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(pkt, 0)
	r.markRAPLocked(0, ts.RAPIDR, false)
	for i := 1; i < 20_000; i++ { // 20 s at 1 ms per packet, far below the byte bound
		r.appendLocked(pkt, time.Duration(i)*time.Millisecond)
	}
	if sp, ok := r.startLocked(); !ok || sp != 0 || r.tail != 0 {
		t.Fatalf("start %d %v, tail %d: the only access point was dropped", sp, ok, r.tail)
	}
	for i := 20_000; r.head < 2*ringMaxBytes/ts.PacketSize; i++ {
		r.appendLocked(pkt, time.Duration(i)*time.Millisecond)
	}
	if _, ok := r.startLocked(); ok || r.sizeLocked() > ringMaxBytes {
		t.Fatalf("byte bound did not win: start %v, %d bytes", ok, r.sizeLocked())
	}
}

// TestRingStartPoint: the youngest access point with at least startLead behind it, else the
// oldest.
func TestRingStartPoint(t *testing.T) {
	cases := []struct {
		name string
		raps []time.Duration // stream times of access points
		now  time.Duration
		want int // index into raps
	}{
		{"youngest with enough behind", []time.Duration{0, time.Second, 2 * time.Second}, 2*time.Second + 300*time.Millisecond, 1},
		{"exactly the lead", []time.Duration{0, time.Second}, time.Second + startLead, 1},
		{"none with enough behind: the oldest", []time.Duration{0}, 200 * time.Millisecond, 0},
		{"all old enough: the youngest", []time.Duration{0, time.Second}, 5 * time.Second, 1},
	}
	pkt := testPacket()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			r.mu.Lock()
			defer r.mu.Unlock()
			var nums []uint64
			for _, at := range tc.raps {
				r.appendLocked(pkt, at)
				r.markRAPLocked(0, ts.RAPIDR, false)
				nums = append(nums, r.head-1)
			}
			r.appendLocked(pkt, tc.now)
			got, ok := r.startLocked()
			if !ok || got != nums[tc.want] {
				t.Fatalf("start %d %v, want %d", got, ok, nums[tc.want])
			}
		})
	}
}

// TestRingCopyAcrossBlocks: a reader gets every packet in order across block boundaries.
func TestRingCopyAcrossBlocks(t *testing.T) {
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range 3*blockPackets + 7 {
		p := testPacket()
		p[4] = byte(i)
		r.appendLocked(p, 0)
	}
	buf := make([]byte, 1000*ts.PacketSize)
	pos, next := uint64(0), 0
	for pos < r.head {
		n, np := r.copyLocked(buf, pos)
		for i := 0; i < n; i += ts.PacketSize {
			if buf[i+4] != byte(next) {
				t.Fatalf("packet %d: got %d", next, buf[i+4])
			}
			next++
		}
		pos = np
	}
	if next != 3*blockPackets+7 {
		t.Fatalf("read %d packets", next)
	}
}

// sizeLocked returns the bytes the ring holds in blocks (allocated, not only filled).
func (r *ring) sizeLocked() int { return len(r.blocks) * blockBytes }

// appendFor appends n packets at per apart from stream time from on, an access point every rap
// packets.
func appendFor(r *ring, from time.Duration, n, rap int, per time.Duration) time.Duration {
	pkt := testPacket()
	at := from
	for i := range n {
		at = from + time.Duration(i)*per
		r.appendLocked(pkt, at)
		if i%rap == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
	}
	return at + per
}

// TestRingFeedStart (5.5): a conversion's input starts at the oldest access point, also in a ring
// the span trims (the hold of the start keeps it); in a ring at its byte bound it starts at the
// oldest one the byte bound keeps for feedMargin more of stream, which is still held after that.
func TestRingFeedStart(t *testing.T) {
	r := newRing()
	r.mu.Lock()
	at := appendFor(r, 0, 2000, 500, 2*time.Millisecond) // 4 s
	if sp, ok := r.feedStartLocked(); !ok || sp != r.raps[0].num {
		t.Fatalf("young ring: start %d %v, want the oldest access point %d", sp, ok, r.raps[0].num)
	}
	appendFor(r, at, 13_000, 500, 2*time.Millisecond) // 26 s more: the span trims
	if sp, ok := r.feedStartLocked(); !ok || sp != r.raps[0].num {
		t.Fatalf("ring at its span: start %d %v, want the oldest access point %d", sp, ok, r.raps[0].num)
	}
	r.mu.Unlock()

	// 50 000 packets per second of stream: 32 MB are less than 4 s, the byte bound trims.
	const per = 20 * time.Microsecond
	r = newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	at = appendFor(r, 0, 3*ringMaxBytes/ts.PacketSize, 50_000, per)
	sp, ok := r.feedStartLocked()
	if !ok || sp == r.raps[0].num {
		t.Fatalf("ring at its byte bound: start %d %v, the oldest access point %d is the next to go", sp, ok, r.raps[0].num)
	}
	oldest := r.raps[0].num
	appendFor(r, at, int(feedMargin/per)-blockPackets, 50_000, per)
	if oldest >= r.tail {
		t.Fatalf("the oldest access point %d is still held (tail %d): the case is not shown", oldest, r.tail)
	}
	if sp < r.tail {
		t.Fatalf("the start point %d left the ring (tail %d) within feedMargin", sp, r.tail)
	}
}

// holdFeed registers a starting input at pos as waitStart does.
func holdFeed(r *ring, pos uint64, since time.Time) *viewer {
	v := &viewer{r: r, oldest: true}
	v.feedPos.Store(pos)
	if r.feeds == nil {
		r.feeds = map[*viewer]feedHold{}
	}
	r.feeds[v] = feedHold{gen: r.gen, since: since}
	return v
}

// TestRingKeepsWhatAFeedHasNotRead (5.5): the span does not trim what a starting input has not
// read yet. The byte bound wins over the hold; an input of an older generation (also one that had
// read up to the newest packet), one that is done and one held for feedHoldMax hold nothing.
func TestRingKeepsWhatAFeedHasNotRead(t *testing.T) {
	const per = time.Millisecond // 1000 packets per second of stream
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(testPacket(), 0)
	r.markRAPLocked(0, ts.RAPIDR, false)
	holdFeed(r, r.raps[0].num, time.Now())
	at := appendFor(r, per, 20_000, 1000, per) // 20 s
	if r.tail != 0 {
		t.Fatalf("tail %d: the span trimmed what the input has not read", r.tail)
	}
	// The byte bound wins: still rising stream time, now 100 000 packets per second.
	appendFor(r, at, 2*ringMaxBytes/ts.PacketSize, 100_000, 10*time.Microsecond)
	if r.sizeLocked() > ringMaxBytes {
		t.Fatalf("the input held the ring beyond its byte bound: %d bytes", r.sizeLocked())
	}

	for _, tc := range []struct {
		name string
		hold func(r *ring) *viewer
	}{
		{"older generation, read up to the newest packet", func(r *ring) *viewer {
			v := holdFeed(r, r.head, time.Now())
			r.newGenerationLocked()
			return v
		}},
		{"done", func(r *ring) *viewer {
			v := holdFeed(r, r.tail, time.Now())
			v.feedDone.Store(true)
			return v
		}},
		{"held for feedHoldMax", func(r *ring) *viewer { return holdFeed(r, r.tail, time.Now().Add(-feedHoldMax)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			r.mu.Lock()
			defer r.mu.Unlock()
			at := appendFor(r, 0, 2000, 1000, per)
			v := tc.hold(r)
			appendFor(r, at, 20_000, 1000, per)
			if span := r.now - r.blocks[0].at; span > ringSpan {
				t.Fatalf("the input still holds the ring: span %v", span)
			}
			if _, held := r.feeds[v]; held {
				t.Fatal("the ended hold is still listed")
			}
		})
	}
}

// TestFeedCaughtUpFallsOutAtTheSpan (5.5): once a conversion's input has read up to the newest
// packet its hold ends; a conversion that then lags falls out of the ring at its span (errOverrun),
// not only at the byte bound.
func TestFeedCaughtUpFallsOutAtTheSpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const per = time.Millisecond
		r := newRing()
		r.mu.Lock()
		at := appendFor(r, 0, 3000, 1000, per)
		r.mu.Unlock()
		v := &viewer{r: r, oldest: true}
		buf := make([]byte, copyChunk)
		for !v.feedDone.Load() {
			if _, _, err := v.read(t.Context(), buf); err != nil {
				t.Fatal(err)
			}
		}
		r.mu.Lock()
		appendFor(r, at, 20_000, 1000, per) // 20 s, far below the byte bound
		r.mu.Unlock()
		if _, _, err := v.read(t.Context(), buf); !errors.Is(err, errOverrun) {
			t.Fatalf("the lagging input: %v, want errOverrun at the span", err)
		}
	})
}

// TestRingKeepsTwoBlocksAtALowRate: at 16 packets a second a block spans 32 s, more than ringSpan;
// the ring still keeps a full block behind its newest packet, never more than three blocks, and a
// read pointer tapLag behind the newest packet never falls out of it.
func TestRingKeepsTwoBlocksAtALowRate(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	r.mu.Lock()
	defer r.mu.Unlock()
	const per = time.Second / 16
	for i := range 16 * 180 { // 3 minutes
		r.appendLocked(pkt, time.Duration(i)*per)
		if i%16 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
		if r.head > blockPackets && r.head-r.tail < blockPackets {
			t.Fatalf("after packet %d the ring holds %d packets, want a full block", i, r.head-r.tail)
		}
		if len(r.blocks) > 3 {
			t.Fatalf("after packet %d the ring holds %d blocks", i, len(r.blocks))
		}
		if r.head >= tapLag && r.head-tapLag < r.tail {
			t.Fatalf("after packet %d a pointer tapLag behind the newest packet left the ring", i)
		}
	}
}

// TestRingFeedStartAtALowRate (5.5): where the ring keeps two blocks of more than ringSpan, a
// conversion's input still starts at most ringSpan behind the newest packet.
func TestRingFeedStartAtALowRate(t *testing.T) {
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	appendFor(r, 0, 16*180, 16, time.Second/16) // 3 minutes, an access point every second
	if r.now-r.raps[0].at <= ringSpan {
		t.Fatalf("the oldest access point is %v behind: the case is not shown", r.now-r.raps[0].at)
	}
	sp, ok := r.feedStartLocked()
	if !ok {
		t.Fatal("no start point")
	}
	i := slices.IndexFunc(r.raps, func(a rapEntry) bool { return a.num == sp })
	if i < 0 || r.now-r.raps[i].at > ringSpan {
		t.Fatalf("the input starts at access point %d, %v behind the newest packet", i, r.now-r.raps[max(i, 0)].at)
	}
}

// TestViewerLowRateBehindKeepsItsPlace: a viewer 100 packets behind the newest one keeps its place
// at 16 packets a second; the span does not drop the block it reads.
func TestViewerLowRateBehindKeepsItsPlace(t *testing.T) {
	r := newRing()
	pkt := testPacket()
	const per = time.Second / 16
	r.mu.Lock()
	r.appendLocked(pkt, 0)
	r.markRAPLocked(0, ts.RAPIDR, false)
	v := &viewer{r: r, gen: r.gen, pos: r.tail, started: true, tables: true}
	r.mu.Unlock()
	buf := make([]byte, copyChunk)
	for i := 1; i < 16*180; i++ { // 3 minutes
		r.mu.Lock()
		r.appendLocked(pkt, time.Duration(i)*per)
		if i%16 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false) // an access point every second
		}
		head := r.head
		r.mu.Unlock()
		if head-v.pos < 100 {
			continue
		}
		if _, _, err := v.read(context.Background(), buf); err != nil {
			t.Fatalf("after packet %d the viewer 100 packets behind got %v", i, err)
		}
	}
}
