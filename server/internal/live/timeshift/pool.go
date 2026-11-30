package timeshift

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Pool keeps every session buffer on the location «Timeshift»: the settings, the cap over all
// buffers, the reserve before each piece, the deletions, the sweeps and the recovery after a
// failure of the location. Its methods may be called from any goroutine.
type Pool struct {
	o      Options
	bytes  atomic.Int64 // the pieces on disk, deletions in progress included
	avg    atomic.Int64 // the size of the last closed piece (the room a new piece asks for)
	roomMu sync.Mutex   // one room check at a time: the shrinking of one does not race another

	sweepMu sync.Mutex // one sweep at a time: a folder one of them deleted may exist again

	mu         sync.Mutex
	maxMinutes int
	capBytes   int64
	capAt      time.Time // when the cap last left no room; zero = not since its last change
	open       map[Owner]*Buffer
	// busy holds the folder names that have an owner: a buffer, from before its folder exists until
	// its files are gone, or a sweep that deletes the folder. The name (session and tune) alone
	// protects a folder: a location has another ID after every move, and links, bind mounts or a
	// share mounted twice show one folder under several paths, device and inode numbers.
	busy        map[string]bool
	freed       chan struct{} // closed and replaced when a folder name is free again
	closed      bool
	lostAt      time.Time // buffers ended on the location; zero = none waiting for recovery
	lastPlace   int64     // the ID of the location in use at the last look
	notAlive    map[Owner]time.Time
	orphanSeen  map[string]time.Time // folder (path) without an active tune since
	orphanBytes int64
	orphanCount int
	lastCleanup time.Time
	wg          sync.WaitGroup // deletions

	lateMu sync.Mutex
	lateAt map[string]int // data steps that did not return in time, by the path of the location

	after func(d time.Duration, fn func()) (stop func() bool) // time.AfterFunc; tests replace it
	probe func(op, dir string)                                // tests: runs before every data step
}

// takeLimit is how long Open waits for the owner of its folder name: a deletion of a leftover.
const takeLimit = 20 * time.Second

// NewPool returns a pool with the settings of o.
func NewPool(o Options) *Pool {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.PieceDuration <= 0 {
		o.PieceDuration = PieceDuration
	}
	if o.MinKeep <= 0 {
		o.MinKeep = MinKeep
	}
	if o.MinSegment <= 0 {
		o.MinSegment = 2 * time.Second
	}
	if o.Tick <= 0 {
		o.Tick = time.Second
	}
	if o.OrphanTick <= 0 {
		o.OrphanTick = time.Minute
	}
	p := &Pool{o: o, open: map[Owner]*Buffer{}, busy: map[string]bool{}, freed: make(chan struct{}), lateAt: map[string]int{}, notAlive: map[Owner]time.Time{},
		orphanSeen: map[string]time.Time{}}
	p.after = func(d time.Duration, fn func()) func() bool { return time.AfterFunc(d, fn).Stop }
	p.SetSettings(o.MaxMinutes, o.CapBytes)
	return p
}

func (p *Pool) log() *slog.Logger { return p.o.Logger }

// SetSettings takes the longest time shift (15, 30, 60, 120 or 240 minutes; anything else is the
// factory 60) and the cap over all buffers (0 = the factory cap of the location). Both act at
// once: a shorter window drops the surplus pieces now, a lower cap shortens the largest buffers.
func (p *Pool) SetSettings(maxMinutes int, capBytes int64) {
	if !slices.Contains(MaxMinutesChoices, maxMinutes) {
		maxMinutes = DefaultMaxMinutes
	}
	p.mu.Lock()
	p.maxMinutes, p.capBytes, p.capAt = maxMinutes, max(capBytes, 0), time.Time{}
	list := p.buffersLocked()
	p.mu.Unlock()
	for _, b := range list {
		b.trim(p.window())
	}
	p.enforceCap()
}

// window is the longest time shift in force.
func (p *Pool) window() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Duration(p.maxMinutes) * time.Minute
}

// effectiveCap is the cap in force: the setting, else the factory cap of the location; 0 = none.
func (p *Pool) effectiveCap() int64 {
	p.mu.Lock()
	c := p.capBytes
	p.mu.Unlock()
	if c > 0 {
		return c
	}
	return p.o.Space.FactoryCap()
}

// capRecent is how long the cap counts as reached after it last left no room: a buffer asks for
// room with every piece, so under a cap that keeps shortening the state stays on.
const capRecent = 2 * PieceDuration

// atCap notes that the cap leaves no room.
func (p *Pool) atCap() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.capAt = p.o.Now()
}

// Stats returns the sums for the administration.
func (p *Pool) Stats() Stats {
	cp := p.effectiveCap()
	p.mu.Lock()
	defer p.mu.Unlock()
	return Stats{Bytes: p.bytes.Load(), Buffers: len(p.open), OrphanBytes: p.orphanBytes, OrphanBuffers: p.orphanCount,
		LastCleanup: p.lastCleanup, MaxMinutes: p.maxMinutes, CapBytes: p.capBytes, EffectiveCap: cp,
		CapReached: !p.capAt.IsZero() && p.o.Now().Sub(p.capAt) < capRecent}
}

func (p *Pool) buffersLocked() []*Buffer {
	out := make([]*Buffer, 0, len(p.open))
	for _, b := range p.open {
		out = append(out, b)
	}
	return out
}

func (p *Pool) takeBacklog(n int64) bool {
	if p.o.Budget == nil {
		return true
	}
	return p.o.Budget.TakeBacklog(n)
}

func (p *Pool) giveBacklog(n int64) {
	if p.o.Budget != nil {
		p.o.Budget.GiveBacklog(n)
	}
}

// pieceNeed is the room a new piece asks for: the size of the last closed piece.
func (p *Pool) pieceNeed() int64 { return max(p.avg.Load(), BlockSize) }

func (p *Pool) pieceClosed(size int64) {
	if size > 0 {
		p.avg.Store(size)
	}
}

// Open starts the buffer of owner on hub h; at is the key press (the rewind limit). It checks the
// location, the reserve and the cap first; without room it shortens the largest buffers and
// refuses when that is not enough (ErrStorageFull, W-10), on a missing location ErrStorageMissing.
func (p *Pool) Open(owner Owner, h *hub.Hub, at time.Time) (*Buffer, error) {
	if !owner.Valid() {
		return nil, ErrOwner
	}
	place, err := p.take(owner)
	if err != nil {
		p.lost(err)
		return nil, err
	}
	opened := false
	defer func() {
		if !opened {
			p.release(owner.Dir())
		}
	}()
	b := &Buffer{p: p, owner: owner, place: place, dir: owner.Dir(), at: at, changed: make(chan struct{}),
		done: make(chan struct{}), finished: make(chan struct{}), deleted: make(chan struct{}),
		q: &queue{wake: make(chan struct{}, 1), give: p.giveBacklog}, slots: make(chan struct{}, readSlots)}
	if err := p.room(nil, p.pieceNeed()); err != nil {
		p.lost(err)
		return nil, err
	}
	err = newDir(p.o.Space, place, b.dir)
	if errors.Is(err, errOccupied) { // the state of one folder, not of the location
		err = errors.Join(ErrStorageMissing, err)
		p.lost(err)
		return nil, err
	}
	if err != nil {
		p.o.Space.Failed(place, err)
		if errors.Is(err, errNoSpace) {
			return nil, errors.Join(ErrStorageFull, err)
		}
		return nil, errors.Join(ErrStorageMissing, err)
	}
	r, err := h.NewReader(hub.ReaderOptions{})
	if err != nil {
		_, _, _ = removeDir(p.o.Space, place, b.dir)
		return nil, err
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		r.Close()
		_, _, _ = removeDir(p.o.Space, place, b.dir)
		return nil, ErrClosed
	}
	p.open[owner] = b
	opened = true
	p.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	f := &feed{b: b, q: b.q, piece: -1, pieceDur: p.o.PieceDuration, minSeg: p.o.MinSegment}
	w := &writer{b: b, q: b.q, block: make([]byte, 0, BlockSize)}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = f.run(ctx, r)
		r.Close()
		b.q.close()
	}()
	go func() {
		defer wg.Done()
		_ = w.run() // a storage error ended the buffer inside

	}()
	go func() {
		wg.Wait()
		close(b.finished)
	}()
	return b, nil
}

// take gives the folder name of owner to its new buffer and returns the location in use. Two
// owners of one name would delete or write each other's pieces, so it waits for the one before (a
// sweep or the buffer before that still deletes), at most takeLimit.
func (p *Pool) take(owner Owner) (Place, error) {
	var late chan struct{}
	for {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return Place{}, ErrClosed
		}
		if _, dup := p.open[owner]; dup {
			p.mu.Unlock()
			return Place{}, fmt.Errorf("timeshift: buffer of %s open: %w", owner.Dir(), ErrOwner)
		}
		place, err := p.o.Space.Place()
		if err == nil && p.hangs(place) {
			err = errors.Join(ErrStorageMissing, ErrNotResponding)
		}
		if err != nil || !p.busy[owner.Dir()] {
			if err == nil {
				p.lastPlace = place.ID
				p.busy[owner.Dir()] = true
			}
			p.mu.Unlock()
			return place, err
		}
		freed := p.freed
		p.mu.Unlock()
		if late == nil {
			late = make(chan struct{})
			defer p.after(takeLimit, func() { close(late) })()
		}
		select {
		case <-freed:
		case <-late:
			return Place{}, errors.Join(ErrStorageMissing, errOccupied)
		}
	}
}

// room makes room for need bytes before a new piece of b (nil: a new buffer): the cap over all
// buffers and the reserve of the location (10 9, 10.2). It shortens the largest buffer that keeps
// at least MinKeep, then the requesting buffer stops growing (its own oldest piece goes). A new
// buffer without room is refused, and so is a piece below the reserve with nothing left to drop.
func (p *Pool) room(b *Buffer, need int64) error {
	p.roomMu.Lock()
	defer p.roomMu.Unlock()
	for {
		place := p.placeOf(b)
		cp := p.effectiveCap()
		overCap := cp > 0 && p.bytes.Load()+need > cp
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
		done, stuck := p.shrinkLargest()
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

// placeOf is the place of b, or the location in use for a new buffer.
func (p *Pool) placeOf(b *Buffer) Place {
	if b != nil {
		return b.place
	}
	pl, _ := p.o.Space.Place()
	return pl
}

// shrinkLargest shortens the largest buffer that keeps at least MinKeep by its oldest piece; its
// results are those of Buffer.shrink.
func (p *Pool) shrinkLargest() (bool, error) {
	p.mu.Lock()
	list := p.buffersLocked()
	p.mu.Unlock()
	type sized struct {
		b *Buffer
		n int64
	}
	all := make([]sized, 0, len(list))
	for _, b := range list {
		all = append(all, sized{b, b.Bytes()})
	}
	slices.SortFunc(all, func(x, y sized) int {
		switch {
		case x.n > y.n:
			return -1
		case x.n < y.n:
			return 1
		}
		return 0
	})
	for _, s := range all {
		if ok, err := s.b.shrink(p.o.MinKeep); ok {
			return true, err
		}
	}
	return false, nil
}

// enforceCap shortens buffers while the pieces lie over the cap (a lowered cap acts at once).
func (p *Pool) enforceCap() {
	p.roomMu.Lock()
	defer p.roomMu.Unlock()
	for {
		cp := p.effectiveCap()
		if cp <= 0 || p.bytes.Load() <= cp {
			return
		}
		p.atCap()
		if ok, stuck := p.shrinkLargest(); !ok || stuck != nil {
			return
		}
	}
}

// ended takes an ended buffer out of the open ones; its folder stays busy until gone.
func (p *Pool) ended(b *Buffer, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[b.owner] == b {
		delete(p.open, b.owner)
	}
	delete(p.notAlive, b.owner)
	p.wg.Add(1)
	if err != nil && (errors.Is(err, ErrStorageFull) || errors.Is(err, ErrStorageMissing)) && p.lostAt.IsZero() {
		p.lostAt = p.o.Now()
	}
}

// lost notes a tune that got no buffer for want of storage: once the location has been in order
// for RecoverAfter, OnRecover lets every running tune with the right try again.
func (p *Pool) lost(err error) {
	if !errors.Is(err, ErrStorageFull) && !errors.Is(err, ErrStorageMissing) {
		return
	}
	p.mu.Lock()
	if p.lostAt.IsZero() {
		p.lostAt = p.o.Now()
	}
	p.mu.Unlock()
}

// gone is called when the files of an ended buffer are deleted.
func (p *Pool) gone(b *Buffer) {
	p.release(b.dir)
	p.wg.Done()
}

// release gives the folder name dir back.
func (p *Pool) release(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.busy, dir)
	close(p.freed)
	p.freed = make(chan struct{})
}

// Close ends every buffer (shutdown) and waits until their files are deleted, at most closeLimit;
// the next start deletes the rest.
func (p *Pool) Close() {
	p.mu.Lock()
	p.closed = true
	list := p.buffersLocked()
	p.mu.Unlock()
	for _, b := range list {
		b.end(ErrClosed)
	}
	late, done := make(chan struct{}), make(chan struct{})
	defer p.after(closeLimit, func() { close(late) })()
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-late:
		p.log().Warn("live timeshift: closed before every buffer was deleted")
	}
}

// --- clock and sweeps (Z-2: by the clock of the live service, no job) ---------------------------

// Run is the clock of the pool until ctx ends: every Tick the health of the location (a missing
// location ends its buffers, its return for RecoverAfter calls OnRecover) and the liveness of the
// owners, every OrphanTick the orphan sweep.
func (p *Pool) Run(ctx context.Context) error {
	t := time.NewTicker(p.o.Tick)
	defer t.Stop()
	last := p.o.Now()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
		now := p.o.Now()
		p.tick(now)
		if now.Sub(last) >= p.o.OrphanTick {
			last = now
			p.sweepOrphans(now)
		}
	}
}

// tick checks the location and the owners at now.
func (p *Pool) tick(now time.Time) {
	health, since := p.o.Space.Health()
	bad := health == model.LiveStorageMissing || health == model.LiveStorageUnwritable
	p.mu.Lock()
	var fail, dead []*Buffer
	for o, b := range p.open {
		if bad && b.place.ID == p.lastPlace {
			fail = append(fail, b)
			continue
		}
		if p.o.Alive != nil && !p.o.Alive(o) {
			first, seen := p.notAlive[o]
			if !seen {
				p.notAlive[o] = now
			} else if now.Sub(first) >= OrphanAfter {
				dead = append(dead, b)
			}
		} else {
			delete(p.notAlive, o)
		}
	}
	if pl, err := p.o.Space.Place(); err == nil {
		p.lastPlace = pl.ID
	}
	recovered := false
	if !p.lostAt.IsZero() && (health == model.LiveStorageReady || health == model.LiveStorageLow) &&
		now.Sub(later(since, p.lostAt)) >= RecoverAfter {
		p.lostAt, recovered = time.Time{}, true
	}
	p.mu.Unlock()
	for _, b := range fail {
		b.end(fmt.Errorf("timeshift: location %s: %w", health, ErrStorageMissing))
	}
	for _, b := range dead {
		b.Close()
	}
	if recovered && p.o.OnRecover != nil {
		p.o.OnRecover()
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// sweepOrphans deletes the folders of the own pattern that have had no active tune for
// OrphanAfter (04 9 «Verwaiste Dateien»), on the location in use and on the places of running
// buffers, and counts what is left for the administration.
func (p *Pool) sweepOrphans(now time.Time) {
	p.sweep(now, OrphanAfter)
}

// Sweep empties the location at the start (LTV-019.19): only under the own marker (the location
// answers only then) and only folders and pieces of the own pattern; a foreign file stays. Call
// it before the first tune is admitted.
func (p *Pool) Sweep(context.Context) (model.LiveStorageCleanup, error) {
	if _, err := p.o.Space.Place(); err != nil {
		return model.LiveStorageCleanup{}, err
	}
	return p.sweep(p.o.Now(), 0), nil
}

// Cleanup deletes every folder without an active tune now (cleanupLiveStorage).
func (p *Pool) Cleanup(ctx context.Context) (model.LiveStorageCleanup, error) { return p.Sweep(ctx) }

// sweep deletes folders without an active tune for at least after and returns what went.
func (p *Pool) sweep(now time.Time, after time.Duration) model.LiveStorageCleanup {
	p.sweepMu.Lock()
	defer p.sweepMu.Unlock()
	places := map[string]Place{} // by path: after a move and back two IDs are one folder
	if pl, err := p.o.Space.Place(); err == nil {
		places[pl.Root.Dir()] = pl
	}
	p.mu.Lock()
	for _, b := range p.open {
		places[b.place.Root.Dir()] = b.place
	}
	p.mu.Unlock()
	res := model.LiveStorageCleanup{At: now}
	seen := map[string]bool{}
	var leftBytes int64
	left := 0
	for _, pl := range places {
		dirs, err := bufferDirs(p.o.Space, pl)
		if err != nil {
			p.log().Warn("live timeshift: location not readable", "error", err)
			res.NotResponding = res.NotResponding || errors.Is(err, ErrNotResponding)
			continue
		}
		size := func(dir string) int64 { return dirSize(p.o.Space, pl, dir) }
		for _, dir := range dirs {
			key := path.Join(pl.Root.Dir(), dir)
			p.mu.Lock()
			active := p.busy[dir]
			first, ok := p.orphanSeen[key]
			if !active && !ok {
				p.orphanSeen[key], first = now, now
			}
			if !active && now.Sub(first) >= after {
				p.busy[dir] = true // no buffer takes the name while its folder is deleted
			}
			p.mu.Unlock()
			if active {
				continue
			}
			seen[key] = true
			if now.Sub(first) < after {
				leftBytes += size(dir)
				left++
				continue
			}
			files, n, err := removeDir(p.o.Space, pl, dir)
			p.release(dir)
			res.NotResponding = res.NotResponding || errors.Is(err, ErrNotResponding)
			if err != nil {
				p.log().Warn("live timeshift: orphan not fully deleted", "buffer", dir, "files", files, "error", err)
			}
			if files > 0 || err == nil {
				res.Buffers++
				res.Bytes += n
			}
			if err != nil {
				leftBytes += size(dir)
				left++
			}
		}
	}
	p.mu.Lock()
	for key := range p.orphanSeen {
		if !seen[key] {
			delete(p.orphanSeen, key)
		}
	}
	p.orphanBytes, p.orphanCount, p.lastCleanup = leftBytes, left, now
	p.mu.Unlock()
	if res.Buffers > 0 {
		p.log().Info("live timeshift: orphans deleted", "buffers", res.Buffers, "bytes", res.Bytes)
	}
	return res
}
