package hub

import (
	"context"
	"sort"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// ReaderOptions tune a reader.
type ReaderOptions struct {
	// MaxGaps ends the reader with ErrTooSlow when it was overtaken more than this often within
	// GapWindow (a feeder that never keeps up); 0 never ends it.
	MaxGaps   int
	GapWindow time.Duration // 0 = one minute
}

// Chunk is what one Read returns. A chunk never runs across an entry point, a discontinuity or a
// new section: those only ever start a chunk.
type Chunk struct {
	// Data holds whole packets; it aliases the caller's buffer.
	Data []byte
	// Tables is the number of leading bytes of Data that are inserted PAT and PMT packets (at
	// the start and after a gap), with counters that fit the packets after them.
	Tables int
	// Pos is the stream position of Data[Tables].
	Pos int64
	// Keyframe is set when the data from the ring starts at an entry point.
	Keyframe *Keyframe
	// Start: the first chunk of the reader. Gap: the reader was overtaken; the data between its
	// old position and Pos is lost (a discontinuity for its consumer).
	Start bool
	Gap   bool
	// Discontinuity: the clock jumps at Pos (same section). NewSection: Pos starts a section.
	Discontinuity bool
	NewSection    bool
	Section       uint64
}

// Reader reads the ring forward from its start. One goroutine per reader.
type Reader struct {
	h       *Hub
	opts    ReaderOptions
	pos     int64
	waitKey bool // skip to the next entry point
	started bool
	gap     bool // the next chunk reports a gap
	section uint64
	noFast  bool
	gapLog  []time.Time
	closed  bool
	gaps    atomic.Int64 // times overtaken since the start; read by other goroutines (Gaps)
}

// NewReader registers a reader that starts at the last complete GOP in the ring, preferring a
// closed entry point; with only one entry point in the ring at that one (NoFastStart), with none
// at the next one to come. There is no other way in (streaming 3.7).
func (h *Hub) NewReader(opts ReaderOptions) (*Reader, error) {
	if opts.GapWindow <= 0 {
		opts.GapWindow = time.Minute
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed != nil {
		return nil, h.closed
	}
	r := &Reader{h: h, opts: opts}
	keys := make([]int, 0, 8)
	for i := range h.marks {
		if h.marks[i].kinds&markKeyframe != 0 && h.marks[i].pos >= h.tail && h.marks[i].pos < h.ready {
			keys = append(keys, i)
		}
	}
	switch {
	case len(keys) >= 2:
		// Every entry point but the newest starts a complete GOP.
		pick := keys[len(keys)-2]
		for j := len(keys) - 2; j >= 0; j-- {
			if !h.marks[keys[j]].key.Open {
				pick = keys[j]
				break
			}
		}
		r.pos = h.marks[pick].pos
	case len(keys) == 1:
		r.pos, r.noFast = h.marks[keys[0]].pos, true
	default:
		r.pos, r.waitKey, r.noFast = h.ready, true, true
	}
	h.readers++
	return r, nil
}

// Gaps returns how often the reader was overtaken since its start. Unlike Read it may be called
// from any goroutine (the heartbeat of a live session reports «Umwandlung zu langsam» from it).
func (r *Reader) Gaps() int64 { return r.gaps.Load() }

// NoFastStart reports whether the reader started without a complete GOP before it.
func (r *Reader) NoFastStart() bool { return r.noFast }

// Close unregisters the reader.
func (r *Reader) Close() {
	if r.closed {
		return
	}
	r.closed = true
	r.h.mu.Lock()
	r.h.readers--
	r.h.mu.Unlock()
}

// Read returns the next chunk (at most BlockSize bytes from the ring after the inserted
// tables), waiting for data when there is none. buf must hold at least MinRead bytes. It returns
// the hub's close reason (errors.Is ErrClosed), ErrTooSlow, or the context's error when it would
// have to wait.
func (r *Reader) Read(ctx context.Context, buf []byte) (Chunk, error) {
	if len(buf) < MinRead {
		return Chunk{}, ErrSmallBuffer
	}
	h := r.h
	for {
		h.mu.RLock()
		if h.closed != nil {
			err := h.closed
			h.mu.RUnlock()
			return Chunk{}, err
		}
		notify := h.notify
		if r.pos < h.tail {
			if err := r.overtaken(); err != nil {
				h.mu.RUnlock()
				return Chunk{}, err
			}
		}
		var start *mark
		if r.waitKey {
			i := sort.Search(len(h.marks), func(i int) bool { return h.marks[i].pos >= max(r.pos, h.tail) })
			for ; i < len(h.marks) && h.marks[i].kinds&markKeyframe == 0; i++ {
			}
			if i == len(h.marks) || h.marks[i].pos >= h.ready {
				r.pos = max(r.pos, h.tail)
				h.mu.RUnlock()
				if err := wait(ctx, notify); err != nil {
					return Chunk{}, err
				}
				continue
			}
			r.pos, r.waitKey = h.marks[i].pos, false
			start = &h.marks[i]
		} else if !r.started {
			if i, ok := h.markAt(r.pos); ok && h.marks[i].kinds&markKeyframe != 0 {
				start = &h.marks[i]
			}
		}
		if r.pos >= h.ready {
			h.mu.RUnlock()
			if err := wait(ctx, notify); err != nil {
				return Chunk{}, err
			}
			continue
		}
		c := Chunk{Pos: r.pos, Start: !r.started, Gap: r.gap}
		if start != nil && start.tables != nil {
			c.Data = mpegts.StampTables(buf[:0], start.tables.Packets, func(pid uint16) (uint8, bool) {
				switch {
				case pid == mpegts.PATPID && start.patCC >= 0:
					return uint8(start.patCC & 0x0F), true
				case pid == start.tables.PMTPID && start.pmtCC >= 0:
					return uint8(start.pmtCC & 0x0F), true
				}
				return 0, false
			})
			c.Tables = len(c.Data)
		}
		end := h.ready
		section := h.firstSection
		if i, ok := h.markAt(r.pos); ok {
			m := &h.marks[i]
			section = m.section
			if m.kinds&markKeyframe != 0 {
				k := m.key
				c.Keyframe = &k
			}
			c.Discontinuity = m.kinds&markDiscontinuity != 0
			c.NewSection = m.kinds&markSection != 0 || (r.started && m.section != r.section)
			if i+1 < len(h.marks) {
				end = min(end, h.marks[i+1].pos)
			}
		} else {
			j := sort.Search(len(h.marks), func(i int) bool { return h.marks[i].pos > r.pos })
			if j > 0 {
				section = h.marks[j-1].section
			}
			if j < len(h.marks) {
				end = min(end, h.marks[j].pos)
			}
		}
		h.mu.RUnlock()
		room := int64(len(buf)-c.Tables) / mpegts.PacketSize * mpegts.PacketSize
		n := min(end-r.pos, room, BlockSize)
		data := buf[c.Tables : c.Tables+int(n)]
		ok, err := h.copyAt(r.pos, data)
		if err != nil {
			return Chunk{}, err
		}
		if !ok {
			continue // overwritten while copying: the next round finds the reader below the tail
		}
		c.Data = buf[:c.Tables+int(n)]
		c.Section = section
		r.section, r.started, r.gap = section, true, false
		r.pos += n
		return c, nil
	}
}

// overtaken handles a reader below the tail (under h.mu read lock): it continues at the next
// entry point with a gap, or ends with ErrTooSlow.
func (r *Reader) overtaken() error {
	now := time.Now()
	r.gapLog = append(r.gapLog, now)
	for len(r.gapLog) > 0 && now.Sub(r.gapLog[0]) > r.opts.GapWindow {
		r.gapLog = r.gapLog[1:]
	}
	r.h.addGap()
	r.gaps.Add(1)
	if r.opts.MaxGaps > 0 && len(r.gapLog) > r.opts.MaxGaps {
		return ErrTooSlow
	}
	r.waitKey, r.gap = true, r.started
	return nil
}

// markAt returns the index of the mark at pos (under mu).
func (h *Hub) markAt(pos int64) (int, bool) {
	i := sort.Search(len(h.marks), func(i int) bool { return h.marks[i].pos >= pos })
	return i, i < len(h.marks) && h.marks[i].pos == pos
}

func wait(ctx context.Context, notify <-chan struct{}) error {
	select {
	case <-notify:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
