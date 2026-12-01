// Package reminder keeps the programme reminders of the profiles (concept 28 stage 2, 09 10,
// 07 3.6, 03 DR-08): the four operations of api.LiveReminderService, the job
// livetv.reminder.fire that sends a reminder at its moment, the job livetv.epg.reconcile that
// finds the programme of every open reminder again after an import (09 6.3) and the cleanup of
// jobs.prune. A reminder is private to its profile: another profile's reminder is the same 404
// as an unknown one, and every operation checks the right «Live-TV» first (RT-12). The messages
// go through the one notification system (Notifier, package notify): the bell of the profile and
// the channels of its account, prefixed with the profile name (E-28-22 (a)). Nothing here looks
// at an age (LTV-015); the package reaches neither the age check nor package notify itself.
package reminder

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Channels is the part of the viewer service of package live (live.Viewer) the reminders need:
// the right check and the visible channels.
type Channels interface {
	CheckRight(session model.Session) error
	Channel(ctx context.Context, session model.Session, channelID int64) (model.LiveChannel, error)
	GuideChannels(ctx context.Context, session model.Session, favorites bool, groups []int64) ([]model.LiveChannel, error)
}

// Programmes is the part of the programme guide (epg.Guide) the reminders need.
type Programmes interface {
	ReminderTarget(ctx context.Context, session model.Session, ref string) (epg.RemTarget, error)
	ReminderCandidates(ctx context.Context, channelID int64, from, to time.Time) (epg.RemCandidates, error)
}

// Notifier writes the messages of the reminders (notify.Service): LiveReminder the due reminder
// in the bell and on the channels of the account, LiveReminderDropped «Sendung nicht mehr im
// Programm» and LiveScheduleMoved «Sendung verschoben» in the bell only (09 6.3, 10.5). Each is
// idempotent for its reminder; an error means nothing was stored.
type Notifier interface {
	LiveReminder(ctx context.Context, n model.LiveReminderNotice) error
	LiveReminderDropped(ctx context.Context, n model.LiveReminderNotice) error
	LiveScheduleMoved(ctx context.Context, n model.LiveReminderNotice) error
}

// Options configure New.
type Options struct {
	DB         *store.DB
	Channels   Channels
	Programmes Programmes
	Notifier   Notifier
	Queue      *jobs.Queue
	Log        *slog.Logger
}

// Service is the reminder service. The zero value is not usable; New.
type Service struct {
	read, write *liveq.Queries
	channels    Channels
	programmes  Programmes
	notifier    Notifier
	queue       *jobs.Queue
	log         *slog.Logger
	now         func() time.Time
	reconciled  []func(context.Context) error // OnReconcile (stage 5)
}

// States of a reminder (live_reminders.state, 07 3.6).
const (
	statePlanned   = "planned"
	stateSent      = "sent"
	stateMissed    = "missed"
	stateCancelled = "cancelled"
	stateDropped   = "dropped"
)

// New returns the reminder service.
func New(o Options) *Service {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	return &Service{read: liveq.New(o.DB.Read), write: liveq.New(o.DB.Write), channels: o.Channels, programmes: o.Programmes,
		notifier: o.Notifier, queue: o.Queue, log: log, now: time.Now}
}

// WithClock replaces the clock (tests) and returns the receiver.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// validLead reports whether lead is one of the lead times of 03 DR-08 (at the start, 5, 15 or 30
// minutes before).
func validLead(lead int) bool { return lead == 0 || lead == 5 || lead == 15 || lead == 30 }

// remindAt is the moment of a reminder: the start minus the lead time (09 10.2).
func remindAt(start time.Time, lead int) time.Time {
	return start.Add(-time.Duration(lead) * time.Minute)
}

// Reminders answers the reminders of the session's profile whose programme has not ended, by
// start: open, sent and missed ones on visible channels (09 10.5: a dropped one leaves the list).
func (s *Service) Reminders(ctx context.Context, session model.Session, offset, limit int) (model.LiveReminderPage, error) {
	if err := s.channels.CheckRight(session); err != nil {
		return model.LiveReminderPage{}, err
	}
	now := sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}
	total, err := s.read.RemListCount(ctx, liveq.RemListCountParams{ProfileID: session.Profile.ID, Now: now})
	if err != nil {
		return model.LiveReminderPage{}, fmt.Errorf("count live reminders: %w", err)
	}
	rows, err := s.read.RemList(ctx, liveq.RemListParams{ProfileID: session.Profile.ID, Now: now, Off: int64(offset), Lim: int64(limit)})
	if err != nil {
		return model.LiveReminderPage{}, fmt.Errorf("list live reminders: %w", err)
	}
	out := model.LiveReminderPage{Items: make([]model.LiveReminder, 0, len(rows)), Total: int(total), Offset: offset}
	if len(rows) == 0 {
		return out, nil
	}
	chans, err := s.channels.GuideChannels(ctx, session, false, nil)
	if err != nil {
		return model.LiveReminderPage{}, err
	}
	byID := make(map[int64]model.LiveChannel, len(chans))
	for _, c := range chans {
		byID[c.ID] = c
	}
	for _, r := range rows {
		if c, ok := byID[r.LiveReminder.ChannelID]; ok { // hidden between the two reads
			out.Items = append(out.Items, toModel(r.LiveReminder, c))
		}
	}
	return out, nil
}

// CreateReminder sets a reminder lead minutes before the programme ref (09 10.1). The open one of
// the same programme is returned with created false (RD-20).
func (s *Service) CreateReminder(ctx context.Context, session model.Session, ref string, lead int) (model.LiveReminder, bool, error) {
	if err := s.channels.CheckRight(session); err != nil {
		return model.LiveReminder{}, false, err
	}
	if !validLead(lead) {
		return model.LiveReminder{}, false, (&model.ValidationError{}).Add("leadMinutes", "invalid_value")
	}
	t, err := s.programmes.ReminderTarget(ctx, session, ref)
	if err != nil {
		return model.LiveReminder{}, false, err
	}
	now := s.now()
	if !t.Start.After(now) {
		return model.LiveReminder{}, false, model.ErrLiveProgrammePast
	}
	switch open, ok, err := s.openFor(ctx, session.Profile.ID, t); {
	case err != nil:
		return model.LiveReminder{}, false, err
	case ok:
		return toModel(open, t.Channel), false, nil
	}
	id, err := ulid.New(ulid.Timestamp(now), rand.Reader) // never sequential (07 W-3)
	if err != nil {
		return model.LiveReminder{}, false, fmt.Errorf("live reminder id: %w", err)
	}
	at := remindAt(t.Start, lead)
	p := liveq.RemInsertParams{ID: id.String(), ProfileID: session.Profile.ID, AccountID: session.Account.ID, LeadMinutes: int64(lead),
		RemindAt: at.UnixMilli(), ChannelID: t.Channel.ID, EpgSourceID: nullInt(t.EPGSourceID), EpgXmltvID: nullString(t.XMLTVID),
		ProgStartUtc: t.Start.UnixMilli(), ProgStopUtc: nullTime(t.Stop), ProgTitle: t.Title, ProgTitleNorm: t.TitleNorm,
		ProgSubtitle: nullString(t.Subtitle), ProgEpisodeNs: nullString(t.EpisodeNS), ProgEpisodeOnscreen: nullString(t.Onscreen),
		ProgExtID: nullString(t.ExtID), Now: now.UnixMilli(), MaxOpen: model.MaxLiveOpenReminders}
	// The limit of open reminders is checked by the insert itself (C6 of the review of stage 2).
	inserted, err := s.write.RemInsert(ctx, p)
	if err != nil {
		if uniqueViolation(err) { // a second request for the same programme at the same moment
			if r, ok, err2 := s.openFor(ctx, session.Profile.ID, t); err2 == nil && ok {
				return toModel(r, t.Channel), false, nil
			}
		}
		return model.LiveReminder{}, false, fmt.Errorf("insert live reminder: %w", err)
	}
	if inserted == 0 {
		return model.LiveReminder{}, false, (&model.ValidationError{}).Add("programmeRef", "limit")
	}
	// A reminder without its job would never fire: when the job cannot be queued the reminder
	// goes again and the request fails (C7 of the review of stage 2).
	if err := s.schedule(ctx, p.ID, at); err != nil {
		if derr := s.write.RemDelete(context.WithoutCancel(ctx), p.ID); derr != nil {
			err = errors.Join(err, fmt.Errorf("delete live reminder: %w", derr))
		}
		return model.LiveReminder{}, false, err
	}
	r, err := s.read.RemOpenFor(ctx, liveq.RemOpenForParams{ProfileID: session.Profile.ID, ChannelID: t.Channel.ID,
		StartUtc: p.ProgStartUtc, TitleNorm: t.TitleNorm})
	if err != nil {
		return model.LiveReminder{}, false, fmt.Errorf("read live reminder: %w", err)
	}
	return toModel(r, t.Channel), true, nil
}

func (s *Service) openFor(ctx context.Context, profileID int64, t epg.RemTarget) (liveq.LiveReminder, bool, error) {
	r, err := s.read.RemOpenFor(ctx, liveq.RemOpenForParams{ProfileID: profileID, ChannelID: t.Channel.ID,
		StartUtc: t.Start.UnixMilli(), TitleNorm: t.TitleNorm})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return liveq.LiveReminder{}, false, nil
	case err != nil:
		return liveq.LiveReminder{}, false, fmt.Errorf("open live reminder: %w", err)
	}
	return r, true, nil
}

// UpdateReminder sets a new lead time of an open reminder whose programme has not begun; a new
// job is queued, the old one finds another moment and does nothing (09 10.5).
func (s *Service) UpdateReminder(ctx context.Context, session model.Session, reminderID string, lead int) (model.LiveReminder, error) {
	r, c, err := s.own(ctx, session, reminderID)
	if err != nil {
		return model.LiveReminder{}, err
	}
	if !validLead(lead) {
		return model.LiveReminder{}, (&model.ValidationError{}).Add("leadMinutes", "invalid_value")
	}
	now := s.now()
	start := time.UnixMilli(r.ProgStartUtc)
	if r.State != statePlanned || !start.After(now) {
		return model.LiveReminder{}, model.ErrLiveProgrammePast
	}
	at := remindAt(start, lead)
	n, err := s.write.RemSetLead(ctx, liveq.RemSetLeadParams{LeadMinutes: int64(lead), RemindAt: at.UnixMilli(), Now: now.UnixMilli(), ID: r.ID})
	if err != nil {
		return model.LiveReminder{}, fmt.Errorf("update live reminder: %w", err)
	}
	if n == 0 {
		return model.LiveReminder{}, model.ErrLiveProgrammePast // sent between the two statements
	}
	if at.UnixMilli() != r.RemindAt {
		if err := s.schedule(ctx, r.ID, at); err != nil {
			// The old job still knows the old moment: the old lead time stays (C7 of the review).
			if _, rerr := s.write.RemSetLead(context.WithoutCancel(ctx), liveq.RemSetLeadParams{LeadMinutes: r.LeadMinutes,
				RemindAt: r.RemindAt, Now: now.UnixMilli(), ID: r.ID}); rerr != nil {
				err = errors.Join(err, fmt.Errorf("restore live reminder: %w", rerr))
			}
			return model.LiveReminder{}, err
		}
	}
	r.LeadMinutes, r.RemindAt = int64(lead), at.UnixMilli()
	return toModel(r, c), nil
}

// DeleteReminder deletes the reminder of the session's profile (state cancelled; the cleanup
// removes the row, 09 10.5).
func (s *Service) DeleteReminder(ctx context.Context, session model.Session, reminderID string) error {
	if _, _, err := s.own(ctx, session, reminderID); err != nil {
		return err
	}
	n, err := s.write.RemCancel(ctx, liveq.RemCancelParams{Now: s.now().UnixMilli(), ID: reminderID, ProfileID: session.Profile.ID})
	if err != nil {
		return fmt.Errorf("delete live reminder: %w", err)
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// own returns a reminder of the session's profile on a visible channel with that channel: the
// right first, then model.ErrNotFound for an unknown id, another profile's reminder, a deleted or
// dropped one and one on a channel the profile does not see (RT-12, AK-L-266).
func (s *Service) own(ctx context.Context, session model.Session, reminderID string) (liveq.LiveReminder, model.LiveChannel, error) {
	if err := s.channels.CheckRight(session); err != nil {
		return liveq.LiveReminder{}, model.LiveChannel{}, err
	}
	row, err := s.read.RemGetVisible(ctx, liveq.RemGetVisibleParams{ID: reminderID, ProfileID: session.Profile.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return liveq.LiveReminder{}, model.LiveChannel{}, model.ErrNotFound
	}
	if err != nil {
		return liveq.LiveReminder{}, model.LiveChannel{}, fmt.Errorf("get live reminder: %w", err)
	}
	c, err := s.channels.Channel(ctx, session, row.LiveReminder.ChannelID)
	if err != nil {
		return liveq.LiveReminder{}, model.LiveChannel{}, err
	}
	return row.LiveReminder, c, nil
}

// firePayload is the payload of JobFire: the reminder and the moment the job was queued for.
type firePayload struct {
	ReminderID string `json:"reminderId"`
	RemindAt   int64  `json:"remindAt"`
}

// schedule queues JobFire for the reminder at its moment (09 10.3: Delay; the key names the
// moment, so a moved reminder gets a job of its own).
func (s *Service) schedule(ctx context.Context, id string, at time.Time) error {
	if s.queue == nil {
		return errors.New("live reminders: no job queue")
	}
	raw, _ := json.Marshal(firePayload{ReminderID: id, RemindAt: at.UnixMilli()})
	_, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobFire, Priority: firePriority, Payload: raw,
		IdempotencyKey: fireKey(id, at), Delay: max(at.Sub(s.now()), 0)})
	if err != nil {
		return fmt.Errorf("enqueue %s: %w", JobFire, err)
	}
	return nil
}

// toModel maps a row with its visible channel.
func toModel(r liveq.LiveReminder, c model.LiveChannel) model.LiveReminder {
	start := time.UnixMilli(r.ProgStartUtc)
	p := model.LiveProgrammeBrief{Ref: epg.RemRef(r.ChannelID, start, r.ProgTitleNorm), Title: r.ProgTitle,
		Subtitle: r.ProgSubtitle.String, Start: start, Flags: []string{}}
	if r.ProgStopUtc.Valid {
		p.Stop = time.UnixMilli(r.ProgStopUtc.Int64)
	}
	return model.LiveReminder{ID: r.ID, LeadMinutes: int(r.LeadMinutes), RemindAt: time.UnixMilli(r.RemindAt), State: r.State,
		MatchState: r.ProgMatchState, Programme: p, Channel: c}
}

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
func nullInt(n int64) sql.NullInt64      { return sql.NullInt64{Int64: n, Valid: n != 0} }
func nullTime(t time.Time) sql.NullInt64 {
	if t.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UnixMilli(), Valid: true}
}

func uniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
