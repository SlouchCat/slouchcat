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
