package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The series rules (concept 32 sections 7.6, 9.2 and 9.3, package 3b part 2). A rule belongs to an
// account, names the profile that created it and holds exactly one channel (DVR-004); it has nothing
// to set (O-12). It is applied when it is created, after every programme load (after the recordings
// followed the programme data, section 7.4) and when one of its recordings ends other than
// completed. Applying plans every future programme of the channel that belongs to the series,
// except an episode the account has whole already, one that is planned, waits or runs, and an airing
// a profile cancelled (the marker «abgesagt»). A recording of a rule inherits the origin of the rule
// (section 17.2); a rule of the other mode is never applied, and one of sandbox mode only in its
// first 48 hours (K32-S-23).

const (
	// MaxRules is the number of series rules an account may have (K32-S-15).
	MaxRules = 100
	// SandboxRuleLife is how long a rule created in sandbox mode plans (K32-S-23).
	SandboxRuleLife = 48 * time.Hour
	// ruleHorizon is how far ahead a rule plans (section 7.6). Programme data reach further since
	// decision E-M24 (epg.WindowAhead, 7 days); a rule does not follow them.
	ruleHorizon = 48 * time.Hour
)

// resting reports a rule of sandbox mode older than 48 hours (K32-S-23).
func resting(u recordingq.RecordingRule, now time.Time) bool {
	return u.SandboxOrigin == 1 && !now.Before(ms(u.CreatedAt).Add(SandboxRuleLife))
}

// visibleRule returns the rule with the public id as the profile may see it (section 9.3), else
// model.ErrNotFound.
func (s *Service) visibleRule(ctx context.Context, sc scope, publicID string) (recordingq.RecordingRule, error) {
	row, err := recordingq.New(s.db.Read).GetVisibleRecordingRule(ctx, recordingq.GetVisibleRecordingRuleParams{
		ProfileID: sc.profile, PublicID: publicID, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if errors.Is(err, sql.ErrNoRows) {
		return recordingq.RecordingRule{}, model.ErrNotFound
	}
	if err != nil {
		return recordingq.RecordingRule{}, fmt.Errorf("recording: rule: %w", err)
	}
	return row.RecordingRule, nil
}

// CreateRule answers createLiveRecordingRule: a series rule from a programme of the guide (the
// channel and the start; the server finds the programme through the mapping of the channel today).
// It returns the rule and whether it was created; a rule the account has for the series on the
// channel already is returned as it is. A nil rule without an error means the rule stands but the
// profile may not see it (section 9.3: a profile with an age limit sees a rule only through a
// recording of it it may see), whether it existed or not.
//
// Errors: model.ErrNotFound without the TV right, for an unknown or switched-off channel and for a
// channel «Nur im Heimnetz» away from home; model.ErrRecordingStorage while no folder is set;
// model.ErrProgrammeChanged when no programme of the channel that has not ended starts there;
// *model.ValidationError at the limit of 100 rules.
func (s *Service) CreateRule(ctx context.Context, r *http.Request, session model.Session, in model.RecordingRuleInput) (*model.RecordingRule, bool, error) {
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
	st, err := s.settings(ctx)
	if err != nil {
		return nil, false, err
	}
	if !st.folder.IsSet() {
		return nil, false, model.ErrRecordingStorage
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	p, found, err := s.programmeAt(ctx, in.ChannelID, in.ProgrammeStart.UTC(), true)
	if err != nil {
		return nil, false, err
	}
	if !found || !p.End.After(now) {
		return nil, false, model.ErrProgrammeChanged
	}
	publicID, err := recstore.NewKey()
	if err != nil {
		return nil, false, err
	}
	id, existing, err := s.storeRule(ctx, sc, recordingq.InsertRecordingRuleParams{PublicID: publicID, AccountID: sc.account,
		ProfileID: sql.NullInt64{Int64: sc.profile, Valid: true}, SandboxOrigin: flag(s.sandbox),
		ChannelID: sql.NullInt64{Int64: in.ChannelID, Valid: true}, ChannelName: ch.Name, HomeOnly: flag(ch.OnlyHome),
		EpgSourceID:  sql.NullInt64{Int64: p.EPGSourceID, Valid: p.EPGSourceID > 0},
		EpgChannelID: sql.NullString{String: p.EPGChannelID, Valid: p.EPGChannelID != ""}, Title: p.Title,
		SeriesID: sql.NullString{String: p.SeriesID, Valid: p.SeriesID != ""}, SeriesKey: seriesKey(p.SeriesID, p.Title),
		Now: now.UnixMilli()}, p)
	if err != nil {
		return nil, false, err
	}
	created := existing == ""
	if created {
		s.log.InfoContext(ctx, "recording rule created", "rule", id, "account_id", sc.account)
		if err := s.applyRule(ctx, id); err != nil {
			s.log.WarnContext(ctx, "recording rule not applied", "rule", id, "err", err)
		}
	} else {
		publicID = existing
	}
	rule, err := s.visibleRule(ctx, sc, publicID)
	if errors.Is(err, model.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out, err := s.toRules(ctx, session, sc, []recordingq.RecordingRule{rule})
	if err != nil {
		return nil, false, err
	}
	return &out[0], created, nil
}

// storeRule stores a new rule in one write transaction: it looks for the rule the account has for
// the series of the programme on the channel, checks the limit of 100 rules and inserts. It returns
// the row id of the new rule, or the public id of the rule that exists. A rule that exists is not
// told apart from a new one by the limit: a profile that may not see it gets the answer of a new
// rule (section 9.3), so the limit is checked for it too.
func (s *Service) storeRule(ctx context.Context, sc scope, ins recordingq.InsertRecordingRuleParams, p live.ChannelProgramme) (int64, string, error) {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	rules, err := q.ListChannelRecordingRules(ctx, recordingq.ListChannelRecordingRulesParams{AccountID: sc.account,
		SandboxOrigin: ins.SandboxOrigin, ChannelID: ins.ChannelID})
	if err != nil {
		return 0, "", fmt.Errorf("recording: rules: %w", err)
	}
	var existing string
	for _, u := range rules {
		if inSeries(u.SeriesID.String, u.Title, p.SeriesID, p.Title) || u.SeriesKey == ins.SeriesKey {
			existing = u.PublicID
			break
		}
	}
	if existing != "" {
		home := sc
		home.away = 0
		if _, err := s.visibleRule(ctx, home, existing); err == nil {
			return 0, existing, nil
		} else if !errors.Is(err, model.ErrNotFound) {
			return 0, "", err
		}
	}
	n, err := q.CountRecordingRules(ctx, sc.account)
	if err != nil {
		return 0, "", fmt.Errorf("recording: rules: %w", err)
	}
	if n >= MaxRules {
		return 0, "", (&model.ValidationError{}).Add("programmeStart", "rule_limit_reached")
	}
	if existing != "" {
		return 0, existing, nil // hidden from the profile: the answer of a new rule
	}
	id, err := q.InsertRecordingRule(ctx, ins)
	if err != nil {
		return 0, "", fmt.Errorf("recording: insert rule: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, "", fmt.Errorf("recording: commit: %w", err)
	}
	return id, "", nil
}

// Rules answers listLiveRecordingRules: the rules of the account the profile may see, oldest first.
func (s *Service) Rules(ctx context.Context, r *http.Request, session model.Session) ([]model.RecordingRule, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return nil, err
	}
	rows, err := recordingq.New(s.db.Read).ListVisibleRecordingRules(ctx, recordingq.ListVisibleRecordingRulesParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if err != nil {
		return nil, fmt.Errorf("recording: rules: %w", err)
	}
	rules := make([]recordingq.RecordingRule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, row.RecordingRule)
	}
	return s.toRules(ctx, session, sc, rules)
}

// toRules maps rules the profile may see to the contract, with the next recording and the number of
// recordings with data among those the profile may see (section 9.3), the name of the profile that
// created the rule (V-1 of section 13.4) and the group of its recordings (V-2).
func (s *Service) toRules(ctx context.Context, session model.Session, sc scope, rules []recordingq.RecordingRule) ([]model.RecordingRule, error) {
	recs, err := recordingq.New(s.db.Read).ListVisibleRuleRecordings(ctx, recordingq.ListVisibleRuleRecordingsParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if err != nil {
		return nil, fmt.Errorf("recording: rules: %w", err)
	}
	names, err := s.profileNames(ctx, sc.account)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]model.RecordingRule, 0, len(rules))
	for _, u := range rules {
		rule := model.RecordingRule{ID: u.PublicID, ChannelName: u.ChannelName, Title: u.Title, CreatedAt: ms(u.CreatedAt),
			CanEdit:    canEditRule(session, u.ProfileID),
			NotRunHere: (u.SandboxOrigin == 1) != s.sandbox, LimitReached: u.LimitReached == 1, Resting: resting(u, now),
			SeriesKey: s.outKey(u.AccountID, u.SeriesKey)}
		if u.ProfileID.Valid {
			rule.CreatedByProfile = names[u.ProfileID.Int64]
		}
		if ch, ok := s.channel(u.ChannelID); ok {
			rule.ChannelID = u.ChannelID.Int64
			rule.ChannelMissing = !ch.Enabled // switched off: «Sender fehlt», the rule plans nothing
		} else {
			rule.ChannelMissing = true
		}
		for _, rec := range recs {
			if rec.RuleID.Int64 != u.ID {
				continue
			}
			switch rec.State {
			case model.RecordingPlanned, model.RecordingWaiting, model.RecordingRunning:
				if rule.Next == nil {
					rule.Next = &model.RecordingRuleNext{ID: rec.PublicID, Start: ms(rec.AirStart), State: rec.State}
				}
			case model.RecordingCompleted, model.RecordingIncomplete, model.RecordingCancelled:
				rule.Recordings++
			}
		}
		out = append(out, rule)
	}
	return out, nil
}

// DeleteRule answers deleteLiveRecordingRule: the rule goes, and what of it has not begun (planned
// and waiting recordings, the markers) is cancelled; running recordings and those with data stay and
// keep their copy (section 7.6).
//
// Errors: model.ErrNotFound for everything the profile may not see; model.ErrRecordingNotYours for
// a profile that neither created it nor is the primary profile; model.ErrSandbox for a rule of the
// other mode, which this server does not change (section 17.2).
func (s *Service) DeleteRule(ctx context.Context, r *http.Request, session model.Session, publicID string) error {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return err
	}
	u, err := s.visibleRule(ctx, sc, publicID)
	if err != nil {
		return err
	}
	if !session.IsPrimary() && (!u.ProfileID.Valid || u.ProfileID.Int64 != session.Profile.ID) {
		return model.ErrRecordingNotYours
	}
	if (u.SandboxOrigin == 1) != s.sandbox {
		return fmt.Errorf("recording: rule of the other mode: %w", model.ErrSandbox)
	}
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	cancelled, err := q.CancelRuleRecordings(ctx, sql.NullInt64{Int64: u.ID, Valid: true})
	if err != nil {
		return fmt.Errorf("recording: cancel the recordings of a rule: %w", err)
	}
	if _, err := q.DeleteRecordingRule(ctx, u.ID); err != nil {
		return fmt.Errorf("recording: delete rule: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("recording: commit: %w", err)
	}
	s.log.InfoContext(ctx, "recording rule deleted", "rule", u.ID, "account_id", u.AccountID, "cancelled", cancelled)
	s.signal()
	return nil
}

// RuleMarks returns the programmes between from and until on the channels of the rules the profile
// may see that belong to the series of a rule: the mark «Serie wird aufgenommen» of the guide
// (section 9.3), with the permission of the profile to delete the rule (canEdit, V-6 of section
// 13.4). Without the TV right there is none.
func (s *Service) RuleMarks(ctx context.Context, r *http.Request, session model.Session, from, until time.Time) ([]model.RecordingRuleMark, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if errors.Is(err, model.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := recordingq.New(s.db.Read).ListVisibleRecordingRules(ctx, recordingq.ListVisibleRecordingRulesParams{
		ProfileID: sc.profile, AccountID: sc.account, Away: sc.away, HiddenChannels: sc.hidden})
	if err != nil {
		return nil, fmt.Errorf("recording: rules: %w", err)
	}
	var out []model.RecordingRuleMark
	programmes := map[int64][]live.ChannelProgramme{}
	for _, row := range rows {
		u := row.RecordingRule
		if !u.ChannelID.Valid {
			continue
		}
		list, read := programmes[u.ChannelID.Int64]
		if !read {
			if list, err = s.live.ChannelProgrammes(ctx, u.ChannelID.Int64, from, until); err != nil {
				return nil, fmt.Errorf("recording: programmes: %w", err)
			}
			programmes[u.ChannelID.Int64] = list
		}
		for _, p := range list {
			if inSeries(u.SeriesID.String, u.Title, p.SeriesID, p.Title) {
				out = append(out, model.RecordingRuleMark{ChannelID: u.ChannelID.Int64, ProgrammeStart: p.Start, ID: u.PublicID,
					CanEdit: canEditRule(session, u.ProfileID)})
			}
		}
	}
	return out, nil
}

// canEditRule is the right to change or delete a series rule (section 9.2), at the rule and at its
// mark in the guide (V-6): the primary profile and the profile that created it.
func canEditRule(session model.Session, profile sql.NullInt64) bool {
	return session.IsPrimary() || (profile.Valid && profile.Int64 == session.Profile.ID)
}

// applyRules applies every rule of the running mode (after a programme load).
func (s *Service) applyRules(ctx context.Context) {
	rules, err := recordingq.New(s.db.Read).ListRecordingRules(ctx, flag(s.sandbox))
	if err != nil {
		s.log.WarnContext(ctx, "recording rules not read", "err", err)
		return
	}
	for _, u := range rules {
		if ctx.Err() != nil {
			return
		}
		if err := s.applyRule(ctx, u.ID); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "recording rule not applied", "rule", u.ID, "err", err)
		}
	}
}

// applyRule plans what the rule with the row id plans now (K32-T-32). The programmes are read
// first; then one write transaction reads the rule and the right of its account again (a rule deleted
// meanwhile plans nothing, and its id never comes back: AUTOINCREMENT), checks every programme and
// inserts, so the limit of 500 planned recordings and two applications at the same moment cannot
// plan an episode twice. A rule that plans nothing (it rests, its channel is gone or off, its account
// has no TV right) loses the hint «Grenze erreicht», which no longer holds.
func (s *Service) applyRule(ctx context.Context, id int64) error {
	if s.live == nil {
		return nil
	}
	u, err := recordingq.New(s.db.Read).GetRecordingRule(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recording: rule: %w", err)
	}
	// A rule of the other mode is never applied nor changed (K32-S-17, section 17.2).
	if (u.SandboxOrigin == 1) != s.sandbox {
		return nil
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	// A rule of sandbox mode rests after 48 hours (K32-S-23), one whose channel is gone or off plans
	// nothing (DVR-004).
	ch, ok := s.channel(u.ChannelID)
	plans := ok && ch.Enabled && !resting(u, now)
	var todo []live.ChannelProgramme
	if plans {
		list, err := s.live.ChannelProgrammes(ctx, u.ChannelID.Int64, now, now.Add(ruleHorizon))
		if err != nil {
			return fmt.Errorf("recording: programmes: %w", err)
		}
		for _, p := range list {
			if p.Title == "" || !p.Start.After(now) || !p.End.After(p.Start) || p.End.Add(Lag).Sub(p.Start.Add(-Lead)) > MaxWindow {
				continue
			}
			if inSeries(u.SeriesID.String, u.Title, p.SeriesID, p.Title) {
				todo = append(todo, p)
			}
		}
		slices.SortFunc(todo, func(a, b live.ChannelProgramme) int { return a.Start.Compare(b.Start) })
	}

	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	again, err := q.GetRecordingRule(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // deleted since it was read
	}
	if err != nil {
		return fmt.Errorf("recording: rule: %w", err)
	}
	right, err := q.GetRecordingAccountRight(ctx, again.AccountID)
	if err != nil {
		return fmt.Errorf("recording: account: %w", err)
	}
	// The rules of an account without the TV right rest (section 9.4); a rule whose channel changed
	// since it was read waits for the next application.
	if right != 1 || again.ChannelID != u.ChannelID {
		plans = false
	}
	planned, limited := 0, false
	if plans {
		planned, limited, err = s.planRule(ctx, q, again, ch, todo, now)
		if err != nil {
			return err
		}
	}
	if err := q.SetRecordingRuleLimit(ctx, recordingq.SetRecordingRuleLimitParams{LimitReached: flag(limited),
		Now: now.UnixMilli(), ID: u.ID}); err != nil {
		return fmt.Errorf("recording: rule limit: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("recording: commit: %w", err)
	}
	if planned > 0 {
		s.log.InfoContext(ctx, "recording rule applied", "rule", u.ID, "account_id", u.AccountID, "planned", planned)
		s.queueMatch(ctx)
		s.signal()
	}
	return nil
}

// planRule inserts, inside the transaction of applyRule, a recording for every programme of the
// rule that is not there yet. It returns how many it planned and whether it stopped at the limit of
// 500 planned recordings.
func (s *Service) planRule(ctx context.Context, q *recordingq.Queries, u recordingq.RecordingRule, ch live.RecordingChannel,
	todo []live.ChannelProgramme, now time.Time) (int, bool, error) {
	rows, err := q.ListRuleEpisodes(ctx, recordingq.ListRuleEpisodesParams{AccountID: u.AccountID, SandboxOrigin: u.SandboxOrigin})
	if err != nil {
		return 0, false, fmt.Errorf("recording: episodes: %w", err)
	}
	// The episodes the account has of the series (K32-T-35: on every channel) and those that are
	// planned, wait or run. A recording whose programme names no season and episode takes them from
	// its match with the metadata services (section 7.7, package 5a).
	ids := make([]int64, 0, len(rows))
	for _, e := range rows {
		ids = append(ids, e.ID)
	}
	matched, err := matchEpisodes(ctx, q, ids)
	if err != nil {
		return 0, false, err
	}
	var have []episode
	for _, e := range rows {
		if inSeries(u.SeriesID.String, u.Title, e.SeriesID.String, e.Title.String) {
			season, number := withMatchEpisode(e.Season, e.Episode, matched, e.ID)
			ep := episodeOf(e.EpisodeID.String, int(season.Int64), int(number.Int64), e.Title.String, e.Subtitle.String)
			ep.fromMatch = season != e.Season || number != e.Episode
			have = append(have, ep)
		}
	}
	planned := 0
	for _, p := range todo {
		start := sql.NullInt64{Int64: p.Start.UnixMilli(), Valid: true}
		n, err := q.FindRuleRecording(ctx, recordingq.FindRuleRecordingParams{RuleID: sql.NullInt64{Int64: u.ID, Valid: true}, ProgrammeStart: start})
		if err != nil {
			return 0, false, fmt.Errorf("recording: rule recording: %w", err)
		}
		if n > 0 {
			continue // this airing has its row: planned, kept or the marker «abgesagt»
		}
		_, err = q.FindProgrammeRecording(ctx, recordingq.FindProgrammeRecordingParams{AccountID: u.AccountID,
			SandboxOrigin: u.SandboxOrigin, ChannelID: u.ChannelID, ProgrammeStart: start})
		if err == nil {
			continue // the account records this programme already
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, false, fmt.Errorf("recording: %w", err)
		}
		ep := episodeOf(p.EpisodeID, p.Season, p.Episode, p.Title, p.Subtitle)
		if slices.ContainsFunc(have, func(h episode) bool { return sameRuleEpisode(ep, h) }) {
			continue
		}
		count, err := q.CountPlannedRecordings(ctx, u.AccountID)
		if err != nil {
			return 0, false, fmt.Errorf("recording: planned: %w", err)
		}
		if count >= MaxPlanned {
			return planned, true, nil // the next application plans what is left (section 7.6)
		}
		publicID, err := recstore.NewKey()
		if err != nil {
			return 0, false, err
		}
		ins := recordingq.InsertRecordingParams{PublicID: publicID, AccountID: u.AccountID, ProfileID: u.ProfileID,
			RuleID: sql.NullInt64{Int64: u.ID, Valid: true}, Kind: model.RecordingSeries, SandboxOrigin: u.SandboxOrigin,
			ChannelID: u.ChannelID, ChannelName: ch.Name, ChannelNumber: sql.NullInt64{Int64: int64(ch.Number), Valid: ch.Number > 0},
			HomeOnly: flag(ch.OnlyHome), AirStart: p.Start.UnixMilli(), AirEnd: p.End.UnixMilli(),
			WindowStart: p.Start.Add(-Lead).UnixMilli(), WindowEnd: p.End.Add(Lag).UnixMilli(),
			State: model.RecordingPlanned, Now: now.UnixMilli()}
		copyProgramme(&ins, p)
		ins.SeriesKey = sql.NullString{String: seriesKey(p.SeriesID, p.Title), Valid: true}
		if _, err := q.InsertRecording(ctx, ins); err != nil {
			return 0, false, fmt.Errorf("recording: insert: %w", err)
		}
		have = append(have, ep) // a second airing of the same episode is not planned
		planned++
	}
	return planned, false, nil
}
