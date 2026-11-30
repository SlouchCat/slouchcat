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

// running opens a buffer that writes on the location in use and waits for its first segment after
// the run-up.
func (r *rig) running(pool *timeshift.Pool) *timeshift.Buffer {
	r.t.Helper()
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	must(r.t, err)
	r.t.Cleanup(func() { h.Close(nil) })
	g := mpegtstest.New(mpegtstest.Config{FPS: 10, GOP: 2 * time.Second, KeyBytes: 3000, FrameBytes: 500, AudioBytes: 100})
	at := r.m.o.Now()
	write := func(d time.Duration) {
		for range int(d / (100 * time.Millisecond)) {
			must(r.t, h.Write(g.Frame(), at))
			at = at.Add(100 * time.Millisecond)
		}
	}
	write(5 * time.Second)
	b, err := pool.Open(timeshift.Owner{Session: ulid.Make().String(), Tune: 1}, h, at)
	must(r.t, err)
	write(15 * time.Second)
	// The run-up (piece 0) goes once piece 1 has a segment: wait for that, so the window stays.
	r.wait("the first segment after the run-up", func() bool {
		segs := b.Segments()
		return len(segs) > 0 && segs[0].Piece > 0
	})
	return b
}

func (r *rig) wait(what string, cond func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// After a move A→B→A the folder A has a new id. A buffer that runs there under the old id is no
// orphan, neither for the clock nor for the cleanup of the administration; a real orphan beside
// it goes (review of stage 4, item 14).
func TestStorageMoveBackKeepsRunningBuffer(t *testing.T) {
	for name, sweep := range map[string]func(r *rig, pool *timeshift.Pool, orphan string){
		"cleanup": func(r *rig, pool *timeshift.Pool, _ string) {
			_, err := r.m.Cleanup(r.t.Context())
			must(r.t, err)
		},
		"clock": func(r *rig, pool *timeshift.Pool, orphan string) {
			ctx, cancel := context.WithCancel(r.t.Context())
			done := make(chan struct{})
			go func() { defer close(done); _ = pool.Run(ctx) }()
			defer func() { cancel(); <-done }()
			r.wait("the clock to delete the real orphan", func() bool {
				r.set(func() { r.now = r.now.Add(time.Second) })
				_, err := os.Stat(orphan)
				return os.IsNotExist(err)
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t).start()
			pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler),
				Tick: time.Millisecond})
			t.Cleanup(pool.Close)
			r.m.SetBuffers(pool)
			factory := r.row().Path
			b := r.running(pool)
			seg := b.Segments()[0]
			for _, p := range []string{r.other, factory} {
				_, err := r.m.SetLocation(t.Context(), p, "")
				must(t, err)
			}
			orphan := filepath.Join(factory, timeshift.Owner{Session: ulid.Make().String(), Tune: 1}.Dir())
			must(t, os.Mkdir(orphan, 0o700))
			must(t, os.WriteFile(filepath.Join(orphan, "000000.ts"), make([]byte, 188), 0o600))

			sweep(r, pool, orphan)
			if _, err := os.Stat(orphan); !os.IsNotExist(err) {
				t.Errorf("the real orphan is still there: %v", err)
			}
			if got := files(t, filepath.Join(factory, b.Owner().Dir())); len(got) == 0 {
				t.Error("the folder of the running buffer is empty")
			}
			if _, err := b.Read(seg); err != nil {
				t.Errorf("running buffer (ended: %v): %v", b.Err(), err)
			}
		})
	}
}

// The use of the location in use leaves out a buffer that still runs at an earlier one: the cap
// does not count it there either.
func TestStorageUsePerLocation(t *testing.T) {
	r := newRig(t).start()
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler)})
	t.Cleanup(pool.Close)
	r.m.SetBuffers(pool)
	r.running(pool)
	l, err := r.m.Storage(t.Context())
	must(t, err)
	if l.Locations[0].UsedBytes == 0 || l.Locations[0].Buffers != 1 {
		t.Fatalf("location %+v", l.Locations[0])
	}
	moved, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	// Bytes and buffers of the location in use only (review N1); the totals stay.
	if st := pool.Stats(); moved.UsedBytes != 0 || moved.Buffers != 0 || st.Bytes == 0 || st.Buffers != 1 {
		t.Fatalf("the new location uses %d bytes in %d buffers, all %+v", moved.UsedBytes, moved.Buffers, st)
	}
}

// A restart in the middle of a move (LTV-019.19): the start sweep empties the location of the row
// and touches nothing else there. After A→B→A that includes the buffers of every earlier id.
func TestStorageRestartAfterMove(t *testing.T) {
	for _, back := range []bool{false, true} {
		r := newRig(t).start()
		factory := r.row().Path
		newPool := func() *timeshift.Pool {
			return timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler)})
		}
		crashed := newPool()
		t.Cleanup(crashed.Close)
		r.running(crashed)
		in, moves := r.other, []string{r.other}
		if back {
			in, moves = factory, []string{r.other, factory}
		}
		for _, p := range moves {
			_, err := r.m.SetLocation(t.Context(), p, "")
			must(t, err)
		}
		r.running(crashed)
		must(t, os.WriteFile(filepath.Join(in, "foreign"), nil, 0o600))

		r.m = r.manager(false)
		r.start()
		c, err := newPool().Sweep(t.Context())
		must(t, err)
		if want := map[bool]int{false: 1, true: 2}[back]; c.Buffers != want || c.Bytes == 0 {
			t.Fatalf("back %t: sweep %+v, want %d buffers", back, c, want)
		}
		wantFiles(t, in, markerName, "foreign")
	}
}
