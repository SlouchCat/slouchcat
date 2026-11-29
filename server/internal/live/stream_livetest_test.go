//go:build livetest

package live

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

const speed = 20

// burst starts a simulator channel at its last keyframe, so a stream runs at once.
var burst = livetest.Channel{Burst: true}

// TestOneIngestPerChannel: twenty concurrent tunes of one channel give one receiver and twenty
// holds (T-2, 04 5.3 «Gleichzeitige Anfragen»); before the first hold there is no connection
// (AK-L-063).
func TestOneIngestPerChannel(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	time.Sleep(50 * time.Millisecond)
	if n := e.sim.TCP().Accepted; n != 0 {
		t.Fatalf("connections before the first hold: %d", n)
	}
	var wg sync.WaitGroup
	holds := make([]*Hold, 20)
	for i := range holds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := e.svc.Acquire(t.Context(), 1, "s"+itoa(int64(i)))
			if err != nil {
				t.Error(err)
				return
			}
			holds[i] = h
		}()
	}
	wg.Wait()
	for _, h := range holds {
		if h == nil {
			t.FailNow()
		}
		if err := h.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.sim.ChannelStats("a").Requests; got != 1 {
		t.Fatalf("requests at the simulator: %d, want 1", got)
	}
	if v := e.svc.ChannelViewers(1); v != 20 {
		t.Fatalf("viewers %d", v)
	}
	ins, _ := e.svc.Ingests(t.Context(), model.LiveIngestQuery{})
	if len(ins) != 1 || ins[0].Viewers != 20 || len(ins[0].Reasons) != 1 || ins[0].Reasons[0] != ReasonViewer ||
		ins[0].State != StateRunning {
		t.Fatalf("ingests %+v", ins)
	}
	for _, h := range holds {
		h.Release(EndOther)
	}
	e.idle(2 * time.Second)
}

// TestJoinLeaveRace is AK-L-064: 1000 rounds of starting, joining and leaving one channel at the
// same time with random delays; never two receivers for the channel at once, every joined viewer
// gets data, a join to an ending stream waits and starts it anew. Run it with -race.
func TestJoinLeaveRace(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	lk := baseline(t)
	rounds := 1000
	if testing.Short() {
		rounds = 100
	}
	for round := range rounds {
		var wg sync.WaitGroup
		for j := range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Duration(rand.IntN(3000)) * time.Microsecond)
				h, err := e.svc.Acquire(t.Context(), 1, "r"+itoa(int64(round*3+j)))
				if err != nil {
					t.Errorf("round %d: %v", round, err)
					return
				}
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if err := h.Wait(ctx); err != nil {
					t.Errorf("round %d: lost join: %v", round, err)
					return
				}
				r, err := h.Hub().NewReader(hub.ReaderOptions{})
				if err != nil {
					t.Errorf("reader: %v", err)
					return
				}
				buf := make([]byte, 64<<10)
				if c, err := r.Read(ctx, buf); err != nil || len(c.Data) == 0 {
					t.Errorf("round %d: no data: %v", round, err)
				}
				r.Close()
				time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
				h.Release(EndOther)
			}()
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
	}
	e.mu.Lock()
	peak := e.peak[1]
	e.mu.Unlock()
	if peak > 1 {
		t.Fatalf("two receivers for one channel at once (peak %d)", peak)
	}
	if acc := e.sim.TCP().Accepted; int64(acc) != e.runs.Load() {
		t.Fatalf("connections %d, receiver runs %d", acc, e.runs.Load())
	}
	e.idle(3 * time.Second)
	lk.check()
}

// TestRelease is AK-L-006 (a, b, c, f) and AK-L-315: switching and every end by the server close
// the stream at once; a viewer who leaves on his own leaves it in grace for grace_seconds; a new
// viewer in grace keeps it; at most one stream in grace per session; a break of the source in
// grace ends it at once without a reconnect; a hold released while connecting ends it at once.
func TestRelease(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	e.channel(2, "b", 2, burst, time.Second)
	e.channel(3, "c", 3, livetest.Channel{}, time.Second)
	if err := e.sim.SetFault("c", livetest.Fault{Timeout: true}); err != nil {
		t.Fatal(err)
	}
	lk := baseline(t)
	grace := e.svc.graceTime()

	t.Run("switch", func(t *testing.T) {
		h := e.acquire(1, "s1")
		start := time.Now()
		h.Release(EndOther)
		e.idle(time.Second)
		if d := time.Since(start); d > time.Second {
			t.Fatalf("closed after %v", d)
		}
	})
	t.Run("viewer_grace", func(t *testing.T) {
		h := e.acquire(1, "s1")
		h.Release(EndByViewer)
		start := time.Now()
		if s := e.state(1); s != StateGrace {
			t.Fatalf("state %q, want grace", s)
		}
		eventually(t, grace+time.Second, "grace over", func() bool { return e.streams() == 0 })
		if d := time.Since(start); d < grace-2*time.Second/speed || d > grace+2*time.Second/speed+200*time.Millisecond {
			t.Fatalf("grace lasted %v, want %v ± 2 s (scaled)", d, grace)
		}
		e.idle(time.Second)
	})
	t.Run("grace_new_viewer", func(t *testing.T) {
		h := e.acquire(1, "s1")
		req := e.sim.ChannelStats("a").Requests
		h.Release(EndByViewer)
		h2 := e.acquire(1, "s2")
		time.Sleep(grace + 200*time.Millisecond)
		if e.state(1) != StateRunning || e.sim.ChannelStats("a").Requests != req {
			t.Fatalf("grace with a new viewer: state %q, requests %d → %d", e.state(1), req, e.sim.ChannelStats("a").Requests)
		}
		h2.Release(EndOther)
		e.idle(time.Second)
	})
	t.Run("one_grace_per_session", func(t *testing.T) {
		h1 := e.acquire(1, "s1")
		h1.Release(EndByViewer)
		h2 := e.acquire(2, "s1")
		h2.Release(EndByViewer)
		eventually(t, time.Second, "first grace stream ends", func() bool { return e.state(1) == "" })
		if e.state(2) != StateGrace {
			t.Fatalf("second stream %q, want grace", e.state(2))
		}
		e.idle(grace + time.Second)
	})
	t.Run("break_in_grace", func(t *testing.T) {
		h := e.acquire(1, "s1")
		h.Release(EndByViewer)
		req := e.sim.ChannelStats("a").Requests
		e.sim.Drop("a")
		e.idle(time.Second)
		time.Sleep(200 * time.Millisecond)
		if got := e.sim.ChannelStats("a").Requests; got != req {
			t.Fatalf("reconnected in grace: %d → %d", req, got)
		}
	})
	t.Run("abort_connecting", func(t *testing.T) {
		h, err := e.svc.Acquire(t.Context(), 3, "s1")
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, time.Second, "connecting", func() bool { return e.sim.ChannelStats("c").Open == 1 })
		h.Release(EndByViewer)
		e.idle(time.Second)
	})
	lk.check()
}

// TestCaps is AK-L-067: the receivers (max_ingests) and the sessions (max_sessions) are capped;
// a new request is refused with the capacity error while those with a viewer run on; a stream in
// grace gives way.
func TestCaps(t *testing.T) {
	e := newEnv(t, speed)
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests, c.MaxSessions = 2, 2 })
	for i, n := range []string{"a", "b", "c"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	h1 := e.acquire(1, "s1")
	h2 := e.acquire(2, "s2")
	_, err := e.svc.Acquire(t.Context(), 3, "s3")
	var ce *model.LiveCapacityError
	if !errors.As(err, &ce) || ce.Limit != 2 || !errors.Is(err, model.ErrLiveCapacity) {
		t.Fatalf("third receiver: %v", err)
	}
	if h1.Err() != nil || h2.Err() != nil {
		t.Fatal("a running viewer was ended")
	}
	h2.Release(EndByViewer) // grace: does not count as taken
	h3 := e.acquire(3, "s3")
	if e.state(2) != StateGrace {
		t.Fatalf("grace stream %q", e.state(2))
	}
	// The byte budget: 64 MiB, rings at most 48 MiB, three default rings of 15.45 MB fit. A
	// fourth needs room: the stream in grace gives way, then the next one is refused.
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests, c.EffectiveRingBudgetMB = 8, 64 })
	e.channel(4, "d", 4, burst, time.Second)
	e.channel(5, "e", 5, burst, time.Second)
	h4 := e.acquire(4, "s4")
	eventually(t, time.Second, "grace stream gave way", func() bool { return e.state(2) == "" })
	if _, err := e.svc.Acquire(t.Context(), 5, "s5"); !errors.As(err, &ce) || ce.Limit != 0 {
		t.Fatalf("over the byte budget: %v", err)
	}
	if h1.Err() != nil || h3.Err() != nil || h4.Err() != nil {
		t.Fatal("a running viewer was ended")
	}
	h4.Release(EndOther)
	r1, err := e.svc.AdmitSession(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	r2, err := e.svc.AdmitSession(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AdmitSession(t.Context()); !errors.As(err, &ce) || ce.Limit != 2 {
		t.Fatalf("third session: %v", err)
	}
	r1()
	r1()
	r3, err := e.svc.AdmitSession(t.Context())
	if err != nil {
		t.Fatalf("after a release: %v", err)
	}
	r2()
	r3()
	h1.Release(EndOther)
	h3.Release(EndOther)
	e.idle(2 * time.Second)
}

// TestShutdown is AK-L-274 and the stage-1a part of AK-L-026 (a): the shutdown ends every stream
// within 3 s, no connection stays at the simulator, new holds are refused.
func TestShutdown(t *testing.T) {
	e := newEnv(t, speed)
	lk := baseline(t)
	for i, n := range []string{"a", "b", "c"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	var holds []*Hold
	for i := range 3 {
		holds = append(holds, e.acquire(int64(i+1), "s"+itoa(int64(i))))
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := e.svc.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("shutdown took %v", d)
	}
	for _, h := range holds {
		if c := waitHoldEnd(t, h, time.Second); c != CodeShutdown {
			t.Fatalf("hold ended with %q", c)
		}
	}
	e.idle(time.Second)
	if _, err := e.svc.Acquire(t.Context(), 1, "late"); !errors.Is(err, ErrShuttingDown) {
		t.Fatalf("acquire after shutdown: %v", err)
	}
	if _, err := e.svc.AdmitSession(t.Context()); !errors.Is(err, ErrShuttingDown) {
		t.Fatalf("session after shutdown: %v", err)
	}
	lk.check()
}

// TestManyStartsNoLeak: after 300 starts and stops the goroutines and open files are back at the
// baseline (± 5), no ring is reserved and no connection is open.
func TestManyStartsNoLeak(t *testing.T) {
	e := newEnv(t, speed)
	for i, n := range []string{"a", "b", "c"} {
		e.channel(int64(i+1), n, int64(i+1), burst, time.Second)
	}
	lk := baseline(t)
	for i := range 300 {
		h := e.acquire(int64(i%3+1), "s")
		h.Release(EndOther)
	}
	e.idle(3 * time.Second)
	lk.check()
}

// TestPanicCaught: a programming error below a stream ends that stream with
// «liefert ungültige Daten» and is logged with its stack; the other streams and the service run
// on (04 9, security 6.4).
func TestPanicCaught(t *testing.T) {
	e := newEnv(t, speed, func(o *Options) {
		next := o.newReceiver
		o.newReceiver = func(c *ingest.Client, tg ingest.Target, io ingest.Options) (ingest.Receiver, error) {
			if tg.URL != nil && strings.HasSuffix(tg.URL.Path, "/boom") {
				return panicReceiver{}, nil
			}
			return next(c, tg, io)
		}
	})
	e.channel(1, "a", 1, burst, time.Second)
	e.channel(2, "boom", 2, burst, time.Second)
	h1 := e.acquire(1, "s1")
	h2, err := e.svc.Acquire(t.Context(), 2, "s2")
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h2, 2*time.Second); c != CodeInvalidData {
		t.Fatalf("code %q", c)
	}
	if !strings.Contains(e.logs.String(), "live stream failed") || !strings.Contains(e.logs.String(), "panic") {
		t.Fatalf("no log with stack: %s", e.logs.String())
	}
	readSome(t, h1, 100_000)
	h3, err := e.svc.Acquire(t.Context(), 2, "s3") // the service still starts streams
	if err != nil {
		t.Fatal(err)
	}
	if c := waitHoldEnd(t, h3, 2*time.Second); c != CodeInvalidData {
		t.Fatalf("code %q", c)
	}
	h1.Release(EndOther)
	e.idle(2 * time.Second)
}

type panicReceiver struct{}

func (panicReceiver) Run(context.Context, *hub.Hub) error { panic("test: receiver fails") }
func (panicReceiver) Site() string                        { return "" }
