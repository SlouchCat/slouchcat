// Package live is live TV (concept 31): one reception per watched channel, a ring of the last
// seconds of its transport stream, and viewers that read from the ring, each with its own read
// pointer. The reception never waits for a viewer (K31-N-04).
package live

import (
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// Bounds of the ring (concept 31 section 5.4, build plan D.2, K31-N-03).
const (
	// ringSpan is the stream time the ring holds: the shared start buffer and the write deadline.
	// At a low rate the ring still holds two blocks at least, even if they span more (trimSpanLocked).
	ringSpan = 8 * time.Second
	// ringMaxBytes is the hard upper bound of the ring; it wins over ringSpan.
	ringMaxBytes = 32 << 20
	// blockPackets is the size of one ring block; the ring grows and shrinks by whole blocks.
	blockPackets  = 512
	blockBytes    = blockPackets * ts.PacketSize
	ringMaxBlocks = ringMaxBytes / blockBytes
	// ringMaxRAPs bounds the index of access points (a source that marks every packet as one).
	ringMaxRAPs = 4096
	// startBuffer is the start buffer of the player (11.2), startMargin the room for audio that
	// trails the video in the stream (5.4). A viewer starts at the youngest access point with at
	// least their sum of stream behind it.
	startBuffer = 300 * time.Millisecond
	startMargin = 200 * time.Millisecond
	startLead   = startBuffer + startMargin
	// feedMargin is the stream a conversion's input keeps before the byte bound reaches its start
	// point (5.5): the hold of the start (ring.feeds) does not stand against the byte bound, and
	// ffmpeg reads nothing while it starts. It is a setting with room for the start of the process
	// (the concept estimates 0.3 to 0.8 s to the first segments, start included), not a measured
	// value; in a ring at its byte bound it costs as much of the backlog.
	feedMargin = 2 * time.Second
	// feedHoldMax ends the hold of a conversion's input that has not caught up with the ring: the
	// time after which a browser gives up waiting for the first segment (coldStartWait). It is a
	// setting derived from that, not a measured value.
	feedHoldMax = coldStartWait
)

// block is a run of consecutive packets of the ring. Every block but the newest is full.
type block struct {
	data  [blockBytes]byte
	first uint64        // number of its first packet
	n     uint64        // packets in it
	at    time.Duration // stream time of its first packet
}

var blockPool = sync.Pool{New: func() any { return new(block) }}

// rapEntry is one access point in the ring.
type rapEntry struct {
	num  uint64        // packet number of the first packet of its PES
	at   time.Duration // stream time when it was found
	kind ts.RAP
	// open: its access unit has not ended yet (ts.Result.RAPEnd), so it is no start point yet. Only
	// the newest entry can be open.
	open bool
}

// ring holds the last ringSpan of one reception's stream in fixed blocks, and at a low rate two
// blocks at least (trimSpanLocked). Packets are numbered
// across generations, so a number from an older generation is always below tail. The reception
// writes under mu; viewers read under the read lock and wait on changed, which is closed and
// replaced after every write (a broadcast without waiting).
type ring struct {
	mu      sync.RWMutex
	gen     uint64
	blocks  []*block
	tail    uint64 // number of the oldest packet held
	head    uint64 // number of the next packet
	raps    []rapEntry
	now     time.Duration // stream time of the newest packet
	tables  []byte        // PAT and PMT packets for the start of a viewer
	changed chan struct{}
	ended   bool
	err     error // why the reception ended, for the viewers
	// lead is the stream a new viewer starts behind the newest packet at least (startLead, or the
	// target duration of an HLS source, 5.3).
	lead time.Duration
	// counts, if not nil, are the operating counters of its channel (17.3): generations and
	// access points without an IDR picture in the last hour.
	counts *chanCounts
	// formats are the formats of the programme tables last seen (nil before the first PMT) and
	// scan what the picture stream said about interlace at the last access point (package 9); in
	// memory only, for the choice of the conversion's variant.
	formats []string
	scan    scan
	// feeds are the inputs of conversions that are starting (5.5): the span does not trim what one
	// of them has not read yet, so ffmpeg, which reads nothing while it starts, does not fall out of
	// a ring that a provider fills faster than real time. The hold ends when the input first
	// reaches the newest packet, after feedHoldMax, or with its generation; the byte bound wins.
	// Afterwards a conversion slower than real time falls out at the span, as a viewer does.
	feeds map[*viewer]feedHold
	// genReason says why the current generation began (reconnect, format_change, clock_jump; ""
	// for the first or another), for the log line of a conversion that restarts.
	genReason string
	// tablesFrom is the number of the packet with which tables became what they are; the stream
	// before it followed others. Only the tap of a recording reads it (concept 32, tap.go).
	tablesFrom uint64
}

// feedHold is the hold of one starting input: its generation and when it began.
type feedHold struct {
	gen   uint64
	since time.Time
}

// scan is what a reception knows about the interlace of its picture (package 9, 21.3).
type scan int

const (
	scanNone        scan = iota // no access point yet
	scanProgressive             // progressive, or not known at the access point (H.264 without the flag, HEVC, MPEG-2)
	scanInterlaced              // H.264 whose SPS allows interlaced pictures
)

// scanOf maps ts.Checker.Interlaced at an access point: unknown counts as progressive.
func scanOf(interlaced, known bool) scan {
	if known && interlaced {
		return scanInterlaced
	}
	return scanProgressive
}

// media returns the formats and the interlace the reception published (formats nil before the
// first PMT, scanNone before the first access point).
func (r *ring) media() ([]string, scan) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.formats, r.scan
}

func newRing() *ring {
	return &ring{gen: 1, changed: make(chan struct{})}
}

// notify wakes every waiting viewer. Call it after the write lock is released.
func (r *ring) notify() {
	r.mu.Lock()
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

// appendLocked adds one packet with the stream time at and trims the ring.
func (r *ring) appendLocked(pkt []byte, at time.Duration) {
	last := len(r.blocks) - 1
	if last < 0 || r.blocks[last].n == blockPackets {
		if len(r.blocks) == ringMaxBlocks {
			r.dropFirstLocked()
		}
		b := blockPool.Get().(*block) //nolint:forcetypeassert // the pool holds only blocks
		b.first, b.n, b.at = r.head, 0, at
		r.blocks = append(r.blocks, b)
		last = len(r.blocks) - 1
	}
	b := r.blocks[last]
	copy(b.data[b.n*ts.PacketSize:], pkt)
	b.n++
	r.head++
	r.now = at
	r.trimSpanLocked()
}

// trimSpanLocked drops the oldest block while the ring spans more than ringSpan, but never the
// last access point: with a very long GOP only one fits, and it stays (5.4). It keeps two blocks
// at least: at a low rate (a block spanning more than ringSpan) the span alone would drop the
// full block as soon as the next one begins, and with it the packets a reader keeps behind the
// newest (tapLag of a recording's tap, a viewer a few packets behind), so every block would be an
// overrun. Two blocks keep a full block behind the read pointer; the byte bound still wins.
func (r *ring) trimSpanLocked() {
	for len(r.blocks) > 2 && r.now-r.blocks[0].at > ringSpan {
		next := r.blocks[1].first
		if len(r.raps) > 0 && r.raps[len(r.raps)-1].num < next {
			return
		}
		if r.heldLocked(next) {
			return
		}
		r.dropFirstLocked()
	}
}

// heldLocked reports whether a starting input still needs a packet before number next; it drops
// the holds that ended.
func (r *ring) heldLocked(next uint64) bool {
	for f, h := range r.feeds {
		if h.gen != r.gen || f.feedDone.Load() || time.Since(h.since) >= feedHoldMax {
			delete(r.feeds, f)
			continue
		}
		if pos := f.feedPos.Load(); pos >= r.tail && pos < next {
			return true
		}
	}
	return false
}

func (r *ring) dropFirstLocked() {
	b := r.blocks[0]
	r.tail = b.first + b.n
	r.blocks = slices.Delete(r.blocks, 0, 1)
	blockPool.Put(b)
	i := 0
	for i < len(r.raps) && r.raps[i].num < r.tail {
		i++
	}
	r.raps = slices.Delete(r.raps, 0, i)
}

// markRAPLocked marks the packet back packets before the newest as an access point; open marks one
// whose access unit is still arriving (endRAPLocked ends it). A packet no longer in the ring (or of
// an older generation) is ignored.
func (r *ring) markRAPLocked(back uint64, kind ts.RAP, open bool) {
	if back >= r.head-r.tail {
		return
	}
	if len(r.raps) == ringMaxRAPs {
		r.raps = slices.Delete(r.raps, 0, 1)
	}
	r.raps = append(r.raps, rapEntry{num: r.head - 1 - back, at: r.now, kind: kind, open: open})
	if kind != ts.RAPIDR {
		r.counts.withoutIDR()
	}
}

// endRAPLocked ends the open access point whose first packet is back packets before the newest:
// an intact one becomes a start point, a damaged one (packets of its access unit were lost) leaves
// the ring, so neither a viewer nor a conversion starts at a broken picture. It reports whether it
// removed one. An access point no longer in the ring, of an older generation or not open is left
// alone.
func (r *ring) endRAPLocked(back uint64, damaged bool) bool {
	if back >= r.head-r.tail || len(r.raps) == 0 {
		return false
	}
	last := &r.raps[len(r.raps)-1]
	if !last.open || last.num != r.head-1-back {
		return false
	}
	if damaged {
		r.raps = r.raps[:len(r.raps)-1]
		return true
	}
	last.open = false
	return false
}

// setTablesLocked keeps a copy of the table packets, and from which packet on they hold when they
// are other tables than before (not a repetition of the same ones, sameTables).
func (r *ring) setTablesLocked(t []byte) {
	if !sameTables(r.tables, t) {
		r.tablesFrom = r.head
	}
	r.tables = append(r.tables[:0], t...)
}

// newGenerationLocked starts a new generation (5.7): the ring is emptied and starts again at the
// next access point; every viewer of the old generation ends.
func (r *ring) newGenerationLocked() {
	r.gen++
	r.counts.generation()
	for _, b := range r.blocks {
		blockPool.Put(b)
	}
	r.blocks = r.blocks[:0]
	r.raps = r.raps[:0]
	r.tail = r.head
	r.now = 0
}

// end marks the ring as ended with err and frees its blocks; every viewer ends with err.
func (r *ring) end(err error) {
	r.mu.Lock()
	r.ended, r.err = true, err
	for _, b := range r.blocks {
		blockPool.Put(b)
	}
	r.blocks, r.raps, r.tables = nil, nil, nil
	r.tail = r.head
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

// startLocked returns the start point of a new viewer: the youngest access point with at least
// startLead (or the lead of the ring, if longer) of stream behind it, else the oldest one; false
// if the ring holds none. An open access point (its access unit still arriving) is none yet.
func (r *ring) startLocked() (uint64, bool) {
	raps := r.raps
	if n := len(raps); n > 0 && raps[n-1].open {
		raps = raps[:n-1]
	}
	if len(raps) == 0 {
		return 0, false
	}
	lead := max(startLead, r.lead)
	for i := len(raps) - 1; i >= 0; i-- {
		if r.now-raps[i].at >= lead {
			return raps[i].num, true
		}
	}
	return raps[0].num, true
}

// feedStartLocked returns the start point of a conversion's input (5.5): the oldest access point
// at most ringSpan behind the newest packet that the byte bound keeps for at least feedMargin more
// of stream, else the youngest one; false if the ring holds none. An open access point is none
// yet. The span does not trim it while the input starts (feeds). The limit to ringSpan matters at
// a low rate, where the ring keeps two blocks of more than ringSpan.
func (r *ring) feedStartLocked() (uint64, bool) {
	raps := r.raps
	if n := len(raps); n > 0 && raps[n-1].open {
		raps = raps[:n-1]
	}
	if len(raps) == 0 {
		return 0, false
	}
	first := r.blocks[0]
	// The byte bound drops a block for every new one once the ring is full: what still fits
	// and the blocks before it, at the ring's average stream per block.
	perBlock := (r.now - first.at) / time.Duration(len(r.blocks))
	free := time.Duration(ringMaxBlocks - len(r.blocks))
	k := 0 // the block of the access point; both lists are in stream order
	for _, a := range raps {
		for a.num >= r.blocks[k].first+r.blocks[k].n {
			k++
		}
		if r.now-a.at > ringSpan {
			continue
		}
		if perBlock <= 0 || (time.Duration(k)+free)*perBlock >= feedMargin {
			return a.num, true
		}
	}
	return raps[len(raps)-1].num, true
}

// copyLocked copies whole packets from number pos into p and returns the bytes copied and the
// next number. pos must be within [tail, head].
func (r *ring) copyLocked(p []byte, pos uint64) (int, uint64) {
	n := 0
	for len(p)-n >= ts.PacketSize && pos < r.head {
		// Every block but the last is full, so the block of pos follows from the first one.
		b := r.blocks[(pos-r.blocks[0].first)/blockPackets]
		off := pos - b.first
		k := min(b.n-off, uint64((len(p)-n)/ts.PacketSize))
		n += copy(p[n:], b.data[off*ts.PacketSize:(off+k)*ts.PacketSize])
		pos += k
	}
	return n, pos
}
