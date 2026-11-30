package live

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// checkMarks are the stored checks of a fake monitorStore.
type checkMarks struct {
	mu   sync.Mutex
	m    map[int64]checkMark
	fail error // of the next writes
}

func (s *checkMarks) list() []checkMark {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.m))
}

func (s *checkMarks) save(m checkMark) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	if s.m == nil {
		s.m = map[int64]checkMark{}
	}
	s.m[m.id] = m
	return nil
}

func (s *checkMarks) drop(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
	return s.fail
}

// checkChannels are the channels ids whose source is not known beforehand.
func checkChannels(ids []int64) []checkChannel {
	out := make([]checkChannel, 0, len(ids))
	for _, id := range ids {
		out = append(out, checkChannel{id: id})
	}
	return out
}

// chkStore is a monitorStore with fixed favourites; sourceOf names the source of a channel.
type chkStore struct {
	favs, all []int64
	sourceOf  func(id int64) int64
	marks     checkMarks
}

func (*chkStore) trackFlags(context.Context, int64) (bool, bool, error) { return false, false, nil }

func (f *chkStore) list(ids []int64) []checkChannel {
	out := checkChannels(ids)
	for i := range out {
		if f.sourceOf != nil {
			out[i].source = f.sourceOf(out[i].id)
		}
	}
	return out
}

func (f *chkStore) favorites(context.Context) ([]checkChannel, error) { return f.list(f.favs), nil }
func (f *chkStore) channels(context.Context) ([]checkChannel, error)  { return f.list(f.all), nil }

func (f *chkStore) checks(context.Context) ([]checkMark, error)    { return f.marks.list(), nil }
func (f *chkStore) saveCheck(_ context.Context, m checkMark) error { return f.marks.save(m) }
func (f *chkStore) dropCheck(_ context.Context, channelID int64) error {
	return f.marks.drop(channelID)
}

// chkDone waits until no check runs and its stream is gone.
func (e *rcpEnv) chkDone() {
	e.t.Helper()
	c := e.s.mon.(*monitor).chk
	rcpEventually(e.t, "the check is done", func() bool {
		if c.busy.Load() {
			return false
		}
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		for _, st := range e.s.streams {
			if st.ending {
				return false
			}
		}
		return true
	})
}

// chkEnv is a reception environment with n channels, channel i on source i, whose checks are
// counted; favs are the favourites. The server started more than ten minutes ago, so its sources
// may be checked.
func chkEnv(t *testing.T, n int, favs ...int64) (e *rcpEnv, run func(ticks int), got func() map[int64]int) {
	t.Helper()
	e = rcpNew(t, n, 8)
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 6 })
	var mu sync.Mutex
	checked := map[int64]int{}
	e.s.k.mon.store = &chkStore{favs: favs}
	e.s.k.mon.observe = func(ch int64, kind, _ string) {
		if kind == EventCheckOK || kind == EventCheckFailed {
			mu.Lock()
			checked[ch]++
			mu.Unlock()
		}
	}
	e.s.mon.(*monitor).chk.byID = true
	e.clock.Add(int64(10 * time.Minute))
	run = func(ticks int) {
		for range ticks {
			e.tick(6 * time.Second)
			e.chkDone()
		}
	}
	return e, run, func() map[int64]int {
		mu.Lock()
		defer mu.Unlock()
		return maps.Clone(checked)
	}
}

// TestCheckCapRotates (review of stage 3, S1): at most checkCap checks in any
// idle_check_hours, the one checked longest ago first, so every favourite gets its turn; with the
// other channels turned on each of the two has half of the cap, so neither takes all turns. The
// order of channels never checked differs between two starts of the server.
func TestCheckCapRotates(t *testing.T) {
	e, run, got := chkEnv(t, 5, 1, 2, 3, 4, 5)
	e.s.k.mon.checkCap = 2
	for _, want := range []map[int64]int{{1: 1, 2: 1}, {1: 1, 2: 1, 3: 1, 4: 1}, {1: 2, 2: 1, 3: 1, 4: 1, 5: 1}} {
		run(20)
		if g := got(); !maps.Equal(g, want) {
			t.Fatalf("checks %v, want %v", g, want)
		}
		e.clock.Add(int64(6 * time.Hour))
	}

	// Turned on while the favourites used up the cap of the interval: the others wait.
	c := e.s.mon.(*monitor).chk
	e.s.k.mon.checkCap = 20
	e.s.k.mon.checkNight = [2]int{0, 24}
	c.cfg.CheckOthers, c.favs, c.others = true, nil, []checkChannel{{id: 1}}
	clear(c.last)
	clear(c.notBefore)
	for id := int64(101); id <= 120; id++ {
		c.last[id] = checkMark{id: id, at: e.now(), why: checkFavorite}
	}
	if _, ok := c.next(e.now(), c.view(e.now())); ok {
		t.Fatal("more than 20 checks in an interval after the other channels were turned on")
	}
	if _, ok := c.next(e.now().Add(6*time.Hour), c.view(e.now())); !ok {
		t.Fatal("no check of another channel after the interval")
	}
	if f, o := c.capOf(checkFavorite), c.capOf(checkOther); f != 10 || o != 10 {
		t.Fatalf("caps %d and %d", f, o)
	}
	order := func() (out []bool) {
		x := newChecker(e.s.mon.(*monitor))
		for id := int64(1); id < 64; id++ {
			out = append(out, x.before(id, id+1))
		}
		return out
	}
	if slices.Equal(order(), order()) {
		t.Fatal("the same order after each start of the server")
	}
}

// TestCheckSourceGap (review of stage 3, S1): at least 10 minutes between two checks of favourites
// at one source; the channel that waits keeps its turn. A check before a window does not wait:
// five channels of one source are all checked in the 30 minutes before it.
func TestCheckSourceGap(t *testing.T) {
	e, run, got := chkEnv(t, 2, 1, 2)
	e.res.chans[2].entries[0].SourceID = 1
	run(95) // 9.5 minutes
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("checks within the gap: %v", g)
	}
	run(10)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1, 2: 1}) {
		t.Fatalf("checks after the gap: %v", g)
	}

	e, run, got = chkEnv(t, 5)
	e.store.set(func(p *receptionPlan) { // rcpStart is Monday 12:00
		p.Schedules[5] = Schedule{ID: 5, Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 127, Start: 12*60 + 25, End: 13 * 60}}}
	})
	for id := int64(1); id <= 5; id++ {
		e.res.chans[id].entries[0].SourceID = 1
		e.store.strategy(id, StrategyScheduled, 5)
	}
	e.s.Reconcile(nil)
	run(100)
	if g := got(); len(g) != 5 {
		t.Fatalf("checked before the window: %v, want all five channels of the source", g)
	}
}

// TestCheckFavoriteWithoutSession is streaming 9.5 rule 1 and 15 LA-13, «Favoriten irgendeines
// Profils»: the favourite of a profile that never had a live session is checked (the query on a
// migrated database).
func TestCheckFavoriteWithoutSession(t *testing.T) {
	db := openDB(t)
	for _, q := range []string{
		`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (1, 'A', 'a', 'a', 0, 0)`,
		`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'r@example.invalid', 'x', 'user', 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (7, 1, 'P', 18, 1, 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (7, 1, 0, 1)`,
	} {
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	e, run, got := chkEnv(t, 1)
	st := sqlMonitorStore{q: liveq.New(db.Read), w: liveq.New(db.Write)}
	if favs, err := st.favorites(t.Context()); err != nil || len(favs) != 0 {
		t.Fatalf("a favourite without a stream: %v %v, want nothing to check", favs, err)
	}
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, enabled, created_at, updated_at) VALUES (3, 'single', 'Q', 'v1:x', 1, 0, 0),
			(4, 'single', 'R', 'v1:x', 0, 0, 0)`,
		`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc, state, state_since,
			seen_at, created_at, updated_at) VALUES (1, 4, 1, 'n', 'n', 'http', 'v1:x', 'ok', 1, 1, 1, 1),
			(1, 3, 2, 'n', 'n', 'http', 'v1:x', 'ok', 1, 1, 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for name, list := range map[string]func(context.Context) ([]checkChannel, error){"favourites": st.favorites, "channels": st.channels} {
		if got, err := list(t.Context()); err != nil || !slices.Equal(got, []checkChannel{{id: 1, source: 3}}) {
			t.Fatalf("%s %v %v, want channel 1 on the enabled source 3", name, got, err)
		}
	}
	e.res.chans[1].entries[0].SourceID = 3
	e.s.k.mon.store = st
	run(3)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("checks %v, want one of the favourite of a profile without a session", g)
	}
	// The check is stored; one taken back is the one before or none.
	marks, err := st.checks(t.Context())
	if err != nil || len(marks) != 1 || marks[0].id != 1 || marks[0].why != checkFavorite || e.now().Sub(marks[0].at) > time.Minute {
		t.Fatalf("stored checks %+v %v", marks, err)
	}
	if err := st.saveCheck(t.Context(), checkMark{id: 1, at: rcpStart, why: checkOther}); err != nil {
		t.Fatal(err)
	}
	if marks, err = st.checks(t.Context()); err != nil || len(marks) != 1 || !marks[0].at.Equal(rcpStart) || marks[0].why != checkOther {
		t.Fatalf("stored checks %+v %v", marks, err)
	}
	if err := st.dropCheck(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if marks, err = st.checks(t.Context()); err != nil || len(marks) != 0 {
		t.Fatalf("stored checks %+v %v", marks, err)
	}
}

// TestCheckFavoritesFlood (review of stage 3, S1): a viewer marks every channel as a favourite, all
// of one source or spread over many. The cap and the gap alone bound the connections: 20 in any
// idle_check_hours, so 20 in any 24 hours with the factory value 24 and 80 with 6, and at one
// source at least 10 minutes apart.
func TestCheckFavoritesFlood(t *testing.T) {
	for name, c := range map[string]struct {
		sources int64
		hours   int
		want    int
	}{
		"one source, 24 h":   {1, 24, 20},
		"many sources, 24 h": {120, 24, 20},
		"many sources, 6 h":  {120, 6, 80},
	} {
		t.Run(name, func(t *testing.T) {
			const channels = 120
			favs := make([]int64, channels)
			for i := range favs {
				favs[i] = int64(i + 1)
			}
			e, _, _ := chkEnv(t, channels, favs...)
			e.res.setConfig(func(cfg *model.LiveConfig) { cfg.IdleCheckHours = c.hours })
			e.s.k.mon.store = &chkStore{favs: favs, sourceOf: func(id int64) int64 { return 1 + id%c.sources }}
			for _, id := range favs {
				e.res.chans[id].entries[0].SourceID = 1 + id%c.sources
			}
			chk := e.s.mon.(*monitor).chk
			start := e.now()
			at, perSource := []time.Time{}, map[int64]time.Time{}
			for e.now().Sub(start) < 50*time.Hour {
				before := e.connects.Load()
				e.tick(time.Minute)
				e.chkDone()
				if e.connects.Load()-before > 1 {
					t.Fatal("two connections of one check")
				}
				if e.connects.Load() > before {
					at = append(at, e.now())
				}
				for src, last := range chk.sourceAt {
					if prev, ok := perSource[src]; ok && last.After(prev) && last.Sub(prev) < 10*time.Minute {
						t.Fatalf("source %d checked %v after the last check", src, last.Sub(prev))
					}
					perSource[src] = last
				}
			}
			if most := mostWithin(at, 24*time.Hour); most != c.want {
				t.Fatalf("at most %d connections within 24 hours, want %d", most, c.want)
			}
		})
	}
}

// mostWithin returns the most of the times at (in order) that fall into any span of d.
func mostWithin(at []time.Time, d time.Duration) (most int) {
	from := 0
	for i, t := range at {
		for t.Sub(at[from]) >= d {
			from++
		}
		most = max(most, i-from+1)
	}
	return most
}

// TestCheckSourcesTakeTurns (second review of stage 3, finding 9): 899 favourites of one source and
// one of another. The gap of the first source takes no turn of the second: its favourite is checked
// within its first minutes, and two large sources take turns.
func TestCheckSourcesTakeTurns(t *testing.T) {
	const channels = 900
	favs := make([]int64, channels)
	for i := range favs {
		favs[i] = int64(i + 1)
	}
	second := func(id int64) bool { return id == channels }
	source := func(id int64) int64 {
		if second(id) {
			return 2
		}
		return 1
	}
	e, _, got := chkEnv(t, channels, favs...)
	e.s.k.mon.store = &chkStore{favs: favs, sourceOf: source}
	for _, id := range favs {
		e.res.chans[id].entries[0].SourceID = source(id)
	}
	for range 30 {
		e.tick(6 * time.Second)
		e.chkDone()
	}
	if g := got(); g[channels] != 1 || len(g) != 2 {
		t.Fatalf("after three minutes: %v, want one check at each source", g)
	}

	second = func(id int64) bool { return id%2 == 0 }
	e, _, got = chkEnv(t, channels, favs...)
	e.s.k.mon.store = &chkStore{favs: favs, sourceOf: source}
	for _, id := range favs {
		e.res.chans[id].entries[0].SourceID = source(id)
	}
	for range 35 {
		e.tick(time.Minute)
		e.chkDone()
	}
	n := map[int64]int{}
	for id := range got() {
		n[source(id)]++
	}
	if n[1] < 3 || n[1] != n[2] {
		t.Fatalf("checks per source after 35 minutes: %v, want as many at both", n)
	}
}

// TestCheckAfterStart (second review of stage 3, finding 6): for 10 minutes after the start of the
// server no favourite is checked at any source, and a check before a window waits for a minute. A
// check whose mark cannot be stored does not run.
func TestCheckAfterStart(t *testing.T) {
	e := rcpNew(t, 2, 8)
	st := &chkStore{favs: []int64{1}}
	e.s.k.mon.store = st
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 24 })
	e.store.set(func(p *receptionPlan) { // rcpStart is Monday 12:00
		p.Schedules[5] = Schedule{ID: 5, Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 127, Start: 12*60 + 25, End: 13 * 60}}}
	})
	e.store.strategy(2, StrategyScheduled, 5)
	checked := func() []int64 {
		var out []int64
		for _, m := range st.marks.list() {
			out = append(out, m.id)
		}
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		until time.Duration
		want  []int64
	}{
		{59 * time.Second, nil},
		{2 * time.Minute, []int64{2}},
		{10*time.Minute - time.Second, []int64{2}},
		{11 * time.Minute, []int64{1, 2}},
	} {
		for e.now().Sub(rcpStart) < c.until {
			e.tick(time.Second)
			e.chkDone()
		}
		if got := checked(); !slices.Equal(got, c.want) {
			t.Fatalf("%v after the start: checked %v, want %v", c.until, got, c.want)
		}
	}

	e, run, got := chkEnv(t, 1, 1)
	broken := &chkStore{favs: []int64{1}, marks: checkMarks{fail: errors.New("disk full")}}
	e.s.k.mon.store = broken
	run(105)
	if g := got(); len(g) != 0 || e.connects.Load() != 0 {
		t.Fatalf("%d connections without a stored mark: %v", e.connects.Load(), g)
	}
	broken.marks.mu.Lock()
	broken.marks.fail = nil
	broken.marks.mu.Unlock()
	run(105)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("after the store works again: %v", g)
	}
}

// TestCheckWindowInsteadOfFavourite (AK-L-092, 05 9.5 rule 1): a favourite with a daily window is
// checked once a day, before its window, not as a favourite as well. When the check before the
// window does not come for two days, because its source is received from each time, the channel
// gets one as a favourite.
func TestCheckWindowInsteadOfFavourite(t *testing.T) {
	e, _, _ := chkEnv(t, 2, 1)
	e.res.setConfig(func(c *model.LiveConfig) { c.IdleCheckHours = 24 })
	e.store.set(func(p *receptionPlan) {
		p.Schedules[5] = Schedule{ID: 5, Zone: time.UTC, Windows: []ScheduleWindow{{Weekdays: 127, Start: 20 * 60, End: 21 * 60}}}
	})
	e.store.strategy(1, StrategyScheduled, 5)
	e.res.chans[2].entries[0].SourceID = 1
	st := e.s.k.mon.store.(*chkStore)
	var marks []checkMark
	step := func() {
		e.tick(time.Minute)
		e.chkDone()
		if l := st.marks.list(); len(l) > 0 && (len(marks) == 0 || !l[0].at.Equal(marks[len(marks)-1].at)) {
			marks = append(marks, l[0])
		}
	}
	for e.now().Before(rcpStart.Add(4 * 24 * time.Hour)) {
		step()
	}
	if len(marks) != 4 {
		t.Fatalf("checks in four days: %+v, want one a day", marks)
	}
	for _, m := range marks {
		if m.why != checkSchedule || m.at.UTC().Hour() != 19 || m.at.UTC().Minute() < 30 {
			t.Fatalf("check %+v, want one before the window at 20:00", m)
		}
	}
	marks = marks[len(marks)-1:]
	for e.now().Before(rcpStart.Add(8*24*time.Hour)) && len(marks) == 1 {
		switch t := e.now().UTC(); {
		case t.Hour() == 19 && t.Minute() == 0:
			v := e.viewer(2, "v")
			for range 59 {
				step()
			}
			v.Release(EndOther)
			e.gone(2)
		}
		step()
	}
	if len(marks) != 2 || marks[1].why != checkFavorite || marks[1].at.Sub(marks[0].at) < 48*time.Hour {
		t.Fatalf("checks while the source is received from before each window: %+v", marks)
	}
}

// TestCheckGivesWay (review of stage 3, H1, S1; AK-L-092): a check that gives way to a viewer is no
// result. Its connection counts, so the channel is not checked again before the interval passed.
// One that gave way before it connected is taken back: the channel keeps its turn.
func TestCheckGivesWay(t *testing.T) {
	e, run, got := chkEnv(t, 2, 1)
	e.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 1 })
	e.setMode(1, "wait")
	e.tick(6 * time.Second)
	rcpEventually(t, "the check connects", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		st := e.s.streams[1]
		return st != nil && !st.since.IsZero()
	})
	h := e.viewer(2, "s2")
	e.gone(1)
	run(5)
	if g := got(); len(g) != 0 {
		t.Fatalf("a check that gave way is a result: %v", g)
	}
	h.Release(EndOther)
	e.gone(2)
	e.setMode(1, "")
	run(105)
	if g := got(); len(g) != 0 {
		t.Fatalf("a second connection within the interval: %v", g)
	}
	e.clock.Add(int64(6 * time.Hour))
	run(2)
	if g := got(); !maps.Equal(g, map[int64]int{1: 1}) {
		t.Fatalf("after the interval: %v, want one check of channel 1", g)
	}

	c := e.s.mon.(*monitor).chk
	before := c.last[1]
	undo, err := c.note(t.Context(), candidate{checkChannel: checkChannel{id: 1}, why: checkFavorite}, 1, e.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	undo()
	if st := e.s.k.mon.store.(*chkStore); c.last[1] != before || !slices.Equal(st.marks.list(), []checkMark{before}) {
		t.Fatalf("a check taken back: %+v, stored %+v, want %+v", c.last[1], st.marks.list(), before)
	}
}

// TestCheckZone (review of stage 3, L6): the night window of the checks counts in the zone of the
// job windows of the server, not in the zone of the process.
func TestCheckZone(t *testing.T) {
	z := time.FixedZone("Jobs", -5*3600)
	s := New(Options{Resolver: newFakeRes(), Location: func() *time.Location { return z }})
	if got := s.mon.(*monitor).chk.zone(); got != z {
		t.Fatalf("zone of the night window %v, want the zone of the job windows", got)
	}
}

// TestCheckNotBesideReceivedSource (third review of stage 3, N8; AK-L-092): a check decides that its
// source is not received from, then writes its mark. A viewer who starts on that source meanwhile
// keeps the check away: the start of the check asks once more under the lock, and nothing of the
// check connects.
func TestCheckNotBesideReceivedSource(t *testing.T) {
	e := rcpNew(t, 2, 8)
	e.res.chans[2].entries[0].SourceID = 1
	v := e.viewer(1, "v")
	defer v.Release(EndOther)
	if _, err := e.s.acquireKind(t.Context(), 2, holdCheck, checkOwner); !errors.Is(err, ErrPrecautionRefused) {
		t.Fatalf("a check beside the viewer of its source: %v, want it refused", err)
	}
	if got := e.running(); got[2] != nil {
		t.Fatalf("channel 2 runs: %v", got)
	}
}
