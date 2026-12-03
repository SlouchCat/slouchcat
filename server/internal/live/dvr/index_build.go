package dvr

import (
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// indexer builds the index of a part from its bytes, in the order they are written: the writer
// feeds what it writes, the recovery the part file from its start (recover.go). It finds the
// keyframes and their times with the analyzer of package mpegts, the discontinuities (signalled by
// the ring, or a jump of the time of the indexed track) and the wraps of the 33-bit time, and it
// counts the data errors (continuity errors and packets the source flagged, 11 5.5). It changes no
// byte. Not safe for concurrent use.
type indexer struct {
	an  *mpegts.Analyzer
	off int64 // bytes fed, as an offset in the part
	u   mpegts.Unwrapper
	// After resumeAt the analyzer counts packets from pktBase at the offset offBase, and the
	// unfolded time continues the index before it by shift.
	pktBase, offBase int64
	shift            int64

	// The indexed track: its last decode time (raw), whether a picture was seen since the start or
	// the last break, and the highest unfolded presentation time since.
	prevDTS  int64
	havePrev bool
	maxPTS   int64
	haveMax  bool
	lastRaw  int64

	lastKeyRaw int64
	lastKeyPTS int64
	haveKey    bool
	firstKey   int64 // unfolded time of the first keyframe
	haveFirst  bool
	wrapCheck  bool // the last keyframe is in the same timeline: a lower raw time is a wrap

	// Arrival times: a hint per keyframe the ring classified, else an estimate from the last known
	// arrival and the time of the track.
	hints   []hint
	baseAt  time.Time
	basePTS int64
	haveBas bool
	lastAt  time.Time

	out     []entry
	flagged int64  // packets with the transport error indicator
	carry   []byte // the start of a packet that the next bytes complete
}

type hint struct {
	off int64
	at  time.Time
}

// newIndexer starts the index of a part; at is the arrival of its start (the estimate of the
// arrival times when no hint comes).
func newIndexer(at time.Time) *indexer {
	x := &indexer{an: mpegts.NewAnalyzer(0), baseAt: at, lastAt: at}
	x.an.OnPicture = x.picture
	return x
}

// hint gives the arrival at of the keyframe that starts at the byte offset off.
func (x *indexer) hint(off int64, at time.Time) { x.hints = append(x.hints, hint{off, at}) }

// brk records a discontinuity at the bytes fed so far (the ring signalled one: a jump of the
// source's clock, a reconnection): the next picture starts a new timeline.
func (x *indexer) brk() {
	if !x.havePrev {
		return // nothing before it in this part
	}
	x.addBreak(x.off)
	x.an.Boundary()
}

func (x *indexer) addBreak(off int64) {
	x.out = append(x.out, entry{Kind: entryDiscontinuity, PATCC: -1, PMTCC: -1, Offset: off, PTS: x.maxPTS,
		Raw: x.lastRaw, At: x.lastAt})
	x.havePrev, x.haveMax, x.wrapCheck, x.haveBas = false, false, false, false
}

// resumeAt continues the index of a part at the keyframe k, its last good record, after the
// tables of the part were fed (the recovery reads only the rest, M-3): the offsets, the unfolded
// time, the wrap check and the arrival times go on from k. The next bytes fed start at k.Offset.
func (x *indexer) resumeAt(k entry, first entry) {
	x.pktBase, x.offBase, x.off = x.an.Packets(), k.Offset, k.Offset
	x.carry = x.carry[:0]
	x.an.Boundary()
	x.u = mpegts.Unwrapper{}
	x.shift = k.PTS - k.Raw
	x.havePrev, x.maxPTS, x.haveMax, x.lastRaw = false, k.PTS, true, k.Raw
	x.lastKeyRaw, x.lastKeyPTS, x.haveKey, x.wrapCheck = k.Raw, k.PTS, true, true
	x.baseAt, x.basePTS, x.haveBas, x.lastAt = k.At, k.PTS, true, k.At
	x.firstKey, x.haveFirst = first.PTS, true
	x.hints, x.out = nil, nil
}

// feed analyzes the next bytes of the part, also across packets (a read of the recovery may end
// inside one); a rest shorter than a packet waits for the next bytes.
func (x *indexer) feed(b []byte) {
	if n := len(x.carry); n > 0 {
		k := min(mpegts.PacketSize-n, len(b))
		x.carry = append(x.carry, b[:k]...)
		b = b[k:]
		if len(x.carry) < mpegts.PacketSize {
			return
		}
		x.packet(x.carry)
		x.carry = x.carry[:0]
	}
	i := 0
	for ; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
		x.packet(b[i : i+mpegts.PacketSize])
	}
	x.carry = append(x.carry, b[i:]...)
}

func (x *indexer) packet(pkt []byte) {
	if h, err := x.an.Feed(pkt); err == nil && h.TEI {
		x.flagged++
	}
	x.off += mpegts.PacketSize
}

// picture takes a classified picture of the indexed track.
func (x *indexer) picture(p mpegts.Picture) {
	if !p.HasPTS {
		return
	}
	off := x.offBase + (p.Packet-x.pktBase)*mpegts.PacketSize
	dts := p.PTS
	if p.HasDTS {
		dts = p.DTS
	}
	if x.havePrev {
		if d := mpegts.WrapDiff(x.prevDTS, dts); d < 0 || d > mpegts.Ticks(hub.DiscontinuityJump) {
			x.addBreak(off)
		}
	}
	x.prevDTS, x.havePrev = dts, true
	pts := x.u.Unwrap(p.PTS) + x.shift
	if !x.haveMax || pts > x.maxPTS {
		x.maxPTS, x.haveMax = pts, true
	}
	x.lastRaw = p.PTS & (1<<33 - 1)
	if !p.Keyframe {
		return
	}
	raw := x.lastRaw
	if x.wrapCheck && x.haveKey && raw < x.lastKeyRaw && mpegts.WrapDiff(x.lastKeyRaw, raw) > 0 {
		x.out = append(x.out, entry{Kind: entryWrap, PATCC: -1, PMTCC: -1, Offset: off, PTS: pts, Raw: raw,
			At: x.arrival(off, pts)})
	}
	at := x.arrival(off, pts)
	x.out = append(x.out, entry{Kind: entryKeyframe, Open: p.Open, PATCC: cc8(p.PATCC), PMTCC: cc8(p.PMTCC),
		Offset: off, PTS: pts, Raw: raw, At: at})
	x.lastKeyRaw, x.lastKeyPTS, x.haveKey, x.wrapCheck = raw, pts, true, true
	if !x.haveFirst {
		x.firstKey, x.haveFirst = pts, true
	}
}

// arrival is the arrival of the keyframe at off with the time pts.
func (x *indexer) arrival(off, pts int64) time.Time {
	i := 0
	for i < len(x.hints) && x.hints[i].off < off {
		i++
	}
	var at time.Time
	if i < len(x.hints) && x.hints[i].off == off {
		at = x.hints[i].at
		x.baseAt, x.basePTS, x.haveBas = at, pts, true
		i++
	} else {
		if !x.haveBas {
			x.baseAt, x.basePTS, x.haveBas = x.lastAt, pts, true
		}
		at = x.baseAt.Add(mpegts.Duration(pts - x.basePTS))
	}
	x.hints = x.hints[i:]
	x.lastAt = at
	return at
}

// take returns the records found so far that lie before the picture the analyzer has not
// decided yet, in the order of their offsets.
func (x *indexer) take() []entry {
	safe := int64(-1)
	if p, ok := x.an.Pending(); ok {
		safe = x.offBase + (p-x.pktBase)*mpegts.PacketSize
	}
	slices.SortStableFunc(x.out, func(a, b entry) int { return cmpInt(a.Offset, b.Offset) })
	n := len(x.out)
	if safe >= 0 {
		n = 0
		for n < len(x.out) && x.out[n].Offset < safe {
			n++
		}
	}
	got := slices.Clone(x.out[:n])
	x.out = slices.Delete(x.out, 0, n)
	return got
}

// end returns every record left and the end record of the part at the bytes fed so far.
func (x *indexer) end() []entry {
	x.an.OnPicture = nil // no picture after the end
	slices.SortStableFunc(x.out, func(a, b entry) int { return cmpInt(a.Offset, b.Offset) })
	out := append(x.out, entry{Kind: entryEnd, PATCC: -1, PMTCC: -1, Offset: x.off, PTS: x.maxPTS, Raw: x.lastRaw,
		At: x.endAt()})
	x.out = nil
	return out
}

// dataErrors are the continuity errors and the packets flagged by the source so far.
func (x *indexer) dataErrors() int64 {
	n := x.flagged
	for _, v := range x.an.CCErrors() {
		n += v
	}
	return n
}

// endAt estimates the arrival of the last picture: that of the last keyframe and the time of the
// track since it.
func (x *indexer) endAt() time.Time {
	d := x.maxPTS - x.lastKeyPTS
	if !x.haveKey || !x.haveMax || d < 0 || d > mpegts.Ticks(time.Minute) {
		return x.lastAt
	}
	return x.lastAt.Add(mpegts.Duration(d))
}

// firstPTS is the time of the first keyframe; false before it.
func (x *indexer) firstPTS() (int64, bool) { return x.firstKey, x.haveFirst }

// lastPTS is the highest unfolded time since the last break; false before the first picture.
func (x *indexer) lastPTS() (int64, bool) { return x.maxPTS, x.haveMax }

// cc8 is a continuity counter (0 to 15) or −1 for none.
func cc8(cc int16) int8 {
	if cc < 0 || cc > 15 {
		return -1
	}
	return int8(cc)
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
