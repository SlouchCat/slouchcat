package timeshift

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// The cap and the reserve (10 9 and 10). The cap counts the buffers of one location («Summe aller
// Sitzungspuffer … auf dem Speicherort», DR-07, LTV-019.10), the reserve the free space of one
// volume. Buffers that still run at an earlier location count there. Tight space shortens only
// buffers that share it: those of the location for its cap, those of the volume for its reserve.

// usage is what the buffers of one location take.
type usage struct {
	bytes int64 // their pieces, deletions in progress included
}

// add counts n bytes at pl.
func (p *Pool) add(pl Place, n int64) {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	u := p.use[pl.Root.Dir()]
	if u == nil {
		u = &usage{}
		p.use[pl.Root.Dir()] = u
	}
	u.bytes += n
}

// used are the bytes at pl.
func (p *Pool) used(pl Place) int64 {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	if u := p.use[pl.Root.Dir()]; u != nil {
		return u.bytes
	}
	return 0
}

// sameLocation: after a move and back one folder has several IDs.
func sameLocation(a, b Place) bool { return a.Root.Dir() == b.Root.Dir() }

func (p *Pool) sameVolume(a, b Place) bool {
	return sameLocation(a, b) || p.o.Space.Volume(a) != 0 && p.o.Space.Volume(a) == p.o.Space.Volume(b)
}

// lockRoom lets one room check at a time run on the volume of pl, so the shortening of one does
// not race another. A location that hangs holds up only buffers on its volume.
func (p *Pool) lockRoom(pl Place) (unlock func()) {
	key := pl.Root.Dir()
	if v := p.o.Space.Volume(pl); v != 0 {
		key = fmt.Sprint(v)
	}
	p.roomMu.Lock()
	mu := p.rooms[key]
	if mu == nil {
		mu = &sync.Mutex{}
		p.rooms[key] = mu
	}
	p.roomMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// effectiveCap is the cap in force at pl: the setting, else the factory cap of pl; 0 = none.
func (p *Pool) effectiveCap(pl Place) int64 {
	p.mu.Lock()
	c := p.capBytes
	p.mu.Unlock()
	if c > 0 {
		return c
	}
	return p.o.Space.FactoryCap(pl)
}

// room makes room for need bytes at place before a new piece of b (nil: a new buffer): the cap of
// the location and the reserve of its volume (10 9, 10.2). It shortens the largest buffer that
// keeps at least MinKeep, then the requesting buffer stops growing (its own oldest piece goes). A
// new buffer without room is refused, and so is a piece below the reserve with nothing left to
// drop.
func (p *Pool) room(place Place, b *Buffer, need int64) error {
	defer p.lockRoom(place)()
	for {
		cp := p.effectiveCap(place)
		overCap := cp > 0 && p.used(place)+need > cp
		var err error
		if overCap {
			p.atCap()
		} else {
			err = p.o.Space.Room(place, need)
			if err == nil {
				return nil
			}
			if !errors.Is(err, ErrStorageFull) {
				return err
			}
		}
		done, stuck := p.shrinkLargest(func(x Place) bool {
			return sameLocation(x, place) || !overCap && p.sameVolume(x, place)
		})
		if !done && b != nil {
			done, stuck = b.roll()
		}
		if stuck != nil {
			return errors.Join(ErrStorageMissing, stuck)
		}
		if done {
			continue
		}
		if b != nil {
			if overCap {
				return nil // a buffer of one piece may pass the cap by that piece
			}
			return err
		}
		if err == nil {
			err = fmt.Errorf("timeshift: cap of %d bytes reached: %w", cp, ErrStorageFull)
		}
		return err
	}
}

// shrinkLargest shortens the largest buffer at the places of in that keeps at least MinKeep by its
// oldest piece; its results are those of Buffer.shrink.
func (p *Pool) shrinkLargest(in func(Place) bool) (bool, error) {
	p.mu.Lock()
	list := p.buffersLocked()
	p.mu.Unlock()
	type sized struct {
		b *Buffer
		n int64
	}
	all := make([]sized, 0, len(list))
	for _, b := range list {
		if in(b.place) {
			all = append(all, sized{b, b.Bytes()})
		}
	}
	slices.SortFunc(all, func(x, y sized) int { return cmp.Or(cmp.Compare(y.n, x.n), cmp.Compare(x.b.dir, y.b.dir)) })
	for _, s := range all {
		if ok, err := s.b.shrink(p.o.MinKeep); ok {
			return true, err
		}
	}
	return false, nil
}

// enforceCap shortens buffers while the pieces of their location lie over its cap (a lowered cap
// acts at once).
func (p *Pool) enforceCap() {
	p.mu.Lock()
	places := map[string]Place{}
	for _, b := range p.open {
		places[b.place.Root.Dir()] = b.place
	}
	p.mu.Unlock()
	for _, place := range places {
		p.enforceCapAt(place)
	}
}

func (p *Pool) enforceCapAt(place Place) {
	defer p.lockRoom(place)()
	for {
		cp := p.effectiveCap(place)
		if cp <= 0 || p.used(place) <= cp {
			return
		}
		p.atCap()
		if ok, stuck := p.shrinkLargest(func(x Place) bool { return sameLocation(x, place) }); !ok || stuck != nil {
			return
		}
	}
}
