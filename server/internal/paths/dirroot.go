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
