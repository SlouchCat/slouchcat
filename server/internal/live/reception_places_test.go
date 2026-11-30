package live

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// A source that gives no further connection and frees a place only a while after its connection
// closed (pattern A, architecture 5.3, AK-L-335), under the set clock: the provider is rcpPlaces and
// the waits of 1 s and 2 s between the attempts end when the test moves the clock (rcpTimers).

// rcpPlaces is a provider that allows max connections in all and keeps a place taken for delay
// after its connection closed. foreign places are taken by somebody outside of Slouchcat.
type rcpPlaces struct {
	mu        sync.Mutex
	max       int
	foreign   int
	takeNext  int // so many places that become free go to somebody outside
	delay     time.Duration
	open      int
	releasing []time.Time
	tries     map[int64][]time.Time
	admitted  map[int64]int
}

func (p *rcpPlaces) take(ch int64, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tries[ch] = append(p.tries[ch], now)
	p.releasing = slices.DeleteFunc(p.releasing, func(t time.Time) bool {
		if now.Before(t) {
			return false
		}
		if p.takeNext > 0 {
			p.takeNext--
			p.foreign++
		}
		return true
	})
	if p.open+p.foreign+len(p.releasing) >= p.max {
		return false
	}
	p.open++
	p.admitted[ch]++
	return true
}

func (p *rcpPlaces) give(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open--
	p.releasing = append(p.releasing, now.Add(p.delay))
}

// triesOf returns the number of attempts of the channel.
func (p *rcpPlaces) triesOf(ch int64) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.tries[ch])
}

// rcpTimers are the waits between the attempts, due by the set clock.
type rcpTimers struct {
	mu  sync.Mutex
	e   *rcpEnv
	due []rcpTimer
}

type rcpTimer struct {
	at time.Time
	c  chan time.Time
}

func (w *rcpTimers) after(d time.Duration) <-chan time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := rcpTimer{at: w.e.now().Add(d), c: make(chan time.Time, 1)}
	w.due = append(w.due, t)
	return t.c
}

// advance moves the clock on by d and ends the waits that are due then.
func (w *rcpTimers) advance(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.e.clock.Add(int64(d))
	now := w.e.now()
	w.due = slices.DeleteFunc(w.due, func(t rcpTimer) bool {
		if now.Before(t.at) {
			return false
		}
		t.c <- now
		return true
	})
}

// placesEnv is a reception on channels 1 to n that share source 1, a provider with max places
// that frees a place 3 s after its connection closed; the channels permanent are permanent and run,
// started in that order.
func placesEnv(t *testing.T, n, max int, permanent ...int64) (*rcpEnv, *rcpPlaces, *rcpTimers) {
	t.Helper()
	e := rcpNew(t, n, 8)
	e.res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 512 })
	p := &rcpPlaces{max: max, delay: 3 * time.Second, tries: map[int64][]time.Time{}, admitted: map[int64]int{}}
	w := &rcpTimers{e: e}
	e.places.Store(p)
	e.s.k.after = w.after
	e.s.k.rejectRetries = []time.Duration{time.Second, 2 * time.Second}
	for i := int64(1); i <= int64(n); i++ {
		e.res.chans[i].entries[0].SourceID = 1
	}
	for _, id := range permanent {
		e.store.strategy(id, StrategyPermanent, 0)
		e.s.Reconcile(nil)
		e.tick(time.Second)
		e.settle()
	}
	e.clock.Add(int64(time.Hour)) // what was before is no recent connection
	return e, p, w
}

// tune starts a viewer on the channel without waiting for the picture.
func (e *rcpEnv) tune(id int64, owner string) *Hold {
	e.t.Helper()
	h, err := e.s.Acquire(e.t.Context(), id, owner)
	if err != nil {
		e.t.Fatal(err)
	}
	return h
}

// waits waits until n attempts are between two tries.
func (w *rcpTimers) waits(t *testing.T, n int) {
	t.Helper()
	rcpEventually(t, "attempts wait for their next try", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return len(w.due) == n
	})
}

func (e *rcpEnv) deferred() []int64 {
	var out []int64
	for _, d := range e.s.Deferrals() {
		out = append(out, d.ChannelID)
	}
	slices.Sort(out)
	return out
}

// connected waits until the holds run.
func (e *rcpEnv) connected(hs ...*Hold) {
	e.t.Helper()
	for _, h := range hs {
		rcpEventually(e.t, "the viewer connects", func() bool { return h.Err() != nil || h.st.isReady() })
		if h.Err() != nil {
			e.t.Fatalf("the viewer of channel %d was refused: %v", h.ChannelID(), h.Err())
		}
	}
}

func (e *rcpEnv) wantDeferred(when string, want ...int64) {
	e.t.Helper()
	if got := e.deferred(); !slices.Equal(got, want) {
		e.t.Fatalf("%s: deferred %v, want %v", when, got, want)
	}
}

// TestPlacesLateRelease (second review of stage 3, finding 1; E-28-30 (a), AK-L-334 (b), AK-L-335):
// the source frees a place only 3 s after its connection closed. A place that becomes free is enough,
// so no durable channel gives way on top of it, and the viewer connects with his third attempt.
func TestPlacesLateRelease(t *testing.T) {
	for name, c := range map[string]struct {
		permanent []int64
		check     bool
		switched  bool
		want      []int64
	}{
		"two durable channels: only the one started last": {permanent: []int64{1, 2}, want: []int64{2}},
		"a check and a durable channel: only the check":   {check: true},
		"after a switch: the viewer's own old place":      {permanent: []int64{1}, switched: true},
	} {
		t.Run(name, func(t *testing.T) {
			e, p, w := placesEnv(t, 5, 2, c.permanent...)
			if c.check {
				// The check first: none starts beside a stream of its source (N8), a durable
				// channel starts beside a check.
				if _, err := e.s.acquireKind(t.Context(), 3, holdCheck, checkOwner); err != nil {
					t.Fatal(err)
				}
				e.settle()
				e.store.strategy(1, StrategyPermanent, 0)
				e.s.Reconcile(nil)
				e.tick(time.Second)
				e.settle()
				if e.running()[1] == nil {
					t.Fatal("the durable channel does not run beside the check")
				}
				e.clock.Add(int64(time.Hour))
			}
			if c.switched {
				old := e.tune(3, "s1")
				e.connected(old)
				old.Release(EndOther)
				e.gone(3)
			}
			h := e.tune(4, "s1")
			w.waits(t, 1)
			e.wantDeferred("after the first refusal", c.want...)
			w.advance(time.Second)
			rcpEventually(t, "the second attempt", func() bool { return p.triesOf(4) == 2 })
			w.waits(t, 1)
			e.wantDeferred("after the second refusal", c.want...)
			w.advance(2 * time.Second)
			e.connected(h)
			if n := p.triesOf(4); n != 3 {
				t.Fatalf("%d attempts, want 3", n)
			}
			e.wantDeferred("with the viewer connected", c.want...)
			for _, d := range e.s.Deferrals() {
				if d.Cause != DeferSourceRejected {
					t.Fatalf("deferral %+v, want the source as cause (04 5.3)", d)
				}
			}
			e.s.mu.Lock()
			checks := e.s.sourceLocked(1).accessChecks
			e.s.mu.Unlock()
			if checks != 0 {
				t.Fatal("«Zugang prüfen» after a rejection of pattern A")
			}
		})
	}
}

// TestPlacesForeignUse (finding 1): the place the viewer waits for goes to somebody outside of
// Slouchcat. All three attempts fail, he gets «Quelle lehnt eine weitere Verbindung ab», and only
// then one durable channel gives way, so that his next attempt gets a connection.
func TestPlacesForeignUse(t *testing.T) {
	e, p, w := placesEnv(t, 6, 3, 1, 2)
	old := e.tune(3, "s1")
	e.connected(old)
	p.mu.Lock()
	p.takeNext = 1
	p.mu.Unlock()
	old.Release(EndOther)
	e.gone(3)
	h := e.tune(4, "s1")
	for i, d := range []time.Duration{time.Second, 2 * time.Second} {
		w.waits(t, 1)
		e.wantDeferred("while the viewer waits for the place")
		w.advance(d)
		rcpEventually(t, "the next attempt", func() bool { return p.triesOf(4) == i+2 })
	}
	rcpEventually(t, "the viewer is refused", func() bool { return h.Err() != nil })
	if code := codeOfErr(h.Err()); code != CodeRejected {
		t.Fatalf("code %q, want %q", code, CodeRejected)
	}
	e.wantDeferred("after three attempts", 2)
	e.gone(4)
	h = e.tune(5, "s1")
	w.waits(t, 1)
	w.advance(time.Second)
	rcpEventually(t, "the second attempt", func() bool { return p.triesOf(5) == 2 })
	w.waits(t, 1)
	w.advance(2 * time.Second)
	e.connected(h)
	e.wantDeferred("after the next attempt", 2)
}

// TestPlacesTwoViewers (finding 1): a place that becomes free counts for one viewer only. Two
// viewers at once need two places: two durable channels give way, one each; with one durable channel
// the second viewer is refused after three attempts. A place whose connection another stream took
// since counts for nobody.
func TestPlacesTwoViewers(t *testing.T) {
	for name, c := range map[string]struct {
		permanent []int64
		busy      bool
		refused   int
	}{
		"two durable channels": {permanent: []int64{1, 2}},
		"one durable channel":  {permanent: []int64{1}, busy: true, refused: 1},
	} {
		t.Run(name, func(t *testing.T) {
			e, p, w := placesEnv(t, 6, 2, c.permanent...)
			if c.busy {
				e.connected(e.tune(3, "s0"))
			}
			a, b := e.tune(4, "s1"), e.tune(5, "s2")
			w.waits(t, 2)
			e.wantDeferred("after the first refusals", c.permanent...)
			w.advance(time.Second)
			rcpEventually(t, "the second attempts", func() bool { return p.triesOf(4) == 2 && p.triesOf(5) == 2 })
			w.waits(t, 2)
			w.advance(2 * time.Second)
			refused := 0
			for _, h := range []*Hold{a, b} {
				rcpEventually(t, "connected or refused", func() bool { return h.Err() != nil || h.st.isReady() })
				if h.Err() != nil {
					refused++
				}
			}
			if refused != c.refused {
				t.Fatalf("%d viewers refused, want %d", refused, c.refused)
			}
			e.wantDeferred("at the end", c.permanent...)
		})
	}

	t.Run("a place taken since", func(t *testing.T) {
		e, p, w := placesEnv(t, 6, 2, 1)
		p.mu.Lock()
		p.delay = 0
		p.mu.Unlock()
		old := e.tune(3, "s1")
		e.connected(old)
		old.Release(EndOther)
		e.gone(3)
		e.connected(e.tune(4, "s1")) // took the place of channel 3
		h := e.tune(5, "s2")
		w.waits(t, 1)
		e.wantDeferred("the place of channel 3 is taken", 1)
		w.advance(time.Second)
		e.connected(h)
	})
}

// TestPlacesViewerLeaves (finding 1): a viewer who leaves while he waits makes no durable channel
// give way afterwards, and the place he waited for counts for the next viewer.
func TestPlacesViewerLeaves(t *testing.T) {
	e, p, w := placesEnv(t, 6, 2, 1)
	old := e.tune(3, "s1")
	e.connected(old)
	old.Release(EndOther)
	e.gone(3)
	h := e.tune(4, "s1")
	w.waits(t, 1)
	h.Release(EndOther)
	e.gone(4)
	e.wantDeferred("after the viewer left")
	w.advance(time.Second)
	h = e.tune(5, "s1")
	rcpEventually(t, "the first attempt", func() bool { return p.triesOf(5) == 1 })
	w.waits(t, 1)
	e.wantDeferred("the next viewer waits for the same place")
	w.advance(time.Second)
	rcpEventually(t, "the second attempt", func() bool { return p.triesOf(5) == 2 })
	w.waits(t, 1)
	w.advance(2 * time.Second)
	e.connected(h)
	e.wantDeferred("with the next viewer connected")
}

// TestPlacesNoTryWhileWatched (H1, AK-L-337): while a viewer has the only connection of a source, the
// permanent channel that gave it up makes no attempt there, for hours and with room on the server. It
// is back 60 s after the viewer left, not before.
func TestPlacesNoTryWhileWatched(t *testing.T) {
	e, p, w := placesEnv(t, 2, 1, 1)
	p.mu.Lock()
	p.delay = 0
	p.mu.Unlock()
	h := e.tune(2, "s1")
	w.waits(t, 1)
	w.advance(time.Second)
	e.connected(h)
	e.wantDeferred("with the viewer connected", 1)
	before := p.triesOf(1)
	for end := e.now().Add(3 * time.Hour); e.now().Before(end); {
		e.tick(10 * time.Second)
	}
	if n := p.triesOf(1) - before; n != 0 || h.Err() != nil {
		t.Fatalf("%d attempts while the viewer watches, viewer %v", n, h.Err())
	}
	h.Release(EndOther)
	e.gone(2)
	e.ticks(60)
	if n := p.triesOf(1) - before; n != 0 {
		t.Fatalf("%d attempts within 60 s after the viewer left", n)
	}
	e.ticks(2)
	rcpEventually(t, "the permanent channel is back", func() bool { return len(e.deferred()) == 0 && e.running()[1] != nil })
}

// TestPlacesTakenByAnother (third review of stage 3, N1): the place a waiting viewer counts on goes
// to another viewer of the same source, who connects at once. The waiting viewer no longer counts on
// it: at his next refusal a durable channel gives way, and his third attempt connects.
func TestPlacesTakenByAnother(t *testing.T) {
	e, p, w := placesEnv(t, 6, 2, 1)
	old := e.tune(3, "s1")
	e.connected(old)
	old.Release(EndOther)
	e.gone(3)
	h := e.tune(4, "s1")
	w.waits(t, 1)
	e.wantDeferred("while the viewer waits for the place of channel 3")
	// The place of channel 3 is free at the provider; another viewer takes it before the next try.
	e.clock.Add(int64(3 * time.Second))
	p.mu.Lock()
	p.delay = 0
	p.mu.Unlock()
	e.connected(e.tune(5, "s2"))
	w.advance(0)
	rcpEventually(t, "the second attempt", func() bool { return p.triesOf(4) == 2 })
	w.waits(t, 1)
	e.wantDeferred("after the second refusal", 1)
	w.advance(2 * time.Second)
	e.connected(h)
	if n := p.triesOf(4); n != 3 {
		t.Fatalf("%d attempts, want 3", n)
	}
}
