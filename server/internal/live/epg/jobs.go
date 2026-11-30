package epg

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The job types of the EPG sources (09 11, AK-L-116, AK-L-224): the planner livetv.epg.poll every
// 15 minutes queues livetv.epg.import for every due source, delayed up to its time; an import runs
// in the pool epg with one worker, one per source at a time (key epg:<id>).

const (
	// JobPoll is the planner of the imports on a schedule.
	JobPoll = "livetv.epg.poll"
	// JobImport imports one EPG source.
	JobImport = "livetv.epg.import"
	// jobGroup is the group «Live-TV» of the job page (contract enum value livetv).
	jobGroup = jobs.Group("livetv")

	pollEvery      = 15 * time.Minute
	pollAhead      = pollEvery + jobs.SchedulerTick
	pollPriority   = 3
	importPriority = 3
	manualPriority = jobs.ManualPriority
	importAttempts = 3 // a run the server stopped runs again after its lease (AK-L-116)
)

// Triggers of an import (the payload).
const (
	triggerSchedule  = "schedule"
	triggerManual    = "manual"
	triggerCreate    = "create"
	triggerSettings  = "settings"
	triggerApplyHeld = "apply_held"
	triggerRebuild   = "rebuild"
	// TriggerMapping is an import after a change of the mapping or of the guide settings (09 2.3:
	// the cached file is read again, the source is not asked).
	TriggerMapping = "mapping"
)

// payload is the payload of JobImport. Reread reads the cached file without asking the source;
// Force applies the held file without the check against shrinking.
type payload struct {
	EPGSourceID  int64  `json:"epgSourceId"`
	Trigger      string `json:"trigger"`
	Reread       bool   `json:"reread,omitempty"`
	Force        bool   `json:"force,omitempty"`
	HeldImportID int64  `json:"heldImportId,omitempty"`
}

// RegisterJobs registers the two job types and the cleanup of epg.db (jobs.prune).
func (s *Service) RegisterJobs(r *jobs.Registry) {
	atStart := time.Duration(0) // sources due while the server was down run at once
	r.Register(jobs.Type{
		Name: JobPoll, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: pollPriority, Run: s.runPoll, Every: pollEvery, StartDelay: &atStart,
	})
	r.Register(jobs.Type{
		Name: JobImport, Group: jobGroup, Pool: jobs.PoolEPG, Trigger: jobs.TriggerEvent,
		Priority: importPriority, Handler: s.handleImport, Windowable: true,
	})
	r.Queue().AddPruneTask(s.Prune)
}

func importKey(id int64) string { return "epg:" + strconv.FormatInt(id, 10) }

// Reimport queues a new read of the cached file of every enabled source (a change of the
// mapping or of the preview and lookback, 09 2.3); epgSourceID 0 is every source.
func (s *Service) Reimport(ctx context.Context, epgSourceID int64) error {
	rows, err := s.read.ListLiveEPGSources(ctx)
	if err != nil {
		return fmt.Errorf("list live epg sources: %w", err)
	}
	for _, r := range rows {
		if r.Enabled == 0 || (epgSourceID != 0 && r.ID != epgSourceID) {
			continue
		}
		if _, err := s.enqueue(ctx, r.ID, payload{Trigger: TriggerMapping, Reread: true}, importPriority); err != nil {
			return err
		}
	}
	return nil
}

// enqueue queues an import of a source. A waiting import of the same source stays the one run:
// it takes the stronger wish (Force, a fetch over a reread) and the higher priority, and starts
// now.
func (s *Service) enqueue(ctx context.Context, id int64, p payload, prio int) (int64, error) {
	return s.enqueueAt(ctx, id, p, prio, 0)
}

func (s *Service) enqueueAt(ctx context.Context, id int64, p payload, prio int, delay time.Duration) (int64, error) {
	if s.queue == nil {
		return 0, errors.New("live epg: no job queue")
	}
	p.EPGSourceID = id
	raw, _ := json.Marshal(p)
	jobID, err := s.queue.Enqueue(ctx, jobs.NewJob{Type: JobImport, Priority: prio, IdempotencyKey: importKey(id), Payload: raw,
		Delay: delay, MaxAttempts: importAttempts})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobImport, err)
	}
	j, err := s.queue.Get(ctx, jobID)
	if err != nil || j.State != jobs.StateQueued {
		return jobID, err //nolint:nilerr // a running import keeps its payload
	}
	var old payload
	_ = json.Unmarshal(j.Payload, &old)
	merged := mergePayload(old, p)
	if merged != old {
		b, _ := json.Marshal(merged)
		if _, err := s.queue.SetQueuedPayload(ctx, jobID, b); err != nil {
			return 0, err
		}
	}
	if _, err := s.queue.RaiseQueuedPriority(ctx, jobID, prio); err != nil {
		return 0, err
	}
	if p.Trigger != triggerSchedule {
		if _, err := s.queue.PullQueuedForward(ctx, jobID); err != nil {
			return 0, err
		}
	} else if _, err := s.queue.PullQueuedForwardTo(ctx, jobID, s.now().Add(delay)); err != nil {
		return 0, err
	}
	return jobID, nil
}

// mergePayload joins two wishes for one run: a fetch wins over a reread, Force over both, and a
// run asked for by a person keeps its trigger before the planner's.
func mergePayload(old, p payload) payload {
	out := p
	if old.Trigger != "" && old.Trigger != triggerSchedule && p.Trigger == triggerSchedule {
		out.Trigger = old.Trigger
	}
	out.Reread = old.Reread && p.Reread
	out.Force = old.Force || p.Force
	if old.Force && !p.Force {
		out.HeldImportID, out.Trigger = old.HeldImportID, old.Trigger
	}
	return out
}

// runPoll is the Run of JobPoll: every enabled source with an interval due before the next run of
// the planner gets one import, delayed up to its time.
func (s *Service) runPoll(ctx context.Context, _ *jobs.Queue, prio int) ([]int64, error) {
	now := s.now()
	rows, err := s.read.ListDueLiveEPGSources(ctx, sql.NullInt64{Int64: now.Add(pollAhead).UnixMilli(), Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list due live epg sources: %w", err)
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		delay := max(time.UnixMilli(r.NextFetchAt.Int64).Sub(now), 0)
		id, err := s.enqueueAt(ctx, r.ID, payload{Trigger: triggerSchedule}, prio, delay)
		if err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// handleImport is the handler of JobImport. A run of the planner that is no longer due (a run by
// hand in between moved it, the interval changed) and a deleted source are skipped.
func (s *Service) handleImport(ctx context.Context, j *jobs.Job) error {
	var p payload
	if err := json.Unmarshal(j.Payload, &p); err != nil || p.EPGSourceID == 0 {
		return fmt.Errorf("%s: bad payload", JobImport)
	}
	src, err := s.read.GetLiveEPGSource(ctx, p.EPGSourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			jobs.Skip(ctx)
			return nil
		}
		return err
	}
	switch {
	case p.Trigger == triggerSchedule && (src.Enabled == 0 || !src.EveryMinutes.Valid || !src.NextFetchAt.Valid ||
		src.NextFetchAt.Int64 > s.nowMs()):
		jobs.Skip(ctx)
		return nil
	case src.Enabled == 0 && p.Trigger != triggerManual && p.Trigger != triggerApplyHeld:
		jobs.Skip(ctx)
		return nil
	}
	// From here on a wish for another run of this source (a change of the mapping, of the source
	// or of its targets) queues a job of its own instead of landing on this running one, which
	// has read its payload already (C1 of the review of stage 2). The pool epg has one worker, so
	// that job waits until this one ended.
	if j.ID != 0 && s.queue != nil {
		if _, err := s.queue.ReleaseRunningKey(ctx, j.ID, j.Payload); err != nil {
			return err
		}
	}
	err = s.RunImport(ctx, p.EPGSourceID, p)
	if errors.Is(err, model.ErrNotFound) {
		jobs.Skip(ctx)
		return nil
	}
	return err
}
