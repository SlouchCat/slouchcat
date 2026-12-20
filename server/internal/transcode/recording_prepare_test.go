package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"sync/atomic"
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
