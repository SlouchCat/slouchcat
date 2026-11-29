package store

import (
	"context"
	"testing"
)

// Migration 00088 (concept 28, 07-datenmodell.md 3.6 and 3.8): favourites, recently watched, live
// sessions with their shown channels, watch time and diagnosis events. A deleted profile takes its
// live data along, a deleted sign-in leaves the session row (session_id NULL, RD-12), a channel
// with favourites or sessions cannot be deleted (channels are only marked, 10.4), and the closed
// lists hold.
func TestMigration00088LiveSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, testOptions(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := db.Write
	const ulid = "01JDZQ7S5V0000000000000000"
	const ulid2 = "01JDZQ7S5V0000000000000001"
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, created_at, updated_at) VALUES (1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (1, 1, 'Owner', 18, 1, 1, 1), (2, 1, 'Zweit', 18, 0, 1, 1)`,
		`INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at) VALUES (1, 'h', 1, 1, 0, 0, 1)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at) VALUES (1, 'Erster', 'erster', 'erster', 1, 1, 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (1, 1, 0, 1), (2, 1, 0, 1)`,
		`INSERT INTO live_recent_channels (profile_id, channel_id, watched_at) VALUES (1, 1, 5), (2, 1, 5)`,
		`INSERT INTO live_sessions (id, session_id, account_id, profile_id, device_id, kind, channel_id, started_at, last_seen_at)
			VALUES ('` + ulid + `', 1, 1, 1, 'dev', 'live', 1, 1, 1)`,
		`INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at, ended_at, ended_by)
			VALUES ('` + ulid2 + `', 1, 2, 'live', 1, 1, 2, 'idle')`,
		`INSERT INTO live_session_tunes (session_id, seq, channel_id, shown_at) VALUES ('` + ulid + `', 1, 1, 2), ('` + ulid2 + `', 1, 1, 2)`,
		`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (1, 100, 900000), (2, 100, 1000)`,
		`INSERT INTO live_stream_events (at, channel_id, stream_id, source_id, kind, code, detail) VALUES (1, 1, 99, 98, 'outage_start', 'fetch_timeout', '{"attempt":1}')`,
	} {
		mustExec(t, w, q)
	}

	for what, q := range map[string]string{
		"an id that is no ULID":            `INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at) VALUES ('short', 1, 1, 'live', 1, 1)`,
		"an unknown session kind":          `INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at) VALUES ('01JDZQ7S5V0000000000000002', 1, 1, 'timeshift', 1, 1)`,
		"an end without its reason":        `UPDATE live_sessions SET ended_at = 3 WHERE id = '` + ulid + `'`,
		"a reason without an end":          `UPDATE live_sessions SET ended_by = 'client' WHERE id = '` + ulid + `'`,
		"an unknown end reason":            `UPDATE live_sessions SET ended_at = 3, ended_by = 'crash' WHERE id = '` + ulid + `'`,
		"a device id of 65 characters":     `UPDATE live_sessions SET device_id = printf('%065d', 0) WHERE id = '` + ulid + `'`,
		"more than a quarter hour":         `UPDATE live_watch_time SET played_ms = 900001 WHERE profile_id = 2`,
		"an event kind with a digit":       `INSERT INTO live_stream_events (at, kind) VALUES (1, 'outage1')`,
		"an event code as free text":       `INSERT INTO live_stream_events (at, kind, code) VALUES (1, 'reconnect', 'HTTP 503 from host')`,
		"an event detail that is not JSON": `INSERT INTO live_stream_events (at, kind, detail) VALUES (1, 'reconnect', 'x')`,
		"a favourite of a missing channel": `INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (1, 9, 1, 1)`,
		"a channel with favourites":        `DELETE FROM live_channels WHERE id = 1`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	// The closed list names recording already (stage 5 needs no rebuild, 07 1.4); events carry
	// plain numbers without foreign keys (S-10).
	mustExec(t, w, `INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at) VALUES ('01JDZQ7S5V0000000000000003', 1, 2, 'recording', 1, 1)`)

	mustExec(t, w, `DELETE FROM sessions WHERE id = 1`)
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_sessions WHERE id = ? AND session_id IS NULL`, ulid); got.Int64 != 1 {
		t.Errorf("deleting the sign-in: live session kept with session_id NULL = %d, want 1", got.Int64)
	}
	mustExec(t, w, `DELETE FROM profiles WHERE id = 2`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_favorites WHERE profile_id = 2`:       0,
		`SELECT count(*) FROM live_recent_channels WHERE profile_id = 2`: 0,
		`SELECT count(*) FROM live_sessions WHERE profile_id = 2`:        0,
		`SELECT count(*) FROM live_session_tunes`:                        1,
		`SELECT count(*) FROM live_watch_time`:                           1,
		`SELECT count(*) FROM live_favorites`:                            1,
		`SELECT count(*) FROM live_stream_events`:                        1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                  0,
	} {
		if got := queryInt(t, db.Read, query).Int64; got != want {
			t.Errorf("after deleting profile 2: %s = %d, want %d", query, got, want)
		}
	}
	mustExec(t, w, `DELETE FROM accounts WHERE id = 1`)
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_sessions`).Int64; got != 0 {
		t.Errorf("after deleting the account: %d live sessions, want 0", got)
	}
}
