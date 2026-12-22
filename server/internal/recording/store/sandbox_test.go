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
	prod, err := CreateMarker(f, fx.env, mustKey(t), time.Now())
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
// into the folder of production: no new marker, no entry, the marker byte for byte the same. What
// stops it there does not hang on the mode: the folder holds an entry, and CreateMarker writes only
// into an empty folder, in production as in sandbox mode; the test would stay green without sandbox
// mode. The parts that hang on the mode or on the place are TestSandboxRecordingNoAccountFolderIn…
// (readonly: the folder of production in sandbox mode gets no account folder) and
// TestSandboxRecordingNoStoreInsideAFolderOfProduction (an empty folder inside it gets no marker).
func TestSandboxRecordingNoMarkerInAFolderOfProduction(t *testing.T) {
	t.Parallel()
	fx, f, env, marker := sandboxOnProduction(t)
	before := snapshot(t, fx.recordings)
	for _, store := range []string{env.Store, "", "0123456789ABCDEFGHJKMNPQRS"} {
		e := env
		e.Store = store
		if _, err := CreateMarker(f, e, mustKey(t), time.Now()); err == nil {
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
	if st := StateOf(f, Inspect(f, env)); st != StateReadonly {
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
	m, err := CreateMarker(own, env, mustKey(t), time.Now())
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

// TestSandboxRecordingNoStoreInsideAFolderOfProduction (security review S-H1): an empty folder
// inside the folder of production (a new folder below accounts/, one beside it, and one below a
// configured root that itself lies inside production's folder) passes every check but the one of
// the marker: a folder above it carries the marker of production. CreateMarker writes no marker
// there, a marker copied in by hand opens no account folder, and the tree of production stays byte
// for byte the same. The same holds without sandbox mode: production never sets up a store inside a
// store either.
func TestSandboxRecordingNoStoreInsideAFolderOfProduction(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{true, false} {
		fx, _, env, marker := sandboxOnProduction(t)
		env.Sandbox = sandbox
		names, _ := os.ReadDir(filepath.Join(fx.recordings, AccountsDir))
		empty := []string{filepath.Join(AccountsDir, names[0].Name(), "neu"), filepath.Join(AccountsDir, "0123456789ABCDEFGHJKMNPQRS"), "leer"}
		for _, rel := range empty {
			mkdir(t, filepath.Join(fx.recordings, rel))
		}
		// A copy whose configured root lies inside production's folder.
		inner := filepath.Join(fx.recordings, AccountsDir)
		envInner := env
		envInner.BrowseRoots = append(slices.Clone(env.BrowseRoots), inner)
		// A marker of the running mode copied by hand into a folder inside production's.
		mkdir(t, filepath.Join(fx.recordings, "kopiert"))
		planted := writeMarker(t, filepath.Join(fx.recordings, "kopiert"), ModeOf(sandbox))
		before := snapshot(t, fx.recordings)

		folders := []Folder{{Root: inner, Rel: "0123456789ABCDEFGHJKMNPQRS"}}
		for _, rel := range empty {
			folders = append(folders, Folder{Root: fx.media, Rel: filepath.ToSlash(filepath.Join("recordings", rel))})
		}
		for _, f := range folders {
			r := Inspect(f, envInner)
			if !r.Nested || !r.Empty || !slices.Equal(r.Failed(), []Check{CheckEmptyOrMarked}) || StateOf(f, r) != StateForeign {
				t.Errorf("sandbox %v, %+v: nested %v, empty %v, failed %v, state %s", sandbox, f, r.Nested, r.Empty, r.Failed(), StateOf(f, r))
			}
			var nu *NotUsableError
			if _, err := CreateMarker(f, envInner, mustKey(t), time.Now()); !errors.As(err, &nu) || nu.Check != CheckEmptyOrMarked {
				t.Errorf("sandbox %v, %+v: CreateMarker %v, want the check empty_or_marked", sandbox, f, err)
			}
		}
		e := env
		e.Store = planted
		key, _ := NewKey()
		if root, err := OpenAccount(Folder{Root: fx.media, Rel: "recordings/kopiert"}, e, key); !errors.Is(err, ErrNotUsable) {
			if root != nil {
				_ = root.Close()
			}
			t.Errorf("sandbox %v: account folder below a copied marker: %v, want ErrNotUsable", sandbox, err)
		}
		if after := snapshot(t, fx.recordings); !slices.Equal(before, after) {
			t.Errorf("sandbox %v: the folder of production changed:\nbefore %v\nafter  %v", sandbox, before, after)
		}
		if !bytes.Equal(marker, readFile(t, filepath.Join(fx.recordings, MarkerName))) {
			t.Errorf("sandbox %v: the marker of production changed", sandbox)
		}
	}
}
