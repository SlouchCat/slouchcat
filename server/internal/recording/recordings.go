package recording

import (
	"context"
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
// mapping of today, the channel as viewers see it, the channels «Nur im Heimnetz» of today and the
// place of a request. *live.Service is one; package live never imports this package.
type Live interface {
	ChannelProgrammes(ctx context.Context, channelID int64, from, until time.Time) ([]live.ChannelProgramme, error)
	RecordingChannel(channelID int64) (live.RecordingChannel, bool)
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
// today and copies it) or an instant recording. It returns the recording and whether it was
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
// the programme is no future programme of the channel; model.ErrProgrammeTooLong.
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
	case (in.ProgrammeStart != nil) == in.Instant:
		verr = verr.Add("programmeStart", "invalid_value") // exactly one of a programme and instant
	case !in.Instant && in.Minutes != nil:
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
	q := recordingq.New(s.db.Write)
	ins := recordingq.InsertRecordingParams{
		AccountID: sc.account, ProfileID: sql.NullInt64{Int64: sc.profile, Valid: true}, SandboxOrigin: flag(s.sandbox),
		ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true}, ChannelName: ch.Name,
		ChannelNumber: sql.NullInt64{Int64: int64(ch.Number), Valid: ch.Number > 0}, HomeOnly: flag(ch.OnlyHome),
		Now: now.UnixMilli(),
	}
	// existing finds the order the account has already (K32-T-30), by its public id.
	var existing func() (string, error)
	byProgramme := func(start time.Time) func() (string, error) {
		return func() (string, error) {
			return q.FindProgrammeRecording(ctx, recordingq.FindProgrammeRecordingParams{AccountID: sc.account,
				ChannelID:      sql.NullInt64{Int64: in.ChannelID, Valid: true},
				ProgrammeStart: sql.NullInt64{Int64: start.UnixMilli(), Valid: true}})
		}
	}
	if !in.Instant {
		start := in.ProgrammeStart.UTC()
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
		if id, err := existing(); err == nil {
			return s.answer(ctx, session, sc, id, false)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("recording: %w", err)
		}
		planned, err := q.CountPlannedRecordings(ctx, sc.account)
		if err != nil {
			return nil, false, fmt.Errorf("recording: planned: %w", err)
		}
		if planned >= MaxPlanned {
			return nil, false, (&model.ValidationError{}).Add("programmeStart", "planned_limit_reached")
		}
		ins.Kind, ins.State = model.RecordingSingle, model.RecordingPlanned
		copyProgramme(&ins, p)
		ins.AirStart, ins.AirEnd = p.Start.UnixMilli(), p.End.UnixMilli()
		ins.WindowStart, ins.WindowEnd = p.Start.Add(-Lead).UnixMilli(), p.End.Add(Lag).UnixMilli()
	} else {
		p, running, err := s.programmeAt(ctx, in.ChannelID, now, false)
		if err != nil {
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
			existing = func() (string, error) {
				return q.FindInstantRecording(ctx, recordingq.FindInstantRecordingParams{AccountID: sc.account,
					ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true}})
			}
			end = now.Add(time.Duration(*in.Minutes) * time.Minute)
			ins.AirEnd = end.UnixMilli()
		}
		if id, err := existing(); err == nil {
			return s.answer(ctx, session, sc, id, false)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("recording: %w", err)
		}
		// Folder, disk and quota at once (K32-T-29); a missing slot is no error, it waits.
		switch {
		case st.state == recstore.StateReadonly:
			return nil, false, fmt.Errorf("recording: the folder belongs to the other mode: %w", model.ErrSandbox)
		case st.blocks() != "":
			return nil, false, model.ErrRecordingStorage
		}
		used, quota, err := usageOf(ctx, q, sc.account, st.settings)
		if err != nil {
			return nil, false, err
		}
		if used >= quota {
			return nil, false, model.ErrRecordingQuota
		}
		ins.Kind, ins.State = model.RecordingInstant, model.RecordingWaiting
		ins.Reason = sql.NullString{String: model.RecordingNoSlot, Valid: true}
		ins.AirStart, ins.WindowStart, ins.WindowEnd = now.UnixMilli(), now.UnixMilli(), end.UnixMilli()
	}
	if ins.PublicID, err = recstore.NewKey(); err != nil {
		return nil, false, err
	}
	id, err := q.InsertRecording(ctx, ins)
	if err != nil {
		// Two orders at the same moment: the unique condition kept one (K32-T-30).
		if id, ferr := existing(); ferr == nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return s.answer(ctx, session, sc, id, false)
		}
		return nil, false, fmt.Errorf("recording: insert: %w", err)
	}
	s.log.InfoContext(ctx, "recording ordered", "recording", id, "account_id", sc.account, "kind", ins.Kind)
	if in.Instant {
		s.kick(id)
	}
	s.signal()
	return s.answer(ctx, session, sc, ins.PublicID, true)
}

// kick lets an instant recording begin at once when the planner runs, so the answer says whether
// it runs or waits. Without the planner it stays as it was created.
func (s *Service) kick(id int64) {
	engine, ctx := s.planner()
	if engine == nil {
		return
	}
	s.begin.Lock()
	defer s.begin.Unlock()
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
	rec := s.toRecording(session, row)
	return &rec, created, nil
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
	if len(p.Categories) > 0 {
		if raw, err := json.Marshal(p.Categories); err == nil {
			ins.Categories = text(string(raw))
		}
	}
}

// toRecording maps a row the profile may see to the contract.
func (s *Service) toRecording(session model.Session, row recordingq.Recording) model.Recording {
	rec := model.Recording{
		ID: row.PublicID, Kind: row.Kind, State: row.State, Reason: row.Reason.String,
		ChannelID: row.ChannelID.Int64, ChannelName: row.ChannelName, ChannelNumber: int(row.ChannelNumber.Int64),
		Start: ms(row.AirStart), End: ms(row.AirEnd), WindowStart: ms(row.WindowStart), WindowEnd: ms(row.WindowEnd),
		SizeBytes: row.Bytes, MissingMs: row.MissingMs, Seams: int(row.Seams),
		NotRunHere: s.foreign(row), CanEdit: canEdit(session, row),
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
	return s.toRecording(session, row), nil
}

// Recordings answers listLiveRecordings: one page of a view (upcoming: planned and waiting, by the
// start of the window; running; library: every end state, the newest broadcast first) and how
// many recordings the view holds. Only what the profile may see is listed and counted.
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
	at, id := int64(math.MinInt64), int64(0)
	if descending {
		at, id = math.MaxInt64, math.MaxInt64
	}
	if cursor != "" {
		if at, id, err = decodeCursor(cursor, view); err != nil {
			return model.RecordingList{}, (&model.ValidationError{}).Add("cursor", "invalid_value")
		}
	}
	q := recordingq.New(s.db.Read)
	var rows []recordingq.Recording
	if descending {
		page, err := q.ListVisibleRecordingsDescending(ctx, recordingq.ListVisibleRecordingsDescendingParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden,
			BeforeTime: at, BeforeID: id, Page: int64(limit) + 1})
		if err != nil {
			return model.RecordingList{}, fmt.Errorf("recording: list: %w", err)
		}
		for _, p := range page {
			rows = append(rows, p.Recording)
		}
	} else {
		page, err := q.ListVisibleRecordingsAscending(ctx, recordingq.ListVisibleRecordingsAscendingParams{
			ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, View: view,
			AfterTime: at, AfterID: id, Page: int64(limit) + 1})
		if err != nil {
			return model.RecordingList{}, fmt.Errorf("recording: list: %w", err)
		}
		for _, p := range page {
			rows = append(rows, p.Recording)
		}
	}
	total, err := q.CountVisibleRecordings(ctx, recordingq.CountVisibleRecordingsParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden, View: view})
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
		out.NextCursor = encodeCursor(view, key, last.ID)
	}
	for _, row := range rows {
		out.Items = append(out.Items, s.toRecording(session, row))
	}
	return out, nil
}

// encodeCursor names where the next page of a view starts: the sort key and the row of the last
// entry. The row id never leaves the server readable as a number of its own; the cursor is opaque
// to the client.
func encodeCursor(view string, key, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(view + ":" + strconv.FormatInt(key, 10) + ":" + strconv.FormatInt(id, 10)))
}

// decodeCursor reads a cursor of the view; a cursor of another view is refused.
func decodeCursor(cursor, view string) (key, id int64, err error) {
	if len(cursor) > 128 {
		return 0, 0, errors.New("recording: cursor too long")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, 0, err
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != view {
		return 0, 0, errors.New("recording: cursor of another view")
	}
	if key, err = strconv.ParseInt(parts[1], 10, 64); err != nil {
		return 0, 0, err
	}
	if id, err = strconv.ParseInt(parts[2], 10, 64); err != nil {
		return 0, 0, err
	}
	return key, id, nil
}

// Marks returns the programmes of the account that are planned, wait or run, as far as the profile
// may see their recording: the mark «wird aufgenommen» of the guide (section 9.3). Without the TV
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
	out := make([]model.RecordingMark, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.RecordingMark{ChannelID: row.ChannelID.Int64, ProgrammeStart: ms(row.ProgrammeStart.Int64),
			ID: row.PublicID, State: row.State})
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
		n, err := q.RemoveRecording(ctx, recordingq.RemoveRecordingParams{ID: row.ID, State: row.State})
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
	s.begin.Lock()
	defer s.begin.Unlock()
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
		select {
		case <-ar.ended:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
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
