package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Handler runs one job. It must be idempotent (see the package documentation) and return when
// ctx is cancelled.
type Handler func(ctx context.Context, j *Job) error

// finishTimeout bounds the database update after a handler returned, also during shutdown.
const finishTimeout = 5 * time.Second

// Worker claims jobs of its registered types and runs them one at a time. Run several workers
// for parallelism.
type Worker struct {
	queue     *Queue
	id        string
	log       *slog.Logger
	handlers  map[string]Handler
	poll      time.Duration
	heartbeat time.Duration
	// onFinalFailure are told about a job that failed its last attempt (notify.JobFailed, M8;
	// the activity log, concept 11), in the order they were registered.
	onFinalFailure []func(ctx context.Context, j Job, err error)
	// runs is the list of running jobs the registry keeps (Registry.Attach); nil without one.
	runs *runList
}

// NewWorker returns a worker with the unique id that claims from q.
func NewWorker(q *Queue, id string, log *slog.Logger) *Worker {
	return &Worker{
		queue:     q,
		id:        id,
		log:       log.With("worker", id),
		handlers:  map[string]Handler{},
		poll:      time.Second,
		heartbeat: HeartbeatInterval,
	}
}

// Handle registers h for jobs of type typ. Call it before Run.
func (w *Worker) Handle(typ string, h Handler) {
	w.handlers[typ] = h
}

// Handlers returns the job types the worker claims, sorted.
func (w *Worker) Handlers() []string {
	return slices.Sorted(maps.Keys(w.handlers))
}

// OnFinalFailure registers fn, called after a job failed its last attempt and ended in state
// failed (notify.JobFailed reports it to the main account, M8; admin.RecordJobFailure counts it in
// the activity log, concept 11). Every registered fn runs, in order. Call it before Run. fn runs on
// the worker's goroutine under a short context; a job whose lease expired after its last attempt
// is failed by the next Claim and not reported.
func (w *Worker) OnFinalFailure(fn func(ctx context.Context, j Job, err error)) {
	w.onFinalFailure = append(w.onFinalFailure, fn)
}

// Run claims and runs jobs until ctx is cancelled. On cancellation the running handler sees its
// context cancelled; an interrupted job goes back to the queue without counting the attempt.
func (w *Worker) Run(ctx context.Context) {
	types := slices.Sorted(maps.Keys(w.handlers))
	for ctx.Err() == nil {
		job, err := w.queue.Claim(ctx, w.id, types)
		if err != nil && ctx.Err() == nil {
			w.log.Error("claim job", "err", err)
		}
		if job == nil {
			select {
			case <-ctx.Done():
			case <-time.After(w.poll):
			}
			continue
		}
		w.run(ctx, job)
	}
}

func (w *Worker) run(ctx context.Context, job *Job) {
	log := w.log.With("job_id", job.ID, "job_type", job.Type, "attempt", job.Attempts)
	// The job context carries a cause: the pause of the type (ErrPaused, Registry.Pause) or a
	// cancel (ErrCancelled) end it at once through the run list; the heartbeat is the fallback.
	jobCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	rep := newReporter(w.queue, w.id, job.ID, log)
	if w.runs != nil {
		w.runs.add(job.ID, job.Type, job.OverridesPause, cancel, rep)
		defer w.runs.remove(job.ID)
	}
	handlerCtx := context.WithValue(jobCtx, reporterKey{}, rep)

	var leaseLost atomic.Bool
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(w.heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				rep.flush(jobCtx)
				err := w.queue.Heartbeat(jobCtx, w.id, job.ID)
				if errors.Is(err, ErrLeaseLost) {
					log.Info("job lease lost, stopping handler")
					leaseLost.Store(true)
					cancel(ErrLeaseLost)
					return
				}
				if err != nil && jobCtx.Err() == nil {
					log.Warn("heartbeat", "err", err)
				}
				// A pause set while this run held an old lease (restart) is noticed here; a run
				// with override_pause keeps running (concept 14, 6.5).
				if job.OverridesPause {
					continue
				}
				if paused, perr := w.queue.TypePaused(jobCtx, job.Type); perr == nil && paused {
					cancel(ErrPaused)
					return
				}
			}
		}
	}()

	start := time.Now()
	err := w.call(handlerCtx, job)
	cancel(nil)
	<-heartbeatDone

	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer fcancel()
	rep.flush(fctx)
	rep.stop()
	var ferr error
	var later *RetryLaterError
	switch {
	case leaseLost.Load():
		return
	case errors.Is(context.Cause(jobCtx), ErrPaused):
		// Always a release, whatever the handler returned (concept 09 6.3): the pause must not
		// use an attempt, and a handler that returns nil after the cancel has not finished.
		log.Info("job paused, released to the queue", "duration", time.Since(start))
		ferr = w.queue.Release(fctx, w.id, job.ID)
	case errors.Is(context.Cause(jobCtx), ErrCancelled):
		log.Info("job cancelled", "duration", time.Since(start))
		return // the row is cancelled already
	case err != nil && ctx.Err() != nil:
		log.Info("job interrupted by shutdown, released")
		ferr = w.queue.Release(fctx, w.id, job.ID)
	case errors.Is(err, model.ErrSandbox):
		// Sandbox mode refused what the job would send or change outside the server (concept 29
		// 8.1, ADR 0057): a skipped run, not a failure; no retry and no failure hook.
		log.Info("job skipped in sandbox mode", "err", err, "duration", time.Since(start))
		ferr = w.queue.MarkSkipped(fctx, w.id, job.ID)
		if ferr == nil {
			ferr = w.queue.Complete(fctx, w.id, job.ID)
		}
	case errors.As(err, &later):
		log.Info("job deferred", "reason", later.Reason, "after", later.After)
		ferr = w.queue.Defer(fctx, w.id, job.ID, later.After)
	case err != nil:
		log.Warn("job failed", "err", err, "duration", time.Since(start))
		ferr = w.queue.Fail(fctx, w.id, job, err)
		if ferr == nil && (job.Attempts >= job.MaxAttempts || isFinal(err)) {
			for _, fn := range w.onFinalFailure {
				fn(fctx, *job, err)
			}
		}
	default:
		log.Info("job done", "duration", time.Since(start))
		ferr = w.queue.Complete(fctx, w.id, job.ID)
	}
	if ferr != nil && !errors.Is(ferr, ErrLeaseLost) {
		log.Error("finish job", "err", ferr)
	}
}

// call runs the handler and turns a panic into an error.
func (w *Worker) call(ctx context.Context, job *Job) (err error) {
	h, ok := w.handlers[job.Type]
	if !ok {
		return fmt.Errorf("no handler for job type %q", job.Type)
	}
	defer func() {
		if r := recover(); r != nil {
			w.log.Error("job handler panicked", "job_id", job.ID, "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h(ctx, job)
}
