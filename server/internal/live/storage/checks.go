package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The checks of a folder (10 10.2, 12 «Marker», AK-L-158). Every access goes through the opened
// root of the folder (rule 4). Nothing is written before the read-only checks passed: never into
// an empty mount point, never into a media folder (SM-33, rule 13).

// The files the server writes into the location besides the session buffers and the recordings.
const (
	markerName = ".slouchcat-live-" + model.LiveStorageRoleTimeshift
	// recordingsMarker is the marker of the location «Aufnahmen» (interpretation Z-15, 11 10.2).
	recordingsMarker = ".slouchcat-live-store"
	probeName        = ".slouchcat-live-probe"
	// recordingsProbe is the write probe of the location «Aufnahmen»: a name of its own, so the
	// checks of the two roles in the same folder never take each other's probe (review M-4).
	recordingsProbe = ".slouchcat-live-store-probe"
	dirMode         = 0o700
	fileMode        = 0o600
)

var (
	errNotMounted = errors.New("not mounted")
	errMarker     = errors.New("another marker")
	errFSType     = errors.New("another file system than at the set-up")
	// errSame: the folder carries the marker of the location in use: it is that folder under
	// another path (a link, a bind mount). Its marker stays, so the buffers there go on.
	errSame = errors.New("the location in use under another path")
	// errForeign: the folder carries a marker this server never had, and folders of buffers lie in
	// it: another server uses it. Its buffers are never deleted, so it is no location.
	errForeign = errors.New("buffers under the marker of another server")
)

// folderInfo is what the checks know of an open folder.
type folderInfo struct {
	fsType  string
	dev     int64
	mountID int
}

// folder is an opened folder; every check of it uses the same descriptor.
type folder struct {
	r    *os.Root
	root paths.Root
	path string
	info folderInfo
}

func (f folder) close() { _ = f.r.Close() }

// openFolder opens path. In sandbox mode any folder but the one of the factory is refused before
// it is touched (W-3).
func (m *Manager) openFolder(path string) (folder, error) {
	if err := m.allowed(path); err != nil {
		return folder{}, err
	}
	return m.open(path)
}

func (m *Manager) open(path string) (folder, error) {
	root, err := paths.NewRoot(path)
	if err != nil {
		return folder{}, err
	}
	r, err := paths.Open(root)
	if err != nil {
		return folder{}, err
	}
	d, err := r.Open(".")
	if err != nil {
		_ = r.Close()
		return folder{}, err
	}
	defer d.Close()
	info, err := m.info(d)
	if err != nil {
		_ = r.Close()
		return folder{}, err
	}
	return folder{r: r, root: root, path: path, info: info}, nil
}

// look opens the folder path without writing. The folder of the factory may not exist yet (an
// emptied cache): then it opens the folder it would be created in, and f.path is not path.
func (m *Manager) look(path string) (f folder, err error) {
	f, err = m.openFolder(path)
	if path != m.factoryDir() || !errors.Is(err, fs.ErrNotExist) {
		return f, err
	}
	if f, err = m.open(filepath.Dir(path)); errors.Is(err, fs.ErrNotExist) {
		f, err = m.open(m.o.CacheDir)
	}
	return f, err
}

// allowed refuses every folder but the one of the factory in sandbox mode (W-3, ADR 0057).
func (m *Manager) allowed(path string) error {
	if m.o.Sandbox && path != m.factoryDir() {
		return model.ErrSandbox
	}
	return nil
}

// mounted reports whether f is a mount of its own. It proves a missing drive only where nothing is
// mounted: the bind mount of a container also shows the folder of the host below a drive that is
// missing there (renewal decides that). The folder of the factory is part of the cache of the
// server and no mount of its own.
func (m *Manager) mounted(f folder) bool {
	if within(f.path, m.o.CacheDir) {
		return true
	}
	mounts, err := m.o.Mounts()
	return err == nil && slices.ContainsFunc(mounts, func(mt Mount) bool {
		return mt.ID == f.info.mountID && filepath.Clean(mt.Point) == f.path
	})
}

// verify checks loc against its set-up and returns its device number now. Marker and file system
// type are the identity of a location. The device number alone is none: btrfs, ZFS, NFS, SMB and
// tmpfs get another one with every mount, so a restart would lose the location. Another number
// therefore asks for more: the folder must be a mount of its own again.
func (m *Manager) verify(loc Location) (dev int64, err error) {
	f, err := m.openFolder(loc.Path)
	if err != nil {
		return 0, err
	}
	defer f.close()
	return m.verifyFolder(f, loc)
}

// verifyFolder runs the checks of verify on the folder f, opened for loc.
func (m *Manager) verifyFolder(f folder, loc Location) (dev int64, err error) {
	if f.info.fsType != loc.FSType {
		return 0, fmt.Errorf("%w: %s, was %s", errFSType, f.info.fsType, loc.FSType)
	}
	id, err := m.readMarker(f.r)
	if err != nil {
		return 0, err
	}
	if id != loc.MarkerID {
		return 0, errMarker
	}
	if f.info.dev != loc.DeviceNo && !m.mounted(f) {
		return 0, errNotMounted
	}
	return f.info.dev, nil
}

// readMarker reads the marker of the role; anything but a small regular file is none.
func (m *Manager) readMarker(r *os.Root) (string, error) {
	markerName := m.role.marker
	fi, err := r.Lstat(markerName)
	if err != nil {
		return "", fmt.Errorf("marker: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("marker: %w", paths.ErrNotRegular)
	}
	f, err := r.OpenFile(markerName, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", fmt.Errorf("marker: %w", err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return "", fmt.Errorf("marker: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// writeMarker replaces the marker named markerName by id. The old file goes first and the new one
// is created exclusively, so nothing is ever written through a link.
func writeMarker(f folder, markerName, id string) error {
	if err := paths.Remove(f.root, markerName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("marker: %w", err)
	}
	if err := createFile(f.r, markerName, id+"\n", true); err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	return nil
}

// createFile creates the file name (0600) with content. Only the marker is synced: for the probe a
// sync would wait for everything else that is being written to a busy volume.
func createFile(r *os.Root, name, content string, sync bool) error {
	w, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	_, err = w.WriteString(content)
	if err == nil && sync {
		err = w.Sync()
	}
	return errors.Join(err, w.Close())
}

// probe writes and deletes a file of its own name; a leftover of a crash goes first.
func (m *Manager) probe(ctx context.Context, f folder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	probeName := m.role.probe
	if err := paths.Remove(f.root, probeName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("write probe: %w", err)
	}
	err := createFile(f.r, probeName, "probe\n", false)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("write probe: %w", err) // not the own file
	}
	if rerr := paths.Remove(f.root, probeName); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		err = errors.Join(err, rerr)
	}
	if err != nil {
		return fmt.Errorf("write probe: %w", err)
	}
	return nil
}

// previous returns the location that path last was, if this server knows one: the one in use or an
// earlier one since the start.
func (m *Manager) previous(path string) (prev Location, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 && m.cur.Path == path {
		return m.cur, true
	}
	for _, l := range m.old {
		if l.Path == path && l.ID > prev.ID {
			prev, ok = l, true
		}
	}
	return prev, ok
}

// renewal compares the folder f, opened with look for path, with what the location at path was. It
// returns nil for a folder that never was one and carries no marker or one of this server, and for
// one that still carries its marker on its type of file system. A folder that never was one here
// but carries the marker of another location asks too (other_marker). Everything else may be the disk below a missing drive («nie auf die Platte
// darunter», 15 LA-16, SM-33), because a container shows that as a mount too. Type and device
// number cannot prove the opposite: without the missing disk the next one may take its number
// (sda, dm-0). They cannot disprove it either: the number of btrfs, ZFS, NFS or tmpfs changes with
// every mount. So the administrator decides, and the reason says what differs. The confirmation
// holds only for the folder as it is now.
func (m *Manager) renewal(path string, f folder) *model.LiveStorageRenewal {
	id, err := "", fs.ErrNotExist
	if f.path == path {
		id, err = m.readMarker(f.r)
	}
	prev, ok := m.previous(path)
	if !ok {
		// A folder that never was a location here but carries the marker of another one belongs to
		// someone else, another server above all: it is never taken over silently (T-25, SM-33).
		if err != nil || m.knownMarker(id) {
			return nil
		}
	}
	out := &model.LiveStorageRenewal{FSType: f.info.fsType, PreviousFSType: prev.FSType}
	switch {
	case !ok:
		out.Reason = model.LiveStorageRenewalOtherMarker
	case f.info.fsType != prev.FSType:
		out.Reason = model.LiveStorageRenewalOtherFS
	case err == nil && id == prev.MarkerID:
		return nil
	case err == nil:
		out.Reason = model.LiveStorageRenewalOtherMarker
	case f.info.dev != prev.DeviceNo:
		out.Reason = model.LiveStorageRenewalOtherDevice
	default:
		out.Reason = model.LiveStorageRenewalNoProof
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%q|%s|%q|%s|%d|%d", prev.ID, path, out.Reason, id, f.info.fsType, f.info.dev, f.info.mountID))
	out.Confirmation = hex.EncodeToString(sum[:16])
	return out
}

// confirmError refuses a folder that needs a confirmation (renewal): code required without one,
// changed with one for another state of the folder.
type confirmError struct{ code string }

func (e confirmError) Error() string { return "live storage: confirmation " + e.code }

// prepare sets up the folder path as one step: mounted, confirmed where renewal asks for it, a
// write probe, the marker, the reserve and the cap of the factory (W-7). Nothing is written before
// the confirmation, and everything is judged on the folder it then writes to. The caller inserts
// the row. A folder that running buffers still use from an earlier time keeps its marker, so they
// go on.
func (m *Manager) prepare(path, confirmation string) (Location, error) {
	return step(m, path, func(ctx context.Context) (Location, error) { return m.setUp(ctx, path, confirmation) })
}

func (m *Manager) setUp(ctx context.Context, path, confirmation string) (Location, error) {
	f, err := m.look(path)
	if err != nil {
		return Location{}, err
	}
	defer func() { f.close() }()
	if !m.mounted(f) {
		return Location{}, errNotMounted
	}
	if re := m.renewal(path, f); re != nil && confirmation != re.Confirmation {
		if confirmation == "" {
			return Location{}, confirmError{"required"}
		}
		return Location{}, confirmError{"changed"}
	}
	if f.path == path {
		if id, err := m.readMarker(f.r); err == nil {
			if err := m.owned(path, id, f); err != nil {
				return Location{}, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Location{}, err
	}
	if path == m.factoryDir() {
		if err := m.makeFactoryDir(); err != nil {
			return Location{}, err
		}
		made, err := m.openFolder(path)
		if err != nil {
			return Location{}, err
		}
		judged := f
		f = made
		judged.close()
		if made.info != judged.info {
			return Location{}, confirmError{"changed"} // another mount since the folder was judged
		}
	}
	free, total, err := m.o.Free(path)
	if err != nil {
		return Location{}, err
	}
	if err := m.probe(ctx, f); err != nil {
		return Location{}, err
	}
	id, err := m.readMarker(f.r)
	if err != nil || !m.knownMarker(id) {
		if err := ctx.Err(); err != nil {
			return Location{}, err
		}
		id = ulid.Make().String()
		if err := writeMarker(f, m.role.marker, id); err != nil {
			return Location{}, err
		}
	}
	now, reserve := m.o.Now(), m.reserve()
	loc := Location{Role: m.role.name, Path: path, MarkerID: id, FSType: f.info.fsType,
		DeviceNo: f.info.dev, ReserveBytes: reserve.ReserveBytes, ReservePct: reserve.ReservePct,
		CapBytes:    max(1, min(toInt64(free/100*factoryCapPct), factoryCapMax)),
		HealthSince: now, CheckedAt: now, CreatedAt: now}
	if !m.role.factory {
		loc.CapBytes = m.snapshot().CapBytes // the limit «insgesamt höchstens» stays with a move
	}
	loc.Health = spaceHealth(loc, free, total)
	return loc, nil
}

// knownMarker reports whether id is the marker of a location of this server, at any path: a
// folder that carries it is one of its own (also under another path, a link or a bind mount).
func (m *Manager) knownMarker(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 && m.cur.MarkerID == id {
		return true
	}
	for _, l := range m.old {
		if l.MarkerID == id {
			return true
		}
	}
	return false
}

// owned checks the folder f at path, whose marker is id, before it becomes a location: errSame
// when it is the location in use under another path, errForeign when it holds folders of the own
// pattern (buffers, recordings) under a marker this server never had. The folder of the factory lies in the server's own cache;
// a marker there comes from an earlier database of the same server, and what lies below it is its
// own (after the confirmation, renewal).
func (m *Manager) owned(path, id string, f folder) error {
	cur := m.snapshot()
	if cur.ID != 0 && cur.MarkerID == id && cur.Path != path && cur.Health != HealthMissing {
		return errSame
	}
	if m.knownMarker(id) || path == m.factoryDir() {
		return nil
	}
	if found, err := holdsOwn(f, m.role.ownDir); found || err != nil {
		return errors.Join(errForeign, err)
	}
	return nil
}

// holdsOwn reports whether a folder of the own pattern (ownDir) lies in f.
func holdsOwn(f folder, ownDir func(string) bool) (bool, error) {
	d, err := f.r.Open(".")
	if err != nil {
		return false, err
	}
	defer d.Close()
	for {
		names, err := d.Readdirnames(256)
		if slices.ContainsFunc(names, ownDir) {
			return true, nil
		}
		if errors.Is(err, io.EOF) || err == nil && len(names) == 0 {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// noSpace reports whether a write error means a full disk or quota.
func noSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || errors.Is(err, io.ErrShortWrite)
}
