package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The administration of the location «Timeshift» (api.LiveStorageService, contract 1.51.0,
// 15 LA-16). The handlers answer every other role with 404 before they call it (W-6).

// Codes of the checks (LiveStorageCheck.code), translated by the client.
const (
	codeMissing      = "missing"       // writable, kind: the folder cannot be opened
	codeUnwritable   = "unwritable"    // writable: the write probe failed
	codeNotChecked   = "not_checked"   // writable: no probe, because mounted, not_media or not_same failed
	codeBelowReserve = "below_reserve" // space
	codeTmpfs        = "tmpfs"         // kind, warning: a RAM disk counts against the memory (Z-7)
	codeNetwork      = "network"       // kind, warning: advised against (10 10.1)
	codeNotMounted   = "not_mounted"   // mounted
	codeMedia        = "media"         // not_media: a media folder
	codeConfig       = "config"        // not_media: /config
	codeSameLocation = "same_location" // not_same
)

const (
	maxCandidates = 200  // the contract
	maxPath       = 1024 // live_storage.path
)

// systemDirs hold no storage of the administrator.
var systemDirs = []string{"/proc", "/sys", "/dev", "/run", "/etc", "/boot", "/usr", "/bin", "/sbin", "/lib", "/lib64",
	"/snap", "/var/lib/docker", "/var/lib/containers"}

// virtualFS are file systems of mounts without storage of their own.
var virtualFS = []string{"proc", "sysfs", "devpts", "devtmpfs", "cgroup", "cgroup2", "mqueue", "securityfs", "debugfs",
	"tracefs", "pstore", "bpf", "autofs", "fusectl", "configfs", "hugetlbfs", "binfmt_misc", "nsfs", "efivarfs",
	"rpc_pipefs", "selinuxfs", "squashfs", "overlay"}

// Storage answers the location with its health and use and the orphans: sums only.
func (m *Manager) Storage(context.Context) (model.LiveStorage, error) {
	out := model.LiveStorage{Locations: []model.LiveStorageLocation{m.location()}}
	if b := m.sessionBuffers(); b != nil {
		st := b.Stats()
		out.Orphans = model.LiveStorageOrphans{TimeshiftBytes: st.OrphanBytes, TimeshiftBuffers: st.OrphanBuffers,
			LastCleanup: st.LastCleanup}
	}
	return out, nil
}

func (m *Manager) sessionBuffers() Buffers {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.buffers
}

// location is the location in use with its free space now and the sums of the buffers. The free
// space of a missing location would be that of the disk below an empty mount point.
func (m *Manager) location() model.LiveStorageLocation {
	loc := m.snapshot()
	out := model.LiveStorageLocation{Role: model.LiveStorageRoleTimeshift, Path: loc.Path, FSType: loc.FSType,
		Health: loc.Health, HealthSince: loc.HealthSince, LastCheck: loc.CheckedAt, ReserveBytes: loc.ReserveBytes,
		CapBytes: loc.CapBytes}
	if loc.ID != 0 && loc.Health != HealthMissing && m.allowed(loc.Path) == nil {
		if free, total, err := m.o.Free(loc.Path); err == nil {
			out.FreeBytes, out.TotalBytes, out.ReserveBytes = toInt64(free), toInt64(total), reserveOf(loc, total)
		}
	}
	if b := m.sessionBuffers(); b != nil {
		st := b.Stats()
		out.UsedBytes, out.Buffers, out.CapBytes = st.Bytes, st.Buffers, st.EffectiveCap
	}
	return out
}

// Candidates answers the folders the location may move to (15 LA-16, rule 4: no free typing): the
// folder of the factory, then every writable mount that is neither the system, the cache, /config
// nor a media folder. In sandbox mode only the folder of the factory (W-3).
func (m *Manager) Candidates(ctx context.Context) ([]model.LiveStorageCandidate, error) {
	cur := m.snapshot()
	out := []model.LiveStorageCandidate{m.candidate(m.factoryDir(), cur)}
	if m.o.Sandbox {
		return out, nil
	}
	mounts, err := m.o.Mounts()
	if err != nil {
		return nil, fmt.Errorf("live storage: mounts: %w", err)
	}
	media, err := m.mediaRoots(ctx)
	if err != nil {
		return nil, err
	}
	taken := append(media, m.o.ConfigDir, m.o.CacheDir)
	var found []string
	for _, mt := range mounts {
		p := filepath.Clean(mt.Point)
		if mt.ReadOnly || !filepath.IsAbs(p) || p == "/" || len(p) > maxPath || slices.Contains(virtualFS, mt.FSType) ||
			slices.ContainsFunc(systemDirs, func(d string) bool { return within(p, d) }) ||
			slices.ContainsFunc(taken, func(d string) bool { return shares(p, d, mounts) }) {
			continue
		}
		if root, err := paths.NewRoot(p); err == nil && paths.MayDeleteIn(root, ".") == nil {
			found = append(found, p)
		}
	}
	slices.Sort(found)
	for _, p := range slices.Compact(found) {
		if len(out) == maxCandidates {
			break
		}
		out = append(out, m.candidate(p, cur))
	}
	return out, nil
}

// candidate describes the folder p; what cannot be read stays empty.
func (m *Manager) candidate(p string, cur Location) model.LiveStorageCandidate {
	c := model.LiveStorageCandidate{Path: p, Current: cur.Path == p}
	if f, err := m.openFolder(p); err == nil {
		c.FSType = f.info.fsType
		f.close()
	}
	if free, total, err := m.o.Free(p); err == nil {
		c.FreeBytes, c.TotalBytes = toInt64(free), toInt64(total)
	}
	return c
}

func (m *Manager) mediaRoots(ctx context.Context) ([]string, error) {
	if m.o.MediaRoots == nil {
		return nil, nil
	}
	roots, err := m.o.MediaRoots(ctx)
	if err != nil {
		return nil, fmt.Errorf("live storage: media roots: %w", err)
	}
	return slices.Clone(roots), nil
}

// within reports whether p is dir or lies below it.
func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

func overlap(a, b string) bool { return within(a, b) || within(b, a) }

// shares reports whether one of the folders p and dir lies in the other, by path or because both
// show the same folders of one file system (a bind mount under another name). It reads only the
// mount table, so a network share that hangs does not stop it.
func shares(p, dir string, mounts []Mount) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	if overlap(p, dir) {
		return true
	}
	devP, srcP, okP := source(p, mounts)
	devD, srcD, okD := source(dir, mounts)
	return okP && okD && devP == devD && overlap(srcP, srcD)
}

// source is the device of the mount p lies on and the folder of its file system that p shows.
func source(p string, mounts []Mount) (device, folder string, ok bool) {
	best := -1
	for i, mt := range mounts { // of equal mount points the later one hides the earlier
		if within(p, mt.Point) && (best < 0 || len(mt.Point) >= len(mounts[best].Point)) {
			best = i
		}
	}
	if best < 0 {
		return "", "", false
	}
	mt := mounts[best]
	return mt.Device, filepath.Join(mt.Root, strings.TrimPrefix(p, mt.Point)), true
}

// Validate runs the checks of 15 LA-16 for path.
func (m *Manager) Validate(ctx context.Context, path string) (model.LiveStorageValidation, error) {
	if err := m.allowed(path); err != nil {
		return model.LiveStorageValidation{}, err
	}
	list, err := m.Candidates(ctx)
	if err != nil {
		return model.LiveStorageValidation{}, err
	}
	if !slices.ContainsFunc(list, func(c model.LiveStorageCandidate) bool { return c.Path == path }) {
		return model.LiveStorageValidation{}, (*model.ValidationError)(nil).Add("path", "not_candidate")
	}
	mounts, err := m.o.Mounts()
	if err != nil && !m.o.Sandbox {
		return model.LiveStorageValidation{}, fmt.Errorf("live storage: mounts: %w", err)
	}
	media, err := m.mediaRoots(ctx)
	if err != nil {
		return model.LiveStorageValidation{}, err
	}
	return m.validate(path, media, mounts), nil
}

// validate checks the candidate path. The write probe comes last and only where the server may
// write: in a mounted folder that is no media folder. The location in use passes not_same while
// it is missing, so the administrator can set it up again (a lost marker, an emptied cache).
func (m *Manager) validate(path string, media []string, mounts []Mount) model.LiveStorageValidation {
	failed := func(c *model.LiveStorageCheck, code string) { c.OK, c.Code = false, code }
	writable := model.LiveStorageCheck{Name: model.LiveStorageCheckWritable, OK: true}
	space := model.LiveStorageCheck{Name: model.LiveStorageCheckSpace, OK: true}
	kind := model.LiveStorageCheck{Name: model.LiveStorageCheckKind, OK: true}
	mounted := model.LiveStorageCheck{Name: model.LiveStorageCheckMounted, OK: true}
	notMedia := model.LiveStorageCheck{Name: model.LiveStorageCheckNotMedia, OK: true}
	notSame := model.LiveStorageCheck{Name: model.LiveStorageCheckNotSame, OK: true}

	if slices.ContainsFunc(media, func(d string) bool { return shares(path, d, mounts) }) {
		failed(&notMedia, codeMedia)
	} else if shares(path, m.o.ConfigDir, mounts) {
		failed(&notMedia, codeConfig)
	}
	if cur := m.snapshot(); cur.ID != 0 && cur.Path == path && cur.Health != HealthMissing {
		failed(&notSame, codeSameLocation)
	}
	var err error
	if path == m.factoryDir() && notMedia.OK {
		err = m.makeFactoryDir()
	}
	var f folder
	if err == nil {
		f, err = m.openFolder(path)
	}
	if err != nil {
		failed(&writable, codeMissing)
		failed(&kind, codeMissing)
		failed(&mounted, codeNotMounted)
	} else {
		defer f.close()
		kind.FSType = f.info.fsType
		switch {
		case f.info.fsType == FSTmpfs:
			kind.Warning, kind.Code = true, codeTmpfs
		case paths.FSType(f.info.fsType).IsNetwork():
			kind.Warning, kind.Code = true, codeNetwork
		}
		if !m.mounted(f) {
			failed(&mounted, codeNotMounted)
		}
		if !mounted.OK || !notMedia.OK || !notSame.OK {
			failed(&writable, codeNotChecked)
		} else if m.probe(f) != nil {
			failed(&writable, codeUnwritable)
		}
	}
	if free, total, err := m.o.Free(path); err != nil {
		failed(&space, codeBelowReserve)
	} else {
		fb, reserve := toInt64(free), reserveOf(Location{ReserveBytes: defaultReserveBytes, ReservePct: defaultReservePct}, total)
		space.FreeBytes, space.ReserveBytes = &fb, &reserve
		if fb <= reserve {
			failed(&space, codeBelowReserve)
		}
	}
	out := model.LiveStorageValidation{Checks: []model.LiveStorageCheck{writable, space, kind, mounted, notMedia, notSame}}
	out.OK = !slices.ContainsFunc(out.Checks, func(c model.LiveStorageCheck) bool { return !c.OK })
	return out
}

// SetLocation moves the location to path after every check passed. New buffers start there, with
// the factory cap computed again (W-7); running ones stay at the old location until they end.
func (m *Manager) SetLocation(ctx context.Context, path string) (model.LiveStorageLocation, error) {
	m.setMu.Lock()
	defer m.setMu.Unlock()
	v, err := m.Validate(ctx, path)
	if err != nil {
		return model.LiveStorageLocation{}, err
	}
	// «not_checked» is never alone: the check that failed names the cause.
	for _, c := range v.Checks {
		if !c.OK && c.Code != codeNotChecked {
			return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", c.Name)
		}
	}
	loc, err := m.prepare(path)
	if err != nil { // the folder changed since the checks
		m.o.Logger.WarnContext(ctx, "live storage move", "err", err)
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", model.LiveStorageCheckWritable)
	}
	if err := m.use(ctx, loc); err != nil {
		return model.LiveStorageLocation{}, err
	}
	return m.location(), nil
}

// Check checks the location now and answers it with its health.
func (m *Manager) Check(ctx context.Context) (model.LiveStorageLocation, error) {
	m.setMu.Lock()
	defer m.setMu.Unlock()
	if err := m.check(ctx); err != nil {
		return model.LiveStorageLocation{}, err
	}
	return m.location(), nil
}

// Cleanup removes the files of ended session buffers now.
func (m *Manager) Cleanup(ctx context.Context) (model.LiveStorageCleanup, error) {
	if b := m.sessionBuffers(); b != nil {
		return b.Cleanup(ctx)
	}
	return model.LiveStorageCleanup{}, model.ErrNotImplemented
}
