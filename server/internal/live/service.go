// Package live is live TV («Fernsehen», concept 31, package 1): sources of the kind «single
// address» that deliver MPEG-TS over HTTP, one reception per watched channel shared by all its
// viewers, and the stream endpoint with the rights, limits and watch time of section 14.
//
// The data path (ServeStream, ListChannels, Enabled, ActiveStreams) reads only memory: the
// catalog, the receptions and the viewers. The database is read when the administration changes a
// source (the catalog is loaded again), when a profile has a watch-time or stream limit, and in
// the background (watch time every 30 s, the recheck of rights every 60 s).
package live

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/logo"
	"github.com/slouchcat/slouchcat/server/internal/live/pause"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// Intervals of the background work (build plan D.2).
const (
	// recheckEvery: running fetches are checked against their session, the rights and the channel
	// this often (K31-S-04).
	recheckEvery = 60 * time.Second
	// creditFlushEvery: the credited watch time is written this often, and when a fetch ends.
	creditFlushEvery = 30 * time.Second
	// pruneEvery: watch time older than watchTimeKeep is deleted once a day.
	pruneEvery = 24 * time.Hour
	// watchTimeKeep is how long watch time is kept (as the radio's listen time).
	watchTimeKeep = 90 * 24 * time.Hour
	// creditRetryKeep: credits that could not be written are retried at the next flush while their
	// quarter is younger than this (a deleted profile's credits are dropped after it).
	creditRetryKeep = 24 * time.Hour
	// maxFetchesPerSession bounds the parallel fetches of one login session; a further fetch ends
	// the session's oldest one (newest wins, review finding M2). The rule per player and its 429
	// come with package 3 (concept 6.4).
	maxFetchesPerSession = 4
	// finalRetryAfter: after a source delivered no MPEG-TS or an encrypted programme, fetches are
	// refused without a connection for this long, then one new attempt is allowed (a temporary error
	// page of the provider must not block the channel for ever). A rejected login is retried only
	// after the source is saved again or the server restarts (K31-N-05).
	finalRetryAfter = 60 * time.Second
)

// WatchClock is what the service needs of the playback service (*playback.Service satisfies it):
// the K-5 watch time of a profile and the playback streams a profile and its account run.
type WatchClock interface {
	WatchTime(ctx context.Context, profile model.Profile, now time.Time) (*model.WatchTime, error)
	CountStreams(ctx context.Context, session model.Session, now time.Time) (profile, account int, err error)
}

// Keyring seals the address of a source in the database (*secrets.Keyring satisfies it).
type Keyring interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// options are the collaborators and settings New takes (Option).
type options struct {
	watch       WatchClock // nil: no watch-time or stream limit is checked
	userAgent   string     // User-Agent of every request to a source
	dialControl source.DialControl
	companion   Companion          // nil: no multicast companion (companion_missing)
	compat      CompatStarter      // nil: no conversion «Kompatibel»
	encode      bool               // the conversion may encode the picture anew (package 9)
	repack      source.StartRepack // nil: HLS sources in fMP4 are refused (unsupported)
	cacheDir    string             // programme downloads (and logos); "": the temporary folder
	queue       *jobs.Queue        // the programme load and the logo job; nil: in the background
	recoder     logo.Recoder       // encodes logos anew; nil: no logos
	trusted     []netip.Prefix     // SLOUCHCAT_TRUSTED_PROXIES («Nur im Heimnetz», 8.6)
	// pauseStore is the pause store (package 11; nil: every pause is refused as off), pauseRoots
	// the library roots its folder is checked against before every pause (D11).
	pauseStore *pause.Store
	pauseRoots func(context.Context) ([]string, error)
}

// Option configures New.
type Option func(*options)

// WithWatch sets the watch time and the stream count of the playback service; without it no
// limit is checked.
func WithWatch(w WatchClock) Option { return func(o *options) { o.watch = w } }

// WithUserAgent sets the User-Agent the sources see (plan A.3 no. 13).
func WithUserAgent(ua string) Option { return func(o *options) { o.userAgent = ua } }

// defaultUserAgent is the User-Agent without WithUserAgent: a provider never sees an empty one
// (plan K1-19, concept 31 section 14).
const defaultUserAgent = "Slouchcat"

// WithDialControl replaces netguard.RefuseLocal as the dial guard of every source. Only tests use
// it, to reach a fake provider on loopback; TestDialGuardNotBypassed (internal/sandboxguard) fails
// when non-test code calls it.
func WithDialControl(c source.DialControl) Option { return func(o *options) { o.dialControl = c } }

// Service is the live TV service; it implements api.LiveService. Create it with New, then Start;
// Stop ends every reception and writes the last watch time. The dial guard of the sources
// (the grants of each source over netguard.RefuseLocalUnless) can be replaced only by tests
// (WithDialControl, guarded by TestDialGuardNotBypassed, and the unexported field testRoute); the
// name lookup of the administration only by the tests of this package (the field lookup).
type Service struct {
	db   *store.DB
	keys Keyring
	log  *slog.Logger
	o    options
	now  func() time.Time

	slots *slots
	cat   atomic.Pointer[catalog]

	// Seams of the tests: openFor returns the opener of a source (nil: its HTTP receiver),
	// localHost decides whether an address of the administration is local, reloadRead runs between
	// the database read and the apply of a reload, mapRead between the read and the write of the
	// guide mapping, reloadBetween between the first and the later reads of a reload, txBegin
	// before every write transaction of the administration.
	openFor func(sourceID int64) opener
	// probeOpen, if not nil, opens the fetch of a probe or a list instead of the HTTP receiver;
	// xtreamOff skips the player_api.php call of a probe whose address has Xtream marks (those
	// tests answer probes through probeOpen, and the call would dial out).
	probeOpen func(address string) opener
	xtreamOff bool
	// lookup resolves the host names of addresses for their grants (grants.DefaultLookup);
	// testRoute, if not nil, routes the connections of the HTTP receivers to fake providers
	// (source.WithTestDialer); own are the networks of the server's interfaces, never grantable.
	lookup    grants.Lookup
	testRoute func(address string) (seen, dial string)
	// testMulticast, if not nil, is the receiver of a joined group in the tests of this package
	// (a socket does not block durably under testing/synctest).
	testMulticast func(j companion.Join) receiver
	own           []netip.Prefix
	silent        atomic.Bool                    // the multicast companion did not answer Multicast last time
	home          atomic.Pointer[[]netip.Prefix] // the global IPv6 prefixes of the home network (B.7)
	homeNets      atomic.Pointer[[]netip.Prefix] // the networks of the home network of the settings (8.6)
	untrusted     proxySeen                      // requests through a proxy that is not trusted (8.6)
	nameless      proxySeen                      // requests from a trusted proxy that names no device (8.6)
	// nowNext is the table of now and next in memory (13.4); suggest the guide suggestions of the
	// last programme load by channel (13.3 rule 3).
	nowNext atomic.Pointer[nowNext]
	// lastStarts is the start of the latest programme of each mapped channel (UnixMilli), read with
	// nowNext; the guide takes dataUntil from it (decision E-M24).
	lastStarts atomic.Pointer[map[int64]int64]
	// spans are the stretches of each mapped channel with programmes, read with lastStarts; the
	// guide takes its gaps from them.
	spans atomic.Pointer[map[int64][]span]
	// refreshMu lets one refresh of the two tables run at a time (read and store).
	refreshMu sync.Mutex
	// list is the channel list of the source read last (sourcelist.go); guideProg how far the
	// download of each programme source is («Unterwegs»).
	list      sourceListCache
	guideProg guideProgress
	// guideSeen is what the last loads read of every programme channel (guidematch.go).
	guideSeen guideMemory
	// guideMu and logoMu let one programme load and one logo run work at a time.
	guideMu, logoMu sync.Mutex
	// logosFromStart asks the logo job to start its next portion from the first channel (channels
	// were switched on or synced while it waited or ran); logoPortion overrides logoPortion in
	// the tests.
	logosFromStart atomic.Bool
	entryLogos     entryLogos // logos of the entries of a channel list (entrylogos.go)
	logoPortion    int
	suggest        atomic.Pointer[map[int64][]epg.Candidate]
	reloadRead     func()
	mapRead        func()
	reloadBetween  func()
	// txBegin runs once, before the next write transaction; atomic, as the loop of the service
	// writes in its own goroutine while a test sets it.
	// txDone runs once, right after the next commit of a write transaction, as txBegin.
	txBegin, txDone atomic.Pointer[func()]
	// guideFail is the class of the last failed load of each programme source and the first
	// failed load after the last good one (13.2), guarded by mu; in memory only.
	guideFail map[int64]guideFailure
	// guideHook is the hook after every programme load (guidehook.go, concept 32 K32-T-28).
	guideHook guideHook

	// reloadMu makes each reload one step from the database read to the apply, so an older
	// snapshot can never replace a newer one.
	reloadMu sync.Mutex
	stopOnce sync.Once
	// stopFlush is the last flush of Stop (s.flush; a seam of the tests).
	stopFlush func(context.Context)

	mu      sync.Mutex
	stopped bool                    // Stop ran: no reception starts any more
	srcs    map[int64]*sourceRT     // by source id
	chans   map[int64]*chanRT       // receivers by channel id
	recs    map[int64]*reception    // running receptions by channel id
	gone    map[int64]chan struct{} // closed when the reception of a channel ended (attach waits on it)
	linger  time.Duration           // after the last viewer (7.2 point 3)
	maxWarm int                     // warm channels without a viewer in total (N-10)
	zapping string                  // the neighbours a viewer keeps warm (live.zapping, zapNeighbours)
	convs   map[convKey]*conversion // running conversions «Kompatibel» by channel and variant (5.5)
	learned map[int64][]string      // formats learned by receptions (plan B.23), by channel id
	maxConv int                     // conversions at the same time (plan B.24)
	// groups counts the joined multicast groups and those that delivered since their join (the
	// fields groups_open and groups_delivering of a reception's problem lines).
	groups groupCounts

	vmu sync.Mutex
	// extraStreams counts the streams outside live TV a profile and its account run now (the
	// playback of the recordings, concept 32 K32-S-07); nil = none (OnExtraStreams). Guarded by xmu.
	xmu          sync.Mutex
	extraStreams func(profileID, accountID int64) (profile, account int)
	seq          int64 // order of the fetches (the oldest of a session ends first)
	probes       probeLimiters
	players      players
	viewers      map[*watcher]struct{}

	// cmu guards counts, the operating counters by channel (17.3); checks are the last checks of
	// «Sender prüfen» by channel (checks.go), in memory only. It is taken under mu, never the other
	// way round.
	cmu      sync.Mutex
	counts   map[int64]*chanCounts
	checks   map[int64]*channelCheck
	checkSeq int64

	hmu      sync.Mutex
	browsers map[playerKey]*browser // the viewers of the browser (HLS), by player
	credits  map[creditKey]int64
	pruned   time.Time

	// pmu guards the pauses by player (package 11, pause.go), the running streams of the apps that
	// a pause can take over, the most stream time of a new pause (live.pause_minutes; 0: off) and
	// whether Stop ended them. Lock order: vmu and hmu before pmu, pmu before a pause's mu.
	// lost marks the pauses the server ended on its own, until the device took them as lost.
	pmu          sync.Mutex
	pauses       map[playerKey]*livePause
	lost         map[playerKey]lostPause
	fetches      map[playerKey]*appFetch
	pauseMax     time.Duration
	pauseStopped bool

	loopCancel context.CancelFunc
	loopDone   chan struct{}
	// bg are the stores the data path starts in the background (learned formats); Stop waits.
	bg sync.WaitGroup

	// loaded is set once Start loaded the catalog: before it a recording does not take a channel
	// that is missing as gone (concept 32 section 5.4).
	loaded atomic.Bool
	// tmu guards what the taps of recordings add (tap.go): who gets the hint «Platz verfügbar»
	// (slotSubs), when its last cause was and the timer that sends it (hintAt, hintTimer), the timer
	// of the hint at the end of the hold after a start (holdTimer, only while somebody listens), the
	// starts of viewers under way per bound login (starting) and the bound logins for whose starts
	// a recording was refused (startRefused). No other lock is taken while it is held.
	tmu          sync.Mutex
	slotSubs     map[chan<- struct{}]struct{}
	hintAt       time.Time
	hintTimer    *time.Timer
	holdTimer    *time.Timer
	starting     map[loginKey]int
	startRefused map[loginKey]bool
}

// sourceRT is the runtime part of a source: the problem its last reception ended with, and when
// (the state the administration sees).
type sourceRT struct {
	problem   problem
	problemAt time.Time
}

// New returns the service. log is the redacting logger; keys seals the addresses.
func New(db *store.DB, keys Keyring, log *slog.Logger, opts ...Option) *Service {
	s := &Service{db: db, keys: keys, log: log, now: time.Now, lookup: grants.DefaultLookup,
		srcs: map[int64]*sourceRT{}, chans: map[int64]*chanRT{}, recs: map[int64]*reception{}, gone: map[int64]chan struct{}{},
		convs: map[convKey]*conversion{}, learned: map[int64][]string{}, browsers: map[playerKey]*browser{}, maxConv: conversionsDef, viewers: map[*watcher]struct{}{}, credits: map[creditKey]int64{}, counts: map[int64]*chanCounts{}, checks: map[int64]*channelCheck{}, guideFail: map[int64]guideFailure{}, linger: lingerDefault, maxWarm: maxWarmDefault, zapping: zapBoth,
		pauses: map[playerKey]*livePause{}, lost: map[playerKey]lostPause{}, fetches: map[playerKey]*appFetch{}, pauseMax: pauseMinutesDef * time.Minute}
	for _, o := range opts {
		o(&s.o)
	}
	if strings.TrimSpace(s.o.userAgent) == "" {
		s.o.userAgent = defaultUserAgent
	}
	s.stopFlush = s.flush
	own, err := grants.OwnNetworks()
	if err != nil {
		log.Warn("live: own networks unreadable", "err", err)
	}
	s.own = own
	s.slots = newSlots()
	s.slots.learned = s.storeLock
	s.slots.freed = s.slotHint
	s.cat.Store(&catalog{byID: map[int64]*channel{}})
	return s
}

// Start loads the catalog and starts the background work (watch time, recheck, pruning). No
// reception starts without a viewer.
func (s *Service) Start(ctx context.Context) error {
	if err := s.loadSettings(ctx); err != nil {
		return err
	}
	// The values derived from the names of the entries (derive.go): after migration 00108 and
	// after a change of the rules, before anything reads them.
	if err := s.backfillDerived(ctx); err != nil {
		return err
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	s.loaded.Store(true)
	lctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.loopCancel, s.loopDone = cancel, make(chan struct{})
	go s.loop(lctx)
	return nil
}

// Stop ends the background work, every fetch and every reception, closes the receivers and writes
// the credited watch time. It is idempotent and safe to call concurrently (the HTTP server's
// shutdown hook and the deferred call of main): a later call returns once the first has finished
// and does nothing else.
func (s *Service) Stop() { s.stopOnce.Do(s.stop) }

func (s *Service) stop() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	if s.loopCancel != nil {
		s.loopCancel()
		<-s.loopDone
	}
	s.endPauses() // every tap and stream of a pause ends, every pause folder is removed (D7)
	s.dropBrowsers()
	s.vmu.Lock()
	for w := range s.viewers {
		w.cancel()
	}
	s.vmu.Unlock()
	s.mu.Lock()
	var running []*reception
	for _, rc := range s.recs {
		rc.stop()
		running = append(running, rc)
	}
	for _, cv := range s.convs {
		cv.rc.stop()
		running = append(running, cv.rc)
	}
	for _, rt := range s.chans {
		rt.close()
	}
	s.mu.Unlock()
	for _, rc := range running {
		<-rc.done
	}
	s.entryLogos.stop()
	s.bg.Wait()
	if !s.guideHook.stop(guideHookWait) {
		s.log.Warn("live guide hook still running at stop")
	}
	s.stopFlush(context.Background())
}

func (s *Service) loop(ctx context.Context) {
	defer close(s.loopDone)
	flush := time.NewTicker(creditFlushEvery)
	defer flush.Stop()
	recheck := time.NewTicker(recheckEvery)
	defer recheck.Stop()
	warm := time.NewTicker(keepWarmEvery)
	defer warm.Stop()
	guide := time.NewTicker(nowNextEvery)
	defer guide.Stop()
	checks := time.NewTicker(checkEvery)
	defer checks.Stop()
	s.prune(ctx)
	s.refreshHome(ctx)
	s.refreshNowNext(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-flush.C:
			s.flush(ctx)
			s.prune(ctx)
		case <-recheck.C:
			s.recheck(ctx)
			s.refreshHome(ctx)
		case <-warm.C:
			s.keepWarm()
		case <-guide.C:
			s.refreshNowNext(ctx)
		case <-checks.C:
			s.runChecks()
		}
	}
}
