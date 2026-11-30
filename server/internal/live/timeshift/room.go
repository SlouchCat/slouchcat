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
// others on the volume. What happens then is in squeeze.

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
// the channel) nobody else is shortened. It never waits under lockRoom. ErrStorageFull when there
// is no room and nothing to wait for; then nothing is promised.
//
// A location that does not answer gets no new piece either; room asks again every Tick until it
// answers or the buffer ends (the location counts as missing only after its hang limit, O-2).
func (p *Pool) room(b *Buffer, need int64) error {
	defer b.waits(false)
	for {
		changed := p.spaceChanged()
		wait, err := p.tryRoom(b, need)
		again, stop := make(chan struct{}), func() bool { return false }
		switch {
		case errors.Is(err, ErrNotResponding):
			stop = p.after(p.o.Tick, func() { close(again) })
		case !wait:
			return err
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

// tryRoom promises need to b if it fits, else shortens one buffer; wait says that a deletion runs
// that may make room.
func (p *Pool) tryRoom(b *Buffer, need int64) (wait bool, err error) {
	defer p.lockRoom(b.place)()
	if b.isEnded() {
		return false, ErrClosed
	}
	err = p.promise(b, need)
	if !errors.Is(err, ErrStorageFull) {
		return false, err
	}
	in := func(x Place) bool {
		return sameLocation(x, b.place) || !errors.Is(err, errCap) && p.sameVolume(x, b.place)
	}
	if p.pendingAt(in) {
		return true, nil
	}
	if p.shrinkLargest(in) {
		return true, nil
	}
	return false, err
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

// squeeze starts a piece of b although room finds nothing to shorten (full says why), because the
// bitrate grew, the cap was lowered or others filled the volume since admit. The rules of 10 9
// cannot all hold then: no piece below the reserve or over the cap, no window below MinKeep, no
// buffer ended by either of them, and live goes on, whose edge comes out of the buffer (05 4.4).
// Until that is decided this keeps what was built first: b drops its own oldest pieces up to the
// last complete one, then its piece passes the cap, and below the reserve b ends. AK-L-128 and
// AK-L-152 are not met here.
func (p *Pool) squeeze(b *Buffer, need int64, full error) error {
	for b.roll() {
		if full = p.room(b, need); !errors.Is(full, ErrStorageFull) {
			return full
		}
	}
	if errors.Is(full, errCap) {
		p.grant(b, need)
		return nil
	}
	return full
}

// pace is the byte rate (per second) and the longest length of a piece to plan with for b: what
// the hub measures now, and more if a piece still in the window had more.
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
	if rate == 0 { // nothing measured yet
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

// admit lets the new buffer b in if the least windows of all buffers fit with it, below the cap of
// its location and above the reserve of its volume; else ErrStorageFull (W-10), and nobody is
// shortened. What ended buffers still hold is free soon and does not count.
func (p *Pool) admit(b *Buffer) error {
	defer p.lockRoom(b.place)()
	p.mu.Lock()
	list := make([]*Buffer, 0, len(p.members))
	for x := range p.members {
		list = append(list, x)
	}
	p.mu.Unlock()
	need := b.least()
	location, volume := need, need
	for _, x := range list {
		if sameLocation(x.place, b.place) {
			location += x.least()
		}
		if p.sameVolume(x.place, b.place) {
			volume += x.least()
		}
	}
	if limit := p.effectiveCap(b.place); limit > 0 && location > limit {
		p.atCap()
		return errCap
	}
	var held int64 // on the disk: the buffers can give it back
	p.useMu.Lock()
	for _, u := range p.use {
		if p.sameVolume(u.place, b.place) {
			held += u.bytes - u.block
		}
	}
	p.useMu.Unlock()
	spare, err := p.o.Space.Room(b.place, 0)
	if err != nil && !errors.Is(err, ErrStorageFull) {
		return err
	}
	if volume > spare+held {
		return fmt.Errorf("timeshift: %d bytes above the reserve, %d needed: %w", spare+held, volume, ErrStorageFull)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return ErrClosed
	}
	p.members[b] = true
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
			return p.pendingAt(here) || p.shrinkLargest(here)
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
