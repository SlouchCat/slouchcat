package catalog

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Running tells the catalogue what runs on a source or channel right now (package live, P6): the
// numbers of the confirmation before a source changes (07 10.3) and of LiveSource.running.
type Running interface {
	SourceViewers(sourceID int64) int
	ChannelViewers(channelID int64) int
}

// RecordingRunning is what a Running may also report from stage 5 on (concept 28, LiveRunning.recordings,
// LA-06): the running recordings of a source and of a channel, and the tracks outside the TS of the
// source entry of a channel that runs now. A Running without it reports none.
type RecordingRunning interface {
	SourceRecordings(sourceID int64) int
	ChannelRecordings(channelID int64) int
	StreamTracks(channelID, streamID int64) []model.LiveOutOfStreamTrack
}

// Prober checks one stream within 15 s (package live with ingest and the probe of transcode,
// P4 and P7): Quelle testen for a single stream and Senderquelle testen. Not wired yet, the two
// operations answer ErrProbeUnavailable.
type Prober interface {
	Probe(ctx context.Context, t Target) (model.LiveStreamTest, error)
}

// ErrProbeUnavailable is the answer of TestSource for a single stream and of TestStream while no
// Prober is wired.
var ErrProbeUnavailable = errors.New("live catalog: stream probe not available")

// SourceChange is told after the commit that removed a source or changed its rules (address,
// credentials, headers, origins, fixed targets, listening interface): every receiver of the source ends within 5 s and connects again
// with RulesRev, or not at all when Removed (T-29, 07 10.3).
type SourceChange struct {
	SourceID int64
	RulesRev int64
	Removed  bool
}

// ChannelChange is told after a channel was enabled, disabled or deleted. Disabling ends nothing
// that runs (T-29); a deleted channel is a tombstone. Returned (stage 6, 11 2.1 «Sender wieder
// sichtbar»): the channel is visible again, enabled again while it is present, or found again by
// an import of its list while it is enabled (then Enabled is true as well); the recording rules
// plan it again.
type ChannelChange struct {
	ChannelID int64
	Enabled   bool
	Deleted   bool
	Returned  bool
}

// Options configure New.
type Options struct {
	// CacheDir is the cache directory of the server; the catalogue uses <CacheDir>/live.
	CacheDir string
	// Fetcher fetches lists, Xtream answers and logos (nil: NewHTTPFetcher with the defaults).
	Fetcher Fetcher
	// Queue is the job queue (refresh and logo jobs); nil: RefreshSource fails.
	Queue *jobs.Queue
	// Running and Prober come from package live; both may be nil.
	Running Running
	Prober  Prober
	// LocalTarget decides whether a host of an entry or a source is in the local network (nil:
	// LocalHost). Stage 1a stores such entries as "Ziel im Heimnetz nicht freigegeben" and never
	// connects there; the test build allows the simulator on loopback.
	LocalTarget func(host string) bool
	// HostNetwork is network mode "host" or "own" (SLOUCHCAT_LIVE_NETWORK, wired by main): the
	// rules of every source and of the logo fetches make the household's IPv6 prefixes local
	// (netguard.Rules.HostNetwork, SM-11).
	HostNetwork bool
	// Gateways returns the gateways of the routing tables, which no network of a fixed target may
	// hold (nil: netguard.Gateways; tests inject them, AK-L-352 (d)).
	Gateways func() ([]netip.Addr, error)
	// LookupHost resolves the hostname of a fixed target once, when the administrator confirms it
	// (nil: the resolver of the system).
	LookupHost func(ctx context.Context, host string) ([]netip.Addr, error)
	// Interfaces returns the network interfaces a UDP or RTP source may listen on (nil:
	// netguard.Interfaces).
	Interfaces func() ([]netguard.Interface, error)
	// MemTotal is the memory of the server in bytes for the automatic ring budget (nil:
	// /proc/meminfo).
	MemTotal func() int64
	// Free returns the free and the total bytes of the volume of dir (nil: VolumeFree); an upload
	// that would end below the reserve of the cache volume is refused (SM-53).
	Free   func(dir string) (free, total uint64, err error)
	Now    func() time.Time
	Logger *slog.Logger
}

// Service is the catalogue. Its methods behind the administration operations satisfy the
// catalogue part of api.LiveAdminService.
type Service struct {
	db       *store.DB
	read     *liveq.Queries
	keys     *secrets.Keyring
	fpKey    []byte
	fetch    Fetcher
	queue    *jobs.Queue
	running  Running
	prober   Prober
	local    func(string) bool
	memTotal func() int64
	free     func(dir string) (free, total uint64, err error)
	cacheDir string
	// Fixed targets in the home network (nettargets.go).
	netKey     []byte
	hostNet    bool
	gateways   func() ([]netip.Addr, error)
	lookup     func(ctx context.Context, host string) ([]netip.Addr, error)
	interfaces func() ([]netguard.Interface, error)
	now        func() time.Time
	log        *slog.Logger

	mu        sync.Mutex
	sourceFns []func(SourceChange)
	chanFns   []func(ChannelChange)
	epgFns    []func(context.Context, int64) // the EPG mapping (stage 2, OnEPGMapping in importer.go)
	endFns    []func(ReceiverEnd)            // merge and split (merge.go)
	// receptionFns hear the changes of the reception and sourceHint names the hint of a source
	// (stage 3, schedules.go, sources.go).
	receptionFns []func(ReceptionChange)
	sourceHint   func(sourceID int64) string
	progress     map[int64]model.LiveProgress
	lastTest     time.Time
	testing      bool
	// resolves are the calls of resolveLiveNetTarget per administrator in the last minute;
	// imports cancel the running import of a source when its rules change; testScope numbers
	// the transports of the tests (negative, never a source id).
	resolves map[int64][]time.Time
	// spent are the targets of confirmTokens a save used, until the tokens expire (spendTokens).
	spent     map[[sha256.Size]byte]time.Time
	imports   map[int64]context.CancelCauseFunc
	testScope int64
	// epg is the dialer of the EPG sources (epgdialer.go, stage 2).
	epg epgState

	// logoMu keeps an uploaded logo and the logo job of the same channel apart (logo_upload.go);
	// logoSem holds the decodeSlots of logos decoded at once (logo.go).
	logoMu  sync.Mutex
	logoSem chan struct{}

	// lastApply is the duration of the last write transaction of an import (AK-L-049, -324).
	lastApply time.Duration
	// applyFault is a seam for tests: called before every write of an import; an error aborts the
	// transaction (AK-L-324).
	applyFault func() error
	// beforeSourceWrite is a seam for tests: called in UpdateSource after the write was checked
	// and before its transaction (C6, another save in between).
	beforeSourceWrite func()
	// beforeHeldStart is a seam for tests: called in applyHeld after the kept list was checked and
	// before the run starts (another run in between).
	beforeHeldStart func()

	// writes counts the committed write transactions (inTx); the cached number of duplicate
	// suggestions of the overview holds while it stays (DuplicateCount).
	writes   atomic.Uint64
	dupMu    sync.Mutex
	dupCount dupCount
}

// New returns the catalogue on db with the key ring of the server.
func New(db *store.DB, keys *secrets.Keyring, o Options) *Service {
	s := &Service{
		db: db, read: liveq.New(db.Read), keys: keys, fpKey: keys.Derive("live-url-fp"),
		fetch: o.Fetcher, queue: o.Queue, running: o.Running, prober: o.Prober, local: o.LocalTarget,
		memTotal: o.MemTotal, now: o.Now, log: o.Logger, progress: map[int64]model.LiveProgress{},
		netKey: keys.Derive(netTargetKeyLabel), hostNet: o.HostNetwork, gateways: o.Gateways, lookup: o.LookupHost,
		interfaces: o.Interfaces, resolves: map[int64][]time.Time{}, spent: map[[sha256.Size]byte]time.Time{}, imports: map[int64]context.CancelCauseFunc{},
		logoSem: make(chan struct{}, decodeSlots),
	}
	if s.gateways == nil {
		s.gateways = netguard.Gateways
	}
	if s.lookup == nil {
		s.lookup = lookupHost
	}
	if s.interfaces == nil {
		s.interfaces = netguard.Interfaces
	}
	if s.fetch == nil {
		s.fetch = NewHTTPFetcher(FetcherOptions{HostNetwork: o.HostNetwork})
	}
	if s.local == nil {
		s.local = LocalHost
	}
	if s.memTotal == nil {
		s.memTotal = procMemTotal
	}
	if s.free = o.Free; s.free == nil {
		s.free = VolumeFree
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.log = s.log.With("component", "live.catalog")
	if o.CacheDir != "" {
		s.cacheDir = filepath.Join(o.CacheDir, "live")
	}
	return s
}

// OnSourceChange adds a listener of SourceChange. Listeners run after the commit on the calling
// goroutine and must not block.
func (s *Service) OnSourceChange(fn func(SourceChange)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceFns = append(s.sourceFns, fn)
}

// OnChannelChange adds a listener of ChannelChange (same rules as OnSourceChange).
func (s *Service) OnChannelChange(fn func(ChannelChange)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chanFns = append(s.chanFns, fn)
}

func (s *Service) tellSource(c SourceChange) {
	s.mu.Lock()
	fns := slices.Clone(s.sourceFns)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(c)
	}
}

func (s *Service) tellChannel(c ChannelChange) {
	s.mu.Lock()
	fns := slices.Clone(s.chanFns)
	s.mu.Unlock()
	for _, fn := range fns {
		fn(c)
	}
}

// Recover marks imports that a restart interrupted as failed (07 8.4); main calls it once at
// start, before the workers.
func (s *Service) Recover(ctx context.Context) error {
	q := liveq.New(s.db.Write)
	if err := q.ResetRunningLiveSources(ctx); err != nil {
		return fmt.Errorf("reset live imports: %w", err)
	}
	if err := q.FailRunningLiveImports(ctx, sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}); err != nil {
		return fmt.Errorf("reset live import runs: %w", err)
	}
	return nil
}

func (s *Service) nowMs() int64 { return s.now().UnixMilli() }

// inTx runs fn in one write transaction with prepared statements kept for the transaction.
func (s *Service) inTx(ctx context.Context, fn func(q *liveq.Queries) error) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin live transaction: %w", err)
	}
	st := &txStmts{tx: tx, m: map[string]*sql.Stmt{}}
	defer st.close()
	if err := fn(liveq.New(st)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit live transaction: %w", err)
	}
	s.writes.Add(1)
	return nil
}

// txStmts is a liveq.DBTX that prepares every statement once per transaction: an import runs
// the same few statements ten thousand times (RD-03).
type txStmts struct {
	tx *sql.Tx
	m  map[string]*sql.Stmt
}

func (t *txStmts) stmt(ctx context.Context, q string) (*sql.Stmt, error) {
	if st, ok := t.m[q]; ok {
		return st, nil
	}
	st, err := t.tx.PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	t.m[q] = st
	return st, nil
}

func (t *txStmts) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (txStmts.close)
	if err != nil {
		return nil, err
	}
	return st.ExecContext(ctx, args...)
}

func (t *txStmts) PrepareContext(ctx context.Context, q string) (*sql.Stmt, error) {
	return t.tx.PrepareContext(ctx, q)
}

func (t *txStmts) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (txStmts.close)
	if err != nil {
		return nil, err
	}
	return st.QueryContext(ctx, args...)
}

func (t *txStmts) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	st, err := t.stmt(ctx, q) //nolint:sqlclosecheck // closed with the transaction (txStmts.close)
	if err != nil {
		return t.tx.QueryRowContext(ctx, q, args...)
	}
	return st.QueryRowContext(ctx, args...)
}

func (t *txStmts) close() {
	for _, st := range t.m {
		_ = st.Close()
	}
}

// Encryption bound to the row (07 6.2).

func (s *Service) seal(plain, table, column string, row int64) (sql.NullString, error) {
	if plain == "" {
		return sql.NullString{}, nil
	}
	v, err := s.keys.EncryptBound(plain, secrets.Binding{Table: table, Column: column, Row: row})
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: v, Valid: true}, nil
}

// open decrypts a column; errMissing for the placeholder of a backup without secrets or a value
// this key cannot read (04 10.5: re-enter the access).
func (s *Service) open(v sql.NullString, table, column string, row int64) (string, error) {
	if !v.Valid {
		return "", nil
	}
	plain, err := s.keys.DecryptBound(v.String, secrets.Binding{Table: table, Column: column, Row: row})
	if err != nil {
		return "", errMissing
	}
	return plain, nil
}

var errMissing = errors.New("live catalog: access missing")

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func nullInt(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: n != 0} }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func msTime(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrNotFound
	}
	return err
}

// Cache files below <cache>/live (inside the installation, sandboxguard).

func (s *Service) cachePath(dir, name string) (string, error) {
	if s.cacheDir == "" {
		return "", errors.New("live catalog: no cache directory")
	}
	d := filepath.Join(s.cacheDir, dir)
	if err := os.MkdirAll(d, 0o750); err != nil {
		return "", fmt.Errorf("create live cache: %w", err)
	}
	return filepath.Join(d, name), nil
}

func sourceFile(id int64) string { return "source-" + strconv.FormatInt(id, 10) + ".bin" }

func previewFile(id int64) string { return "preview-" + strconv.FormatInt(id, 10) + ".json" }

// procMemTotal reads MemTotal of /proc/meminfo; 0 when unknown.
func procMemTotal() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
			if err == nil {
				return kb << 10
			}
		}
	}
	return 0
}
