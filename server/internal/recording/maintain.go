package recording

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The daily upkeep of the recordings (concept 32 package 4c): the delete list (K32-T-18), the
// comparison with the folder and its daily check (K32-T-19, K32-S-01), the retention of the history
// (section 16.4) and the expired markers «abgesagt» (section 7.1). It runs as the job
// recording.maintain at the start of the server and once a day. It never deletes a recording by
// itself (K32-T-17): it deletes files only from the delete list, which only a profile with the right
// or the deletion of an account fills.

// JobMaintain is the job type of the upkeep.
const JobMaintain = "recording.maintain"

const (
	// maintainPriority is the rung of the upkeep, beside the other daily system jobs.
	maintainPriority = 4
	// maintainEvery is the default interval of its schedule: daily.
	maintainEvery = 24 * time.Hour
	// historyKeep is how long a row of the history is kept after its end (section 16.4).
	historyKeep = 400 * 24 * time.Hour
	// settingUnknown keeps what the last comparison found that the server did not create (JSON).
	settingUnknown = "recording.unknown"
)

// maintainStartDelay is when the upkeep runs after the start: soon, after the first round of the
// planner.
var maintainStartDelay = 2 * time.Minute

// RegisterTypes registers the job type of the upkeep.
func (s *Service) RegisterTypes(r *jobs.Registry) {
	r.Register(jobs.Type{
		Name: JobMaintain, Group: jobs.GroupSystem, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: maintainPriority, Handler: func(ctx context.Context, _ *jobs.Job) error { return s.Maintain(ctx) },
		Run: runMaintain, Every: maintainEvery, StartDelay: &maintainStartDelay,
	})
}

// runMaintain queues one upkeep with prio (Type.Run); a waiting one is raised to prio.
func runMaintain(ctx context.Context, q *jobs.Queue, prio int) ([]int64, error) {
	id, err := q.Enqueue(ctx, jobs.NewJob{Type: JobMaintain, Priority: prio, IdempotencyKey: JobMaintain,
		Payload: []byte(`{}`), MaxAttempts: 1})
	if err != nil {
		return nil, fmt.Errorf("enqueue %s: %w", JobMaintain, err)
	}
	if _, err := q.RaiseQueuedPriority(ctx, id, prio); err != nil {
		return nil, fmt.Errorf("raise %s: %w", JobMaintain, err)
	}
	return []int64{id}, nil
}

// Maintain is one upkeep: the delete list, the check of the folder and the comparison, the retention
// of the history and the expired markers. Each part runs even when one before it failed.
func (s *Service) Maintain(ctx context.Context) error {
	var errs []error
	if err := s.SweepDeletions(ctx); err != nil {
		errs = append(errs, fmt.Errorf("delete list: %w", err))
	}
	if err := s.Compare(ctx); err != nil {
		errs = append(errs, fmt.Errorf("comparison: %w", err))
	}
	now := s.now()
	q := recordingq.New(s.db.Write)
	if _, err := q.DeleteOldRecordingHistory(ctx, sql.NullInt64{Int64: now.Add(-historyKeep).UnixMilli(), Valid: true}); err != nil {
		errs = append(errs, fmt.Errorf("history: %w", err))
	}
	if _, err := q.DeleteExpiredMarkers(ctx, now.UnixMilli()); err != nil {
		errs = append(errs, fmt.Errorf("markers: %w", err))
	}
	return errors.Join(errs...)
}

// storedUnknown is the JSON of the setting recording.unknown: what the last comparison of the store
// found that the server did not create.
type storedUnknown struct {
	Store string `json:"store"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// Compare is the comparison of K32-T-19 and the daily check of the folder (K32-S-01): only for the
// recordings of the running mode in the store set now and only in the state ok. A recording without
// its file gets «Datei fehlt» (and loses it when the file is back), a size that differs is followed,
// and what the server did not create is counted, never deleted. In every other state nothing
// changes; a folder that is set but not usable is a storage problem for the administrators.
func (s *Service) Compare(ctx context.Context) error {
	st, err := s.settings(ctx)
	if err != nil || !st.folder.IsSet() || st.store == "" {
		return err
	}
	env, err := s.env(ctx, st.store)
	if err != nil {
		return err
	}
	state := recstore.StateOf(st.folder, recstore.Inspect(st.folder, env))
	s.observeState(state)
	switch state {
	case recstore.StateOK:
	case recstore.StateReadonly:
		return nil
	default:
		s.log.WarnContext(ctx, "recording folder not usable", "state", state)
		s.storageProblem(ctx, model.RecordingStorageUnavailable)
		return nil
	}
	survey, err := recstore.SurveyFolder(st.folder, env)
	if err != nil {
		return err
	}
	q := recordingq.New(s.db.Write)
	known := map[string]bool{}
	folders, err := q.ListKnownRecordingFolders(ctx, sql.NullString{String: st.store, Valid: true})
	if err != nil {
		return err
	}
	for _, f := range folders {
		known[recstore.RecordingPath(f.RecordingKey.String, f.PublicID)] = true
	}
	for _, origin := range []int64{0, 1} {
		list, err := q.ListRecordingDeletions(ctx, recordingq.ListRecordingDeletionsParams{SandboxOrigin: origin, StoreID: st.store})
		if err != nil {
			return err
		}
		for _, e := range list {
			known[e.RelPath] = true
		}
	}
	unknown := storedUnknown{Store: st.store, Files: survey.Unknown, Bytes: survey.UnknownBytes}
	for rel, found := range survey.Recordings {
		if known[rel] {
			unknown.Files += found.Unknown
			unknown.Bytes += found.UnknownBytes
		} else {
			unknown.Files++ // the whole folder, once
			unknown.Bytes += found.Bytes
		}
	}
	rows, err := q.ListStoredRecordings(ctx, recordingq.ListStoredRecordingsParams{
		StoreID: sql.NullString{String: st.store, Valid: true}, SandboxOrigin: flag(s.sandbox)})
	if err != nil {
		return err
	}
	now := s.now().UnixMilli()
	changed := 0
	for _, r := range rows {
		if !r.RecordingKey.Valid || !recstore.ValidKey(r.RecordingKey.String) {
			continue
		}
		found, ok := survey.Recordings[recstore.RecordingPath(r.RecordingKey.String, r.PublicID)]
		hasFile := ok && found.Size >= 0
		if !hasFile && r.FileMissing == 0 && !r.RelPath.Valid && r.Bytes == 0 {
			continue // ended without data: there is no file to miss
		}
		p := recordingq.SetRecordingFileParams{ID: r.ID, SandboxOrigin: flag(s.sandbox), Now: now, FileMissing: 1, Bytes: r.Bytes}
		if hasFile {
			p.FileMissing, p.Bytes = 0, found.Size
		}
		n, err := q.SetRecordingFile(ctx, p)
		if err != nil {
			return err
		}
		changed += int(n)
	}
	raw, err := json.Marshal(unknown)
	if err != nil {
		return err
	}
	if err := q.SetRecordingSetting(ctx, recordingq.SetRecordingSettingParams{Key: settingUnknown, Value: string(raw), Now: now}); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "recording folder compared", "recordings", len(rows), "changed", changed,
		"unknown_files", unknown.Files, "unknown_bytes", unknown.Bytes)
	return nil
}

// unknownOf reads what the last comparison of the store found that the server did not create.
func (s *Service) unknownOf(ctx context.Context, store string) (files int, bytes int64) {
	rows, err := recordingq.New(s.db.Read).ListRecordingSettings(ctx)
	if err != nil {
		return 0, 0
	}
	for _, r := range rows {
		var v storedUnknown
		if r.Key == settingUnknown && json.Unmarshal([]byte(r.Value), &v) == nil && v.Store == store && store != "" {
			return v.Files, v.Bytes
		}
	}
	return 0, 0
}

// --- the messages of section 15 ----------------------------------------------------------------

// Notifier sends the messages about the recordings (section 15): RecordingProblem stores the entry
// in the inbox of the profile given (none for 0) and sends the event of kind (recording_failed,
// recording_incomplete) to the channels of the account, without a title (K32-S-08);
// RecordingStorageProblem sends the event errors to the administrators, once an hour per cause.
type Notifier interface {
	RecordingProblem(ctx context.Context, accountID, profileID, recordingID int64, kind string) error
	RecordingStorageProblem(ctx context.Context, cause string) error
}

// WithNotifier sets the messages of section 15 (package notify).
func WithNotifier(n Notifier) Option { return func(s *Service) { s.notifier = n } }

// Kinds of the messages to an account (section 15).
const (
	NoticeFailed     = "recording_failed"
	NoticeIncomplete = "recording_incomplete"
)

// ended records the end of a recording of the running mode in its history (K32-T-51) and sends the
// messages of section 15: failed and incomplete to the account, a storage problem to the
// administrators.
func (s *Service) ended(ctx context.Context, row recordingq.Recording, state, reason string) {
	if err := recordingq.New(s.db.Write).RecordHistory(ctx, recordingq.RecordHistoryParams{Now: s.now().UnixMilli(), ID: row.ID}); err != nil {
		s.warn(ctx, "history not stored", row.ID, err)
	}
	s.storageProblem(ctx, reason)
	kind := ""
	switch state {
	case model.RecordingFailed:
		kind = NoticeFailed
	case model.RecordingIncomplete:
		kind = NoticeIncomplete
	}
	if kind == "" || s.notifier == nil || s.foreign(row) {
		return
	}
	profile, err := recordingq.New(s.db.Read).GetRecordingNoticeProfile(ctx, row.ID)
	if err != nil {
		s.warn(ctx, "message profile not read", row.ID, err)
		return
	}
	if err := s.notifier.RecordingProblem(ctx, row.AccountID, profile, row.ID, kind); err != nil {
		s.warn(ctx, "message not sent", row.ID, err)
	}
}

// storageProblem tells the administrators about a recording folder that is not available, a full
// disk or a write error (section 15); notify sends it at most once an hour per cause.
func (s *Service) storageProblem(ctx context.Context, reason string) {
	switch reason {
	case model.RecordingStorageUnavailable, model.RecordingDiskFull, model.RecordingWriteError:
	default:
		return
	}
	if s.notifier == nil {
		return
	}
	if err := s.notifier.RecordingStorageProblem(ctx, reason); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "recording storage message not sent", "cause", reason, "err", err)
	}
}
