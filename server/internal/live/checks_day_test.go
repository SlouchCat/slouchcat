package live

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/store"
)

// dayLists serves the list of each source by its address.
type dayLists map[string]string

func (l dayLists) Get(_ context.Context, r catalog.Request) (*catalog.Response, error) {
	return &catalog.Response{Body: io.NopCloser(strings.NewReader(l[r.URL])), ContentType: "audio/x-mpegurl"}, nil
}

// dayConn is one connection of a check.
type dayConn struct {
	channel, source int64
	from, to        time.Time
}

// dayEnv is the live service on a migrated database with the real catalogue, resolver, reception and
// stores, under a set clock. Its receivers connect nowhere and record who connects.
type dayEnv struct {
	t     *testing.T
	db    *store.DB
	cat   *catalog.Service
	s     *Service
	clock atomic.Int64

	mu     sync.Mutex
	checks []*dayConn // the connections of checks
	others int        // the connections of everybody else
	hang   map[int64]bool
}

func (e *dayEnv) now() time.Time { return time.Unix(0, e.clock.Load()).UTC() }

type dayReceiver struct {
	e *dayEnv
	o ingest.Options
}

func (dayReceiver) Site() string { return "" }

func (r dayReceiver) Run(ctx context.Context, h *hub.Hub) error {
	r.o.Events.Connect()
	conn := &dayConn{from: r.e.now()}
	r.e.s.mu.Lock()
	check := false
	for id, st := range r.e.s.streams {
		if st.hub == h {
			conn.channel, conn.source = id, st.cur.SourceID
			check = slices.Equal(st.reasonsLocked(), []string{ReasonCheck})
		}
	}
	r.e.s.mu.Unlock()
	r.e.mu.Lock()
	hang := r.e.hang[conn.channel]
	if check {
		r.e.checks = append(r.e.checks, conn)
	} else {
		r.e.others++
	}
	r.e.mu.Unlock()
	defer func() {
		r.e.mu.Lock()
		conn.to = r.e.now()
		r.e.mu.Unlock()
	}()
	if !hang {
		r.o.Events.FirstByte()
		r.o.Events.Running()
	}
	<-ctx.Done()
	return &ingest.Error{Code: ingest.CodeStopped}
}

// start starts the server: what is only in memory begins anew.
func (e *dayEnv) start() {
	k := defaultKnobs()
	k.mon.checkZone = time.UTC
	e.s = New(Options{Resolver: NewCatalogResolver(e.cat, e.db), DB: e.db, Logger: slog.New(slog.DiscardHandler), knobs: &k, Now: e.now,
		newReceiver: func(_ *ingest.Client, _ ingest.Target, o ingest.Options) (ingest.Receiver, error) {
			return dayReceiver{e: e, o: o}, nil
		}})
}

func (e *dayEnv) stop() {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := e.s.Shutdown(ctx); err != nil {
		e.t.Fatal(err)
	}
}

// tick moves the clock on by d, runs one tick of the reception clock and waits for the check it
// started, unless that one hangs.
func (e *dayEnv) tick(d time.Duration) {
	e.t.Helper()
	e.clock.Add(int64(d))
	e.s.clockTick(e.t.Context(), e.now())
	rcpEventually(e.t, "the check is done", func() bool {
		e.mu.Lock()
		hangs := slices.ContainsFunc(e.checks, func(c *dayConn) bool { return c.to.IsZero() && e.hang[c.channel] })
		e.mu.Unlock()
		if hangs {
			return true
		}
		if e.s.mon.(*monitor).chk.busy.Load() {
			return false
		}
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		for _, st := range e.s.streams {
			if st.ending || !st.isReady() {
				return false
			}
		}
		return true
	})
}

func (e *dayEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Write.ExecContext(e.t.Context(), q, args...); err != nil {
		e.t.Fatalf("%s: %v", q, err)
	}
}

// Parts of the catalogue of TestCheckWholeDay.
const (
	dayBig      = 1 // a list of 10'000 channels
	daySmall    = 2 // 40 channels, some with a schedule
	dayResting  = 3 // its precautionary reception rests
	dayReceived = 4 // a viewer watches a channel of it
)

// TestCheckWholeDay is AK-L-092 as a whole day, or rather two, under a set clock: on a migrated
// database with the factory settings, with lists imported by the catalogue, the checks go over
// several restarts of the server: one in the middle of a check, a loop of one a minute, and one every
// 14 minutes for hours. It checks every number of the criterion:
//
//   - at most one check at a time, at least 5 s between two;
//   - 0 check connections to a source that is received from, 0 to one whose precautionary reception
//     rests;
//   - a list of 10'000 channels is not checked one after the other: the checks in any 24 hours are
//     at most the channels that deserve one, and no channel is checked twice in any 24 hours, also
//     with the other channels turned on;
//   - the import checks nothing.
//
// With 6 hours set by hand the same check of the numbers finds a favourite that is checked up to
// four times a day, so it can tell. Not here: «jede höchstens 10 s», which 05 9.5 and 04 5.3 replace
// by the deadlines of the start (TestCheckFailure), and channels with a recording (stage 5).
//
// Each case has its own database, service and set clock and waits for nothing real, so the cases run
// in parallel, beside the other tests of the package (the case of 10'000 channels alone takes half a
// minute under -race).
func TestCheckWholeDay(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		others   bool
		hours    int // 0: the factory value
		channels int // of the big list
		breaks   bool
	}{
		"factory settings":             {channels: 10_000},
		"with the other channels":      {channels: 60, others: true},
		"6 hours set by hand break it": {channels: 60, hours: 6, breaks: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, eligible := newDayEnv(t, c.channels)
			if c.others || c.hours != 0 {
				u := model.LiveConfigUpdate{CheckOthers: &c.others}
				if c.hours != 0 {
					u.IdleCheckHours = &c.hours
				}
				if _, err := e.cat.UpdateConfig(t.Context(), u); err != nil {
					t.Fatal(err)
				}
			}
			if c.others {
				eligible = c.channels + 40 // every channel of the sources that can be checked
			}
			e.days()

			e.mu.Lock()
			defer e.mu.Unlock()
			var at []time.Time
			perChannel := map[int64][]time.Time{}
			for i, x := range e.checks {
				at = append(at, x.from)
				perChannel[x.channel] = append(perChannel[x.channel], x.from)
				if x.source == dayResting || x.source == dayReceived || x.source == 0 {
					t.Errorf("a check connected to source %d", x.source)
				}
				if x.to.IsZero() {
					t.Errorf("a check of channel %d never ended", x.channel)
				}
				if i > 0 && x.from.Sub(e.checks[i-1].to) < 5*time.Second {
					t.Errorf("a check %v after the one before", x.from.Sub(e.checks[i-1].to))
				}
			}
			day := mostWithin(at, 24*time.Hour)
			twice := 0
			for _, times := range perChannel {
				twice = max(twice, mostWithin(times, 24*time.Hour))
			}
			t.Logf("%d checks of %d channels, at most %d in 24 hours (%d channels deserve one), at most %d of one channel",
				len(at), len(perChannel), day, eligible, twice)
			if c.breaks {
				if twice != 4 || day <= eligible {
					t.Errorf("with 6 hours: at most %d checks in 24 hours for %d channels, %d of one channel; want more than the channels and 4 of one",
						day, eligible, twice)
				}
				return
			}
			if day > eligible || twice > 1 {
				t.Errorf("at most %d checks in 24 hours for %d channels that deserve one, %d of one channel", day, eligible, twice)
			}
			if len(at) < 2*dayFavorites {
				t.Errorf("%d checks in two days: the favourites are not checked", len(at))
			}
			if !c.others && len(perChannel) > eligible {
				t.Errorf("%d channels were checked, %d deserve it", len(perChannel), eligible)
			}
		})
	}
}

// dayFavorites is the number of favourites that can be checked (one is marked later, in days),
// dayScheduled the number of channels with two windows a day; one channel is both.
const (
	dayFavorites = 5
	dayScheduled = 3
)

// newDayEnv imports the lists, makes sure that the import checks nothing, and chooses the channels
// that deserve a check; it returns their number.
func newDayEnv(t *testing.T, channels int) (*dayEnv, int) {
	t.Helper()
	e := &dayEnv{t: t, db: openDB(t), hang: map[int64]bool{}}
	e.clock.Store(rcpStart.UnixNano()) // Monday 12:00 UTC
	keys, err := secrets.Load(t.TempDir(), discardViewerLog())
	if err != nil {
		t.Fatal(err)
	}
	lists := dayLists{}
	for id, n := range map[int]int{dayBig: channels, daySmall: 40, dayResting: 5, dayReceived: 5} {
		var b strings.Builder
		b.WriteString("#EXTM3U\n")
		for i := range n {
			fmt.Fprintf(&b, "#EXTINF:-1,Fiktiv %d-%05d\nhttp://sender%d.invalid/%d.ts\n", id, i, id, i)
		}
		lists[fmt.Sprintf("http://liste%d.invalid/%d.m3u", id, id)] = b.String()
	}
	e.cat = catalog.New(e.db, keys, catalog.Options{CacheDir: t.TempDir(), Fetcher: lists, Now: e.now, Logger: discardViewerLog(),
		LocalTarget: func(string) bool { return false }})
	e.start()
	t.Cleanup(func() { e.stop() })
	e.tick(30 * time.Minute) // the waits after the start are over
	for id := dayBig; id <= dayReceived; id++ {
		kind, name, u := "m3u_url", fmt.Sprintf("Fiktivquelle %d", id), fmt.Sprintf("http://liste%d.invalid/%d.m3u", id, id)
		src, err := e.cat.CreateSource(t.Context(), model.LiveSourceWrite{Kind: &kind, Name: &name, URL: &u})
		if err != nil || src.ID != int64(id) {
			t.Fatalf("source %d: %+v %v", id, src, err)
		}
		if _, err := e.cat.RunImport(t.Context(), src.ID, "manual"); err != nil {
			t.Fatal(err)
		}
		e.s.Reconcile(nil)
		e.tick(10 * time.Minute)
	}
	for range 12 {
		e.tick(10 * time.Minute)
	}
	if n := len(e.checks) + e.others; n != 0 {
		t.Fatalf("%d connections after the import without a channel that deserves a check", n)
	}

	// The favourites of two profiles: four that can be checked (one with a schedule), and two each
	// of the source that rests and of the one that is received from.
	e.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'r@example.invalid', 'x', 'user', 1, 1)`)
	e.exec(`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (7, 1, 'P', 18, 1, 1), (8, 1, 'Q', 18, 1, 1)`)
	for i, c := range []struct{ source, n int }{{dayBig, 0}, {dayBig, 1}, {dayBig, 2}, {daySmall, 0}, {dayResting, 0},
		{dayResting, 1}, {dayReceived, 1}, {dayReceived, 2}} {
		e.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, ?, 1)`, 7+i%2, e.channel(c.source, c.n), i)
	}
	e.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (7, ?, 99, 1)`, e.channel(dayBig, 1))
	// Two windows a day, an hour each: a channel is checked before the first that comes.
	e.exec(`INSERT INTO live_reception_schedules (id, name, tz, created_at, updated_at) VALUES (5, 'Fiktiv', 'UTC', 0, 0)`)
	e.exec(`INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES (5, 127, 480, 540), (5, 127, 1200, 1260)`)
	for n := range dayScheduled {
		e.exec(`UPDATE live_channels SET strategy = 'scheduled', schedule_id = 5 WHERE id = ?`, e.channel(daySmall, n))
	}
	e.s.Reconcile(nil)
	e.conditions()
	return e, dayFavorites + dayScheduled - 1
}

// channel returns the id of channel n of the list of a source.
func (e *dayEnv) channel(source, n int) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.Read.QueryRowContext(e.t.Context(), `SELECT channel_id FROM live_channel_streams WHERE source_id = ? AND name_in_source = ?`,
		source, fmt.Sprintf("Fiktiv %d-%05d", source, n)).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// conditions makes source dayResting rest and lets a viewer watch a channel of dayReceived.
func (e *dayEnv) conditions() {
	e.t.Helper()
	e.s.mu.Lock()
	e.s.sourceLocked(dayResting).restingUntil = e.now().Add(1000 * time.Hour)
	e.s.mu.Unlock()
	h, err := e.s.Acquire(e.t.Context(), e.channel(dayReceived, 0), "viewer")
	if err != nil {
		e.t.Fatal(err)
	}
	rcpEventually(e.t, "the viewer watches", func() bool { return h.st.isReady() })
}

// restart stops the server and starts it again; what it learned of a source is forgotten
// (E-28-69 (a)) and made anew.
func (e *dayEnv) restart() {
	e.t.Helper()
	e.stop()
	e.start()
	e.conditions()
}

// run ticks every 5 minutes for d: often enough for the 10 minutes of a source and the 30 before a
// window.
func (e *dayEnv) run(d time.Duration) {
	e.t.Helper()
	for end := e.now().Add(d); e.now().Before(end); {
		e.tick(min(5*time.Minute, end.Sub(e.now())))
	}
}

// days runs two days and more with every kind of restart.
func (e *dayEnv) days() {
	e.t.Helper()
	e.run(5 * time.Hour)
	// A restart in the middle of a check: it connected, so it counts.
	e.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (8, ?, 98, 1)`, e.channel(dayBig, 3))
	hang := e.channel(dayBig, 3)
	e.mu.Lock()
	e.hang[hang] = true
	e.mu.Unlock()
	open := func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return slices.ContainsFunc(e.checks, func(c *dayConn) bool { return c.channel == hang })
	}
	e.s.Reconcile(nil)
	for i := 0; !open(); i++ {
		if i == 30 {
			e.t.Fatal("the check that hangs does not start")
		}
		e.tick(2 * time.Minute)
		time.Sleep(5 * time.Millisecond)
	}
	e.restart()
	e.mu.Lock()
	clear(e.hang)
	e.mu.Unlock()
	e.run(time.Hour)
	for range 30 { // a loop of restarts, one a minute
		e.restart()
		e.tick(30 * time.Second)
		e.tick(30 * time.Second)
	}
	e.run(13 * time.Hour)
	for range 40 { // restarts every 14 minutes: just longer than the wait after the start
		e.restart()
		e.run(14 * time.Minute)
	}
	e.run(22 * time.Hour)
}
