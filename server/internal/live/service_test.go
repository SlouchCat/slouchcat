package live

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/store/storetest"
)

// fakeRes is a Resolver over a fixed set of channels (the simulator in the livetest tests).
type fakeRes struct {
	mu    sync.Mutex
	chans map[int64]*fakeChan
	cfg   model.LiveConfig
	// calls counts the reads of Channel, fail makes them fail (the reception tests).
	calls map[int64]int
	fail  map[int64]error
	// gate holds a read of Channel back until it is closed (the preloading tests).
	gate map[int64]chan struct{}
	// read is called after a read of Entries, before the caller gets what it read.
	read func(id int64)
}

type fakeChan struct {
	ch      Channel
	entries []Entry
}

func newFakeRes() *fakeRes {
	return &fakeRes{chans: map[int64]*fakeChan{}, calls: map[int64]int{}, fail: map[int64]error{}, gate: map[int64]chan struct{}{}, cfg: model.LiveConfig{MaxIngests: 8, MaxSessions: 20,
		EffectiveRingBudgetMB: 512, GraceSeconds: 30, TranscodeSharePct: 50}}
}

func (r *fakeRes) Channel(_ context.Context, id int64) (Channel, error) {
	r.mu.Lock()
	r.calls[id]++
	if g := r.gate[id]; g != nil {
		r.mu.Unlock()
		<-g
		r.mu.Lock()
	}
	defer r.mu.Unlock()
	if err := r.fail[id]; err != nil {
		return Channel{}, err
	}
	c := r.chans[id]
	if c == nil {
		return Channel{}, model.ErrNotFound
	}
	return c.ch, nil
}

func (r *fakeRes) Entries(_ context.Context, id int64) ([]Entry, error) {
	r.mu.Lock()
	c, read := r.chans[id], r.read
	if c == nil {
		r.mu.Unlock()
		return nil, model.ErrNotFound
	}
	out := slices.Clone(c.entries)
	r.mu.Unlock()
	if read != nil {
		read(id)
	}
	return out, nil
}

func (r *fakeRes) Config(ctx context.Context) (model.LiveConfig, error) {
	if err := ctx.Err(); err != nil {
		return model.LiveConfig{}, err // like the query of the catalogue on a cancelled context
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg, nil
}

func (r *fakeRes) setConfig(fn func(*model.LiveConfig)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.cfg)
}

func (r *fakeRes) setVisible(id int64, v bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chans[id].ch.Visible = v
}

// setFail makes the reads of a channel fail with err (nil: they work again).
func (r *fakeRes) setFail(id int64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail[id] = err
}

// channelCalls returns how often Channel read the channel.
func (r *fakeRes) channelCalls(id int64) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[id]
}

// setEntries replaces the entries of a channel.
func (r *fakeRes) setEntries(id int64, es []Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chans[id].entries = es
}

// blockingReceiver connects nowhere and waits until its context ends.
type blockingReceiver struct{}

func (blockingReceiver) Run(ctx context.Context, _ *hub.Hub) error {
	<-ctx.Done()
	return &ingest.Error{Code: ingest.CodeStopped}
}
func (blockingReceiver) Site() string { return "" }

// offline returns a service whose receivers never connect, on channels 1 to n.
func offline(t *testing.T, n int, db *store.DB) (*Service, *fakeRes) {
	t.Helper()
	res := newFakeRes()
	for i := 1; i <= n; i++ {
		res.chans[int64(i)] = &fakeChan{ch: Channel{ID: int64(i), Name: "Testsender", Visible: true},
			entries: []Entry{{StreamID: int64(i), SourceID: int64(i), Rank: 1, RulesRev: 1, Site: "http://a.invalid:80"}}}
	}
	s := New(Options{Resolver: res, DB: db, Logger: slog.New(slog.DiscardHandler),
		newReceiver: func(*ingest.Client, ingest.Target, ingest.Options) (ingest.Receiver, error) {
			return blockingReceiver{}, nil
		}})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return s, res
}

// TestByteBudget is AK-L-074: a ring reserves the bitrate × ring length × 1.03; rings take at
// most three quarters of the budget together, a reservation over it is refused (no growth in
// place); the buffers of a transcode come from the rest; a ring grows only if the budget allows.
func TestByteBudget(t *testing.T) {
	if got := hub.Reservation(8_000_000, 15*time.Second); got < 15_449_000 || got > 15_450_000 {
		t.Fatalf("reservation of 8 Mbit/s over 15 s: %d", got)
	}
	if hub.RingLength(2*time.Second) != 15*time.Second || hub.RingLength(6*time.Second) != 24*time.Second ||
		hub.RingLength(12*time.Second) != 30*time.Second {
		t.Fatal("ring length")
	}
	s, res := offline(t, 5, nil)
	res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 64 })
	var holds []*Hold
	for i := 1; i <= 3; i++ {
		h, err := s.Acquire(t.Context(), int64(i), "s")
		if err != nil {
			t.Fatalf("ring %d: %v", i, err)
		}
		holds = append(holds, h)
	}
	_, err := s.Acquire(t.Context(), 4, "s")
	var ce *model.LiveCapacityError
	if !errors.As(err, &ce) {
		t.Fatalf("fourth ring over three quarters of 64 MiB: %v", err)
	}
	s.mu.Lock()
	_, rings := s.usageLocked()
	s.mu.Unlock()
	if float64(rings) > 0.75*float64(64<<20) {
		t.Fatalf("rings %d over three quarters", rings)
	}
	rel, err := s.ReserveBuffer(t.Context())
	if err != nil {
		t.Fatalf("first transcode buffer: %v", err)
	}
	if _, err := s.ReserveBuffer(t.Context()); !errors.Is(err, model.ErrLiveCapacity) {
		t.Fatalf("second transcode buffer: %v", err)
	}
	rel()
	rel()
	rel2, err := s.ReserveBuffer(t.Context())
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	rel2()
	s.mu.Lock()
	st := s.streams[1]
	big := st.ring + 10<<20
	if s.growLocked(st, big, s.limits) {
		t.Fatal("a ring grew over the budget")
	}
	if !s.growLocked(st, st.ring+1<<20, s.limits) {
		t.Fatal("a ring could not grow within the budget")
	}
	s.mu.Unlock()
	for _, h := range holds {
		h.Release(EndOther)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		_, rings = s.usageLocked()
		n := len(s.streams)
		s.mu.Unlock()
		if rings == 0 && n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("budget not given back: %d bytes, %d streams", rings, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := storetest.Open(context.Background(), store.Options{ConfigDir: t.TempDir(), Version: "test", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedLive(t *testing.T, db *store.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, created_at, updated_at) VALUES (1, 'single', 'Testquelle', 'v1:x', 0, 0)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (1, 'Testsender A', 'a', 'a', 0, 0)`,
	} {
		if _, err := db.Write.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
}

// TestEventsAndDiagnostics: the log keeps codes, numbers and a host (no address), lists newest
// first with filters, counts outages and reconnects of 7 days per hour and channel, writes
// «Zugang prüfen» to the source and prunes after 7 days.
func TestEventsAndDiagnostics(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	s, _ := offline(t, 1, db)
	s.ev.start()
	st := &stream{s: s, channelID: 1, cur: Entry{StreamID: 11, SourceID: 1, Site: "https://tv.example.invalid:8443"}}
	s.mu.Lock()
	s.event(st, "ingest_started", "", st.siteDetail())
	s.event(st, "disturbed", "dropped", st.siteDetail())
	s.event(st, "disturbed", "dropped", nil) // within the same second: dropped
	s.event(st, "reconnect", "dropped", map[string]any{"attempt": 1, "of": 5})
	src := s.sourceLocked(1)
	s.k.accessGap = 0
	s.accessRejectLocked(src, st, 1, s.now())
	s.accessRejectLocked(src, st, 1, s.now())
	s.mu.Unlock()
	flush(t, s)

	page, err := s.Events(t.Context(), model.LiveEventQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 || len(page.Items) != 4 {
		t.Fatalf("events %+v", page)
	}
	e := page.Items[len(page.Items)-1]
	if e.Kind != "ingest_started" || e.ChannelName != "Testsender A" || e.SourceName != "Testquelle" || e.Host != "tv.example.invalid" {
		t.Fatalf("oldest event %+v", e)
	}
	page, err = s.Events(t.Context(), model.LiveEventQuery{Kinds: []string{"reconnect", "access_check"}, ChannelID: 1})
	if err != nil || page.Total != 2 {
		t.Fatalf("filtered %+v %v", page, err)
	}
	var detail string
	if err := db.Read.QueryRowContext(t.Context(), `SELECT group_concat(detail, ' ') FROM live_stream_events`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc([]string{"https://", "8443", "/"}, func(x string) bool { return strings.Contains(detail, x) }) {
		t.Fatalf("detail holds more than a host: %s", detail)
	}

	d, err := s.Diagnostics(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if d.Outages != 1 || d.Reconnects != 1 || len(d.PerChannel) != 1 || d.PerChannel[0].Name != "Testsender A" ||
		d.PerChannel[0].Outages7d != 1 || d.PerChannel[0].LastError == "" {
		t.Fatalf("diagnostics %+v", d)
	}
	if h := d.Heat[6][time.Now().Hour()]; h != 1 || len(d.Heat) != 7 || len(d.Heat[0]) != 24 {
		t.Fatalf("heat %v", d.Heat)
	}
	if len(d.Sources) != 1 || d.Sources[0].AccessState != "check" || d.Sources[0].AccessRetryAt.IsZero() {
		t.Fatalf("sources %+v", d.Sources)
	}
	s.mu.Lock()
	s.accessOKLocked(src)
	s.mu.Unlock()
	flush(t, s)
	var state string
	var retry sql.NullInt64
	if err := db.Read.QueryRowContext(t.Context(), `SELECT access_state, access_retry_at FROM live_sources WHERE id = 1`).Scan(&state, &retry); err != nil {
		t.Fatal(err)
	}
	if state != "ok" || retry.Valid {
		t.Fatalf("access %s %v", state, retry)
	}

	old := time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	if err := liveq.New(db.Write).InsertLiveStreamEvent(t.Context(), liveq.InsertLiveStreamEventParams{At: old, Kind: "reconnect"}); err != nil {
		t.Fatal(err)
	}
	s.ev.prune(t.Context())
	page, _ = s.Events(t.Context(), model.LiveEventQuery{})
	if page.Total != 4 {
		t.Fatalf("after prune %d events, want the 4 recent ones", page.Total)
	}
}

// flush waits until the writer wrote what is queued.
func flush(t *testing.T, s *Service) {
	t.Helper()
	done := make(chan struct{})
	s.ev.enqueue(func(context.Context, *liveq.Queries) error { close(done); return nil })
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("event writer stuck")
	}
}

// TestHeldNeverFreed is the stage-1a part of AK-L-063: under shortage a stream with a viewer is
// never ended for a new request (100 rounds in random order, 0 hits); only the new request is
// refused.
func TestHeldNeverFreed(t *testing.T) {
	s, res := offline(t, 6, nil)
	res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 3 })
	for round := range 100 {
		ids := rand.Perm(6)
		var held []*Hold
		for _, i := range ids {
			h, err := s.Acquire(t.Context(), int64(i+1), "s")
			switch {
			case err == nil:
				held = append(held, h)
			case !errors.Is(err, model.ErrLiveCapacity):
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if len(held) != 3 {
			t.Fatalf("round %d: %d held, want 3", round, len(held))
		}
		for _, h := range held {
			if h.Err() != nil {
				t.Fatalf("round %d: a held stream was ended: %v", round, h.Err())
			}
			h.Release(EndOther)
		}
		for deadline := time.Now().Add(2 * time.Second); ; {
			s.mu.Lock()
			n := len(s.streams)
			s.mu.Unlock()
			if n == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("round %d: streams left", round)
			}
			time.Sleep(time.Millisecond)
		}
	}
}

// TestRestingEscalation is the memory part of AK-L-336: precautionary reception of a source rests
// 30 minutes after a pattern, 6 hours when it comes again after the period, then 24 hours; it
// starts again at 30 minutes after 7 days without a pattern or a change of the source, and
// pattern B also starts single-stream operation for the period.
func TestRestingEscalation(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	s := New(Options{Resolver: newFakeRes(), Now: func() time.Time { return now }})
	st := &stream{s: s, channelID: 1}
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.sourceLocked(1)
	want := func(d time.Duration, single bool) {
		t.Helper()
		if got := src.restingUntil.Sub(now); got != d {
			t.Fatalf("resting %v, want %v", got, d)
		}
		if src.single(now) != single {
			t.Fatalf("single-stream operation %v, want %v", src.single(now), single)
		}
	}
	s.markPatternLocked(src, st, patternRejection, now)
	want(30*time.Minute, false)
	s.markPatternLocked(src, st, patternRejection, now.Add(time.Minute)) // within the period
	if src.patterns != 1 {
		t.Fatal("escalated within the period")
	}
	now = now.Add(31 * time.Minute)
	s.markPatternLocked(src, st, patternDisplacement, now)
	want(6*time.Hour, true)
	now = now.Add(7 * time.Hour)
	s.markPatternLocked(src, st, patternDisplacement, now)
	want(24*time.Hour, true)
	now = now.Add(25 * time.Hour)
	s.markPatternLocked(src, st, patternRejection, now)
	want(24*time.Hour, false)
	now = now.Add(8 * 24 * time.Hour)
	s.markPatternLocked(src, st, patternRejection, now)
	want(30*time.Minute, false)
	s.markPatternLocked(src, st, patternDisplacement, now.Add(time.Hour))
	src.resetLearnedLocked() // the administrator changed the source
	if src.runtime(now) != nil || src.patterns != 0 {
		t.Fatal("a change of the source did not reset what was learned")
	}
	s.markPatternLocked(src, st, patternRejection, now)
	want(30*time.Minute, false)
}

// A grace timer that fired while a viewer came back and left again does not end the new grace
// early: it waits for the lock behind the new timer and finds that it is not its own (review of
// stage 1a, finding 7).
func TestStaleGraceTimerKeepsTheNewGrace(t *testing.T) {
	s, _ := offline(t, 1, nil)
	h, err := s.Acquire(t.Context(), 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	st := h.st
	st.state = StateRunning // the receiver of offline never connects; grace needs a running stream
	s.grace = 20 * time.Millisecond
	h.gone = true
	s.dropHoldLocked(h, EndByViewer)
	time.Sleep(60 * time.Millisecond)           // the first timer fires and waits for the lock
	h2 := s.addHoldLocked(st, holdViewer, "s1") // the viewer comes back ...
	h2.gone = true
	s.grace = time.Hour
	s.dropHoldLocked(h2, EndByViewer) // ... and leaves again: a new grace of an hour
	s.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	s.mu.Lock()
	ending, state := st.ending, st.state
	if !ending {
		s.endLocked(st, nil, "test")
	}
	s.mu.Unlock()
	if ending || state != StateGrace {
		t.Fatalf("after the stale timer: ending %v, state %s; want the new grace", ending, state)
	}
}

// A ring counts against the byte budget until its stream has finished: a stream that ends still
// holds its memory, so a new ring waits for it instead of going over the budget; and a stream
// that ends never grows (review of stage 1a, finding 10 and an open point).
func TestEndingRingsCountUntilTheyAreGone(t *testing.T) {
	s, res := offline(t, 5, nil)
	res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 64 })
	var holds []*Hold
	for i := 1; i <= 3; i++ {
		h, err := s.Acquire(t.Context(), int64(i), "s")
		if err != nil {
			t.Fatalf("ring %d: %v", i, err)
		}
		holds = append(holds, h)
	}
	s.mu.Lock()
	_, before := s.usageLocked()
	st := holds[0].st
	s.endLocked(st, nil, "test") // its goroutine cannot finish while the lock is held
	_, after := s.usageLocked()
	grew := s.growLocked(st, st.ring+1<<20, s.limits)
	s.mu.Unlock()
	if after != before {
		t.Errorf("rings %d after the end began, %d before: the ending ring no longer counts", after, before)
	}
	if grew {
		t.Error("an ending stream grew its ring")
	}
	// Channel 4 fits only once channel 1 is gone: Acquire waits for that end, then admits.
	h, err := s.Acquire(t.Context(), 4, "s")
	if err != nil {
		t.Fatalf("fourth ring after the end of the first: %v", err)
	}
	s.mu.Lock()
	_, rings := s.usageLocked()
	s.mu.Unlock()
	if float64(rings) > 0.75*float64(64<<20) {
		t.Errorf("rings %d over three quarters of the budget", rings)
	}
	h.Release(EndOther)
	for _, h := range holds[1:] {
		h.Release(EndOther)
	}
}

// «Zugang prüfen» is state: its write reaches the database also when the queue of the diagnosis
// log is full and drops events (review of stage 1a, finding 11).
func TestAccessStateNeverDropped(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	s, _ := offline(t, 1, db)
	for range eventQueue { // the writer is not running yet: the queue fills up
		s.ev.enqueue(func(context.Context, *liveq.Queries) error { return nil })
	}
	st := &stream{s: s, channelID: 1, cur: Entry{StreamID: 11, SourceID: 1}}
	s.mu.Lock()
	src := s.sourceLocked(1)
	s.k.accessGap = 0
	s.accessRejectLocked(src, st, 1, s.now())
	if !s.accessRejectLocked(src, st, 1, s.now()) {
		s.mu.Unlock()
		t.Fatal("no quarantine after the second rejection")
	}
	s.mu.Unlock()
	s.ev.start()
	deadline := time.Now().Add(2 * time.Second)
	for {
		var state string
		if err := db.Read.QueryRowContext(t.Context(), `SELECT access_state FROM live_sources WHERE id = 1`).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "check" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("access state %q with a full event queue, want check", state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestNotPermitted (contract 1.50.0): a channel whose every entry is a target in the home network
// that is not confirmed ends with a code of its own, without a connection, and the session passes it
// on. An entry of a source that is off or without its access does not count (second review of stage
// 3, finding 7), so only such entries are «nicht verfügbar», as is a channel with an entry the server
// cannot use (DRM); an entry that is usable is taken.
func TestNotPermitted(t *testing.T) {
	s, res := offline(t, 6, nil)
	entry := func(id int64, skip string) Entry {
		return Entry{StreamID: id, SourceID: id, Rank: int(id), RulesRev: 1, Skip: skip, Site: "http://a.invalid:80"}
	}
	for _, c := range []struct {
		name    string
		channel int64
		entries []Entry
		want    string // "" : it connects
	}{
		{"every entry", 1, []Entry{entry(1, "local_not_allowed"), entry(2, "local_not_allowed")}, CodeNotPermitted},
		{"another reason too", 2, []Entry{entry(1, "local_not_allowed"), entry(2, "drm")}, CodeUnavailable},
		{"the other source is off", 4, []Entry{entry(1, "local_not_allowed"), entry(2, "source_disabled")}, CodeNotPermitted},
		{"the other source has no access", 5, []Entry{entry(1, "access_missing"), entry(2, "local_not_allowed")}, CodeNotPermitted},
		{"only a source that is off", 6, []Entry{entry(1, "source_disabled")}, CodeUnavailable},
		{"a usable entry", 3, []Entry{entry(1, "local_not_allowed"), entry(2, "")}, ""},
	} {
		res.setEntries(c.channel, c.entries)
		h, err := s.Acquire(t.Context(), c.channel, "s")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.want == "" {
			rcpEventually(t, "the usable entry is taken", func() bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				return h.st.cur.StreamID == 2
			})
			h.Release(EndOther)
			continue
		}
		select {
		case <-h.Done():
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the hold did not end", c.name)
		}
		if got := codeOfErr(h.Err()); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := liveStartCode(CodeNotPermitted); got != "live_channel_not_permitted" {
		t.Errorf("start error %q", got)
	}
}
