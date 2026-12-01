package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00101 (concept 28 stage 6, 07-datenmodell.md 3.9 and 11.2; regression AK-L-279, DB part
// of AK-L-330) on a copy of the frozen state livetv-aufnahmen.sql: the recordings of stage 5 keep
// every value and get rule_id and rule_key empty; the rules and the memory of episodes are new and
// empty. The CHECKs of 07 3.9 hold, among them (kind = 'rule') = (rule_key IS NOT NULL) as a column
// CHECK on rule_key; the same series, the same recurring time and the same key of one rule exist once
// (RD-10, RD-09); a deleted rule leaves its recordings without rule, a deleted profile takes its rules
// and their episodes along.
func TestMigration00101LiveRecordingRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-aufnahmen.sql"))
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00101")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	columns := func(table string) []string {
		t.Helper()
		return rowsAsText(t, db, `SELECT name FROM pragma_table_info('`+table+`') ORDER BY cid`)
	}
	colsBefore := columns("live_recordings")
	rowsBefore := rowsAsText(t, db, `SELECT * FROM live_recordings ORDER BY id`)
	if len(rowsBefore) != 6 {
		t.Fatalf("frozen state with %d recordings, want 6", len(rowsBefore))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, want := columns("live_recordings"), append(slices.Clone(colsBefore), "rule_id", "rule_key"); !slices.Equal(got, want) {
		t.Errorf("live_recordings columns after the migration:\n got  %v\n want %v", got, want)
	}
	if after := rowsAsText(t, db, `SELECT `+strings.Join(colsBefore, ", ")+` FROM live_recordings ORDER BY id`); !slices.Equal(rowsBefore, after) {
		t.Errorf("live_recordings rows changed by the migration:\nbefore %v\nafter  %v", rowsBefore, after)
	}
	for table, want := range map[string][]string{
		"live_recording_rules": {"id", "kind", "profile_id", "account_id", "channel_id", "all_channels", "name", "title_norm",
			"epg_source_id", "origin_prog_start", "match_onscreen", "match_subtitle", "weekdays", "start_minute",
			"duration_minutes", "tz", "window_from_minute", "window_to_minute", "first_run_only", "pre_minutes",
			"post_minutes", "retention_days", "keep_last", "state", "created_at", "updated_at"},
		"live_rule_episodes": {"rule_id", "epg_source_id", "system", "value", "recorded_at"},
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 100 AND is_applied = 1`:        "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                          "0",
		`SELECT count(*) FROM live_recordings WHERE rule_id IS NOT NULL OR rule_key IS NOT NULL`: "0",
		`SELECT count(*) FROM live_recording_rules`:                                              "0",
		`SELECT count(*) FROM live_rule_episodes`:                                                "0",
		`SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL
			AND tbl_name IN ('live_recording_rules', 'live_rule_episodes') ORDER BY name)`: "live_recording_rules_account,live_recording_rules_channel," +
			"live_recording_rules_once,live_recording_rules_profile,live_recording_rules_recurring_once,live_recording_rules_series",
		`SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_master WHERE type = 'index'
			AND name IN ('live_recordings_rule_key', 'live_recordings_rule') AND sql LIKE '%WHERE rule_id IS NOT NULL' ORDER BY name)`: "live_recordings_rule,live_recordings_rule_key",
		`SELECT count(*) FROM pragma_index_list('live_recordings') WHERE name = 'live_recordings_rule_key' AND "unique" = 1`: "1",
		// The memory is WITHOUT ROWID; its primary key leads with rule_id (RD-04).
		`SELECT count(*) FROM sqlite_master WHERE name = 'live_rule_episodes' AND sql LIKE '%WITHOUT ROWID'`:                                                          "1",
		`SELECT group_concat("from" || ':' || "table" || ':' || on_delete, ',') FROM (SELECT * FROM pragma_foreign_key_list('live_recording_rules') ORDER BY "from")`: "account_id:accounts:CASCADE,channel_id:live_channels:NO ACTION,profile_id:profiles:CASCADE",
		`SELECT "table" || ':' || on_delete FROM pragma_foreign_key_list('live_rule_episodes')`:                                                                       "live_recording_rules:CASCADE",
		`SELECT "table" || ':' || on_delete FROM pragma_foreign_key_list('live_recordings') WHERE "from" = 'rule_id'`:                                                 "live_recording_rules:SET NULL",
		// epg.db is not touched (X-4): no rerun column in slouchcat.db either.
		`SELECT count(*) FROM pragma_table_info('live_recordings') WHERE name = 'is_rerun'`: "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	w := db.Write
	rule := `INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, all_channels, name, title_norm,
		weekdays, start_minute, duration_minutes, tz, window_from_minute, window_to_minute, first_run_only, pre_minutes,
		post_minutes, retention_days, keep_last, created_at, updated_at) VALUES `
	series := func(id, profile, channel, all, title, filter string) string {
		return rule + `('` + id + `', 'series', ` + profile + `, 1, ` + channel + `, ` + all + `, 'Testserie Beta', ` + title +
			`, ` + filter + `, 2, 10, NULL, NULL, 1, 1)`
	}
	recurring := func(id, channel, weekdays, start, duration string) string {
		return rule + `('` + id + `', 'recurring', 1, 1, ` + channel + `, 0, 'Testkanal am Abend', NULL, ` + weekdays + `, ` +
			start + `, ` + duration + `, 'Europe/Zurich', NULL, NULL, 0, 0, 0, 14, 3, 1, 1)`
	}
	rec := `INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name,
		core_start, core_end, pre_minutes, post_minutes, title, prog_title, prog_start_utc, state, cancel_reason,
		rule_id, rule_key, created_at, updated_at) VALUES `
	ruleRec := func(id, ruleID, key, state, cancel string) string {
		return rec + `('` + id + `', 'rule', 1, 1, 0, 1, 'Fiktiv Eins', 7000, 8000, 2, 10, 'Testserie Beta', 'Testserie Beta',
			7000, '` + state + `', ` + cancel + `, ` + ruleID + `, ` + key + `, 1, 1)`
	}
	for _, step := range []struct {
		exec, check, want string
	}{
		// A series on the channel of its programme without filter keeps the zone (Z-15), the same
		// series on all channels of the child with window over midnight, weekdays and first runs only,
		// and a recurring rule on channel 2 at 20:15 for 45 minutes, Monday to Friday.
		{series("01KBFRZ0RULE00000000000S01", "1", "1", "0", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"),
			`SELECT state || ',' || match_onscreen || ',' || match_subtitle FROM live_recording_rules WHERE id = '01KBFRZ0RULE00000000000S01'`,
			"active,0,0"},
		{series("01KBFRZ0RULE00000000000S02", "3", "NULL", "1", "'testserie beta'", "65, NULL, NULL, 'Europe/Zurich', 1320, 120, 1"),
			`SELECT count(*) FROM live_recording_rules WHERE kind = 'series'`, "2"},
		{recurring("01KBFRZ0RULE00000000000R01", "2", "31", "1215", "45"),
			`SELECT count(*) FROM live_recording_rules WHERE kind = 'recurring'`, "1"},
		// The same title on a channel and on all channels of one profile are two rules.
		{series("01KBFRZ0RULE00000000000S03", "1", "NULL", "1", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"),
			`SELECT count(*) FROM live_recording_rules WHERE profile_id = 1 AND kind = 'series'`, "2"},
		// The memory of episodes, per source and system.
		{`INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES
			('01KBFRZ0RULE00000000000S01', 1, 'xmltv_ns', '0.4.', 1), ('01KBFRZ0RULE00000000000S01', 2, 'xmltv_ns', '0.4.', 1),
			('01KBFRZ0RULE00000000000S01', 1, 'dd_progid', 'EP000000000004', 1)`,
			`SELECT count(*) FROM live_rule_episodes`, "3"},
		// Appointments of a rule carry a key; the same key under another rule is allowed.
		{ruleRec("01KBFRZ0REC0000000000000F1", "'01KBFRZ0RULE00000000000S01'", "'ns:1:0.4.'", "scheduled", "NULL"),
			`SELECT kind || ',' || rule_key FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000F1'`, "rule,ns:1:0.4."},
		{ruleRec("01KBFRZ0REC0000000000000F2", "'01KBFRZ0RULE00000000000S03'", "'ns:1:0.4.'", "scheduled", "NULL"),
			`SELECT count(*) FROM live_recordings WHERE rule_key = 'ns:1:0.4.'`, "2"},
		{ruleRec("01KBFRZ0REC0000000000000F3", "'01KBFRZ0RULE00000000000S01'", "'ns:1:0.5.'", "cancelled", "'skipped'"),
			`SELECT cancel_reason FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000F3'`, "skipped"},
		// A failed appointment hands its key back (Z-3): r:<id>; the next airing may take the key.
		{`UPDATE live_recordings SET state = 'failed', fail_reason = 'server_busy', rule_key = 'r:01KBFRZ0REC0000000000000F1', rev = rev + 1
			WHERE id = '01KBFRZ0REC0000000000000F1'`,
			`SELECT rule_key FROM live_recordings WHERE id = '01KBFRZ0REC0000000000000F1'`, "r:01KBFRZ0REC0000000000000F1"},
		{ruleRec("01KBFRZ0REC0000000000000F4", "'01KBFRZ0RULE00000000000S01'", "'ns:1:0.4.'", "scheduled", "NULL"),
			`SELECT count(*) FROM live_recordings WHERE rule_id = '01KBFRZ0RULE00000000000S01'`, "3"},
		// Ending a rule with "keep": its recordings stay with their key and without rule, its memory goes.
		{`DELETE FROM live_recording_rules WHERE id = '01KBFRZ0RULE00000000000S01'`,
			`SELECT (SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND rule_id IS NULL AND rule_key IS NOT NULL) || ',' ||
				(SELECT count(*) FROM live_rule_episodes)`, "3,0"},
		// A deleted profile takes its rules and their memory along (07 10.1).
		{`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (5, 1, 'Neu', 18, 0, 1, 1)`,
			`SELECT count(*) FROM profiles WHERE id = 5`, "1"},
		{series("01KBFRZ0RULE00000000000S04", "5", "2", "0", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"),
			`SELECT count(*) FROM live_recording_rules WHERE profile_id = 5`, "1"},
		{`INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000S04', 1, 'onscreen', 'S01E04', 1)`,
			`SELECT count(*) FROM live_rule_episodes`, "1"},
		{`DELETE FROM profiles WHERE id = 5`,
			`SELECT (SELECT count(*) FROM live_recording_rules WHERE profile_id = 5) || ',' || (SELECT count(*) FROM live_rule_episodes)`, "0,0"},
		{`UPDATE live_recording_rules SET state = 'suspended' WHERE id = '01KBFRZ0RULE00000000000R01'`,
			`SELECT state FROM live_recording_rules WHERE id = '01KBFRZ0RULE00000000000R01'`, "suspended"},
		{`UPDATE live_recording_rules SET state = 'channel_gone' WHERE id = '01KBFRZ0RULE00000000000R01'`,
			`SELECT state FROM live_recording_rules WHERE id = '01KBFRZ0RULE00000000000R01'`, "channel_gone"},
	} {
		mustExec(t, w, step.exec)
		if got := text(step.check); got != step.want {
			t.Errorf("after %s: %s = %s, want %s", step.exec, step.check, got, step.want)
		}
	}

	none := "NULL, NULL, NULL, NULL, NULL, NULL, 0"
	zone := "NULL, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"
	refused := map[string]string{
		// DB part of AK-L-330 and 11 2.5: the same rule twice per profile.
		"the same series on all channels twice":     series("01KBFRZ0RULE00000000000X01", "3", "NULL", "1", "'testserie beta'", zone),
		"the same series on a channel twice":        series("01KBFRZ0RULE00000000000X02", "1", "NULL", "1", "'testserie beta'", zone),
		"the same recurring time twice":             recurring("01KBFRZ0RULE00000000000X03", "2", "31", "1215", "45"),
		"the same key twice in one rule":            ruleRec("01KBFRZ0REC0000000000000G1", "'01KBFRZ0RULE00000000000S03'", "'ns:1:0.4.'", "scheduled", "NULL"),
		"an appointment of a rule without key":      ruleRec("01KBFRZ0REC0000000000000G2", "'01KBFRZ0RULE00000000000S03'", "NULL", "scheduled", "NULL"),
		"a manual recording with a key":             strings.Replace(ruleRec("01KBFRZ0REC0000000000000G3", "NULL", "'d:2026-12-01'", "scheduled", "NULL"), "'rule', 1", "'manual', 1", 1),
		"an appointment of an unknown rule":         ruleRec("01KBFRZ0REC0000000000000G4", "'01KBFRZ0RULE00000000000ZZZ'", "'d:2026-12-01'", "scheduled", "NULL"),
		"a key on an existing manual recording":     `UPDATE live_recordings SET rule_key = 'd:2026-12-01' WHERE id = '01KBFRZ0REC000000000000005'`,
		"a series without title":                    series("01KBFRZ0RULE00000000000X04", "2", "1", "0", "NULL", zone),
		"a series on a channel and on all channels": series("01KBFRZ0RULE00000000000X05", "2", "1", "1", "'testserie beta'", zone),
		"a series on no channel":                    series("01KBFRZ0RULE00000000000X06", "2", "NULL", "0", "'testserie beta'", zone),
		"a series with a start minute":              series("01KBFRZ0RULE00000000000X07", "2", "1", "0", "'testserie beta'", "NULL, 600, NULL, 'Europe/Zurich', NULL, NULL, 0"),
		"a series with a duration":                  series("01KBFRZ0RULE00000000000X08", "2", "1", "0", "'testserie beta'", "NULL, NULL, 30, 'Europe/Zurich', NULL, NULL, 0"),
		"a window without its end":                  series("01KBFRZ0RULE00000000000X09", "2", "1", "0", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', 600, NULL, 0"),
		"weekdays of a series without zone":         series("01KBFRZ0RULE00000000000X10", "2", "1", "0", "'testserie beta'", "3, NULL, NULL, NULL, NULL, NULL, 0"),
		"a window of a series without zone":         series("01KBFRZ0RULE00000000000X11", "2", "1", "0", "'testserie beta'", "NULL, NULL, NULL, NULL, 600, 700, 0"),
		"weekdays 0":                                series("01KBFRZ0RULE00000000000X12", "2", "1", "0", "'testserie beta'", "0, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"),
		"weekdays 128":                              series("01KBFRZ0RULE00000000000X13", "2", "1", "0", "'testserie beta'", "128, NULL, NULL, 'Europe/Zurich', NULL, NULL, 0"),
		"a window from 1440":                        series("01KBFRZ0RULE00000000000X14", "2", "1", "0", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', 1440, 10, 0"),
		"first runs only 2":                         series("01KBFRZ0RULE00000000000X15", "2", "1", "0", "'testserie beta'", "NULL, NULL, NULL, 'Europe/Zurich', NULL, NULL, 2"),
		"an empty zone":                             series("01KBFRZ0RULE00000000000X16", "2", "1", "0", "'testserie beta'", "NULL, NULL, NULL, '', NULL, NULL, 0"),
		"a recurring rule without zone":             strings.Replace(recurring("01KBFRZ0RULE00000000000X17", "2", "3", "600", "30"), "'Europe/Zurich'", "NULL", 1),
		"a recurring rule without channel":          recurring("01KBFRZ0RULE00000000000X18", "NULL", "3", "600", "30"),
		"a recurring rule without weekdays":         recurring("01KBFRZ0RULE00000000000X19", "2", "NULL", "600", "30"),
		"a recurring rule without start":            recurring("01KBFRZ0RULE00000000000X20", "2", "3", "NULL", "30"),
		"a recurring rule without duration":         recurring("01KBFRZ0RULE00000000000X21", "2", "3", "600", "NULL"),
		"a recurring rule of 721 minutes":           recurring("01KBFRZ0RULE00000000000X22", "2", "3", "600", "721"),
		"a recurring rule at minute 1440":           recurring("01KBFRZ0RULE00000000000X23", "2", "3", "1440", "30"),
		"a recurring rule with a title":             strings.Replace(recurring("01KBFRZ0RULE00000000000X24", "2", "3", "600", "30"), "'Testkanal am Abend', NULL", "'Testkanal am Abend', 'testkanal'", 1),
		"a recurring rule on all channels":          strings.Replace(recurring("01KBFRZ0RULE00000000000X25", "2", "3", "600", "30"), ", 2, 0, 'Testkanal", ", 2, 1, 'Testkanal", 1),
		"a recurring rule with a window":            strings.Replace(recurring("01KBFRZ0RULE00000000000X26", "2", "3", "600", "30"), "'Europe/Zurich', NULL, NULL, 0", "'Europe/Zurich', 600, 700, 0", 1),
		"a recurring rule with first runs only":     strings.Replace(recurring("01KBFRZ0RULE00000000000X27", "2", "3", "600", "30"), "'Europe/Zurich', NULL, NULL, 0", "'Europe/Zurich', NULL, NULL, 1", 1),
		"a short id":                                series("01KBFRZ0RULE0000000000S", "2", "1", "0", "'testserie beta'", none),
		"an unknown kind (no keyword rule)":         strings.Replace(series("01KBFRZ0RULE00000000000X28", "2", "1", "0", "'testserie beta'", none), "'series'", "'keyword'", 1),
		"an empty name":                             strings.Replace(series("01KBFRZ0RULE00000000000X29", "2", "1", "0", "'testserie beta'", none), "'Testserie Beta'", "''", 1),
		"a name of 201":                             strings.Replace(series("01KBFRZ0RULE00000000000X30", "2", "1", "0", "'testserie beta'", none), "'Testserie Beta'", "'"+strings.Repeat("a", 201)+"'", 1),
		"a lead of 31 minutes":                      strings.Replace(series("01KBFRZ0RULE00000000000X31", "2", "1", "0", "'testserie beta'", none), ", 2, 10, NULL", ", 31, 10, NULL", 1),
		"a lag of 61 minutes":                       strings.Replace(series("01KBFRZ0RULE00000000000X32", "2", "1", "0", "'testserie beta'", none), ", 2, 10, NULL", ", 2, 61, NULL", 1),
		"a retention of 60 days":                    strings.Replace(series("01KBFRZ0RULE00000000000X33", "2", "1", "0", "'testserie beta'", none), ", 2, 10, NULL, NULL", ", 2, 10, 60, NULL", 1),
		"keep the last 0":                           strings.Replace(series("01KBFRZ0RULE00000000000X34", "2", "1", "0", "'testserie beta'", none), ", 2, 10, NULL, NULL", ", 2, 10, NULL, 0", 1),
		"keep the last 51":                          strings.Replace(series("01KBFRZ0RULE00000000000X35", "2", "1", "0", "'testserie beta'", none), ", 2, 10, NULL, NULL", ", 2, 10, NULL, 51", 1),
		"an unknown profile":                        series("01KBFRZ0RULE00000000000X36", "99", "1", "0", "'testserie beta'", none),
		"an unknown channel":                        series("01KBFRZ0RULE00000000000X37", "2", "99", "0", "'testserie beta'", none),
		"a text as start minute (STRICT)":           recurring("01KBFRZ0RULE00000000000X38", "2", "3", "'abends'", "30"),
		"a paused rule (X-2)":                       `UPDATE live_recording_rules SET state = 'paused' WHERE id = '01KBFRZ0RULE00000000000S03'`,
		"an episode of an unknown system":           `INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000S03', 1, 'title', 'x', 1)`,
		"an empty episode":                          `INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000S03', 1, 'xmltv_ns', '', 1)`,
		"an episode of an unknown rule":             `INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000ZZZ', 1, 'xmltv_ns', '0.1.', 1)`,
	}
	mustExec(t, w, `INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000S03', 1, 'xmltv_ns', '0.1.', 1)`)
	refused["the same episode twice"] = `INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at) VALUES ('01KBFRZ0RULE00000000000S03', 1, 'xmltv_ns', '0.1.', 2)`
	for what, q := range refused {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if got := text(`SELECT (SELECT count(*) FROM live_recording_rules) || ',' || (SELECT count(*) FROM live_recordings) || ',' ||
		(SELECT count(*) FROM live_rule_episodes)`); got != "3,10,1" {
		t.Errorf("rules, recordings and episodes after the refused writes: %s, want 3,10,1", got)
	}
	if got := text(`SELECT count(*) FROM pragma_foreign_key_check`); got != "0" {
		t.Errorf("foreign_key_check: %s violations", got)
	}
}
