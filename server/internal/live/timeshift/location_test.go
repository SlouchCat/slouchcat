package timeshift

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestTimeshiftOldFolderOnReturn: a share comes back with the folder of the tune on it, because it
// could not be deleted while the share was away. The tune gets its new buffer in a folder of its
// own making, nothing of the old one is left in it, and the location is not blamed.
func TestTimeshiftOldFolderOnReturn(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(40*time.Second, b)
	dir := filepath.Join(r.dir, b.dir)
	r.space.set(func(s *fakeSpace) { s.hang = true })
	b.Close()
	<-b.Deleted()
	if n := len(files(t, dir)); n < 3 {
		t.Fatalf("%d files left, the share was to keep them", n)
	}
	old := filepath.Join(dir, pieceName(1))
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.space.set(func(s *fakeSpace) { s.hang = false })

	n, err := r.pool.Open(b.owner, r.h, r.now)
	if err != nil {
		t.Fatalf("open after the return: %v, failed %v", err, r.space.failed)
	}
	if len(r.space.failed) != 0 {
		t.Fatalf("the location is blamed: %v", r.space.failed)
	}
	r.advance(6*time.Second, n)
	// The run-up (piece 0) goes while the test looks: a file that went is no old one.
	for _, f := range files(t, r.dir) {
		data, err := os.ReadFile(filepath.Join(r.dir, f))
		if err != nil && !errors.Is(err, fs.ErrNotExist) || string(data) == "old" {
			t.Fatalf("old file %s: %v", f, err)
		}
	}
	for _, s := range n.Segments() {
		if _, err := n.Read(s); err != nil && (s.Piece != 0 || !errors.Is(err, ErrGone)) {
			t.Fatal(err)
		}
	}
}

// TestTimeshiftForeignInOldFolder: a foreign file in the folder of the tune stays, so the tune
// gets no buffer; nothing is written beside the foreign file, and the location is not blamed.
func TestTimeshiftForeignInOldFolder(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	owner := Owner{Session: sessA, Tune: 1}
	foreign := filepath.Join(r.dir, owner.Dir(), "notes.txt")
	if err := os.Mkdir(filepath.Dir(foreign), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("foreign"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Open(owner, r.h, r.now); !errors.Is(err, ErrStorageMissing) {
		t.Fatalf("open: %v", err)
	}
	if len(r.space.failed) != 0 {
		t.Fatalf("the location is blamed: %v", r.space.failed)
	}
	if got := files(t, r.dir); len(got) != 1 || filepath.Base(got[0]) != "notes.txt" {
		t.Fatalf("files %v", got)
	}
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); err != nil {
		t.Fatalf("another tune: %v", err)
	}
}

// TestTimeshiftOneOwner: while a sweep deletes the folder of a tune, its new buffer waits, so the
// sweep never deletes a new piece. Open gives up when the owner does not let go; that is not the
// fault of the location either.
func TestTimeshiftOneOwner(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	owner := Owner{Session: sessA, Tune: 1}
	dir := filepath.Join(r.dir, owner.Dir())
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		if err := os.WriteFile(filepath.Join(dir, pieceName(n)), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g := r.gate()
	in, gate := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.space.set(func(s *fakeSpace) {
		s.onDo = func() {
			if len(files(t, dir)) == 2 {
				once.Do(func() { close(in); <-gate })
			}
		}
	})
	swept := make(chan error, 1)
	go func() { _, err := r.pool.Cleanup(context.Background()); swept <- err }()
	<-in // one of three pieces is deleted
	type result struct {
		b   *Buffer
		err error
	}
	opened := make(chan result, 1)
	open := func() { b, err := r.pool.Open(owner, r.h, r.now); opened <- result{b, err} }
	go open()
	waitFor(t, "Open to wait for the sweep", func() bool { return g.fire(takeLimit) == 1 })
	if o := <-opened; !errors.Is(o.err, errOccupied) || !errors.Is(o.err, ErrStorageMissing) {
		t.Fatalf("open beside the sweep: %v", o.err)
	}
	go open()
	waitFor(t, "Open to wait again", func() bool { return g.pending(takeLimit) == 1 })
	close(gate)
	if err := <-swept; err != nil {
		t.Fatal(err)
	}
	o := <-opened
	if o.err != nil || len(r.space.failed) != 0 {
		t.Fatalf("open after the sweep: %v, failed %v", o.err, r.space.failed)
	}
	r.advance(25*time.Second, o.b)
	for _, s := range o.b.Segments() {
		if _, err := o.b.Read(s); err != nil {
			t.Fatalf("segment %d: %v", s.Seq, err)
		}
	}
}

// TestTimeshiftShortensOnlyItsLocation: tight space at one location shortens no buffer at another:
// the reserve counts per volume, the cap per location (10 1 and 9, DR-07, LTV-019.10).
func TestTimeshiftShortensOnlyItsLocation(t *testing.T) {
	for _, limit := range []string{"reserve", "cap"} {
		t.Run(limit, func(t *testing.T) {
			r := newRig(t, nil)
			r.g.SetFrameBytes(60_000, 20_000)
			r.write(5 * time.Second)
			a := r.open(sessA, 1)
			r.advance(100*time.Second, a)
			dirB := r.moveTo(2)
			b := r.open(sessB, 1)
			r.advance(60*time.Second, a, b)
			rate, startA, startB := float64(a.Bytes())/160, a.WindowStart(), b.WindowStart()
			switch limit {
			case "reserve": // tight at B
				r.space.set(func(s *fakeSpace) {
					s.reserve = 1 << 20
					s.freeOf = map[int64]func() int64{1: func() int64 { return 1 << 40 },
						2: func() int64 { return int64(80*rate) + s.reserve - diskBytes(t, dirB) }}
				})
			case "cap": // each location below it, the two together above
				r.settings(60, int64(200*rate))
				r.advance(12*time.Second, a, b)
				if !b.WindowStart().Equal(startB) {
					t.Fatal("B was shortened for what lies at A")
				}
				r.settings(60, int64(300*rate))
			}
			r.advance(40*time.Second, a, b)
			if !a.WindowStart().Equal(startA) {
				t.Fatal("A was shortened for what is tight at B")
			}
			if limit == "reserve" && !b.WindowStart().After(startB) {
				t.Fatal("B was not shortened")
			}
		})
	}
}

// TestTimeshiftSharedVolume: two locations on one volume share its reserve, so tight space
// shortens the largest buffer of both; each keeps a cap of its own.
func TestTimeshiftSharedVolume(t *testing.T) {
	r := newRig(t, nil)
	r.space.volume = 7
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(100*time.Second, a)
	dirB := r.moveTo(2)
	b := r.open(sessB, 1)
	r.advance(15*time.Second, a, b)
	r.quiet(a, b)
	startA, startB := a.WindowStart(), b.WindowStart()
	const need = 1000
	used := func() int64 { return diskBytes(t, r.dir) + diskBytes(t, dirB) }
	total := used() + need - 1 + 1<<20 // one byte short of the need above the reserve
	r.space.set(func(s *fakeSpace) { s.reserve, s.free = 1<<20, func() int64 { return total - used() } })
	if err := r.pool.room(b, need); err != nil {
		t.Fatal(err)
	}
	if !a.WindowStart().After(startA) || !b.WindowStart().Equal(startB) {
		t.Fatal("the larger buffer on the same volume was not the one shortened")
	}

	// The cap is each location's own: B is over it and holds no least window under it, so B ends
	// for it, and A stays as it is.
	startA = a.WindowStart()
	r.space.set(func(s *fakeSpace) { s.free = nil })
	r.pool.capBytes = b.Bytes()
	if err := r.pool.room(b, need); !errors.Is(err, ErrClosed) || !errors.Is(b.Err(), ErrStorageFull) {
		t.Fatalf("room over the cap: %v, B %v", err, b.Err())
	}
	if !a.WindowStart().Equal(startA) || a.isEnded() {
		t.Fatal("A was shortened or ended for the cap of B")
	}
}

// TestTimeshiftHangingLocation: a room check that hangs at one location does not hold up the
// buffers at another, nor a change of the settings there.
func TestTimeshiftHangingLocation(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	a := r.open(sessA, 1)
	r.advance(8*time.Second, a)
	r.moveTo(2)
	b := r.open(sessB, 1)
	r.advance(4*time.Second, a, b)
	in, gate := make(chan struct{}, 64), make(chan struct{})
	t.Cleanup(sync.OnceFunc(func() { close(gate) }))
	r.space.set(func(s *fakeSpace) {
		s.onRoomOf = map[int64]func(){1: func() { in <- struct{}{}; <-gate }}
	})
	r.write(12 * time.Second)
	<-in
	set := make(chan struct{})
	go func() {
		r.pool.SetSettings(30, 0)
		close(set)
	}()
	select {
	case <-set:
	case <-time.After(5 * time.Second):
		t.Fatal("new settings wait for the location that hangs")
	}
	r.advance(40*time.Second, b)
	if b.isEnded() || content(b) < 30*time.Second {
		t.Fatalf("B has %s (%v)", content(b), b.Err())
	}
}

// TestTimeshiftFolderLink: a symlink of the name of the tune's folder points at a folder inside
// the location. Open neither deletes nor writes through it (SM-32), and the tune gets no buffer.
func TestTimeshiftFolderLink(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	owner := Owner{Session: sessA, Tune: 1}
	target := filepath.Join(r.dir, "kept")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	piece := filepath.Join(target, pieceName(1))
	if err := os.WriteFile(piece, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("kept", filepath.Join(r.dir, owner.Dir())); err != nil {
		t.Fatal(err)
	}
	if _, err := r.pool.Open(owner, r.h, r.now); !errors.Is(err, ErrStorageMissing) {
		t.Fatalf("open: %v", err)
	}
	if data, err := os.ReadFile(piece); err != nil || string(data) != "kept" {
		t.Fatalf("the piece behind the link: %q, %v", data, err)
	}
	if got := files(t, r.dir); len(got) != 2 {
		t.Fatalf("files %v", got)
	}
}

// TestTimeshiftFolderChecked: the folder of a new buffer is created only right after the marker was
// checked: never in an empty mount point that the last look did not see yet (SM-33).
func TestTimeshiftFolderChecked(t *testing.T) {
	r := newRig(t, nil)
	r.write(5 * time.Second)
	r.space.set(func(s *fakeSpace) { s.markerGone = true })
	if _, err := r.pool.Open(Owner{Session: sessA, Tune: 1}, r.h, r.now); !errors.Is(err, ErrStorageMissing) {
		t.Fatalf("open: %v", err)
	}
	if got := files(t, r.dir); len(got) != 0 || exists(filepath.Join(r.dir, sessA+"-1")) {
		t.Fatalf("written without the marker: %v", got)
	}
}

// TestTimeshiftLocationSlow: a location that does not answer for a while (a share that reconnects,
// 10 10.1) costs the buffer a gap, not the buffer: no new piece and no new buffer while it hangs,
// and once it answers the buffer goes on with a discontinuity (O-2). It ends only when the location
// turns missing.
func TestTimeshiftLocationSlow(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Tick = 5 * time.Millisecond })
	r.g.SetFrameBytes(60_000, 20_000) // 220 KB/s: the backlog of 16 MiB holds about 75 s
	r.write(5 * time.Second)
	b := r.open(sessA, 1)
	r.advance(25*time.Second, b)
	rooms := func() int {
		r.space.mu.Lock()
		defer r.space.mu.Unlock()
		return r.space.rooms
	}
	r.space.set(func(s *fakeSpace) { s.slow = true })
	before := rooms()
	r.write(90 * time.Second)
	waitFor(t, "the writer to ask again and again", func() bool { return rooms() > before+5 })
	if b.isEnded() {
		t.Fatalf("the buffer ended while the location did not answer: %v", b.Err())
	}
	if _, err := r.pool.Open(Owner{Session: sessB, Tune: 1}, r.h, r.now); !errors.Is(err, ErrNotResponding) {
		t.Fatalf("open while the location does not answer: %v", err)
	}
	last := b.Segments()[len(b.Segments())-1].Seq
	if b.q.size() < MaxBacklog/2 {
		t.Fatalf("backlog %d: the stream did not overrun it", b.q.size())
	}
	r.space.set(func(s *fakeSpace) { s.slow = false })
	waitFor(t, "the backlog to reach the disk", func() bool { return b.q.size() == 0 })
	r.advance(20*time.Second, b)
	if b.isEnded() {
		t.Fatalf("ended: %v", b.Err())
	}
	gap := false
	for _, s := range b.Segments() {
		gap = gap || s.Seq > last && s.Discontinuity
	}
	if !gap {
		t.Fatal("no discontinuity after the gap")
	}
	r.space.set(func(s *fakeSpace) { s.health, s.since = model.LiveStorageMissing, r.now })
	r.pool.tick(r.now)
	waitFor(t, "the buffer to end with the location", b.isEnded)
}
