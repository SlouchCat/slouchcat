package timeshift

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// The bounds of the data steps. A system call on a share that hangs cannot be ended, so whoever
// made it stays with its file until it returns, and everybody else goes on without it:
//
//   - The writer makes its calls itself. After writeLimit its buffer ends, and once the call
//     returns the writer writes nothing more. Only then is the folder deleted and its name free
//     (Pool.take), so a late call never meets the folder of another buffer.
//   - A read runs in a goroutine with a file and a memory of its own, at most readSlots of them
//     per buffer. After readLimit without progress the caller gets ErrNotResponding.
//   - While a write is late, the location starts no new buffer; while a read is late, its buffer
//     starts no further read (review H5: the other buffers of the location read on). So later
//     attempts add no goroutine.
//   - A reader that waits at the live edge while the writer of its buffer waits for the disk or for
//     room gets ErrNotResponding after edgeLimit: live goes on from the ring (10 9 Nr. 3).
const (
	// writeLimit lies above the backlog (16 MiB, 17 s at 8 Mbit/s), a disk that spins up (5 to
	// 15 s) and a network share that reconnects (15 to 60 s, 10 10.1): those cost at most a gap
	// in the buffer, not the buffer (10 10.3).
	writeLimit = 75 * time.Second
	// readLimit lies above a disk that spins up. A read that is late ends no buffer.
	readLimit = 20 * time.Second
	readSlots = 4 // two requests of the session and its cursors
	// edgeLimit is how long a reader waits at the live edge for a writer that waits itself; like
	// readLimit it lies above a disk that spins up.
	edgeLimit = readLimit
	// closeLimit is how long Close waits for the deletions, less than the grace of a container
	// stop (10 s). The next start deletes what is left.
	closeLimit = 5 * time.Second
)

// late counts a data step at pl that did not return in time (1) and its return after all (-1).
func (p *Pool) late(pl Place, n int) {
	p.lateMu.Lock()
	defer p.lateMu.Unlock()
	if p.lateAt[pl.Root.Dir()] += n; p.lateAt[pl.Root.Dir()] <= 0 {
		delete(p.lateAt, pl.Root.Dir())
	}
}

// lateRead counts a read of b that did not return in time (1) and its return after all (-1).
func (b *Buffer) lateRead(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.readsLate += n
}

// readHangs reports whether a read of b is late.
func (b *Buffer) readHangs() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.readsLate > 0
}

// waits notes that the writer of b waits for the disk or for room (on) or goes on (off).
func (b *Buffer) waits(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.writerWaits = on
}

// stalled reports whether the writer of b waits.
func (b *Buffer) stalled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.writerWaits
}

// hangs reports whether a data step at pl is late.
func (p *Pool) hangs(pl Place) bool {
	p.lateMu.Lock()
	defer p.lateMu.Unlock()
	return p.lateAt[pl.Root.Dir()] > 0
}

func (p *Pool) enter(op, dir string) {
	if p.probe != nil {
		p.probe(op, dir)
	}
}

// step runs fn, one call of the writer on its file. When fn takes longer than writeLimit the
// buffer ends without waiting for it, and step returns ErrClosed once fn returned.
func (w *writer) step(op string, fn func() error) error {
	b, p := w.b, w.b.p
	var mu sync.Mutex
	done, late := false, false
	stop := p.after(writeLimit, func() {
		mu.Lock()
		if done {
			mu.Unlock()
			return
		}
		late = true
		p.late(b.place, 1)
		mu.Unlock()
		p.o.Space.Failed(b.place, ErrNotResponding)
		b.end(errors.Join(ErrStorageMissing, ErrNotResponding))
	})
	b.waits(true)
	p.enter(op, b.dir)
	err := fn()
	b.waits(false)
	stop()
	mu.Lock()
	done = true
	mu.Unlock()
	if late { // set only before done
		p.late(b.place, -1)
		return ErrClosed
	}
	return err
}

// load fills out from piece n at off. Only after a nil error may the caller use out again: else a
// late read may still write to it. The error is ErrNotResponding after readLimit without
// progress, ErrGone when the buffer ended or the piece cannot be read, or the context's.
func (b *Buffer) load(ctx context.Context, n int, off int64, out []byte) error {
	p := b.p
	if b.readHangs() {
		return ErrNotResponding
	}
	tick := make(chan struct{}, 1)
	arm := func() func() bool { return p.after(readLimit, func() { tick <- struct{}{} }) }
	stop := arm()
	defer func() { stop() }()
	select {
	case b.slots <- struct{}{}:
	case <-tick:
		return ErrNotResponding
	case <-b.done:
		return ErrGone
	case <-ctx.Done():
		return ctx.Err()
	}
	var (
		mu             sync.Mutex
		returned, late bool
		progress       atomic.Int64
	)
	left, res := make(chan struct{}), make(chan error, 1)
	defer close(left)
	go func() {
		err := readPiece(b, n, off, out, left, &progress)
		mu.Lock()
		returned = true
		if late {
			b.lateRead(-1)
		}
		mu.Unlock()
		<-b.slots
		res <- err
	}()
	for seen := int64(0); ; {
		select {
		case err := <-res:
			return err
		case <-b.done:
			return ErrGone
		case <-ctx.Done():
			return ctx.Err()
		case <-tick:
			if now := progress.Load(); now != seen {
				seen, stop = now, arm()
				continue
			}
			mu.Lock()
			late = !returned
			if late {
				b.lateRead(1)
			}
			mu.Unlock()
			return ErrNotResponding
		}
	}
}

// readPiece fills out from piece n at off and counts the blocks it read. It stops between two
// blocks once the caller left.
func readPiece(b *Buffer, n int, off int64, out []byte, left <-chan struct{}, blocks *atomic.Int64) error {
	b.p.enter("open", b.dir)
	f, err := openPiece(b.place, b.dir, n)
	if err != nil {
		return ErrGone
	}
	defer f.Close()
	for len(out) > 0 {
		select {
		case <-left:
			return ErrGone
		default:
		}
		b.p.enter("read", b.dir)
		k := min(len(out), BlockSize)
		if got, err := f.ReadAt(out[:k], off); got < k {
			return errors.Join(ErrGone, err)
		}
		out, off = out[k:], off+int64(k)
		blocks.Add(1)
	}
	return nil
}
