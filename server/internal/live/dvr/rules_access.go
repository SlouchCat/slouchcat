package dvr

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The access of a profile to the rules (stage 6, P3; 07-datenmodell.md 4.3; 11-dvr.md 7; 12 SM-37;
// E-28-43 (B)): one query in liveq (DvqAccess) finds a rule of the profile or, for the primary
// profile, a rule of another profile of its account that has an age limit today; everything else is
// model.ErrNotFound, the same 404 as an unknown rule (RT-12: the right first, then the ownership).
// The own rules need the right «Aufnahmen». The primary profile reads the rules of such a profile
// only with its own «Live-TV» (A-12 is for recordings only) and never changes them: every action is
// false and every changing operation answers 404 like a foreign rule.

// ruleAccess is a rule the session may see.
type ruleAccess struct {
	row         liveq.LiveRecordingRule
	ownerName   string
	channelName string
	own         bool
}

// ruleFor finds the rule id for the session.
func (s *Service) ruleFor(ctx context.Context, session model.Session, id string) (ruleAccess, error) {
	if !session.HasProfile() || s.blocked(session.Account.ID, session.Profile.ID) {
		return ruleAccess{}, model.ErrNotFound
	}
	a, err := s.read.DvqAccess(ctx, liveq.DvqAccessParams{ID: id, ProfileID: session.Profile.ID, Primary: primaryOf(session),
		AccountID: session.Account.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return ruleAccess{}, model.ErrNotFound
	}
	if err != nil {
		return ruleAccess{}, fmt.Errorf("get live recording rule: %w", err)
	}
	out := ruleAccess{row: a.LiveRecordingRule, ownerName: a.OwnerName, channelName: a.ChannelName,
		own: a.LiveRecordingRule.ProfileID == session.Profile.ID}
	rights := session.LiveRights()
	if (out.own && !rights.Recordings) || (!out.own && !rights.TV) {
		return ruleAccess{}, model.ErrNotFound
	}
	return out, nil
}

// ownRule finds a rule the session may change: only its own (E-28-43 (B), AK-L-364).
func (s *Service) ownRule(ctx context.Context, session model.Session, id string) (ruleAccess, error) {
	a, err := s.ruleFor(ctx, session, id)
	if err != nil {
		return ruleAccess{}, err
	}
	if !a.own {
		return ruleAccess{}, model.ErrNotFound
	}
	return a, nil
}

func primaryOf(session model.Session) int64 {
	if session.IsPrimary() {
		return 1
	}
	return 0
}

// ruleTarget is the profile a list of rules reads: the own (0 or the own id, with «Aufnahmen») or,
// for the primary profile with its own «Live-TV», a profile of its account with an age limit today.
func (s *Service) ruleTarget(ctx context.Context, session model.Session, profileID int64) (int64, bool, error) {
	if !session.HasProfile() || s.blocked(session.Account.ID, session.Profile.ID) {
		return 0, false, model.ErrNotFound
	}
	if profileID == 0 || profileID == session.Profile.ID {
		if !session.LiveRights().Recordings {
			return 0, false, model.ErrNotFound
		}
		return session.Profile.ID, true, nil
	}
	if !session.IsPrimary() || !session.LiveRights().TV {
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

// rules is RuleService.Rules: one page of the rules of the own profile or, for the
// primary profile, of a profile with an age limit (read only).
func (s *Service) rules(ctx context.Context, session model.Session, q model.LiveRuleQuery) (model.LiveRulePage, error) {
	target, own, err := s.ruleTarget(ctx, session, q.ProfileID)
	if err != nil {
		return model.LiveRulePage{}, err
	}
	if err := q.Validate(); err != nil {
		return model.LiveRulePage{}, err
	}
	total, err := s.read.DvqCount(ctx, liveq.DvqCountParams{Target: target, ProfileID: session.Profile.ID, Primary: primaryOf(session),
		AccountID: session.Account.ID, Kind: q.Kind})
	if err != nil {
		return model.LiveRulePage{}, fmt.Errorf("count live recording rules: %w", err)
	}
	lim := int64(q.Limit)
	if lim <= 0 {
		lim = -1
	}
	rows, err := s.read.DvqList(ctx, liveq.DvqListParams{Target: target, ProfileID: session.Profile.ID, Primary: primaryOf(session),
		AccountID: session.Account.ID, Kind: q.Kind, Off: int64(q.Offset), Lim: lim})
	if err != nil {
		return model.LiveRulePage{}, fmt.Errorf("list live recording rules: %w", err)
	}
	out := model.LiveRulePage{Items: make([]model.LiveRule, 0, len(rows)), Total: int(total), Offset: q.Offset}
	for _, r := range rows {
		v, err := s.ruleView(ctx, session, ruleAccess{row: r.LiveRecordingRule, ownerName: r.OwnerName, channelName: r.ChannelName,
			own: own}, false)
		if err != nil {
			return model.LiveRulePage{}, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// rule is RuleService.Rule: a rule with its next appointments and the airings it skips.
func (s *Service) rule(ctx context.Context, session model.Session, ruleID string) (model.LiveRule, error) {
	a, err := s.ruleFor(ctx, session, ruleID)
	if err != nil {
		return model.LiveRule{}, err
	}
	return s.ruleView(ctx, session, a, true)
}

// ruleView maps a rule to what the session sees (rule 12: the actions are the server's): the plan of
// the rule now for the flags of LS-11, its numbers and its next appointment; with detail its
// appointments (at most MaxRuleScheduled) and the airings it skips.
func (s *Service) ruleView(ctx context.Context, session model.Session, a ruleAccess, detail bool) (model.LiveRule, error) {
	r := ruleOf(a.row)
	out := model.LiveRule{ID: r.ID, Kind: string(r.Kind), Name: r.Name, State: r.State, UpdatedAt: r.UpdatedAt, ChannelID: r.ChannelID,
		AllChannels: r.AllChannels, Weekdays: weekdaysOf(r.Weekdays), FirstRunOnly: r.FirstRunOnly, MatchOnscreen: r.MatchOnscreen,
		MatchSubtitle: r.MatchSubtitle, PreMinutes: r.PreMinutes, PostMinutes: r.PostMinutes, RetentionDays: r.RetentionDays,
		KeepLast: r.KeepLast, TZ: r.TZ}
	if r.ChannelID != 0 {
		out.ChannelName = a.channelName
	}
	if r.Kind == RuleRecurring {
		out.StartLocal, out.DurationMinutes = clockOf(r.StartMinute), r.DurationMinutes
	}
	if r.HasWindow {
		out.WindowFrom, out.WindowTo = clockOf(r.WindowFrom), clockOf(r.WindowTo)
	}
	if a.own {
		out.Actions = model.LiveRuleActions{Edit: true, Delete: true, ClearEpisodes: r.Kind == RuleSeries}
	} else {
		out.OwnedBy = &model.LiveRecordingOwner{ProfileID: r.ProfileID, ProfileName: a.ownerName}
	}
	plan, err := s.planRule(ctx, s.read, r, s.o.Clock.Now())
	if err != nil {
		// The flags of the rule wait for the guide; the rule itself is answered (11 2.1).
		s.o.Logger.WarnContext(ctx, "plan live recording rule", "rule_id", r.ID, "err", err)
		plan = RulePlan{}
	}
	out.EpisodesDetectable, out.FirstRunDetectable, out.LimitReached = plan.EpisodesDetectable, plan.FirstRunDetectable, plan.LimitReached
	c, err := s.read.DvqCounts(ctx, nstr(r.ID))
	if err != nil {
		return model.LiveRule{}, fmt.Errorf("count live recordings of a rule: %w", err)
	}
	out.Counts = model.LiveRuleCounts{Scheduled: int(c.Scheduled), Recordings: int(c.Recordings), Bytes: c.Bytes}
	lim := int64(1)
	if detail {
		lim = MaxRuleScheduled
	}
	rows, err := s.read.DvqUpcoming(ctx, liveq.DvqUpcomingParams{RuleID: nstr(r.ID), Lim: lim})
	if err != nil {
		return model.LiveRule{}, fmt.Errorf("list appointments of a rule: %w", err)
	}
	info := &ruleBrief{id: r.ID, kind: string(r.Kind), name: r.Name, keepLast: r.KeepLast}
	briefs := make([]model.LiveRecordingBrief, 0, len(rows))
	for _, row := range rows {
		b := briefOf(session, access{row: row, own: a.own, rule: info})
		if a.own && isAppointment(row.State) {
			b.Warnings = s.warningKinds(ctx, row)
		}
		briefs = append(briefs, b)
	}
	if len(briefs) > 0 {
		next := briefs[0]
		out.Next = &next
	}
	if detail {
		out.Upcoming = briefs
		out.Skipped = s.skippedOf(ctx, plan.Skipped)
	}
	return out, nil
}

// skippedOf maps the skipped airings of a plan, with the names of their channels.
func (s *Service) skippedOf(ctx context.Context, skips []RuleSkip) []model.LiveRuleSkipped {
	names := map[int64]string{}
	out := make([]model.LiveRuleSkipped, 0, len(skips))
	for _, sk := range skips {
		a := sk.Airing
		out = append(out, model.LiveRuleSkipped{Programme: programmeBriefOf(a.ChannelID, a.Programme), ChannelID: a.ChannelID,
			ChannelName: s.channelName(ctx, names, a.ChannelID), Episode: episodeOf(a.Programme), Reason: string(sk.Reason)})
	}
	return out
}

// channelName is the name of a channel as the recordings copy it, through a cache of one request.
func (s *Service) channelName(ctx context.Context, cache map[int64]string, id int64) string {
	if n, ok := cache[id]; ok {
		return n
	}
	n := ""
	if row, err := s.read.DvpChannel(ctx, id); err == nil {
		n = row.Name
	}
	cache[id] = n
	return n
}

// ruleBrief is what a recording shows of its rule (LS-09, LS-08): kind, name and «Behalte die
// letzten N».
type ruleBrief struct {
	id, kind, name string
	keepLast       int
}

// ruleInfo reads the rule of a row of kind rule, through a cache of one request (nil: none); nil
// for a row without a rule (the rule was ended).
func (s *Service) ruleInfo(ctx context.Context, cache map[string]*ruleBrief, row liveq.LiveRecording) *ruleBrief {
	if !row.RuleID.Valid {
		return nil
	}
	id := row.RuleID.String
	if b, ok := cache[id]; ok {
		return b
	}
	var out *ruleBrief
	if r, err := s.read.DvqRuleBrief(ctx, id); err == nil {
		out = &ruleBrief{id: id, kind: r.Kind, name: r.Name, keepLast: int(r.KeepLast.Int64)}
	} else if !errors.Is(err, sql.ErrNoRows) {
		s.o.Logger.WarnContext(ctx, "get live recording rule", "rule_id", id, "err", err)
	}
	if cache != nil {
		cache[id] = out
	}
	return out
}

// weekdaysOf are the bits of live_recording_rules.weekdays (bit 0 = Monday) as 1 = Monday to 7 =
// Sunday; nil for none.
func weekdaysOf(bits uint8) []int {
	var out []int
	for d := range 7 {
		if bits&(1<<d) != 0 {
			out = append(out, d+1)
		}
	}
	return out
}

// weekdayBits are the days 1 = Monday to 7 = Sunday as bits; 0 for none.
func weekdayBits(days []int) uint8 {
	var out uint8
	for _, d := range days {
		if d >= 1 && d <= 7 {
			out |= 1 << (d - 1)
		}
	}
	return out
}

// clockOf is a minute of the day as "HH:MM".
func clockOf(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// minuteOf is "HH:MM" as a minute of the day (the request is checked before).
func minuteOf(clock string) int {
	h, m, _ := strings.Cut(clock, ":")
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	return hh*60 + mm
}

// programmeBriefOf is a programme of the guide in a list, with its LiveProgrammeRef: channel, start
// in milliseconds and 8 hex digits of the SHA-256 of the normalised title (09 6.2, as package epg
// forms it).
func programmeBriefOf(channelID int64, p Programme) model.LiveProgrammeBrief {
	sum := sha256.Sum256([]byte(p.TitleNorm))
	ref := strconv.FormatInt(channelID, 10) + "-" + strconv.FormatInt(p.Start.UnixMilli(), 10) + "-" + hex.EncodeToString(sum[:4])
	return model.LiveProgrammeBrief{Ref: ref, Title: p.Title, Subtitle: p.Subtitle, Start: p.Start, Stop: p.Stop}
}

// episodeOf is the episode of a programme as the source names it (09 7.1, 7.2): «S2 F5» from
// xmltv_ns, which counts from zero, else the onscreen form as it comes; reliable for the levels A and
// B. nil when the source names nothing.
func episodeOf(p Programme) *model.LiveRuleEpisode {
	label := ""
	if ns, ok := nsMark(p.EpisodeNS); ok {
		parts := strings.Split(ns, ".")
		season, _ := strconv.Atoi(strings.SplitN(parts[0], "/", 2)[0])
		number, _ := strconv.Atoi(strings.SplitN(parts[1], "/", 2)[0])
		label = fmt.Sprintf("S%d F%d", season+1, number+1)
	} else if v := strings.TrimSpace(p.Onscreen); v != "" {
		label = v
	}
	ok := reliable(p)
	if label == "" && !ok {
		return nil
	}
	return &model.LiveRuleEpisode{Label: label, Reliable: ok}
}

// zoneName is the zone the server creates a rule in (11 3.5, interpretation Z-15).
func (s *Service) zoneName() string {
	return s.o.Location.String()
}
