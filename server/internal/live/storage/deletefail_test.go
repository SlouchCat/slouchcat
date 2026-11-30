//go:build linux

package storage

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// Review M-A, with the real location: one piece that cannot be deleted while a lower cap shortens
// its buffer ends no buffer of the location and leaves the location ready; that buffer is just not
// shortened any further.
func TestStorageDeleteErrorEndsNoOther(t *testing.T) {
	r := newRig(t).start()
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler),
		Tick: 10 * time.Millisecond, PieceDuration: 10 * time.Second, MinKeep: 30 * time.Second})
	t.Cleanup(pool.Close)
	r.m.SetBuffers(pool)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = pool.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	open := func() (*timeshift.Buffer, func(time.Duration)) {
		h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
		must(t, err)
		t.Cleanup(func() { h.Close(nil) })
		g := mpegtstest.New(mpegtstest.Config{FPS: 10, GOP: 2 * time.Second, KeyBytes: 3000, FrameBytes: 500, AudioBytes: 100})
		at := r.m.o.Now()
		write := func(d time.Duration) {
			for range int(d / (100 * time.Millisecond)) {
				must(t, h.Write(g.Frame(), at))
				at = at.Add(100 * time.Millisecond)
			}
		}
		write(5 * time.Second)
		b, err := pool.Open(timeshift.Owner{Session: ulid.Make().String(), Tune: 1}, h, at)
		must(t, err)
		return b, write
	}
	a, wa := open()
	b, wb := open()
	for range 20 {
		wa(4 * time.Second)
		wb(4 * time.Second)
		r.wait("the writers", func() bool { return len(a.Segments()) > 0 && len(b.Segments()) > 0 })
	}
	r.wait("pieces", func() bool { return len(a.Segments()) > 20 && len(b.Segments()) > 20 })
	dir := filepath.Join(r.place().Root.Dir(), a.Owner().Dir())
	must(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	before := len(a.Segments())
	pool.SetSettings(60, pool.Stats().Bytes-1) // one piece would do
	r.wait("the cap to shorten", func() bool { return len(a.Segments()) < before || len(b.Segments()) < before })
	for range 50 { // the clock ticks every 10 ms
		select {
		case <-a.Done():
			t.Fatalf("A ended: %v", a.Err())
		case <-b.Done():
			t.Fatalf("B ended: %v", b.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	r.wantHealth(HealthReady)
}
