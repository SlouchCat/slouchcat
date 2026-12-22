package live

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Job types of live TV (concept 31 section 5.10).

// JobSourcesSync is the scheduled sync of the lists by address and of the Xtream logins.
const JobSourcesSync = "live.sources.sync"

const (
	// sourcesSyncPriority is below the scans (jobs ladder rung 4), as the radio's catalog sync.
	sourcesSyncPriority = 4
	// sourcesSyncEvery is the default interval of the schedule (5.10: daily, the schedule can be
	// changed on the jobs page).
	sourcesSyncEvery = 24 * time.Hour
)

// JobEpgLoad loads the programme data of every programme source, or of one (13.2).
const JobEpgLoad = "live.epg.load"

// epgLoadEvery is the default interval of the programme load (5.10: every 12 hours).
const epgLoadEvery = 12 * time.Hour

// sourcesSyncWindow is the window of the daily sync, 03:30 to 05:30 server time (before the radio's).
var sourcesSyncWindow = jobs.Window{Start: 3*60 + 30, End: 5*60 + 30}

// RegisterTypes registers the job types of live TV.
func (s *Service) RegisterTypes(r *jobs.Registry) {
	r.Register(jobs.Type{
		Name: JobSourcesSync, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: sourcesSyncPriority, Handler: s.handleSourcesSync, Run: runSourcesSync, Every: sourcesSyncEvery,
		Seed: func(context.Context) (jobs.ScheduleSeed, error) {
			w := sourcesSyncWindow
			return jobs.ScheduleSeed{Enabled: true, Window: &w}, nil
		},
	})
	r.Register(jobs.Type{
		Name: JobEpgLoad, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: sourcesSyncPriority, Handler: s.handleEpgLoad, Run: runEpgLoad, Every: epgLoadEvery,
	})
	r.Register(jobs.Type{
		Name: JobLogosFetch, Group: jobs.GroupMetadata, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: logosPriority, Handler: s.handleLogosFetch, Run: runLogosFetch, Every: logosEvery,
	})
}

// runEpgLoad queues one scheduled programme load with prio (Type.Run).
func runEpgLoad(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	id, err := enqueueEpgLoad(ctx, q, prio, false, 0)
	if err != nil {
		return nil, err
	}
	return []int64{id}, nil
}

// epgLoadPayload says whether the administrator started the load (refreshLiveEpg,
// refreshLiveEpgSource): then the programme sources are fetched anew; SourceID, if not 0, is the
// one programme source of the load.
type epgLoadPayload struct {
	ByHand   bool  `json:"byHand,omitempty"`
	SourceID int64 `json:"sourceId,omitempty"`
}

// enqueueEpgLoad queues a programme load: of every source, or of sourceID with a key of its own,
// so loads of different sources wait side by side and a second one of the same source is not
// queued while one waits or runs.
func enqueueEpgLoad(ctx context.Context, q *jobs.Queue, prio int, byHand bool, sourceID int64) (int64, error) {
	payload, err := json.Marshal(epgLoadPayload{ByHand: byHand, SourceID: sourceID})
	if err != nil {
		return 0, fmt.Errorf("payload %s: %w", JobEpgLoad, err)
	}
	key := JobEpgLoad
	switch {
	case sourceID != 0:
		key += ".source." + strconv.FormatInt(sourceID, 10)
	case byHand:
		key += ".byhand"
	}
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobEpgLoad, Priority: prio, IdempotencyKey: key, Payload: payload, MaxAttempts: 1})
	if err != nil {
		return 0, fmt.Errorf("enqueue %s: %w", JobEpgLoad, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return 0, fmt.Errorf("raise %s: %w", JobEpgLoad, err)
	}
	return id, nil
}

// loadGuidesAfterSave is RefreshEpg after channels came into television (SaveLists): when a load by hand
// runs already, it may have read the channels before, so one more waits behind it under a key of its own.
// When both run, the later one still waits for guideMu and reads the channels after it.
func (s *Service) loadGuidesAfterSave(ctx context.Context) error {
	if s.o.queue == nil {
		return s.RefreshEpg(ctx)
	}
	active, err := s.o.queue.ListActive(ctx, JobEpgLoad)
	if err != nil {
		return fmt.Errorf("live: %w", err)
	}
	if !slices.ContainsFunc(active, func(j jobs.Job) bool {
		return j.IdempotencyKey == JobEpgLoad+".byhand" && j.State == jobs.StateRunning
	}) {
		return s.RefreshEpg(ctx)
	}
	if _, err := s.o.queue.Enqueue(ctx, jobs.NewJob{Type: JobEpgLoad, Priority: sourcesSyncPriority + 1, IdempotencyKey: JobEpgLoad + ".saved",
		Payload: []byte(`{"byHand":true}`), MaxAttempts: 1}); err != nil {
		return fmt.Errorf("live: enqueue %s: %w", JobEpgLoad, err)
	}
	return nil
}

func (s *Service) handleEpgLoad(ctx context.Context, j *jobs.Job) error {
	var p epgLoadPayload
	if j != nil && len(j.Payload) > 0 {
		_ = json.Unmarshal(j.Payload, &p) // written by enqueueEpgLoad; an unreadable one is a scheduled run
	}
	return s.loadGuides(ctx, p.ByHand, p.SourceID)
}

// runSourcesSync queues one sync with prio (Type.Run); a waiting one is raised to prio.
func runSourcesSync(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	// One attempt: a failed source waits for the next run; a provider is not asked again and
	// again (10.2).
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobSourcesSync, Priority: prio, IdempotencyKey: JobSourcesSync,
		Payload: []byte(`{}`), MaxAttempts: 1})
	if err != nil {
		return nil, fmt.Errorf("enqueue %s: %w", JobSourcesSync, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return nil, fmt.Errorf("raise %s: %w", JobSourcesSync, err)
	}
	return []int64{id}, nil
}

func (s *Service) handleSourcesSync(ctx context.Context, _ *jobs.Job) error {
	defer s.queueLogos(ctx) // new logo addresses (10.3)
	return s.syncScheduled(ctx)
}

// syncScheduled syncs every list by address and every Xtream login (9.3, with the protection
// rule; «Trotzdem übernehmen» only by hand). A login whose last state is a failed login or an
// ended account is not asked (10.2: no automatic retry). Sandbox mode changes nothing here
// (decision of 14 December 2026). The error of a failed source names only its id and problem code, never a text of the other side
// (5.10, K31-S-01).
func (s *Service) syncScheduled(ctx context.Context) error {
	rows, err := liveq.New(s.db.Read).ListLiveSourcesAdmin(ctx, 0)
	if err != nil {
		return fmt.Errorf("live: list sources: %w", err)
	}
	var failed []string
	for _, r := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case r.Kind == model.LiveSourceList && !r.FromFile:
		case r.Kind == model.LiveSourceXtream:
			if r.XtreamStatus.String == model.LiveXtreamLoginFailed || r.XtreamStatus.String == model.LiveXtreamExpired {
				continue
			}
		default:
			continue
		}
		_, err := s.refreshSource(ctx, r.ID, false, syncScheduled)
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			code := errorCode(err)
			if code == "" {
				code = "failed"
			}
			failed = append(failed, fmt.Sprintf("source %d: %s", r.ID, code))
			s.log.InfoContext(ctx, "live source not synced", "source_id", r.ID, "problem", code)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("live: %d sources not synced (%s)", len(failed), strings.Join(failed, ", "))
	}
	return nil
}
