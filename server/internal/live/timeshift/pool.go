package timeshift

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Pool keeps every session buffer on the location «Timeshift»: the settings, the cap over all
// buffers, the reserve before each piece, the deletions, the sweeps and the recovery after a
// failure of the location. Its methods may be called from any goroutine.
type Pool struct {
	o      Options
	roomMu sync.Mutex
	rooms  map[string]*sync.Mutex // one room check at a time per volume (roomKey)

	useMu sync.Mutex
	use   map[string]*usage // by the path of the location

	sweepMu sync.Mutex // one sweep of the location in use at a time

	mu         sync.Mutex
	maxMinutes int
	capBytes   int64
	capAt      time.Time // when the cap last left no room; zero = not since its last change
	open       map[Owner]*Buffer
	members    map[*Buffer]bool // admitted: the open buffers and those being opened
	running    map[string]bool  // what runs in the background
	// busy holds the folder names that have an owner: a buffer, from before its folder exists until
	// its files are gone, or a sweep that deletes the folder. The name (session and tune) alone
	// protects a folder: a location has another ID after every move, and links, bind mounts or a
	// share mounted twice show one folder under several paths, device and inode numbers.
	busy        map[string]string // the value is the path where a buffer uses it, "" for a sweep
	freed       chan struct{}     // closed and replaced when a folder name is free again
	space       chan struct{}     // closed and replaced when space may have come free (freedSpace)
	closed      bool
	adjusting   bool               // adjust runs
	adjustAgain bool               // the settings changed since adjust looked
	lostAt      time.Time          // buffers ended on the location; zero = none waiting for recovery
	lostNeed    int64              // the largest least window that found no room since; 0 = none
	victims     map[string]lastEnd // the last buffer ended for want of space, by space (victim)
	seq         int64              // counts the buffers opened
	badAt       time.Time          // the last tick that found the location missing, unwritable or not responding
	lastPlace   string             // the path of the location in use at the last look
	notAlive    map[Owner]time.Time
	orphanSeen  map[int64]map[string]time.Time // by place ID: folder without an active tune since
	orphanBytes int64
	orphanCount int
	lastCleanup time.Time
	wg          sync.WaitGroup // deletions and what runs in the background
	ctx         context.Context
	stop        context.CancelFunc // ends the sweeps between two folders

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
	p := &Pool{o: o, open: map[Owner]*Buffer{}, members: map[*Buffer]bool{}, running: map[string]bool{},
		busy: map[string]string{}, freed: make(chan struct{}), space: make(chan struct{}), lateAt: map[string]int{},
		rooms: map[string]*sync.Mutex{}, use: map[string]*usage{}, victims: map[string]lastEnd{}, notAlive: map[Owner]time.Time{},
		orphanSeen: map[int64]map[string]time.Time{}}
	p.ctx, p.stop = context.WithCancel(context.Background())
	p.after = func(d time.Duration, fn func()) func() bool { return time.AfterFunc(d, fn).Stop }
	p.SetSettings(o.MaxMinutes, o.CapBytes)
	return p
}

func (p *Pool) log() *slog.Logger { return p.o.Logger }

// SetSettings takes the longest time shift (15, 30, 60, 120 or 240 minutes; anything else is the
// factory 60) and the cap over all buffers (0 = the factory cap of the location). Both act at
// once: a shorter window drops the surplus pieces now, a lower cap shortens the largest buffers.
// It does not wait for the disk: that runs in the background (adjust).
func (p *Pool) SetSettings(maxMinutes int, capBytes int64) {
	if !slices.Contains(MaxMinutesChoices, maxMinutes) {
		maxMinutes = DefaultMaxMinutes
	}
	p.mu.Lock()
	p.maxMinutes, p.capBytes, p.capAt = maxMinutes, max(capBytes, 0), time.Time{}
	p.mu.Unlock()
	p.freedSpace() // who waits for room looks again
	p.adjust()
}

// adjust brings the buffers to the settings in a goroutine of its own, once more for every change
// that comes while it runs: a location that hangs holds up neither the administration nor the
// next change.
func (p *Pool) adjust() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.adjustAgain = true
	if p.adjusting {
		return
	}
	p.adjusting = true
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for {
			p.mu.Lock()
			if !p.adjustAgain || p.closed {
				p.adjusting = false
				p.mu.Unlock()
				return
			}
			p.adjustAgain = false
			list := p.buffersLocked()
			p.mu.Unlock()
			for _, b := range list {
				b.trim(p.window())
			}
			p.enforceCap()
		}
	}()
}

// window is the longest time shift in force.
func (p *Pool) window() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Duration(p.maxMinutes) * time.Minute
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
	place, err := p.o.Space.Place()
	cp := p.effectiveCap(place)
	p.mu.Lock()
	defer p.mu.Unlock()
	path := place.Root.Dir()
	if err != nil {
		path = p.lastPlace // missing: what was there still counts
	}
	var sum, here int64
	buffers := 0
	for _, b := range p.open {
		if b.place.Root.Dir() == path {
			buffers++
		}
	}
	p.useMu.Lock()
	for at, u := range p.use {
		sum += u.bytes
		if at == path {
			here = u.bytes
		}
	}
	p.useMu.Unlock()
	return Stats{Bytes: sum, PlaceBytes: here, Buffers: len(p.open), PlaceBuffers: buffers, OrphanBytes: p.orphanBytes, OrphanBuffers: p.orphanCount,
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

// Open starts the buffer of owner on hub h; at is the key press (the rewind limit). It checks the
// location, the cap and the reserve first (admit) and refuses without room (ErrStorageFull, W-10)
// or location (ErrStorageMissing). Its steps on the disk are bounded, but a disk that spins up or a
// share that hangs takes seconds: live does not wait for it.
func (p *Pool) Open(owner Owner, h *hub.Hub, at time.Time) (*Buffer, error) {
	if !owner.Valid() {
		return nil, ErrOwner
	}
	place, err := p.take(owner)
	if err != nil {
		p.lost(err, 0)
		return nil, err
	}
	r, err := h.NewReader(hub.ReaderOptions{}) // before the disk: the ring keeps the run-up only briefly
	if err != nil {
		p.release(owner.Dir())
		return nil, err
	}
	b := &Buffer{p: p, h: h, owner: owner, place: place, dir: owner.Dir(), at: at, changed: make(chan struct{}),
		done: make(chan struct{}), finished: make(chan struct{}), deleted: make(chan struct{}),
		q: &queue{wake: make(chan struct{}, 1), give: p.giveBacklog}, slots: make(chan struct{}, readSlots)}
	opened := false
	defer func() {
		if !opened {
			r.Close()
			p.mu.Lock()
			delete(p.members, b)
			p.mu.Unlock()
			p.release(b.dir)
		}
	}()
	if err := p.admit(b); err != nil {
		p.lost(err, b.least())
		return nil, err
	}
	err = newDir(p.o.Space, place, b.dir)
	if errors.Is(err, errOccupied) { // the state of one folder, not of the location
		err = errors.Join(ErrStorageMissing, err)
		p.lost(err, 0)
		return nil, err
	}
	if err != nil {
		if errors.Is(err, ErrNotResponding) || errors.Is(err, ErrStorageMissing) {
			p.lost(err, 0)
			return nil, errors.Join(ErrStorageMissing, err) // the location knows it already
		}
		p.o.Space.Failed(place, err)
		if noSpace(err) {
			return nil, errors.Join(ErrStorageFull, err)
		}
		return nil, errors.Join(ErrStorageMissing, err)
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_, _, _ = removeDir(p.o.Space.Do, place, b.dir)
		return nil, ErrClosed
	}
	p.open[owner] = b
	p.seq++
	b.seq = p.seq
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
		if _, busy := p.busy[owner.Dir()]; err != nil || !busy {
			if err == nil {
				p.lastPlace = place.Root.Dir()
				p.busy[owner.Dir()] = p.lastPlace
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

// ended takes an ended buffer out of the open ones; its folder stays busy until gone.
func (p *Pool) ended(b *Buffer, err error) {
	var need int64
	if errors.Is(err, ErrStorageFull) {
		need = b.least()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[b.owner] == b {
		delete(p.open, b.owner)
	}
	delete(p.members, b)
	delete(p.notAlive, b.owner)
	p.at(b.place, func(u *usage) { u.dying++ })
	p.wg.Add(1)
	if err != nil && (errors.Is(err, ErrStorageFull) || errors.Is(err, ErrStorageMissing)) {
		p.lostLocked(need)
	}
}

// lost notes a tune that got no buffer for want of storage; need is the least window it asked for
// when there was no room for it. Once the location has been in order for RecoverAfter, with room
// for every least window and that one, OnRecover lets every running tune with the right try again.
func (p *Pool) lost(err error, need int64) {
	if !errors.Is(err, ErrStorageFull) && !errors.Is(err, ErrStorageMissing) {
		return
	}
	if !errors.Is(err, ErrStorageFull) {
		need = 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lostLocked(need)
}

// lostLocked notes a loss now (under mu): every later loss starts the RecoverAfter anew (review M8),
// so a tune whose buffer ended does not get one back while the next ones end.
func (p *Pool) lostLocked(need int64) {
	p.lostAt = p.o.Now()
	p.lostNeed = max(p.lostNeed, need)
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
	p.stop()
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
// owners, every OrphanTick the sweeps, which the clock does not wait for.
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
		p.guardReserve()
		if now.Sub(last) >= p.o.OrphanTick {
			last = now
			p.background("current", func() { p.sweepOrphans(now) })
			p.background("earlier", func() { p.sweepEarlier(now, OrphanAfter) })
		}
	}
}

// tick checks the location and the owners at now. A loss for want of room ends only when the
// least windows of every buffer and of the one that had no room have fitted for RecoverAfter: a
// tune whose buffer ended for room does not get it back to end it again («kein Hin und Her»).
func (p *Pool) tick(now time.Time) {
	health, since := p.o.Space.Health()
	bad := health == model.LiveStorageMissing || health == model.LiveStorageUnwritable
	pl, perr := p.o.Space.Place()
	p.mu.Lock()
	need := p.lostNeed
	p.mu.Unlock()
	roomy := need == 0 || perr == nil && p.fits(pl, need) == nil
	p.mu.Lock()
	var fail, dead []*Buffer
	for o, b := range p.open {
		if bad && b.place.Root.Dir() == p.lastPlace {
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
	if perr == nil {
		p.lastPlace = pl.Root.Dir()
	}
	if bad || perr != nil || !roomy { // missing, unwritable, not responding or no room
		p.badAt = now
	}
	recovered := false
	if !p.lostAt.IsZero() && perr == nil && (health == model.LiveStorageReady || health == model.LiveStorageLow) &&
		now.Sub(later(later(since, p.lostAt), p.badAt)) >= RecoverAfter {
		p.lostAt, p.lostNeed, recovered = time.Time{}, 0, true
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
