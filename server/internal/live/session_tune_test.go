package live

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The outputs of a tune without the simulator (findings of the review of stage 1a: a panic in an
// output, a write error of the pump, an old tune and the reservation of the new one, the watch
// time while it is written).

// A panic in a goroutine of an output (the segmenter's own analysis, the pump) ends that output
// with an InvalidDataError and cancels its other goroutine; the server runs on (SM-25, T-27).
func TestOutputPanicEndsOnlyTheOutput(t *testing.T) {
	s := &Sessions{log: slog.New(slog.DiscardHandler)}
	tn := &tune{s: s, ss: &liveSession{id: "01JTESTSESSION0000000000000"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &output{cancel: cancel, done: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		tn.guard(out, func() error {
			panic("index out of range") // as a broken packet in an analysis would cause it
		})
	}()
	<-done
	var inv *hub.InvalidDataError
	if err := out.failure(); !errors.As(err, &inv) || len(inv.Stack) == 0 {
		t.Fatalf("failure %v, want an InvalidDataError with its stack", err)
	}
	if ctx.Err() == nil {
		t.Error("the other goroutine of the output was not cancelled")
	}
	if code := outputCode(out.failure()); code != CodeNoPicture {
		t.Errorf("start error %q, want %q", code, CodeNoPicture)
	}
}

// endlessTC is a live ffmpeg that writes TS until it is stopped.
type endlessTC struct {
	mu      sync.Mutex
	stopped int
}

func (f *endlessTC) Available() bool                 { return true }
func (f *endlessTC) Reconcile(func(string) bool) int { return 0 }
func (f *endlessTC) Start(string, transcode.LiveTarget, transcode.LiveInput) (Process, error) {
	return &endlessProc{f: f, stop: make(chan struct{})}, nil
}

type endlessProc struct {
	f    *endlessTC
	once sync.Once
	stop chan struct{}
}

func (p *endlessProc) Read(b []byte) (int, error) {
	select {
	case <-p.stop:
		return 0, io.EOF
	default:
	}
	n := len(b) / mpegts.PacketSize * mpegts.PacketSize
	for i := 0; i < n; i += mpegts.PacketSize {
		b[i], b[i+1], b[i+2], b[i+3] = mpegts.SyncByte, 0x1F, 0xFF, 0x10 // null packets
	}
	return n, nil
}
func (p *endlessProc) Wait() error   { <-p.stop; return nil }
func (p *endlessProc) Reason() error { return nil }
func (p *endlessProc) Stop() {
	p.once.Do(func() {
		p.f.mu.Lock()
		p.f.stopped++
		p.f.mu.Unlock()
		close(p.stop)
	})
}

// A write error of the output ring ends the run of ffmpeg at once: a live ffmpeg never ends by
// itself, so a pump that read on would hold the process and its units until the tune ends.
func TestPumpStopsFFmpegOnAWriteError(t *testing.T) {
	tc := &endlessTC{}
	s := &Sessions{log: slog.New(slog.DiscardHandler), now: time.Now, tc: tc}
	tn := &tune{s: s, ss: &liveSession{id: "01JTESTSESSION0000000000000"}}
	src, err := hub.New(hub.Config{Bytes: hub.MinBytes})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close(nil)
	r, err := src.NewReader(hub.ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out, err := hub.New(hub.Config{Bytes: hub.MinBytes})
	if err != nil {
		t.Fatal(err)
	}
	out.Close(nil) // the output ring is gone: every write fails
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := make(chan error, 1)
	go func() { res <- tn.pump(ctx, transcode.NewHubInput(r), transcode.LiveTarget{}, out) }()
	select {
	case err := <-res:
		if !errors.Is(err, hub.ErrClosed) {
			t.Errorf("pump ended with %v, want the write error", err)
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatalf("the pump read on after the write error (ended with %v once cancelled)", <-res)
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if tc.stopped != 1 {
		t.Errorf("ffmpeg stopped %d times, want 1", tc.stopped)
	}
}

// An old tune that fails or takes the direct path after a new tune began never gives back or
// replaces the reservation of the new one.
func TestOldTuneLeavesTheReservationOfTheNew(t *testing.T) {
	s := &Sessions{log: slog.New(slog.DiscardHandler)}
	ss := &liveSession{id: "01JTESTSESSION0000000000000"}
	old, cur := &tune{s: s, ss: ss}, &tune{s: s, ss: ss}
	released := 0
	ss.cur, ss.resBuf = cur, func() { released++ }
	s.releaseTranscode(old)
	if released != 0 || ss.resBuf == nil {
		t.Fatal("the old tune gave back the buffers of the new one")
	}
	if code := s.reserveTranscode(context.Background(), old, 1); code == "" {
		t.Fatal("the old tune booked units for the session")
	}
	if released != 0 || ss.resBuf == nil {
		t.Fatal("the old tune's booking touched the buffers of the new one")
	}
	s.releaseTranscode(cur)
	if released != 1 || ss.resBuf != nil {
		t.Fatalf("the current tune did not give its buffers back (%d)", released)
	}
}

// The watch time in memory counts until it is written: a daily limit read while the write waits
// sees it (before, flush took it out of memory first and the limit counted too little).
func TestWatchTimeCountsWhileItIsWritten(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'w@example.invalid', 'x', 'user', 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (7, 1, 'P', 18, 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s := NewSessions(SessionOptions{DB: db, Logger: slog.New(slog.DiscardHandler), Now: time.Now})
	now := time.Now()
	q := now.UnixMilli() / quarterMs
	s.pending[7] = map[int64]int64{q: 60_000}
	from, to := now.Add(-time.Hour), now.Add(time.Hour)

	// The writer is busy: flush waits for it.
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	flushed := make(chan struct{})
	go func() {
		s.flush(ctx, 7)
		close(flushed)
	}()
	time.Sleep(50 * time.Millisecond) // flush has taken its snapshot and waits for the writer
	ms, err := s.PlayedMs(ctx, 7, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if ms != 60_000 {
		t.Errorf("watch time while it is written: %d ms, want 60000", ms)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	<-flushed
	if ms, err := s.PlayedMs(ctx, 7, from, to); err != nil || ms != 60_000 {
		t.Errorf("watch time after the write: %d ms (%v), want 60000 once", ms, err)
	}
	if n, err := liveq.New(db.Read).SumLiveWatchMs(ctx, liveq.SumLiveWatchMsParams{ProfileID: 7, FromMs: quarterStart(from), ToMs: to.UnixMilli()}); err != nil || n != 60_000 {
		t.Errorf("written %d ms (%v), want 60000", n, err)
	}
}
