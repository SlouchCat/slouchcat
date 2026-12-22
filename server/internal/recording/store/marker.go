package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

// Mode is the mode of the server a marker was created in (K32-S-02).
type Mode string

const (
	ModeProduction Mode = "production"
	ModeSandbox    Mode = "sandbox"
)

// ModeOf is the mode of the running server (SLOUCHCAT_SANDBOX).
func ModeOf(sandbox bool) Mode {
	if sandbox {
		return ModeSandbox
	}
	return ModeProduction
}

// markerFormat names the format of the marker file; markerMax caps what is read of it.
const (
	markerFormat = "slouchcat-recordings-v1"
	markerMax    = 4096
)

// Marker is the content of the marker file: the id of the store and the mode it was created in.
type Marker struct {
	Format  string    `json:"format"`
	Store   string    `json:"store"`
	Mode    Mode      `json:"mode"`
	Created time.Time `json:"created"`
}

// MarkerStatus is how the marker of a folder compares with the setting and the running mode.
type MarkerStatus string

const (
	MarkerMissing    MarkerStatus = "missing"     // no marker file
	MarkerMatch      MarkerStatus = "match"       // store id of the setting and the running mode
	MarkerOtherStore MarkerStatus = "other_store" // a valid marker of another store
	MarkerOtherMode  MarkerStatus = "other_mode"  // the store id of the setting, another mode
	MarkerInvalid    MarkerStatus = "invalid"     // a marker entry that is no readable marker
)

// Compare compares a valid marker with the store id of the setting (recording.store) and the
// running mode.
func (m Marker) Compare(store string, sandbox bool) MarkerStatus {
	switch {
	case store == "" || m.Store != store:
		return MarkerOtherStore
	case m.Mode != ModeOf(sandbox):
		return MarkerOtherMode
	}
	return MarkerMatch
}

// errNoMarker: the folder has no marker entry.
var errNoMarker = errors.New("recording store: no marker")

// readMarker reads the marker of the folder dir. A missing entry is errNoMarker; an entry that is
// no regular file (a symlink, a folder, a FIFO), larger than markerMax or no valid marker is another
// error. It writes nothing. The entry is opened without blocking (markerOpenFlags), and the opened
// file must be the regular file the lstat saw: an entry swapped for a FIFO or a symlink meanwhile
// is refused and never blocks the caller, who holds the lock of the service.
func readMarker(dir *os.Root) (Marker, error) {
	fi, err := dir.Lstat(MarkerName)
	if errors.Is(err, fs.ErrNotExist) {
		return Marker{}, errNoMarker
	}
	if err != nil {
		return Marker{}, fmt.Errorf("recording store: marker: %w", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > markerMax {
		return Marker{}, errors.New("recording store: the marker is no small regular file")
	}
	f, err := dir.OpenFile(MarkerName, markerOpenFlags, 0)
	if err != nil {
		return Marker{}, fmt.Errorf("recording store: marker: %w", err)
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !opened.Mode().IsRegular() || !os.SameFile(fi, opened) {
		return Marker{}, errors.New("recording store: the marker changed while it was read")
	}
	raw, err := io.ReadAll(io.LimitReader(f, markerMax+1))
	if err != nil {
		return Marker{}, fmt.Errorf("recording store: marker: %w", err)
	}
	var m Marker
	if len(raw) > markerMax || json.Unmarshal(raw, &m) != nil || m.Format != markerFormat || !ValidKey(m.Store) ||
		(m.Mode != ModeProduction && m.Mode != ModeSandbox) {
		return Marker{}, errors.New("recording store: the marker is not valid")
	}
	return m, nil
}

// CreateMarker writes a new marker into the folder f, which the operator is setting right now
// (K32-S-02): the store id id, which the caller drew with NewKey and stores in the same step, and
// the running mode. It runs every check of K32-S-01 (Inspect) and then CreateMarkerAfter with that
// report: it writes only when every check but the marker passes, no folder above f carries a
// marker (Report.Nested) and the folder is empty (ErrNotEmpty otherwise), and only a file that does
// not exist yet (O_EXCL): it never changes, replaces or removes a marker. A check that fails is a
// *NotUsableError naming it.
func CreateMarker(f Folder, env Env, id string, now time.Time) (Marker, error) {
	if !ValidKey(id) {
		return Marker{}, ErrBadKey
	}
	return CreateMarkerAfter(f, env, Inspect(f, env), id, now)
}

// CreateMarkerAfter is CreateMarker with the report of a check that already ran (Inspect(f, env)),
// so a caller can check before it opens a database transaction and write the marker inside it with
// as little file system work as possible: no second check, only opening the folder (the very
// folder the check saw, os.SameFile), listing it once more, creating the marker with O_EXCL,
// writing, Sync and Close. What the report found (every check but the marker passed, not nested,
// empty) holds for the write: O_EXCL and the comparison with the lstat of the check catch a folder
// swapped or a marker created meanwhile. This is the one write into the recording folder without a
// marker; package recording calls it only while the operator sets a folder (class marked in
// internal/sandboxguard/sites.txt).
func CreateMarkerAfter(f Folder, env Env, rep Report, id string, now time.Time) (Marker, error) {
	if !ValidKey(id) {
		return Marker{}, ErrBadKey
	}
	for _, c := range Checks {
		if c != CheckEmptyOrMarked && rep.Result(c) != Passed {
			return Marker{}, &NotUsableError{Check: c}
		}
	}
	if rep.Nested {
		return Marker{}, &NotUsableError{Check: CheckEmptyOrMarked}
	}
	if !rep.Empty {
		return Marker{}, ErrNotEmpty
	}
	dir, err := openFolder(f, env, rep.dir)
	if err != nil {
		return Marker{}, &NotUsableError{Check: CheckDirectory}
	}
	defer dir.Close()
	// Listed again through the opened folder, right before the write: an entry that appeared since
	// the check keeps the folder from getting a marker.
	if empty, err := isEmpty(dir); err != nil {
		return Marker{}, err
	} else if !empty {
		return Marker{}, ErrNotEmpty
	}
	m := Marker{Format: markerFormat, Store: id, Mode: ModeOf(env.Sandbox), Created: now.UTC().Truncate(time.Second)}
	raw, err := json.Marshal(m)
	if err != nil {
		return Marker{}, fmt.Errorf("recording store: marker: %w", err)
	}
	file, err := dir.OpenFile(MarkerName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Marker{}, fmt.Errorf("recording store: create marker: %w", err)
	}
	if _, err := file.Write(append(raw, '\n')); err != nil {
		_ = file.Close()
		return Marker{}, fmt.Errorf("recording store: write marker: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return Marker{}, fmt.Errorf("recording store: write marker: %w", err)
	}
	if err := file.Close(); err != nil {
		return Marker{}, fmt.Errorf("recording store: write marker: %w", err)
	}
	return m, nil
}

// isEmpty reports whether the folder dir has no entry at all.
func isEmpty(dir *os.Root) (bool, error) {
	d, err := dir.Open(".")
	if err != nil {
		return false, fmt.Errorf("recording store: list folder: %w", err)
	}
	defer d.Close()
	names, err := d.Readdirnames(1)
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording store: list folder: %w", err)
	}
	return len(names) == 0, nil
}
