package live

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Tests of the diagnosis of stage 3 (concept 28, LA-13, AK-L-213 part «Ersatzquellen»): the
// disturbances of now with a stall and the durable channels on their extended ladder, the deferred
// channels with name and cause, the switch preload and the hint single_connection of a source, the
// switches of 7 days, and the events of the fallback and the monitoring with a host, never an
// address. And the reports of the reception through NotifyAlerts (AK-L-099 part).

func TestDiagnosticsReception(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	for _, q := range []string{
		`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (2, 'Testsender B', 'b', 'b', 0, 0)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (3, 'Testsender C', 'c', 'c', 0, 0)`,
		`UPDATE live_sources SET preload_enabled = 1 WHERE id = 1`,
	} {
		if _, err := db.Write.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := offline(t, 3, db)
	s.ev.start()
	now := s.now()
	st := &stream{s: s, channelID: 1, ch: Channel{ID: 1, Name: "Testsender A"}, state: StateReconnecting, lastErr: "stalled",
		stateSince: now.Add(-time.Minute), nextTry: now.Add(time.Minute),
		cur: Entry{StreamID: 11, SourceID: 1, Rank: 2, Site: "https://user:pw@tv.example.invalid:8443/live/1.ts?token=x"}}
	s.mu.Lock()
	s.streams[1] = st // a stream of its own: no goroutine, gone before the shutdown
	s.rcp.outage[2] = &outageMark{since: now.Add(-20 * time.Minute), next: now.Add(5 * time.Minute), code: "unreachable"}
	s.rcp.deferred[3] = &Deferral{ChannelID: 3, Reason: ReasonPermanent, Cause: DeferYielded, Since: now.Add(-12 * time.Minute)}
	src := s.sourceLocked(1)
	src.restingSince, src.restingUntil, src.restingPattern = now, now.Add(30*time.Minute), "rejection"
	s.monEvent(st, EventSourceSwitched, "fallback", map[string]any{"fromRank": 1, "toRank": 2, "host": hostOf(st.cur.Site)})
	s.monEvent(st, EventFrozen, "clock", st.siteDetail())
	s.monEvent(st, EventQuarantine, "dropped", map[string]any{"rank": 1, "until": now.Add(30 * time.Second).UnixMilli()})
	s.mu.Unlock()
	t.Cleanup(func() {
		s.mu.Lock()
		delete(s.streams, 1)
		s.mu.Unlock()
	})
	flush(t, s)

	d, err := s.Diagnostics(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Now) != 2 || d.Now[0].ChannelID != 2 || d.Now[0].Kind != "unreachable" || d.Now[0].Name != "Testsender B" ||
		d.Now[0].NextAttempt.IsZero() || d.Now[1].ChannelID != 1 || d.Now[1].Kind != "frozen" || d.Now[1].Name != "Testsender A" {
		t.Fatalf("now %+v", d.Now)
	}
	if len(d.Deferred) != 1 || d.Deferred[0].ChannelID != 3 || d.Deferred[0].Name != "Testsender C" ||
		d.Deferred[0].Cause != DeferYielded || !d.Deferred[0].Since.Equal(now.Add(-12*time.Minute)) {
		t.Fatalf("deferred %+v", d.Deferred)
	}
	if len(d.Sources) != 1 || !d.Sources[0].PreloadEnabled || d.Sources[0].Hint != HintSingleConnection || d.Sources[0].Runtime == nil {
		t.Fatalf("sources %+v", d.Sources)
	}
	if d.Switches == nil || *d.Switches != 1 || len(d.PerChannel) != 0 {
		t.Fatalf("switches %v, per channel %+v", d.Switches, d.PerChannel)
	}

	page, err := s.Events(t.Context(), model.LiveEventQuery{Kinds: []string{EventSourceSwitched, EventFrozen, EventQuarantine}})
	if err != nil || page.Total != 3 {
		t.Fatalf("events %+v %v", page, err)
	}
	for _, e := range page.Items {
		if e.ChannelName != "Testsender A" || e.Code == "" {
			t.Errorf("event %+v", e)
		}
		if e.Kind != EventQuarantine && e.Host != "tv.example.invalid" {
			t.Errorf("event %s host %q, want the host alone", e.Kind, e.Host)
		}
	}
	var detail string
	if err := db.Read.QueryRowContext(t.Context(), `SELECT group_concat(detail, ' ') FROM live_stream_events`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{"://", "user", "pw", "8443", "/live", "token"} {
		if strings.Contains(detail, x) {
			t.Fatalf("detail holds %q: %s", x, detail)
		}
	}

	// The switch off: no hint, the state of the source stays.
	if _, err := db.Write.ExecContext(t.Context(), `UPDATE live_sources SET preload_enabled = 0 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if d, err = s.Diagnostics(t.Context()); err != nil || d.Sources[0].Hint != "" || d.Sources[0].Runtime == nil {
		t.Fatalf("switch off: %+v %v", d.Sources, err)
	}
}

// alertCall is one report a fake AlertNotifier got.
type alertCall struct {
	kind, channel, source, cause string
	channelID, sourceID          int64
	n                            int
	since                        time.Time
}

type fakeAlertNotifier struct {
	mu    sync.Mutex
	calls []alertCall
	gate  chan struct{} // nil: answer at once
}

func (f *fakeAlertNotifier) add(c alertCall) {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeAlertNotifier) LiveOutage(_ context.Context, ch int64, channel string, src int64, source string, since time.Time) {
	f.add(alertCall{kind: "outage", channelID: ch, channel: channel, sourceID: src, source: source, since: since})
}

func (f *fakeAlertNotifier) LiveDeferred(_ context.Context, ch int64, channel, cause string, since time.Time) {
	f.add(alertCall{kind: "deferred", channelID: ch, channel: channel, cause: cause, since: since})
}

func (f *fakeAlertNotifier) LiveDeferredAtStart(_ context.Context, n int) {
	f.add(alertCall{kind: "start", n: n})
}

func (f *fakeAlertNotifier) list() []alertCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]alertCall(nil), f.calls...)
}

// NotifyAlerts hands the reports on with the names of channel and source, also when the context of
// the caller ends at once; a report of a channel that is gone is dropped; a slow notifier never
// holds up the caller, and more than alertSlots reports under way are dropped.
func TestNotifyAlerts(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	f := &fakeAlertNotifier{}
	a := NewNotifyAlerts(db, f, nil)
	since := time.UnixMilli(1_800_000_000_000)
	ctx, cancel := context.WithCancel(t.Context())
	a.Outage(ctx, 1, 1, since)
	cancel()
	a.Outage(t.Context(), 1, 0, since)
	a.Outage(t.Context(), 99, 1, since) // the channel is gone
	a.Deferred(t.Context(), []DeferredReport{{ChannelID: 1, Cause: DeferCapacity, Since: since}})
	a.DeferredAtStart(t.Context(), 4)
	a.Wait()
	got := map[string]alertCall{}
	for _, c := range f.list() {
		got[c.kind+":"+c.source] = c
	}
	if len(f.list()) != 4 {
		t.Fatalf("calls %+v, want 4", f.list())
	}
	if c := got["outage:Testquelle"]; c.channel != "Testsender A" || c.channelID != 1 || c.sourceID != 1 || !c.since.Equal(since) {
		t.Errorf("outage %+v", c)
	}
	if c := got["outage:"]; c.channel != "Testsender A" || c.sourceID != 0 {
		t.Errorf("outage without a source %+v", c)
	}
	if c := got["deferred:"]; c.channel != "Testsender A" || c.cause != DeferCapacity {
		t.Errorf("deferred %+v", c)
	}
	if c := got["start:"]; c.n != 4 {
		t.Errorf("start %+v", c)
	}

	slow := &fakeAlertNotifier{gate: make(chan struct{})}
	a = NewNotifyAlerts(db, slow, nil)
	start := time.Now()
	for range alertSlots + 3 {
		a.DeferredAtStart(t.Context(), 1)
	}
	if a.Outage(t.Context(), 1, 1, since) || a.Deferred(t.Context(), []DeferredReport{{ChannelID: 1}}) {
		t.Error("a report without a free place counts as taken")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("the calls waited %v for the notifier", d)
	}
	close(slow.gate)
	a.Wait()
	if n := len(slow.list()); n != alertSlots {
		t.Errorf("%d reports handed on, want %d (the rest dropped)", n, alertSlots)
	}
}
