package live

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The checks of resting channels with a recording soon and the outage reports of the channels of
// recordings (stage 5, P6: AK-L-092 (2), interpretation Z-14; 11 11, F-4).

// rcsChkStore is a monitorStore with channels that have a recording soon.
type rcsChkStore struct {
	*chkStore
	recs []recordingChannel
}

func (f *rcsChkStore) recordings(context.Context, time.Time, time.Time) ([]recordingChannel, error) {
	return slices.Clone(f.recs), nil
}

// TestRecordingStreamChecks is part (2) of AK-L-092 (interpretation Z-14): a resting channel with a
// recording in the next 24 hours is checked like a favourite, once in its interval and under the
// same caps; the others are not.
func TestRecordingStreamChecks(t *testing.T) {
	e, run, got := chkEnv(t, 3)
	e.s.k.mon.store = &rcsChkStore{chkStore: &chkStore{}, recs: []recordingChannel{
		{checkChannel: checkChannel{id: 2, source: 2}, start: e.now().Add(5 * time.Hour)}}}
	run(30)
	if g := got(); !maps.Equal(g, map[int64]int{2: 1}) {
		t.Fatalf("checks %v, want one of channel 2", g)
	}
	e.s.k.mon.checkCap = 0
	e.clock.Add(int64(7 * time.Hour))
	run(10)
	if g := got(); !maps.Equal(g, map[int64]int{2: 1}) {
		t.Fatalf("checks %v under a cap of 0", g)
	}
}

// TestRecordingStreamCheckQuery: the read of the channels with a recording soon (queries/live
// checks.sql) takes planned and waiting recordings that start writing (core start minus pre-roll)
// within the window and have not ended, on visible channels only.
func TestRecordingStreamCheckQuery(t *testing.T) {
	db := openDB(t)
	h := int64(time.Hour / time.Millisecond)
	now := int64(1_000_000_000_000)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Write.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES
		(1, 'A', 'a', 'a', 0, 0), (2, 'B', 'b', 'b', 0, 0), (3, 'C', 'c', 'c', 0, 0), (4, 'D', 'd', 'd', 0, 0)`)
	exec(`UPDATE live_channels SET enabled = 0, disabled_at = 1 WHERE id = 4`)
	exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'r@example.invalid', 'x', 'user', 1, 1)`)
	exec(`INSERT INTO profiles (id, account_id, name, max_rating, created_at, updated_at) VALUES (7, 1, 'P', 18, 1, 1)`)
	exec(`INSERT INTO live_sources (id, kind, name, url_enc, enabled, created_at, updated_at) VALUES (3, 'single', 'Q', 'v1:x', 1, 0, 0)`)
	exec(`INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, url_enc, state, state_since,
		seen_at, created_at, updated_at) VALUES (1, 3, 1, 'n', 'n', 'http', 'v1:x', 'ok', 1, 1, 1, 1)`)
	rec := func(id string, ch int64, start, end int64, pre int, state string) {
		exec(`INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
			core_start, core_end, pre_minutes, post_minutes, title, state, created_at, updated_at)
			VALUES (?, 'manual', 7, 1, 0, ?, 'Testsender', ?, ?, ?, 10, 'Testsendung Alpha', ?, 1, 1)`,
			id, ch, start, end, pre, state)
	}
	rec("01JRCSQUERY00000000000000A", 1, now+23*h+50*60_000, now+25*h, 20, "scheduled") // writes before 24 h
	rec("01JRCSQUERY00000000000000B", 1, now+2*h, now+3*h, 2, "scheduled")
	rec("01JRCSQUERY00000000000000C", 2, now+25*h, now+26*h, 2, "scheduled") // too late
	rec("01JRCSQUERY00000000000000D", 3, now-2*h, now-h, 0, "waiting")       // over
	rec("01JRCSQUERY00000000000000E", 3, now+h, now+2*h, 0, "completed")     // not planned
	rec("01JRCSQUERY00000000000000F", 4, now+h, now+2*h, 0, "scheduled")     // channel disabled
	rec("01JRCSQUERY00000000000000G", 2, now-30*60_000, now+h, 0, "waiting") // runs late
	st := sqlMonitorStore{q: liveq.New(db.Read), w: liveq.New(db.Write)}
	got, err := st.recordings(t.Context(), time.UnixMilli(now), time.UnixMilli(now).Add(recordingCheckAhead))
	if err != nil {
		t.Fatal(err)
	}
	want := []recordingChannel{
		{checkChannel: checkChannel{id: 1, source: 3}, start: time.UnixMilli(now + 2*h - 2*60_000)},
		{checkChannel: checkChannel{id: 2}, start: time.UnixMilli(now - 30*60_000)},
	}
	if len(got) != len(want) {
		t.Fatalf("channels %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].checkChannel != want[i].checkChannel || !got[i].start.Equal(want[i].start) {
			t.Fatalf("channel %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// rcsAlerts are reports with the outage of the channel of a recording (RecordingAlerts).
type rcsAlerts struct {
	*rcpAlerts
	recs []int64
}

func (a *rcsAlerts) RecordingOutage(_ context.Context, ch, _ int64, _ time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.recs = append(a.recs, ch)
	return true
}

func (a *rcsAlerts) list() []int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.recs)
}

// TestRecordingStreamOutageReport (11 11, F-4): the channel of a running recording without
// reception for 10 minutes is reported to the administrators, once per hour, without title or
// profile; so is the stream of a channel whose recording starts writing within 30 minutes; a
// channel without either is not.
func TestRecordingStreamOutageReport(t *testing.T) {
	e := rcsEnv(t, 3, 8)
	al := &rcsAlerts{rcpAlerts: e.alerts}
	e.s.alerts = al
	e.s.k.mon.store = &rcsChkStore{chkStore: &chkStore{}, recs: []recordingChannel{
		{checkChannel: checkChannel{id: 2, source: 2}, start: e.now().Add(20 * time.Minute)},
		{checkChannel: checkChannel{id: 3, source: 3}, start: e.now().Add(5 * time.Hour)}}}
	r := rcsHold(t, e, 1, 1)
	e.s.mustAcquire(t, 2, "s2")
	e.s.mustAcquire(t, 3, "s3")
	e.settle()
	e.tick(time.Second) // reads the channels with a recording soon
	for id := int64(1); id <= 3; id++ {
		e.setMode(id, "reject")
	}
	e.s.mu.Lock()
	e.s.rk = recKnobs{first: time.Hour, every: time.Hour, late: time.Hour, hour: time.Hour}
	e.s.mu.Unlock()
	for id := int64(1); id <= 3; id++ {
		if err := e.s.ReconnectIngest(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	rcpEventually(t, "the recording waits for its stream", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		return r.hold == nil
	})
	e.tick(9 * time.Minute)
	if got := al.list(); len(got) != 0 {
		t.Fatalf("reports before 10 minutes: %v", got)
	}
	e.tick(2 * time.Minute)
	got := al.list()
	slices.Sort(got)
	if !slices.Equal(got, []int64{1}) && !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("reports %v, want channel 1 (and the viewer's stream of channel 2 while it waits)", got)
	}
	e.tick(10 * time.Minute)
	got = al.list()
	slices.Sort(got)
	if n := len(got); n > 2 || slices.Contains(got, 3) || got[0] != 1 {
		t.Fatalf("reports %v: twice in an hour, or the channel without a recording soon", got)
	}
	r.Release()
}
