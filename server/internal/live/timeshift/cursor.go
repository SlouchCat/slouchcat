package timeshift

import (
	"context"
	"errors"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// Cursor reads a buffer forward from a keyframe entry, piece after piece, and waits at the live
// edge for more: the input of a transcode that starts again at a buffer position (10 6, P5). One
// goroutine per cursor.
type Cursor struct {
	b      *Buffer
	piece  int
	off    int64
	tables []byte // put before the next chunk
	inFile int    // the next chunk starts with this many bytes of tables from the piece file
	entry  *Entry // reported with the next chunk
	disc   bool
	newSec bool
	mem    []byte // the memory of the next read; a read that is late keeps it
}

// Open returns a cursor at entry e; ErrGone when its piece is not in the buffer any more.
func (b *Buffer) Open(e Entry) (*Cursor, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended {
		return nil, ErrClosed
	}
	if p, _ := b.pieceLocked(e.Piece); p == nil || e.Offset > p.size {
		return nil, ErrGone
	}
	ec := e
	return &Cursor{b: b, piece: e.Piece, off: e.Offset, tables: e.Tables, entry: &ec, disc: e.Discontinuity,
		newSec: e.NewSection}, nil
}

// Close ends the cursor. It holds no open file between two reads.
func (c *Cursor) Close() { c.mem = nil }

// Read returns the next packets (at most len(buf) bytes, whole packets). It waits at the live
// edge; it returns ErrGone when the piece under it was dropped, ErrClosed when the buffer ended,
// ErrNotResponding when the location does not answer in time or when it has waited edgeLimit at
// the live edge while the writer waits for the disk or for room (the caller goes on from the ring),
// or the context's error. It stays where it is after an error.
func (c *Cursor) Read(ctx context.Context, buf []byte) (Chunk, error) {
	room := len(buf) / mpegts.PacketSize * mpegts.PacketSize
	if room <= len(c.tables) {
		return Chunk{}, ErrGone
	}
	for {
		b := c.b
		b.mu.Lock()
		if b.ended {
			b.mu.Unlock()
			return Chunk{}, ErrClosed
		}
		p, i := b.pieceLocked(c.piece)
		if p == nil {
			b.mu.Unlock()
			return Chunk{}, ErrGone
		}
		avail := p.flushed - c.off
		closed := p.closed
		var next *piece
		if p.closed && i+1 < len(b.pieces) {
			next = b.pieces[i+1]
		}
		wait := b.changed
		b.mu.Unlock()
		switch {
		case avail >= mpegts.PacketSize || closed && avail > 0:
			// Less than a packet at the live edge waits for the rest: a chunk with a part of a
			// packet would shift every packet after it.
			ch := Chunk{Tables: len(c.tables) + c.inFile, Entry: c.entry, Discontinuity: c.disc, NewSection: c.newSec}
			n := copy(buf, c.tables)
			want := min(avail, int64(room-n)) / mpegts.PacketSize * mpegts.PacketSize
			if want == 0 {
				want = min(avail, int64(room-n)) // the rest of a closed piece
			}
			mem := c.mem
			if c.mem = nil; int64(cap(mem)) < want {
				mem = make([]byte, want)
			}
			if err := b.load(ctx, c.piece, c.off, mem[:want]); err != nil {
				if errors.Is(err, ErrGone) && b.isEnded() {
					err = ErrClosed
				}
				return Chunk{}, err
			}
			got := copy(buf[n:], mem[:want])
			c.mem = mem
			c.off += want
			c.tables, c.inFile, c.entry, c.disc, c.newSec = nil, 0, nil, false, false
			ch.Data = buf[:n+got]
			return ch, nil
		case next != nil:
			// The next piece starts with its own tables and keyframe in the file.
			c.piece, c.off = next.n, 0
			e := next.first
			c.inFile = int(e.Offset)
			c.entry, c.disc, c.newSec = &e, e.Discontinuity, e.NewSection
			continue
		}
		if err := c.edge(ctx, wait); err != nil {
			return Chunk{}, err
		}
	}
}

// edge waits at the live edge until the window changes. Once edgeLimit has gone by while the
// writer waits, it gives up with ErrNotResponding.
func (c *Cursor) edge(ctx context.Context, changed <-chan struct{}) error {
	b := c.b
	for {
		late := make(chan struct{})
		stop := b.p.after(edgeLimit, func() { close(late) })
		select {
		case <-changed:
			stop()
			return nil
		case <-ctx.Done():
			stop()
			return ctx.Err()
		case <-late:
			if b.stalled() {
				return ErrNotResponding
			}
		}
	}
}
