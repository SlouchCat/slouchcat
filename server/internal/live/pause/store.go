// Package pause is the pause store of live TV (concept 31 package 11, plan step K1, decisions D1,
// D10, D11 and D12): the folder the server writes a paused player's stream into, and one Spool per
// pause in it. It knows nothing of package live; the pause logic (taps, states, heartbeats, limits
// per account and player) builds on it.
//
// Layout: <dir>/p-<16 random hex>/<counter>, folders 0700, files 0600, names only counters. At
// start the store removes every entry p-* of the folder and nothing else, as an operator's folder
// may hold other things. Nothing of a pause is in the database.
package pause

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// MinFree is the space the store leaves free in the file system of its folder (D12): no new file
// of a pause is started when less than MinFree plus that file would be free.
const MinFree int64 = 2 << 30

// spoolPrefix starts the name of every pause folder; only entries with it are removed at start.
const spoolPrefix = "p-"

// State is the state of the store's folder.
type State string

const (
	// StateOK: the folder passed the check; new pauses are possible within the budget.
	StateOK State = "ok"
	// StateUnusable: the folder failed the check (Usage.Problem says why); every new pause is
	// refused with ErrUnusable.
	StateUnusable State = "unusable"
)

// Problems of an unusable folder, as Usage.Problem names them. Codes, never paths (rule 10).
const (
	ProblemRelative = "relative"  // not an absolute path, or the file system root
	ProblemConfig   = "config"    // equal to, inside or above the config folder
	ProblemLibrary  = "library"   // equal to, inside or above a library root
	ProblemCreate   = "create"    // the folder cannot be created or opened
	ProblemWritable = "writable"  // the server may not write in it
	ProblemShared   = "shared"    // the group or others may write in it (security review K31)
	ProblemClosed   = "closed"    // the store was closed
	problemNone     = ""          // StateOK
	problemSpace    = "statfs"    // only in the log: the free space cannot be read
	problemCleanup  = "cleanup"   // only in the log: a leftover p-* could not be removed
	problemNoSpool  = "spool-dir" // only in the log: a pause folder could not be created
)

// Errors of NewSpool and of the appends of a Spool.
var (
	// ErrUnusable: the folder failed its check (or the store is closed); the pause is refused.
	ErrUnusable = errors.New("pause: the pause folder is unusable")
	// ErrFull: the budget or the free space (MinFree) is reached. From NewSpool: no new pause. From
	// an append: the spool stopped (Stats.Reason says why) and keeps what it holds.
	ErrFull = errors.New("pause: the pause store is full")
	// ErrClosed: the spool was closed; its files are gone.
	ErrClosed = errors.New("pause: the spool is closed")
)

// Config configures a Store.
type Config struct {
	// Dir is the pause folder (SLOUCHCAT_LIVE_PAUSE_DIR). It is created with mode 0700 when missing.
	Dir string
	// ConfigDir is the server's config folder; Dir must be neither equal to it, inside it nor above it.
	ConfigDir string
	// Budget caps the bytes of all spools together (D12); SetBudget changes it later. 0 or less
	// refuses every new pause with ErrFull.
	Budget int64
	// Now is the clock of Stats.FullSince; nil = time.Now.
	Now func() time.Time
	// Log receives the state and counts, never a path; nil logs nothing (the default logger of
	// slog would bypass the redaction handler, rule 10).
	Log *slog.Logger
}

// Usage is the state of the store for the administration and the status (D12).
type Usage struct {
	Dir       string // the configured folder, shown read-only (D10)
	State     State
	Problem   string // one of the Problem* codes when State is StateUnusable, else ""
	UsedBytes int64  // bytes of all open spools
	FreeBytes int64  // free bytes of the file system for the server (statfs), -1 when unknown
	Budget    int64
	Active    int // open spools
}

// Store is the pause folder. Safe for concurrent use. The zero value is not usable; call Open.
type Store struct {
	dir       string
	configDir string
	now       func() time.Time
	log       *slog.Logger
	// free reads the free bytes of the folder's file system; a test replaces it.
	free func(*os.Root) (int64, error)

	mu      sync.Mutex
	root    *os.Root // nil while unusable
	state   State
	problem string
	budget  int64
	used    int64
	spools  map[*Spool]struct{}
}

// Open checks the folder against the config folder and the library roots (D11), creates it when
// missing, opens it as an *os.Root (paths.Open) and removes the leftovers p-* of an earlier run.
// It always returns a store: a failed check leaves it in StateUnusable, which Usage reports and
// NewSpool answers with ErrUnusable, and live TV runs on without pause. roots are the absolute
// directories of all library roots.
func Open(cfg Config, roots []string) *Store {
	s := &Store{dir: cfg.Dir, configDir: cfg.ConfigDir, now: cfg.Now, log: cfg.Log, free: freeBytes,
		budget: cfg.Budget, spools: map[*Spool]struct{}{}}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkLocked(roots)
	if s.root == nil {
		s.log.Warn("live pause store unusable", slog.String("state", string(s.state)), slog.String("problem", s.problem))
	}
	return s
}

// Check repeats the folder check with the current library roots (D11: before every pause) and
// returns the state. A folder that fails now stays usable for the open spools, new ones are refused.
func (s *Store) Check(roots []string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem == ProblemClosed {
		return s.state
	}
	before := s.state
	s.checkLocked(roots)
	if s.state != before {
		s.log.Warn("live pause store state changed", slog.String("state", string(s.state)), slog.String("problem", s.problem))
	}
	return s.state
}

// SetBudget sets the budget of all spools together in bytes (the setting pauseBudgetGb). A lower
// budget does not shorten open spools; their next append that would exceed it stops them.
func (s *Store) SetBudget(bytes int64) {
	s.mu.Lock()
	s.budget = bytes
	s.mu.Unlock()
}

// Usage returns the state, the bytes used and free, and the number of open spools.
func (s *Store) Usage() Usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := Usage{Dir: s.dir, State: s.state, Problem: s.problem, UsedBytes: s.used, FreeBytes: -1,
		Budget: s.budget, Active: len(s.spools)}
	if s.root != nil {
		if f, err := s.free(s.root); err == nil {
			u.FreeBytes = f
		}
	}
	return u
}

// NewSpool checks the folder again (Check) and opens a spool of kind for one pause in a new folder
// p-<16 hex>. maxStored (positive) is the most stream time the spool holds (the pause minutes); an append
// beyond it stops the spool with ReasonDuration. Errors: ErrUnusable (the folder failed its check
// or the store is closed), ErrFull (budget used up, or less than MinFree free).
func (s *Store) NewSpool(kind Kind, maxStored time.Duration, roots []string) (*Spool, error) {
	if kind != KindTS && kind != KindSegments {
		return nil, fmt.Errorf("pause: unknown spool kind %d", kind)
	}
	if maxStored <= 0 {
		return nil, errors.New("pause: the most stream time of a spool must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem != ProblemClosed {
		s.checkLocked(roots)
	}
	if s.root == nil || s.state != StateOK {
		return nil, ErrUnusable
	}
	if s.used >= s.budget {
		return nil, fmt.Errorf("%w: budget", ErrFull)
	}
	if free, err := s.free(s.root); err != nil {
		s.log.Warn("live pause store: free space unknown", slog.String("problem", problemSpace))
		return nil, fmt.Errorf("%w: free space unknown", ErrFull)
	} else if free < MinFree {
		return nil, fmt.Errorf("%w: free space", ErrFull)
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("pause: random name: %w", err)
	}
	name := spoolPrefix + hex.EncodeToString(id[:])
	if err := s.root.Mkdir(name, 0o700); err != nil {
		s.log.Warn("live pause store: pause folder not created", slog.String("problem", problemNoSpool))
		return nil, fmt.Errorf("%w: pause folder", ErrUnusable)
	}
	sub, err := s.root.OpenRoot(name)
	if err != nil {
		_ = s.root.RemoveAll(name) //nolint:forbidigo // the pause folder just created, never a library root (D11)
		s.log.Warn("live pause store: pause folder not opened", slog.String("problem", problemNoSpool))
		return nil, fmt.Errorf("%w: pause folder", ErrUnusable)
	}
	sp := &Spool{store: s, kind: kind, name: name, root: sub, maxStored: maxStored, chunk: ChunkBytes, inits: map[int]initFile{}}
	s.spools[sp] = struct{}{}
	return sp, nil
}

// Close closes every open spool (their folders are removed) and the folder. Later calls of
// NewSpool answer ErrUnusable.
func (s *Store) Close() error {
	s.mu.Lock()
	open := make([]*Spool, 0, len(s.spools))
	for sp := range s.spools {
		open = append(open, sp)
	}
	s.mu.Unlock()
	for _, sp := range open {
		_ = sp.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if s.root != nil {
		err = s.root.Close()
		s.root = nil
	}
	s.state, s.problem = StateUnusable, ProblemClosed
	return err
}

// checkLocked runs the folder check of D11. On the first success it opens the root and removes
// the leftovers p-* of an earlier run, before any spool of this run exists.
func (s *Store) checkLocked(roots []string) {
	if p := s.problemOf(roots); p != problemNone {
		s.state, s.problem = StateUnusable, p
		return
	}
	if s.root == nil {
		root, err := paths.NewRoot(s.dir)
		if err == nil {
			s.root, err = paths.Open(root)
		}
		if err != nil {
			s.state, s.problem = StateUnusable, ProblemCreate
			return
		}
		removed, failed := s.cleanupLocked()
		if failed > 0 {
			s.log.Warn("live pause store: leftovers not removed", slog.String("problem", problemCleanup),
				slog.Int("removed", removed), slog.Int("failed", failed))
		}
		s.log.Info("live pause store ready", slog.Int("removed", removed), slog.Int64("budget_bytes", s.budget))
	}
	s.state, s.problem = StateOK, problemNone
}

// problemOf checks the folder: absolute and not "/", neither equal to, inside nor above the
// config folder or a library root (lexically and after resolving symlinks), created when missing,
// and writable for the server (paths.MayDeleteIn: faccessat, writes nothing).
func (s *Store) problemOf(roots []string) string {
	if !filepath.IsAbs(s.dir) {
		return ProblemRelative
	}
	dir := filepath.Clean(s.dir)
	if dir == string(filepath.Separator) {
		return ProblemRelative
	}
	if s.configDir != "" && related(dir, s.configDir) {
		return ProblemConfig
	}
	for _, r := range roots {
		if related(dir, r) {
			return ProblemLibrary
		}
	}
	// Resolved before the folder is created, so a symlink into /config or a library never gets a
	// folder created through it.
	real := resolved(dir)
	if real == string(filepath.Separator) {
		return ProblemRelative
	}
	if s.configDir != "" && related(real, resolved(s.configDir)) {
		return ProblemConfig
	}
	for _, r := range roots {
		if related(real, resolved(r)) {
			return ProblemLibrary
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ProblemCreate
	}
	// MkdirAll leaves the mode of a folder that exists: one the group or others may write in is
	// refused rather than changed behind the operator's back, since another user could plant or
	// swap the entries of a pause there.
	if fi, err := os.Stat(dir); err != nil {
		return ProblemCreate
	} else if fi.Mode().Perm()&0o022 != 0 {
		return ProblemShared
	}
	root, err := paths.NewRoot(dir)
	if err != nil {
		return ProblemRelative
	}
	if err := paths.MayDeleteIn(root, "."); err != nil {
		return ProblemWritable
	}
	return problemNone
}

// cleanupLocked removes the entries p-* of the folder, left by an earlier run (D11).
func (s *Store) cleanupLocked() (removed, failed int) {
	root, err := paths.NewRoot(s.dir)
	if err != nil {
		return 0, 0
	}
	names, err := paths.ReadDirNames(root, ".", 0)
	if err != nil {
		return 0, 1
	}
	for _, name := range names {
		if !strings.HasPrefix(name, spoolPrefix) {
			continue
		}
		if err := s.root.RemoveAll(name); err != nil { //nolint:forbidigo // a leftover pause folder in the pause folder, never a library root (D11)
			failed++
			continue
		}
		removed++
	}
	return removed, failed
}

// related reports whether a and b are equal or one lies inside the other.
func related(a, b string) bool {
	if !filepath.IsAbs(b) {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || inside(a, b) || inside(b, a)
}

// inside reports whether child lies below parent (both clean and absolute).
func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// resolved is dir with the symlinks of its longest existing ancestor resolved, the missing rest
// appended (dir itself when nothing resolves).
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
