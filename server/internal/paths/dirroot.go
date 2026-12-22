package paths

import (
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// OpenDirIn opens the directory name of parent as a root of its own (concept 32, K32-S-04). An
// *os.Root follows symlinks that stay inside it, so a symlink in parent could lead one folder into
// another; OpenDirIn refuses that: name is one path element (no separator, not "." or ".."), the
// entry must be a real directory by lstat, and the opened root must be that very directory (same
// device and inode), else ErrNotDir or ErrChanged and nothing stays open. It writes nothing.
func OpenDirIn(parent *os.Root, name string) (*os.Root, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return nil, fmt.Errorf("%w: %q", ErrOutsideRoot, name)
	}
	fi, err := parent.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("open directory %s: %w", name, err)
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("open directory %s: %w", name, ErrNotDir)
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open directory %s: %w", name, err)
	}
	opened, err := sub.Stat(".")
	if err != nil {
		_ = sub.Close()
		return nil, fmt.Errorf("open directory %s: %w", name, err)
	}
	if !os.SameFile(fi, opened) {
		_ = sub.Close()
		return nil, fmt.Errorf("open directory %s: %w", name, ErrChanged)
	}
	return sub, nil
}

// IdentityOf is the device and inode of a file as lstat or stat returned it; zero on a platform
// without them. Two folders on one file system share the device.
func IdentityOf(fi fs.FileInfo) FileID { return fileIDOf(fi) }

// testHookBeforeUnlink runs between the lstat and the delete of RemoveFileIn and RemoveEmptyDirIn;
// tests swap the entry there.
var testHookBeforeUnlink = func(string) {}

// RemoveFileIn deletes the regular file name directly in dir, a directory opened as a root of its
// own (OpenDirIn; concept 32, K32-T-18). name is one path element as for OpenDirIn; the entry is
// looked at with lstat, so a symlink, a directory or a device is refused as ErrNotRegular and
// stays. The delete itself is an unlinkat for a file only: an empty directory put in its place after
// the lstat stays. A missing file answers an error that wraps fs.ErrNotExist. It deletes nothing
// else.
func RemoveFileIn(dir *os.Root, name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: %q", ErrOutsideRoot, name)
	}
	fi, err := dir.Lstat(name)
	if err != nil {
		return fmt.Errorf("remove %s: %w", name, err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("remove %s: %w", name, ErrNotRegular)
	}
	testHookBeforeUnlink(name)
	if err := unlinkIn(dir, name, false); err != nil {
		return fmt.Errorf("remove %s: %w", name, err)
	}
	return nil
}

// RemoveEmptyDirIn deletes the directory name directly in parent when it is empty; a directory with
// any entry left stays (the error of rmdir, ENOTEMPTY). name is one path element as for OpenDirIn;
// a symlink is refused as ErrNotDir and stays. The delete is an unlinkat for a directory only: a file
// put in its place after the lstat stays. It never deletes recursively.
func RemoveEmptyDirIn(parent *os.Root, name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("%w: %q", ErrOutsideRoot, name)
	}
	fi, err := parent.Lstat(name)
	if err != nil {
		return fmt.Errorf("remove directory %s: %w", name, err)
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("remove directory %s: %w", name, ErrNotDir)
	}
	testHookBeforeUnlink(name)
	if err := unlinkIn(parent, name, true); err != nil {
		return fmt.Errorf("remove directory %s: %w", name, err)
	}
	return nil
}
