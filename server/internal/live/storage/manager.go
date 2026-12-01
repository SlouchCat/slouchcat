package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

var _ timeshift.Space = (*Manager)(nil)

// FSTmpfs is the type of a RAM disk: allowed as a location, with a warning (Z-7).
const FSTmpfs = "tmpfs"

// The limits of the location «Timeshift» (10 9, 04 14.6).
const (
	// The reserve: the larger of 5 GB and 5 % of the volume, the formula of catalog.BelowReserve.
	defaultReserveBytes = 5_000_000_000
	defaultReservePct   = 5
	// The reserve of the location «Aufnahmen»: the larger of 20 GB and 5 % (11 8.3, 04 14.6).
	recordingsReserveBytes = 20_000_000_000
	// The factory cap: the smaller of 20 % of the free space at the set-up and 50 GB (W-7).
	factoryCapPct = 20
	factoryCapMax = 50_000_000_000
	// The warning threshold «reserve + 10 %» (W-8), read as 10 % of the volume (interpretation of
	// the build session).
	lowPct = 10

	checkEvery    = time.Minute      // the check in operation (Z-2, AK-L-158: at most 60 s)
	noticeQuiet   = 10 * time.Minute // a location ready for this long starts a new event (AK-L-155)
	notifyTimeout = 30 * time.Second
)

// Mount is a mount of the server's mount namespace (proc(5), mountinfo).
type Mount struct {
	ID       int
	Device   string // major:minor
	Root     string // the folder of the file system that is mounted (a bind mount: its source)
	Point    string
	FSType   string
	ReadOnly bool
}

// Notifier sends the notice «Speicher» to the administrators (P8). It gets the role and numbers,
// never the path; 0 is unknown. health is the health of the location, or
// model.LiveStorageReportMedia for an unwritable one that lies in a media folder or /config now.
// The Manager calls it in a goroutine of its own, once per event.
type Notifier interface {
	LiveStorageProblem(ctx context.Context, role, health string, freeBytes, reserveBytes int64, since time.Time)
}

// Buffers are the session buffers (timeshift.Pool) for the sums and the cleanup of the
// administration.
type Buffers interface {
	Stats() timeshift.Stats
	Cleanup(ctx context.Context) (model.LiveStorageCleanup, error)
}

// Options configure a Manager.
type Options struct {
	// CacheDir is the cache directory; the location of the factory is <CacheDir>/live/timeshift.
	CacheDir string
	// ConfigDir is never a location.
	ConfigDir string
	// Sandbox is sandbox mode: only the folder of the factory is a location, another one is
	// neither opened nor written to (W-3, ADR 0057).
	Sandbox bool
	// MediaRoots returns the media folders, which are never a location.
	MediaRoots func(ctx context.Context) ([]string, error)
	// Notifier may be nil.
	Notifier Notifier
	// Free returns the free and the total bytes of the volume of dir (nil: statfs). Tests set a
	// test free space (O-7).
	Free func(dir string) (free, total uint64, err error)
	// Accounts returns the use of the location «Aufnahmen» per account (LA-16; the role
	// recordings only, may be nil).
	Accounts func(ctx context.Context) ([]model.LiveStorageAccount, error)
	// Mounts returns the mounts (nil: /proc/self/mountinfo).
	Mounts func() ([]Mount, error)
	Now    func() time.Time
	Logger *slog.Logger
}

// role is what differs between the locations of the two roles.
type role struct {
	name   string // model.LiveStorageRoleTimeshift or model.LiveStorageRoleRecordings
	marker string // the marker file
	probe  string // the write probe
	// full and missing are the errors of Place and Room (timeshift.ErrStorage… or dvr.ErrStorage…),
	// notResponding that of a step that hangs.
	full, missing, notResponding error
	reserveBytes                 int64 // the reserve of the factory, with defaultReservePct
	// factory: the server sets up <cache>/live/<name> on its own at the start (timeshift). Without
	// it there is no location until the administrator chooses one, and <cache>/live/<name> is the
	// only candidate in sandbox mode (recordings, interpretations Z-2 and Z-3).
	factory bool
	ownDir  func(name string) bool // a folder of the own pattern: a session buffer, a recording
}

var (
	roleTimeshift = role{name: model.LiveStorageRoleTimeshift, marker: markerName, probe: probeName,
		full: timeshift.ErrStorageFull, missing: timeshift.ErrStorageMissing, notResponding: timeshift.ErrNotResponding,
		reserveBytes: defaultReserveBytes, factory: true, ownDir: timeshift.IsBufferDir}
	roleRecordings = role{name: model.LiveStorageRoleRecordings, marker: recordingsMarker, probe: recordingsProbe,
		full: dvr.ErrStorageFull, missing: dvr.ErrStorageMissing, notResponding: errRecordingsNotResponding,
		reserveBytes: recordingsReserveBytes, ownDir: isRecordingDir}
)

// Manager keeps the location «Timeshift» (10 10, T-25). It fulfils timeshift.Space and
// api.LiveStorageService; its methods may be called from any goroutine. Call Start before the
// first buffer, SetBuffers once the pool exists, and run Run. Recordings keeps the location
// «Aufnahmen» with a Manager of its own.
type Manager struct {
	db   *store.DB
	read *liveq.Queries
	o    Options
	role role
	rec  *recState                          // the role recordings only
	info func(*os.File) (folderInfo, error) // dirInfo; tests replace it

	stepTimeout time.Duration // tests shorten it
	hangLimit   time.Duration // tests shorten it

	setMu sync.Mutex // serialises Start, the checks and SetLocation

	workersMu sync.Mutex
	workers   map[string]*worker // by folder; the folders are locations and candidates

	mu       sync.Mutex
	cur      Location           // the location in use; ID 0: the set-up of the factory failed
	old      map[int64]Location // earlier locations, which running buffers may still use or that are left to clean up
	left     map[int64]bool     // the ids of old with a row in live_storage_cleanup
	buffers  Buffers
	notified map[string]bool // what was reported in this event
	inMedia  bool            // the last check found a media folder or /config over the location
	closed   bool            // Close ran: no report starts, Cleaned writes no row
	reports  sync.WaitGroup  // the reports to the Notifier under way

	dirty chan struct{} // cur changed outside a check; Run saves it
}

// New returns a Manager of the location «Timeshift» over db. Start loads or creates the location.
func New(db *store.DB, o Options) *Manager { return newManager(db, o, roleTimeshift) }

func newManager(db *store.DB, o Options, r role) *Manager {
	if o.Free == nil {
		o.Free = volumeFree
	}
	if o.Mounts == nil {
		o.Mounts = procMounts
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Manager{db: db, read: liveq.New(db.Read), o: o, role: r, info: dirInfo, old: map[int64]Location{}, left: map[int64]bool{},
		stepTimeout: stepTimeout, hangLimit: hangLimit, workers: map[string]*worker{},
		notified: map[string]bool{}, dirty: make(chan struct{}, 1)}
}

// SetBuffers hands over the session buffers, which need the Manager first.
func (m *Manager) SetBuffers(b Buffers) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.buffers = b
}

// factoryDir is the folder of the factory, <cache>/live/<role>; empty for a role without one
// outside sandbox mode.
func (m *Manager) factoryDir() string {
	if !m.role.factory && !m.o.Sandbox {
		return ""
	}
	return filepath.Join(m.o.CacheDir, "live", m.role.name)
}

// Start loads the location and checks it. Without a row it sets up the folder of the factory; a
// folder that cannot be set up is a state of the location and no error (10 10.3), and every
// check tries again.
func (m *Manager) Start(ctx context.Context) error {
	m.setMu.Lock()
	defer m.setMu.Unlock()
	row, err := m.read.GetLiveStorageActive(ctx, m.role.name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("live storage: %w", err)
	}
	if err == nil {
		m.mu.Lock()
		m.cur = fromRow(row)
		m.mu.Unlock()
	}
	if !m.role.factory {
		if err := m.loadReadOnly(ctx); err != nil {
			return err
		}
		return m.check(ctx)
	}
	rows, err := m.read.ListLiveStorageCleanup(ctx)
	if err != nil {
		return fmt.Errorf("live storage: %w", err)
	}
	m.setLeft(rows)
	return m.check(ctx)
}

// Close ends the Manager at the shutdown, after Run and after the pool closed: no report starts
// any more, the reports under way reach the Notifier (each bounded by notifyTimeout), and a sweep
// of an earlier location that outlives the pool keeps its row in the database for the next start.
// The caller closes the database only afterwards.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.reports.Wait()
}

// Run checks the location every minute and saves what changed in between, until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	for {
		var err error
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.setMu.Lock()
			err = m.check(ctx)
			m.setMu.Unlock()
		case <-m.dirty:
			m.setMu.Lock()
			err = m.save(ctx)
			m.setMu.Unlock()
		}
		if err != nil && ctx.Err() == nil {
			m.o.Logger.WarnContext(ctx, "live storage check", "err", err)
		}
	}
}

// setupFactory creates <cache>/live/timeshift and its row. Called under setMu.
func (m *Manager) setupFactory(ctx context.Context) error {
	loc, err := m.prepare(m.factoryDir(), "")
	if err == nil {
		return m.use(ctx, loc)
	}
	m.o.Logger.WarnContext(ctx, "live storage set-up", "err", err)
	health := HealthUnwritable
	var confirm confirmError
	switch {
	case noSpace(err):
		health = HealthFull
	case hangs(err), errors.As(err, &confirm):
		// The marker of another location lies there: only the administrator takes it over
		// («Hier neu einrichten», renewal).
		health = HealthMissing
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cur.Role, m.cur.Path, m.cur.ReserveBytes = m.role.name, m.factoryDir(), m.role.reserveBytes
	m.cur.CheckedAt = m.o.Now()
	m.setHealthLocked(health, 0, 0)
	return nil
}

// makeFactoryDir creates the folder of the factory (0700) below the root of the cache.
func (m *Manager) makeFactoryDir() error {
	root, err := paths.NewRoot(m.o.CacheDir)
	if err != nil {
		return err
	}
	r, err := paths.Open(root)
	if err != nil {
		return err
	}
	defer r.Close()
	rel := filepath.Join("live", m.role.name)
	if err := r.MkdirAll(rel, dirMode); err != nil {
		return err
	}
	return r.Chmod(rel, dirMode)
}

// use makes loc the location in use. Its row replaces the old one under a higher id; running
// buffers keep the old location, which is cleaned up once they ended. Called under setMu.
func (m *Manager) use(ctx context.Context, loc Location) error {
	if !m.role.factory {
		return m.useRecordings(ctx, loc)
	}
	loc, rows, err := m.insert(ctx, loc)
	if err != nil {
		return fmt.Errorf("live storage: save location: %w", err)
	}
	free, total, _ := m.free(loc.Path)
	defer m.setLeft(rows)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 {
		m.old[m.cur.ID] = m.cur
	}
	m.cur = loc
	clear(m.notified)
	m.reportLocked(free, total)
	return nil
}

// insert replaces the row in use by loc. In the same transaction it notes the location before for
// the clean-up, so a crash cannot lose it, and returns all that are noted now.
func (m *Manager) insert(ctx context.Context, loc Location) (Location, []liveq.LiveStorageCleanup, error) {
	tx, err := m.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return Location{}, nil, err
	}
	defer func() { _ = tx.Rollback() }() // without effect after the commit
	q := liveq.New(tx)
	id, err := q.NextLiveStorageID(ctx)
	if err != nil {
		return Location{}, nil, err
	}
	if err := q.KeepLiveStorageForCleanup(ctx, liveq.KeepLiveStorageForCleanupParams{
		LeftAt: loc.CreatedAt.UnixMilli(), Path: loc.Path, MarkerID: loc.MarkerID}); err != nil {
		return Location{}, nil, err
	}
	if err := q.DeleteLiveStorageCleanupOf(ctx, liveq.DeleteLiveStorageCleanupOfParams{Path: loc.Path, MarkerID: loc.MarkerID}); err != nil {
		return Location{}, nil, err
	}
	if err := q.DeleteLiveStorageActive(ctx, loc.Role); err != nil {
		return Location{}, nil, err
	}
	row, err := q.InsertLiveStorage(ctx, liveq.InsertLiveStorageParams{ID: id, Role: loc.Role, Path: loc.Path,
		MarkerID: loc.MarkerID, FsType: loc.FSType, DeviceNo: nullInt(loc.DeviceNo), ReserveBytes: loc.ReserveBytes,
		ReservePct: nullInt(int64(loc.ReservePct)), CapBytes: nullInt(loc.CapBytes), Health: loc.Health,
		HealthSince: loc.HealthSince.UnixMilli(), CheckedAt: loc.CheckedAt.UnixMilli(), CreatedAt: loc.CreatedAt.UnixMilli()})
	if err != nil {
		return Location{}, nil, err
	}
	rows, err := q.ListLiveStorageCleanup(ctx)
	if err != nil {
		return Location{}, nil, err
	}
	return fromRow(row), rows, tx.Commit()
}

// setLeft takes the earlier locations that are left to clean up. After a restart they are the only
// earlier ones the server knows; no buffer runs there any more.
func (m *Manager) setLeft(rows []liveq.LiveStorageCleanup) {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.left)
	for _, r := range rows {
		m.left[r.ID] = true
		if _, ok := m.old[r.ID]; !ok {
			m.old[r.ID] = Location{ID: r.ID, Role: m.role.name, Path: r.Path, MarkerID: r.MarkerID,
				FSType: r.FsType, DeviceNo: r.DeviceNo.Int64, ReserveBytes: defaultReserveBytes, ReservePct: defaultReservePct}
		}
	}
}

func nullInt(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: v != 0} }

func fromRow(r liveq.LiveStorage) Location {
	return Location{ID: r.ID, Role: r.Role, Status: r.Status, Path: r.Path, MarkerID: r.MarkerID, FSType: r.FsType,
		DeviceNo: r.DeviceNo.Int64, ReserveBytes: r.ReserveBytes, ReservePct: int(r.ReservePct.Int64),
		CapBytes: r.CapBytes.Int64, Health: r.Health, HealthSince: time.UnixMilli(r.HealthSince),
		CheckedAt: time.UnixMilli(r.CheckedAt), CreatedAt: time.UnixMilli(r.CreatedAt)}
}

// check runs every check of the location in use (10 10.2) and saves the result: marker, file
// system and mount, then the write probe and the free space. Without a row it tries the set-up of
// the factory again. Called under setMu.
func (m *Manager) check(ctx context.Context) error {
	if !m.role.factory {
		defer m.checkRecordings(ctx)
	}
	loc := m.snapshot()
	if loc.ID == 0 {
		if !m.role.factory {
			return nil // no location until the administrator chooses one (Z-3)
		}
		return m.setupFactory(ctx)
	}
	e, err := step(m, loc.Path, func(ctx context.Context) (examined, error) { return m.examine(ctx, loc) })
	if hangs(err) {
		// A folder that does not answer is shown at once (notResponding) and missing only after
		// hangLimit: a share that reconnects costs a gap, not the buffers (O-2, 10 10.1, 10.3).
		m.hanging(loc.ID, loc.Path)
		m.o.Logger.WarnContext(ctx, "live storage not responding", "location_id", loc.ID)
		return m.save(ctx)
	}
	health, free, total := e.health, e.free, e.total
	if err != nil {
		m.o.Logger.WarnContext(ctx, "live storage", "location_id", loc.ID, "health", health, "err", err)
	}
	m.mu.Lock()
	m.cur.DeviceNo, m.cur.CheckedAt = e.dev, m.o.Now()
	m.inMedia = errors.Is(err, errMediaFolder)
	m.setHealthLocked(health, free, total)
	m.mu.Unlock()
	return m.save(ctx)
}

// examined is what the full check of a location found.
type examined struct {
	health      string
	dev         int64
	free, total uint64
}

// examine is the full check of loc with the write probe; err says why it is not usable.
func (m *Manager) examine(ctx context.Context, loc Location) (e examined, err error) {
	e = examined{health: HealthMissing, dev: loc.DeviceNo}
	if e.dev, err = m.verify(loc); err != nil {
		e.dev = loc.DeviceNo
		return e, err
	}
	if e.free, e.total, err = m.o.Free(loc.Path); err != nil {
		return e, err
	}
	f, err := m.openFolder(loc.Path)
	if err != nil {
		return e, err
	}
	defer f.close()
	if f.info.dev != e.dev {
		return e, errNotMounted // unmounted since verify: no probe there
	}
	// A library or the folder browser may have come to cover the location since it was chosen:
	// then the server writes nothing there any more, not even the probe (10 10.2, review L-6).
	if err := m.mediaNow(ctx, loc.Path); err != nil {
		e.health = HealthUnwritable
		return e, err
	}
	switch err = m.probe(ctx, f); {
	case noSpace(err):
		e.health = HealthFull
	case err != nil:
		e.health = HealthUnwritable
	default:
		e.health = spaceHealth(loc, e.free, e.total)
	}
	return e, err
}

// errMediaFolder: the location lies in a media folder or in /config, or holds one.
var errMediaFolder = errors.New("live storage: the location is a media folder or /config now")

// mediaNow reports errMediaFolder when path shares a folder with a media root or /config. The
// media roots come from the database; when they cannot be read the check of the setting up stands.
func (m *Manager) mediaNow(ctx context.Context, path string) error {
	media, err := m.mediaRoots(ctx)
	if err != nil {
		m.o.Logger.WarnContext(ctx, "live storage: media folders not read", "err", err)
		return nil
	}
	mounts, _ := m.o.Mounts() // without the table shares compares the paths only
	if slices.ContainsFunc(append(media, m.o.ConfigDir), func(d string) bool { return shares(path, d, mounts) }) {
		return errMediaFolder
	}
	return nil
}

// save writes what the checks found of the location in use. Called under setMu.
func (m *Manager) save(ctx context.Context) error {
	loc := m.snapshot()
	if loc.ID == 0 {
		return nil
	}
	if err := liveq.New(m.db.Write).UpdateLiveStorageCheck(ctx, liveq.UpdateLiveStorageCheckParams{ID: loc.ID,
		DeviceNo: nullInt(loc.DeviceNo), Health: loc.Health, HealthSince: loc.HealthSince.UnixMilli(),
		CheckedAt: loc.CheckedAt.UnixMilli()}); err != nil {
		return fmt.Errorf("live storage: save check: %w", err)
	}
	return nil
}

func (m *Manager) snapshot() Location {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur
}

// setHealthLocked takes a new health of the location in use and reports a problem. A location
// that was ready for noticeQuiet starts a new event, so one that swings around a threshold is
// reported once (AK-L-155).
func (m *Manager) setHealthLocked(health string, free, total uint64) {
	if m.cur.Health == health {
		return
	}
	now := m.o.Now()
	if m.cur.Health == HealthReady && now.Sub(m.cur.HealthSince) >= noticeQuiet {
		clear(m.notified)
	}
	m.cur.Health, m.cur.HealthSince = health, now
	m.reportLocked(free, total)
}

// reportLocked reports the health of the location in use, if it is a problem that this event has
// not reported yet. It never blocks.
func (m *Manager) reportLocked(free, total uint64) {
	health, since := m.cur.Health, m.cur.HealthSince
	if health == HealthUnwritable && m.inMedia {
		health = model.LiveStorageReportMedia
	}
	if health == HealthReady || m.notified[health] {
		return
	}
	m.notified[health] = true
	if m.o.Notifier == nil {
		return
	}
	if m.closed {
		return
	}
	reserve := reserveOf(m.cur, total)
	m.reports.Add(1)
	go func() {
		defer m.reports.Done()
		ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
		defer cancel()
		m.o.Notifier.LiveStorageProblem(ctx, m.role.name, health, toInt64(free), reserve, since)
	}()
}

// reserveOf is the reserve of loc on a volume of total bytes: the larger of its two values.
func reserveOf(loc Location, total uint64) int64 {
	return max(loc.ReserveBytes, toInt64(total/100)*int64(loc.ReservePct))
}

// spaceHealth judges the free space against the reserve and the warning threshold.
func spaceHealth(loc Location, free, total uint64) string {
	reserve := reserveOf(loc, total)
	switch f := toInt64(free); {
	case f < reserve:
		return HealthFull
	case f < reserve+toInt64(total/100)*lowPct:
		return HealthLow
	}
	return HealthReady
}

// toInt64 is v, at most 2^62 (the column and the contract are signed).
func toInt64(v uint64) int64 {
	return int64(min(v, 1<<62))
}

func usable(health string) bool { return health != HealthMissing && health != HealthUnwritable }

// Place returns the location in use while it is neither missing nor unwritable, and not while it
// does not respond: no new buffer starts there then.
func (m *Manager) Place() (timeshift.Place, error) {
	loc := m.snapshot()
	if loc.ID == 0 || !usable(loc.Health) {
		return timeshift.Place{}, fmt.Errorf("live storage %s: %w", loc.Health, m.role.missing)
	}
	if m.notResponding(loc.Path) {
		return timeshift.Place{}, fmt.Errorf("live storage: %w", errors.Join(m.role.missing, m.role.notResponding))
	}
	root, err := paths.NewRoot(loc.Path)
	if err != nil {
		return timeshift.Place{}, errors.Join(m.role.missing, err)
	}
	return timeshift.Place{ID: loc.ID, Root: root}, nil
}

// Room checks p before need more bytes: marker, file system and mount, then the reserve. spare is
// the free space above the reserve. What it finds becomes the health of the location in use; only a check with its write
// probe lifts «missing» and «unwritable».
func (m *Manager) Room(p timeshift.Place, need int64) (spare int64, err error) {
	m.mu.Lock()
	loc, ok := m.old[p.ID]
	if p.ID == m.cur.ID {
		loc, ok = m.cur, p.ID != 0 && usable(m.cur.Health)
	}
	m.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("live storage %d: %w", p.ID, m.role.missing)
	}
	type space struct{ free, total uint64 }
	s, err := step(m, loc.Path, func(context.Context) (s space, err error) {
		if _, err = m.verify(loc); err == nil {
			s.free, s.total, err = m.o.Free(loc.Path)
		}
		return s, err
	})
	free, total := s.free, s.total
	if hangs(err) {
		m.hanging(p.ID, loc.Path)
		return 0, errors.Join(m.role.missing, err)
	}
	if err != nil {
		m.found(p.ID, HealthMissing, 0, 0)
		return 0, errors.Join(m.role.missing, err)
	}
	reserve := reserveOf(loc, total)
	spare = toInt64(free) - reserve
	if err := m.capRoom(loc, need); err != nil {
		return spare, err
	}
	if spare < max(need, 0) {
		m.found(p.ID, HealthFull, free, total)
		return spare, fmt.Errorf("live storage %d: %d bytes free, reserve %d: %w", p.ID, free, reserve, m.role.full)
	}
	m.found(p.ID, spaceHealth(loc, free, total), free, total)
	return spare, nil
}

// Failed takes a write error on p (10 10.3): a full disk is «full», anything else «unwritable». A
// write that hangs makes the location missing only after hangLimit.
func (m *Manager) Failed(p timeshift.Place, err error) {
	if hangs(err) {
		m.hanging(p.ID, p.Root.Dir())
		return
	}
	health := HealthUnwritable
	if noSpace(err) {
		health = HealthFull
	}
	m.o.Logger.Warn("live storage write", "location_id", p.ID, "health", health, "err", err)
	m.found(p.ID, health, 0, 0)
}

// found takes a health that a writer found, if id is the location in use, and has Run save it. It
// neither blocks nor waits for the database.
func (m *Manager) found(id int64, health string, free, total uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == 0 || id != m.cur.ID || !usable(m.cur.Health) || m.cur.Health == health {
		return
	}
	m.setHealthLocked(health, free, total)
	select {
	case m.dirty <- struct{}{}:
	default:
	}
}

// Health is the health of the location in use and since when; a folder whose step has run for
// hangLimit is missing from then on.
func (m *Manager) Health() (string, time.Time) {
	if loc := m.snapshot(); loc.ID != 0 {
		m.hanging(loc.ID, loc.Path)
	}
	loc := m.snapshot()
	return loc.Health, loc.HealthSince
}

// FactoryCap is the factory cap of p (W-7): that of the location in use when p is its folder, also
// under an earlier id, else the one p had; 0 for an unknown location.
func (m *Manager) FactoryCap(p timeshift.Place) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p == (timeshift.Place{}) || m.cur.ID != 0 && m.cur.Path == p.Root.Dir() {
		return m.cur.CapBytes
	}
	return m.old[p.ID].CapBytes
}

// Volume is the device number of p at its last check; 0 is unknown.
func (m *Manager) Volume(p timeshift.Place) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 && m.cur.Path == p.Root.Dir() {
		return m.cur.DeviceNo
	}
	return m.old[p.ID].DeviceNo
}
