package store

import (
	"context"
	"strings"
	"testing"
)

// Migration 00101 (concept 31 package 1, sections 5.9 and 14): the TV right on accounts, profiles and
// invitations, the sources with their channel and the watch time. The backfill switches it on for the
// owner and every administrator and for every profile without an age limit (also the account's), and
// off for every other account, every profile with an age limit and every invitation. No trigger: the
// right does not follow the rating afterwards, and a child profile may get it.
func TestMigration00101LiveTV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00101")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, can_request, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1, 1),
			(2, 'admin@example.test', 'x', 'admin', 0, 18, 1, 1, 1),
			(3, 'guest@example.test', 'x', 'user', 0, 18, 1, 1, 1),
			(4, 'teen@example.test', 'x', 'user', 0, 12, 0, 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, can_request, created_at, updated_at) VALUES
			(1, 1, 'Owner', 18, 1, 1, 1, 1),
			(2, 1, 'Child', 6, 0, 0, 1, 1),
			(3, 3, 'Guest', 18, 1, 1, 1, 1),
			(4, 4, 'Teen', 12, 1, 0, 1, 1),
			(5, 4, 'Above the ceiling', 18, 0, 0, 1, 1)`,
		`INSERT INTO invitations (id, token_hash, max_rating, all_libraries, can_request, created_at, expires_at) VALUES
			(1, 'a', 18, 1, 1, 1, 9999999999999),
			(2, 'b', 12, 1, 0, 1, 9999999999999)`,
	} {
		mustExec(t, db.Write, q)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	text := func(query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 101 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
		// Owner and administrators on, the guest accounts off.
		`SELECT group_concat(id, '') FROM (SELECT id FROM accounts WHERE live_tv = 1 ORDER BY id)`: "12",
		// Profiles by the lower of their rating and the account's.
		`SELECT group_concat(id, '') FROM (SELECT id FROM profiles WHERE live_tv = 1 ORDER BY id)`: "13",
		// Invitations off, whatever their rating.
		`SELECT count(*) FROM invitations WHERE live_tv = 1`: "0",
		// The new tables start empty.
		`SELECT (SELECT count(*) FROM live_sources) + (SELECT count(*) FROM live_channels) + (SELECT count(*) FROM live_watch_time)`: "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// No trigger: the rating moves, the switch stays; a child profile may get it.
	for _, step := range []struct{ exec, check, want string }{
		{`UPDATE profiles SET max_rating = 12 WHERE id = 1`, `SELECT live_tv FROM profiles WHERE id = 1`, "1"},
		{`UPDATE profiles SET live_tv = 1 WHERE id = 2`, `SELECT live_tv FROM profiles WHERE id = 2`, "1"},
		{`UPDATE profiles SET max_rating = 18 WHERE id = 4`, `SELECT live_tv FROM profiles WHERE id = 4`, "0"},
		{`UPDATE accounts SET live_tv = 1 WHERE id = 4`, `SELECT live_tv FROM accounts WHERE id = 4`, "1"},
		{`UPDATE accounts SET max_rating = 18 WHERE id = 4`, `SELECT live_tv FROM accounts WHERE id = 4`, "1"},
		{`UPDATE accounts SET max_rating = 12 WHERE id = 4`, `SELECT live_tv FROM accounts WHERE id = 4`, "1"},
		{`UPDATE accounts SET max_rating = 12 WHERE id = 3`, `SELECT live_tv FROM accounts WHERE id = 3`, "0"},
		{`UPDATE invitations SET live_tv = 1 WHERE id = 2`, `SELECT live_tv FROM invitations WHERE id = 2`, "1"},
	} {
		mustExec(t, db.Write, step.exec)
		if got := text(step.check); got != step.want {
			t.Errorf("after %s: %s = %s, want %s", step.exec, step.check, got, step.want)
		}
	}

	// A source with its channel and watch time; removing the source removes its channel, removing a
	// profile its watch time.
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'stream', 'Eins', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, created_at) VALUES (1, 1, 'stream', 'Eins', 'enc', 1)`,
		`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (3, 1, 900000), (3, 2, 0)`,
	} {
		mustExec(t, db.Write, q)
	}
	if got := text(`SELECT enabled FROM live_channels WHERE id = 1`); got != "1" {
		t.Errorf("a new channel is enabled = %s, want 1", got)
	}

	// The CHECKs hold.
	for _, bad := range []string{
		`UPDATE accounts SET live_tv = 2 WHERE id = 1`,
		`UPDATE profiles SET live_tv = -1 WHERE id = 1`,
		`UPDATE invitations SET live_tv = 2 WHERE id = 1`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('m3u', 'Liste', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('stream', '', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('stream', '` + strings.Repeat("x", 101) + `', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_channels (source_id, source_key, name, stream_url_enc, created_at) VALUES (1, 'stream', 'Doppelt', 'enc', 1)`,
		`INSERT INTO live_channels (source_id, source_key, name, stream_url_enc, created_at) VALUES (99, 'x', 'Ohne Quelle', 'enc', 1)`,
		`UPDATE live_channels SET enabled = 2 WHERE id = 1`,
		`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (3, 3, 900001)`,
		`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (3, 4, -1)`,
		`INSERT INTO live_watch_time (profile_id, quarter, played_ms) VALUES (99, 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 1`)
	mustExec(t, db.Write, `DELETE FROM profiles WHERE id = 3`)
	if got := text(`SELECT (SELECT count(*) FROM live_channels) + (SELECT count(*) FROM live_watch_time)`); got != "0" {
		t.Errorf("channels and watch time after deleting their source and profile = %s, want 0", got)
	}
}
