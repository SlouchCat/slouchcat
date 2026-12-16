package store

import (
	"context"
	"testing"
)

// Migration 00102 (concept 31 packages 2 to 8, section 5.9): live_sources and live_channels rebuilt
// with the columns of the later packages. Every row and its id stay; the channels get the numbers
// 1, 2, … by name, then id; the new columns start with their defaults.
func TestMigration00102LiveSourcesChannels(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00102")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES
			(1, 'stream', 'Zwei', 'enc-a', 'https://tv.example', 1, 2),
			(2, 'stream', 'Eins', 'enc-b', 'http://198.51.100.7:8080', 3, 4),
			(3, 'stream', 'Eins', 'enc-c', 'https://tv.example', 5, 6)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, enabled, created_at) VALUES
			(7, 1, 'stream', 'Zwei', 'enc-a', 1, 1),
			(8, 2, 'stream', 'Eins', 'enc-b', 0, 3),
			(5, 3, 'stream', 'Eins', 'enc-c', 1, 5)`,
	} {
		mustExec(t, db.Write, q)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Up to 00107: 00108 drops columns this test checks (TestFrozenFernsehen13Migrates covers it).
	opts = testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00108")
	db, err = Open(ctx, opts)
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 102 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
		// Rows and ids stay, with every value of package 1.
		`SELECT group_concat(id || kind || name || address_enc || origin || created_at || updated_at, ';') FROM (SELECT * FROM live_sources ORDER BY id)`:           "1streamZweienc-ahttps://tv.example12;2streamEinsenc-bhttp://198.51.100.7:808034;3streamEinsenc-chttps://tv.example56",
		`SELECT group_concat(id || source_id || source_key || name || stream_url_enc || enabled || created_at, ';') FROM (SELECT * FROM live_channels ORDER BY id)`: "53streamEinsenc-c15;71streamZweienc-a11;82streamEinsenc-b03",
		// Numbers by name, then id.
		`SELECT group_concat(id || ':' || number, ' ') FROM (SELECT id, number FROM live_channels ORDER BY number)`: "5:1 8:2 7:3",
		// Defaults of the new columns.
		`SELECT count(*) FROM live_sources WHERE user_agent IS NULL AND slots IS NULL AND shares_slots_with IS NULL AND lock_ms = 0
			AND only_home = 0 AND disabled_groups = '[]' AND derived_from IS NULL AND sync_at IS NULL AND xtream_status IS NULL
			AND xtream_http_only = 0 AND xtream_user_enc IS NULL`: "3",
		`SELECT count(*) FROM live_channels WHERE own_name IS NULL AND group_title IS NULL AND logo_state = 'none' AND keep_warm = 0
			AND epg_mode = 'none' AND epg_source_id IS NULL AND formats IS NULL AND missing_since IS NULL AND unplayable IS NULL`: "3",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// The new kinds and columns are accepted.
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, slots, lock_ms, only_home, disabled_groups, created_at, updated_at)
			VALUES (10, 'multicast', 'Multicast', 'enc', 'udp://239.0.0.1:5000', 8, 30000, 1, '["Radio"]', 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (11, 'list', 'Datei', NULL, '', 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, xtream_user_enc, xtream_pass_enc, xtream_status, xtream_max_conn, shares_slots_with, created_at, updated_at)
			VALUES (12, 'xtream', 'Login', 'enc', 'http://198.51.100.9', 'enc-user', 'enc-pw-FAKE', 'active', 2, 1, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, derived_from, guide_timezone, sync_result, created_at, updated_at)
			VALUES (13, 'guide', 'Programm', 'enc', 'http://198.51.100.9', 12, 'Europe/Zurich', 'ok', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, own_name, number, group_title, stream_url_enc, keep_warm, epg_source_id,
			epg_channel_id, epg_mode, formats, unplayable, created_at)
			VALUES (20, 12, '1001', 'Sender', 'Mein Sender', 4, 'News', 'enc', 1, 13, 'sender.ch', 'id', '["h264","aac"]', NULL, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, unplayable, enabled, created_at) VALUES (21, 11, 'drm', 'DRM', NULL, 'enc', 'drm', 0, 1)`,
	} {
		mustExec(t, db.Write, q)
	}

	// The CHECKs and the partial unique index on the number hold.
	for _, bad := range []string{
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('m3u', 'Liste', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('stream', 'Ohne', NULL, '', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('list', 'Ohne', NULL, 'https://tv.example', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, created_at, updated_at) VALUES ('xtream', 'Ohne Login', 'enc', 'http://198.51.100.9', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, xtream_user_enc, xtream_pass_enc, created_at, updated_at) VALUES ('list', 'Login', 'enc', 'x', 'u', 'p', 1, 1)`,
		`INSERT INTO live_sources (kind, name, address_enc, origin, derived_from, created_at, updated_at) VALUES ('list', 'Abgeleitet', 'enc', 'x', 12, 1, 1)`,
		`UPDATE live_sources SET slots = 0 WHERE id = 1`,
		`UPDATE live_sources SET slots = 65 WHERE id = 1`,
		`UPDATE live_sources SET lock_ms = 30001 WHERE id = 1`,
		`UPDATE live_sources SET disabled_groups = '{}' WHERE id = 1`,
		`UPDATE live_sources SET user_agent = '' WHERE id = 1`,
		`UPDATE live_sources SET shares_slots_with = 1 WHERE id = 1`,
		`UPDATE live_sources SET sync_result = 'maybe' WHERE id = 1`,
		`UPDATE live_sources SET xtream_status = 'gone' WHERE id = 12`,
		`UPDATE live_channels SET number = 1 WHERE id = 20`,
		`UPDATE live_channels SET number = 0 WHERE id = 20`,
		`UPDATE live_channels SET epg_mode = 'auto' WHERE id = 20`,
		`UPDATE live_channels SET unplayable = 'broken' WHERE id = 20`,
		`UPDATE live_channels SET formats = 'h264' WHERE id = 20`,
		`UPDATE live_channels SET keep_warm = 2 WHERE id = 20`,
		`UPDATE live_channels SET logo_state = 'maybe' WHERE id = 20`,
		`UPDATE live_channels SET own_name = '' WHERE id = 20`,
		`INSERT INTO live_channels (source_id, source_key, name, stream_url_enc, created_at) VALUES (12, '1001', 'Doppelt', 'enc', 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	// Two channels may park on NULL while numbers are swapped.
	mustExec(t, db.Write, `UPDATE live_channels SET number = NULL WHERE id IN (5, 8)`)
	mustExec(t, db.Write, `UPDATE live_channels SET number = CASE id WHEN 5 THEN 2 ELSE 1 END WHERE id IN (5, 8)`)

	// Removing a guide source unmaps its channels; removing the login removes its guide and its
	// channels and frees the sources that shared its slots.
	mustExec(t, db.Write, `UPDATE live_sources SET shares_slots_with = 12 WHERE id = 10`)
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 13`)
	if got := text(`SELECT ifnull(epg_source_id, 'null') FROM live_channels WHERE id = 20`); got != "null" {
		t.Errorf("epg_source_id after deleting the guide = %s, want null", got)
	}
	mustExec(t, db.Write, `INSERT INTO live_sources (id, kind, name, address_enc, origin, derived_from, created_at, updated_at) VALUES (14, 'guide', 'Programm', 'enc', 'x', 12, 1, 1)`)
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 12`)
	for query, want := range map[string]string{
		`SELECT count(*) FROM live_sources WHERE id = 14`:                          "0",
		`SELECT count(*) FROM live_channels WHERE source_id = 12`:                  "0",
		`SELECT ifnull(shares_slots_with, 'null') FROM live_sources WHERE id = 10`: "null",
		`SELECT count(*) FROM pragma_foreign_key_check`:                            "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
}

// fernsehen-1.sql (concept 31 package 1, migration 00101): a source of the kind stream with its one
// channel, the watch time and the rights on accounts and profiles, as dev holds them. After the later
// migrations the source and the channel keep their values and the channel has number 1.
func frozenFernsehen1CoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00101 recorded as applied":           `SELECT count(*) FROM goose_db_version WHERE version_id = 101 AND is_applied = 1`,
		"the source with its encrypted address":         `SELECT count(*) FROM live_sources WHERE id = 1 AND kind = 'stream' AND address_enc LIKE 'v1:%' AND origin = 'https://203.0.113.10'`,
		"its channel with number 1 and the same secret": `SELECT count(*) FROM live_channels c JOIN live_sources s ON s.id = c.source_id WHERE c.id = 1 AND c.number = 1 AND c.stream_url_enc = s.address_enc AND c.enabled = 1`,
		"watch time of two profiles":                    `SELECT count(DISTINCT profile_id) = 2 FROM live_watch_time`,
		"the right of both accounts":                    `SELECT count(*) = 2 FROM accounts WHERE live_tv = 1`,
		"a child profile with the TV switch on":         `SELECT count(*) FROM profiles WHERE live_tv = 1 AND max_rating < 18`,
		"foreign keys of the frozen state hold":         `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen fernsehen-1 state has no %s", what)
		}
	}
}
