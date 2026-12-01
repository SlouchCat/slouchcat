package storage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Earlier locations (T-10, LTV-019.19). Running buffers stay at the old folder after a move
// (15 3.16); live_storage_cleanup remembers it over a crash until it was checked and holds nothing
// of its own. Such a folder is only cleaned up: it is no location, never shown and never chosen,
// and nothing is written there. timeshift.Pool deletes through DoChecked, so under the unchanged
// marker on the same type of file system only. A row whose folder is missing, hangs or carries
// another marker stays, and the next sweep tries again.

// Earlier returns the earlier locations that are left to clean up. In sandbox mode only the folder
// of the factory is ever one, and a folder that became a media folder or /config is none any more.
func (m *Manager) Earlier(ctx context.Context) []timeshift.Place {
	m.mu.Lock()
	var list []Location
	for id := range m.left {
		list = append(list, m.old[id])
	}
	m.mu.Unlock()
	list = slices.DeleteFunc(list, func(l Location) bool { return m.allowed(l.Path) != nil })
	if len(list) == 0 {
		return nil
	}
	media, err := m.mediaRoots(ctx)
	mounts, merr := m.o.Mounts()
	if err = errors.Join(err, merr); err != nil {
		m.o.Logger.WarnContext(ctx, "live storage: earlier locations not cleaned up", "err", err)
		return nil
	}
	slices.SortFunc(list, func(a, b Location) int { return cmp.Compare(a.ID, b.ID) })
	var out []timeshift.Place
	for _, l := range list {
		root, err := paths.NewRoot(l.Path)
		if err != nil || slices.ContainsFunc(append(media, m.o.ConfigDir), func(d string) bool { return shares(l.Path, d, mounts) }) {
			continue
		}
		out = append(out, timeshift.Place{ID: l.ID, Root: root})
	}
	return out
}

// DoChecked runs fn like Do, right after the marker, the file system and the mount of p were
// checked in the same step (timeshift.Space).
func (m *Manager) DoChecked(p timeshift.Place, fn func() error) error {
	m.mu.Lock()
	loc, ok := m.old[p.ID]
	if p.ID == m.cur.ID {
		loc, ok = m.cur, p.ID != 0
	}
	m.mu.Unlock()
	if !ok || loc.Path != p.Root.Dir() {
		return fmt.Errorf("live storage %d: %w", p.ID, timeshift.ErrStorageMissing)
	}
	_, err := step(m, loc.Path, func(ctx context.Context) (struct{}, error) {
		if _, err := m.verify(loc); err != nil {
			return struct{}{}, errors.Join(timeshift.ErrStorageMissing, err)
		}
		if err := ctx.Err(); err != nil { // the caller gave up
			return struct{}{}, err
		}
		return struct{}{}, fn()
	})
	return err
}

// Cleaned forgets the earlier location p: it was checked, it holds nothing of its own, and no
// buffer runs there (timeshift.Space). Without the database the row stays for the next sweep.
func (m *Manager) Cleaned(ctx context.Context, p timeshift.Place) {
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed { // the shutdown: the database may close; the next start sweeps it again
		return
	}
	if err := liveq.New(m.db.Write).DeleteLiveStorageCleanup(ctx, p.ID); err != nil {
		m.o.Logger.WarnContext(ctx, "live storage: earlier location", "location_id", p.ID, "err", err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.left, p.ID)
}
