package store

import (
	"context"
	"testing"
)

// Migration 00118 (concept 34, W-2) on testdata/db/kanaele-hinzufuegen.sql, the state at 00117: every
// source counts as set up (setup NULL), the counter of the source ids starts at the highest one, no group of a source is followed any more, and the channels in
// the offer, their viewers' groups, the entries and the targets of the groups stay as they were.
func TestMigration00118LiveSetup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	replay(t, dir+"/"+FileName, frozenState(t, "kanaele-hinzufuegen.sql"))
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00118")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	kept := []string{
		`SELECT group_concat(id || ':' || coalesce(entry_id, '-') || ':' || name || ':' || coalesce(number, '-') || ':' || enabled || keep_warm || ':' || epg_mode, ' ')
			FROM (SELECT * FROM live_channels ORDER BY id)`,
		`SELECT group_concat(channel_id || '@' || group_id || '.' || position, ' ') FROM (SELECT * FROM live_channel_groups ORDER BY group_id, position)`,
		`SELECT group_concat(id || ':' || source_group_id || ':' || is_new, ' ') FROM (SELECT * FROM live_source_entries ORDER BY id)`,
		`SELECT group_concat(id || ':' || title || ':' || is_new || ':' || coalesce(group_id, '-') || ':' || coalesce(group_name, '-'), ' ')
			FROM (SELECT * FROM live_source_groups ORDER BY id)`,
		`SELECT group_concat(id || ':' || name || ':' || list_version || ':' || updated_at, ' ') FROM (SELECT * FROM live_sources ORDER BY id)`,
	}
	text := func(db *DB, query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	before := make([]string, len(kept))
	for i, q := range kept {
		before[i] = text(db, q)
	}
	if got := text(db, `SELECT sum(chosen) FROM live_source_groups`); got != "8" {
		t.Fatalf("chosen groups before %s, want 8", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, q := range kept {
		if got := text(db, q); got != before[i] {
			t.Errorf("%s\n= %s\nwant %s", q, got, before[i])
		}
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 118 AND is_applied = 1`:      "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                        "0",
		`SELECT sum(chosen) FROM live_source_groups`:                                           "0",
		`SELECT count(*) FROM live_sources WHERE setup IS NOT NULL`:                            "0",
		`SELECT count(*) FROM live_sources WHERE setup_revision <> 0`:                          "0",
		`SELECT count(*) FROM live_source_entries WHERE former_channel_id IS NOT NULL`:         "0",
		`SELECT count(*) FROM live_source_ids WHERE last = (SELECT max(id) FROM live_sources)`: "1",
	} {
		if got := text(db, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	mustExec(t, db.Write, `UPDATE live_sources SET setup = '{"step":2}' WHERE id = 2`)
	if _, err := db.Write.ExecContext(ctx, `UPDATE live_sources SET setup = 'no json' WHERE id = 2`); err == nil {
		t.Error("a draft that is no JSON was stored")
	}
	// An entry forgets a channel that is deleted: its id may come back for another one.
	mustExec(t, db.Write, `UPDATE live_source_entries SET former_channel_id = (SELECT max(id) FROM live_channels) WHERE id = (SELECT min(id) FROM live_source_entries)`)
	mustExec(t, db.Write, `DELETE FROM live_channels WHERE id = (SELECT max(id) FROM live_channels)`)
	if got := text(db, `SELECT count(*) FROM live_source_entries WHERE former_channel_id IS NOT NULL`); got != "0" {
		t.Errorf("%s former entries of a deleted channel", got)
	}
	// The counter follows every insert and never goes back.
	mustExec(t, db.Write, `INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (500, 'stream', 'Neu', 'enc', 'https://tv.example', 1, 1)`)
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 500`)
	mustExec(t, db.Write, `INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (400, 'stream', 'Neu', 'enc', 'https://tv.example', 1, 1)`)
	if got := text(db, `SELECT last FROM live_source_ids`); got != "500" {
		t.Errorf("counter %s, want 500", got)
	}
}
