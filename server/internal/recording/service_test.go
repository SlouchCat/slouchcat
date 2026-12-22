package recording

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// env is a service on a fresh database with a configured root "c0" holding an empty folder tv, a
// library root films beside it and two accounts.
type env struct {
	ctx          context.Context
	db           *store.DB
	svc          *Service
	base, media  string
	owner, guest int64
}

func newEnv(t *testing.T, sandbox bool) env {
	t.Helper()
	ctx := context.Background()
	base := t.TempDir()
	e := env{ctx: ctx, base: base, media: filepath.Join(base, "media")}
	for _, d := range []string{"config", "cache", "media/tv", "media/films"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storetest.Open(ctx, store.Options{ConfigDir: filepath.Join(base, "config"), Version: "test", Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	e.db = db
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 1, 1), (2, 'guest@example.test', 'x', 'user', 0, 1, 1)`,
		`INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (1, 'Filme', 'video', 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO library_roots (library_id, path, content, providers, created_at) VALUES (1, ?, 'movie', '["tmdb"]', 1)`,
		filepath.Join(e.media, "films")); err != nil {
		t.Fatal(err)
	}
	e.owner, e.guest = 1, 2
	e.svc = New(db, log, WithSandbox(sandbox),
		WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured},
			{ID: "l1", Path: filepath.Join(e.media, "films"), Source: model.BrowseRootLibrary}}),
		WithServerFolders(filepath.Join(base, "config"), filepath.Join(base, "cache"), filepath.Join(base, "cache", "live-pause")),
		WithNow(func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }))
	return e
}

func intp(n int) *int { return &n }

// newKey draws a store id for recstore.CreateMarker.
func newKey(t *testing.T) string {
	t.Helper()
	k, err := recstore.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Without a folder the state is unset, there are no checks and the default quota is 50 GB.
func TestSettingsUnsetByDefault(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	st, err := e.svc.Settings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "unset" || st.Folder != nil || len(st.Checks) != 0 || st.QuotaDefaultGb != 50 || st.FreeBytes != -1 {
		t.Errorf("settings %+v", st)
	}
	if _, ok, _ := e.svc.Folder(e.ctx); ok {
		t.Error("Folder reports a folder while none is set")
	}
}

// An empty folder is taken with a new marker and store id; the state is ok, every check passed,
// the space is known. Setting it again keeps the store; Folder names it for package library.
func TestUpdateSettingsTakesAnEmptyFolder(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv/"}})
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "ok" || st.Folder == nil || st.Folder.RootID != "c0" || st.Folder.Rel != "tv" ||
		st.Folder.Path != filepath.Join(e.media, "tv") || st.FreeBytes <= 0 || st.TotalBytes < st.FreeBytes {
		t.Fatalf("settings %+v, folder %+v", st, st.Folder)
	}
	if len(st.Checks) != 6 {
		t.Errorf("checks %v", st.Checks)
	}
	for _, c := range st.Checks {
		if c.Result != "passed" {
			t.Errorf("check %s: %s", c.Check, c.Result)
		}
	}
	marker := filepath.Join(e.media, "tv", recstore.MarkerName)
	first, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	var storeID string
	if err := e.db.Read.QueryRowContext(e.ctx, `SELECT value FROM settings WHERE key = 'recording.store'`).Scan(&storeID); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(first, []byte(storeID)) || !bytes.Contains(first, []byte(`"production"`)) {
		t.Errorf("marker %s does not carry store %s and the mode", first, storeID)
	}
	if st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}}); err != nil || st.State != "ok" {
		t.Fatalf("the same folder again: %+v, %v", st, err)
	}
	again, _ := os.ReadFile(marker)
	if !bytes.Equal(first, again) {
		t.Error("setting the folder again changed its marker")
	}
	if p, ok, err := e.svc.Folder(e.ctx); err != nil || !ok || p != filepath.Join(e.media, "tv") {
		t.Errorf("Folder = %q, %v, %v", p, ok, err)
	}
}

// A folder that fails a check is refused with the failed checks and nothing is stored: inside a
// library, with an entry but no marker, with the marker of another store. Unknown roots and paths
// with ".." are a validation error.
func TestUpdateSettingsRefusesFolders(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	for _, d := range []string{"films/rec", "full", "foreign"} {
		if err := os.MkdirAll(filepath.Join(e.media, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.media, "full", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := recstore.CreateMarker(recstore.Folder{Root: e.media, Rel: "foreign"},
		recstore.Env{BrowseRoots: []string{e.media}}, newKey(t), time.Now()); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string][]string{
		"films/rec": {"not_library"},
		"":          {"not_library"},
		"full":      {"empty_or_marked"},
		"foreign":   {"empty_or_marked"},
		"missing":   {"directory"},
	} {
		_, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: rel}})
		var fe *model.RecordingFolderError
		if !errors.As(err, &fe) || !slices.Equal(fe.Failed, want) || !errors.Is(err, model.ErrRecordingFolderInvalid) {
			t.Errorf("%q: %v, want the failed checks %v", rel, err, want)
		}
	}
	for _, in := range []model.RecordingFolderInput{{RootID: "l1"}, {RootID: "c9"}, {RootID: "c0", Rel: "../config"}, {RootID: "c0", Rel: "/etc"}} {
		var verr *model.ValidationError
		if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &in}); !errors.As(err, &verr) {
			t.Errorf("%+v: %v, want a validation error", in, err)
		}
	}
	if st, _ := e.svc.Settings(e.ctx); st.State != "unset" {
		t.Errorf("a refused folder was stored: %s", st.State)
	}
	if _, err := os.Lstat(filepath.Join(e.media, "full", recstore.MarkerName)); err == nil {
		t.Error("a refused folder got a marker")
	}
}

// Changing the folder without recordings (section 6.7): another empty folder is free and gets a
// new store; a folder with the marker of the store set now is taken back; a foreign one stays
// refused.
func TestUpdateSettingsChangesTheFolder(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	if err := os.MkdirAll(filepath.Join(e.media, "neu"), 0o700); err != nil {
		t.Fatal(err)
	}
	storeOf := func() string {
		var s string
		if err := e.db.Read.QueryRowContext(e.ctx, `SELECT value FROM settings WHERE key = 'recording.store'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	set := func(rel string) error {
		_, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: rel}})
		return err
	}
	if err := set("tv"); err != nil {
		t.Fatal(err)
	}
	first := storeOf()
	// The operator moved the content: a copy of the folder with its marker is the same store.
	if err := os.MkdirAll(filepath.Join(e.media, "moved"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName))
	if err := os.WriteFile(filepath.Join(e.media, "moved", recstore.MarkerName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := set("moved"); err != nil || storeOf() != first {
		t.Fatalf("folder with the marker of the store: %v, store %s want %s", err, storeOf(), first)
	}
	if err := set("neu"); err != nil || storeOf() == first {
		t.Fatalf("empty folder: %v, store %s (before %s)", err, storeOf(), first)
	}
	// tv carries the marker of the first store now, which is no longer the store set.
	if err := set("tv"); !errors.Is(err, model.ErrRecordingFolderInvalid) {
		t.Errorf("folder of the earlier store: %v, want recording_folder_invalid", err)
	}
}

// The default quota and the quota per account: limits 1 to 100 000, own value before default,
// null back to the default, an unknown account is not found.
func TestQuotas(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	for _, bad := range []int{0, -1, 100001} {
		var verr *model.ValidationError
		if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{QuotaDefaultGb: intp(bad)}); !errors.As(err, &verr) {
			t.Errorf("default %d: %v", bad, err)
		}
		if _, err := e.svc.SetQuota(e.ctx, e.guest, intp(bad)); !errors.As(err, &verr) {
			t.Errorf("own %d: %v", bad, err)
		}
	}
	for _, ok := range []int{1, 100000} {
		if st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{QuotaDefaultGb: intp(ok)}); err != nil || st.QuotaDefaultGb != ok {
			t.Errorf("default %d: %+v, %v", ok, st, err)
		}
	}
	if _, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{QuotaDefaultGb: intp(80)}); err != nil {
		t.Fatal(err)
	}
	a, err := e.svc.SetQuota(e.ctx, e.guest, intp(200))
	if err != nil || a.QuotaGb != 200 || !a.Custom || a.Email != "guest@example.test" {
		t.Fatalf("own quota: %+v, %v", a, err)
	}
	list, err := e.svc.Accounts(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.RecordingAccount{{ID: 2, Email: "guest@example.test", QuotaGb: 200, Custom: true}, {ID: 1, Email: "owner@example.test", QuotaGb: 80}}
	if !slices.Equal(list, want) {
		t.Errorf("accounts %+v, want %+v", list, want)
	}
	if a, err := e.svc.SetQuota(e.ctx, e.guest, nil); err != nil || a.QuotaGb != 80 || a.Custom {
		t.Errorf("back to the default: %+v, %v", a, err)
	}
	if _, err := e.svc.SetQuota(e.ctx, 99, intp(5)); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}

// The folder key of an account: drawn at its first use with the form of K32-S-03, the same on
// every later call, different per account; a damaged key in the database is refused.
func TestAccountKey(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	k1, err := e.svc.AccountKey(e.ctx, e.owner)
	if err != nil || !recstore.ValidKey(k1) {
		t.Fatalf("key %q, %v", k1, err)
	}
	if again, err := e.svc.AccountKey(e.ctx, e.owner); err != nil || again != k1 {
		t.Errorf("second call %q, %v; want %q", again, err, k1)
	}
	k2, err := e.svc.AccountKey(e.ctx, e.guest)
	if err != nil || k2 == k1 {
		t.Errorf("guest key %q, %v", k2, err)
	}
	if _, err := e.svc.AccountKey(e.ctx, 99); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	if _, err := e.db.Write.ExecContext(e.ctx, `UPDATE accounts SET recording_key = '../../../../../../../../xy' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AccountKey(e.ctx, e.guest); !errors.Is(err, recstore.ErrBadKey) {
		t.Errorf("damaged key: %v, want ErrBadKey", err)
	}
}

// A write of the settings that fails leaves no marker (code review M-1): the marker is created
// only after the settings were written in the transaction, right before the commit. The folder is
// taken on the next attempt, with the store id of the marker.
func TestUpdateSettingsLeavesNoMarkerWhenTheWriteFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	if _, err := e.db.Write.ExecContext(e.ctx, `CREATE TRIGGER refuse_store BEFORE INSERT ON settings
		WHEN NEW.key = 'recording.store' BEGIN SELECT RAISE(ABORT, 'refused by the test'); END`); err != nil {
		t.Fatal(err)
	}
	set := func() (model.RecordingSettings, error) {
		return e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}})
	}
	if _, err := set(); err == nil {
		t.Fatal("the write was refused, but UpdateSettings succeeded")
	}
	if entries, err := os.ReadDir(filepath.Join(e.media, "tv")); err != nil || len(entries) != 0 {
		t.Fatalf("entries after the failed write %v, %v; want none (no marker)", entries, err)
	}
	if st, _ := e.svc.Settings(e.ctx); st.State != "unset" {
		t.Errorf("state after the failed write %s, want unset", st.State)
	}
	if _, err := e.db.Write.ExecContext(e.ctx, `DROP TRIGGER refuse_store`); err != nil {
		t.Fatal(err)
	}
	st, err := set()
	if err != nil || st.State != "ok" {
		t.Fatalf("the same folder again: %+v, %v", st, err)
	}
	var storeID string
	if err := e.db.Read.QueryRowContext(e.ctx, `SELECT value FROM settings WHERE key = 'recording.store'`).Scan(&storeID); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName)); !bytes.Contains(raw, []byte(storeID)) {
		t.Errorf("marker %s does not carry the stored store id %s", raw, storeID)
	}
}

// In sandbox mode a folder with the marker of production of another store is foreign: 409
// recording_folder_invalid, not sandbox (code review N-4); nothing is written into it.
func TestUpdateSettingsForeignProductionFolderInSandboxMode(t *testing.T) {
	t.Parallel()
	e := newEnv(t, true)
	if _, err := recstore.CreateMarker(recstore.Folder{Root: e.media, Rel: "tv"}, recstore.Env{BrowseRoots: []string{e.media}}, newKey(t), time.Now()); err != nil {
		t.Fatal(err)
	}
	marker, err := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName))
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}})
	var fe *model.RecordingFolderError
	if !errors.As(err, &fe) || !slices.Equal(fe.Failed, []string{"empty_or_marked"}) || errors.Is(err, model.ErrSandbox) {
		t.Errorf("foreign folder of production: %v, want recording_folder_invalid with empty_or_marked", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.media, "tv")); len(entries) != 1 {
		t.Errorf("entries %v, want only the marker", entries)
	}
	if after, _ := os.ReadFile(filepath.Join(e.media, "tv", recstore.MarkerName)); !bytes.Equal(marker, after) {
		t.Error("the marker changed")
	}
}

// Two first calls at the same moment get the same folder key (code review N-8): the key is stored
// only while the account has none, and the loser reads the winner's.
func TestAccountKeyConcurrent(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	var wg sync.WaitGroup
	keys := make([]string, 8)
	errs := make([]error, len(keys))
	for i := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			keys[i], errs[i] = e.svc.AccountKey(e.ctx, e.guest)
		}()
	}
	wg.Wait()
	for i := range keys {
		if errs[i] != nil || keys[i] != keys[0] || !recstore.ValidKey(keys[i]) {
			t.Errorf("call %d: %q, %v; want %q for every call", i, keys[i], errs[i], keys[0])
		}
	}
}

// The check of a folder runs before the write transaction (security re-review of code review M-1):
// with the only connection of the write pool held by the test, a refused folder is answered with its
// failed check at once; a check inside the transaction would wait for the connection until the
// deadline of the context.
func TestUpdateSettingsChecksBeforeTheWriteTransaction(t *testing.T) {
	t.Parallel()
	e := newEnv(t, false)
	if err := os.WriteFile(filepath.Join(e.media, "tv", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := e.db.Write.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback() }()
	ctx, cancel := context.WithTimeout(e.ctx, 3*time.Second)
	defer cancel()
	_, err = e.svc.UpdateSettings(ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}})
	var fe *model.RecordingFolderError
	if !errors.As(err, &fe) || !slices.Equal(fe.Failed, []string{"empty_or_marked"}) {
		t.Errorf("refused folder with the write lock held: %v, want empty_or_marked without waiting", err)
	}
}
