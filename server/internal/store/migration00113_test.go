package store

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
)

// rowsOf returns every row of query as text, in the order of the query.
func rowsOf(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Migration 00113 (concept 32 package 4c, sections 6.6, 15 and 16): the delete list, the history,
// and the inbox and the deliveries rebuilt for the two kinds of a recording that ended badly. Every
// notification and delivery of the state before survives the rebuild with every value.
func TestMigration00113DeletionsHistoryNotifications(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	replay(t, path, frozenState(t, "aufnahmen-3b2.sql"))
	const notificationsQ = `SELECT json_array(id, profile_id, kind, item_id, parent_id, wish_id, dedupe_key, created_at, read_at) FROM notifications ORDER BY id`
	const deliveriesQ = `SELECT json_array(id, account_id, profile_id, channel, event, source, subject, body, link, state, attempts,
		last_error, created_at, sent_at, pushed_to) FROM deliveries ORDER BY id`
	dsn := (&url.URL{Scheme: "file", Path: path}).String()
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	notifications, deliveries := rowsOf(t, raw, notificationsQ), rowsOf(t, raw, deliveriesQ)
	_ = raw.Close()
	if len(notifications) == 0 || len(deliveries) == 0 {
		t.Fatal("the frozen state has no notifications or deliveries")
	}
	db, err := Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := rowsOf(t, db.Write, notificationsQ); !slices.Equal(got, notifications) {
		t.Errorf("notifications after 00113:\n%v\nwant\n%v", got, notifications)
	}
	if got := rowsOf(t, db.Write, deliveriesQ); !slices.Equal(got, deliveries) {
		t.Errorf("deliveries after 00113:\n%v\nwant\n%v", got, deliveries)
	}
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := db.Write.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 113 AND is_applied = 1`:                     1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                       0,
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'recordings_gone_from_history'`: 1,
		`SELECT count(*) FROM pragma_index_list('notifications') WHERE name IN ('notifications_inbox', 'notifications_unread',
			'notifications_item', 'notifications_parent', 'notifications_wish', 'notifications_recording')`: 6,
		`SELECT count(*) FROM pragma_index_list('deliveries') WHERE name IN ('deliveries_state', 'deliveries_account', 'deliveries_dedupe')`: 3,
		`SELECT count(*) FROM pragma_foreign_key_list('notifications') WHERE "table" = 'recordings' AND on_delete = 'CASCADE'`:               1,
		`SELECT count(*) FROM pragma_foreign_key_list('recording_history') WHERE "table" = 'accounts' AND on_delete = 'CASCADE'`:             1,
		`SELECT count(*) FROM pragma_table_info('recording_history') WHERE name IN ('title', 'profile_id')`:                                  0,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	// The two new kinds need their recording and nothing else; the other kinds never carry one.
	mustExec(t, db.Write, `INSERT INTO notifications (profile_id, kind, recording_id, dedupe_key, created_at) VALUES (1, 'recording_failed', 2, 'recording:2:recording_failed', 1)`)
	mustExec(t, db.Write, `INSERT INTO deliveries (account_id, channel, event, subject, body, created_at) VALUES (1, 'email', 'recording_incomplete', 's', 'b', 1)`)
	for what, q := range map[string]string{
		"a recording kind without its recording": `INSERT INTO notifications (profile_id, kind, dedupe_key, created_at) VALUES (1, 'recording_incomplete', 'x1', 1)`,
		"a recording kind with an item":          `INSERT INTO notifications (profile_id, kind, recording_id, item_id, dedupe_key, created_at) SELECT 1, 'recording_failed', 2, id, 'x2', 1 FROM items LIMIT 1`,
		"a new episode with a recording":         `INSERT INTO notifications (profile_id, kind, recording_id, item_id, dedupe_key, created_at) SELECT 1, 'new_episode', 2, id, 'x3', 1 FROM items LIMIT 1`,
		"an unknown kind":                        `INSERT INTO notifications (profile_id, kind, recording_id, dedupe_key, created_at) VALUES (1, 'recording_completed', 2, 'x4', 1)`,
		"an unknown event":                       `INSERT INTO deliveries (account_id, channel, event, subject, body, created_at) VALUES (1, 'email', 'recording_completed', 's', 'b', 1)`,
		"a place listed twice":                   `INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at) VALUES ('recording', 'TVZ6XJ3M8D0K2Q5R7S9T1V4W6Y', 'a', 0, 1), ('account', 'TVZ6XJ3M8D0K2Q5R7S9T1V4W6Y', 'a', 0, 1)`,
		"a store id of the wrong length":         `INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at) VALUES ('recording', 'short', 'a', 0, 1)`,
		"an unknown kind of entry":               `INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at) VALUES ('file', 'TVZ6XJ3M8D0K2Q5R7S9T1V4W6Y', 'b', 0, 1)`,
		"an unknown outcome":                     `INSERT INTO recording_history (account_id, channel_name, kind, outcome, created_at, updated_at) VALUES (1, 'Eins', 'single', 'planned', 1, 1)`,
		"a second row of one recording": `INSERT INTO recording_history (account_id, recording_id, channel_name, kind, created_at, updated_at)
			VALUES (1, 4, 'Eins', 'single', 1, 1), (1, 4, 'Eins', 'single', 1, 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// The history: a row with an outcome keeps itself when its recording goes, without the reference;
	// a row without an outcome goes with it. The inbox entry of the recording goes with it.
	mustExec(t, db.Write, `INSERT INTO recording_history (account_id, recording_id, channel_name, kind, outcome, created_at, updated_at)
		VALUES (1, 2, 'Nachrichten', 'single', 'completed', 1, 1), (1, 4, 'Kino Eins', 'single', NULL, 1, 1)`)
	mustExec(t, db.Write, `DELETE FROM recordings WHERE id IN (2, 4)`)
	if n := count(`SELECT count(*) FROM recording_history WHERE recording_id IS NULL AND outcome = 'completed'`); n != 1 {
		t.Errorf("the history row of the deleted recording: %d", n)
	}
	if n := count(`SELECT count(*) FROM recording_history`); n != 1 {
		t.Errorf("history rows %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM notifications WHERE recording_id IS NOT NULL`); n != 0 {
		t.Errorf("inbox entries of a deleted recording: %d", n)
	}
	// The history goes with its account.
	mustExec(t, db.Write, `DELETE FROM accounts WHERE id = 1`)
	if n := count(`SELECT count(*) FROM recording_history`); n != 0 {
		t.Errorf("history rows of a deleted account: %d", n)
	}
}
