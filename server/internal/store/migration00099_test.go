package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00099 (concept 28 stage 5, 07-datenmodell.md 3.1, 3.8, 3.9, 3.11 and 11.2; regression
// AK-L-279, DB part of AK-L-160) on a copy of the frozen state livetv-timeshift.sql: accounts,
// profiles, invitations, live sessions and the settings keep every value and only get the columns of
// stage 5. The switch «Aufnahmen» gets the factory setting of «Live-TV»: the admin account on, the
// account with the age limit 12 and its profile off, the profile «Kind» (6) off, invitations off,
// computed on its own (not copied from can_live_timeshift) and without a trigger. Quotas start empty
// (default_quota_bytes, 20 GB). live_storage keeps its rows and gets no recordings location
// (interpretation Z-3). The three new tables hold the closed lists of 07 3.9 in full (kind rule,
// cancel reasons skipped and merged; Z-1) but no column of stage 6 (rule_id, rule_key).
func TestMigration00099LiveRecordings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-timeshift.sql"))
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00099")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	columns := func(table string) []string {
		t.Helper()
		return rowsAsText(t, db, `SELECT name FROM pragma_table_info('`+table+`') ORDER BY cid`)
	}
	tables := []string{"accounts", "profiles", "invitations", "live_config", "live_sessions", "live_storage"}
	colsBefore := map[string][]string{}
	rowsBefore := map[string][]string{}
	for _, table := range tables {
		colsBefore[table] = columns(table)
		rowsBefore[table] = rowsAsText(t, db, `SELECT * FROM `+table+` ORDER BY rowid`)
	}
	if len(rowsBefore["accounts"]) != 2 || len(rowsBefore["profiles"]) != 4 || len(rowsBefore["invitations"]) != 2 ||
		len(rowsBefore["live_sessions"]) != 2 || len(rowsBefore["live_storage"]) != 1 {
		t.Fatalf("frozen state with %d accounts, %d profiles, %d invitations, %d live sessions and %d locations, want 2, 4, 2, 2 and 1",
			len(rowsBefore["accounts"]), len(rowsBefore["profiles"]), len(rowsBefore["invitations"]),
			len(rowsBefore["live_sessions"]), len(rowsBefore["live_storage"]))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Up to 00099 only: stage 6 (00101) adds the rules and the rule columns; its test checks them.
	opts = Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00100")
	db, err = Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	added := map[string][]string{
		"accounts":      {"can_live_record", "live_quota_bytes"},
		"profiles":      {"can_live_record"},
		"invitations":   {"can_live_record", "live_quota_bytes"},
		"live_sessions": {"recording_id"},
		"live_config": {"dvr_pre_minutes", "dvr_post_minutes", "dvr_retention_suggestion", "dvr_instant_max_hours",
			"dvr_follow_epg", "dvr_warmup_seconds", "dvr_max_concurrent", "default_quota_bytes"},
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
	for table, want := range map[string][]string{
		"live_recordings": {"id", "kind", "profile_id", "account_id", "owner_age_limited", "channel_id", "channel_name",
			"channel_number", "rev", "core_start", "core_end", "max_end", "pre_minutes", "post_minutes", "prev_core_start",
			"adjusted_at", "title", "subtitle", "description", "categories", "year", "image_key", "epg_source_id",
			"epg_xmltv_id", "prog_start_utc", "prog_stop_utc", "prog_title", "prog_title_norm", "prog_subtitle",
			"prog_episode_ns", "prog_episode_onscreen", "prog_ext_id", "prog_match_state", "state", "fail_reason",
			"cancel_reason", "conflicts", "acked_warnings", "expected_bytes", "bytes", "files_missing", "retention_days",
			"keep", "position_ms", "watched", "played_at", "created_at", "updated_at", "started_at", "ended_at"},
		"live_recording_parts": {"recording_id", "seq", "storage_id", "stream_id", "started_at", "ended_at", "first_pts",
			"last_pts", "bytes", "data_errors", "params", "state"},
		"live_recording_gaps": {"recording_id", "seq", "started_at", "ended_at", "reason", "after_part"},
	} {
		if got := columns(table); !slices.Equal(got, want) {
			t.Errorf("%s columns:\n got  %v\n want %v", table, got, want)
		}
	}
	text := func(query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 99 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                  "0",
		// Accounts: the role admin only; account 2 (user, age limit 12) stays off.
		`SELECT group_concat(id, ',') FROM (SELECT id FROM accounts WHERE can_live_record = 1 ORDER BY id)`: "1",
		// Profiles: min(profile, account) = 18. «Kind» (6) and «Gast» (12, account 12) stay off (AK-L-160).
		`SELECT group_concat(id, ',') FROM (SELECT id FROM profiles WHERE can_live_record = 1 ORDER BY id)`: "1,2",
		`SELECT count(*) FROM profiles WHERE account_id = 2 AND can_live_record = 1`:                        "0",
		// Invitations off, also the one that carries «Timeshift»: computed on its own, not copied.
		`SELECT count(*) FROM invitations WHERE can_live_record = 1`:                                 "0",
		`SELECT count(*) FROM invitations WHERE can_live_timeshift = 1`:                              "1",
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND sql LIKE '%can_live_record%'`: "0",
		`SELECT count(*) FROM accounts WHERE live_quota_bytes IS NOT NULL`:                           "0",
		`SELECT count(*) FROM invitations WHERE live_quota_bytes IS NOT NULL`:                        "0",
		`SELECT count(*) FROM live_sessions WHERE recording_id IS NOT NULL`:                          "0",
		`SELECT dvr_pre_minutes || ',' || dvr_post_minutes || ',' || ifnull(dvr_retention_suggestion, 'until deleted') || ',' ||
			dvr_instant_max_hours || ',' || dvr_follow_epg || ',' || dvr_warmup_seconds || ',' ||
			ifnull(dvr_max_concurrent, 'no limit') || ',' || default_quota_bytes FROM live_config`: "2,10,until deleted,4,1,30,no limit,20000000000",
		// No factory location for recordings (Z-3); the timeshift location stays as it was.
		`SELECT count(*) FROM live_storage WHERE role = 'recordings'`: "0",
		`SELECT count(*) FROM live_recordings`:                        "0",
		// No table and no column of stage 6 (CLAUDE.md rule 11, 07 11.2).
		`SELECT count(*) FROM sqlite_master WHERE name GLOB 'live_recording_rule*' OR name = 'live_rule_episodes'`:                 "0",
		`SELECT count(*) FROM pragma_table_info('live_recordings') WHERE name IN ('rule_id', 'rule_key')`:                          "0",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name IN ('live_recordings_rule_key', 'live_recordings_rule')`: "0",
		`SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL
			AND tbl_name GLOB 'live_recording*' ORDER BY name)`: "live_recording_parts_open,live_recording_parts_storage,live_recording_parts_stream," +
			"live_recordings_account,live_recordings_channel,live_recordings_deleting,live_recordings_due,live_recordings_instant_once," +
			"live_recordings_manual_once,live_recordings_profile,live_recordings_retention,live_recordings_single_once",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_sessions_recording'
			AND sql LIKE '%(recording_id) WHERE recording_id IS NOT NULL'`: "1",
		// ended_by keeps its list: deleting a recording and a replaced PIN end with 'revoked' (Z-22).
		`SELECT count(*) FROM sqlite_master WHERE name = 'live_sessions' AND sql LIKE '%''revoked''%' AND sql NOT LIKE '%''deleted''%'`: "1",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	w := db.Write
	rec := `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
		core_start, core_end, max_end, pre_minutes, post_minutes, title, prog_title, prog_title_norm, prog_start_utc,
		state, created_at, updated_at) VALUES `
	for _, step := range []struct {
		exec, check, want string
	}{
		// A single recording of the child (profile 3, age limit 6) from the guide, a manual one of the
		// adult profile and an instant one until stopped with its hard limit.
		{rec + `('01KBFRZ0REC0000000000000A1', 'single', 3, 1, 1, 1, 'Fiktiv Eins', 1000, 2000, NULL, 2, 10,
			'Testsendung Alpha', 'Testsendung Alpha', 'testsendung alpha', 1000, 'scheduled', 1, 1)`,
			`SELECT rev || ',' || conflicts || ',' || bytes || ',' || keep || ',' || watched FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A1'`,
			"0,0,0,0,0"},
		{rec + `('01KBFRZ0REC0000000000000A2', 'manual', 1, 1, 0, 2, 'Fiktiv Zwei', 1000, 5000, NULL, 0, 0,
			'Fiktiv Zwei', NULL, NULL, NULL, 'scheduled', 1, 1)`,
			`SELECT count(*) FROM live_recordings`, "2"},
		{rec + `('01KBFRZ0REC0000000000000A3', 'instant', 1, 1, 0, 1, 'Fiktiv Eins', 3000, NULL, 3000 + 4 * 3600000, 0, 10,
			'Testsendung Beta', NULL, NULL, NULL, 'recording', 1, 1)`,
			`SELECT count(*) FROM live_recordings WHERE core_end IS NULL`, "1"},
		// Broadcast twice is one: the same single again is refused below; once cancelled it may come again.
		{`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'profile', rev = rev + 1 WHERE id = '01KBFRZ0REC0000000000000A1'`,
			`SELECT rev FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A1'`, "1"},
		{rec + `('01KBFRZ0REC0000000000000A4', 'single', 3, 1, 1, 1, 'Fiktiv Eins', 1000, 2000, NULL, 2, 10,
			'Testsendung Alpha', 'Testsendung Alpha', 'testsendung alpha', 1000, 'scheduled', 1, 1)`,
			`SELECT count(*) FROM live_recordings WHERE prog_title_norm = 'testsendung alpha'`, "2"},
		// The closed lists of stage 6 are already there (Z-1): skipped and merged as cancel reasons.
		{`UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'merged' WHERE id = '01KBFRZ0REC0000000000000A4'`,
			`SELECT cancel_reason FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A4'`, "merged"},
		{`UPDATE live_recordings SET cancel_reason = 'skipped' WHERE id = '01KBFRZ0REC0000000000000A4'`,
			`SELECT cancel_reason FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A4'`, "skipped"},
		// Parts and gaps of the instant recording, on a recordings location; a session plays it.
		{`INSERT INTO live_storage (id, role, path, marker_id, fs_type, reserve_bytes, health_since, checked_at, created_at)
			VALUES (2, 'recordings', '/recordings', '01KBFRZ0RECMARKER000000001', 'xfs', 20000000000, 1, 1, 1)`,
			`SELECT count(*) FROM live_storage WHERE role = 'recordings' AND status = 'active'`, "1"},
		{`INSERT INTO live_recording_parts (recording_id, seq, storage_id, stream_id, started_at, params)
			VALUES ('01KBFRZ0REC0000000000000A3', 1, 2, 1, 3000, '{"video":"h264"}'),
			       ('01KBFRZ0REC0000000000000A3', 2, 2, 6, 9000, NULL)`,
			`SELECT group_concat(state || ':' || bytes || ':' || data_errors, ',') FROM live_recording_parts`, "open:0:0,open:0:0"},
		{`INSERT INTO live_recording_gaps (recording_id, seq, started_at, ended_at, reason, after_part)
			VALUES ('01KBFRZ0REC0000000000000A3', 1, 8000, 9000, 'source_switched', 1),
			       ('01KBFRZ0REC0000000000000A3', 2, 9500, NULL, 'source_removed', 2)`,
			`SELECT count(*) FROM live_recording_gaps WHERE ended_at IS NULL`, "1"},
		{`INSERT INTO live_sessions (id, account_id, profile_id, kind, started_at, last_seen_at, recording_id)
			VALUES ('01KBFRZ0SES0000000000000A3', 1, 1, 'recording', 4000, 4000, '01KBFRZ0REC0000000000000A3')`,
			`SELECT count(*) FROM live_sessions WHERE recording_id IS NOT NULL`, "1"},
		// A stream that goes away leaves the part with its location (SET NULL, RD-04).
		{`DELETE FROM live_channel_streams WHERE id = 6`,
			`SELECT ifnull(stream_id, 'none') FROM live_recording_parts WHERE seq = 2`, "none"},
		// The session ends with 'revoked' when the recording is deleted (Z-22).
		{`UPDATE live_sessions SET ended_at = 5000, ended_by = 'revoked' WHERE id = '01KBFRZ0SES0000000000000A3'`,
			`SELECT ended_by FROM live_sessions WHERE id = '01KBFRZ0SES0000000000000A3'`, "revoked"},
		// The switch and the quota: stored on their own (07 4.1), a rating crossing 18 leaves them alone.
		{`UPDATE accounts SET can_live_record = 1, live_quota_bytes = 0 WHERE id = 2`,
			`SELECT can_live_record FROM profiles WHERE id = 4`, "0"},
		{`UPDATE profiles SET max_rating = 12 WHERE id = 2`, `SELECT can_live_record FROM profiles WHERE id = 2`, "1"},
		{`UPDATE profiles SET can_live_tv = 0 WHERE id = 1`, `SELECT can_live_record FROM profiles WHERE id = 1`, "1"},
		{`UPDATE invitations SET can_live_record = 1, live_quota_bytes = 5000000000 WHERE id = 2`,
			`SELECT can_live_record || ',' || live_quota_bytes FROM invitations WHERE id = 2`, "1,5000000000"},
		{`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (5, 1, 'Neu', 18, 0, 1, 1)`,
			`SELECT can_live_record FROM profiles WHERE id = 5`, "0"},
		{`UPDATE live_config SET dvr_pre_minutes = 30, dvr_post_minutes = 60, dvr_retention_suggestion = 90,
			dvr_instant_max_hours = 12, dvr_follow_epg = 0, dvr_warmup_seconds = 120, dvr_max_concurrent = 1, default_quota_bytes = 0`,
			`SELECT dvr_retention_suggestion || ',' || dvr_max_concurrent || ',' || default_quota_bytes FROM live_config`, "90,1,0"},
		// Deleting the recording takes its parts and gaps along and keeps the session row (SET NULL).
		{`UPDATE live_recordings SET state = 'deleting', rev = rev + 1 WHERE id = '01KBFRZ0REC0000000000000A3'`,
			`SELECT state FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A3'`, "deleting"},
		{`DELETE FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000A3'`,
			`SELECT (SELECT count(*) FROM live_recording_parts) || ',' || (SELECT count(*) FROM live_recording_gaps) || ',' ||
				(SELECT ifnull(recording_id, 'none') FROM live_sessions WHERE id = '01KBFRZ0SES0000000000000A3')`, "0,0,none"},
	} {
		mustExec(t, w, step.exec)
		if got := text(step.check); got != step.want {
			t.Errorf("after %s: %s = %s, want %s", step.exec, step.check, got, step.want)
		}
	}

	// Deleting a profile with a recording that is not deleting is refused by the CHECK (07 10.1:
	// profile_id is emptied only after the row went to deleting); after that it goes and the row
	// keeps neither profile nor account.
	if _, err := w.ExecContext(ctx, `DELETE FROM profiles WHERE id = 3`); err == nil {
		t.Error("deleting the profile «Kind» with a cancelled recording was accepted")
	}
	mustExec(t, w, `UPDATE live_recordings SET state = 'deleting' WHERE profile_id = 3`)
	mustExec(t, w, `DELETE FROM profiles WHERE id = 3`)
	if got := text(`SELECT count(*) FROM live_recordings WHERE profile_id IS NULL AND state = 'deleting'`); got != "2" {
		t.Errorf("recordings of the deleted profile without profile: %s, want 2", got)
	}

	// A location that still has parts cannot be deleted (no cascade).
	mustExec(t, w, `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at)
		VALUES ('01KBFRZ0REC0000000000000A2', 1, 2, 1000)`)
	if _, err := w.ExecContext(ctx, `DELETE FROM live_storage WHERE id = 2`); err == nil {
		t.Error("deleting a location with parts was accepted")
	}

	instant := rec + `('01KBFRZ0REC0000000000000B1', 'instant', 1, 1, 0, 1, 'Fiktiv Eins', 3000, NULL, 9000, 0, 0, 'Testsendung Gamma', NULL, NULL, NULL, 'recording', 1, 1)`
	mustExec(t, w, instant)
	row := func(id, kind, core, state, extra string) string {
		return `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
			core_start, core_end, max_end, pre_minutes, post_minutes, title, prog_title, prog_start_utc, state, fail_reason,
			cancel_reason, created_at, updated_at` + extra + `) VALUES ('` + id + `', '` + kind + `', 1, 1, 0, 2, 'Fiktiv Zwei', ` +
			core + `, 0, 0, 'Testsendung Delta', 'Testsendung Delta', 7000, '` + state + `', `
	}
	ok := `NULL, NULL, 1, 1)`
	for what, q := range map[string]string{
		"a second running instant recording of the same channel": strings.Replace(instant, "B1'", "B2'", 1),
		"the same manual recording twice": rec + `('01KBFRZ0REC0000000000000C1', 'manual', 1, 1, 0, 2, 'Fiktiv Zwei', 1000, 5000, NULL, 0, 0,
			'Fiktiv Zwei', NULL, NULL, NULL, 'waiting', 1, 1)`,
		"a short id":                      row("01KBFRZ0REC00000000000C2", "manual", "7000, 8000, NULL", "scheduled", "") + ok,
		"an unknown kind":                 row("01KBFRZ0REC0000000000000C3", "series", "7000, 8000, NULL", "scheduled", "") + ok,
		"an unknown state":                row("01KBFRZ0REC0000000000000C4", "manual", "7000, 8000, NULL", "done", "") + ok,
		"failed without reason":           row("01KBFRZ0REC0000000000000C5", "manual", "7000, 8000, NULL", "failed", "") + ok,
		"cancelled without reason":        row("01KBFRZ0REC0000000000000C6", "manual", "7000, 8000, NULL", "cancelled", "") + ok,
		"an unknown fail reason":          row("01KBFRZ0REC0000000000000C7", "manual", "7000, 8000, NULL", "failed", "") + `'disk_too_slow', NULL, 1, 1)`,
		"an unknown cancel reason":        row("01KBFRZ0REC0000000000000C8", "manual", "7000, 8000, NULL", "cancelled", "") + `NULL, 'deleted', 1, 1)`,
		"an end before the start":         row("01KBFRZ0REC0000000000000C9", "manual", "7000, 7000, NULL", "scheduled", "") + ok,
		"no end outside instant":          row("01KBFRZ0REC0000000000000D1", "manual", "7000, NULL, 9000", "scheduled", "") + ok,
		"an instant without end or limit": row("01KBFRZ0REC0000000000000D2", "instant", "7000, NULL, NULL", "recording", "") + ok,
		"a lead of 31 minutes":            strings.Replace(row("01KBFRZ0REC0000000000000D3", "manual", "7000, 8000, NULL", "scheduled", ""), ", 0, 0, 'Testsendung", ", 31, 0, 'Testsendung", 1) + ok,
		"a lag of 61 minutes":             strings.Replace(row("01KBFRZ0REC0000000000000D4", "manual", "7000, 8000, NULL", "scheduled", ""), ", 0, 0, 'Testsendung", ", 0, 61, 'Testsendung", 1) + ok,
		"a retention of 60 days":          row("01KBFRZ0REC0000000000000D5", "manual", "7000, 8000, NULL", "scheduled", ", retention_days") + `NULL, NULL, 1, 1, 60)`,
		"conflict bits above K-6":         row("01KBFRZ0REC0000000000000D6", "manual", "7000, 8000, NULL", "scheduled", ", conflicts") + `NULL, NULL, 1, 1, 64)`,
		"an image key of 63":              row("01KBFRZ0REC0000000000000D7", "manual", "7000, 8000, NULL", "scheduled", ", image_key") + `NULL, NULL, 1, 1, '` + strings.Repeat("a", 63) + `')`,
		"an unknown match state":          row("01KBFRZ0REC0000000000000D8", "manual", "7000, 8000, NULL", "scheduled", ", prog_match_state") + `NULL, NULL, 1, 1, 'moved')`,
		"a negative position":             row("01KBFRZ0REC0000000000000D9", "manual", "7000, 8000, NULL", "scheduled", ", position_ms") + `NULL, NULL, 1, 1, -1)`,
		"an empty title":                  strings.Replace(row("01KBFRZ0REC0000000000000E1", "manual", "7000, 8000, NULL", "scheduled", ""), "'Testsendung Delta', 'Testsendung", "'', 'Testsendung", 1) + ok,
		"a single without programme": strings.Replace(row("01KBFRZ0REC0000000000000E2", "single", "7000, 8000, NULL", "scheduled", ""),
			"'Testsendung Delta', 7000", "NULL, 7000", 1) + ok,
		"a row without profile outside deleting": strings.Replace(row("01KBFRZ0REC0000000000000E3", "manual", "7000, 8000, NULL", "scheduled", ""),
			"'manual', 1, 1", "'manual', NULL, 1", 1) + ok,
		"an unknown profile": strings.Replace(row("01KBFRZ0REC0000000000000E4", "manual", "7000, 8000, NULL", "scheduled", ""),
			"'manual', 1, 1", "'manual', 99, 1", 1) + ok,
		"an unknown channel": strings.Replace(row("01KBFRZ0REC0000000000000E5", "manual", "7000, 8000, NULL", "scheduled", ""),
			"0, 2, 'Fiktiv Zwei'", "0, 99, 'Fiktiv Zwei'", 1) + ok,
		"a text as start (STRICT)":                row("01KBFRZ0REC0000000000000E6", "manual", "'jetzt', 8000, NULL", "scheduled", "") + ok,
		"a part 0":                                `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at) VALUES ('01KBFRZ0REC0000000000000A2', 0, 2, 1)`,
		"a part of 1000000":                       `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at) VALUES ('01KBFRZ0REC0000000000000A2', 1000000, 2, 1)`,
		"a part twice":                            `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at) VALUES ('01KBFRZ0REC0000000000000A2', 1, 2, 1)`,
		"a part without location":                 `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at) VALUES ('01KBFRZ0REC0000000000000A2', 2, 99, 1)`,
		"a part of no recording":                  `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at) VALUES ('01KBFRZ0REC0000000000000ZZ', 1, 2, 1)`,
		"a part in an unknown state":              `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, state) VALUES ('01KBFRZ0REC0000000000000A2', 3, 2, 1, 'broken')`,
		"part params that are no JSON":            `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, params) VALUES ('01KBFRZ0REC0000000000000A2', 4, 2, 1, 'h264')`,
		"negative part bytes":                     `INSERT INTO live_recording_parts (recording_id, seq, storage_id, started_at, bytes) VALUES ('01KBFRZ0REC0000000000000A2', 5, 2, 1, -1)`,
		"an unknown gap reason":                   `INSERT INTO live_recording_gaps (recording_id, seq, started_at, reason) VALUES ('01KBFRZ0REC0000000000000A2', 1, 1, 'quota_full')`,
		"a gap ending before it starts":           `INSERT INTO live_recording_gaps (recording_id, seq, started_at, ended_at, reason) VALUES ('01KBFRZ0REC0000000000000A2', 1, 5, 4, 'storage_full')`,
		"a gap 0":                                 `INSERT INTO live_recording_gaps (recording_id, seq, started_at, reason) VALUES ('01KBFRZ0REC0000000000000A2', 0, 1, 'storage_full')`,
		"a session of no recording":               `UPDATE live_sessions SET recording_id = '01KBFRZ0REC0000000000000ZZ' WHERE id = '01JFROZENLIVE0000000000001'`,
		"an end by deleting (no new value, Z-22)": `UPDATE live_sessions SET ended_by = 'deleted' WHERE id = '01JFROZENLIVE0000000000001'`,
		"a switch of 2 on an account":             `UPDATE accounts SET can_live_record = 2 WHERE id = 1`,
		"a switch of -1 on a profile":             `UPDATE profiles SET can_live_record = -1 WHERE id = 1`,
		"a switch of 2 on an invitation":          `UPDATE invitations SET can_live_record = 2 WHERE id = 1`,
		"no switch on a profile":                  `UPDATE profiles SET can_live_record = NULL WHERE id = 1`,
		"a negative account quota":                `UPDATE accounts SET live_quota_bytes = -1 WHERE id = 1`,
		"a negative invitation quota":             `UPDATE invitations SET live_quota_bytes = -1 WHERE id = 1`,
		"a lead of 31 in the settings":            `UPDATE live_config SET dvr_pre_minutes = 31`,
		"a lag of 61 in the settings":             `UPDATE live_config SET dvr_post_minutes = 61`,
		"a suggestion of 60 days":                 `UPDATE live_config SET dvr_retention_suggestion = 60`,
		"an instant maximum of 13 hours":          `UPDATE live_config SET dvr_instant_max_hours = 13`,
		"an instant maximum of 0 hours":           `UPDATE live_config SET dvr_instant_max_hours = 0`,
		"follow the EPG 2":                        `UPDATE live_config SET dvr_follow_epg = 2`,
		"a warm-up of 9 seconds":                  `UPDATE live_config SET dvr_warmup_seconds = 9`,
		"a warm-up of 121 seconds":                `UPDATE live_config SET dvr_warmup_seconds = 121`,
		"a limit of 0 recordings":                 `UPDATE live_config SET dvr_max_concurrent = 0`,
		"a limit of 101 recordings":               `UPDATE live_config SET dvr_max_concurrent = 101`,
		"a negative default quota":                `UPDATE live_config SET default_quota_bytes = -1`,
		"no default quota":                        `UPDATE live_config SET default_quota_bytes = NULL`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if got := text(`SELECT count(*) FROM live_recordings`); got != "4" {
		t.Errorf("live_recordings holds %s rows after the refused writes, want 4", got)
	}
	if got := text(`SELECT count(*) FROM pragma_foreign_key_check`); got != "0" {
		t.Errorf("foreign_key_check: %s violations", got)
	}
}
