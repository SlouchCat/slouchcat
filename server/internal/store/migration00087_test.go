package store

import (
	"context"
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/migrations"
)

// Migration 00087 (concept 28, 07-datenmodell.md 3.1 to 3.3): the settings row with the values of
// 04 section 14, the sources with encrypted values in the form v<n>: (also the placeholder v0: of a
// backup without secrets, RD-08), the channels that are never deleted while anything points at them,
// and the view live_visible_channels. Deleting a source takes its headers, origins, runs and source
// entries along.
func TestMigration00087LiveCatalog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, testOptions(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := db.Write
	count := func(query string) int64 {
		t.Helper()
		return queryInt(t, db.Read, query).Int64
	}

	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 87 AND is_applied = 1`: 1,
		`SELECT count(*) FROM live_config WHERE id = 1 AND max_ingests = 8 AND ring_budget_mb IS NULL AND grace_seconds = 30
			AND max_sessions = 20 AND transcode_share_pct = 50 AND alert_after_minutes = 10 AND alert_used_only = 1 AND updated_at = 0`: 1,
		`SELECT count(*) FROM live_config`: 1,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	// No column of a later stage (07 11.2; CLAUDE.md rule 11). live_sources.listen_interface came
	// with stage H (00091), refresh_minutes, refresh_at_minute, next_refresh_at and guard_incomplete
	// with stage 1b (00092), the guide columns of live_config (epg_days, epg_lookback_hours,
	// epg_images) with stage 2 (00094), the reception columns of live_config, live_sources and
	// live_channels with stage 3 (00096), the timeshift columns of live_config with stage 4 (00098);
	// each is tested there.
	for table, columns := range map[string][]string{
		"live_config": {"dvr_pre_minutes", "default_quota_bytes"},
	} {
		for _, c := range columns {
			if n := queryInt(t, db.Read, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, c).Int64; n != 0 {
				t.Errorf("%s.%s exists before its stage", table, c)
			}
		}
	}

	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, site, username_enc, password_enc, created_at, updated_at)
			VALUES (1, 'xtream', 'Anbieter', 'v1:abc', 'http://tv.example.invalid', 'v1:u', 'v1:p', 1, 1)`,
		// The placeholder of a backup without secrets keeps every rule (RD-08).
		`INSERT INTO live_sources (id, kind, name, url_enc, username_enc, password_enc, user_agent_enc, created_at, updated_at)
			VALUES (2, 'xtream', 'Gesichert', 'v0:', 'v0:', 'v0:', 'v0:', 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, file_sha256, created_at, updated_at)
			VALUES (3, 'm3u_file', 'Datei', '` + strings.Repeat("a", 64) + `', 1, 1)`,
		`INSERT INTO live_source_headers (source_id, name, value_enc, position) VALUES (1, 'X-Token', 'v2:x', 0), (2, 'X-Token', 'v0:', 0)`,
		`INSERT INTO live_source_origins (source_id, origin, added_by, created_at) VALUES (1, 'http://tv.example.invalid', 'default', 1)`,
		`INSERT INTO live_source_imports (id, source_id, trigger, started_at, outcome) VALUES (1, 1, 'manual', 1, 'ok')`,
		`INSERT INTO live_source_imports (id, source_id, trigger, started_at, outcome) VALUES (2, NULL, 'test', 1, 'preview')`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at) VALUES
			(1, 'Erster', 'erster', 'erster', 1, 1, 1), (2, 'Zweiter', 'zweiter', 'zweiter', 2, 1, 1),
			(3, 'Weg', 'weg', 'weg', NULL, 1, 1), (4, 'Aus', 'aus', 'aus', 4, 1, 1), (5, 'Grab', 'grab', 'grab', NULL, 1, 1)`,
		`UPDATE live_channels SET missing_since = 5 WHERE id = 3`,
		`UPDATE live_channels SET enabled = 0, disabled_at = 5 WHERE id = 4`,
		`UPDATE live_channels SET enabled = 0, disabled_at = 5, deleted_at = 5 WHERE id = 5`,
		`INSERT INTO live_channel_locks (channel_id, field, locked_at) VALUES (1, 'name', 1)`,
		`INSERT INTO live_channel_categories (channel_id, category) VALUES (1, 'news'), (1, 'regional')`,
		`INSERT INTO live_channel_streams (id, channel_id, source_id, rank, xtream_stream_id, name_in_source, name_key, scheme, state_since, seen_at, created_at, updated_at)
			VALUES (1, 1, 1, 1, 42, 'Erster HD', 'erster hd|', 'http', 1, 1, 1, 1)`,
		`INSERT INTO live_channel_streams (id, channel_id, source_id, rank, url_enc, name_in_source, name_key, scheme, state_since, seen_at, created_at, updated_at)
			VALUES (2, 2, 3, 1, 'v1:s', 'Zweiter', 'zweiter|', 'https', 1, 1, 1, 1)`,
		`INSERT INTO live_source_import_items (import_id, seq, kind, channel_id, stream_id, entry_name) VALUES (1, 1, 'new', 1, 1, 'Erster HD')`,
	} {
		mustExec(t, w, q)
	}

	// Only enabled channels that are neither missing nor deleted are visible (DR-16).
	if got := queryText(t, db, `SELECT group_concat(id, ',') FROM (SELECT id FROM live_visible_channels ORDER BY id)`); got != "1,2" {
		t.Errorf("visible channels %q, want 1,2", got)
	}

	for what, q := range map[string]string{
		"a secret in clear":                  `UPDATE live_sources SET url_enc = 'http://tv.example.invalid/get.php' WHERE id = 1`,
		"a password in clear":                `UPDATE live_sources SET password_enc = 'geheim' WHERE id = 1`,
		"a header value in clear":            `INSERT INTO live_source_headers (source_id, name, value_enc, position) VALUES (1, 'X-Other', 'clear', 1)`,
		"a header name with a colon":         `INSERT INTO live_source_headers (source_id, name, value_enc, position) VALUES (1, 'X:Bad', 'v1:x', 1)`,
		"a stream address in clear":          `UPDATE live_channel_streams SET url_enc = 'http://x.example.invalid/1.ts' WHERE id = 2`,
		"a channel logo address in clear":    `UPDATE live_channels SET logo_mode = 'url', logo_url_enc = 'http://x.example.invalid/l.png' WHERE id = 1`,
		"xtream without credentials":         `INSERT INTO live_sources (kind, name, url_enc, created_at, updated_at) VALUES ('xtream', 'x', 'v1:a', 1, 1)`,
		"a file source with an address":      `INSERT INTO live_sources (kind, name, url_enc, file_sha256, created_at, updated_at) VALUES ('m3u_file', 'x', 'v1:a', '` + strings.Repeat("b", 64) + `', 1, 1)`,
		"an address source without address":  `INSERT INTO live_sources (kind, name, created_at, updated_at) VALUES ('m3u_url', 'x', 1, 1)`,
		"a user without a password":          `INSERT INTO live_sources (kind, name, url_enc, username_enc, created_at, updated_at) VALUES ('m3u_url', 'x', 'v1:a', 'v1:u', 1, 1)`,
		"quarantine without a retry":         `UPDATE live_sources SET access_state = 'check' WHERE id = 1`,
		"an import error as free text":       `UPDATE live_sources SET import_error = 'Timeout bei http://x' WHERE id = 1`,
		"a run without source not a preview": `INSERT INTO live_source_imports (source_id, trigger, started_at, outcome) VALUES (NULL, 'manual', 1, 'ok')`,
		"a number taken twice":               `UPDATE live_channels SET number = 1 WHERE id = 2`,
		"disabled without its time":          `UPDATE live_channels SET enabled = 0 WHERE id = 1`,
		"a tombstone with a number":          `UPDATE live_channels SET enabled = 0, disabled_at = 1, deleted_at = 1 WHERE id = 1`,
		"merged without a tombstone":         `UPDATE live_channels SET merged_into = 2 WHERE id = 1`,
		"an unknown category":                `INSERT INTO live_channel_categories (channel_id, category) VALUES (2, 'adult')`,
		"a stream without address or id":     `INSERT INTO live_channel_streams (channel_id, source_id, rank, name_in_source, name_key, scheme, state_since, seen_at, created_at, updated_at) VALUES (2, 1, 2, 'x', 'x|', 'http', 1, 1, 1, 1)`,
		"an xtream id twice in one source":   `INSERT INTO live_channel_streams (channel_id, source_id, rank, xtream_stream_id, name_in_source, name_key, scheme, state_since, seen_at, created_at, updated_at) VALUES (2, 1, 2, 42, 'x', 'x|', 'http', 1, 1, 1, 1)`,
		"a channel that has source entries":  `DELETE FROM live_channels WHERE id = 1`,
		"a second settings row":              `INSERT INTO live_config (id, updated_at) VALUES (2, 0)`,
		"a ring budget below 64 MB":          `UPDATE live_config SET ring_budget_mb = 32`,
		"an alert after 7 minutes":           `UPDATE live_config SET alert_after_minutes = 7`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// Deleting a source takes everything of it along; the channels stay (07 3.2, 10.3).
	mustExec(t, w, `DELETE FROM live_sources WHERE id = 1`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_source_headers WHERE source_id = 1`:     0,
		`SELECT count(*) FROM live_source_origins`:                         0,
		`SELECT count(*) FROM live_source_imports`:                         1,
		`SELECT count(*) FROM live_source_import_items`:                    0,
		`SELECT count(*) FROM live_channel_streams`:                        1,
		`SELECT count(*) FROM live_channels`:                               5,
		`SELECT count(*) FROM live_source_headers WHERE value_enc = 'v0:'`: 1,
	} {
		if got := count(query); got != want {
			t.Errorf("after deleting the source: %s = %d, want %d", query, got, want)
		}
	}
	if got := count(`SELECT count(*) FROM pragma_foreign_key_check`); got != 0 {
		t.Errorf("foreign_key_check: %d violations", got)
	}
}

// RD-04 (07 1.4): every child column of a foreign key of a live table leads an index whose only
// condition, if any, is that column IS NOT NULL, so deleting a parent never scans a child table;
// live_config is the one-row exception. No live table points at items, media_files or tracks
// (CLAUDE.md rule 2), and no live table is missing from the check.
func TestLiveForeignKeysHaveIndexes(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), testOptions(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables []string
	for _, r := range textRows(t, db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name GLOB 'live_*' AND name <> 'live_config' ORDER BY name`) {
		tables = append(tables, r[0])
	}
	if len(tables) != 31 {
		t.Errorf("live tables %v, want the 15 of stage 1a, live_net_targets of stage H, the 3 of stage 1b, the 4 of stage 2, the 3 of stage 3, live_storage and live_storage_cleanup of stage 4 and the 3 of stage 5 besides live_config", tables)
	}
	partial := regexp.MustCompile(`(?is)\bWHERE\s+(\w+)\s+IS\s+NOT\s+NULL\s*$`)
	for _, table := range tables {
		for _, f := range textRows(t, db, `SELECT "from", "table" FROM pragma_foreign_key_list(?)`, table) {
			from, parent := f[0], f[1]
			if parent == "items" || parent == "media_files" || parent == "tracks" {
				t.Errorf("%s.%s points at %s (rule 2)", table, from, parent)
			}
			ok := false
			for _, ix := range textRows(t, db, `SELECT l.partial, COALESCE(m.sql, '') FROM pragma_index_list(?) AS l
				JOIN pragma_index_info(l.name) AS i ON i.seqno = 0 AND i.name = ?
				LEFT JOIN sqlite_master AS m ON m.type = 'index' AND m.name = l.name`, table, from) {
				if m := partial.FindStringSubmatch(ix[1]); ix[0] == "0" || m != nil && m[1] == from {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s.%s (foreign key to %s) leads no index without a condition on another column (RD-04)", table, from, parent)
			}
		}
	}
}

// textRows returns every row of query with each column as text.
func textRows(t *testing.T, db *DB, query string, args ...any) [][]string {
	t.Helper()
	rows, err := db.Read.Query(query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for rows.Next() {
		row := make([]string, len(cols))
		ptrs := make([]any, len(cols))
		for i := range row {
			ptrs[i] = &row[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// AK-L-279 (CLAUDE.md rule 5): the live migrations follow the template, forward only: no down
// section, NO TRANSACTION, foreign keys off around BEGIN and COMMIT, foreign_key_check, foreign keys
// on again. TestMigration00090MyMediaLiveTV runs them on a frozen state with the backup before.
func TestLiveMigrationsFollowTemplate(t *testing.T) {
	t.Parallel()
	frame := []string{"-- +goose Up", "-- +goose NO TRANSACTION", "PRAGMA foreign_keys=OFF;", "BEGIN;", "COMMIT;", "PRAGMA foreign_key_check;", "PRAGMA foreign_keys=ON;"}
	for _, name := range []string{"00087_live_catalog.sql", "00088_live_sessions.sql", "00089_live_tv_rights.sql", "00090_my_media_livetv.sql"} {
		data, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		text := string(data)
		if strings.Contains(text, "+goose Down") {
			t.Errorf("%s has a down section", name)
		}
		at := 0
		for _, line := range frame {
			i := strings.Index(text[at:], line)
			if i < 0 {
				t.Errorf("%s: %q missing or out of order", name, line)
				break
			}
			at += i + len(line)
		}
		if rest := strings.TrimSpace(text[at:]); rest != "" {
			t.Errorf("%s: statements after PRAGMA foreign_keys=ON: %q", name, rest)
		}
	}
}

func queryText(t *testing.T, db *DB, query string) string {
	t.Helper()
	var s string
	if err := db.Read.QueryRow(query).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}
