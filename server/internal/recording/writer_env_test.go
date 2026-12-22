package recording

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// The simulated provider of the writer tests: one reception per channel, shared by every tap, fed
// with the pictures of a livetest.Stream in controlled time (testing/synctest), one picture a
// second and an IDR picture with the tables every four. The taps behave like those of package live
// (section 5.1): a tap reads from the first entry point after its open, with a pointer of its own;
// a run stays within a block of fakeBlock pictures and carries the stream time of the block's
// first picture (the ring block of live); the newest picture is never read (tapLag); the tables
// come with the first run and whenever they change, and a run ends before a change; a seam comes
// after a new generation (or the seam of a reception that held on through a disturbance), after
// the ring overtook the tap, and the reason when the reception ends. A reception without a tap
// ends.
//
// A real live.Service with livetest.Upstream cannot drive these tests from outside package live:
// a source on loopback is never grantable (K31-S-08), the test route that reaches a fake provider
// is internal to live, and a TCP connection is not durably blocking under testing/synctest.

const (
	fakeFrame = time.Second
	fakeGOP   = 4
	fakeSize  = 300
	fakeBlock = 8 // pictures of a ring block
)

type fakeTaps struct {
	mu     sync.Mutex
	chans  map[int64]*fakeChan
	refuse map[int64]error // OpenTap answers this
	noSlot map[int64]int   // OpenTap answers ErrTapNoSlot so often
	onOpen func(int64)     // runs inside OpenTap
	tries  int             // calls of OpenTap
	opens  int             // taps opened
	open   int             // taps open now
	subs   map[chan<- struct{}]bool
}

func newFakeTaps() *fakeTaps {
	return &fakeTaps{chans: map[int64]*fakeChan{}, refuse: map[int64]error{}, noSlot: map[int64]int{}, subs: map[chan<- struct{}]bool{}}
}

type fakeChan struct {
	conns     int  // receptions: connections to the provider
	silent    bool // a reception gets no data
	rec, last *fakeRec
}

// fakeRec is one reception: its pictures (the ring, never trimmed: the tests are short) and its
// stream as the provider sent it.
type fakeRec struct {
	gen     uint64
	stream  *livetest.Stream
	pics    []fakePic
	sent    []byte // every byte of every picture
	changed chan struct{}
	ended   live.TapReason
	gone    bool // no tap any more
	paused  bool
	taps    int
	stop    chan struct{}
	// held is the seam of a disturbance the reception held on through (disturbed, limit).
	held live.TapSeam
	// version marks the tables of the IDR pictures from now on (tables).
	version byte
	open    []*fakeTap
}

type fakePic struct {
	gen   uint64
	data  []byte
	start int // where the PES of the IDR picture begins, -1 for none
	at    time.Duration
}

func (r *fakeRec) signal() {
	close(r.changed)
	r.changed = make(chan struct{})
}

func (f *fakeTaps) channel(id int64) *fakeChan {
	c := f.chans[id]
	if c == nil {
		c = &fakeChan{}
		f.chans[id] = c
	}
	return c
}

func newStream() *livetest.Stream {
	s := livetest.NewStream()
	s.FrameDur, s.GOP, s.FrameSize = fakeFrame, fakeGOP, fakeSize
	return s
}

func (f *fakeTaps) OpenTap(_ context.Context, id int64) (TapReader, error) {
	f.mu.Lock()
	hook := f.onOpen
	f.tries++
	f.mu.Unlock()
	if hook != nil {
		hook(id)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.refuse[id]; err != nil {
		return nil, err
	}
	if f.noSlot[id] > 0 {
		f.noSlot[id]--
		return nil, live.ErrTapNoSlot
	}
	c := f.channel(id)
	if c.rec == nil {
		c.conns++
		c.rec = &fakeRec{gen: 1, stream: newStream(), changed: make(chan struct{}), stop: make(chan struct{})}
		c.last = c.rec
		go f.feed(c, c.rec)
	}
	rec := c.rec
	rec.taps++
	f.open++
	f.opens++
	tap := &fakeTap{f: f, rec: rec, from: len(rec.pics), closed: make(chan struct{})}
	rec.open = append(rec.open, tap)
	return tap, nil
}

// feed is the provider: a picture every fakeFrame while the reception runs.
func (f *fakeTaps) feed(c *fakeChan, r *fakeRec) {
	t := time.NewTicker(fakeFrame)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-r.stop:
			return
		}
		f.mu.Lock()
		if !r.paused && !c.silent {
			at := r.stream.Time()
			data := r.stream.Next()
			start := -1
			if int(at/fakeFrame)%fakeGOP == 0 {
				start = 2 * ts.PacketSize // after the PAT and the PMT
				if r.version != 0 {
					data[2*ts.PacketSize-1] = r.version // a byte of the stuffing of the PMT packet
				}
			}
			r.pics = append(r.pics, fakePic{gen: r.gen, data: data, start: start, at: at})
			r.sent = append(r.sent, data...)
			r.signal()
		}
		f.mu.Unlock()
	}
}

func (f *fakeTaps) NotifySlots(c chan<- struct{}) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[c] = true
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.subs, c)
	}
}

// hint sends «Platz verfügbar».
func (f *fakeTaps) hint() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for c := range f.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// disturb lets the source of the channel deliver nothing for d; then a new generation begins,
// with a new connection whose stream time starts at zero.
func (f *fakeTaps) disturb(id int64, d time.Duration) { f.disturbHeld(id, d, live.TapSeamNone) }

// disturbHeld is disturb with the seam of a reception that held on for its taps (holdOn): the taps
// get seam instead of a new generation's seam.
func (f *fakeTaps) disturbHeld(id int64, d time.Duration, seam live.TapSeam) {
	f.mu.Lock()
	r := f.channel(id).rec
	r.paused, r.held = true, seam
	f.mu.Unlock()
	time.Sleep(d)
	f.mu.Lock()
	r.paused, r.stream = false, newStream()
	r.gen++
	r.signal()
	f.mu.Unlock()
}

// overrun lets the ring overtake every tap of the channel by n pictures: they go on at the next
// entry point of the same generation with the seam overrun.
func (f *fakeTaps) overrun(id int64, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.channel(id).rec
	for _, t := range r.open {
		if t.synced {
			t.from, t.synced, t.seam = t.pos+n, false, live.TapSeamOverrun
		}
	}
	r.signal()
}

// tables changes the tables of the channel's stream from the next IDR picture on.
func (f *fakeTaps) tables(id int64, version byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channel(id).rec.version = version
}

// end ends the reception of the channel with reason.
func (f *fakeTaps) end(id int64, reason live.TapReason) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.channel(id)
	if c.rec == nil {
		return
	}
	c.rec.ended = reason
	close(c.rec.stop)
	c.rec.signal()
	c.rec = nil
}

func (f *fakeTaps) set(fn func(f *fakeTaps)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeTaps) counts() (tries, opens, open int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tries, f.opens, f.open
}

// sent returns what the provider sent on the reception of the channel that runs or ran last.
func (f *fakeTaps) sent(id int64) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.channel(id).last; r != nil {
		return append([]byte(nil), r.sent...)
	}
	return nil
}

func (f *fakeTaps) conns(id int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channel(id).conns
}

type fakeTap struct {
	f      *fakeTaps
	rec    *fakeRec
	from   int // nothing before this picture is read
	pos    int
	gen    uint64
	synced bool
	begun  bool
	seam   live.TapSeam
	tables []byte // handed out last
	closed chan struct{}
	shut   bool
	reads  int
}

func (t *fakeTap) Read(ctx context.Context, p []byte) (live.TapRun, error) {
	f := t.f
	for {
		f.mu.Lock()
		r := t.rec
		if t.shut {
			f.mu.Unlock()
			return live.TapRun{}, live.ErrTapClosed
		}
		if r.ended != "" {
			f.mu.Unlock()
			return live.TapRun{}, &live.TapEndError{Reason: r.ended}
		}
		if t.gen != r.gen {
			switch {
			case r.held != live.TapSeamNone:
				t.seam = r.held
			case t.synced && t.seam == live.TapSeamNone:
				t.seam = live.TapSeamGeneration
			}
			t.gen, t.synced = r.gen, false
		}
		skip := 0
		readable := len(r.pics) - 1 // the newest picture is never read (tapLag)
		if !t.synced {
			for i := max(t.from, t.pos); i < readable; i++ {
				if r.pics[i].gen == r.gen && r.pics[i].start >= 0 {
					t.pos, t.synced, skip = i, true, r.pics[i].start
					break
				}
			}
		}
		if t.synced && t.pos < readable {
			block := t.pos / fakeBlock * fakeBlock
			at := r.pics[t.pos].at
			if r.pics[block].gen == t.gen {
				at = r.pics[block].at
			}
			run := live.TapRun{Generation: t.gen, At: at}
			n := 0
			for t.pos < readable && r.pics[t.pos].gen == t.gen && (n == 0 || t.pos%fakeBlock != 0) {
				pic := r.pics[t.pos]
				data := pic.data[skip:]
				if n+len(data) > len(p) {
					break
				}
				if pic.start >= 0 {
					if tb := pic.data[:pic.start]; !sameTables(tb, t.tables) {
						if n > 0 {
							break // a run ends before a change of the tables
						}
						t.tables = append([]byte(nil), tb...)
						run.Tables = t.tables
					}
					run.Starts = append(run.Starts, live.TapStart{Offset: n + pic.start - skip, Kind: ts.RAPIDR, At: pic.at})
				}
				n += copy(p[n:], data)
				t.pos++
				skip = 0
			}
			if n > 0 {
				run.Data = p[:n]
				if t.begun {
					run.Seam = t.seam
				}
				t.seam, t.begun = live.TapSeamNone, true
				t.reads++
				f.mu.Unlock()
				return run, nil
			}
		}
		changed := r.changed
		f.mu.Unlock()
		select {
		case <-changed:
		case <-t.closed:
		case <-ctx.Done():
			return live.TapRun{}, ctx.Err()
		}
	}
}

// sameTables compares tables as live does, by their sections: the continuity counters of the
// packets do not count.
func sameTables(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if i%ts.PacketSize == 3 {
			if a[i]&0xF0 != b[i]&0xF0 {
				return false
			}
			continue
		}
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (t *fakeTap) Close() {
	f := t.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.shut {
		return
	}
	t.shut = true
	close(t.closed)
	f.open--
	r := t.rec
	r.taps--
	if r.taps == 0 && r.ended == "" && !r.gone {
		r.gone = true // the reception ends without a tap
		close(r.stop)
		for _, c := range f.chans {
			if c.rec == r {
				c.rec = nil
			}
		}
	}
}

func (t *fakeTap) readCount() int {
	t.f.mu.Lock()
	defer t.f.mu.Unlock()
	return t.reads
}

// writerEnv is planEnv with the writer as the engine on the simulated provider.
type writerEnv struct {
	*planEnv
	taps *fakeTaps
	w    *Writer
	// trap is set as the trap of the writer of the next restart.
	trap func(string)
}

func newWriterEnv(t *testing.T, sandbox bool) *writerEnv {
	t.Helper()
	e := newPlanEnv(t, sandbox)
	taps := newFakeTaps()
	return &writerEnv{planEnv: e, taps: taps, w: newWriter(e.svc, taps)}
}

// start starts the planner with the writer; it stops at the end of the test.
func (e *writerEnv) start() {
	e.svc.startWith(e.w)
	e.t.Cleanup(e.svc.Stop)
}

// restart stops the server and starts a new one on the same database and folder after d, as a
// restart of the container does (K32-T-25).
func (e *writerEnv) restart(d time.Duration, between func()) {
	e.t.Helper()
	e.svc.Stop()
	time.Sleep(d)
	if between != nil {
		between()
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(e.db, log, WithBrowseRoots([]model.BrowseRoot{{ID: "c0", Path: e.media, Source: model.BrowseRootConfigured}}),
		WithServerFolders(filepath.Join(e.base, "config"), filepath.Join(e.base, "cache"), filepath.Join(e.base, "cache", "live-pause")))
	svc.space = e.svc.space
	svc.UseLive(e.live)
	e.svc = svc
	e.w = newWriter(svc, e.taps)
	e.w.trap = e.trap
	e.start()
}

// folder is the folder of a recording on disk.
func (e *writerEnv) folder(publicID string) string {
	e.t.Helper()
	r := e.row(publicID)
	if r.rel == "" {
		e.t.Fatalf("recording %s has no folder: %+v", publicID, r)
	}
	return filepath.Join(e.media, "tv", filepath.FromSlash(r.rel))
}

// entry is an index entry as the tests read it from the bytes.
type entry struct {
	offset  int64
	recv    time.Time
	time    time.Duration
	gap     time.Duration
	seam    bool
	changed bool
}

// files reads the file and the entries of the index of a recording.
func (e *writerEnv) files(publicID string) ([]byte, []entry) {
	e.t.Helper()
	dir := e.folder(publicID)
	data, err := os.ReadFile(filepath.Join(dir, recstore.FileName))
	if err != nil {
		e.t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, recstore.IndexName))
	if err != nil {
		e.t.Fatal(err)
	}
	if len(raw) < 16 || string(raw[:6]) != "SCTIDX" || (len(raw)-16)%32 != 0 {
		e.t.Fatalf("index of %d bytes", len(raw))
	}
	var out []entry
	for b := raw[16:]; len(b) > 0; b = b[32:] {
		out = append(out, entry{offset: int64(binary.BigEndian.Uint64(b)), recv: time.UnixMilli(int64(binary.BigEndian.Uint64(b[8:]))),
			time: time.Duration(binary.BigEndian.Uint32(b[16:])) * time.Millisecond,
			gap:  time.Duration(binary.BigEndian.Uint32(b[20:])) * time.Millisecond, seam: b[25]&1 != 0, changed: b[25]&2 != 0})
	}
	return data, out
}

// sinkFunc wraps the files of the runs: write runs before every write of the file.
type sinkFunc struct {
	sink
	write func() error
}

func (s sinkFunc) Write(p []byte) error {
	if err := s.write(); err != nil {
		return err
	}
	return s.sink.Write(p)
}

// gate makes the disk hang: while it is closed every write waits.
type gate struct {
	mu   sync.Mutex
	shut chan struct{} // nil: open
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shut == nil {
		g.shut = make(chan struct{})
	}
}

func (g *gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shut != nil {
		close(g.shut)
		g.shut = nil
	}
}

func (g *gate) wait() error {
	g.mu.Lock()
	c := g.shut
	g.mu.Unlock()
	if c != nil {
		<-c
	}
	return nil
}

var errDisk = errors.New("input/output error")
