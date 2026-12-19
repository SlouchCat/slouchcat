package recording

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// stored adds a completed recording of account 1 with its two files in the folder (size bytes in
// the file) and returns its public id and its folder.
func (e *planEnv) stored(n int, profile int64, size int, set map[string]any) (string, string) {
	e.t.Helper()
	key, err := e.svc.AccountKey(e.ctx, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	end := time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)
	cols := map[string]any{"profile_id": profile, "store_id": e.store, "started_at": end.Add(-time.Hour).UnixMilli(),
		"ended_at": end.UnixMilli(), "bytes": size}
	for k, v := range set {
		cols[k] = v
	}
	id := e.insert(n, model.RecordingCompleted, end.Add(-time.Hour), end, cols)
	e.exec(`UPDATE recordings SET rel_path = ? WHERE public_id = ?`, recstore.RecordingPath(key, id), id)
	dir := filepath.Join(e.media, "tv", recstore.AccountsDir, key, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		e.t.Fatal(err)
	}
	for name, b := range map[string][]byte{recstore.FileName: bytes.Repeat([]byte{0x47}, size), recstore.IndexName: []byte("idx")} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			e.t.Fatal(err)
		}
	}
	e.exec(`INSERT INTO recording_history (account_id, recording_id, channel_id, channel_name, kind, outcome, ended_at, created_at, updated_at)
		SELECT account_id, id, channel_id, channel_name, kind, state, ended_at, 1, 1 FROM recordings WHERE public_id = ?`, id)
	return id, dir
}

// sweep works off the delete list and waits for a pass in the background.
func (e *planEnv) sweep() error {
	e.t.Helper()
	e.svc.sweeps.Wait()
	return e.svc.SweepDeletions(e.ctx)
}

func gone(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err != nil
}

// A delete (K32-T-17, K32-T-18): the recording leaves the view and the quota at once, then exactly
// its two files and its folder go, then its row and the entry; its history keeps a row with
// «gelöscht am»; the folder of the account stays.
func TestDeleteRecordingRemovesFilesThenRowAndEntry(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 2*188, nil)
	st, _ := e.svc.settings(e.ctx)
	q := recordingq.New(e.db.Write)
	if used, _, _ := usageOf(e.ctx, q, 1, st); used != 2*188 {
		t.Fatalf("used %d before", used)
	}
	// Step 1 alone, as after a crash right after the transaction.
	if ok, err := e.svc.markDeleting(e.ctx, e.row(id).id); err != nil || !ok {
		t.Fatalf("markDeleting = %v, %v", ok, err)
	}
	if used, _, _ := usageOf(e.ctx, q, 1, st); used != 0 {
		t.Errorf("used %d at once after the transaction, want 0", used)
	}
	if _, err := e.svc.Recording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("the recording is still visible: %v", err)
	}
	if e.count(`SELECT count(*) FROM recording_deletions`) != 1 || gone(t, filepath.Join(dir, recstore.FileName)) {
		t.Fatal("the entry or the files are missing after step 1")
	}
	if n := e.count(`SELECT count(*) FROM recording_history WHERE deleted_at IS NOT NULL`); n != 1 {
		t.Errorf("history rows with a deletion time: %d", n)
	}
	// The next pass (after a restart: a service of its own) finishes the delete.
	next := New(e.db, e.svc.log, WithBrowseRoots(e.svc.roots), WithServerFolders(e.svc.config, e.svc.cache, e.svc.pause))
	if err := next.SweepDeletions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if !gone(t, dir) || gone(t, filepath.Dir(dir)) {
		t.Errorf("recording folder gone %v, account folder gone %v", gone(t, dir), gone(t, filepath.Dir(dir)))
	}
	if e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Error("the row or the entry stayed")
	}
	if n := e.count(`SELECT count(*) FROM recording_history WHERE recording_id IS NULL AND deleted_at IS NOT NULL`); n != 1 {
		t.Errorf("the history row: %d", n)
	}
}

// DeleteRecording runs both steps: the files go in the background, and the planner is woken for
// what waits for space (K32-T-26).
func TestDeleteRecordingWakesThePlannerAndSweeps(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	select {
	case <-e.svc.wake:
	default:
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.svc.wake:
	default:
		t.Error("the planner was not woken")
	}
	e.svc.sweeps.Wait()
	if !gone(t, dir) || e.row(id).found {
		t.Errorf("after the delete: folder gone %v, row %+v", gone(t, dir), e.row(id))
	}
}

// After Stop no pass of the delete list begins: the recording is marked and its entry waits for the
// next start, and the files stay where they are.
func TestDeleteRecordingAfterStopLeavesTheListForTheNextStart(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	e.svc.Stop()
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	e.svc.sweeps.Wait()
	if gone(t, dir) || !e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 1 {
		t.Errorf("after a delete past Stop: folder gone %v, row %+v", gone(t, dir), e.row(id))
	}
	// A stopped service works off nothing any more (W-2); the next start does.
	if err := e.svc.SweepDeletions(e.ctx); err != nil || gone(t, dir) {
		t.Errorf("a pass after Stop: %v, folder gone %v", err, gone(t, dir))
	}
	next := New(e.db, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}))
	if err := next.SweepDeletions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if !gone(t, dir) || e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Errorf("after the next pass: folder gone %v, row %+v", gone(t, dir), e.row(id))
	}
}

// The quota freed by a delete lets a recording that waits for it begin (K32-T-26).
func TestDeleteRecordingLetsAWaitingRecordingBegin(t *testing.T) {
	e := newPlanEnv(t, false)
	e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
	id, _ := e.stored(1, pPrimary, 188, map[string]any{"bytes": int64(2) << 30})
	now := time.Now()
	waiting := e.insert(2, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"reason": model.RecordingQuota})
	if admitted, reached, err := e.svc.admit(e.ctx, e.row(waiting).id, 1, e.store); err != nil || admitted || !reached {
		t.Fatalf("before: admitted %v reached %v %v", admitted, reached, err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if admitted, _, err := e.svc.admit(e.ctx, e.row(waiting).id, 1, e.store); err != nil || !admitted {
		t.Errorf("after the delete: admitted %v, %v", admitted, err)
	}
	e.svc.sweeps.Wait()
}

// The rights of section 9.2: the profile that ordered it and the primary profile delete; another
// profile of the account gets 403; another account and a profile that may not see it get 404, and
// nothing changes.
func TestDeleteRecordingRights(t *testing.T) {
	e := newPlanEnv(t, false)
	mine, _ := e.stored(1, pSecond, 188, map[string]any{"age_rating": 6})
	adult, _ := e.stored(2, pPrimary, 188, map[string]any{"age_rating": 16})
	for _, tc := range []struct {
		profile int64
		id      string
		want    error
	}{
		{pGuest, mine, model.ErrNotFound},
		{pSix, adult, model.ErrNotFound},
		{pTwelve, mine, model.ErrRecordingNotYours},
		{pSecond, adult, model.ErrRecordingNotYours},
	} {
		if err := e.svc.DeleteRecording(e.ctx, nil, session(tc.profile), tc.id); !errors.Is(err, tc.want) {
			t.Errorf("profile %d: %v, want %v", tc.profile, err, tc.want)
		}
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE deleting = 0`); n != 2 {
		t.Fatalf("a refused delete changed a row: %d left", n)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pSecond), mine); err != nil {
		t.Errorf("the profile that ordered it: %v", err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), adult); err != nil {
		t.Errorf("the primary profile: %v", err)
	}
	e.svc.sweeps.Wait()
}

// A recording that is planned, waits or runs is not deleted (409 recording_active); one of the
// other mode neither (409 sandbox, section 17.2). Neither row changes.
func TestDeleteRecordingRefusesActiveAndForeign(t *testing.T) {
	e := newPlanEnv(t, true)
	now := time.Now()
	running := e.insert(1, model.RecordingRunning, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"sandbox_origin": 1})
	planned := e.insert(2, model.RecordingPlanned, now.Add(time.Hour), now.Add(2*time.Hour), map[string]any{"sandbox_origin": 1})
	foreign, dir := e.stored(3, pPrimary, 188, map[string]any{"sandbox_origin": 0})
	// Of the other mode and running: recording_active comes before sandbox (section 9.6, H-1).
	foreignRunning := e.insert(4, model.RecordingRunning, now.Add(-time.Minute), now.Add(time.Hour), map[string]any{"sandbox_origin": 0})
	for id, want := range map[string]error{running: model.ErrRecordingActive, planned: model.ErrRecordingActive, foreign: model.ErrSandbox,
		foreignRunning: model.ErrRecordingActive} {
		if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE deleting = 1`); n != 0 || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Error("a refused delete marked a row or listed a place")
	}
	if gone(t, filepath.Join(dir, recstore.FileName)) {
		t.Error("the file of the other mode was deleted")
	}
}

// A recording without a store (failed before it began) has nothing on disk: its row goes at once.
func TestDeleteRecordingWithoutFiles(t *testing.T) {
	e := newPlanEnv(t, false)
	end := time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)
	id := e.insert(1, model.RecordingFailed, end.Add(-time.Hour), end, map[string]any{"reason": model.RecordingMissed, "ended_at": end.UnixMilli()})
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Error("the row stayed or a place was listed")
	}
	e.svc.sweeps.Wait()
}

// A foreign file in the folder of the recording stays together with the folder; it counts as
// unknown. The row and the entry go.
func TestDeleteRecordingKeepsAForeignFile(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if err := e.sweep(); err != nil {
		t.Fatal(err)
	}
	if gone(t, filepath.Join(dir, "mine.txt")) || !gone(t, filepath.Join(dir, recstore.FileName)) || !gone(t, filepath.Join(dir, recstore.IndexName)) {
		t.Error("the foreign file went, or a file of the recording stayed")
	}
	if e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Error("the row or the entry stayed")
	}
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if set, _ := e.svc.Settings(e.ctx); set.UnknownFiles != 1 || set.UnknownBytes != 5 {
		t.Errorf("unknown %d files, %d bytes; want 1, 5", set.UnknownFiles, set.UnknownBytes)
	}
	if gone(t, filepath.Join(dir, "mine.txt")) {
		t.Error("the comparison deleted the unknown file")
	}
}

// A symlink in the place of the file is not followed: its target stays.
func TestDeleteRecordingFollowsNoSymlink(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	target := filepath.Join(e.base, "precious")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, recstore.FileName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, recstore.FileName)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if err := e.sweep(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "keep" {
		t.Errorf("the target of the symlink: %q, %v", b, err)
	}
	if gone(t, filepath.Join(dir, recstore.FileName)) {
		t.Error("the symlink went")
	}
}

// While the folder is missing (not mounted) the entry stays; once it is back and ok, the next pass
// deletes. A recording being deleted no longer holds the folder (section 6.7, decision on W-5 of the
// review of package 4c).
func TestDeleteRecordingWaitsForTheFolder(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	q := recordingq.New(e.db.Read)
	if n, _ := q.CountStoredRecordings(e.ctx, 0); n != 1 {
		t.Fatalf("stored recordings %d", n)
	}
	folder, moved := filepath.Join(e.media, "tv"), filepath.Join(e.base, "unmounted")
	if err := os.Rename(folder, moved); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if err := e.sweep(); err == nil {
		t.Error("a pass without the folder reports nothing")
	}
	if e.count(`SELECT count(*) FROM recording_deletions`) != 1 || !e.row(id).found {
		t.Fatal("the entry or the row went without the folder")
	}
	if n, _ := q.CountStoredRecordings(e.ctx, 0); n != 0 {
		t.Errorf("a recording being deleted still holds the folder: %d", n)
	}
	if _, err := e.svc.storage(e.ctx); err != nil { // the planner sees the folder missing
		t.Fatal(err)
	}
	if err := os.Rename(moved, folder); err != nil {
		t.Fatal(err)
	}
	// The planner sees the folder ok again and works the list off.
	if _, err := e.svc.storage(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.svc.sweeps.Wait()
	if !gone(t, dir) || e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Errorf("after the folder came back: folder gone %v, row %v", gone(t, dir), e.row(id).found)
	}
	if n, _ := q.CountStoredRecordings(e.ctx, 0); n != 0 {
		t.Errorf("the folder lock holds after the delete: %d", n)
	}
}

// A row whose file is missing still holds the folder (section 6.7): only a delete releases it.
func TestCountStoredRecordingsCountsRowsWithoutAFile(t *testing.T) {
	e := newPlanEnv(t, false)
	e.stored(1, pPrimary, 188, map[string]any{"file_missing": 1})
	if n, err := recordingq.New(e.db.Read).CountStoredRecordings(e.ctx, 0); err != nil || n != 1 {
		t.Errorf("stored recordings %d, %v", n, err)
	}
}

// TestSandboxRecordingDeleteKeepsOutOfProduction: a copy in sandbox mode on the folder of production
// (readonly) deletes nothing from the list, not even its own entries; the folder and the marker stay
// byte for byte the same, and the entry stays.
func TestSandboxRecordingDeleteKeepsOutOfProduction(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	marker := filepath.Join(e.media, "tv", recstore.MarkerName)
	before, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at)
		SELECT 'recording', store_id, rel_path, 1, 1 FROM recordings WHERE public_id = ?`, id)
	e.exec(`UPDATE recordings SET deleting = 1, sandbox_origin = 1 WHERE public_id = ?`, id)
	copySvc := New(e.db, e.svc.log, WithSandbox(true), WithBrowseRoots(e.svc.roots), WithServerFolders(e.svc.config, e.svc.cache, e.svc.pause))
	if err := copySvc.SweepDeletions(e.ctx); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("sweep on production: %v, want ErrSandbox", err)
	}
	if err := copySvc.Compare(e.ctx); err != nil {
		t.Errorf("compare on production: %v", err)
	}
	after, _ := os.ReadFile(marker)
	if gone(t, filepath.Join(dir, recstore.FileName)) || gone(t, filepath.Join(dir, recstore.IndexName)) || !bytes.Equal(before, after) {
		t.Error("the copy deleted in the folder of production or changed its marker")
	}
	if e.count(`SELECT count(*) FROM recording_deletions`) != 1 || !e.row(id).found {
		t.Error("the entry or the row went")
	}
}

// The deletion of an account (section 9.4): in its transaction the places of its recordings and its
// folder go on the list, its rows go with it; after the commit, even after a restart, the files and
// the empty account folder go.
func TestAccountDeletionPutsItsFilesOnTheList(t *testing.T) {
	e := newPlanEnv(t, false)
	_, dir := e.stored(1, pPrimary, 188, nil)
	_, dir2 := e.stored(2, pSecond, 188, nil)
	tx, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := e.svc.AccountDeleting(e.ctx, 1, tx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DELETE FROM profiles WHERE account_id = 1`, `DELETE FROM accounts WHERE id = 1`} {
		if _, err := tx.ExecContext(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recording_deletions`); n != 3 {
		t.Fatalf("entries %d, want 3", n)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE account_id = 1`); n != 0 {
		t.Fatalf("rows %d", n)
	}
	// A restart before the after function: a service of its own works the list off.
	next := New(e.db, e.svc.log, WithBrowseRoots(e.svc.roots), WithServerFolders(e.svc.config, e.svc.cache, e.svc.pause))
	if err := next.SweepDeletions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if !gone(t, dir) || !gone(t, dir2) || !gone(t, filepath.Dir(dir)) {
		t.Errorf("gone: %v %v, account folder %v", gone(t, dir), gone(t, dir2), gone(t, filepath.Dir(dir)))
	}
	if n := e.count(`SELECT count(*) FROM recording_deletions`); n != 0 {
		t.Errorf("entries left %d", n)
	}
	after(e.ctx)
	e.svc.sweeps.Wait()
}

// No automatic deletion (K32-T-17): after time, after watching, at a full quota, for a new
// recording and at the end of a series a completed recording keeps its row and its files.
func TestNoAutomaticDeletion(t *testing.T) {
	for name, act := range map[string]func(e *planEnv, id string){
		"after time": func(e *planEnv, _ string) {
			e.svc.now = func() time.Time { return time.Now().Add(3 * 365 * 24 * time.Hour) }
			if err := e.svc.Maintain(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		},
		"after watching": func(e *planEnv, id string) {
			e.exec(`UPDATE recording_history SET played_ms = 7200000 WHERE recording_id = ?`, e.row(id).id)
			if err := e.svc.Maintain(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		},
		"at a full quota": func(e *planEnv, _ string) {
			e.exec(`UPDATE accounts SET recording_quota_gb = 1 WHERE id = 1`)
			e.exec(`UPDATE recordings SET bytes = ? WHERE account_id = 1`, int64(5)<<30)
			now := time.Now()
			w := e.insert(9, model.RecordingWaiting, now.Add(-time.Minute), now.Add(time.Hour), nil)
			if admitted, reached, err := e.svc.admit(e.ctx, e.row(w).id, 1, e.store); err != nil || admitted || !reached {
				e.t.Fatalf("admit %v %v %v", admitted, reached, err)
			}
			if err := e.svc.Maintain(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		},
		"for a new recording": func(e *planEnv, _ string) {
			e.order(pPrimary, chOne, e.programme(chOne, "Neu", time.Now().Add(time.Hour), time.Hour))
			if err := e.svc.Maintain(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		},
		"at the end of a series": func(e *planEnv, id string) {
			u := e.rule(pPrimary, chOne, e.episodeAt(chOne, "Serie", time.Now().Add(time.Hour), 1, 1, "e1", "s1"))
			e.exec(`UPDATE recordings SET kind = 'series', rule_id = (SELECT id FROM recording_rules WHERE public_id = ?) WHERE public_id = ?`, u.ID, id)
			if err := e.svc.DeleteRule(e.ctx, nil, session(pPrimary), u.ID); err != nil {
				e.t.Fatal(err)
			}
			if err := e.svc.Maintain(e.ctx); err != nil {
				e.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPlanEnv(t, false)
			id, dir := e.stored(1, pPrimary, 188, nil)
			act(e, id)
			e.svc.sweeps.Wait()
			if r := e.row(id); !r.found || r.state != model.RecordingCompleted {
				t.Errorf("the recording: %+v", r)
			}
			if gone(t, filepath.Join(dir, recstore.FileName)) || gone(t, filepath.Join(dir, recstore.IndexName)) {
				t.Error("a file of the recording went")
			}
			if e.count(`SELECT count(*) FROM recordings WHERE deleting = 1`)+e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
				t.Error("something was marked for deletion")
			}
		})
	}
}

// The comparison (K32-T-19): a missing file sets «Datei fehlt» (out of the quota), its return
// clears it; a size that differs is followed; a folder and a file the database does not know are
// counted and never deleted; a recording of the other mode is not touched.
func TestCompareFollowsTheFolder(t *testing.T) {
	e := newPlanEnv(t, false)
	missing, dirMissing := e.stored(1, pPrimary, 188, nil)
	resized, dirResized := e.stored(2, pPrimary, 188, nil)
	foreign, dirForeign := e.stored(3, pPrimary, 188, map[string]any{"sandbox_origin": 1})
	hidden := filepath.Join(dirMissing + "-hidden")
	if err := os.Rename(filepath.Join(dirMissing, recstore.FileName), hidden); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirResized, recstore.FileName), bytes.Repeat([]byte{0x47}, 3*188+10), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dirForeign, recstore.FileName)); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(filepath.Dir(dirMissing), newKey(t))
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray, recstore.FileName), make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	fileMissing := func(id string) int {
		return e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, id)
	}
	if fileMissing(missing) != 1 || fileMissing(resized) != 0 || fileMissing(foreign) != 0 {
		t.Errorf("file_missing: %d %d %d", fileMissing(missing), fileMissing(resized), fileMissing(foreign))
	}
	if r := e.row(resized); r.bytes != 3*188 {
		t.Errorf("size %d, want %d", r.bytes, 3*188)
	}
	st, _ := e.svc.settings(e.ctx)
	// The quota counts the resized one and the one of the other mode, not the missing one.
	if used, _, _ := usageOf(e.ctx, recordingq.New(e.db.Read), 1, st); used != 4*188 {
		t.Errorf("used %d: the missing one still counts", used)
	}
	if set, _ := e.svc.Settings(e.ctx); set.UnknownFiles != 2 || set.UnknownBytes != 100+188 {
		t.Errorf("unknown %d files, %d bytes", set.UnknownFiles, set.UnknownBytes)
	}
	if gone(t, filepath.Join(stray, recstore.FileName)) || gone(t, hidden) {
		t.Error("the comparison deleted something")
	}
	if err := os.Rename(hidden, filepath.Join(dirMissing, recstore.FileName)); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if fileMissing(missing) != 0 {
		t.Error("«Datei fehlt» stayed after the file came back")
	}
}

// In the state readonly the comparison changes nothing (K32-T-19): not the rows, not the counted
// unknown files, not the folder.
func TestCompareChangesNothingInReadonly(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	if err := os.Remove(filepath.Join(dir, recstore.FileName)); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE recordings SET sandbox_origin = 1 WHERE public_id = ?`, id)
	copySvc := New(e.db, e.svc.log, WithSandbox(true), WithBrowseRoots(e.svc.roots), WithServerFolders(e.svc.config, e.svc.cache, e.svc.pause))
	before := e.count(`SELECT count(*) FROM settings`)
	if err := copySvc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, id) != 0 || e.count(`SELECT count(*) FROM settings`) != before {
		t.Error("the comparison changed something in readonly")
	}
}

// An account whose recordings were all deleted before still has its folder; its deletion puts the
// empty folder on the list, and it goes (S-2 of the security review of package 4c, section 9.4).
func TestAccountDeletionRemovesAnEmptyAccountFolder(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	if err := e.sweep(); err != nil {
		t.Fatal(err)
	}
	acct := filepath.Dir(dir)
	if !gone(t, dir) || gone(t, acct) || e.count(`SELECT count(*) FROM recordings WHERE account_id = 1`) != 0 {
		t.Fatalf("before the deletion: recording gone %v, account folder gone %v", gone(t, dir), gone(t, acct))
	}
	tx, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := e.svc.AccountDeleting(e.ctx, 1, tx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DELETE FROM profiles WHERE account_id = 1`, `DELETE FROM accounts WHERE id = 1`} {
		if _, err := tx.ExecContext(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM recording_deletions WHERE kind = 'account'`); n != 1 {
		t.Fatalf("account entries %d, want 1", n)
	}
	after(e.ctx)
	e.svc.sweeps.Wait()
	if !gone(t, acct) || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
		t.Errorf("after the deletion: account folder gone %v, entries %d", gone(t, acct), e.count(`SELECT count(*) FROM recording_deletions`))
	}
}

// An account without a folder key never had a folder: its deletion puts nothing on the list.
func TestAccountDeletionWithoutAFolderKey(t *testing.T) {
	e := newPlanEnv(t, false)
	tx, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := e.svc.AccountDeleting(e.ctx, 2, tx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRowContext(e.ctx, `SELECT count(*) FROM recording_deletions`).Scan(&n); err != nil || n != 0 {
		t.Errorf("entries %d, %v", n, err)
	}
}
