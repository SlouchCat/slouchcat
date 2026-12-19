package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// OpenAccount opens the folder of the account with key below accounts/ of the recording folder f
// as a root of its own (K32-S-04): what an account reads, writes or deletes later lies below it.
// The key must have the form of K32-S-03 (ErrBadKey). The folder must be in the state ok: in
// sandbox mode a folder of production answers model.ErrSandbox, every other state ErrNotUsable,
// and nothing is written. The marker is read again right before the first write. accounts and the
// account folder are created with mode 0700 when missing and must be real directories, never
// symlinks (paths.OpenDirIn). Class marked in internal/sandboxguard/sites.txt.
func OpenAccount(f Folder, env Env, key string) (*os.Root, error) {
	if !ValidKey(key) {
		return nil, ErrBadKey
	}
	switch st := StateOf(f, Inspect(f, env), env.Sandbox); st {
	case StateOK:
	case StateReadonly:
		return nil, fmt.Errorf("recording store: a folder of production in sandbox mode: %w", model.ErrSandbox)
	default:
		return nil, fmt.Errorf("%w: state %s", ErrNotUsable, st)
	}
	dir, err := openFolder(f, env)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	m, err := readMarker(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: marker", ErrNotUsable)
	}
	if st := m.Compare(env.Store, env.Sandbox); st != MarkerMatch {
		if env.Sandbox && m.Mode == ModeProduction {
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
	return subdir(accounts, key)
}
