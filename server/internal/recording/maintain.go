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
	// watchTimeKeep is how long the played time per quarter hour of recordings is kept, as for the
	// library and live TV (the K-5 report reaches 90 days back).
	watchTimeKeep = 90 * 24 * time.Hour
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
	r.Register(jobs.Type{
		Name: JobMatch, Group: jobs.GroupSystem, Pool: jobs.PoolGeneral, Trigger: jobs.TriggerSchedule,
		Priority: matchPriority, Handler: func(ctx context.Context, _ *jobs.Job) error { return s.Match(ctx) },
		Run: runMatch, Every: matchEvery, StartDelay: &matchStartDelay,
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
	// A folder that is not usable is no failure of the job (H-8): the entries wait for it, and the
	// comparison tells the administrators once.
	if err := s.SweepDeletions(ctx); err != nil && !folderWaits(err) {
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
	// The daily job is the once per 24 hours of the pruning of live TV (live/watchtime.go, H-1).
	if _, err := q.DeleteOldRecordingWatchTime(ctx, now.Add(-watchTimeKeep).UnixMilli()/quarterMs); err != nil {
		errs = append(errs, fmt.Errorf("watch time: %w", err))
	}
	if _, err := q.DeleteExpiredMarkers(ctx, now.UnixMilli()); err != nil {
		errs = append(errs, fmt.Errorf("markers: %w", err))
	}
	if err := s.repairHistory(ctx, q); err != nil {
		errs = append(errs, fmt.Errorf("history repair: %w", err))
	}
	if err := s.pruneImages(ctx); err != nil {
		errs = append(errs, fmt.Errorf("images: %w", err))
	}
	// The age ratings in the rating country of now (W-2 of the review of package 5a): completes a
	// recomputation after a change of the country that failed half way; no request to a service.
	if err := s.RatingCountryChanged(ctx); err != nil {
		errs = append(errs, fmt.Errorf("age ratings: %w", err))
	}
	return errors.Join(errs...)
}

// repairHistory gives a row of the history without an outcome the outcome of its recording that has
// ended, and removes one whose recording is gone (W-4): what an end that did not finish its
// transaction can no longer leave, but a database of an earlier build may hold.
func (s *Service) repairHistory(ctx context.Context, q *recordingq.Queries) error {
	ids, err := q.ListUnfinishedHistory(ctx, flag(s.sandbox))
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !id.Valid {
			continue
		}
		if err := q.RecordHistory(ctx, recordingq.RecordHistoryParams{Now: s.now().UnixMilli(), ID: id.Int64}); err != nil {
			return err
		}
	}
	_, err = q.DeleteOrphanHistory(ctx)
	return err
}

// folderWaits reports an error of the delete list that only says the folder is not usable now (not
// mounted, not ok, the folder of the other mode): every error it joins is one of them.
func folderWaits(err error) bool {
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		for _, e := range joined.Unwrap() {
			if !folderWaits(e) {
				return false
			}
		}
		return true
	}
	return errors.Is(err, recstore.ErrNotUsable) || errors.Is(err, model.ErrSandbox)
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
//
// It runs apart from the delete list (s.smu), so a folder being deleted is never counted as unknown.
// It reads the rows before it looks at the folder and changes only a row that is still as it was
// read (W-3): a recording that ends or is deleted meanwhile keeps what its end wrote; a running one
// is never looked at.
func (s *Service) Compare(ctx context.Context) error {
	s.smu.Lock()
	defer s.smu.Unlock()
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
	q := recordingq.New(s.db.Write)
	rows, err := q.ListStoredRecordings(ctx, recordingq.ListStoredRecordingsParams{
		StoreID: sql.NullString{String: st.store, Valid: true}, SandboxOrigin: flag(s.sandbox)})
	if err != nil {
		return err
	}
	knownBefore, err := s.knownFolders(ctx, q, st.store)
	if err != nil {
		return err
	}
	if s.compareHook != nil {
		s.compareHook()
	}
	survey, err := recstore.SurveyFolderKnowing(ctx, st.folder, env, knownBefore)
	if err != nil {
		return err
	}
	// Read again after the survey: a folder of a recording that began meanwhile is not unknown.
	known, err := s.knownFolders(ctx, q, st.store)
	if err != nil {
		return err
	}
	unknown := storedUnknown{Store: st.store, Files: survey.Unknown, Bytes: survey.UnknownBytes}
	for rel, found := range survey.Recordings {
		switch {
		case found.Unreadable:
			unknown.Files++ // a folder that cannot be read counts once (H-5)
		case known[rel]:
			unknown.Files += found.Unknown
			unknown.Bytes += found.UnknownBytes
		default:
			unknown.Files++ // the whole folder, once
			unknown.Bytes += found.Bytes
		}
	}
	now := s.now().UnixMilli()
	changed := 0
	for _, r := range rows {
		if !r.RecordingKey.Valid || !recstore.ValidKey(r.RecordingKey.String) {
			continue
		}
		found, ok := survey.Recordings[recstore.RecordingPath(r.RecordingKey.String, r.PublicID)]
		if ok && found.Unreadable {
			continue // nothing is known of its file
		}
		hasFile := ok && found.Size >= 0
		if !hasFile && r.FileMissing == 0 && !r.RelPath.Valid && r.Bytes == 0 {
			continue // ended without data: there is no file to miss
		}
		p := recordingq.SetRecordingFileParams{ID: r.ID, SandboxOrigin: flag(s.sandbox), Now: now, FileMissing: 1, Bytes: r.Bytes,
			SeenAt: r.UpdatedAt, SeenMissing: r.FileMissing, SeenBytes: r.Bytes}
		if hasFile {
			p.FileMissing, p.Bytes = 0, found.Size
		}
		if p.FileMissing == r.FileMissing && p.Bytes == r.Bytes {
			continue // nothing to write (H-6)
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

// knownFolders are the folders of the store the database knows: every recording of either origin
// and every entry of the delete list.
func (s *Service) knownFolders(ctx context.Context, q *recordingq.Queries, store string) (map[string]bool, error) {
	known := map[string]bool{}
	folders, err := q.ListKnownRecordingFolders(ctx, sql.NullString{String: store, Valid: true})
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		known[recstore.RecordingPath(f.RecordingKey.String, f.PublicID)] = true
	}
	for _, origin := range []int64{0, 1} {
		list, err := q.ListRecordingDeletions(ctx, recordingq.ListRecordingDeletionsParams{SandboxOrigin: origin, StoreID: store})
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			known[e.RelPath] = true
		}
	}
	return known, nil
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

// ended sends the messages of section 15 at the end of a recording, after the transaction that stored
// its end state and its history (K32-T-51): failed and incomplete to the account, a storage problem
// to the administrators.
func (s *Service) ended(ctx context.Context, row recordingq.Recording, state, reason string) {
	s.storageProblem(ctx, reason)
	// The end of a recording without a match tries once more (section 10.1); the job skips one
	// that has a match, and a recording of the other origin is never tried.
	if row.ProgrammeStart.Valid && !s.foreign(row) {
		s.queueMatch(ctx)
	}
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
