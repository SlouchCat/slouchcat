//go:build linux

package storage

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/api"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

var _ api.LiveStorageService = (*Manager)(nil)

const gb = 1_000_000_000

type notice struct {
	role, health  string
	free, reserve int64
}

// rig is a server with a cache, a /config, a media folder and a mounted folder other, on a set
// clock with a test free space (O-7) and a test mount table.
type rig struct {
	t                           *testing.T
	m                           *Manager
	db                          *store.DB
	base                        string
	cache, config, media, other string
	notices                     chan notice

	mu          sync.Mutex
	now         time.Time
	free, total uint64
	mounts      []Mount
	mountID     int
	fsType      string                   // overrides what the descriptor says
	dev         int64                    // is added to the device number
	hang        map[string]chan struct{} // the free space of these folders waits for the channel
	hung        int                      // how many calls did
	delay       time.Duration            // every call of the free space takes this long (a busy disk)
}

func (r *rig) LiveStorageProblem(_ context.Context, role, health string, free, reserve int64, _ time.Time) {
	r.notices <- notice{role, health, free, reserve}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	r := &rig{t: t, base: base, notices: make(chan notice, 16), now: time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC),
		free: 400 * gb, total: 1000 * gb}
	for name, dir := range map[string]*string{"cache": &r.cache, "config": &r.config, "media": &r.media, "other": &r.other} {
		*dir = filepath.Join(base, name)
		must(t, os.Mkdir(*dir, 0o700))
	}
	d, err := os.Open(r.other)
	must(t, err)
	defer d.Close()
	info, err := dirInfo(d)
	must(t, err)
	r.mountID = info.mountID
	r.mounts = []Mount{
		{ID: 1, Device: "8:1", Root: "/", Point: "/", FSType: "ext4"},
		{ID: 2, Device: "8:2", Root: "/library", Point: r.media, FSType: "ext4"},
		{ID: r.mountID, Device: "8:3", Root: "/", Point: r.other, FSType: "ext4"},
	}
	r.db, err = storetest.Open(t.Context(), store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: slog.New(slog.DiscardHandler)})
	must(t, err)
	t.Cleanup(func() { _ = r.db.Close() })
	r.m = r.manager(false)
	return r
}

// manager is a server start on the same folders and database.
func (r *rig) manager(sandbox bool) *Manager {
	m := New(r.db, r.options(sandbox))
	m.info = r.info
	return m
}

// info is what the descriptor says, with the overrides of the rig.
func (r *rig) info(d *os.File) (folderInfo, error) {
	info, err := dirInfo(d)
	r.mu.Lock()
	defer r.mu.Unlock()
	info.dev += r.dev
	if r.fsType != "" {
		info.fsType = r.fsType
	}
	return info, err
}

// options are those of a server start on the same folders and database.
func (r *rig) options(sandbox bool) Options {
	return Options{CacheDir: r.cache, ConfigDir: r.config, Sandbox: sandbox, Notifier: r,
		MediaRoots: func(context.Context) ([]string, error) { return []string{r.media}, nil },
		Logger:     slog.New(slog.DiscardHandler),
		Free: func(dir string) (uint64, uint64, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if d := r.delay; d > 0 {
				r.mu.Unlock()
				time.Sleep(d)
				r.mu.Lock()
			}
			if ch := r.hang[dir]; ch != nil {
				r.hung++
				r.mu.Unlock()
				<-ch
				r.mu.Lock()
			}
			return r.free, r.total, nil
		},
		Mounts: func() ([]Mount, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			return slices.Clone(r.mounts), nil
		},
		Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.now
		}}
}

func (r *rig) set(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn()
}

func (r *rig) start() *rig {
	r.t.Helper()
	must(r.t, r.m.Start(r.t.Context()))
	return r
}

func (r *rig) check() model.LiveStorageLocation {
	r.t.Helper()
	l, err := r.m.Check(r.t.Context())
	must(r.t, err)
	return l
}

func (r *rig) row() liveq.LiveStorage {
	r.t.Helper()
	row, err := liveq.New(r.db.Read).GetLiveStorageActive(r.t.Context(), model.LiveStorageRoleTimeshift)
	must(r.t, err)
	return row
}

func (r *rig) place() timeshift.Place {
	r.t.Helper()
	p, err := r.m.Place()
	must(r.t, err)
	return p
}

func (r *rig) room(p timeshift.Place, need int64) error {
	_, err := r.m.Room(p, need)
	return err
}

func (r *rig) wantHealth(want string) {
	r.t.Helper()
	if got, _ := r.m.Health(); got != want {
		r.t.Fatalf("health %s, want %s", got, want)
	}
}

func (r *rig) wantNotice(health string) notice {
	r.t.Helper()
	select {
	case n := <-r.notices:
		if n.health != health || n.role != model.LiveStorageRoleTimeshift {
			r.t.Fatalf("notice %+v, want %s", n, health)
		}
		return n
	case <-time.After(10 * time.Second):
		r.t.Fatalf("no notice %s", health)
	}
	return notice{}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error %v, want %v", err, want)
	}
}

// files lists everything below dir.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	must(t, filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err == nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return err
	}))
	return out
}

func wantFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := files(t, dir); !slices.Equal(got, want) {
		t.Fatalf("files in %s: %v, want %v", filepath.Base(dir), got, want)
	}
}

// untouched reports every change of the entries of dirs from now on until the returned function
// runs. A list of files does not show a probe that was created and deleted; the time of the folder
// does.
func untouched(t *testing.T, dirs ...string) func() {
	t.Helper()
	old := time.Unix(1_000_000_000, 0)
	for _, d := range dirs {
		must(t, os.Chtimes(d, old, old))
	}
	return func() {
		t.Helper()
		for _, d := range dirs {
			fi, err := os.Stat(d)
			must(t, err)
			if !fi.ModTime().Equal(old) {
				t.Errorf("something was written in %s", filepath.Base(d))
			}
		}
	}
}

func checksOf(v model.LiveStorageValidation) map[string]model.LiveStorageCheck {
	out := map[string]model.LiveStorageCheck{}
	for _, c := range v.Checks {
		out[c.Name] = c
	}
	return out
}

func wantField(t *testing.T, err error, code string) {
	t.Helper()
	wantFieldOf(t, err, "path", code)
}

func wantFieldOf(t *testing.T, err error, field, code string) {
	t.Helper()
	var v *model.ValidationError
	if !errors.As(err, &v) || len(v.Fields) != 1 || v.Fields[0] != (model.FieldError{Field: field, Code: code}) {
		t.Fatalf("error %v, want %s %s", err, field, code)
	}
}

// AK-L-150: the first start creates the row, the folder (0700) and the marker (0600), and nothing
// else anywhere; a restart keeps them.
func TestStorageFirstStart(t *testing.T) {
	r := newRig(t).start()
	row, dir := r.row(), filepath.Join(r.cache, "live", "timeshift")
	if row.Path != dir || row.Health != HealthReady || row.ReserveBytes != 5*gb || row.ReservePct.Int64 != 5 ||
		row.CapBytes.Int64 != 50*gb || !row.DeviceNo.Valid {
		t.Fatalf("row %+v", row)
	}
	if _, err := ulid.ParseStrict(row.MarkerID); err != nil {
		t.Fatalf("marker %q: %v", row.MarkerID, err)
	}
	wantFiles(t, r.base, "cache", "cache/live", "cache/live/timeshift", "cache/live/timeshift/.slouchcat-live-timeshift",
		"config", "media", "other")
	for p, mode := range map[string]fs.FileMode{dir: 0o700, filepath.Join(dir, markerName): 0o600} {
		fi, err := os.Stat(p)
		must(t, err)
		if fi.Mode().Perm() != mode {
			t.Errorf("%s has mode %o, want %o", filepath.Base(p), fi.Mode().Perm(), mode)
		}
	}
	if p := r.place(); p.ID != row.ID || p.Root.Dir() != dir || r.m.FactoryCap(r.place()) != 50*gb {
		t.Fatalf("place %+v, cap %d", p, r.m.FactoryCap(r.place()))
	}

	r.set(func() { r.free = 100 * gb }) // the cap stays as it was at the set-up (W-7)
	r.m = r.manager(false)
	r.start()
	again := r.row()
	if again.ID != row.ID || again.MarkerID != row.MarkerID || r.m.FactoryCap(r.place()) != 50*gb {
		t.Fatalf("after the restart %+v, was %+v", again, row)
	}
}

func TestStorageFactoryCap(t *testing.T) {
	r := newRig(t)
	r.free = 100 * gb
	r.start()
	if got := r.m.FactoryCap(r.place()); got != 20*gb {
		t.Fatalf("factory cap %d, want 20 %% of the free space", got)
	}
}

// A folder that cannot be set up is a state, not an error; the next check tries again.
func TestStorageSetupFails(t *testing.T) {
	r := newRig(t)
	live := filepath.Join(r.cache, "live")
	must(t, os.WriteFile(live, nil, 0o600))
	r.start()
	r.wantHealth(HealthUnwritable)
	r.wantNotice(HealthUnwritable)
	_, err := r.m.Place()
	wantErr(t, err, timeshift.ErrStorageMissing)
	wantErr(t, r.room(timeshift.Place{}, 1), timeshift.ErrStorageMissing)
	if l := r.check(); l.Path != filepath.Join(live, "timeshift") || l.Health != HealthUnwritable {
		t.Fatalf("location %+v", l)
	}
	must(t, os.Remove(live))
	if l := r.check(); l.Health != HealthReady {
		t.Fatalf("location %+v", l)
	}
	r.place()
}

// AK-L-158, AK-L-262: every loss is found before the next piece and by the check, nothing is
// written, and only a check brings the location back.
func TestStorageMissing(t *testing.T) {
	for name, lose := range map[string]func(r *rig, dir string) (restore func()){
		"marker removed": func(r *rig, dir string) func() {
			return move(r.t, filepath.Join(dir, markerName), filepath.Join(r.base, "aside"))
		},
		"another marker": func(r *rig, dir string) func() {
			p := filepath.Join(dir, markerName)
			old, err := os.ReadFile(p)
			must(r.t, err)
			must(r.t, os.WriteFile(p, []byte(ulid.Make().String()), 0o600))
			return func() { must(r.t, os.WriteFile(p, old, 0o600)) }
		},
		"marker is a symlink to the same content": func(r *rig, dir string) func() {
			p, copied := filepath.Join(dir, markerName), filepath.Join(dir, "copy")
			must(r.t, os.Rename(p, copied))
			must(r.t, os.Symlink("copy", p))
			return func() {
				must(r.t, os.Remove(p))
				must(r.t, os.Rename(copied, p))
			}
		},
		"another file system": func(r *rig, _ string) func() {
			r.set(func() { r.fsType = "nfs" })
			return func() { r.set(func() { r.fsType = "" }) }
		},
		"folder removed": func(r *rig, dir string) func() {
			return move(r.t, dir, filepath.Join(r.base, "aside"))
		},
		"empty mount point": func(r *rig, dir string) func() {
			back := move(r.t, dir, filepath.Join(r.base, "aside"))
			must(r.t, os.Mkdir(dir, 0o700))
			return func() {
				must(r.t, os.Remove(dir)) // fails if anything was written into it
				back()
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, found := range []string{"by the next piece", "by the check"} {
				r := newRig(t).start()
				p, dir := r.place(), r.row().Path
				restore := lose(r, dir)
				before := files(t, r.base)
				if found == "by the check" {
					if l := r.check(); l.Health != HealthMissing || l.FreeBytes != 0 {
						t.Fatalf("location %+v", l)
					}
					if row := r.row(); row.Health != HealthMissing || row.HealthSince != r.now.UnixMilli() {
						t.Fatalf("row %+v", row)
					}
				}
				wantErr(t, r.room(p, 1), timeshift.ErrStorageMissing)
				r.wantHealth(HealthMissing)
				r.wantNotice(HealthMissing)
				_, err := r.m.Place()
				wantErr(t, err, timeshift.ErrStorageMissing)
				r.check()
				if after := files(t, r.base); !slices.Equal(after, before) {
					t.Fatalf("%s: files %v, before %v", found, after, before)
				}
				restore()
				wantErr(t, r.room(p, 1), timeshift.ErrStorageMissing)
				r.check()
				r.wantHealth(HealthReady)
				must(t, r.room(p, 1))
			}
		})
	}
}

func move(t *testing.T, from, to string) (back func()) {
	t.Helper()
	must(t, os.Rename(from, to))
	return func() { must(t, os.Rename(to, from)) }
}

// The device number of btrfs, ZFS, NFS or tmpfs changes with every mount: with the same marker
// and type the location goes on and takes the new number. A folder of its own must be mounted.
func TestStorageAnotherDevice(t *testing.T) {
	r := newRig(t).start()
	first := r.row().DeviceNo.Int64
	r.set(func() { r.dev = 7 })
	r.m = r.manager(false)
	r.start()
	r.wantHealth(HealthReady)
	if got := r.row().DeviceNo.Int64; got != first+7 {
		t.Fatalf("device %d, want %d", got, first+7)
	}

	_, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	r.set(func() { r.dev = 8 })
	r.check()
	r.wantHealth(HealthReady)
	before, mounts := files(t, r.other), r.mounts
	r.set(func() { r.dev, r.mounts = 9, mounts[:2] })
	r.check()
	r.wantHealth(HealthMissing)
	wantFiles(t, r.other, before...)
	r.set(func() { r.mounts = mounts })
	r.check()
	r.wantHealth(HealthReady)
}

// A failed write probe makes the location unwritable, and only a successful one lifts it. The
// own leftover of a crash goes; anything else of that name stays.
func TestStorageUnwritable(t *testing.T) {
	r := newRig(t).start()
	p := r.place()
	probe := filepath.Join(p.Root.Dir(), probeName)
	must(t, os.WriteFile(probe, []byte("left"), 0o600))
	r.check()
	r.wantHealth(HealthReady)
	wantFiles(t, p.Root.Dir(), markerName)

	must(t, os.Mkdir(probe, 0o700))
	if l := r.check(); l.Health != HealthUnwritable {
		t.Fatalf("location %+v", l)
	}
	r.wantNotice(HealthUnwritable)
	_, err := r.m.Place()
	wantErr(t, err, timeshift.ErrStorageMissing)
	wantErr(t, r.room(p, 1), timeshift.ErrStorageMissing)
	r.wantHealth(HealthUnwritable)
	wantFiles(t, p.Root.Dir(), probeName, markerName)
	must(t, os.Remove(probe))
	r.check()
	must(t, r.room(p, 1))
}

// AK-L-152: the reserve (the larger of 5 GB and 5 %) stays free with every piece.
func TestStorageReserve(t *testing.T) {
	for _, c := range []struct {
		name        string
		free, total uint64
		need        int64
		full        bool
		health      string
	}{
		{"5 percent, at the reserve", 51 * gb, 1000 * gb, gb, false, HealthLow},
		{"5 percent, one byte short", 51*gb - 1, 1000 * gb, gb, true, HealthFull},
		{"5 GB on a small volume, at the reserve", 6 * gb, 50 * gb, gb, false, HealthLow},
		{"5 GB on a small volume, one byte short", 6*gb - 1, 50 * gb, gb, true, HealthFull},
		{"below the warning threshold", 150*gb - 1, 1000 * gb, 1, false, HealthLow},
		{"at the warning threshold", 150 * gb, 1000 * gb, 1, false, HealthReady},
		{"nothing free", 0, 1000 * gb, 1, true, HealthFull},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t).start()
			p := r.place()
			r.set(func() { r.free, r.total = c.free, c.total })
			err := r.room(p, c.need)
			if c.full {
				wantErr(t, err, timeshift.ErrStorageFull)
			} else {
				must(t, err)
			}
			r.wantHealth(c.health)
			r.set(func() { r.free, r.total = 400*gb, 1000*gb })
			must(t, r.room(p, c.need))
			r.wantHealth(HealthReady)
		})
	}
}

// A write error is a state of the location in use; Run saves it without waiting for the check.
func TestStorageFailed(t *testing.T) {
	for _, c := range []struct {
		err    error
		health string
	}{
		{&fs.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC}, HealthFull},
		{syscall.EDQUOT, HealthFull},
		{syscall.EIO, HealthUnwritable},
	} {
		t.Run(c.err.Error(), func(t *testing.T) {
			r := newRig(t).start()
			p := r.place()
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() { defer close(done); r.m.Run(ctx) }()
			defer func() { cancel(); <-done }()

			r.m.Failed(timeshift.Place{ID: p.ID + 1, Root: p.Root}, c.err)
			r.wantHealth(HealthReady)
			r.m.Failed(p, c.err)
			r.wantHealth(c.health)
			r.wantNotice(c.health)
			if c.health == HealthUnwritable { // a late error of another writer does not lift it
				r.m.Failed(p, syscall.ENOSPC)
				r.wantHealth(HealthUnwritable)
			}
			deadline := time.Now().Add(10 * time.Second)
			for r.row().Health != c.health {
				if time.Now().After(deadline) {
					t.Fatalf("row %+v", r.row())
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

// AK-L-155, the detection: one notice per event with its numbers, also when the free space swings
// around a threshold.
func TestStorageNoticeOncePerEvent(t *testing.T) {
	r := newRig(t).start()
	at := func(after time.Duration, free uint64) {
		r.set(func() { r.now, r.free = r.now.Add(after), free })
		r.check()
	}
	at(time.Hour, 100*gb)
	if n := r.wantNotice(HealthLow); n.free != 100*gb || n.reserve != 50*gb {
		t.Fatalf("notice %+v", n)
	}
	at(time.Minute, 40*gb)
	r.wantNotice(HealthFull)
	for range 3 {
		at(time.Minute, 100*gb)
		at(time.Minute, 400*gb)
		at(time.Minute, 40*gb)
	}
	at(time.Minute, 400*gb)
	at(noticeQuiet, 100*gb) // a new event; a repeated notice would come before this one
	r.wantNotice(HealthLow)
	if len(r.notices) != 0 {
		t.Fatalf("further notice %+v", <-r.notices)
	}
}

func TestStorageCandidates(t *testing.T) {
	r := newRig(t).start()
	mk := func(name string) string {
		p := filepath.Join(r.base, name)
		must(t, os.MkdirAll(p, 0o700))
		return p
	}
	file := filepath.Join(r.base, "file")
	must(t, os.WriteFile(file, nil, 0o600))
	r.set(func() {
		r.mounts = append(r.mounts,
			Mount{Device: "8:4", Root: "/", Point: mk("readonly"), FSType: "ext4", ReadOnly: true},
			Mount{Device: "0:5", Root: "/", Point: mk("virtual"), FSType: "cgroup2"},
			Mount{Device: "8:6", Root: "/", Point: mk("cache/inner"), FSType: "ext4"},
			Mount{Device: "8:7", Root: "/", Point: mk("config/inner"), FSType: "ext4"},
			Mount{Device: "8:8", Root: "/", Point: mk("media/podcasts"), FSType: "ext4"},
			// the media folder under another name, and a folder above it
			Mount{Device: "8:2", Root: "/library/films", Point: mk("alias"), FSType: "ext4"},
			Mount{Device: "8:2", Root: "/", Point: mk("above"), FSType: "ext4"},
			Mount{Device: "8:2", Root: "/library-2", Point: mk("beside"), FSType: "ext4"},
			Mount{Device: "8:9", Root: "/", Point: file, FSType: "ext4"},
			Mount{Device: "0:9", Root: "/", Point: "/run", FSType: "tmpfs"},
			Mount{Device: "8:9", Root: "/", Point: filepath.Join(r.base, "gone"), FSType: "ext4"})
	})
	list, err := r.m.Candidates(t.Context())
	must(t, err)
	var got []string
	for _, c := range list {
		got = append(got, c.Path)
		if c.FSType == "" || c.FreeBytes != 400*gb || c.TotalBytes != 1000*gb || c.Current != (c.Path == r.row().Path) {
			t.Errorf("candidate %+v", c)
		}
	}
	if want := []string{r.row().Path, filepath.Join(r.base, "beside"), r.other}; !slices.Equal(got, want) {
		t.Fatalf("candidates %v, want %v", got, want)
	}
	for _, p := range []string{r.media, r.config, "/", "relative", r.other + "/", r.other + "/../other", filepath.Join(r.base, "alias")} {
		_, err := r.m.Validate(t.Context(), p)
		wantField(t, err, "not_candidate")
		_, err = r.m.SetLocation(t.Context(), p, "")
		wantField(t, err, "not_candidate")
	}
}

func TestStorageValidate(t *testing.T) {
	for _, c := range []struct {
		name, check, code string
		ok                bool
		prepare           func(r *rig)
	}{
		{"ready", model.LiveStorageCheckWritable, "", true, func(*rig) {}},
		{"RAM disk", model.LiveStorageCheckKind, codeTmpfs, true, func(r *rig) { r.fsType = FSTmpfs }},
		{"network share", model.LiveStorageCheckKind, codeNetwork, true, func(r *rig) { r.fsType = "smb" }},
		{"at the reserve", model.LiveStorageCheckSpace, codeBelowReserve, false, func(r *rig) { r.free = 50 * gb }},
		{"unwritable", model.LiveStorageCheckWritable, codeUnwritable, false, func(r *rig) {
			must(r.t, os.Mkdir(filepath.Join(r.other, probeName), 0o700))
		}},
		{"empty mount point", model.LiveStorageCheckMounted, codeNotMounted, false, func(r *rig) { r.mounts[2].ID++ }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t).start()
			r.set(func() { c.prepare(r) })
			before := files(t, r.base)
			v, err := r.m.Validate(t.Context(), r.other)
			must(t, err)
			got := checksOf(v)[c.check]
			if v.OK != c.ok || got.OK != c.ok || got.Code != c.code || got.Warning != (c.ok && c.code != "") || len(v.Checks) != 6 {
				t.Fatalf("validation %+v", v)
			}
			if s := checksOf(v)[model.LiveStorageCheckSpace]; s.FreeBytes == nil || *s.ReserveBytes != 50*gb {
				t.Fatalf("space %+v", s)
			}
			if !c.ok {
				_, err = r.m.SetLocation(t.Context(), r.other, "")
				wantField(t, err, c.check)
			}
			if after := files(t, r.base); !slices.Equal(after, before) {
				t.Fatalf("files %v, before %v", after, before)
			}
		})
	}
}

// The probe never reaches a media folder, an empty mount point or the location in use, whatever
// the list of candidates says; a mount that goes between the checks and the set-up gets no marker.
func TestStorageNoWriteWhereForbidden(t *testing.T) {
	r := newRig(t).start()
	before := files(t, r.base)
	check := untouched(t, r.other, r.config, r.row().Path)
	for name, v := range map[string]model.LiveStorageValidation{
		model.LiveStorageCheckNotMedia: r.m.validate(r.other, []string{r.other}, r.mounts),
		model.LiveStorageCheckMounted:  r.m.validate(filepath.Join(r.base, "config"), nil, nil),
		model.LiveStorageCheckNotSame:  r.m.validate(r.row().Path, nil, r.mounts),
	} {
		if c := checksOf(v); v.OK || c[name].OK || c[model.LiveStorageCheckWritable].Code != codeNotChecked {
			t.Errorf("%s: %+v", name, v)
		}
	}
	r.set(func() { r.mounts = r.mounts[:2] })
	_, err := r.m.prepare(r.other, "")
	wantErr(t, err, errNotMounted)
	check()
	if after := files(t, r.base); !slices.Equal(after, before) {
		t.Fatalf("files %v, before %v", after, before)
	}
}

// AK-L-150: a move gets another id and a new cap; running buffers stay at the old location, also
// when it comes into use again.
func TestStorageMove(t *testing.T) {
	r := newRig(t).start()
	first, factory := r.place(), r.row()
	_, err := r.m.SetLocation(t.Context(), factory.Path, "")
	wantField(t, err, model.LiveStorageCheckNotSame)

	r.set(func() { r.free = 200 * gb })
	l, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	second := r.place()
	if l.Path != r.other || l.CapBytes != 40*gb || r.m.FactoryCap(r.place()) != 40*gb || second.ID <= first.ID || second.Root.Dir() != r.other {
		t.Fatalf("location %+v, place %+v, was %+v", l, second, first)
	}
	wantFiles(t, r.other, markerName)
	if got := r.m.FactoryCap(first); got != 50*gb || r.m.Volume(first) != factory.DeviceNo.Int64 || r.m.FactoryCap(timeshift.Place{}) != 40*gb {
		t.Fatalf("the location before has the cap %d on volume %d, want its own", got, r.m.Volume(first))
	}
	must(t, r.room(first, 1))
	r.m.Failed(first, syscall.EIO) // an earlier location says nothing about the one in use
	r.wantHealth(HealthReady)

	_, err = r.m.SetLocation(t.Context(), factory.Path, "")
	must(t, err)
	if third := r.place(); third.ID <= second.ID || r.row().MarkerID != factory.MarkerID {
		t.Fatalf("place %+v, marker %s, was %s", third, r.row().MarkerID, factory.MarkerID)
	}
	must(t, r.room(first, 1))
	must(t, r.room(second, 1))
	wantErr(t, r.room(timeshift.Place{ID: 99, Root: first.Root}, 1), timeshift.ErrStorageMissing)
}

// An emptied cache leaves the location missing; only the administrator sets it up again.
func TestStorageSetUpAgain(t *testing.T) {
	r := newRig(t).start()
	row := r.row()
	must(t, os.RemoveAll(filepath.Join(r.cache, "live")))
	r.m = r.manager(false)
	r.start()
	r.wantHealth(HealthMissing)
	check := untouched(t, r.cache)
	v, err := r.m.Validate(t.Context(), row.Path)
	must(t, err)
	if !v.OK || v.Renewal == nil || v.Renewal.Reason != model.LiveStorageRenewalNoProof {
		t.Fatalf("validation %+v, renewal %+v", v, v.Renewal)
	}
	_, err = r.m.SetLocation(t.Context(), row.Path, "")
	wantFieldOf(t, err, "confirmation", "required")
	check()
	wantFiles(t, r.cache) // not even the folder
	_, err = r.m.SetLocation(t.Context(), row.Path, v.Renewal.Confirmation)
	must(t, err)
	if again := r.row(); again.ID <= row.ID || again.MarkerID == row.MarkerID {
		t.Fatalf("row %+v, was %+v", again, row)
	}
	r.place()
}

// The sums of the administration and the cleanup with the real pool on the real location: only
// the own pattern goes, and nothing without the marker.
func TestStorageWithPool(t *testing.T) {
	r := newRig(t).start()
	_, err := r.m.Cleanup(t.Context())
	wantErr(t, err, model.ErrNotImplemented)
	pool := timeshift.NewPool(timeshift.Options{Space: r.m, Now: r.m.o.Now, Logger: slog.New(slog.DiscardHandler), CapBytes: 30 * gb})
	r.m.SetBuffers(pool)
	dir := r.row().Path
	orphan := filepath.Join(dir, timeshift.Owner{Session: ulid.Make().String(), Tune: 1}.Dir())
	fill := func() {
		must(t, os.MkdirAll(orphan, 0o700))
		must(t, os.WriteFile(filepath.Join(orphan, "000000.ts"), make([]byte, 188), 0o600))
	}
	fill()
	must(t, os.WriteFile(filepath.Join(dir, "foreign"), nil, 0o600))
	c, err := r.m.Cleanup(t.Context())
	must(t, err)
	if c.Buffers != 1 || c.Bytes != 188 || !c.At.Equal(r.now) {
		t.Fatalf("cleanup %+v", c)
	}
	wantFiles(t, dir, markerName, "foreign")
	st, err := r.m.Storage(t.Context())
	must(t, err)
	if len(st.Locations) != 1 || !st.Orphans.LastCleanup.Equal(r.now) {
		t.Fatalf("storage %+v", st)
	}
	if l := st.Locations[0]; l.Role != model.LiveStorageRoleTimeshift || l.CapBytes != 30*gb || l.ReserveBytes != 50*gb ||
		l.FreeBytes != 400*gb || l.TotalBytes != 1000*gb || l.Buffers != 0 || l.LastCheck.IsZero() {
		t.Fatalf("location %+v", l)
	}

	fill()
	must(t, os.Remove(filepath.Join(dir, markerName)))
	r.check()
	_, err = r.m.Cleanup(t.Context())
	wantErr(t, err, timeshift.ErrStorageMissing)
	if _, err := os.Stat(filepath.Join(orphan, "000000.ts")); err != nil {
		t.Fatalf("deleted without a marker: %v", err)
	}
}

// W-3, ADR 0057: in sandbox mode the location stays below the cache, also with the row of a
// copied database; another folder is neither opened nor written to.
func TestSandboxTimeshiftLocationStaysInCache(t *testing.T) {
	r := newRig(t).start()
	_, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	outside := r.place()
	before := files(t, r.other)
	check := untouched(t, r.other, r.media)

	r.m = r.manager(true)
	info := r.m.info
	r.m.info = func(d *os.File) (folderInfo, error) {
		if d.Name() != "." && !within(d.Name(), r.cache) {
			t.Errorf("opened %s", d.Name())
		}
		return info(d)
	}
	r.start()
	r.wantHealth(HealthMissing)
	_, err = r.m.Place()
	wantErr(t, err, timeshift.ErrStorageMissing)
	wantErr(t, r.room(outside, 1), timeshift.ErrStorageMissing)
	if l := r.check(); l.FreeBytes != 0 {
		t.Fatalf("location %+v", l)
	}
	factory := filepath.Join(r.cache, "live", "timeshift")
	list, err := r.m.Candidates(t.Context())
	must(t, err)
	if len(list) != 1 || list[0].Path != factory {
		t.Fatalf("candidates %+v", list)
	}
	for _, p := range []string{r.other, r.media, factory + "/.."} {
		_, err = r.m.Validate(t.Context(), p)
		wantErr(t, err, model.ErrSandbox)
		_, err = r.m.SetLocation(t.Context(), p, "")
		wantErr(t, err, model.ErrSandbox)
	}
	_, err = r.m.prepare(r.other, "")
	wantErr(t, err, model.ErrSandbox)
	check()
	wantFiles(t, r.other, before...)
	wantFiles(t, r.media)

	_, err = r.m.SetLocation(t.Context(), factory, "")
	must(t, err)
	if p := r.place(); p.Root.Dir() != factory {
		t.Fatalf("place %+v", p)
	}
	wantFiles(t, r.other, before...)
}

func TestStorageMountInfo(t *testing.T) {
	for line, want := range map[string]Mount{
		`36 35 98:0 /mnt1 /mnt/a\040b rw,noatime master:1 - ext3 /dev/root rw,errors=continue`: {ID: 36, Device: "98:0", Root: "/mnt1", Point: "/mnt/a b", FSType: "ext3"},
		`37 35 0:52 / /media ro,relatime - nfs4 nas:/media rw`:                                 {ID: 37, Device: "0:52", Root: "/", Point: "/media", FSType: "nfs4", ReadOnly: true},
		`38 35 0:53 / /mnt/b rw shared:1 master:2 - cifs //nas/b ro`:                           {ID: 38, Device: "0:53", Root: "/", Point: "/mnt/b", FSType: "cifs", ReadOnly: true},
	} {
		if got, ok := parseMount(line); !ok || got != want {
			t.Errorf("%s: %+v", line, got)
		}
	}
	for _, line := range []string{"", "36 35 98:0 / /mnt rw", "x 35 98:0 / /mnt rw - ext4 a rw", "36 35 98:0 / /mnt rw -"} {
		if got, ok := parseMount(line); ok {
			t.Errorf("%q: %+v", line, got)
		}
	}
	// The mount id of a folder is in the mount table of the kernel.
	d, err := os.Open("/")
	must(t, err)
	defer d.Close()
	info, err := dirInfo(d)
	must(t, err)
	mounts, err := procMounts()
	must(t, err)
	if !slices.ContainsFunc(mounts, func(m Mount) bool { return m.ID == info.mountID && m.Point == "/" }) {
		t.Fatalf("mount %d of / is not in the table", info.mountID)
	}
}

// blockingNotifier holds every report until release closes.
type blockingNotifier struct {
	started chan struct{}
	release chan struct{}
}

func (b blockingNotifier) LiveStorageProblem(context.Context, string, string, int64, int64, time.Time) {
	b.started <- struct{}{}
	<-b.release
}

// Close at the shutdown (review of P8/P9, L-1): it waits for the report under way, starts none
// afterwards, and a sweep of an earlier location that outlives the pool writes no row, so nothing
// reaches the database after the server closed it.
func TestStorageCloseWaitsForReports(t *testing.T) {
	r := newRig(t).start()
	b := blockingNotifier{started: make(chan struct{}, 4), release: make(chan struct{})}
	r.m.o.Notifier = b
	r.set(func() { r.free = 40 * gb })
	r.check()
	<-b.started
	closed := make(chan struct{})
	go func() {
		r.m.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a report was under way")
	case <-time.After(100 * time.Millisecond):
	}
	close(b.release)
	<-closed
	r.set(func() { r.now, r.free = r.now.Add(time.Hour), 400*gb })
	r.check()
	r.set(func() { r.now, r.free = r.now.Add(time.Hour), 40*gb })
	r.check()
	select {
	case <-b.started:
		t.Fatal("a report started after Close")
	case <-time.After(100 * time.Millisecond):
	}
	// An earlier location left to clean up keeps its row after Close.
	_, err := r.db.Write.ExecContext(t.Context(), `INSERT INTO live_storage_cleanup (path, marker_id, fs_type, left_at)
		VALUES (?, '01KBFRZ0TSMARKER0000000009', 'ext4', 1)`, r.other)
	must(t, err)
	rows, err := liveq.New(r.db.Read).ListLiveStorageCleanup(t.Context())
	must(t, err)
	r.m.Cleaned(t.Context(), timeshift.Place{ID: rows[len(rows)-1].ID})
	if rows2, _ := liveq.New(r.db.Read).ListLiveStorageCleanup(t.Context()); len(rows2) != len(rows) {
		t.Errorf("Cleaned after Close deleted a row: %d of %d left", len(rows2), len(rows))
	}
}

// The minute check also asks whether a media folder or /config came to cover the location since it
// was chosen (review of P8/P9, L-6; of P9, N-2 and N-3): then it is unwritable, gets no probe and
// the report says why (media, not «check the permissions»); once that is undone it is ready again.
func TestStorageCheckMediaFolderLater(t *testing.T) {
	r := newRig(t).start()
	if l := r.check(); l.Health != HealthReady {
		t.Fatalf("health %s at the start", l.Health)
	}
	media := r.media
	r.set(func() { r.media = r.cache })
	if l := r.check(); l.Health != HealthUnwritable {
		t.Errorf("location below a media folder: health %s, want unwritable", l.Health)
	}
	r.wantNotice(model.LiveStorageReportMedia)
	r.set(func() { r.media = media })
	if l := r.check(); l.Health != HealthReady {
		t.Errorf("after the media folder went: health %s, want ready", l.Health)
	}
	// /config over the location, a new event after the quiet time.
	r.set(func() { r.now = r.now.Add(noticeQuiet) })
	config := r.m.o.ConfigDir
	r.m.o.ConfigDir = r.cache
	if l := r.check(); l.Health != HealthUnwritable {
		t.Errorf("location below /config: health %s, want unwritable", l.Health)
	}
	r.wantNotice(model.LiveStorageReportMedia)
	r.m.o.ConfigDir = config
	if l := r.check(); l.Health != HealthReady {
		t.Errorf("after /config went: health %s, want ready", l.Health)
	}
	if len(r.notices) != 0 {
		t.Errorf("further notice %+v", <-r.notices)
	}
}
