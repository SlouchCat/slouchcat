//go:build livetest

package timeshift

import (
	"context"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The session buffers against the source simulator (test plan 2.1): a channel of the simulator
// received over HTTP-TS into a hub, two tunes of two profiles with their own buffers (AK-L-009
// file part), switching away deletes the old buffer within 2 s while the other plays on (AK-L-010
// file part).

// simChannel receives channel "a" of a simulator at speed into a new hub until the test ends.
func simChannel(t *testing.T, speed float64) *hub.Hub {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{Speed: speed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	loop, err := livetest.ParseLoop("a", livetest.Synthetic(livetest.SynthOptions{Duration: 8 * time.Second, GOP: time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "a", Loop: loop}); err != nil {
		t.Fatal(err)
	}
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(sim.URL("/ts/a"))
	if err != nil {
		t.Fatal(err)
	}
	c := ingest.NewClient(ingest.Config{})
	r, err := ingest.New(c, ingest.Target{URL: u}, ingest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Run(ctx, h)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		h.Close(nil)
		c.Close()
	})
	return h
}

// streamTime is the stream time of the newest segment of b (its PTS end).
func streamTime(b *Buffer) time.Duration {
	segs := b.Segments()
	if len(segs) == 0 {
		return 0
	}
	s := segs[len(segs)-1]
	return durOf(s.PTS) + s.Duration
}

func TestTimeshiftSimulatorTwoProfiles(t *testing.T) {
	t.Setenv("TZ", "Europe/Zurich")
	h := simChannel(t, 10)
	dir := t.TempDir()
	root, err := paths.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	space := &fakeSpace{place: Place{ID: 1, Root: root}}
	pool := NewPool(Options{Space: space, PieceDuration: 5 * time.Second})
	space.poolSize = func() int64 { return pool.Stats().Bytes }
	t.Cleanup(pool.Close)

	a, err := pool.Open(Owner{Session: sessA, Tune: 1}, h, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A has 10 s of stream", func() bool {
		s := a.Segments()
		return len(s) > 0 && streamTime(a)-durOf(s[0].PTS) >= 10*time.Second
	})
	b, err := pool.Open(Owner{Session: sessB, Tune: 2}, h, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B has segments of piece 1", func() bool {
		s := b.Segments()
		return len(s) > 1 && s[0].Piece >= 1
	})
	waitFor(t, "A has several pieces", func() bool { return len(files(t, filepath.Join(dir, a.dir))) >= 3 })

	// Two folders, no shared inode, each starting at its own tune.
	inodes := map[uint64]string{}
	for _, x := range []*Buffer{a, b} {
		d := filepath.Join(dir, x.dir)
		for _, f := range files(t, d) {
			fi, err := os.Lstat(filepath.Join(d, f))
			if err != nil {
				continue // dropped meanwhile (piece 0)
			}
			ino := fi.Sys().(*syscall.Stat_t).Ino
			if other, dup := inodes[ino]; dup {
				t.Fatalf("one inode in %s and %s", other, d)
			}
			inodes[ino] = d
		}
	}
	sa, sb := a.Segments(), b.Segments()
	if d := durOf(sb[0].PTS - sa[0].PTS); d < 10*time.Second {
		t.Fatalf("B starts %s after A in stream time, want ≥ 10 s", d)
	}
	for _, x := range []*Buffer{a, b} {
		segs := x.Segments()
		data, err := x.Read(segs[len(segs)-1])
		if err != nil {
			t.Fatal(err)
		}
		if len(data)%mpegts.PacketSize != 0 || data[0] != 0x47 {
			t.Fatal("segment is not whole TS packets")
		}
		for i := 0; i < len(data); i += mpegts.PacketSize {
			if data[i] != 0x47 {
				t.Fatalf("lost sync at %d", i)
			}
		}
	}

	// A switches away: its buffer is gone within 2 s, B plays on.
	bSegs := len(b.Segments())
	lastB := b.Segments()[bSegs-1].Seq
	start := time.Now()
	a.Close()
	select {
	case <-a.Deleted():
	case <-time.After(2 * time.Second):
		t.Fatal("A not deleted within 2 s")
	}
	t.Logf("A deleted in %s", time.Since(start))
	if exists(filepath.Join(dir, a.dir)) {
		t.Fatal("A's folder left")
	}
	waitFor(t, "B goes on", func() bool {
		s := b.Segments()
		return len(s) > 0 && s[len(s)-1].Seq > lastB
	})
	b.Close()
	<-b.Deleted()
	if s := pool.Stats(); s.Bytes != 0 || s.Buffers != 0 || len(files(t, dir)) != 0 {
		t.Fatalf("after both: %+v, files %v", s, files(t, dir))
	}
}
