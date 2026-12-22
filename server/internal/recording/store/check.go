package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// Check names one check of K32-S-01; the values are the codes of the contract.
type Check string

const (
	// CheckBelowRoot: below a configured root, also with its symlinks resolved.
	CheckBelowRoot Check = "below_root"
	// CheckNotReserved: not "/", neither equal to, inside nor above the config folder, the cache or
	// the pause folder.
	CheckNotReserved Check = "not_reserved"
	// CheckNotLibrary: neither equal to, inside nor above a library root, no library root inside it.
	CheckNotLibrary Check = "not_library"
	// CheckDirectory: exists and is a real directory (no symlink).
	CheckDirectory Check = "directory"
	// CheckEmptyOrMarked: empty, or the marker carries the store id of the setting and the running
	// mode; and no folder above it carries a marker (no store inside another store).
	CheckEmptyOrMarked Check = "empty_or_marked"
	// CheckWritable: the server may write in it by rights and mount (faccessat, no write probe).
	CheckWritable Check = "writable"
)

// Checks are the six checks of K32-S-01 in their order.
var Checks = []Check{CheckBelowRoot, CheckNotReserved, CheckNotLibrary, CheckDirectory, CheckEmptyOrMarked, CheckWritable}

// Result is the result of one check.
type Result string

const (
	Passed  Result = "passed"
	Failed  Result = "failed"
	Skipped Result = "skipped" // an earlier check left nothing to look at
)

// Warning is a finding that does not stop the folder (K32-S-01, last paragraph).
type Warning string

const (
	// WarnSharedWritable: the group or others may write in the folder.
	WarnSharedWritable Warning = "shared_writable"
	// WarnSameFilesystem: the folder lies on the file system of the config folder or the cache.
	WarnSameFilesystem Warning = "same_filesystem"
)

// Env is what the checks compare a folder with.
type Env struct {
	// BrowseRoots are the configured roots (SLOUCHCAT_BROWSE_ROOTS), absolute.
	BrowseRoots []string
	// ConfigDir, CacheDir and PauseDir are the folders of the server the recording folder must keep
	// away from; empty ones are left out.
	ConfigDir, CacheDir, PauseDir string
	// LibraryRoots are the absolute folders of every library root.
	LibraryRoots []string
	// Store is the store id of the setting recording.store ("" while none is set).
	Store string
	// Sandbox is the running mode (SLOUCHCAT_SANDBOX).
	Sandbox bool
}

// Report is the result of Inspect.
type Report struct {
	results  map[Check]Result
	Warnings []Warning
	// Empty is true when the folder was read and has no entry.
	Empty bool
	// Marker is the marker of the folder when it is valid (MarkerStatus neither missing nor invalid).
	Marker Marker
	// MarkerStatus compares the marker with the setting and the running mode; MarkerMissing also
	// when the folder could not be read.
	MarkerStatus MarkerStatus
	// Nested is true when a folder above the folder (its path with the symlinks resolved, up to
	// "/") holds an entry named like the marker: the folder lies inside another recording folder,
	// such as production's, and is never written (check 5 fails).
	Nested bool
	// dir is the lstat of the folder from check 4: what openFolder must open.
	dir fs.FileInfo
}

// Result returns the result of check c.
func (r Report) Result(c Check) Result {
	if res, ok := r.results[c]; ok {
		return res
	}
	return Skipped
}

// Failed lists the checks that failed, in their order.
func (r Report) Failed() []Check {
	var out []Check
	for _, c := range Checks {
		if r.Result(c) == Failed {
			out = append(out, c)
		}
	}
	return out
}

// Accepts reports whether every check passed: the folder may be set.
func (r Report) Accepts() bool {
	for _, c := range Checks {
		if r.Result(c) != Passed {
			return false
		}
	}
	return true
}

// Inspect runs the six checks of K32-S-01 on f and collects the warnings. None of them writes: the
// folder is never created, nothing is probed by writing (paths.MayDeleteIn asks the kernel with
// faccessat). A check that cannot run because an earlier one failed is Skipped; after a failure of
// the first three checks nothing below the folder is read.
func Inspect(f Folder, env Env) Report {
	r := Report{results: map[Check]Result{}, MarkerStatus: MarkerMissing}
	set := func(c Check, ok bool) bool {
		r.results[c] = Failed
		if ok {
			r.results[c] = Passed
		}
		return ok
	}
	root, ok := configuredRoot(f, env)
	p := f.Path()
	if !ok || p == "" {
		set(CheckBelowRoot, false)
		return r
	}
	real := resolved(p)
	below := set(CheckBelowRoot, real == resolved(root.Dir()) || inside(real, resolved(root.Dir())))
	reserved := p == string(filepath.Separator) || real == string(filepath.Separator)
	for _, dir := range []string{env.ConfigDir, env.CacheDir, env.PauseDir} {
		reserved = reserved || Related(p, dir)
	}
	free := set(CheckNotReserved, !reserved)
	library := false
	for _, lib := range env.LibraryRoots {
		library = library || Related(p, lib)
	}
	apart := set(CheckNotLibrary, !library)
	if !below || !free || !apart {
		return r
	}

	br, err := paths.Open(root)
	if err != nil {
		set(CheckDirectory, false)
		return r
	}
	fi, err := br.Lstat(f.relOrDot())
	_ = br.Close()
	if !set(CheckDirectory, err == nil && fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0) {
		return r
	}
	if fi.Mode().Perm()&0o022 != 0 {
		r.Warnings = append(r.Warnings, WarnSharedWritable)
	}
	if sameFilesystem(fi, env.ConfigDir, env.CacheDir) {
		r.Warnings = append(r.Warnings, WarnSameFilesystem)
	}
	r.dir = fi
	r.Nested = insideAStore(real)

	dir, err := openFolder(f, env, fi)
	if err != nil {
		set(CheckEmptyOrMarked, false)
	} else {
		r.Empty, err = isEmpty(dir)
		if err != nil {
			r.Empty = false
		}
		m, merr := readMarker(dir)
		_ = dir.Close()
		switch {
		case errors.Is(merr, errNoMarker):
			r.MarkerStatus = MarkerMissing
		case merr != nil:
			r.MarkerStatus = MarkerInvalid
		default:
			r.Marker, r.MarkerStatus = m, m.Compare(env.Store, env.Sandbox)
		}
		set(CheckEmptyOrMarked, err == nil && !r.Nested && (r.Empty || r.MarkerStatus == MarkerMatch))
	}
	set(CheckWritable, paths.MayDeleteIn(root, f.relOrDot()) == nil)
	return r
}

// configuredRoot returns the root of f when it is one of the configured roots.
func configuredRoot(f Folder, env Env) (paths.Root, bool) {
	if !filepath.IsAbs(f.Root) {
		return paths.Root{}, false
	}
	for _, b := range env.BrowseRoots {
		if filepath.IsAbs(b) && filepath.Clean(b) == filepath.Clean(f.Root) {
			root, err := paths.NewRoot(b)
			return root, err == nil
		}
	}
	return paths.Root{}, false
}

// insideAStore reports whether a folder above real (a clean absolute path with its symlinks
// resolved) holds an entry named like the marker, of any type, up to "/" and past the configured
// root: the root of a copy may itself lie inside production's recording folder. Only lstat, nothing
// is read or written. An lstat that fails for another reason than a missing entry counts as a
// marker, so a folder that cannot be told apart is refused.
func insideAStore(real string) bool {
	for p := filepath.Dir(real); ; p = filepath.Dir(p) {
		if _, err := os.Lstat(filepath.Join(p, MarkerName)); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// openFolder opens the folder f as a root through its configured root, so nothing below it can
// leave that root. The opened folder must be the one want describes (the lstat of check 4: same
// device and inode), else ErrChanged and nothing stays open: os.Root follows a symlink inside the
// root, and the folder could have been swapped for one since the check.
func openFolder(f Folder, env Env, want fs.FileInfo) (*os.Root, error) {
	root, ok := configuredRoot(f, env)
	if !ok {
		return nil, fmt.Errorf("%w: below no configured root", ErrNotUsable)
	}
	if want == nil || !want.IsDir() || want.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: no real directory", ErrNotUsable)
	}
	br, err := paths.Open(root)
	if err != nil {
		return nil, err
	}
	dir := br
	if f.Rel != "" {
		defer br.Close()
		if _, err := paths.Resolve(root, f.Rel); err != nil {
			return nil, err
		}
		if dir, err = br.OpenRoot(f.Rel); err != nil {
			return nil, fmt.Errorf("recording store: open folder: %w", err)
		}
	}
	opened, err := dir.Stat(".")
	if err != nil {
		_ = dir.Close()
		return nil, fmt.Errorf("recording store: open folder: %w", err)
	}
	if !os.SameFile(want, opened) {
		_ = dir.Close()
		return nil, fmt.Errorf("recording store: open folder: %w", paths.ErrChanged)
	}
	return dir, nil
}

// sameFilesystem reports whether the folder (fi) lies on the file system of one of dirs.
func sameFilesystem(fi fs.FileInfo, dirs ...string) bool {
	dev := paths.IdentityOf(fi).Dev
	if dev == 0 {
		return false
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if other, err := os.Stat(d); err == nil && paths.IdentityOf(other).Dev == dev {
			return true
		}
	}
	return false
}

// Space returns the free bytes of the file system of the folder for the server and its size.
func Space(f Folder, env Env) (free, total int64, err error) {
	root, ok := configuredRoot(f, env)
	if !ok {
		return 0, 0, fmt.Errorf("%w: below no configured root", ErrNotUsable)
	}
	return paths.SpaceAt(root, f.relOrDot())
}
