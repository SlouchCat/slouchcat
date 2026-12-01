package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

// Messages of the private recordings of live TV (concept 28 stage 5, 11 11, 07 3.11; package
// live/dvr decides when, dvr.Notifier). The bell of the profile names title, channel and time: it is
// private to the profile and behind its PIN. The channels of the account (e-mail, push, Telegram;
// E-28-22 (a)) carry «Aufnahme fertig» as the event live_recording_done and «unvollständig»,
// «fehlgeschlagen» and «abgelehnt» as live_recording_failed (07 W-21), prefixed with the profile
// name; they name title and channel only when the profile switched on liveTitles and has no PIN
// (SM-56, 03 DR-05), never a time or a reason, which the bell shows. «Termin verschoben», «nicht
// eindeutig», «Konflikt» and «gelöscht» go to the bell only. «Kontingent voll» goes to the primary
// profile too, in a kind of its own that names the profile and never title, channel or time, except
// in the bell for a recording of a profile with an age limit (RD-07, SM-46). Each message comes once
// per recording, receiver and kind (dedupe_key); «verschoben» and «Konflikt» replace their entry and
// make it unread again (RD-25).

// recordingNote is what a kind of dvr.Note writes: the event of the channels ("" = the bell only)
// and whether the entry is an upsert (RD-25).
type recordingNote struct {
	event  string
	upsert bool
}

var recordingNotes = map[dvr.NoteKind]recordingNote{
	dvr.NoteDone:            {event: model.EventLiveRecordingDone},
	dvr.NoteIncomplete:      {event: model.EventLiveRecordingFailed},
	dvr.NoteFailed:          {event: model.EventLiveRecordingFailed},
	dvr.NoteRejected:        {event: model.EventLiveRecordingFailed},
	dvr.NoteQuotaRejected:   {event: model.EventLiveRecordingFailed},
	dvr.NoteScheduleMoved:   {upsert: true},
	dvr.NoteScheduleUnclear: {},
	dvr.NoteConflict:        {upsert: true},
	dvr.NoteDeleted:         {},
}

// quotaPrimaryKey is the dedupe key of «Kontingent voll» to the primary profile (07 3.11).
func quotaPrimaryKey(recordingID string) string { return "live:" + recordingID + ":quota_primary" }

// LiveRecording implements dvr.Notifier: it stores the entry of n in the bell of its receiver and,
// for the kinds with an event, sends that event on the channels of the account. An entry already in
// the bell sends nothing again. A failure to send is logged; only a failure to store is returned.
func (s *Service) LiveRecording(ctx context.Context, n dvr.Note) error {
	spec, ok := recordingNotes[n.Kind]
	if !ok {
		return fmt.Errorf("unknown live recording notice %q", n.Kind)
	}
	if n.Kind == dvr.NoteQuotaRejected {
		return s.liveQuotaPrimary(ctx, n)
	}
	p, err := s.write.NotifyLiveProfile(ctx, n.ProfileID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the profile is gone
	}
	if err != nil {
		return fmt.Errorf("profile of a live recording notice: %w", err)
	}
	d := liveDetail{Title: n.Title, ChannelID: n.ChannelID, ChannelName: n.ChannelName, Reason: string(n.Reason)}
	if !n.Start.IsZero() {
		d.At = n.Start.UnixMilli()
	}
	if !n.PreviousStart.IsZero() {
		d.PreviousAt = n.PreviousStart.UnixMilli()
	}
	created, err := s.recordingEntry(ctx, n.ProfileID, string(n.Kind), n.RecordingID, d, liveKey(n.RecordingID, string(n.Kind)), spec.upsert)
	if err != nil || !created || spec.event == "" {
		return err
	}
	if err := s.Emit(ctx, s.liveRecordingEvent(n, spec.event, p)); err != nil {
		s.log.WarnContext(ctx, "send live recording notice", "recording_id", n.RecordingID, "kind", string(n.Kind), "err", err)
	}
	return nil
}

// liveQuotaPrimary tells the primary profile of the account that a recording of the profile
// n.ProfileID was refused for the full quota (live_quota_rejected_profile, RD-07): the bell names
// the profile and the reason, and title, channel and time only for a recording of a profile with an
// age limit that it still has; the channels never name them.
func (s *Service) liveQuotaPrimary(ctx context.Context, n dvr.Note) error {
	pp, err := s.write.NotifyLiveQuotaPrimary(ctx, systemq.NotifyLiveQuotaPrimaryParams{RecordingID: n.RecordingID, OwnerID: n.ProfileID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the profile or the account is gone
	}
	if err != nil {
		return fmt.Errorf("primary profile of a live quota notice: %w", err)
	}
	if pp.ID == n.ProfileID {
		return nil // the primary profile's own recording: it has its own entry
	}
	d := liveDetail{ProfileName: pp.OwnerName, Reason: string(dvr.FailQuotaFull)}
	if pp.OwnerLimited == 1 {
		d.Title, d.ChannelID, d.ChannelName = n.Title, n.ChannelID, n.ChannelName
		if !n.Start.IsZero() {
			d.At = n.Start.UnixMilli()
		}
	}
	created, err := s.recordingEntry(ctx, pp.ID, string(dvr.NoteQuotaRejected), n.RecordingID, d, quotaPrimaryKey(n.RecordingID), false)
	if err != nil || !created {
		return err
	}
	v := vars{"profile": pp.OwnerName}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventLiveRecordingFailed, AccountID: n.AccountID, ProfileID: pp.ID, Link: "/live/recordings",
		Subject: text(pp.Language, "live_quota_rejected_profile_subject", v), Body: text(pp.Language, "live_quota_rejected_profile_body", v),
	}); err != nil {
		s.log.WarnContext(ctx, "send live quota notice", "recording_id", n.RecordingID, "profile_id", pp.ID, "err", err)
	}
	return nil
}

// recordingEntry writes one entry about the recording recordingID in the bell of profileID; created
// is false when the entry was there already (an upsert always counts as created).
func (s *Service) recordingEntry(ctx context.Context, profileID int64, kind, recordingID string, d liveDetail, key string, upsert bool) (bool, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return false, fmt.Errorf("live entry: %w", err)
	}
	ref, detail := sql.NullString{String: recordingID, Valid: true}, sql.NullString{String: string(raw), Valid: true}
	if upsert {
		if err := s.write.NotifyLiveUpsert(ctx, systemq.NotifyLiveUpsertParams{ProfileID: profileID, Kind: kind, LiveRef: ref,
			LiveDetail: detail, DedupeKey: key, Now: s.now().UnixMilli()}); err != nil {
			return false, fmt.Errorf("store %s: %w", kind, err)
		}
		return true, nil
	}
	rows, err := s.write.NotifyLiveInsert(ctx, systemq.NotifyLiveInsertParams{ProfileID: profileID, Kind: kind, LiveRef: ref,
		LiveDetail: detail, DedupeKey: key, Now: s.now().UnixMilli()})
	if err != nil {
		return false, fmt.Errorf("store %s: %w", kind, err)
	}
	return rows > 0, nil
}

// liveRecordingEvent renders the event of n in the profile's language: with title and channel only
// for a profile with liveTitles and without a PIN and a recording with a title, else without them
// and with a link to the recordings, which names no programme.
func (s *Service) liveRecordingEvent(n dvr.Note, event string, p systemq.NotifyLiveProfileRow) model.Event {
	kind := string(n.Kind)[len("live_recording_"):] // done, incomplete, failed, rejected
	v := vars{"title": n.Title, "channel": n.ChannelName}
	ev := model.Event{Type: event, AccountID: p.AccountID, ProfileID: n.ProfileID, Link: "/live/recordings"}
	prefix := "live_recording_hidden_"
	if p.LiveNotifyTitles == 1 && !p.HasPin && n.Title != "" {
		prefix = "live_recording_"
		ev.Link = "/live/recordings/" + n.RecordingID
	}
	ev.Subject = text(p.Language, prefix+kind+"_subject", v)
	ev.Body = text(p.Language, prefix+kind+"_body", v)
	return ev
}

// LiveRecordingOutage tells the administrators that a channel of a running recording, or of one
// that starts writing within 30 minutes, has not been received since since (11 11, F-4; through
// live.NotifyAlerts). The text names no channel, programme, profile or account (11 11: a message to
// the administrator names none of them); the source live:recording:<channel id> holds each channel
// for an hour. A failure to send is logged.
func (s *Service) LiveRecordingOutage(ctx context.Context, channelID int64, since time.Time) {
	lang := s.ownerLanguage(ctx)
	v := vars{"time": since.In(s.loc).Format(liveTimeLayout)}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: "live:recording:" + strconv.FormatInt(channelID, 10),
		Subject: text(lang, "live_recording_outage_subject", v), Body: text(lang, "live_recording_outage_body", v),
		Link: "/admin/live/streams",
	}); err != nil {
		s.log.WarnContext(ctx, "notify live recording outage", "channel_id", channelID, "err", err)
	}
}
