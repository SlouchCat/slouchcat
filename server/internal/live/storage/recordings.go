package storage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The location «Aufnahmen» (concept 28 stage 5, 11-dvr.md 10, 07 3.1, 15 LA-16, T-25). It is a
// Manager of the role recordings, with these differences to «Timeshift»:
//
//   - There is no location of the factory: no row until the administrator chooses a folder
//     (interpretation Z-3). Without one, Place answers dvr.ErrStorageMissing, so an instant recording
//     is refused and a planned one fails before its hold (Z-24). In sandbox mode the only candidate
//     is <cache>/live/recordings, created with 0700, and every other folder is model.ErrSandbox; a
//     stored location outside the cache stays missing (Z-2, rule 13).
//   - The marker is .slouchcat-live-store (Z-15), the reserve the larger of 20 GB and 5 % (11 8.3),
//     and the limit «insgesamt höchstens» (cap_bytes, none from the factory) holds per location:
//     above it no new part.
//   - A move makes the location in use read_only: its recordings play and are deleted there, a
//     running one writes its parts there to the end, and its row goes once no part points to it
//     (E-28-51 (A), 11 10.5). Every part keeps its location. Nothing is ever moved (LTV-019.X-03).
//   - Files of the own pattern (<recording-ulid>/<seq:06>.ts|idx) whose recording has no row are
//     orphans: only counted, daily in the check of the Manager and on «Jetzt prüfen» (Z-4), and
//     deleted only by DeleteOrphanRecordingFiles with their number (E-28-45 (A), 11 10.7). A file of
//     a recording with a row and a file of another pattern are never touched.

// usedQuiet is how long a read_only location without parts stays after a recording last asked
// for it: a recording that started there just before the move may not have written its first part
// yet. A writer in a gap asks every 30 s (dvr.StorageRetry).
const usedQuiet = 2 * time.Minute

// capQuiet: the limit «insgesamt höchstens» refused a part in this time (capReached).
const capQuiet = 2 * time.Minute

// orphanEvery is the daily count of the orphan files (Z-4).
const orphanEvery = 24 * time.Hour

// The own pattern below the location «Aufnahmen» (11 10.2): a folder per recording named by its
// ULID, the parts and their indexes named by their number.
var (
	recordingDirPattern  = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	recordingFilePattern = regexp.MustCompile(`^[0-9]{6}\.(ts|idx)$`)
)

func isRecordingDir(name string) bool  { return recordingDirPattern.MatchString(name) }
func isRecordingFile(name string) bool { return recordingFilePattern.MatchString(name) }

// recState is what the Manager of the role recordings keeps besides the locations.
type recState struct {
	mu       sync.Mutex
	used     map[int64]time.Time // when a recording last asked for a location
	capAt    time.Time           // when the limit last refused a part
	orphanAt time.Time           // the last count of the orphan files; zero = none yet
	orphans  orphanCount
}

type orphanCount struct {
	files int
	bytes int64
}

// Recordings keeps the location «Aufnahmen». It fulfils dvr.Space and
// api.LiveRecordingStorageService; its methods may be called from any goroutine. Call Start before
// the planner, then run Run.
type Recordings struct{ m *Manager }

var _ dvr.Space = (*Recordings)(nil)

// NewRecordings returns the keeper of the location «Aufnahmen» over db. o.Sandbox and o.MediaRoots
// are as compulsory as for New: without them nothing keeps the location out of a media folder or,
// in sandbox mode, inside the cache.
func NewRecordings(db *store.DB, o Options) *Recordings {
	m := newManager(db, o, roleRecordings)
	m.rec = &recState{used: map[int64]time.Time{}}
	return &Recordings{m: m}
}

// Start loads the locations and checks them; it creates none (Z-3).
func (r *Recordings) Start(ctx context.Context) error { return r.m.Start(ctx) }

// Run checks the locations every minute, counts the orphan files daily and removes the row of a
// read_only location that holds no part any more, until ctx ends.
func (r *Recordings) Run(ctx context.Context) { r.m.Run(ctx) }

// Close ends the reports under way at the shutdown, after Run.
func (r *Recordings) Close() { r.m.Close() }

// Health is the health of the location in use and since when; missing without one (Z-3).
func (r *Recordings) Health() (string, time.Time) {
	if r.m.snapshot().ID == 0 {
		return HealthMissing, time.Time{}
	}
	return r.m.Health()
}

// Roots answers the folders of every location «Aufnahmen», in use and read_only, from the
// database: package library refuses them and everything below or above them as a library root
// (AK-L-148, library.WithLiveRecordingRoots).
func (r *Recordings) Roots(ctx context.Context) ([]string, error) {
	return r.m.read.ListLiveStorageRolePaths(ctx, model.LiveStorageRoleRecordings)
}

// --- dvr.Space -----------------------------------------------------------------------------------

func (r *Recordings) touch(id int64) {
	if id == 0 {
		return
	}
	now := r.m.o.Now()
	r.m.rec.mu.Lock()
	r.m.rec.used[id] = now
	r.m.rec.mu.Unlock()
}

// errRecordingsNotResponding is the error of a step on the location «Aufnahmen» that hangs.
var errRecordingsNotResponding = errors.New("live storage: the location «Aufnahmen» does not respond")

// dvrErr makes an error of the Manager one of dvr: its own errors of the role already are (full,
// missing), anything else is missing.
func dvrErr(err error) error {
	switch {
	case err == nil, errors.Is(err, dvr.ErrStorageFull), errors.Is(err, dvr.ErrStorageMissing):
		return err
	default:
		return errors.Join(dvr.ErrStorageMissing, err)
	}
}

// Place returns the location in use for new recordings, or dvr.ErrStorageMissing while there is
// none (Z-3) or it is missing, unwritable or does not answer (Z-24).
func (r *Recordings) Place() (dvr.Place, error) {
	p, err := r.m.Place()
	if err != nil {
		return dvr.Place{}, dvrErr(err)
	}
	r.touch(p.ID)
	return dvr.Place{ID: p.ID, Root: p.Root}, nil
}

// lookup returns the location id: the one in use or a read_only one. A read_only row of the folder
// in use under another marker is that folder set up again (renewal): it stands for the location in
// use, so a recording that started there writes on (review M-1, 11 10.4).
func (m *Manager) lookup(id int64) (Location, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id != 0 && id == m.cur.ID {
		return m.cur, true
	}
	loc, ok := m.old[id]
	if ok && m.aliasLocked(loc) {
		return m.cur, true
	}
	return loc, ok
}

// aliasLocked reports whether the read_only loc is the folder in use under its marker before a
// renewal. Called under mu.
func (m *Manager) aliasLocked(loc Location) bool {
	return m.cur.ID != 0 && loc.ID != m.cur.ID && loc.Path == m.cur.Path && loc.MarkerID != m.cur.MarkerID
}

// resolve is p with the id of the location it stands for (lookup).
func (m *Manager) resolve(p dvr.Place) timeshift.Place {
	if loc, ok := m.lookup(p.ID); ok {
		return timeshift.Place{ID: loc.ID, Root: p.Root}
	}
	return timeshift.Place{ID: p.ID, Root: p.Root}
}

// Lookup returns the place of the row id, also of a read_only location; dvr.ErrNotFound for an
// unknown row, dvr.ErrStorageMissing for a location that is missing, unwritable or, in sandbox
// mode, outside the cache.
func (r *Recordings) Lookup(id int64) (dvr.Place, error) {
	loc, ok := r.m.lookup(id)
	if !ok {
		return dvr.Place{}, fmt.Errorf("live storage %d: %w", id, dvr.ErrNotFound)
	}
	r.touch(id)
	if err := r.m.allowed(loc.Path); err != nil {
		return dvr.Place{}, errors.Join(dvr.ErrStorageMissing, err)
	}
	if !usable(loc.Health) {
		return dvr.Place{}, fmt.Errorf("live storage %d %s: %w", id, loc.Health, dvr.ErrStorageMissing)
	}
	root, err := paths.NewRoot(loc.Path)
	if err != nil {
		return dvr.Place{}, errors.Join(dvr.ErrStorageMissing, err)
	}
	return dvr.Place{ID: loc.ID, Root: root}, nil
}

// OpenRoot checks marker, file system and mount of p and returns its folder opened in the same
// step (10.3): every file of a part is created relative to it. In sandbox mode only a place below
// the cache opens (Z-2). The error wraps dvr.ErrStorageMissing.
func (r *Recordings) OpenRoot(p dvr.Place) (*os.Root, error) {
	m := r.m
	loc, ok := m.lookup(p.ID)
	if !ok || loc.Path != p.Root.Dir() {
		return nil, fmt.Errorf("live storage %d: %w", p.ID, dvr.ErrStorageMissing)
	}
	r.touch(p.ID)
	if !usable(loc.Health) {
		return nil, fmt.Errorf("live storage %d %s: %w", p.ID, loc.Health, dvr.ErrStorageMissing)
	}
	// A root that comes back after the caller gave up is closed (stepOwned), never left open.
	root, err := stepOwned(m, loc.Path, func(context.Context) (*os.Root, error) {
		f, err := m.openFolder(loc.Path)
		if err != nil {
			return nil, err
		}
		if _, err := m.verifyFolder(f, loc); err != nil {
			f.close()
			return nil, err
		}
		return f.r, nil
	}, func(r *os.Root) { _ = r.Close() })
	if hangs(err) {
		m.hanging(loc.ID, loc.Path)
	}
	if err != nil {
		if !hangs(err) && !errors.Is(err, model.ErrSandbox) {
			m.found(loc.ID, HealthMissing, 0, 0)
		}
		return nil, errors.Join(dvr.ErrStorageMissing, err)
	}
	return root, nil
}

// Room checks p before need more bytes: marker, file system and mount, the reserve of the volume
// and the limit «insgesamt höchstens» of the location. The error wraps dvr.ErrStorageFull or
// dvr.ErrStorageMissing.
func (r *Recordings) Room(p dvr.Place, need int64) error {
	r.touch(p.ID)
	_, err := r.m.Room(r.m.resolve(p), need)
	return dvrErr(err)
}

// Failed reports a write error on p: the location in use takes its health (full on ENOSPC,
// unwritable otherwise) and the administrators get the notice «Speicher».
func (r *Recordings) Failed(p dvr.Place, err error) {
	r.m.Failed(r.m.resolve(p), err)
}

// capRoom refuses need more bytes above the limit «insgesamt höchstens» of loc (11 8.3), the role
// recordings only; the bytes are the secured ones of its parts.
func (m *Manager) capRoom(loc Location, need int64) error {
	if m.role.factory || loc.CapBytes <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	used, err := m.read.SumLiveRecordingPartBytesAt(ctx, loc.ID)
	if err != nil {
		m.o.Logger.Warn("live storage: bytes of the recordings not read", "location_id", loc.ID, "err", err)
		return nil // the reserve still holds
	}
	if used+max(need, 0) <= loc.CapBytes {
		return nil
	}
	m.rec.mu.Lock()
	m.rec.capAt = m.o.Now()
	m.rec.mu.Unlock()
	return fmt.Errorf("live storage %d: %d bytes of %d used: %w", loc.ID, used, loc.CapBytes, m.role.full)
}

// --- the locations ------------------------------------------------------------------------------

// loadReadOnly takes the read_only locations from the database. Called under setMu.
func (m *Manager) loadReadOnly(ctx context.Context) error {
	rows, err := m.read.ListLiveStorageReadOnly(ctx, m.role.name)
	if err != nil {
		return fmt.Errorf("live storage: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.old)
	for _, r := range rows {
		m.old[r.ID] = fromRow(r)
	}
	return nil
}

// useRecordings makes loc the location «Aufnahmen» in use (11 10.5). The location before becomes
// read_only. A read_only location of the same folder and marker becomes the one in use again; one
// of the same folder under another marker (the folder set up again, renewal) hands its parts over,
// because they lie in that folder or nowhere. Its row stays as an alias of the location in use
// (lookup) until no recording asks for it any more: a recording that runs there keeps writing parts
// under it, and checkRecordings hands them over too (review M-1). Called under setMu.
func (m *Manager) useRecordings(ctx context.Context, loc Location) error {
	row, err := m.insertRecordings(ctx, loc)
	if err != nil {
		return fmt.Errorf("live storage: save location: %w", err)
	}
	free, total, _ := m.free(row.Path)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 && m.cur.ID != row.ID {
		m.cur.Status = model.LiveStorageReadOnly
		m.old[m.cur.ID] = m.cur
	}
	delete(m.old, row.ID)
	m.cur = fromRow(row)
	clear(m.notified)
	m.reportLocked(free, total)
	return nil
}

func (m *Manager) insertRecordings(ctx context.Context, loc Location) (liveq.LiveStorage, error) {
	tx, err := m.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return liveq.LiveStorage{}, err
	}
	defer func() { _ = tx.Rollback() }() // without effect after the commit
	q := liveq.New(tx)
	if err := q.SetLiveStorageReadOnly(ctx, m.role.name); err != nil {
		return liveq.LiveStorage{}, err
	}
	same, err := q.ListLiveStorageAtPath(ctx, liveq.ListLiveStorageAtPathParams{Role: m.role.name, Path: loc.Path})
	if err != nil {
		return liveq.LiveStorage{}, err
	}
	var row liveq.LiveStorage
	if i := slices.IndexFunc(same, func(r liveq.LiveStorage) bool { return r.MarkerID == loc.MarkerID }); i >= 0 {
		row, err = q.ReactivateLiveStorage(ctx, liveq.ReactivateLiveStorageParams{ID: same[i].ID, FsType: loc.FSType,
			DeviceNo: nullInt(loc.DeviceNo), ReserveBytes: loc.ReserveBytes, ReservePct: nullInt(int64(loc.ReservePct)),
			CapBytes: nullInt(loc.CapBytes), Health: loc.Health, HealthSince: loc.HealthSince.UnixMilli(),
			CheckedAt: loc.CheckedAt.UnixMilli()})
	} else {
		var id int64
		if id, err = q.NextLiveStorageID(ctx); err == nil {
			row, err = q.InsertLiveStorage(ctx, liveq.InsertLiveStorageParams{ID: id, Role: loc.Role, Path: loc.Path,
				MarkerID: loc.MarkerID, FsType: loc.FSType, DeviceNo: nullInt(loc.DeviceNo), ReserveBytes: loc.ReserveBytes,
				ReservePct: nullInt(int64(loc.ReservePct)), CapBytes: nullInt(loc.CapBytes), Health: loc.Health,
				HealthSince: loc.HealthSince.UnixMilli(), CheckedAt: loc.CheckedAt.UnixMilli(), CreatedAt: loc.CreatedAt.UnixMilli()})
		}
	}
	if err != nil {
		return liveq.LiveStorage{}, err
	}
	for _, s := range same {
		if s.ID == row.ID {
			continue
		}
		if err := q.MoveLiveRecordingPartsToStorage(ctx, liveq.MoveLiveRecordingPartsToStorageParams{ToID: row.ID, FromID: s.ID}); err != nil {
			return liveq.LiveStorage{}, err
		}
	}
	return row, tx.Commit()
}

// checkRecordings checks the read_only locations, removes the row of one that holds no part any
// more and that no recording asked for in usedQuiet, and counts the orphan files once a day
// (Z-4). An alias of the location in use (renewal) hands over the parts written under it since.
// Called under setMu, at the end of check.
func (m *Manager) checkRecordings(ctx context.Context) {
	m.mu.Lock()
	old := slices.Collect(maps.Values(m.old))
	cur := m.cur
	aliases := map[int64]bool{}
	for _, loc := range old {
		aliases[loc.ID] = m.aliasLocked(loc)
	}
	m.mu.Unlock()
	now := m.o.Now()
	for _, loc := range old {
		if aliases[loc.ID] {
			if err := liveq.New(m.db.Write).MoveLiveRecordingPartsToStorage(ctx, liveq.MoveLiveRecordingPartsToStorageParams{
				ToID: cur.ID, FromID: loc.ID}); err != nil {
				m.o.Logger.WarnContext(ctx, "live storage: parts of a renewed location", "location_id", loc.ID, "err", err)
			}
		}
		m.rec.mu.Lock()
		used := m.rec.used[loc.ID]
		m.rec.mu.Unlock()
		if now.Sub(used) >= usedQuiet {
			n, err := liveq.New(m.db.Write).DeleteLiveStorageReadOnlyEmpty(ctx, loc.ID)
			if err != nil {
				m.o.Logger.WarnContext(ctx, "live storage: read only location", "location_id", loc.ID, "err", err)
			}
			if n > 0 {
				m.mu.Lock()
				delete(m.old, loc.ID)
				m.mu.Unlock()
				continue
			}
		}
		if !aliases[loc.ID] { // its marker is gone for good; the location in use is checked
			m.checkReadOnly(ctx, loc)
		}
	}
	m.rec.mu.Lock()
	due := m.rec.orphanAt.IsZero() || now.Sub(m.rec.orphanAt) >= orphanEvery
	m.rec.mu.Unlock()
	if due {
		m.countOrphans(ctx)
	}
}

// checkReadOnly checks a read_only location like the one in use and saves its health; it reports
// nothing, the notice «Speicher» is that of the location in use.
func (m *Manager) checkReadOnly(ctx context.Context, loc Location) {
	e, err := step(m, loc.Path, func(ctx context.Context) (examined, error) { return m.examine(ctx, loc) })
	if hangs(err) {
		return
	}
	m.mu.Lock()
	cur, ok := m.old[loc.ID]
	if ok {
		cur.DeviceNo, cur.CheckedAt = e.dev, m.o.Now()
		if cur.Health != e.health {
			cur.Health, cur.HealthSince = e.health, cur.CheckedAt
		}
		m.old[loc.ID] = cur
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	if err := liveq.New(m.db.Write).UpdateLiveStorageCheck(ctx, liveq.UpdateLiveStorageCheckParams{ID: cur.ID,
		DeviceNo: nullInt(cur.DeviceNo), Health: cur.Health, HealthSince: cur.HealthSince.UnixMilli(),
		CheckedAt: cur.CheckedAt.UnixMilli()}); err != nil {
		m.o.Logger.WarnContext(ctx, "live storage: save check", "location_id", cur.ID, "err", err)
	}
}

// locations are the location in use (if any) and the read_only ones, by id.
func (m *Manager) locations() []Location {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := slices.SortedFunc(maps.Values(m.old), func(a, b Location) int { return cmp.Compare(a.ID, b.ID) })
	old = slices.DeleteFunc(old, m.aliasLocked) // the folder in use, listed once
	if m.cur.ID == 0 {
		return old
	}
	return append([]Location{m.cur}, old...)
}

// --- the administration -----------------------------------------------------------------------

// describe is loc for the administration: free space now, the bytes of its parts, its limit.
func (m *Manager) describe(ctx context.Context, loc Location) model.LiveStorageLocation {
	status := model.LiveStorageActive
	if loc.ID != 0 && loc.ID != m.snapshot().ID {
		status = model.LiveStorageReadOnly
	}
	out := model.LiveStorageLocation{Role: m.role.name, Status: status, Path: loc.Path, FSType: loc.FSType,
		Health: loc.Health, HealthSince: loc.HealthSince, LastCheck: loc.CheckedAt, ReserveBytes: loc.ReserveBytes,
		CapBytes: loc.CapBytes}
	if loc.ID == 0 {
		return out
	}
	out.Reserve = &model.LiveStorageReserve{Bytes: loc.ReserveBytes, Pct: loc.ReservePct}
	if loc.Health != HealthMissing && m.allowed(loc.Path) == nil {
		if free, total, err := m.free(loc.Path); err == nil {
			out.FreeBytes, out.TotalBytes, out.ReserveBytes = toInt64(free), toInt64(total), reserveOf(loc, total)
		}
	}
	if used, err := m.read.SumLiveRecordingPartBytesAt(ctx, loc.ID); err == nil {
		out.UsedBytes = used
	}
	if status == model.LiveStorageActive {
		m.rec.mu.Lock()
		out.CapReached = !m.rec.capAt.IsZero() && m.o.Now().Sub(m.rec.capAt) < capQuiet
		m.rec.mu.Unlock()
	}
	out.NotResponding = m.notResponding(loc.Path)
	return out
}

// recordingsStorage answers the locations «Aufnahmen» (the one in use first, then the read_only
// ones), the orphan files and the use per account: sums only.
func (m *Manager) recordingsStorage(ctx context.Context) (model.LiveStorage, error) {
	var out model.LiveStorage
	for _, loc := range m.locations() {
		out.Locations = append(out.Locations, m.describe(ctx, loc))
	}
	m.rec.mu.Lock()
	out.Orphans = model.LiveStorageOrphans{RecordingFiles: m.rec.orphans.files, RecordingBytes: m.rec.orphans.bytes,
		LastCleanup: m.rec.orphanAt}
	m.rec.mu.Unlock()
	if m.o.Accounts != nil {
		accounts, err := m.o.Accounts(ctx)
		if err != nil {
			return model.LiveStorage{}, fmt.Errorf("live storage: use per account: %w", err)
		}
		out.Accounts = accounts
	}
	return out, nil
}

// codeSameAsTimeshift is the warning of not_same: the folder is that of the location «Timeshift»
// or holds it or lies in it (10.3, LA-16 «Warnung, kein Fehler»).
const codeSameAsTimeshift = "timeshift"

// warnTimeshift marks a passed check not_same with the warning codeSameAsTimeshift when path
// shares a folder with the location «Timeshift».
func (m *Manager) warnTimeshift(ctx context.Context, v *model.LiveStorageValidation, path string, mounts []Mount) {
	ts, err := m.read.GetLiveStorageActive(ctx, model.LiveStorageRoleTimeshift)
	if err != nil || !shares(path, ts.Path, mounts) {
		return
	}
	for i, c := range v.Checks {
		if c.Name == model.LiveStorageCheckNotSame && c.OK {
			v.Checks[i].Warning, v.Checks[i].Code = true, codeSameAsTimeshift
		}
	}
}

// Storage answers the locations «Aufnahmen» with their health and use, the orphan files and the
// use per account.
func (r *Recordings) Storage(ctx context.Context) (model.LiveStorage, error) { return r.m.Storage(ctx) }

// Candidates answers the writable mounted folders the location may move to; in sandbox mode only
// <cache>/live/recordings (Z-2).
func (r *Recordings) Candidates(ctx context.Context) ([]model.LiveStorageCandidate, error) {
	return r.m.Candidates(ctx)
}

// Validate runs the checks of LA-16 for path; a folder of the location «Timeshift» passes not_same
// with the warning «timeshift». In sandbox mode a folder outside the cache is model.ErrSandbox.
func (r *Recordings) Validate(ctx context.Context, path string) (model.LiveStorageValidation, error) {
	return r.m.Validate(ctx, path)
}

// SetLocation makes path the location in use after every check passed; the one before becomes
// read_only (E-28-51 (A)).
func (r *Recordings) SetLocation(ctx context.Context, path, confirmation string) (model.LiveStorageLocation, error) {
	return r.m.SetLocation(ctx, path, confirmation)
}

// SetReserve changes the reserve of the locations «Aufnahmen» (LTV-019.13).
func (r *Recordings) SetReserve(ctx context.Context, u model.LiveStorageReserveUpdate) (model.LiveStorageLocation, error) {
	return r.m.SetReserve(ctx, u)
}

// SetCap sets the limit «insgesamt höchstens» of the location in use (11 8.3, LA-16); 0 is none.
// Below 0 is a *model.ValidationError (capBytes out_of_range), without a location the conflict
// no_location. It holds at once for the next part (Room).
func (r *Recordings) SetCap(ctx context.Context, capBytes int64) (model.LiveStorageLocation, error) {
	m := r.m
	if capBytes < 0 {
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("capBytes", "out_of_range")
	}
	m.setMu.Lock()
	defer m.setMu.Unlock()
	loc := m.snapshot()
	if loc.ID == 0 {
		return model.LiveStorageLocation{}, &model.LiveConflictError{Reason: model.LiveConflictNoLocation}
	}
	if err := liveq.New(m.db.Write).UpdateLiveStorageCap(ctx, liveq.UpdateLiveStorageCapParams{ID: loc.ID,
		CapBytes: nullInt(capBytes)}); err != nil {
		return model.LiveStorageLocation{}, fmt.Errorf("live storage: save limit: %w", err)
	}
	m.mu.Lock()
	m.cur.CapBytes = capBytes
	m.mu.Unlock()
	m.rec.mu.Lock()
	m.rec.capAt = time.Time{}
	m.rec.mu.Unlock()
	return m.describe(ctx, m.snapshot()), nil
}

// Check checks the locations now, counts the orphan files («Jetzt prüfen», Z-4) and answers the
// location in use; without one model.ErrNotFound (404, like the role before stage 5).
func (r *Recordings) Check(ctx context.Context) (model.LiveStorageLocation, error) {
	m := r.m
	m.setMu.Lock()
	defer m.setMu.Unlock()
	if err := m.check(ctx); err != nil {
		return model.LiveStorageLocation{}, err
	}
	m.countOrphans(ctx)
	if m.snapshot().ID == 0 {
		return model.LiveStorageLocation{}, model.ErrNotFound
	}
	return m.location(), nil
}

// Cleanup is not offered for the role recordings: their files go only with their recording or as
// orphans by DeleteOrphanRecordingFiles.
func (r *Recordings) Cleanup(context.Context) (model.LiveStorageCleanup, error) {
	return model.LiveStorageCleanup{}, model.ErrNotImplemented
}

// --- orphan files -------------------------------------------------------------------------------

// orphan is a folder of the own pattern whose recording has no row, with its files of the own
// pattern.
type orphan struct {
	loc   Location
	dir   string
	files []string
	bytes int64
}

// findOrphans lists the orphan folders of every location, each under its unchanged marker. A
// location that is missing, does not answer or lies outside the cache in sandbox mode is left
// out.
func (m *Manager) findOrphans(ctx context.Context) ([]orphan, error) {
	ids, err := m.read.ListLiveRecordingIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("live storage: recordings: %w", err)
	}
	known := make(map[string]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	var out []orphan
	for _, loc := range m.locations() {
		if m.allowed(loc.Path) != nil {
			continue
		}
		found, err := step(m, loc.Path, func(ctx context.Context) ([]orphan, error) {
			if _, err := m.verify(loc); err != nil {
				return nil, err
			}
			return listOrphans(ctx, loc, known)
		})
		if err != nil {
			m.o.Logger.WarnContext(ctx, "live storage: orphan files not counted", "location_id", loc.ID, "err", err)
			continue
		}
		out = append(out, found...)
	}
	return out, nil
}

// listOrphans reads the folders of loc. Only names of the own pattern count, only folders that are
// no symlink, only regular files.
func listOrphans(ctx context.Context, loc Location, known map[string]bool) ([]orphan, error) {
	root, err := paths.NewRoot(loc.Path)
	if err != nil {
		return nil, err
	}
	names, err := paths.ReadDirNames(root, ".", 0)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(n string) bool { return !isRecordingDir(n) || known[n] })
	dirs, err := paths.LstatAll(root, ".", names)
	if err != nil {
		return nil, err
	}
	var out []orphan
	for _, d := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			continue
		}
		files, err := paths.ReadDirNames(root, d.Name(), 0)
		if err != nil {
			continue
		}
		files = slices.DeleteFunc(files, func(n string) bool { return !isRecordingFile(n) })
		entries, err := paths.LstatAll(root, d.Name(), files)
		if err != nil {
			continue
		}
		o := orphan{loc: loc, dir: d.Name()}
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			o.files = append(o.files, e.Name())
			o.bytes += info.Size()
		}
		if len(o.files) > 0 {
			out = append(out, o)
		}
	}
	return out, nil
}

func countOf(list []orphan) orphanCount {
	var c orphanCount
	for _, o := range list {
		c.files += len(o.files)
		c.bytes += o.bytes
	}
	return c
}

// countOrphans counts the orphan files now and keeps the number for the administration (Z-4).
func (m *Manager) countOrphans(ctx context.Context) {
	list, _ := m.findOrphans(ctx)
	c := countOf(list)
	m.rec.mu.Lock()
	m.rec.orphans, m.rec.orphanAt = c, m.o.Now()
	m.rec.mu.Unlock()
	if c.files > 0 {
		m.o.Logger.InfoContext(ctx, "live storage: orphan recording files", "files", c.files, "bytes", c.bytes)
	}
}

// DeleteOrphanRecordingFiles deletes the orphan files when confirm is their number now (E-28-45 (A),
// 11 10.7): a *model.LiveConflictError orphans_changed with the number now otherwise, no_location
// without any location. In sandbox mode a location outside the cache refuses the whole command with
// model.ErrSandbox (Z-2, rule 13). Each folder goes file by file through the folder opened once
// (never a symlink), under its unchanged marker; a foreign file stays, and with it the folder.
func (r *Recordings) DeleteOrphanRecordingFiles(ctx context.Context, confirm int) (model.LiveOrphanRecordingsDeleted, error) {
	m := r.m
	m.setMu.Lock()
	defer m.setMu.Unlock()
	locs := m.locations()
	if len(locs) == 0 {
		return model.LiveOrphanRecordingsDeleted{}, &model.LiveConflictError{Reason: model.LiveConflictNoLocation}
	}
	for _, loc := range locs {
		if err := m.allowed(loc.Path); err != nil {
			return model.LiveOrphanRecordingsDeleted{}, err
		}
	}
	list, err := m.findOrphans(ctx)
	if err != nil {
		return model.LiveOrphanRecordingsDeleted{}, err
	}
	if c := countOf(list); c.files != confirm {
		m.rec.mu.Lock()
		m.rec.orphans, m.rec.orphanAt = c, m.o.Now()
		m.rec.mu.Unlock()
		return model.LiveOrphanRecordingsDeleted{}, &model.LiveConflictError{Reason: model.LiveConflictOrphansChanged, Files: c.files}
	}
	out, first := m.removeOrphans(ctx, list)
	if first != nil {
		m.o.Logger.WarnContext(ctx, "live storage: orphan recording files", "files", out.Files, "err", first)
	}
	m.countOrphans(ctx)
	return out, nil
}

// removeOrphan deletes the files of o as one step under the unchanged marker of its location.
func (m *Manager) removeOrphan(o orphan) (files int, bytes int64, err error) {
	type removed struct {
		files int
		bytes int64
	}
	res, err := step(m, o.loc.Path, func(ctx context.Context) (removed, error) {
		var out removed
		if _, err := m.verify(o.loc); err != nil {
			return out, err
		}
		if err := ctx.Err(); err != nil {
			return out, err
		}
		root, err := paths.NewRoot(o.loc.Path)
		if err != nil {
			return out, err
		}
		d, err := paths.OpenDir(root, o.dir)
		if err != nil {
			return out, err
		}
		var first error
		for _, name := range o.files {
			n, err := d.Remove(name)
			if err != nil {
				if first == nil && !errors.Is(err, fs.ErrNotExist) {
					first = err
				}
				continue
			}
			out.files++
			out.bytes += n
		}
		if err := d.Close(); err != nil && first == nil {
			first = err
		}
		if first != nil {
			return out, first
		}
		if err := paths.RemoveEmptyDir(root, o.dir); err != nil && !errors.Is(err, fs.ErrNotExist) &&
			!errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, syscall.EEXIST) {
			return out, err // a foreign file keeps the folder
		}
		return out, nil
	})
	return res.files, res.bytes, err
}

// removeOrphans deletes the orphan folders of list and answers what went and the first error.
func (m *Manager) removeOrphans(ctx context.Context, list []orphan) (model.LiveOrphanRecordingsDeleted, error) {
	var out model.LiveOrphanRecordingsDeleted
	var first error
	for _, o := range list {
		// A row may have come since the count (a restored database): then the folder is no orphan.
		if found, err := m.read.LiveRecordingExists(ctx, o.dir); err != nil || found {
			if err != nil && first == nil {
				first = err
			}
			continue
		}
		files, bytes, err := m.removeOrphan(o)
		out.Files += files
		out.Bytes += bytes
		if err != nil && first == nil {
			first = err
		}
	}
	return out, first
}
