package paths

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// OpenDirIn opens only a real directory of the parent as a root of its own: a symlink to another
// folder of the same parent, a file, "..", a name with a separator and a missing name are refused
// (concept 32, K32-S-04).
func TestOpenDirInRefusesEverythingButARealDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"own", "other"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "other", "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()

	sub, err := OpenDirIn(parent, "own")
	if err != nil {
		t.Fatalf("a real directory: %v", err)
	}
	if _, err := sub.Stat("../other/secret"); err == nil {
		t.Error("the opened root reaches its sibling through ..")
	}
	_ = sub.Close()

	for name, want := range map[string]error{
		"link": ErrNotDir, "file": ErrNotDir, "..": ErrOutsideRoot, ".": ErrOutsideRoot, "": ErrOutsideRoot,
		"own/x": ErrOutsideRoot, "missing": os.ErrNotExist,
	} {
		if sub, err := OpenDirIn(parent, name); !errors.Is(err, want) {
			if sub != nil {
				_ = sub.Close()
			}
			t.Errorf("OpenDirIn(%q) = %v, want %v", name, err, want)
		}
	}
}

// SpaceAt reads free and total bytes of the file system through the directory, and refuses a path
// that leaves the root.
func TestSpaceAtReadsTheFileSystem(t *testing.T) {
	root, err := NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	free, total, err := SpaceAt(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	if total <= 0 || free < 0 || free > total {
		t.Errorf("free %d of total %d", free, total)
	}
	if _, _, err := SpaceAt(root, "../x"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("SpaceAt(../x) = %v, want ErrOutsideRoot", err)
	}
}

// IdentityOf names the device of a folder: two folders of one file system share it.
func TestIdentityOfSharesTheDeviceOnOneFileSystem(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := os.Stat(filepath.Join(dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	ia, ib := IdentityOf(a), IdentityOf(b)
	if ia.Dev == 0 || ia.Dev != ib.Dev || ia.Inode == ib.Inode {
		t.Errorf("identities %v and %v", ia, ib)
	}
}
