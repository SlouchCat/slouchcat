package dvr

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The recording service (P5, 11-dvr.md 1 to 4, 7, 8; 07-datenmodell.md 4.3, 5.1a, 8.3, 10): the
// operations of api.LiveRecordingService and api.ProfileLiveUsageService, the planner that starts
// and ends the recordings without a signed-in user (planner.go), the quota (quota.go), the
// conflicts (conflicts.go), the access (access.go), the retention and the purge (retention.go,
// purge.go, jobs.go) and the hooks of the rights and of a deletion (service_rights.go).

// Channels is the part of the viewer service of package live the recordings need: a channel the
// profile sees (model.ErrNotFound otherwise).
type Channels interface {
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
}

// Programme is a programme of the guide with the features of the programme reference (07 3.10); a
// zero Stop is an unknown end.
type Programme struct {
	Start, Stop                time.Time
	Title, TitleNorm, Subtitle string
	EpisodeNS, Onscreen, ExtID string
}

// ProgrammeTarget is the programme of a programmeRef with its channel and the EPG channel of the
// mapping at this moment (for information only).
type ProgrammeTarget struct {
	ChannelID   int64
	EPGSourceID int64
	XMLTVID     string
	Programme
}

// Programmes is the part of the programme guide the recordings need (the guide of package
// live/epg through an adapter; dvr does not import epg, whose tests import package live): Target
// resolves a programmeRef for the session (the right and the visible channel first,
// model.ErrNotFound; model.ErrLiveNoEPG for a channel without programme data); Window answers
// the programmes of a channel that start between from and to, and false for a channel without
// programme data.
type Programmes interface {
	Target(ctx context.Context, session model.Session, ref string) (ProgrammeTarget, error)
	Window(ctx context.Context, channelID int64, from, to time.Time) ([]Programme, bool, error)
}

// ServiceOptions configure NewService.
type ServiceOptions struct {
	DB         *store.DB
	Recorder   *Recorder
	Streams    Streams
	Space      Space
	Notifier   Notifier
	Channels   Channels
	Programmes Programmes
	// Series is the guide of the series rules (stage 6); nil: a series rule plans nothing.
	Series SeriesGuide
	Queue  *jobs.Queue // nil: the purge runs only through Purge (tests)
	Clock  Clock       // nil: SystemClock
	Logger *slog.Logger
	// Location is the time zone of the server (11 3.5); nil: time.Local. The daily check of the
	// conflicts runs at 04:00 there (interpretation Z-23).
	Location *time.Location
	// Blocked reports whether a deletion of the profile or its account blocks new starts
	// (live.Rights.Blocked, RD-01 step 1); nil: never.
	Blocked func(accountID, profileID int64) bool
	// EndPlayback ends the sessions that play a recording (the deletion, 07 10.5; live.Sessions);
	// nil: none.
	EndPlayback func(recordingID string)
	// SingleStream reports the source of a channel and whether it is observed in the single
	// stream mode now (K-7, 11 3.3a); nil: never.
	SingleStream func(channelID int64) (sourceID int64, single bool)
	// GOP is the stored group of pictures of a channel; the effective warm-up is at least it plus
	// 10 seconds (11 3.3, RB-02); nil: unknown.
	GOP func(channelID int64) time.Duration
	// Sandbox is the sandbox mode (ADR 0057): a purge that meets a location it may not open ends
	// with model.ErrSandbox «übersprungen» (R13-1).
	Sandbox bool
}

// Service is the recording service. NewService builds it, Start runs the planner, Close stops it.
type Service struct {
	o           ServiceOptions
	read, write *liveq.Queries

	mu      sync.Mutex
	entries map[string]*planEntry
	stop    func() bool // the one timer of the planner
	wake    time.Time   // when it fires
	checked struct {    // the last comparison of the wall and the monotonic clock (11 3.2 step 5)
		wall time.Time
		mono time.Duration
	}
	daily   time.Time // the next daily check of the conflicts (Z-23)
	started bool
	closed  bool
	closing chan struct{} // closed by Close
	wg      sync.WaitGroup
	reloads atomic.Int64 // lists rebuilt after a jump of the clock
	opens   atomic.Int64 // runs of «Empfang öffnen»

	// rulesMu orders the runs over the appointments of the rules: expand and reconcile take it and
	// never run at the same time (interpretation Z-24 of stage 6).
	rulesMu sync.Mutex
}

// NewService returns the recording service. It plans nothing until Start.
func NewService(o ServiceOptions) *Service {
	if o.Clock == nil {
		o.Clock = SystemClock()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	return &Service{o: o, read: liveq.New(o.DB.Read), write: liveq.New(o.DB.Write), entries: map[string]*planEntry{},
		closing: make(chan struct{})}
}

// newID returns a new recording identifier (ULID, T-21).
func newID(now time.Time) string {
	return ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()
}

// config is the recording section of the settings (07 3.1).
type config struct {
	pre, post     int
	retention     int // 0: «bis ich lösche»
	instantMax    time.Duration
	followEPG     bool
	warmup        time.Duration
	maxConcurrent int // 0: no limit
	defaultQuota  int64
	maxIngests    int
}

func (s *Service) config(ctx context.Context) (config, error) {
	c, err := s.read.GetLiveConfig(ctx)
	if err != nil {
		return config{}, fmt.Errorf("get live config: %w", err)
	}
	return config{pre: int(c.DvrPreMinutes), post: int(c.DvrPostMinutes), retention: int(c.DvrRetentionSuggestion.Int64),
		instantMax: time.Duration(c.DvrInstantMaxHours) * time.Hour, followEPG: c.DvrFollowEpg == 1,
		warmup: time.Duration(c.DvrWarmupSeconds) * time.Second, maxConcurrent: int(c.DvrMaxConcurrent.Int64),
		defaultQuota: c.DefaultQuotaBytes, maxIngests: int(c.MaxIngests)}, nil
}

// blocked reports whether a deletion blocks the profile or its account.
func (s *Service) blocked(accountID, profileID int64) bool {
	return s.o.Blocked != nil && s.o.Blocked(accountID, profileID)
}

// checkOwn is the first check of an operation on the own recordings (08 3.1): the effective
// right «Aufnahmen» of the active profile and no deletion that blocks it; otherwise 404.
func (s *Service) checkOwn(session model.Session) error {
	if !session.HasProfile() || !session.LiveRights().Recordings || s.blocked(session.Account.ID, session.Profile.ID) {
		return model.ErrNotFound
	}
	return nil
}

// note writes a message about a recording; a failure is logged, never the caller's error.
func (s *Service) note(ctx context.Context, n Note) {
	if s.o.Notifier == nil {
		return
	}
	if err := s.o.Notifier.LiveRecording(ctx, n); err != nil {
		s.o.Logger.WarnContext(ctx, "live recording notice", "recording_id", n.RecordingID, "kind", string(n.Kind), "err", err)
	}
}

// noteOf is the message of kind k about the row r.
func noteOf(k NoteKind, r liveq.LiveRecording, reason Reason) Note {
	return Note{Kind: k, RecordingID: r.ID, AccountID: r.AccountID.Int64, ProfileID: r.ProfileID.Int64, ChannelID: r.ChannelID.Int64,
		ChannelName: r.ChannelName, Title: r.Title, Start: ms(r.CoreStart), Reason: reason}
}

// ms is a time of the database.
func ms(v int64) time.Time { return time.UnixMilli(v).UTC() }

func nms(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return ms(v.Int64)
}

func nint(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }

func nstr(v string) sql.NullString { return sql.NullString{String: v, Valid: v != ""} }

func ntime(t time.Time) sql.NullInt64 {
	if t.IsZero() {
		return sql.NullInt64{}
	}
	return nint(t.UnixMilli())
}

// recordingOf is the row r as the planner sees it.
func recordingOf(r liveq.LiveRecording) Recording {
	return Recording{ID: r.ID, Kind: r.Kind, ProfileID: r.ProfileID.Int64, AccountID: r.AccountID.Int64,
		OwnerAgeLimited: r.OwnerAgeLimited == 1, ChannelID: r.ChannelID.Int64, ChannelName: r.ChannelName,
		ChannelNumber: int(r.ChannelNumber.Int64), RuleID: r.RuleID.String, RuleKey: r.RuleKey.String, Rev: r.Rev,
		CoreStart: ms(r.CoreStart), CoreEnd: nms(r.CoreEnd),
		MaxEnd: nms(r.MaxEnd), PreMinutes: int(r.PreMinutes), PostMinutes: int(r.PostMinutes), Title: r.Title, State: r.State,
		FailReason: Reason(r.FailReason.String), CancelReason: Reason(r.CancelReason.String), ExpectedBytes: r.ExpectedBytes.Int64,
		Bytes: r.Bytes, FilesMissing: r.FilesMissing == 1, RetentionDays: int(r.RetentionDays.Int64), Keep: r.Keep == 1,
		CreatedAt: ms(r.CreatedAt), StartedAt: nms(r.StartedAt), EndedAt: nms(r.EndedAt)}
}

// isRunning reports whether a state is a running recording.
func isRunning(state string) bool {
	return state == StateWaiting || state == StateRecording || state == StateRecordingGap
}

// isAppointment reports whether a state is an appointment (11 7: scheduled, suspended, waiting
// count as appointments for the primary profile).
func isAppointment(state string) bool {
	return state == StateScheduled || state == StateSuspended || state == StateWaiting
}

// tx runs fn in one write transaction.
func (s *Service) tx(ctx context.Context, fn func(q *liveq.Queries) error) error {
	t, err := s.o.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(s.write.WithTx(t)); err != nil {
		return errors.Join(err, t.Rollback())
	}
	return t.Commit()
}
