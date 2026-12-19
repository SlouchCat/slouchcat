package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Sweeper deletes what the delete list names (K32-T-18): the two files and the folder of a deleted
// recording, the empty folder of a deleted account. It is the one type besides Account that deletes
// in the recording folder, and it is as narrow: it knows the folder and the environment, never hands
// a root out, opens the folder only in the state ok and reads the marker again before every single
// delete, which must carry the store id of the setting and the running mode (K32-S-02). It never
// deletes recursively, never follows a symlink and never touches the marker. Class marked in
// internal/sandboxguard/sites.txt.
type Sweeper struct {
	f   Folder
	env Env
}

// NewSweeper returns the sweeper of the recording folder f with the store id and the running mode of
// env.
func NewSweeper(f Folder, env Env) Sweeper { return Sweeper{f: f, env: env} }

// Swept is what a sweep left in the folder: Kept says that something the server did not create
// stays (a foreign entry in the folder of the recording or of the account, or a symlink in the
// place of a folder or a file); it counts among the unknown files of the comparison.
type Swept struct {
	Kept bool
}

// SplitRecordingPath splits the path of a recording on the delete list, accounts/<account
// key>/<recording key>, into its two keys; anything else is ErrBadKey.
func SplitRecordingPath(rel string) (account, recording string, err error) {
	parts := strings.Split(rel, "/")
	if len(parts) != 3 || parts[0] != AccountsDir || !ValidKey(parts[1]) || !ValidKey(parts[2]) {
		return "", "", ErrBadKey
	}
	return parts[1], parts[2], nil
}

// RecordingPath is the path of a recording relative to the recording folder.
func RecordingPath(account, recording string) string {
	return path.Join(AccountsDir, account, recording)
}

// AccountPath is the path of the folder of an account relative to the recording folder.
func AccountPath(account string) string { return path.Join(AccountsDir, account) }

// RemoveRecording deletes the recording at rel (accounts/<account key>/<recording key>): exactly the
// files aufnahme.ts and index, then its folder when it is empty. What is missing counts as deleted.
// An error leaves the rest for the next run: the folder not ok, a marker that does not match
// (ErrNotUsable, model.ErrSandbox), a file that cannot be deleted. Class marked in
// internal/sandboxguard/sites.txt.
func (s Sweeper) RemoveRecording(rel string) (Swept, error) {
	key, rec, err := SplitRecordingPath(rel)
	if err != nil {
		return Swept{}, err
	}
	dir, err := openMarked(s.f, s.env)
	if err != nil {
		return Swept{}, err
	}
	defer dir.Close()
	acct, gone, err := openExisting(dir, key)
	if errors.Is(err, errDone) {
		return gone, nil
	}
	if err != nil {
		return Swept{}, err
	}
	defer acct.Close()
	recDir, err := paths.OpenDirIn(acct, rec)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Swept{}, nil
	case errors.Is(err, paths.ErrNotDir):
		return Swept{Kept: true}, nil
	case err != nil:
		return Swept{}, fmt.Errorf("recording store: recording folder: %w", errClassOnly(err))
	}
	defer recDir.Close()
	var out Swept
	for _, name := range []string{FileName, IndexName} {
		if err := checkMarker(dir, s.env); err != nil {
			return Swept{}, err
		}
		var err error
		if out, err = fileRemoved(paths.RemoveFileIn(recDir, name), out); err != nil {
			return Swept{}, fmt.Errorf("recording store: delete %s: %w", name, err)
		}
	}
	if err := checkMarker(dir, s.env); err != nil {
		return Swept{}, err
	}
	return removeDir(acct, rec, out)
}

// RemoveAccount deletes the folder of a deleted account at rel (accounts/<account key>) when it is
// empty; a folder with an entry stays (Swept.Kept). Class marked in internal/sandboxguard/sites.txt.
func (s Sweeper) RemoveAccount(rel string) (Swept, error) {
	parts := strings.Split(rel, "/")
	if len(parts) != 2 || parts[0] != AccountsDir || !ValidKey(parts[1]) {
		return Swept{}, ErrBadKey
	}
	dir, err := openMarked(s.f, s.env)
	if err != nil {
		return Swept{}, err
	}
	defer dir.Close()
	accounts, err := paths.OpenDirIn(dir, AccountsDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Swept{}, nil
	case errors.Is(err, paths.ErrNotDir):
		return Swept{Kept: true}, nil
	case err != nil:
		return Swept{}, fmt.Errorf("recording store: accounts folder: %w", errClassOnly(err))
	}
	defer accounts.Close()
	if err := checkMarker(dir, s.env); err != nil {
		return Swept{}, err
	}
	return removeDir(accounts, parts[1], Swept{})
}

// openExisting opens accounts/<key> of dir without creating anything; a missing folder is errDone
// (the recording is gone), a symlink in its place stays (Kept, errDone).
func openExisting(dir *os.Root, key string) (*os.Root, Swept, error) {
	accounts, err := paths.OpenDirIn(dir, AccountsDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, Swept{}, errDone
	case errors.Is(err, paths.ErrNotDir):
		return nil, Swept{Kept: true}, errDone
	case err != nil:
		return nil, Swept{}, fmt.Errorf("recording store: accounts folder: %w", errClassOnly(err))
	}
	defer accounts.Close()
	acct, err := paths.OpenDirIn(accounts, key)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, Swept{}, errDone
	case errors.Is(err, paths.ErrNotDir):
		return nil, Swept{Kept: true}, errDone
	case err != nil:
		return nil, Swept{}, fmt.Errorf("recording store: account folder: %w", errClassOnly(err))
	}
	return acct, Swept{}, nil
}

// errDone tells RemoveRecording that there is nothing left to delete.
var errDone = errors.New("recording store: nothing to delete")

// removeDir removes the empty folder name of parent; one with an entry left stays (Kept).
func removeDir(parent *os.Root, name string, out Swept) (Swept, error) {
	out, err := dirRemoved(paths.RemoveEmptyDirIn(parent, name), out)
	if err != nil {
		return Swept{}, fmt.Errorf("recording store: delete folder: %w", err)
	}
	return out, nil
}

// fileRemoved judges the result err of deleting one of the two files of a recording: gone is done;
// an entry that is no regular file, also one swapped for a directory between the check and the
// unlinkat (EISDIR, ENOTDIR, the fixed kind of S-1), stays as unknown (Kept) and the entry of the
// delete list is done; anything else is an error of its class only.
func fileRemoved(err error, out Swept) (Swept, error) {
	switch {
	case err == nil, errors.Is(err, fs.ErrNotExist):
	case errors.Is(err, paths.ErrNotRegular), errors.Is(err, syscall.EISDIR), errors.Is(err, syscall.ENOTDIR):
		out.Kept = true
	default:
		return out, errClassOnly(err)
	}
	return out, nil
}

// dirRemoved judges the result err of deleting an empty folder: gone is done; a folder with an entry
// left or an entry that is no folder, also one swapped between the check and the unlinkat (ENOTDIR,
// EISDIR), stays as unknown (Kept); anything else is an error of its class only.
func dirRemoved(err error, out Swept) (Swept, error) {
	switch {
	case err == nil, errors.Is(err, fs.ErrNotExist):
	case errors.Is(err, syscall.ENOTEMPTY), errors.Is(err, syscall.EEXIST), errors.Is(err, paths.ErrNotDir),
		errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.EISDIR):
		out.Kept = true
	default:
		return out, errClassOnly(err)
	}
	return out, nil
}

// errClassOnly keeps the class of err and drops its text, which carries the keys of the path: one of
// the sentinels of paths that err wraps (ErrNotDir, ErrNotRegular, ErrChanged, ErrOutsideRoot), else
// its errno, else a fixed text.
func errClassOnly(err error) error {
	for _, sentinel := range []error{paths.ErrNotDir, paths.ErrNotRegular, paths.ErrChanged, paths.ErrOutsideRoot} {
		if errors.Is(err, sentinel) {
			return sentinel
		}
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno
	}
	return errors.New("not deleted")
}
