package paths

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Dir is a directory below a root, opened once: its entries are listed and its files deleted
// through its own descriptor. A symlink of its name is refused, and a symlink put in its place
// after it was opened is never followed, so a deletion cannot reach the folder a link points at
// (SM-32). Like Remove it deletes regular files only, one at a time, never recursively.
type Dir struct {
	r *os.Root
	f *os.File // the directory itself, for the listing
}

// afterLook runs between the look at a directory and its open (tests: a swap in between).
var afterLook func()

// OpenDir opens the directory rel below root. Anything but a directory, a symlink above all, is
// ErrNotDir; an entry that changed between the look and the open is ErrChanged.
func OpenDir(root Root, rel string) (*Dir, error) {
	if _, err := Resolve(root, rel); err != nil {
		return nil, err
	}
	r, err := Open(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	fi, err := r.Lstat(rel)
	if err != nil {
		return nil, fmt.Errorf("open directory %s: %w", rel, err)
	}
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("open directory %s: %w", rel, ErrNotDir)
	}
	if afterLook != nil {
		afterLook()
	}
	sub, err := r.OpenRoot(rel)
	if err != nil {
		return nil, fmt.Errorf("open directory %s: %w", rel, err)
	}
	f, err := sub.Open(".")
	if err == nil {
		var st fs.FileInfo
		if st, err = f.Stat(); err == nil && !os.SameFile(fi, st) {
			err = ErrChanged
		}
		if err != nil {
			_ = f.Close()
		}
	}
	if err != nil {
		_ = sub.Close()
		return nil, fmt.Errorf("open directory %s: %w", rel, err)
	}
	return &Dir{r: sub, f: f}, nil
}

// Names reads up to n further names of the directory (os.File.Readdirnames).
func (d *Dir) Names(n int) ([]string, error) { return d.f.Readdirnames(n) }

// Remove deletes the regular file name, an entry of the directory itself, and returns its size.
// A symlink or anything else is refused as ErrNotRegular; a missing file wraps fs.ErrNotExist.
func (d *Dir) Remove(name string) (int64, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return 0, fmt.Errorf("remove %q: %w", name, ErrOutsideRoot)
	}
	fi, err := d.r.Lstat(name)
	if err != nil {
		return 0, fmt.Errorf("remove %s: %w", name, err)
	}
	if !fi.Mode().IsRegular() {
		return 0, fmt.Errorf("remove %s: %w", name, ErrNotRegular)
	}
	if err := d.r.Remove(name); err != nil {
		return 0, fmt.Errorf("remove %s: %w", name, err)
	}
	return fi.Size(), nil
}

// Close closes the directory.
func (d *Dir) Close() error { return errors.Join(d.f.Close(), d.r.Close()) }
