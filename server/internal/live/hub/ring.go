package hub

import (
	"math"
	"sync"
	"sync/atomic"
)

// ring is one reserved memory area. Positions are the stream positions of the hub (bytes since
// the first packet, never jumping back); the ring holds the bytes of [base, head) that the
// writer has not overwritten yet. A ring is written by the hub's writer only, and after a resize
// or the close it is retired: limit stops the positions it holds, and it is freed once no reader
// copies from it.
type ring struct {
	mem     []byte
	size    int64
	base    int64
	limit   atomic.Int64 // first position not in this ring; MaxInt64 while it is written
	mu      sync.RWMutex // readers hold it for reading while they copy; retire takes it
	retired atomic.Bool
}

func newRing(size, base int64) (*ring, error) {
	mem, err := allocRing(int(size))
	if err != nil {
		return nil, err
	}
	r := &ring{mem: mem, size: size, base: base}
	r.limit.Store(math.MaxInt64)
	return r, nil
}

// lowest is the first position still held, given the writer's claim (the end of the area it
// writes or has written).
func (r *ring) lowest(claimed int64) int64 {
	return max(r.base, min(claimed, r.limit.Load())-r.size)
}

func (r *ring) write(pos int64, p []byte) {
	off := (pos - r.base) % r.size
	n := copy(r.mem[off:], p)
	copy(r.mem, p[n:])
}

func (r *ring) read(pos int64, dst []byte) {
	off := (pos - r.base) % r.size
	n := copy(dst, r.mem[off:])
	copy(dst[n:], r.mem)
}

// retire stops the ring at limit and frees it once the readers that copy from it are done.
func (r *ring) retire(limit int64) {
	r.limit.Store(limit)
	r.retired.Store(true)
	r.mu.Lock()
	freeRing(r.mem)
	r.mem = nil
	r.mu.Unlock()
}
