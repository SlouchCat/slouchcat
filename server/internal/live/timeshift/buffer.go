package timeshift

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
)

// piece is one piece file of a buffer.
type piece struct {
	n       int
	first   Entry // the keyframe it starts with (after its tables)
	size    int64 // bytes handed to the file (buffered included)
	flushed int64 // bytes on disk, readable
	closed  bool  // no more bytes come
}

// Buffer is the session buffer of one tune. Its methods may be called from any goroutine.
type Buffer struct {
	p      *Pool
	h      *hub.Hub
	owner  Owner
	place  Place
	dir    string
	seq    int64     // the order of opening: of two equal buffers the later one ends first
	at     time.Time // the key press: the first keyframe at or after it starts piece 1
	cancel context.CancelFunc
	q      *queue
	slots  chan struct{} // holds a token for each read that runs
	grant  int64         // promised to the running piece and not written yet (Pool.useMu)
	more   int64         // what a piece that outgrows its promise asks for (writer only)

	finished chan struct{} // the feed and the writer returned
	deleted  chan struct{} // the files are gone after the end

	mu      sync.Mutex
	pieces  []*piece  // oldest first; the last one is written to
	segs    []Segment // complete segments of the window, oldest first
	nextSeq int64
	discSeq int64
	target  int
	changed chan struct{}
	notices []Notice
	err     error // why it ended on its own (storage); nil while running or closed by its owner
	ended   bool  // closed or failed: nothing is delivered any more
	left    int64 // bytes of dropped pieces that could not be deleted; they go with the folder
	failed  bool  // a piece could not be deleted: shortening it frees nothing
	// readsLate counts the reads that did not return in time; writerWaits says that the writer
	// waits for a step on the disk or for room.
	readsLate   int
	writerWaits bool
	// freedSize and freedAt: what the end deleted, and when
	freedSize int64
	freedAt   time.Time
	done      chan struct{}
	drops     sync.WaitGroup // deletions of dropped pieces
}

// Owner is the tune the buffer belongs to.
func (b *Buffer) Owner() Owner { return b.owner }

// Segments returns the complete segments of the window, oldest first.
func (b *Buffer) Segments() []Segment {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		return nil
	}
	return append([]Segment(nil), b.segs...)
}

// Lookup finds segment seq in the window.
func (b *Buffer) Lookup(seq int64) (Segment, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended || len(b.segs) == 0 {
		return Segment{}, false
	}
	i := seq - b.segs[0].Seq
	if i < 0 || i >= int64(len(b.segs)) || b.segs[i].Seq != seq {
		return Segment{}, false
	}
	return b.segs[i], true
}

// WindowStart is the arrival time of the first segment of the window: the rewind limit. Before
// the first segment it is the key press.
func (b *Buffer) WindowStart() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.segs) == 0 {
		return b.at
	}
	return b.segs[0].At
}

// Target is the target duration of the buffer's list in seconds: the longest segment so far
// rounded up, at least 2. It never falls.
func (b *Buffer) Target() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return max(b.target, 2)
}

// Changed is closed when the window changes (a new segment, a dropped piece, the end).
func (b *Buffer) Changed() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.changed
}

// Notices returns the notices since the last call: NoticeShortened after the cap shortened the
// buffer, NoticeUnavailable once after it ended on its own.
func (b *Buffer) Notices() []Notice {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.notices
	b.notices = nil
	return out
}

// Done is closed when the buffer ended: closed by its owner or ended on its own (Err).
func (b *Buffer) Done() <-chan struct{} { return b.done }

// Err says why the buffer ended on its own (ErrStorageFull, ErrStorageMissing, ErrClosed with the
// pool); nil while it runs or after Close.
func (b *Buffer) Err() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

// Bytes are the bytes of the buffer's pieces.
func (b *Buffer) Bytes() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	var sum int64
	for _, p := range b.pieces {
		sum += p.size
	}
	return sum
}

// Deleted is closed when the files of the ended buffer are gone.
func (b *Buffer) Deleted() <-chan struct{} { return b.deleted }

// Close ends the buffer: the reader goes, nothing is delivered any more, and the files are deleted
// one by one in a goroutine of their own (switching does not wait for the disk).
func (b *Buffer) Close() { b.end(nil) }

// Read copies segment seg out of its piece with PAT and PMT before it. ErrGone when the segment
// is not in the window any more; ErrNotResponding when the location does not answer in time: the
// segment is still in the window, and the buffer goes on.
func (b *Buffer) Read(seg Segment) ([]byte, error) {
	if _, ok := b.Lookup(seg.Seq); !ok {
		return nil, ErrGone
	}
	out := make([]byte, len(seg.Tables)+int(seg.Length))
	copy(out, seg.Tables)
	if err := b.load(context.Background(), seg.Piece, seg.Offset, out[len(seg.Tables):]); err != nil {
		return nil, err
	}
	if _, ok := b.Lookup(seg.Seq); !ok {
		return nil, ErrGone // dropped while reading: the window has moved on
	}
	return out, nil
}

// Entry returns the keyframe entry of segment seq in the window.
func (b *Buffer) Entry(seq int64) (Entry, bool) {
	s, ok := b.Lookup(seq)
	return s.Entry, ok
}

// signalLocked wakes the waiters on Changed (under mu).
func (b *Buffer) signalLocked() {
	close(b.changed)
	b.changed = make(chan struct{})
}

// pieceLocked returns the piece n (under mu).
func (b *Buffer) pieceLocked(n int) (*piece, int) {
	for i, p := range b.pieces {
		if p.n == n {
			return p, i
		}
	}
	return nil, -1
}

// liveEndLocked is the end of the newest segment (under mu); zero without one.
func (b *Buffer) liveEndLocked() time.Time {
	if len(b.segs) == 0 {
		return time.Time{}
	}
	return b.segs[len(b.segs)-1].End()
}

// pieceStartLocked is the arrival of the first segment of piece n, ok false without one.
func (b *Buffer) pieceStartLocked(n int) (time.Time, bool) {
	for _, s := range b.segs {
		if s.Piece == n {
			return s.At, true
		}
		if s.Piece > n {
			break
		}
	}
	return time.Time{}, false
}

// dropLocked takes the oldest piece out of the directory (under mu) and returns it; the caller
// deletes its file after unlocking.
func (b *Buffer) dropLocked() *piece {
	p := b.pieces[0]
	b.pieces = b.pieces[1:]
	k := 0
	for k < len(b.segs) && b.segs[k].Piece <= p.n { // no segment outlives its piece
		k++
	}
	b.segs = append(b.segs[:0:0], b.segs[k:]...)
	b.signalLocked()
	return p
}

// trim drops the oldest piece as soon as it reaches back past the live edge minus the longest
// time shift, so the window is never longer than that and at least that less one piece (10 3.3).
func (b *Buffer) trim(window time.Duration) {
	var gone []*piece
	b.mu.Lock()
	if !b.ended {
		live := b.liveEndLocked()
		for len(b.pieces) > 1 {
			start, ok := b.pieceStartLocked(b.pieces[0].n)
			if ok && live.Sub(start) <= window {
				break
			}
			if !ok && b.pieces[0].n != 0 && !b.pieces[0].closed {
				break // the piece written to, before its first segment
			}
			gone = append(gone, b.dropLocked())
		}
	}
	b.counting(gone)
	b.mu.Unlock()
	b.removePieces(gone)
}

// counting counts the deletion of dropped pieces for deleteAll (under mu, before the end): taken
// out of the window and counted in one step, so the end never misses one (review H-B).
func (b *Buffer) counting(gone []*piece) {
	if len(gone) > 0 {
		b.drops.Add(1)
	}
}

// shrink drops the oldest piece when the window keeps at least keep of the stream afterwards (the
// cap and the reserve, 10 9): never the piece written to, never the last complete one. Outages of
// the source do not count. It reports whether it did; the deletion of the piece runs on its own.
func (b *Buffer) shrink(keep time.Duration) bool {
	b.mu.Lock()
	if b.ended || len(b.pieces) < 3 || b.pieces[0].n == 0 {
		b.mu.Unlock()
		return false
	}
	var left time.Duration
	for _, s := range b.segs {
		if s.Piece != b.pieces[0].n {
			left += s.Duration
		}
	}
	if left < keep {
		b.mu.Unlock()
		return false
	}
	p := b.dropLocked()
	b.notices = appendNotice(b.notices, NoticeShortened)
	b.counting([]*piece{p})
	b.mu.Unlock()
	b.removePieces([]*piece{p})
	return true
}

// stuck reports whether a piece of b could not be deleted.
func (b *Buffer) stuck() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.failed
}

func appendNotice(list []Notice, n Notice) []Notice {
	for _, have := range list {
		if have == n {
			return list
		}
	}
	return append(list, n)
}

// removePieces deletes dropped pieces (counted with counting) in a goroutine of its own, so neither the writer nor a room
// check waits for the disk. Their bytes count as being freed until then and come off the pool once
// deleted. A piece that cannot be deleted stays counted, with the folder at the end of the buffer;
// the location hears of a failure that is no hang (10 10.3).
func (b *Buffer) removePieces(list []*piece) {
	if len(list) == 0 {
		return
	}
	var size int64
	for _, x := range list {
		size += x.size
	}
	p := b.p
	p.at(b.place, func(u *usage) { u.freeing += size })
	go func() {
		defer b.drops.Done()
		for _, x := range list {
			_, err := removePiece(p.o.Space.Do, b.place, b.dir, x.n)
			p.at(b.place, func(u *usage) {
				u.freeing -= x.size
				if err == nil {
					u.bytes -= x.size
				}
			})
			if err == nil {
				continue
			}
			// The piece stays counted, and this buffer is shortened no more. The location is not
			// blamed: one folder that cannot be written (a file busy on a share) ends no other
			// buffer there (review M-A); the minute check finds a location that really fails.
			p.log().Warn("live timeshift: piece not deleted", "buffer", b.dir, "piece", x.n, "error", err)
			b.mu.Lock()
			b.left += x.size
			b.failed = true
			b.mu.Unlock()
		}
		p.freedSpace()
	}()
}

// end ends the buffer once: with err nil by its owner, else on its own (storage, pool closed).
func (b *Buffer) end(err error) {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	b.ended = true
	if err != nil {
		b.err = err
		b.notices = appendNotice(b.notices, NoticeUnavailable)
	}
	b.signalLocked()
	close(b.done)
	b.mu.Unlock()
	b.cancel()
	b.q.discard()
	b.p.ended(b, err)
	go b.deleteAll()
}

// deleteAll deletes the files of the ended buffer once its writer returned and its dropped pieces
// are deleted. What it deletes comes off the pool; what stays (a share that is away, a folder that
// cannot be written) stays counted with its folder until a sweep deletes it.
func (b *Buffer) deleteAll() {
	<-b.finished
	b.drops.Wait()
	b.mu.Lock()
	size := b.left
	for _, x := range b.pieces {
		size += x.size
	}
	b.pieces, b.segs = nil, nil
	b.mu.Unlock()
	p := b.p
	p.at(b.place, func(u *usage) { u.freeing += size })
	_, n, err := removeDir(p.o.Space.Do, b.place, b.dir)
	kept := int64(0)
	if err != nil {
		kept = max(size-n, 0)
		p.log().Warn("live timeshift: buffer not fully deleted", "buffer", b.dir, "bytes", n, "error", err)
	}
	p.at(b.place, func(u *usage) {
		u.bytes -= size - kept
		u.freeing -= size
		u.dying--
		if kept > 0 {
			u.left[b.dir] += kept
		}
	})
	b.mu.Lock()
	b.freedSize, b.freedAt = size-kept, p.o.Now()
	b.mu.Unlock()
	p.gone(b)
	close(b.deleted)
	p.freedSpace()
}

// deletion is what the end deleted and when; valid once Deleted is closed.
func (b *Buffer) deletion() (int64, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.freedSize, b.freedAt
}

// --- writing ---------------------------------------------------------------------------------

type itemKind uint8

const (
	itemData    itemKind = iota // bytes of the current piece
	itemPiece                   // a new piece starts with first (data: its tables)
	itemSegment                 // a segment is complete once the bytes before it are written
)

type item struct {
	kind  itemKind
	data  []byte
	first Entry
	n     int
	seg   Segment
}

// queue is the backlog between the feed (reader at the ring) and the writer (disk).
type queue struct {
	mu     sync.Mutex
	items  []item
	bytes  int64 // waiting and in the hands of the writer
	closed bool  // nothing more comes
	// While the writer waits for room: waiting and its round gen; shedding after shedAll, until
	// the writer goes on: nothing is taken (review M-G); skipped tells the writer that the piece it
	// waited to start lost its data (review H-C).
	waiting, shedding, skipped bool
	// notice: a shed the feed has not heard of yet; its next push is refused, so it drops its open
	// segment and starts a new piece instead of going on in the piece that was skipped.
	notice bool
	gen    int
	wake   chan struct{}
	give   func(n int64) // returns bytes to the budget
}

// push adds it; false once the queue is closed, and while the writer waits after shedAll
// (shedding true): then it is not added, and the feed starts anew at the next keyframe.
func (q *queue) push(it item) (ok, shedding bool) {
	q.mu.Lock()
	closed, shedding := q.closed, q.shedding || q.notice
	q.notice = false
	if !closed && !shedding {
		q.items = append(q.items, it)
		q.bytes += int64(len(it.data))
	}
	q.mu.Unlock()
	q.signal()
	return !closed && !shedding, shedding
}

// wait notes that the writer waits for room from now on and returns the round.
func (q *queue) wait() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.gen++
	q.waiting = true
	return q.gen
}

// resume notes that the writer goes on: the feed may hand over again.
func (q *queue) resume() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting, q.shedding = false, false
}

// takeSkipped reports once whether the data the writer waited to write was shed.
func (q *queue) takeSkipped() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	v := q.skipped
	q.skipped = false
	return v
}

// shedAll drops what waits and gives its bytes back to the budget: a writer that waits for room
// does not hold the shared budget for long, nor write old data once room comes (review M-C).
//
// It acts only while the writer still waits in the round gen, and from then on the queue takes
// nothing until the writer goes on.
func (q *queue) shedAll(gen int) {
	q.mu.Lock()
	var n int64
	if !q.closed && q.waiting && q.gen == gen {
		for _, it := range q.items {
			n += int64(len(it.data))
		}
		q.items, q.shedding, q.skipped, q.notice = nil, true, true, true
		q.bytes -= n
	}
	q.mu.Unlock()
	q.give(n)
}

func (q *queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) size() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes
}

// close ends the queue; the writer still gets what waits.
func (q *queue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

// discard ends the queue and drops what waits: the buffer ended. It returns its bytes to the
// budget at once, also while the writer hangs with the item it took.
func (q *queue) discard() {
	q.mu.Lock()
	var n int64
	for _, it := range q.items {
		n += int64(len(it.data))
	}
	q.items, q.closed = nil, true
	q.bytes -= n
	q.mu.Unlock()
	q.give(n)
	q.signal()
}

// take returns the next item, waiting for one; ok false once closed and empty. The writer
// releases each item it took.
func (q *queue) take() (item, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			it := q.items[0]
			q.items[0] = item{}
			q.items = q.items[1:]
			q.mu.Unlock()
			return it, true
		}
		closed := q.closed
		q.mu.Unlock()
		if closed {
			return item{}, false
		}
		<-q.wake
	}
}

func (q *queue) release(it item) {
	n := int64(len(it.data))
	q.mu.Lock()
	q.bytes -= n
	q.mu.Unlock()
	q.give(n)
}

// openSeg is the segment being cut by the feed.
type openSeg struct {
	e       Entry
	closing bool  // a break ended it; it completes at the next keyframe
	end     int64 // its end in the piece once closing
}

// feed reads the ring with the buffer's own reader and turns chunks into queue items: where pieces
// start, where segments end. It never waits for the disk: a full backlog drops data up to the
// next keyframe, which then starts a new piece with a discontinuity.
type feed struct {
	b        *Buffer
	q        *queue
	an       analyzer
	piece    int   // the piece written to; -1 before the first keyframe
	off      int64 // the end of the bytes handed over for it
	piecePTS int64
	open     *openSeg
	broken   bool // a gap, a discontinuity, a new section or a drop: wait for a keyframe, new piece
	newSec   bool
	pieceDur time.Duration
	minSeg   time.Duration
}

func (f *feed) run(ctx context.Context, r *hub.Reader) error {
	buf := make([]byte, hub.BlockSize+hub.MinRead)
	for {
		c, err := r.Read(ctx, buf)
		if err != nil {
			return err
		}
		f.chunk(c)
	}
}

func durOf(ticks int64) time.Duration { return time.Duration(ticks * int64(time.Second) / 90_000) }

// chunk takes one chunk of the reader.
func (f *feed) chunk(c hub.Chunk) {
	tables, data := c.Data[:c.Tables], c.Data[c.Tables:]
	if !c.Start && (c.Gap || c.Discontinuity || c.NewSection) {
		f.breakHere()
		f.newSec = f.newSec || c.NewSection
	}
	if k := c.Keyframe; k != nil {
		start := false
		n := f.piece + 1
		switch {
		case f.piece < 0:
			start = true
			if !k.Arrival.Before(f.b.at) {
				n = 1
			} else {
				n = 0
			}
		case f.broken:
			start = true
		case f.piece == 0:
			start = !k.Arrival.Before(f.b.at)
		default:
			start = durOf(k.Time-f.piecePTS) >= f.pieceDur
		}
		if o := f.open; o != nil && (o.closing || start || durOf(k.Time-o.e.PTS) >= f.minSeg) {
			end := f.off
			if o.closing {
				end = o.end
			}
			f.complete(o, end, durOf(k.Time-o.e.PTS))
			f.open = nil
		}
		tb := tables
		if len(tb) == 0 {
			tb = f.an.stamp()
		} else {
			tb = append([]byte(nil), tb...)
		}
		disc := f.broken && f.piece >= 0
		if start {
			first := Entry{Piece: n, Offset: int64(len(tb)), Tables: tb, PTS: k.Time, At: k.Arrival, Open: k.Open,
				Discontinuity: disc, NewSection: f.newSec, Section: c.Section}
			if !f.push(item{kind: itemPiece, n: n, first: first, data: tb}) {
				f.feedAnalyzer(tables, data)
				return
			}
			f.piece, f.off, f.piecePTS, f.broken, f.newSec = n, int64(len(tb)), k.Time, false, false
			f.open = &openSeg{e: first}
		} else if f.open == nil && f.piece >= 0 && !f.broken {
			f.open = &openSeg{e: Entry{Piece: f.piece, Offset: f.off, Tables: tb, PTS: k.Time, At: k.Arrival,
				Open: k.Open, Section: c.Section}}
		}
	}
	if f.piece >= 0 && !f.broken && len(data) > 0 {
		if f.push(item{kind: itemData, data: append([]byte(nil), data...)}) {
			f.off += int64(len(data))
		}
	}
	f.feedAnalyzer(tables, data)
}

func (f *feed) feedAnalyzer(tables, data []byte) {
	f.an.feed(tables)
	f.an.feed(data)
}

// breakHere ends the running segment at the bytes handed over so far; the piece ends with it.
func (f *feed) breakHere() {
	if f.open != nil && !f.open.closing {
		f.open.closing, f.open.end = true, f.off
	}
	f.broken = true
}

// push hands an item to the writer; with data it must fit the backlog and the byte budget, else
// it is dropped and the feed waits for the next keyframe.
func (f *feed) push(it item) bool {
	n := int64(len(it.data))
	if n > 0 {
		if f.q.size()+n > MaxBacklog || !f.b.p.takeBacklog(n) {
			f.breakHere()
			return false
		}
	}
	if ok, shed := f.q.push(it); !ok {
		f.b.p.giveBacklog(n)
		if shed { // the buffer ended, or its writer waits and gave the backlog back
			f.dropOpen()
		}
		return false // or the buffer ended
	}
	return true
}

// dropOpen drops the open segment after a shed: what it covered is gone, so no segment over it,
// and a new piece at the next keyframe.
func (f *feed) dropOpen() {
	f.open = nil
	f.breakHere()
}

// complete hands the segment o, ending at end in its piece, to the writer.
func (f *feed) complete(o *openSeg, end int64, d time.Duration) {
	if end <= o.e.Offset || d <= 0 {
		return
	}
	f.push(item{kind: itemSegment, seg: Segment{Entry: o.e, Length: end - o.e.Offset, Duration: d}})
}

// writer writes the items of the queue to the pieces in blocks of BlockSize.
type writer struct {
	b     *Buffer
	q     *queue
	f     *os.File
	cur   *piece
	block []byte
}

func (w *writer) run() error {
	defer w.b.p.settle(w.b) // also when the piece never got its file
	defer func() { _ = w.closeFile() }()
	for {
		it, ok := w.q.take()
		if !ok {
			return nil
		}
		err := w.item(it)
		w.q.release(it)
		if err == nil && w.b.isEnded() {
			err = ErrClosed
		}
		if err != nil {
			if !errors.Is(err, ErrClosed) {
				w.b.end(err) // stops the feed and drops what waits
			}
			return err
		}
	}
}

func (w *writer) item(it item) error {
	switch it.kind {
	case itemPiece:
		return w.startPiece(it)
	case itemData:
		return w.write(it.data)
	default:
		if err := w.flush(); err != nil {
			return err
		}
		w.b.publish(it.seg)
		return nil
	}
}

// startPiece closes the running piece and opens the next once it has its room: the cap, the
// reserve, the marker and the file system of the location (10 9, 10.2).
func (w *writer) startPiece(it item) error {
	if err := w.closeFile(); err != nil {
		return err
	}
	b := w.b
	need := b.pieceNeed()
	b.more = max(need/16, 1)
	if err := b.p.room(b, need); err != nil {
		return err
	}
	if b.q.takeSkipped() {
		// The data of this piece was shed while it waited: no piece without a segment, which
		// would hold the window past the longest time shift (review H-C). The next keyframe
		// starts a piece with a discontinuity.
		b.p.settle(b)
		return nil
	}
	var f *os.File
	err := w.step("create", func() (err error) {
		f, err = createPiece(b.place, b.dir, it.n)
		return err
	})
	if errors.Is(err, ErrClosed) && f != nil {
		_ = f.Close()
	}
	if err != nil {
		return w.fail(err)
	}
	p := &piece{n: it.n, first: it.first}
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		_ = f.Close()
		return ErrClosed
	}
	b.pieces = append(b.pieces, p)
	b.mu.Unlock()
	w.f, w.cur = f, p
	return w.write(it.data)
}

func (w *writer) write(data []byte) error {
	if w.f == nil {
		return nil
	}
	for len(data) > 0 {
		n := min(len(data), BlockSize-len(w.block))
		if err := w.b.p.spend(w.b, int64(n)); err != nil {
			return err
		}
		w.b.q.takeSkipped() // mid-piece the piece goes on with what it holds
		w.block = append(w.block, data[:n]...)
		data = data[n:]
		w.b.mu.Lock()
		w.cur.size += int64(n)
		w.b.mu.Unlock()
		if len(w.block) == BlockSize {
			if err := w.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

// flush writes the block; the bytes are readable afterwards.
func (w *writer) flush() error {
	if w.f == nil || len(w.block) == 0 {
		return nil
	}
	var n int
	err := w.step("write", func() (err error) {
		n, err = w.f.Write(w.block)
		return err
	})
	w.b.mu.Lock()
	w.cur.flushed += int64(n)
	w.b.signalLocked()
	w.b.mu.Unlock()
	w.dropBlock()
	if err != nil {
		return w.fail(err)
	}
	return nil
}

func (w *writer) dropBlock() {
	n := int64(len(w.block))
	w.b.p.at(w.b.place, func(u *usage) { u.block -= n })
	w.block = w.block[:0]
}

// closeFile ends the piece. An ended buffer writes nothing more, its folder goes.
func (w *writer) closeFile() error {
	if w.f == nil {
		return nil
	}
	var err error
	if !w.b.isEnded() {
		err = w.flush()
	}
	w.dropBlock()
	if cerr := w.step("close", w.f.Close); err == nil && cerr != nil {
		err = w.fail(cerr)
	}
	w.b.mu.Lock()
	w.cur.closed = true
	w.b.signalLocked()
	w.b.mu.Unlock()
	w.b.p.settle(w.b)
	w.f, w.cur = nil, nil
	return err
}

// fail turns a write error into a state of the location (never a program error, 10 10.3): no
// space is ErrStorageFull, anything else ErrStorageMissing; the location learns of it.
func (w *writer) fail(err error) error {
	if errors.Is(err, ErrClosed) {
		return err // the step was late and has ended the buffer
	}
	w.b.p.o.Space.Failed(w.b.place, err)
	if noSpace(err) || errors.Is(err, io.ErrShortWrite) {
		return errors.Join(ErrStorageFull, err)
	}
	return errors.Join(ErrStorageMissing, err)
}

func (b *Buffer) isEnded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ended
}

// publish enters a complete segment into the directory: piece 0 goes as soon as the first
// segment of piece 1 is complete (10 4), and pieces older than the window go (10 3.3).
func (b *Buffer) publish(seg Segment) {
	var gone []*piece
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	if p, _ := b.pieceLocked(seg.Piece); p == nil {
		b.mu.Unlock()
		return // its piece was never written (skipped after a shed): nothing to list (review H-D)
	}
	if seg.Discontinuity {
		b.discSeq++
	}
	seg.Seq, seg.DiscSeq = b.nextSeq, b.discSeq
	b.nextSeq++
	if r := int(math.Ceil(seg.Duration.Seconds())); r > b.target {
		b.target = r
	}
	b.segs = append(b.segs, seg)
	if seg.Piece >= 1 && len(b.pieces) > 0 && b.pieces[0].n == 0 {
		gone = append(gone, b.dropLocked())
	}
	b.counting(gone)
	b.signalLocked()
	b.mu.Unlock()
	b.removePieces(gone)
	b.trim(b.p.window())
}
