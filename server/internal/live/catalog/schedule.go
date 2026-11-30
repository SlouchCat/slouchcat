package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The refresh of sources on a schedule (stage 1b, LTV-018.01/.02, AK-L-046) and the held back
// list (LTV-018.22, 07 7.3 step 3, LA-04).

const (
	// JobPoll is the planner of the refresh on a schedule: it queues one JobRefresh per due source.
	JobPoll = "livetv.sources.poll"

	// pollEvery is the pace of the planner. The scheduler allows no interval below jobs.MinEvery
	// and fires up to one jobs.SchedulerTick late, so each run queues every source due before the
	// run after it (pollAhead) with the delay up to its time: the refresh starts when it is due,
	// never earlier and not minutes late (AK-L-046; interpretation of B-5, the pace of one minute
	// the job system does not allow).
	pollEvery    = jobs.MinEvery
	pollAhead    = pollEvery + jobs.SchedulerTick
	pollPriority = 4

	// Bounds and defaults of the interval in minutes (contract LiveSourceWrite, LA-03 step 5). The
	// defaults apply to new sources only (interpretation B-7).
	minRefreshMinutes    = 60
	maxRefreshMinutes    = 7 * 24 * 60
	defaultRefreshURL    = 24 * 60
	defaultRefreshXtream = 12 * 60
	dayMinutes           = 24 * 60

	// heldMinRenamed: a run is held for renames only when at least this many stage 1 hits change
	// their name, like the guard of the missing entries (incompleteMinMissing): a small list would
	// otherwise be held for a single rename.
	heldMinRenamed = 3
	heldMissing    = "missing"
	heldRenamed    = "renamed"

	triggerSchedule  = "schedule"
	triggerApplyHeld = "apply_held"
)

// runPoll is the Run of JobPoll: every enabled source with an interval whose next run is due before
// the next run of the planner gets one JobRefresh, delayed up to its time; a refresh that already
// waits under the key of the source stays the one run (AK-L-046).
func (s *Service) runPoll(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	now := s.now()
	rows, err := s.read.ListDueLiveSources(ctx, sql.NullInt64{Int64: now.Add(pollAhead).UnixMilli(), Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list due live sources: %w", err)
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		id, err := s.queueDue(ctx, q, prio, r.ID, time.UnixMilli(r.NextRefreshAt.Int64), now)
		if err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// queueDue queues the refresh of a source due at due, delayed up to then. A refresh that waits
// under the key of the source for a later time (queued before the interval was shortened) is
// brought forward to due, never later.
func (s *Service) queueDue(ctx context.Context, q *jobs.Queue, prio int, sourceID int64, due, now time.Time) (int64, error) {
	delay := max(due.Sub(now), 0)
	payload, _ := json.Marshal(refreshPayload{SourceID: sourceID, Trigger: triggerSchedule})
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobRefresh, Priority: prio, IdempotencyKey: refreshKey(sourceID),
		Payload: payload, Delay: delay, MaxAttempts: 1})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobRefresh, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return 0, err
	}
	if _, err := q.PullQueuedForwardTo(ctx, id, now.Add(delay)); err != nil {
		return 0, err
	}
	return id, nil
}

// pollSource is the planner for one source after its interval was saved: a next run due before
// the next run of the planner is queued now, not up to pollEvery later (review of stage 1b,
// finding 6).
func (s *Service) pollSource(ctx context.Context, sourceID int64) {
	if s.queue == nil {
		return
	}
	src, err := s.read.GetLiveSource(ctx, sourceID)
	now := s.now()
	if err != nil || src.Enabled == 0 || !src.RefreshMinutes.Valid || !src.NextRefreshAt.Valid ||
		src.NextRefreshAt.Int64 > now.Add(pollAhead).UnixMilli() {
		return
	}
	if _, err := s.queueDue(ctx, s.queue, pollPriority, sourceID, time.UnixMilli(src.NextRefreshAt.Int64), now); err != nil {
		s.log.WarnContext(ctx, "live refresh not queued", "source_id", sourceID, "err", err)
	}
}

// scheduledDue reports whether a refresh of the planner is still due when it starts: a run by hand
// in between moved the next run, a change of the interval may have removed it.
func (s *Service) scheduledDue(ctx context.Context, sourceID int64) bool {
	src, err := s.read.GetLiveSource(ctx, sourceID)
	return err == nil && src.Enabled == 1 && src.RefreshMinutes.Valid && src.NextRefreshAt.Valid &&
		src.NextRefreshAt.Int64 <= s.nowMs()
}

// location is the time zone of the job windows of the server (interpretation B-6).
func (s *Service) location() *time.Location {
	if s.queue != nil {
		return s.queue.Location()
	}
	return time.Local
}

// nextRefresh is the next run after a run that ended at end: end plus the interval, or with a
// minute of the day the next matching time in loc (contract LiveSourceRefresh). With a minute of
// the day the runs keep a grid in the day: every interval from that minute when the interval
// divides a day (6 h at 06:00: 00:00, 06:00, 12:00, 18:00), else once a day at that minute. When
// the interval is a whole number of grid steps, the next run is the first time of the grid at
// least the interval less half a step after end (daily at 06:00 after a run that ended at 05:59 or
// 06:01: the next day 06:00; weekly: seven days later), else the first one after end plus the
// interval.
func nextRefresh(end time.Time, minutes int64, at sql.NullInt64, loc *time.Location) time.Time {
	every := time.Duration(minutes) * time.Minute
	if !at.Valid || minutes <= 0 {
		return end.Add(every)
	}
	step := int64(dayMinutes)
	if minutes < dayMinutes && dayMinutes%minutes == 0 {
		step = minutes
	}
	earliest := end.Add(every)
	if minutes%step == 0 {
		earliest = end.Add(every - time.Duration(step)*time.Minute/2)
	}
	lt := end.In(loc)
	for d := range 9 {
		for m := at.Int64 % step; m < dayMinutes; m += step {
			t := time.Date(lt.Year(), lt.Month(), lt.Day()+d, int(m/60), int(m%60), 0, 0, loc)
			if t.After(end) && !t.Before(earliest) {
				return t
			}
		}
	}
	return end.Add(every)
}

// runEnded sets the next run of a source after a run ended (the interval counts from its end,
// interpretation B-6) and drops the kept list of an earlier held run unless this run was held: a
// new run discards the old state (interpretation B-8).
func (s *Service) runEnded(ctx context.Context, sourceID int64, held bool) {
	ctx = context.WithoutCancel(ctx)
	if !held {
		s.dropHeld(sourceID)
	}
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		src, err := q.GetLiveSource(ctx, sourceID)
		if err != nil || !src.RefreshMinutes.Valid {
			return nil //nolint:nilerr // a removed source or one by hand only has no next run
		}
		next := nextRefresh(s.now(), src.RefreshMinutes.Int64, src.RefreshAtMinute, s.location())
		return q.SetLiveSourceNextRefresh(ctx, liveq.SetLiveSourceNextRefreshParams{ID: sourceID,
			NextRefreshAt: sql.NullInt64{Int64: next.UnixMilli(), Valid: true}})
	})
	if err != nil {
		s.log.WarnContext(ctx, "next live refresh not set", "source_id", sourceID, "err", err)
	}
}

// refreshColumns are the stored values of an interval and a minute of the day (0 and -1: none)
// with the next run counted from base.
func (s *Service) refreshColumns(minutes, at int64, base time.Time) (sql.NullInt64, sql.NullInt64, sql.NullInt64) {
	var every, atMin, next sql.NullInt64
	if at >= 0 {
		atMin = sql.NullInt64{Int64: at, Valid: true}
	}
	if minutes > 0 {
		every = sql.NullInt64{Int64: minutes, Valid: true}
		next = sql.NullInt64{Int64: nextRefresh(base, minutes, atMin, s.location()).UnixMilli(), Valid: true}
	}
	return every, atMin, next
}

// resolveRefresh checks the interval and the minute of the day of a write (contract
// LiveSourceWrite): on create the default of the kind, on update the stored values.
func resolveRefresh(in *sourceInput, w model.LiveSourceWrite, cur *sourceRow, verr *model.ValidationError) *model.ValidationError {
	in.refreshMinutes, in.refreshAt = 0, -1
	switch {
	case cur != nil:
		in.refreshMinutes = cur.RefreshMinutes.Int64
		if cur.RefreshAtMinute.Valid {
			in.refreshAt = cur.RefreshAtMinute.Int64
		}
	case in.kind == kindURL:
		in.refreshMinutes = defaultRefreshURL
	case in.kind == kindXtream:
		in.refreshMinutes = defaultRefreshXtream
	}
	if v := w.RefreshEveryMinutes; v != nil {
		switch {
		case *v != 0 && (in.kind == kindFile || in.kind == kindSingle):
			// An uploaded file changes only by a new upload, a single stream has no list (07 3.2).
			verr = verr.Add("refreshEveryMinutes", "invalid")
		case *v == 0 || *v >= minRefreshMinutes && *v <= maxRefreshMinutes:
			in.refreshMinutes = int64(*v)
		default:
			verr = verr.Add("refreshEveryMinutes", "out_of_range")
		}
	}
	if v := w.RefreshAtMinute; v != nil {
		if *v < -1 || *v >= dayMinutes {
			verr = verr.Add("refreshAtMinute", "out_of_range")
		} else {
			in.refreshAt = int64(*v)
		}
	}
	if cur == nil {
		in.refreshChanged = in.refreshMinutes > 0 || in.refreshAt >= 0
	} else {
		curAt := int64(-1)
		if cur.RefreshAtMinute.Valid {
			curAt = cur.RefreshAtMinute.Int64
		}
		in.refreshChanged = in.refreshMinutes != cur.RefreshMinutes.Int64 || in.refreshAt != curAt
	}
	return verr
}

// holdReason is why the guard of 07 7.3 step 3 holds a run back, nil when the plan may be applied:
// (a) the list lost more than a third of the present entries, (b) more than 10 % of the stage 1
// hits change their name at once (RD-02).
func holdReason(pl *plan, guard bool) *model.LiveHeldReason {
	switch {
	case !guard:
		return nil
	case pl.incomplete():
		return &model.LiveHeldReason{Kind: heldMissing, Before: pl.present, After: pl.present - len(pl.missing)}
	case pl.stage1Renamed >= heldMinRenamed && pl.stage1Renamed*10 > pl.stage1:
		return &model.LiveHeldReason{Kind: heldRenamed, Before: pl.stage1, After: pl.stage1Renamed}
	}
	return nil
}

// heldData is the list a held run read, kept until the next run of its source below
// <cache>/live/held, sealed and bound to the run like a preview (the stream addresses carry
// tokens): «Liste trotzdem so übernehmen» applies exactly this state.
type heldData struct {
	previewData
	RulesRev     int64  `json:"rulesRev"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

func heldFile(sourceID int64) string { return "held-" + strconv.FormatInt(sourceID, 10) + ".json" }

// heldBinding binds the kept list of a held run to that run: the list of an older held run of the
// same source never opens as the newest one.
func heldBinding(runID int64) secrets.Binding {
	return secrets.Binding{Table: "live_source_imports", Column: "held_file", Row: runID}
}

// holdRun ends a run as held: nothing is applied, the items say what would change, the source is
// held (07 7.3 step 3) and the read list waits for «trotzdem übernehmen».
func (s *Service) holdRun(ctx context.Context, run importRun, pl *plan, why *model.LiveHeldReason, hd heldData) error {
	if err := s.keepHeld(run, hd); err != nil {
		// Without the kept list the run is still held: «trotzdem übernehmen» answers not_held
		// and the next run reads the list again.
		s.log.WarnContext(ctx, "held live list not kept", "source_id", run.sourceID, "err", err)
	}
	run.outcome = "held"
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		if err := s.writeRun(ctx, q, run, pl, "", 0); err != nil {
			return err
		}
		if err := q.SetLiveSourceImportHeld(ctx, liveq.SetLiveSourceImportHeldParams{ID: run.id, Kind: why.Kind,
			Before: int64(why.Before), After: int64(why.After)}); err != nil {
			return fmt.Errorf("store held reason: %w", err)
		}
		return s.finishSource(ctx, q, run.sourceID, "held", "")
	})
	if err == nil {
		s.log.WarnContext(ctx, "live import held", "source_id", run.sourceID, "import_id", run.id, "reason", why.Kind,
			"before", why.Before, "after", why.After)
	}
	return err
}

func (s *Service) keepHeld(run importRun, hd heldData) error {
	p, err := s.cachePath("held", heldFile(run.sourceID))
	if err != nil {
		return err
	}
	b, err := json.Marshal(hd)
	if err != nil {
		return err
	}
	sealed, err := s.keys.EncryptBound(string(b), heldBinding(run.id))
	if err != nil {
		return err
	}
	part := p + ".part"
	if err := os.WriteFile(part, []byte(sealed), 0o600); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, p)
}

// dropHeld removes the kept list of a held run of the source.
func (s *Service) dropHeld(sourceID int64) {
	if p, err := s.cachePath("held", heldFile(sourceID)); err == nil {
		_ = os.Remove(p)
	}
}

// heldState is the kept list of the held run im when it is the newest run of its source and the
// rules of the source are those it was read under; a *model.LiveConflictError otherwise (not_held,
// changed).
func (s *Service) heldState(ctx context.Context, im liveq.LiveSourceImport) (*heldData, error) {
	notHeld := &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
	if im.Outcome != "held" || !im.SourceID.Valid {
		return nil, notHeld
	}
	latest, err := s.read.LatestLiveSourceRunBefore(ctx, liveq.LatestLiveSourceRunBeforeParams{SourceID: im.SourceID, Before: math.MaxInt64})
	if err != nil || latest != im.ID {
		return nil, notHeld
	}
	p, err := s.cachePath("held", heldFile(im.SourceID.Int64))
	if err != nil {
		return nil, notHeld
	}
	raw, err := os.ReadFile(p) //nolint:gosec // G304: below <cache>/live
	if err != nil {
		return nil, notHeld
	}
	plain, err := s.keys.DecryptBound(string(raw), heldBinding(im.ID))
	var hd heldData
	if err != nil || json.Unmarshal([]byte(plain), &hd) != nil || hd.List == nil {
		return nil, notHeld
	}
	src, err := s.read.GetLiveSource(ctx, im.SourceID.Int64)
	if err != nil {
		return nil, notFound(err)
	}
	if src.RulesRev != hd.RulesRev {
		return nil, &model.LiveConflictError{Reason: model.LiveConflictChanged}
	}
	return &hd, nil
}

func heldKey(sourceID int64) string { return refreshKey(sourceID) + ":held" }

// ApplyHeldImport queues the job that applies exactly the list the held run importID read
// (applyHeldLiveSourceImport, LA-04) and returns its id; two calls give one job. Only the newest
// held run of a source (interpretation B-8): 409 not_held for any other run, 409 changed after the
// rules of the source changed, model.ErrLiveImportRunning while an import of the source runs.
func (s *Service) ApplyHeldImport(ctx context.Context, importID int64) (int64, error) {
	if s.queue == nil {
		return 0, errors.New("live catalog: no job queue")
	}
	im, err := s.read.GetLiveSourceImport(ctx, importID)
	if err != nil {
		return 0, notFound(err)
	}
	if _, err := s.heldState(ctx, im); err != nil {
		return 0, err
	}
	src, err := s.read.GetLiveSource(ctx, im.SourceID.Int64)
	if err != nil {
		return 0, notFound(err)
	}
	if src.ImportState == "running" {
		return 0, model.ErrLiveImportRunning
	}
	payload, _ := json.Marshal(refreshPayload{SourceID: src.ID, Trigger: triggerApplyHeld, HeldImportID: importID})
	id, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobRefresh, Priority: jobs.ManualPriority, IdempotencyKey: heldKey(src.ID),
		Payload: payload, MaxAttempts: 1})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobRefresh, err)
	}
	s.log.WarnContext(ctx, "live held import taken over", "source_id", src.ID, "import_id", importID, "job_id", id)
	return id, nil
}

// applyHeld applies the kept list of the held run heldID to its source as a new run with trigger
// apply_held, without the guard: the administrator decided (07 7.3 step 3).
func (s *Service) applyHeld(ctx context.Context, sourceID, heldID int64) (int64, error) {
	im, err := s.read.GetLiveSourceImport(ctx, heldID)
	if err != nil {
		return 0, notFound(err)
	}
	if im.SourceID.Int64 != sourceID {
		return 0, &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
	}
	hd, err := s.heldState(ctx, im)
	if err != nil {
		return 0, err
	}
	if s.beforeHeldStart != nil {
		s.beforeHeldStart()
	}
	// No other run between the check and this one, and the rules are still those the list was read
	// under: checked in the transaction that marks the source running, so a refusal leaves no
	// failed run and the state of the source as it was (review of stage 1b, finding 5).
	run, src, err := s.startRun(ctx, sourceID, triggerApplyHeld, func(q *liveq.Queries) error {
		if prev, err := q.LatestLiveSourceRunBefore(ctx, liveq.LatestLiveSourceRunBeforeParams{SourceID: nullInt(sourceID), Before: math.MaxInt64}); err != nil || prev != heldID {
			return &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
		}
		if cur, err := q.GetLiveSource(ctx, sourceID); err != nil || cur.RulesRev != hd.RulesRev {
			return &model.LiveConflictError{Reason: model.LiveConflictChanged}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	defer s.runEnded(ctx, sourceID, false)
	ctx, stop := s.trackImport(ctx, sourceID)
	defer stop()
	refuse := func(cause error) (int64, error) {
		return run.id, errors.Join(cause, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
	}
	// The rules may still change between that transaction and the source read here.
	if src.RulesRev != hd.RulesRev {
		return refuse(&model.LiveConflictError{Reason: model.LiveConflictChanged})
	}
	lr := &listRead{list: hd.List, base: hd.Base, hostMis: hd.HostMis}
	ex, locks, favs, err := s.readState(ctx, sourceID)
	if err != nil {
		return refuse(err)
	}
	pl := s.compare(lr.list, lr.account(), guardTargets(storedTargets(src.targets)), ex, locks, favs)
	pl.hostMis = lr.hostMis
	validators := &liveq.SetLiveSourceValidatorsParams{ID: sourceID, Etag: nullString(hd.ETag), LastModified: nullString(hd.LastModified), ContentSha256: nullString(hd.SHA256)}
	if err := s.apply(ctx, sourceID, src.LiveSource, pl, run, validators); err != nil {
		if errors.Is(err, errRulesChanged) {
			return refuse(&model.LiveConflictError{Reason: model.LiveConflictChanged})
		}
		return 0, errors.Join(err, s.failRun(context.WithoutCancel(ctx), run, codeInterrupted, 0, nil))
	}
	s.afterApply(ctx)
	return run.id, nil
}
