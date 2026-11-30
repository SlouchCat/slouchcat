package timeshift

import (
	"context"
	"os"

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
	f      *os.File
	fpiece int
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
		newSec: e.NewSection, fpiece: -1}, nil
}

// Close releases the open piece.
func (c *Cursor) Close() {
	if c.f != nil {
		_ = c.f.Close()
		c.f = nil
	}
}

// Read returns the next packets (at most len(buf) bytes, whole packets). It waits at the live
// edge; it returns ErrGone when the piece under it was dropped, ErrClosed when the buffer ended,
// or the context's error.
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
		var next *piece
		if p.closed && i+1 < len(b.pieces) {
			next = b.pieces[i+1]
		}
		wait := b.changed
		b.mu.Unlock()
		switch {
		case avail > 0:
			ch := Chunk{Tables: len(c.tables) + c.inFile, Entry: c.entry, Discontinuity: c.disc, NewSection: c.newSec}
			n := copy(buf, c.tables)
			want := min(avail, int64(room-n)) / mpegts.PacketSize * mpegts.PacketSize
			if want == 0 {
				want = min(avail, int64(room-n))
			}
			if err := c.openPiece(); err != nil {
				return Chunk{}, err
			}
			got, err := c.f.ReadAt(buf[n:n+int(want)], c.off)
			if got == 0 && err != nil {
				return Chunk{}, ErrGone
			}
			c.off += int64(got)
			c.tables, c.inFile, c.entry, c.disc, c.newSec = nil, 0, nil, false, false
			ch.Data = buf[:n+got]
			return ch, nil
		case next != nil:
			// The next piece starts with its own tables and keyframe in the file.
			c.Close()
			c.piece, c.off = next.n, 0
			e := next.first
			c.inFile = int(e.Offset)
			c.entry, c.disc, c.newSec = &e, e.Discontinuity, e.NewSection
			continue
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return Chunk{}, ctx.Err()
		}
	}
}

func (c *Cursor) openPiece() error {
	if c.f != nil && c.fpiece == c.piece {
		return nil
	}
	c.Close()
	f, err := openPiece(c.b.place, c.b.dir, c.piece)
	if err != nil {
		return ErrGone
	}
	c.f, c.fpiece = f, c.piece
	return nil
}
