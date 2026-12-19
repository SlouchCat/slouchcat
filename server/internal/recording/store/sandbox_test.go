package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// sandboxOnProduction is a copy of production in sandbox mode with the recording folder of
// production mounted: the marker carries the store id the copied setting names and the mode
// production (section 17.2, the wrong counterpart of the class marked).
func sandboxOnProduction(t *testing.T) (fixture, Folder, Env, []byte) {
	t.Helper()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	prod, err := CreateMarker(f, fx.env, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// Production has written an account folder with a recording.
	key, _ := NewKey()
	env := fx.env
	env.Store = prod.Store
	root, err := OpenAccount(f, env, key)
	if err != nil {
		t.Fatal(err)
	}
	_ = root.Close()
	if err := os.WriteFile(filepath.Join(fx.recordings, AccountsDir, key, "aufnahme.ts"), []byte("ts"), 0o600); err != nil {
		t.Fatal(err)
	}
	env.Sandbox = true
	return fx, f, env, readFile(t, filepath.Join(fx.recordings, MarkerName))
}

// TestSandboxRecordingNoMarkerInAFolderOfProduction: in sandbox mode CreateMarker writes nothing
// into a folder of production: no new marker, no entry, the marker byte for byte the same.
func TestSandboxRecordingNoMarkerInAFolderOfProduction(t *testing.T) {
	t.Parallel()
	fx, f, env, marker := sandboxOnProduction(t)
	before := snapshot(t, fx.recordings)
	for _, store := range []string{env.Store, "", "0123456789ABCDEFGHJKMNPQRS"} {
		e := env
		e.Store = store
		if _, err := CreateMarker(f, e, time.Now()); err == nil {
			t.Errorf("store %q: a marker was created in the folder of production", store)
		}
	}
	if after := snapshot(t, fx.recordings); !slices.Equal(before, after) {
		t.Errorf("the folder of production changed:\nbefore %v\nafter  %v", before, after)
	}
	if !bytes.Equal(marker, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
		t.Error("the marker of production changed")
	}
}

// TestSandboxRecordingNoAccountFolderInAFolderOfProduction: in sandbox mode OpenAccount answers
// model.ErrSandbox on a folder of production, for a new account and for one production created,
// and creates nothing; the folder is readonly. An own empty folder of the copy works and gets the
// marker of sandbox mode.
func TestSandboxRecordingNoAccountFolderInAFolderOfProduction(t *testing.T) {
	t.Parallel()
	fx, f, env, marker := sandboxOnProduction(t)
	if st := StateOf(f, Inspect(f, env), true); st != StateReadonly {
		t.Fatalf("state %s, want readonly", st)
	}
	before := snapshot(t, fx.recordings)
	names, _ := os.ReadDir(filepath.Join(fx.recordings, AccountsDir))
	newKey, _ := NewKey()
	for _, key := range []string{newKey, names[0].Name()} {
		if root, err := OpenAccount(f, env, key); !errors.Is(err, model.ErrSandbox) {
			if root != nil {
				_ = root.Close()
			}
			t.Errorf("key %s: %v, want model.ErrSandbox", key, err)
		}
	}
	if after := snapshot(t, fx.recordings); !slices.Equal(before, after) {
		t.Errorf("the folder of production changed:\nbefore %v\nafter  %v", before, after)
	}
	if !bytes.Equal(marker, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
		t.Error("the marker of production changed")
	}

	mkdir(t, filepath.Join(fx.media, "test"))
	own := Folder{Root: fx.media, Rel: "test"}
	m, err := CreateMarker(own, env, time.Now())
	if err != nil || m.Mode != ModeSandbox {
		t.Fatalf("own folder of the copy: %+v, %v", m, err)
	}
	e := env
	e.Store = m.Store
	root, err := OpenAccount(own, e, newKey)
	if err != nil {
		t.Fatalf("own folder of the copy: %v", err)
	}
	_ = root.Close()
}
