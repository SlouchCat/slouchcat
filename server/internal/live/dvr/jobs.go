package dvr

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The two job types of the recordings (11 3.1, 8.2; 15 LA-23; interpretation Z-18): batch work
// only. The planner and the writers are no jobs, so pausing a job type never stops a recording
// (AK-L-288, T-1); a pause delays the retention and the purge only.

const (
	jobGroup          = jobs.Group("livetv")
	retentionEvery    = time.Hour
	retentionPriority = 3
	purgePriority     = 3
	purgeEvery        = time.Hour
)

// RegisterJobs registers livetv.dvr.retention (hourly) and livetv.dvr.purge (after every deletion
// and hourly; at the start at once, so rows a crash left in deleting go, AK-L-141).
func (s *Service) RegisterJobs(r *jobs.Registry) {
	atStart := time.Duration(0)
	r.Register(jobs.Type{Name: model.JobLiveDVRRetention, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: retentionPriority, Handler: s.handleRetention, Run: s.runType(model.JobLiveDVRRetention, retentionPriority),
		Every: retentionEvery})
	r.Register(jobs.Type{Name: model.JobLiveDVRPurge, Group: jobGroup, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: purgePriority, Handler: s.handlePurge, Run: s.runType(model.JobLiveDVRPurge, purgePriority), Every: purgeEvery,
		StartDelay: &atStart})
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
