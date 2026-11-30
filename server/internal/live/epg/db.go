package epg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The EPG sources and their import into epg.db (concept 28 stage 2, 09 2, 3 and 11, 07 3.5 and
// 3.7, ADR 0049): the file epg.db itself (this file), the sources of the administration
// (sources.go, api.LiveEPGSourceService), the fetch through the dialer of package catalog
// (fetch.go), the import over the stage table (import.go), uploads (upload.go), the job types
// (jobs.go) and the cleanup (prune.go). Every file this package writes lies below <cache>/live
// (epg.db, the cached files <cache>/live/epg/source-<id>.bin) or, with the cache on a network
// share, is <config>/live-epg.db; never a media folder (sandboxguard: inside).

// File names of epg.db (09 8.7).
const (
	epgFileName      = "epg.db"      // <cache>/live/epg.db
	epgFileOnNetwork = "live-epg.db" // <config>/live-epg.db when the cache lies on NFS or SMB
)

// Targets is what the import needs of the catalogue (package catalog, stage 2 P9 and P5): the
// dialer of the EPG sources with their fixed targets, and the XMLTV uploads. *catalog.Service
// implements it. Package catalog never imports this package.
type Targets interface {
	catalog.EPGDialer
	CheckEPGTargets(ctx context.Context, epgSourceID, adminID int64, list *[]model.LiveNetTargetWrite, verr *model.ValidationError) (*catalog.EPGTargetPlan, *model.ValidationError, error)
	WriteEPGTargets(ctx context.Context, q *liveq.Queries, epgSourceID int64, p *catalog.EPGTargetPlan, now int64) error
	RevokeEPGTargets(ctx context.Context, q *liveq.Queries, epgSourceID, now int64) (*catalog.EPGTargetPlan, error)
	EPGTargetsSaved(ctx context.Context, epgSourceID int64, p *catalog.EPGTargetPlan)
	EPGTargets(ctx context.Context, epgSourceID int64) ([]model.LiveNetTarget, error)
	BlockedEPGURL(plan *catalog.EPGTargetPlan, u *url.URL) (bool, *model.LiveLocalHint)
	XMLTVUpload(id string) (string, error)
}

var _ Targets = (*catalog.Service)(nil)

// Options configure Open.
type Options struct {
	// CacheDir and ConfigDir are the directories of the server: epg.db is <CacheDir>/live/epg.db,
	// or <ConfigDir>/live-epg.db when the cache lies on a network share (WAL is unsafe there).
	CacheDir, ConfigDir string
	// Targets is the catalogue (required).
	Targets Targets
	// Queue is the job queue of the imports (nil: no import is queued).
	Queue *jobs.Queue
	// AutoMap maps the channels without a mapping to the EPG channels of a source just stored
	// (mapping.go, 09 5.2); nil maps nothing. It runs inside an import, before the programmes are
	// read.
	AutoMap func(ctx context.Context, epgSourceID int64) error
	// Failed tells the administrators that a run of a source failed or was held (event errors,
	// at most once per source and hour, 09 3.6; package notify dedupes by the source
	// "epg:<id>"); nil tells nobody. code is the stable code of the run.
	Failed func(ctx context.Context, epgSourceID int64, name, code string)
	// EPGOffer returns the XMLTV address the list of a live source names (url-tvg, Z-6) for
	// offerSourceId; nil or an error: offerSourceId not_found.
	EPGOffer func(ctx context.Context, sourceID int64) (string, error)
	// Language is the language of the server, the preferred language of titles of a source
	// without one (LiveEpgSource.preferredLanguage).
	Language string
	// Pause is the breath between two write transactions of an import (09 3.5; 0: 10 ms, a
	// negative value: none).
	Pause time.Duration
	// Free returns the free and the total bytes of the volume of dir (nil: statfs); the import
	// keeps the reserve of the cache volume (SM-53).
	Free   func(dir string) (free, total uint64, err error)
	Now    func() time.Time
	Logger *slog.Logger
}

// Service is the EPG sources with their imports. Its methods behind the administration satisfy
// api.LiveEPGSourceService; File is the epg.db of the guide (Guide, EPGFile).
type Service struct {
	db      *store.DB
	read    *liveq.Queries
	keys    *secrets.Keyring
	epgPath string
	targets Targets
	queue   *jobs.Queue
	o       Options
	now     func() time.Time
	log     *slog.Logger

	// epg is the open epg.db; nil while the service is degraded (file), tried again at the
	// earliest epgRetry after epgTried.
	epgMu    sync.Mutex
	epg      *store.EPGDB
	epgTried time.Time
	rebuilt  bool // the last open rebuilt epg.db

	mu       sync.Mutex
	runs     map[int64]context.CancelCauseFunc // the running import of each source
	lastTest time.Time
	testing  bool
	hooks    []func(ctx context.Context, epgSourceID int64)
	mapHooks []func(ctx context.Context, epgSourceID int64) // OnMappingChanged
	// importing counts the running imports: the cleanup leaves the title dictionary alone while
	// one runs, because the stage refers to its titles by text.
	importing atomic.Int64
	// test hooks
	afterSwap func(n int) // called after the n-th swap transaction of an import
}

// Open opens epg.db (rebuilt when its version or schema differs or the file is no database or
// damaged), removes in it what belongs to no source any more (RD-23) and returns the service. The
// caller closes it. Another error at the open leaves the file and the service degraded (file).
func Open(ctx context.Context, db *store.DB, keys *secrets.Keyring, o Options) (*Service, error) {
	if o.Targets == nil {
		return nil, errors.New("live epg: no catalogue")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Pause == 0 {
		o.Pause = 10 * time.Millisecond
	}
	if o.Free == nil {
		o.Free = catalog.VolumeFree
	}
	s := &Service{db: db, read: liveq.New(db.Read), keys: keys, targets: o.Targets, queue: o.Queue, o: o, now: o.Now,
		log: o.Logger.With("component", "live_epg"), runs: map[int64]context.CancelCauseFunc{}}
	path, err := epgPath(o.CacheDir, o.ConfigDir)
	if err != nil {
		return nil, err
	}
	s.epgPath = path
	edb, rebuilt, err := openEPG(ctx, path, s.log)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		s.degraded(err)
		return s, nil
	}
	if err := s.reconcile(ctx, edb, rebuilt); err != nil {
		return nil, errors.Join(err, edb.Close())
	}
	s.epg, s.rebuilt = edb, rebuilt
	return s, nil
}

// epgRetry is the pause between two tries to open epg.db while the service is degraded.
const epgRetry = time.Minute

// degraded records that epg.db could not be opened for another reason than a wrong version or a
// damaged file: the file stays as it is (C4 of the review of stage 2).
func (s *Service) degraded(err error) {
	s.epgTried = s.now()
	s.log.Warn("live epg.db not opened: programme data unavailable", "reason", err.Error())
}

// file returns the open epg.db. While the service is degraded (busy, no permission, a full or
// failing disk at the open) every call returns model.ErrLiveEPGRebuilding, and the file is opened
// again at most once per epgRetry; the playback never needs it (AK-L-113).
func (s *Service) file() (*store.EPGDB, error) {
	s.epgMu.Lock()
	defer s.epgMu.Unlock()
	if s.epg != nil {
		return s.epg, nil
	}
	if s.now().Sub(s.epgTried) < epgRetry {
		return nil, model.ErrLiveEPGRebuilding
	}
	ctx := context.Background()
	db, rebuilt, err := openEPG(ctx, s.epgPath, s.log)
	if err != nil {
		s.degraded(err)
		return nil, model.ErrLiveEPGRebuilding
	}
	if err := s.reconcile(ctx, db, rebuilt); err != nil {
		s.degraded(err)
		return nil, errors.Join(model.ErrLiveEPGRebuilding, db.Close())
	}
	s.epg, s.rebuilt = db, rebuilt
	return db, nil
}

// Close closes epg.db.
func (s *Service) Close() error {
	s.epgMu.Lock()
	defer s.epgMu.Unlock()
	if s.epg == nil {
		return nil
	}
	return s.epg.Close()
}

// File returns the open epg.db (EPGFile of the guide), model.ErrLiveEPGRebuilding while the
// service is degraded.
func (s *Service) File() (*store.EPGDB, error) { return s.file() }

// OnImported registers fn, called after every import that changed programme data of a source
// (livetv.epg.reconcile of the reminders follows it, 09 3.1).
func (s *Service) OnImported(fn func(ctx context.Context, epgSourceID int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = append(s.hooks, fn)
}

// OnMappingChanged registers fn, called after the mappings of channels changed outside an import:
// a shift (the administrator's or tvg-shift of a list), mode none, a removed mapping, a merge
// that took a mapping, the automatic mapping by hand. The guide adds the shift when it reads, so
// the reminders must reconcile (livetv.epg.reconcile, C3 of the review of stage 2, AK-L-114);
// epgSourceID is the source of the change, or 0.
func (s *Service) OnMappingChanged(fn func(ctx context.Context, epgSourceID int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mapHooks = append(s.mapHooks, fn)
}

func (s *Service) mappingChanged(ctx context.Context, epgSourceID int64) {
	s.mu.Lock()
	fns := append([]func(context.Context, int64){}, s.mapHooks...)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(ctx, epgSourceID)
	}
}

// epgPath chooses the place of epg.db (09 8.7): the cache, or the config directory when the
// cache lies on a network share.
func epgPath(cacheDir, configDir string) (string, error) {
	if cacheDir == "" {
		return "", errors.New("live epg: no cache directory")
	}
	dir := filepath.Join(cacheDir, "live")
	if err := os.MkdirAll(filepath.Join(dir, "epg"), 0o750); err != nil {
		return "", fmt.Errorf("live epg: %w", err)
	}
	fsType, err := paths.DetectFS(dir)
	if err != nil {
		return "", err
	}
	if !fsType.IsNetwork() {
		return filepath.Join(dir, epgFileName), nil
	}
	if configDir == "" {
		return "", fmt.Errorf("live epg: cache on a network share (%s) and no config directory", fsType)
	}
	return filepath.Join(configDir, epgFileOnNetwork), nil
}

// openEPG opens epg.db and rebuilds it once when its schema version or schema differs, or the
// file is no SQLite database or damaged (ADR 0049, plan risk R-8): the file and its -wal and -shm
// go, the schema comes new. rebuilt reports that. Any other error (busy, no permission, a full or
// failing disk) keeps the file and is returned.
func openEPG(ctx context.Context, path string, log *slog.Logger) (db *store.EPGDB, rebuilt bool, err error) {
	db, err = store.OpenEPG(ctx, path)
	if err == nil {
		return db, false, nil
	}
	if ctx.Err() != nil || !errors.Is(err, store.ErrEPGVersion) && !errors.Is(err, store.ErrEPGCorrupt) {
		return nil, false, err
	}
	// Another version or a broken file: the data come again from the sources. The reason is the
	// error of the store, which names no content of the file.
	log.WarnContext(ctx, "live epg.db rebuilt", "reason", err.Error(), "version_mismatch", errors.Is(err, store.ErrEPGVersion))
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return nil, false, errors.Join(err, fmt.Errorf("live epg: remove %s: %w", filepath.Base(p), rmErr))
		}
	}
	db, err = store.OpenEPG(ctx, path)
	if err != nil {
		return nil, false, fmt.Errorf("live epg: rebuild: %w", err)
	}
	return db, true, nil
}

// reconcile runs at the start (RD-23): the rows of sources deleted while epg.db was not reachable
// go, the stage of every interrupted import goes, a running source ends failed (its job runs
// again after its lease), and after a rebuild every source reads its file again.
func (s *Service) reconcile(ctx context.Context, db *store.EPGDB, rebuilt bool) error {
	w := epgq.New(db.Write)
	if _, err := w.ImpClearAllStage(ctx); err != nil {
		return fmt.Errorf("live epg: clear stage: %w", err)
	}
	ids, err := s.read.ListLiveEPGSourceIDs(ctx)
	if err != nil {
		return fmt.Errorf("live epg: list sources: %w", err)
	}
	known := make(map[int64]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	held, err := w.ImpSourceIDs(ctx)
	if err != nil {
		return fmt.Errorf("live epg: list source ids: %w", err)
	}
	for _, id := range held {
		if !known[id] {
			if err := s.dropSourceData(ctx, db, id); err != nil {
				return err
			}
		}
	}
	q := liveq.New(s.db.Write)
	if _, err := q.RecoverLiveEPGSources(ctx); err != nil {
		return fmt.Errorf("live epg: recover sources: %w", err)
	}
	if _, err := q.FailRunningLiveEPGImports(ctx, liveq.FailRunningLiveEPGImportsParams{Now: nullInt(s.nowMs(), true)}); err != nil {
		return fmt.Errorf("live epg: recover imports: %w", err)
	}
	s.removeStrayFiles(known)
	if !rebuilt {
		return nil
	}
	if err := q.ClearLiveEPGSourceValidators(ctx); err != nil {
		return fmt.Errorf("live epg: clear validators: %w", err)
	}
	for _, id := range ids {
		if _, err := s.enqueue(ctx, id, payload{Trigger: triggerRebuild, Reread: true}, importPriority); err != nil {
			return err
		}
	}
	return nil
}

// dropSourceData removes the EPG channels and programmes of a source from epg.db, 500 programmes
// per transaction (the suggestions go with the channels).
func (s *Service) dropSourceData(ctx context.Context, db *store.EPGDB, sourceID int64) error {
	w := epgq.New(db.Write)
	for {
		n, err := w.ImpDeleteSourceProgrammes(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("live epg: delete programmes of source %d: %w", sourceID, err)
		}
		if n == 0 {
			break
		}
		s.pause(ctx)
	}
	if _, err := w.ImpClearStage(ctx, sourceID); err != nil {
		return fmt.Errorf("live epg: clear stage of source %d: %w", sourceID, err)
	}
	if _, err := w.ImpDeleteSourceChannels(ctx, sourceID); err != nil {
		return fmt.Errorf("live epg: delete channels of source %d: %w", sourceID, err)
	}
	return nil
}

// Files below <cache>/live/epg: the cached file of each source and its part and held files.

func (s *Service) epgDir() string { return filepath.Join(s.o.CacheDir, "live", "epg") }

// sourceFile is the cached file of a source as it came, packed or not (09 2.3).
func (s *Service) sourceFile(id int64) string {
	return filepath.Join(s.epgDir(), "source-"+strconv.FormatInt(id, 10)+".bin")
}

// heldFile is the file of a held run of a url or xtream source («trotzdem übernehmen»).
func (s *Service) heldFile(id int64) string {
	return filepath.Join(s.epgDir(), "source-"+strconv.FormatInt(id, 10)+".held")
}

func (s *Service) removeSourceFiles(id int64) {
	for _, p := range []string{s.sourceFile(id), s.sourceFile(id) + ".part", s.heldFile(id)} {
		_ = os.Remove(p)
	}
}

// removeStrayFiles removes the files of sources that no longer exist; a file of the last hour
// stays (a source created after known was read).
func (s *Service) removeStrayFiles(known map[int64]bool) int64 {
	entries, err := os.ReadDir(s.epgDir())
	if err != nil {
		return 0
	}
	var n int64
	for _, e := range entries {
		id, ok := fileSourceID(e.Name())
		if !ok || known[id] {
			continue
		}
		if fi, err := e.Info(); err != nil || time.Since(fi.ModTime()) < time.Hour {
			continue
		}
		if os.Remove(filepath.Join(s.epgDir(), e.Name())) == nil {
			n++
		}
	}
	return n
}

// fileSourceID reads the source id of source-<id>.bin, .bin.part and .held.
func fileSourceID(name string) (int64, bool) {
	const prefix = "source-"
	if len(name) <= len(prefix) || name[:len(prefix)] != prefix {
		return 0, false
	}
	rest := name[len(prefix):]
	for _, suffix := range []string{".bin.part", ".bin", ".held"} {
		if len(rest) > len(suffix) && rest[len(rest)-len(suffix):] == suffix {
			id, err := strconv.ParseInt(rest[:len(rest)-len(suffix)], 10, 64)
			return id, err == nil && id > 0
		}
	}
	return 0, false
}

// errReserve ends an import whose volume is below its reserve; the old state stays.
var errReserve = errors.New("live epg: cache volume below its reserve")

// checkReserve fails with errReserve when the volume of epg.db and of the cached files holds less
// than its reserve (catalog.BelowReserve, the same reserve as the uploads).
func (s *Service) checkReserve() error {
	for _, dir := range []string{filepath.Dir(s.epgPath), s.epgDir()} {
		free, total, err := s.o.Free(dir)
		if err != nil {
			return fmt.Errorf("live epg: free space: %w", err)
		}
		if catalog.BelowReserve(free, total, 0) {
			return errReserve
		}
	}
	return nil
}

func (s *Service) nowMs() int64 { return s.now().UnixMilli() }

// pause is the breath between two write transactions (09 3.5).
func (s *Service) pause(ctx context.Context) {
	if s.o.Pause <= 0 {
		return
	}
	t := time.NewTimer(s.o.Pause)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	return err
}

func nullString(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }

func nullInt(v int64, ok bool) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: ok} }
