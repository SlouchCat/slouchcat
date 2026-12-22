// Package recording is the service of the TV recordings (concept 32, ADR 0062) and the one owner of
// their tables (store/recordingq, depguard rule "recordingq"). Package 2 builds the storage: the
// recording folder with its check, marker and state, the default quota and the quota per account,
// and the folder key of an account. Package 3b part 1 builds the recordings: single and instant
// recordings with the rights and the visibility of section 9 (recordings.go), the quota and the
// admission (quota.go) and the planner with its states (planner.go). The planner records nothing
// itself: an Engine holds the reception and writes. Package 4b builds the writer, the engine of the
// server (writer.go), and starts the planner with it (StartRecording). Deleting, the metadata and
// the playback come with the later packages.
//
// The folder is a configured root of SLOUCHCAT_BROWSE_ROOTS plus a relative path (setting
// recording.root as JSON), the store id of its marker is the setting recording.store, the default
// quota recording.quota_default_gb. Every write into the folder goes through package
// recording/store, which writes only into an empty folder the operator sets (the marker) or into a
// folder whose marker carries the store id and the running mode (section 17.2, class marked in
// internal/sandboxguard/sites.txt).
package recording

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// Keys of the settings in the table settings.
const (
	settingRoot         = "recording.root"
	settingStore        = "recording.store"
	settingQuotaDefault = "recording.quota_default_gb"
)

// Limits of a quota in whole GB (K32-T-36) and the default (O-11).
const (
	QuotaMinGb     = 1
	QuotaMaxGb     = 100000
	QuotaDefaultGb = 50
)

// Service is the recording service. Safe for concurrent use.
type Service struct {
	db      *store.DB
	log     *slog.Logger
	now     func() time.Time
	sandbox bool
	roots   []model.BrowseRoot // the configured roots (Source configured)
	config  string
	cache   string
	pause   string

	// mu serialises the changes of the folder: the check, the marker and the setting belong
	// together.
	mu sync.Mutex

	// live is the TV service as the recordings need it (UseLive); nil until it is set.
	live Live
	// space reads the free bytes of the file system of the folder before a begin (recstore.Space;
	// tests replace it).
	space func(recstore.Folder, recstore.Env) (free, total int64, err error)

	// The planner (planner.go). wake is its signal. begin serialises the rounds of the planner and
	// every begin, so a recording never begins twice (K32-T-24); it is a semaphore (a channel of
	// capacity 1, lockBegin and unlockBegin), so Stop can wait for it with a deadline. pmu guards the fields below it:
	// the engine and the context of the planner (nil while it does not run), the table of the runs
	// and closing, which is set when the planner stops.
	wake     chan struct{}
	begin    chan struct{}
	watchers sync.WaitGroup
	pmu      sync.Mutex
	engine   Engine
	planCtx  context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	runs     map[int64]*activeRun
	closing  bool
	// unhint ends the hint «Platz verfügbar» of the TV service (StartRecording).
	unhint func()
	// dropped is when the expired markers were last removed (dropMarkers).
	dropped time.Time

	// seriesSecret is the key of outKey (WithSeriesSecret).
	seriesSecret []byte

	// The delete list (delete.go). smu serialises its passes and the comparison; sweeping,
	// sweepAgain, sweepClosed (Stop: no new pass and no further entry) and lastState (the state of
	// the folder seen last, observeState) are guarded by pmu; sweeps counts the passes in the
	// background. sweepCtx ends with Stop (sweepCancel), before Stop waits for anything.
	smu         sync.Mutex
	sweeping    bool
	sweepAgain  bool
	sweepClosed bool
	sweeps      sync.WaitGroup
	sweepCtx    context.Context
	sweepCancel context.CancelFunc
	lastState   recstore.State
	// stopBy is the one deadline of Stop, set by its first call (guarded by pmu).
	stopBy time.Time
	// sweepEntryHook, when set (tests), runs before every entry of a pass of the delete list.
	sweepEntryHook func()
	// compareHook, when set (tests), runs in Compare between reading the rows and the survey.
	compareHook func()
	// searchPageHook, when set (tests), runs in LibraryMatches between the two queries.
	searchPageHook func()
	// historyHook, when set (tests), runs in the transaction of an end before its row of the history.
	historyHook func() error

	// wmu guards waitTold: when a waiting recording last told the administrators about each storage
	// cause, and waitCause, the cause told last (H-4 of the review of package 4c, in memory).
	wmu       sync.Mutex
	waitTold  map[string]time.Time
	waitCause string

	// notifier sends the messages of section 15 (WithNotifier); nil sends nothing.
	notifier Notifier

	// The match with the metadata services (match.go, package 5a): titles answers (UseTitles), queue
	// takes the job recording.match, ageChanged hears of a changed age rating (OnAgeRatingChanged),
	// correct limits the searches and choices of the correction per account. ageMu orders every
	// write of an age rating: a store of a match computes and writes it under ageMu, and
	// RatingCountryChanged holds it for its whole run, so no rating of the old country is written
	// after the new one was computed (W-1 of the review of package 5a).
	titles     Titles
	queue      *jobs.Queue
	ageChanged func(ctx context.Context, recordingID int64)
	correct    *auth.Limiter
	matchPause time.Duration
	ageMu      sync.Mutex

	// The playback (playback.go, package 5b): pb is the library's playback (UsePlayback), prober the
	// probe over the pipe (WithProber). plmu guards plays, the sessions by their random id, and
	// playClosed and playSeq (Stop). probeMu guards probing (the probe running per recording, which
	// a second start of the same recording waits for) and probeFailed (when a probe of a recording
	// failed: no new probe for probeRetry, S-3); probeSlots bounds the probes running at once.
	// creditHook, when set (tests), runs in the transaction of a report after its writes, before the
	// commit. playCtx ends with Stop and cancels a running probe; playWork counts the probes and
	// credits under way, which Stop waits for (H-7); both begin only under plmu while playClosed is
	// false. Lock order: the library's start lock before plmu; nothing is called while plmu or probeMu
	// is held. conv is the transcoder of the form Wandlung (WithConverter, package 5c); the starts of
	// its sessions and their stops count in playWork too.
	pb          Playback
	prober      Prober
	conv        Converter
	plmu        sync.Mutex
	plays       map[string]*playSession
	startMu     sync.Mutex                 // guards starting
	starting    map[startKey]chan struct{} // the starts of recordings between registration and admission (R-6)
	playClosed  bool
	playSeq     uint64 // the order of the starts (the oldest of a login goes first, maxPlaysPerLogin)
	playCtx     context.Context
	playCancel  context.CancelFunc
	playWork    sync.WaitGroup
	probeMu     sync.Mutex
	probing     map[int64]*probeCall
	probeFailed map[int64]time.Time
	probeSlots  chan struct{}
	creditHook  func() error
	probeWaits  func() // tests: a start waits for the probe another start of the recording runs
	// indexReads and indexBytes count the reads of indexes for the playback and their bytes (H-8).
	indexReads atomic.Int64
	indexBytes atomic.Int64
}

// Option configures a Service.
type Option func(*Service)

// WithSandbox sets the running mode (SLOUCHCAT_SANDBOX): the marker of a new folder carries it, and
// a folder whose marker carries the other mode is never written (section 17.2).
func WithSandbox(on bool) Option { return func(s *Service) { s.sandbox = on } }

// WithBrowseRoots sets the roots a recording folder lies below: the configured roots of the folder
// browser (browse.ClassifyRoots); roots of libraries are left out.
func WithBrowseRoots(roots []model.BrowseRoot) Option {
	return func(s *Service) {
		s.roots = nil
		for _, r := range roots {
			if r.Source == model.BrowseRootConfigured {
				s.roots = append(s.roots, r)
			}
		}
	}
}

// WithServerFolders sets the config folder, the cache and the pause folder, which the recording
// folder must keep away from (K32-S-01, check 2).
func WithServerFolders(config, cache, pause string) Option {
	return func(s *Service) { s.config, s.cache, s.pause = config, cache, pause }
}

// WithSeriesSecret sets the secret the keys of the groups are signed with as they leave the server
// (outKey): the server derives it from its key file (secrets.Keyring.Derive), so it survives a
// restart. Without it the service takes a random one that lives as long as the process (tests).
func WithSeriesSecret(key []byte) Option { return func(s *Service) { s.seriesSecret = key } }

// WithNow replaces the clock (tests).
func WithNow(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithSpace replaces the reading of the free space of the folder's file system (tests: an instant
// order must not depend on the disk of the machine).
func WithSpace(space func(recstore.Folder, recstore.Env) (free, total int64, err error)) Option {
	return func(s *Service) { s.space = space }
}

// New returns the service.
func New(db *store.DB, log *slog.Logger, opts ...Option) *Service {
	s := &Service{db: db, log: log, now: time.Now, space: recstore.Space, wake: make(chan struct{}, 1),
		begin: make(chan struct{}, 1), runs: map[int64]*activeRun{}, plays: map[string]*playSession{}, starting: map[startKey]chan struct{}{},
		probing: map[int64]*probeCall{}, probeFailed: map[int64]time.Time{}, probeSlots: make(chan struct{}, maxProbes), correct: auth.NewLimiter(correctPerMin, correctPerMin), matchPause: matchPause}
	s.sweepCtx, s.sweepCancel = context.WithCancel(context.Background())
	s.playCtx, s.playCancel = context.WithCancel(context.Background())
	for _, o := range opts {
		o(s)
	}
	if len(s.seriesSecret) == 0 {
		s.seriesSecret = make([]byte, 32)
		_, _ = rand.Read(s.seriesSecret) // crypto/rand.Read never fails (Go 1.24)
	}
	return s
}

// storedRoot is the JSON of the setting recording.root.
type storedRoot struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

// settings are the stored values with their defaults.
type settings struct {
	folder recstore.Folder
	store  string
	quota  int
}

func (s *Service) settings(ctx context.Context) (settings, error) {
	return readSettings(ctx, recordingq.New(s.db.Read))
}

// readSettings reads the stored values through q, which may be a transaction (the admission).
func readSettings(ctx context.Context, q *recordingq.Queries) (settings, error) {
	out := settings{quota: QuotaDefaultGb}
	rows, err := q.ListRecordingSettings(ctx)
	if err != nil {
		return out, fmt.Errorf("recording: settings: %w", err)
	}
	for _, r := range rows {
		switch r.Key {
		case settingRoot:
			var v storedRoot
			if json.Unmarshal([]byte(r.Value), &v) == nil && filepath.IsAbs(v.Root) {
				if rel, err := recstore.CleanRel(v.Rel); err == nil {
					out.folder = recstore.Folder{Root: filepath.Clean(v.Root), Rel: rel}
				}
			}
		case settingStore:
			if recstore.ValidKey(r.Value) {
				out.store = r.Value
			}
		case settingQuotaDefault:
			if n, err := strconv.Atoi(r.Value); err == nil && n >= QuotaMinGb && n <= QuotaMaxGb {
				out.quota = n
			}
		}
	}
	return out, nil
}

// env is what the checks compare a folder with, for the store id given.
func (s *Service) env(ctx context.Context, storeID string) (recstore.Env, error) {
	libs, err := appq.New(s.db.Read).ListAllLibraryRoots(ctx)
	if err != nil {
		return recstore.Env{}, fmt.Errorf("recording: library roots: %w", err)
	}
	env := recstore.Env{ConfigDir: s.config, CacheDir: s.cache, PauseDir: s.pause, Store: storeID, Sandbox: s.sandbox}
	for _, r := range s.roots {
		env.BrowseRoots = append(env.BrowseRoots, r.Path)
	}
	for _, l := range libs {
		env.LibraryRoots = append(env.LibraryRoots, l.Path)
	}
	return env, nil
}

// Settings answers getLiveRecordingSettings: the folder with its state, the result of every check
// and the warnings, the space of its file system and the default quota. The checks run on every
// call and write nothing. UsedBytes is what the recordings of every account use in the store set
// now.
func (s *Service) Settings(ctx context.Context) (model.RecordingSettings, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return model.RecordingSettings{}, err
	}
	out := model.RecordingSettings{State: string(recstore.StateUnset), Checks: []model.RecordingCheck{}, Warnings: []string{},
		FreeBytes: -1, TotalBytes: -1, QuotaDefaultGb: st.quota}
	usage, err := recordingq.New(s.db.Read).ListRecordingUsage(ctx, sql.NullString{String: st.store, Valid: st.store != ""})
	if err != nil {
		return model.RecordingSettings{}, fmt.Errorf("recording: usage: %w", err)
	}
	for _, u := range usage {
		out.UsedBytes += u.Used
	}
	if !st.folder.IsSet() {
		return out, nil
	}
	env, err := s.env(ctx, st.store)
	if err != nil {
		return model.RecordingSettings{}, err
	}
	rep := recstore.Inspect(st.folder, env)
	state := recstore.StateOf(st.folder, rep)
	s.observeState(state)
	out.State = string(state)
	out.UnknownFiles, out.UnknownBytes = s.unknownOf(ctx, st.store)
	out.Folder = &model.RecordingFolder{RootPath: st.folder.Root, Rel: st.folder.Rel, Path: st.folder.Path()}
	for _, r := range s.roots {
		if filepath.Clean(r.Path) == st.folder.Root {
			out.Folder.RootID = r.ID
			break
		}
	}
	for _, c := range recstore.Checks {
		out.Checks = append(out.Checks, model.RecordingCheck{Check: string(c), Result: string(rep.Result(c))})
	}
	for _, w := range rep.Warnings {
		out.Warnings = append(out.Warnings, string(w))
	}
	if rep.Result(recstore.CheckDirectory) == recstore.Passed {
		if free, total, err := recstore.Space(st.folder, env); err == nil {
			out.FreeBytes, out.TotalBytes = free, total
		}
	}
	return out, nil
}

// UpdateSettings answers updateLiveRecordingSettings. The default quota must lie between 1 and
// 100 000 GB. A folder must be below a configured root (by id) with a relative path that cannot
// leave it, and it must pass every check of K32-S-01 (section 6.7, as far as it can be decided
// without recordings): an empty folder gets a new marker with a new store id and the running mode,
// a folder with the marker of the store set now is taken as it is, any other is refused with a
// *model.RecordingFolderError; so is an empty folder while recordings of the running mode were
// written into a store (section 6.7, takeFolder). In sandbox mode the folder of this
// installation's production (the store id of the setting, the mode production) is refused with
// model.ErrSandbox. Nothing is moved,
// and nothing is stored when a value is refused.
//
// The order keeps a failed write from leaving a marker nobody knows: the folder is checked and the
// store id drawn before any transaction (takeFolder), the settings are written in one transaction,
// then the marker is created, then the transaction commits; a marker that cannot be created rolls
// the settings back. What remains is a commit that fails after the marker was written (a known
// limit, docs/dev/CURRENT_STATUS.md).
//
// The full check (lstat up to "/", symlinks, faccessat, readdir) never runs inside the transaction,
// which holds the one write lock of the database: on a hanging NFS or CIFS share it would stall
// every other writer of the server. Inside it only CreateMarkerAfter touches the folder (open,
// list once, create, write, sync). The window that remains is a share that hangs exactly between
// the check and that write; it is accepted because the check just reached the folder, the
// remaining work is a handful of calls on it, and closing the window too would mean writing the
// marker outside the transaction, which brings back the marker nobody knows (code review M-1).
func (s *Service) UpdateSettings(ctx context.Context, in model.RecordingSettingsInput) (model.RecordingSettings, error) {
	var verr *model.ValidationError
	if in.QuotaDefaultGb != nil && (*in.QuotaDefaultGb < QuotaMinGb || *in.QuotaDefaultGb > QuotaMaxGb) {
		verr = verr.Add("quotaDefaultGb", "invalid_value")
	}
	var folder recstore.Folder
	if in.Folder != nil {
		root, ok := s.rootByID(in.Folder.RootID)
		if !ok {
			verr = verr.Add("folder.rootId", "unknown_root")
		}
		rel, err := recstore.CleanRel(in.Folder.Rel)
		if err != nil {
			verr = verr.Add("folder.rel", "invalid_path")
		}
		folder = recstore.Folder{Root: filepath.Clean(root.Path), Rel: rel}
	}
	if verr != nil {
		return model.RecordingSettings{}, verr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.settings(ctx)
	if err != nil {
		return model.RecordingSettings{}, err
	}
	values := map[string]string{}
	if in.QuotaDefaultGb != nil {
		values[settingQuotaDefault] = strconv.Itoa(*in.QuotaDefaultGb)
	}
	var mark func() error                    // creates the marker of an empty folder, before the commit
	var hold func(*recordingq.Queries) error // the conditions of section 6.7, checked again in the transaction
	if in.Folder != nil {
		change := folder != st.folder
		if change {
			if err := s.holdFolder(ctx, recordingq.New(s.db.Read), false); err != nil {
				return model.RecordingSettings{}, err
			}
		}
		storeID, env, rep, empty, err := s.takeFolder(ctx, folder, st.store)
		if err != nil {
			return model.RecordingSettings{}, err
		}
		if change || empty {
			hold = func(q *recordingq.Queries) error {
				if err := s.holdFolder(ctx, q, empty); err != nil || !empty {
					return err
				}
				// A new store: the rows being deleted in the earlier one hold nothing any more (W-5).
				if _, err := q.ForgetDeletingRecordings(ctx, recordingq.ForgetDeletingRecordingsParams{
					SandboxOrigin: flag(s.sandbox), StoreID: sql.NullString{String: storeID, Valid: true}}); err != nil {
					return fmt.Errorf("recording: rows being deleted: %w", err)
				}
				return nil
			}
		}
		raw, err := json.Marshal(storedRoot{Root: folder.Root, Rel: folder.Rel})
		if err != nil {
			return model.RecordingSettings{}, fmt.Errorf("recording: folder: %w", err)
		}
		values[settingRoot], values[settingStore] = string(raw), storeID
		if empty {
			mark = func() error { return s.createMarker(folder, env, rep, storeID) }
		}
	}
	if err := s.storeSettings(ctx, values, hold, mark); err != nil {
		return model.RecordingSettings{}, err
	}
	if in.Folder != nil {
		s.log.Info("recording folder set", "sandbox", s.sandbox)
	}
	return s.Settings(ctx)
}

// takeFolder checks a new folder, before any transaction, and returns the store id it carries with
// the environment and the report of the check: the current one for a folder with its marker, a new
// one (drawn here, not yet written) for an empty folder, which gets its marker in storeSettings
// (empty is true).
func (s *Service) takeFolder(ctx context.Context, folder recstore.Folder, current string) (string, recstore.Env, recstore.Report, bool, error) {
	env, err := s.env(ctx, current)
	if err != nil {
		return "", env, recstore.Report{}, false, err
	}
	rep := recstore.Inspect(folder, env)
	if recstore.StateOf(folder, rep) == recstore.StateReadonly {
		return "", env, rep, false, fmt.Errorf("recording: a folder of production in sandbox mode: %w", model.ErrSandbox)
	}
	if !rep.Accepts() {
		failed := []string{}
		for _, c := range rep.Failed() {
			failed = append(failed, string(c))
		}
		return "", env, rep, false, &model.RecordingFolderError{Failed: failed}
	}
	if !rep.Empty {
		return current, env, rep, false, nil // the marker of this store and mode (check 5)
	}
	// Section 6.7: while recordings of the running mode were written into a store, only a folder
	// with the marker of that store is taken. An empty folder, also the path set now (a mount that
	// is missing leaves an empty folder behind), is refused and gets no marker: its new store would
	// make every recording unreachable.
	if err := s.holdFolder(ctx, recordingq.New(s.db.Read), true); err != nil {
		return "", env, rep, false, err
	}
	id, err := recstore.NewKey()
	if err != nil {
		return "", env, rep, false, fmt.Errorf("recording: %w", err)
	}
	return id, env, rep, true, nil
}

// createMarker creates the marker with the store id id in the empty folder, with the report of the
// check takeFolder ran (no second check inside the transaction); a failure is the
// *model.RecordingFolderError that names the check.
func (s *Service) createMarker(folder recstore.Folder, env recstore.Env, rep recstore.Report, id string) error {
	_, err := recstore.CreateMarkerAfter(folder, env, rep, id, s.now())
	var nu *recstore.NotUsableError
	switch {
	case errors.Is(err, recstore.ErrNotEmpty):
		return &model.RecordingFolderError{Failed: []string{string(recstore.CheckEmptyOrMarked)}}
	case errors.As(err, &nu):
		return &model.RecordingFolderError{Failed: []string{string(nu.Check)}}
	case err != nil:
		return fmt.Errorf("recording: %w", err)
	}
	return nil
}

// rootByID returns the configured root with id.
func (s *Service) rootByID(id string) (model.BrowseRoot, bool) {
	for _, r := range s.roots {
		if r.ID == id && filepath.IsAbs(r.Path) {
			return r, true
		}
	}
	return model.BrowseRoot{}, false
}

// holdFolder is the lock of section 6.7: while a recording of the running mode runs, the folder does
// not change (model.ErrRecordingActive); with empty (a new store) neither while recordings of the
// running mode were written into a store (*model.RecordingFolderError, empty_or_marked).
func (s *Service) holdFolder(ctx context.Context, q *recordingq.Queries, empty bool) error {
	running, err := q.CountRunningRecordings(ctx, flag(s.sandbox))
	if err != nil {
		return fmt.Errorf("recording: running recordings: %w", err)
	}
	if running > 0 {
		return model.ErrRecordingActive
	}
	if !empty {
		return nil
	}
	stored, err := q.CountStoredRecordings(ctx, flag(s.sandbox))
	if err != nil {
		return fmt.Errorf("recording: stored recordings: %w", err)
	}
	if stored > 0 {
		return &model.RecordingFolderError{Failed: []string{string(recstore.CheckEmptyOrMarked)}}
	}
	return nil
}

// storeSettings writes values in one transaction. hold, when set, checks the recordings again in
// the transaction (section 6.7: a recording may have begun since the check before it), before any
// write; mark, when set, runs after the writes and before the commit. An error of either rolls the
// writes back.
func (s *Service) storeSettings(ctx context.Context, values map[string]string, hold func(*recordingq.Queries) error, mark func() error) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("recording: begin: %w", err)
	}
	q := recordingq.New(tx)
	if hold != nil {
		if err := hold(q); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	now := s.now().UnixMilli()
	for k, v := range values {
		if err := q.SetRecordingSetting(ctx, recordingq.SetRecordingSettingParams{Key: k, Value: v, Now: now}); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("recording: store setting: %w", err)
		}
	}
	if mark != nil {
		if err := mark(); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("recording: commit: %w", err)
	}
	return nil
}

// Accounts answers listLiveRecordingAccounts: every account with the quota that applies to it,
// what it uses of it and how many recordings it has.
func (s *Service) Accounts(ctx context.Context) ([]model.RecordingAccount, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	q := recordingq.New(s.db.Read)
	rows, err := q.ListRecordingAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("recording: accounts: %w", err)
	}
	usage, err := s.usage(ctx, q, st)
	if err != nil {
		return nil, err
	}
	rules, err := s.ruleCounts(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]model.RecordingAccount, 0, len(rows))
	for _, r := range rows {
		a := account(r.ID, r.Email, r.RecordingQuotaGb, st.quota)
		a.UsedBytes, a.Recordings, a.Rules = usage[r.ID].Used, int(usage[r.ID].Recordings), rules[r.ID]
		out = append(out, a)
	}
	return out, nil
}

// ruleCounts returns how many series rules each account has (section 13.2: a number, no title).
func (s *Service) ruleCounts(ctx context.Context, q *recordingq.Queries) (map[int64]int, error) {
	rows, err := q.CountRecordingRulesByAccount(ctx)
	if err != nil {
		return nil, fmt.Errorf("recording: rules: %w", err)
	}
	out := make(map[int64]int, len(rows))
	for _, r := range rows {
		out[r.AccountID] = int(r.Rules)
	}
	return out, nil
}

// usage returns per account what it uses in the store set now and how many recordings it has.
func (s *Service) usage(ctx context.Context, q *recordingq.Queries, st settings) (map[int64]recordingq.ListRecordingUsageRow, error) {
	rows, err := q.ListRecordingUsage(ctx, sql.NullString{String: st.store, Valid: st.store != ""})
	if err != nil {
		return nil, fmt.Errorf("recording: usage: %w", err)
	}
	out := make(map[int64]recordingq.ListRecordingUsageRow, len(rows))
	for _, r := range rows {
		out[r.AccountID] = r
	}
	return out, nil
}

// SetQuota answers setLiveRecordingQuota: an own quota (1 to 100 000 GB) or, with nil, the default.
// model.ErrNotFound for an unknown account.
func (s *Service) SetQuota(ctx context.Context, accountID int64, quotaGb *int) (model.RecordingAccount, error) {
	if quotaGb != nil && (*quotaGb < QuotaMinGb || *quotaGb > QuotaMaxGb) {
		return model.RecordingAccount{}, (&model.ValidationError{}).Add("quotaGb", "invalid_value")
	}
	var v sql.NullInt64
	if quotaGb != nil {
		v = sql.NullInt64{Int64: int64(*quotaGb), Valid: true}
	}
	n, err := recordingq.New(s.db.Write).SetRecordingQuota(ctx, recordingq.SetRecordingQuotaParams{QuotaGb: v, Now: s.now().UnixMilli(), ID: accountID})
	if err != nil {
		return model.RecordingAccount{}, fmt.Errorf("recording: set quota: %w", err)
	}
	if n == 0 {
		return model.RecordingAccount{}, model.ErrNotFound
	}
	st, err := s.settings(ctx)
	if err != nil {
		return model.RecordingAccount{}, err
	}
	q := recordingq.New(s.db.Read)
	r, err := q.GetRecordingAccount(ctx, accountID)
	if err != nil {
		return model.RecordingAccount{}, fmt.Errorf("recording: account: %w", err)
	}
	usage, err := s.usage(ctx, q, st)
	if err != nil {
		return model.RecordingAccount{}, err
	}
	rules, err := s.ruleCounts(ctx, q)
	if err != nil {
		return model.RecordingAccount{}, err
	}
	a := account(r.ID, r.Email, r.RecordingQuotaGb, st.quota)
	a.UsedBytes, a.Recordings, a.Rules = usage[r.ID].Used, int(usage[r.ID].Recordings), rules[r.ID]
	return a, nil
}

func account(id int64, email string, own sql.NullInt64, def int) model.RecordingAccount {
	a := model.RecordingAccount{ID: id, Email: email, QuotaGb: def}
	if own.Valid {
		a.QuotaGb, a.Custom = int(own.Int64), true
	}
	return a
}

// AccountKey returns the folder key of the account (K32-S-03), drawn and stored at its first use.
// A stored key without the form of a key is an error and never becomes part of a path.
// model.ErrNotFound for an unknown account.
func (s *Service) AccountKey(ctx context.Context, accountID int64) (string, error) {
	for range 2 {
		r, err := recordingq.New(s.db.Read).GetRecordingAccount(ctx, accountID)
		if errors.Is(err, sql.ErrNoRows) {
			return "", model.ErrNotFound
		}
		if err != nil {
			return "", fmt.Errorf("recording: account: %w", err)
		}
		if r.RecordingKey.Valid {
			if !recstore.ValidKey(r.RecordingKey.String) {
				return "", fmt.Errorf("recording: account %d: %w", accountID, recstore.ErrBadKey)
			}
			return r.RecordingKey.String, nil
		}
		key, err := recstore.NewKey()
		if err != nil {
			return "", err
		}
		// Stored only while the account has none; a key another caller stored first wins, and the
		// next round reads it.
		if _, err := recordingq.New(s.db.Write).SetRecordingKey(ctx, recordingq.SetRecordingKeyParams{
			RecordingKey: sql.NullString{String: key, Valid: true}, ID: accountID}); err != nil {
			return "", fmt.Errorf("recording: store account key: %w", err)
		}
	}
	return "", errors.New("recording: the account key could not be stored")
}

// Folder returns the absolute path of the recording folder when one is set, for package library:
// no new library root in, equal to or above it (K32-S-01, check 3).
func (s *Service) Folder(ctx context.Context) (string, bool, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return "", false, err
	}
	if !st.folder.IsSet() {
		return "", false, nil
	}
	p := st.folder.Path()
	return p, p != "", nil
}

// LogState runs the checks once and logs the state of the folder, at the start of the server
// (section 6.1: the folder may have changed since it was set). Never a path (rule 10 keeps logs
// free of what they need not carry).
func (s *Service) LogState(ctx context.Context) {
	set, err := s.Settings(ctx)
	if err != nil {
		s.log.Warn("recording folder not checked", "err", err)
		return
	}
	failed := []string{}
	for _, c := range set.Checks {
		if c.Result == string(recstore.Failed) {
			failed = append(failed, c.Check)
		}
	}
	level := slog.LevelInfo
	if set.State != string(recstore.StateOK) && set.State != string(recstore.StateUnset) {
		level = slog.LevelWarn
	}
	s.log.Log(ctx, level, "recording folder", "state", set.State, "failed_checks", failed, "warnings", set.Warnings)
}
