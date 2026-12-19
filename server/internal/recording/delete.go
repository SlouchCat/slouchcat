package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// Deleting recordings (concept 32 package 4c, sections 6.6 and 9.4). A recording is deleted only
// when a profile with the right deletes it or its account is deleted (K32-T-17): there is no
// deletion after a time, after watching, at a full quota, for a new recording or at the end of a
// series. A delete runs in two steps (K32-T-18): one transaction marks the recording «wird
// gelöscht» and puts its place on the delete list; then the sweeper removes exactly its two files
// and its empty folder, and only then the row and the entry go.

// Kinds of an entry of the delete list.
const (
	deletionRecording = "recording"
	deletionAccount   = "account"
)

// sweepWait bounds one pass of the delete list in the background.
const sweepWait = 10 * time.Minute

// DeleteRecording answers deleteLiveRecording: the recording leaves the views and the quota at once,
// its files follow in the background (K32-T-18), and the planner looks again at what waits for
// space (K32-T-26).
//
// Errors: model.ErrNotFound for everything the profile may not see; model.ErrRecordingNotYours for
// a profile that neither ordered it nor is the primary profile (section 9.2);
// model.ErrRecordingActive while it is planned, waits or runs (it is cancelled or ended first);
// model.ErrSandbox for a recording of the other mode (section 17.2).
func (s *Service) DeleteRecording(ctx context.Context, r *http.Request, session model.Session, publicID string) error {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return err
	}
	if !canEdit(session, row) {
		return model.ErrRecordingNotYours
	}
	// The order of section 9.6: recording_active before sandbox, sandbox last (H-1).
	switch row.State {
	case model.RecordingPlanned, model.RecordingWaiting, model.RecordingRunning:
		return model.ErrRecordingActive
	}
	if s.foreign(row) {
		return fmt.Errorf("recording: ordered in the other mode: %w", model.ErrSandbox)
	}
	gone, err := s.markDeleting(ctx, row.ID)
	if err != nil {
		return err
	}
	if !gone {
		// It moved on in between (it was deleted already): what the profile sees now decides.
		if _, err := s.visible(ctx, sc, publicID); err != nil {
			return err
		}
		return model.ErrRecordingActive
	}
	s.log.InfoContext(ctx, "recording deleted", "recording", row.ID, "account_id", row.AccountID)
	// Its playbacks end before the delete list removes the files (package 5b).
	s.endRecordingPlayback(row.ID)
	s.signal()
	s.kickSweep()
	return nil
}

// markDeleting is step 1 of a delete, in one transaction: a recording that was written into a store
// is marked «wird gelöscht» and its place goes on the delete list; one that never was loses its row
// at once. Its row of the history gets «gelöscht am» (K32-T-51). It reports false when the row did
// not have an end state any more.
func (s *Service) markDeleting(ctx context.Context, id int64) (bool, error) {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	row, err := q.GetRecording(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording: %w", err)
	}
	now, origin := s.now().UnixMilli(), flag(s.sandbox)
	if err := q.SetRecordingHistoryDeleted(ctx, recordingq.SetRecordingHistoryDeletedParams{
		Now: sql.NullInt64{Int64: now, Valid: true}, RecordingID: sql.NullInt64{Int64: id, Valid: true}}); err != nil {
		return false, fmt.Errorf("recording: history: %w", err)
	}
	var n int64
	if !row.StoreID.Valid {
		n, err = q.DeleteRecordingWithoutFiles(ctx, recordingq.DeleteRecordingWithoutFilesParams{ID: id, SandboxOrigin: origin})
	} else {
		var key string
		key, err = accountKeyIn(ctx, q, row.AccountID)
		if err == nil {
			err = q.InsertRecordingDeletion(ctx, recordingq.InsertRecordingDeletionParams{Kind: deletionRecording,
				StoreID: row.StoreID.String, RelPath: recstore.RecordingPath(key, row.PublicID), SandboxOrigin: origin, Now: now})
		}
		if err == nil {
			n, err = q.MarkRecordingDeleting(ctx, recordingq.MarkRecordingDeletingParams{Now: now, ID: id, SandboxOrigin: origin})
		}
	}
	if err != nil {
		return false, fmt.Errorf("recording: delete: %w", err)
	}
	if n != 1 {
		return false, nil
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("recording: commit: %w", err)
	}
	return true, nil
}

// accountKeyIn is the folder key of an account read through q. A recording written into a store
// has one; a key without the form of a key never becomes part of a path.
func accountKeyIn(ctx context.Context, q *recordingq.Queries, accountID int64) (string, error) {
	a, err := q.GetRecordingAccount(ctx, accountID)
	if err != nil {
		return "", fmt.Errorf("account: %w", err)
	}
	if !a.RecordingKey.Valid || !recstore.ValidKey(a.RecordingKey.String) {
		return "", fmt.Errorf("account %d: %w", accountID, recstore.ErrBadKey)
	}
	return a.RecordingKey.String, nil
}

// kickSweep works off the delete list in the background, once at a time; a kick while a pass runs
// makes one more pass after it.
func (s *Service) kickSweep() {
	s.pmu.Lock()
	if s.sweepClosed {
		s.pmu.Unlock()
		return
	}
	if s.sweeping {
		s.sweepAgain = true
		s.pmu.Unlock()
		return
	}
	s.sweeping = true
	s.sweeps.Add(1)
	s.pmu.Unlock()
	go func() {
		defer s.sweeps.Done()
		defer func() {
			if p := recover(); p != nil {
				s.log.Error("recording sweeper crashed", "panic", fmt.Sprintf("%T", p))
				s.pmu.Lock()
				s.sweeping = false
				s.pmu.Unlock()
			}
		}()
		for {
			ctx, cancel := context.WithTimeout(s.sweepCtx, sweepWait)
			if err := s.SweepDeletions(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn("recording delete list not worked off", "err", err)
			}
			cancel()
			s.pmu.Lock()
			if !s.sweepAgain || s.sweepClosed {
				s.sweeping = false
				s.pmu.Unlock()
				return
			}
			s.sweepAgain = false
			s.pmu.Unlock()
		}
	}()
}

// waitSweeps waits until stopBy for a pass of the delete list under way (Stop); what it leaves is
// done at the next start.
func (s *Service) waitSweeps(stopBy time.Time) {
	ended := make(chan struct{})
	go func() {
		s.sweeps.Wait()
		close(ended)
	}()
	limit := time.NewTimer(time.Until(stopBy))
	defer limit.Stop()
	select {
	case <-ended:
	case <-limit.C:
		s.log.Warn("recording delete list: the pass did not end in time")
	}
}

// sweepStopped reports that Stop has closed the delete list.
func (s *Service) sweepStopped() bool {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	return s.sweepClosed
}

// SweepDeletions works off the entries of the delete list of the running mode in the store set now
// (K32-T-18): for a recording its two files and its empty folder, then its row and the entry; for a
// deleted account its empty folder once none of its recordings is left on the list. An entry whose
// files cannot be deleted now (the folder is not ok, its marker does not match, an error of the
// disk) stays for the next pass; entries of another store or of the other mode are never touched.
// What stays in a folder that the server did not create counts among the unknown files.
func (s *Service) SweepDeletions(ctx context.Context) error {
	// The pass also ends with Stop (W-2), also when the job runs it.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.sweepCtx, cancel)()
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.sweepStopped() {
		return nil
	}
	st, err := s.settings(ctx)
	if err != nil || !st.folder.IsSet() || st.store == "" {
		return err
	}
	q := recordingq.New(s.db.Write)
	list, err := q.ListRecordingDeletions(ctx, recordingq.ListRecordingDeletionsParams{SandboxOrigin: flag(s.sandbox), StoreID: st.store})
	if err != nil || len(list) == 0 {
		return err
	}
	env, err := s.env(ctx, st.store)
	if err != nil {
		return err
	}
	sw := recstore.NewSweeper(st.folder, env)
	var errs []error
	for _, e := range list {
		if s.sweepStopped() {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.sweepEntryHook != nil {
			s.sweepEntryHook()
		}
		if s.sweepStopped() || ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.sweep(ctx, q, sw, e); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// sweep works off one entry.
func (s *Service) sweep(ctx context.Context, q *recordingq.Queries, sw recstore.Sweeper, e recordingq.RecordingDeletion) error {
	var swept recstore.Swept
	var err error
	switch e.Kind {
	case deletionRecording:
		if swept, err = sw.RemoveRecording(e.RelPath); err != nil {
			return fmt.Errorf("entry %d: %w", e.ID, err)
		}
		_, rec, _ := recstore.SplitRecordingPath(e.RelPath)
		if _, err := q.DeleteDeletedRecording(ctx, recordingq.DeleteDeletedRecordingParams{
			PublicID: rec, StoreID: sql.NullString{String: e.StoreID, Valid: true}}); err != nil {
			return fmt.Errorf("entry %d: row: %w", e.ID, err)
		}
	case deletionAccount:
		left, err := q.CountRecordingDeletionsBelow(ctx, recordingq.CountRecordingDeletionsBelowParams{StoreID: e.StoreID, Prefix: e.RelPath + "/"})
		if err != nil || left > 0 {
			return err // its recordings first
		}
		if swept, err = sw.RemoveAccount(e.RelPath); err != nil {
			return fmt.Errorf("entry %d: %w", e.ID, err)
		}
	default:
		return fmt.Errorf("entry %d: unknown kind", e.ID)
	}
	if _, err := q.DeleteRecordingDeletion(ctx, e.ID); err != nil {
		return fmt.Errorf("entry %d: %w", e.ID, err)
	}
	s.log.InfoContext(ctx, "recording files deleted", "entry", e.ID, "kind", e.Kind, "kept_unknown", swept.Kept)
	return nil
}

// observeState notes the state of the folder; when it becomes ok again the delete list is worked
// off (K32-T-18).
func (s *Service) observeState(st recstore.State) {
	s.pmu.Lock()
	again := st == recstore.StateOK && s.lastState != "" && s.lastState != recstore.StateOK
	s.lastState = st
	s.pmu.Unlock()
	if again {
		s.kickSweep()
	}
}

// folderOrigin is the one origin of the entry of an account folder in a store whose places carry the
// origins given (the list holds one entry per store and path): the running origin when it is among
// them, else the other one. Deterministic, never the order of a map (rest 2 of the review of 4c).
func folderOrigin(origins map[int64]bool, running int64) int64 {
	if origins[running] {
		return running
	}
	return 1 - running
}

// deletionsAtAccount puts the places of the recordings of an account that is being deleted on the
// delete list, and the folder of the account after them, in the transaction that deletes it (section
// 9.4). Places of the other mode go on the list with their origin and are never worked off here. The
// folder of the account goes on the list for every store of its places and for the store set now
// (store, in the running mode origin), also when it has no recording left (S-2): an account with a
// folder key may have a folder there.
func deletionsAtAccount(ctx context.Context, q *recordingq.Queries, accountID int64, store string, origin, now int64) (int, error) {
	places, err := q.ListAccountRecordingPlaces(ctx, accountID)
	if err != nil {
		return 0, err
	}
	if len(places) == 0 {
		a, err := q.GetRecordingAccount(ctx, accountID)
		if err != nil {
			return 0, fmt.Errorf("account: %w", err)
		}
		if !a.RecordingKey.Valid || !recstore.ValidKey(a.RecordingKey.String) || store == "" {
			return 0, nil // no folder key: the account never had a folder
		}
	}
	key, err := accountKeyIn(ctx, q, accountID)
	if err != nil {
		return 0, err
	}
	// The origins the places give for each store; the entry of the account folder of a store takes one
	// of them, the store set now the running origin only when its places give none.
	origins := map[string]map[int64]bool{}
	for _, p := range places {
		if !p.StoreID.Valid || !recstore.ValidKey(p.PublicID) {
			continue
		}
		if err := q.InsertRecordingDeletion(ctx, recordingq.InsertRecordingDeletionParams{Kind: deletionRecording,
			StoreID: p.StoreID.String, RelPath: recstore.RecordingPath(key, p.PublicID), SandboxOrigin: p.SandboxOrigin, Now: now}); err != nil {
			return 0, err
		}
		if origins[p.StoreID.String] == nil {
			origins[p.StoreID.String] = map[int64]bool{}
		}
		origins[p.StoreID.String][p.SandboxOrigin] = true
	}
	if store != "" && origins[store] == nil {
		origins[store] = map[int64]bool{origin: true}
	}
	for _, st := range slices.Sorted(maps.Keys(origins)) {
		if err := q.InsertRecordingDeletion(ctx, recordingq.InsertRecordingDeletionParams{Kind: deletionAccount,
			StoreID: st, RelPath: recstore.AccountPath(key), SandboxOrigin: folderOrigin(origins[st], origin), Now: now}); err != nil {
			return 0, err
		}
	}
	return len(places), nil
}
