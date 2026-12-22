package paths

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// RemoveFileIn and RemoveEmptyDirIn delete exactly one entry of the opened directory: a regular
// file, an empty directory. A symlink is never followed and stays, as does its target; a directory
// with an entry stays; a path with a separator or ".." is refused (concept 32, K32-T-18).
func TestRemoveInDeletesOnlyOneEntry(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"empty", "full"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "file"))
	write(filepath.Join(dir, "full", "kept"))
	write(filepath.Join(outside, "target"))
	if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(dir, "filelink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "dirlink")); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	for name, want := range map[string]error{"filelink": ErrNotRegular, "empty": ErrNotRegular, "missing": fs.ErrNotExist,
		"../file": ErrOutsideRoot, "full/kept": ErrOutsideRoot, "..": ErrOutsideRoot} {
		if err := RemoveFileIn(r, name); !errors.Is(err, want) {
			t.Errorf("RemoveFileIn(%q) = %v, want %v", name, err, want)
		}
	}
	for name, want := range map[string]error{"dirlink": ErrNotDir, "file": ErrNotDir, "missing": fs.ErrNotExist,
		"full": syscall.ENOTEMPTY, ".": ErrOutsideRoot, "full/../empty": ErrOutsideRoot} {
		if err := RemoveEmptyDirIn(r, name); !errors.Is(err, want) {
			t.Errorf("RemoveEmptyDirIn(%q) = %v, want %v", name, err, want)
		}
	}
	if err := RemoveFileIn(r, "file"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveEmptyDirIn(r, "empty"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, "file"), filepath.Join(dir, "empty")} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s still there: %v", p, err)
		}
	}
	for _, p := range []string{filepath.Join(dir, "filelink"), filepath.Join(dir, "dirlink"), filepath.Join(dir, "full", "kept"),
		filepath.Join(outside, "target")} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s gone: %v", p, err)
		}
	}
}

// An entry swapped between the lstat and the delete for one of the other kind stays: a file in the
// place of the folder is not deleted by RemoveEmptyDirIn, an empty folder in the place of the file not
// by RemoveFileIn (unlinkat with a fixed kind).
func TestRemoveInKeepsAnEntrySwappedForTheOtherKind(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer func() { testHookBeforeUnlink = func(string) {} }()
	testHookBeforeUnlink = func(name string) {
		p := filepath.Join(dir, name)
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		var err error
		if name == "folder" {
			err = os.WriteFile(p, []byte("swapped"), 0o600)
		} else {
			err = os.Mkdir(p, 0o700)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveEmptyDirIn(r, "folder"); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("RemoveEmptyDirIn of a swapped file = %v, want ENOTDIR", err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "folder")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the file in the place of the folder: %v, %v", fi, err)
	}
	if err := RemoveFileIn(r, "file"); !errors.Is(err, syscall.EISDIR) {
		t.Errorf("RemoveFileIn of a swapped folder = %v, want EISDIR", err)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "file")); err != nil || !fi.IsDir() {
		t.Errorf("the folder in the place of the file: %v, %v", fi, err)
	}
}
