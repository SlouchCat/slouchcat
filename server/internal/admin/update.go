package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/updater"
	"github.com/slouchcat/slouchcat/server/internal/version"
)

// Update check of M8 (A-5, design 3.5). The job update.check reads the release manifest
// {"version", "url", "notes", "publishedAt"} (JSON, at most 64 KiB, 20 s), compares its version
// with the running one and stores the result in the setting update_state. The schedule update.check
// (concept 09) queues it 60 s after the start and then every UpdateInterval; its switch is the
// setting update_check_enabled (one value, two doors: this page and the jobs page). The check only
// reads the manifest; installing is a separate step an administrator starts through the updater
// companion (InstallUpdate, update_install.go, ADR 0024). A failed check of the job (the schedule or its
// retry) is tried again after 15 min, 1 h and 6 h (updateRetryDelays) through the one-off date of
// the schedule; after that the daily rhythm stands, and a success starts the sequence anew. A
// failed check by hand (CheckForUpdate) records its error only. Switched off (update_check_enabled "0") there is
// no job, no stored state and no notice.
const (
	JobUpdateCheck = "update.check"
	updateJobKey   = "update.check"
	// updatePriority puts the check before every scan, match, probe, image and segment job (the
	// priority ladder is in the package documentation of jobs). It reads one small file once a
	// day; at priority 1 it waited behind the keyframe indexes of a library import for days and
	// the administration showed a stale release.
	updatePriority = 8

	// UpdateInterval is the default interval of the schedule update.check; updateStartDelay its
	// start delay (the first row takes them, after that the table job_schedules is the source).
	UpdateInterval   = 24 * time.Hour
	updateStartDelay = 60 * time.Second
	updateTimeout    = 20 * time.Second
	maxManifestBytes = updater.MaxManifestBytes
)

// storedUpdate is the setting update_state (times in Unix ms).
type storedUpdate struct {
	LatestVersion string `json:"latestVersion,omitempty"`
	URL           string `json:"url,omitempty"`
	Notes         string `json:"notes,omitempty"`
	CheckedAt     int64  `json:"checkedAt,omitempty"`
	// LastSuccessAt is the last check that read the manifest; a failed check keeps it together
	// with the known release (contract 1.18.0).
	LastSuccessAt int64  `json:"lastSuccessAt,omitempty"`
	Error         string `json:"error,omitempty"`
	// Failures counts the failed checks of the job in a row (0 after a success); it picks the
	// retry delay.
	Failures int `json:"failures,omitempty"`
	// RetryAt is the one-off date the check set for its retry (Unix ms, 0: none); a date of the
	// schedule that differs is an administrator's.
	RetryAt int64 `json:"retryAt,omitempty"`
}

// updateRetryDelays are the waits after the first, second and third failed check in a row; later
// failures wait for the daily rhythm. The release manifest sits on GitHub, whose single hiccup
// (CT 190, 5 Nov 2026: a 10 s timeout one minute after the start) kept the stored release stale
// for a whole day.
var updateRetryDelays = [...]time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour}

// updateRetryDelay returns the wait before the retry after the failures-th failed check in a row;
// false when the daily rhythm takes over.
func updateRetryDelay(failures int) (time.Duration, bool) {
	if failures < 1 || failures > len(updateRetryDelays) {
		return 0, false
	}
	return updateRetryDelays[failures-1], true
}

// manifest is the release manifest.
type manifest struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"publishedAt"`
}

// updateCheck is the update part of the service.
type updateCheck struct {
	manifest string
	// channel is the release channel the manifest belongs to (config.UpdateChannel, concept 29
	// section 7); empty reads as stable.
	channel string
	client  *http.Client
	running sync.Mutex // one check at a time

	mu     sync.Mutex // guards loaded and notice, the cache of UpdateAvailable
	loaded bool
	notice *model.UpdateNotice
}

// WithUpdateCheck sets the release manifest (config.ManifestURL) and the HTTP client of the check
// (nil: a client with the 20 s timeout) and returns the receiver.
func (s *Service) WithUpdateCheck(manifestURL string, client *http.Client) *Service {
	if client == nil {
		client = &http.Client{Timeout: updateTimeout}
	}
	s.ops.update.manifest, s.ops.update.client = manifestURL, client
	return s
}

// WithUpdateChannel sets the release channel of the update check, "stable" or "candidate"
// (config.UpdateChannel, concept 29 section 7), which UpdateState reports; the manifest itself
// comes with WithUpdateCheck. It returns the receiver.
func (s *Service) WithUpdateChannel(channel string) *Service {
	s.ops.update.channel = channel
	return s
}

// updateChannel is the release channel UpdateState reports: stable unless set.
func (s *Service) updateChannel() string {
	if s.ops.update.channel == "" {
		return "stable"
	}
	return s.ops.update.channel
}

// RegisterTypes registers the job types of the administration on r (concept 09, ADR 0017):
// update.check is a schedule type of the group system, every UpdateInterval, 60 s after the start,
// switched by update_check_enabled.
func (s *Service) RegisterTypes(r *jobs.Registry) {
	delay := updateStartDelay
	r.Register(jobs.Type{
		Name: JobUpdateCheck, Group: jobs.GroupSystem, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: updatePriority, Handler: s.handleUpdateCheck, Run: s.runUpdateCheck,
		Every: UpdateInterval, StartDelay: &delay, Seed: s.updateSeed,
	})
}

// runUpdateCheck is the Run of the schedule update.check (jobs.Type): one job under the key
// update.check with prio, raised when it already waits. Switched off it queues nothing (the
// schedule is disabled then as well; this is the guard for a manual run).
func (s *Service) runUpdateCheck(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	on, err := s.updateCheckEnabled(ctx)
	if err != nil || !on {
		return nil, err
	}
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobUpdateCheck, Priority: prio, IdempotencyKey: updateJobKey, Payload: []byte(`{}`)})
	if err != nil {
		return nil, fmt.Errorf("enqueue %s: %w", JobUpdateCheck, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return nil, fmt.Errorf("raise %s: %w", JobUpdateCheck, err)
	}
	return []int64{id}, nil
}

// setUpdateCheckEnabled writes the switch of the update check from the jobs page (one value, two
// doors, concept 09 4.3), like UpdateSettings does: off deletes the stored state and the notice.
func (s *Service) setUpdateCheckEnabled(ctx context.Context, on bool) error {
	now := s.now().UnixMilli()
	if err := s.write.UpsertSetting(ctx, appq.UpsertSettingParams{Key: SettingUpdateCheckEnabled, Value: map[bool]string{true: "1", false: "0"}[on], Now: now}); err != nil {
		return fmt.Errorf("set update check: %w", err)
	}
	if !on {
		if err := s.write.DeleteSetting(ctx, SettingUpdateState); err != nil {
			return fmt.Errorf("clear update state: %w", err)
		}
	}
	s.forgetUpdateNotice()
	return nil
}

// updateSeed is the Seed of the schedule update.check: the switch of the setting and the time of
// the last check, so the first row after migration 00027 continues the daily rhythm.
func (s *Service) updateSeed(ctx context.Context) (jobs.ScheduleSeed, error) {
	on, err := s.updateCheckEnabled(ctx)
	if err != nil {
		return jobs.ScheduleSeed{}, err
	}
	seed := jobs.ScheduleSeed{Every: UpdateInterval, Enabled: on}
	if on {
		st, err := s.storedUpdate(ctx)
		if err != nil {
			return jobs.ScheduleSeed{}, err
		}
		if st.CheckedAt != 0 {
			seed.LastRun = time.UnixMilli(st.CheckedAt)
		}
	}
	return seed, nil
}

// handleUpdateCheck runs one check of the job. A failed read of the manifest is stored in the
// state and tried again through the one-off date of the schedule (updateRetryDelays), not by the
// queue; only a failure to store it is an error.
func (s *Service) handleUpdateCheck(ctx context.Context, _ *jobs.Job) error {
	on, err := s.updateCheckEnabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		jobs.Skip(ctx) // nothing to do while the check is switched off (concept 09, 6.2)
		return nil
	}
	_, err = s.checkUpdate(ctx, true)
	return err
}

// UpdateState returns the state of the update check (A-5) with the updater companion: whether it
// is reachable and the last install it reported (ADR 0024).
func (s *Service) UpdateState(ctx context.Context) (model.UpdateState, error) {
	out, err := s.checkState(ctx)
	if err != nil {
		return model.UpdateState{}, err
	}
	return s.withUpdaterState(ctx, out), nil
}

// checkState is the state of the update check alone, without asking the companion.
func (s *Service) checkState(ctx context.Context) (model.UpdateState, error) {
	on, err := s.updateCheckEnabled(ctx)
	if err != nil {
		return model.UpdateState{}, err
	}
	out := model.UpdateState{Enabled: on, CurrentVersion: s.version(), Channel: s.updateChannel()}
	out.Development = !isRelease(out.CurrentVersion)
	if !on {
		return out, nil
	}
	st, err := s.storedUpdate(ctx)
	if err != nil {
		return model.UpdateState{}, err
	}
	out.LatestVersion, out.URL, out.Notes, out.Error = st.LatestVersion, st.URL, st.Notes, st.Error
	// Only a plain release is offered, as the updater installs only one (ADR 0024, addendum of
	// 8 Nov 2026): a pre-release in the manifest is stored and shown, never offered.
	out.Available = st.URL != "" && !out.Development && updater.Newer(st.LatestVersion, out.CurrentVersion)
	if st.CheckedAt != 0 {
		t := time.UnixMilli(st.CheckedAt).UTC()
		out.CheckedAt = &t
	}
	if st.LastSuccessAt != 0 {
		t := time.UnixMilli(st.LastSuccessAt).UTC()
		out.LastSuccessAt = &t
	}
	return out, nil
}

// CheckForUpdate reads the release manifest now; a failure is reported in the state's Error
// (model.ErrUpdateCheckDisabled when the check is off). A failure by hand neither counts toward
// the retries of the job nor sets one.
func (s *Service) CheckForUpdate(ctx context.Context) (model.UpdateState, error) {
	on, err := s.updateCheckEnabled(ctx)
	if err != nil {
		return model.UpdateState{}, err
	}
	if !on {
		return model.UpdateState{}, model.ErrUpdateCheckDisabled
	}
	return s.checkUpdate(ctx, false)
}

// UpdateAvailable returns the header notice of the main account (SessionInfo.updateAvailable):
// the newer published version, or nil. It is answered from memory; a check or a change of the
// setting refreshes it.
func (s *Service) UpdateAvailable(ctx context.Context) *model.UpdateNotice {
	u := &s.ops.update
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.loaded {
		st, err := s.checkState(ctx)
		if err != nil {
			s.log.WarnContext(ctx, "read update state", "err", err)
			return nil
		}
		u.notice, u.loaded = noticeOf(st), true
	}
	if u.notice == nil {
		return nil
	}
	n := *u.notice
	return &n
}

func noticeOf(st model.UpdateState) *model.UpdateNotice {
	if !st.Available {
		return nil
	}
	return &model.UpdateNotice{Version: st.LatestVersion, URL: st.URL}
}

// forgetUpdateNotice makes UpdateAvailable read the state again.
func (s *Service) forgetUpdateNotice() {
	s.ops.update.mu.Lock()
	s.ops.update.loaded = false
	s.ops.update.mu.Unlock()
}

// checkUpdate reads the manifest, stores the result and returns the new state. A failed read keeps
// the last known release and records the error; one of the job (scheduled) counts in Failures and
// sets the retry. A success clears a retry still pending.
func (s *Service) checkUpdate(ctx context.Context, scheduled bool) (model.UpdateState, error) {
	s.ops.update.running.Lock()
	defer s.ops.update.running.Unlock()
	st, err := s.storedUpdate(ctx)
	if err != nil {
		return model.UpdateState{}, err
	}
	st.CheckedAt, st.Error = s.now().UnixMilli(), ""
	m, err := s.fetchManifest(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return model.UpdateState{}, ctx.Err()
		}
		st.Error = logging.RedactString(err.Error())
		if scheduled {
			if st.Failures < len(updateRetryDelays)+1 { // one past the last delay is enough
				st.Failures++
			}
			st.RetryAt = s.scheduleUpdateRetry(ctx, st.Failures, st.RetryAt)
		}
		s.log.WarnContext(ctx, "update check failed", "err", err, "failures", st.Failures, "scheduled", scheduled)
	} else {
		st.LatestVersion, st.URL, st.Notes, st.LastSuccessAt = m.Version, m.URL, m.Notes, st.CheckedAt
		if st.RetryAt != 0 {
			s.clearUpdateRetry(ctx, st.RetryAt)
		}
		st.Failures, st.RetryAt = 0, 0
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return model.UpdateState{}, fmt.Errorf("encode update state: %w", err)
	}
	if err := s.write.UpsertSetting(ctx, appq.UpsertSettingParams{Key: SettingUpdateState, Value: string(raw), Now: st.CheckedAt}); err != nil {
		return model.UpdateState{}, fmt.Errorf("store update state: %w", err)
	}
	s.forgetUpdateNotice()
	out, err := s.UpdateState(ctx)
	if err == nil && st.Error == "" {
		s.log.InfoContext(ctx, "update check done", "latest", st.LatestVersion, "available", out.Available)
	}
	return out, err
}

// scheduleUpdateRetry sets the one-off date of the schedule update.check to the retry after the
// failures-th failed check in a row and returns that date (Unix ms; 0 when none of ours is
// pending, pending the previous retry date). The date fires one run and clears itself without
// shifting the daily rhythm; a restart queues a check 60 s after the start anyway and goes on
// counting from the stored failures. A date an administrator set (any other than pending) stays
// when it comes before the retry, which it then stands in for; a later one gives way to the retry,
// the price of not needing a table of our own. A missing scheduler or row is no error
// (syncSchedule).
func (s *Service) scheduleUpdateRetry(ctx context.Context, failures int, pending int64) int64 {
	d, ok := updateRetryDelay(failures)
	if !ok || s.schedules == nil {
		return 0
	}
	retry := s.now().Add(d)
	cur, err := s.schedules.Schedule(ctx, JobUpdateCheck)
	if errors.Is(err, model.ErrNotFound) {
		return 0
	}
	if err != nil {
		s.log.WarnContext(ctx, "read schedule for the update retry", "job_type", JobUpdateCheck, "err", err)
		return 0
	}
	if !cur.OnceAt.IsZero() && cur.OnceAt.UnixMilli() != pending && !cur.OnceAt.After(retry) {
		s.log.InfoContext(ctx, "update check retry left to the one-off date", "once_at", cur.OnceAt.UTC(), "failures", failures)
		return 0
	}
	at := retry.In(s.schedules.Location()).Format(jobs.OnceLayout)
	got, err := s.schedules.UpdateSchedule(ctx, JobUpdateCheck, jobs.ScheduleUpdate{OnceLocal: &at})
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			s.log.WarnContext(ctx, "sync schedule with the setting", "job_type", JobUpdateCheck, "err", err)
		}
		return 0
	}
	s.log.InfoContext(ctx, "update check retry requested", "after", d, "failures", failures)
	return got.OnceAt.UnixMilli()
}

// clearUpdateRetry clears the one-off date of the schedule update.check when it is still the
// retry the check set (pending, Unix ms); a date that fired or one an administrator set since
// stays.
func (s *Service) clearUpdateRetry(ctx context.Context, pending int64) {
	if s.schedules == nil {
		return
	}
	cur, err := s.schedules.Schedule(ctx, JobUpdateCheck)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			s.log.WarnContext(ctx, "read schedule for the update retry", "job_type", JobUpdateCheck, "err", err)
		}
		return
	}
	if cur.OnceAt.IsZero() || cur.OnceAt.UnixMilli() != pending {
		return
	}
	s.syncSchedule(ctx, JobUpdateCheck, jobs.ScheduleUpdate{ClearOnce: true})
}

// errManifest marks a manifest that arrived but is not usable.
var errManifest = errors.New("release manifest invalid")

// fetchManifest reads and checks the release manifest.
func (s *Service) fetchManifest(ctx context.Context) (manifest, error) {
	u := &s.ops.update
	if u.manifest == "" || u.client == nil {
		return manifest{}, errors.New("no release manifest configured")
	}
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	body, err := updater.FetchManifest(ctx, u.client, u.manifest, "Slouchcat/"+s.version())
	if se := (*updater.StatusError)(nil); errors.As(err, &se) {
		return manifest{}, fmt.Errorf("release manifest: status %d", se.Code)
	}
	if err != nil {
		return manifest{}, fmt.Errorf("release manifest unreachable: %w", err)
	}
	if len(body) > maxManifestBytes {
		return manifest{}, fmt.Errorf("%w: larger than 64 KiB", errManifest)
	}
	var m manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return manifest{}, fmt.Errorf("%w: not JSON", errManifest)
	}
	if _, ok := version.Parse(m.Version); !ok {
		return manifest{}, fmt.Errorf("%w: version %q", errManifest, truncateRunes(m.Version, 40))
	}
	if p, err := url.Parse(m.URL); err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" {
		return manifest{}, fmt.Errorf("%w: url", errManifest)
	}
	return m, nil
}

// storedUpdate reads update_state; zero when absent or unreadable.
func (s *Service) storedUpdate(ctx context.Context) (storedUpdate, error) {
	raw, ok, err := s.setting(ctx, SettingUpdateState)
	if err != nil || !ok {
		return storedUpdate{}, err
	}
	var st storedUpdate
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		s.log.WarnContext(ctx, "stored update state unreadable", "err", err)
		return storedUpdate{}, nil
	}
	return st, nil
}

// updateCheckEnabled reads update_check_enabled; on unless "0".
func (s *Service) updateCheckEnabled(ctx context.Context) (bool, error) {
	v, _, err := s.setting(ctx, SettingUpdateCheckEnabled)
	return v != "0", err
}

// version is the running version; "dev" without one.
func (s *Service) version() string {
	if v := s.ops.system.Version; v != "" {
		return v
	}
	return "dev"
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// isRelease reports whether v is a semantic version, with or without the suffix `git describe`
// adds to a tag. A bare commit id, an image tag or "dev" is a development build: it is not older
// than any release, it is simply not comparable, and the state says so (UpdateState.Development)
// instead of asking for an update that may be older than what runs.
func isRelease(v string) bool {
	_, ok := version.Parse(v)
	return ok
}
