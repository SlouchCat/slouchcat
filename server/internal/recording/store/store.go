// Package store is the storage of the TV recordings (concept 32, sections 6.1, 6.2 and 8.3; ADR
// 0062): the check of the recording folder (K32-S-01), its marker (K32-S-02), the states of the
// folder (K32-T-12), the folder keys of the accounts (K32-S-03) and the account folder opened as a
// root of its own (K32-S-04). It knows nothing of the database; package recording holds the
// settings and passes them in.
//
// Layout of the recording folder:
//
//	<folder>/
//	  .slouchcat-recordings   the marker: store id and mode (production or sandbox)
//	  accounts/
//	    <account key>/        one per account, created by the server
//
// Every file access goes through package paths (CLAUDE.md rule 4). None of the checks writes. The
// server writes into the folder only in two places, both in this package: the marker, only into an
// empty folder the operator is setting right now (CreateMarker), and the account folders, only when
// the marker carries the store id of the setting and the running mode (OpenAccount). An existing
// marker is never changed, replaced or removed. In sandbox mode a folder with the marker of
// production is therefore read-only (section 17.2, K32-S-18; class marked in
// internal/sandboxguard/sites.txt).
package store

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// MarkerName is the file of the marker in the recording folder.
const MarkerName = ".slouchcat-recordings"

// AccountsDir is the folder of the account folders in the recording folder.
const AccountsDir = "accounts"

// Reserve is the space the server keeps free in the file system of the recording folder (section
// 8.3, K32-T-40): the same value as the pause store, not adjustable. Below it no recording begins
// and a running one stops; those checks belong to the later packages.
const Reserve int64 = 2 << 30

// Errors of CreateMarker and OpenAccount.
var (
	// ErrNotEmpty: the folder holds an entry; a marker is created only in an empty folder.
	ErrNotEmpty = errors.New("recording store: the folder is not empty")
	// ErrNotUsable: the folder is not in the state ok (unset, unavailable or foreign; readonly
	// answers model.ErrSandbox), or it fails a check; nothing is written.
	ErrNotUsable = errors.New("recording store: the recording folder is not usable")
	// ErrBadKey: an account key without the form of K32-S-03; it never becomes part of a path.
	ErrBadKey = errors.New("recording store: malformed account key")
)

// NotUsableError is ErrNotUsable with the check of K32-S-01 that failed, for the answer of the
// administration (recordingChecks).
type NotUsableError struct {
	Check Check
}

func (e *NotUsableError) Error() string { return fmt.Sprintf("%v: check %s", ErrNotUsable, e.Check) }

// Is makes errors.Is(err, ErrNotUsable) true.
func (e *NotUsableError) Is(target error) bool { return target == ErrNotUsable }

// Folder is the recording folder as it is stored (setting recording.root): a configured root of
// SLOUCHCAT_BROWSE_ROOTS and a slash-separated path relative to it ("" for the root itself). The
// zero value is "not set".
type Folder struct {
	Root string
	Rel  string
}

// IsSet reports whether a folder is set.
func (f Folder) IsSet() bool { return f.Root != "" }

// relOrDot is the relative path for package paths: "." for the root itself.
func (f Folder) relOrDot() string {
	if f.Rel == "" {
		return "."
	}
	return f.Rel
}

// CleanRel checks a relative path from a request lexically (paths.CheckRel: no absolute path, no
// ".." segment, no NUL byte) and returns it cleaned, "" for the root itself.
func CleanRel(rel string) (string, error) {
	if strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%w: %q", paths.ErrOutsideRoot, rel)
	}
	rel = strings.TrimRight(rel, "/")
	if rel == "" || rel == "." {
		return "", nil
	}
	if err := paths.CheckRel(rel); err != nil {
		return "", err
	}
	if c := path.Clean(rel); c != "." {
		return c, nil
	}
	return "", nil
}

// Path returns the absolute path of the folder (lexical, for display and for comparisons), "" when
// the root is not absolute or the relative path could leave it.
func (f Folder) Path() string {
	root, err := paths.NewRoot(f.Root)
	if err != nil {
		return ""
	}
	if f.Rel == "" {
		return root.Dir()
	}
	p, err := paths.Resolve(root, f.Rel)
	if err != nil {
		return ""
	}
	return p
}

// Related reports whether a and b are equal or one lies inside the other, lexically, with the
// symlinks of both resolved as far as they exist, and by device and inode (relatedByID). Package
// library uses it for its side of rule 3 of K32-S-01 (no library in or above the recording folder).
func Related(a, b string) bool {
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	return related(a, b) || related(resolved(a), resolved(b)) || relatedByID(a, b) || relatedByID(b, a)
}

// relatedByID reports whether parent, as far as it exists, is the same folder (device and inode,
// os.SameFile) as child or one of the folders above child: the same folder can appear under two
// paths that no lexical comparison connects (a bind mount, another spelling). child is walked from
// its resolved path up to "/"; a path that does not exist is never related this way. Only stat.
func relatedByID(child, parent string) bool {
	want, err := os.Stat(parent)
	if err != nil || !want.IsDir() {
		return false
	}
	for p := resolved(child); ; p = filepath.Dir(p) {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, want) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// related reports whether a and b (absolute) are equal or one lies inside the other, lexically.
func related(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || inside(a, b) || inside(b, a)
}

// inside reports whether child lies below parent (both clean and absolute).
func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// resolved is dir with the symlinks of its longest existing ancestor resolved and the missing rest
// appended (dir itself when nothing resolves), as in the check of the pause folder.
func resolved(dir string) string {
	dir = filepath.Clean(dir)
	for p := dir; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			rest, err := filepath.Rel(p, dir)
			if err != nil {
				return dir
			}
			return filepath.Join(r, rest)
		}
		if p == filepath.Dir(p) {
			return dir
		}
	}
}
