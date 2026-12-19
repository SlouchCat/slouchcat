package recording

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// A recording that ends while the comparison looks at the folder keeps what its end wrote (S-4 and
// W-3 of the reviews of package 4c): the comparison changes only a row that is as it read it before
// the survey, not with the old part size of the file and not with «Datei fehlt».
func TestCompareKeepsARecordingThatEndedDuringTheSurvey(t *testing.T) {
	e := newPlanEnv(t, false)
	grown, _ := e.stored(1, pPrimary, 188, nil)
	moved, dirMoved := e.stored(2, pPrimary, 188, nil)
	e.svc.compareHook = func() {
		// The end of the writer: the size of the whole file in the row, after the comparison read it;
		// the file of the other one is gone from where the comparison will look.
		e.exec(`UPDATE recordings SET bytes = 940, updated_at = updated_at + 1 WHERE public_id = ?`, grown)
		e.exec(`UPDATE recordings SET updated_at = updated_at + 1 WHERE public_id = ?`, moved)
		if err := os.Remove(filepath.Join(dirMoved, recstore.FileName)); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(grown); r.bytes != 940 {
		t.Errorf("bytes of the recording that ended: %d, want 940", r.bytes)
	}
	if n := e.count(`SELECT count(*) FROM recordings WHERE file_missing = 1`); n != 0 {
		t.Errorf("%d rows got «Datei fehlt»", n)
	}
	// The next comparison sees the rows as they are now.
	e.svc.compareHook = nil
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(grown); r.bytes != 188 || e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, moved) != 1 {
		t.Errorf("the next comparison: bytes %d, missing %d", r.bytes, e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, moved))
	}
}

// A recording that begins and ends after the comparison read the rows is not looked at: no «Datei
// fehlt», although the survey did not see its folder; and its folder does not count as unknown.
func TestCompareLeavesARecordingThatBeganDuringTheSurvey(t *testing.T) {
	e := newPlanEnv(t, false)
	var late string
	e.svc.compareHook = func() {
		late, _ = e.stored(1, pPrimary, 188, nil)
	}
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, late); n != 0 {
		t.Error("a recording that began during the survey got «Datei fehlt»")
	}
	if set, _ := e.svc.Settings(e.ctx); set.UnknownFiles != 0 {
		t.Errorf("unknown files %d, want 0", set.UnknownFiles)
	}
}

// While a recording is written, the comparison leaves its row and its folder alone (K32-T-19): no
// size, no «Datei fehlt», nothing unknown.
func TestCompareDuringARunningRecording(t *testing.T) {
	e := newPlanEnv(t, false)
	key, err := e.svc.AccountKey(e.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := e.insert(1, model.RecordingRunning, now.Add(-time.Minute), now.Add(time.Hour), nil)
	e.exec(`UPDATE recordings SET rel_path = ?, bytes = 188 WHERE public_id = ?`, recstore.RecordingPath(key, id), id)
	dir := filepath.Join(e.media, "tv", recstore.AccountsDir, key, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, recstore.FileName), bytes.Repeat([]byte{0x47}, 5*188), 0o600); err != nil {
		t.Fatal(err)
	}
	before := e.row(id)
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if after := e.row(id); after.bytes != before.bytes || after.updatedAt != before.updatedAt {
		t.Errorf("the running recording changed: %+v, before %+v", after, before)
	}
	if set, _ := e.svc.Settings(e.ctx); set.UnknownFiles != 0 {
		t.Errorf("unknown files %d, want 0", set.UnknownFiles)
	}
}

// The comparison writes a row only when something changed (H-6), and it waits for a pass of the
// delete list (W-3).
func TestCompareWritesOnlyChangesAndWaitsForTheDeleteList(t *testing.T) {
	e := newPlanEnv(t, false)
	id, _ := e.stored(1, pPrimary, 188, nil)
	before := e.row(id)
	e.svc.smu.Lock()
	done := make(chan error, 1)
	go func() { done <- e.svc.Compare(e.ctx) }()
	select {
	case err := <-done:
		t.Fatalf("the comparison ran during a pass of the delete list: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	e.svc.smu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if after := e.row(id); after.updatedAt != before.updatedAt {
		t.Errorf("an unchanged row was written: updated_at %d, before %d", after.updatedAt, before.updatedAt)
	}
}

// A recording folder that cannot be read counts as unknown, the comparison goes on, and the row
// keeps what it had (H-5).
func TestCompareGoesOnPastAnUnreadableFolder(t *testing.T) {
	e := newPlanEnv(t, false)
	locked, dirLocked := e.stored(1, pPrimary, 188, nil)
	resized, dirResized := e.stored(2, pPrimary, 188, nil)
	if err := os.WriteFile(filepath.Join(dirResized, recstore.FileName), bytes.Repeat([]byte{0x47}, 2*188), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dirLocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dirLocked, 0o700) })
	if err := e.svc.Compare(e.ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.row(resized); r.bytes != 2*188 {
		t.Errorf("the comparison stopped at the unreadable folder: bytes %d", r.bytes)
	}
	wantUnknown := 1
	if os.Geteuid() == 0 { // root reads a folder of mode 0000
		wantUnknown = 0
	}
	if r := e.row(locked); r.bytes != 188 || e.count(`SELECT file_missing FROM recordings WHERE public_id = ?`, locked) != 0 {
		t.Errorf("the row of the unreadable folder changed: %+v", r)
	}
	if set, _ := e.svc.Settings(e.ctx); set.UnknownFiles != wantUnknown {
		t.Errorf("unknown files %d, want %d", set.UnknownFiles, wantUnknown)
	}
}

// A folder that is not usable is no failure of the daily job (H-8): the entries wait, and the rest of
// the job runs.
func TestMaintainWithoutTheFolderIsNoFailure(t *testing.T) {
	e := newPlanEnv(t, false)
	id, _ := e.stored(1, pPrimary, 188, nil)
	if err := os.Rename(filepath.Join(e.media, "tv"), filepath.Join(e.base, "unmounted")); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	e.svc.sweeps.Wait()
	old := time.Now().Add(-historyKeep - time.Hour).UnixMilli()
	e.exec(`INSERT INTO recording_history (account_id, channel_name, kind, outcome, ended_at, created_at, updated_at)
		VALUES (1, 'Eins', 'single', 'completed', ?, 1, 1)`, old)
	if err := e.svc.Maintain(e.ctx); err != nil {
		t.Errorf("Maintain without the folder: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM recording_history WHERE ended_at = ?`, old); n != 0 {
		t.Error("the retention of the history did not run")
	}
	if n := e.count(`SELECT count(*) FROM recording_deletions`); n != 1 {
		t.Errorf("entries %d, want the one that waits", n)
	}
}
