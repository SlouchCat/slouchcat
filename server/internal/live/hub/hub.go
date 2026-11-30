package hub

import (
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// Errors of the hub. A closed hub reports the reason it was closed with, wrapped so that
// errors.Is(err, ErrClosed) holds.
var (
	ErrClosed      = errors.New("hub: closed")
	ErrOverwritten = errors.New("hub: data overwritten")
	ErrNotReady    = errors.New("hub: data not written yet")
	ErrTooSlow     = errors.New("hub: reader overtaken too often")
	ErrSmallBuffer = errors.New("hub: read buffer too small")
)

// InvalidDataError reports that the stream made the analysis fail (a programming error caught
// at the writer): the receiver ends the stream with «source delivers invalid data» and
// quarantine (architecture 10.8, security 6.4). Stack is the call stack without any content of
// the stream. The hub refuses further writes.
type InvalidDataError struct {
	Stack []byte
}

func (e *InvalidDataError) Error() string { return "hub: source delivers invalid data" }

// Limits of the index.
const (
	// maxMarks bounds the entries of the index (entry points, discontinuities, sections); a
	// stream that flags far more entry points shortens the ring instead.
	maxMarks = 4096
	// clockSpacing is the least distance in stream time of two clock marks (time limit,
	// bitrate): the ring keeps its length to within this step.
	clockSpacing = mpegts.ClockRate / 50
	// maxClocks bounds the clock marks; at clockSpacing a ring of 30 s holds at most 1501.
	maxClocks = 2048
	// MinRead is the smallest buffer Read takes: inserted tables plus a few packets.
	MinRead = 16 * mpegts.PacketSize
)

// Config sets up a hub.
type Config struct {
	// Bytes is the size of the ring (Reservation); clamped to MinBytes … MaxBytes.
	Bytes int64
	// Length is the most stream time the ring holds (RingLength); 0 is MinLength, above
	// MaxLength is MaxLength.
	Length time.Duration
	// Program selects the program of the stream (0 = first); the receiver usually reduced the
	// stream to it already.
	Program uint16
}

// mark kinds
const (
	markKeyframe = 1 << iota
	markDiscontinuity
	markSection
)

// mark is an entry of the index.
type mark struct {
	pos     int64
	kinds   uint8
	section uint64
	key     Keyframe // when kinds has markKeyframe
	tables  *mpegts.Tables
	patCC   int16
	pmtCC   int16
}

type clockMark struct {
	pos int64
	t   int64
}

// Keyframe is an entry point in the ring.
type Keyframe struct {
	Pos     int64              // stream position of its first packet
	Time    int64              // its PTS on the hub's timeline (90 kHz, unfolded, continuous)
	Arrival time.Time          // when it was classified
	Open    bool               // leading pictures not decodable at the start
	Params  mpegts.VideoParams // codec and picture parameters (size zero when unreadable)
	Section uint64
}

type esStat struct {
	kind      mpegts.Kind
	packets   int64
	last      time.Time
	scrambled time.Time // since when every packet was scrambled; zero when the last one was clear
}

// Hub is the distributor of one channel. Write, Boundary, Discontinuity, NewSection, Resize and
// Close come from the stream's own goroutines (they serialise on the writer lock); readers and
// Stats from anywhere.
type Hub struct {
	program uint16

	// writer state, under wmu
	wmu        sync.Mutex
	an         *mpegts.Analyzer
	head       int64
	cur        int64 // position of the packet being analysed
	arrival    time.Time
	length     time.Duration
	clock      mpegts.Unwrapper
	haveClock  bool
	lastExt    int64
	offset     int64
	now        int64 // current timeline value
	forceDisc  bool
	prog       mpegts.Program
	haveProg   bool
	video      mpegts.VideoParams
	es         map[uint16]*esStat
	pending    []mark      // marks found in the current write
	pendClocks []clockMark // clock marks found in the current write
	lastClock  int64
	haveCMark  bool
	discs      int64
	sections   int64
	advanced   time.Time // arrival when the clock last moved forward
	broken     error
	closedW    bool

	buf atomic.Pointer[ring]
	// claimed is the end of what the writer may overwrite next (a seqlock with copyAt, T-8). Both
	// sides use a read-modify-write on it: the writer's Swap before its plain stores into the
	// ring, the reader's Add(0) after its copy. A plain Store would be a release only, and on
	// weakly ordered CPUs (arm64) the following stores into the ring could become visible before
	// it, so a reader would take overwritten bytes as valid.
	claimed atomic.Int64

	// index, under mu
	mu           sync.RWMutex
	ready        int64 // readers may read below it
	tail         int64 // readers may read from it on
	marks        []mark
	clocks       []clockMark
	firstSection uint64 // section in force before marks[0]
	notify       chan struct{}
	closed       error
	readers      int
	gaps         atomic.Int64
	peak         int64
	stats        Stats
	statsAt      time.Time // arrival of the last copy of the per-track figures
}

// New reserves the ring and returns an empty hub.
func New(cfg Config) (*Hub, error) {
	length := cfg.Length
	if length <= 0 {
		length = MinLength
	}
	length = min(length, MaxLength)
	r, err := newRing(clampBytes(cfg.Bytes), 0)
	if err != nil {
		return nil, fmt.Errorf("hub: reserve ring: %w", err)
	}
	h := &Hub{program: cfg.Program, length: length, es: map[uint16]*esStat{}, notify: make(chan struct{})}
	h.buf.Store(r)
	h.stats.Capacity, h.stats.Length = r.size, length
	h.an = mpegts.NewAnalyzer(cfg.Program)
	h.an.OnPCR = h.onPCR
	h.an.OnPicture = h.onPicture
	h.an.OnProgram = h.onProgram
	return h, nil
}

// Write adds whole packets (a multiple of 188 bytes, each with its sync byte) that arrived at
// arrival. It never waits for a reader. After an InvalidDataError or Close it refuses.
func (h *Hub) Write(pkts []byte, arrival time.Time) error {
	if err := mpegts.CheckPackets(pkts); err != nil {
		return err
	}
	h.wmu.Lock()
	defer h.wmu.Unlock()
	if h.closedW {
		return ErrClosed
	}
	if h.broken != nil {
		return h.broken
	}
	r := h.buf.Load()
	step := r.size / 4 / mpegts.PacketSize * mpegts.PacketSize
	for len(pkts) > 0 {
		n := min(int64(len(pkts)), step)
		if err := h.write(r, pkts[:n], arrival); err != nil {
			return err
		}
		pkts = pkts[n:]
	}
	return nil
}

func (h *Hub) write(r *ring, p []byte, arrival time.Time) (err error) {
	defer func() {
		if v := recover(); v != nil {
			h.broken = &InvalidDataError{Stack: debug.Stack()}
			err = h.broken
		}
	}()
	h.arrival = arrival
	base := h.head
	for i := 0; i < len(p); i += mpegts.PacketSize {
		h.cur = base + int64(i)
		pkt := p[i : i+mpegts.PacketSize]
		hd, err := h.an.Feed(pkt)
		if err == nil {
			h.track(hd)
		}
	}
	h.claimed.Swap(base + int64(len(p))) // a read-modify-write: the stores below stay after it
	r.write(base, p)
	h.head = base + int64(len(p))
	h.publish(r)
	return nil
}

// track keeps the per-track counters: packets with payload, their last arrival, scrambling on
// video and audio.
func (h *Hub) track(hd mpegts.Header) {
	st := h.es[hd.PID]
	if st == nil {
		return
	}
	if !hd.HasPayload {
		return // an adaptation field alone (a PCR, stuffing) is no data of the track (streaming 9.1)
	}
	st.packets++
	st.last = h.arrival
	if st.kind != mpegts.KindVideo && st.kind != mpegts.KindAudio {
		return // scrambling counts only on video and audio (architecture 3.2 point 5)
	}
	switch {
	case hd.Scrambling == 0:
		st.scrambled = time.Time{}
	case st.scrambled.IsZero():
		st.scrambled = h.arrival
	}
}

func (h *Hub) onProgram(p mpegts.Program) {
	changed := h.haveProg && !p.SameComposition(h.prog)
	h.prog, h.haveProg = p, true
	es := make(map[uint16]*esStat, len(p.Streams))
	for _, s := range p.Streams {
		if s.Kind != mpegts.KindVideo && s.Kind != mpegts.KindAudio && s.Kind != mpegts.KindSubtitle && s.Kind != mpegts.KindTeletext {
			continue
		}
		if old := h.es[s.PID]; old != nil && old.kind == s.Kind {
			es[s.PID] = old
		} else {
			es[s.PID] = &esStat{kind: s.Kind}
		}
	}
	h.es = es
	if changed {
		h.addMark(mark{pos: h.cur, kinds: markSection})
	}
}

func (h *Hub) onPCR(pcr int64, disc bool) { h.tick(pcr, disc) }

// tick moves the clock to the 33-bit value ts. A jump back, a jump forward of more than
// DiscontinuityJump, the discontinuity indicator or a signalled discontinuity rebase the
// timeline so that it continues; the first three add a discontinuity mark.
func (h *Hub) tick(ts int64, disc bool) {
	ext := h.clock.Unwrap(ts)
	switch {
	case !h.haveClock:
		h.haveClock, h.offset, h.now = true, -ext, 0
	default:
		d := ext - h.lastExt
		jump := d < 0 || d > mpegts.Ticks(DiscontinuityJump)
		if jump || disc || h.forceDisc {
			if jump || disc {
				if !h.forceDisc {
					h.addMark(mark{pos: h.cur, kinds: markDiscontinuity})
				}
				h.offset = h.now - ext
			} else {
				h.now = ext + h.offset
			}
			h.forceDisc = false
		} else {
			h.now = ext + h.offset
			if d > 0 {
				h.advanced = h.arrival
			}
		}
	}
	h.lastExt = ext
	if !h.haveCMark || h.now-h.lastClock >= clockSpacing {
		h.haveCMark, h.lastClock = true, h.now
		h.pendClocks = append(h.pendClocks, clockMark{pos: h.cur, t: h.now})
	}
}

func (h *Hub) onPicture(p mpegts.Picture) {
	if h.haveProg && h.prog.PCRPID == mpegts.NullPID {
		// A program without clock: the decode time of the indexed track stands in.
		switch {
		case p.HasDTS:
			h.tick(p.DTS, false)
		case p.HasPTS:
			h.tick(p.PTS, false)
		}
	}
	if !p.Keyframe {
		return
	}
	m := mark{pos: p.Packet * mpegts.PacketSize, kinds: markKeyframe, tables: p.Tables, patCC: p.PATCC, pmtCC: p.PMTCC}
	t := h.now
	if p.HasPTS && h.haveClock {
		t = h.clock.Relative(p.PTS) + h.offset
	}
	m.key = Keyframe{Pos: m.pos, Time: t, Arrival: h.arrival, Open: p.Open, Params: p.Params}
	if p.Params.Known() && h.video.Known() && p.Params != h.video {
		m.kinds |= markSection
	}
	if p.Params.Known() {
		h.video = p.Params
	}
	h.addMark(m)
}

// addMark collects a mark of the current write; marks at one position merge.
func (h *Hub) addMark(m mark) {
	if m.kinds&markSection != 0 {
		h.sections++
	}
	if m.kinds&markDiscontinuity != 0 {
		h.discs++
	}
	h.pending = append(h.pending, m)
}

// Boundary tells the hub that the next packets need not continue the counters of the previous
// ones (the next segment of an HLS source): no continuity error is counted.
func (h *Hub) Boundary() {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.an.Boundary()
}

// Discontinuity marks a jump of the source at the current position (a new connection, an
// EXT-X-DISCONTINUITY of an HLS source): readers see it, the counters are not checked across,
// and the clock rebases at the next value if it jumped.
func (h *Hub) Discontinuity() {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.an.Boundary()
	h.forceDisc = true
	h.cur = h.head
	h.addMark(mark{pos: h.head, kinds: markDiscontinuity})
	h.publishMarks()
}

// NewSection starts a new section at the current position (a change of source; T-6): the
// readers see it, and it is a discontinuity as well.
func (h *Hub) NewSection() {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	h.an.Boundary()
	h.forceDisc = true
	h.cur = h.head
	h.addMark(mark{pos: h.head, kinds: markSection | markDiscontinuity})
	h.publishMarks()
}

func (h *Hub) publishMarks() {
	if r := h.buf.Load(); r != nil {
		h.publish(r)
	}
}

// publish makes the current write visible to readers: marks, clock marks, limits, the head up
// to the first undecided picture, the measurements; then it wakes the readers.
func (h *Hub) publish(r *ring) {
	ready := h.head
	if p, ok := h.an.Pending(); ok {
		ready = min(ready, p*mpegts.PacketSize)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.pending {
		h.insertMark(m)
	}
	h.pending = h.pending[:0]
	h.clocks = append(h.clocks, h.pendClocks...)
	h.pendClocks = h.pendClocks[:0]
	if len(h.clocks) > maxClocks {
		h.clocks = h.clocks[len(h.clocks)-maxClocks:]
	}
	tail := r.lowest(h.head)
	if n := len(h.clocks); n > 0 {
		limit := h.clocks[n-1].t - mpegts.Ticks(h.length)
		i := sort.Search(n, func(i int) bool { return h.clocks[i].t >= limit })
		if i > 0 && i < n {
			tail = max(tail, h.clocks[i].pos)
		}
	}
	if len(h.marks) > maxMarks {
		tail = max(tail, h.marks[len(h.marks)-maxMarks].pos)
	}
	h.tail = max(h.tail, tail)
	h.prune()
	h.ready = max(h.ready, ready)
	h.measure()
	close(h.notify)
	h.notify = make(chan struct{})
}

// insertMark adds m in position order and renumbers the sections from there.
func (h *Hub) insertMark(m mark) {
	i := len(h.marks)
	for i > 0 && h.marks[i-1].pos > m.pos {
		i--
	}
	if i > 0 && h.marks[i-1].pos == m.pos {
		old := &h.marks[i-1]
		old.kinds |= m.kinds
		if m.kinds&markKeyframe != 0 {
			old.key, old.tables, old.patCC, old.pmtCC = m.key, m.tables, m.patCC, m.pmtCC
		}
		h.renumber(i - 1)
		return
	}
	h.marks = append(h.marks, mark{})
	copy(h.marks[i+1:], h.marks[i:])
	h.marks[i] = m
	h.renumber(i)
}

func (h *Hub) renumber(from int) {
	sec := h.firstSection
	if from > 0 {
		sec = h.marks[from-1].section
	}
	for i := from; i < len(h.marks); i++ {
		if h.marks[i].kinds&markSection != 0 {
			sec++
		}
		h.marks[i].section = sec
		h.marks[i].key.Section = sec
	}
}

// prune drops the marks and clock marks below the tail.
func (h *Hub) prune() {
	i := 0
	for i < len(h.marks) && h.marks[i].pos < h.tail {
		h.firstSection = h.marks[i].section
		i++
	}
	if i > 0 {
		h.marks = append(h.marks[:0], h.marks[i:]...)
	}
	j := sort.Search(len(h.clocks), func(k int) bool { return h.clocks[k].pos >= h.tail })
	if j > 0 {
		h.clocks = append(h.clocks[:0], h.clocks[j:]...)
	}
}

// Resize reserves a ring of the given size anew (a new section, a bitrate above the
// reservation, T-7) and copies the newest content into it; length (0 = unchanged) sets the
// stream time it holds. It never grows the ring in place. If the reservation fails, the hub
// keeps its ring and reports the error.
func (h *Hub) Resize(bytes int64, length time.Duration) error {
	h.wmu.Lock()
	if h.closedW {
		h.wmu.Unlock()
		return ErrClosed
	}
	old := h.buf.Load()
	size := clampBytes(bytes)
	h.mu.RLock()
	keep := min(h.head-max(h.tail, old.lowest(h.head)), size)
	h.mu.RUnlock()
	r, err := newRing(size, h.head-keep)
	if err != nil {
		h.wmu.Unlock()
		return fmt.Errorf("hub: reserve ring: %w", err)
	}
	if keep > 0 {
		tmp := make([]byte, min(keep, BlockSize))
		for pos := h.head - keep; pos < h.head; {
			n := min(int64(len(tmp)), h.head-pos)
			old.read(pos, tmp[:n])
			r.write(pos, tmp[:n])
			pos += n
		}
	}
	if length > 0 {
		h.length = min(length, MaxLength)
	}
	h.buf.Store(r)
	h.publish(r)
	head := h.head
	h.wmu.Unlock()
	old.retire(head)
	return nil
}

// Close ends the hub with reason (nil: ErrClosed): readers get the reason wrapped with
// ErrClosed, the ring is freed once no reader copies from it.
func (h *Hub) Close(reason error) {
	h.wmu.Lock()
	if h.closedW {
		h.wmu.Unlock()
		return
	}
	h.closedW = true
	err := ErrClosed
	if reason != nil {
		err = fmt.Errorf("%w: %w", ErrClosed, reason)
	}
	r := h.buf.Swap(nil)
	h.mu.Lock()
	h.closed = err
	close(h.notify)
	h.notify = make(chan struct{})
	h.mu.Unlock()
	head := h.head
	h.wmu.Unlock()
	if r != nil {
		r.retire(head)
	}
}

func (h *Hub) addGap() { h.gaps.Add(1) }

// copyAt copies the ring from pos into dst and checks afterwards that the writer has not
// overwritten it meanwhile (T-8). The caller makes sure that pos+len(dst) is below ready.
func (h *Hub) copyAt(pos int64, dst []byte) (bool, error) {
	for {
		r := h.buf.Load()
		if r == nil {
			return false, h.closedErr()
		}
		r.mu.RLock()
		if r.retired.Load() {
			r.mu.RUnlock()
			continue
		}
		if pos < r.lowest(h.claimed.Load()) || pos+int64(len(dst)) > r.limit.Load() {
			r.mu.RUnlock()
			return false, nil
		}
		r.read(pos, dst)
		if afterCopy != nil {
			afterCopy() // a seam of the tests: a write between the copy and its check
		}
		// An atomic read-modify-write orders the copy before this check on every platform
		// (a plain load would allow the copy's loads to pass it on weakly ordered CPUs).
		ok := pos >= r.lowest(h.claimed.Add(0))
		r.mu.RUnlock()
		return ok, nil
	}
}

// afterCopy runs between the copy of copyAt and its check; only the tests set it.
var afterCopy func()

func (h *Hub) closedErr() error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed != nil {
		return h.closed
	}
	return ErrClosed
}

// ReadAt copies up to BlockSize bytes from position pos into buf, for a segment request of a
// session that knows where its segment lies (from a Reader's keyframes). It is not a way back
// past the ring: anything below the ring's tail is ErrOverwritten, anything not readable yet
// ErrNotReady.
func (h *Hub) ReadAt(pos int64, buf []byte) (int, error) {
	h.mu.RLock()
	closed, tail, ready := h.closed, h.tail, h.ready
	h.mu.RUnlock()
	switch {
	case closed != nil:
		return 0, closed
	case pos < tail:
		return 0, ErrOverwritten
	case pos >= ready:
		return 0, ErrNotReady
	}
	n := min(int64(len(buf)), ready-pos, BlockSize)
	ok, err := h.copyAt(pos, buf[:n])
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrOverwritten
	}
	return int(n), nil
}
