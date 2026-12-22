package store

import (
	"context"
	"testing"
)

// Migration 00110 (concept 32 package 3a, sections 7.7 and 12): a stored programme keeps every value and
// gets empty episode data; the new columns accept what the reader keeps and refuse what it never writes.
func TestMigration00110ProgrammeEpisodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00110")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db.Write, `INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'guide', 'Guide', 'sealed', 'https://guide.example', 1, 1)`)
	mustExec(t, db.Write, `INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (1, 'eins.example', '["Eins"]')`)
	mustExec(t, db.Write, `INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title, subtitle, description)
		VALUES (1, 'eins.example', 1000, 2000, 'Tatort', 'Der Fall', 'Ein Krimi.')`)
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 110 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
		`SELECT count(*) FROM live_programmes WHERE source_id = 1 AND epg_channel_id = 'eins.example' AND start_ms = 1000
			AND stop_ms = 2000 AND title = 'Tatort' AND subtitle = 'Der Fall' AND description = 'Ein Krimi.'
			AND season IS NULL AND episode IS NULL AND episode_id IS NULL AND series_id IS NULL AND categories IS NULL
			AND year IS NULL`: "1",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'live_programmes'`: "1",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	mustExec(t, db.Write, `UPDATE live_programmes SET season = 9999, episode = 99999, episode_id = 'EP01234567.0012',
		series_id = 'EP01234567', categories = '["Krimi","Serie"]', year = 2024`)
	mustExec(t, db.Write, `UPDATE live_programmes SET season = 1, episode = 1, year = 1000`)
	for what, query := range map[string]string{
		"season 0":                   `UPDATE live_programmes SET season = 0`,
		"season above 9999":          `UPDATE live_programmes SET season = 10000`,
		"episode 0":                  `UPDATE live_programmes SET episode = 0`,
		"episode above 99999":        `UPDATE live_programmes SET episode = 100000`,
		"an empty episode id":        `UPDATE live_programmes SET episode_id = ''`,
		"an episode id over 128":     `UPDATE live_programmes SET episode_id = printf('%.129c', 'x')`,
		"an empty series id":         `UPDATE live_programmes SET series_id = ''`,
		"categories not an array":    `UPDATE live_programmes SET categories = '{"a":1}'`,
		"categories not JSON":        `UPDATE live_programmes SET categories = 'Krimi'`,
		"a year of three digits":     `UPDATE live_programmes SET year = 999`,
		"a year of five digits":      `UPDATE live_programmes SET year = 10000`,
		"a season that is no number": `UPDATE live_programmes SET season = 'zwei'`,
	} {
		if _, err := db.Write.ExecContext(ctx, query); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
}
