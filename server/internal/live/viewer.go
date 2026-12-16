package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// Bounds and deadlines of a viewer (build plan D.2).
const (
	// copyChunk is the buffer a fetch copies through, the only per-viewer memory.
	copyChunk = 64 << 10
	// feedPipe is what the pipe to ffmpeg holds without ffmpeg reading (the Linux default of a
	// pipe): an input that handed on more and reads at the newest packet has a running ffmpeg.
	feedPipe = 64 << 10
	// writeDeadline is the deadline of every write to the device: whoever takes nothing for this
	// long has fallen out of the ring anyway (5.4).
	writeDeadline = ringSpan
	// keepAliveEvery: during silence each viewer gets one stuffing packet per interval, so neither
	// the device's nor a reverse proxy's read deadline runs out while the server reconnects (5.4).
	keepAliveEvery = time.Second
	// coldStartWait bounds the wait of a new viewer for a start point.
	coldStartWait = 10 * time.Second
	// startWaitMax bounds the wait of a new viewer for a start point when its reception first waits
	// for the lock time of its login (startWait): 1 s under the read deadline of the devices (15 s,
	// 5.7), so the answer reaches the device before it gives up. The browser waits 25 s for its
	// playlist, of which the first segment may take coldStartWait: the same 15 s are left.
	startWaitMax = 14 * time.Second
	// lockStartHTTP is the longest cold start of an HTTP source after its connection opened (6.2:
	// 0.8 to 2.5 s). A lock time that leaves less than this within startWaitMax is answered at once
	// with «Empfangsplätze belegt»: a connection that opened only for the device to give up would
	// start the lock anew.
	lockStartHTTP = 2500 * time.Millisecond
)

// Errors that end a viewer.
var (
	// errGeneration: the stream started a new generation; the fetch ends cleanly and the device
	// fetches again (5.7).
	errGeneration = errors.New("live: the stream started a new generation")
	// errOverrun: the ring overtook the viewer's read pointer (a slow viewer, 5.4).
	errOverrun = errors.New("live: the viewer fell out of the ring")
	// errNoSignal: no start point within coldStartWait.
	errNoSignal = errors.New("live: no start point in time")
	// errNoDeadline: the response writer cannot take a write deadline, so a hanging device could
	// hold the fetch for ever; the fetch is refused rather than served without one.
	errNoDeadline = errors.New("live: the response writer has no write deadline")
)

var copyPool = sync.Pool{New: func() any { return new([copyChunk]byte) }}

// viewer is one fetch of a channel: a read pointer into the ring of its reception. It has no
// goroutine and no buffer of its own; the goroutine of the HTTP request reads through it. A
// viewer is used by one goroutine.
type viewer struct {
	r        *ring
	gen      uint64
	pos      uint64
	started  bool
	tables   bool // the table prefix was sent
	timer    *time.Timer
	closed   bool
	byServer bool // the server ended the fetch (generation, overrun): the device comes back at once
	oldest   bool // start at the oldest access point (the input of a conversion, 5.5), not the youngest
	// feedPos is the read pointer of an input of a conversion, for the ring's trimming (ring.feeds).
	feedPos atomic.Uint64
	// feedDone ends the input's hold (ring.feeds): it reached the newest packet or ended.
	feedDone atomic.Bool
	// fed counts the bytes of an input handed on by earlier reads (feedPipe).
	fed     uint64
	release func(byServer bool)
	// wait bounds the first waitStart instead of coldStartWait when it is not 0 (startWait: the
	// lock time of the login comes on top).
	wait time.Duration
}

// waitStart waits until the ring holds a start point, at most coldStartWait (or wait). Until then
// the viewer follows new generations. It returns errNoSignal when the time runs out, the
// reception's error when it ended.
func (v *viewer) waitStart(ctx context.Context) error {
	if v.started {
		return nil
	}
	budget := coldStartWait
	if v.wait > 0 {
		budget = v.wait
	}
	t := time.NewTimer(budget)
	defer t.Stop()
	// The input of a conversion takes its start point and joins the ring's feeds in one write
	// lock, so the ring trims nothing in between.
	lock, unlock := v.r.mu.RLock, v.r.mu.RUnlock
	if v.oldest {
		lock, unlock = v.r.mu.Lock, v.r.mu.Unlock
	}
	for {
		lock()
		if v.r.ended {
			err := v.r.err
			unlock()
			return err
		}
		v.gen = v.r.gen
		start := v.r.startLocked
		if v.oldest {
			start = v.r.feedStartLocked
		}
		if sp, ok := start(); ok {
			v.pos, v.started = sp, true
			if v.oldest {
				v.feedPos.Store(sp)
				if v.r.feeds == nil {
					v.r.feeds = map[*viewer]feedHold{}
				}
				v.r.feeds[v] = feedHold{gen: v.r.gen, since: time.Now()}
			}
		}
		ch := v.r.changed
		unlock()
		if v.started {
			return nil
		}
		select {
		case <-ch:
		case <-t.C:
			return errNoSignal
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// read copies the next data into p, which must hold at least copyChunk bytes: first the tables,
// then whole packets from the read pointer. Without data for keepAliveEvery it returns one stuffing
// packet with data false. It returns errGeneration, errOverrun, the reception's error or the
// context's error when the fetch must end.
func (v *viewer) read(ctx context.Context, p []byte) (n int, data bool, err error) {
	if len(p) < copyChunk {
		return 0, false, fmt.Errorf("live: read buffer of %d bytes, want %d", len(p), copyChunk)
	}
	if err := v.waitStart(ctx); err != nil {
		return 0, false, err
	}
	if v.timer == nil {
		v.timer = time.NewTimer(keepAliveEvery)
	}
	for {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		v.r.mu.RLock()
		switch {
		case v.r.ended:
			err = v.r.err
		case v.r.gen != v.gen:
			err = errGeneration
		case v.pos < v.r.tail:
			err = errOverrun
		}
		if err != nil {
			v.r.mu.RUnlock()
			v.byServer = errors.Is(err, errGeneration) || errors.Is(err, errOverrun)
			v.feedDone.Store(true)
			return 0, false, err
		}
		if v.oldest && v.fed > feedPipe && v.pos == v.r.head {
			// More was handed on than the pipe holds, so ffmpeg reads, and it has caught up: the
			// span trims as for any viewer.
			v.feedDone.Store(true)
		}
		if !v.tables {
			n = copy(p, v.r.tables)
			v.tables = true
		}
		k, next := v.r.copyLocked(p[n:], v.pos)
		v.pos = next
		if v.oldest {
			v.feedPos.Store(next)
		}
		n += k
		ch := v.r.changed
		v.r.mu.RUnlock()
		if n > 0 {
			v.timer.Reset(keepAliveEvery)
			v.fed += uint64(n) //nolint:gosec // G115: n is at most len(p)
			return n, true, nil
		}
		select {
		case <-ch:
		case <-v.timer.C:
			v.timer.Reset(keepAliveEvery)
			null := ts.NullPacket()
			return copy(p, null[:]), false, nil
		case <-ctx.Done():
			return 0, false, ctx.Err()
		}
	}
}

// serve copies the viewer to w until it ends: every write has writeDeadline (a device that takes
// nothing is cut off after it) and is flushed at once. onData, if not nil, gets the bytes of
// channel data written (keep-alives excluded). serve returns why it ended.
func (v *viewer) serve(ctx context.Context, w http.ResponseWriter, onData func(n int)) error {
	rc := http.NewResponseController(w)
	buf := copyPool.Get().(*[copyChunk]byte) //nolint:forcetypeassert // the pool holds only buffers
	defer copyPool.Put(buf)
	for {
		n, data, err := v.read(ctx, buf[:])
		if err != nil {
			return err
		}
		if err := sendTo(rc, w, buf[:n]); err != nil {
			return err
		}
		if data && onData != nil {
			onData(n)
		}
	}
}

// close ends the viewer and detaches it from its reception. It is safe to call twice.
func (v *viewer) close() {
	if v.closed {
		return
	}
	v.closed = true
	if v.oldest && v.started {
		v.r.mu.Lock()
		delete(v.r.feeds, v)
		v.r.mu.Unlock()
	}
	if v.timer != nil {
		v.timer.Stop()
	}
	if v.release != nil {
		v.release(v.byServer)
	}
}
