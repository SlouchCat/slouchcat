package reminder

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The job types of the reminders (09 11): livetv.reminder.fire sends one reminder at its moment
// in the pool notify, livetv.epg.reconcile finds the programmes of the open reminders again after
// an import, and the cleanup of jobs.prune removes the finished ones.

const (
	// JobFire sends one reminder; its payload is firePayload.
	JobFire = "livetv.reminder.fire"
	// JobReconcile checks every open reminder against the guide after an import (09 6.3).
	JobReconcile = "livetv.epg.reconcile"
	// jobGroup is the group «Live-TV» of the job page (contract enum value livetv).
	jobGroup = jobs.Group("livetv")

	firePriority      = 6
	reconcilePriority = 4
	reconcileKey      = "epg-reconcile" // several imports, one run
	// lateLimit is how long after the start a late reminder still goes out (09 10.5, the server
	// was off); later it is missed.
	lateLimit = 10 * time.Minute
	// keepDone is how long a finished reminder stays after the end of its programme (09 10.5).
	keepDone   = 7 * 24 * time.Hour
	pruneBatch = 500
)

// RegisterJobs registers the two job types and the cleanup on r (09 11). livetv.reminder.fire has
// no time window of its own: reminders are not held back by one.
func (s *Service) RegisterJobs(r *jobs.Registry) {
	r.Register(jobs.Type{Name: JobFire, Group: jobGroup, Pool: jobs.PoolNotify, Trigger: jobs.TriggerEvent,
		Priority: firePriority, Handler: s.handleFire})
	r.Register(jobs.Type{Name: JobReconcile, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerEvent,
		Priority: reconcilePriority, Handler: s.handleReconcile})
	r.Queue().AddPruneTask(s.Prune)
}

// Imported is the hook of the EPG import (epg.Service.OnImported): after every import that changed
// programme data it queues one reconcile run (key epg-reconcile, so several imports make one
// run). A failure is logged; the next import queues it again.
func (s *Service) Imported(ctx context.Context, epgSourceID int64) {
	if s.queue == nil {
		return
	}
	if _, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobReconcile, Priority: reconcilePriority, IdempotencyKey: reconcileKey,
		Delay: jobs.DebounceWindow}); err != nil {
		s.log.WarnContext(ctx, "queue live reminder reconcile", "epg_source_id", epgSourceID, "err", err)
	}
}

// OnReconcile adds fn to the run of JobReconcile (stage 5, 09 6.3): it runs after the reminders, in
// every run, with the same rules (the recordings, dvr.Service.Reconcile). An error of fn fails the
// run like the one of a reminder; model.ErrLiveEPGRebuilding skips the run (the import after the
// rebuild queues it again). Call it before the jobs run.
func (s *Service) OnReconcile(fn func(ctx context.Context) error) {
	s.reconciled = append(s.reconciled, fn)
}

// handleFire is the handler of JobFire. Before it sends it checks (09 10.3): the reminder is still
// open and its moment the one of the job (else the job is stale), the right «Live-TV» of profile
// and account, and that the channel is still active. Without the right or the channel nothing is
// sent and the row stays as it is (09 10.5: invisible, 404). A reminder that comes more than 10
// minutes after the start is missed (09 10.5).
func (s *Service) handleFire(ctx context.Context, j *jobs.Job) error {
	var p firePayload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.ReminderID == "" {
		return fmt.Errorf("%s: bad payload", JobFire)
	}
	row, err := s.write.RemForFire(ctx, p.ReminderID)
	if errors.Is(err, sql.ErrNoRows) { // the profile was deleted, or the cleanup removed it
		jobs.Skip(ctx)
		return nil
	}
	if err != nil {
		return fmt.Errorf("get live reminder: %w", err)
	}
	r := row.LiveReminder
	if r.State != statePlanned || r.RemindAt != p.RemindAt || row.HasRight != 1 || row.ChannelActive != 1 {
		jobs.Skip(ctx)
		return nil
	}
	now := s.now()
	start := time.UnixMilli(r.ProgStartUtc)
	state := stateSent
	if now.Sub(start) > lateLimit {
		state = stateMissed
	}
	n, err := s.write.RemClaim(ctx, liveq.RemClaimParams{State: state, Now: now.UnixMilli(), ID: r.ID, RemindAt: r.RemindAt})
	if err != nil {
		return fmt.Errorf("claim live reminder: %w", err)
	}
	if n == 0 || state == stateMissed {
		jobs.Skip(ctx)
		return nil
	}
	notice := model.LiveReminderNotice{ReminderID: r.ID, AccountID: r.AccountID, ProfileID: r.ProfileID, ChannelID: r.ChannelID,
		ChannelName: row.ChannelName, ProgrammeRef: epg.RemRef(r.ChannelID, start, r.ProgTitleNorm), Title: r.ProgTitle, Start: start,
		LeadMinutes: int(r.LeadMinutes),
		Earlier:     r.ProgMatchState == MatchAmbiguous}
	if now.After(start) {
		notice.StartedMinutes = max(int(now.Sub(start)/time.Minute), 1)
	}
	if err := s.notifier.LiveReminder(ctx, notice); err != nil {
		// Nothing was stored: the reminder is open again and the job tries once more.
		if uerr := s.write.RemUnclaim(context.WithoutCancel(ctx), liveq.RemUnclaimParams{Now: now.UnixMilli(), ID: r.ID,
			RemindAt: r.RemindAt}); uerr != nil {
			err = errors.Join(err, uerr)
		}
		return fmt.Errorf("live reminder %s: %w", r.ID, err)
	}
	return nil
}

// handleReconcile is the handler of JobReconcile (09 6.3): every open reminder before its moment
// on an active channel is looked up among the programmes of its channel in the search window; then
// the hooks of OnReconcile run (the recordings, stage 5).
// exact keeps it, moved_auto takes the new time with a new job and «Sendung verschoben» in the
// bell, ambiguous keeps the old time («laut früherem Programm»), missing and a channel without
// programme data any more drop it with «Sendung nicht mehr im Programm» in the bell. While epg.db
// is rebuilt nothing is concluded (the import after the rebuild queues a run again).
func (s *Service) handleReconcile(ctx context.Context, j *jobs.Job) error {
	// An import that ends from now on queues a run of its own.
	if _, err := s.queue.ReleaseRunningKey(ctx, j.ID, j.Payload); err != nil {
		return err
	}
	now := s.now()
	rows, err := s.write.RemListToReconcile(ctx, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("list open live reminders: %w", err)
	}
	var errs []error
	for i := 0; i < len(rows); {
		k := i
		for k < len(rows) && rows[k].LiveReminder.ChannelID == rows[i].LiveReminder.ChannelID {
			k++
		}
		if err := s.reconcileChannel(ctx, rows[i:k], now); err != nil {
			if errors.Is(err, model.ErrLiveEPGRebuilding) {
				jobs.Skip(ctx)
				return nil
			}
			errs = append(errs, err)
		}
		i = k
	}
	for _, fn := range s.reconciled {
		if err := fn(ctx); err != nil {
			if errors.Is(err, model.ErrLiveEPGRebuilding) {
				jobs.Skip(ctx)
				return nil
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// reconcileChannel reconciles the open reminders of one channel (rows, by start) with one read of
// its programmes.
func (s *Service) reconcileChannel(ctx context.Context, rows []liveq.RemListToReconcileRow, now time.Time) error {
	first, last := time.UnixMilli(rows[0].LiveReminder.ProgStartUtc), time.UnixMilli(rows[len(rows)-1].LiveReminder.ProgStartUtc)
	c, err := s.programmes.ReminderCandidates(ctx, rows[0].LiveReminder.ChannelID, first.Add(-windowBefore), last.Add(windowAfter))
	if err != nil {
		return err
	}
	if c.Unknown {
		return nil
	}
	var errs []error
	for _, row := range rows {
		r := row.LiveReminder
		state, i := MatchMissing, -1
		if c.HasEPG {
			state, i = match(identity{Start: time.UnixMilli(r.ProgStartUtc), TitleNorm: r.ProgTitleNorm, EpisodeNS: r.ProgEpisodeNs.String,
				ExtID: r.ProgExtID.String}, c.Programmes)
		}
		var err error
		switch state {
		case MatchExact:
			err = s.keep(ctx, r, keepState(r.ProgMatchState), nullTime(c.Programmes[i].Stop), now)
		case MatchAmbiguous:
			err = s.keep(ctx, r, MatchAmbiguous, r.ProgStopUtc, now)
		case MatchMovedAuto:
			err = s.move(ctx, r, row.ChannelName, c, c.Programmes[i], now)
		default:
			err = s.drop(ctx, r, row.ChannelName, now)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reconcile live reminder %s: %w", r.ID, err))
		}
	}
	return errors.Join(errs...)
}

// keepState is the state of a reminder found at its time: a moved one stays moved_auto (the move
// is still what the profile was told), any other is exact again.
func keepState(old string) string {
	if old == MatchMovedAuto {
		return MatchMovedAuto
	}
	return MatchExact
}

// keep stores the match state and the end of a reminder whose time stays.
func (s *Service) keep(ctx context.Context, r liveq.LiveReminder, state string, stop sql.NullInt64, now time.Time) error {
	if r.ProgMatchState == state && r.ProgStopUtc == stop {
		return nil
	}
	_, err := s.write.RemSetMatch(ctx, liveq.RemSetMatchParams{ProgMatchState: state, ProgStopUtc: stop, Now: now.UnixMilli(), ID: r.ID})
	return err
}

// move takes the programme p found at another time or under another title (moved_auto). A second
// open reminder of the profile for p makes this one superfluous: it is dropped without a message.
func (s *Service) move(ctx context.Context, r liveq.LiveReminder, channelName string, c epg.RemCandidates, p epg.RemProgramme, now time.Time) error {
	at := remindAt(p.Start, int(r.LeadMinutes))
	n, err := s.write.RemMove(ctx, liveq.RemMoveParams{ProgStartUtc: p.Start.UnixMilli(), ProgStopUtc: nullTime(p.Stop),
		RemindAt: at.UnixMilli(), ProgTitle: p.Title, ProgTitleNorm: p.TitleNorm, EpgSourceID: nullInt(c.EPGSourceID),
		EpgXmltvID: nullString(c.XMLTVID), ProgSubtitle: nullString(p.Subtitle), ProgEpisodeNs: nullString(p.EpisodeNS),
		ProgEpisodeOnscreen: nullString(p.Onscreen), ProgExtID: nullString(p.ExtID), Now: now.UnixMilli(), ID: r.ID, OldRemindAt: r.RemindAt})
	if uniqueViolation(err) {
		_, err = s.write.RemDrop(ctx, liveq.RemDropParams{Now: now.UnixMilli(), ID: r.ID})
		return err
	}
	if err != nil || n == 0 { // sent or deleted in between
		return err
	}
	if at.UnixMilli() != r.RemindAt {
		if err := s.schedule(ctx, r.ID, at); err != nil {
			return err
		}
	}
	old := time.UnixMilli(r.ProgStartUtc)
	if p.Start.Equal(old) {
		return nil // only the title or the features changed; the profile is not told
	}
	return s.notifier.LiveScheduleMoved(ctx, model.LiveReminderNotice{ReminderID: r.ID, AccountID: r.AccountID, ProfileID: r.ProfileID,
		ChannelID: r.ChannelID, ChannelName: channelName, ProgrammeRef: epg.RemRef(r.ChannelID, p.Start, p.TitleNorm), Title: p.Title,
		Start: p.Start, PreviousStart: old, LeadMinutes: int(r.LeadMinutes)})
}

// drop sets a reminder whose programme is gone to dropped and tells the profile in its bell.
func (s *Service) drop(ctx context.Context, r liveq.LiveReminder, channelName string, now time.Time) error {
	n, err := s.write.RemDrop(ctx, liveq.RemDropParams{Now: now.UnixMilli(), ID: r.ID})
	if err != nil || n == 0 {
		return err
	}
	return s.notifier.LiveReminderDropped(ctx, model.LiveReminderNotice{ReminderID: r.ID, AccountID: r.AccountID, ProfileID: r.ProfileID,
		ChannelID: r.ChannelID, ChannelName: channelName, ProgrammeRef: epg.RemRef(r.ChannelID, time.UnixMilli(r.ProgStartUtc), r.ProgTitleNorm),
		Title: r.ProgTitle, Start: time.UnixMilli(r.ProgStartUtc), LeadMinutes: int(r.LeadMinutes)})
}

// Prune is the cleanup of jobs.prune (09 11): every reminder 7 days after the end of its
// programme, in batches of 500. It returns how many rows went.
func (s *Service) Prune(ctx context.Context) (int64, error) {
	before := sql.NullInt64{Int64: s.now().Add(-keepDone).UnixMilli(), Valid: true}
	var total int64
	for {
		n, err := s.write.RemPrune(ctx, liveq.RemPruneParams{Before: before, Lim: pruneBatch})
		total += n
		if err != nil {
			return total, fmt.Errorf("prune live reminders: %w", err)
		}
		if n < pruneBatch || ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

// fireKey is the idempotency key of the job of a reminder at a moment.
func fireKey(id string, at time.Time) string {
	return "reminder:" + id + ":" + strconv.FormatInt(at.UnixMilli(), 10)
}
