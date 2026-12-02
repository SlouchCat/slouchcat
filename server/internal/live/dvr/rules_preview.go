package dvr

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The preview of a rule (stage 6, P3; LD-02, LD-03, LD-07; 08 2.5): what the rule would plan now
// (planRule, the same selection as livetv.dvr.expand), the airings it skips, the channels it found,
// whether episodes and reruns can be told, and the warnings K-1 «quota», «overlap» with the own
// appointments and «dst_gap». With a rule id the preview of a change of that own rule: the body is
// the rule after the change (interpretation Z-26: dropsOnKeepLast, how many recordings a smaller N
// deletes with the next run of livetv.dvr.retention).

// previewRule is RuleService.Preview.
func (s *Service) previewRule(ctx context.Context, session model.Session, ruleID string, c model.LiveRuleCreate) (model.LiveRulePreview, error) {
	if err := s.checkOwn(session); err != nil {
		return model.LiveRulePreview{}, err
	}
	var cur *ruleAccess
	if ruleID != "" {
		a, err := s.ownRule(ctx, session, ruleID)
		if err != nil {
			return model.LiveRulePreview{}, err
		}
		cur = &a
		if c.Kind == "" {
			c.Kind = a.row.Kind
		}
	}
	shape := c
	if cur != nil && shape.Kind == model.LiveRuleSeries && shape.ProgrammeRef == "" {
		shape.ProgrammeRef = "-" // a change keeps the programme of the rule (08 2.5)
	}
	if err := shape.Validate(); err != nil {
		return model.LiveRulePreview{}, err
	}
	if cur != nil && c.Kind != cur.row.Kind {
		return model.LiveRulePreview{}, (&model.ValidationError{}).Add("kind", "not_allowed")
	}
	now := s.o.Clock.Now()
	var (
		r   Rule
		err error
	)
	if cur == nil || c.ProgrammeRef != "" {
		r, err = s.draft(ctx, session, c, now)
	} else {
		r, err = s.ruleAfter(ctx, session, ruleOf(cur.row), updateOf(c))
	}
	if err != nil {
		return model.LiveRulePreview{}, err
	}
	if cur != nil {
		r.ID = cur.row.ID // the plan sees the rows and the memory of the rule
	}
	plan, err := s.planRule(ctx, s.read, r, now) // never with a write transaction: it reads the guide (review N-5)
	if err != nil {
		return model.LiveRulePreview{}, zoneProblem(err)
	}
	out := model.LiveRulePreview{Upcoming: []model.LiveRulePreviewItem{}, Skipped: s.skippedOf(ctx, plan.Skipped),
		Channels: []model.LiveRuleChannel{}, EpisodesDetectable: plan.EpisodesDetectable, FirstRunDetectable: plan.FirstRunDetectable,
		LimitReached: plan.LimitReached, Warnings: []model.LiveWarning{}}
	names := map[int64]string{}
	seen := map[int64]bool{}
	addChannel := func(id int64) {
		if id != 0 && !seen[id] {
			seen[id] = true
			out.Channels = append(out.Channels, model.LiveRuleChannel{ID: id, Name: s.channelName(ctx, names, id)})
		}
	}
	if r.Kind == RuleRecurring || !r.AllChannels {
		addChannel(r.ChannelID)
	}
	for _, sk := range plan.Skipped {
		addChannel(sk.Airing.ChannelID)
	}
	for _, ap := range plan.Upcoming {
		addChannel(ap.ChannelID)
		item := model.LiveRulePreviewItem{Start: ap.CoreStart, End: ap.CoreEnd, ChannelID: ap.ChannelID,
			ChannelName: s.channelName(ctx, names, ap.ChannelID), Title: r.Name}
		if a := ap.Airing; a != nil {
			item.Title, item.Subtitle, item.Episode = a.Title, a.Subtitle, episodeOf(a.Programme)
		}
		exp := s.expectedOf(ctx, r, ap)
		item.ExpectedBytes = &exp
		out.Upcoming = append(out.Upcoming, item)
	}
	slices.SortStableFunc(out.Channels, func(a, b model.LiveRuleChannel) int { return cmp.Compare(a.ID, b.ID) })
	if out.Warnings, err = s.ruleWarnings(ctx, session, r, plan); err != nil {
		return model.LiveRulePreview{}, err
	}
	if cur != nil && c.KeepLast != nil {
		n, err := s.read.DvqKeepLastCount(ctx, nstr(cur.row.ID))
		if err != nil {
			return model.LiveRulePreview{}, fmt.Errorf("count live recordings of a rule: %w", err)
		}
		drops := max(int(n)-*c.KeepLast, 0)
		out.DropsOnKeepLast = &drops
	}
	return out, nil
}

// updateOf is a create request of a change as the fields a change sends (08 2.5: the body of the
// preview of a change is the rule after it). The fields of the other kind are refused by Validate
// before.
func updateOf(c model.LiveRuleCreate) model.LiveRuleUpdate {
	u := model.LiveRuleUpdate{Weekdays: &c.Weekdays, WindowFrom: &c.WindowFrom, WindowTo: &c.WindowTo, FirstRunOnly: &c.FirstRunOnly,
		PreMinutes: c.PreMinutes, PostMinutes: c.PostMinutes, RetentionDays: c.RetentionDays, KeepLast: c.KeepLast}
	if c.Kind == model.LiveRuleSeries {
		u.AllChannels, u.MatchOnscreen, u.MatchSubtitle = &c.AllChannels, &c.MatchOnscreen, &c.MatchSubtitle
		return u
	}
	u.Name, u.ChannelID, u.StartLocal, u.DurationMinutes = &c.Name, &c.ChannelID, &c.StartLocal, &c.DurationMinutes
	return u
}

// expectedOf is the forecast of an appointment of r: its writing time at the stored bitrate of the
// channel (11 4.2).
func (s *Service) expectedOf(ctx context.Context, r Rule, ap RuleAppointment) int64 {
	var kbps int64
	if ch, err := s.read.DvpChannel(ctx, ap.ChannelID); err == nil {
		kbps = ch.BitrateKbps.Int64
	}
	return Expected(kbps, ap.CoreEnd.Sub(ap.CoreStart)+time.Duration(r.PreMinutes+r.PostMinutes)*time.Minute)
}

// ruleWarnings are the warnings of the preview (LD-07): dst_gap once when a recurring appointment
// moved out of the gap of the spring change (11 3.5), the quota K-1 once, and an overlap with each
// own appointment outside the rule. The appointments the rule has already are not checked again.
func (s *Service) ruleWarnings(ctx context.Context, session model.Session, r Rule, plan RulePlan) ([]model.LiveWarning, error) {
	out := []model.LiveWarning{}
	mine := map[string]bool{}
	keys := map[string]bool{}
	if r.ID != "" {
		rows, err := s.read.DvxRuleRows(ctx, nstr(r.ID))
		if err != nil {
			return nil, fmt.Errorf("list live recordings of a rule: %w", err)
		}
		for _, row := range rows {
			mine[row.ID] = true
			if row.RuleKey.Valid && living(row.State) {
				keys[row.RuleKey.String] = true
			}
		}
	}
	gap, quota := false, false
	overlap := map[string]bool{}
	for _, ap := range plan.Upcoming {
		if ap.DSTGap && !gap {
			gap = true
			out = append(out, model.LiveWarning{Kind: model.LiveWarnDSTGap, Severity: model.LiveWarnInfo})
		}
		if keys[ap.Key] {
			continue
		}
		ws, _, err := s.warnings(ctx, candidate{accountID: session.Account.ID, profileID: session.Profile.ID, channelID: ap.ChannelID,
			writeStart: ap.CoreStart.Add(-time.Duration(r.PreMinutes) * time.Minute),
			writeEnd:   ap.CoreEnd.Add(time.Duration(r.PostMinutes) * time.Minute), expected: s.expectedOf(ctx, r, ap)})
		if err != nil {
			return nil, err
		}
		for _, w := range ws {
			switch {
			case w.Kind == model.LiveWarnQuota && !quota:
				quota = true
				out = append(out, w)
			case (w.Kind == model.LiveWarnOverlap || w.Kind == model.LiveWarnDuplicate) && !mine[w.OtherRecordingID] &&
				!overlap[w.OtherRecordingID]:
				overlap[w.OtherRecordingID] = true
				out = append(out, model.LiveWarning{Kind: model.LiveWarnOverlap, Severity: model.LiveWarnInfo, OtherRecordingID: w.OtherRecordingID})
			}
		}
	}
	return out, nil
}
