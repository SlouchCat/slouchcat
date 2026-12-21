package recording

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The recordings of the viewers (concept 32 sections 7.5, 9 and 13.1): ordering a single and an
// instant recording, the lists, the details, cancelling and stopping. Every decision falls here
// (rule 12), in the order of section 9.6: the session with a profile and the TV right of account
// and profile (404), the recording belongs to the account (404), the home network (404), the age
// rule (404), the permission to change (403 recording_not_yours), then state and limits.

// Protection limits (K32-S-14, K32-S-15).
const (
	// MaxPlanned is the number of planned recordings an account may have.
	MaxPlanned = 500
	// listPage and listPageMax are the default and the largest page of listLiveRecordings.
	listPage    = 50
	listPageMax = 100
	// activityPage is the number of planned recordings and of problems the administration sees;
	// activityProblems is how far back a problem counts.
	activityPage     = 50
	activityProblems = 24 * time.Hour
)

// InstantMinutes are the durations of an instant recording on a channel without a running
// programme (K32-T-29). There is no recording without an end.
var InstantMinutes = []int{30, 60, 90, 120, 180}

// Live is the TV service as the recordings need it: the programmes of a channel through its
// mapping of today (and, after a programme load, with the programme channel a recording remembers as
// the fallback of section 7.4), the channel as viewers see it, the channels «Nur im Heimnetz» of
// today and the place of a request. *live.Service is one; package live never imports this package.
type Live interface {
	ChannelProgrammes(ctx context.Context, channelID int64, from, until time.Time) ([]live.ChannelProgramme, error)
	RecordingProgrammes(ctx context.Context, channelID, sourceID int64, epgChannelID string, from, until time.Time) ([]live.ChannelProgramme, error)
	RecordingChannel(channelID int64) (live.RecordingChannel, bool)
	ChannelsLoaded() bool
	HomeOnlyChannels() []int64
	AtHome(r *http.Request) bool
}

// UseLive sets the TV service. The server calls it once, before the first request and before the
// planner starts; without it every viewer operation answers model.ErrNotFound, like without the
// TV right.
func (s *Service) UseLive(l Live) { s.live = l }

// mayWatch is the right every operation of the recordings needs, the one of the TV itself
// (K32-S-05): a session with a profile, the right of the account and of the profile.
func mayWatch(session model.Session) bool {
	return session.HasProfile() && session.Account.LiveTV && session.Profile.LiveTV
}

// channel returns the channel of a recording as the TV service has it today.
func (s *Service) channel(id sql.NullInt64) (live.RecordingChannel, bool) {
	if s.live == nil || !id.Valid {
		return live.RecordingChannel{}, false
	}
	return s.live.RecordingChannel(id.Int64)
}

// channelNotLoaded reports a channel of a recording that the TV service does not know only because
// it has not loaded its channels yet: «Sender nicht gefunden» is final only once they are loaded
// (section 5.4), so nothing is decided on it before.
func (s *Service) channelNotLoaded(id sql.NullInt64) bool {
	return s.live != nil && id.Valid && !s.live.ChannelsLoaded()
}

// scope is what every query of a viewer carries: the account and the profile of the session and
// the rule «Nur im Heimnetz» (section 9.5) for the place of the request.
type scope struct {
	account, profile int64
	away             int64  // 1: the device is away from home
	hidden           string // the channels whose source is «Nur im Heimnetz» today, a JSON array
}

// scopeOf checks the TV right (model.ErrNotFound without it, before everything else) and decides
// the place of the request. The place is asked only when it can matter: a source carries the
// switch today or a recording of the account remembers it.
func (s *Service) scopeOf(ctx context.Context, r *http.Request, session model.Session) (scope, error) {
	if s.live == nil || !mayWatch(session) {
		return scope{}, model.ErrNotFound
	}
	sc := scope{account: session.Account.ID, profile: session.Profile.ID, hidden: "[]"}
	today := s.live.HomeOnlyChannels()
	if len(today) == 0 {
		n, err := recordingq.New(s.db.Read).CountHomeOnlyRecordings(ctx, sc.account)
		if err != nil {
			return scope{}, fmt.Errorf("recording: home network: %w", err)
		}
		if n == 0 {
			return sc, nil
		}
	}
	if s.live.AtHome(r) {
		return sc, nil
	}
	sc.away = 1
	if len(today) > 0 {
		raw, err := json.Marshal(today)
		if err != nil {
			return scope{}, fmt.Errorf("recording: home network: %w", err)
		}
		sc.hidden = string(raw)
	}
	return sc, nil
}

// Place returns where the request comes from for the recordings, as scopeOf decides it for
// getLiveRecording (section 9.5). Without the TV right it is away, no channel known (the profile sees
// no recording then anyway); without a request the place is unknown.
func (s *Service) Place(ctx context.Context, r *http.Request, session model.Session) (model.RecordingPlace, error) {
	strict := model.RecordingPlace{Away: true, Hidden: "[]"}
	if r == nil {
		return model.RecordingPlace{Unknown: true}, nil
	}
	sc, err := s.scopeOf(ctx, r, session)
	if errors.Is(err, model.ErrNotFound) {
		return strict, nil
	}
	if err != nil {
		return model.RecordingPlace{}, err
	}
	return model.RecordingPlace{Away: sc.away == 1, Hidden: sc.hidden}, nil
}

// visible returns the recording with the public id as the profile may see it: of its account, at
// this place, within its age limit. Everything else is model.ErrNotFound (K32-S-06, K32-S-09).
func (s *Service) visible(ctx context.Context, sc scope, publicID string) (recordingq.Recording, error) {
	row, err := recordingq.New(s.db.Read).GetVisibleRecording(ctx, recordingq.GetVisibleRecordingParams{
		ProfileID: sc.profile, PublicID: publicID, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if errors.Is(err, sql.ErrNoRows) {
		return recordingq.Recording{}, model.ErrNotFound
	}
	if err != nil {
		return recordingq.Recording{}, fmt.Errorf("recording: %w", err)
	}
	return row.Recording, nil
}

// canEdit reports the permission to cancel or stop a recording the profile sees (section 9.2): the
// profile that ordered it and the primary profile of the account.
func canEdit(session model.Session, row recordingq.Recording) bool {
	return session.IsPrimary() || (row.ProfileID.Valid && row.ProfileID.Int64 == session.Profile.ID)
}

// Create answers createLiveRecording: a single recording of a future programme (the channel and
// the start of the programme; the server finds the programme through the mapping of the channel
// today and copies it) or an instant recording, with the start of a programme only while that
// programme runs. It returns the recording and whether it was
// created; an order that exists already for the account returns that recording (K32-T-30). A nil
// recording without an error means the order stands but the profile may not see it (O-4), whether
// it existed or not.
//
// Errors: model.ErrNotFound without the TV right, for an unknown or switched-off channel and for a
// channel «Nur im Heimnetz» away from home; *model.ValidationError for invalid inputs and for the
// limit of planned recordings; model.ErrRecordingStorage while no folder is set and, for an
// instant recording, while the folder is not ok or the disk is below its reserve;
// model.ErrSandbox for an instant recording into a folder of the other mode;
// model.ErrRecordingQuota for an instant recording at the quota; model.ErrProgrammeChanged when
// the programme is no future programme of the channel or, for an instant recording, not the one
// that runs; model.ErrProgrammeTooLong.
func (s *Service) Create(ctx context.Context, r *http.Request, session model.Session, in model.RecordingInput) (*model.Recording, bool, error) {
	if s.live == nil || !mayWatch(session) {
		return nil, false, model.ErrNotFound
	}
	ch, ok := s.live.RecordingChannel(in.ChannelID)
	if !ok || !ch.Enabled || (ch.OnlyHome && !s.live.AtHome(r)) {
		return nil, false, model.ErrNotFound
	}
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return nil, false, err
	}
	var verr *model.ValidationError
	switch {
	case in.ProgrammeStart == nil && !in.Instant:
		verr = verr.Add("programmeStart", "invalid_value") // a programme, instant, or both
	case in.ProgrammeStart != nil && in.Minutes != nil:
		verr = verr.Add("minutes", "not_allowed")
	case in.Minutes != nil && !slices.Contains(InstantMinutes, *in.Minutes):
		verr = verr.Add("minutes", "invalid_value")
	}
	if verr != nil {
		return nil, false, verr
	}
	st, err := s.storage(ctx)
	if err != nil {
		return nil, false, err
	}
	if st.state == recstore.StateUnset {
		return nil, false, model.ErrRecordingStorage
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	ins := recordingq.InsertRecordingParams{
		AccountID: sc.account, ProfileID: sql.NullInt64{Int64: sc.profile, Valid: true}, SandboxOrigin: flag(s.sandbox),
		ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true}, ChannelName: ch.Name,
		ChannelNumber: sql.NullInt64{Int64: int64(ch.Number), Valid: ch.Number > 0}, HomeOnly: flag(ch.OnlyHome),
		Now: now.UnixMilli(),
	}
	// existing finds the order the account has already in the running mode (K32-T-30, per origin): its
	// public id and the switch «Nur im Heimnetz» it remembers.
	var existing func(q *recordingq.Queries) (string, int64, error)
	byProgramme := func(start time.Time) func(q *recordingq.Queries) (string, int64, error) {
		return func(q *recordingq.Queries) (string, int64, error) {
			row, err := q.FindProgrammeRecording(ctx, recordingq.FindProgrammeRecordingParams{AccountID: sc.account,
				SandboxOrigin: flag(s.sandbox), ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true},
				ProgrammeStart: sql.NullInt64{Int64: start.UnixMilli(), Valid: true}})
			return row.PublicID, row.HomeOnly, err
		}
	}
	// limits are the checks a new order must pass after its inputs: for a single recording the
	// limit of planned recordings, for an instant recording the folder, the disk and the quota
	// (K32-T-29). They run in the transaction of the order.
	var limits func(q *recordingq.Queries) error
	if !in.Instant {
		start := in.ProgrammeStart.UTC().Truncate(time.Millisecond)
		p, found, err := s.programmeAt(ctx, in.ChannelID, start, true)
		if err != nil {
			return nil, false, err
		}
		if !found || !p.Start.After(now) {
			return nil, false, model.ErrProgrammeChanged
		}
		if p.End.Add(Lag).Sub(p.Start.Add(-Lead)) > MaxWindow {
			return nil, false, model.ErrProgrammeTooLong
		}
		existing = byProgramme(p.Start)
		limits = func(q *recordingq.Queries) error {
			planned, err := q.CountPlannedRecordings(ctx, sc.account)
			if err != nil {
				return fmt.Errorf("recording: planned: %w", err)
			}
			if planned >= MaxPlanned {
				return (&model.ValidationError{}).Add("programmeStart", "planned_limit_reached")
			}
			return nil
		}
		ins.Kind, ins.State = model.RecordingSingle, model.RecordingPlanned
		copyProgramme(&ins, p)
		ins.AirStart, ins.AirEnd = p.Start.UnixMilli(), p.End.UnixMilli()
		ins.WindowStart, ins.WindowEnd = p.Start.Add(-Lead).UnixMilli(), p.End.Add(Lag).UnixMilli()
	} else {
		var p live.ChannelProgramme
		var running bool
		if in.ProgrammeStart != nil {
			// The client means one programme: only while that one runs, never the one before it or
			// after it, and of two that overlap the one with this start (section 7.5).
			p, running, err = s.programmeAt(ctx, in.ChannelID, in.ProgrammeStart.UTC().Truncate(time.Millisecond), true)
			if err != nil {
				return nil, false, err
			}
			if !running || p.Start.After(now) || !p.End.After(now) {
				return nil, false, model.ErrProgrammeChanged
			}
		} else if p, running, err = s.programmeAt(ctx, in.ChannelID, now, false); err != nil {
			return nil, false, err
		}
		end := now
		switch {
		case running && in.Minutes != nil:
			// A duration under the title of a programme would record the next one with it.
			return nil, false, (&model.ValidationError{}).Add("minutes", "not_allowed")
		case running:
			if p.End.Add(Lag).Sub(now) > MaxWindow {
				return nil, false, model.ErrProgrammeTooLong
			}
			existing = byProgramme(p.Start)
			copyProgramme(&ins, p)
			ins.AirEnd, end = p.End.UnixMilli(), p.End.Add(Lag)
		case in.Minutes == nil:
			return nil, false, (&model.ValidationError{}).Add("minutes", "required")
		default:
			existing = func(q *recordingq.Queries) (string, int64, error) {
				row, err := q.FindInstantRecording(ctx, recordingq.FindInstantRecordingParams{AccountID: sc.account,
					SandboxOrigin: flag(s.sandbox), ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true}})
				return row.PublicID, row.HomeOnly, err
			}
			end = now.Add(time.Duration(*in.Minutes) * time.Minute)
			ins.AirEnd = end.UnixMilli()
		}
		// Folder, disk and quota at once (K32-T-29); a missing slot is no error, it waits.
		limits = func(q *recordingq.Queries) error {
			switch {
			case st.state == recstore.StateReadonly:
				return fmt.Errorf("recording: the folder belongs to the other mode: %w", model.ErrSandbox)
			case st.blocks() != "":
				return model.ErrRecordingStorage
			}
			used, quota, err := usageOf(ctx, q, sc.account, st.settings)
			if err != nil {
				return err
			}
			if used >= quota {
				return model.ErrRecordingQuota
			}
			return nil
		}
		ins.Kind, ins.State = model.RecordingInstant, model.RecordingWaiting
		ins.Reason = sql.NullString{String: model.RecordingNoSlot, Valid: true}
		ins.AirStart, ins.WindowStart, ins.WindowEnd = now.UnixMilli(), now.UnixMilli(), end.UnixMilli()
	}
	if ins.PublicID, err = recstore.NewKey(); err != nil {
		return nil, false, err
	}
	id, found, err := s.order(ctx, session, sc, ins, existing, limits)
	if err != nil || found != nil {
		return found, false, err
	}
	if id == 0 {
		return nil, false, nil // an order that exists, hidden from the profile (O-4)
	}
	s.log.InfoContext(ctx, "recording ordered", "recording", id, "account_id", sc.account, "kind", ins.Kind)
	if in.Instant {
		s.kick(id)
	}
	if ins.ProgrammeStart.Valid {
		s.queueMatch(ctx) // the age rating before the begin (section 9.3); without a programme never (10.2)
	}
	s.signal()
	return s.answer(ctx, session, sc, ins.PublicID, true)
}

// order stores a new order in one write transaction: it looks for the order the account has
// already, checks the limits and inserts (K32-S-15: the limit of planned recordings and the insert
// cannot be split by a second order). It returns the row id of the new recording, or the existing
// recording when the profile sees it (200), or neither when the profile may not see the existing
// one: then the answer is the one of a new order (O-4), so the limits are checked as for a new
// order and the answer is 202 (section 9.3). An existing order that remembers «Nur im Heimnetz»
// is model.ErrNotFound away from home, like the channel of such a source (section 9.5), but only
// after the age rule: an order the profile may not see answers as a new one wherever the device
// is, so the place of a request never tells that the order exists (R-3).
func (s *Service) order(ctx context.Context, session model.Session, sc scope, ins recordingq.InsertRecordingParams,
	existing func(q *recordingq.Queries) (string, int64, error), limits func(q *recordingq.Queries) error) (int64, *model.Recording, error) {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	publicID, homeOnly, err := existing(q)
	switch {
	case err == nil:
		home := sc
		home.away = 0
		if _, err := s.visible(ctx, home, publicID); errors.Is(err, model.ErrNotFound) {
			return 0, nil, limits(q) // hidden by the age rule: the answer of a new order
		} else if err != nil {
			return 0, nil, err
		}
		if homeOnly == 1 && sc.away == 1 {
			return 0, nil, model.ErrNotFound
		}
		rec, _, err := s.answer(ctx, session, sc, publicID, false)
		if err != nil || rec != nil {
			return 0, rec, err
		}
		return 0, nil, limits(q) // hidden: the answer of a new order, without a second row
	case !errors.Is(err, sql.ErrNoRows):
		return 0, nil, fmt.Errorf("recording: %w", err)
	}
	if err := limits(q); err != nil {
		return 0, nil, err
	}
	id, err := q.InsertRecording(ctx, ins)
	if err != nil {
		if uniqueViolation(err) {
			// Cannot happen while the write connection is the only one; the condition still holds.
			return 0, nil, fmt.Errorf("recording: a second order of the same programme: %w", err)
		}
		return 0, nil, fmt.Errorf("recording: insert: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, fmt.Errorf("recording: commit: %w", err)
	}
	return id, nil, nil
}

// foreignKeyViolation reports an error of a foreign key of the database, by the code of the driver.
func foreignKeyViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY
}

// uniqueViolation reports an error of a unique condition of the database, by the code of the driver.
func uniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

// kick lets an instant recording begin at once when the planner runs, so the answer says whether
// it runs or waits. Without the planner it stays as it was created.
func (s *Service) kick(id int64) {
	engine, ctx := s.planner()
	if engine == nil {
		return
	}
	s.lockBegin()
	defer s.unlockBegin()
	var c roundCache
	s.advance(ctx, id, s.now(), &c)
}

// answer returns a recording to the profile that ordered it, or nil when the profile may not see
// it (O-4).
func (s *Service) answer(ctx context.Context, session model.Session, sc scope, publicID string, created bool) (*model.Recording, bool, error) {
	row, err := s.visible(ctx, sc, publicID)
	if errors.Is(err, model.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	recs := []model.Recording{s.toRecording(session, row)}
	if err := s.withMeta(ctx, session, []recordingq.Recording{row}, recs); err != nil {
		return nil, false, err
	}
	return &recs[0], created, nil
}

// programmeAt returns the programme of the channel at t through the mapping of the channel today:
// with exact the one that starts at t, else the one that runs at t.
func (s *Service) programmeAt(ctx context.Context, channelID int64, t time.Time, exact bool) (live.ChannelProgramme, bool, error) {
	list, err := s.live.ChannelProgrammes(ctx, channelID, t, t.Add(time.Millisecond))
	if err != nil {
		return live.ChannelProgramme{}, false, fmt.Errorf("recording: programmes: %w", err)
	}
	for _, p := range list {
		if p.Title == "" || !p.End.After(p.Start) {
			continue
		}
		if exact && p.Start.Equal(t) || !exact && !p.Start.After(t) && p.End.After(t) {
			return p, true, nil
		}
	}
	return live.ChannelProgramme{}, false, nil
}

// copyProgramme fills the recording's own copy of its programme (K32-T-27).
func copyProgramme(ins *recordingq.InsertRecordingParams, p live.ChannelProgramme) {
	text := func(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
	number := func(n int) sql.NullInt64 { return sql.NullInt64{Int64: int64(n), Valid: n > 0} }
	ins.ProgrammeStart = sql.NullInt64{Int64: p.Start.UnixMilli(), Valid: true}
	ins.ProgrammeEnd = sql.NullInt64{Int64: p.End.UnixMilli(), Valid: true}
	ins.Title, ins.Subtitle, ins.Description = text(p.Title), text(p.Subtitle), text(p.Description)
	ins.Season, ins.Episode, ins.Year = number(p.Season), number(p.Episode), number(p.Year)
	ins.EpisodeID, ins.SeriesID = text(p.EpisodeID), text(p.SeriesID)
	// The programme channel it was found in, the fallback of section 7.4 when the channel loses its
	// mapping.
	ins.EpgSourceID = sql.NullInt64{Int64: p.EPGSourceID, Valid: p.EPGSourceID > 0}
	ins.EpgChannelID = text(p.EPGChannelID)
	if len(p.Categories) > 0 {
		if raw, err := json.Marshal(p.Categories); err == nil {
			ins.Categories = text(string(raw))
		}
	}
	// The group of the recording (K32-T-55): only a recording «serienartig» has one, here one with
	// an episode key; a recording of a rule gets it from its rule's programme in any case.
	if episodeOf(p.EpisodeID, p.Season, p.Episode, p.Title, p.Subtitle).hasKey() {
		ins.SeriesKey = text(seriesKey(p.SeriesID, p.Title))
	}
}

// toRecording maps a row the profile may see to the contract.
func (s *Service) toRecording(session model.Session, row recordingq.Recording) model.Recording {
	rec := model.Recording{
		ID: row.PublicID, Kind: row.Kind, State: row.State, Reason: row.Reason.String,
		ChannelID: row.ChannelID.Int64, ChannelName: row.ChannelName, ChannelNumber: int(row.ChannelNumber.Int64),
		Start: ms(row.AirStart), End: ms(row.AirEnd), WindowStart: ms(row.WindowStart), WindowEnd: ms(row.WindowEnd),
		SizeBytes: row.Bytes, MissingMs: row.MissingMs, Seams: int(row.Seams),
		NotRunHere: s.foreign(row), CanEdit: canEdit(session, row), ProgrammeLost: row.ProgrammeLost == 1,
		FileMissing: row.FileMissing == 1,
	}
	if row.SeriesKey.Valid {
		rec.SeriesKey = s.outKey(row.AccountID, row.SeriesKey.String)
	}
	if row.StartedAt.Valid {
		rec.StartedAt = ms(row.StartedAt.Int64)
	}
	if row.EndedAt.Valid {
		rec.EndedAt = ms(row.EndedAt.Int64)
	}
	if row.ProgrammeStart.Valid {
		rec.Programme = &model.RecordingProgramme{Start: ms(row.ProgrammeStart.Int64), End: ms(row.ProgrammeEnd.Int64),
			Title: row.Title.String, Subtitle: row.Subtitle.String, Description: row.Description.String,
			Season: int(row.Season.Int64), Episode: int(row.Episode.Int64)}
	}
	return rec
}

// Recording answers getLiveRecording. model.ErrNotFound for everything the profile may not see.
func (s *Service) Recording(ctx context.Context, r *http.Request, session model.Session, publicID string) (model.Recording, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.Recording{}, err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return model.Recording{}, err
	}
	recs := []model.Recording{s.toRecording(session, row)}
	if err := s.withMeta(ctx, session, []recordingq.Recording{row}, recs); err != nil {
		return model.Recording{}, err
	}
	return recs[0], nil
}

// Recordings answers listLiveRecordings: one page of a view (upcoming: planned and waiting, by the
// start of the window; running; library: every end state, the newest broadcast first) and how
// many entries the view holds. Only what the profile may see is listed and counted. In the view
// library a series stands as one entry (K32-T-55): its newest recording the profile sees, with the
// key of the group and how many recordings of it the profile sees; SeriesRecordings lists them.
func (s *Service) Recordings(ctx context.Context, r *http.Request, session model.Session, view, cursor string, limit int) (model.RecordingList, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.RecordingList{}, err
	}
	if !slices.Contains([]string{model.RecordingsUpcoming, model.RecordingsRunning, model.RecordingsLibrary}, view) {
		return model.RecordingList{}, (&model.ValidationError{}).Add("view", "invalid_value")
	}
	if limit <= 0 {
		limit = listPage
	}
	limit = min(limit, listPageMax)
	descending := view == model.RecordingsLibrary
	// A public id is 26 characters of Crockford's base32: "" sorts before every one, "~" after.
	at, id := int64(math.MinInt64), ""
	if descending {
		at, id = math.MaxInt64, "~"
	}
	if cursor != "" {
		if at, id, err = decodeCursor(cursor, view); err != nil {
			return model.RecordingList{}, (&model.ValidationError{}).Add("cursor", "invalid_value")
		}
	}
	q := recordingq.New(s.db.Read)
	var rows []recordingq.Recording
	if descending {
		page, err := q.ListVisibleRecordingGroups(ctx, recordingq.ListVisibleRecordingGroupsParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden,
			BeforeTime: at, BeforePublicID: id, Page: int64(limit) + 1})
		if err != nil {
			return model.RecordingList{}, fmt.Errorf("recording: list: %w", err)
		}
		for _, p := range page {
			rows = append(rows, p.Recording)
		}
	} else {
		page, err := q.ListVisibleRecordingsAscending(ctx, recordingq.ListVisibleRecordingsAscendingParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, View: view,
			AfterTime: at, AfterPublicID: id, Page: int64(limit) + 1})
		if err != nil {
			return model.RecordingList{}, fmt.Errorf("recording: list: %w", err)
		}
		for _, p := range page {
			rows = append(rows, p.Recording)
		}
	}
	var total int64
	if descending {
		total, err = q.CountVisibleRecordingGroups(ctx, recordingq.CountVisibleRecordingGroupsParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	} else {
		total, err = q.CountVisibleRecordings(ctx, recordingq.CountVisibleRecordingsParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, View: view})
	}
	if err != nil {
		return model.RecordingList{}, fmt.Errorf("recording: count: %w", err)
	}
	out := model.RecordingList{Items: make([]model.Recording, 0, min(len(rows), limit)), Total: int(total)}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		key := last.WindowStart
		if descending {
			key = last.AirStart
		}
		out.NextCursor = encodeCursor(view, key, last.PublicID)
	}
	for _, row := range rows {
		out.Items = append(out.Items, s.toRecording(session, row))
	}
	if err := s.withMeta(ctx, session, rows, out.Items); err != nil {
		return model.RecordingList{}, err
	}
	if descending {
		if err := s.countEpisodes(ctx, q, sc, session, rows, out.Items); err != nil {
			return model.RecordingList{}, err
		}
	}
	return out, nil
}

// countEpisodes sets how many recordings of its group the profile sees on every entry of the
// grouped view library that stands for a series; items are the rows mapped, in the same order.
func (s *Service) countEpisodes(ctx context.Context, q *recordingq.Queries, sc scope, session model.Session, rows []recordingq.Recording, items []model.Recording) error {
	keys := []string{}
	for _, row := range rows {
		if row.SeriesKey.Valid {
			keys = append(keys, row.SeriesKey.String)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("recording: groups: %w", err)
	}
	counts, err := q.CountVisibleGroupEpisodes(ctx, recordingq.CountVisibleGroupEpisodesParams{ProfileID: sc.profile,
		AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, SeriesKeys: string(raw)})
	if err != nil {
		return fmt.Errorf("recording: groups: %w", err)
	}
	n := make(map[string]int, len(counts))
	matched := make(map[string]int64, len(counts))
	for _, r := range counts {
		n[r.SeriesKey.String] = int(r.Episodes)
		matched[r.SeriesKey.String] = matchedID(r.Matched)
	}
	// An entry without a match of its own shows title and images of the newest episode of its group
	// with one that the profile sees (K32-T-55, H-6); without one its programme data.
	var others []int64
	for i, row := range rows {
		if row.SeriesKey.Valid {
			items[i].Episodes = n[row.SeriesKey.String]
			if borrowsGroupMeta(items[i].Meta.Match) {
				if id := matched[row.SeriesKey.String]; id != 0 && id != row.ID {
					others = append(others, id)
				}
			}
		}
	}
	if len(others) == 0 {
		return nil
	}
	// Two queries for every entry of the page together (remainder 2 of the review of package 5a); the
	// ids come only from CountVisibleGroupEpisodes, the visible query.
	metas, images, err := loadMeta(ctx, q, others)
	if err != nil {
		return err
	}
	for i, row := range rows {
		if !row.SeriesKey.Valid {
			continue
		}
		id := matched[row.SeriesKey.String]
		if id == 0 || id == row.ID || !borrowsGroupMeta(items[i].Meta.Match) {
			continue
		}
		items[i].Meta = groupMeta(session, metas[id], images[id])
	}
	return nil
}

// seriesView is the view of the cursor of SeriesRecordings.
const seriesView = "series"

// FindRecordings answers listLiveRecordings: Recordings, with a group key SeriesRecordings, and with
// a search text or a kind (V-3, V-4 of section 13.4, only in the view library and not with a group
// key) LibraryMatches. The right comes first (K32-S-05, section 9.6): a group key with another view
// than library, or a search or a kind out of place, is refused only for a session with the TV right;
// without it the answer is model.ErrNotFound.
func (s *Service) FindRecordings(ctx context.Context, r *http.Request, session model.Session, in model.RecordingListQuery) (model.RecordingList, error) {
	if in.Q == nil && in.Media == nil {
		if in.Series == "" {
			return s.Recordings(ctx, r, session, in.View, in.Cursor, in.Limit)
		}
		if in.View != model.RecordingsLibrary {
			if _, err := s.scopeOf(ctx, r, session); err != nil {
				return model.RecordingList{}, err
			}
			return model.RecordingList{}, (&model.ValidationError{}).Add("series", "not_allowed")
		}
		return s.SeriesRecordings(ctx, r, session, in.Series, in.Cursor, in.Limit)
	}
	if in.View != model.RecordingsLibrary || in.Series != "" {
		if _, err := s.scopeOf(ctx, r, session); err != nil {
			return model.RecordingList{}, err
		}
		var verr *model.ValidationError
		if in.Q != nil {
			verr = verr.Add("q", "not_allowed")
		}
		if in.Media != nil {
			verr = verr.Add("media", "not_allowed")
		}
		return model.RecordingList{}, verr
	}
	return s.LibraryMatches(ctx, r, session, in)
}

// SeriesRecordings answers listLiveRecordings with series: the recordings of the group key (outKey,
// the key of the account) in the view library that the profile may see, by season and episode
// (unknown ones last), then by broadcast, with their number. A key the profile sees nothing of is
// an empty list, like an unknown one or the key of another account.
func (s *Service) SeriesRecordings(ctx context.Context, r *http.Request, session model.Session, key, cursor string, limit int) (model.RecordingList, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.RecordingList{}, err
	}
	if len(key) != 32 || strings.Trim(key, "0123456789abcdef") != "" {
		return model.RecordingList{}, (&model.ValidationError{}).Add("series", "invalid_value")
	}
	if limit <= 0 {
		limit = listPage
	}
	limit = min(limit, listPageMax)
	after := [3]int64{math.MinInt64, math.MinInt64, math.MinInt64}
	id := ""
	if cursor != "" {
		if after, id, err = decodeSeriesCursor(cursor); err != nil {
			return model.RecordingList{}, (&model.ValidationError{}).Add("cursor", "invalid_value")
		}
	}
	q := recordingq.New(s.db.Read)
	stored, err := q.ListAccountSeriesKeys(ctx, sc.account)
	if err != nil {
		return model.RecordingList{}, fmt.Errorf("recording: series: %w", err)
	}
	var sk sql.NullString
	for _, k := range stored {
		if hmac.Equal([]byte(s.outKey(sc.account, k.String)), []byte(key)) {
			sk = k
			break
		}
	}
	if !sk.Valid {
		return model.RecordingList{Items: []model.Recording{}}, nil
	}
	page, err := q.ListVisibleSeriesRecordings(ctx, recordingq.ListVisibleSeriesRecordingsParams{ProfileID: sc.profile,
		AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, SeriesKey: sk, AfterSeason: after[0],
		AfterEpisode: after[1], AfterTime: after[2], AfterPublicID: id, Page: int64(limit) + 1})
	if err != nil {
		return model.RecordingList{}, fmt.Errorf("recording: series: %w", err)
	}
	total, err := q.CountVisibleSeriesRecordings(ctx, recordingq.CountVisibleSeriesRecordingsParams{ProfileID: sc.profile,
		AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, SeriesKey: sk})
	if err != nil {
		return model.RecordingList{}, fmt.Errorf("recording: series: %w", err)
	}
	out := model.RecordingList{Items: make([]model.Recording, 0, min(len(page), limit)), Total: int(total)}
	if len(page) > limit {
		page = page[:limit]
		last := page[limit-1].Recording
		season, number := int64(10000), int64(100000)
		if last.Season.Valid {
			season = last.Season.Int64
		}
		if last.Episode.Valid {
			number = last.Episode.Int64
		}
		out.NextCursor = encodeSeriesCursor([3]int64{season, number, last.AirStart}, last.PublicID)
	}
	rows := make([]recordingq.Recording, 0, len(page))
	for _, p := range page {
		out.Items = append(out.Items, s.toRecording(session, p.Recording))
		rows = append(rows, p.Recording)
	}
	if err := s.withMeta(ctx, session, rows, out.Items); err != nil {
		return model.RecordingList{}, err
	}
	return out, nil
}

// encodeSeriesCursor names where the next page of a series starts: season, episode and broadcast
// of the last entry and its public id (not the key: the cursor stays short). Like encodeCursor it
// carries no row number.
func encodeSeriesCursor(at [3]int64, publicID string) string {
	parts := []string{seriesView}
	for _, v := range at {
		parts = append(parts, strconv.FormatInt(v, 10))
	}
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(append(parts, publicID), ":")))
}

// decodeSeriesCursor reads a cursor of a series; a cursor of a view is refused.
func decodeSeriesCursor(cursor string) (at [3]int64, publicID string, err error) {
	if len(cursor) > 128 {
		return at, "", errors.New("recording: cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return at, "", err
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 5 || parts[0] != seriesView || !recstore.ValidKey(parts[4]) {
		return at, "", errors.New("recording: cursor of a view")
	}
	for i := range at {
		if at[i], err = strconv.ParseInt(parts[1+i], 10, 64); err != nil {
			return at, "", err
		}
	}
	return at, parts[4], nil
}

// encodeCursor names where the next page of a view starts: the sort key and the public id of the
// last entry, which breaks a tie. It carries no row number (section 13): a row number counts the
// recordings of every account. The cursor is opaque to the client.
func encodeCursor(view string, key int64, publicID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(view + ":" + strconv.FormatInt(key, 10) + ":" + publicID))
}

// decodeCursor reads a cursor of the view; a cursor of another view is refused.
func decodeCursor(cursor, view string) (key int64, publicID string, err error) {
	if len(cursor) > 128 {
		return 0, "", errors.New("recording: cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != view || !recstore.ValidKey(parts[2]) {
		return 0, "", errors.New("recording: cursor of another view")
	}
	if key, err = strconv.ParseInt(parts[1], 10, 64); err != nil {
		return 0, "", err
	}
	return key, parts[2], nil
}

// Marks returns the programmes of the account that are planned, wait or run, as far as the profile
// may see their recording: the mark «wird aufgenommen» of the guide (section 9.3), with the
// permission of the profile to cancel or stop it (canEdit, V-6 of section 13.4). Without the TV
// right there is none.
func (s *Service) Marks(ctx context.Context, r *http.Request, session model.Session) ([]model.RecordingMark, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if errors.Is(err, model.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := recordingq.New(s.db.Read).ListVisibleRecordingMarks(ctx, recordingq.ListVisibleRecordingMarksParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if err != nil {
		return nil, fmt.Errorf("recording: marks: %w", err)
	}
	// One mark per programme. On a copy the row of the running mode wins over a foreign one of the
	// same programme (K32-T-30): only it can run here.
	out := make([]model.RecordingMark, 0, len(rows))
	at := map[[2]int64]int{}
	for _, row := range rows {
		m := model.RecordingMark{ChannelID: row.ChannelID.Int64, ProgrammeStart: ms(row.ProgrammeStart.Int64),
			ID: row.PublicID, State: row.State, CanEdit: canEdit(session, recordingq.Recording{ProfileID: row.ProfileID})}
		key := [2]int64{row.ChannelID.Int64, row.ProgrammeStart.Int64}
		i, seen := at[key]
		switch {
		case !seen:
			at[key] = len(out)
			out = append(out, m)
		case row.SandboxOrigin == flag(s.sandbox):
			out[i] = m
		}
	}
	return out, nil
}

// StopRecording answers stopLiveRecording: a planned or waiting recording is cancelled (its row
// goes: «Abgebrochen» without data is no recording), a running one is ended, and its end state
// follows from what was recorded (K32-T-21). A recording that has ended already is left as it is.
//
// Errors: model.ErrNotFound for everything the profile may not see; model.ErrRecordingNotYours
// for a profile that neither ordered it nor is the primary profile; model.ErrSandbox for a
// recording of the other mode, whose row this server does not change (section 17.2).
func (s *Service) StopRecording(ctx context.Context, r *http.Request, session model.Session, publicID string) error {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return err
	}
	if !canEdit(session, row) {
		return model.ErrRecordingNotYours
	}
	q := recordingq.New(s.db.Write)
	for range 3 {
		switch row.State {
		case model.RecordingPlanned, model.RecordingWaiting, model.RecordingRunning:
		default:
			return nil
		}
		if s.foreign(row) {
			return fmt.Errorf("recording: ordered in the other mode: %w", model.ErrSandbox)
		}
		if row.State == model.RecordingRunning {
			return s.stopRunning(ctx, row.ID)
		}
		// A recording of a rule stays as the marker «abgesagt» (section 7.1); any other goes.
		n, err := s.cancelUnbegun(ctx, q, row.ID, row.State)
		if err != nil {
			return fmt.Errorf("recording: cancel: %w", err)
		}
		if n == 1 {
			s.log.InfoContext(ctx, "recording cancelled", "recording", row.ID, "account_id", row.AccountID)
			s.signal()
			return nil
		}
		// It moved on in between (it began, or it ended): look again.
		if row, err = q.GetRecording(ctx, row.ID); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return fmt.Errorf("recording: %w", err)
		}
	}
	return errors.New("recording: the state of the recording keeps changing")
}

// stopRunning ends a running recording for a profile. With a run the run is stopped and its
// watcher stores the end state; without one (the recording waits to be resumed after a restart)
// the engine reports what is on disk. While the server stops nothing is ended: the recording
// keeps its state for the next start, and the caller gets an error instead of a false success.
func (s *Service) stopRunning(ctx context.Context, id int64) error {
	s.lockBegin()
	defer s.unlockBegin()
	s.pmu.Lock()
	ar, engine, closing := s.runs[id], s.engine, s.closing
	if ar != nil && !closing {
		ar.user = true
	}
	s.pmu.Unlock()
	if closing {
		return errors.New("recording: the server stops")
	}
	if ar != nil {
		ar.run.Stop()
		t := time.NewTimer(stopWait)
		defer t.Stop()
		select {
		case <-ar.ended:
		case <-t.C:
			// The engine does not answer: the round of the planner is free again, and the stop is
			// stored when the run ends (ar.user).
			return errors.New("recording: the recording did not end in time")
		case <-ctx.Done():
			return ctx.Err()
		}
		// The watcher stores nothing while the server stops: then the recording still runs, and
		// the stop is lost unless the caller learns it.
		row, err := recordingq.New(s.db.Write).GetRecording(ctx, id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return fmt.Errorf("recording: %w", err)
		case row.State == model.RecordingRunning:
			return errors.New("recording: the server stops, the recording was not ended")
		}
		return nil
	}
	if engine == nil {
		return errors.New("recording: a running recording without a planner")
	}
	row, err := recordingq.New(s.db.Write).GetRecording(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recording: %w", err)
	}
	if row.State != model.RecordingRunning {
		return nil
	}
	s.conclude(ctx, id, engine.Settle(ctx, s.job(row, row.StoreID.String, true)), true, false)
	s.signal()
	return nil
}

// Activity answers getLiveRecordingActivity: what runs and waits, the next planned recordings and
// what ended failed or incomplete in the last 24 hours, each with channel, time, state and
// account. The administration never gets a title (section 9.2, O-13).
func (s *Service) Activity(ctx context.Context) (model.RecordingActivity, error) {
	q := recordingq.New(s.db.Read)
	active, err := q.ListRunningRecordingActivity(ctx)
	if err != nil {
		return model.RecordingActivity{}, fmt.Errorf("recording: activity: %w", err)
	}
	planned, err := q.ListPlannedRecordingActivity(ctx, activityPage)
	if err != nil {
		return model.RecordingActivity{}, fmt.Errorf("recording: activity: %w", err)
	}
	problems, err := q.ListRecordingProblemActivity(ctx, recordingq.ListRecordingProblemActivityParams{
		Since: sql.NullInt64{Int64: s.now().Add(-activityProblems).UnixMilli(), Valid: true}, Page: activityPage})
	if err != nil {
		return model.RecordingActivity{}, fmt.Errorf("recording: activity: %w", err)
	}
	out := model.RecordingActivity{Active: make([]model.RecordingActivityEntry, 0, len(active)),
		Planned:  make([]model.RecordingActivityEntry, 0, len(planned)),
		Problems: make([]model.RecordingActivityEntry, 0, len(problems))}
	for _, row := range active {
		out.Active = append(out.Active, s.activityEntry(activityRow(row)))
	}
	for _, row := range planned {
		out.Planned = append(out.Planned, s.activityEntry(activityRow(row)))
	}
	for _, row := range problems {
		out.Problems = append(out.Problems, s.activityEntry(activityRow(row)))
	}
	return out, nil
}

// activityRow is the row of the three queries of the administration: the same columns, no title.
type activityRow recordingq.ListRunningRecordingActivityRow

func (s *Service) activityEntry(row activityRow) model.RecordingActivityEntry {
	e := model.RecordingActivityEntry{ChannelName: row.ChannelName, ChannelNumber: int(row.ChannelNumber.Int64),
		AccountID: row.AccountID, Email: row.Email, Start: ms(row.AirStart), End: ms(row.AirEnd),
		State: row.State, Reason: row.Reason.String, NotRunHere: (row.SandboxOrigin == 1) != s.sandbox}
	if row.EndedAt.Valid {
		e.EndedAt = ms(row.EndedAt.Int64)
	}
	return e
}
