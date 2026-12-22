package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Keys have 26 characters of Crockford base32, differ from draw to draw, and ValidKey refuses
// every other form.
func TestKeysFormAndUniqueness(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 1000 {
		k, err := NewKey()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidKey(k) {
			t.Fatalf("NewKey drew %q, which ValidKey refuses", k)
		}
		if seen[k] {
			t.Fatalf("key %q drawn twice", k)
		}
		seen[k] = true
	}
	for _, bad := range []string{"", "0123456789ABCDEFGHJKMNPQR", "0123456789ABCDEFGHJKMNPQRST", "0123456789abcdefghjkmnpqrs",
		"0123456789ABCDEFGHJKMNPQRI", "0123456789ABCDEFGHJKMNPQRU", "../456789ABCDEFGHJKMNPQRST", "0123456789ABCDEFGHJKMNPQ/S",
		"0123456789ABCDEFGHJKMNPQ\x00S"} {
		if ValidKey(bad) {
			t.Errorf("ValidKey(%q) accepted it", bad)
		}
	}
}

// okFolder is a folder in the state ok and its environment.
func okFolder(t *testing.T) (fixture, Folder, Env) {
	t.Helper()
	fx := newFixture(t)
	f := Folder{Root: fx.media, Rel: "recordings"}
	m, err := CreateMarker(f, fx.env, mustKey(t), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	env := fx.env
	env.Store = m.Store
	return fx, f, env
}

// The account folder is created with mode 0700 below accounts/ and opened as a root of its own:
// nothing above it is reachable.
func TestOpenAccountCreatesARealFolder(t *testing.T) {
	t.Parallel()
	fx, f, env := okFolder(t)
	key, _ := NewKey()
	root, err := OpenAccount(f, env, key)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, dir := range []string{filepath.Join(fx.recordings, AccountsDir), filepath.Join(fx.recordings, AccountsDir, key)} {
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v, %v", dir, fi, err)
		}
	}
	if _, err := root.root.Stat("../../" + MarkerName); err == nil {
		t.Error("the account root reaches the marker")
	}
	// A second open finds the same folder.
	again, err := OpenAccount(f, env, key)
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Close()
}

// A symlink in place of an account folder (or of accounts) is never followed: one account cannot
// reach the folder of another.
func TestOpenAccountRefusesSymlinks(t *testing.T) {
	t.Parallel()
	fx, f, env := okFolder(t)
	victim, _ := NewKey()
	if root, err := OpenAccount(f, env, victim); err != nil {
		t.Fatal(err)
	} else {
		_ = root.Close()
	}
	if err := os.WriteFile(filepath.Join(fx.recordings, AccountsDir, victim, "aufnahme.ts"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	attacker, _ := NewKey()
	if err := os.Symlink(victim, filepath.Join(fx.recordings, AccountsDir, attacker)); err != nil {
		t.Fatal(err)
	}
	if root, err := OpenAccount(f, env, attacker); err == nil {
		_ = root.Close()
		t.Fatal("a symlinked account folder was opened")
	}
	// accounts itself as a symlink to another folder of the recording folder.
	_, f2, env2 := okFolder(t)
	rec2 := filepath.Join(f2.Root, f2.Rel)
	mkdir(t, filepath.Join(rec2, "elsewhere"))
	if err := os.Symlink("elsewhere", filepath.Join(rec2, AccountsDir)); err != nil {
		t.Fatal(err)
	}
	if root, err := OpenAccount(f2, env2, attacker); err == nil {
		_ = root.Close()
		t.Fatal("a symlinked accounts folder was opened")
	}
	if entries, _ := os.ReadDir(filepath.Join(rec2, "elsewhere")); len(entries) != 0 {
		t.Errorf("something was created through the symlink: %v", entries)
	}
}

// A malformed key never becomes a path, and a folder that is not ok gets no account folder.
func TestOpenAccountRefusesBadKeysAndUnusableFolders(t *testing.T) {
	t.Parallel()
	fx, f, env := okFolder(t)
	for _, key := range []string{"", "..", "../../../../../../../../tmp", "0123456789ABCDEFGHJKMNPQRs"} {
		if root, err := OpenAccount(f, env, key); !errors.Is(err, ErrBadKey) {
			if root != nil {
				_ = root.Close()
			}
			t.Errorf("key %q: %v, want ErrBadKey", key, err)
		}
	}
	key, _ := NewKey()
	foreign := env
	foreign.Store = "0123456789ABCDEFGHJKMNPQRS"
	if root, err := OpenAccount(f, foreign, key); !errors.Is(err, ErrNotUsable) {
		if root != nil {
			_ = root.Close()
		}
		t.Errorf("foreign folder: %v, want ErrNotUsable", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.recordings, AccountsDir)); err == nil {
		t.Error("an accounts folder was created in a foreign folder")
	}
	// In sandbox mode a folder with the marker of production of another store is foreign, not
	// readonly: ErrNotUsable, not model.ErrSandbox (code review N-4); nothing is written either way.
	foreign.Sandbox = true
	if root, err := OpenAccount(f, foreign, key); !errors.Is(err, ErrNotUsable) || errors.Is(err, model.ErrSandbox) {
		if root != nil {
			_ = root.Close()
		}
		t.Errorf("foreign folder of production in sandbox mode: %v, want ErrNotUsable", err)
	}
	if _, err := os.Lstat(filepath.Join(fx.recordings, AccountsDir)); err == nil {
		t.Error("an accounts folder was created in a foreign folder")
	}
}
