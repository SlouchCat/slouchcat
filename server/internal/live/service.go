package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The stream management of live TV (concept 28 stage 1a, step 1.4; architecture T-2, T-17, T-19,
// T-29, 5 and 8): one receiver per channel however many watch it (T-2), held by hold reasons
// (T-17; in stage 1a only viewers), admitted under the server caps (T-19), with the reconnect
// ladder, the patterns A and B of sources that allow only one connection, «Zugang prüfen», grace
// after the last viewer, the end of every receiver of a source within 5 s after the source was
// removed or changed (T-29), the diagnosis log live_stream_events and its own shutdown. Stage 3
// adds the hold reasons of reception_kinds.go: the strategies permanent, scheduled and automatic
// with «zurückgestellt» (reception*.go), preloading (preload*.go) and the fallback sources, the
// monitoring and the checks of resting channels (fallback.go, monitor.go, checks.go).

// Channel is what the stream management needs to know of a channel.
type Channel struct {
	ID     int64
	Name   string
	Number int
	// Visible: enabled, not missing and not deleted (live_visible_channels). A channel that is
	// not visible takes no new holder; what runs on it runs on (T-29).
	Visible bool
	// Strategy and ScheduleID are the reception strategy in force for the channel: its own, or
	// the default when it has none (architecture 6.1); ScheduleID only with StrategyScheduled.
	// Empty: on demand.
	Strategy   Strategy
	ScheduleID int64
}

// Entry is one present source entry of a channel (live_channel_streams), ready for one
// connection attempt. Target carries the decrypted values; the stream management keeps it only
// for the attempt and never logs it.
type Entry struct {
	StreamID, SourceID int64
	Rank               int
	SourceName         string
	Site               string // scheme, host and port
	RulesRev           int64
	// Skip names why the entry is not connected (local_not_allowed, access_missing,
	// source_disabled, unsupported); empty: usable.
	Skip string
	// AccessRetryAt is the next attempt of a source in «Zugang prüfen» from the database (zero:
	// none); the stream management also keeps it in memory.
	AccessRetryAt time.Time
	Target        ingest.Target
	// Rules are the fixed targets of the source at RulesRev and the network mode (stage H): the
	// guard of the client of this revision and the group check of its UDP receivers.
	Rules netguard.Rules
	// Stored parameters: the longest GOP (deadline 2), the segment duration (ring length) and
	// the bitrate (ring reservation); zero when unknown.
	GOP, Segment time.Duration
	BitrateKbps  int
	// PreloadEnabled is the switch «Vorladen für Sender dieser Quelle» of the entry's source
	// (live_sources.preload_enabled, E-28-02 (b)): preloads and automatic holds connect only to
	// such entries (architecture 6.1). It is a switch, never a number of connections.
	PreloadEnabled bool
}

// Resolver gives the stream management the channels, their entries and the settings (package
// live/catalog, wired by main). Unknown channels are model.ErrNotFound.
type Resolver interface {
	Channel(ctx context.Context, channelID int64) (Channel, error)
	// Entries returns the present entries of the channel in rank order with their values
	// decrypted (called before every connection attempt, so a changed source counts at once).
	Entries(ctx context.Context, channelID int64) ([]Entry, error)
	Config(ctx context.Context) (model.LiveConfig, error)
}

// Owners tells the stream management about the owners of its holds, the live sessions (P8).
type Owners interface {
	// Alive reports whether the owner still exists; the reconciliation once a minute removes the
	// holds of an owner that is gone and logs it as an error (04 5.2).
	Alive(owner string) bool
	// Viewer describes the owner for listLiveIngests (account, profile, device, mode).
	Viewer(owner string) (model.LiveIngestViewer, bool)
}

// Options configure New.
type Options struct {
	Resolver Resolver
	// DB stores the diagnosis log and «Zugang prüfen»; nil: neither is stored.
	DB *store.DB
	// Owners may be nil: then no reconciliation and no viewer details.
	Owners Owners
	// Alerts receives the reports to the administrator (P7); nil: none.
	Alerts Alerts
	Logger *slog.Logger
	Now    func() time.Time
	// Location is the time zone of the job windows of the server (jobs.Queue.Location): the night
	// window of the checks and the fallback zone of a schedule with an unknown zone. nil: the zone
	// of the process.
	Location func() *time.Location

	// seams of the package's tests
	knobs       *knobs
	newReceiver func(*ingest.Client, ingest.Target, ingest.Options) (ingest.Receiver, error)
	// reception replaces the reads of the reception (default: the database of DB; without DB and
	// without it there is no reception), rcpKnobs its timings.
	reception receptionStore
	rcpKnobs  *rcpKnobs
	// recKnobs replaces the waits of the extended ladder of the recordings (recording_holds.go).
	recKnobs *recKnobs
}

// Service is the stream management. The live sessions (P8) take a Hold with Acquire and let go
// with Hold.Release; the administration reads Ingests, Diagnostics and Events and acts with
// ReconnectIngest, StopIngest and EndChannelNow; the catalogue tells it SourceChanged and
// ChannelChanged and asks SourceViewers and ChannelViewers.
type Service struct {
	res    Resolver
	db     *store.DB
	owners Owners
	log    *slog.Logger
	now    func() time.Time
	loc    func() *time.Location
	k      knobs
	newRec func(*ingest.Client, ingest.Target, ingest.Options) (ingest.Receiver, error)
	ev     *eventLog
	wg     sync.WaitGroup
	alerts Alerts
	// pre and mon are the parts of P4 and P5 (reception_kinds.go); never nil.
	pre precaution
	mon watcher
	// rcp is the reception core (reception.go); nil without a store.
	rcp *reception
	// switchRev counts the changes after which the switches of the sources are read again
	// (entriesChanged); switchSeen is the last one refreshSwitches applied, on the clock goroutine only.
	switchRev  atomic.Int64
	switchSeen int64

	mu      sync.Mutex
	streams map[int64]*stream // by channel
	sources map[int64]*source
	// noPackets are the channels whose multicast group sent no datagram within the first 10 s
	// of their last attempt (attention multicast_no_packets, A-5), by channel.
	noPackets map[int64]noPacketMark
	sessions  int
	// lastSession is when the last admitted live session ended (the tail of «automatisch», 6.2).
	lastSession time.Time
	buffers     int64
	limits      limits
	grace       time.Duration
	closed      bool

	// Stage 5 (recording_holds.go): the holds «Aufnahme» by recording id, the reservations of the
	// recordings by recording id, the least parts of the running writers in the byte budget, and a
	// channel closed and replaced whenever a stream left the registry (a recording that waits for a
	// place or for its source tries again then).
	recs        map[string]*recordingStream
	reserved    map[string]*reservation
	recMin      int64
	streamEnded chan struct{}
	rk          recKnobs
	// recorder closes the parts of the running recordings at the shutdown (SetRecorder).
	recorder interface{ Shutdown(ctx context.Context) }
}

// New returns the stream management. Run starts its background work.
func New(o Options) *Service {
	s := &Service{
		res: o.Resolver, db: o.DB, owners: o.Owners, log: o.Logger, now: o.Now, loc: o.Location, k: defaultKnobs(),
		newRec: o.newReceiver, streams: map[int64]*stream{}, sources: map[int64]*source{}, noPackets: map[int64]noPacketMark{},
		grace: 30 * time.Second, limits: limits{maxIngests: 8, maxSessions: 20, budget: 512 << 20},
		recs: map[string]*recordingStream{}, reserved: map[string]*reservation{}, streamEnded: make(chan struct{}),
		rk: defaultRecKnobs(),
	}
	if o.recKnobs != nil {
		s.rk = *o.recKnobs
	}
	if o.knobs != nil {
		s.k = *o.knobs
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.log = s.log.With("component", "live")
	if s.now == nil {
		s.now = time.Now
	}
	s.alerts = o.Alerts
	if s.alerts == nil {
		s.alerts = noAlerts{}
	}
	if s.newRec == nil {
		s.newRec = func(c *ingest.Client, t ingest.Target, o ingest.Options) (ingest.Receiver, error) {
			return ingest.New(c, t, o)
		}
	}
	s.ev = newEventLog(s)
	store := o.reception
	if store == nil && o.DB != nil {
		store = sqlReceptionStore{q: liveq.New(o.DB.Read), loc: s.location}
	}
	if store != nil {
		k := defaultRcpKnobs()
		if o.rcpKnobs != nil {
			k = *o.rcpKnobs
		}
		s.rcp = newReception(s, store, k)
	}
	s.pre = newPrecaution(s)
	s.mon = newWatcher(s)
	return s
}

// location is the time zone of the job windows of the server (Options.Location).
func (s *Service) location() *time.Location {
	if s.loc != nil {
		if l := s.loc(); l != nil {
			return l
		}
	}
	return time.Local
}

func (s *Service) newClient(cfg ingest.Config) *ingest.Client { return ingest.NewClient(cfg) }

func (s *Service) newReceiver(c *ingest.Client, t ingest.Target, o ingest.Options) (ingest.Receiver, error) {
	return s.newRec(c, t, o)
}

// Run does the background work until ctx ends: the reconciliation of holds once a minute, the
// reception clock once a second (reception.go), the writer and the pruning of the diagnosis log.
// When ctx ends it stops the clock, shuts the stream management down (Shutdown) and returns; main
// starts that together with the wait for open requests and closes the transcode manager and the
// database only after Run returned (04 5.3 «Herunterfahren»).
func (s *Service) Run(ctx context.Context) error {
	s.ev.start()
	t := time.NewTicker(s.k.sweep)
	defer t.Stop()
	stopClock := make(chan struct{})
	clockDone := make(chan struct{})
	go func() {
		defer close(clockDone)
		s.runClock(stopClock)
	}()
	s.ev.prune(ctx)
	lastPrune := s.now()
	for {
		select {
		case <-ctx.Done():
			close(stopClock) // no tick after the shutdown began
			<-clockDone
			sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			return s.Shutdown(sctx)
		case <-t.C:
			s.reconcile()
			if s.now().Sub(lastPrune) >= time.Hour {
				s.ev.prune(ctx)
				lastPrune = s.now()
			}
		}
	}
}

// SetRecorder hands the stream management the writers of the recordings (dvr.Recorder): at the
// shutdown they close their parts before the streams end (11 12, 04 14.8), so that the recordings
// stay «recording» and the start continues them. main sets it once, before Run.
func (s *Service) SetRecorder(r interface{ Shutdown(ctx context.Context) }) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorder = r
}

// Shutdown refuses new holds and sessions, has the writers of the recordings close their parts
// (bounded by ctx, the aim is under 3 s for all, 04 14.8), ends every stream and waits until their
// connections are closed or ctx ends. It is idempotent.
func (s *Service) Shutdown(ctx context.Context) error {
	s.pre.stop()
	s.mon.stop()
	s.mu.Lock()
	s.closed = true
	rec := s.recorder
	s.mu.Unlock()
	if rec != nil {
		rec.Shutdown(ctx) // the writers flush and sync while their streams still run
	}
	s.mu.Lock()
	for _, st := range s.streams {
		s.endLocked(st, &StreamError{Code: CodeShutdown}, "shutdown")
	}
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = fmt.Errorf("live shutdown: %w", ctx.Err())
	}
	s.mu.Lock()
	for _, src := range s.sources {
		if src.client != nil {
			src.client.Close()
			src.client = nil
		}
	}
	s.mu.Unlock()
	s.ev.stop()
	return err
}

// config reads the settings and keeps the caps for the work that has no context.
func (s *Service) config(ctx context.Context) (model.LiveConfig, error) {
	cfg, err := s.res.Config(ctx)
	if err != nil {
		return model.LiveConfig{}, fmt.Errorf("live config: %w", err)
	}
	s.mu.Lock()
	s.limits = limitsOf(cfg)
	if cfg.GraceSeconds > 0 {
		s.grace = time.Duration(cfg.GraceSeconds) * time.Second
	}
	s.mu.Unlock()
	return cfg, nil
}

// Acquire adds a viewer hold of owner (the live session's id) on the stream of the channel and
// starts the stream if none runs, under the admission (T-19). Twenty concurrent calls for one
// channel give one stream and twenty holds; a call that meets a stream which is ending waits for
// its end (at most 1 s) and starts it anew. The hold is ready when Hold.Ready is closed.
//
// Errors: model.ErrNotFound for a channel that is unknown or not visible (disabled, missing,
// deleted: no new viewer, T-29), a *model.LiveCapacityError when a cap is reached and nothing
// without a hold can give way, ErrShuttingDown.
func (s *Service) Acquire(ctx context.Context, channelID int64, owner string) (*Hold, error) {
	return s.acquireKind(ctx, channelID, holdViewer, owner)
}

// ErrPrecautionRefused refuses a precautionary hold without a word (architecture 5.3, 6.1): the
// channel has no usable entry of a source with the switch on, or precautionary reception of that
// source rests. The caller drops it silently, never retries at once and never shows it.
var ErrPrecautionRefused = errors.New("live: precaution refused")

// acquireKind adds a hold of kind and owner on the stream of the channel and starts the stream if
// none runs, like Acquire. A stream that runs takes any kind at once; a new stream for a
// precautionary kind is admitted without freeing anything but streams without a hold (it gives
// way, 8.2), and one for preload or automatic needs an entry of a source with the switch on whose
// precautionary reception does not rest (ErrPrecautionRefused). A second hold of the same kind
// and owner on a stream returns the one it has.
func (s *Service) acquireKind(ctx context.Context, channelID int64, kind holdKind, owner string) (*Hold, error) {
	level := levelPrecaution
	switch {
	case kind == holdViewer:
		level = levelViewer
	case kind.durable():
		level = levelDurable
	}
	return s.acquireAs(ctx, channelID, kind, owner, level)
}

// acquireAs is acquireKind with the level of the request in the rank order (admission.go): what a
// new stream may free.
func (s *Service) acquireAs(ctx context.Context, channelID int64, kind holdKind, owner string, level int) (*Hold, error) {
	return s.acquireWith(ctx, channelID, kind, owner, level, false)
}

// acquireWith is acquireAs; hidden lets a recording that runs hold its channel anew after it was
// disabled (T-29: what runs runs on, 11 12). Nothing new takes a hidden channel.
func (s *Service) acquireWith(ctx context.Context, channelID int64, kind holdKind, owner string, level int, hidden bool) (*Hold, error) {
	ch, err := s.res.Channel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if !ch.Visible && !hidden {
		return nil, model.ErrNotFound
	}
	var entries []Entry
	read := func() error {
		if _, err := s.config(ctx); err != nil { // the caps of the admission
			return err
		}
		var err error
		if entries, err = s.res.Entries(ctx, channelID); err != nil {
			return err
		}
		if entries == nil {
			entries = []Entry{}
		}
		return nil
	}
	waited := false // for the rings of streams that end (admitStreamLocked, roomPending)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrShuttingDown
		}
		if st := s.streams[channelID]; st != nil {
			if st.ending {
				done := st.done
				s.mu.Unlock()
				waitDone(ctx, done, s.k.endWait)
				continue
			}
			if st.hidden && !hidden {
				s.mu.Unlock()
				return nil, model.ErrNotFound
			}
			if kind.switched() && !st.switchedAllowedLocked() {
				// The stream receives from a source with the switch off (a viewer started it):
				// a preload or «automatisch» does not hang itself on it. Without a hold (grace)
				// it ends, and the new stream takes an entry of a source with the switch on, but
				// only when that stream may start: what is refused ends no grace (5.3 «Freigabe»;
				// second review of stage 3, finding 5).
				if len(st.holds) > 0 {
					s.mu.Unlock()
					return nil, ErrPrecautionRefused
				}
				if entries == nil {
					s.mu.Unlock()
					if err := read(); err != nil {
						return nil, err
					}
					continue
				}
				if s.precautionRefusedLocked(kind, entries) {
					s.mu.Unlock()
					return nil, ErrPrecautionRefused
				}
				if _, ring := ringFor(entries); !s.fitsLocked(s.limits, ring, level) {
					s.mu.Unlock()
					return nil, &model.LiveCapacityError{}
				}
				s.endLocked(st, nil, "precaution")
				done := st.done
				s.mu.Unlock()
				waitDone(ctx, done, s.k.endWait)
				continue
			}
			if kind.switched() && s.precautionPausedLocked(st) {
				s.mu.Unlock()
				return nil, ErrPrecautionRefused
			}
			h := s.addHoldLocked(st, kind, owner)
			if kind.consumer() {
				s.attachViewerLocked(st)
			}
			s.mu.Unlock()
			return h, nil
		}
		s.mu.Unlock()
		if entries == nil {
			if err := read(); err != nil {
				return nil, err
			}
		}
		s.mu.Lock()
		if s.streams[channelID] != nil || s.closed { // another call started one meanwhile
			s.mu.Unlock()
			continue
		}
		if s.precautionRefusedLocked(kind, entries) || (kind == holdCheck && s.receivedLocked(s.entrySourceLocked(kind, entries))) {
			s.mu.Unlock()
			return nil, ErrPrecautionRefused
		}
		st, err := s.startLocked(ch, entries, level)
		if err != nil {
			s.mu.Unlock()
			var rp *roomPending
			if errors.As(err, &rp) {
				if waited {
					return nil, rp.err
				}
				waited = true
				s.waitRoom(ctx, rp)
				continue
			}
			return nil, err
		}
		st.restart = kind.durable() && level == levelPrecaution
		st.hidden = !ch.Visible
		h := s.addHoldLocked(st, kind, owner)
		if kind.consumer() {
			s.attachViewerLocked(st)
		}
		s.mu.Unlock()
		return h, nil
	}
}

// precautionRefusedLocked reports whether a new stream of kind on entries is refused silently: no
// entry of a source with the switch on that does not rest, or a deferred channel waits. Never for a
// viewer or a durable channel.
func (s *Service) precautionRefusedLocked(kind holdKind, entries []Entry) bool {
	return (kind.switched() && !s.precautionEntryLocked(entries)) ||
		(kind.precautionary() && s.deferralWaitsLocked(s.entrySourceLocked(kind, entries)))
}

// receivedLocked reports whether a stream receives from the source now. A check decides it before
// it writes its mark (checker.allowedLocked) and its start asks again: a viewer may have started on
// the source in between (AK-L-092; third review of stage 3, N8).
func (s *Service) receivedLocked(sourceID int64) bool {
	for _, st := range s.streams {
		if !st.ending && sourceID != 0 && st.cur.SourceID == sourceID {
			return true
		}
	}
	return false
}

// precautionPausedLocked reports whether preloads and «automatisch» leave the stream alone now, also
// when somebody else holds it: precautionary reception of its source rests (patterns A and B, 5.3),
// or a deferred channel waits. On the stream of a viewer they would be dropped a second later, again
// and again, and take the grace after him.
func (s *Service) precautionPausedLocked(st *stream) bool {
	src := s.sources[st.cur.SourceID]
	return (src != nil && s.now().Before(src.restingUntil)) || s.deferralWaitsLocked(st.cur.SourceID)
}

// entrySourceLocked is the source a new precautionary stream of kind would connect to, 0 without
// one.
func (s *Service) entrySourceLocked(kind holdKind, entries []Entry) int64 {
	now := s.now()
	for _, e := range entries {
		if e.Skip == "" && (e.PreloadEnabled || !kind.switched()) && !now.Before(e.AccessRetryAt) &&
			!now.Before(s.sourceLocked(e.SourceID).accessUntil) {
			return e.SourceID
		}
	}
	return 0
}

// precautionEntryLocked reports whether a precautionary stream of the switched kinds may start on
// entries: the first usable entry of a source with the switch on exists and that source does not
// rest (patterns A and B, 5.3). The receiver takes that entry (entryAllowedLocked).
func (s *Service) precautionEntryLocked(entries []Entry) bool {
	now := s.now()
	for _, e := range entries {
		if e.Skip != "" || !e.PreloadEnabled {
			continue
		}
		src := s.sourceLocked(e.SourceID)
		if now.Before(src.accessUntil) || now.Before(e.AccessRetryAt) {
			continue
		}
		return !now.Before(src.restingUntil)
	}
	return false
}

// ringMemoryError is the refusal «ausgelastet» when the system gives no memory for a ring (04 5.3);
// a durable channel is then deferred with the cause memory.
type ringMemoryError struct{ capErr *model.LiveCapacityError }

func (e *ringMemoryError) Error() string { return e.capErr.Error() }
func (e *ringMemoryError) Unwrap() error { return e.capErr }

// ringFor returns the length and the reservation of the ring of a new stream on entries: from the
// parameters stored with the first usable entry, the least ring without one.
func ringFor(entries []Entry) (length time.Duration, ring int64) {
	length = hub.MinLength
	bitrate := int64(0)
	for _, e := range entries {
		if e.Skip == "" {
			length = hub.RingLength(e.Segment)
			bitrate = int64(e.BitrateKbps) * 1000
			break
		}
	}
	return length, hub.Reservation(bitrate, length)
}

// startLocked admits and starts the stream of a channel for a request of level (admission.go).
func (s *Service) startLocked(ch Channel, entries []Entry, level int) (*stream, error) {
	length, ring := ringFor(entries)
	if err := s.admitStreamLocked(s.limits, ring, level, ch.ID); err != nil {
		return nil, err
	}
	h, err := hub.New(hub.Config{Bytes: ring, Length: length})
	if err != nil {
		// The system did not give the memory for the ring: «ausgelastet» (04 5.3).
		s.log.Warn("live ring", "channel_id", ch.ID, "err", err)
		return nil, &ringMemoryError{capErr: &model.LiveCapacityError{}}
	}
	ctx, cancel := context.WithCancel(context.Background())
	now := s.now()
	st := &stream{
		s: s, channelID: ch.ID, ch: ch, hub: h, ring: ring, length: length, ctx: ctx, cancel: cancel,
		done: make(chan struct{}), ready: make(chan struct{}), wake: make(chan struct{}, 1),
		holds: map[*Hold]struct{}{}, state: StateConnecting, stateSince: now, idleSince: now,
	}
	s.streams[ch.ID] = st
	s.wg.Add(1)
	go st.run()
	return st, nil
}

// addHoldLocked adds a hold to a stream that runs or starts. A stream in grace runs on with it; one
// that waits on the ladder gets one attempt at once for a viewer (at most one a minute, 5.3). A
// hold of a kind other than viewer that the owner has on the stream already is returned again.
func (s *Service) addHoldLocked(st *stream, kind holdKind, owner string) *Hold {
	if kind != holdViewer {
		if h := st.holdOfLocked(kind, owner); h != nil {
			return h
		}
	}
	h := &Hold{st: st, kind: kind, owner: owner, at: s.now(), done: make(chan struct{})}
	st.holds[h] = struct{}{}
	if st.grace != nil {
		st.grace.Stop()
		st.grace, st.graceOwner = nil, ""
		if st.state == StateGrace {
			st.setStateLocked(StateRunning)
		}
	}
	if kind.consumer() && (st.state == StateReconnecting || st.state == StateDisturbed) &&
		s.now().Sub(st.lastKick) >= time.Minute {
		st.lastKick = s.now()
		st.poke()
	}
	return h
}

// dropHoldLocked removes a released hold. When it was the last: grace for a viewer who left on
// his own on a running, visible stream (at most one stream in grace per owner), otherwise the
// stream ends at once (also one that is still connecting or waits on the ladder).
func (s *Service) dropHoldLocked(h *Hold, e End) {
	st := h.st
	if _, ok := st.holds[h]; !ok {
		return
	}
	delete(st.holds, h)
	if len(st.holds) > 0 && !st.ending && !st.switchedAllowedLocked() {
		// Only preloads and «automatisch» are left on a source with the switch off: they end
		// (E-28-02 (b); review of stage 3, M4). The reception and the preloading start them again
		// on an entry of a source with the switch on, if the channel has one.
		st.moveSwitchedLocked()
	}
	if len(st.holds) > 0 || st.ending {
		return
	}
	st.idleSince = s.now()
	if e != EndByViewer || h.kind != holdViewer || st.hidden || st.state != StateRunning || s.closed {
		s.endLocked(st, nil, "released")
		return
	}
	for _, o := range s.streams {
		if o != st && o.graceOwner == h.owner && o.grace != nil {
			s.endLocked(o, nil, "grace_replaced")
		}
	}
	st.graceOwner = h.owner
	st.setStateLocked(StateGrace)
	// The callback checks its own timer: one that fired while a viewer came back and left again
	// waits for the lock behind the new grace and must not end it early. The assignment below runs
	// under s.mu, which the callback takes first.
	var tm *time.Timer
	tm = time.AfterFunc(s.graceTime(), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if st.grace == tm && len(st.holds) == 0 {
			s.endLocked(st, nil, "grace_over")
		}
	})
	st.grace = tm
}

func (s *Service) graceTime() time.Duration {
	if s.k.scale > 1 {
		return time.Duration(float64(s.grace) / s.k.scale)
	}
	return s.grace
}

// endLocked ends a stream: its holds end with err (nil: none is left to tell), its connection is
// cancelled, and its goroutine frees the ring and leaves the registry (finish). cause is the code
// of the event ingest_ended.
func (s *Service) endLocked(st *stream, err *StreamError, cause string) {
	if st.ending {
		return
	}
	st.ending = true
	st.endErr, st.endCause = err, cause
	if st.grace != nil {
		st.grace.Stop()
		st.grace = nil
	}
	code := CodeStopped
	if err != nil {
		code = err.Code
	}
	for h := range st.holds {
		if !h.gone {
			h.gone = true
			h.err = &StreamError{Code: code}
			close(h.done)
		}
	}
	clear(st.holds)
	st.cancel()
}

// ReconnectIngest connects the receiver of a channel again at once and starts its ladder anew
// (reconnectLiveIngest); model.ErrNotFound without a receiver.
func (s *Service) ReconnectIngest(_ context.Context, channelID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	if st == nil || st.ending {
		return model.ErrNotFound
	}
	st.resetLadder = true
	if st.connCancel != nil {
		st.connCancel(errKick)
	}
	st.poke()
	return nil
}

// StopIngest ends the receiver of a channel and every hold on it, without grace
// (stopLiveIngest); model.ErrNotFound without a receiver.
func (s *Service) StopIngest(_ context.Context, channelID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	if st == nil || st.ending {
		return model.ErrNotFound
	}
	s.endLocked(st, &StreamError{Code: CodeStopped}, "stopped")
	return nil
}

// EndChannelNow ends the playback on a disabled or missing channel at once («sofort beenden»,
// T-29) and returns the number of viewers it ended. confirm is the number of viewers the
// administrator was shown: a *model.LiveConflictError «active» for a visible channel, «changed»
// with the current number when confirm is missing or differs. Since stage 5 it ends the recordings
// of the channel as well, also those that wait for their stream: they end with a gap
// channel_disabled and stay playable (AK-L-147, AK-L-313); ChannelRecordings is their number.
func (s *Service) EndChannelNow(ctx context.Context, channelID int64, confirm *int) (int, error) {
	ch, err := s.res.Channel(ctx, channelID)
	if err != nil {
		return 0, err
	}
	if ch.Visible {
		return 0, &model.LiveConflictError{Reason: model.LiveConflictActive}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	n := 0
	if st != nil && !st.ending {
		n = st.viewersLocked()
	}
	if confirm == nil || *confirm != n {
		return 0, &model.LiveConflictError{Reason: model.LiveConflictChanged, Viewers: n}
	}
	recs := s.endRecordingsLocked(channelID, dvr.GapChannelDisabled)
	if st != nil && !st.ending {
		st.hidden = true
		s.event(st, "ended_now", "", map[string]any{"viewers": n, "recordings": recs})
		s.endLocked(st, &StreamError{Code: CodeEndedNow}, "ended_now")
	}
	return n, nil
}

// SourceChanged is told by the catalogue after a source was removed or its rules (address,
// credentials, headers, origins) changed (T-29): its client is closed, so every receiver of the
// source ends within moments and drops its values; held streams connect again at once with the
// new rule revision, or with the next entry of the ranking; streams without a hold end. The
// patterns and «Zugang prüfen» of the source are forgotten.
func (s *Service) SourceChanged(sourceID, rulesRev int64, removed bool) {
	s.entriesChanged()
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.sourceLocked(sourceID)
	if rulesRev > src.rev.Load() {
		src.rev.Store(rulesRev)
	}
	if removed {
		src.removed.Store(true)
	}
	src.resetLearnedLocked()
	if src.client != nil {
		src.client.Close()
		src.client = nil
	}
	for ch, m := range s.noPackets {
		if m.sourceID == sourceID {
			delete(s.noPackets, ch)
		}
	}
	for _, st := range s.streams {
		if st.cur.SourceID != sourceID || st.ending {
			continue
		}
		if len(st.holds) == 0 {
			s.endLocked(st, nil, "source_changed")
			continue
		}
		if removed {
			// Its recordings get a gap «Quelle entfernt» until another entry delivers (11 12).
			s.recOutageLocked(st, dvr.GapSourceRemoved, s.now())
		}
		st.poke()
	}
}

// ChannelChanged is told by the catalogue after a channel was enabled, disabled or deleted. A
// channel that is not visible takes no new holder, its stream in grace ends at once, its holds
// other than consumers (preload, automatic, permanent, scheduled, check) end at once, and when its
// last hold goes the stream ends without grace; nothing with a viewer or a recording ends (T-29,
// 11 12). It loses its hint multicast_no_packets: it makes no attempt any more.
func (s *Service) ChannelChanged(channelID int64, visible bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !visible {
		delete(s.noPackets, channelID)
	}
	st := s.streams[channelID]
	if st == nil || st.ending {
		return
	}
	st.hidden = !visible
	if !visible {
		for h := range st.holds {
			if !h.kind.consumer() {
				s.endHoldLocked(h, CodeUnavailable)
			}
		}
	}
	if !visible && len(st.holds) == 0 {
		s.endLocked(st, nil, "channel_disabled")
	}
}

// endHoldLocked ends one hold from the server's side with code and removes it from its stream,
// without grace; the stream ends when it was its last hold.
func (s *Service) endHoldLocked(h *Hold, code string) {
	if h.gone {
		return
	}
	h.gone = true
	h.err = &StreamError{Code: code}
	close(h.done)
	s.dropHoldLocked(h, EndOther)
}

// SourceViewers counts the viewer holds on streams of the source (catalog.Running: the number of
// the confirmation before a source changes).
func (s *Service) SourceViewers(sourceID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, st := range s.streams {
		if st.cur.SourceID == sourceID && !st.ending {
			n += st.viewersLocked()
		}
	}
	return n
}

// ChannelViewers counts the viewer holds on the stream of the channel.
func (s *Service) ChannelViewers(channelID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.streams[channelID]; st != nil && !st.ending {
		return st.viewersLocked()
	}
	return 0
}

// reconcile compares the holds with their owners (04 5.2): a hold of a live session (viewer,
// preload) whose owner is gone is removed and logged as an error; the holds of the reception and
// the checks have owners of their own. A stream without a hold that is neither in grace nor ending is ended,
// so none stays without a hold longer than grace plus a minute.
func (s *Service) reconcile() {
	s.mu.Lock()
	var check []*Hold
	for _, st := range s.streams {
		if st.ending {
			continue
		}
		for h := range st.holds {
			if h.kind == holdViewer || h.kind == holdPreload {
				check = append(check, h)
			}
		}
		if len(st.holds) == 0 && st.grace == nil {
			s.endLocked(st, nil, "no_hold")
		}
	}
	s.mu.Unlock()
	if s.owners == nil {
		return
	}
	for _, h := range check {
		if s.owners.Alive(h.owner) {
			continue
		}
		s.log.Error("live hold without owner removed", "channel_id", h.st.channelID, "reason", string(h.kind))
		s.mu.Lock()
		if !h.gone {
			h.gone = true
			h.err = &StreamError{Code: CodeOwnerGone}
			close(h.done)
			s.dropHoldLocked(h, EndOther)
		}
		s.mu.Unlock()
	}
}

// Ingests lists the running receivers (listLiveIngests), ordered by channel number and name.
//
// Since stage 3 the list also has the durable channels without a receiver: the deferred ones
// (state deferred with the deferral) and those that wait on their extended ladder after an
// outage (state disturbed) or for the confirmation of their targets (state not_permitted), and the name of the schedule of a channel held by its window.
func (s *Service) Ingests(ctx context.Context, q model.LiveIngestQuery) ([]model.LiveIngest, error) {
	type row struct {
		in     model.LiveIngest
		owners []string
	}
	s.mu.Lock()
	var rows []row
	for _, st := range s.streams {
		if st.ending {
			continue
		}
		in := model.LiveIngest{
			ChannelID: st.channelID, ChannelName: st.ch.Name, Number: st.ch.Number,
			SourceName: st.cur.SourceName, SourceRank: st.cur.Rank, SourceSite: st.cur.Site,
			State: st.state, Since: st.since, Viewers: st.viewersLocked(), RingBytes: st.ring, Error: st.lastErr,
			Reasons: st.reasonsLocked(), UDP: st.udpIngest(), ScheduleName: s.scheduleNameLocked(st.channelID),
			Recordings: st.recordingsLocked(), // a number only, never an account (RD-06, AK-L-327)
		}
		if in.Since.IsZero() {
			in.Since = st.stateSince
		}
		if st.state == StateReconnecting || st.state == StateDisturbed {
			in.Attempt, in.OfN = st.attempt, len(s.k.ladder)
		}
		var owners []string
		for h := range st.holds {
			if h.kind == holdViewer {
				owners = append(owners, h.owner)
			}
		}
		rows = append(rows, row{in: in, owners: owners})
	}
	waiting := s.waitingLocked()
	s.mu.Unlock()
	for _, in := range waiting {
		if ch, err := s.res.Channel(ctx, in.ChannelID); err == nil {
			in.ChannelName, in.Number = ch.Name, ch.Number
		}
		rows = append(rows, row{in: in})
	}
	out := make([]model.LiveIngest, 0, len(rows))
	for _, r := range rows {
		in := r.in
		if len(q.States) > 0 && !slices.Contains(q.States, in.State) {
			continue
		}
		if len(q.Reasons) > 0 && !slices.ContainsFunc(in.Reasons, func(x string) bool { return slices.Contains(q.Reasons, x) }) {
			continue
		}
		if st := s.streamOf(in.ChannelID); st != nil {
			in.Params = paramsOf(st.hub.Stats())
		}
		if s.owners != nil {
			for _, o := range r.owners {
				v, ok := s.owners.Viewer(o)
				if !ok {
					continue
				}
				in.ViewersDetail = append(in.ViewersDetail, v)
				if v.Mode == "" || v.Mode == PathOriginal {
					in.Direct++
				} else {
					in.Transcoded++
				}
			}
		}
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Number == 0) != (b.Number == 0) {
			return a.Number != 0
		}
		if a.Number != b.Number {
			return a.Number < b.Number
		}
		return a.ChannelName < b.ChannelName
	})
	return out, nil
}

func (s *Service) streamOf(channelID int64) *stream {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.streams[channelID]
}

// paramsOf reads the parameters of a running stream from its hub.
func paramsOf(st hub.Stats) *model.LiveStreamParams {
	if !st.HaveProgram {
		return nil
	}
	p := &model.LiveStreamParams{VideoCodec: st.Video.Codec, Width: st.Video.Width, Height: st.Video.Height,
		Interlaced: st.Video.Interlaced, BitrateKbps: int(st.Bitrate / 1000)}
	for _, es := range st.Program.Streams {
		switch es.Kind {
		case mpegts.KindVideo:
			if p.VideoCodec == "" {
				p.VideoCodec = es.Codec
			}
		case mpegts.KindAudio:
			p.Audio = append(p.Audio, model.LiveAudioParams{Codec: es.Codec, Language: es.Language})
		case mpegts.KindSubtitle:
			p.Subtitles = append(p.Subtitles, es.Language)
		}
	}
	return p
}

// hostOf returns the host of a site (scheme, host and port), "" when it has none.
func hostOf(site string) string {
	u, err := url.Parse(site)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// waitDone waits for done, at most d or until ctx ends.
func waitDone(ctx context.Context, done <-chan struct{}, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	case <-ctx.Done():
	}
}

// errNoDB is returned by the reads of the log without a database.
var errNoDB = errors.New("live: no database")
