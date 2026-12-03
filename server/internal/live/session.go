package live

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The live sessions of live TV (concept 28 stage 1a, step 1.6; architecture T-9, T-11 to T-14,
// T-21 to T-23, T-26, 8.5 and 10.3; streaming 3.6, 3.7, 4.4 and 5; 08 3.4 and 4): a live session
// belongs to one sign-in, profile and device; switching is a tune inside it with a rising number,
// never a new session (T-9). Each tune holds the stream of its channel (Service.Acquire), decides
// its path (Decide) and cuts its segments (package spool) from the ring of the channel or from the
// output of its own ffmpeg. Only the heartbeat keeps a session alive; the watch time counts the
// delivered segments; the token lt opens the playlists and segments of one tune.
//
// Ends of a session (ended_by): the client (client), 60 s without heartbeat (expired), a reported
// pause without session buffer for 60 s (paused), 15 minutes without a segment request (idle), the
// right or the sign-in gone (revoked, logout), the daily watch limit (watch_limit), the token of a
// tune that was not renewed (expired), the administration (admin, channel) and the shutdown.

// The values of architecture 14.4 and 8.5.
const (
	// HeartbeatInterval is the heartbeat the client sends (heartbeatSeconds).
	HeartbeatInterval = 10 * time.Second
	// HeartbeatTimeout ends a session without heartbeat.
	HeartbeatTimeout = 60 * time.Second
	// PauseTimeout ends a session without session buffer that reports a pause.
	PauseTimeout = 60 * time.Second
	// IdleTimeout ends a session that requests no segment.
	IdleTimeout = 15 * time.Minute
	// RecheckAge is how old the check of right and sign-in at a playlist request or a heartbeat
	// may be.
	RecheckAge = 30 * time.Second
	// Window is the number of segments of a playlist without session buffer (T-10).
	Window = 3
	// SegmentRequests is how many segment requests of one session run at once; a third waits.
	SegmentRequests = 2
	// RewindSlack is how long after one ring length a segment of the run-up still answers
	// (streaming 3.7: after a ring length plus 5 s no request gets a segment from before the tune).
	RewindSlack = 5 * time.Second
	// TranscodeOutputBytes is the output ring of one transcode (8 MiB, 04 8.5).
	TranscodeOutputBytes = 8 << 20
	// RestartsPer and RestartWindow bound the restarts of ffmpeg of one session (04 8.5).
	RestartsPer   = 2
	RestartWindow = 10 * time.Second
	// HandoversPer bounds the handovers of one output in RestartWindow: a source whose sections
	// flap would otherwise start ffmpeg several times a second (an assumption of the build session,
	// addendum «Neustart-Budget» of 3 December 2026). The next one ends the tune.
	HandoversPer = 5

	// endedKeep is how long an ended session answers 410 (or the daily limit) from memory.
	endedKeep = 10 * time.Minute
	// sessionRetention keeps ended rows (RD-12).
	sessionRetention = 14 * 24 * time.Hour
	// touchEvery is the touch of a session row (T-22: at most once a minute).
	touchEvery = time.Minute
	// flushEvery writes the watch time.
	flushEvery = 10 * time.Second
)

// Rates of 08 8 and 04 8.5: tunes per session and per profile, the output changes of a session,
// its heartbeats.
const (
	tunePerSecond, tuneBurst           = 1, 5
	outputPerSecond, outputBurst       = 0.2, 2
	heartbeatPerSecond, heartbeatBurst = 0.5, 3
	tooFastRetry                       = time.Second
)

// Values of live_sessions.ended_by.
const (
	endedByClient     = "client"
	endedByExpired    = "expired"
	endedByPaused     = "paused"
	endedByIdle       = "idle"
	endedByRevoked    = "revoked"
	endedByLogout     = "logout"
	endedByWatchLimit = "watch_limit"
	endedByAdmin      = "admin"
	endedByChannel    = "channel"
	endedByShutdown   = "shutdown"
)

// Channels is what the sessions need of the viewer side (Viewer): the channel as the profile sees
// it (model.ErrNotFound without the right or for an invisible channel) and «Zuletzt gesehen».
type Channels interface {
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
	MarkWatched(ctx context.Context, profileID, channelID int64) error
}

// Playback is the coupling to the limits of file playback (T-26; playback.Service.AdmitLive and
// WatchTime). AdmitLive counts live and file streams under the same start lock: replace runs under
// it before the count, commit registers the session and ends the reservation, release ends an
// unused one. WatchTime includes the watch time of live TV (Sessions.PlayedMs).
type Playback interface {
	AdmitLive(ctx context.Context, session model.Session, replace func()) (commit func(register func()), release func(), err error)
	WatchTime(ctx context.Context, profile model.Profile, now time.Time) (*model.WatchTime, error)
}

// Streams is the stream management (Service).
type Streams interface {
	Acquire(ctx context.Context, channelID int64, owner string) (*Hold, error)
	AdmitSession(ctx context.Context) (release func(), err error)
	ReserveBuffer(ctx context.Context) (release func(), err error)
}

// Budget reserves transcode units for a session (transcode.Manager).
type Budget interface {
	ReserveLive(ctx context.Context, owner string, cost float64) (*transcode.LiveReservation, error)
}

// Transcoder runs the contained live ffmpeg; NewTranscoder adapts transcode.Live.
type Transcoder interface {
	Available() bool
	Start(owner string, t transcode.LiveTarget, in transcode.LiveInput) (Process, error)
	Reconcile(alive func(owner string) bool) int
}

// Process is one run of a live ffmpeg (transcode.LiveProcess).
type Process interface {
	Read(p []byte) (int, error)
	Wait() error
	// Reason says why the run ended: a handover (transcode.ErrSourceWrap, ErrRunRenewal,
	// ErrNewSection) starts the next run with the same input.
	Reason() error
	Stop()
}

// NewTranscoder returns the Transcoder of the live ffmpeg processes of l.
func NewTranscoder(l *transcode.Live) Transcoder { return liveTranscoder{l} }

type liveTranscoder struct{ l *transcode.Live }

func (t liveTranscoder) Available() bool { return t.l.Available() }

func (t liveTranscoder) Start(owner string, tg transcode.LiveTarget, in transcode.LiveInput) (Process, error) {
	p, err := t.l.Start(owner, tg, in)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (t liveTranscoder) Reconcile(alive func(owner string) bool) int { return t.l.Reconcile(alive) }

// SessionOptions configure NewSessions.
type SessionOptions struct {
	DB *store.DB
	// Key is the HMAC key of the token lt (secrets.Keyring.Derive(TokenKeyLabel)).
	Key      []byte
	Rights   *Rights
	Channels Channels
	// Playback may be nil (no stream and watch limits; tests).
	Playback Playback
	// Budget and Transcoder may be nil: then every path that needs ffmpeg is refused with
	// ReasonContainment, the direct path stays.
	Budget     Budget
	Transcoder Transcoder
	// Host is what the server offers for live transcodes (its backend); Available comes from
	// Transcoder.
	Host transcode.Capabilities
	// Recordings plays recordings in live sessions (stage 5, NewRecordingSource); nil: a session
	// with recordingId is 404.
	Recordings RecordingSource
	Logger     *slog.Logger
	Now        func() time.Time

	// knobs of the package's tests
	timing *sessionTiming
}

// sessionTiming are the periods of the sessions; the tests run them faster.
type sessionTiming struct {
	sweep, heartbeat, pause, idle, recheck, flush, touch, reconcile time.Duration
	tuneWait, firstByte, startTotal                                 time.Duration
	renewAfter, lifetime                                            time.Duration
}

func defaultTiming() sessionTiming {
	return sessionTiming{sweep: time.Second, heartbeat: HeartbeatTimeout, pause: PauseTimeout, idle: IdleTimeout,
		recheck: RecheckAge, flush: flushEvery, touch: touchEvery, reconcile: time.Minute, tuneWait: TuneWait,
		firstByte: ingest.DefaultFirstByte, startTotal: StartTotal, renewAfter: TokenRenewAfter, lifetime: TokenLifetime}
}

// Sessions is the live session service: the session methods and the play routes of
// api.LiveService (CreateSession, Tune, Heartbeat, SetOutput, EndSession, AuthorizePlay, Master,
// Media, Segment; Viewer has the others), the Owners of the stream management, the LiveTV of file
// playback and the LiveWatch of the statistics. Bind gives it the stream management; Run does its
// background work.
type Sessions struct {
	db       *store.DB
	read     *liveq.Queries
	write    *liveq.Queries
	key      []byte
	rights   *Rights
	channels Channels
	playback Playback
	budget   Budget
	tc       Transcoder
	host     transcode.Capabilities
	recs     RecordingSource
	log      *slog.Logger
	now      func() time.Time
	tm       sessionTiming

	streams Streams

	mu       sync.Mutex
	pool     TimeshiftPool // the session buffers (stage 4); nil: none
	sessions map[string]*liveSession
	gone     map[string]goneSession
	profiles map[int64]*ratelimit.Limiter // tune throttle per profile
	closed   bool

	wmu     sync.Mutex
	pending map[int64]map[int64]int64 // unwritten watch time: profile → quarter → ms
	fmu     sync.Mutex                // one flush at a time: a value in pending is written once
}

// goneSession is what an ended session leaves in memory for its answers.
type goneSession struct {
	profileID int64
	endedBy   string
	at        time.Time
}

// NewSessions returns the session service; Bind must give it the stream management before use.
func NewSessions(o SessionOptions) *Sessions {
	s := &Sessions{db: o.DB, key: o.Key, rights: o.Rights, channels: o.Channels, playback: o.Playback,
		budget: o.Budget, tc: o.Transcoder, host: o.Host, recs: o.Recordings, log: o.Logger, now: o.Now, tm: defaultTiming(),
		sessions: map[string]*liveSession{}, gone: map[string]goneSession{}, profiles: map[int64]*ratelimit.Limiter{},
		pending: map[int64]map[int64]int64{}}
	if o.DB != nil {
		s.read, s.write = liveq.New(o.DB.Read), liveq.New(o.DB.Write)
	}
	if o.timing != nil {
		s.tm = *o.timing
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.log = s.log.With("component", "live_sessions")
	if s.now == nil {
		s.now = time.Now
	}
	if len(s.key) == 0 {
		s.key = make([]byte, 32)
		_, _ = rand.Read(s.key) // crypto/rand.Read never fails
	}
	if s.rights != nil {
		s.rights.OnRevoked(s.revoked)
	}
	return s
}

// Bind gives the sessions the stream management (the Service built with these Sessions as its
// Owners).
func (s *Sessions) Bind(streams Streams) { s.streams = streams }

// liveSession is one live session in memory.
type liveSession struct {
	id         string
	loginID    int64
	accountID  int64
	profileID  int64
	deviceKey  string // device of the sign-in, or the sign-in itself without one (RD-10)
	deviceID   string
	deviceName string
	email      string
	profile    string
	login      model.Session // the request's session at the start: limits and rights
	caps       *model.PlaybackCapabilities
	interlaced bool
	player     Player
	started    time.Time
	place      func() // the place under max_sessions
	// recording is the recording the session plays (stage 5, kind recording); "" for live TV. rec
	// is its playback once it opened (session_recording.go); a recording session has no tune.
	recording string
	rec       *recPlay

	tuneLimit, outputLimit, beatLimit *ratelimit.Limiter
	segSlots                          chan struct{}

	mu          sync.Mutex
	output      model.LiveOutput
	seq         int
	cur         *tune
	superseded  chan struct{} // closed when a newer tune overtakes the waiting one
	heartbeat   time.Time
	playing     bool
	pausedSince time.Time
	position    time.Time
	lastSegment time.Time
	checked     time.Time
	touched     time.Time
	ended       bool // ended or replaced; no longer counted
	endedBy     string
	closed      bool // its resources are given back
	done        chan struct{}
	res         *transcode.LiveReservation
	resBuf      func()
	// zapList is the list the client switches through, as it named it last (stage 3: the
	// preloading of the neighbours); nil = all channels by number.
	zapList *model.LiveZapList
	// tsRight is the effective right «Timeshift» as the last tune or check saw it (stage 4): a
	// buffer after a failed location comes back only with it.
	tsRight bool
	// restarts are the restarts of ffmpeg in the last RestartWindow that the viewer caused: seeks
	// and output changes (04 8.5, 10 6: «höchstens zwei Neustarts je Sitzung in 10 Sekunden»). A
	// tune to another channel starts with none, and handovers count apart (handovers) and are never
	// braked (addendum «Neustart-Budget» of 3 December 2026).
	restarts []time.Time
	// handovers counts the handovers of ffmpeg of the session (a clock wrap, the renewal, a new
	// section): each starts the next run at once.
	handovers int64
}

// bookRestart books a restart of ffmpeg at now: wait is how long it must wait for its place among
// RestartsPer in RestartWindow. With refuse a restart that would wait is not booked (false).
func (ss *liveSession) bookRestart(now time.Time, refuse bool) (wait time.Duration, ok bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	keep := ss.restarts[:0]
	for _, at := range ss.restarts {
		if now.Sub(at) < RestartWindow {
			keep = append(keep, at)
		}
	}
	ss.restarts = keep
	if len(ss.restarts) >= RestartsPer {
		wait = RestartWindow - now.Sub(ss.restarts[len(ss.restarts)-RestartsPer])
	}
	if wait > 0 && refuse {
		return wait, false
	}
	ss.restarts = append(ss.restarts, now.Add(max(wait, 0)))
	return wait, true
}

// handover counts a handover of ffmpeg and returns how many the session had.
func (ss *liveSession) handover() int64 {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.handovers++
	return ss.handovers
}

// endState reports whether the session ended and why.
func (ss *liveSession) endState() (bool, string) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.ended, ss.endedBy
}

func (s *Sessions) newLimiter(name string, per float64, burst int) *ratelimit.Limiter {
	return ratelimit.New(name, per, burst, ratelimit.WithClock(s.now))
}

// allowProfileTune takes one tune of the profile from its bucket.
func (s *Sessions) allowProfileTune(profileID int64) bool {
	s.mu.Lock()
	l, ok := s.profiles[profileID]
	if !ok {
		l = s.newLimiter("live-tune-profile", tunePerSecond, tuneBurst)
		s.profiles[profileID] = l
	}
	s.mu.Unlock()
	return l.Allow()
}

func tooFast() error { return &model.LiveTooFastError{RetryAfter: tooFastRetry} }

// CreateSession implements api.LiveService: right, channel, throttle, the server cap of live
// sessions, the stream and watch limits shared with file playback (the open session of the same
// device and profile ends first, under the same start lock), then the first tune, which waits up
// to 3 s for the first segment. A request with a recording plays it (stage 5, createRecording).
func (s *Sessions) CreateSession(ctx context.Context, session model.Session, req model.LiveSessionRequest) (model.LiveSession, error) {
	start := time.Now()
	if req.RecordingID != "" {
		return s.createRecording(ctx, session, req)
	}
	if err := s.rights.Check(session); err != nil {
		return model.LiveSession{}, err
	}
	ch, err := s.channels.Channel(ctx, session, req.ChannelID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if !s.allowProfileTune(session.Profile.ID) {
		return model.LiveSession{}, tooFast()
	}
	ss, err := s.admit(ctx, session, req, "")
	if err != nil {
		return model.LiveSession{}, err
	}
	now := s.now()
	if s.write != nil {
		err := s.write.InsertLiveSession(context.WithoutCancel(ctx), liveq.InsertLiveSessionParams{ID: ss.id,
			SessionID: nullInt(session.ID), AccountID: session.Account.ID, ProfileID: session.Profile.ID,
			DeviceID: nullStr(session.DeviceID), ChannelID: nullInt(ch.ID), TuneSeq: 0, Now: now.UnixMilli()})
		if err != nil {
			s.finish(ss, endedByClient, EndOther)
			return model.LiveSession{}, fmt.Errorf("insert live session: %w", err)
		}
	}
	out, err := s.tune(ctx, ss, ch, model.LiveTuneDirect, start, session.LiveRights().Timeshift)
	if err != nil && !errors.Is(err, model.ErrLiveSuperseded) {
		s.finish(ss, endedByClient, EndOther)
	}
	if err == nil {
		s.liveActions(ctx, session, &out)
	}
	return out, err
}

// admit opens a session after its checks: the server cap of live sessions, the stream and watch
// limits shared with file playback (the open session of the same device and profile ends first,
// under the same start lock); it returns the registered session. recordingID names the recording a
// session plays (stage 5), "" for live TV.
func (s *Sessions) admit(ctx context.Context, session model.Session, req model.LiveSessionRequest, recordingID string) (*liveSession, error) {
	if s.streams == nil {
		return nil, errors.New("live sessions: no stream management bound")
	}
	place, err := s.streams.AdmitSession(ctx)
	if errors.Is(err, ErrShuttingDown) {
		return nil, &model.LiveCapacityError{}
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	ss := &liveSession{id: ulid.Make().String(), loginID: session.ID, accountID: session.Account.ID, profileID: session.Profile.ID,
		deviceID: session.DeviceID, deviceKey: deviceKey(session), login: session, caps: req.Capabilities,
		interlaced: req.InterlacedOK, player: PlayerFor(req.Capabilities, session.IsBearer()), started: now, place: place,
		tuneLimit: s.newLimiter("live-tune", tunePerSecond, tuneBurst), outputLimit: s.newLimiter("live-output", outputPerSecond, outputBurst),
		beatLimit: s.newLimiter("live-heartbeat", heartbeatPerSecond, heartbeatBurst), segSlots: make(chan struct{}, SegmentRequests),
		output: req.Output, heartbeat: now, playing: true, lastSegment: now, checked: now, touched: now, done: make(chan struct{}),
		recording: recordingID}
	if req.ZapList != nil {
		z := *req.ZapList
		ss.zapList = &z
	}
	if req.Capabilities != nil {
		ss.deviceName = req.Capabilities.Name
	}
	ss.tuneLimit.Allow() // the create is the first tune of the session
	if s.read != nil {
		if n, err := s.read.GetLiveViewerNames(ctx, session.Profile.ID); err == nil {
			ss.email, ss.profile = n.AccountEmail, n.ProfileName
		}
	}
	var replaced []*liveSession
	replace := func() { replaced = s.detachDevice(ss) }
	commit, release := func(register func()) { register() }, func() {}
	if s.playback != nil {
		commit, release, err = s.playback.AdmitLive(ctx, session, replace)
		if err != nil {
			place()
			s.finishAll(replaced, endedByClient, EndByViewer)
			return nil, err
		}
	} else {
		replace()
	}
	registered := false
	commit(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.closed {
			s.sessions[ss.id] = ss
			registered = true
		}
	})
	release()
	s.finishAll(replaced, endedByClient, EndByViewer)
	if !registered {
		place()
		return nil, &model.LiveCapacityError{}
	}
	return ss, nil
}

// deviceKey is the device a session is bound to: the device of the sign-in (app bearer, the
// device id of the browser), else the sign-in itself (RD-10, RT-11).
func deviceKey(session model.Session) string {
	if session.DeviceID != "" {
		return "d:" + session.DeviceID
	}
	return fmt.Sprintf("s:%d", session.ID)
}

// detachDevice marks the open sessions of the same profile and device as ended (they stop
// counting at once) and returns them; it runs under the start lock of package playback, so it only
// touches memory.
func (s *Sessions) detachDevice(ss *liveSession) []*liveSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*liveSession
	for _, o := range s.sessions {
		if o.profileID != ss.profileID || o.deviceKey != ss.deviceKey {
			continue
		}
		o.mu.Lock()
		if !o.ended {
			o.ended, o.endedBy = true, endedByClient
			out = append(out, o)
		}
		o.mu.Unlock()
	}
	return out
}

// own returns the session id of the profile: model.ErrNotFound for an unknown id and a session of
// another profile, model.ErrLiveSessionGone for an own ended one (RT-12).
func (s *Sessions) own(ctx context.Context, session model.Session, id string) (*liveSession, error) {
	s.mu.Lock()
	ss := s.sessions[id]
	g, isGone := s.gone[id]
	s.mu.Unlock()
	switch {
	case ss != nil && ss.profileID == session.Profile.ID:
		if ended, _ := ss.endState(); ended {
			return ss, model.ErrLiveSessionGone
		}
		return ss, nil
	case ss != nil:
		return nil, model.ErrNotFound
	case isGone && g.profileID == session.Profile.ID:
		return nil, goneErr(g.endedBy)
	case isGone:
		return nil, model.ErrNotFound
	}
	if s.read == nil {
		return nil, model.ErrNotFound
	}
	row, err := s.read.GetLiveSessionOwner(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.ProfileID != session.Profile.ID) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get live session: %w", err)
	}
	return nil, model.ErrLiveSessionGone
}

// goneErr is the answer to an own ended session.
func goneErr(endedBy string) error {
	if endedBy == endedByWatchLimit {
		return &model.WatchLimitError{}
	}
	return model.ErrLiveSessionGone
}

// Tune implements api.LiveService: right, own session, channel, throttle per session and
// profile; then the tune, which waits up to 3 s for the first segment and answers
// model.ErrLiveSuperseded when a newer tune overtakes it. The direction and the zap list of req
// serve the preloading of the neighbours (stage 3, preload.go): a tune without a zap list keeps
// the list the session named last.
func (s *Sessions) Tune(ctx context.Context, session model.Session, liveSessionID string, req model.LiveTuneRequest) (model.LiveSession, error) {
	start := time.Now()
	channelID := req.ChannelID
	if err := s.rights.Check(session); err != nil {
		return model.LiveSession{}, err
	}
	ss, err := s.own(ctx, session, liveSessionID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if ss.recording != "" {
		// A session that plays a recording has no channel to switch (stage 5).
		return model.LiveSession{}, &model.LiveConflictError{Reason: model.LiveConflictSessionKind}
	}
	ch, err := s.channels.Channel(ctx, session, channelID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if !ss.tuneLimit.Allow() || !s.allowProfileTune(ss.profileID) {
		return model.LiveSession{}, tooFast()
	}
	if req.ZapList != nil {
		ss.mu.Lock()
		z := *req.ZapList
		ss.zapList = &z
		ss.mu.Unlock()
	}
	dir := req.Direction
	if dir == "" {
		dir = model.LiveTuneDirect
	}
	out, err := s.tune(ctx, ss, ch, dir, start, session.LiveRights().Timeshift)
	if err == nil {
		s.liveActions(ctx, session, &out)
	}
	return out, err
}

// SetOutput implements api.LiveService: a new output generation of the current tune with the
// chosen quality, audio or subtitle track (at most two in 10 s: each may restart ffmpeg).
func (s *Sessions) SetOutput(ctx context.Context, session model.Session, liveSessionID string, out model.LiveOutput) (model.LiveSession, error) {
	if err := s.rights.Check(session); err != nil {
		return model.LiveSession{}, err
	}
	ss, err := s.own(ctx, session, liveSessionID)
	if err != nil {
		return model.LiveSession{}, err
	}
	if !ss.outputLimit.Allow() {
		return model.LiveSession{}, tooFast()
	}
	ss.mu.Lock()
	t, rp := ss.cur, ss.rec
	ss.mu.Unlock()
	if t != nil {
		if err := t.validOutput(out); err != nil {
			return model.LiveSession{}, err
		}
	}
	if rp != nil {
		rp.mu.Lock()
		p := rp.params
		rp.mu.Unlock()
		if err := validTracks(p, out); err != nil {
			return model.LiveSession{}, err
		}
	}
	ss.mu.Lock()
	if out.Quality != "" {
		ss.output.Quality = out.Quality
	}
	if out.AudioTrack != nil {
		v := *out.AudioTrack
		ss.output.AudioTrack = &v
	}
	if out.SubtitleTrack != nil {
		v := *out.SubtitleTrack
		ss.output.SubtitleTrack = &v
	}
	ss.mu.Unlock()
	if rp != nil {
		pos, err := rp.setOutput(ctx)
		if err != nil {
			return model.LiveSession{}, err
		}
		ls := rp.view()
		ls.StartPosition = pos
		return ls, nil
	}
	var pos float64
	if t != nil {
		// With a session buffer the new output starts where the viewer is (10 6), not at live.
		pos = t.keepPlace()
		if t.path() != PathOriginal && t.path() != "" {
			ss.bookRestart(s.now(), false) // a new ffmpeg counts with the seeks
		}
		t.redecide()
	}
	ls := s.view(ss, t)
	ls.StartPosition = pos
	s.liveActions(ctx, session, &ls)
	return ls, nil
}

// validTracks checks the tracks of a SetOutput against the parameters p (422 on field audioTrack
// or subtitleTrack); nil before the parameters are known.
func validTracks(p ChannelParams, o model.LiveOutput) error {
	if p.VideoPID == 0 && len(p.Audio) == 0 {
		return nil
	}
	v := &model.ValidationError{}
	if a := o.AudioTrack; a != nil && (*a < 0 || *a >= len(p.Audio)) {
		v = v.Add("audioTrack", "invalid_value")
	}
	if st := o.SubtitleTrack; st != nil && *st != -1 && (*st < 0 || *st >= len(p.Subtitles)) {
		v = v.Add("subtitleTrack", "invalid_value")
	}
	if len(v.Fields) > 0 {
		return v
	}
	return nil
}

// liveActions completes the answer of a live session (stage 5): «Aufnehmen» (LD-04) with the
// right «Aufnahmen» and without a running instant recording of the profile on the channel, and the
// tracks of the source outside the transport stream a recording would not keep (U-16, Z-17).
func (s *Sessions) liveActions(ctx context.Context, session model.Session, ls *model.LiveSession) {
	if ls.Channel == nil {
		return
	}
	if o, ok := s.streams.(interface {
		OutOfStreamTracks(channelID int64) []model.LiveOutOfStreamTrack
	}); ok {
		ls.OutOfStreamTracks = o.OutOfStreamTracks(ls.Channel.ID)
	}
	if s.recs == nil || s.read == nil || !session.LiveRights().Recordings {
		return
	}
	n, err := s.read.RcpRunningInstant(ctx, liveq.RcpRunningInstantParams{ProfileID: nullInt(session.Profile.ID), ChannelID: nullInt(ls.Channel.ID)})
	if err != nil {
		s.log.WarnContext(ctx, "count the running instant recordings", "session", ls.ID, "err", err)
		return
	}
	if ls.Actions == nil {
		ls.Actions = &model.LiveSessionActions{}
	}
	ls.Actions.Record = n == 0
}

// EndSession implements api.LiveService: the client ends its session (idempotent); the stream
// stays in grace for 30 s when it was its last viewer.
func (s *Sessions) EndSession(ctx context.Context, session model.Session, liveSessionID string) error {
	if err := s.rights.Check(session); err != nil {
		return err
	}
	ss, err := s.own(ctx, session, liveSessionID)
	switch {
	case errors.Is(err, model.ErrLiveSessionGone), errors.Is(err, model.ErrWatchLimit):
		if ss != nil {
			s.finish(ss, endedByClient, EndByViewer)
		}
		return nil
	case err != nil:
		return err
	}
	s.finish(ss, endedByClient, EndByViewer)
	return nil
}

// finishAll ends sessions that were detached (replaced by the same device).
func (s *Sessions) finishAll(list []*liveSession, by string, e End) {
	// In parallel: each end may wait up to 2 s for an ffmpeg, the shutdown must not add them up.
	var wg sync.WaitGroup
	for _, ss := range list {
		wg.Go(func() { s.finish(ss, by, e) })
	}
	wg.Wait()
}

// finish ends a session: its tune and hold go (with grace only for an end by the viewer), its
// transcode units, buffers and its place are given back, its watch time is written and its row
// ends. It is idempotent; the first reason wins.
func (s *Sessions) finish(ss *liveSession, by string, e End) {
	ss.mu.Lock()
	if ss.closed {
		ss.mu.Unlock()
		return
	}
	if !ss.ended || ss.endedBy == "" {
		ss.endedBy = by
	}
	ss.ended, ss.closed = true, true
	by = ss.endedBy
	t, rp := ss.cur, ss.rec
	ss.cur, ss.rec = nil, nil
	if ss.superseded != nil {
		close(ss.superseded)
		ss.superseded = nil
	}
	res, resBuf := ss.res, ss.resBuf
	ss.res, ss.resBuf = nil, nil
	close(ss.done)
	ss.mu.Unlock()
	if zp, ok := s.streams.(zapper); ok {
		zp.zapEnded(ss.id) // its preloads end before its own hold
	}
	now := s.now()
	if t != nil {
		t.stop(e)
		s.endTuneRow(ss, t, now)
	}
	if rp != nil {
		rp.halt()
		rp.saveProgress(context.Background(), now, true)
	}
	if res != nil {
		res.Release()
	}
	if resBuf != nil {
		resBuf()
	}
	ss.place()
	s.mu.Lock()
	delete(s.sessions, ss.id)
	s.gone[ss.id] = goneSession{profileID: ss.profileID, endedBy: by, at: now}
	s.mu.Unlock()
	s.flush(context.Background(), ss.profileID)
	if s.write != nil {
		if _, err := s.write.EndLiveSession(context.Background(), liveq.EndLiveSessionParams{Now: now.UnixMilli(), EndedBy: by, ID: ss.id}); err != nil {
			s.log.Warn("end live session row", "session", ss.id, "err", err)
		}
	}
	if ss.recording != "" {
		// A session on a recording logs no profile: the log never joins a profile to a recording
		// (15 «Protokolle»: of a recording only its identifier, without account and profile).
		s.log.Info("live session ended", "session", ss.id, "ended_by", by)
		return
	}
	s.log.Info("live session ended", "session", ss.id, "profile_id", ss.profileID, "ended_by", by)
}

// endWhere ends the open sessions for which match holds.
func (s *Sessions) endWhere(match func(*liveSession) bool, by string, e End) int {
	s.mu.Lock()
	var list []*liveSession
	for _, ss := range s.sessions {
		if match(ss) {
			list = append(list, ss)
		}
	}
	s.mu.Unlock()
	s.finishAll(list, by, e)
	return len(list)
}

// revoked is the subscriber of the event «Recht entzogen» (Rights.OnRevoked): the live sessions of
// the profile, or of every profile of the account, end at once (T-29: within 10 s). When only
// «Timeshift» went off, their session buffers go and the playback stays (04 9, AK-L-029).
func (s *Sessions) revoked(_ context.Context, rv Revocation) error {
	match := func(ss *liveSession) bool {
		return ss.accountID == rv.AccountID && (rv.ProfileID == 0 || ss.profileID == rv.ProfileID)
	}
	if rv.Reason == RevokedTimeshift {
		s.dropTimeshift(match)
		return nil
	}
	s.endWhere(match, endedByRevoked, EndOther)
	return nil
}

// EndProfile implements playback.LiveTV: the end of a profile's playback (daily limit reached,
// profile deleted) ends its live sessions.
func (s *Sessions) EndProfile(_ context.Context, profileID int64, stoppedBy string) error {
	by := endedByRevoked
	if stoppedBy == model.StoppedByLimit {
		by = endedByWatchLimit
	}
	s.endWhere(func(ss *liveSession) bool { return ss.profileID == profileID }, by, EndOther)
	return nil
}

// EndLogin ends the live sessions of a sign-in at once (logout, profile switch); without it they
// end at the next check of the sign-in, at most 30 s later.
func (s *Sessions) EndLogin(loginID int64) int {
	return s.endWhere(func(ss *liveSession) bool { return ss.loginID == loginID }, endedByLogout, EndOther)
}

// ActiveStreams implements playback.LiveTV: the open live sessions of the profile and of the
// account (each is one stream, T-26).
func (s *Sessions) ActiveStreams(profileID, accountID int64) (profile, account int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.sessions {
		if ended, _ := ss.endState(); ended {
			continue
		}
		if ss.accountID == accountID {
			account++
			if ss.profileID == profileID {
				profile++
			}
		}
	}
	return profile, account
}

// ActiveSession describes a running live session for the administration (listStreams).
type ActiveSession struct {
	ID                              string
	AccountID, ProfileID            int64
	AccountEmail, ProfileName       string
	DeviceID, DeviceName            string
	ChannelID                       int64
	ChannelName                     string
	ChannelNumber                   int
	Path                            string
	Started, LastSegment, Heartbeat time.Time
	// Recording: the session plays a recording (stage 5) and has no channel; the administration
	// shows it without title, channel or profile of the recording (LA-21 «Private Aufnahme», RD-06).
	Recording bool
}

// ActiveSessions lists the open live sessions, oldest first.
func (s *Sessions) ActiveSessions() []ActiveSession {
	s.mu.Lock()
	list := make([]*liveSession, 0, len(s.sessions))
	for _, ss := range s.sessions {
		list = append(list, ss)
	}
	s.mu.Unlock()
	out := make([]ActiveSession, 0, len(list))
	for _, ss := range list {
		ss.mu.Lock()
		if !ss.ended {
			a := ActiveSession{ID: ss.id, AccountID: ss.accountID, ProfileID: ss.profileID, AccountEmail: ss.email,
				ProfileName: ss.profile, DeviceID: ss.deviceID, DeviceName: ss.deviceName, Started: ss.started,
				LastSegment: ss.lastSegment, Heartbeat: ss.heartbeat}
			if t := ss.cur; t != nil {
				a.ChannelID, a.ChannelName, a.ChannelNumber, a.Path = t.channel.ID, t.channel.Name, t.channel.Number, t.path()
			}
			if rp := ss.rec; rp != nil {
				a.Recording, a.Path = true, rp.path()
			}
			out = append(out, a)
		}
		ss.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// StopSession ends a live session for the administration (stopStream with kind live, AK-L-168);
// model.ErrNotFound for an unknown or ended one.
func (s *Sessions) StopSession(_ context.Context, id string) error {
	s.mu.Lock()
	ss := s.sessions[id]
	s.mu.Unlock()
	if ss == nil {
		return model.ErrNotFound
	}
	if ended, _ := ss.endState(); ended {
		return model.ErrNotFound
	}
	s.finish(ss, endedByAdmin, EndOther)
	return nil
}

// Alive implements Owners: the session still runs.
func (s *Sessions) Alive(owner string) bool {
	s.mu.Lock()
	ss := s.sessions[owner]
	s.mu.Unlock()
	if ss == nil {
		return false
	}
	ended, _ := ss.endState()
	return !ended
}

// Viewer implements Owners: who watches, for listLiveIngests.
func (s *Sessions) Viewer(owner string) (model.LiveIngestViewer, bool) {
	s.mu.Lock()
	ss := s.sessions[owner]
	s.mu.Unlock()
	if ss == nil {
		return model.LiveIngestViewer{}, false
	}
	// Paused or behind the live edge (Z-6), outside the lock of the session: the buffer has its own.
	ss.mu.Lock()
	cur, playing := ss.cur, ss.playing
	ss.mu.Unlock()
	shifted := cur != nil && cur.timeshiftState(s.now(), playing) != ""
	ss.mu.Lock()
	defer ss.mu.Unlock()
	v := model.LiveIngestViewer{AccountEmail: ss.email, ProfileName: ss.profile, DeviceName: ss.deviceName, Shifted: shifted}
	if ss.cur != nil {
		v.Mode = ss.cur.path()
		ss.cur.mu.Lock()
		if ss.cur.haveDec {
			v.AudioOmitted = ss.cur.dec.AudioOmitted
		}
		ss.cur.mu.Unlock()
	}
	return v, true
}

var _ Owners = (*Sessions)(nil)

// Shutdown ends every session (ended_by shutdown) and refuses new ones.
func (s *Sessions) Shutdown() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.endWhere(func(*liveSession) bool { return true }, endedByShutdown, EndOther)
}

func nullInt(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: v != 0} }

func nullStr(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }
