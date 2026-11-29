package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// T-22: a running stream writes the state of its source entry only when it changes (ok after a
// run, failing with the code of a break; never over a state of the import) and its measured
// parameters once per entry and stream after paramsAfter of running, merged into the stored ones;
// storedParams, which the resolver reads for the next start, sees the bitrate and the longest GOP.
func TestStreamEntryStateAndParams(t *testing.T) {
	db := openDB(t)
	seedLive(t, db)
	ctx := context.Background()
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO live_channel_streams (id, channel_id, source_id, rank, name_in_source, name_key,
		scheme, url_enc, state, state_since, params, seen_at, created_at, updated_at)
		VALUES (11, 1, 1, 1, 'a', 'a', 'http', 'v1:x', 'unknown', 1, '{"segmentSeconds":6}', 1, 1, 1),
		       (12, 1, 1, 2, 'b', 'b', 'http', 'v1:x', 'drm', 1, NULL, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	s, _ := offline(t, 1, db)
	s.ev.start()
	row := func(id int64) (state string, since int64, last sql.NullString, ok sql.NullInt64, params sql.NullString) {
		t.Helper()
		flush(t, s)
		if err := db.Read.QueryRowContext(ctx, `SELECT state, state_since, last_error, last_ok_at, params FROM live_channel_streams WHERE id = ?`, id).
			Scan(&state, &since, &last, &ok, &params); err != nil {
			t.Fatal(err)
		}
		return
	}
	st := &stream{s: s, channelID: 1, cur: Entry{StreamID: 11, SourceID: 1}}
	s.mu.Lock()
	s.noteEntryLocked(st, "")
	s.mu.Unlock()
	state, since, last, okAt, _ := row(11)
	if state != "ok" || last.Valid || !okAt.Valid {
		t.Fatalf("after a run: %s %v %v", state, last, okAt)
	}
	// The same state again writes nothing (state_since stays).
	time.Sleep(5 * time.Millisecond)
	s.mu.Lock()
	s.noteEntryLocked(st, "")
	s.mu.Unlock()
	if _, again, _, _, _ := row(11); again != since {
		t.Errorf("unchanged state rewritten: since %d, then %d", since, again)
	}
	s.mu.Lock()
	s.noteEntryLocked(st, "dropped")
	s.noteEntryLocked(st, "Not A Code") // not a stable code: never written
	s.mu.Unlock()
	if state, _, last, _, _ := row(11); state != "failing" || last.String != "dropped" {
		t.Errorf("after a break: %s %v", state, last)
	}
	// A state of the import stays.
	s.mu.Lock()
	s.noteEntryLocked(&stream{s: s, channelID: 1, cur: Entry{StreamID: 12, SourceID: 1}}, "")
	s.mu.Unlock()
	if state, _, _, _, _ := row(12); state != "drm" {
		t.Errorf("state of the import overwritten: %s", state)
	}

	// The ring of the next start is reserved for the peak, not for the mean (review of stage 1a,
	// finding 12).
	stats := hub.Stats{HaveProgram: true, Bitrate: 3_500_000, PeakBitrate: 5_000_000, MaxGOP: 2 * time.Second,
		Video:   mpegts.VideoParams{Codec: "h264", Width: 1280, Height: 720},
		Program: mpegts.Program{Streams: []mpegts.Stream{{Kind: mpegts.KindAudio, Codec: "aac", Language: "deu"}}}}
	now := time.Now()
	s.noteParams(st, stats, now.Add(-time.Second), now) // too early: nothing
	if _, _, _, _, p := row(11); p.String != `{"segmentSeconds":6}` {
		t.Fatalf("params written before %s: %s", paramsAfter, p.String)
	}
	s.noteParams(st, stats, now.Add(-paramsAfter), now)
	_, _, _, _, p := row(11)
	var got storedParams
	if err := json.Unmarshal([]byte(p.String), &got); err != nil {
		t.Fatal(err)
	}
	if got.BitrateKbps != 5000 || got.MaxGOPSeconds != 2 || got.SegmentSeconds != 6 {
		t.Errorf("stored params %s", p.String)
	}
	// Once per entry and stream.
	stats.Bitrate = 9_000_000
	s.noteParams(st, stats, now.Add(-time.Hour), now)
	if _, _, _, _, p2 := row(11); p2.String != p.String {
		t.Errorf("params written twice: %s", p2.String)
	}
}

// The heartbeat of a reconnecting session says when the next attempt comes («Nächster Versuch in
// 20 s», notice retry_in): Hold.Status carries the wait of the ladder.
func TestHoldStatusRetryIn(t *testing.T) {
	s, _ := offline(t, 1, nil)
	st := &stream{s: s, channelID: 1, ready: make(chan struct{}), state: StateReconnecting, attempt: 2,
		nextTry: s.now().Add(20 * time.Second)}
	h := &Hold{st: st}
	got := h.Status()
	if got.State != "reconnecting" || got.Attempt != 2 || got.RetryIn <= 19*time.Second || got.RetryIn > 20*time.Second {
		t.Errorf("status %+v", got)
	}
	st.nextTry = s.now().Add(-time.Second)
	if got := h.Status(); got.RetryIn != 0 {
		t.Errorf("retry in the past: %+v", got)
	}
	st.state = StateRunning
	close(st.ready)
	if got := h.Status(); got.State != "live" || got.RetryIn != 0 {
		t.Errorf("running: %+v", got)
	}
}
