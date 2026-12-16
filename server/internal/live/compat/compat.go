// Package compat runs the form «Kompatibel» of one live TV channel (concept 31 section 5.5): one
// conversion process per channel, fed from the channel's ring from its oldest entry point, whose
// MPEG-TS with AAC goes to a second reception of package live (OpenTS) and whose fMP4 segments
// form the HLS window of the browser: the init part of each generation, the last six segments and
// the playlist with an EXT-X-DISCONTINUITY per generation. A new generation (Restart, or the input
// ending cleanly) is no crash; a crash restarts the process at most three times a minute, after
// that the conversion is disturbed («Wandlung gestört»). The package keeps everything in memory,
// has no database access and does not log; package live starts, feeds and ends it.
package compat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// Limits of the conversion (section 5.5).
const (
	// Window is the number of segments the playlist names.
	Window = 6
	// MaxRestarts is how many crashes a minute are restarted; the next one disturbs.
	MaxRestarts = 3
	// tsQueue is how many chunks of TS output wait for the reader of OpenTS; a reader that falls
	// further behind is ended like a slow viewer (section 5.4).
	tsQueue = 64
	// chunk is the size of one read of the input and of the TS output.
	chunk = 64 << 10
)

// Errors of the conversion.
var (
	// ErrDisturbed: the process crashed more than MaxRestarts times within a minute
	// (model.LiveProblemConversionFailed).
	ErrDisturbed = errors.New("live conversion disturbed")
	// ErrClosed: the conversion was ended.
	ErrClosed = errors.New("live conversion closed")
	// ErrNotReady: no segment yet.
	ErrNotReady = errors.New("live conversion has no segment yet")
	// ErrSlow: the reader of OpenTS fell behind.
	ErrSlow = errors.New("live conversion reader too slow")
	// ErrGeneration: the process of this TS output ended (new generation or crash); open again.
	ErrGeneration = errors.New("live conversion generation ended")
	// ErrInputEnded: the channel no longer receives (Input returns it). The conversion ends with
	// it as its reason; it is no crash and starts no process.
	ErrInputEnded = errors.New("live conversion input ended")
	// ErrNewGeneration: the channel started a new generation (5.7; the input's Read returns it).
	// The process ends and the next one starts; it is no crash, however the process ended.
	ErrNewGeneration = errors.New("live conversion input started a new generation")
)

// Process is one running conversion process: transcode.LiveCompat in production.
type Process interface {
	Write(p []byte) (int, error)
	TS() io.Reader
	Next() (transcode.LiveSegment, error)
	Close() error
}

// Starter starts a process; ctx ends it.
type Starter func(ctx context.Context) (Process, error)

// Input opens the channel's stream from the oldest entry point of its ring; it fails with
// ErrInputEnded when the channel no longer receives. Closing the stream must end a Read that waits.
type Input func(ctx context.Context) (io.ReadCloser, error)

// Segment is a segment of the window.
type Segment struct {
	N        int64 // number, rising across generations from 0
	Gen      int   // generation of its init part
	Data     []byte
	Duration time.Duration

	disc        int64 // discontinuity number
	independent bool
}

// Discontinuity is the discontinuity number of the segment, as the playlist counts it
// (EXT-X-DISCONTINUITY-SEQUENCE): the pause store of package live numbers on with it.
func (s Segment) Discontinuity() int64 { return s.disc }

// Conversion is the form «Kompatibel» of one channel.
type Conversion struct {
	start Starter
	input Input
	now   func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	ready  chan struct{}

	mu        sync.Mutex
	err       error // ErrDisturbed or ErrClosed once ended
	gen       int   // generation of the running process, -1 before the first
	inits     map[int][]byte
	window    []Segment
	next      int64 // number of the next segment
	disc      int64 // discontinuity number of the next generation's segments
	target    int   // EXT-X-TARGETDURATION, the longest segment so far, rounded up
	crashes   []time.Time
	restart   bool          // Restart was asked for the running process
	in        io.ReadCloser // input of the running process
	tsOpen    bool          // the TS output of the running process is still read (drain runs)
	subs      map[*tsReader]struct{}
	readyOnce sync.Once
	procUp    chan struct{} // closed and replaced whenever a process starts or the conversion ends
	grew      chan struct{} // closed and replaced whenever a segment enters the window (From)
	// onCrash, if not nil, gets the exit error of every process that crashed (OnCrash).
	onCrash func(error)
	// onNewGeneration, if not nil, gets the input's error of every restart after a new generation
	// (OnNewGeneration); newGen is that error of the generation that just ended.
	onNewGeneration func(error)
	newGen          error
}

// New returns the conversion of one channel; Start runs it. now is the clock of the restart limit
// (time.Now when nil).
func New(start Starter, input Input, now func() time.Time) *Conversion {
	if now == nil {
		now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Conversion{start: start, input: input, now: now, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), ready: make(chan struct{}), gen: -1, inits: map[int][]byte{}, target: 1,
		subs: map[*tsReader]struct{}{}, procUp: make(chan struct{}), grew: make(chan struct{})}
}

// Start runs the conversion in its goroutine.
func (c *Conversion) Start() { go c.run() }

// OnCrash sets f to get the exit error of every process that crashed, once per crash: the exit
// status with the tail of its error output (transcode.LiveCompat.Close). This package does not log;
// package live logs it through the scrubber of the source. Call it before Start.
func (c *Conversion) OnCrash(f func(error)) { c.onCrash = f }

// OnNewGeneration sets f to get the input's error (wrapping ErrNewGeneration) whenever the process
// restarts because the channel started a new generation. Call it before Start.
func (c *Conversion) OnNewGeneration(f func(error)) { c.onNewGeneration = f }

// Ready is closed when the first segment is in the window.
func (c *Conversion) Ready() <-chan struct{} { return c.ready }

// Done is closed when the conversion ended; Err then says why.
func (c *Conversion) Done() <-chan struct{} { return c.done }

// Err is ErrDisturbed, ErrInputEnded or ErrClosed after the end, nil while it runs.
func (c *Conversion) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the conversion and its process; readers of OpenTS end with ErrClosed.
func (c *Conversion) Close() {
	c.end(ErrClosed)
	<-c.done
}

// Restart starts a new generation (section 5.7: the ring of the channel began anew): the running
// process ends after its input, the next one starts from the ring's oldest entry point and the
// playlist marks the seam. It is not counted as a crash.
func (c *Conversion) Restart() {
	c.mu.Lock()
	in := c.in
	if in != nil {
		c.restart = true
	}
	c.mu.Unlock()
	if in != nil {
		_ = in.Close()
	}
}

// end records the reason of the end, once, and stops the process.
func (c *Conversion) end(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
		close(c.procUp)
	}
	c.mu.Unlock()
	c.cancel()
}

func (c *Conversion) run() {
	defer close(c.done)
	defer c.closeSubs()
	for c.ctx.Err() == nil {
		clean, segments, exitErr := c.generation()
		if c.ctx.Err() != nil {
			return
		}
		c.mu.Lock()
		asked, newGen := c.restart, c.newGen
		c.restart, c.newGen = false, nil
		c.mu.Unlock()
		if newGen != nil && c.onNewGeneration != nil {
			c.onNewGeneration(newGen)
		}
		if asked || clean && segments > 0 {
			continue
		}
		if exitErr != nil && c.onCrash != nil {
			c.onCrash(exitErr)
		}
		if !c.countCrash() {
			c.end(ErrDisturbed)
			return
		}
	}
}

// countCrash records a crash (or a generation that ended without a segment) and reports whether
// a restart is still allowed this minute.
func (c *Conversion) countCrash() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.crashes = slices.DeleteFunc(c.crashes, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	c.crashes = append(c.crashes, now)
	return len(c.crashes) <= MaxRestarts
}

// generation runs one process until it ends; clean is false for a crash, segments the number of
// segments it produced, exitErr the error the process ended with (nil after a clean end).
func (c *Conversion) generation() (clean bool, segments int, exitErr error) {
	in, err := c.input(c.ctx)
	if err != nil {
		if errors.Is(err, ErrInputEnded) {
			c.end(ErrInputEnded) // run returns: the conversion ends with its input
		}
		return false, 0, nil
	}
	proc, err := c.start(c.ctx)
	if err != nil {
		_ = in.Close()
		return false, 0, nil
	}
	c.mu.Lock()
	if c.err != nil { // ended while the process started
		c.mu.Unlock()
		_ = in.Close()
		_ = proc.Close()
		return false, 0, nil
	}
	c.gen++
	gen := c.gen
	c.in = in
	c.tsOpen = true
	up := c.procUp
	c.procUp = make(chan struct{})
	c.mu.Unlock()
	close(up)

	stop := context.AfterFunc(c.ctx, func() { _ = in.Close() }) // the end of the input ends the process
	defer stop()
	var wg sync.WaitGroup
	var inErr error
	wg.Go(func() { inErr = feed(in, proc) })
	wg.Go(func() { c.drain(proc.TS(), gen) })
	first := true
	var nextErr error
	for {
		s, err := proc.Next()
		if err != nil {
			nextErr = err
			break
		}
		if s.Init {
			c.mu.Lock()
			c.inits[gen] = s.Data
			c.mu.Unlock()
			continue
		}
		c.add(s, gen, first)
		first = false
		segments++
	}
	_ = in.Close()
	closeErr := proc.Close()
	wg.Wait()
	c.mu.Lock()
	c.in = nil
	if errors.Is(inErr, ErrNewGeneration) {
		// Also a process that had not written its first segment yet, or that ends with an error
		// because its input stopped early (ffmpeg before the first sound frame), is no crash.
		c.restart, c.newGen = true, inErr
	}
	c.mu.Unlock()
	return errors.Is(nextErr, io.EOF) && closeErr == nil, segments, closeErr
}

// feed copies the input into the process until either ends, then closes the process's input. It
// returns the input's error (nil when the process ended first).
func feed(in io.Reader, proc Process) error {
	buf := make([]byte, chunk)
	var rerr error
	for {
		n, err := in.Read(buf)
		if n > 0 {
			if _, werr := proc.Write(buf[:n]); werr != nil {
				break
			}
		}
		if err != nil {
			rerr = err
			break
		}
	}
	_ = proc.Close()
	return rerr
}

// add appends a segment of generation gen to the window; the first segment of a generation after
// segments of an earlier one opens a new discontinuity.
func (c *Conversion) add(s transcode.LiveSegment, gen int, first bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if first && c.next > 0 && c.lastGen() != gen {
		c.disc++
	}
	c.window = append(c.window, Segment{N: c.next, Gen: gen, Data: s.Data, Duration: s.Duration, disc: c.disc, independent: s.Independent})
	c.next++
	if over := len(c.window) - Window; over > 0 {
		c.window = slices.Delete(c.window, 0, over)
	}
	c.target = max(c.target, int(math.Ceil(s.Duration.Seconds())))
	close(c.grew)
	c.grew = make(chan struct{})
	for g := range c.inits {
		if g != c.gen && !slices.ContainsFunc(c.window, func(w Segment) bool { return w.Gen == g }) {
			delete(c.inits, g)
		}
	}
	c.readyOnce.Do(func() { close(c.ready) })
}

func (c *Conversion) lastGen() int {
	if len(c.window) == 0 {
		return -1
	}
	return c.window[len(c.window)-1].Gen
}

// Init returns the init part of generation gen while it is the running one or a segment of the
// window refers to it.
func (c *Conversion) Init(gen int) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.inits[gen]
	return b, ok
}

// Segment returns segment n while it is in the window.
func (c *Conversion) Segment(n int64) (Segment, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.window, func(s Segment) bool { return s.N == n })
	if i < 0 {
		return Segment{}, false
	}
	return c.window[i], true
}

// From returns the oldest segment of the window numbered n or later (the tap of a pause in
// package live follows the window with it); otherwise false and a channel that is closed when the
// next segment enters the window. The end of the conversion closes no channel: wait on Done too.
func (c *Conversion) From(n int64) (Segment, bool, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.window {
		if s.N >= n {
			return s, true, nil
		}
	}
	return Segment{}, false, c.grew
}

// TargetDuration is the EXT-X-TARGETDURATION of the playlist; package live derives the viewer
// rule of the browser from it (three target durations, section 5.8).
func (c *Conversion) TargetDuration() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Duration(c.target) * time.Second
}

// Playlist returns the live playlist of the window: segment URIs seg/<n>, init parts init/<gen>
// relative to the playlist (contract getLiveHlsPlaylist). ErrNotReady before the first segment,
// the reason of the end after it.
func (c *Conversion) Playlist() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	if len(c.window) == 0 {
		return nil, ErrNotReady
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n")
	b.WriteString("#EXT-X-TARGETDURATION:" + strconv.Itoa(c.target) + "\n")
	if !slices.ContainsFunc(c.window, func(s Segment) bool { return !s.independent }) {
		b.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	}
	first := c.window[0]
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:" + strconv.FormatInt(first.N, 10) + "\n")
	b.WriteString("#EXT-X-DISCONTINUITY-SEQUENCE:" + strconv.FormatInt(first.disc, 10) + "\n")
	for i, s := range c.window {
		if i > 0 && s.disc != c.window[i-1].disc {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if i == 0 || s.Gen != c.window[i-1].Gen {
			b.WriteString(`#EXT-X-MAP:URI="init/` + strconv.Itoa(s.Gen) + "\"\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\nseg/%d\n", s.Duration.Seconds(), s.N)
	}
	return []byte(b.String()), nil
}

// OpenTS returns the MPEG-TS with AAC of the running process, for the second reception of
// package live; it waits for a process when none runs. The reader ends with ErrGeneration when
// the process ends (the reception opens again), ErrSlow when it falls behind, and with the reason
// of the end of the conversion.
func (c *Conversion) OpenTS(ctx context.Context) (io.ReadCloser, error) {
	for {
		c.mu.Lock()
		err, running, up := c.err, c.in != nil && c.tsOpen, c.procUp
		if err == nil && running {
			r := &tsReader{c: c, gen: c.gen, data: make(chan []byte, tsQueue), end: make(chan struct{})}
			c.subs[r] = struct{}{}
			c.mu.Unlock()
			return r, nil
		}
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
		select {
		case <-up:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// drain reads the TS output of the process of generation gen to its end (ffmpeg must never block
// on it) and hands each chunk to the readers of that generation.
func (c *Conversion) drain(ts io.Reader, gen int) {
	buf := make([]byte, chunk)
	for {
		n, err := ts.Read(buf)
		if n > 0 {
			b := append([]byte(nil), buf[:n]...)
			c.mu.Lock()
			for r := range c.subs {
				if r.gen != gen {
					continue
				}
				select {
				case r.data <- b:
				default:
					r.finish(ErrSlow)
					delete(c.subs, r)
				}
			}
			c.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	c.mu.Lock()
	if gen == c.gen {
		c.tsOpen = false // a reader opened from now on waits for the next process
	}
	reason := ErrGeneration
	if c.err != nil {
		reason = c.err
	}
	for r := range c.subs {
		if r.gen == gen {
			r.finish(reason)
			delete(c.subs, r)
		}
	}
	c.mu.Unlock()
}

// closeSubs ends every reader with the reason of the end of the conversion.
func (c *Conversion) closeSubs() {
	c.mu.Lock()
	defer c.mu.Unlock()
	reason := c.err
	if reason == nil {
		reason = ErrClosed
	}
	for r := range c.subs {
		r.finish(reason)
		delete(c.subs, r)
	}
}

// tsReader is one reader of OpenTS.
type tsReader struct {
	c    *Conversion
	gen  int
	data chan []byte
	end  chan struct{}
	err  error // written under c.mu before end closes
	rest []byte
	once sync.Once
}

// finish ends the reader with err; the caller holds c.mu.
func (r *tsReader) finish(err error) {
	r.once.Do(func() {
		r.err = err
		close(r.end)
	})
}

func (r *tsReader) Read(p []byte) (int, error) {
	for len(r.rest) == 0 {
		select {
		case b := <-r.data:
			r.rest = b
		case <-r.end:
			select {
			case b := <-r.data: // chunks queued before the end come first
				r.rest = b
			default:
				r.c.mu.Lock()
				err := r.err
				r.c.mu.Unlock()
				return 0, err
			}
		}
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

// Close unregisters the reader.
func (r *tsReader) Close() error {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	r.finish(ErrClosed)
	delete(r.c.subs, r)
	return nil
}
