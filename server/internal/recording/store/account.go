package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Account is the folder of one account in the recording folder, opened as a root of its own
// (K32-S-04). OpenAccount is its only constructor, and it never hands the root out.
//
// The rule for every later package: writing and deleting in the recording folder happen only
// through methods of this type, so each of them stays behind the check of OpenAccount (state ok,
// the marker of the store and the running mode) and the guard of the sandbox sees them as sites of
// their own (internal/sandboxguard/sites.txt). Before every delete such a method reads the marker
// again (K32-S-02).
type Account struct {
	root *os.Root
}

// Close closes the account folder.
func (a *Account) Close() error { return a.root.Close() }

// OpenAccount opens the folder of the account with key below accounts/ of the recording folder f
// as a root of its own (K32-S-04): what an account reads, writes or deletes later lies below it.
// The key must have the form of K32-S-03 (ErrBadKey). The folder must be in the state ok: in
// sandbox mode the folder of this installation's production (readonly) answers model.ErrSandbox,
// every other state ErrNotUsable, and nothing is written. The marker is read again right before
// the first write. accounts and the account folder are created with mode 0700 when missing and
// must be real directories, never symlinks (paths.OpenDirIn). Class marked in
// internal/sandboxguard/sites.txt.
func OpenAccount(f Folder, env Env, key string) (*Account, error) {
	if !ValidKey(key) {
		return nil, ErrBadKey
	}
	rep := Inspect(f, env)
	switch st := StateOf(f, rep); st {
	case StateOK:
	case StateReadonly:
		return nil, fmt.Errorf("recording store: a folder of production in sandbox mode: %w", model.ErrSandbox)
	default:
		return nil, fmt.Errorf("%w: state %s", ErrNotUsable, st)
	}
	dir, err := openFolder(f, env, rep.dir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	m, err := readMarker(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: marker", ErrNotUsable)
	}
	if st := m.Compare(env.Store, env.Sandbox); st != MarkerMatch {
		if st == MarkerOtherMode && m.Mode == ModeProduction {
			return nil, fmt.Errorf("recording store: a folder of production in sandbox mode: %w", model.ErrSandbox)
		}
		return nil, fmt.Errorf("%w: marker %s", ErrNotUsable, st)
	}
	// subdir opens the real directory name of parent as a root, created with mode 0700 when
	// missing. A literal, so its one write stays a site of OpenAccount, behind the marker check.
	subdir := func(parent *os.Root, name string) (*os.Root, error) {
		if _, err := parent.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, fmt.Errorf("recording store: create folder: %w", err)
			}
		}
		sub, err := paths.OpenDirIn(parent, name)
		if err != nil {
			return nil, fmt.Errorf("recording store: open folder: %w", err)
		}
		return sub, nil
	}
	accounts, err := subdir(dir, AccountsDir)
	if err != nil {
		return nil, err
	}
	defer accounts.Close()
	root, err := subdir(accounts, key)
	if err != nil {
		return nil, err
	}
	return &Account{root: root}, nil
}
