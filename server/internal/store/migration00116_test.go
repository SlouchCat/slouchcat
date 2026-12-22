package store

import (
	"context"
	"testing"
)

// Migration 00116 (concept 32 package 8, section 16): the played time of the recordings gets an index
// on its quarter hour; every row stays as it was.
func TestMigration00116WatchTimeQuarter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00116")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db.Write, `INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (1, 'a@example.test', 'x', 'admin', 1, 1)`)
	mustExec(t, db.Write, `INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (1, 1, 'Eins', 18, 1, 1, 1)`)
	mustExec(t, db.Write, `INSERT INTO recording_watch_time (profile_id, quarter, played_ms) VALUES (1, 1997344, 900000), (1, 1997345, 1000)`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for query, want := range map[string]int{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 116 AND is_applied = 1`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   0,
		`SELECT count(*) FROM recording_watch_time WHERE profile_id = 1
			AND ((quarter = 1997344 AND played_ms = 900000) OR (quarter = 1997345 AND played_ms = 1000))`: 2,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'recording_watch_time_quarter'
			AND tbl_name = 'recording_watch_time' AND sql LIKE '%(quarter, played_ms)'`: 1,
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
