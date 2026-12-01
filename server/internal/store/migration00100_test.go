package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
)

// Migration 00100 (concept 28 stage 5, eighth amendment to question 37, 07-datenmodell.md 3.11) on
// a copy of the frozen state livetv-aufnahmen.sql: the inbox learns the kind live_channel_gone (one
// entry per profile and deleted channel with the number of its cancelled appointments). Every row
// and every index stays as it was; before the migration the kind is refused.
func TestMigration00100LiveChannelGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-aufnahmen.sql"))
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00100")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
		VALUES (1, 'live_channel_gone', NULL, '{"channelId":7,"count":2}', 'live:channel:7:1', 1)`
	if _, err := db.Write.ExecContext(ctx, insert); err == nil {
		t.Fatal("live_channel_gone accepted before the migration")
	}
	rowsBefore := rowsAsText(t, db, `SELECT * FROM notifications ORDER BY id`)
	indexesBefore := rowsAsText(t, db, `SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'notifications' ORDER BY name`)
	if len(rowsBefore) == 0 {
		t.Fatal("frozen state without notifications")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if after := rowsAsText(t, db, `SELECT * FROM notifications ORDER BY id`); !slices.Equal(rowsBefore, after) {
		t.Errorf("notifications changed:\nbefore %v\nafter  %v", rowsBefore, after)
	}
	if after := rowsAsText(t, db, `SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = 'notifications' ORDER BY name`); !slices.Equal(indexesBefore, after) {
		t.Errorf("indexes changed:\nbefore %v\nafter  %v", indexesBefore, after)
	}
	if _, err := db.Write.ExecContext(ctx, insert); err != nil {
		t.Fatalf("live_channel_gone refused after the migration: %v", err)
	}
	// The kind is a live kind: it needs its detail and points at no item or wish.
	if _, err := db.Write.ExecContext(ctx, `INSERT INTO notifications (profile_id, kind, dedupe_key, created_at)
		VALUES (1, 'live_channel_gone', 'live:channel:8:1', 1)`); err == nil {
		t.Fatal("live_channel_gone without its detail accepted")
	}
	if n := rowsAsText(t, db, `SELECT count(*) FROM pragma_foreign_key_check`); len(n) != 1 || n[0] != "0" {
		t.Fatalf("foreign key check %v", n)
	}
}
