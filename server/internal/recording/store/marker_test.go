package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// writeMarker puts a valid marker of a new store and the given mode into dir, as another
// installation or another mode would have left it, and returns its store id.
func writeMarker(t *testing.T, dir string, mode Mode) string {
	t.Helper()
	id, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(Marker{Format: markerFormat, Store: id, Mode: mode, Created: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, MarkerName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return id
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The marker compared with setting and mode: missing, matching, of another store, of another mode,
// and an entry that is no valid marker.
func TestMarkerStatus(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	if r := Inspect(f, fx.env); r.MarkerStatus != MarkerMissing {
		t.Errorf("no marker: %s", r.MarkerStatus)
	}
	store := writeMarker(t, fx.recordings, ModeProduction)
	for _, tc := range []struct {
		name    string
		store   string
		sandbox bool
		want    MarkerStatus
	}{
		{"match", store, false, MarkerMatch},
		{"another store", "0123456789ABCDEFGHJKMNPQRS", false, MarkerOtherStore},
		{"no store set", "", false, MarkerOtherStore},
		{"another mode", store, true, MarkerOtherMode},
	} {
		env := fx.env
		env.Store, env.Sandbox = tc.store, tc.sandbox
		if r := Inspect(f, env); r.MarkerStatus != tc.want || r.Marker.Store != store {
			t.Errorf("%s: %s (store %q), want %s", tc.name, r.MarkerStatus, r.Marker.Store, tc.want)
		}
	}
	for name, content := range map[string]string{
		"not json":      "slouchcat",
		"wrong format":  `{"format":"other","store":"` + store + `","mode":"production"}`,
		"bad store id":  `{"format":"slouchcat-recordings-v1","store":"../x","mode":"production"}`,
		"unknown mode":  `{"format":"slouchcat-recordings-v1","store":"` + store + `","mode":"test"}`,
		"far too large": string(bytes.Repeat([]byte(" "), markerMax+1)),
	} {
		if err := os.WriteFile(filepath.Join(fx.recordings, MarkerName), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		env := fx.env
		env.Store = store
		if r := Inspect(f, env); r.MarkerStatus != MarkerInvalid || StateOf(f, r, false) != StateForeign {
			t.Errorf("%s: %s", name, r.MarkerStatus)
		}
	}
	// A symlink in place of the marker is no marker, even to a valid one.
	if err := os.Remove(filepath.Join(fx.recordings, MarkerName)); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(fx.media, "elsewhere"))
	other := writeMarker(t, filepath.Join(fx.media, "elsewhere"), ModeProduction)
	if err := os.Symlink(filepath.Join(fx.media, "elsewhere", MarkerName), filepath.Join(fx.recordings, MarkerName)); err != nil {
		t.Fatal(err)
	}
	env := fx.env
	env.Store = other
	if r := Inspect(f, env); r.MarkerStatus != MarkerInvalid {
		t.Errorf("symlinked marker: %s", r.MarkerStatus)
	}
}

// A new marker only in an empty folder: a new store id and the running mode, mode 0600; a second
// call finds the folder not empty and changes nothing.
func TestCreateMarkerOnlyInAnEmptyFolder(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	m, err := CreateMarker(f, fx.env, now)
	if err != nil {
		t.Fatal(err)
	}
	if m.Mode != ModeProduction || !ValidKey(m.Store) || !m.Created.Equal(now) {
		t.Errorf("marker %+v", m)
	}
	fi, err := os.Lstat(filepath.Join(fx.recordings, MarkerName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("marker file %v, %v", fi, err)
	}
	first := readFile(t, filepath.Join(fx.recordings, MarkerName))
	env := fx.env
	env.Store = m.Store
	if r := Inspect(f, env); StateOf(f, r, false) != StateOK {
		t.Fatalf("state after the marker: %s, failed %v", StateOf(f, r, false), r.Failed())
	}
	if _, err := CreateMarker(f, env, now.Add(time.Hour)); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("second marker: %v, want ErrNotEmpty", err)
	}
	if !bytes.Equal(first, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
		t.Error("an existing marker was changed")
	}

	// A folder with an entry of its own gets no marker; in sandbox mode the marker says so.
	mkdir(t, filepath.Join(fx.media, "full"))
	if err := os.WriteFile(filepath.Join(fx.media, "full", "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateMarker(Folder{Root: fx.media, Rel: "full"}, fx.env, now); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("folder with an entry: %v, want ErrNotEmpty", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.media, "full", MarkerName)); err == nil {
		t.Error("a marker was written into a folder with an entry")
	}
	mkdir(t, filepath.Join(fx.media, "test"))
	env = fx.env
	env.Sandbox = true
	if m, err := CreateMarker(Folder{Root: fx.media, Rel: "test"}, env, now); err != nil || m.Mode != ModeSandbox {
		t.Errorf("sandbox marker %+v, %v", m, err)
	}
	// A folder that fails a check gets none either (here: inside a library).
	mkdir(t, filepath.Join(fx.media, "films", "rec"))
	if _, err := CreateMarker(Folder{Root: fx.media, Rel: "films/rec"}, fx.env, now); !errors.Is(err, ErrNotUsable) {
		t.Errorf("folder in a library: %v, want ErrNotUsable", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.media, "films", "rec", MarkerName)); err == nil {
		t.Error("a marker was written into a library")
	}
}

// Every state of K32-T-12 once.
func TestStateOfEveryState(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	mkdir(t, filepath.Join(fx.media, "prod"))
	prod := writeMarker(t, filepath.Join(fx.media, "prod"), ModeProduction)
	mkdir(t, filepath.Join(fx.media, "locked"))
	lockedStore := writeMarker(t, filepath.Join(fx.media, "locked"), ModeProduction)
	if err := os.Chmod(filepath.Join(fx.media, "locked"), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(fx.media, "locked"), 0o700) })
	lockedWant := StateUnavailable
	if os.Geteuid() == 0 { // root may write anywhere
		lockedWant = StateOK
	}
	for _, tc := range []struct {
		name    string
		f       Folder
		store   string
		sandbox bool
		want    State
	}{
		{"unset", Folder{}, "", false, StateUnset},
		{"ok", Folder{Root: fx.media, Rel: "prod"}, prod, false, StateOK},
		{"unavailable: missing folder", Folder{Root: fx.media, Rel: "gone"}, prod, false, StateUnavailable},
		{"unavailable: no marker (not mounted)", Folder{Root: fx.media, Rel: "recordings"}, prod, false, StateUnavailable},
		{"unavailable: not writable", Folder{Root: fx.media, Rel: "locked"}, lockedStore, false, lockedWant},
		{"unavailable: root no longer configured", Folder{Root: fx.base, Rel: "media/prod"}, prod, false, StateUnavailable},
		{"foreign: another store", Folder{Root: fx.media, Rel: "prod"}, "0123456789ABCDEFGHJKMNPQRS", false, StateForeign},
		{"readonly: production in sandbox mode", Folder{Root: fx.media, Rel: "prod"}, prod, true, StateReadonly},
	} {
		env := fx.env
		env.Store, env.Sandbox = tc.store, tc.sandbox
		if got := StateOf(tc.f, Inspect(tc.f, env), tc.sandbox); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	// A folder of a sandbox store seen by production is foreign, not readonly.
	mkdir(t, filepath.Join(fx.media, "test"))
	test := writeMarker(t, filepath.Join(fx.media, "test"), ModeSandbox)
	env := fx.env
	env.Store = test
	if got := StateOf(Folder{Root: fx.media, Rel: "test"}, Inspect(Folder{Root: fx.media, Rel: "test"}, env), false); got != StateForeign {
		t.Errorf("sandbox folder in production: %s, want foreign", got)
	}
}

// OpenAccount in sandbox mode on a folder of production answers model.ErrSandbox and writes
// nothing: no accounts folder, the marker byte for byte the same.
func TestOpenAccountRefusesAFolderOfProductionInSandboxMode(t *testing.T) {
	t.Parallel()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	store := writeMarker(t, fx.recordings, ModeProduction)
	before := readFile(t, filepath.Join(fx.recordings, MarkerName))
	env := fx.env
	env.Store, env.Sandbox = store, true
	key, _ := NewKey()
	if _, err := OpenAccount(f, env, key); !errors.Is(err, model.ErrSandbox) {
		t.Errorf("OpenAccount: %v, want model.ErrSandbox", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.recordings, AccountsDir)); err == nil {
		t.Error("an accounts folder was created in the folder of production")
	}
	if !bytes.Equal(before, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
		t.Error("the marker of production changed")
	}
}
