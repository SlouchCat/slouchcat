//go:build linux

package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// recordings is a server start of the location «Aufnahmen» on the folders and database of the rig.
func (r *rig) recordings(sandbox bool) *Recordings {
	r.t.Helper()
	rec := NewRecordings(r.db, r.options(sandbox))
	rec.m.info = r.info
	must(r.t, rec.Start(r.t.Context()))
	return rec
}

// recRows are the rows of the role recordings, by id.
func (r *rig) recRows() []liveq.LiveStorage {
	r.t.Helper()
	rows, err := liveq.New(r.db.Read).ListLiveStorageReadOnly(r.t.Context(), model.LiveStorageRoleRecordings)
	must(r.t, err)
	if row, err := liveq.New(r.db.Read).GetLiveStorageActive(r.t.Context(), model.LiveStorageRoleRecordings); err == nil {
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b liveq.LiveStorage) int { return int(a.ID - b.ID) })
	return rows
}

// recording inserts the row of a recording (being deleted, so it needs no profile) and returns its
// id.
func (r *rig) recording() string {
	r.t.Helper()
	id := ulid.Make().String()
	_, err := r.db.Write.ExecContext(r.t.Context(), `INSERT INTO live_recordings (id, kind, owner_age_limited, channel_name,
		core_start, core_end, pre_minutes, post_minutes, title, state, created_at, updated_at)
		VALUES (?, 'manual', 0, 'Test', 1, 2, 0, 0, 'Test', 'deleting', 1, 1)`, id)
	must(r.t, err)
	return id
}

// part inserts part seq of the recording id on the location storage.
func (r *rig) part(id string, seq int, storage, bytes int64) {
	r.t.Helper()
	_, err := r.db.Write.ExecContext(r.t.Context(), `INSERT INTO live_recording_parts (recording_id, seq, storage_id,
		started_at, bytes, state) VALUES (?, ?, ?, 1, ?, 'closed')`, id, seq, storage, bytes)
	must(r.t, err)
}

// writeFiles writes the files below dir with 10 bytes each.
func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, n)
		must(t, os.MkdirAll(filepath.Dir(p), 0o700))
		must(t, os.WriteFile(p, []byte("0123456789"), 0o600))
	}
}

// Z-3: there is no location of the factory. Nothing is created, new recordings find no place, and
// the administration shows none until a folder is chosen.
func TestStorageRecordingsNoFactoryLocation(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	if rows := r.recRows(); len(rows) != 0 {
		t.Fatalf("rows %+v", rows)
	}
	if _, err := os.Stat(filepath.Join(r.cache, "live", "recordings")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("folder of a factory: %v", err)
	}
	_, err := rec.Place()
	wantErr(t, err, dvr.ErrStorageMissing)
	_, err = rec.Lookup(1)
	wantErr(t, err, dvr.ErrNotFound)
	if h, _ := rec.Health(); h != HealthMissing {
		t.Fatalf("health %s", h)
	}
	st, err := rec.Storage(t.Context())
	must(t, err)
	if len(st.Locations) != 0 {
		t.Fatalf("locations %+v", st.Locations)
	}
	_, err = rec.Check(t.Context())
	wantErr(t, err, model.ErrNotFound)
	_, err = rec.SetCap(t.Context(), gb)
	var c *model.LiveConflictError
	if !errors.As(err, &c) || c.Reason != model.LiveConflictNoLocation {
		t.Fatalf("cap without a location: %v", err)
	}
	_, err = rec.DeleteOrphanRecordingFiles(t.Context(), 0)
	if !errors.As(err, &c) || c.Reason != model.LiveConflictNoLocation {
		t.Fatalf("orphans without a location: %v", err)
	}
	list, err := rec.Candidates(t.Context())
	must(t, err)
	if len(list) != 1 || list[0].Path != r.other {
		t.Fatalf("candidates %+v, want only the mounted folder", list)
	}
}

// AK-L-150, AK-L-216: the location «Aufnahmen» is set up beside «Timeshift» with a marker of its
// own (Z-15), the reserve max(20 GB, 5 %), no limit, and every file of a part is created relative
// to the folder opened in the check (0700, 0600).
func TestStorageRecordingsSetUp(t *testing.T) {
	r := newRig(t).start()
	rec := r.recordings(false)
	l, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if l.Role != model.LiveStorageRoleRecordings || l.Status != model.LiveStorageActive || l.Path != r.other ||
		*l.Reserve != (model.LiveStorageReserve{Bytes: 20 * gb, Pct: 5}) || l.ReserveBytes != 50*gb || l.CapBytes != 0 ||
		l.Health != HealthReady || l.UsedBytes != 0 {
		t.Fatalf("location %+v", l)
	}
	wantFiles(t, r.other, recordingsMarker)
	if fi, err := os.Stat(filepath.Join(r.other, recordingsMarker)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("marker %v %v", fi, err)
	}
	if ts := r.row(); ts.Role != model.LiveStorageRoleTimeshift || ts.Path != filepath.Join(r.cache, "live", "timeshift") {
		t.Fatalf("timeshift %+v", ts)
	}
	p, err := rec.Place()
	must(t, err)
	must(t, rec.Room(p, gb))
	root, err := rec.OpenRoot(p)
	must(t, err)
	must(t, root.Mkdir("01JD0000000000000000000000", 0o700))
	f, err := root.OpenFile("01JD0000000000000000000000/000001.ts", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	must(t, err)
	must(t, f.Close())
	must(t, root.Close())
	wantFiles(t, r.other, recordingsMarker, "01JD0000000000000000000000", "01JD0000000000000000000000/000001.ts")
	if roots, err := rec.Roots(t.Context()); err != nil || !slices.Equal(roots, []string{r.other}) {
		t.Fatalf("roots %v %v", roots, err)
	}

	// The reserve of the volume and the limit «insgesamt höchstens» each refuse a part.
	r.set(func() { r.free = 60 * gb })
	wantErr(t, rec.Room(p, 15*gb), dvr.ErrStorageFull)
	must(t, rec.Room(p, 5*gb))
	id := r.recording()
	r.part(id, 1, p.ID, 900)
	l, err = rec.SetCap(t.Context(), 1000)
	must(t, err)
	if l.CapBytes != 1000 || l.UsedBytes != 900 || l.CapReached {
		t.Fatalf("with the limit %+v", l)
	}
	must(t, rec.Room(p, 100))
	wantErr(t, rec.Room(p, 101), dvr.ErrStorageFull)
	if l := rec.m.location(); !l.CapReached || l.Health != HealthLow { // the limit is no state of the volume
		t.Fatalf("limit reached %+v", l)
	}
	_, err = rec.SetCap(t.Context(), -1)
	wantFieldOf(t, err, "capBytes", "out_of_range")
	_, err = rec.SetCap(t.Context(), 0)
	must(t, err)
	must(t, rec.Room(p, 5*gb))

	// A restart finds the location, its limit and its reserve again.
	again := r.recordings(false)
	if l := again.m.location(); l.Path != r.other || l.CapBytes != 0 || *l.Reserve != (model.LiveStorageReserve{Bytes: 20 * gb, Pct: 5}) {
		t.Fatalf("after a restart %+v", l)
	}
}

// LA-16 «nicht gleich Timeshift (Warnung)»: the folder of the location «Timeshift» passes not_same
// with a warning.
func TestStorageRecordingsWarnSameAsTimeshift(t *testing.T) {
	r := newRig(t).start()
	_, err := r.m.SetLocation(t.Context(), r.other, "")
	must(t, err)
	rec := r.recordings(false)
	v, err := rec.Validate(t.Context(), r.other)
	must(t, err)
	if c := checksOf(v)[model.LiveStorageCheckNotSame]; !v.OK || !c.OK || !c.Warning || c.Code != codeSameAsTimeshift {
		t.Fatalf("validation %+v", v)
	}
	_, err = rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	wantFiles(t, r.other, recordingsMarker, markerName)
	v, err = r.m.Validate(t.Context(), filepath.Join(r.cache, "live", "timeshift"))
	must(t, err)
	if c := checksOf(v)[model.LiveStorageCheckNotSame]; c.Warning {
		t.Fatalf("timeshift warns %+v", c)
	}
}

// AK-L-032, AK-L-262, AK-L-158 (CI part): a location that loses its marker, its mount or its
// folder is missing at once for a part and at the next check; nothing is written there, not even
// into the empty mount point, and after its return it is ready again.
func TestStorageRecordingsMissing(t *testing.T) {
	for name, lose := range map[string]func(r *rig, dir string) (restore func()){
		"marker removed": func(r *rig, dir string) func() {
			return move(r.t, filepath.Join(dir, recordingsMarker), filepath.Join(r.base, "aside"))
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
			r := newRig(t)
			rec := r.recordings(false)
			_, err := rec.SetLocation(t.Context(), r.other, "")
			must(t, err)
			p, err := rec.Place()
			must(t, err)
			restore := lose(r, r.other)
			before := files(t, r.base)
			_, err = rec.OpenRoot(p)
			wantErr(t, err, dvr.ErrStorageMissing)
			wantErr(t, rec.Room(p, 1), dvr.ErrStorageMissing)
			if h, _ := rec.Health(); h != HealthMissing {
				t.Fatalf("health %s", h)
			}
			_, err = rec.Place()
			wantErr(t, err, dvr.ErrStorageMissing)
			_, err = rec.Lookup(p.ID)
			wantErr(t, err, dvr.ErrStorageMissing)
			if l, err := rec.Check(t.Context()); err != nil || l.Health != HealthMissing {
				t.Fatalf("check %+v %v", l, err)
			}
			if after := files(t, r.base); !slices.Equal(after, before) {
				t.Fatalf("files %v, before %v", after, before)
			}
			restore()
			if l, err := rec.Check(t.Context()); err != nil || l.Health != HealthReady {
				t.Fatalf("back %+v %v", l, err)
			}
			root, err := rec.OpenRoot(p)
			must(t, err)
			must(t, root.Close())
		})
	}
}

// AK-L-159, E-28-51 (A), 11 10.5: a move keeps one location in use; the one before is read_only
// with its recordings (they play and are deleted there, a running one writes there to the end),
// and its row goes once no part points to it. Nothing is moved. A move back takes the row again.
func TestStorageRecordingsMoveReadOnly(t *testing.T) {
	r := newRig(t)
	third := r.third()
	rec := r.recordings(false)
	_, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	a, err := rec.Place()
	must(t, err)
	id := r.recording()
	r.part(id, 1, a.ID, 700)
	writeFiles(t, r.other, id+"/000001.ts", id+"/000001.idx")

	_, err = rec.SetLocation(t.Context(), third, "")
	must(t, err)
	b, err := rec.Place()
	must(t, err)
	if b.ID == a.ID || b.Root.Dir() != third {
		t.Fatalf("new place %+v", b)
	}
	rows := r.recRows()
	if len(rows) != 2 || rows[0].ID != a.ID || rows[0].Status != model.LiveStorageReadOnly || rows[1].Status != model.LiveStorageActive {
		t.Fatalf("rows %+v", rows)
	}
	if p, err := rec.Lookup(a.ID); err != nil || p != a {
		t.Fatalf("lookup %+v %v", p, err)
	}
	must(t, rec.Room(a, 1)) // a running recording writes there to the end
	root, err := rec.OpenRoot(a)
	must(t, err)
	must(t, root.Close())
	wrong, err := paths.NewRoot(third) // the id of one location with the folder of another
	must(t, err)
	_, err = rec.OpenRoot(dvr.Place{ID: a.ID, Root: wrong})
	wantErr(t, err, dvr.ErrStorageMissing)
	st, err := rec.Storage(t.Context())
	must(t, err)
	if len(st.Locations) != 2 || st.Locations[0].Path != third || st.Locations[0].Status != model.LiveStorageActive ||
		st.Locations[1].Path != r.other || st.Locations[1].Status != model.LiveStorageReadOnly || st.Locations[1].UsedBytes != 700 {
		t.Fatalf("storage %+v", st.Locations)
	}
	wantFiles(t, r.other, recordingsMarker, id, id+"/000001.idx", id+"/000001.ts")
	if roots, err := rec.Roots(t.Context()); err != nil || !slices.Equal(roots, []string{r.other, third}) {
		t.Fatalf("roots %v %v", roots, err)
	}

	// Back to the read_only folder: its row is in use again, with its parts.
	_, err = rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if p, err := rec.Place(); err != nil || p != a {
		t.Fatalf("back %+v %v", p, err)
	}
	_, err = rec.SetLocation(t.Context(), third, "")
	must(t, err)

	// While a part points to it, the read_only row stays; without one it goes, but only once no
	// recording asked for it in usedQuiet.
	r.set(func() { r.now = r.now.Add(time.Hour) })
	_, err = rec.Check(t.Context())
	must(t, err)
	if len(r.recRows()) != 2 {
		t.Fatalf("rows %+v", r.recRows())
	}
	_, err = r.db.Write.ExecContext(t.Context(), `DELETE FROM live_recordings WHERE id = ?`, id)
	must(t, err)
	_, err = rec.Lookup(a.ID)
	must(t, err)
	_, err = rec.Check(t.Context())
	must(t, err)
	if len(r.recRows()) != 2 {
		t.Fatal("the row went while a recording just asked for it")
	}
	r.set(func() { r.now = r.now.Add(usedQuiet) })
	_, err = rec.Check(t.Context())
	must(t, err)
	if rows := r.recRows(); len(rows) != 1 || rows[0].Path != third {
		t.Fatalf("rows %+v", rows)
	}
	_, err = rec.Lookup(a.ID)
	wantErr(t, err, dvr.ErrNotFound)
	wantFiles(t, r.other, recordingsMarker, id, id+"/000001.idx", id+"/000001.ts") // nothing is deleted
}

// A folder set up again under a new marker (its marker was lost, renewal) is the same folder: its
// parts go along. A recording that runs there under the old row writes on in the same folder: the
// old row stands for the new one, its new parts go over too, and it goes once nobody asks for it
// (review M-1, 11 10.4).
func TestStorageRecordingsSetUpAgain(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	_, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	a, err := rec.Place()
	must(t, err)
	id := r.recording()
	r.part(id, 1, a.ID, 700)
	must(t, os.Remove(filepath.Join(r.other, recordingsMarker)))
	if l, err := rec.Check(t.Context()); err != nil || l.Health != HealthMissing {
		t.Fatalf("check %+v %v", l, err)
	}
	wantErr(t, rec.Room(a, 1), dvr.ErrStorageMissing) // the running writer is in a gap
	v, err := rec.Validate(t.Context(), r.other)
	must(t, err)
	if v.Renewal == nil {
		t.Fatalf("validation %+v", v)
	}
	_, err = rec.SetLocation(t.Context(), r.other, "")
	wantFieldOf(t, err, "confirmation", "required")
	_, err = rec.SetLocation(t.Context(), r.other, v.Renewal.Confirmation)
	must(t, err)
	b, err := rec.Place()
	must(t, err)
	if b.ID == a.ID || b.Root.Dir() != r.other {
		t.Fatalf("place %+v", b)
	}
	partOn := func(seq int) (storage int64) {
		t.Helper()
		must(t, r.db.Read.QueryRowContext(t.Context(), `SELECT storage_id FROM live_recording_parts WHERE recording_id = ? AND seq = ?`,
			id, seq).Scan(&storage))
		return storage
	}
	if got := partOn(1); got != b.ID {
		t.Fatalf("part on %d, want %d", got, b.ID)
	}

	// The running writer still holds a: it gets room and the folder, and its next part, saved
	// under a, goes over with the next check.
	must(t, rec.Room(a, 1))
	root, err := rec.OpenRoot(a)
	must(t, err)
	must(t, root.Close())
	if p, err := rec.Lookup(a.ID); err != nil || p != b {
		t.Fatalf("lookup %+v %v", p, err)
	}
	r.part(id, 2, a.ID, 300)
	if l, err := rec.Check(t.Context()); err != nil || l.UsedBytes != 1000 || l.Health != HealthReady {
		t.Fatalf("check %+v %v", l, err)
	}
	if got := partOn(2); got != b.ID {
		t.Fatalf("part 2 on %d, want %d", got, b.ID)
	}
	st, err := rec.Storage(t.Context())
	must(t, err)
	if len(st.Locations) != 1 || st.Locations[0].Path != r.other {
		t.Fatalf("locations %+v", st.Locations) // the folder is listed once
	}
	if len(r.recRows()) != 2 {
		t.Fatalf("rows %+v: the old row went while the writer asks for it", r.recRows())
	}
	r.set(func() { r.now = r.now.Add(usedQuiet) })
	_, err = rec.Check(t.Context())
	must(t, err)
	if rows := r.recRows(); len(rows) != 1 || rows[0].ID != b.ID {
		t.Fatalf("rows %+v", rows)
	}
}

// Review M-4: the two roles probe under names of their own. A probe of «Timeshift» in the folder
// (here one that cannot go) never makes «Aufnahmen» unwritable.
func TestStorageRecordingsProbeOfItsOwn(t *testing.T) {
	r := newRig(t)
	must(t, os.Mkdir(filepath.Join(r.other, probeName), 0o700))
	rec := r.recordings(false)
	v, err := rec.Validate(t.Context(), r.other)
	must(t, err)
	if c := checksOf(v)[model.LiveStorageCheckWritable]; !c.OK {
		t.Fatalf("writable %+v", c)
	}
	l, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	if l.Health != HealthReady {
		t.Fatalf("location %+v", l)
	}
	if l, err := rec.Check(t.Context()); err != nil || l.Health != HealthReady {
		t.Fatalf("check %+v %v", l, err)
	}
	wantFiles(t, r.other, probeName, recordingsMarker)
}

// Review N-2: the errors of the location «Aufnahmen» say nothing of timeshift.
func TestStorageRecordingsErrorsOfTheRole(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	var errs []error
	_, err := rec.Place()
	errs = append(errs, err)
	_, err = rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	p, err := rec.Place()
	must(t, err)
	_, err = rec.SetCap(t.Context(), 1)
	must(t, err)
	errs = append(errs, rec.Room(p, 2))
	_, err = rec.SetCap(t.Context(), 0)
	must(t, err)
	r.set(func() { r.free = gb })
	errs = append(errs, rec.Room(p, 1))
	r.set(func() { r.free = 400 * gb })
	back := move(t, filepath.Join(r.other, recordingsMarker), filepath.Join(r.base, "aside"))
	errs = append(errs, rec.Room(p, 1))
	_, err = rec.Place()
	errs = append(errs, err)
	_, err = rec.OpenRoot(p)
	errs = append(errs, err)
	back()
	for i, err := range errs {
		if err == nil || strings.Contains(err.Error(), "timeshift") || !errors.Is(err, dvr.ErrStorageFull) && !errors.Is(err, dvr.ErrStorageMissing) {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// Review N-3: a root opened by a step the caller gave up on is closed, not left open.
func TestStorageRecordingsOpenRootGivenUp(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	_, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	p, err := rec.Place()
	must(t, err)
	rec.m.stepTimeout, rec.m.hangLimit = 200*time.Millisecond, time.Hour
	// Without the collector no finalizer closes a lost root behind the test's back.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	gate := make(chan struct{})
	var once sync.Once
	rec.m.info = func(d *os.File) (folderInfo, error) {
		once.Do(func() { <-gate })
		return r.info(d)
	}
	_, err = rec.OpenRoot(p)
	wantErr(t, err, dvr.ErrStorageMissing)
	close(gate)
	r.wait("the step to end", func() bool { return rec.m.worker(r.other).since.Load() == 0 })
	r.wait("the root to be closed", func() bool { return openFDs(t, r.other) == 0 })
}

// openFDs counts the descriptors of this process on dir.
func openFDs(t *testing.T, dir string) int {
	t.Helper()
	names, err := os.ReadDir("/proc/self/fd")
	must(t, err)
	n := 0
	for _, e := range names {
		if target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); err == nil && target == dir {
			n++
		}
	}
	return n
}

// Review N-1 and N-7: right before the files go, the row is asked again and the marker is checked
// again: a folder that got its recording since the count, or a location that carries another
// marker since, loses nothing.
func TestStorageRecordingsOrphanChecksAgain(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	_, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	first, second := ulid.Make().String(), ulid.Make().String()
	writeFiles(t, r.other, first+"/000001.ts", second+"/000001.ts")
	list, err := rec.m.findOrphans(t.Context())
	must(t, err)
	if len(list) != 2 {
		t.Fatalf("orphans %+v", list)
	}
	all := files(t, r.other)
	_, err = r.db.Write.ExecContext(t.Context(), `INSERT INTO live_recordings (id, kind, owner_age_limited, channel_name,
		core_start, core_end, pre_minutes, post_minutes, title, state, created_at, updated_at)
		VALUES (?, 'manual', 0, 'Test', 1, 2, 0, 0, 'Test', 'deleting', 1, 1)`, first)
	must(t, err)
	marker := filepath.Join(r.other, recordingsMarker)
	old, err := os.ReadFile(marker)
	must(t, err)
	must(t, os.WriteFile(marker, []byte(ulid.Make().String()), 0o600))
	del, err := rec.m.removeOrphans(t.Context(), list)
	if del.Files != 0 || err == nil {
		t.Fatalf("deleted %+v %v under another marker", del, err)
	}
	if got := files(t, r.other); !slices.Equal(got, all) {
		t.Fatalf("files %v, want %v", got, all)
	}
	must(t, os.WriteFile(marker, old, 0o600))
	del, err = rec.m.removeOrphans(t.Context(), list)
	must(t, err)
	if del.Files != 1 {
		t.Fatalf("deleted %+v", del)
	}
	wantFiles(t, r.other, recordingsMarker, first, first+"/000001.ts")
}

// Review N-7: in sandbox mode a location outside the cache gives no place, even with a health that
// says ready (a check that has not run yet).
func TestSandboxRecordingsLookupOutsideCache(t *testing.T) {
	r := newRig(t)
	_, err := r.recordings(false).SetLocation(t.Context(), r.other, "")
	must(t, err)
	rec := r.recordings(true)
	rec.m.mu.Lock()
	rec.m.cur.Health = HealthReady
	id := rec.m.cur.ID
	rec.m.mu.Unlock()
	_, err = rec.Lookup(id)
	wantErr(t, err, dvr.ErrStorageMissing)
	wantErr(t, err, model.ErrSandbox)
}

// AK-L-156, AK-L-277 (CI part), AK-L-261, 11 10.7: files of the own pattern without a recording are
// only counted, at the start, daily and on «Jetzt prüfen», never deleted on their own; the command
// deletes them only with their number, file by file, and leaves every foreign file, every file of a
// recording with a row, everything of another pattern and the target of a symlink.
func TestStorageRecordingsOrphans(t *testing.T) {
	r := newRig(t)
	rec := r.recordings(false)
	_, err := rec.SetLocation(t.Context(), r.other, "")
	must(t, err)
	kept, lone, mixed := r.recording(), ulid.Make().String(), ulid.Make().String()
	writeFiles(t, r.other, kept+"/000001.ts", kept+"/000001.idx", kept+"/notes.txt",
		lone+"/000001.ts", lone+"/000001.idx", lone+"/000002.ts",
		mixed+"/000001.ts", mixed+"/notes.txt",
		"stuff/000001.ts", "000001.ts")
	writeFiles(t, r.media, "film/000001.ts")
	link := ulid.Make().String()
	must(t, os.Symlink(filepath.Join(r.media, "film"), filepath.Join(r.other, link)))
	inside := ulid.Make().String() // a symlink to an orphan of the location itself counts nothing twice
	must(t, os.Symlink(lone, filepath.Join(r.other, inside)))
	all := files(t, r.base)

	// Counted, never deleted: at the start, by the check, after the restart, after a day.
	for i, count := range []func(){
		func() { rec = r.recordings(false) },
		func() { _, err := rec.Check(t.Context()); must(t, err) },
		func() { r.set(func() { r.now = r.now.Add(orphanEvery) }); must(t, rec.m.check(t.Context())) },
	} {
		count()
		st, err := rec.Storage(t.Context())
		must(t, err)
		if st.Orphans.RecordingFiles != 4 || st.Orphans.RecordingBytes != 40 {
			t.Fatalf("%d: orphans %+v", i, st.Orphans)
		}
		if got := files(t, r.base); !slices.Equal(got, all) {
			t.Fatalf("%d: files %v, want %v", i, got, all)
		}
	}

	_, err = rec.DeleteOrphanRecordingFiles(t.Context(), 3)
	var c *model.LiveConflictError
	if !errors.As(err, &c) || c.Reason != model.LiveConflictOrphansChanged || c.Files != 4 {
		t.Fatalf("wrong number: %v", err)
	}
	if got := files(t, r.base); !slices.Equal(got, all) {
		t.Fatalf("files %v after a wrong number", got)
	}
	del, err := rec.DeleteOrphanRecordingFiles(t.Context(), 4)
	must(t, err)
	if del != (model.LiveOrphanRecordingsDeleted{Files: 4, Bytes: 40}) {
		t.Fatalf("deleted %+v", del)
	}
	want := []string{recordingsMarker, "000001.ts", link, inside, kept, kept + "/000001.idx", kept + "/000001.ts", kept + "/notes.txt",
		mixed, mixed + "/notes.txt", "stuff", "stuff/000001.ts"}
	slices.Sort(want)
	wantFiles(t, r.other, want...)
	wantFiles(t, r.media, "film", "film/000001.ts")
	st, err := rec.Storage(t.Context())
	must(t, err)
	if st.Orphans.RecordingFiles != 0 {
		t.Fatalf("orphans after %+v", st.Orphans)
	}
}

// Rule 13, Z-2, R13-2: in sandbox mode the only candidate is <cache>/live/recordings, created by
// the server with 0700; every other folder is refused before it is touched, and a location outside
// the cache stored by a server before (a copied database) stays missing: no place, no root, no
// write.
func TestSandboxRecordingsLocationStaysInCache(t *testing.T) {
	r := newRig(t)
	_, err := r.recordings(false).SetLocation(t.Context(), r.other, "")
	must(t, err)
	done := untouched(t, r.other, r.media, r.config)
	rec := r.recordings(true)
	cache := filepath.Join(r.cache, "live", "recordings")
	list, err := rec.Candidates(t.Context())
	must(t, err)
	if len(list) != 1 || list[0].Path != cache {
		t.Fatalf("candidates %+v", list)
	}
	if h, _ := rec.Health(); h != HealthMissing {
		t.Fatalf("health of the stored location %s", h)
	}
	_, err = rec.Place()
	wantErr(t, err, dvr.ErrStorageMissing)
	stored := r.recRows()[0]
	_, err = rec.Lookup(stored.ID)
	wantErr(t, err, dvr.ErrStorageMissing)
	root, err := paths.NewRoot(r.other)
	must(t, err)
	_, err = rec.OpenRoot(dvr.Place{ID: stored.ID, Root: root})
	wantErr(t, err, dvr.ErrStorageMissing)
	_, err = rec.Validate(t.Context(), r.other)
	wantErr(t, err, model.ErrSandbox)
	_, err = rec.SetLocation(t.Context(), r.other, "")
	wantErr(t, err, model.ErrSandbox)
	_, err = rec.Validate(t.Context(), r.third())
	wantErr(t, err, model.ErrSandbox)
	done()

	l, err := rec.SetLocation(t.Context(), cache, "")
	must(t, err)
	if l.Path != cache || l.Health != HealthReady {
		t.Fatalf("location %+v", l)
	}
	if fi, err := os.Stat(cache); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder %v %v", fi, err)
	}
	p, err := rec.Place()
	must(t, err)
	root2, err := rec.OpenRoot(p)
	must(t, err)
	must(t, root2.Close())
}

// Rule 13, Z-2: in sandbox mode the deletion of orphan files is refused as a whole while a location
// lies outside the cache; nothing is deleted there.
func TestSandboxRecordingOrphansRefused(t *testing.T) {
	r := newRig(t)
	_, err := r.recordings(false).SetLocation(t.Context(), r.other, "")
	must(t, err)
	orphan := ulid.Make().String()
	writeFiles(t, r.other, orphan+"/000001.ts")
	all := files(t, r.other)
	rec := r.recordings(true)
	_, err = rec.DeleteOrphanRecordingFiles(t.Context(), 0)
	wantErr(t, err, model.ErrSandbox)
	_, err = rec.DeleteOrphanRecordingFiles(t.Context(), 1)
	wantErr(t, err, model.ErrSandbox)
	if got := files(t, r.other); !slices.Equal(got, all) {
		t.Fatalf("files %v, want %v", got, all)
	}
}
