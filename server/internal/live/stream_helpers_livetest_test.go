//go:build livetest

package live

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// The tests run the simulator and the knobs of the stream management speed times faster than
// real time ("mit eingestellter Uhr"): a ladder of 1, 2, 5, 10, 20 s takes 1/speed of that.

// scaledKnobs divides every timing of the stream management by f, except the bound of the wait
// for a closing stream (it is a bound, not a period).
func scaledKnobs(f float64) *knobs {
	k := defaultKnobs()
	d := func(v time.Duration) time.Duration { return time.Duration(float64(v) / f) }
	for i := range k.ladder {
		k.ladder[i] = d(k.ladder[i])
	}
	for i := range k.rejectRetries {
		k.rejectRetries[i] = d(k.rejectRetries[i])
	}
	for i := range k.accessRetry {
		k.accessRetry[i] = d(k.accessRetry[i])
	}
	for i := range k.resting {
		k.resting[i] = d(k.resting[i])
	}
	k.healthy, k.patternWindow, k.accessGap = d(k.healthy), d(k.patternWindow), d(k.accessGap)
	k.restingReset, k.sweep = d(k.restingReset), d(k.sweep)
	k.firstByte, k.stall = d(k.firstByte), d(k.stall)
	k.scale = f
	return &k
}

// env is one simulator with the stream management on top.
type env struct {
	t     *testing.T
	sim   *livetest.Sim
	res   *fakeRes
	svc   *Service
	speed float64
	logs  *logBuf

	runs     atomic.Int64 // receiver runs started
	mu       sync.Mutex
	open     map[int64]int // concurrent runs per channel
	peak     map[int64]int
	attempts map[int64][]time.Time
}

type envOpt func(*Options)

func newEnv(t *testing.T, speed float64, opts ...envOpt) *env {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{Speed: speed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	ap := netip.MustParseAddrPort(sim.Addr())
	remove, err := netguard.AllowTestTarget(ap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	e := &env{t: t, sim: sim, res: newFakeRes(), speed: speed, logs: &logBuf{},
		open: map[int64]int{}, peak: map[int64]int{}, attempts: map[int64][]time.Time{}}
	o := Options{Resolver: e.res, Logger: slog.New(slog.NewTextHandler(e.logs, nil)), knobs: scaledKnobs(speed)}
	o.newReceiver = func(c *ingest.Client, tg ingest.Target, io ingest.Options) (ingest.Receiver, error) {
		r, err := ingest.New(c, tg, io)
		if err != nil {
			return nil, err
		}
		return &countingReceiver{Receiver: r, e: e}, nil
	}
	for _, fn := range opts {
		fn(&o)
	}
	e.svc = New(o)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = e.svc.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return e
}

// countingReceiver counts the receiver runs per channel and their peak concurrency.
type countingReceiver struct {
	ingest.Receiver
	e *env
}

func (r *countingReceiver) Run(ctx context.Context, h *hub.Hub) error {
	id := channelOfHub(r.e.svc, h)
	r.e.runs.Add(1)
	r.e.mu.Lock()
	r.e.open[id]++
	r.e.peak[id] = max(r.e.peak[id], r.e.open[id])
	r.e.attempts[id] = append(r.e.attempts[id], time.Now())
	r.e.mu.Unlock()
	defer func() {
		r.e.mu.Lock()
		r.e.open[id]--
		r.e.mu.Unlock()
	}()
	return r.Receiver.Run(ctx, h)
}

func channelOfHub(s *Service, h *hub.Hub) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, st := range s.streams {
		if st.hub == h {
			return id
		}
	}
	return 0
}

func (e *env) attemptsOf(id int64) []time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.attempts[id])
}

// channel adds a simulator channel name as channel id with one entry on source.
func (e *env) channel(id int64, name string, sourceID int64, sc livetest.Channel, gop time.Duration) {
	e.t.Helper()
	sc.Name = name
	if sc.Loop == nil {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{GOP: gop, Duration: 4 * gop}))
		if err != nil {
			e.t.Fatal(err)
		}
		sc.Loop = l
	}
	if err := e.sim.AddChannel(sc); err != nil {
		e.t.Fatal(err)
	}
	e.res.mu.Lock()
	defer e.res.mu.Unlock()
	e.res.chans[id] = &fakeChan{ch: Channel{ID: id, Name: "Testsender " + name, Number: int(id), Visible: true},
		entries: []Entry{e.entry(id, name, sourceID, 1)}}
}

func (e *env) entry(id int64, name string, sourceID, rev int64) Entry {
	u, err := url.Parse(e.sim.URL("/ts/" + name))
	if err != nil {
		e.t.Fatal(err)
	}
	return Entry{StreamID: id*10 + sourceID, SourceID: sourceID, Rank: 1, SourceName: "Testquelle", Site: "http://" + e.sim.Addr(),
		RulesRev: rev, Target: ingest.Target{URL: u, Header: http.Header{"X-Rev": {itoa(rev)}}, Origins: []string{"http://" + e.sim.Addr()}}}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// acquire takes a hold and waits until the stream runs.
func (e *env) acquire(id int64, owner string) *Hold {
	e.t.Helper()
	h, err := e.svc.Acquire(e.t.Context(), id, owner)
	if err != nil {
		e.t.Fatalf("acquire %d: %v", id, err)
	}
	ctx, cancel := context.WithTimeout(e.t.Context(), 10*time.Second)
	defer cancel()
	if err := h.Wait(ctx); err != nil {
		e.t.Fatalf("wait %d: %v", id, err)
	}
	return h
}

// readSome reads from the hub of a hold until n bytes came.
func readSome(t *testing.T, h *Hold, n int) {
	t.Helper()
	r, err := h.Hub().NewReader(hub.ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	buf := make([]byte, 64<<10)
	got := 0
	for got < n {
		c, err := r.Read(ctx, buf)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got += len(c.Data)
	}
}

// eventually waits until cond holds, at most d.
func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("not within %v: %s", d, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// streams counts the streams in the registry.
func (e *env) streams() int {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	return len(e.svc.streams)
}

// rings returns the reserved ring bytes.
func (e *env) rings() int64 {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	_, r := e.svc.usageLocked()
	return r
}

func (e *env) state(id int64) string {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	if st := e.svc.streams[id]; st != nil {
		return st.state
	}
	return ""
}

// idle checks the end state after a case: no connection at the simulator, no stream, no ring.
func (e *env) idle(within time.Duration) {
	e.t.Helper()
	eventually(e.t, within, "simulator without connections", func() bool { return e.sim.TCP().Open == 0 })
	eventually(e.t, within, "no stream", func() bool { return e.streams() == 0 })
	if r := e.rings(); r != 0 {
		e.t.Fatalf("rings still reserved: %d", r)
	}
}

func codeOf(err error) string {
	var se *StreamError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// waitDone waits for the end of a hold and returns its code.
func waitHoldEnd(t *testing.T, h *Hold, d time.Duration) string {
	t.Helper()
	select {
	case <-h.Done():
		return codeOf(h.Err())
	case <-time.After(d):
		t.Fatalf("hold did not end within %v", d)
	}
	return ""
}

// leak takes the baseline of goroutines and open files and checks it later (± 5).
type leak struct {
	t          *testing.T
	goroutines int
	fds        int
}

func baseline(t *testing.T) leak {
	return leak{t: t, goroutines: runtime.NumGoroutine(), fds: openFiles()}
}

func (l leak) check() {
	l.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		g, f := runtime.NumGoroutine(), openFiles()
		if g <= l.goroutines+5 && f <= l.fds+5 {
			return
		}
		if time.Now().After(deadline) {
			l.t.Fatalf("leak: goroutines %d (baseline %d), open files %d (baseline %d)", g, l.goroutines, f, l.fds)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func openFiles() int {
	es, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0
	}
	return len(es)
}

// logBuf is a log sink for the tests.
type logBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
