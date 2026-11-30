package timeshift

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"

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
func removePiece(s Space, p Place, dir string, n int) (int64, error) {
	return step(s, p, func() (int64, error) { return removeFile(p, piecePath(dir, n)) })
}

// step runs fn as one step on the file system of p (Space.Do) and returns its result. The result
// of a step that did not return in time is never read.
func step[T any](s Space, p Place, fn func() (T, error)) (T, error) {
	var zero T
	res := new(T)
	err := s.Do(p, func() (err error) {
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

// removeDir deletes the pieces of a buffer folder one by one and then the folder when it is
// empty. A file of another name or a symlink stays, and with it the folder (SM-32). Each file is
// a step of its own, so a long deletion does not hold up the checks of the location.
func removeDir(s Space, p Place, dir string) (files int, bytes int64, err error) {
	names, err := step(s, p, func() ([]string, error) { return paths.ReadDirNames(p.Root, dir, 0) })
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	var first error
	for _, name := range names {
		if !piecePattern.MatchString(name) {
			continue
		}
		n, err := step(s, p, func() (int64, error) { return removeFile(p, path.Join(dir, name)) })
		if errors.Is(err, ErrNotResponding) {
			return files, bytes, err
		}
		if err != nil {
			if first == nil && !errors.Is(err, paths.ErrNotRegular) {
				first = err
			}
			continue
		}
		files++
		bytes += n
	}
	err = s.Do(p, func() error { return paths.RemoveEmptyDir(p.Root, dir) })
	if err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
		first = err
	}
	return files, bytes, first
}

// dirSize sums the pieces of a buffer folder.
func dirSize(p Place, dir string) int64 {
	names, err := paths.ReadDirNames(p.Root, dir, 0)
	if err != nil {
		return 0
	}
	keep := names[:0]
	for _, n := range names {
		if piecePattern.MatchString(n) {
			keep = append(keep, n)
		}
	}
	entries, err := paths.LstatAll(p.Root, dir, keep)
	if err != nil {
		return 0
	}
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
func bufferDirs(p Place) ([]string, error) {
	names, err := paths.ReadDirNames(p.Root, ".", 0)
	if err != nil {
		return nil, err
	}
	keep := names[:0]
	for _, n := range names {
		if ownerPattern.MatchString(n) {
			keep = append(keep, n)
		}
	}
	entries, err := paths.LstatAll(p.Root, ".", keep)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type()&fs.ModeType == fs.ModeDir {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
