package storage

import (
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

// The files the server writes into the location besides the session buffers.
const (
	markerName = ".slouchcat-live-" + model.LiveStorageRoleTimeshift
	probeName  = ".slouchcat-live-probe"
	dirMode    = 0o700
	fileMode   = 0o600
)

var (
	errNotMounted = errors.New("not mounted")
	errMarker     = errors.New("another marker")
	errFSType     = errors.New("another file system than at the set-up")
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

// allowed refuses every folder but the one of the factory in sandbox mode (W-3, ADR 0057).
func (m *Manager) allowed(path string) error {
	if m.o.Sandbox && path != m.factoryDir() {
		return model.ErrSandbox
	}
	return nil
}

// mounted reports whether f lies on the mount of its own path, so it is no empty mount point. The
// folder of the factory is part of the cache of the server and no mount of its own.
func (m *Manager) mounted(f folder) bool {
	if f.path == m.factoryDir() {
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
	if f.info.fsType != loc.FSType {
		return 0, fmt.Errorf("%w: %s, was %s", errFSType, f.info.fsType, loc.FSType)
	}
	id, err := readMarker(f.r)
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

// readMarker reads the marker; anything but a small regular file is none.
func readMarker(r *os.Root) (string, error) {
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

// writeMarker replaces the marker by id. The old file goes first and the new one is created
// exclusively, so nothing is ever written through a link.
func writeMarker(f folder, id string) error {
	if err := paths.Remove(f.root, markerName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("marker: %w", err)
	}
	if err := createFile(f.r, markerName, id+"\n"); err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	return nil
}

// createFile creates the file name (0600) with content and syncs it.
func createFile(r *os.Root, name, content string) error {
	w, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	_, err = w.WriteString(content)
	if err == nil {
		err = w.Sync()
	}
	return errors.Join(err, w.Close())
}

// probe writes and deletes a file of its own name; a leftover of a crash goes first.
func (m *Manager) probe(f folder) error {
	m.probeMu.Lock()
	defer m.probeMu.Unlock()
	if err := paths.Remove(f.root, probeName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("write probe: %w", err)
	}
	err := createFile(f.r, probeName, "probe\n")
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

// prepare sets up the folder path: mounted, a write probe, the marker, the reserve and the cap of
// the factory (W-7). The caller inserts the row. A folder that running buffers still use from an
// earlier time keeps its marker, so they go on.
func (m *Manager) prepare(path string) (Location, error) {
	f, err := m.openFolder(path)
	if err != nil {
		return Location{}, err
	}
	defer f.close()
	if !m.mounted(f) {
		return Location{}, errNotMounted
	}
	free, total, err := m.o.Free(path)
	if err != nil {
		return Location{}, err
	}
	if err := m.probe(f); err != nil {
		return Location{}, err
	}
	id, err := readMarker(f.r)
	if err != nil || !m.knownMarker(path, id) {
		id = ulid.Make().String()
		if err := writeMarker(f, id); err != nil {
			return Location{}, err
		}
	}
	now := m.o.Now()
	loc := Location{Role: model.LiveStorageRoleTimeshift, Path: path, MarkerID: id, FSType: f.info.fsType,
		DeviceNo: f.info.dev, ReserveBytes: defaultReserveBytes, ReservePct: defaultReservePct,
		CapBytes:    max(1, min(toInt64(free/100*factoryCapPct), factoryCapMax)),
		HealthSince: now, CheckedAt: now, CreatedAt: now}
	loc.Health = spaceHealth(loc, free, total)
	return loc, nil
}

// knownMarker reports whether id is the marker of a location this server used at path.
func (m *Manager) knownMarker(path, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur.ID != 0 && m.cur.Path == path && m.cur.MarkerID == id {
		return true
	}
	for _, l := range m.old {
		if l.Path == path && l.MarkerID == id {
			return true
		}
	}
	return false
}

// noSpace reports whether a write error means a full disk or quota.
func noSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) || errors.Is(err, io.ErrShortWrite)
}
