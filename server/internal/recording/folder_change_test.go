package recording

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// A recording being deleted no longer holds the folder (W-5 of the review of package 4c, decision of
// the coordinator): the folder is gone for good, every recording is deleted, and the change to an
// empty folder, a new store, succeeds. Nothing in the old folder is touched; its entries stay on the
// delete list and are worked off when the old store is set again.
func TestFolderChangeAfterTheOldFolderWentAway(t *testing.T) {
	e := newPlanEnv(t, false)
	id, dir := e.stored(1, pPrimary, 188, nil)
	oldRoot := e.text(`SELECT value FROM settings WHERE key = 'recording.root'`)
	oldStore := e.store
	folder, moved := filepath.Join(e.media, "tv"), filepath.Join(e.base, "unmounted")
	if err := os.Rename(folder, moved); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteRecording(e.ctx, nil, session(pPrimary), id); err != nil {
		t.Fatal(err)
	}
	e.svc.sweeps.Wait()
	if err := os.Mkdir(filepath.Join(e.media, "tv2"), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv2"}})
	if err != nil || st.State != "ok" {
		t.Fatalf("change to an empty folder: %+v, %v", st, err)
	}
	if e.text(`SELECT value FROM settings WHERE key = 'recording.store'`) == oldStore {
		t.Fatal("the empty folder kept the old store")
	}
	if e.row(id).found {
		t.Error("the row being deleted in the old store stayed")
	}
	if e.count(`SELECT count(*) FROM recording_deletions WHERE store_id = ?`, oldStore) != 1 {
		t.Errorf("entries of the old store: %d, want 1", e.count(`SELECT count(*) FROM recording_deletions WHERE store_id = ?`, oldStore))
	}
	movedDir := filepath.Join(moved, recstore.AccountsDir, filepath.Base(filepath.Dir(dir)), id)
	for _, name := range []string{recstore.FileName, recstore.IndexName} {
		if gone(t, filepath.Join(movedDir, name)) {
			t.Errorf("%s of the old folder went", name)
		}
	}
	// A pass in the new store leaves the entry of the old one.
	if err := e.svc.SweepDeletions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if gone(t, movedDir) || e.count(`SELECT count(*) FROM recording_deletions`) != 1 {
		t.Error("a pass in the new store touched the entry of the old one")
	}

	// The old store is set again (its folder is back): the entry is worked off.
	if err := os.Rename(moved, folder); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.root'`, oldRoot)
	e.exec(`UPDATE settings SET value = ? WHERE key = 'recording.store'`, oldStore)
	if err := e.svc.SweepDeletions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if !gone(t, dir) || e.count(`SELECT count(*) FROM recording_deletions WHERE kind = 'recording'`) != 0 {
		t.Errorf("after the old store came back: folder gone %v, entries %d", gone(t, dir), e.count(`SELECT count(*) FROM recording_deletions`))
	}
}
