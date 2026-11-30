package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00096 (concept 28 stage 3, 07-datenmodell.md 3.1 to 3.4 and 11.2; AK-L-279) on a copy of
// the frozen state livetv-programm.sql: channels, sources and settings keep every value and only get
// the columns of stage 3 (a source only the switch preload_enabled, off; no number per source,
// CLAUDE.md rule 11), the settings get the reception defaults of 07 3.1 with preload_global on
// (interpretation Z-1) and idle_check_others off (Z-7), and the view live_visible_channels stays as
// it is (Z-2). The new tables and columns hold the rules of the drafts: a channel or the default
// carries a schedule exactly with 'scheduled', windows cross midnight. Deleting a schedule in use
// fails on the foreign key until the channels are back on "Standard"; its windows go along.
func TestMigration00096LiveReception(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-programm.sql"))
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00096")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	columns := func(table string) []string {
		t.Helper()
		return rowsAsText(t, db, `SELECT name FROM pragma_table_info('`+table+`') ORDER BY cid`)
	}
	tables := []string{"live_channels", "live_sources", "live_config"}
	colsBefore := map[string][]string{}
	rowsBefore := map[string][]string{}
	for _, table := range tables {
		colsBefore[table] = columns(table)
		rowsBefore[table] = rowsAsText(t, db, `SELECT * FROM `+table+` ORDER BY rowid`)
	}
	viewBefore := rowsAsText(t, db, `SELECT sql FROM sqlite_master WHERE name = 'live_visible_channels'`)
	if len(rowsBefore["live_channels"]) != 7 || len(rowsBefore["live_sources"]) != 3 {
		t.Fatalf("frozen state with %d channels and %d sources, want 7 and 3", len(rowsBefore["live_channels"]), len(rowsBefore["live_sources"]))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Up to 00096 only: 00097 changes the check interval and stage 4 (00098) adds the timeshift columns
	// of live_config; their tests check them.
	opts = Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00097")
	db, err = Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	added := map[string][]string{
		"live_channels": {"strategy", "schedule_id"},
		"live_sources":  {"preload_enabled"},
		"live_config": {"default_strategy", "default_schedule_id", "preload_global", "preload_per_direction", "preload_max",
			"automatic_keep", "automatic_favorites", "idle_check_hours", "idle_check_others"},
	}
	for _, table := range tables {
		if got, want := columns(table), append(slices.Clone(colsBefore[table]), added[table]...); !slices.Equal(got, want) {
			t.Errorf("%s columns after the migration:\n got  %v\n want %v", table, got, want)
		}
		after := rowsAsText(t, db, `SELECT `+strings.Join(colsBefore[table], ", ")+` FROM `+table+` ORDER BY rowid`)
		if !slices.Equal(rowsBefore[table], after) {
			t.Errorf("%s rows changed by the migration:\nbefore %v\nafter  %v", table, rowsBefore[table], after)
		}
	}
	if after := rowsAsText(t, db, `SELECT sql FROM sqlite_master WHERE name = 'live_visible_channels'`); !slices.Equal(viewBefore, after) {
		t.Errorf("view live_visible_channels changed: before %v, after %v", viewBefore, after)
	}
	count := func(query string) int64 {
		t.Helper()
		return queryInt(t, db.Read, query).Int64
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 96 AND is_applied = 1`:    1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                     0,
		`SELECT count(*) FROM live_channels WHERE strategy IS NULL AND schedule_id IS NULL`: 7,
		`SELECT count(*) FROM live_sources WHERE preload_enabled = 0`:                       3,
		`SELECT count(*) FROM live_config WHERE default_strategy = 'on_demand' AND default_schedule_id IS NULL
			AND preload_global = 1 AND preload_per_direction = 1 AND preload_max = 4 AND automatic_keep = 3
			AND automatic_favorites = 1 AND idle_check_hours = 6 AND idle_check_others = 0`: 1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('live_reception_schedules', 'live_reception_windows')`: 2,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND (
			(name = 'live_reception_windows_schedule' AND sql LIKE '%(schedule_id)') OR
			(name = 'live_channels_strategy' AND sql LIKE '%(strategy) WHERE strategy IS NOT NULL') OR
			(name = 'live_channels_schedule' AND sql LIKE '%(schedule_id) WHERE schedule_id IS NOT NULL'))`: 3,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	w := db.Write
	for _, q := range []string{
		`INSERT INTO live_reception_schedules (id, name, tz, created_at, updated_at) VALUES (1, 'Abends', 'Europe/Zurich', 1, 1)`,
		`INSERT INTO live_reception_schedules (id, name, tz, created_at, updated_at) VALUES (2, 'Nacht', 'UTC', 1, 1)`,
		`INSERT INTO live_reception_schedules (id, name, tz, created_at, updated_at) VALUES (3, '` + strings.Repeat("n", 100) + `', 'UTC', 1, 1)`,
		// Every day 18:00 to 23:00, Monday to Friday 22:00 to 02:00 of the next day, all of Monday.
		`INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES (1, 127, 1080, 1380)`,
		`INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES (1, 31, 1320, 120)`,
		`INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES (2, 1, 0, 1440)`,
		`UPDATE live_channels SET strategy = 'scheduled', schedule_id = 1 WHERE id = 1`,
		`UPDATE live_channels SET strategy = 'permanent' WHERE id = 2`,
		`UPDATE live_channels SET strategy = 'automatic' WHERE id = 6`,
		`UPDATE live_channels SET strategy = 'on_demand' WHERE id = 7`,
		`UPDATE live_sources SET preload_enabled = 1 WHERE id = 1`,
		`UPDATE live_config SET default_strategy = 'scheduled', default_schedule_id = 2`,
		`UPDATE live_config SET preload_global = 0, preload_per_direction = 0, preload_max = 0, automatic_keep = 0,
			automatic_favorites = 0, idle_check_hours = NULL, idle_check_others = 1`,
		`UPDATE live_config SET preload_per_direction = 2, preload_max = 16, automatic_keep = 10, idle_check_hours = 24`,
	} {
		mustExec(t, w, q)
	}

	insertSchedule := `INSERT INTO live_reception_schedules (name, tz, created_at, updated_at) VALUES `
	insertWindow := `INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute) VALUES `
	for what, q := range map[string]string{
		"a schedule without name":            insertSchedule + `('', 'UTC', 1, 1)`,
		"a schedule name of 101":             insertSchedule + `('` + strings.Repeat("n", 101) + `', 'UTC', 1, 1)`,
		"a second schedule of the same name": insertSchedule + `('Abends', 'UTC', 1, 1)`,
		"a schedule without zone":            insertSchedule + `('Leer', '', 1, 1)`,
		"a zone of 65":                       insertSchedule + `('Lang', '` + strings.Repeat("z", 65) + `', 1, 1)`,
		"a window without weekday":           insertWindow + `(2, 0, 60, 120)`,
		"a window with an eighth weekday":    insertWindow + `(2, 128, 60, 120)`,
		"a start before midnight":            insertWindow + `(2, 1, -1, 120)`,
		"a start at 24:00":                   insertWindow + `(2, 1, 1440, 120)`,
		"an end at 00:00":                    insertWindow + `(2, 1, 60, 0)`,
		"an end after 24:00":                 insertWindow + `(2, 1, 60, 1441)`,
		"an empty window":                    insertWindow + `(2, 1, 60, 60)`,
		"a window of an unknown schedule":    insertWindow + `(99, 1, 60, 120)`,
		"an unknown strategy":                `UPDATE live_channels SET strategy = 'always' WHERE id = 7`,
		"scheduled without a schedule":       `UPDATE live_channels SET strategy = 'scheduled' WHERE id = 7`,
		"a schedule with permanent":          `UPDATE live_channels SET schedule_id = 2 WHERE id = 2`,
		"a schedule on Standard":             `UPDATE live_channels SET schedule_id = 2 WHERE id = 3`,
		"a channel on an unknown schedule":   `UPDATE live_channels SET strategy = 'scheduled', schedule_id = 99 WHERE id = 7`,
		"preload neither on nor off":         `UPDATE live_sources SET preload_enabled = 2 WHERE id = 2`,
		"an unknown default strategy":        `UPDATE live_config SET default_strategy = 'always', default_schedule_id = NULL`,
		"a default scheduled without one":    `UPDATE live_config SET default_schedule_id = NULL`,
		"a default schedule on on_demand":    `UPDATE live_config SET default_strategy = 'on_demand'`,
		"a default on an unknown schedule":   `UPDATE live_config SET default_schedule_id = 99`,
		"global preload neither on nor off":  `UPDATE live_config SET preload_global = 2`,
		"three per direction":                `UPDATE live_config SET preload_per_direction = 3`,
		"a negative per direction":           `UPDATE live_config SET preload_per_direction = -1`,
		"a preload limit of 17":              `UPDATE live_config SET preload_max = 17`,
		"a negative preload limit":           `UPDATE live_config SET preload_max = -1`,
		"automatic keeping 11":               `UPDATE live_config SET automatic_keep = 11`,
		"automatic keeping -1":               `UPDATE live_config SET automatic_keep = -1`,
		"favourites neither on nor off":      `UPDATE live_config SET automatic_favorites = 2`,
		"checks every 12 hours":              `UPDATE live_config SET idle_check_hours = 12`,
		"checks every 0 hours":               `UPDATE live_config SET idle_check_hours = 0`,
		"other checks neither on nor off":    `UPDATE live_config SET idle_check_others = 2`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// AK-L-279: a schedule in use cannot go without the step of the service, neither on a channel
	// nor as the default. After the channels are back on "Standard" it goes with its windows.
	for what, q := range map[string]string{
		"a schedule of a channel": `DELETE FROM live_reception_schedules WHERE id = 1`,
		"the default schedule":    `DELETE FROM live_reception_schedules WHERE id = 2`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("deleting %s without the step was accepted", what)
		}
	}
	mustExec(t, w, `UPDATE live_channels SET strategy = NULL, schedule_id = NULL WHERE schedule_id = 1`)
	mustExec(t, w, `DELETE FROM live_reception_schedules WHERE id = 1`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_reception_schedules`:                        2,
		`SELECT count(*) FROM live_reception_windows`:                          1,
		`SELECT count(*) FROM live_reception_windows WHERE schedule_id = 2`:    1,
		`SELECT count(*) FROM live_channels WHERE id = 1 AND strategy IS NULL`: 1,
		`SELECT count(*) FROM live_channels WHERE strategy IS NOT NULL`:        3,
		`SELECT count(*) FROM pragma_foreign_key_check`:                        0,
	} {
		if got := count(query); got != want {
			t.Errorf("after deleting: %s = %d, want %d", query, got, want)
		}
	}
}
