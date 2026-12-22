package recording

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
)

// fakeLive is the TV service of the tests: channels, their programmes and the place of a request.
type fakeLive struct {
	mu         sync.Mutex
	channels   map[int64]live.RecordingChannel
	programmes map[int64][]live.ChannelProgramme
	away       bool
	asked      int  // how often the place was asked
	unloaded   bool // the channels are not loaded yet: no channel is known
}

func (f *fakeLive) ChannelProgrammes(_ context.Context, id int64, from, until time.Time) ([]live.ChannelProgramme, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []live.ChannelProgramme
	for _, p := range f.programmes[id] {
		if p.Start.Before(until) && p.End.After(from) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeLive) RecordingChannel(id int64) (live.RecordingChannel, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unloaded {
		return live.RecordingChannel{}, false
	}
	c, ok := f.channels[id]
	return c, ok
}

func (f *fakeLive) ChannelsLoaded() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.unloaded
}

// setLoaded lets the fake have loaded its channels or not.
func (f *fakeLive) setLoaded(loaded bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unloaded = !loaded
}

func (f *fakeLive) HomeOnlyChannels() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []int64{}
	for id, c := range f.channels {
		if c.OnlyHome {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (f *fakeLive) AtHome(*http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return !f.away
}

func (f *fakeLive) setChannel(id int64, c live.RecordingChannel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channels[id] = c
}

func (f *fakeLive) setProgrammes(id int64, p ...live.ChannelProgramme) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.programmes[id] = p
}

// askedCount returns how often the place of a request was asked.
func (f *fakeLive) askedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func (f *fakeLive) setAway(away bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.away = away
}

// fakeEngine is the engine of the tests. It holds no reception and writes nothing: it notes every
// call and lets a test decide what a run reports.
type fakeEngine struct {
	mu      sync.Mutex
	refuse  string    // Begin returns no run and this reason
	result  Result    // what a new run reports when it ends
	settle  Result    // what Settle reports
	onBegin func(Job) // runs inside Begin
	begins  []Job
	settles []Job
	runs    []*fakeRun
}

func (e *fakeEngine) Begin(_ context.Context, job Job) (Run, string) {
	e.mu.Lock()
	e.begins = append(e.begins, job)
	refuse, hook, res := e.refuse, e.onBegin, e.result
	e.mu.Unlock()
	if hook != nil {
		hook(job)
	}
	if refuse != "" {
		return nil, refuse
	}
	r := &fakeRun{job: job, res: res, done: make(chan struct{})}
	e.mu.Lock()
	e.runs = append(e.runs, r)
	e.mu.Unlock()
	return r, ""
}

func (e *fakeEngine) Settle(_ context.Context, job Job) Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settles = append(e.settles, job)
	return e.settle
}

func (e *fakeEngine) set(f func(e *fakeEngine)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(e)
}

// calls returns how often Begin and Settle were called.
func (e *fakeEngine) calls() (begins, settles int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.begins), len(e.settles)
}

func (e *fakeEngine) run(t *testing.T, i int) *fakeRun {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if i >= len(e.runs) {
		t.Fatalf("the engine has %d runs, want run %d", len(e.runs), i)
	}
	return e.runs[i]
}

// fakeRun is one run of the fake engine.
type fakeRun struct {
	job     Job
	mu      sync.Mutex
	res     Result
	written int
	stops   int
	once    sync.Once
	done    chan struct{}
	onStop  func() // runs in Stop before the run ends
}

func (r *fakeRun) Write() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.written++
}

func (r *fakeRun) Stop() {
	r.mu.Lock()
	r.stops++
	hook := r.onStop
	r.mu.Unlock()
	if hook != nil {
		hook()
	}
	r.once.Do(func() { close(r.done) })
}

func (r *fakeRun) Done() <-chan struct{} { return r.done }

func (r *fakeRun) Result() Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.res
}

// end lets the run end by itself with a reason.
func (r *fakeRun) end(reason string) {
	r.mu.Lock()
	r.res.Reason = reason
	r.mu.Unlock()
	r.once.Do(func() { close(r.done) })
}

func (r *fakeRun) setResult(res Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.res = res
}

func (r *fakeRun) counts() (written, stops int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.written, r.stops
}

// Profiles of the tests. Account 1 (owner) has the primary profile 10, a second profile 11 without
// an age limit, a profile 12 with the limit 12 and a profile 13 with the limit 6; account 2 (guest)
// has the primary profile 20.
const (
	pPrimary, pSecond, pTwelve, pSix, pGuest = 10, 11, 12, 13, 20
	chOne, chTwo, chHome                     = 1, 2, 3
)

// planEnv is a service with the fake TV service, a recording folder that is ok, 100 GiB of free
// space, three channels (the third of a source «Nur im Heimnetz») and the profiles above. The
// clock is time.Now, which a synctest bubble controls.
type planEnv struct {
	env
	t      *testing.T
	live   *fakeLive
	engine *fakeEngine
	free   *int64
	store  string
}

func newPlanEnv(t *testing.T, sandbox bool) *planEnv {
	t.Helper()
	e := &planEnv{env: newEnv(t, sandbox), t: t, engine: &fakeEngine{result: Result{Data: true}}}
	e.live = &fakeLive{channels: map[int64]live.RecordingChannel{
		chOne:  {Name: "Eins", Number: 1, Enabled: true},
		chTwo:  {Name: "Zwei", Number: 2, Enabled: true},
		chHome: {Name: "Daheim", Number: 3, Enabled: true, OnlyHome: true},
	}, programmes: map[int64][]live.ChannelProgramme{}}
	for _, q := range []string{
		`UPDATE accounts SET live_tv = 1, max_rating = 18`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, live_tv, created_at, updated_at) VALUES
			(10, 1, 'Haupt', 18, 1, 1, 1, 1), (11, 1, 'Zweit', 18, 0, 1, 1, 1), (12, 1, 'Zwoelf', 12, 0, 1, 1, 1),
			(13, 1, 'Sechs', 6, 0, 1, 1, 1), (20, 2, 'Gast', 18, 1, 1, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'stream', 'Quelle', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, created_at) VALUES
			(1, 1, 'eins', 'Eins', 'enc', 1), (2, 1, 'zwei', 'Zwei', 'enc', 1), (3, 1, 'daheim', 'Daheim', 'enc', 1)`,
	} {
		e.exec(q)
	}
	e.svc.now = time.Now
	free := int64(100) << 30
	e.free = &free
	e.svc.space = func(recstore.Folder, recstore.Env) (int64, int64, error) { return *e.free, 500 << 30, nil }
	e.svc.UseLive(e.live)
	st, err := e.svc.UpdateSettings(e.ctx, model.RecordingSettingsInput{Folder: &model.RecordingFolderInput{RootID: "c0", Rel: "tv"}})
	if err != nil || st.State != "ok" {
		t.Fatalf("recording folder: %+v, %v", st, err)
	}
	e.store = e.text(`SELECT value FROM settings WHERE key = 'recording.store'`)
	return e
}

// start starts the planner with the fake engine and stops it at the end of the test.
func (e *planEnv) start() {
	e.t.Helper()
	e.svc.Start(e.engine)
	e.t.Cleanup(e.svc.Stop)
}

func (e *planEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Write.ExecContext(e.ctx, query, args...); err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
}

func (e *planEnv) text(query string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := e.db.Write.QueryRowContext(e.ctx, query, args...).Scan(&s); err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
	return s.String
}

func (e *planEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.Write.QueryRowContext(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// session is the session of a profile of the tests with the TV right.
func session(profile int64) model.Session {
	account, limit := int64(1), 18
	switch profile {
	case pGuest:
		account = 2
	case pTwelve:
		limit = 12
	case pSix:
		limit = 6
	}
	return model.Session{
		Account: model.Account{ID: account, LiveTV: true, MaxRating: 18},
		Profile: model.Profile{ID: profile, AccountID: account, LiveTV: true, MaxRating: limit,
			IsPrimary: profile == pPrimary || profile == pGuest},
	}
}

// programme puts a programme on a channel of the fake TV service and returns it.
func (e *planEnv) programme(channel int64, title string, start time.Time, length time.Duration) live.ChannelProgramme {
	p := live.ChannelProgramme{Start: start.UTC().Truncate(time.Millisecond), Title: title}
	p.End = p.Start.Add(length)
	e.live.mu.Lock()
	e.live.programmes[channel] = append(e.live.programmes[channel], p)
	e.live.mu.Unlock()
	return p
}

// order orders a single recording of the programme for the profile and returns its public id.
func (e *planEnv) order(profile int64, channel int64, p live.ChannelProgramme) string {
	e.t.Helper()
	rec, created, err := e.svc.Create(e.ctx, nil, session(profile), model.RecordingInput{ChannelID: channel, ProgrammeStart: &p.Start})
	if err != nil || rec == nil || !created {
		e.t.Fatalf("order: %+v, created %v, %v", rec, created, err)
	}
	return rec.ID
}

// row is what the tests read of a recording.
type row struct {
	found                       bool
	id                          int64
	state, reason, store, rel   string
	started, ended              int64
	bytes, duration, missing    int64
	seams                       int
	whole                       bool
	windowStart, windowEnd      int64
	airStart, airEnd, updatedAt int64
}

func (e *planEnv) row(publicID string) row {
	e.t.Helper()
	var r row
	var reason, store, rel sql.NullString
	var started, ended sql.NullInt64
	err := e.db.Write.QueryRowContext(e.ctx, `SELECT id, state, reason, store_id, rel_path, started_at, ended_at, bytes, duration_ms,
		missing_ms, seams, whole_programme, window_start, window_end, air_start, air_end, updated_at FROM recordings WHERE public_id = ?`, publicID).
		Scan(&r.id, &r.state, &reason, &store, &rel, &started, &ended, &r.bytes, &r.duration, &r.missing, &r.seams, &r.whole,
			&r.windowStart, &r.windowEnd, &r.airStart, &r.airEnd, &r.updatedAt)
	if err == sql.ErrNoRows {
		return r
	}
	if err != nil {
		e.t.Fatal(err)
	}
	r.found, r.reason, r.store, r.rel, r.started, r.ended = true, reason.String, store.String, rel.String, started.Int64, ended.Int64
	return r
}

// insert adds a recording by SQL, as a database of an earlier run of the server holds it: a single
// recording of the primary profile on channel 1 with the window given, with the columns set
// overridden. It returns the public id.
func (e *planEnv) insert(n int, state string, windowStart, windowEnd time.Time, set map[string]any) string {
	e.t.Helper()
	id, err := recstore.NewKey()
	if err != nil {
		e.t.Fatal(err)
	}
	cols := map[string]any{
		"public_id": id, "account_id": 1, "profile_id": pPrimary, "kind": "single", "sandbox_origin": 0,
		"channel_id": chOne, "channel_name": "Eins", "home_only": 0,
		"programme_start": windowStart.Add(Lead).UnixMilli() + int64(n), "programme_end": windowEnd.Add(-Lag).UnixMilli(),
		"title": "Sendung", "air_start": windowStart.Add(Lead).UnixMilli(), "air_end": windowEnd.Add(-Lag).UnixMilli(),
		"window_start": windowStart.UnixMilli(), "window_end": windowEnd.UnixMilli(), "state": state,
		"created_at": 1, "updated_at": 1,
	}
	switch state {
	case model.RecordingWaiting:
		cols["reason"] = model.RecordingNoSlot
	case model.RecordingRunning:
		cols["store_id"], cols["started_at"] = e.store, windowStart.UnixMilli()
	}
	for k, v := range set {
		cols[k] = v
	}
	names, marks := "", ""
	args := []any{}
	for k, v := range cols {
		names, marks = names+", "+k, marks+", ?"
		args = append(args, v)
	}
	e.exec(`INSERT INTO recordings (`+names[2:]+`) VALUES (`+marks[2:]+`)`, args...)
	return id
}
