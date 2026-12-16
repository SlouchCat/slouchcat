package compat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// fakeProc stands in for the ffmpeg conversion: the test hands it segments and TS output and
// ends it cleanly or with a crash.
type fakeProc struct {
	segs     chan transcode.LiveSegment
	tsR      *io.PipeReader
	tsW      *io.PipeWriter
	ended    chan struct{}
	endOnce  sync.Once
	mu       sync.Mutex
	closeErr error
	written  int
}

func newFakeProc() *fakeProc {
	r, w := io.Pipe()
	return &fakeProc{segs: make(chan transcode.LiveSegment), tsR: r, tsW: w, ended: make(chan struct{})}
}

func (p *fakeProc) Write(b []byte) (int, error) {
	select {
	case <-p.ended:
		return 0, errors.New("process ended")
	default:
	}
	p.mu.Lock()
	p.written += len(b)
	p.mu.Unlock()
	return len(b), nil
}

func (p *fakeProc) TS() io.Reader { return p.tsR }

func (p *fakeProc) Next() (transcode.LiveSegment, error) {
	select {
	case s := <-p.segs:
		return s, nil
	case <-p.ended:
		return transcode.LiveSegment{}, io.EOF
	}
}

func (p *fakeProc) finish(err error) {
	p.endOnce.Do(func() {
		p.mu.Lock()
		p.closeErr = err
		p.mu.Unlock()
		close(p.ended)
		_ = p.tsW.CloseWithError(io.EOF)
	})
}

// Close is the end of the input: the process flushes and ends cleanly.
func (p *fakeProc) Close() error {
	p.finish(nil)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closeErr
}

func (p *fakeProc) crash() { p.finish(errors.New("exit status 1")) }

func (p *fakeProc) segment(d time.Duration) {
	p.segs <- transcode.LiveSegment{Independent: true, Data: []byte("moof"), Duration: d}
}

// harness starts a conversion whose processes and inputs the test drives.
type harness struct {
	c      *Conversion
	procs  chan *fakeProc
	inputs chan *io.PipeWriter
	opened int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{procs: make(chan *fakeProc), inputs: make(chan *io.PipeWriter, 16)}
	h.c = New(func(context.Context) (Process, error) {
		p := newFakeProc()
		h.procs <- p
		return p, nil
	}, func(context.Context) (io.ReadCloser, error) {
		h.opened++
		r, w := io.Pipe()
		h.inputs <- w
		return r, nil
	}, nil)
	h.c.Start()
	t.Cleanup(h.c.Close)
	return h
}

// proc waits for the next process and gives it its init part.
func (h *harness) proc(t *testing.T) *fakeProc {
	t.Helper()
	p := <-h.procs
	<-h.inputs
	p.segs <- transcode.LiveSegment{Init: true, Data: []byte("init")}
	return p
}

func lines(t *testing.T, c *Conversion) string {
	t.Helper()
	b, err := c.Playlist()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWindowAndPlaylist(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.c.Playlist(); !errors.Is(err, ErrNotReady) {
			t.Fatalf("Playlist before a segment = %v", err)
		}
		p := h.proc(t)
		for range 8 {
			p.segment(480 * time.Millisecond)
		}
		synctest.Wait()
		select {
		case <-h.c.Ready():
		default:
			t.Fatal("not ready after segments")
		}
		want := "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:1\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MEDIA-SEQUENCE:2\n" +
			"#EXT-X-DISCONTINUITY-SEQUENCE:0\n#EXT-X-MAP:URI=\"init/0\"\n" +
			"#EXTINF:0.480,\nseg/2\n#EXTINF:0.480,\nseg/3\n#EXTINF:0.480,\nseg/4\n#EXTINF:0.480,\nseg/5\n#EXTINF:0.480,\nseg/6\n#EXTINF:0.480,\nseg/7\n"
		if got := lines(t, h.c); got != want {
			t.Errorf("playlist\n%s\nwant\n%s", got, want)
		}
		if _, ok := h.c.Segment(1); ok {
			t.Error("segment 1 outside the window is served")
		}
		if s, ok := h.c.Segment(7); !ok || s.Duration != 480*time.Millisecond || string(s.Data) != "moof" {
			t.Errorf("segment 7: %+v, %v", s, ok)
		}
		if b, ok := h.c.Init(0); !ok || string(b) != "init" {
			t.Errorf("init 0: %q, %v", b, ok)
		}
		if _, ok := h.c.Init(1); ok {
			t.Error("unknown generation served")
		}
		p.segment(2300 * time.Millisecond) // a long group of pictures raises the target duration
		synctest.Wait()
		if !strings.Contains(lines(t, h.c), "#EXT-X-TARGETDURATION:3\n") || h.c.TargetDuration() != 3*time.Second {
			t.Errorf("target duration %v", h.c.TargetDuration())
		}
		p.segs <- transcode.LiveSegment{Data: []byte("moof"), Duration: time.Second} // not independent
		synctest.Wait()
		if strings.Contains(lines(t, h.c), "INDEPENDENT") {
			t.Error("independent segments claimed with a segment without entry point")
		}
	})
}

// A new generation marks the seam and gets its own init part; the old init part goes when its
// last segment leaves the window. It is no crash.
func TestGenerations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		p := h.proc(t)
		for range 3 {
			p.segment(time.Second)
		}
		synctest.Wait()
		h.c.Restart()
		p2 := h.proc(t)
		p2.segment(time.Second)
		p2.segment(time.Second)
		synctest.Wait()
		got := lines(t, h.c)
		if !strings.Contains(got, "seg/2\n#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"init/1\"\n#EXTINF:1.000,\nseg/3\n") ||
			!strings.Contains(got, "#EXT-X-DISCONTINUITY-SEQUENCE:0\n") {
			t.Errorf("playlist after a new generation:\n%s", got)
		}
		for range 4 {
			p2.segment(time.Second)
		}
		synctest.Wait()
		got = lines(t, h.c)
		if strings.Contains(got, "DISCONTINUITY\n") || !strings.Contains(got, "#EXT-X-DISCONTINUITY-SEQUENCE:1\n#EXT-X-MAP:URI=\"init/1\"\n") ||
			!strings.Contains(got, "#EXT-X-MEDIA-SEQUENCE:3\n") {
			t.Errorf("playlist after the old generation left:\n%s", got)
		}
		if _, ok := h.c.Init(0); ok {
			t.Error("init part of a past generation still served")
		}
		if h.opened != 2 {
			t.Errorf("input opened %d times, want once per generation", h.opened)
		}
	})
}

// A crash restarts the process at most three times a minute; the fourth crash within the minute
// disturbs the conversion, and everything that asks gets ErrDisturbed.
func TestRestartLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		p := h.proc(t)
		p.segment(time.Second)
		for i := range MaxRestarts {
			time.Sleep(10 * time.Second)
			p.crash()
			p = h.proc(t)
			p.segment(time.Second)
			synctest.Wait()
			if err := h.c.Err(); err != nil {
				t.Fatalf("crash %d: %v", i+1, err)
			}
		}
		p.crash()
		<-h.c.Done()
		if err := h.c.Err(); !errors.Is(err, ErrDisturbed) {
			t.Fatalf("Err = %v, want disturbed", err)
		}
		if _, err := h.c.Playlist(); !errors.Is(err, ErrDisturbed) {
			t.Errorf("Playlist = %v", err)
		}
		if _, err := h.c.OpenTS(t.Context()); !errors.Is(err, ErrDisturbed) {
			t.Errorf("OpenTS = %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		p := h.proc(t)
		for range 8 { // crashes 21 s apart: never more than three in a minute
			p.segment(time.Second)
			synctest.Wait()
			time.Sleep(21 * time.Second)
			p.crash()
			p = h.proc(t)
		}
		if err := h.c.Err(); err != nil {
			t.Fatalf("Err = %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		for range MaxRestarts + 1 { // processes that end at once without a segment count as crashes
			p := h.proc(t)
			_ = p.Close()
		}
		<-h.c.Done()
		if err := h.c.Err(); !errors.Is(err, ErrDisturbed) {
			t.Fatalf("Err = %v, want disturbed", err)
		}
	})
}

// OpenTS hands out the TS output of the running process; the reader ends with ErrGeneration when
// the process ends, with ErrSlow when it falls behind, and with ErrClosed at the end.
func TestOpenTS(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		opened := make(chan io.ReadCloser, 1)
		go func() {
			r, err := h.c.OpenTS(t.Context())
			if err != nil {
				t.Error(err)
			}
			opened <- r
		}()
		synctest.Wait()
		if len(opened) != 0 {
			t.Fatal("OpenTS returned before a process ran")
		}
		p := h.proc(t)
		r := <-opened
		go func() { _, _ = p.tsW.Write([]byte("ts-bytes")) }()
		buf := make([]byte, 64)
		n, err := r.Read(buf)
		if err != nil || string(buf[:n]) != "ts-bytes" {
			t.Fatalf("Read = %q, %v", buf[:n], err)
		}
		p.segment(time.Second)
		synctest.Wait()
		h.c.Restart()
		if _, err := io.ReadAll(r); !errors.Is(err, ErrGeneration) {
			t.Errorf("reader after the generation = %v", err)
		}
		p = h.proc(t)
		slow, err := h.c.OpenTS(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for range tsQueue + 1 {
			if _, err := p.tsW.Write([]byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait() // the drain has handed on the last chunk
		if _, err := io.ReadAll(slow); !errors.Is(err, ErrSlow) {
			t.Errorf("slow reader = %v", err)
		}
		last, err := h.c.OpenTS(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		h.c.Close()
		if _, err := io.ReadAll(last); !errors.Is(err, ErrClosed) {
			t.Errorf("reader after Close = %v", err)
		}
		if _, err := h.c.OpenTS(t.Context()); !errors.Is(err, ErrClosed) {
			t.Errorf("OpenTS after Close = %v", err)
		}
	})
}

// The input reaches the process from the start; the process is closed when the input ends.
func TestFeedsInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var procs []*fakeProc
		var w *io.PipeWriter
		c := New(func(context.Context) (Process, error) {
			procs = append(procs, newFakeProc())
			return procs[len(procs)-1], nil
		},
			func(context.Context) (io.ReadCloser, error) {
				var r *io.PipeReader
				r, w = io.Pipe()
				return r, nil
			}, nil)
		c.Start()
		defer c.Close()
		synctest.Wait()
		p := procs[0]
		if _, err := w.Write(make([]byte, 3*188)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		p.mu.Lock()
		written := p.written
		p.mu.Unlock()
		if written != 3*188 {
			t.Errorf("process got %d bytes", written)
		}
		_ = w.Close()
		synctest.Wait()
		select {
		case <-p.ended:
		default:
			t.Error("process not closed after its input ended")
		}
	})
	if _, err := New(nil, func(context.Context) (io.ReadCloser, error) { return nil, errors.New("cold") }, nil).Playlist(); !errors.Is(err, ErrNotReady) {
		t.Errorf("Playlist of a conversion never started = %v", err)
	}
}

// The conversion of package transcode is the process of production.
var _ Process = (*transcode.LiveCompat)(nil)

// A reader opened after the TS output of the running process ended (its fMP4 still runs) waits
// for the next process instead of getting a reader that never ends.
func TestOpenTSAfterOutputEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		p := h.proc(t)
		_ = p.tsW.Close()
		synctest.Wait()
		opened := make(chan io.ReadCloser, 1)
		go func() {
			r, err := h.c.OpenTS(t.Context())
			if err != nil {
				t.Error(err)
			}
			opened <- r
		}()
		synctest.Wait()
		if len(opened) != 0 {
			t.Fatal("OpenTS returned a reader of a process whose output ended")
		}
		p.crash()
		p = h.proc(t)
		r := <-opened
		go func() { _, _ = p.tsW.Write([]byte("next")) }()
		buf := make([]byte, 16)
		if n, err := r.Read(buf); err != nil || string(buf[:n]) != "next" {
			t.Fatalf("Read = %q, %v", buf[:n], err)
		}
	})
}

// OnCrash gets the exit error of every crashed process once; a generation that ends cleanly is no
// crash and reports nothing.
func TestOnCrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &harness{procs: make(chan *fakeProc), inputs: make(chan *io.PipeWriter, 16)}
		h.c = New(func(context.Context) (Process, error) {
			p := newFakeProc()
			h.procs <- p
			return p, nil
		}, func(context.Context) (io.ReadCloser, error) {
			r, w := io.Pipe()
			h.inputs <- w
			return r, nil
		}, nil)
		var mu sync.Mutex
		var got []string
		h.c.OnCrash(func(err error) {
			mu.Lock()
			got = append(got, err.Error())
			mu.Unlock()
		})
		h.c.Start()
		t.Cleanup(h.c.Close)

		p := h.proc(t)
		p.segment(time.Second)
		synctest.Wait()
		_ = p.Close() // a clean end after a segment: a new generation, no crash
		p = h.proc(t)
		p.segment(time.Second)
		synctest.Wait()
		p.crash()
		p = h.proc(t)
		p.segment(time.Second)
		synctest.Wait()
		p.crash()
		_ = h.proc(t)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if strings.Join(got, ",") != "exit status 1,exit status 1" {
			t.Fatalf("OnCrash got %q, want two crashes", got)
		}
	})
}

// From follows the window for the tap of a pause: the oldest segment from n on, a channel that a
// new segment closes, and a number that left the window answers the oldest segment held.
func TestFrom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		_, ok, grew := h.c.From(0)
		if ok || grew == nil {
			t.Fatalf("From before a segment: %v %v", ok, grew)
		}
		p := h.proc(t)
		p.segment(time.Second)
		synctest.Wait()
		select {
		case <-grew:
		default:
			t.Fatal("the channel stayed open after a segment")
		}
		if s, ok, _ := h.c.From(0); !ok || s.N != 0 || s.Discontinuity() != 0 {
			t.Fatalf("From(0) = %+v %v", s, ok)
		}
		if _, ok, _ := h.c.From(1); ok {
			t.Fatal("From(1) before segment 1")
		}
		for range Window + 2 {
			p.segment(time.Second)
		}
		synctest.Wait()
		if s, ok, _ := h.c.From(1); !ok || s.N != 3 {
			t.Fatalf("From(1) after the window moved on = %+v %v, want segment 3", s, ok)
		}
	})
}

// TestInputEnded: an input that ended for good ends the conversion with ErrInputEnded at once:
// no process starts and no crash is counted.
func TestInputEnded(t *testing.T) {
	starts := 0
	c := New(func(context.Context) (Process, error) {
		starts++
		return newFakeProc(), nil
	}, func(context.Context) (io.ReadCloser, error) { return nil, ErrInputEnded }, nil)
	c.Start()
	<-c.Done()
	if err := c.Err(); !errors.Is(err, ErrInputEnded) || starts != 0 {
		t.Fatalf("ended with %v after %d starts", err, starts)
	}
	if _, err := c.OpenTS(t.Context()); !errors.Is(err, ErrInputEnded) {
		t.Fatalf("OpenTS: %v", err)
	}
}

// earlyEndProc is a process that fails when its input ends, as ffmpeg does before its first
// sound frame (exit status 234).
type earlyEndProc struct{ *fakeProc }

func (p earlyEndProc) Close() error {
	p.finish(errors.New("exit status 234"))
	return p.fakeProc.Close()
}

// TestNewGenerationIsNoCrash (5.5): an input that ends with ErrNewGeneration restarts the process
// without counting a crash, also when the process had no segment yet and failed at the early end;
// any other end of the input before the first segment is a crash.
func TestNewGenerationIsNoCrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		procs, inputs := make(chan earlyEndProc), make(chan *io.PipeWriter, 16)
		c := New(func(context.Context) (Process, error) {
			p := earlyEndProc{newFakeProc()}
			procs <- p
			return p, nil
		}, func(context.Context) (io.ReadCloser, error) {
			r, w := io.Pipe()
			inputs <- w
			return r, nil
		}, nil)
		var mu sync.Mutex
		crashes := 0
		c.OnCrash(func(error) { mu.Lock(); crashes++; mu.Unlock() })
		c.Start()
		t.Cleanup(c.Close)
		for i := range MaxRestarts + 2 {
			select {
			case <-procs:
			case <-c.Done():
				t.Fatalf("the conversion ended after %d new generations: %v", i, c.Err())
			}
			w := <-inputs
			_ = w.CloseWithError(fmt.Errorf("%w: the channel's stream jumped", ErrNewGeneration))
		}
		<-procs
		w := <-inputs
		synctest.Wait()
		mu.Lock()
		got := crashes
		mu.Unlock()
		if got != 0 || c.Err() != nil {
			t.Fatalf("after %d new generations: %d crashes, %v", MaxRestarts+2, got, c.Err())
		}
		_ = w.CloseWithError(errors.New("the input broke"))
		<-procs
		<-inputs
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if crashes != 1 {
			t.Fatalf("an input that broke before the first segment: %d crashes, want 1", crashes)
		}
	})
}
