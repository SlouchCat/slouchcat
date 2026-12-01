package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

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
	codeSame         = "same"          // not_same

	codeNotResponding = "not_responding" // writable, space, kind, mounted: the file system does not answer
	codeOtherServer   = "other_server"   // not_same: folders of buffers under a marker this server never had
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
func (m *Manager) Storage(ctx context.Context) (model.LiveStorage, error) {
	if !m.role.factory {
		return m.recordingsStorage(ctx)
	}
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
	if !m.role.factory {
		return m.describe(context.Background(), loc)
	}
	out := model.LiveStorageLocation{Role: m.role.name, Path: loc.Path, FSType: loc.FSType,
		Health: loc.Health, HealthSince: loc.HealthSince, LastCheck: loc.CheckedAt, ReserveBytes: loc.ReserveBytes,
		CapBytes: loc.CapBytes}
	if loc.ID != 0 {
		out.Reserve = &model.LiveStorageReserve{Bytes: loc.ReserveBytes, Pct: loc.ReservePct}
	}
	if loc.ID != 0 && loc.Health != HealthMissing && m.allowed(loc.Path) == nil {
		if free, total, err := m.free(loc.Path); err == nil {
			out.FreeBytes, out.TotalBytes, out.ReserveBytes = toInt64(free), toInt64(total), reserveOf(loc, total)
		}
	}
	if b := m.sessionBuffers(); b != nil {
		st := b.Stats()
		out.UsedBytes, out.Buffers, out.CapBytes, out.CapReached = st.PlaceBytes, st.PlaceBuffers, st.EffectiveCap, st.CapReached
	}
	out.NotResponding = m.notResponding(loc.Path)
	return out
}

// Candidates answers the folders the location may move to (15 LA-16, rule 4: no free typing): the
// folder of the factory (timeshift), then every writable mount that is neither the system, the
// cache, /config nor a media folder. In sandbox mode only the folder of the factory (W-3), for the
// role recordings <cache>/live/recordings (Z-2).
func (m *Manager) Candidates(ctx context.Context) ([]model.LiveStorageCandidate, error) {
	cur := m.snapshot()
	if m.o.Sandbox {
		c, _ := m.candidate(m.factoryDir(), cur)
		return []model.LiveStorageCandidate{c}, nil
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
		found = append(found, p)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	factory := m.factoryDir()
	if factory != "" {
		found = append([]string{factory}, found...)
	}
	found = found[:min(len(found), maxCandidates)]
	// Side by side, so that several shares that hang cost the time of one.
	list, writable := make([]model.LiveStorageCandidate, len(found)), make([]bool, len(found))
	var wg sync.WaitGroup
	for i, p := range found {
		wg.Go(func() { list[i], writable[i] = m.candidate(p, cur) })
	}
	wg.Wait()
	var out []model.LiveStorageCandidate
	for i, c := range list {
		if i == 0 && factory != "" || writable[i] {
			out = append(out, c)
		}
	}
	return out, nil
}

// candidate describes the folder p in one step and reports whether the server may write there.
// What cannot be read stays empty; one that does not answer stays in the list and says so.
func (m *Manager) candidate(p string, cur Location) (model.LiveStorageCandidate, bool) {
	type seen struct {
		c        model.LiveStorageCandidate
		writable bool
	}
	base := model.LiveStorageCandidate{Path: p, Current: cur.Path == p}
	s, err := step(m, p, func(context.Context) (seen, error) {
		s := seen{c: base}
		if f, err := m.openFolder(p); err == nil {
			s.c.FSType, s.writable = f.info.fsType, paths.MayDeleteIn(f.root, ".") == nil
			f.close()
		}
		if free, total, err := m.o.Free(p); err == nil {
			s.c.FreeBytes, s.c.TotalBytes = toInt64(free), toInt64(total)
		}
		return s, nil
	})
	if hangs(err) {
		return model.LiveStorageCandidate{Path: p, Current: base.Current, NotResponding: true}, true // the step may still read base
	}
	return s.c, s.writable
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
	v := m.validate(path, media, mounts)
	if !m.role.factory {
		m.warnTimeshift(ctx, &v, path, mounts)
	}
	return v, nil
}

// validate checks the candidate path. The write probe comes last and only where the server may
// write: in a mounted folder that is no media folder and needs no confirmation (renewal).
// Otherwise nothing is written, not even the folder of the factory; where only the confirmation is
// missing, «writable» goes by the rights, and the set-up probes after it. The location in use
// passes not_same while it is missing, so the administrator can set it up again (a lost marker, an
// emptied cache).
func (m *Manager) validate(path string, media []string, mounts []Mount) model.LiveStorageValidation {
	notMedia := model.LiveStorageCheck{Name: model.LiveStorageCheckNotMedia, OK: true}
	notSame := model.LiveStorageCheck{Name: model.LiveStorageCheckNotSame, OK: true}
	if slices.ContainsFunc(media, func(d string) bool { return shares(path, d, mounts) }) {
		fail(&notMedia, codeMedia)
	} else if shares(path, m.o.ConfigDir, mounts) {
		fail(&notMedia, codeConfig)
	}
	if cur := m.snapshot(); cur.ID != 0 && cur.Path == path && cur.Health != HealthMissing {
		fail(&notSame, codeSame)
	}
	s, err := step(m, path, func(ctx context.Context) (folderChecks, error) {
		return m.checkFolder(ctx, path, notMedia.OK && notSame.OK), nil
	})
	if hangs(err) {
		s = newFolderChecks()
		for _, c := range []*model.LiveStorageCheck{&s.writable, &s.space, &s.kind, &s.mounted} {
			fail(c, codeNotResponding)
		}
	}
	switch {
	case errors.Is(s.owned, errSame):
		fail(&notSame, codeSame)
	case s.owned != nil:
		fail(&notSame, codeOtherServer)
	}
	out := model.LiveStorageValidation{Renewal: s.renewal,
		Checks: []model.LiveStorageCheck{s.writable, s.space, s.kind, s.mounted, notMedia, notSame}}
	out.OK = !slices.ContainsFunc(out.Checks, func(c model.LiveStorageCheck) bool { return !c.OK })
	return out
}

func fail(c *model.LiveStorageCheck, code string) { c.OK, c.Code = false, code }

// folderChecks are the checks that read the file system of a folder.
type folderChecks struct {
	writable, space, kind, mounted model.LiveStorageCheck
	renewal                        *model.LiveStorageRenewal
	owned                          error // errSame or errForeign (owned)
}

func newFolderChecks() folderChecks {
	return folderChecks{writable: model.LiveStorageCheck{Name: model.LiveStorageCheckWritable, OK: true},
		space:   model.LiveStorageCheck{Name: model.LiveStorageCheckSpace, OK: true},
		kind:    model.LiveStorageCheck{Name: model.LiveStorageCheckKind, OK: true},
		mounted: model.LiveStorageCheck{Name: model.LiveStorageCheckMounted, OK: true}}
}

// checkFolder runs them for path as one step; mayWrite is false when another check failed.
func (m *Manager) checkFolder(ctx context.Context, path string, mayWrite bool) folderChecks {
	s := newFolderChecks()
	f, err := m.look(path)
	if err == nil {
		defer func() { f.close() }()
		if f.path == path {
			if id, err := m.readMarker(f.r); err == nil {
				s.owned = m.owned(path, id, f)
				mayWrite = mayWrite && s.owned == nil
			}
		}
		if s.renewal = m.renewal(path, f); s.renewal == nil && f.path != path && mayWrite && ctx.Err() == nil {
			var made folder
			if err = m.makeFactoryDir(); err == nil {
				made, err = m.openFolder(path)
			}
			if err == nil {
				f.close()
				f = made
			}
		}
	}
	if err != nil {
		fail(&s.writable, codeMissing)
		fail(&s.kind, codeMissing)
		fail(&s.mounted, codeNotMounted)
	} else {
		s.kind.FSType = f.info.fsType
		switch {
		case f.info.fsType == FSTmpfs:
			s.kind.Warning, s.kind.Code = true, codeTmpfs
		case paths.FSType(f.info.fsType).IsNetwork():
			s.kind.Warning, s.kind.Code = true, codeNetwork
		}
		if !m.mounted(f) {
			fail(&s.mounted, codeNotMounted)
		}
		switch {
		case !s.mounted.OK || !mayWrite:
			fail(&s.writable, codeNotChecked)
		case s.renewal != nil && paths.MayDeleteIn(f.root, ".") != nil,
			s.renewal == nil && m.probe(ctx, f) != nil:
			fail(&s.writable, codeUnwritable)
		}
	}
	if free, total, err := m.o.Free(path); err != nil && (f.r == nil || f.path == path) {
		fail(&s.space, codeBelowReserve)
	} else {
		if err != nil { // the folder does not exist yet
			free, total, err = m.o.Free(f.path)
		}
		fb, reserve := toInt64(free), reserveOf(m.reserve(), total)
		s.space.FreeBytes, s.space.ReserveBytes = &fb, &reserve
		if err != nil || fb <= reserve {
			fail(&s.space, codeBelowReserve)
		}
	}
	return s
}

// SetLocation moves the location to path after every check passed. New buffers start there, with
// the factory cap computed again (W-7); running ones stay at the old location until they end. A
// folder that Validate answers with a renewal needs its confirmation: a *model.ValidationError
// (confirmation required, or changed when the folder is not what was confirmed), and nothing is
// written.
func (m *Manager) SetLocation(ctx context.Context, path, confirmation string) (model.LiveStorageLocation, error) {
	m.setMu.Lock()
	defer m.setMu.Unlock()
	v, err := m.Validate(ctx, path)
	if err != nil {
		return model.LiveStorageLocation{}, err
	}
	// «not_checked» is never alone: the check that failed names the cause.
	for _, c := range v.Checks {
		if !c.OK && c.Code == codeNotResponding {
			return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", codeNotResponding)
		}
		if !c.OK && c.Code != codeNotChecked {
			return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", c.Name)
		}
	}
	loc, err := m.prepare(path, confirmation)
	var confirm confirmError
	switch {
	case errors.As(err, &confirm):
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("confirmation", confirm.code)
	case errors.Is(err, errSame), errors.Is(err, errForeign): // since the checks
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", model.LiveStorageCheckNotSame)
	case hangs(err):
		return model.LiveStorageLocation{}, (*model.ValidationError)(nil).Add("path", codeNotResponding)
	case err != nil: // the folder changed since the checks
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
