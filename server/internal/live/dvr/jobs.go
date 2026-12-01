package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The job types of the recordings (11 2.1, 3.1, 8.2; 15 LA-23; interpretation Z-18 of stage 5):
// batch work only. The planner and the writers are no jobs, so pausing a job type never stops a
// recording (AK-L-288, T-1); a pause delays the retention, the purge and the appointments of the
// rules only (stage 6: livetv.dvr.expand).

const (
	jobGroup          = jobs.Group("livetv")
	retentionEvery    = time.Hour
	retentionPriority = 3
	purgePriority     = 3
	purgeEvery        = time.Hour
	expandPriority    = 4
	expandEvery       = 24 * time.Hour
	expandKey         = "dvr-expand" // several imports and the schedule, one run (11 2.1)
)

// RegisterJobs registers livetv.dvr.retention (hourly), livetv.dvr.purge (after every deletion
// and hourly; at the start at once, so rows a crash left in deleting go, AK-L-141) and
// livetv.dvr.expand (daily, and after every reconcile run through EnqueueExpand, 11 2.1).
func (s *Service) RegisterJobs(r *jobs.Registry) {
	atStart := time.Duration(0)
	r.Register(jobs.Type{Name: model.JobLiveDVRRetention, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: retentionPriority, Handler: s.handleRetention, Run: s.runType(model.JobLiveDVRRetention, retentionPriority),
		Every: retentionEvery})
	r.Register(jobs.Type{Name: model.JobLiveDVRPurge, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: purgePriority, Handler: s.handlePurge, Run: s.runType(model.JobLiveDVRPurge, purgePriority), Every: purgeEvery,
		StartDelay: &atStart})
	r.Register(jobs.Type{Name: model.JobLiveDVRExpand, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: expandPriority, Handler: s.handleExpand, Every: expandEvery,
		Run: func(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
			id, err := q.Enqueue(ctx, jobs.NewJob{Type: model.JobLiveDVRExpand, Priority: prio, IdempotencyKey: expandKey})
			if err != nil {
				return nil, err
			}
			return []int64{id}, nil
		}})
}

// runType is the Run of a schedule type whose run is one job of the same type.
func (s *Service) runType(name string, _ int) func(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	return func(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
		id, err := q.Enqueue(ctx, jobs.NewJob{Type: name, Priority: prio, IdempotencyKey: name})
		if err != nil {
			return nil, err
		}
		return []int64{id}, nil
	}
}

func (s *Service) handleRetention(ctx context.Context, _ *jobs.Job) error {
	n, err := s.Retention(ctx)
	if err == nil && n == 0 {
		jobs.Skip(ctx)
	}
	return err
}

func (s *Service) handlePurge(ctx context.Context, _ *jobs.Job) error {
	_, err := s.Purge(ctx)
	return err
}

// enqueuePurge queues one purge run (the key is the type: several deletions and the schedule, one
// run). Without a queue
// (tests) nothing is queued; a failure is logged and the hourly run catches up.
func (s *Service) enqueuePurge(ctx context.Context) {
	if s.o.Queue == nil {
		return
	}
	if _, err := s.o.Queue.Enqueue(ctx, jobs.NewJob{Type: model.JobLiveDVRPurge, Priority: purgePriority, IdempotencyKey: model.JobLiveDVRPurge}); err != nil {
		s.o.Logger.WarnContext(ctx, "queue live recording purge", "err", err)
	}
}

// handleExpand is the handler of livetv.dvr.expand. It gives up its key first, so an import that
// ends during the run queues one more.
func (s *Service) handleExpand(ctx context.Context, j *jobs.Job) error {
	if s.o.Queue != nil {
		if _, err := s.o.Queue.ReleaseRunningKey(ctx, j.ID, j.Payload); err != nil {
			return err
		}
	}
	return s.Expand(ctx)
}

// EnqueueExpand queues one run of livetv.dvr.expand (key dvr-expand): after the run of
// livetv.epg.reconcile (11 2.1, interpretation Z-24), so it never runs beside it. Without a queue
// (tests) nothing is queued; a failure is logged and the daily run catches up.
func (s *Service) EnqueueExpand(ctx context.Context) {
	if s.o.Queue == nil {
		return
	}
	if _, err := s.o.Queue.Enqueue(ctx, jobs.NewJob{Type: model.JobLiveDVRExpand, Priority: expandPriority,
		IdempotencyKey: expandKey}); err != nil {
		s.o.Logger.WarnContext(ctx, "queue live recording rules", "err", err)
	}
}
