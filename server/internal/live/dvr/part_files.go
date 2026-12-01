package dvr

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"syscall"
)

// The files of a recording below its location (11 10.2, T-25): the folder <recording-ulid>/
// (0700) with the parts <seq:06>.ts and their indexes <seq:06>.idx (0600). Every file is created
// relative to the folder the location opened when it checked it (Space.OpenRoot), so a name cannot
// leave it, a symlink out of it is refused (rule 4) and a share that went away gives an error
// instead of a file in the empty mount point. An existing file is never taken over (O_EXCL), and
// nothing here deletes: the purge of a deleted recording is the planner's (P5).

const (
	dirMode  = 0o700
	fileMode = 0o600
)

// recordingPattern is a recording folder (a ULID), partPattern a part or an index.
var (
	recordingPattern = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	partPattern      = regexp.MustCompile(`^[0-9]{6}\.(ts|idx)$`)
)

// IsRecordingDir reports whether name is that of a recording folder (the own pattern).
func IsRecordingDir(name string) bool { return recordingPattern.MatchString(name) }

// IsPartFile reports whether name is that of a part or an index (the own pattern).
func IsPartFile(name string) bool { return partPattern.MatchString(name) }

// PartPath and IndexPath are the paths of part seq of a recording relative to its location.
func PartPath(recordingID string, seq int) string {
	return path.Join(recordingID, fmt.Sprintf("%06d.ts", seq))
}

func IndexPath(recordingID string, seq int) string {
	return path.Join(recordingID, fmt.Sprintf("%06d.idx", seq))
}

// errNoSpace is the write error of a full disk.
var errNoSpace error = syscall.ENOSPC

// noSpace reports whether err means a full disk or a full quota.
func noSpace(err error) bool {
	return errors.Is(err, ErrStorageFull) || errors.Is(err, errNoSpace) || errors.Is(err, syscall.EDQUOT)
}

// gapOf is the gap of a write error: storage_full for a full disk, storage_missing otherwise.
func gapOf(err error) Reason {
	if noSpace(err) {
		return GapStorageFull
	}
	return GapStorageMissing
}

// partFiles are the open files of the part being written.
type partFiles struct {
	ts, idx *os.File
}

// createPart creates the folder of the recording if it is not there (0700) and the files of part
// seq (0600) in the root r, then saves the folder entries (11 5.3). The files must not exist.
func createPart(r *os.Root, recordingID string, seq int) (pf partFiles, err error) {
	if err := r.Mkdir(recordingID, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return pf, err
	}
	if fi, err := r.Lstat(recordingID); err != nil || !fi.IsDir() {
		return pf, errors.Join(fmt.Errorf("dvr: %s is no folder", recordingID), err)
	}
	if err := r.Chmod(recordingID, dirMode); err != nil { // the umask may have taken bits away
		return pf, err
	}
	open := func(name string) (*os.File, error) {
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
	defer func() {
		if err != nil {
			pf.close()
		}
	}()
	if pf.ts, err = open(PartPath(recordingID, seq)); err != nil {
		return pf, err
	}
	if pf.idx, err = open(IndexPath(recordingID, seq)); err != nil {
		return pf, err
	}
	if _, err = pf.idx.Write(indexHeader()); err != nil {
		return pf, err
	}
	return pf, syncDir(r, recordingID)
}

// syncDir saves the entries of the folder rel of r and of r itself.
func syncDir(r *os.Root, rel string) error {
	for _, name := range []string{rel, "."} {
		d, err := r.Open(name)
		if err != nil {
			return err
		}
		err = d.Sync()
		_ = d.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (pf *partFiles) close() {
	if pf.ts != nil {
		_ = pf.ts.Close()
	}
	if pf.idx != nil {
		_ = pf.idx.Close()
	}
	pf.ts, pf.idx = nil, nil
}
