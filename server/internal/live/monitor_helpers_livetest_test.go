//go:build livetest

package live

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// Helpers of the tests of the fallback sources, the monitoring and the checks against the
// simulator (prefix mon; stream_helpers_livetest_test.go stays as it is).

// monScale divides the timings of the fallback, the monitoring and the checks by f like
// scaledKnobs does for the stream management. The span of the rates stays at least a second: the
// distributor copies its per-track figures every 500 ms of arrival time.
func monScale(k *monKnobs, f float64) {
	d := func(v time.Duration) time.Duration { return time.Duration(float64(v) / f) }
	k.quarantine = slices.Clone(k.quarantine)
	for i := range k.quarantine {
		k.quarantine[i] = d(k.quarantine[i])
	}
	k.returnAfter, k.warnMissing, k.stallMissing = d(k.returnAfter), d(k.warnMissing), d(k.stallMissing)
	k.rateSpan = max(d(k.rateSpan), time.Second)
	k.lowWindow, k.ccWindow, k.stillWindow = d(k.lowWindow), d(k.ccWindow), d(k.stillWindow)
	k.outageAfter, k.outageEvery = d(k.outageAfter), d(k.outageEvery)
	k.checkPause, k.checkPlan = d(k.checkPause), d(k.checkPlan)
	// These tests check soon after the start; the waits after it and the gap of a source have tests
	// with a set clock (checks_test.go). The gap stays above 0: a channel that could not be checked
	// waits for it.
	k.checkStart, k.checkSourceGap = 0, k.checkPause
}

// monWith scales the knobs of the part by f, records its events in obs and lets fn set more.
func monWith(f float64, obs *monObs, fn func(*monKnobs)) envOpt {
	return func(o *Options) {
		monScale(&o.knobs.mon, f)
		o.knobs.mon.observe = obs.record
		if fn != nil {
			fn(&o.knobs.mon)
		}
	}
}

// monObs records the events of the part.
type monObs struct {
	mu     sync.Mutex
	events []monEv
}

type monEv struct {
	at         time.Time
	ch         int64
	kind, code string
}

func (o *monObs) record(ch int64, kind, code string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.events = append(o.events, monEv{time.Now(), ch, kind, code})
}

// first returns the first event of channel ch and kind (and code, unless empty).
func (o *monObs) first(ch int64, kind, code string) (monEv, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, e := range o.events {
		if e.ch == ch && e.kind == kind && (code == "" || e.code == code) {
			return e, true
		}
	}
	return monEv{}, false
}

// count counts the events of channel ch (0: every channel) and kind.
func (o *monObs) count(ch int64, kind string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, e := range o.events {
		if (ch == 0 || e.ch == ch) && e.kind == kind {
			n++
		}
	}
	return n
}

// wait waits for the first event of channel ch, kind and code.
func (o *monObs) wait(t *testing.T, d time.Duration, ch int64, kind, code string) monEv {
	t.Helper()
	var ev monEv
	eventually(t, d, "event "+kind+" "+code, func() bool {
		var ok bool
		ev, ok = o.first(ch, kind, code)
		return ok
	})
	return ev
}

// monStore is a monitorStore over fixed values.
type monStore struct {
	mu      sync.Mutex
	noAudio map[int64]bool
	favs    []int64
	all     []int64
	marks   checkMarks
}

func (f *monStore) trackFlags(_ context.Context, id int64) (bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.noAudio[id], false, nil
}

func (f *monStore) favorites(context.Context) ([]checkChannel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return checkChannels(f.favs), nil
}

func (f *monStore) channels(context.Context) ([]checkChannel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return checkChannels(f.all), nil
}

func (f *monStore) checks(context.Context) ([]checkMark, error)    { return f.marks.list(), nil }
func (f *monStore) saveCheck(_ context.Context, m checkMark) error { return f.marks.save(m) }
func (f *monStore) dropCheck(_ context.Context, channelID int64) error {
	return f.marks.drop(channelID)
}

// monAlerts records the outage reports.
type monAlerts struct {
	mu      sync.Mutex
	outages []monOutage
}

type monOutage struct {
	ch, src int64
	since   time.Time
}

func (a *monAlerts) Outage(_ context.Context, ch, src int64, since time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.outages = append(a.outages, monOutage{ch, src, since})
	return true
}
func (a *monAlerts) Deferred(context.Context, []DeferredReport) bool { return true }
func (a *monAlerts) DeferredAtStart(context.Context, int)            {}

func (a *monAlerts) list() []monOutage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.outages)
}

// monLoop is a synthetic loop with the bitrate of the picture (0: 1 Mbit/s), without sound when
// noAudio.
func monLoop(t *testing.T, name string, bitrate int, noAudio bool) *livetest.Loop {
	t.Helper()
	l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
		Bitrate: bitrate, NoAudio: noAudio}))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// monTwo adds channel id with two entries: rank 1 on simulator channel a (source sa), rank 2 on
// simulator channel b (source sb).
func (e *env) monTwo(id int64, a, b string, sa, sb int64) {
	e.t.Helper()
	e.channel(id, a, sa, burst, time.Second)
	if err := e.sim.AddChannel(livetest.Channel{Name: b, Loop: monLoop(e.t, b, 0, false), Burst: true}); err != nil {
		e.t.Fatal(err)
	}
	ea, eb := e.entry(id, a, sa, 1), e.entry(id, b, sb, 1)
	eb.Rank = 2
	e.res.setEntries(id, []Entry{ea, eb})
}

// monHLS gives channel id its entry as live HLS of the simulator channel name.
func (e *env) monHLS(id int64, name string, sourceID int64) {
	e.t.Helper()
	en := e.entry(id, name, sourceID, 1)
	u, err := url.Parse(e.sim.URL("/hls/" + name + "/index.m3u8"))
	if err != nil {
		e.t.Fatal(err)
	}
	en.Target.URL = u
	e.res.setEntries(id, []Entry{en})
}

// rank returns the rank of the entry the stream of the channel uses, 0 without a stream.
func (e *env) rank(id int64) int {
	e.svc.mu.Lock()
	defer e.svc.mu.Unlock()
	if st := e.svc.streams[id]; st != nil && !st.ending {
		return st.cur.Rank
	}
	return 0
}

// sections returns the sections of the distributor of the hold.
func sections(h *Hold) int64 { return h.Hub().Stats().Sections }

// monGaps reads the hub of h in the background and returns a function that stops and returns the
// longest pause between two reads after from.
func monGaps(t *testing.T, h *Hold) func(from time.Time) time.Duration {
	t.Helper()
	r, err := h.Hub().NewReader(hub.ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var mu sync.Mutex
	var at []time.Time
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64<<10)
		for {
			if _, err := r.Read(ctx, buf); err != nil {
				return
			}
			mu.Lock()
			at = append(at, time.Now())
			mu.Unlock()
		}
	}()
	return func(from time.Time) time.Duration {
		cancel()
		<-done
		r.Close()
		mu.Lock()
		defer mu.Unlock()
		var gap time.Duration
		prev := from
		for _, x := range at {
			if x.Before(from) {
				continue
			}
			gap = max(gap, x.Sub(prev))
			prev = x
		}
		return gap
	}
}

// lagMeter notes how late a 10 ms timer ran. It runs for the whole test binary, so the checks for
// leaked goroutines see it before and after.
type lagMeter struct {
	mu   sync.Mutex
	late []lagMark
}

type lagMark struct {
	at time.Time
	by time.Duration
}

var monLag = startLagMeter()

func startLagMeter() *lagMeter {
	m := &lagMeter{}
	go func() {
		const every = 10 * time.Millisecond
		for {
			due := time.Now().Add(every)
			time.Sleep(every)
			now := time.Now()
			if by := now.Sub(due); by > every {
				m.mu.Lock()
				m.late = append(m.late, lagMark{now, by})
				m.mu.Unlock()
			}
		}
	}()
	return m
}

// between sums how late the timer was from from to to.
func (m *lagMeter) between(from, to time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum time.Duration
	for _, x := range m.late {
		if x.at.After(from) && !x.at.Add(-x.by).After(to) {
			sum += x.by
		}
	}
	return sum
}
