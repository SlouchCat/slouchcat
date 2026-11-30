package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00094 (concept 28 stage 2, 07-datenmodell.md 3.1, 3.2, 3.5, 3.6 and 11.2; AK-L-279) on a
// copy of the frozen state livetv-gruppen.sql: the targets of stage H survive column for column with
// their live source and without a guide source, the settings keep their values and get the guide
// values of 09 2.6, 2.7 and 9, and the new tables hold the rules of the drafts: the three kinds of
// guide sources, one mapping per channel, one open reminder per programme. A target belongs to
// exactly one owner, and a target of a guide source is tcp only (interpretation Z-5). Deleting a
// guide source takes its runs, mappings and targets along; a reminder keeps its programme
// reference.
func TestMigration00094LiveEPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-gruppen.sql"))
	const targetCols = `id, source_id, proto, family, address, prefix_len, port_from, port_to, hostname, confirmed_by, confirmed_at, wide_confirmed_at`
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00094")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	targetsBefore := rowsAsText(t, db, `SELECT `+targetCols+` FROM live_net_targets ORDER BY id`)
	configBefore := rowsAsText(t, db, `SELECT * FROM live_config`)
	if len(targetsBefore) != 5 {
		t.Fatalf("frozen state with %d targets, want the 5 of stage H", len(targetsBefore))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if after := rowsAsText(t, db, `SELECT `+targetCols+` FROM live_net_targets ORDER BY id`); !slices.Equal(targetsBefore, after) {
		t.Errorf("targets changed by the migration:\nbefore %v\nafter  %v", targetsBefore, after)
	}
	// The old columns of live_config come first and keep their values.
	if after := rowsAsText(t, db, `SELECT id, max_ingests, ring_budget_mb, grace_seconds, max_sessions, transcode_share_pct,
		alert_after_minutes, alert_used_only, updated_at FROM live_config`); !slices.Equal(configBefore, after) {
		t.Errorf("settings changed by the migration:\nbefore %v\nafter  %v", configBefore, after)
	}
	count := func(query string) int64 {
		t.Helper()
		return queryInt(t, db.Read, query).Int64
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 94 AND is_applied = 1`:              1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                               0,
		`SELECT count(*) FROM sqlite_master WHERE name = 'live_net_targets_new'`:                      0,
		`SELECT count(*) FROM live_net_targets WHERE source_id IS NOT NULL AND epg_source_id IS NULL`: 5,
		`SELECT "notnull" FROM pragma_table_info('live_net_targets') WHERE name = 'source_id'`:        0,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'live_net_targets' AND (
			(name = 'live_net_targets_source' AND sql LIKE '%(source_id) WHERE source_id IS NOT NULL') OR
			(name = 'live_net_targets_epg' AND sql LIKE '%(epg_source_id) WHERE epg_source_id IS NOT NULL') OR
			(name = 'live_net_targets_confirmed_by' AND sql LIKE '%(confirmed_by) WHERE confirmed_by IS NOT NULL'))`: 3,
		`SELECT count(*) FROM live_config WHERE epg_days = 7 AND epg_lookback_hours = 24 AND epg_images = 1`: 1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('live_epg_sources', 'live_epg_imports',
			'live_channel_epg', 'live_reminders')`: 4,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name IN ('live_epg_sources_due', 'live_epg_sources_input',
			'live_epg_imports_source', 'live_channel_epg_target', 'live_reminders_once', 'live_reminders_profile',
			'live_reminders_channel', 'live_reminders_account')`: 8,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	w := db.Write
	sha := strings.Repeat("a", 64)
	rid := func(c string) string { return strings.Repeat(c, 26) }
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, site, username_enc, password_enc, created_at, updated_at)
			VALUES (10, 'xtream', 'Fiktiv Eingang', 'v2:a', 'http://panel.example.invalid', 'v2:u', 'v2:p', 1, 1)`,
		`INSERT INTO live_epg_sources (id, kind, name, position, file_sha256, created_at, updated_at) VALUES (1, 'file', 'Datei', 0, '` + sha + `', 1, 1)`,
		`INSERT INTO live_epg_sources (id, kind, name, position, url_enc, site, every_minutes, next_fetch_at, naive_tz, shift_minutes,
			preferred_lang, created_at, updated_at) VALUES (2, 'url', 'Adresse', 1, 'v2:x', 'http://epg.example.invalid', 1440, 5, 'Europe/Zurich', -60, 'de', 1, 1)`,
		`INSERT INTO live_epg_sources (id, kind, name, position, input_source_id, every_minutes, created_at, updated_at) VALUES (3, 'xtream', 'Panel', 2, 10, 60, 1, 1)`,
		// The placeholder of a backup without secrets (RD-08) and the bounds of the interval.
		`INSERT INTO live_epg_sources (id, kind, name, position, url_enc, every_minutes, state, state_reason, created_at, updated_at)
			VALUES (4, 'url', 'Gesichert', 3, 'v0:', 10080, 'failed', 'local_not_allowed', 1, 1)`,
		`INSERT INTO live_epg_imports (source_id, started_at, outcome) VALUES (2, 1, 'running')`,
		`INSERT INTO live_epg_imports (source_id, started_at, finished_at, outcome, bytes_packed, bytes_unpacked, channels_seen,
			programmes_kept, counters, error, error_offset) VALUES (2, 1, 2, 'failed', 10, 20, 3, 0, '{"bad_time":2}', 'xml_syntax', 77)`,
		`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (1, 'auto', 'tvg_id', 2, 'fiktiv.invalid', 1)`,
		`INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, orphaned_since, updated_at)
			VALUES (2, 'manual', 'admin', 3, '42', 60, 'list', 9, 1)`,
		`INSERT INTO live_channel_epg (channel_id, mode, updated_at) VALUES (3, 'none', 1)`,
		`INSERT INTO live_reminders (id, profile_id, account_id, remind_at, channel_id, epg_source_id, epg_xmltv_id, prog_start_utc,
			prog_stop_utc, prog_title, prog_title_norm, created_at, updated_at) VALUES ('` + rid("A") + `', 1, 1, 100, 1, 2, 'fiktiv.invalid', 400, 500, 'Fiktiv', 'fiktiv', 1, 1)`,
		// The same programme once more: allowed when the first one is no longer open (RD-20).
		`INSERT INTO live_reminders (id, profile_id, account_id, lead_minutes, remind_at, state, channel_id, prog_start_utc, prog_title,
			prog_title_norm, prog_match_state, created_at, updated_at) VALUES ('` + rid("B") + `', 1, 1, 0, 400, 'sent', 1, 400, 'Fiktiv', 'fiktiv', 'moved_auto', 1, 1)`,
		`INSERT INTO live_reminders (id, profile_id, account_id, lead_minutes, remind_at, channel_id, prog_start_utc, prog_title,
			prog_title_norm, created_at, updated_at) VALUES ('` + rid("C") + `', 4, 2, 30, 100, 2, 400, 'Fiktiv', 'fiktiv', 1, 1)`,
		`INSERT INTO live_net_targets (source_id, epg_source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_by, confirmed_at)
			VALUES (NULL, 2, 'tcp', 4, '192.168.1.40', 32, 8080, 8080, 1, 10)`,
		`UPDATE live_config SET epg_days = 14, epg_lookback_hours = 72, epg_images = 0`,
		`UPDATE live_config SET epg_days = 1, epg_lookback_hours = 6`,
	} {
		mustExec(t, w, q)
	}

	insertSource := `INSERT INTO live_epg_sources (kind, name, position, url_enc, input_source_id, file_sha256, every_minutes, created_at, updated_at) VALUES `
	insertTarget := `INSERT INTO live_net_targets (source_id, epg_source_id, proto, family, address, prefix_len, port_from, port_to, confirmed_at) VALUES `
	insertReminder := `INSERT INTO live_reminders (id, profile_id, account_id, lead_minutes, remind_at, state, channel_id, prog_start_utc, prog_title,
		prog_title_norm, prog_match_state, created_at, updated_at) VALUES `
	for what, q := range map[string]string{
		"an unknown kind":                  insertSource + `('m3u', 'x', 0, NULL, NULL, NULL, NULL, 1, 1)`,
		"a url without address":            insertSource + `('url', 'x', 0, NULL, NULL, NULL, 1440, 1, 1)`,
		"a file with an address":           insertSource + `('file', 'x', 0, 'v2:x', NULL, '` + sha + `', NULL, 1, 1)`,
		"a file without its hash":          insertSource + `('file', 'x', 0, NULL, NULL, NULL, NULL, 1, 1)`,
		"a file with an interval":          insertSource + `('file', 'x', 0, NULL, NULL, '` + sha + `', 1440, 1, 1)`,
		"an xtream source without input":   insertSource + `('xtream', 'x', 0, NULL, NULL, NULL, 1440, 1, 1)`,
		"a url with an input source":       insertSource + `('url', 'x', 0, 'v2:x', 10, NULL, 1440, 1, 1)`,
		"an unknown input source":          insertSource + `('xtream', 'x', 0, NULL, 99, NULL, 1440, 1, 1)`,
		"an address in plain text":         insertSource + `('url', 'x', 0, 'http://epg.example.invalid', NULL, NULL, 1440, 1, 1)`,
		"an interval of 59 minutes":        insertSource + `('url', 'x', 0, 'v2:x', NULL, NULL, 59, 1, 1)`,
		"an interval above a week":         insertSource + `('url', 'x', 0, 'v2:x', NULL, NULL, 10081, 1, 1)`,
		"an empty name":                    insertSource + `('url', '', 0, 'v2:x', NULL, NULL, 1440, 1, 1)`,
		"a negative position":              insertSource + `('url', 'x', -1, 'v2:x', NULL, NULL, 1440, 1, 1)`,
		"a shift above 12 hours":           `UPDATE live_epg_sources SET shift_minutes = 721 WHERE id = 2`,
		"a language of one letter":         `UPDATE live_epg_sources SET preferred_lang = 'd' WHERE id = 2`,
		"an unknown state":                 `UPDATE live_epg_sources SET state = 'broken' WHERE id = 2`,
		"a reason with capitals":           `UPDATE live_epg_sources SET state_reason = 'Not allowed' WHERE id = 2`,
		"a short content hash":             `UPDATE live_epg_sources SET content_sha256 = 'abc' WHERE id = 2`,
		"an unknown outcome":               `INSERT INTO live_epg_imports (source_id, started_at, outcome) VALUES (2, 1, 'preview')`,
		"counters that are no JSON":        `INSERT INTO live_epg_imports (source_id, started_at, outcome, counters) VALUES (2, 1, 'ok', 'x')`,
		"an error in words":                `INSERT INTO live_epg_imports (source_id, started_at, outcome, error) VALUES (2, 1, 'failed', 'bad file')`,
		"a run of an unknown source":       `INSERT INTO live_epg_imports (source_id, started_at, outcome) VALUES (99, 1, 'ok')`,
		"a second mapping of a channel":    `INSERT INTO live_channel_epg (channel_id, mode, updated_at) VALUES (1, 'none', 1)`,
		"none with a guide channel":        `INSERT INTO live_channel_epg (channel_id, mode, source_id, xmltv_id, updated_at) VALUES (4, 'none', 2, 'a', 1)`,
		"auto without a guide channel":     `INSERT INTO live_channel_epg (channel_id, mode, updated_at) VALUES (4, 'auto', 1)`,
		"a source without xmltv id":        `INSERT INTO live_channel_epg (channel_id, mode, source_id, updated_at) VALUES (4, 'manual', 2, 1)`,
		"an empty xmltv id":                `INSERT INTO live_channel_epg (channel_id, mode, source_id, xmltv_id, updated_at) VALUES (4, 'manual', 2, '', 1)`,
		"an unknown reason":                `INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, updated_at) VALUES (4, 'auto', 'name', 2, 'a', 1)`,
		"a mapping shift above 12 hours":   `INSERT INTO live_channel_epg (channel_id, mode, shift_minutes, updated_at) VALUES (4, 'none', -721, 1)`,
		"an unknown shift origin":          `INSERT INTO live_channel_epg (channel_id, mode, shift_origin, updated_at) VALUES (4, 'none', 'guess', 1)`,
		"a mapping of an unknown channel":  `INSERT INTO live_channel_epg (channel_id, mode, updated_at) VALUES (999, 'none', 1)`,
		"a mapping of an unknown source":   `INSERT INTO live_channel_epg (channel_id, mode, source_id, xmltv_id, updated_at) VALUES (4, 'auto', 99, 'a', 1)`,
		"a second open reminder":           insertReminder + `('` + rid("D") + `', 1, 1, 5, 100, 'planned', 1, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"a reminder id of 25":              insertReminder + `('` + rid("E")[1:] + `', 1, 1, 5, 100, 'planned', 2, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"a lead of 10 minutes":             insertReminder + `('` + rid("F") + `', 1, 1, 10, 100, 'planned', 2, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"an unknown reminder state":        insertReminder + `('` + rid("G") + `', 1, 1, 5, 100, 'late', 2, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"an empty title":                   insertReminder + `('` + rid("H") + `', 1, 1, 5, 100, 'planned', 2, 400, '', '', 'exact', 1, 1)`,
		"an unknown match state":           insertReminder + `('` + rid("I") + `', 1, 1, 5, 100, 'planned', 2, 400, 'Fiktiv', 'fiktiv', 'guess', 1, 1)`,
		"a reminder of an unknown channel": insertReminder + `('` + rid("J") + `', 1, 1, 5, 100, 'planned', 999, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"a reminder of an unknown profile": insertReminder + `('` + rid("K") + `', 99, 1, 5, 100, 'planned', 2, 400, 'Fiktiv', 'fiktiv', 'exact', 1, 1)`,
		"no preview day":                   `UPDATE live_config SET epg_days = 0`,
		"15 preview days":                  `UPDATE live_config SET epg_days = 15`,
		"a lookback of 5 hours":            `UPDATE live_config SET epg_lookback_hours = 5`,
		"a lookback of 73 hours":           `UPDATE live_config SET epg_lookback_hours = 73`,
		"images neither on nor off":        `UPDATE live_config SET epg_images = 2`,
		"a target without owner":           insertTarget + `(NULL, NULL, 'tcp', 4, '192.168.1.41', 32, 80, 80, 10)`,
		"a target with two owners":         insertTarget + `(1, 2, 'tcp', 4, '192.168.1.41', 32, 80, 80, 10)`,
		"a udp target of a guide source":   insertTarget + `(NULL, 2, 'udp', 4, '192.168.1.41', 32, 5000, 5000, 10)`,
		"a target of an unknown guide":     insertTarget + `(NULL, 99, 'tcp', 4, '192.168.1.41', 32, 80, 80, 10)`,
		"a guide network without second":   insertTarget + `(NULL, 2, 'tcp', 4, '192.168.1.32', 28, 80, 80, 10)`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// Deleting a guide source takes its runs, mappings and targets; the reminder keeps its
	// reference. Deleting the input source takes its xtream guide source and that one's mapping.
	// A profile and an account take their reminders.
	mustExec(t, w, `DELETE FROM live_epg_sources WHERE id = 2`)
	mustExec(t, w, `DELETE FROM live_sources WHERE id = 10`)
	mustExec(t, w, `DELETE FROM accounts WHERE id = 2`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_epg_imports`:                                        0,
		`SELECT count(*) FROM live_channel_epg`:                                        1,
		`SELECT count(*) FROM live_channel_epg WHERE channel_id = 3 AND mode = 'none'`: 1,
		`SELECT count(*) FROM live_net_targets WHERE epg_source_id IS NOT NULL`:        0,
		`SELECT count(*) FROM live_net_targets`:                                        5,
		`SELECT count(*) FROM live_epg_sources`:                                        2,
		`SELECT count(*) FROM live_reminders WHERE epg_source_id = 2`:                  1,
		`SELECT count(*) FROM live_reminders WHERE account_id = 2`:                     0,
		`SELECT count(*) FROM live_reminders`:                                          2,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                0,
	} {
		if got := count(query); got != want {
			t.Errorf("after deleting: %s = %d, want %d", query, got, want)
		}
	}
}
