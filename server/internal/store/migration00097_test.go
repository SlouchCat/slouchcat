package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
)

// Migration 00097 (concept 28 stage 3, AK-L-092; Marco, 30 November 2026): the factory value of
// idle_check_hours becomes 24. A database of 00096 whose settings nobody ever saved (updated_at 0)
// goes from 6 to 24; whatever was saved once stays, also 6 and NULL (off), and nothing else of the
// row changes. A fresh database has 24. The table of the last checks takes one row per channel, of an
// existing channel and a known reason only.
func TestMigration00097LiveCheckInterval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	const columns = `SELECT name FROM pragma_table_info('live_config') WHERE name <> 'idle_check_hours' ORDER BY cid`
	for name, c := range map[string]struct {
		set   string // what the settings were on 00096
		hours string
	}{
		"never saved":       {"", "24"},
		"saved by hand: 6":  {`UPDATE live_config SET idle_check_hours = 6, updated_at = 1796000000000`, "6"},
		"saved by hand: 24": {`UPDATE live_config SET idle_check_hours = 24, updated_at = 1796000000000`, "24"},
		"saved by hand: off": {`UPDATE live_config SET idle_check_hours = NULL, max_ingests = 12, updated_at = 1796000000000`,
			"NULL"},
		"something else saved by hand": {`UPDATE live_config SET grace_seconds = 60, updated_at = 1796000000000`, "6"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := t.TempDir()
			replay(t, cfg+"/"+FileName, frozenState(t, "livetv-programm.sql"))
			opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: logger}
			opts.migrations = migrationsBefore(t, "00097")
			db, err := Open(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			mustExec(t, db.Write, `UPDATE live_config SET updated_at = 0`)
			if c.set != "" {
				mustExec(t, db.Write, c.set)
			}
			cols := rowsAsText(t, db, columns)
			before := map[string][]string{}
			for _, col := range cols {
				before[col] = rowsAsText(t, db, `SELECT `+col+` FROM live_config`)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			opts.migrations = nil
			if db, err = Open(ctx, opts); err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got := rowsAsText(t, db, `SELECT coalesce(idle_check_hours, 'NULL') FROM live_config`); !slices.Equal(got, []string{c.hours}) {
				t.Errorf("idle_check_hours %v, want %s", got, c.hours)
			}
			for _, col := range cols {
				if after := rowsAsText(t, db, `SELECT `+col+` FROM live_config`); !slices.Equal(before[col], after) {
					t.Errorf("%s changed from %v to %v", col, before[col], after)
				}
			}
		})
	}

	t.Run("fresh database", func(t *testing.T) {
		t.Parallel()
		db, err := Open(ctx, Options{ConfigDir: t.TempDir(), Version: "migration-test", Logger: logger})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if got := queryInt(t, db.Read, `SELECT count(*) FROM live_config WHERE idle_check_hours = 24 AND updated_at = 0`).Int64; got != 1 {
			t.Errorf("a fresh database does not check every 24 hours")
		}
		mustExec(t, db.Write, `INSERT INTO live_channels (id, name, name_norm, sort_key, created_at, updated_at) VALUES (1, 'A', 'a', 'a', 0, 0)`)
		mustExec(t, db.Write, `INSERT INTO live_channel_checks (channel_id, checked_at, reason) VALUES (1, 5, 'favorite')`)
		for what, q := range map[string]string{
			"a second row of a channel": `INSERT INTO live_channel_checks (channel_id, checked_at, reason) VALUES (1, 6, 'other')`,
			"an unknown channel":        `INSERT INTO live_channel_checks (channel_id, checked_at, reason) VALUES (2, 6, 'other')`,
			"an unknown reason":         `UPDATE live_channel_checks SET reason = 'import'`,
		} {
			if _, err := db.Write.ExecContext(ctx, q); err == nil {
				t.Errorf("%s was accepted", what)
			}
		}
		if n := queryInt(t, db.Read, `SELECT count(*) FROM pragma_foreign_key_check`).Int64; n != 0 {
			t.Errorf("foreign_key_check: %d violations", n)
		}
	})
}
