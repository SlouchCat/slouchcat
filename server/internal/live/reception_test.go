package live

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The tests of the reception core run «mit eingestellter Uhr»: the clock of the service is a
// variable, and the test drives the reception clock tick by tick (rcpEnv.tick). The receivers
// connect nowhere: rcpReceiver reports «läuft» at once (or refuses, or waits), so the tests see the
// decisions of the reception and of the admission without a source.

// rcpStore is a receptionStore over fixed values.
type rcpStore struct {
	mu   sync.Mutex
	p    receptionPlan
	use  []channelUse
	favs []int64
}

func (f *rcpStore) plan(context.Context) (receptionPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.p
	p.Channels = slices.Clone(f.p.Channels)
	return p, nil
}

func (f *rcpStore) useDays(context.Context, time.Time, time.Time, time.Duration) ([]channelUse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.use), nil
}

func (f *rcpStore) watchingFavorites(context.Context) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.favs), nil
}

// set changes the plan.
func (f *rcpStore) set(fn func(p *receptionPlan)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.p)
}

// strategy gives channel id the strategy in force (StrategyOnDemand: off the plan).
func (f *rcpStore) strategy(id int64, st Strategy, schedule int64) {
	f.set(func(p *receptionPlan) {
		p.Channels = slices.DeleteFunc(p.Channels, func(c planChannel) bool { return c.ID == id })
		if st != StrategyOnDemand {
			p.Channels = append(p.Channels, planChannel{ID: id, Number: id, Strategy: st, ScheduleID: schedule,
				Switched: true, FirstSource: id})
			slices.SortFunc(p.Channels, func(a, b planChannel) int { return int(a.Number - b.Number) })
		}
	})
}

// rcpReceiver is a receiver that connects nowhere. Mode per channel: "" reports «läuft» at once,
// "wait" reports it when the test releases the channel, "reject" refuses the connection.
type rcpReceiver struct {
	e  *rcpEnv
	id int64
	o  ingest.Options
}

func (r rcpReceiver) Site() string { return "" }

func (r rcpReceiver) Run(ctx context.Context, _ *hub.Hub) error {
	r.e.connects.Add(1)
	switch r.e.mode(r.id) {
	case "reject":
		return &ingest.Error{Code: ingest.CodeClosedEarly}
	case "refuse":
		return &ingest.Error{Code: ingest.CodeAuthRejected}
	case "wait":
		r.o.Events.Connect()
		select {
		case <-r.e.release(r.id):
		case <-ctx.Done():
			return &ingest.Error{Code: ingest.CodeStopped}
		}
	default:
		r.o.Events.Connect()
	}
	r.o.Events.FirstByte()
	r.o.Events.Running()
	<-ctx.Done()
	return &ingest.Error{Code: ingest.CodeStopped}
}

// rcpEnv is a service with the reception on a fake store and a set clock.
type rcpEnv struct {
	t        *testing.T
	s        *Service
	res      *fakeRes
	store    *rcpStore
	alerts   *rcpAlerts
	clock    atomic.Int64 // unix nanoseconds
	connects atomic.Int64

	mu    sync.Mutex
	modes map[int64]string
	rel   map[int64]chan struct{}
}

func (e *rcpEnv) mode(id int64) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.modes[id]
}

func (e *rcpEnv) setMode(id int64, m string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.modes[id] = m
}

func (e *rcpEnv) release(id int64) chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rel[id] == nil {
		e.rel[id] = make(chan struct{})
	}
	return e.rel[id]
}

// rcpAlerts records the reports.
type rcpAlerts struct {
	mu       sync.Mutex
	refuse   int // so many reports are not taken
	deferred []int64
	bundles  int // the calls of Deferred that were taken
	outages  []int64
	atStart  []int
}

func (a *rcpAlerts) taken() bool {
	if a.refuse > 0 {
		a.refuse--
		return false
	}
	return true
}

func (a *rcpAlerts) Outage(_ context.Context, ch, _ int64, _ time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.taken() {
		return false
	}
	a.outages = append(a.outages, ch)
	return true
}

func (a *rcpAlerts) Deferred(_ context.Context, reports []DeferredReport) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.taken() {
		return false
	}
	a.bundles++
	for _, r := range reports {
		a.deferred = append(a.deferred, r.ChannelID)
	}
	return true
}

func (a *rcpAlerts) DeferredAtStart(_ context.Context, n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.atStart = append(a.atStart, n)
}

// rcpStart is Monday 30 November 2026, 12:00 UTC.
var rcpStart = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// rcpNew returns a reception on channels 1 to n, channel i on source i with the switch on, at most
// maxIngests receivers.
func rcpNew(t *testing.T, n, maxIngests int) *rcpEnv {
	t.Helper()
	e := &rcpEnv{t: t, res: newFakeRes(), store: &rcpStore{p: receptionPlan{PreloadGlobal: true, AutomaticKeep: 3,
		AutomaticFavorites: true, Schedules: map[int64]Schedule{}}}, alerts: &rcpAlerts{},
		modes: map[int64]string{}, rel: map[int64]chan struct{}{}}
	e.clock.Store(rcpStart.UnixNano())
	for i := 1; i <= n; i++ {
		e.res.chans[int64(i)] = &fakeChan{ch: Channel{ID: int64(i), Name: "Testsender", Number: i, Visible: true},
			entries: []Entry{{StreamID: int64(i), SourceID: int64(i), Rank: 1, RulesRev: 1, Site: "http://a.invalid:80",
				PreloadEnabled: true, Target: ingest.Target{URL: &url.URL{Scheme: "http", Host: "a.invalid",
					Path: "/" + strconv.Itoa(i)}}}}}
	}
	// 96 MiB: four rings of the default bitrate fit into the three quarters, five do not.
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests, c.EffectiveRingBudgetMB = maxIngests, 96 })
	k := defaultKnobs()
	k.ladder = []time.Duration{time.Millisecond, time.Millisecond}
	k.rejectRetries = []time.Duration{time.Millisecond}
	k.endWait = 200 * time.Millisecond
	e.s = New(Options{Resolver: e.res, Logger: slog.New(slog.DiscardHandler), Alerts: e.alerts, reception: e.store,
		knobs: &k, Now: func() time.Time { return time.Unix(0, e.clock.Load()).UTC() },
		newReceiver: func(_ *ingest.Client, tg ingest.Target, o ingest.Options) (ingest.Receiver, error) {
			id, _ := strconv.ParseInt(strings.TrimPrefix(tg.URL.Path, "/"), 10, 64)
			return rcpReceiver{e: e, id: id, o: o}, nil
		}})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = e.s.Shutdown(ctx)
	})
	return e
}

func (e *rcpEnv) now() time.Time { return time.Unix(0, e.clock.Load()).UTC() }

// at sets the clock.
func (e *rcpEnv) at(t time.Time) { e.clock.Store(t.UnixNano()) }

// tick moves the clock on by d and runs one tick of the reception clock.
func (e *rcpEnv) tick(d time.Duration) {
	e.clock.Add(int64(d))
	e.s.clockTick(e.t.Context(), e.now())
}

// ticks runs n ticks a second apart.
func (e *rcpEnv) ticks(n int) {
	for range n {
		e.tick(time.Second)
	}
}

// running returns the channels with a stream that runs, and their reasons.
func (e *rcpEnv) running() map[int64][]string {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	out := map[int64][]string{}
	for id, st := range e.s.streams {
		if !st.ending {
			out[id] = st.reasonsLocked()
		}
	}
	return out
}

// settle waits until every stream that is not ending runs (the receivers report it at once).
func (e *rcpEnv) settle() {
	e.t.Helper()
	rcpEventually(e.t, "streams run", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		for _, st := range e.s.streams {
			if st.ending || e.modes[st.channelID] == "wait" || e.modes[st.channelID] == "reject" {
				continue
			}
			if !st.isReady() {
				return false
			}
		}
		return true
	})
}

// gone waits until the channel has no stream.
func (e *rcpEnv) gone(id int64) {
	e.t.Helper()
	rcpEventually(e.t, "stream gone", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		return e.s.streams[id] == nil
	})
}

func (e *rcpEnv) deferral(id int64) *Deferral {
	for _, d := range e.s.Deferrals() {
		if d.ChannelID == id {
			return &d
		}
	}
	return nil
}

func rcpEventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("not within 5 s: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestReceptionScheduleWindows is the calendar part of AK-L-007: a window 08:00 to 09:00 daily in
// Europe/Zurich runs at the local time, also on the day of the change to summer time; a window
// over midnight belongs to the day it starts; 1440 is midnight.
func TestReceptionScheduleWindows(t *testing.T) {
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	daily := Schedule{Zone: zurich, Windows: []ScheduleWindow{{Weekdays: 127, Start: 8 * 60, End: 9 * 60}}}
	for _, c := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 11, 30, 7, 59, 59, 0, zurich), false},
		{time.Date(2026, 11, 30, 8, 0, 0, 0, zurich), true},
		{time.Date(2026, 11, 30, 8, 30, 0, 0, zurich), true},
		{time.Date(2026, 11, 30, 9, 0, 0, 0, zurich), false},
		{time.Date(2026, 11, 30, 7, 30, 0, 0, time.UTC), true}, // 08:30 in Zurich (CET)
		// 28 March 2027: summer time; 08:00 local is 06:00 UTC, not 07:00.
		{time.Date(2027, 3, 28, 6, 0, 0, 0, time.UTC), true},
		{time.Date(2027, 3, 28, 7, 0, 0, 0, time.UTC), false},
		{time.Date(2027, 3, 28, 5, 59, 0, 0, time.UTC), false},
	} {
		if got := daily.Active(c.at); got != c.want {
			t.Errorf("daily at %v: %v, want %v", c.at, got, c.want)
		}
	}
	// Monday only, 23:00 to 01:00: Monday night and the early Tuesday, not Tuesday night.
	night := Schedule{Zone: zurich, Windows: []ScheduleWindow{{Weekdays: 1, Start: 23 * 60, End: 60}}}
	for _, c := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 11, 30, 23, 30, 0, 0, zurich), true}, // Monday
		{time.Date(2026, 12, 1, 0, 30, 0, 0, zurich), true},   // Tuesday early
		{time.Date(2026, 12, 1, 1, 0, 0, 0, zurich), false},
		{time.Date(2026, 12, 1, 23, 30, 0, 0, zurich), false}, // Tuesday night
		{time.Date(2026, 11, 30, 0, 30, 0, 0, zurich), false}, // Monday early: Sunday is not set
	} {
		if got := night.Active(c.at); got != c.want {
			t.Errorf("night at %v: %v, want %v", c.at, got, c.want)
		}
	}
	evening := Schedule{Zone: zurich, Windows: []ScheduleWindow{{Weekdays: 127, Start: 20 * 60, End: 1440}}}
	if !evening.Active(time.Date(2026, 11, 30, 23, 59, 0, 0, zurich)) || evening.Active(time.Date(2026, 12, 1, 0, 0, 0, 0, zurich)) {
		t.Error("a window to 1440 ends at midnight")
	}
	if (Schedule{Zone: zurich}).Active(rcpStart) {
		t.Error("a schedule without a window runs")
	}
	// NextStart (review of stage 3, S5): the next start of a window after t, in the zone of the
	// schedule, over the end of the week and on the day of the change to summer time.
	monday := Schedule{Zone: zurich, Windows: []ScheduleWindow{{Weekdays: 1, Start: 23 * 60, End: 60}, {Weekdays: 1, Start: 8 * 60, End: 9 * 60}}}
	if got := monday.NextStart(time.Date(2026, 11, 30, 8, 0, 0, 0, zurich)); !got.Equal(time.Date(2026, 11, 30, 23, 0, 0, 0, zurich)) {
		t.Errorf("next start on Monday 08:00: %v", got)
	}
	if got := monday.NextStart(time.Date(2026, 11, 30, 23, 30, 0, 0, zurich)); !got.Equal(time.Date(2026, 12, 7, 8, 0, 0, 0, zurich)) {
		t.Errorf("next start after the last of the week: %v", got)
	}
	if got := daily.NextStart(time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 3, 29, 8, 0, 0, 0, zurich)) {
		t.Errorf("next start on the day of summer time: %v", got)
	}
	if !(Schedule{Zone: zurich}).NextStart(rcpStart).IsZero() {
		t.Error("a schedule without a window starts")
	}
	if !(ScheduleWindow{Weekdays: 1, Start: 0, End: 1440}).Valid() || (ScheduleWindow{Weekdays: 0, Start: 0, End: 10}).Valid() ||
		(ScheduleWindow{Weekdays: 1, Start: 10, End: 10}).Valid() {
		t.Error("Valid")
	}
}

// TestReceptionStrategies is AK-L-061 with the release part of AK-L-315: a channel without a
// strategy of its own follows the default, its own entry comes first, and a change takes effect at
// the next tick of the clock (≤ 5 s): the stream starts, or ends at once without grace when
// nothing else holds it.
func TestReceptionStrategies(t *testing.T) {
	e := rcpNew(t, 3, 8)
	e.store.strategy(1, StrategyPermanent, 0)
	e.tick(time.Second)
	e.settle()
	got := e.running()
	if len(got) != 1 || !slices.Equal(got[1], []string{ReasonPermanent}) {
		t.Fatalf("after the first tick: %v", got)
	}
	// The default becomes permanent: channel 3 has no strategy of its own and follows it (the
	// store resolves the default, as the query does); channel 2 keeps its own «bei Bedarf».
	e.store.strategy(3, StrategyPermanent, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	e.settle()
	if got := e.running(); len(got) != 2 || got[3] == nil || got[2] != nil {
		t.Fatalf("after the default changed: %v", got)
	}
	// Channel 1 back to «bei Bedarf» with a viewer on it: the viewer keeps the stream.
	h, err := e.s.Acquire(t.Context(), 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	e.store.strategy(1, StrategyOnDemand, 0)
	e.s.Reconcile([]int64{1})
	e.tick(time.Second)
	if got := e.running(); !slices.Equal(got[1], []string{ReasonViewer}) {
		t.Fatalf("channel 1 after its strategy changed: %v", got[1])
	}
	h.Release(EndOther)
	e.gone(1)
	// Channel 3 off: no grace, it ends at the next tick.
	e.store.strategy(3, StrategyOnDemand, 0)
	e.s.Reconcile([]int64{3})
	e.tick(time.Second)
	e.s.mu.Lock()
	st := e.s.streams[3]
	ending := st == nil || st.ending
	e.s.mu.Unlock()
	if !ending {
		t.Fatal("a permanent channel whose strategy went away did not end at once")
	}
	e.gone(3)
}

// TestReceptionSchedule is AK-L-007 with the clock of the service: the stream starts at the first
// tick in the window and ends at the first tick after it; a start of the server in the middle of
// the window starts it at once.
func TestReceptionSchedule(t *testing.T) {
	zurich, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	e := rcpNew(t, 1, 8)
	e.store.set(func(p *receptionPlan) {
		p.Schedules[7] = Schedule{ID: 7, Name: "Morgen", Zone: zurich,
			Windows: []ScheduleWindow{{Weekdays: 127, Start: 8 * 60, End: 9 * 60}}}
	})
	e.store.strategy(1, StrategyScheduled, 7)
	e.at(time.Date(2026, 11, 30, 7, 59, 50, 0, zurich))
	for range 9 {
		e.tick(time.Second)
	}
	if len(e.running()) != 0 || e.connects.Load() != 0 {
		t.Fatal("a stream before the window")
	}
	e.tick(time.Second) // 08:00:00
	e.settle()
	if got := e.running(); !slices.Equal(got[1], []string{ReasonScheduled}) {
		t.Fatalf("at 08:00: %v", got)
	}
	e.at(time.Date(2026, 11, 30, 8, 59, 59, 0, zurich))
	e.tick(0)
	if len(e.running()) != 1 {
		t.Fatal("the stream ended before the end of the window")
	}
	e.tick(time.Second) // 09:00:00
	e.gone(1)
	if e.connects.Load() != 1 {
		t.Fatalf("%d connections, want 1", e.connects.Load())
	}

	// A start of the server at 08:30: the stream runs after the first tick.
	e2 := rcpNew(t, 1, 8)
	e2.store.set(func(p *receptionPlan) { p.Schedules = e.store.p.Schedules })
	e2.store.strategy(1, StrategyScheduled, 7)
	e2.at(time.Date(2026, 12, 1, 8, 30, 0, 0, zurich))
	e2.tick(time.Second)
	e2.settle()
	if got := e2.running(); !slices.Equal(got[1], []string{ReasonScheduled}) {
		t.Fatalf("start at 08:30: %v", got)
	}
}

// TestReceptionAutomatic is AK-L-062 with part (e) of AK-L-006: of 10 channels «automatisch» the
// 3 most used are held while someone watches live TV, favourites of the watching profiles first,
// and they end 10 minutes after the last session; a channel without an entry of a source with the
// switch on is never held; with preloading off globally there is no «automatisch» (Z-1).
func TestReceptionAutomatic(t *testing.T) {
	e := rcpNew(t, 10, 8)
	for i := int64(1); i <= 10; i++ {
		e.store.strategy(i, StrategyAutomatic, 0)
	}
	e.store.set(func(p *receptionPlan) {
		p.Channels[9].Switched = false // channel 10: its source has the switch off
	})
	e.store.use = []channelUse{
		{ChannelID: 4, Days: 9, LastShown: rcpStart.Add(-time.Hour)},
		{ChannelID: 7, Days: 12, LastShown: rcpStart.Add(-2 * time.Hour)},
		{ChannelID: 2, Days: 9, LastShown: rcpStart.Add(-30 * time.Minute)},
		{ChannelID: 10, Days: 14, LastShown: rcpStart},
		{ChannelID: 5, Days: 1, LastShown: rcpStart},
	}
	e.ticks(3)
	if len(e.running()) != 0 {
		t.Fatal("«automatisch» without anyone watching")
	}
	release, err := e.s.AdmitSession(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e.tick(time.Second)
	e.tick(time.Second) // at most two starts a second
	e.settle()
	got := e.running()
	if len(got) != 3 || got[7] == nil || got[2] == nil || got[4] == nil {
		t.Fatalf("held: %v, want 7, 2, 4", got)
	}
	if !slices.Equal(got[7], []string{ReasonAutomatic}) {
		t.Fatalf("reasons %v", got[7])
	}
	if s := e.s.automaticRankLocked(4); s != 2 {
		t.Fatalf("rank of 4: %d", s)
	}
	// A favourite of a watching profile goes first: 5 replaces the last one, 4.
	e.store.mu.Lock()
	e.store.favs = []int64{5}
	e.store.mu.Unlock()
	e.tick(time.Minute)
	e.tick(time.Second)
	e.settle()
	got = e.running()
	if len(got) != 3 || got[5] == nil || got[4] != nil {
		t.Fatalf("with the favourite: %v", got)
	}
	release()
	e.tick(9 * time.Minute)
	if len(e.running()) != 3 {
		t.Fatal("«automatisch» ended before 10 minutes after the last session")
	}
	e.tick(time.Minute + time.Second)
	for _, id := range []int64{7, 2, 5} {
		e.gone(id)
	}
	// Preloading off globally: no «automatisch» even while someone watches.
	e.store.set(func(p *receptionPlan) { p.PreloadGlobal = false })
	e.s.Reconcile(nil)
	release, _ = e.s.AdmitSession(t.Context())
	defer release()
	e.ticks(3)
	if len(e.running()) != 0 {
		t.Fatal("«automatisch» with preloading off")
	}
}

// rcpFill starts permanent channels ids one per tick (so each started later than the one
// before) and waits until they run.
func (e *rcpEnv) rcpFill(ids ...int64) {
	for _, id := range ids {
		e.store.strategy(id, StrategyPermanent, 0)
		e.s.Reconcile(nil)
		e.tick(time.Second)
		e.settle()
	}
}

// TestReceptionRankOrder is AK-L-066: for each step of the rank order 0 to 6 a case in which
// exactly this step gives way first to a viewer. Step 4 (offline downloads, deferrable jobs) is
// only transcode units: transcode.Manager preempts downloads for live (TestLivePreemptsOnlyDownloads
// in package transcode); a shortage of receivers or bytes has nothing of step 4 to free, so a
// viewer goes on to step 5 (interpretation Z-6).
func TestReceptionRankOrder(t *testing.T) {
	type setup func(e *rcpEnv) // fills the 4 places; the stream that must give way is channel 4
	cases := map[string]setup{
		"0 grace": func(e *rcpEnv) {
			e.rcpFill(1, 2)
			e.preload(3, "p3")
			h := e.viewer(4, "s4")
			h.Release(EndByViewer)
		},
		"1 preload, the youngest": func(e *rcpEnv) {
			e.rcpFill(1)
			e.preload(2, "p2")
			e.preload(3, "p3")
			e.tick(time.Second)
			e.preload(4, "p4")
		},
		"2 automatic, the last of the list": func(e *rcpEnv) {
			e.rcpFill(1, 2)
			e.store.strategy(3, StrategyAutomatic, 0)
			e.store.strategy(4, StrategyAutomatic, 0)
			e.store.use = []channelUse{{ChannelID: 3, Days: 5}, {ChannelID: 4, Days: 2}}
			e.s.Reconcile(nil)
			e.tick(time.Second)
			e.settle()
		},
		"3 check": func(e *rcpEnv) {
			e.rcpFill(1, 2, 3)
			if _, err := e.s.acquireKind(e.t.Context(), 4, holdCheck, "check"); err != nil {
				e.t.Fatal(err)
			}
			e.settle()
		},
		"5 durable without consumer, the last started": func(e *rcpEnv) {
			e.rcpFill(1, 2, 3, 4)
		},
	}
	for name, fill := range cases {
		t.Run(name, func(t *testing.T) {
			e := rcpNew(t, 5, 4)
			release, _ := e.s.AdmitSession(t.Context()) // someone watches (automatic)
			defer release()
			fill(e)
			before := e.running()
			if len(before) != 4 && name != "0 grace" {
				t.Fatalf("filled: %v", before)
			}
			h, err := e.s.Acquire(t.Context(), 5, "viewer")
			if err != nil {
				t.Fatalf("the viewer got no place: %v", err)
			}
			e.settle()
			after := e.running()
			if after[4] != nil {
				t.Fatalf("channel 4 did not give way: %v", after)
			}
			for id := range before {
				if id != 4 && after[id] == nil {
					t.Fatalf("channel %d gave way too: %v", id, after)
				}
			}
			d := e.deferral(4)
			if (d != nil) != (name == "5 durable without consumer, the last started") {
				t.Fatalf("deferral of 4: %+v", d)
			}
			if d != nil && d.Cause != DeferYielded {
				t.Fatalf("cause %q", d.Cause)
			}
			h.Release(EndOther)
		})
	}
	t.Run("6 refused", func(t *testing.T) {
		e := rcpNew(t, 5, 4)
		e.rcpFill(1, 2)
		var hs []*Hold
		for _, id := range []int64{1, 3, 4} {
			hs = append(hs, e.viewer(id, "s"+strconv.FormatInt(id, 10)))
		}
		// 1 is durable with a consumer, 2 durable without, 3 and 4 viewers: the new viewer
		// takes the place of 2.
		h, err := e.s.Acquire(t.Context(), 5, "s5")
		if err != nil {
			t.Fatal(err)
		}
		e.settle()
		if e.deferral(2) == nil || e.deferral(1) != nil {
			t.Fatalf("deferrals %+v", e.s.Deferrals())
		}
		// Now every place has a consumer: the next one is refused, nothing ends.
		e.res.chans[6] = &fakeChan{ch: Channel{ID: 6, Name: "Testsender", Number: 6, Visible: true},
			entries: []Entry{{StreamID: 6, SourceID: 6, Rank: 1, RulesRev: 1, Site: "http://a.invalid:80"}}}
		var ce *model.LiveCapacityError
		if _, err := e.s.Acquire(t.Context(), 6, "s6"); !errors.As(err, &ce) {
			t.Fatalf("err %v, want «ausgelastet»", err)
		}
		for _, x := range append(hs, h) {
			if x.Err() != nil {
				t.Fatalf("a held stream ended: %v", x.Err())
			}
		}
	})
}

// viewer takes a viewer hold and waits until the stream runs.
func (e *rcpEnv) viewer(id int64, owner string) *Hold {
	e.t.Helper()
	h, err := e.s.Acquire(e.t.Context(), id, owner)
	if err != nil {
		e.t.Fatalf("viewer %d: %v", id, err)
	}
	e.settle()
	return h
}

// preload takes a preload hold (P4 does it for a session that zaps).
func (e *rcpEnv) preload(id int64, owner string) *Hold {
	e.t.Helper()
	h, err := e.s.acquireKind(e.t.Context(), id, holdPreload, owner)
	if err != nil {
		e.t.Fatalf("preload %d: %v", id, err)
	}
	e.settle()
	return h
}

// TestReceptionDurableNeverYieldsToPrecaution is AK-L-334 (d) and AK-L-361 (100 rounds): with the
// places full of durable channels without a consumer, a preload, «automatisch», a check and
// another durable channel that wants to start get nothing (0 ends of a durable channel); the
// precautionary requests drop, the starting durable channel is deferred itself; a viewer gets his
// channel by the last started durable channel giving way.
func TestReceptionDurableNeverYieldsToPrecaution(t *testing.T) {
	e := rcpNew(t, 7, 4)
	e.rcpFill(1, 2, 3, 4)
	release, _ := e.s.AdmitSession(t.Context())
	defer release()
	held := map[int64]*Hold{}
	e.s.mu.Lock()
	for id, h := range e.s.rcp.held {
		held[id] = h
	}
	e.s.mu.Unlock()
	for round := range 100 {
		switch rand.IntN(3) {
		case 0:
			_, err := e.s.acquireKind(t.Context(), 5, holdPreload, "p")
			if !errors.Is(err, model.ErrLiveCapacity) {
				t.Fatalf("round %d: preload %v", round, err)
			}
		case 1:
			_, err := e.s.acquireKind(t.Context(), 6, holdCheck, "check")
			if !errors.Is(err, model.ErrLiveCapacity) {
				t.Fatalf("round %d: check %v", round, err)
			}
		case 2:
			_, err := e.s.acquireAs(t.Context(), 7, holdAutomatic, receptionOwner, levelPrecaution)
			if !errors.Is(err, model.ErrLiveCapacity) {
				t.Fatalf("round %d: automatic %v", round, err)
			}
		}
	}
	// Another durable channel wants to start: it is deferred itself (capacity).
	e.store.strategy(5, StrategyPermanent, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	if d := e.deferral(5); d == nil || d.Cause != DeferCapacity {
		t.Fatalf("deferral of 5: %+v", e.s.Deferrals())
	}
	for id, h := range held {
		if h.Err() != nil {
			t.Fatalf("durable channel %d ended: %v", id, h.Err())
		}
	}
	// A viewer: the last started of 1 to 4 gives way.
	h := e.viewer(6, "s6")
	defer h.Release(EndOther)
	if held[4].Err() == nil || held[3].Err() != nil {
		t.Fatal("not the last started gave way")
	}
	if d := e.deferral(4); d == nil || d.Cause != DeferYielded {
		t.Fatalf("deferral of 4: %+v", e.s.Deferrals())
	}
}

// TestReceptionViewerNeverFreed is the viewer part of AK-L-360 (100 rounds in random order): every
// durable channel has a viewer; a further viewer gets «ausgelastet», no durable channel with a
// consumer gives way or is deferred, no viewer ends; when the last viewer of a durable channel
// goes, it may give way from then on.
func TestReceptionViewerNeverFreed(t *testing.T) {
	e := rcpNew(t, 6, 4)
	e.rcpFill(1, 2, 3, 4)
	var viewers []*Hold
	for id := int64(1); id <= 4; id++ {
		viewers = append(viewers, e.viewer(id, "s"+strconv.FormatInt(id, 10)))
	}
	for round := range 100 {
		id := int64(5 + rand.IntN(2))
		var err error
		switch rand.IntN(2) {
		case 0:
			_, err = e.s.Acquire(t.Context(), id, "x"+strconv.Itoa(round))
		default:
			_, err = e.s.ReserveBuffer(t.Context())
			if err == nil {
				continue // the buffers beside the rings may fit; they free nothing held
			}
		}
		if err != nil && !errors.Is(err, model.ErrLiveCapacity) {
			t.Fatalf("round %d: %v", round, err)
		}
		if err == nil {
			t.Fatalf("round %d: a viewer got a place that a consumer holds", round)
		}
		e.tick(time.Second)
		for _, v := range viewers {
			if v.Err() != nil {
				t.Fatalf("round %d: a viewer ended: %v", round, v.Err())
			}
		}
		if len(e.s.Deferrals()) != 0 {
			t.Fatalf("round %d: deferred %+v", round, e.s.Deferrals())
		}
	}
	viewers[2].Release(EndOther) // channel 3 without a consumer now
	h := e.viewer(5, "s5")
	defer h.Release(EndOther)
	if d := e.deferral(3); d == nil || d.Cause != DeferYielded {
		t.Fatalf("deferrals %+v", e.s.Deferrals())
	}
}

// TestReceptionDeferAndResume is AK-L-314, AK-L-337 (a) and AK-L-359 (a, c, d): four durable
// channels fill the places; a viewer on a fifth defers the last started; the place free for 30 s
// brings nothing back (no flutter), free for 60 s without a break it comes back by itself; a
// viewer on a deferred channel starts it at once and the durable hold hangs itself on; a changed
// strategy ends the deferral; a deferral longer than 10 minutes is reported, then hourly.
func TestReceptionDeferAndResume(t *testing.T) {
	e := rcpNew(t, 6, 4)
	e.rcpFill(1, 2, 3, 4)
	h := e.viewer(5, "s5")
	d := e.deferral(4)
	if d == nil || d.Cause != DeferYielded || d.Reason != ReasonPermanent {
		t.Fatalf("deferral %+v", d)
	}
	e.gone(4)
	h.Release(EndOther)
	e.gone(5)
	e.tick(30 * time.Second)
	e.tick(29 * time.Second)
	if e.running()[4] != nil {
		t.Fatal("restart before 60 s")
	}
	// The viewer comes back for 20 s: the 60 s start again.
	h = e.viewer(5, "s5")
	e.tick(20 * time.Second)
	h.Release(EndOther)
	e.gone(5)
	e.tick(time.Second) // the criterion holds from here
	e.tick(59 * time.Second)
	if e.running()[4] != nil {
		t.Fatal("restart before 60 s without a break")
	}
	e.tick(time.Second)
	e.settle()
	if got := e.running()[4]; !slices.Equal(got, []string{ReasonPermanent}) {
		t.Fatalf("channel 4 after 60 s: %v", got)
	}
	e.tick(time.Second)
	if e.deferral(4) != nil {
		t.Fatal("deferral stays after the restart")
	}

	// A viewer on a deferred channel starts it at once; the durable hold hangs itself on.
	h = e.viewer(5, "s5")
	if e.deferral(4) == nil {
		t.Fatal("no deferral")
	}
	h.Release(EndOther)
	e.gone(5)
	v := e.viewer(4, "s4")
	if got := e.running()[4]; !slices.Equal(got, []string{ReasonViewer, ReasonPermanent}) || e.deferral(4) != nil {
		t.Fatalf("channel 4 with a viewer: %v, %+v", got, e.deferral(4))
	}
	v.Release(EndByViewer)
	if e.running()[4] == nil {
		t.Fatal("the durable hold did not keep the stream")
	}

	// Deferred and the strategy changes: the deferral ends, the channel rests.
	h = e.viewer(5, "s5")
	defer h.Release(EndOther)
	if e.deferral(4) == nil {
		t.Fatal("no deferral")
	}
	e.store.strategy(4, StrategyOnDemand, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	if len(e.s.Deferrals()) != 0 {
		t.Fatalf("deferrals after the strategy changed: %+v", e.s.Deferrals())
	}

	// The report: after 10 minutes, then hourly.
	e.store.strategy(4, StrategyPermanent, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	if d := e.deferral(4); d == nil || d.Cause != DeferCapacity {
		t.Fatalf("deferral %+v", d)
	}
	e.tick(9 * time.Minute)
	e.tick(time.Minute)
	e.tick(30 * time.Minute)
	e.tick(30 * time.Minute)
	e.alerts.mu.Lock()
	n := len(e.alerts.deferred)
	e.alerts.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d reports, want 2 (after 10 min, after an hour more)", n)
	}
}

// TestReceptionResumeRetry is the escalation of AK-L-337: after a failed restart the next one
// waits 60 s, 5 min, then every 15 min.
func TestReceptionResumeRetry(t *testing.T) {
	e := rcpNew(t, 1, 4)
	r := e.s.rcp
	now := rcpStart
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	r.deferLocked(1, holdPermanent, DeferCapacity, 0, 0, now)
	for i, want := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		r.deferred[1].resuming = true
		r.deferLocked(1, holdPermanent, DeferSourceRejected, 9, 0, now)
		d := r.deferred[1]
		if d.Attempts != i+1 || d.NextAttempt.Sub(now) != want || d.Cause != DeferSourceRejected || d.Since != now {
			t.Fatalf("failure %d: %+v", i+1, d)
		}
	}
	// The criterion of the cause source: 60 s without another connection to the source.
	d := r.deferred[1]
	d.NextAttempt = time.Time{}
	src := e.s.sourceLocked(9)
	src.open[&stream{}] = now
	if r.resumeDueLocked(d, now) || !d.fitSince.IsZero() {
		t.Fatal("criterion with another connection open")
	}
	clear(src.open)
	r.resumeDueLocked(d, now)
	if r.resumeDueLocked(d, now.Add(59*time.Second)) || !r.resumeDueLocked(d, now.Add(time.Minute)) {
		t.Fatal("criterion of 60 s without a connection")
	}
}

// TestReceptionResumeBackoff (review of stage 3, M2): a restart that fails waits for its backoff
// (60 s, 5 min, 15 min) whatever made it fail, never the next tick; and a durable channel that
// cannot start keeps the reservation of its real ring, so that the criterion of its restart does
// not hold while that ring does not fit.
func TestReceptionResumeBackoff(t *testing.T) {
	t.Run("read error", func(t *testing.T) {
		e := rcpNew(t, 6, 4)
		e.rcpFill(1, 2, 3, 4)
		h := e.viewer(5, "s5")
		e.gone(4)
		h.Release(EndOther)
		e.gone(5)
		e.res.setFail(4, errors.New("database busy"))
		e.ticks(62) // the criterion holds 60 s, then the restart fails
		d := e.deferral(4)
		if d == nil || d.Attempts != 1 || d.NextAttempt.Sub(e.now()) <= 55*time.Second {
			t.Fatalf("after the failed restart: %+v", d)
		}
		calls := e.res.channelCalls(4)
		e.ticks(55)
		if n := e.res.channelCalls(4) - calls; n != 0 {
			t.Fatalf("%d restarts within the backoff of 60 s", n)
		}
		e.res.setFail(4, nil)
		e.ticks(10)
		e.settle()
		if got := e.running()[4]; !slices.Equal(got, []string{ReasonPermanent}) {
			t.Fatalf("channel 4 after the backoff: %v", got)
		}
	})
	t.Run("real ring", func(t *testing.T) {
		e := rcpNew(t, 1, 4)
		e.res.chans[1].entries[0].BitrateKbps = 40_000 // a ring above three quarters of 96 MiB
		_, want := ringFor(e.res.chans[1].entries)
		e.store.strategy(1, StrategyPermanent, 0)
		e.s.Reconcile(nil)
		e.tick(time.Second)
		e.s.mu.Lock()
		d := e.s.rcp.deferred[1]
		var ring int64
		if d != nil {
			ring = d.ring
		}
		e.s.mu.Unlock()
		if d == nil || d.Cause != DeferCapacity || ring != want {
			t.Fatalf("deferral %+v with ring %d, want %d", d, ring, want)
		}
		calls := e.res.channelCalls(1)
		e.ticks(150)
		if n := e.res.channelCalls(1) - calls; n != 0 || e.connects.Load() != 0 {
			t.Fatalf("%d restarts, %d connections of a ring that never fits", n, e.connects.Load())
		}
	})
}

// TestReceptionRestartOneAttempt (AK-L-337, 04 5.3 rule 2): the restart of a deferred channel that
// the source refuses is one attempt, without a retry at once and without «Zugang prüfen»; the
// channel stays deferred and waits for its backoff.
func TestReceptionRestartOneAttempt(t *testing.T) {
	e := rcpNew(t, 1, 4)
	e.setMode(1, "refuse")
	e.store.strategy(1, StrategyPermanent, 0)
	e.s.mu.Lock()
	e.s.rcp.deferLocked(1, holdPermanent, DeferCapacity, 0, 0, e.now())
	e.s.mu.Unlock()
	for range 70 {
		e.tick(time.Second)
		if e.connects.Load() > 0 {
			break
		}
	}
	rcpEventually(t, "the restart connects", func() bool { return e.connects.Load() > 0 })
	e.gone(1)
	e.tick(time.Second)
	d := e.deferral(1)
	e.s.mu.Lock()
	checks := e.s.sourceLocked(1).accessChecks
	e.s.mu.Unlock()
	if n := e.connects.Load(); n != 1 || checks != 0 || d == nil || d.Attempts != 1 || d.Cause != DeferSourceRejected {
		t.Fatalf("%d attempts, %d access checks, deferral %+v", n, checks, d)
	}
}

// TestReceptionDeferredNotKeptAway (review of stage 3, M3; AK-L-337, 04 5.3 rule 2): the restart of
// a deferred channel frees nothing, so nothing precautionary may keep it away. While it waits for a
// place, «automatisch» pauses and no preload, «automatisch» or check starts; it comes back by itself
// after 60 s. For the cause source that holds for its source only, and a channel that can never fit
// blocks nothing.
func TestReceptionDeferredNotKeptAway(t *testing.T) {
	e := rcpNew(t, 8, 4)
	release, _ := e.s.AdmitSession(t.Context())
	defer release()
	e.rcpFill(1, 2, 3, 4)
	h := e.viewer(5, "s5")
	e.gone(4)
	h.Release(EndOther)
	e.gone(5)
	e.store.strategy(6, StrategyAutomatic, 0)
	e.s.Reconcile(nil)
	for _, kind := range []holdKind{holdPreload, holdCheck} {
		if _, err := e.s.acquireKind(t.Context(), 7, kind, "p"); !errors.Is(err, ErrPrecautionRefused) {
			t.Fatalf("%s while a channel waits: %v", kind, err)
		}
	}
	e.ticks(62)
	e.settle()
	got := e.running()
	if !slices.Equal(got[4], []string{ReasonPermanent}) || got[6] != nil {
		t.Fatalf("after 60 s: %v, deferrals %+v", got, e.s.Deferrals())
	}

	e = rcpNew(t, 4, 4)
	release2, _ := e.s.AdmitSession(t.Context())
	defer release2()
	e.store.strategy(1, StrategyAutomatic, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	e.settle()
	e.s.mu.Lock()
	r := e.s.rcp
	r.want[2] = holdPermanent
	r.deferLocked(2, holdPermanent, DeferSourceRejected, 2, 0, e.now())
	one, two, place := e.s.deferralWaitsLocked(1), e.s.deferralWaitsLocked(2), e.s.deferralWaitsLocked(0)
	delete(r.deferred, 2)
	r.deferLocked(2, holdPermanent, DeferCapacity, 0, hub.MaxBytes, e.now())
	never := e.s.deferralWaitsLocked(1)
	delete(r.deferred, 2)
	r.deferLocked(2, holdPermanent, DeferCapacity, 0, 0, e.now())
	waits := e.s.deferralWaitsLocked(1)
	e.s.mu.Unlock()
	if one || !two || place || never || !waits {
		t.Fatalf("blocked: other source %v, its source %v, place %v, never fits %v, waits %v", one, two, place, never, waits)
	}
	e.store.strategy(2, StrategyPermanent, 0)
	e.s.Reconcile(nil)
	e.tick(time.Second)
	e.gone(1) // «automatisch» pauses
}

// TestReceptionSwitchedHoldsFollowTheSwitch (review of stage 3, M4; E-28-02 (b)): a preload or
// «automatisch» that hangs itself on the stream of a viewer from a source with the switch off ends
// with the viewer instead of keeping that connection; «automatisch» starts again on the entry of a
// source with the switch on.
func TestReceptionSwitchedHoldsFollowTheSwitch(t *testing.T) {
	e := rcpNew(t, 3, 4)
	off := e.res.chans[3].entries[0]
	off.StreamID, off.SourceID, off.PreloadEnabled = 31, 31, false
	on := e.res.chans[3].entries[0]
	on.StreamID, on.SourceID, on.Rank = 32, 32, 2
	e.res.setEntries(3, []Entry{off, on})
	source := func() int64 {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		if st := e.s.streams[3]; st != nil && !st.ending {
			return st.cur.SourceID
		}
		return 0
	}

	v := e.viewer(3, "s3")
	p, err := e.s.acquireKind(t.Context(), 3, holdPreload, "s9")
	if err != nil {
		t.Fatal(err)
	}
	v.Release(EndOther)
	if p.Err() == nil {
		t.Fatal("the preload keeps the connection to a source with the switch off")
	}
	e.gone(3)

	e.store.strategy(3, StrategyAutomatic, 0)
	release, _ := e.s.AdmitSession(t.Context())
	defer release()
	v = e.viewer(3, "s3")
	e.s.Reconcile(nil)
	e.tick(time.Second)
	if got := e.running()[3]; !slices.Equal(got, []string{ReasonViewer, ReasonAutomatic}) || source() != 31 {
		t.Fatalf("with the viewer: %v on source %d", got, source())
	}
	v.Release(EndByViewer)
	e.tick(time.Second)
	e.settle()
	if got := e.running()[3]; !slices.Equal(got, []string{ReasonAutomatic}) || source() != 32 {
		t.Fatalf("«automatisch» after the viewer: %v on source %d, want source 32", got, source())
	}
}

// TestReceptionAlertsTaken (review of stage 3, S3 and L11): the deferrals of one tick are one
// bundle; a report that is not taken comes again at the next tick, for a deferral and for an
// outage; two channels without a known source do not share one outage report, and the mark of a
// report goes after its hour.
func TestReceptionAlertsTaken(t *testing.T) {
	e := rcpNew(t, 5, 2)
	e.rcpFill(1, 2)
	for id := int64(3); id <= 5; id++ {
		e.store.strategy(id, StrategyPermanent, 0)
	}
	e.s.Reconcile(nil)
	e.ticks(3)
	if n := len(e.s.Deferrals()); n != 3 {
		t.Fatalf("%d deferred, want 3", n)
	}
	e.alerts.mu.Lock()
	e.alerts.refuse = 1
	e.alerts.mu.Unlock()
	e.tick(11 * time.Minute)
	e.tick(time.Second)
	e.tick(time.Second)
	e.alerts.mu.Lock()
	got, bundles := slices.Sorted(slices.Values(e.alerts.deferred)), e.alerts.bundles
	e.alerts.mu.Unlock()
	if bundles != 1 || !slices.Equal(got, []int64{3, 4, 5}) {
		t.Fatalf("reports %v in %d bundles, want 3, 4, 5 in one", got, bundles)
	}

	m := e.s.mon.(*monitor)
	e.s.mu.Lock()
	for _, ch := range []int64{3, 4} {
		delete(e.s.rcp.deferred, ch)
		e.s.rcp.outage[ch] = &outageMark{since: e.now(), next: e.now().Add(24 * time.Hour)}
		for i := range e.s.rcp.plan.Channels {
			e.s.rcp.plan.Channels[i].FirstSource = 0
		}
	}
	e.s.mu.Unlock()
	e.alerts.mu.Lock()
	e.alerts.refuse = 2
	e.alerts.mu.Unlock()
	now := e.now().Add(11 * time.Minute)
	m.outages(now) // both refused
	m.outages(now.Add(time.Second))
	m.outages(now.Add(2 * time.Second))
	e.alerts.mu.Lock()
	out := slices.Sorted(slices.Values(e.alerts.outages))
	e.alerts.mu.Unlock()
	if !slices.Equal(out, []int64{3, 4}) {
		t.Fatalf("outages %v, want 3 and 4 once each", out)
	}
	e.s.mu.Lock()
	clear(e.s.rcp.outage)
	e.s.mu.Unlock()
	m.outages(now.Add(2 * time.Hour))
	e.s.mu.Lock()
	marks := len(m.alerted)
	e.s.mu.Unlock()
	if marks != 0 {
		t.Fatalf("%d marks of reports stay after their hour", marks)
	}
}

// TestEventPerTrack (review of stage 3, L12): the same kind of event on another track within a
// second is another event; on the same track it is dropped.
func TestEventPerTrack(t *testing.T) {
	s := New(Options{Resolver: newFakeRes()})
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pid := range []uint16{257, 258, 257} {
		s.event(&stream{channelID: 1}, EventNoAudio, "warning", map[string]any{"pid": pid})
	}
	if n := len(s.ev.last); n != 2 {
		t.Fatalf("%d events, want one per track", n)
	}
}

// TestSwitchedHoldBeforeFirstEntry (review of stage 3, M4): a stream that has not picked its first
// entry yet takes a preload beside «automatisch», and the end of one leaves the other: it will pick
// only an entry of a source with the switch on.
func TestSwitchedHoldBeforeFirstEntry(t *testing.T) {
	s := New(Options{Resolver: newFakeRes()})
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st := &stream{s: s, channelID: 1, ctx: ctx, cancel: cancel, holds: map[*Hold]struct{}{}, state: StateConnecting}
	a := s.addHoldLocked(st, holdAutomatic, receptionOwner)
	if !st.switchedAllowedLocked() {
		t.Fatal("a preload is refused before the first entry is picked")
	}
	p := s.addHoldLocked(st, holdPreload, "s1")
	a.gone = true
	s.dropHoldLocked(a, EndOther)
	if p.gone || st.ending {
		t.Fatal("the end of «automatisch» ended the preload before the first entry was picked")
	}
}

// TestReceptionStaggeredStart is the CI part of AK-L-280 and AK-L-065 (without recordings): 20
// permanent channels on 2 sources start by themselves after the start of the server, at most
// 2 starts a second and never two at once on the same source; those the caps do not carry are
// deferred and reported once with their number.
func TestReceptionStaggeredStart(t *testing.T) {
	e := rcpNew(t, 20, 16)
	e.res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 512 })
	for i := int64(1); i <= 20; i++ {
		e.res.chans[i].entries[0].SourceID = 1 + i%2
		e.setMode(i, "wait")
		e.store.strategy(i, StrategyPermanent, 0)
		e.store.set(func(p *receptionPlan) {
			for j := range p.Channels {
				p.Channels[j].FirstSource = 1 + p.Channels[j].ID%2
			}
		})
	}
	started := 0
	for tick := range 40 {
		before := e.connectsSoon(started)
		e.tick(time.Second)
		now := e.connectsSoon(before)
		if now-before > 2 {
			t.Fatalf("tick %d: %d starts", tick, now-before)
		}
		// Never two pending at once on the same source.
		e.s.mu.Lock()
		pending := map[int64]int{}
		for _, st := range e.s.streams {
			if !st.ending && !st.isReady() {
				pending[st.cur.SourceID]++
			}
		}
		e.s.mu.Unlock()
		for src, n := range pending {
			if n > 1 {
				t.Fatalf("tick %d: %d pending starts on source %d", tick, n, src)
			}
		}
		// Let the pending ones run.
		e.s.mu.Lock()
		var ids []int64
		for id, st := range e.s.streams {
			if !st.isReady() && !st.ending {
				ids = append(ids, id)
			}
		}
		e.s.mu.Unlock()
		for _, id := range ids {
			e.setMode(id, "")
			select {
			case <-e.release(id):
			default:
				close(e.release(id))
			}
		}
		started = now
	}
	e.settle()
	if n := len(e.running()); n != 16 {
		t.Fatalf("%d running, want 16", n)
	}
	if n := len(e.s.Deferrals()); n != 4 {
		t.Fatalf("%d deferred, want 4", n)
	}
	e.alerts.mu.Lock()
	defer e.alerts.mu.Unlock()
	if !slices.Equal(e.alerts.atStart, []int{4}) {
		t.Fatalf("report at the start: %v", e.alerts.atStart)
	}
}

// connectsSoon waits briefly for the receivers of the starts of a tick and returns the count.
func (e *rcpEnv) connectsSoon(prev int) int {
	deadline := time.Now().Add(100 * time.Millisecond)
	n := int(e.connects.Load())
	for time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		if m := int(e.connects.Load()); m != n {
			n, deadline = m, time.Now().Add(50*time.Millisecond)
		}
	}
	_ = prev
	return n
}

// TestReceptionHiddenChannel: a channel that is disabled loses its holds other than viewers at
// once (T-29, 5.3): a durable channel without a viewer ends, one with a viewer runs on.
func TestReceptionHiddenChannel(t *testing.T) {
	e := rcpNew(t, 2, 4)
	e.rcpFill(1, 2)
	v := e.viewer(2, "s2")
	defer v.Release(EndOther)
	e.s.ChannelChanged(1, false)
	e.s.ChannelChanged(2, false)
	e.gone(1)
	if got := e.running()[2]; !slices.Equal(got, []string{ReasonViewer}) {
		t.Fatalf("channel 2: %v", got)
	}
}

// TestReceptionStore reads the plan, the use and the favourites from a migrated database
// (queries/live/reception.sql): a channel follows the default without a strategy of its own, its
// own entry comes first, hidden channels and «bei Bedarf» are not in the plan, switched names an
// entry of a source with the switch on; a day counts with 30 s shown; the favourites are those of
// profiles with an open live session.
func TestReceptionStore(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	day := int64(86_400_000)
	base := rcpStart.UnixMilli()
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, created_at, updated_at, preload_enabled) VALUES (1, 'single', 'Q1', 'v1:x', 0, 0, 1), (2, 'single', 'Q2', 'v1:x', 0, 0, 0)`,
		`INSERT INTO live_reception_schedules (id, name, tz, created_at, updated_at) VALUES (5, 'Abends', 'Europe/Zurich', 0, 0), (6, 'Alt', 'Gone/Zone', 0, 0)`,
		`INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES (5, 127, 1200, 1440), (5, 1, 1380, 60)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at, strategy, schedule_id) VALUES
			(1, 'A', 'a', 'a', 3, 0, 0, NULL, NULL),
			(2, 'B', 'b', 'b', 1, 0, 0, 'permanent', NULL),
			(3, 'C', 'c', 'c', 2, 0, 0, 'scheduled', 5),
			(4, 'D', 'd', 'd', 4, 0, 0, 'on_demand', NULL),
			(5, 'E', 'e', 'e', 5, 0, 0, 'permanent', NULL)`,
		`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 5`,
		`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc, state, state_since, seen_at, created_at, updated_at) VALUES
			(1, 2, 1, 'a', 'a', 'http', 'v1:x', 'unknown', 1, 1, 1, 1), (1, 1, 2, 'a', 'a', 'http', 'v1:x', 'unknown', 1, 1, 1, 1),
			(2, 2, 1, 'b', 'b', 'http', 'v1:x', 'unknown', 1, 1, 1, 1)`,
		`UPDATE live_config SET default_strategy = 'automatic', automatic_keep = 5, automatic_favorites = 0 WHERE id = 1`,
		`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'r@example.invalid', 'x', 'user', 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (7, 1, 'P', 18, 1, 1), (8, 1, 'Q', 18, 1, 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (7, 3, 1, 1), (7, 2, 0, 1), (8, 1, 0, 1)`,
		`INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at) VALUES ('AAAAAAAAAAAAAAAAAAAAAAAAAA', 1, 7, 'live', 1, 1)`,
		`INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at, ended_at, ended_by) VALUES ('BBBBBBBBBBBBBBBBBBBBBBBBBB', 1, 8, 'live', 1, 1, 2, 'client')`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// Tunes: channel 1 on two days with 40 s and on one with 20 s; channel 2 on one day with
	// 10 s + 25 s; channel 3 open since 31 s; a tune older than 14 days does not count.
	tunes := []struct {
		seq   int
		ch    int64
		at    int64
		ended *int64
	}{}
	add := func(ch, at, ms int64, open bool) {
		var e *int64
		if !open {
			x := at + ms
			e = &x
		}
		tunes = append(tunes, struct {
			seq   int
			ch    int64
			at    int64
			ended *int64
		}{len(tunes) + 1, ch, at, e})
	}
	add(1, base-day, 40_000, false)
	add(1, base-2*day, 40_000, false)
	add(1, base-3*day, 20_000, false)
	add(2, base-day, 10_000, false)
	add(2, base-day+60_000, 25_000, false)
	add(1, base-20*day, 60_000, false)
	add(3, base-31_000, 0, true)
	for _, tu := range tunes {
		if _, err := db.Write.ExecContext(ctx, `INSERT INTO live_session_tunes (session_id, seq, channel_id, shown_at, ended_at) VALUES ('AAAAAAAAAAAAAAAAAAAAAAAAAA', ?, ?, ?, ?)`,
			tu.seq, tu.ch, tu.at, tu.ended); err != nil {
			t.Fatal(err)
		}
	}
	jobZone := time.FixedZone("Jobs", 3*3600)
	st := sqlReceptionStore{q: liveq.New(db.Read), loc: func() *time.Location { return jobZone }}
	p, err := st.plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !p.PreloadGlobal || p.AutomaticKeep != 5 || p.AutomaticFavorites {
		t.Fatalf("settings %+v", p)
	}
	want := []planChannel{
		{ID: 2, Number: 1, Strategy: StrategyPermanent, FirstSource: 2},
		{ID: 3, Number: 2, Strategy: StrategyScheduled, ScheduleID: 5},
		{ID: 1, Number: 3, Strategy: StrategyAutomatic, Switched: true, FirstSource: 2},
	}
	if !slices.Equal(p.Channels, want) {
		t.Fatalf("channels %+v", p.Channels)
	}
	sc := p.Schedules[5]
	if sc.Name != "Abends" || sc.Zone.String() != "Europe/Zurich" || len(sc.Windows) != 2 || sc.Windows[1] != (ScheduleWindow{Weekdays: 1, Start: 1380, End: 60}) {
		t.Fatalf("schedule %+v", sc)
	}
	// An unknown zone counts in the zone of the job windows, not in the zone of the process (L6).
	if z := p.Schedules[6].Zone; z != jobZone {
		t.Fatalf("zone of an unknown name: %v, want the zone of the job windows", z)
	}
	use, err := st.useDays(ctx, rcpStart.Add(-14*24*time.Hour), rcpStart, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]int{}
	for _, u := range use {
		got[u.ChannelID] = u.Days
	}
	if !maps.Equal(got, map[int64]int{1: 2, 2: 1, 3: 1}) {
		t.Fatalf("use %v", got)
	}
	favs, err := st.watchingFavorites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(favs, []int64{2, 3}) {
		t.Fatalf("favourites %v", favs)
	}
	// The favourites of the checks: only of profiles that watched since (review of stage 3, S1).
	ms := sqlMonitorStore{q: liveq.New(db.Read)}
	for _, c := range []struct {
		since int64
		want  []int64
	}{{0, []int64{1, 2, 3}}, {2, nil}} {
		got, err := ms.favorites(ctx, time.UnixMilli(c.since))
		if err != nil || !slices.Equal(got, c.want) {
			t.Fatalf("check favourites since %d: %v %v, want %v", c.since, got, err, c.want)
		}
	}
	if _, err := db.Write.ExecContext(ctx, `UPDATE live_sessions SET last_seen_at = 10 WHERE profile_id = 7`); err != nil {
		t.Fatal(err)
	}
	if got, _ := ms.favorites(ctx, time.UnixMilli(2)); !slices.Equal(got, []int64{2, 3}) {
		t.Fatalf("check favourites of the profile active since 2: %v", got)
	}
	// The resolver: the switch of the entry's source and the strategy in force.
	res := &CatalogResolver{read: liveq.New(db.Read)}
	ch, err := res.Channel(ctx, 1)
	if err != nil || ch.Strategy != StrategyAutomatic {
		t.Fatalf("channel 1: %+v %v", ch, err)
	}
	if ch, _ := res.Channel(ctx, 4); ch.Strategy != StrategyDefault {
		t.Fatalf("channel 4 on demand: %+v", ch)
	}
}

// TestReceptionIngests: listLiveIngests shows a deferred channel with state deferred, its hold
// reason and the deferral, a running durable channel with its reason, and filters by state.
func TestReceptionIngests(t *testing.T) {
	e := rcpNew(t, 3, 2)
	e.rcpFill(1, 2)
	h := e.viewer(3, "s3")
	defer h.Release(EndOther)
	ins, err := e.s.Ingests(t.Context(), model.LiveIngestQuery{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]model.LiveIngest{}
	for _, in := range ins {
		byID[in.ChannelID] = in
	}
	d := byID[2]
	if d.State != StateDeferred || d.Deferred == nil || d.Deferred.Cause != DeferYielded || !slices.Equal(d.Reasons, []string{ReasonPermanent}) ||
		d.ChannelName != "Testsender" || d.Number != 2 {
		t.Fatalf("deferred row %+v", d)
	}
	if r := byID[1]; r.State != StateRunning || !slices.Equal(r.Reasons, []string{ReasonPermanent}) || r.Viewers != 0 {
		t.Fatalf("running row %+v", r)
	}
	only, _ := e.s.Ingests(t.Context(), model.LiveIngestQuery{States: []string{StateDeferred}})
	if len(only) != 1 || only[0].ChannelID != 2 {
		t.Fatalf("filtered %+v", only)
	}
}

// TestReceptionCapRaised: a channel deferred for capacity comes back after a raised cap without
// any other request, once the criterion held for 60 s.
func TestReceptionCapRaised(t *testing.T) {
	e := rcpNew(t, 3, 2)
	e.rcpFill(1, 2, 3)
	if d := e.deferral(3); d == nil || d.Cause != DeferCapacity {
		t.Fatalf("deferral %+v", e.s.Deferrals())
	}
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 3 })
	e.s.Reconcile(nil)
	e.tick(time.Second)
	e.tick(30 * time.Second)
	if e.running()[3] != nil {
		t.Fatal("back before 60 s")
	}
	e.tick(30 * time.Second)
	e.settle()
	if got := e.running()[3]; !slices.Equal(got, []string{ReasonPermanent}) {
		t.Fatalf("channel 3: %v", got)
	}
}
