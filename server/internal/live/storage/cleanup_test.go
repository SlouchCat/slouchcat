//go:build linux

package storage

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// newPool returns a pool on the location that is closed at the end of the test.
func (r *rig) newPool() *timeshift.Pool {
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler),
		Tick: time.Millisecond})
	r.t.Cleanup(pool.Close)
	r.m.SetBuffers(pool)
	return pool
}

// leftover writes what a crashed server leaves of a buffer in dir.
func (r *rig) leftover(dir string) string {
	r.t.Helper()
	p := filepath.Join(dir, timeshift.Owner{Session: ulid.Make().String(), Tune: 1}.Dir())
	must(r.t, os.Mkdir(p, 0o700))
	for _, name := range []string{"000001.ts", "000002.ts"} {
		must(r.t, os.WriteFile(filepath.Join(p, name), make([]byte, 188), 0o600))
	}
	return p
}

func gone(p string) bool {
	_, err := os.Lstat(p)
	return os.IsNotExist(err)
}

func (r *rig) moveTo(paths ...string) {
	r.t.Helper()
	for _, p := range paths {
		_, err := r.m.SetLocation(r.t.Context(), p, "")
		must(r.t, err)
	}
}

// restart is a server start on the same database and folders; the buffers of the server before
// are crashed. It returns after the start sweep.
func (r *rig) restart() *timeshift.Pool {
	r.t.Helper()
	r.m = r.manager(false)
	r.start()
	pool := r.newPool()
	_, err := pool.Sweep(r.t.Context())
	must(r.t, err)
	return pool
}

// The server crashes with a running buffer after a move A→B. After the restart A is cleaned up
// too (T-10, LTV-019.19): only pieces and folders of the own pattern go.
func TestStorageCleanupAfterCrash(t *testing.T) {
	r := newRig(t).start()
	a := r.row().Path
	crashed := r.newPool()
	b := r.running(crashed)
	must(t, os.WriteFile(filepath.Join(a, "foreign.txt"), []byte("foreign"), 0o600))
	r.moveTo(r.other)
	folder := filepath.Join(a, b.Owner().Dir())
	if _, err := os.Stat(filepath.Join(folder, "000001.ts")); err != nil {
		t.Fatalf("the running buffer left A with the move: %v", err)
	}

	r.restart()
	r.wait("the leftover at A to go", func() bool { return gone(folder) })
	wantFiles(t, a, markerName, "foreign.txt")
}

func (r *rig) left() []liveq.LiveStorageCleanup {
	r.t.Helper()
	rows, err := liveq.New(r.db.Read).ListLiveStorageCleanup(r.t.Context())
	must(r.t, err)
	return rows
}

// wantLeft waits until the earlier locations that are left to clean up are paths.
func (r *rig) wantLeft(paths ...string) {
	r.t.Helper()
	r.wait("the earlier locations "+strings.Join(paths, ", "), func() bool {
		var got []string
		for _, row := range r.left() {
			got = append(got, row.Path)
		}
		return slices.Equal(got, paths)
	})
}

// sweeps runs the clean-up of the earlier locations n times to the end.
func (r *rig) sweeps(pool *timeshift.Pool, n int) {
	r.t.Helper()
	for range n {
		_, err := pool.Sweep(r.t.Context())
		must(r.t, err)
		r.wait("the sweeps", pool.Idle)
	}
}

// third is one more mounted folder.
func (r *rig) third() string {
	r.t.Helper()
	dir := filepath.Join(r.base, "third")
	must(r.t, os.Mkdir(dir, 0o700))
	r.set(func() {
		r.mounts = append(r.mounts, Mount{ID: r.mountID, Device: "8:4", Root: "/", Point: dir, FSType: "ext4"})
	})
	return dir
}

// The row is written with the move, stays while a buffer runs at the old location, and goes once
// that is empty. The location in use is never one of them, and there is one location per role
// all the time (07 3.1, AK-L-159).
func TestStorageCleanupWhileRunning(t *testing.T) {
	r := newRig(t).start()
	a := r.row()
	pool := r.newPool()
	b := r.running(pool)
	orphan := r.leftover(a.Path)
	r.moveTo(r.other)
	if rows := r.left(); len(rows) != 1 || rows[0].ID != a.ID || rows[0].Path != a.Path || rows[0].MarkerID != a.MarkerID ||
		rows[0].FsType != a.FsType || rows[0].DeviceNo != a.DeviceNo {
		t.Fatalf("rows %+v, want the location before %+v", rows, a)
	}
	seg := b.Segments()[0]
	r.sweeps(pool, 3)
	if !gone(orphan) {
		t.Fatal("the real orphan beside the running buffer is still there")
	}
	if _, err := b.Read(seg); err != nil || b.Err() != nil {
		t.Fatalf("running buffer: %v, %v", err, b.Err())
	}
	r.wantLeft(a.Path)
	st, err := r.m.Storage(t.Context())
	must(t, err)
	if len(st.Locations) != 1 || st.Locations[0].Path != r.other {
		t.Fatalf("locations %+v", st.Locations)
	}

	b.Close()
	<-b.Deleted()
	r.sweeps(pool, 1)
	r.wantLeft()
	wantFiles(t, a.Path, markerName)
}

// The old location is away at the start: the start does not wait, the row stays, and the clean-up
// follows when the location is back with its marker.
func TestStorageCleanupLater(t *testing.T) {
	r := newRig(t).start()
	a := r.row().Path
	r.moveTo(r.other)
	r.moveTo(a)
	folder := r.leftover(r.other)
	back := move(t, filepath.Join(r.other, markerName), filepath.Join(r.base, "marker"))
	check := untouched(t, r.other, folder)
	pool := r.restart()
	r.sweeps(pool, 2)
	check()
	r.wantLeft(r.other)

	back()
	r.sweeps(pool, 1)
	r.wantLeft()
	wantFiles(t, r.other, markerName)
}

// An old location that hangs holds up neither the start nor the clean-up of the location in use,
// and one step is stuck there, however often the sweep runs.
func TestStorageCleanupHangs(t *testing.T) {
	r := newRig(t).start()
	r.moveTo(r.other)
	a := r.left()[0].Path
	folder, here := r.leftover(a), r.leftover(r.other)
	var held, calls atomic.Int64
	gate := make(chan struct{})
	open := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(open)
	r.m = r.manager(false)
	info := r.m.info
	r.m.info = func(d *os.File) (folderInfo, error) {
		if d.Name() == filepath.Join(a, ".") || filepath.Clean(d.Name()) == a {
			calls.Add(1)
			held.Add(1)
			<-gate
			held.Add(-1)
		}
		return info(d)
	}
	r.m.stepTimeout = time.Second
	r.start()
	pool := r.newPool()
	r.within("the start", func() {
		c, err := pool.Sweep(t.Context())
		must(t, err)
		if c.Buffers != 1 || c.NotResponding || !gone(here) {
			t.Errorf("sweep %+v", c)
		}
	})
	r.wait("the step to hang", func() bool { return held.Load() == 1 })
	r.sweeps(pool, 10)
	if n := calls.Load(); n != 1 || gone(folder) {
		t.Fatalf("%d steps at the location that hangs, want 1", n)
	}
	r.wantLeft(a)
	open()
	r.wait("the stuck step to return", func() bool { return r.m.worker(a).since.Load() == 0 })
	r.sweeps(pool, 1)
	r.wantLeft()
	if !gone(folder) {
		t.Fatal("the leftover stays after the return")
	}
}

// Only what is certainly its own goes: not under another marker, none, or on another type of file
// system, no foreign file, and nothing through a symlink, also not a folder of the own pattern
// that is one. The row stays as long as the folder cannot be checked.
func TestStorageCleanupOnlyOwn(t *testing.T) {
	for name, lose := range map[string]func(r *rig, dir string){
		"another marker": func(r *rig, dir string) {
			must(r.t, os.WriteFile(filepath.Join(dir, markerName), []byte(ulid.Make().String()), 0o600))
		},
		"no marker":           func(r *rig, dir string) { must(r.t, os.Remove(filepath.Join(dir, markerName))) },
		"marker is a symlink": func(r *rig, dir string) { symlinkMarker(r, dir) },
		"another file system": func(r *rig, _ string) { r.set(func() { r.fsType = "nfs" }) },
		"folder is gone":      func(r *rig, dir string) { must(r.t, os.Rename(dir, dir+"-away")) },
		"not mounted":         func(r *rig, _ string) { r.set(func() { r.dev, r.mounts = 9, r.mounts[:2] }) },
		"media folder":        func(r *rig, dir string) { r.set(func() { r.media = dir }) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t).start()
			r.moveTo(r.other, r.row().Path)
			folder := r.leftover(r.other)
			lose(r, r.other)
			before := files(t, r.base)
			r.m = r.manager(false)
			r.start()
			pool := r.newPool()
			for range 2 {
				_, _ = pool.Sweep(t.Context()) // the location in use may be missing too
				r.wait("the sweeps", pool.Idle)
			}
			if got := files(t, r.base); !slices.Equal(got, before) {
				t.Fatalf("files %v, before %v (%s)", got, before, folder)
			}
			r.wantLeft(r.other)
		})
	}

	t.Run("foreign files and symlinks", func(t *testing.T) {
		r := newRig(t).start()
		r.moveTo(r.other, r.row().Path)
		folder, plain := r.leftover(r.other), r.leftover(r.other)
		outside := filepath.Join(r.base, "outside")
		must(t, os.Mkdir(outside, 0o700))
		must(t, os.WriteFile(filepath.Join(outside, "000001.ts"), []byte("film"), 0o600))
		must(t, os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("foreign"), 0o600))
		must(t, os.Symlink(filepath.Join(outside, "000001.ts"), filepath.Join(folder, "000009.ts")))
		link := timeshift.Owner{Session: ulid.Make().String(), Tune: 1}.Dir()
		must(t, os.Symlink(outside, filepath.Join(r.other, link)))
		must(t, os.WriteFile(filepath.Join(r.other, "000001.ts"), []byte("foreign"), 0o600))
		r.sweeps(r.restart(), 1)
		base := filepath.Base(folder)
		want := []string{markerName, "000001.ts", base, filepath.Join(base, "000009.ts"), filepath.Join(base, "notes.txt"), link}
		slices.Sort(want)
		if got := files(t, r.other); !slices.Equal(got, want) || !gone(plain) {
			t.Fatalf("left %v, want %v", got, want)
		}
		wantFiles(t, outside, "000001.ts")
		r.wantLeft() // nothing of its own is left
	})
}

func symlinkMarker(r *rig, dir string) {
	name, away := filepath.Join(dir, markerName), filepath.Join(r.base, "marker")
	must(r.t, os.Rename(name, away))
	must(r.t, os.Symlink(away, name))
}

// A→B→C with a crash at each location: every one is cleaned up after the restart, and only once.
func TestStorageCleanupChain(t *testing.T) {
	r := newRig(t).start()
	a, c := r.row().Path, r.third()
	crashed := r.newPool()
	atA := r.running(crashed)
	r.moveTo(r.other)
	atB := r.running(crashed)
	r.moveTo(c)
	atC := r.running(crashed)
	r.wantLeft(a, r.other)
	pool := r.restart()
	r.wantLeft()
	for dir, b := range map[string]*timeshift.Buffer{a: atA, r.other: atB, c: atC} {
		if !gone(filepath.Join(dir, b.Owner().Dir())) {
			t.Errorf("leftover of %s", dir)
		}
		wantFiles(t, dir, markerName)
	}
	r.sweeps(pool, 1)
	r.wantLeft()
}

// A→B→A: A is the location in use again and no earlier one, also after a restart in between, and
// keeps its marker. Its running buffer stays. B is cleaned up.
func TestStorageCleanupBack(t *testing.T) {
	for _, restart := range []bool{false, true} {
		r := newRig(t).start()
		a := r.row()
		pool := r.newPool()
		var b *timeshift.Buffer
		if restart { // the buffer of the crashed server at A cannot be cleaned up yet
			r.leftover(a.Path)
			r.moveTo(r.other)
			r.m = r.manager(false)
			r.start()
			pool = r.newPool()
		} else {
			b = r.running(pool)
			r.moveTo(r.other)
		}
		atB := r.leftover(r.other)
		r.moveTo(a.Path)
		if row := r.row(); row.MarkerID != a.MarkerID || row.ID <= r.left()[0].ID {
			t.Fatalf("restart %t: row %+v, was %+v, left %+v", restart, row, a, r.left())
		}
		r.wantLeft(r.other)
		r.sweeps(pool, 2)
		r.wantLeft()
		if !gone(atB) {
			t.Fatal("the leftover at B stays")
		}
		if b == nil {
			wantFiles(t, a.Path, markerName)
			continue
		}
		if _, err := b.Read(b.Segments()[0]); err != nil || b.Err() != nil {
			t.Fatalf("running buffer at A: %v, %v", err, b.Err())
		}
	}
}

// Set up again at the same path with a new marker: the old drive is another location. Its
// leftovers go only once its own marker is there again, never under the new one.
func TestStorageCleanupSetUpAgain(t *testing.T) {
	r := newRig(t).start()
	r.moveTo(r.other)
	old := r.row()
	onDrive := r.leftover(r.other)
	drive := filepath.Join(r.base, "drive")
	must(t, os.Rename(r.other, drive)) // the drive is away, the folder below it shows
	must(t, os.Mkdir(r.other, 0o700))
	r.check()
	r.wantHealth(HealthMissing)
	v, err := r.m.Validate(t.Context(), r.other)
	must(t, err)
	_, err = r.m.SetLocation(t.Context(), r.other, v.Renewal.Confirmation)
	must(t, err)
	row := r.row()
	if row.MarkerID == old.MarkerID {
		t.Fatal("no new marker")
	}
	pool := r.restart()
	r.sweeps(pool, 2)
	if rows := r.left(); len(rows) != 1 || rows[0].Path != r.other || rows[0].MarkerID != old.MarkerID {
		t.Fatalf("rows %+v, want the old drive", rows)
	}

	must(t, os.Rename(r.other, filepath.Join(r.base, "below")))
	must(t, os.Rename(drive, r.other))
	_, _ = pool.Sweep(t.Context())
	r.wait("the sweep of the old drive", func() bool { return pool.Idle() && len(r.left()) == 0 })
	if !gone(filepath.Join(r.other, filepath.Base(onDrive))) {
		t.Fatal("the leftover on the old drive stays")
	}
	wantFiles(t, r.other, markerName)
}

// W-3, ADR 0057: with the database of another server sandbox mode neither opens nor changes an
// earlier location outside the cache, and its row stays.
func TestSandboxTimeshiftCleanupStaysInCache(t *testing.T) {
	r := newRig(t).start()
	r.moveTo(r.other, r.row().Path)
	folder := r.leftover(r.other)
	check := untouched(t, r.other, folder)
	r.m = r.manager(true)
	r.start()
	pool := r.newPool()
	r.sweeps(pool, 2)
	if list := r.m.Earlier(t.Context()); len(list) != 0 {
		t.Fatalf("earlier locations %+v", list)
	}
	p := timeshift.Place{ID: r.left()[0].ID}
	p.Root, _ = paths.NewRoot(r.other)
	wantErr(t, r.m.DoChecked(p, func() error { t.Error("ran outside the cache"); return nil }), timeshift.ErrStorageMissing)
	check()
	r.wantLeft(r.other)
}
