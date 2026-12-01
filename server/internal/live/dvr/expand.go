package dvr

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The appointments of the rules (stage 6, P4; 11-dvr.md 2.1, 2.4, 3.5; plan of stage 6 U-5). A run
// plans each rule in one write transaction that reads the rule anew (M-6): idempotent (the same key
// is the same appointment, RD-09), only rows in the state scheduled whose pre-roll has not begun are
// written (11 2.1, RD-15), and an appointment is never moved (Z-5). The series are in
// expand_series.go, the recurring rules in expand_recurring.go.

// expandTries is how often a run plans a rule that changes under it anew before it leaves it to the
// next run (the change itself plans the rule in its request).
const expandTries = 3

// errRuleChanged: the rule changed between reading it and writing its plan (M-6).
var errRuleChanged = errors.New("dvr: rule changed during expand")

// Expand is the job livetv.dvr.expand (key dvr-expand): the appointments of every active rule, and
// the appointments the profile left out whose time is over go (07 9, W-17). It runs after livetv.epg.reconcile,
// daily, and never at the same time as reconcile: each rule writes under rulesMu (Z-24), which the
// run takes and gives back per rule, so a reconcile run or a request goes between two rules (review
// M-3 of the security review). A rule that fails is logged; the others are planned.
func (s *Service) Expand(ctx context.Context) error {
	s.rulesMu.Lock()
	_, err := s.write.DvxDropCancelled(ctx, liveq.DvxDropCancelledParams{Now: nint(s.o.Clock.Now().UnixMilli())})
	s.rulesMu.Unlock()
	if err != nil {
		return fmt.Errorf("drop cancelled live recordings of rules: %w", err)
	}
	ids, err := s.read.DvxActiveRules(ctx)
	if err != nil {
		return fmt.Errorf("list live recording rules: %w", err)
	}
	return s.expandAll(ctx, ids)
}

// ExpandProfile plans the active rules of the profile again (the right «Aufnahmen» came back, 11
// 2.1).
func (s *Service) ExpandProfile(ctx context.Context, accountID, profileID int64) error {
	ids, err := s.read.DvxProfileRules(ctx, liveq.DvxProfileRulesParams{ProfileID: profileID, AccountID: accountID})
	if err != nil {
		return fmt.Errorf("list live recording rules of a profile: %w", err)
	}
	return s.expandAll(ctx, ids)
}

// ExpandChannel plans the rules that may use the channel again (the channel is visible again: enabled
// again or found again, 11 2.1, catalog.OnChannelChange): its own and the series on all channels.
func (s *Service) ExpandChannel(ctx context.Context, channelID int64) error {
	ids, err := s.read.DvxChannelRules(ctx, nint(channelID))
	if err != nil {
		return fmt.Errorf("list live recording rules of a channel: %w", err)
	}
	return s.expandAll(ctx, ids)
}

// expandRule writes the plan of the rule in one write transaction that reads updated_at and state
// of the rule anew (M-6): new appointments, the scheduled ones that no longer fit removed, every
// write only WHERE state = 'scheduled'. The service calls it in the request that creates or changes
// a rule, after its own transaction; it takes rulesMu itself, so the caller must not hold it.
func (s *Service) expandRule(ctx context.Context, ruleID string) error {
	return s.expandOne(ctx, ruleID, nil)
}

// expandAll plans the rules of ids one after the other. Which channels mark reruns is asked once per
// run (security review N-3).
func (s *Service) expandAll(ctx context.Context, ids []string) error {
	reruns := map[int64]bool{}
	var errs []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.expandOne(ctx, id, reruns); err != nil {
			s.o.Logger.WarnContext(ctx, "expand live recording rule", "rule_id", id, "err", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// expandOne plans one rule. The programme guide is read outside the transaction and without
// rulesMu; the transaction runs under rulesMu (rulesMu, then the transaction, then s.mu), reads the
// rule again and drops the run when it changed or ended (M-6).
func (s *Service) expandOne(ctx context.Context, ruleID string, reruns map[int64]bool) error {
	for range expandTries {
		row, err := s.read.DvxRule(ctx, ruleID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // the rule ended
		}
		if err != nil {
			return fmt.Errorf("get live recording rule: %w", err)
		}
		r := ruleOf(row)
		if r.State != RuleActive || s.blocked(r.AccountID, r.ProfileID) || (r.Kind == RuleSeries && s.o.Series == nil) {
			return nil
		}
		now := s.o.Clock.Now()
		in, err := s.ruleInput(ctx, s.read, r, now, reruns)
		if errors.Is(err, errUnknownZone) {
			s.o.Logger.WarnContext(ctx, "live recording rule not planned: zone unknown", "rule_id", ruleID, "tz", r.TZ)
			return nil
		}
		if err != nil {
			return err
		}
		var w ruleWrites
		s.rulesMu.Lock()
		err = s.tx(ctx, func(q *liveq.Queries) error {
			cur, err := q.DvxRule(ctx, ruleID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("get live recording rule: %w", err)
			}
			if cur.UpdatedAt != row.UpdatedAt || cur.State != row.State {
				return errRuleChanged
			}
			// Only with the effective right «Aufnahmen» of profile and account, read here: a right
			// revoked while the run read the guide writes nothing (security review N-1; the rule rests
			// once P5 marks it).
			right, err := q.DvxRight(ctx, liveq.DvxRightParams{ProfileID: r.ProfileID, AccountID: r.AccountID})
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("get right of a live recording rule: %w", err)
			}
			if !model.LiveRecordOf(right.AccountTv == 1, right.ProfileTv == 1, right.AccountRecord == 1, right.ProfileRecord == 1) {
				return nil
			}
			// the left-out appointments whose time is over go first: their keys bar nothing then
			if _, err := q.DvxDropCancelled(ctx, liveq.DvxDropCancelledParams{Now: nint(now.UnixMilli()), RuleID: ruleID}); err != nil {
				return fmt.Errorf("drop cancelled live recordings of rules: %w", err)
			}
			_, w, err = s.selectPlan(ctx, q, r, in, now)
			if err != nil {
				return err
			}
			return s.writePlan(ctx, q, r, &w, now)
		})
		s.rulesMu.Unlock()
		if errors.Is(err, errRuleChanged) {
			continue
		}
		if err != nil {
			return err
		}
		s.afterPlan(ctx, w)
		return nil
	}
	s.o.Logger.InfoContext(ctx, "live recording rule changed during expand", "rule_id", ruleID)
	return nil
}

// planRule computes what r plans at now without writing, reading the memory and the appointments of
// the rule through q: expandRule writes it, the preview (LD-02, LD-03) shows it. r may be a rule that
// is not stored yet (ID "").
func (s *Service) planRule(ctx context.Context, q *liveq.Queries, r Rule, now time.Time) (RulePlan, error) {
	if r.Kind == RuleSeries && s.o.Series == nil {
		return RulePlan{}, nil
	}
	in, err := s.ruleInput(ctx, q, r, now, nil)
	if err != nil {
		return RulePlan{}, err
	}
	p, _, err := s.selectPlan(ctx, q, r, in, now)
	return p, err
}

// ruleOf is the row r as the service sees it.
func ruleOf(r liveq.LiveRecordingRule) Rule {
	var weekdays uint8 // 1 to 127 by the CHECK of the table
	if v := r.Weekdays.Int64; v > 0 && v < 128 {
		weekdays = uint8(v)
	}
	return Rule{ID: r.ID, Kind: RuleKind(r.Kind), ProfileID: r.ProfileID, AccountID: r.AccountID, ChannelID: r.ChannelID.Int64,
		AllChannels: r.AllChannels == 1, Name: r.Name, TitleNorm: r.TitleNorm.String, EPGSourceID: r.EpgSourceID.Int64,
		OriginProgStart: nms(r.OriginProgStart), MatchOnscreen: r.MatchOnscreen == 1, MatchSubtitle: r.MatchSubtitle == 1,
		Weekdays: weekdays, StartMinute: int(r.StartMinute.Int64), DurationMinutes: int(r.DurationMinutes.Int64),
		TZ: r.Tz.String, HasWindow: r.WindowFromMinute.Valid, WindowFrom: int(r.WindowFromMinute.Int64),
		WindowTo: int(r.WindowToMinute.Int64), FirstRunOnly: r.FirstRunOnly == 1, PreMinutes: int(r.PreMinutes),
		PostMinutes: int(r.PostMinutes), RetentionDays: int(r.RetentionDays.Int64), KeepLast: int(r.KeepLast.Int64), State: r.State,
		CreatedAt: ms(r.CreatedAt), UpdatedAt: ms(r.UpdatedAt)}
}

// errUnknownZone: the zone of a rule cannot be loaded; the rule plans nothing rather than count its
// weekdays and times in another zone (review M-6).
var errUnknownZone = errors.New("dvr: zone of the rule unknown")

// location is the zone of a rule (11 3.5, Z-15), the zone of the server for a rule without one, and
// errUnknownZone for a zone that cannot be loaded.
func (s *Service) location(r Rule) (*time.Location, error) {
	if r.TZ == "" {
		return s.o.Location, nil
	}
	l, err := time.LoadLocation(r.TZ)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnknownZone, err)
	}
	return l, nil
}

// ruleIn is what a plan needs from outside the rows of the rule: the visible channels, the zone and,
// for a series, the airings of its title and the channels that mark reruns.
type ruleIn struct {
	loc      *time.Location
	channels map[int64]chanInfo // the visible channels
	airings  []SeriesAiring
	reruns   map[int64]bool
	// covered tells, for the scheduled appointments of a stored series on visible channels, whether
	// the programme data of the channel reach past their programme (misfit). It is read with the
	// guide, before the transaction of expand.
	covered map[progAt]bool
}

// seriesHorizon bounds the airings a series reads: it plans as far as the programme data go (11
// 2.1, Z-16), which hold far fewer days.
const seriesHorizon = 60 * 24 * time.Hour

// ruleInput reads the input of a plan; for a series the guide is asked outside any transaction.
// reruns, when not nil, keeps which channels mark reruns over the rules of one run: the guide is
// asked once per channel and run (security review N-3, without a new index in epg.db, X-4).
func (s *Service) ruleInput(ctx context.Context, q *liveq.Queries, r Rule, now time.Time, reruns map[int64]bool) (ruleIn, error) {
	loc, err := s.location(r)
	if err != nil {
		return ruleIn{}, err
	}
	in := ruleIn{loc: loc, channels: map[int64]chanInfo{}}
	rows, err := q.DvxChannels(ctx)
	if err != nil {
		return ruleIn{}, fmt.Errorf("list live channels: %w", err)
	}
	for _, c := range rows {
		in.channels[c.ID] = chanInfo{ID: c.ID, Name: c.Name, Number: int(c.Number.Int64), BitrateKbps: c.BitrateKbps.Int64}
	}
	if r.Kind != RuleSeries {
		return in, nil
	}
	ids := seriesChannels(r, in.channels)
	if len(ids) == 0 {
		return in, nil
	}
	from := now
	if o := r.OriginProgStart; !o.IsZero() && o.Before(from) && now.Sub(o) < 24*time.Hour {
		from = o // the programme the series starts from may run already (EpisodesDetectable)
	}
	if in.airings, err = s.o.Series.Airings(ctx, r.TitleNorm, ids, from, now.Add(seriesHorizon)); err != nil {
		return ruleIn{}, fmt.Errorf("live series airings: %w", err)
	}
	if in.reruns, err = s.marksReruns(ctx, ids, reruns); err != nil {
		return ruleIn{}, fmt.Errorf("live series reruns: %w", err)
	}
	if r.ID == "" || s.o.Programmes == nil {
		return in, nil
	}
	appts, err := q.DvxRuleRows(ctx, nstr(r.ID))
	if err != nil {
		return ruleIn{}, fmt.Errorf("list live recordings of a rule: %w", err)
	}
	in.covered = map[progAt]bool{}
	for _, row := range appts {
		k := progAt{row.ChannelID.Int64, row.ProgStartUtc.Int64}
		if _, visible := in.channels[k.channel]; row.State != StateScheduled || !row.ProgStartUtc.Valid || !visible {
			continue
		}
		if _, done := in.covered[k]; !done {
			in.covered[k] = s.dataBeyond(ctx, k.channel, ms(k.start))
		}
	}
	return in, nil
}

// marksReruns answers which of the channels ids mark reruns, through the cache of a run when there
// is one: only the channels it does not know yet are asked.
func (s *Service) marksReruns(ctx context.Context, ids []int64, cache map[int64]bool) (map[int64]bool, error) {
	if cache == nil {
		return s.o.Series.MarksReruns(ctx, ids)
	}
	var missing []int64
	for _, id := range ids {
		if _, ok := cache[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		got, err := s.o.Series.MarksReruns(ctx, missing)
		if err != nil {
			return nil, err
		}
		for _, id := range missing {
			cache[id] = got[id]
		}
	}
	out := map[int64]bool{}
	for _, id := range ids {
		if cache[id] {
			out[id] = true
		}
	}
	return out, nil
}

// seriesChannels are the channels a series plans new appointments on: its channel or every visible
// one, by id.
func seriesChannels(r Rule, visible map[int64]chanInfo) []int64 {
	var out []int64
	for id := range visible {
		if r.AllChannels || id == r.ChannelID {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// ruleWrites are the writes of a plan: rows that go and new appointments.
// The ids of the rows written are filled by writePlan.
type ruleWrites struct {
	remove  []string
	insert  []newAppointment
	changed []string // the rows writePlan changed: planner and conflicts
}

type newAppointment struct {
	RuleAppointment
	channel chanInfo
	title   string
	free    string // an ended row with the key that bars nothing: its key goes to r:<id> first
}

// selectPlan computes the plan of r and the writes that make the rows of the rule match it, reading
// the rows and the memory of the rule through q.
func (s *Service) selectPlan(ctx context.Context, q *liveq.Queries, r Rule, in ruleIn, now time.Time) (RulePlan, ruleWrites, error) {
	var rows []liveq.LiveRecording
	if r.ID != "" {
		var err error
		if rows, err = q.DvxRuleRows(ctx, nstr(r.ID)); err != nil {
			return RulePlan{}, ruleWrites{}, fmt.Errorf("list live recordings of a rule: %w", err)
		}
	}
	if r.Kind == RuleRecurring {
		p, w := planRecurring(r, in, rows, now)
		return p, w, nil
	}
	mem, err := memoryOf(ctx, q, r.ID)
	if err != nil {
		return RulePlan{}, ruleWrites{}, err
	}
	other, err := q.DvxProfileProgrammes(ctx, liveq.DvxProfileProgrammesParams{ProfileID: nint(r.ProfileID),
		TitleNorm: nstr(r.TitleNorm), RuleID: nstr(r.ID)})
	if err != nil {
		return RulePlan{}, ruleWrites{}, fmt.Errorf("list live recordings of a profile: %w", err)
	}
	p, w := s.planSeries(ctx, r, in, rows, mem, other, now)
	return p, w, nil
}

// limit keeps at most MaxRuleScheduled appointments: the kept rows always, the new ones by start
// while there is room; the others are skipped with SkipRuleLimit (11 2.1).
func limit(p *RulePlan, w *ruleWrites, kept []RuleAppointment, fresh []newAppointment, skipAiring func(newAppointment) SeriesAiring) {
	room := MaxRuleScheduled - len(kept)
	p.Upcoming = append(p.Upcoming, kept...)
	for _, n := range fresh {
		if room <= 0 {
			p.LimitReached = true
			p.Skipped = append(p.Skipped, RuleSkip{Airing: skipAiring(n), Reason: SkipRuleLimit})
			continue
		}
		room--
		p.Upcoming = append(p.Upcoming, n.RuleAppointment)
		w.insert = append(w.insert, n)
	}
	slices.SortStableFunc(p.Upcoming, func(a, b RuleAppointment) int {
		if c := a.CoreStart.Compare(b.CoreStart); c != 0 {
			return c
		}
		return cmp.Compare(a.ChannelID, b.ChannelID)
	})
	slices.SortStableFunc(p.Skipped, func(a, b RuleSkip) int { return a.Airing.Start.Compare(b.Airing.Start) })
}

// writePlan writes w in the transaction of q: first the rows that go (their keys are free then),
// then the new appointments.
func (s *Service) writePlan(ctx context.Context, q *liveq.Queries, r Rule, w *ruleWrites, now time.Time) error {
	nowMs := now.UnixMilli()
	for _, id := range w.remove {
		n, err := q.DvxRemove(ctx, liveq.DvxRemoveParams{ID: id, RuleID: nstr(r.ID), Now: nowMs})
		if err != nil {
			return fmt.Errorf("remove live recording of a rule: %w", err)
		}
		if n > 0 {
			w.changed = append(w.changed, id)
		}
	}
	if len(w.insert) > 0 {
		limited, err := q.DvxOwner(ctx, r.ProfileID)
		if err != nil {
			return fmt.Errorf("get owner of a live recording rule: %w", err)
		}
		for _, n := range w.insert {
			if n.free != "" {
				if _, err := q.DvxFreeKey(ctx, liveq.DvxFreeKeyParams{ID: n.free, RuleID: nstr(r.ID)}); err != nil {
					return fmt.Errorf("free key of a live recording of a rule: %w", err)
				}
			}
			id := newID(now)
			arg := liveq.DvxInsertParams{ID: id, ProfileID: nint(r.ProfileID), AccountID: nint(r.AccountID), OwnerAgeLimited: limited,
				ChannelID: nint(n.channel.ID), ChannelName: n.channel.Name, RuleID: nstr(r.ID), RuleKey: nstr(n.Key),
				CoreStart: n.CoreStart.UnixMilli(), CoreEnd: nint(n.CoreEnd.UnixMilli()), PreMinutes: int64(r.PreMinutes),
				PostMinutes: int64(r.PostMinutes), Title: n.title, Now: nowMs,
				ExpectedBytes: nint(Expected(n.channel.BitrateKbps, n.CoreEnd.Sub(n.CoreStart)+time.Duration(r.PreMinutes+r.PostMinutes)*time.Minute))}
			if n.channel.Number > 0 {
				arg.ChannelNumber = nint(int64(n.channel.Number))
			}
			if r.RetentionDays > 0 {
				arg.RetentionDays = nint(int64(r.RetentionDays))
			}
			if a := n.Airing; a != nil {
				arg.Subtitle = nstr(a.Subtitle)
				arg.EpgSourceID, arg.EpgXmltvID = nint(a.EPGSourceID), nstr(a.XMLTVID)
				arg.ProgStartUtc, arg.ProgStopUtc = nint(a.Start.UnixMilli()), nint(a.Stop.UnixMilli())
				arg.ProgTitle, arg.ProgTitleNorm, arg.ProgSubtitle = nstr(a.Title), nstr(a.TitleNorm), nstr(a.Subtitle)
				arg.ProgEpisodeNs, arg.ProgEpisodeOnscreen, arg.ProgExtID = nstr(a.EpisodeNS), nstr(a.Onscreen), nstr(a.ExtID)
				arg.ProgMatchState = nstr(model.LiveRecMatchExact)
			}
			if err := q.DvxInsert(ctx, arg); err != nil {
				return fmt.Errorf("insert live recording of a rule: %w", err)
			}
			w.changed = append(w.changed, id)
		}
	}
	return nil
}

// afterPlan hands the rows a plan wrote to the planner and checks the conflicts of the new and the
// changed appointments: at most one bell entry live_schedule_conflict per rule and run (m-4).
func (s *Service) afterPlan(ctx context.Context, w ruleWrites) {
	noted := false
	for _, id := range w.changed {
		if err := s.Replan(ctx, id); err != nil {
			s.o.Logger.WarnContext(ctx, "plan live recording", "recording_id", id, "err", err)
		}
		row, err := s.read.DvpGet(ctx, id)
		if err != nil || row.State != StateScheduled {
			continue
		}
		_, bits, err := s.warnings(ctx, candidateOf(row))
		if err != nil {
			s.o.Logger.WarnContext(ctx, "live recording conflicts", "recording_id", id, "err", err)
			continue
		}
		if bits == row.Conflicts {
			continue
		}
		if err := s.write.DvpConflicts(ctx, liveq.DvpConflictsParams{Conflicts: bits, ID: id}); err != nil {
			s.o.Logger.WarnContext(ctx, "store live recording conflicts", "recording_id", id, "err", err)
			continue
		}
		if bits&^row.Conflicts != 0 && !noted {
			noted = true
			s.note(ctx, noteOf(NoteConflict, row, ""))
		}
	}
}
