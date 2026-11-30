package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00093 (concept 28 stage 2, 07-datenmodell.md 3.11; AK-L-279) on a copy of the frozen
// state livetv-gruppen.sql with every kind of the inbox (the six of the wishes and a new episode)
// and every event of the deliveries (all eight, with pushed_to): every row survives column for
// column, pushed_to of 00085 stays the last column of deliveries, the indexes come back with
// notifications_live, every profile starts without titles in messages, and live_reminder is
// appended to the push rows that are switched on only (interpretation Z-9).
func TestMigration00093KeepsNotificationsAndDeliveries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	// The frozen state has the five wish kinds and four deliveries (wish_available, wish_review,
	// device_linked twice). Added: a new episode, the five other events (two over push with the
	// subscriptions they reached), and channel rows of the guest; the push row of the owner is
	// switched on, the guest has one switched-on push row that chose live_reminder already.
	extra := `
INSERT INTO notifications (id, profile_id, kind, item_id, parent_id, wish_id, dedupe_key, created_at, read_at)
SELECT 7, 2, 'new_episode', e.id, e.parent_id, NULL, 'episode:' || e.id, 1795500000000, 1795500001000
FROM items AS e WHERE e.kind = 'episode' ORDER BY e.id LIMIT 1;
INSERT INTO deliveries (id, account_id, profile_id, channel, event, source, subject, body, link, state, attempts,
                        last_error, created_at, sent_at, pushed_to) VALUES
    (5, 1, 1, 'push', 'new_content', 'library:1', 'Neu', 'Eine neue Folge', '/title/x', 'sent', 1, NULL, 1795500000000, 1795500000100, '[1,2]'),
    (6, 1, NULL, 'push', 'errors', 'job:scan', 'Fehler', 'Ein Job', NULL, 'failed', 5, 'push service answered 503', 1795500000200, NULL, '[1]'),
    (7, 1, NULL, 'email', 'invitations', NULL, 'Einladung', 'Angenommen', NULL, 'queued', 0, NULL, 1795500000300, NULL, NULL),
    (8, 2, 4, 'telegram', 'announcements', NULL, 'Hinweis', 'Text', NULL, 'skipped', 0, 'channel off', 1795500000400, NULL, NULL),
    (9, 2, 4, 'email', 'wish_status', 'wish:4:failed', 'Wunsch', 'Fehlgeschlagen', '/wishes', 'sent', 1, NULL, 1795500000500, 1795500000600, NULL);
INSERT INTO account_channels (account_id, channel, enabled, events, config, updated_at) VALUES
    (2, 'email', 1, '["announcements","wish_available"]', '{}', 1),
    (2, 'push', 1, '["announcements","live_reminder"]', '{}', 1),
    (2, 'telegram', 0, '["announcements"]', '{}', 1);
UPDATE account_channels SET enabled = 1 WHERE account_id = 1 AND channel IN ('push', 'email');
CREATE TABLE before_00093_channels AS SELECT account_id, channel, enabled, events FROM account_channels;
`
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-gruppen.sql")+extra)
	const notifCols = `id, profile_id, kind, item_id, parent_id, wish_id, dedupe_key, created_at, read_at`
	const delivCols = `id, account_id, profile_id, channel, event, source, subject, body, link, state, attempts, last_error, created_at, sent_at, pushed_to`
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00093")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	notifBefore := rowsAsText(t, db, `SELECT `+notifCols+` FROM notifications ORDER BY id`)
	delivBefore := rowsAsText(t, db, `SELECT `+delivCols+` FROM deliveries ORDER BY id`)
	for query, want := range map[string]int64{
		`SELECT count(DISTINCT kind) FROM notifications`:                               6,
		`SELECT count(DISTINCT event) FROM deliveries`:                                 8,
		`SELECT count(*) FROM deliveries WHERE pushed_to IS NOT NULL`:                  3,
		`SELECT count(*) FROM notifications WHERE kind = 'new_episode'`:                1,
		`SELECT count(*) FROM account_channels WHERE channel = 'push' AND enabled = 1`: 2,
	} {
		if got := queryInt(t, db.Read, query).Int64; got != want {
			t.Fatalf("before 00093: %s = %d, want %d", query, got, want)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if after := rowsAsText(t, db, `SELECT `+notifCols+` FROM notifications ORDER BY id`); !slices.Equal(notifBefore, after) {
		t.Errorf("notifications changed by the migration:\nbefore %v\nafter  %v", notifBefore, after)
	}
	if after := rowsAsText(t, db, `SELECT `+delivCols+` FROM deliveries ORDER BY id`); !slices.Equal(delivBefore, after) {
		t.Errorf("deliveries changed by the migration:\nbefore %v\nafter  %v", delivBefore, after)
	}
	count := func(query string) int64 {
		t.Helper()
		return queryInt(t, db.Read, query).Int64
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 93 AND is_applied = 1`:           1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                            0,
		`SELECT count(*) FROM sqlite_master WHERE name IN ('notifications_new', 'deliveries_new')`: 0,
		`SELECT count(*) FROM notifications WHERE live_ref IS NOT NULL OR live_detail IS NOT NULL`: 0,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name IN ('notifications_inbox', 'notifications_unread',
			'notifications_item', 'notifications_parent', 'notifications_wish', 'deliveries_state', 'deliveries_account',
			'deliveries_dedupe')`: 8,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'notifications_live'
			AND sql LIKE '%(live_ref) WHERE live_ref IS NOT NULL'`: 1,
		// pushed_to stays the last column, as 00085 added it (SELECT * of notify reads it there).
		`SELECT cid = (SELECT max(cid) FROM pragma_table_info('deliveries')) FROM pragma_table_info('deliveries') WHERE name = 'pushed_to'`: 1,
		// Every profile starts without titles in messages (SM-56).
		`SELECT count(*) FROM profiles WHERE live_notify_titles <> 0`:                           0,
		`SELECT "notnull" FROM pragma_table_info('profiles') WHERE name = 'live_notify_titles'`: 1,
		// Z-9: the switched-on push rows get live_reminder once at the end; the one that has it keeps
		// one; e-mail, Telegram and the switched-off rows keep their list; enabled never changes.
		`SELECT count(*) FROM account_channels AS c JOIN before_00093_channels AS b USING (account_id, channel)
		 WHERE c.channel = 'push' AND b.enabled = 1 AND b.events NOT LIKE '%live_reminder%'
		   AND c.events = json_insert(b.events, '$[#]', 'live_reminder')`: 1,
		`SELECT count(*) FROM account_channels AS c JOIN before_00093_channels AS b USING (account_id, channel)
		 WHERE b.events LIKE '%live_reminder%' AND c.events = b.events`: 1,
		`SELECT count(*) FROM account_channels AS c JOIN before_00093_channels AS b USING (account_id, channel)
		 WHERE (c.channel <> 'push' OR b.enabled = 0) AND c.events = b.events`: 4,
		`SELECT count(*) FROM account_channels AS c JOIN before_00093_channels AS b USING (account_id, channel)
		 WHERE c.enabled <> b.enabled`: 0,
		`SELECT count(*) FROM account_channels AS c
		 WHERE (SELECT count(*) FROM json_each(c.events) WHERE value = 'live_reminder') > 1`: 0,
		`SELECT count(*) FROM account_channels WHERE events LIKE '%live_reminder%'`: 2,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	exec := func(query string) error {
		_, err := db.Write.ExecContext(ctx, query)
		return err
	}
	ref := strings.Repeat("R", 26)
	// Every live kind with its detail (and a reference without a target: the entry outlives it),
	// the PIN entry without either, and the three live events of the deliveries.
	for _, kind := range []string{"live_reminder", "live_reminder_dropped", "live_recording_done", "live_recording_incomplete",
		"live_recording_failed", "live_recording_rejected", "live_quota_rejected_profile", "live_schedule_moved",
		"live_schedule_unclear", "live_schedule_conflict", "live_recording_deleted"} {
		q := `INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
			VALUES (1, '` + kind + `', '` + ref + `', '{"title":"Fiktiv"}', 'live:` + ref + `:` + kind + `', 1)`
		if err := exec(q); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO notifications (profile_id, kind, live_detail, dedupe_key, created_at) VALUES (2, 'live_schedule_moved', '{}', 'live:x:moved', 1)`,
		`INSERT INTO notifications (profile_id, kind, dedupe_key, created_at) VALUES (3, 'profile_pin_changed', 'pin:1795500000000', 1)`,
		`INSERT INTO deliveries (account_id, profile_id, channel, event, subject, body, created_at) VALUES (1, 1, 'push', 'live_reminder', 's', 'b', 1)`,
		`INSERT INTO deliveries (account_id, profile_id, channel, event, subject, body, created_at) VALUES (1, 1, 'email', 'live_recording_done', 's', 'b', 1)`,
		`INSERT INTO deliveries (account_id, profile_id, channel, event, subject, body, created_at, pushed_to) VALUES (1, 1, 'push', 'live_recording_failed', 's', 'b', 1, '[]')`,
		`UPDATE profiles SET live_notify_titles = 1 WHERE id = 2`,
	} {
		if err := exec(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	item := `(SELECT id FROM items WHERE kind = 'episode' ORDER BY id LIMIT 1)`
	for name, q := range map[string]string{
		"an unknown kind":               `INSERT INTO notifications (profile_id, kind, live_detail, dedupe_key, created_at) VALUES (1, 'live_unknown_kind', '{}', 'k1', 1)`,
		"a live kind without detail":    `INSERT INTO notifications (profile_id, kind, live_ref, dedupe_key, created_at) VALUES (1, 'live_reminder', '` + ref + `', 'k2', 1)`,
		"a live detail that is no JSON": `INSERT INTO notifications (profile_id, kind, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', 'not json', 'k3', 1)`,
		"a live reference of 25":        `INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', '` + ref[1:] + `', '{}', 'k4', 1)`,
		"a live kind with an item":      `INSERT INTO notifications (profile_id, kind, item_id, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', ` + item + `, '{}', 'k5', 1)`,
		"a live kind with a parent":     `INSERT INTO notifications (profile_id, kind, parent_id, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', ` + item + `, '{}', 'k6', 1)`,
		"a live kind with a wish":       `INSERT INTO notifications (profile_id, kind, wish_id, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', 3, '{}', 'k7', 1)`,
		"a PIN entry with a detail":     `INSERT INTO notifications (profile_id, kind, live_detail, dedupe_key, created_at) VALUES (1, 'profile_pin_changed', '{}', 'k8', 1)`,
		"a PIN entry with a reference":  `INSERT INTO notifications (profile_id, kind, live_ref, dedupe_key, created_at) VALUES (1, 'profile_pin_changed', '` + ref + `', 'k9', 1)`,
		"a PIN entry with an item":      `INSERT INTO notifications (profile_id, kind, item_id, dedupe_key, created_at) VALUES (1, 'profile_pin_changed', ` + item + `, 'k10', 1)`,
		"a PIN entry with a wish":       `INSERT INTO notifications (profile_id, kind, wish_id, dedupe_key, created_at) VALUES (1, 'profile_pin_changed', 3, 'k11', 1)`,
		"a wish kind with a detail":     `INSERT INTO notifications (profile_id, kind, wish_id, live_detail, dedupe_key, created_at) VALUES (1, 'wish_failed', 3, '{}', 'k12', 1)`,
		"a wish kind with a reference":  `INSERT INTO notifications (profile_id, kind, wish_id, live_ref, dedupe_key, created_at) VALUES (1, 'wish_failed', 3, '` + ref + `', 'k13', 1)`,
		"an episode with a detail":      `INSERT INTO notifications (profile_id, kind, item_id, live_detail, dedupe_key, created_at) VALUES (1, 'new_episode', ` + item + `, '{}', 'k14', 1)`,
		"a wish kind without wish":      `INSERT INTO notifications (profile_id, kind, item_id, dedupe_key, created_at) VALUES (1, 'wish_available', ` + item + `, 'k15', 1)`,
		"an episode without item":       `INSERT INTO notifications (profile_id, kind, dedupe_key, created_at) VALUES (1, 'new_episode', 'k16', 1)`,
		"a live key twice":              `INSERT INTO notifications (profile_id, kind, live_detail, dedupe_key, created_at) VALUES (1, 'live_reminder', '{}', 'live:` + ref + `:live_reminder', 2)`,
		"an unknown event":              `INSERT INTO deliveries (account_id, channel, event, subject, body, created_at) VALUES (1, 'push', 'live_unknown_event', 's', 'b', 1)`,
		"pushed_to that is no JSON":     `INSERT INTO deliveries (account_id, channel, event, subject, body, created_at, pushed_to) VALUES (1, 'push', 'live_reminder', 's', 'b', 1, 'x')`,
		"titles neither on nor off":     `UPDATE profiles SET live_notify_titles = 2 WHERE id = 1`,
	} {
		if err := exec(q); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A profile takes its live entries along.
	if err := exec(`DELETE FROM profiles WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM notifications WHERE kind = 'profile_pin_changed'`: 0,
		`SELECT count(*) FROM notifications WHERE kind GLOB 'live_*'`:           12,
		`SELECT count(*) FROM pragma_foreign_key_check`:                         0,
	} {
		if got := count(query); got != want {
			t.Errorf("after the inserts: %s = %d, want %d", query, got, want)
		}
	}
}
