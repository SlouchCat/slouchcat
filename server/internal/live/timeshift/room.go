package timeshift

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
)

// The cap and the reserve (10 9 and 10). The cap counts the buffers of one location («Summe aller
// Sitzungspuffer … auf dem Speicherort», DR-07, LTV-019.10), the reserve the free space of one
// volume. Buffers that still run at an earlier location count there. Tight space shortens only
// buffers that share it: those of the location for its cap, those of the volume for its reserve.

//
// Two things keep the sum at most the cap and the free space at least the reserve all the time:
//
//   - A piece starts only with a promise for all it is likely to need, and a running one that
//     outgrows its promise asks for more before it writes. What is promised to others counts as
//     used, so pieces that grow side by side do not pass a limit together.
//   - A buffer starts only when the least windows of all buffers and the pieces on top of them fit
//     (admit). At its least window a buffer drops its oldest piece only after it has written the
//     next one, so it needs the space of both. Then there is always a buffer to shorten for the
//     next piece, and none ever falls below MinKeep.
//
// Three things can undo the second one later: a bitrate that grows, a lowered cap and the use of
// others on the volume. Then:
//
//   - When the space does not hold MinKeep of every buffer that shares it, buffers end, one at a
//     time, the largest first, until it does (Marco, 30 November 2026: «Puffer beenden»; the
//     buffers end as on a write error, 10 10.3, and the tune plays on from the ring). Never for a
//     new tune: that one gets no buffer (admit).
//   - When MinKeep of every buffer fits but not the next piece, a piece waits for room: no piece
//     starts over the cap or below the reserve, none is shortened below MinKeep and none ends.
//     The writer's live edge stands meanwhile, and the session plays live from the ring. That
//     case is not decided (a question to Marco); it is what the rules of 10 9 allow at once.
//   - A lowered cap shortens by the rule first; the promises of running pieces over it are taken
//     back, so they write no further over it; what lies over it already stays until the pieces
//     roll (nicht abrupt, AK-L-152).

// usage is what the buffers of one location take.
type usage struct {
	place Place
	bytes int64 // their pieces, deletions in progress and leftovers included
	block int64 // the part of bytes that is not on the disk yet
	grant int64 // promised to running pieces and not written yet
	dying int   // ended buffers whose deletion has not finished
	// freeing is the part of bytes whose deletion runs: it is space only once it finished, and
	// until then nobody is shortened for it.
	freeing int64
	// left are the bytes of folders that could not be deleted, by folder name: they stay counted
	// until a sweep deletes them.
	left map[string]int64
}

// at changes the usage of pl.
func (p *Pool) at(pl Place, fn func(u *usage)) {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	u := p.use[pl.Root.Dir()]
	if u == nil {
		u = &usage{place: pl, left: map[string]int64{}}
		p.use[pl.Root.Dir()] = u
	}
	fn(u)
}

// grant promises n bytes to the running piece of b.
func (p *Pool) grant(b *Buffer, n int64) {
	p.at(b.place, func(u *usage) {
		b.grant += n
		u.grant += n
	})
}

// settle ends what is promised to the piece of b; once more is without effect.
func (p *Pool) settle(b *Buffer) {
	p.at(b.place, func(u *usage) {
		u.grant -= b.grant
		b.grant = 0
	})
	p.freedSpace()
}

// spend counts n bytes that the running piece of b takes, out of its promise. A piece that
// outgrows it asks for more like a new piece does and writes nothing without it.
func (p *Pool) spend(b *Buffer, n int64) error {
	for {
		short := int64(0)
		p.at(b.place, func(u *usage) {
			if short = n - b.grant; short > 0 {
				return
			}
			b.grant -= n
			u.grant -= n
			u.bytes += n
			u.block += n
		})
		if short <= 0 {
			return nil
		}
		if err := p.room(b, max(short, b.more)); err != nil {
			return err
		}
	}
}

// freedSpace wakes everyone who waits for room: a deletion finished, a promise ended, a setting
// changed.
func (p *Pool) freedSpace() {
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.space)
	p.space = make(chan struct{})
}

// spaceChanged is closed at the next freedSpace.
func (p *Pool) spaceChanged() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.space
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

// errCap: the cap leaves no room.
var errCap = fmt.Errorf("timeshift: cap reached: %w", ErrStorageFull)

// room promises need more bytes to the running piece of b: below the cap of its location and
// above the reserve of its volume (10 9, 10.2). It shortens the largest buffers that keep at
// least MinKeep, one piece at a time, and waits for each deletion: space counts only once it is
// deleted, and while a deletion runs that would help (a piece just dropped, a viewer who switched
// the channel) nobody else is shortened. It never waits under lockRoom. Where the space does not
// hold MinKeep of every buffer, it ends one (end); where it does but the piece still does not fit,
// it waits for room. It returns nil with the promise, or the error that ends the writer.
//
// A location that does not answer gets no new piece either; room asks again every Tick until it
// answers or the buffer ends (the location counts as missing only after its hang limit, O-2).
func (p *Pool) room(b *Buffer, need int64) error {
	defer b.waits(false)
	shed := func() bool { return false }
	defer func() {
		shed()
		b.q.resume()
	}()
	for {
		changed := p.spaceChanged()
		wait, retry, err := p.tryRoom(b, need)
		if !wait && !retry {
			return err
		}
		again, stop := make(chan struct{}), func() bool { return false }
		if retry {
			// Others may free space on the volume, which tells nobody.
			stop = p.after(p.o.Tick, func() { close(again) })
		}
		if !b.stalled() { // the first wait: after edgeLimit the backlog goes (review M-C)
			gen := b.q.wait()
			shed = p.after(edgeLimit, func() { b.q.shedAll(gen) })
		}
		b.waits(true)
		select {
		case <-changed:
		case <-again:
		case <-b.done:
			stop()
			return ErrClosed
		}
		stop()
	}
}

// pendingAt reports whether a deletion runs at a place of in.
func (p *Pool) pendingAt(in func(Place) bool) bool {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	for _, u := range p.use {
		if (u.dying > 0 || u.freeing > 0) && in(u.place) {
			return true
		}
	}
	return false
}

// tryRoom promises need to b if it fits, else shortens or ends one buffer: wait says that a
// deletion runs that may make room, retry that room may come without a word (the use of others, a
// location that does not answer).
func (p *Pool) tryRoom(b *Buffer, need int64) (wait, retry bool, err error) {
	defer p.lockRoom(b.place)()
	if b.isEnded() {
		return false, false, ErrClosed
	}
	err = p.promise(b, need)
	if errors.Is(err, ErrNotResponding) {
		return false, true, nil
	}
	if !errors.Is(err, ErrStorageFull) {
		return false, false, err
	}
	in := func(x Place) bool {
		return sameLocation(x, b.place) || !errors.Is(err, errCap) && p.sameVolume(x, b.place)
	}
	if p.pendingAt(in) || p.shrinkLargest(in) {
		return true, false, nil
	}
	switch v := p.victim(b.place, errors.Is(err, errCap)); v {
	case nil: // MinKeep of every buffer fits: wait for room
		return false, true, nil
	case b:
		b.end(errNoLeast)
		return false, false, ErrClosed
	default:
		v.end(errNoLeast)
		return true, false, nil
	}
}

// errNoLeast ends a buffer because the space does not hold MinKeep of every buffer.
var errNoLeast = fmt.Errorf("timeshift: no room for the least window of every buffer: %w", ErrStorageFull)

// victim is the buffer to end at pl when its cap (capOnly) or the reserve of its volume does not
// hold MinKeep of every open buffer that shares it: the largest, of equal ones the one that began
// last; nil when it does hold them, or when an earlier ending has not shown its space yet (a
// deletion that failed, a file system that frees late), so a wrong count ends no second buffer.
// The caller holds lockRoom and found nothing to shorten and no deletion running.
func (p *Pool) victim(pl Place, capOnly bool) *Buffer {
	in := func(x Place) bool { return sameLocation(x, pl) || !capOnly && p.sameVolume(x, pl) }
	p.mu.Lock()
	var list []*Buffer
	for _, b := range p.open {
		if in(b.place) {
			list = append(list, b)
		}
	}
	p.mu.Unlock()
	var least, held int64
	for _, b := range list {
		least += b.minimum()
		held += b.Bytes()
	}
	var space int64
	if capOnly {
		limit := p.effectiveCap(pl)
		if limit <= 0 {
			return nil
		}
		var used int64 // leftovers that could not be deleted count against it
		p.useMu.Lock()
		for _, u := range p.use {
			if sameLocation(u.place, pl) {
				used += u.bytes
			}
		}
		p.useMu.Unlock()
		space = limit - (used - held)
	} else {
		spare, err := p.o.Space.Room(pl, 0)
		if err != nil && !errors.Is(err, ErrStorageFull) {
			return nil
		}
		var block int64
		p.useMu.Lock()
		for _, u := range p.use {
			if p.sameVolume(u.place, pl) {
				block += u.block + u.grant
			}
		}
		p.useMu.Unlock()
		space = spare + held - block // what the buffers could hold if they held nothing now
	}
	key := p.volumeKey(pl, capOnly)
	if least <= space || len(list) == 0 || !p.mayEnd(key, space) {
		return nil
	}
	slices.SortFunc(list, func(x, y *Buffer) int { return cmp.Or(cmp.Compare(y.Bytes(), x.Bytes()), cmp.Compare(y.seq, x.seq)) })
	p.ending(key, space, list[0])
	return list[0]
}

// volumeKey names the space a victim is ended for: the cap of a location or the reserve of a volume.
func (p *Pool) volumeKey(pl Place, capOnly bool) string {
	if v := p.o.Space.Volume(pl); !capOnly && v != 0 {
		return fmt.Sprint("volume ", v)
	}
	return "location " + pl.Root.Dir()
}

// lastEnd is a buffer ended for want of space and the space then.
type lastEnd struct {
	b     *Buffer
	space int64
}

// mayEnd reports whether a further buffer may end for the space key: only once the one ended before
// is deleted and the space did not shrink by its bytes (a deletion that failed, a file system that
// shows freed space late), or RecoverAfter after its deletion.
func (p *Pool) mayEnd(key string, space int64) bool {
	p.mu.Lock()
	last, ok := p.victims[key]
	p.mu.Unlock()
	if !ok {
		return true
	}
	select {
	case <-last.b.deleted:
	default:
		return false
	}
	size, at := last.b.deletion()
	if space < last.space-size/2 && p.o.Now().Sub(at) < RecoverAfter {
		return false
	}
	p.mu.Lock()
	delete(p.victims, key)
	p.mu.Unlock()
	return true
}

// ending notes that b ends for the space key.
func (p *Pool) ending(key string, space int64, b *Buffer) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.victims[key] = lastEnd{b: b, space: space}
}

// promise grants need bytes to b if they fit now; the caller holds lockRoom. It adds up what is
// promised before it looks at the free space: bytes written in between then count twice, never
// not at all.
func (p *Pool) promise(b *Buffer, need int64) error {
	limit, over := p.effectiveCap(b.place), false
	p.at(b.place, func(u *usage) { over = limit > 0 && u.bytes+u.grant+need > limit })
	if over {
		p.atCap()
		return errCap
	}
	if _, err := p.o.Space.Room(b.place, need+p.pending(b.place)); err != nil {
		return err
	}
	p.grant(b, need)
	return nil
}

// pending is what the buffers on the volume of pl still write without asking again.
func (p *Pool) pending(pl Place) (n int64) {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	for _, u := range p.use {
		if p.sameVolume(u.place, pl) {
			n += u.grant + u.block
		}
	}
	return n
}

// pace is the byte rate (per second) and the longest length of a piece to plan with for b: what
// the hub measures now, and more if a piece still in the window had more (a piece that outgrows
// its promise asks for more). Before anything is measured it is what the ring of the channel was
// reserved for, the stored peak bitrate (T-7, review M6), not a fixed 8 Mbit/s.
func (b *Buffer) pace() (rate float64, piece time.Duration) {
	st := b.h.Stats()
	rate, piece = float64(st.Bitrate)/8, b.p.o.PieceDuration+st.MaxGOP
	b.mu.Lock()
	defer b.mu.Unlock()
	length := map[int]time.Duration{}
	for _, s := range b.segs {
		length[s.Piece] += s.Duration
	}
	for _, x := range b.pieces {
		// A break can leave a short piece that is mostly one keyframe.
		if d := length[x.n]; x.closed && x.n > 0 && d >= b.p.o.PieceDuration/2 {
			rate, piece = max(rate, float64(x.size)/d.Seconds()), max(piece, d)
		}
	}
	if rate == 0 && st.Length > 0 { // nothing measured yet
		rate = float64(st.Capacity) / st.Length.Seconds() / hub.ReserveFactor
	}
	if rate == 0 {
		rate = hub.DefaultBitrate / 8
	}
	return rate, piece
}

// pieceNeed is the room the next piece of b asks for.
func (b *Buffer) pieceNeed() int64 {
	rate, piece := b.pace()
	return int64(math.Ceil(rate * piece.Seconds()))
}

// least is the most b takes at its least window: MinKeep, up to one piece that still reaches into
// it and cannot go, and the piece that is written. When all pieces are equally long and MinKeep is
// a multiple of them the middle part is empty (5 minutes and one piece); a break of the stream
// makes shorter pieces, and it is not.
func (b *Buffer) least() int64 {
	rate, piece := b.pace()
	return int64(math.Ceil(rate * (b.p.o.MinKeep + 2*piece).Seconds()))
}

// minimum is what b takes with MinKeep of the stream: the measure of «space for 5 minutes of every
// buffer» (Marco's decision of 30 November 2026). It is the bytes of the newest MinKeep in the
// window, not a rate: a spike of the bitrate long ago, or one minute of many, does not end a buffer
// whose 5 minutes fit (review H-A). A buffer younger than MinKeep counts what it holds and the
// rest at its mean rate.
func (b *Buffer) minimum() int64 {
	keep := b.p.o.MinKeep
	var n, all int64
	var d, span time.Duration
	b.mu.Lock()
	for i := len(b.segs) - 1; i >= 0; i-- {
		s := b.segs[i]
		if d < keep {
			n += s.Length
			d += s.Duration
		}
		all += s.Length
		span += s.Duration
	}
	b.mu.Unlock()
	if d >= keep {
		return n
	}
	rate := 0.0
	if span > 0 {
		rate = float64(all) / span.Seconds()
	} else {
		rate, _ = b.pace()
	}
	return n + int64(math.Ceil(rate*(keep-d).Seconds()))
}

// admit lets the new buffer b in if the least windows of all buffers fit with it, below the cap of
// its location and above the reserve of its volume; else ErrStorageFull (W-10), and nobody is
// shortened or ended for it. What ended buffers still hold is free soon and does not count.
func (p *Pool) admit(b *Buffer) error {
	defer p.lockRoom(b.place)()
	if err := p.fits(b.place, b.least()); err != nil {
		if errors.Is(err, errCap) {
			p.atCap()
		}
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrClosed
	}
	p.members[b] = true
	return nil
}

// fits reports whether the least windows of the admitted buffers and one more of need bytes fit at
// pl: nil, errCap or an error wrapping ErrStorageFull or the location's. What could not be deleted
// counts as used.
func (p *Pool) fits(pl Place, need int64) error {
	p.mu.Lock()
	list := make([]*Buffer, 0, len(p.members))
	for x := range p.members {
		list = append(list, x)
	}
	p.mu.Unlock()
	location, volume := need, need
	for _, x := range list {
		if sameLocation(x.place, pl) {
			location += x.least()
		}
		if p.sameVolume(x.place, pl) {
			volume += x.least()
		}
	}
	var stuck, held int64 // held: on the disk, the buffers can give it back
	p.useMu.Lock()
	for _, u := range p.use {
		var left int64
		for _, n := range u.left {
			left += n
		}
		if sameLocation(u.place, pl) {
			stuck += left
		}
		if p.sameVolume(u.place, pl) {
			held += u.bytes - u.block - left
		}
	}
	p.useMu.Unlock()
	if limit := p.effectiveCap(pl); limit > 0 && location+stuck > limit {
		return errCap
	}
	spare, err := p.o.Space.Room(pl, 0)
	if err != nil && !errors.Is(err, ErrStorageFull) {
		return err
	}
	if volume > spare+held {
		return fmt.Errorf("timeshift: %d bytes above the reserve, %d needed: %w", spare+held, volume, ErrStorageFull)
	}
	return nil
}

// shrinkLargest shortens the largest buffer at the places of in that keeps at least MinKeep by its
// oldest piece, whose deletion then runs. A buffer whose deletion failed is shortened no more: its
// window would shrink without any space coming free (the location heard of the failure).
func (p *Pool) shrinkLargest(in func(Place) bool) bool {
	p.mu.Lock()
	list := p.buffersLocked()
	p.mu.Unlock()
	type sized struct {
		b *Buffer
		n int64
	}
	all := make([]sized, 0, len(list))
	for _, b := range list {
		if in(b.place) && !b.stuck() {
			all = append(all, sized{b, b.Bytes()})
		}
	}
	slices.SortFunc(all, func(x, y sized) int { return cmp.Or(cmp.Compare(y.n, x.n), cmp.Compare(x.b.dir, y.b.dir)) })
	for _, s := range all {
		if s.b.shrink(p.o.MinKeep) {
			return true
		}
	}
	return false
}

// enforceCap shortens buffers while their location lies over its cap with what is promised (a
// lowered cap acts at once, by the same rule), one piece at a time: it waits for each deletion, so
// a deletion that fails or hangs shortens nothing further.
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
	here := func(x Place) bool { return sameLocation(x, place) }
	for {
		changed := p.spaceChanged()
		wait := func() bool {
			defer p.lockRoom(place)()
			cp := p.effectiveCap(place)
			over := false
			p.at(place, func(u *usage) { over = cp > 0 && u.bytes+u.grant > cp })
			if !over {
				return false
			}
			p.atCap()
			if p.pendingAt(here) || p.shrinkLargest(here) {
				return true
			}
			p.revoke(place, cp)
			if v := p.victim(place, true); v != nil {
				v.end(errNoLeast)
				return true
			}
			return false
		}()
		if !wait {
			return
		}
		select {
		case <-changed:
		case <-p.ctx.Done():
			return
		}
	}
}

// revoke takes back what is promised to running pieces at place over the limit, the largest
// promise first: a piece writes nothing further over a lowered cap and asks again (AK-L-152).
func (p *Pool) revoke(place Place, limit int64) {
	p.mu.Lock()
	list := p.buffersLocked()
	p.mu.Unlock()
	p.useMu.Lock()
	defer p.useMu.Unlock()
	u := p.use[place.Root.Dir()]
	if u == nil {
		return
	}
	slices.SortFunc(list, func(x, y *Buffer) int { return cmp.Compare(y.grant, x.grant) })
	for _, b := range list {
		excess := u.bytes + u.grant - limit
		if excess <= 0 {
			return
		}
		if sameLocation(b.place, place) && b.grant > 0 {
			n := min(b.grant, excess)
			b.grant -= n
			u.grant -= n
		}
	}
}

// guardReserve takes back promises that others filled the volume under since they were given
// (Run, every Tick): a running piece writes then only what still lies above the reserve and asks
// again. What a piece wrote between two looks may lie below it (at most Tick of writing).
func (p *Pool) guardReserve() {
	p.mu.Lock()
	places := map[string]Place{}
	for _, b := range p.open {
		places[b.place.Root.Dir()] = b.place
	}
	p.mu.Unlock()
	for _, pl := range places {
		if p.pending(pl) == 0 {
			continue
		}
		func() {
			defer p.lockRoom(pl)()
			spare, err := p.o.Space.Room(pl, 0)
			if err != nil && !errors.Is(err, ErrStorageFull) {
				return
			}
			excess := p.pending(pl) - max(spare, 0)
			if excess <= 0 {
				return
			}
			p.mu.Lock()
			list := p.buffersLocked()
			p.mu.Unlock()
			p.useMu.Lock()
			defer p.useMu.Unlock()
			for _, b := range list {
				if excess <= 0 {
					return
				}
				if n := min(b.grant, excess); n > 0 && p.sameVolume(b.place, pl) {
					b.grant -= n
					p.use[b.place.Root.Dir()].grant -= n
					excess -= n
				}
			}
		}()
	}
}
