package timeshift

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The sweeps (T-10, 04 9 «Verwaiste Dateien», LTV-019.19) delete folders of the own pattern that
// have no owner, piece by piece, each step under the unchanged marker (Space.DoChecked): on the
// location in use, whose numbers the administration sees, and on every earlier location until it
// is empty, which nobody sees or waits for.

// Sweep empties the location at the start: only under the own marker and only folders and pieces
// of the own pattern; a foreign file stays. Call it before the first tune is admitted. The earlier
// locations follow in the background, so one that is missing or hangs does not hold up the start.
func (p *Pool) Sweep(context.Context) (model.LiveStorageCleanup, error) {
	now := p.o.Now()
	p.background("earlier", func() { p.sweepEarlier(now, 0) })
	if _, err := p.o.Space.Place(); errors.Is(err, ErrNotResponding) {
		return model.LiveStorageCleanup{At: now, NotResponding: true}, nil // it could not look
	} else if err != nil {
		return model.LiveStorageCleanup{}, err
	}
	return p.sweepCurrent(now, 0), nil
}

// Cleanup deletes every folder without an active tune now (cleanupLiveStorage). Its result is that
// of the location in use.
func (p *Pool) Cleanup(ctx context.Context) (model.LiveStorageCleanup, error) { return p.Sweep(ctx) }

// background runs fn in a goroutine unless one of that name runs already or the pool is closed.
func (p *Pool) background(name string, fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.running[name] {
		return
	}
	p.running[name] = true
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.running, name)
		}()
		fn()
	}()
}

// Idle reports whether nothing runs in the background (tests of package storage).
func (p *Pool) Idle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.running) == 0
}

// sweepOrphans deletes the folders at the location in use that have had no active tune for
// OrphanAfter, and counts what is left for the administration.
func (p *Pool) sweepOrphans(now time.Time) { p.sweepCurrent(now, OrphanAfter) }

func (p *Pool) sweepCurrent(now time.Time, after time.Duration) model.LiveStorageCleanup {
	p.sweepMu.Lock()
	defer p.sweepMu.Unlock()
	var s swept
	if place, err := p.o.Space.Place(); err == nil {
		s = p.sweep(place, now, after)
	}
	p.mu.Lock()
	p.orphanBytes, p.orphanCount, p.lastCleanup = s.leftBytes, s.left, now
	p.mu.Unlock()
	return model.LiveStorageCleanup{Buffers: s.buffers, Bytes: s.bytes, At: now, NotResponding: s.notResponding}
}

// sweepEarlier starts a sweep of each earlier location that none sweeps yet. One of them without
// any folder of a buffer is cleaned. Nothing new starts at an earlier location, so it is enough
// that no buffer uses it before the look.
func (p *Pool) sweepEarlier(now time.Time, after time.Duration) {
	for _, place := range p.o.Space.Earlier(p.ctx) {
		p.background(fmt.Sprintf("earlier %d", place.ID), func() {
			used := p.uses(place)
			s := p.sweep(place, now, after)
			if s.clean && !used {
				p.o.Space.Cleaned(p.ctx, place)
			}
		})
	}
}

// uses reports whether a buffer is at pl: opening, open, or its files are not gone yet.
func (p *Pool) uses(pl Place) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, at := range p.busy {
		if at == pl.Root.Dir() {
			return true
		}
	}
	return false
}

// swept is what a sweep did: the folders that went and those that are left without an owner.
type swept struct {
	buffers, left    int
	bytes, leftBytes int64
	notResponding    bool
	clean            bool // it was looked through and holds no piece or empty folder of a buffer
}

// sweep deletes the folders at pl that have had no owner for at least after.
func (p *Pool) sweep(pl Place, now time.Time, after time.Duration) (res swept) {
	do := p.o.Space.DoChecked
	dirs, err := bufferDirs(do, pl)
	if err != nil {
		if !errors.Is(err, ErrStorageMissing) { // an earlier location may stay away for long
			p.log().Warn("live timeshift: location not readable", "location_id", pl.ID, "error", err)
		}
		res.notResponding = errors.Is(err, ErrNotResponding)
		return res
	}
	res.clean = true
	seen := map[string]time.Time{}
	for _, dir := range dirs {
		if p.ctx.Err() != nil {
			res.clean = false
			return res
		}
		since, owned, take := p.orphan(pl, dir, now, after)
		if owned {
			res.clean = false
			continue
		}
		seen[dir] = since
		if take {
			files, n, err := removeDir(do, pl, dir)
			p.cleared(pl, dir, n, err == nil)
			p.release(dir)
			res.notResponding = res.notResponding || errors.Is(err, ErrNotResponding)
			if files > 0 || err == nil {
				res.buffers++
				res.bytes += n
			}
			if err == nil {
				continue
			}
			p.log().Warn("live timeshift: orphan not fully deleted", "buffer", dir, "files", files, "error", err)
			res.clean = res.clean && errors.Is(err, errForeign)
		} else {
			res.clean = false
		}
		res.left++
		res.leftBytes += dirSize(do, pl, dir)
	}
	p.mu.Lock()
	p.orphanSeen[pl.ID] = seen
	p.mu.Unlock()
	if res.buffers > 0 {
		p.log().Info("live timeshift: orphans deleted", "location_id", pl.ID, "buffers", res.buffers, "bytes", res.bytes)
	}
	return res
}

// orphan looks at the owner of the folder dir at pl: since when it has none, and whether the
// caller is its owner now, to delete it. No buffer takes the name until the caller releases it.
func (p *Pool) orphan(pl Place, dir string, now time.Time, after time.Duration) (since time.Time, owned, take bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, owned = p.busy[dir]; owned {
		return time.Time{}, true, false
	}
	since, ok := p.orphanSeen[pl.ID][dir]
	if !ok {
		since = now
	}
	if take = now.Sub(since) >= after; take {
		p.busy[dir] = ""
	}
	return since, false, take
}

// cleared takes what a sweep deleted of the folder dir at pl off the bytes that an ended buffer
// left there: all of them when the folder is gone.
func (p *Pool) cleared(pl Place, dir string, n int64, all bool) {
	p.at(pl, func(u *usage) {
		left := u.left[dir]
		if !all {
			left = min(left, n)
		}
		u.bytes -= left
		if u.left[dir] -= left; u.left[dir] <= 0 {
			delete(u.left, dir)
		}
	})
	p.freedSpace()
}
