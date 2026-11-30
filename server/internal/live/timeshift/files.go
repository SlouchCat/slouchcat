package timeshift

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The files of a buffer below the location (10 3.1, T-25): every access goes through the root of
// the place (rule 4), so a name cannot leave it and a symlink out of it is refused; deleting goes
// through paths.Remove and paths.RemoveEmptyDir (ADR 0032), one file at a time.

// piecePattern is the name of a piece; nothing else in a buffer folder is ever deleted.
var piecePattern = regexp.MustCompile(`^[0-9]{6}\.ts$`)

// The modes of 04 14.6.
const (
	dirMode  = 0o700
	fileMode = 0o600
)

func pieceName(n int) string { return fmt.Sprintf("%06d.ts", n) }

func piecePath(dir string, n int) string { return path.Join(dir, pieceName(n)) }

// errOccupied: the folder name of the tune is taken (a foreign file in an old folder, an owner that
// does not let go). It says nothing about the location.
var errOccupied = errors.New("timeshift: the folder of the tune is taken")

// newDir creates the folder of a new buffer, right after the marker and the file system of the
// location were checked (Space.DoChecked): never in an empty mount point (SM-33). When the tune had
// a buffer before whose folder could not be deleted (the share was away), its leftover goes first:
// a buffer never writes into a folder that it did not create. The caller holds the name (Pool.take).
func newDir(s Space, p Place, dir string) error {
	create := func() error { return makeDir(p, dir) }
	err := s.DoChecked(p, create)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if _, _, err = removeDir(s.DoChecked, p, dir); errors.Is(err, ErrNotResponding) {
		return err
	}
	if err = s.DoChecked(p, create); errors.Is(err, fs.ErrExist) {
		return errors.Join(errOccupied, err)
	}
	return err
}

// makeDir creates the folder of a buffer (0700). An existing entry of that name is an error: a
// folder is never taken over.
func makeDir(p Place, dir string) error {
	r, err := paths.Open(p.Root)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := r.Mkdir(dir, dirMode); err != nil {
		return err
	}
	return r.Chmod(dir, dirMode) // the umask may have taken bits away; never more than 0700
}

// createPiece creates a new piece file (0600) for writing.
func createPiece(p Place, dir string, n int) (*os.File, error) {
	r, err := paths.Open(p.Root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	name := piecePath(dir, n)
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// openPiece opens a piece for reading.
func openPiece(p Place, dir string, n int) (*os.File, error) {
	r, err := paths.Open(p.Root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return r.Open(piecePath(dir, n))
}

// removePiece deletes one piece and returns its size; a missing piece is no error.
func removePiece(do steps, p Place, dir string, n int) (int64, error) {
	return step(do, p, func() (int64, error) { return removeFile(p, piecePath(dir, n)) })
}

// steps runs the steps on the file system of a place: Space.Do, or Space.DoChecked for a sweep.
type steps func(p Place, fn func() error) error

// step runs fn as one step on p and returns its result. The result of a step that did not return
// in time is never read.
func step[T any](do steps, p Place, fn func() (T, error)) (T, error) {
	var zero T
	res := new(T)
	err := do(p, func() (err error) {
		*res, err = fn()
		return err
	})
	if errors.Is(err, ErrNotResponding) {
		return zero, err
	}
	return *res, err
}

func removeFile(p Place, rel string) (int64, error) {
	var size int64
	if r, err := paths.Open(p.Root); err == nil {
		if fi, err := r.Lstat(rel); err == nil && fi.Mode().IsRegular() {
			size = fi.Size()
		}
		_ = r.Close()
	}
	if err := paths.Remove(p.Root, rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	return size, nil
}

// errForeign: every piece of the folder is gone, and it stays for something that is none.
var errForeign = errors.New("timeshift: the folder holds something foreign")

// removeDir deletes the pieces of a buffer folder one by one and then the folder when it is
// empty. The folder is opened once and its pieces are deleted through that descriptor: a symlink
// of its name is no folder of a buffer, and one put in its place later is never followed (SM-32).
// A file of another name or a symlink in it stays, and with it the folder. Each file is a step of
// its own, so a long deletion does not hold up the checks of the location.
func removeDir(do steps, p Place, dir string) (files int, bytes int64, err error) {
	d, err := step(do, p, func() (*paths.Dir, error) { return paths.OpenDir(p.Root, dir) })
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, 0, nil
		}
		if errors.Is(err, paths.ErrNotDir) {
			err = errors.Join(errForeign, err)
		}
		return 0, 0, err
	}
	names, err := readNames(do, p, d.Names, piecePattern)
	if errors.Is(err, ErrNotResponding) {
		return 0, 0, err // the step still holds d
	}
	first := err
	for _, name := range names {
		n, err := step(do, p, func() (int64, error) { return d.Remove(name) })
		if errors.Is(err, ErrNotResponding) {
			return files, bytes, err
		}
		if err != nil {
			if first == nil && !errors.Is(err, paths.ErrNotRegular) && !errors.Is(err, fs.ErrNotExist) {
				first = err
			}
			continue
		}
		files++
		bytes += n
	}
	if err := do(p, d.Close); errors.Is(err, ErrNotResponding) {
		return files, bytes, err
	}
	if first != nil {
		return files, bytes, first
	}
	err = do(p, func() error { return paths.RemoveEmptyDir(p.Root, dir) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
			err = errors.Join(errForeign, err)
		}
		return files, bytes, err
	}
	return files, bytes, nil
}

// listStep is how many entries one step reads. Only the steps are bounded in time, not a listing
// or a deletion as a whole, so any number of files is cleaned up in the end.
const listStep = 256

// listNames lists the entries of the folder rel whose names match, in steps.
func listNames(do steps, p Place, rel string, match *regexp.Regexp) ([]string, error) {
	d, err := step(do, p, func() (*os.File, error) {
		r, err := paths.Open(p.Root)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return r.Open(rel)
	})
	if err != nil {
		return nil, err
	}
	out, err := readNames(do, p, d.Readdirnames, match)
	if errors.Is(err, ErrNotResponding) {
		return nil, err // the step still holds d
	}
	return out, errors.Join(err, do(p, d.Close))
}

// readNames reads the names of an open folder that match, listStep at a time, each read a step.
func readNames(do steps, p Place, read func(n int) ([]string, error), match *regexp.Regexp) ([]string, error) {
	var out []string
	for {
		names, err := step(do, p, func() ([]string, error) { return read(listStep) })
		if errors.Is(err, ErrNotResponding) {
			return nil, err
		}
		for _, n := range names {
			if match.MatchString(n) {
				out = append(out, n)
			}
		}
		if err != nil || len(names) == 0 {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return out, err
		}
	}
}

// lstatAll looks at the entries names of the folder rel in steps, without following a symlink.
func lstatAll(do steps, p Place, rel string, names []string) ([]fs.DirEntry, error) {
	var out []fs.DirEntry
	for part := range slices.Chunk(names, listStep) {
		entries, err := step(do, p, func() ([]fs.DirEntry, error) { return paths.LstatAll(p.Root, rel, part) })
		if err != nil {
			return nil, err
		}
		out = append(out, entries...)
	}
	return out, nil
}

// dirSize sums the pieces of a buffer folder; 0 when it cannot be read.
func dirSize(do steps, p Place, dir string) int64 {
	names, err := listNames(do, p, dir, piecePattern)
	if err != nil {
		return 0
	}
	entries, _ := lstatAll(do, p, dir, names)
	var sum int64
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			sum += fi.Size()
		}
	}
	return sum
}

// bufferDirs lists the folders of the own pattern below the place: real directories only, never a
// symlink of that name.
func bufferDirs(do steps, p Place) ([]string, error) {
	names, err := listNames(do, p, ".", ownerPattern)
	if err != nil {
		return nil, err
	}
	entries, err := lstatAll(do, p, ".", names)
	if err != nil {
		return nil, err
	}
	if len(entries) < len(names) { // an entry that could not be looked at: not looked through (N2)
		return nil, fmt.Errorf("timeshift: %d of %d folders not readable", len(names)-len(entries), len(names))
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type()&fs.ModeType == fs.ModeDir {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
