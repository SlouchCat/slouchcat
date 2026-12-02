package dvr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The rules of the recordings (stage 6, P3; 08 2.5, 3.6; 11-dvr.md 2.1, 2.4, 2.5, 3.5; 07-datenmodell.md
// 3.9): create, change and end a rule, clear its memory. Every operation checks the right of the
// active profile first, then the ownership (ruleFor, ownRule), then the values
// (model.LiveRuleCreate.Validate, model.LiveRuleUpdate.Validate), then the programme or the channel
// (RT-12, 08 3.1). A series starts only from a chosen programme, never from a free text (AK-L-178).
// The appointments are planned in the request (expandRule, after the own transaction) and later by
// the job livetv.dvr.expand. Nothing here writes outside the database (rule 13): ending a rule with
// its recordings only sets them to deleting and queues livetv.dvr.purge.

// maxRuleName is the longest name of a rule (07 3.9).
const maxRuleName = model.MaxLiveRuleNameRunes

// MaxRulesPerProfile is the most rules a profile may have (security review M-3; the concept names no
// number, interpretation of the build session): a create above it is 422 too_many_rules.
const MaxRulesPerProfile = 100

// draft turns a valid create request into the rule it makes (ID empty): a series from its programme
// (the title, the channel unless all channels, the source of the episode marks), a recurring rule
// from its channel; the zone of the server always (interpretation Z-15); pre- and post-roll without
// a value from the administration for a series and 0 for a recurring rule (Z-9).
func (s *Service) draft(ctx context.Context, session model.Session, c model.LiveRuleCreate, now time.Time) (Rule, error) {
	r := Rule{Kind: RuleKind(c.Kind), ProfileID: session.Profile.ID, AccountID: session.Account.ID, Weekdays: weekdayBits(c.Weekdays),
		TZ: s.zoneName(), State: RuleActive, CreatedAt: now, UpdatedAt: now}
	if c.RetentionDays != nil {
		r.RetentionDays = *c.RetentionDays
	}
	if c.KeepLast != nil {
		r.KeepLast = *c.KeepLast
	}
	pre, post := 0, 0
	switch r.Kind {
	case RuleSeries:
		if s.o.Programmes == nil {
			return Rule{}, model.ErrLiveNoEPG
		}
		t, err := s.o.Programmes.Target(ctx, session, c.ProgrammeRef)
		if err != nil {
			return Rule{}, err
		}
		end := t.Stop
		if end.IsZero() {
			end = t.Start
		}
		if !end.After(now) {
			return Rule{}, model.ErrLiveProgrammePast
		}
		if t.TitleNorm == "" {
			return Rule{}, (&model.ValidationError{}).Add("programmeRef", "invalid_value")
		}
		cfg, err := s.config(ctx)
		if err != nil {
			return Rule{}, err
		}
		pre, post = cfg.pre, cfg.post
		r.Name, r.TitleNorm, r.EPGSourceID, r.OriginProgStart = truncRunes(t.Title, maxRuleName), t.TitleNorm, t.EPGSourceID, t.Start
		r.AllChannels, r.MatchOnscreen, r.MatchSubtitle, r.FirstRunOnly = c.AllChannels, c.MatchOnscreen, c.MatchSubtitle, c.FirstRunOnly
		if !c.AllChannels {
			r.ChannelID = t.ChannelID
		}
		if c.WindowFrom != "" {
			r.HasWindow, r.WindowFrom, r.WindowTo = true, minuteOf(c.WindowFrom), minuteOf(c.WindowTo)
		}
	case RuleRecurring:
		ch, err := s.channelInfo(ctx, session, c.ChannelID)
		if err != nil {
			return Rule{}, err
		}
		r.ChannelID, r.Name, r.StartMinute, r.DurationMinutes = ch.ID, strings.TrimSpace(c.Name), minuteOf(c.StartLocal), c.DurationMinutes
	}
	if c.PreMinutes != nil {
		pre = *c.PreMinutes
	}
	if c.PostMinutes != nil {
		post = *c.PostMinutes
	}
	r.PreMinutes, r.PostMinutes = pre, post
	return r, nil
}

// truncRunes cuts v to n runes.
func truncRunes(v string, n int) string {
	if rs := []rune(v); len(rs) > n {
		return string(rs[:n])
	}
	return v
}

// sameRule finds another rule of the profile that r would equal (RD-10: the same series, title and
// channel or all channels; the same recurring time, 07 3.9 live_recording_rules_once, _recurring_once).
func (s *Service) sameRule(ctx context.Context, q *liveq.Queries, r Rule) (string, bool, error) {
	var (
		id  string
		err error
	)
	if r.Kind == RuleSeries {
		id, err = q.DvqSameSeries(ctx, liveq.DvqSameSeriesParams{ProfileID: r.ProfileID, TitleNorm: nstr(r.TitleNorm),
			ChannelKey: r.ChannelID, NotID: r.ID})
	} else {
		id, err = q.DvqSameRecurring(ctx, liveq.DvqSameRecurringParams{ProfileID: r.ProfileID, ChannelID: nint(r.ChannelID),
			Weekdays: nint(int64(r.Weekdays)), StartMinute: nint(int64(r.StartMinute)), DurationMinutes: nint(int64(r.DurationMinutes)),
			NotID: r.ID})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find live recording rule: %w", err)
	}
	return id, true, nil
}

// ruleColumns are the nullable columns of a rule.
type ruleColumns struct {
	channel, weekdays, start, duration, from, to, retention, keepLast sql.NullInt64
}

func columnsOf(r Rule) ruleColumns {
	var c ruleColumns
	if !r.AllChannels && r.ChannelID != 0 {
		c.channel = nint(r.ChannelID)
	}
	if r.Weekdays != 0 {
		c.weekdays = nint(int64(r.Weekdays))
	}
	if r.Kind == RuleRecurring {
		c.start, c.duration = nint(int64(r.StartMinute)), nint(int64(r.DurationMinutes))
	}
	if r.HasWindow {
		c.from, c.to = nint(int64(r.WindowFrom)), nint(int64(r.WindowTo))
	}
	if r.RetentionDays > 0 {
		c.retention = nint(int64(r.RetentionDays))
	}
	if r.KeepLast > 0 {
		c.keepLast = nint(int64(r.KeepLast))
	}
	return c
}

func flag(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// createRule is RuleService.Create: the rule and its appointments; the same rule answers the
// existing one (RD-10, Created false).
func (s *Service) createRule(ctx context.Context, session model.Session, c model.LiveRuleCreate) (model.LiveRuleCreated, error) {
	if err := s.checkOwn(session); err != nil {
		return model.LiveRuleCreated{}, err
	}
	if err := c.Validate(); err != nil {
		return model.LiveRuleCreated{}, err
	}
	now := s.o.Clock.Now()
	r, err := s.draft(ctx, session, c, now)
	if err != nil {
		return model.LiveRuleCreated{}, err
	}
	if _, err := s.location(r); err != nil {
		return model.LiveRuleCreated{}, zoneProblem(err)
	}
	if n, err := s.read.DvqProfileRules(ctx, r.ProfileID); err != nil {
		return model.LiveRuleCreated{}, fmt.Errorf("count live recording rules: %w", err)
	} else if n >= MaxRulesPerProfile {
		if id, ok, err := s.sameRule(ctx, s.read, r); err != nil {
			return model.LiveRuleCreated{}, err
		} else if ok { // the same rule again stays idempotent (RD-10)
			return s.ruleCreated(ctx, session, id, false)
		}
		return model.LiveRuleCreated{}, (&model.ValidationError{}).Add("kind", "too_many_rules")
	}
	r.ID = newID(now)
	col := columnsOf(r)
	arg := liveq.DvqInsertParams{ID: r.ID, Kind: string(r.Kind), ProfileID: r.ProfileID, AccountID: r.AccountID, ChannelID: col.channel,
		AllChannels: flag(r.AllChannels), Name: r.Name, MatchOnscreen: flag(r.MatchOnscreen), MatchSubtitle: flag(r.MatchSubtitle),
		Weekdays: col.weekdays, StartMinute: col.start, DurationMinutes: col.duration, Tz: nstr(r.TZ), WindowFromMinute: col.from,
		WindowToMinute: col.to, FirstRunOnly: flag(r.FirstRunOnly), PreMinutes: int64(r.PreMinutes), PostMinutes: int64(r.PostMinutes),
		RetentionDays: col.retention, KeepLast: col.keepLast, Now: now.UnixMilli()}
	if r.Kind == RuleSeries {
		arg.TitleNorm, arg.OriginProgStart = nstr(r.TitleNorm), ntime(r.OriginProgStart)
		if r.EPGSourceID != 0 {
			arg.EpgSourceID = nint(r.EPGSourceID)
		}
	}
	if err := s.write.DvqInsert(ctx, arg); err != nil {
		// The same rule exists (live_recording_rules_once, _recurring_once): it is the answer.
		r.ID = ""
		if id, ok, serr := s.sameRule(ctx, s.read, r); serr == nil && ok {
			return s.ruleCreated(ctx, session, id, false)
		}
		return model.LiveRuleCreated{}, fmt.Errorf("insert live recording rule: %w", err)
	}
	s.o.Logger.InfoContext(ctx, "live recording rule created", "rule_id", r.ID, "kind", string(r.Kind))
	s.planNow(ctx, r.ID)
	return s.ruleCreated(ctx, session, r.ID, true)
}

// planNow plans the appointments of a rule in its request (11 2.1: the list is right at once); a
// failure is left to the next run of livetv.dvr.expand.
func (s *Service) planNow(ctx context.Context, ruleID string) {
	if err := s.expandRule(ctx, ruleID); err != nil {
		s.o.Logger.WarnContext(ctx, "expand live recording rule", "rule_id", ruleID, "err", err)
	}
}

func (s *Service) ruleCreated(ctx context.Context, session model.Session, id string, isNew bool) (model.LiveRuleCreated, error) {
	a, err := s.ruleFor(ctx, session, id)
	if err != nil {
		return model.LiveRuleCreated{}, err
	}
	v, err := s.ruleView(ctx, session, a, true, nil)
	if err != nil {
		return model.LiveRuleCreated{}, err
	}
	return model.LiveRuleCreated{Rule: v, Created: isNew}, nil
}

// ruleAfter is the rule r after the change u of the session (Z-10). A series on all channels has no
// channel of its own (07 3.9), so it cannot go back to one channel: 422 (interpretation of the build
// session).
func (s *Service) ruleAfter(ctx context.Context, session model.Session, r Rule, u model.LiveRuleUpdate) (Rule, error) {
	if u.Name != nil {
		r.Name = strings.TrimSpace(*u.Name)
	}
	if u.AllChannels != nil && r.Kind == RuleSeries {
		switch {
		case *u.AllChannels:
			r.AllChannels, r.ChannelID = true, 0
		case r.AllChannels:
			return Rule{}, (&model.ValidationError{}).Add("allChannels", "not_allowed")
		}
	}
	if u.ChannelID != nil && *u.ChannelID != r.ChannelID {
		ch, err := s.channelInfo(ctx, session, *u.ChannelID)
		if err != nil {
			return Rule{}, err
		}
		r.ChannelID = ch.ID
	}
	if u.Weekdays != nil {
		r.Weekdays = weekdayBits(*u.Weekdays)
	}
	if u.StartLocal != nil {
		r.StartMinute = minuteOf(*u.StartLocal)
	}
	if u.DurationMinutes != nil {
		r.DurationMinutes = *u.DurationMinutes
	}
	if u.WindowFrom != nil || u.WindowTo != nil {
		from, to := "", ""
		if u.WindowFrom != nil {
			from = *u.WindowFrom
		}
		if u.WindowTo != nil {
			to = *u.WindowTo
		}
		r.HasWindow = from != ""
		if r.HasWindow {
			r.WindowFrom, r.WindowTo = minuteOf(from), minuteOf(to)
		}
	}
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&r.FirstRunOnly, u.FirstRunOnly)
	set(&r.MatchOnscreen, u.MatchOnscreen)
	set(&r.MatchSubtitle, u.MatchSubtitle)
	setInt := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	setInt(&r.PreMinutes, u.PreMinutes)
	setInt(&r.PostMinutes, u.PostMinutes)
	setInt(&r.RetentionDays, u.RetentionDays)
	setInt(&r.KeepLast, u.KeepLast)
	return r, nil
}

// errRuleStale: the rule changed between reading it and writing the change.
var errRuleStale = errors.New("dvr: rule changed")

// updateRule is RuleService.Update: only the own rule; the change reaches the appointments that
// are still scheduled (Z-10): those that no longer fit go, new ones come, a series' changed pre- and
// post-roll reaches its scheduled appointments before their pre-roll. The retention days of an
// appointment stay the ones copied when it was created; «Behalte die letzten N» counts for all.
func (s *Service) updateRule(ctx context.Context, session model.Session, ruleID string, u model.LiveRuleUpdate) (model.LiveRule, error) {
	a, err := s.ownRule(ctx, session, ruleID)
	if err != nil {
		return model.LiveRule{}, err
	}
	if err := u.Validate(a.row.Kind); err != nil {
		return model.LiveRule{}, err
	}
	cur := ruleOf(a.row)
	if u.UpdatedAt != nil && !u.UpdatedAt.Equal(cur.UpdatedAt) {
		return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRecordingChanged, UpdatedAt: cur.UpdatedAt}
	}
	r, err := s.ruleAfter(ctx, session, cur, u)
	if err != nil {
		return model.LiveRule{}, err
	}
	if _, err := s.location(r); err != nil {
		return model.LiveRule{}, zoneProblem(err)
	}
	if other, ok, err := s.sameRule(ctx, s.read, r); err != nil {
		return model.LiveRule{}, err
	} else if ok {
		return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRuleExists, RuleID: other}
	}
	now := s.o.Clock.Now()
	stamp := max(now.UnixMilli(), a.row.UpdatedAt+1) // a run of expand that read the rule before sees the change (M-6)
	col := columnsOf(r)
	var rolled []string
	err = s.tx(ctx, func(q *liveq.Queries) error {
		n, err := q.DvqUpdate(ctx, liveq.DvqUpdateParams{Name: r.Name, ChannelID: col.channel, AllChannels: flag(r.AllChannels),
			MatchOnscreen: flag(r.MatchOnscreen), MatchSubtitle: flag(r.MatchSubtitle), Weekdays: col.weekdays, StartMinute: col.start,
			DurationMinutes: col.duration, WindowFromMinute: col.from, WindowToMinute: col.to, FirstRunOnly: flag(r.FirstRunOnly),
			PreMinutes: int64(r.PreMinutes), PostMinutes: int64(r.PostMinutes), RetentionDays: col.retention, KeepLast: col.keepLast,
			Now: stamp, ID: r.ID, Was: a.row.UpdatedAt})
		if err != nil {
			return err
		}
		if n == 0 {
			return errRuleStale
		}
		// the scheduled appointments that still carry the old values take the new ones (review N-1)
		rolled, err = s.rollRule(ctx, q, cur, r, now)
		return err
	})
	switch {
	case errors.Is(err, errRuleStale):
		at := cur.UpdatedAt
		if row, gerr := s.read.DvxRule(ctx, r.ID); gerr == nil {
			at = ms(row.UpdatedAt)
		} else if errors.Is(gerr, sql.ErrNoRows) {
			return model.LiveRule{}, model.ErrNotFound
		}
		return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRecordingChanged, UpdatedAt: at}
	case err != nil:
		if other, ok, serr := s.sameRule(ctx, s.read, r); serr == nil && ok { // a concurrent change made it equal
			return model.LiveRule{}, &model.LiveRuleConflictError{Reason: model.LiveConflictRuleExists, RuleID: other}
		}
		return model.LiveRule{}, fmt.Errorf("update live recording rule: %w", err)
	}
	for _, id := range rolled {
		if err := s.Replan(ctx, id); err != nil {
			s.o.Logger.WarnContext(ctx, "plan live recording", "recording_id", id, "err", err)
		}
	}
	s.planNow(ctx, r.ID)
	s.planSameTitle(ctx, r)
	a, err = s.ownRule(ctx, session, r.ID)
	if err != nil {
		return model.LiveRule{}, err
	}
	return s.ruleView(ctx, session, a, true, nil)
}

// deleteRule is RuleService.Delete (LD-06, interpretation Z-8): the appointments that have not
// begun and the left-out ones go; a waiting or running recording ends as planned. keep leaves the
// recordings with their retention and without rule («Behalte die letzten N» ends); deleteRecordings
// sets the ended ones to deleting, their files follow with livetv.dvr.purge (never here, rule 13).
func (s *Service) deleteRule(ctx context.Context, session model.Session, ruleID string, deleteRecordings bool) error {
	a, err := s.ownRule(ctx, session, ruleID)
	if err != nil {
		return err
	}
	now := s.o.Clock.Now()
	var gone, deleted []string
	err = s.tx(ctx, func(q *liveq.Queries) error {
		var err error
		if gone, err = q.DvqEndAppointments(ctx, nstr(a.row.ID)); err != nil {
			return err
		}
		if deleteRecordings {
			ids, err := q.DvqEndedRecordings(ctx, nstr(a.row.ID))
			if err != nil {
				return err
			}
			for _, id := range ids {
				n, err := q.DvpMarkDeleting(ctx, liveq.DvpMarkDeletingParams{Now: now.UnixMilli(), ID: id})
				if err != nil {
					return err
				}
				if n > 0 {
					deleted = append(deleted, id)
				}
			}
		}
		_, err = q.DvqDelete(ctx, a.row.ID)
		return err
	})
	if err != nil {
		return fmt.Errorf("end live recording rule: %w", err)
	}
	s.o.Logger.InfoContext(ctx, "live recording rule ended", "rule_id", a.row.ID, "appointments", len(gone), "deleted", len(deleted))
	for _, id := range gone {
		s.forget(id)
	}
	for _, id := range deleted {
		if s.o.EndPlayback != nil {
			s.o.EndPlayback(id)
		}
	}
	if len(deleted) > 0 {
		s.enqueuePurge(ctx)
	}
	s.planSameTitle(ctx, ruleOf(a.row))
	return nil
}

// planSameTitle plans the other active series of the profile with the title of r anew, after the
// change or the end of r (review N-3): two equal series plan each episode once, so what r held goes
// to them now and not only with the daily run. It runs after the commit, outside s.mu.
func (s *Service) planSameTitle(ctx context.Context, r Rule) {
	if r.Kind != RuleSeries {
		return
	}
	ids, err := s.read.DvqSameTitle(ctx, liveq.DvqSameTitleParams{ProfileID: r.ProfileID, TitleNorm: nstr(r.TitleNorm), NotID: r.ID})
	if err != nil {
		s.o.Logger.WarnContext(ctx, "list live recording rules of a title", "rule_id", r.ID, "err", err)
		return
	}
	for _, id := range ids {
		s.planNow(ctx, id)
	}
}

// zoneProblem answers a zone that cannot be loaded (errUnknownZone: the zone of the server is not a
// name of the zone database, or the zone of the rule is gone) as 422 for the field tz of the rule,
// never as a server error (review N-5): such a rule would plan nothing.
func zoneProblem(err error) error {
	if errors.Is(err, errUnknownZone) {
		return (&model.ValidationError{}).Add("tz", "invalid_value")
	}
	return err
}

// clearEpisodes is RuleService.ClearEpisodes: the series forgets the episodes it recorded (11
// 2.4, «Gedächtnis leeren») and plans them again where they air. An ended recording of the rule
// that keeps its key (ns:, ext:) still holds that episode: its key is unique within the rule
// (live_recordings_rule_key), so the episode comes again only once that recording is deleted.
func (s *Service) clearEpisodes(ctx context.Context, session model.Session, ruleID string) error {
	a, err := s.ownRule(ctx, session, ruleID)
	if err != nil {
		return err
	}
	if err := s.write.DvqClearEpisodes(ctx, a.row.ID); err != nil {
		return fmt.Errorf("clear live rule episodes: %w", err)
	}
	s.planNow(ctx, a.row.ID)
	return nil
}
