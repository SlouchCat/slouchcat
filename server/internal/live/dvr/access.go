package dvr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The access of a profile to the recordings (11 7, 07 4.3, 4.4, 5.3; LTV-009; E-3, E-28-07, E-28-42
// (a), E-28-43 (B); A-12): one query in liveq (DvpAccess) finds a row of the profile or, for the
// primary profile, a row of a profile with an age limit; everything else is model.ErrNotFound, the
// same 404 as an unknown row. The own rows need the right «Aufnahmen». The primary profile reads,
// plays (only with its own «Live-TV») and deletes the recordings of such a profile, and reads its
// appointments only with its own «Live-TV»; it never edits or stops them.

// access is a row the session may see.
type access struct {
	row       liveq.LiveRecording
	ownerName string
	own       bool
	rule      *ruleBrief // the rule of a row of kind rule; nil without one (stage 6)
}

// rowFor finds the row id for the session (RT-12: the right first, then the ownership).
func (s *Service) rowFor(ctx context.Context, session model.Session, id string) (access, error) {
	if !session.HasProfile() || s.blocked(session.Account.ID, session.Profile.ID) {
		return access{}, model.ErrNotFound
	}
	rights := session.LiveRights()
	primary := int64(0)
	if session.IsPrimary() {
		primary = 1
	}
	a, err := s.read.DvpAccess(ctx, liveq.DvpAccessParams{ID: id, ProfileID: nint(session.Profile.ID), Primary: primary,
		AccountID: nint(session.Account.ID)})
	if errors.Is(err, sql.ErrNoRows) {
		return access{}, model.ErrNotFound
	}
	if err != nil {
		return access{}, fmt.Errorf("get live recording: %w", err)
	}
	out := access{row: a.LiveRecording, ownerName: a.OwnerName, own: a.LiveRecording.ProfileID.Int64 == session.Profile.ID,
		rule: s.ruleInfo(ctx, nil, a.LiveRecording)}
	switch {
	case out.own && !rights.Recordings:
		return access{}, model.ErrNotFound
	case !out.own && isAppointment(out.row.State) && !rights.TV:
		return access{}, model.ErrNotFound // A-12: appointments only with the own «Live-TV»
	}
	return out, nil
}

// actions are what the session may do with the row (rule 12, RD-17).
func actionsOf(session model.Session, a access) model.LiveRecordingActions {
	st := a.row.State
	running, appointment := isRunning(st), st == StateScheduled || st == StateSuspended
	playable := !appointment && st != StateWaiting && (running || a.row.Bytes > 0)
	if !a.own {
		if isAppointment(st) {
			return model.LiveRecordingActions{}
		}
		return model.LiveRecordingActions{Play: playable && session.LiveRights().TV, Delete: !running}
	}
	return model.LiveRecordingActions{Play: playable, Resume: playable && a.row.PositionMs.Int64 > 0, Delete: !running, Stop: running,
		Extend: running, Edit: appointment, Retention: true}
}

// briefOf maps a row to the list form.
func briefOf(session model.Session, a access) model.LiveRecordingBrief {
	r := a.row
	b := model.LiveRecordingBrief{ID: r.ID, Kind: r.Kind, State: r.State, Rev: int(r.Rev), CreatedAt: ms(r.CreatedAt),
		Actions: actionsOf(session, a), Title: r.Title, Subtitle: r.Subtitle.String, ChannelID: r.ChannelID.Int64,
		ChannelName: r.ChannelName, ChannelNumber: int(r.ChannelNumber.Int64), Start: ms(r.CoreStart), End: nms(r.CoreEnd),
		PreMinutes: int(r.PreMinutes), PostMinutes: int(r.PostMinutes), UntilStopped: !r.CoreEnd.Valid, Bytes: r.Bytes,
		FailReason: r.FailReason.String, CancelReason: r.CancelReason.String, MatchState: r.ProgMatchState.String,
		AdjustedFrom: nms(r.PrevCoreStart), ImageKey: r.ImageKey.String, FilesMissing: r.FilesMissing == 1}
	if r.ExpectedBytes.Valid {
		v := r.ExpectedBytes.Int64
		b.ExpectedBytes = &v
	}
	if a.own && (r.PositionMs.Valid || r.Watched == 1) {
		b.Progress = &model.LiveRecordingProgress{Position: time.Duration(r.PositionMs.Int64) * time.Millisecond, Watched: r.Watched == 1}
	}
	// Stage 6: the rule of the row (absent once it was ended, LS-09), whether its episode is
	// reliable for a row of a series (one with a programme, 09 7.2), and «Behalte die letzten N».
	if r.RuleID.Valid {
		b.RuleID = r.RuleID.String
	}
	if a.rule != nil {
		b.RuleKind, b.RuleName, b.Retention.KeepLast = a.rule.kind, a.rule.name, a.rule.keepLast
	}
	if r.Kind == KindRule && r.ProgStartUtc.Valid {
		ok := reliable(Programme{EpisodeNS: r.ProgEpisodeNs.String, ExtID: r.ProgExtID.String})
		b.EpisodeReliable = &ok
	}
	// «Zur Sendung» (14 LS-11): the programme reference of the row (07 3.10), as the guide forms it.
	if r.ChannelID.Valid && r.ProgStartUtc.Valid && r.ProgTitleNorm.String != "" {
		b.ProgrammeRef = programmeRefOf(r.ChannelID.Int64, r.ProgStartUtc.Int64, r.ProgTitleNorm.String)
	}
	// The mode is the first of kept, days and keep_last (interpretation Z-12).
	switch {
	case r.Keep == 1:
		b.Retention.Mode = model.LiveRetentionKept
	case r.RetentionDays.Valid:
		b.Retention.Mode, b.Retention.Days = model.LiveRetentionDays, int(r.RetentionDays.Int64)
		if r.EndedAt.Valid {
			b.Retention.DeleteAt = ms(r.EndedAt.Int64).Add(time.Duration(r.RetentionDays.Int64) * 24 * time.Hour)
		}
	case b.Retention.KeepLast > 0:
		b.Retention.Mode = model.LiveRetentionKeepLast
	default:
		b.Retention.Mode = model.LiveRetentionUnlimited
	}
	return b
}

// Recordings implements api.LiveRecordingService.
func (s *Service) Recordings(ctx context.Context, session model.Session, q model.LiveRecordingQuery) (model.LiveRecordingPage, error) {
	target, own, err := s.target(ctx, session, q.ProfileID)
	if err != nil {
		return model.LiveRecordingPage{}, err
	}
	library := int64(1)
	if q.View == model.LiveRecViewUpcoming {
		library = 0
		if !own && !session.LiveRights().TV {
			return model.LiveRecordingPage{}, model.ErrNotFound // A-12: no appointments without «Live-TV»
		}
	}
	primary := primaryOf(session)
	if q.RuleID != "" {
		// Stage 6: the recordings of one rule of the target (LS-08 stack); another, an unknown or a
		// foreign rule is the same 404 (m-11).
		if a, err := s.ruleFor(ctx, session, q.RuleID); err != nil {
			return model.LiveRecordingPage{}, err
		} else if a.row.ProfileID != target {
			return model.LiveRecordingPage{}, model.ErrNotFound
		}
	}
	states, kinds := strings.Join(q.States, ","), strings.Join(q.Kinds, ",")
	counts, err := s.read.DvpListCounts(ctx, liveq.DvpListCountsParams{Target: nint(target), ProfileID: nint(session.Profile.ID),
		Primary: primary, AccountID: nint(session.Account.ID), Library: library, States: states, Kinds: kinds, Q: q.Q, RuleID: q.RuleID})
	if err != nil {
		return model.LiveRecordingPage{}, fmt.Errorf("count live recordings: %w", err)
	}
	all, err := s.read.DvpListCounts(ctx, liveq.DvpListCountsParams{Target: nint(target), ProfileID: nint(session.Profile.ID),
		Primary: primary, AccountID: nint(session.Account.ID), Library: library, Q: q.Q, RuleID: q.RuleID})
	if err != nil {
		return model.LiveRecordingPage{}, fmt.Errorf("count live recordings: %w", err)
	}
	rows, err := s.read.DvpList(ctx, liveq.DvpListParams{Target: nint(target), ProfileID: nint(session.Profile.ID), Primary: primary,
		AccountID: nint(session.Account.ID), Library: library, States: states, Kinds: kinds, Q: q.Q, Sort: q.Sort,
		Off: int64(q.Offset), Lim: int64(q.Limit), RuleID: q.RuleID})
	if err != nil {
		return model.LiveRecordingPage{}, fmt.Errorf("list live recordings: %w", err)
	}
	out := model.LiveRecordingPage{Items: make([]model.LiveRecordingBrief, 0, len(rows)), Total: int(counts.Total), Offset: q.Offset,
		Counts: model.LiveRecordingCounts{All: int(all.Total), Recording: int(all.Running), Completed: int(all.Completed),
			Incomplete: int(all.Incomplete), Failed: int(all.Failed)}}
	rules := map[string]*ruleBrief{}
	for _, lr := range rows {
		r := lr.LiveRecording
		a := access{row: r, own: own, rule: s.ruleInfo(ctx, rules, r)}
		if !own && isAppointment(r.State) && !session.LiveRights().TV {
			continue
		}
		b := briefOf(session, a)
		if own && isAppointment(r.State) {
			b.Warnings = s.warningKinds(ctx, r)
		}
		out.Items = append(out.Items, b)
	}
	if library == 1 {
		// Stage 6: the stacks of the rules among the recordings (LS-08).
		series, err := s.read.DvqSeries(ctx, liveq.DvqSeriesParams{Target: nint(target), ProfileID: nint(session.Profile.ID),
			Primary: primary, AccountID: nint(session.Account.ID)})
		if err != nil {
			return model.LiveRecordingPage{}, fmt.Errorf("list live recording series: %w", err)
		}
		for _, sr := range series {
			st := model.LiveRecordingSeries{RuleID: sr.RuleID.String, Title: sr.Name, Count: int(sr.Count), Bytes: sr.Bytes,
				LatestStart: ms(sr.LatestStart), IncompleteCount: int(sr.IncompleteCount), KeepLast: int(sr.KeepLast.Int64),
				ChannelID: sr.ChannelID, ChannelName: sr.ChannelName, ChannelNumber: int(sr.ChannelNumber), ImageKey: sr.ImageKey,
				LogoHash: sr.LogoHash}
			if own { // the progress belongs to the profile (DR-21): no «Neu» for the primary profile (LS-14)
				n := int(sr.NewCount)
				st.NewCount = &n
			}
			out.Series = append(out.Series, st)
		}
	}
	return out, nil
}

// target is the profile a list or a usage reads: the own (0 or the own id, with the right
// «Aufnahmen») or, for the primary profile, a profile of its account with an age limit today (A-6,
// A-12); everything else is 404.
func (s *Service) target(ctx context.Context, session model.Session, profileID int64) (int64, bool, error) {
	if !session.HasProfile() || s.blocked(session.Account.ID, session.Profile.ID) {
		return 0, false, model.ErrNotFound
	}
	if profileID == 0 || profileID == session.Profile.ID {
		if !session.LiveRights().Recordings {
			return 0, false, model.ErrNotFound
		}
		return session.Profile.ID, true, nil
	}
	if !session.IsPrimary() {
		return 0, false, model.ErrNotFound
	}
	p, err := s.read.DvpProfileOf(ctx, liveq.DvpProfileOfParams{ID: profileID, AccountID: session.Account.ID})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (p.AgeLimited != 1 || p.IsDefault == 1)) {
		return 0, false, model.ErrNotFound
	}
	if err != nil {
		return 0, false, fmt.Errorf("get profile: %w", err)
	}
	return profileID, false, nil
}

// Recording implements api.LiveRecordingService: the detail of a row (LS-09), with its gaps, its
// tracks and the times of its source switches (never a source name).
func (s *Service) Recording(ctx context.Context, session model.Session, recordingID string) (model.LiveRecording, error) {
	a, err := s.rowFor(ctx, session, recordingID)
	if err != nil {
		return model.LiveRecording{}, err
	}
	return s.detail(ctx, session, a)
}

func (s *Service) detail(ctx context.Context, session model.Session, a access) (model.LiveRecording, error) {
	out := model.LiveRecording{LiveRecordingBrief: briefOf(session, a), Description: a.row.Description.String}
	if a.own && isAppointment(a.row.State) {
		out.Warnings = s.warningKinds(ctx, a.row)
	}
	if !a.own {
		out.OwnedBy = &model.LiveRecordingOwner{ProfileID: a.row.ProfileID.Int64, ProfileName: a.ownerName}
	}
	gaps, err := s.read.DvpGaps(ctx, a.row.ID)
	if err != nil {
		return model.LiveRecording{}, fmt.Errorf("list live recording gaps: %w", err)
	}
	for _, g := range gaps {
		out.Gaps = append(out.Gaps, model.LiveRecordingGap{From: ms(g.StartedAt), To: nms(g.EndedAt), Reason: g.Reason})
		if g.Reason == string(GapSourceSwitched) {
			out.SourceSwitches = append(out.SourceSwitches, ms(g.StartedAt))
		}
	}
	parts, err := s.read.DvpPartRows(ctx, a.row.ID)
	if err != nil {
		return model.LiveRecording{}, fmt.Errorf("list live recording parts: %w", err)
	}
	seen := map[model.LiveOutOfStreamTrack]bool{}
	for i, p := range parts {
		var pp PartParams
		if !p.Params.Valid || json.Unmarshal([]byte(p.Params.String), &pp) != nil {
			continue
		}
		if i == 0 && pp.Stream != nil {
			for j, au := range pp.Stream.Audio {
				out.Audio = append(out.Audio, model.LiveTrack{Index: j, Language: au.Language, Codec: au.Codec, Channels: au.Channels})
			}
			for j, sub := range pp.Stream.Subtitles {
				out.Subtitles = append(out.Subtitles, model.LiveTrack{Index: j, Language: sub})
			}
		}
		for _, t := range pp.OutOfStream {
			k := model.LiveOutOfStreamTrack{Kind: t.Kind, Language: t.Language}
			if !seen[k] {
				seen[k] = true
				out.OutOfStreamTracks = append(out.OutOfStreamTracks, k)
			}
		}
	}
	return out, nil
}

// Usage implements api.LiveRecordingService (LS-08 bar, LS-14, 14 3.8): the quota of the account,
// the bytes of the profile, the sum of the others (no names) and what is free. The forecast of the
// appointments only where the session sees them.
func (s *Service) Usage(ctx context.Context, session model.Session, profileID int64) (model.LiveRecordingUsage, error) {
	target, own, err := s.target(ctx, session, profileID)
	if err != nil {
		return model.LiveRecordingUsage{}, err
	}
	use, err := s.read.LiveAccountUsage(ctx, liveq.LiveAccountUsageParams{ProfileID: nint(target), AccountID: nint(session.Account.ID)})
	if err != nil {
		return model.LiveRecordingUsage{}, fmt.Errorf("live recording usage: %w", err)
	}
	quota, err := s.read.DvpAccountQuota(ctx, session.Account.ID)
	if err != nil {
		return model.LiveRecordingUsage{}, fmt.Errorf("live recording quota: %w", err)
	}
	out := model.LiveRecordingUsage{QuotaBytes: quota.QuotaBytes, OwnBytes: use.OwnBytes, OtherProfilesBytes: use.UsedBytes - use.OwnBytes,
		FreeBytes: max(quota.QuotaBytes-use.UsedBytes, 0)}
	if own || session.LiveRights().TV {
		f, err := s.read.DvpProfileForecast(ctx, nint(target))
		if err != nil {
			return model.LiveRecordingUsage{}, fmt.Errorf("live recording forecast: %w", err)
		}
		out.ScheduledBytes = &f.Bytes
	}
	return out, nil
}

// ProfileRecordings implements api.LiveRecordingService (LS-14): the profiles with an age limit of
// the account for its primary profile, numbers only; the appointments only with its own «Live-TV».
func (s *Service) ProfileRecordings(ctx context.Context, session model.Session, offset, limit int) ([]model.LiveProfileRecordings, int, error) {
	if !session.LiveRights().ProfileRecordings || s.blocked(session.Account.ID, session.Profile.ID) {
		return nil, 0, model.ErrNotFound
	}
	rows, err := s.read.DvpAgeLimitedProfiles(ctx, session.Account.ID)
	if err != nil {
		return nil, 0, fmt.Errorf("list profiles with recordings: %w", err)
	}
	out := make([]model.LiveProfileRecordings, 0, len(rows))
	for i, r := range rows {
		if i < offset || (limit > 0 && len(out) >= limit) {
			continue
		}
		p := model.LiveProfileRecordings{ProfileID: r.ID, Name: r.Name, Accent: r.Accent.String, Count: int(r.Recordings), Bytes: r.Bytes}
		if session.LiveRights().TV {
			n, rules := int(r.Scheduled), int(r.Rules)
			p.Scheduled, p.Rules = &n, &rules
		}
		out = append(out, p)
	}
	return out, len(rows), nil
}

// ProfileLiveUsage implements api.ProfileLiveUsageService: number and size of the recordings of a
// profile of the account for the dialog that deletes it (DR-04); only the primary profile asks.
func (s *Service) ProfileLiveUsage(ctx context.Context, session model.Session, profileID int64) (model.ProfileLiveUsage, error) {
	if !session.IsPrimary() {
		return model.ProfileLiveUsage{}, model.ErrPrimaryProfileRequired
	}
	if _, err := s.read.DvpProfileOf(ctx, liveq.DvpProfileOfParams{ID: profileID, AccountID: session.Account.ID}); errors.Is(err, sql.ErrNoRows) {
		return model.ProfileLiveUsage{}, model.ErrNotFound
	} else if err != nil {
		return model.ProfileLiveUsage{}, fmt.Errorf("get profile: %w", err)
	}
	u, err := s.read.DvpProfileUsage(ctx, nint(profileID))
	if err != nil {
		return model.ProfileLiveUsage{}, fmt.Errorf("profile live usage: %w", err)
	}
	return model.ProfileLiveUsage{Recordings: int(u.Recordings), Bytes: u.Bytes}, nil
}
