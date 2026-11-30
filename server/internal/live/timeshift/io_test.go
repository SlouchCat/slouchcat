package timeshift

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
)

// gates holds the data steps of a pool: a step whose operation is held waits until open. Its
// timers fire only when the test says so.
type gates struct {
	t      *testing.T
	mu     sync.Mutex
	held   map[string]chan struct{} // by operation and folder
	in     chan string              // a held step begins
	count  map[string]int           // steps begun, by operation
	timers map[*time.Duration]func()
}

func (r *rig) gate() *gates {
	g := &gates{t: r.t, held: map[string]chan struct{}{}, in: make(chan string, 64), count: map[string]int{},
		timers: map[*time.Duration]func(){}}
	r.pool.probe = func(op, dir string) {
		g.mu.Lock()
		g.count[op]++
		ch := g.held[op+" "+dir]
		g.mu.Unlock()
		if ch != nil {
			g.in <- op
			<-ch
		}
	}
	r.pool.after = func(d time.Duration, fn func()) func() bool {
		key := &d
		g.mu.Lock()
		defer g.mu.Unlock()
		g.timers[key] = fn
		return func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			_, pending := g.timers[key]
			delete(g.timers, key)
			return pending
		}
	}
	return g
}

// hold makes op in the folder of b wait from now on; the returned function (and at the latest the
// end of the test) lets it go on.
func (g *gates) hold(op string, b *Buffer) (open func()) {
	ch := make(chan struct{})
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held[op+" "+b.dir] = ch
	open = sync.OnceFunc(func() {
		g.mu.Lock()
		delete(g.held, op+" "+b.dir)
		g.mu.Unlock()
		close(ch)
	})
	g.t.Cleanup(open)
	return open
}

// fire lets the time of every timer of length d run out and returns how many there were.
func (g *gates) fire(d time.Duration) int {
	var due []func()
	g.mu.Lock()
	for key, fn := range g.timers {
		if *key == d {
			due = append(due, fn)
			delete(g.timers, key)
		}
	}
	g.mu.Unlock()
	for _, fn := range due {
		fn()
	}
	return len(due)
}

// pending counts the timers of length d.
func (g *gates) pending(d time.Duration) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for key := range g.timers {
		if *key == d {
			n++
		}
	}
	return n
}

func (g *gates) begun(op string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.count[op]
}

// TestTimeshiftReadHangs: a read that hangs returns after its limit and ends no buffer. Until it
// returns every further read is refused at once, so no goroutine is added per attempt; afterwards
// the same segment is read. The end of the buffer ends the waiting too.
func TestTimeshiftReadHangs(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	seg := b.Segments()[0]
	read := func() <-chan error {
		res := make(chan error, 1)
		go func() { _, err := b.Read(seg); res <- err }()
		return res
	}
	release := g.hold("read", b)
	first := read()
	<-g.in
	if n := g.fire(readLimit); n != 1 {
		t.Fatalf("%d reads had a limit, want 1", n)
	}
	if err := <-first; !errors.Is(err, ErrNotResponding) || errors.Is(err, ErrGone) {
		t.Fatalf("read: %v", err)
	}
	begun := g.begun("read")
	for range 20 {
		if err := <-read(); !errors.Is(err, ErrNotResponding) {
			t.Fatalf("read beside the late one: %v", err)
		}
	}
	if n := g.begun("read"); n != begun || b.isEnded() {
		t.Fatalf("%d reads begun, want %d; ended %t", n, begun, b.isEnded())
	}
	release()
	waitFor(t, "the late read to return", func() bool { return !b.readHangs() })
	if err := <-read(); err != nil {
		t.Fatalf("read afterwards: %v", err)
	}

	release = g.hold("read", b)
	defer release()
	second := read()
	<-g.in
	b.Close()
	if err := <-second; !errors.Is(err, ErrGone) {
		t.Fatalf("read of an ended buffer: %v", err)
	}
	<-b.Deleted()
}

// TestTimeshiftReadHangsOneBuffer: a read that hangs holds up the reads of its own buffer only
// (review H5): another buffer at the same location reads on, and a new buffer starts there.
func TestTimeshiftReadHangsOneBuffer(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	a, b := r.open(sessA, 1), r.open(sessB, 1)
	r.advance(30*time.Second, a, b)
	release := g.hold("read", a)
	defer release()
	res := make(chan error, 1)
	go func() { _, err := a.Read(a.Segments()[0]); res <- err }()
	<-g.in
	g.fire(readLimit)
	if err := <-res; !errors.Is(err, ErrNotResponding) {
		t.Fatalf("read of A: %v", err)
	}
	if _, err := b.Read(b.Segments()[0]); err != nil {
		t.Fatalf("read of B beside the late read of A: %v", err)
	}
	if _, err := a.Read(a.Segments()[0]); !errors.Is(err, ErrNotResponding) {
		t.Fatalf("a second read of A: %v", err)
	}
	c, err := r.pool.Open(Owner{Session: sessC, Tune: 1}, r.h, r.now)
	if err != nil {
		t.Fatalf("open beside the late read: %v", err)
	}
	r.advance(10*time.Second, c)
}

// TestTimeshiftEdgeWaitsBounded: a reader at the live edge whose writer waits for the disk gives up
// after edgeLimit, so live goes on from the ring; at a quiet source it waits on (10 9 Nr. 3,
// review H5).
func TestTimeshiftEdgeWaitsBounded(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(30*time.Second, b)
	// The writer must be done with what came, or a late flush brings the reader data after all.
	flushed := func() int64 {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.pieces[len(b.pieces)-1].flushed
	}
	waitFor(t, "the writer to be done", func() bool {
		n := flushed()
		time.Sleep(50 * time.Millisecond)
		return b.q.size() == 0 && flushed() == n
	})
	segs := b.Segments()
	e, _ := b.Entry(segs[len(segs)-1].Seq)
	c, err := b.Open(e)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	buf := make([]byte, hub.BlockSize)
	for {
		ch, err := c.Read(context.Background(), buf)
		if err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		p, _ := b.pieceLocked(c.piece)
		at := p != nil && c.off == p.flushed && p == b.pieces[len(b.pieces)-1]
		b.mu.Unlock()
		if at && len(ch.Data) > 0 {
			break
		}
	}
	res := make(chan error, 1)
	go func() { _, err := c.Read(context.Background(), buf); res <- err }()
	waitFor(t, "the reader to wait at the edge", func() bool { return g.pending(edgeLimit) == 1 })
	g.fire(edgeLimit) // a quiet source: the writer does not wait
	waitFor(t, "the reader to wait again", func() bool { return g.pending(edgeLimit) == 1 })
	select {
	case err := <-res:
		t.Fatalf("the reader gave up at a quiet source: %v", err)
	default:
	}
	open := g.hold("write", b)
	defer open()
	r.write(30 * time.Second) // more than a block: the writer writes, and waits
	<-g.in
	if !b.stalled() {
		t.Fatal("the writer does not count as waiting")
	}
	waitFor(t, "the reader to wait", func() bool { return g.pending(edgeLimit) == 1 })
	g.fire(edgeLimit)
	if err := <-res; !errors.Is(err, ErrNotResponding) {
		t.Fatalf("read at the edge of a waiting writer: %v", err)
	}
}

// TestTimeshiftReadFIFO: a system call that really blocks (a named pipe in place of the piece)
// holds up neither the read nor the end of the buffer.
func TestTimeshiftReadFIFO(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	seg := b.Segments()[0]
	name := filepath.Join(r.dir, b.dir, pieceName(seg.Piece))
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(name, 0o600); err != nil {
		t.Fatal(err)
	}
	begun := g.begun("open")
	res := make(chan error, 1)
	go func() { _, err := b.Read(seg); res <- err }()
	waitFor(t, "the read to begin", func() bool { return g.begun("open") > begun })
	g.fire(readLimit)
	if err := <-res; !errors.Is(err, ErrNotResponding) {
		t.Fatalf("read: %v", err)
	}
	// The other end lets the blocked call return.
	var w *os.File
	waitFor(t, "the blocked call", func() (ok bool) {
		var err error
		w, err = os.OpenFile(name, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		return err == nil
	})
	_ = w.Close()
	waitFor(t, "the late read to return", func() bool { return !b.readHangs() })
}

// TestTimeshiftCursorHangs: a cursor gets the error in time, the late read does not touch the
// memory of the caller, and the cursor goes on at the same place afterwards.
func TestTimeshiftCursorHangs(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	e, _ := b.Entry(b.Segments()[0].Seq)
	c, err := b.Open(e)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	release := g.hold("read", b)
	buf, res := make([]byte, hub.BlockSize), make(chan error, 1)
	go func() { _, err := c.Read(context.Background(), buf); res <- err }()
	<-g.in
	g.fire(readLimit)
	if err := <-res; !errors.Is(err, ErrNotResponding) {
		t.Fatalf("read: %v", err)
	}
	clear(buf)
	release()
	waitFor(t, "the late read to return", func() bool { return !b.readHangs() })
	for _, x := range buf {
		if x != 0 {
			t.Fatal("the late read wrote into the memory of the caller")
		}
	}
	ch, err := c.Read(context.Background(), buf)
	if err != nil || ch.Entry == nil || ch.Tables == 0 || ch.Entry.PTS != e.PTS {
		t.Fatalf("read afterwards: %+v %v", ch, err)
	}
}

// TestTimeshiftWriteHangs: a write, a create or a close that hangs ends its buffer after the limit
// and gives its backlog back; a buffer on another location and Open do not wait. Until the call
// returns, the folder and its name belong to the old buffer and the location starts nothing new;
// then the writer writes nothing more, the folder goes and the tune gets its new buffer.
func TestTimeshiftWriteHangs(t *testing.T) {
	for _, op := range []string{"create", "write", "close"} {
		t.Run(op, func(t *testing.T) {
			bud := &fakeBudget{}
			r := newRig(t, func(o *Options) { o.Budget = bud })
			g := r.gate()
			r.write(5 * time.Second)
			a := r.open(sessA, 1)
			r.advance(20*time.Second, a)
			placeA := a.place
			r.moveTo(2)
			b := r.open(sessB, 1)
			r.advance(8*time.Second, a, b)

			release := g.hold(op, a)
			r.write(12 * time.Second)
			<-g.in
			r.advance(12*time.Second, b) // the other location goes on
			b.Close()
			<-b.Deleted() // from here on only the step of A has a limit
			if a.isEnded() {
				t.Fatalf("ended before the limit: %v", a.Err())
			}
			if n := g.fire(writeLimit); n != 1 {
				t.Fatalf("%d steps have a limit, want 1", n)
			}
			<-a.Done()
			if err := a.Err(); !errors.Is(err, ErrNotResponding) || ReasonOf(err) != ReasonStorageMissing {
				t.Fatalf("err %v", err)
			}
			if !hasNotice(a.Notices(), NoticeUnavailable) {
				t.Fatal("no timeshift_unavailable")
			}
			r.space.mu.Lock()
			heard := len(r.space.failed) > 0 && errors.Is(r.space.failed[len(r.space.failed)-1], ErrNotResponding)
			r.space.mu.Unlock()
			if !heard {
				t.Fatal("the location did not hear of the step that hangs")
			}
			if g := r.pool.Stats(); g.Bytes < diskBytes(t, filepath.Join(r.dir, a.dir)) {
				t.Fatalf("%d bytes counted, less than on the disk", g.Bytes)
			}
			if n, held := bud.inUse(), int64(hub.BlockSize); n > held {
				t.Fatalf("%d bytes of the budget taken by a writer that hangs, want at most %d", n, held)
			}

			// Back on the location that hangs: nothing starts there, and the old folder stays.
			r.space.set(func(s *fakeSpace) { s.others, s.place = append(s.others, s.place), placeA })
			before := diskBytes(t, filepath.Join(r.dir, a.dir))
			creates := g.begun("create")
			for range 5 {
				if _, err := r.pool.Open(a.owner, r.h, r.now); !errors.Is(err, ErrNotResponding) {
					t.Fatalf("open beside the late step: %v", err)
				}
			}
			if _, err := r.pool.Cleanup(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := diskBytes(t, filepath.Join(r.dir, a.dir)); got != before || g.begun("create") != creates {
				t.Fatalf("%d bytes, want %d; %d creates, want %d", got, before, g.begun("create"), creates)
			}

			writes := g.begun("write")
			release()
			<-a.Deleted()
			if n := g.begun("write"); n != writes {
				t.Fatalf("%d writes, want %d: the writer went on after its limit", n, writes)
			}
			if exists(filepath.Join(r.dir, a.dir)) || r.pool.hangs(placeA) || bud.inUse() != 0 {
				t.Fatalf("after the return: hangs %t, %d bytes taken", r.pool.hangs(placeA), bud.inUse())
			}
		})
	}
}

// TestTimeshiftSlowWrite: a write that takes long within its limit (a disk that spins up) costs
// nothing: the backlog holds what comes, without a discontinuity.
func TestTimeshiftSlowWrite(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(12*time.Second, b)
	release := g.hold("write", b)
	r.write(2 * time.Second)
	<-g.in
	for range 5 { // the feed keeps up with the ring while the writer waits
		r.write(3 * time.Second)
		waitFor(t, "the feed", func() bool { return b.q.size() > 0 && r.h.Stats().Gaps == 0 })
	}
	release()
	r.advance(12*time.Second, b)
	for _, s := range b.Segments() {
		if s.Discontinuity {
			t.Fatalf("discontinuity at segment %d", s.Seq)
		}
	}
	if b.isEnded() {
		t.Fatalf("ended: %v", b.Err())
	}
}

// TestTimeshiftCloseHangs: the shutdown waits a bounded time for a writer that hangs, however
// long it takes, and the writer then writes nothing more.
func TestTimeshiftCloseHangs(t *testing.T) {
	r := newRig(t, nil)
	g := r.gate()
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(12*time.Second, b)
	release := g.hold("write", b)
	r.write(4 * time.Second)
	<-g.in
	closed := make(chan struct{})
	go func() { r.pool.Close(); close(closed) }()
	<-b.Done()
	waitFor(t, "the limit of the shutdown", func() bool { return g.fire(closeLimit) == 1 })
	<-closed
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); !errors.Is(err, ErrClosed) {
		t.Fatalf("open after the shutdown: %v", err)
	}
	release()
	<-b.Deleted()
}
