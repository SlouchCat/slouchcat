package recording

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// listForDeletion puts the recording id on the delete list with the origin given and marks it «wird
// gelöscht», as DeleteRecording does in that mode.
func (e *planEnv) listForDeletion(id string, origin int) {
	e.t.Helper()
	e.exec(`INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at)
		SELECT 'recording', store_id, rel_path, ?, 1 FROM recordings WHERE public_id = ?`, origin, id)
	e.exec(`UPDATE recordings SET deleting = 1, sandbox_origin = ? WHERE public_id = ?`, origin, id)
}

// untouched checks that the files of dir, the row of id, its entry and the marker of the folder
// are all still there, the marker byte for byte as before.
func (e *planEnv) untouched(what, id, dir string, marker []byte) {
	e.t.Helper()
	after, err := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName))
	if err != nil || !bytes.Equal(marker, after) {
		e.t.Errorf("%s: the marker changed (%v)", what, err)
	}
	for _, name := range []string{recstore.FileName, recstore.IndexName} {
		if gone(e.t, filepath.Join(dir, name)) {
			e.t.Errorf("%s: %s went", what, name)
		}
	}
	if !e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 1 {
		e.t.Errorf("%s: row %v, entries %d", what, e.row(id).found, e.count(`SELECT count(*) FROM recording_deletions`))
	}
}

// S-5 (a) of the security review of package 4c (section 17.2): in sandbox mode with a folder of its
// own (the marker of the sandbox, the same store) an entry of production stays on the list; its
// files and its row stay.
func TestSandboxSweepLeavesAnEntryOfProduction(t *testing.T) {
	e := newPlanEnv(t, true)
	id, dir := e.stored(1, pPrimary, 188, map[string]any{"sandbox_origin": 0})
	e.listForDeletion(id, 0)
	marker, err := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName))
	if err != nil {
		t.Fatal(err)
	}
	own, ownDir := e.stored(2, pPrimary, 188, map[string]any{"sandbox_origin": 1})
	e.listForDeletion(own, 1)
	if err := e.svc.SweepDeletions(e.ctx); err != nil {
		t.Errorf("sweep in sandbox mode: %v", err)
	}
	if !gone(t, ownDir) || e.row(own).found {
		t.Error("the entry of the sandbox itself was not worked off")
	}
	e.untouched("sandbox sweep", id, dir, marker)
}

// S-5 (b): the other way round, a server of production on a folder with the marker of the sandbox
// deletes nothing, not even an entry of production with the same store.
func TestProductionSweepLeavesAFolderOfTheSandbox(t *testing.T) {
	e := newPlanEnv(t, true)
	id, dir := e.stored(1, pPrimary, 188, map[string]any{"sandbox_origin": 0})
	e.listForDeletion(id, 0)
	marker, err := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName))
	if err != nil {
		t.Fatal(err)
	}
	prod := New(e.db, e.svc.log, WithBrowseRoots(e.svc.roots), WithServerFolders(e.svc.config, e.svc.cache, e.svc.pause))
	if err := prod.SweepDeletions(e.ctx); err == nil {
		t.Error("a pass of production on a folder of the sandbox reported no refusal")
	}
	prod.sweeps.Wait()
	e.untouched("production sweep", id, dir, marker)
}

// H-10 of the review of package 4c: a crash between the files and the row leaves the row «wird
// gelöscht» and its entry with the files gone, the folder of the recording empty or gone; the next
// pass removes the row and the entry.
func TestSweepAfterACrashBetweenFilesAndRow(t *testing.T) {
	for name, crash := range map[string]func(dir string) error{
		"files gone, folder empty": func(dir string) error {
			for _, f := range []string{recstore.FileName, recstore.IndexName} {
				if err := os.Remove(filepath.Join(dir, f)); err != nil {
					return err
				}
			}
			return nil
		},
		"folder gone": os.RemoveAll,
	} {
		t.Run(name, func(t *testing.T) {
			e := newPlanEnv(t, false)
			id, dir := e.stored(1, pPrimary, 188, nil)
			keep, keepDir := e.stored(2, pPrimary, 188, nil)
			e.listForDeletion(id, 0)
			if err := crash(dir); err != nil {
				t.Fatal(err)
			}
			if err := e.sweep(); err != nil {
				t.Fatal(err)
			}
			if !gone(t, dir) || e.row(id).found || e.count(`SELECT count(*) FROM recording_deletions`) != 0 {
				t.Errorf("after the pass: folder gone %v, row %v, entries %d", gone(t, dir), e.row(id).found,
					e.count(`SELECT count(*) FROM recording_deletions`))
			}
			if !e.row(keep).found || gone(t, filepath.Join(keepDir, recstore.FileName)) {
				t.Error("the pass touched another recording")
			}
		})
	}
}

// The entry of the account folder carries one origin per store, chosen without the order of a map
// (rest 2 of the review of package 4c): the running origin when the places of the store carry it,
// else theirs; the store set now takes the running origin only when no place names it.
func TestAccountFolderEntryHasADeterministicOrigin(t *testing.T) {
	for name, c := range map[string]struct {
		origins []int
		want    int64
	}{
		"both origins":    {[]int{1, 0}, 0},
		"only the other":  {[]int{1}, 1},
		"no place at all": {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPlanEnv(t, false)
			for i, o := range c.origins {
				e.stored(i+1, pPrimary, 188, map[string]any{"sandbox_origin": o})
			}
			if len(c.origins) == 0 {
				if _, err := e.svc.AccountKey(e.ctx, 1); err != nil {
					t.Fatal(err)
				}
			}
			for range 20 {
				tx, err := e.db.Write.BeginTx(e.ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := deletionsAtAccount(e.ctx, recordingq.New(tx), 1, e.store, 0, 1); err != nil {
					t.Fatal(err)
				}
				var got int64
				if err := tx.QueryRowContext(e.ctx, `SELECT sandbox_origin FROM recording_deletions WHERE kind = 'account'`).Scan(&got); err != nil || got != c.want {
					t.Fatalf("origin %d, %v; want %d", got, err, c.want)
				}
				_ = tx.Rollback()
			}
		})
	}
}
