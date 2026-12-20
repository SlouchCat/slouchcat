package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// manyRecording is a recording of n segments of 4 s, each an entry point with the tables and the
// picture's PES; pts gives the picture's PTS of segment k (< 0: the PES carries none).
func manyRecording(n int, pts func(k int) int64) (Probe, []RecordingSegment, []byte) {
	pr := recordingProbe()
	pr.Streams[0].PID, pr.Streams[1].PID = videoPID, audioPID
	var data []byte
	segs := make([]RecordingSegment, 0, n)
	for k := range n {
		off := int64(len(data))
		data = append(data, start(-1, pts(k), -1)...)
		segs = append(segs, RecordingSegment{Offset: off, End: int64(len(data)), At: time.Duration(k) * 4 * time.Second, Duration: 4 * time.Second})
	}
	return pr, segs, data
}

// evenPTS is the picture of segment k at 10 s + 4 s * k.
func evenPTS(k int) int64 { return 10*ptsHz + int64(k)*4*ptsHz }

// TestRecordingPreparationOpensOnce (N-1 of the review): the preparation of a run opens the
// recording once, for its anchor, the section's anchor and every boundary, whatever the number of
// boundaries; the run's bytes come from the same reader.
func TestRecordingPreparationOpensOnce(t *testing.T) {
	pr, segs, data := manyRecording(60, evenPTS)
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 20} { // 20: the section's anchor is read too
		var open, opens, upTo atomic.Int64
		feed := countingFeed(data, &open)
		s := &Session{rec: &recordingInput{feed: func(ctx context.Context, off, n int64) (FeedReader, error) {
			opens.Add(1)
			upTo.Store(off + n)
			return feed(ctx, off, n)
		}}}
		in, err := s.prepareRun(context.Background(), p, i, len(segs), 0, sectionAnchor{}, false, map[int]cutPoint{})
		if err != nil {
			t.Fatalf("from %d: %v", i, err)
		}
		if n := opens.Load(); n != 1 {
			t.Errorf("from %d: the recording was opened %d times for %d boundaries, want 1", i, n, len(segs)-i-1)
		}
		if upTo.Load() != segs[len(segs)-1].End {
			t.Errorf("from %d: the feed reaches byte %d, want the indexed end %d", i, upTo.Load(), segs[len(segs)-1].End)
		}
		if in.stop != len(segs) || len(in.cuts) != len(segs)-i-1 || len(in.read) != len(segs)-i-1 {
			t.Errorf("from %d: stop %d, %d cuts, %d read", i, in.stop, len(in.cuts), len(in.read))
		}
		if i != 0 && (!in.sectionAt || in.sec.pts != evenPTS(0)) {
			t.Errorf("from %d: section's anchor %+v read %v", i, in.sec, in.sectionAt)
		}
		rest, err := io.ReadAll(io.MultiReader(bytes.NewReader(in.head), in.rest))
		if err != nil || !bytes.Equal(rest, data[segs[i].Offset:]) {
			t.Errorf("from %d: the run's bytes differ (%d bytes, %v)", i, len(rest), err)
		}
		in.close()
		if open.Load() != 0 {
			t.Errorf("from %d: the reader is still open", i)
		}
	}
}

// TestRecordingBoundaryWithoutPTS (N-2 of the review): a boundary whose picture carries no PTS
// takes the index's distance to the last boundary with a read one, for this run only; the run
// goes on beyond it, its cuts rise strictly. A time that jumps more than sectionDrift still ends
// the run before the boundary.
func TestRecordingBoundaryWithoutPTS(t *testing.T) {
	const late = 300 * ptsHz / 1000 // the picture of segment 3 lies 300 ms after the index's time
	for _, c := range []struct {
		name  string
		pts   func(k int) int64
		stop  int
		cuts  []time.Duration
		reads int
	}{
		{"no PTS at 2", func(k int) int64 {
			switch k {
			case 2:
				return -1
			case 3:
				return evenPTS(k) + late
			}
			return evenPTS(k)
		}, 6, []time.Duration{4 * time.Second, 8 * time.Second, 12300 * time.Millisecond, 16 * time.Second, 20 * time.Second}, 4},
		{"jump at 3", func(k int) int64 {
			if k >= 3 {
				return evenPTS(k) + 5*ptsHz
			}
			return evenPTS(k)
		}, 3, []time.Duration{4 * time.Second, 8 * time.Second}, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			pr, segs, data := manyRecording(6, c.pts)
			p, err := NewRecordingPlan(pr, remuxTarget, segs)
			if err != nil {
				t.Fatal(err)
			}
			var open atomic.Int64
			s := &Session{rec: &recordingInput{feed: countingFeed(data, &open)}}
			in, err := s.prepareRun(context.Background(), p, 0, len(segs), 0, sectionAnchor{}, false, map[int]cutPoint{})
			if err != nil {
				t.Fatal(err)
			}
			defer in.close()
			if in.stop != c.stop || !slices.Equal(in.cuts, c.cuts) {
				t.Errorf("stop %d, cuts %v; want %d, %v", in.stop, in.cuts, c.stop, c.cuts)
			}
			for k := 1; k < len(in.cuts); k++ {
				if in.cuts[k] <= in.cuts[k-1] {
					t.Errorf("cuts do not rise: %v", in.cuts)
				}
			}
			if len(in.read) != c.reads {
				t.Errorf("%d boundary times kept, want %d: %v", len(in.read), c.reads, in.read)
			}
			if _, kept := in.read[2]; kept && c.stop == 6 {
				t.Error("the time of a boundary without a PTS was kept")
			}
		})
	}
}

// TestCutTimeStopsAtAPictureWithoutTime: cutTime ends at the first piece when the picture's PES
// carries no PTS, instead of reading on up to anchorBytes.
func TestCutTimeStopsAtAPictureWithoutTime(t *testing.T) {
	data := append(start(-1, -1, -1), make([]byte, anchorBytes)...)
	r := &readCounter{r: bytes.NewReader(data)}
	if _, err := cutTime(r, 0, int64(len(data))); !errors.Is(err, errNoAnchor) {
		t.Fatalf("got %v, want errNoAnchor", err)
	}
	if r.n != 1 {
		t.Errorf("%d reads, want 1", r.n)
	}
	// Without a picture at all it reads on up to anchorBytes.
	r = &readCounter{r: bytes.NewReader(make([]byte, 2*anchorBytes))}
	if _, err := cutTime(r, 0, 2*anchorBytes); !errors.Is(err, errNoAnchor) {
		t.Fatalf("got %v, want errNoAnchor", err)
	}
	if r.n != anchorBytes/cutChunk {
		t.Errorf("%d reads, want %d", r.n, anchorBytes/cutChunk)
	}
}

type readCounter struct {
	r *bytes.Reader
	n int
}

func (c *readCounter) ReadAt(b []byte, off int64) (int, error) {
	c.n++
	return c.r.ReadAt(b, off)
}

// pathFailReader fails with a store's error that names the recording's path: at once, or from
// byte after on.
type pathFailReader struct {
	*bytes.Reader
	after int64
	once  sync.Once
	open  *atomic.Int64
}

var errSecretPath = &fs.PathError{Op: "read", Path: "/geheim/x.ts", Err: syscall.EIO}

func (r *pathFailReader) Read(b []byte) (int, error) {
	off, _ := r.Seek(0, io.SeekCurrent)
	return r.ReadAt(b, off)
}

func (r *pathFailReader) ReadAt(b []byte, off int64) (int, error) {
	if off+int64(len(b)) > r.after {
		n, _ := r.Reader.ReadAt(b[:max(0, r.after-off)], off)
		return n, errSecretPath
	}
	return r.Reader.ReadAt(b, off)
}

func (r *pathFailReader) Close() error {
	r.once.Do(func() { r.open.Add(-1) })
	return nil
}

// syncBuffer is a buffer the log writes into from several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestRecordingRunLogsNoPath (N-1 of the review, rule 10): an error of the store's reader carries
// the recording's path; neither the log nor the error of the segment names it, only the class:
// when the feed does not open, when the bytes ahead are not read, and when the bytes fail in the
// middle of the run.
func TestRecordingRunLogsNoPath(t *testing.T) {
	pr, segs, data := manyRecording(3, evenPTS)
	// Segment 0 is longer than what is read ahead: its tail reaches ffmpeg in the middle of the run.
	pad := int64(2 * anchorBytes)
	data = append(append(append([]byte{}, data[:segs[0].End]...), make([]byte, pad)...), data[segs[0].End:]...)
	segs[0].End += pad
	for k := 1; k < len(segs); k++ {
		segs[k].Offset, segs[k].End = segs[k].Offset+pad, segs[k].End+pad
	}
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		openErr bool
		after   int64
		class   string
	}{
		{"open", true, 0, `class=open`},
		{"ahead", false, 100, `class=read`},
		{"middle", false, anchorBytes + pad/2, `ffmpeg failed`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := fakeFFmpeg(t, `cat >/dev/null
exit 1
`)
			var buf syncBuffer
			m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode"),
				Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			var open atomic.Int64
			feed := func(_ context.Context, off, n int64) (FeedReader, error) {
				if c.openErr {
					return nil, errSecretPath
				}
				open.Add(1)
				return &pathFailReader{Reader: bytes.NewReader(data[off : off+n]), after: c.after - off, open: &open}, nil
			}
			s, err := m.StartRecording(context.Background(), "rec1", pr, p, feed, true, 0, nil)
			var errs []string
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				for range maxFailures + 1 {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_, err := s.OpenSegment(ctx, 0)
					cancel()
					if err == nil {
						t.Fatal("a segment was delivered")
					}
					errs = append(errs, err.Error())
				}
				m.Stop("rec1")
			}
			waitOpen(t, &open)
			out := buf.String() + strings.Join(errs, "\n")
			if strings.Contains(out, "/geheim") || strings.Contains(out, "input/output error") {
				t.Errorf("the path or the reader's error reached the log or the error:\n%s", out)
			}
			if !strings.Contains(out, c.class) {
				t.Errorf("no %q in the log:\n%s", c.class, out)
			}
		})
	}
}

// hangAtReader hangs every read from byte at on until it is closed, as a store that hangs while
// the boundaries are read.
type hangAtReader struct {
	*bytes.Reader
	at      int64
	once    sync.Once
	closed  chan struct{}
	reading chan struct{}
	open    *atomic.Int64
}

func (r *hangAtReader) ReadAt(b []byte, off int64) (int, error) {
	if off+int64(len(b)) > r.at {
		select {
		case r.reading <- struct{}{}:
		default:
		}
		<-r.closed
		return 0, io.ErrClosedPipe
	}
	return r.Reader.ReadAt(b, off)
}

func (r *hangAtReader) Close() error {
	r.once.Do(func() {
		close(r.closed)
		r.open.Add(-1)
	})
	return nil
}

// TestRecordingPreparationClosesItsReader (N-1 of the review): the reader of a preparation is
// closed when its run ends, when the preparation fails and when the session stops while it reads
// the boundaries.
func TestRecordingPreparationClosesItsReader(t *testing.T) {
	r := fakeFFmpeg(t, `cat >/dev/null
exec sleep 60
`)
	newManager := func(t *testing.T) *Manager {
		m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		return m
	}
	t.Run("success", func(t *testing.T) {
		pr, segs, data := manyRecording(10, evenPTS)
		p, err := NewRecordingPlan(pr, remuxTarget, segs)
		if err != nil {
			t.Fatal(err)
		}
		m := newManager(t)
		var open atomic.Int64
		if _, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(data, &open), true, 0, nil); err != nil {
			t.Fatal(err)
		}
		if open.Load() != 1 {
			t.Errorf("%d readers open while the run lives, want 1", open.Load())
		}
		m.Stop("rec1")
		waitOpen(t, &open)
	})
	t.Run("failure", func(t *testing.T) {
		pr, segs, data := manyRecording(10, func(int) int64 { return -1 })
		p, err := NewRecordingPlan(pr, remuxTarget, segs)
		if err != nil {
			t.Fatal(err)
		}
		m := newManager(t)
		var open atomic.Int64
		if _, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(data, &open), true, 0, nil); err == nil {
			t.Fatal("a run without an anchor started")
		}
		if open.Load() != 0 {
			t.Errorf("%d readers open after the failed start", open.Load())
		}
	})
	t.Run("stop", func(t *testing.T) {
		pr, segs, data := manyRecording(10, evenPTS)
		p, err := NewRecordingPlan(pr, remuxTarget, segs)
		if err != nil {
			t.Fatal(err)
		}
		m := newManager(t)
		var open atomic.Int64
		h := &hangAtReader{Reader: bytes.NewReader(data), at: segs[1].Offset, closed: make(chan struct{}),
			reading: make(chan struct{}, 1), open: &open}
		feed := func(context.Context, int64, int64) (FeedReader, error) {
			open.Add(1)
			return h, nil
		}
		started := make(chan error, 1)
		go func() {
			_, err := m.StartRecording(context.Background(), "rec1", pr, p, feed, true, 0, nil)
			started <- err
		}()
		<-h.reading
		m.Stop("rec1")
		select {
		case err := <-started:
			if !errors.Is(err, ErrClosed) {
				t.Errorf("start: %v, want ErrClosed", err)
			}
		case <-time.After(killGrace):
			t.Fatal("the start waits for a store that hangs")
		}
		if open.Load() != 0 {
			t.Error("the reader of a stopped preparation is still open")
		}
	})
}
