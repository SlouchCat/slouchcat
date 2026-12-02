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

// The recordings in the run livetv.epg.reconcile and the care of their channels (P11; 11-dvr.md
// 2.3, 09-epg.md 6.3, 07-datenmodell.md 7.4 and 10.4). After every import the run of the reminders
// (package live/reminder, JobReconcile) calls Reconcile through its hook OnReconcile: every
// appointment with a programme reference is looked up among the programmes of its channel like a
// reminder (the same rules, nothing is guessed). exact keeps it (a new end of its programme moves
// its core end), moved_auto moves its core times with pre- and post-roll and tells the profile
// («verschoben»), ambiguous and missing keep the old time and record then (11 2.3: a missed
// recording is the worse surprise), marked; ambiguous tells the profile «nicht eindeutig», missing
// is the conflict K-5 of the check that follows the run (Z-23). A running recording is never moved
// and never shortened: only an exact programme that ends later extends it. Whether the guide acts at
// all is the switch dvr_follow_epg of the administration (LA-14). Stage 6 (11 2.1, RD-09, Z-6,
// Z-24): the run holds rulesMu, a moved appointment of a rule takes its new key in the transaction of
// the move (moveRule), an appointment of a rule whose programme is missing is neither marked nor told
// (expand removes it), and the run queues livetv.dvr.expand after it. ChannelGone takes the tombstone
// of a channel (deleted, merged into another one): the planner reads the rows the catalogue moved
// or cancelled again, and a recording that runs on a deleted channel ends now.

// The search window around the stored start (09 6.3, the same as the reminders), and the longest
// programme (09 4): an end of the guide further from the core start is not taken, so the guide never
// makes a recording grow without a bound (M-3).
const (
	reconcileBefore = 6 * time.Hour
	reconcileAfter  = 24 * time.Hour
	maxProgramme    = 24 * time.Hour
)

// ErrGuideUnknown is what Programmes.Window returns while the EPG channel of the mapping of a
// channel is not in the programme data yet (epg.RemCandidates.Unknown): nothing may be concluded
// for its recordings.
var ErrGuideUnknown = errors.New("dvr: programme data of the channel not known yet")

// Reconcile is the part of livetv.epg.reconcile for the recordings (see the top of the file). It
// returns model.ErrLiveEPGRebuilding while the programme data are rebuilt (the run is skipped, the
// import after the rebuild queues it again); the error of one channel does not stop the others.
func (s *Service) Reconcile(ctx context.Context) error {
	err := s.reconcileAll(ctx)
	if !errors.Is(err, model.ErrLiveEPGRebuilding) {
		s.EnqueueExpand(ctx) // the rules plan the new programme data after this run (11 2.1, Z-24)
	}
	return err
}

// reconcileAll is Reconcile under rulesMu (Z-24): livetv.dvr.expand never runs beside it, and the
// keys reconcile gives the appointments of the rules are the ones expand reads next.
func (s *Service) reconcileAll(ctx context.Context) error {
	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()
	cfg, err := s.config(ctx)
	if err != nil {
		return err
	}
	var errs []error
	if cfg.followEPG && s.o.Programmes != nil {
		rows, err := s.read.DvcToReconcile(ctx)
		if err != nil {
			return fmt.Errorf("list live recordings to reconcile: %w", err)
		}
		now := s.o.Clock.Now()
		for i := 0; i < len(rows); {
			k := i
			for k < len(rows) && rows[k].ChannelID == rows[i].ChannelID {
				k++
			}
			if err := s.reconcileChannel(ctx, rows[i:k], now); err != nil {
				if errors.Is(err, model.ErrLiveEPGRebuilding) {
					return err
				}
				errs = append(errs, err)
			}
			i = k
		}
	}
	// The conflicts after an import (11 4.3, Z-23): K-5 for a programme that left the guide.
	s.checkAll(ctx)
	return errors.Join(errs...)
}

// reconcileChannel reconciles the recordings of one channel (rows, by start) with one read of its
// programmes.
func (s *Service) reconcileChannel(ctx context.Context, rows []liveq.LiveRecording, now time.Time) error {
	channelID := rows[0].ChannelID.Int64
	first, last := ms(rows[0].ProgStartUtc.Int64), ms(rows[len(rows)-1].ProgStartUtc.Int64)
	progs, hasEPG, err := s.o.Programmes.Window(ctx, channelID, first.Add(-reconcileBefore), last.Add(reconcileAfter))
	if errors.Is(err, ErrGuideUnknown) {
		return nil
	}
	if err != nil {
		return err
	}
	var bitrate int64
	if ch, err := s.read.DvpChannel(ctx, channelID); err == nil {
		bitrate = ch.BitrateKbps.Int64
	}
	var errs []error
	for _, r := range rows {
		state, i := model.LiveRecMatchMissing, -1
		if hasEPG { // a channel without programme data any more: missing (09 6.3, K-5)
			state, i = matchProgramme(r, progs)
		}
		var err error
		switch {
		case isRunning(r.State):
			if state == model.LiveRecMatchExact {
				err = s.extend(ctx, r, progs[i])
			}
		case r.State == StateScheduled && now.Before(recordingOf(r).WriteStart()):
			err = s.reconcileAppointment(ctx, r, state, progs, i, bitrate, now)
		case r.State == StateCancelled && state == model.LiveRecMatchMovedAuto && r.RuleID.Valid:
			err = s.moveSkipped(ctx, r, progs[i], now) // left out by the profile (stage 6, RD-09)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reconcile live recording %s: %w", r.ID, err))
		}
	}
	return errors.Join(errs...)
}

// reconcileAppointment applies the result of the matching to an appointment before its pre-roll.
func (s *Service) reconcileAppointment(ctx context.Context, r liveq.LiveRecording, state string, progs []Programme, i int,
	bitrate int64, now time.Time) error {
	switch state {
	case model.LiveRecMatchExact:
		keep := model.LiveRecMatchExact
		if r.ProgMatchState.String == model.LiveRecMatchMovedAuto {
			keep = model.LiveRecMatchMovedAuto // the move is still what the profile was told
		}
		p := progs[i]
		if !p.Stop.IsZero() && r.CoreEnd.Valid && p.Stop.UnixMilli() != r.CoreEnd.Int64 {
			return s.setEnd(ctx, r, keep, p.Stop, bitrate, now)
		}
		return s.mark(ctx, r, keep, now)
	case model.LiveRecMatchMovedAuto:
		return s.move(ctx, r, progs[i], bitrate, now)
	case model.LiveRecMatchAmbiguous:
		if err := s.mark(ctx, r, state, now); err != nil {
			return err
		}
		if r.ProgMatchState.String != model.LiveRecMatchAmbiguous {
			s.note(ctx, noteOf(NoteScheduleUnclear, r, ""))
		}
		return nil
	default:
		if r.Kind == KindRule {
			return nil // Z-6: expand removes it without a message (11 2.1), no mark and no K-5
		}
		return s.mark(ctx, r, state, now) // K-5: the check after the run tells the profile
	}
}

// mark stores the match state of an appointment whose times stay.
func (s *Service) mark(ctx context.Context, r liveq.LiveRecording, state string, now time.Time) error {
	if r.ProgMatchState.String == state {
		return nil
	}
	_, err := s.write.DvcMark(ctx, liveq.DvcMarkParams{ProgMatchState: nstr(state), Now: now.UnixMilli(), ID: r.ID, Rev: r.Rev})
	return err
}

// setEnd gives an appointment the new end of its programme (exact: start and title are the same).
func (s *Service) setEnd(ctx context.Context, r liveq.LiveRecording, state string, end time.Time, bitrate int64, now time.Time) error {
	if !end.After(ms(r.CoreStart)) || end.Sub(ms(r.CoreStart)) > maxProgramme {
		return s.mark(ctx, r, state, now)
	}
	d := end.Sub(ms(r.CoreStart)) + time.Duration(r.PreMinutes+r.PostMinutes)*time.Minute
	n, err := s.write.DvcSetEnd(ctx, liveq.DvcSetEndParams{CoreEnd: nint(end.UnixMilli()), ProgMatchState: nstr(state),
		ExpectedBytes: nint(Expected(bitrate, d)), Now: now.UnixMilli(), ID: r.ID, Rev: r.Rev})
	if err != nil || n == 0 { // changed in between: the next run sees it
		return err
	}
	return s.Replan(ctx, r.ID)
}

// extend gives a running recording the later end of its programme (11 2.3: never earlier, never
// another start, at most 24 hours from its core start); the planner takes the new end of writing.
func (s *Service) extend(ctx context.Context, r liveq.LiveRecording, p Programme) error {
	if p.Stop.IsZero() || !r.CoreEnd.Valid || !p.Stop.After(ms(r.CoreEnd.Int64)) || p.Stop.Sub(ms(r.CoreStart)) > maxProgramme {
		return nil
	}
	n, err := s.write.DvcSetEnd(ctx, liveq.DvcSetEndParams{CoreEnd: nint(p.Stop.UnixMilli()), ProgMatchState: nstr(model.LiveRecMatchExact),
		Now: s.o.Clock.Now().UnixMilli(), ID: r.ID, Rev: r.Rev})
	if err != nil || n == 0 {
		return err
	}
	return s.Replan(ctx, r.ID)
}

// move takes the programme p found at another time or under another title (moved_auto): the core
// times follow it, pre- and post-roll stay. A programme without an end keeps the duration of the
// appointment. When the profile has an appointment of p already, this one goes without a message
// (its double records the programme). The profile hears of a new start in the bell (an upsert,
// RD-25); a new title only is not told.
func (s *Service) move(ctx context.Context, r liveq.LiveRecording, p Programme, bitrate int64, now time.Time) error {
	start := p.Start
	end := p.Stop
	if end.IsZero() {
		end = start.Add(nms(r.CoreEnd).Sub(ms(r.CoreStart)))
	}
	d := end.Sub(start) + time.Duration(r.PreMinutes+r.PostMinutes)*time.Minute
	arg := liveq.DvcMoveParams{CoreStart: start.UnixMilli(), Now: now.UnixMilli(), CoreEnd: nint(end.UnixMilli()),
		ProgStopUtc: ntime(p.Stop), ProgTitle: nstr(p.Title), ProgTitleNorm: nstr(p.TitleNorm), ProgSubtitle: nstr(p.Subtitle),
		ProgEpisodeNs: nstr(p.EpisodeNS), ProgEpisodeOnscreen: nstr(p.Onscreen), ProgExtID: nstr(p.ExtID),
		ExpectedBytes: nint(Expected(bitrate, d)), ID: r.ID, Rev: r.Rev}
	var (
		n   int64
		err error
	)
	if r.Kind == KindRule && r.RuleID.Valid {
		var gone bool
		if n, gone, err = s.moveRule(ctx, r, p, now, func(q *liveq.Queries) (int64, error) { return q.DvcMove(ctx, arg) }); err != nil {
			return err
		}
		if gone {
			return s.Replan(ctx, r.ID)
		}
	} else {
		n, err = s.write.DvcMove(ctx, arg)
	}
	if uniqueViolation(err) {
		if _, err := s.write.DvcDropDouble(ctx, liveq.DvcDropDoubleParams{ID: r.ID, Rev: r.Rev}); err != nil {
			return err
		}
		return s.Replan(ctx, r.ID)
	}
	if err != nil || n == 0 {
		return err
	}
	if err := s.Replan(ctx, r.ID); err != nil {
		return err
	}
	if old := ms(r.CoreStart); !start.Equal(old) {
		n := noteOf(NoteScheduleMoved, r, "")
		n.Start, n.PreviousStart = start, old
		s.note(ctx, n)
	}
	return nil
}

// moveRule moves an appointment of a rule (stage 6, RD-09): its key follows the new start in the
// transaction of the move, so the next expand plans no second appointment for the programme and a
// left out one stays out. When another row of the rule holds the new key (review M-5 of the plan):
// a row whose key bars nothing gives it back (r:<id>, Z-3); of two appointments the older stays and
// the younger is cancelled with the reason merged (rev + 1); against a running or recorded row, or
// one the profile left out, the moving appointment goes. gone reports that r was cancelled; the
// caller replans it. Its other rows are replanned here. move writes the new times of r; a left out
// r (moveSkipped) that meets such a row keeps its times and its key.
func (s *Service) moveRule(ctx context.Context, r liveq.LiveRecording, p Programme, now time.Time,
	move func(q *liveq.Queries) (int64, error)) (n int64, gone bool, err error) {
	key := r.RuleKey.String
	switch row, err := s.read.DvxRule(ctx, r.RuleID.String); {
	case err == nil:
		rule := ruleOf(row)
		if loc, err := s.location(rule); err == nil { // an unknown zone keeps the key; expand plans nothing for it
			key = ruleKey(rule.Kind, loc, r.EpgSourceID.Int64, p, p.Start)
		}
	case !errors.Is(err, sql.ErrNoRows):
		return 0, false, fmt.Errorf("get live recording rule: %w", err)
	}
	var double string
	err = s.tx(ctx, func(q *liveq.Queries) error {
		if key != r.RuleKey.String {
			o, err := q.DvcRuleKeyHolder(ctx, liveq.DvcRuleKeyHolderParams{RuleID: r.RuleID, RuleKey: nstr(key), ID: r.ID})
			switch {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return fmt.Errorf("get live recording of a rule key: %w", err)
			default:
				freed, err := q.DvxFreeKey(ctx, liveq.DvxFreeKeyParams{ID: o.ID, RuleID: r.RuleID})
				if err != nil {
					return fmt.Errorf("free live recording key: %w", err)
				}
				if freed == 0 && (o.State == StateScheduled || o.State == StateSuspended) && rowBefore(r, o) {
					if _, err := q.DvcCancelRuleDouble(ctx, liveq.DvcCancelRuleDoubleParams{RuleKey: nstr("r:" + o.ID), Now: now.UnixMilli(),
						ID: o.ID, Rev: o.Rev}); err != nil {
						return fmt.Errorf("cancel live recording double: %w", err)
					}
					double = o.ID
				} else if freed == 0 {
					m, err := q.DvcCancelRuleDouble(ctx, liveq.DvcCancelRuleDoubleParams{Now: now.UnixMilli(), ID: r.ID, Rev: r.Rev})
					if err != nil {
						return fmt.Errorf("cancel live recording double: %w", err)
					}
					gone = m > 0
					return nil
				}
			}
		}
		var err error
		if n, err = move(q); err != nil || n == 0 {
			return err
		}
		if key != r.RuleKey.String {
			if _, err := q.DvcSetRuleKey(ctx, liveq.DvcSetRuleKeyParams{RuleKey: nstr(key), ID: r.ID}); err != nil {
				return fmt.Errorf("set live recording key: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	if double != "" {
		if err := s.Replan(ctx, double); err != nil {
			return n, gone, err
		}
	}
	return n, gone, nil
}

// moveSkipped lets an appointment of a rule the profile left out follow its programme found at
// another time (moved_auto) with its key, so the airing stays left out (11 2.1 RD-09) and the row
// stands until its end (07 3.9, W-17). Nobody is told; the planner has nothing of it.
func (s *Service) moveSkipped(ctx context.Context, r liveq.LiveRecording, p Programme, now time.Time) error {
	end := p.Stop
	if end.IsZero() {
		end = p.Start.Add(nms(r.CoreEnd).Sub(ms(r.CoreStart)))
	}
	arg := liveq.DvcMoveSkippedParams{CoreStart: p.Start.UnixMilli(), CoreEnd: nint(end.UnixMilli()), ProgStopUtc: ntime(p.Stop),
		ProgTitle: nstr(p.Title), ProgTitleNorm: nstr(p.TitleNorm), ProgSubtitle: nstr(p.Subtitle), ProgEpisodeNs: nstr(p.EpisodeNS),
		ProgEpisodeOnscreen: nstr(p.Onscreen), ProgExtID: nstr(p.ExtID), Now: now.UnixMilli(), ID: r.ID, Rev: r.Rev}
	_, _, err := s.moveRule(ctx, r, p, now, func(q *liveq.Queries) (int64, error) { return q.DvcMoveSkipped(ctx, arg) })
	return err
}

// rowBefore reports whether a was created before b (the id orders a tie).
func rowBefore(a, b liveq.LiveRecording) bool {
	return a.CreatedAt < b.CreatedAt || (a.CreatedAt == b.CreatedAt && a.ID < b.ID)
}

// matchProgramme finds the programme of the reference of r among the programmes of its channel in
// the search window (09 6.3, the rules of the reminders) and returns the state and, for exact and
// moved_auto, the index of the programme in progs:
//
//  1. same start and same normalised title: exact;
//  2. exactly one programme with the same dd_progid, or with the same xmltv_ns and title: moved_auto;
//  3. exactly one programme with the same normalised title: moved_auto;
//     several: ambiguous; none: missing.
func matchProgramme(r liveq.LiveRecording, progs []Programme) (string, int) {
	start, title := ms(r.ProgStartUtc.Int64), r.ProgTitleNorm.String
	extID, ns := r.ProgExtID.String, r.ProgEpisodeNs.String
	from, to := start.Add(-reconcileBefore), start.Add(reconcileAfter)
	in := func(p Programme) bool { return !p.Start.Before(from) && !p.Start.After(to) }
	for i, p := range progs {
		if in(p) && p.Start.Equal(start) && p.TitleNorm == title {
			return model.LiveRecMatchExact, i
		}
	}
	if i, n := onlyProgramme(progs, func(p Programme) bool {
		return in(p) && ((extID != "" && p.ExtID == extID) || (ns != "" && p.EpisodeNS == ns && p.TitleNorm == title))
	}); n == 1 {
		return model.LiveRecMatchMovedAuto, i
	}
	switch i, n := onlyProgramme(progs, func(p Programme) bool { return in(p) && p.TitleNorm == title }); n {
	case 0:
		return model.LiveRecMatchMissing, -1
	case 1:
		return model.LiveRecMatchMovedAuto, i
	}
	return model.LiveRecMatchAmbiguous, -1
}

// onlyProgramme returns the index of the first programme that passes ok and how many pass; two with
// the same start and title are one programme (09 4 «Dublette»).
func onlyProgramme(progs []Programme, ok func(Programme) bool) (int, int) {
	first, n := -1, 0
	for i, p := range progs {
		if !ok(p) {
			continue
		}
		if first >= 0 && p.Start.Equal(progs[first].Start) && p.TitleNorm == progs[first].TitleNorm {
			continue
		}
		if first < 0 {
			first = i
		}
		n++
	}
	return first, n
}

// uniqueViolation reports whether err is the violation of a unique index.
func uniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// ChannelGone is told after a channel became a tombstone (catalog.ChannelChange with Deleted: it
// was deleted, merged into another one, or deleted with its source). The catalogue moved its
// appointments to the channel that stays or cancelled them in its transaction (07 7.4, 10.4); the
// planner reads them again. A recording that runs on it ends now and keeps its parts, «completed»
// or «incomplete» (07 10.4); a merge never meets one, it is refused while a channel given up records.
// It returns at once: the planner reads the rows in goroutines of its own, so the listener of the
// catalogue (OnChannelChange) never waits for the database (review of the wiring of stage 5, L-5).
func (s *Service) ChannelGone(_ context.Context, channelID int64) {
	var planned, running []string
	s.mu.Lock()
	for id, e := range s.entries {
		if e.rec.ChannelID != channelID {
			continue
		}
		if e.phase == phaseWriting {
			running = append(running, id)
		} else {
			planned = append(planned, id)
		}
	}
	s.mu.Unlock()
	if len(planned) > 0 {
		s.spawn(func(ctx context.Context) {
			for _, id := range planned {
				if err := s.Replan(ctx, id); err != nil {
					s.o.Logger.WarnContext(ctx, "replan live recording of a deleted channel", "recording_id", id, "err", err)
				}
			}
		})
	}
	for _, id := range running {
		s.spawn(func(ctx context.Context) {
			if err := s.stopRunning(ctx, id, ""); err != nil {
				s.o.Logger.WarnContext(ctx, "end live recording of a deleted channel", "recording_id", id, "err", err)
			}
		})
	}
}
