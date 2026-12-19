package recording

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// TestSandboxRecordingProductionFolderIsReadonly (section 17.2, K32-S-18): a copy of production in
// sandbox mode brings the folder and the store id of production in its settings. The folder is
// readonly; setting it again is refused with model.ErrSandbox; nothing arrives in it and its marker
// stays the same byte for byte. The operator's own empty folder is taken and gets the marker of
// sandbox mode.
func TestSandboxRecordingProductionFolderIsReadonly(t *testing.T) {
	t.Parallel()
	e := newEnv(t, true)
	tv := filepath.Join(e.media, "tv")
	prod, err := recstore.CreateMarker(recstore.Folder{Root: e.media, Rel: "tv"}, recstore.Env{BrowseRoots: []string{e.media}}, newKey(t), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"recording.root": `{"root":"` + e.media + `","rel":"tv"}`, "recording.store": prod.Store} {
		if _, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, 1)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	marker, err := os.ReadFile(filepath.Join(tv, recstore.MarkerName))
	if err != nil {
		t.Fatal(err)
	}
	if st, err := e.svc.Settings(e.ctx); err != nil || st.State != "readonly" {
		t.Fatalf("state %+v, %v; want readonly", st, err)
	}
	if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}}); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("setting the folder of production: %v, want model.ErrSandbox", err)
	}
	key, err := e.svc.AccountKey(e.ctx, e.owner)
	if err != nil {
		t.Fatal(err)
	}
	env, err := e.svc.env(e.ctx, prod.Store)
	if err != nil {
		t.Fatal(err)
	}
	if root, err := recstore.OpenAccount(recstore.Folder{Root: e.media, Rel: "tv"}, env, key); !errors.Is(err, model.ErrSandbox) {
		if root != nil {
			_ = root.Close()
		}
		t.Errorf("account folder in the folder of production: %v, want model.ErrSandbox", err)
	}
	entries, err := os.ReadDir(tv)
	if err != nil || len(entries) != 1 || entries[0].Name() != recstore.MarkerName {
		t.Errorf("entries of the folder of production %v, %v; want only the marker", entries, err)
	}
	if after, _ := os.ReadFile(filepath.Join(tv, recstore.MarkerName)); !bytes.Equal(marker, after) {
		t.Error("the marker of production changed")
	}

	if err := os.MkdirAll(filepath.Join(e.media, "test"), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "test"}})
	if err != nil || st.State != "ok" {
		t.Fatalf("own folder of the copy: %+v, %v", st, err)
	}
	if own, _ := os.ReadFile(filepath.Join(e.media, "test", recstore.MarkerName)); !bytes.Contains(own, []byte(`"sandbox"`)) {
		t.Errorf("marker of the own folder %s, want the mode sandbox", own)
	}
}
