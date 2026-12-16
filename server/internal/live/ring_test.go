package live

import (
	"testing"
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

// TestRingFeedStart (5.5): a conversion's input starts at the oldest access point the ring keeps
// for at least feedMargin more of stream; in a full ring the oldest one is the next to go, so a
// later one is taken, and it is still held after feedMargin more of stream. A young ring hands
// over its oldest one.
func TestRingFeedStart(t *testing.T) {
	pkt := testPacket()
	const per = 2 * time.Millisecond // 500 packets per second, about one block per second
	feed := func(r *ring, from, to int) {
		for i := from; i < to; i++ {
			r.appendLocked(pkt, time.Duration(i)*per)
			if i%500 == 0 { // one access point per second
				r.markRAPLocked(0, ts.RAPIDR, false)
			}
		}
	}
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	feed(r, 0, 2000) // 4 s: young
	if sp, ok := r.feedStartLocked(); !ok || sp != r.raps[0].num {
		t.Fatalf("young ring: start %d %v, want the oldest access point %d", sp, ok, r.raps[0].num)
	}
	feed(r, 2000, 15_000) // 30 s: the span trims the ring
	sp, ok := r.feedStartLocked()
	if !ok || sp == r.raps[0].num {
		t.Fatalf("full ring: start %d %v, the oldest access point %d is the next to go", sp, ok, r.raps[0].num)
	}
	oldest := r.raps[0].num
	n := int(feedMargin / per)
	feed(r, 15_000, 15_000+n-1)
	if oldest >= r.tail {
		t.Fatalf("the oldest access point %d is still held (tail %d): the case is not shown", oldest, r.tail)
	}
	if sp < r.tail {
		t.Fatalf("the start point %d left the ring (tail %d) within feedMargin", sp, r.tail)
	}
}

// TestRingKeepsWhatAFeedHasNotRead (5.5): the span does not trim what a conversion's input has not
// read yet; the byte bound still wins, and an input of an older generation holds nothing.
func TestRingKeepsWhatAFeedHasNotRead(t *testing.T) {
	pkt := testPacket()
	r := newRing()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendLocked(pkt, 0)
	r.markRAPLocked(0, ts.RAPIDR, false)
	v := &viewer{r: r, oldest: true}
	v.feedPos.Store(r.raps[0].num)
	r.feeds = map[*viewer]struct{}{v: {}}
	for i := 1; i < 20_000; i++ { // 20 s at 1 ms per packet
		r.appendLocked(pkt, time.Duration(i)*time.Millisecond)
		if i%1000 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
	}
	if r.tail != 0 {
		t.Fatalf("tail %d: the span trimmed what the input has not read", r.tail)
	}
	r.newGenerationLocked()
	for i := range 20_000 {
		r.appendLocked(pkt, time.Duration(i)*time.Millisecond)
		if i%1000 == 0 {
			r.markRAPLocked(0, ts.RAPIDR, false)
		}
	}
	if span := r.now - r.blocks[0].at; span > ringSpan {
		t.Fatalf("the input of the old generation still holds the ring: span %v", span)
	}
	for r.head < 2*ringMaxBytes/ts.PacketSize {
		r.appendLocked(pkt, 0)
	}
	v.feedPos.Store(r.tail)
	for range 3 * blockPackets {
		r.appendLocked(pkt, 0)
	}
	if r.sizeLocked() > ringMaxBytes {
		t.Fatalf("the input held the ring beyond its byte bound: %d bytes", r.sizeLocked())
	}
}
