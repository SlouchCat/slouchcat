package store

import (
	"context"
	"testing"
)

// Migration 00109 (concept 32 package 2, sections 6.2 and 8.1): every account gets an empty folder key
// and an empty own quota; a key is unique when set and has 26 characters, a quota lies between 1 and
// 100 000 GB.
func TestMigration00109RecordingStorage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00109")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db.Write, `INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES
		(1, 'a@example.test', 'x', 'admin', 1, 1), (2, 'b@example.test', 'x', 'user', 1, 1)`)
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 109 AND is_applied = 1`:             "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                               "0",
		`SELECT count(*) FROM accounts WHERE recording_key IS NULL AND recording_quota_gb IS NULL`:    "2",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'accounts_recording_key'`: "1",
		`SELECT count(*) FROM settings WHERE key LIKE 'recording.%'`:                                  "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	key := "0123456789ABCDEFGHJKMNPQRS"
	mustExec(t, db.Write, `UPDATE accounts SET recording_key = ?, recording_quota_gb = 100000 WHERE id = 1`, key)
	mustExec(t, db.Write, `UPDATE accounts SET recording_quota_gb = 1 WHERE id = 2`)
	for what, query := range map[string]string{
		"a second account with the same key": `UPDATE accounts SET recording_key = '0123456789ABCDEFGHJKMNPQRS' WHERE id = 2`,
		"a key that is not 26 characters":    `UPDATE accounts SET recording_key = 'SHORT' WHERE id = 2`,
		"a quota of 0":                       `UPDATE accounts SET recording_quota_gb = 0 WHERE id = 2`,
		"a quota above 100 000":              `UPDATE accounts SET recording_quota_gb = 100001 WHERE id = 2`,
	} {
		if _, err := db.Write.ExecContext(ctx, query); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
}
