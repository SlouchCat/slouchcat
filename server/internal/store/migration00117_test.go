package store

import (
	"context"
	"testing"
)

// Migration 00117 (decision E-M24): the programme sources forget the validators of their last load
// once, so the next load reads the file anew instead of a 304; everything else stays as it was.
func TestMigration00117GuideValidators(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00117")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db.Write, `INSERT INTO live_sources (id, kind, name, address_enc, origin, fetch_etag, fetch_last_modified, sync_at, sync_result, created_at, updated_at)
		VALUES (1, 'guide', 'Programm', 'v1:x', 'http://a.example', '"v1"', 'Mon, 21 Dec 2026 10:00:00 GMT', 5, 'unchanged', 1, 2),
		       (2, 'list', 'Liste', 'v1:y', 'http://b.example', '"l1"', NULL, 6, 'ok', 1, 2)`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for query, want := range map[string]int{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 117 AND is_applied = 1`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   0,
		`SELECT count(*) FROM live_sources WHERE id = 1 AND fetch_etag IS NULL AND fetch_last_modified IS NULL
			AND name = 'Programm' AND address_enc = 'v1:x' AND sync_at = 5 AND sync_result = 'unchanged' AND updated_at = 2`: 1,
		`SELECT count(*) FROM live_sources WHERE id = 2 AND fetch_etag = '"l1"' AND sync_at = 6`: 1,
	} {
		var got int
		if err := db.Read.QueryRowContext(ctx, query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
}
