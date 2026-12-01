package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/systemq"
)

// Messages of the live TV reminders (concept 28 stage 2, 09 10, 07 3.11; package live/reminder
// decides when). The bell of the profile always names programme and channel: it is private to
// the profile and behind its PIN. The channels of the account (e-mail, push, Telegram; E-28-22
// (a)) get the event live_reminder, prefixed with the profile name like every event of a profile;
// they name title and channel only when the profile switched on liveTitles and has no PIN (03
// DR-05, SM-56), otherwise only the time. Times outside the bell are written in the zone of the
// server's job windows (stage 2 interpretation Z-8, WithLocation). «Sendung verschoben» and
// «Sendung nicht mehr im Programm» go to the bell only (09 6.3, 10.5).

// Inbox kinds of live TV with a producer in stage 2 (notifications.kind, migration 00093).
const (
	KindLiveReminder        = "live_reminder"
	KindLiveReminderDropped = "live_reminder_dropped"
	KindLiveScheduleMoved   = "live_schedule_moved"
)

// liveTimeLayout is the time of a programme in a message: hours and minutes.
const liveTimeLayout = "15:04"

// WithLocation sets the time zone of the times in messages outside the bell (default time.Local,
// the zone of the scheduler's time windows).
func WithLocation(loc *time.Location) Option {
	return func(s *Service) {
		if loc != nil {
			s.loc = loc
		}
	}
}

// liveDetail is notifications.live_detail: the programme as the entry was written (contract
// NotificationLive). It names no address and no secret.
type liveDetail struct {
	Title       string `json:"title,omitempty"`
	ChannelID   int64  `json:"channelId,omitempty"`
	ChannelName string `json:"channelName,omitempty"`
	At          int64  `json:"at,omitempty"`
	PreviousAt  int64  `json:"previousAt,omitempty"`
	LeadMinutes *int   `json:"leadMinutes,omitempty"`
	Reason      string `json:"reason,omitempty"`
	// ProfileName names the profile of a recording in an entry of the primary profile
	// (live_quota_rejected_profile, stage 5).
	ProfileName string `json:"profileName,omitempty"`
	// Count is the number of cancelled appointments of live_channel_gone (written by the tombstone
	// of a deleted channel, package catalog; eighth amendment to question 37).
	Count int `json:"count,omitempty"`
}

func liveDetailOf(n model.LiveReminderNotice, reason string) liveDetail {
	d := liveDetail{Title: n.Title, ChannelID: n.ChannelID, ChannelName: n.ChannelName, At: n.Start.UnixMilli(), Reason: reason}
	if !n.PreviousStart.IsZero() {
		d.PreviousAt = n.PreviousStart.UnixMilli()
	}
	lead := n.LeadMinutes
	d.LeadMinutes = &lead
	return d
}

// liveKey is the dedupe key of a live entry (migration 00093): 'live:<ref>:<kind>'.
func liveKey(ref, kind string) string { return "live:" + ref + ":" + kind }

// LiveReminder stores the due reminder n in the bell of its profile and sends the event
// live_reminder on the channels of the account. A reminder already in the bell sends nothing
// again (the job may run twice). A failure to send is logged; only a failure to store is returned.
func (s *Service) LiveReminder(ctx context.Context, n model.LiveReminderNotice) error {
	p, err := s.write.NotifyLiveProfile(ctx, n.ProfileID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the profile is gone
	}
	if err != nil {
		return fmt.Errorf("profile of a live reminder: %w", err)
	}
	created, err := s.liveEntry(ctx, n, KindLiveReminder, "", false)
	if err != nil || !created {
		return err
	}
	if err := s.Emit(ctx, s.liveReminderEvent(n, p)); err != nil {
		s.log.WarnContext(ctx, "send live reminder", "reminder_id", n.ReminderID, "profile_id", n.ProfileID, "err", err)
	}
	return nil
}

// LiveReminderDropped tells the profile in its bell that the programme of reminder n is no longer
// in the guide (live_reminder_dropped, reason missing, 09 6.3).
func (s *Service) LiveReminderDropped(ctx context.Context, n model.LiveReminderNotice) error {
	_, err := s.liveEntry(ctx, n, KindLiveReminderDropped, "missing", false)
	return err
}

// LiveScheduleMoved tells the profile in its bell that the programme of reminder n moved from
// n.PreviousStart to n.Start (live_schedule_moved with reason moved, stage 2 interpretation Z-3);
// a later move replaces the entry (RD-25).
func (s *Service) LiveScheduleMoved(ctx context.Context, n model.LiveReminderNotice) error {
	_, err := s.liveEntry(ctx, n, KindLiveScheduleMoved, "moved", true)
	return err
}

// liveEntry writes one live entry of n.ProfileID; created is false when the entry was there
// already (an upsert always counts as created).
func (s *Service) liveEntry(ctx context.Context, n model.LiveReminderNotice, kind, reason string, upsert bool) (bool, error) {
	raw, err := json.Marshal(liveDetailOf(n, reason))
	if err != nil {
		return false, fmt.Errorf("live entry: %w", err)
	}
	ref, detail := sql.NullString{String: n.ReminderID, Valid: true}, sql.NullString{String: string(raw), Valid: true}
	if upsert {
		if err := s.write.NotifyLiveUpsert(ctx, systemq.NotifyLiveUpsertParams{ProfileID: n.ProfileID, Kind: kind, LiveRef: ref,
			LiveDetail: detail, DedupeKey: liveKey(n.ReminderID, kind), Now: s.now().UnixMilli()}); err != nil {
			return false, fmt.Errorf("store %s: %w", kind, err)
		}
		return true, nil
	}
	rows, err := s.write.NotifyLiveInsert(ctx, systemq.NotifyLiveInsertParams{ProfileID: n.ProfileID, Kind: kind, LiveRef: ref,
		LiveDetail: detail, DedupeKey: liveKey(n.ReminderID, kind), Now: s.now().UnixMilli()})
	if err != nil {
		return false, fmt.Errorf("store %s: %w", kind, err)
	}
	return rows > 0, nil
}

// liveReminderEvent renders the event live_reminder in the profile's language: with title and
// channel only for a profile with liveTitles and without a PIN, else with the time alone and a
// link to the reminders, which names no programme.
func (s *Service) liveReminderEvent(n model.LiveReminderNotice, p systemq.NotifyLiveProfileRow) model.Event {
	lang := p.Language
	v := vars{"time": n.Start.In(s.loc).Format(liveTimeLayout), "minutes": n.StartedMinutes, "title": n.Title, "channel": n.ChannelName}
	named := p.LiveNotifyTitles == 1 && !p.HasPin
	ev := model.Event{Type: model.EventLiveReminder, AccountID: p.AccountID, ProfileID: n.ProfileID, Link: "/live/reminders"}
	prefix := "live_reminder_hidden"
	if named {
		prefix = "live_reminder"
		ev.Link = "/live/programs/" + n.ProgrammeRef
	}
	ev.Subject = text(lang, prefix+"_subject", v)
	switch {
	case n.StartedMinutes > 0:
		ev.Body = text(lang, prefix+"_started", v)
	case n.LeadMinutes == 0:
		ev.Body = text(lang, prefix+"_now", v)
	default:
		ev.Body = text(lang, prefix+"_body", v)
	}
	if n.Earlier {
		ev.Body += "\n\n" + text(lang, "live_reminder_earlier")
	}
	return ev
}

// LiveTitles answers the switch of the session's profile for titles in messages outside the bell
// (api.LiveNotifyTitlesService, SM-56); ok is false without an active profile or without the
// right «Live-TV».
func (s *Service) LiveTitles(ctx context.Context, session model.Session) (model.LiveNotifyTitles, bool, error) {
	if !session.HasProfile() {
		return model.LiveNotifyTitles{}, false, nil
	}
	p, err := s.read.NotifyLiveProfile(ctx, session.Profile.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return model.LiveNotifyTitles{}, false, nil
	}
	if err != nil {
		return model.LiveNotifyTitles{}, false, fmt.Errorf("live titles of profile %d: %w", session.Profile.ID, err)
	}
	if p.HasRight != 1 {
		return model.LiveNotifyTitles{}, false, nil
	}
	return model.LiveNotifyTitles{Enabled: p.LiveNotifyTitles == 1, PINLocked: p.HasPin}, true, nil
}

// liveTitlesAllowed reports whether the session may set the switch liveTitles (UpdateChannel): a
// *model.ValidationError without an active profile (profile_required) or without the right
// «Live-TV» (not_allowed).
func (s *Service) liveTitlesAllowed(ctx context.Context, session model.Session) error {
	if !session.HasProfile() {
		return (&model.ValidationError{}).Add("liveTitles", "profile_required")
	}
	_, ok, err := s.LiveTitles(ctx, session)
	if err != nil {
		return err
	}
	if !ok {
		return (&model.ValidationError{}).Add("liveTitles", "not_allowed")
	}
	return nil
}

// storeLiveTitles stores the switch of the session's profile.
func (s *Service) storeLiveTitles(ctx context.Context, session model.Session, on bool) error {
	if err := s.write.NotifyLiveTitlesSet(ctx, systemq.NotifyLiveTitlesSetParams{LiveNotifyTitles: boolInt(on), ID: session.Profile.ID}); err != nil {
		return fmt.Errorf("store live titles: %w", err)
	}
	return nil
}

// liveEntryOf maps the live part of an inbox row of a kind live_*; nil for every other row.
func liveEntryOf(r systemq.NotifyListRow) (*model.NotificationLive, error) {
	if !r.LiveDetail.Valid {
		return nil, nil
	}
	var d liveDetail
	if err := json.Unmarshal([]byte(r.LiveDetail.String), &d); err != nil {
		return nil, fmt.Errorf("live detail of notification %d: %w", r.ID, err)
	}
	out := &model.NotificationLive{Ref: r.LiveRef.String, Title: d.Title, ChannelID: d.ChannelID, ChannelName: d.ChannelName,
		LeadMinutes: d.LeadMinutes, Reason: d.Reason, ProfileName: d.ProfileName, Count: d.Count}
	if d.At != 0 {
		out.At = time.UnixMilli(d.At).UTC()
	}
	if d.PreviousAt != 0 {
		out.PreviousAt = time.UnixMilli(d.PreviousAt).UTC()
	}
	return out, nil
}

// LiveEPGFailed tells the administrators that a run of the EPG source epgSourceID named name
// failed or was held back (event errors, at most once per source and hour through the source
// epg:<id>, 09 3.6; the hook epg.Options.Failed). code is the stable code of the run; the old
// programme data stay. A failure to send is logged.
func (s *Service) LiveEPGFailed(ctx context.Context, epgSourceID int64, name, code string) {
	lang := s.ownerLanguage(ctx)
	body := "live_epg_failed_body"
	if code == "no_programmes" || code == "shrunk" {
		body = "live_epg_held_body"
	}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: "epg:" + strconv.FormatInt(epgSourceID, 10),
		Subject: text(lang, "live_epg_failed_subject", vars{"source": name}),
		Body:    text(lang, body, vars{"source": name, "code": code}), Link: "/admin/live/epg",
	}); err != nil {
		s.log.WarnContext(ctx, "notify live epg failure", "epg_source_id", epgSourceID, "code", code, "err", err)
	}
}

// The reports of the live reception to the administrators (concept 28 stage 3, E-28-32 (A),
// architecture 10.2, 15 LA-24; live.Alerts through live.NotifyAlerts, which looks up the names):
// event errors on the channels of the administrators, never the bell of a profile. They name
// channel and source, never a programme, an address or a credential (interpretation Z-8). The
// dedupe of Emit holds each source of the event for an hour: an outage once per live source and
// hour (live:source:<id>), «Dauersender zurückgestellt» once per channel and hour
// (live:deferred:<id>), the report after the start once (live:deferred_start). A failure to send
// is logged.

// liveDeferredCauses are the causes of a deferral with a text of their own; another cause reads
// like capacity.
var liveDeferredCauses = map[string]bool{"capacity": true, "source_rejected": true, "memory": true, "yielded": true}

// LiveOutage tells the administrators that the permanent or scheduled channel channelID named
// channel has not been received from the source sourceID named source since since. An empty
// source leaves the source out of the text.
func (s *Service) LiveOutage(ctx context.Context, channelID int64, channel string, sourceID int64, source string, since time.Time) {
	lang := s.ownerLanguage(ctx)
	v := vars{"channel": channel, "source": source, "time": since.In(s.loc).Format(liveTimeLayout)}
	body := "live_outage_body"
	if source == "" {
		body = "live_outage_body_channel"
	}
	src := "live:source:" + strconv.FormatInt(sourceID, 10)
	if sourceID == 0 {
		src = "live:channel:" + strconv.FormatInt(channelID, 10)
	}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: src, Subject: text(lang, "live_outage_subject", v), Body: text(lang, body, v),
		Link: "/admin/live/diagnostics?channel=" + strconv.FormatInt(channelID, 10),
	}); err != nil {
		s.log.WarnContext(ctx, "notify live outage", "channel_id", channelID, "source_id", sourceID, "err", err)
	}
}

// LiveDeferred tells the administrators that the permanent or scheduled channel channelID named
// channel has been «zurückgestellt» since since for cause (capacity, source_rejected, memory,
// yielded).
func (s *Service) LiveDeferred(ctx context.Context, channelID int64, channel, cause string, since time.Time) {
	lang := s.ownerLanguage(ctx)
	v := vars{"channel": channel, "time": since.In(s.loc).Format(liveTimeLayout)}
	if !liveDeferredCauses[cause] {
		cause = "capacity"
	}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: "live:deferred:" + strconv.FormatInt(channelID, 10),
		Subject: text(lang, "live_deferred_subject", v), Body: text(lang, "live_deferred_"+cause, v), Link: "/admin/live/streams",
	}); err != nil {
		s.log.WarnContext(ctx, "notify live deferral", "channel_id", channelID, "cause", cause, "err", err)
	}
}

// LiveDeferredAtStart tells the administrators once after the start of the server that n
// permanent or scheduled channels are «zurückgestellt».
func (s *Service) LiveDeferredAtStart(ctx context.Context, n int) {
	if n <= 0 {
		return
	}
	lang := s.ownerLanguage(ctx)
	v := vars{"count": n}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: "live:deferred_start",
		Subject: text(lang, "live_deferred_start_subject", v), Body: text(lang, "live_deferred_start_body", v), Link: "/admin/live/streams",
	}); err != nil {
		s.log.WarnContext(ctx, "notify live deferrals at start", "count", n, "err", err)
	}
}

// The report «Speicher» of live TV (concept 28 stage 4, 04 10.2, 10 10.3, 15 LA-24; the hook
// storage.Notifier, which the location calls once per event in a goroutine of its own): a
// storage location that is low, full, missing or unwritable goes to the administrators through the
// event errors. The text names the location by its role with the free space and the reserve, never
// its path, which may name a share or a user (AK-L-155). The source live:storage:<role>:<health>
// holds each health for an hour (04 10.2), so «voll» after «fast voll» in the same hour still goes
// out (interpretation of the build session). A failure to send is logged.

// liveStorageHealths are the healths with a report; ready has none.
var liveStorageHealths = map[string]bool{
	model.LiveStorageLow: true, model.LiveStorageFull: true, model.LiveStorageMissing: true, model.LiveStorageUnwritable: true,
	model.LiveStorageReportMedia: true, // unwritable because a media folder or /config covers it now
}

// liveStorageRoles are the roles with a report and the prefix of their texts: «Timeshift» (stage 4)
// and «Aufnahmen» (stage 5, 11 11, 10.4), whose texts say what happens to the recordings.
var liveStorageRoles = map[string]string{
	model.LiveStorageRoleTimeshift:  "live_storage_",
	model.LiveStorageRoleRecordings: "live_storage_recordings_",
}

// LiveStorageProblem tells the administrators that the storage location of role (timeshift or
// recordings) has been in health since since, with freeBytes free and a reserve of reserveBytes
// (only the texts of low and full name the numbers; a missing location has none).
func (s *Service) LiveStorageProblem(ctx context.Context, role, health string, freeBytes, reserveBytes int64, since time.Time) {
	prefix, ok := liveStorageRoles[role]
	if !ok || !liveStorageHealths[health] {
		return
	}
	lang := s.ownerLanguage(ctx)
	v := vars{"time": since.In(s.loc).Format(liveTimeLayout), "free": liveStorageSize(lang, freeBytes),
		"reserve": liveStorageSize(lang, reserveBytes)}
	if err := s.Emit(ctx, model.Event{
		Type: model.EventErrors, Source: "live:storage:" + role + ":" + health,
		Subject: text(lang, prefix+health+"_subject"), Body: text(lang, prefix+health+"_body", v),
		Link: "/admin/live/storage?tab=storage",
	}); err != nil {
		s.log.WarnContext(ctx, "notify live storage", "role", role, "health", health, "err", err)
	}
}

// liveStorageSize writes b bytes in whole GB from 1 GB on, else in whole MB (decimal units like the
// administration pages); whole numbers need no decimal separator of the language.
func liveStorageSize(lang string, b int64) string {
	const gb, mb = 1_000_000_000, 1_000_000
	if n := (max(b, 0) + mb/2) / mb; n < 1000 {
		return text(lang, "live_storage_mb", vars{"count": n})
	}
	return text(lang, "live_storage_gb", vars{"count": (b + gb/2) / gb})
}
