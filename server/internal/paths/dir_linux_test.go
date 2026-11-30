//go:build linux

package paths

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A Dir is never a symlink, and it deletes regular files of its own only.
func TestOpenDirRefusesLinks(t *testing.T) {
	base := t.TempDir()
	root, err := NewRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDir(root, "link"); !errors.Is(err, ErrNotDir) {
		t.Fatalf("open through a link: %v", err)
	}
	if _, err := OpenDir(root, "../x"); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("open outside: %v", err)
	}
	if err := os.Symlink("a", filepath.Join(target, "b")); err != nil {
		t.Fatal(err)
	}
	d, err := OpenDir(root, "target")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	names, err := d.Names(-1)
	if err != nil || len(names) != 2 {
		t.Fatalf("names %v, %v", names, err)
	}
	if _, err := d.Remove("b"); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("remove a link: %v", err)
	}
	if _, err := d.Remove("../link"); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("remove outside: %v", err)
	}
	if n, err := d.Remove("a"); err != nil || n != 1 {
		t.Fatalf("remove: %d, %v", n, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "b")); err != nil {
		t.Fatal("the link went")
	}
}

// A directory swapped for a link between the look and the open is refused (ErrChanged).
func TestOpenDirSwapped(t *testing.T) {
	base := t.TempDir()
	root, err := NewRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"dir", "other"} {
		if err := os.Mkdir(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	afterLook = func() {
		_ = os.Rename(filepath.Join(base, "dir"), filepath.Join(base, "gone"))
		_ = os.Symlink("other", filepath.Join(base, "dir"))
	}
	t.Cleanup(func() { afterLook = nil })
	if d, err := OpenDir(root, "dir"); !errors.Is(err, ErrChanged) {
		if d != nil {
			_ = d.Close()
		}
		t.Fatalf("open of a swapped directory: %v", err)
	}
}
