package timeshift

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The test rig of the package: a hub fed by the stream generator with arrival times of a set
// clock (Europe/Zurich, no wall clock in the assertions), a fake location with a test free space
// (O-7) and the pool. Tests wait for conditions, never for fixed times.

var zurich = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return l
}()

var t0 = time.Date(2026, 11, 30, 20, 0, 0, 0, zurich)

// fakeSpace is the location «Timeshift» with a test free space: free = base − the pool's bytes,
// and the reserve is a fixed number (the formula of the location is P3's).
type fakeSpace struct {
	mu          sync.Mutex
	place       Place
	missing     bool
	base        int64                  // 0 = unlimited
	fixed       int64                  // >0: the free space regardless of the pool
	free        func() int64           // the free space, instead of base and fixed
	freeOf      map[int64]func() int64 // the free space of single places, by ID
	volume      int64                  // one volume for every place
	others      []Place                // earlier places, which running buffers still use
	reserve     int64
	cap         int64
	health      string
	since       time.Time
	failed      []error
	poolSize    func() int64
	rooms       int
	onRoom      func()           // runs before every room check
	onCheckedOf map[int64]func() // runs before every checked step on single places, by ID
	onRoomOf    map[int64]func() // the same for single places, by ID
	onDo        func()           // runs after every step
	hang        bool
	markerGone  bool // the checked steps fail, the others not: a mount that went since the last look
	slow        bool // the location does not answer: Place and Room say so (a share that reconnects)
}

func (s *fakeSpace) Place() (Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.missing {
		return Place{}, fmt.Errorf("fake: %w", ErrStorageMissing)
	}
	if s.slow {
		return Place{}, fmt.Errorf("fake: %w", errors.Join(ErrStorageMissing, ErrNotResponding))
	}
	return s.place, nil
}

func (s *fakeSpace) Room(p Place, need int64) (int64, error) {
	s.mu.Lock()
	hook, hookOf, size := s.onRoom, s.onRoomOf[p.ID], s.poolSize
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	if hookOf != nil {
		hookOf()
	}
	var pool int64 // read outside the lock: the pool asks the location for its cap
	if size != nil {
		pool = size()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rooms++
	if s.slow {
		return 0, fmt.Errorf("fake: %w", errors.Join(ErrStorageMissing, ErrNotResponding))
	}
	if s.missing || p.ID != s.place.ID && !slices.ContainsFunc(s.others, func(o Place) bool { return o.ID == p.ID }) {
		return 0, fmt.Errorf("fake: %w", ErrStorageMissing)
	}
	var free int64
	switch {
	case s.freeOf[p.ID] != nil:
		free = s.freeOf[p.ID]()
	case s.free != nil:
		free = s.free()
	case s.fixed > 0:
		free = s.fixed
	case s.base > 0:
		free = s.base - pool
	default:
		return 1 << 50, nil
	}
	if free-need < s.reserve {
		return free - s.reserve, fmt.Errorf("fake: below the reserve: %w", ErrStorageFull)
	}
	return free - s.reserve, nil
}

// Do runs fn, or leaves it out like a share that hangs.
func (s *fakeSpace) Do(_ Place, fn func() error) error {
	s.mu.Lock()
	hang, hook := s.hang, s.onDo
	s.mu.Unlock()
	if hang {
		return fmt.Errorf("fake: %w", ErrNotResponding)
	}
	if hook != nil {
		defer hook()
	}
	return fn()
}

// DoChecked answers like Do, and only for a place that is there.
func (s *fakeSpace) DoChecked(p Place, fn func() error) error {
	s.mu.Lock()
	gone, hook := s.missing || s.markerGone, s.onCheckedOf[p.ID]
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	if gone {
		return fmt.Errorf("fake: %w", ErrStorageMissing)
	}
	return s.Do(p, fn)
}

func (s *fakeSpace) Earlier(context.Context) []Place {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.others)
}

func (s *fakeSpace) Cleaned(_ context.Context, p Place) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.others = slices.DeleteFunc(s.others, func(o Place) bool { return o.ID == p.ID })
}

func (s *fakeSpace) Failed(_ Place, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = append(s.failed, err)
}

func (s *fakeSpace) Health() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.health == "" {
		return model.LiveStorageReady, time.Time{}
	}
	return s.health, s.since
}

func (s *fakeSpace) FactoryCap(Place) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cap
}

// Volume: each place is a volume of its own, unless volume says otherwise.
func (s *fakeSpace) Volume(p Place) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.volume != 0 {
		return s.volume
	}
	return p.ID
}

func (s *fakeSpace) set(fn func(s *fakeSpace)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

// fakeBudget refuses while refuse is set and counts what is taken.
type fakeBudget struct {
	mu      sync.Mutex
	refuse  bool
	taken   int64
	refused int
}

func (b *fakeBudget) TakeBacklog(n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.refuse {
		b.refused++
		return false
	}
	b.taken += n
	return true
}

func (b *fakeBudget) GiveBacklog(n int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.taken -= n
}

func (b *fakeBudget) inUse() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.taken
}

// rig is one channel (a hub and its generator) and a pool on a temporary location.
type rig struct {
	t     *testing.T
	h     *hub.Hub
	g     *mpegtstest.Generator
	now   time.Time
	space *fakeSpace
	pool  *Pool
	dir   string
	mu    sync.Mutex
	clock time.Time
}

func newRig(t *testing.T, mod func(*Options)) *rig {
	t.Helper()
	t.Setenv("TZ", "Europe/Zurich")
	dir := t.TempDir()
	root, err := paths.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	r := &rig{t: t, h: h, now: t0, dir: dir, clock: t0,
		g: mpegtstest.New(mpegtstest.Config{FPS: 10, GOP: 2 * time.Second, KeyBytes: 3000, FrameBytes: 500, AudioBytes: 100})}
	r.space = &fakeSpace{place: Place{ID: 1, Root: root}}
	o := Options{Space: r.space, Now: r.clockNow, PieceDuration: 10 * time.Second, MinKeep: 30 * time.Second}
	if mod != nil {
		mod(&o)
	}
	r.pool = NewPool(o)
	r.space.poolSize = func() int64 { return r.pool.Stats().Bytes }
	t.Cleanup(r.pool.Close)
	return r
}

func (r *rig) clockNow() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.clock
}

// write writes d of stream into the hub, the arrival following the stream clock.
func (r *rig) write(d time.Duration) {
	r.t.Helper()
	fps := r.g.Config().FPS
	for range int(d * time.Duration(fps) / time.Second) {
		if err := r.h.Write(r.g.Frame(), r.now); err != nil {
			r.t.Fatal(err)
		}
		r.now = r.now.Add(time.Second / time.Duration(fps))
	}
}

// advance writes d of stream in steps the buffers keep up with (the ring holds 30 s): after each
// step it waits until every buffer of bs has cut a segment ending at most 8 s before the newest
// arrival, or has ended.
func (r *rig) advance(d time.Duration, bs ...*Buffer) {
	r.t.Helper()
	const step = 4 * time.Second
	for d > 0 {
		n := min(step, d)
		r.write(n)
		d -= n
		for _, b := range bs {
			waitFor(r.t, fmt.Sprintf("buffer %s keeps up at %s", b.dir, r.now.Format(time.TimeOnly)), func() bool {
				if b.isEnded() {
					return true
				}
				b.mu.Lock()
				defer b.mu.Unlock()
				return !b.liveEndLocked().Before(r.now.Add(-8 * time.Second))
			})
		}
	}
}

// quiet ends the stream and waits until the feed and the writer of every buffer of bs returned:
// from then on only the test changes the pool. The buffers stay open.
func (r *rig) quiet(bs ...*Buffer) {
	r.t.Helper()
	r.h.Close(nil)
	for _, b := range bs {
		select {
		case <-b.finished:
		case <-time.After(10 * time.Second):
			r.t.Fatalf("buffer %s still writes", b.dir)
		}
	}
}

func (r *rig) open(session string, tune int) *Buffer {
	r.t.Helper()
	b, err := r.pool.Open(Owner{Session: session, Tune: tune}, r.h, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

// moveTo makes a new folder the location in use and returns it; the one before stays an earlier
// place.
func (r *rig) moveTo(id int64) string {
	r.t.Helper()
	dir := r.t.TempDir()
	root, err := paths.NewRoot(dir)
	if err != nil {
		r.t.Fatal(err)
	}
	r.space.set(func(s *fakeSpace) {
		s.others = append(s.others, s.place)
		s.place = Place{ID: id, Root: root}
	})
	return dir
}

func diskBytes(t *testing.T, dir string) int64 {
	t.Helper()
	var sum int64
	for _, f := range files(t, dir) {
		if fi, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			sum += fi.Size()
		}
	}
	return sum
}

// content is the stream time in the window of b, without the run-up (piece 0), which goes anyway.
func content(b *Buffer) time.Duration {
	var d time.Duration
	for _, s := range b.Segments() {
		if s.Piece > 0 {
			d += s.Duration
		}
	}
	return d
}

// waitFor polls cond until it holds; it fails the test after 10 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// files lists the regular files and symlinks below dir (relative), sorted.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, rel)
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Session identifiers of the tests (ULIDs, invented).
const (
	sessA = "01JDZ8Q4A0AAAAAAAAAAAAAAAA"
	sessB = "01JDZ8Q4B0BBBBBBBBBBBBBBBB"
	sessC = "01JDZ8Q4C0CCCCCCCCCCCCCCCC"
	sessD = "01JDZ8Q4D0DDDDDDDDDDDDDDDD"
)

// settings changes the settings and waits until the buffers follow them: the adjustment in the
// background ran and no deletion is pending.
func (r *rig) settings(maxMinutes int, capBytes int64) {
	r.t.Helper()
	r.pool.SetSettings(maxMinutes, capBytes)
	r.idle()
}

// idle waits until no adjustment and no deletion of the pool runs.
func (r *rig) idle() {
	r.t.Helper()
	waitFor(r.t, "the pool to settle", func() bool {
		r.pool.mu.Lock()
		busy := r.pool.adjusting
		r.pool.mu.Unlock()
		r.pool.useMu.Lock()
		defer r.pool.useMu.Unlock()
		for _, u := range r.pool.use {
			busy = busy || u.freeing > 0
		}
		return !busy
	})
}
