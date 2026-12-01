package store

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// Migration 00098 (concept 28 stage 4, 07-datenmodell.md 3.1, 3.11 and 4; AK-L-279, DB part of
// AK-L-160) on a copy of the frozen state livetv-empfang.sql: accounts, profiles, invitations and the
// settings keep every value and only get the columns of stage 4. The switch «Timeshift» gets the
// factory setting of «Live-TV» (interpretation Z-4): the admin account on, the account with the age
// limit 12 and its profile off, the profile «Kind» (6) off, invitations off; no trigger ties it to
// max_rating. live_config gets timeshift_max_minutes 60 and no cap of its own (NULL, W-7).
// live_storage starts empty (the server creates the row timeshift), knows the roles timeshift and
// recordings (W-6), holds one active row per role, and only a recordings location may be read only.
// live_storage_cleanup starts empty and holds each earlier location of timeshift once.
func TestMigration00098LiveTimeshift(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "livetv-empfang.sql"))
	opts := Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00098")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	columns := func(table string) []string {
		t.Helper()
		return rowsAsText(t, db, `SELECT name FROM pragma_table_info('`+table+`') ORDER BY cid`)
	}
	tables := []string{"accounts", "profiles", "invitations", "live_config"}
	colsBefore := map[string][]string{}
	rowsBefore := map[string][]string{}
	for _, table := range tables {
		colsBefore[table] = columns(table)
		rowsBefore[table] = rowsAsText(t, db, `SELECT * FROM `+table+` ORDER BY rowid`)
	}
	if len(rowsBefore["accounts"]) != 2 || len(rowsBefore["profiles"]) != 4 || len(rowsBefore["invitations"]) != 2 {
		t.Fatalf("frozen state with %d accounts, %d profiles and %d invitations, want 2, 4 and 2",
			len(rowsBefore["accounts"]), len(rowsBefore["profiles"]), len(rowsBefore["invitations"]))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Up to 00098 only: stage 5 (00099) adds the recording columns; its test checks them.
	opts = Options{ConfigDir: cfg, Version: "migration-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	opts.migrations = migrationsBefore(t, "00099")
	db, err = Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	added := map[string][]string{
		"accounts":    {"can_live_timeshift"},
		"profiles":    {"can_live_timeshift"},
		"invitations": {"can_live_timeshift"},
		"live_config": {"timeshift_max_minutes", "timeshift_cap_bytes"},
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
	if got, want := columns("live_storage"), []string{"id", "role", "status", "path", "marker_id", "fs_type", "device_no",
		"reserve_bytes", "reserve_pct", "cap_bytes", "health", "health_since", "checked_at", "created_at"}; !slices.Equal(got, want) {
		t.Errorf("live_storage columns:\n got  %v\n want %v", got, want)
	}
	if got, want := columns("live_storage_cleanup"), []string{"id", "path", "marker_id", "fs_type", "device_no", "left_at"}; !slices.Equal(got, want) {
		t.Errorf("live_storage_cleanup columns:\n got  %v\n want %v", got, want)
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 98 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                  "0",
		// Accounts: the role admin only; account 2 (user, age limit 12) stays off.
		`SELECT group_concat(id, ',') FROM (SELECT id FROM accounts WHERE can_live_timeshift = 1 ORDER BY id)`: "1",
		// Profiles: min(profile, account) = 18. «Kind» (6) and «Gast» (12, account 12) stay off (AK-L-160).
		`SELECT group_concat(id, ',') FROM (SELECT id FROM profiles WHERE can_live_timeshift = 1 ORDER BY id)`: "1,2",
		`SELECT count(*) FROM profiles WHERE account_id = 2 AND can_live_timeshift = 1`:                        "0",
		`SELECT count(*) FROM invitations WHERE can_live_timeshift = 1`:                                        "0",
		// The same function as «Live-TV»: computed on its own, not copied from can_live_tv.
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND sql LIKE '%can_live_timeshift%'`:     "0",
		`SELECT count(*) FROM live_config WHERE timeshift_max_minutes = 60 AND timeshift_cap_bytes IS NULL`: "1",
		`SELECT count(*) FROM live_storage`:         "0",
		`SELECT count(*) FROM live_storage_cleanup`: "0",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_storage_active'
			AND sql LIKE '%UNIQUE%(role) WHERE status = ''active'''`: "1",
		// No column of stage 5 (07 3.11; CLAUDE.md rule 11, interpretation Z-9).
		`SELECT count(*) FROM pragma_table_info('accounts') WHERE name IN ('can_live_record', 'live_quota_bytes')`:      "0",
		`SELECT count(*) FROM pragma_table_info('live_config') WHERE name GLOB 'dvr_*' OR name = 'default_quota_bytes'`: "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	w := db.Write
	for _, step := range []struct {
		exec, check, want string
	}{
		// The administrator gives the account with 12 the right later: its profile stays off until
		// the primary profile switches it on.
		{`UPDATE accounts SET can_live_timeshift = 1 WHERE id = 2`, `SELECT can_live_timeshift FROM profiles WHERE id = 4`, "0"},
		// A rating crossing 18 leaves the switch alone, both ways.
		{`UPDATE profiles SET max_rating = 12 WHERE id = 2`, `SELECT can_live_timeshift FROM profiles WHERE id = 2`, "1"},
		{`UPDATE profiles SET max_rating = 18 WHERE id = 3`, `SELECT can_live_timeshift FROM profiles WHERE id = 3`, "0"},
		// Stored on its own: switching «Live-TV» off keeps «Timeshift» (07 4.1).
		{`UPDATE profiles SET can_live_tv = 0 WHERE id = 1`, `SELECT can_live_timeshift FROM profiles WHERE id = 1`, "1"},
		// A new row starts off; the service sets it with the same function as the factory setting.
		{`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (5, 1, 'Neu', 18, 0, 1, 1)`,
			`SELECT can_live_timeshift FROM profiles WHERE id = 5`, "0"},
		{`UPDATE live_config SET timeshift_max_minutes = 240, timeshift_cap_bytes = 1`,
			`SELECT timeshift_max_minutes || ',' || timeshift_cap_bytes FROM live_config`, "240,1"},
		{`INSERT INTO live_storage (id, role, path, marker_id, fs_type, device_no, reserve_bytes, reserve_pct, cap_bytes, health_since, checked_at, created_at)
			VALUES (1, 'timeshift', '/cache/live/timeshift', '01JDZ0000000000000000000AA', 'ext4', 2049, 5000000000, 5, 50000000000, 1, 1, 1)`,
			`SELECT status || ',' || health FROM live_storage WHERE id = 1`, "active,ready"},
		// A recordings location may be stored (W-6); an old one stays read only beside the active one.
		{`INSERT INTO live_storage (id, role, path, marker_id, fs_type, reserve_bytes, health_since, checked_at, created_at)
			VALUES (2, 'recordings', '/recordings', '01JDZ0000000000000000000BB', 'xfs', 20000000000, 1, 1, 1)`,
			`SELECT count(*) FROM live_storage`, "2"},
		{`UPDATE live_storage SET status = 'read_only' WHERE id = 2`, `SELECT status FROM live_storage WHERE id = 2`, "read_only"},
		{`INSERT INTO live_storage (id, role, path, marker_id, fs_type, reserve_bytes, health_since, checked_at, created_at)
			VALUES (3, 'recordings', '/recordings2', '01JDZ0000000000000000000CC', 'tmpfs', 0, 1, 1, 1)`,
			`SELECT count(*) FROM live_storage WHERE role = 'recordings'`, "2"},
		{`UPDATE live_storage SET health = 'low', health_since = 2 WHERE id = 1`, `SELECT health FROM live_storage WHERE id = 1`, "low"},
	} {
		mustExec(t, w, step.exec)
		if got := text(step.check); got != step.want {
			t.Errorf("after %s: %s = %s, want %s", step.exec, step.check, got, step.want)
		}
	}

	for _, q := range []string{
		`INSERT INTO live_storage_cleanup (id, path, marker_id, fs_type, device_no, left_at)
			VALUES (7, '/mnt/a', '01JDZ0000000000000000000AA', 'nfs', NULL, 1)`,
		// Set up again: another marker at the same folder is another location.
		`INSERT INTO live_storage_cleanup (id, path, marker_id, fs_type, device_no, left_at)
			VALUES (8, '/mnt/a', '01JDZ0000000000000000000BB', 'ext4', 2049, 2)`,
	} {
		mustExec(t, w, q)
	}
	cleanup := `INSERT INTO live_storage_cleanup (path, marker_id, fs_type, device_no, left_at) VALUES `
	insert := `INSERT INTO live_storage (role, status, path, marker_id, fs_type, reserve_bytes, reserve_pct, cap_bytes, health, health_since, checked_at, created_at) VALUES `
	for what, q := range map[string]string{
		"a switch of 2 on an account":         `UPDATE accounts SET can_live_timeshift = 2 WHERE id = 1`,
		"a switch of -1 on a profile":         `UPDATE profiles SET can_live_timeshift = -1 WHERE id = 1`,
		"a switch of 2 on an invitation":      `UPDATE invitations SET can_live_timeshift = 2 WHERE id = 1`,
		"no switch on a profile":              `UPDATE profiles SET can_live_timeshift = NULL WHERE id = 1`,
		"a maximum of 90 minutes":             `UPDATE live_config SET timeshift_max_minutes = 90`,
		"no maximum":                          `UPDATE live_config SET timeshift_max_minutes = NULL`,
		"a cap of 0":                          `UPDATE live_config SET timeshift_cap_bytes = 0`,
		"a role for the start buffer":         insert + `('startbuffer', 'active', '/a', '01JDZ0000000000000000000DD', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a second active timeshift location":  insert + `('timeshift', 'active', '/b', '01JDZ0000000000000000000EE', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a second active recordings location": insert + `('recordings', 'active', '/c', '01JDZ0000000000000000000FF', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a read only timeshift location":      insert + `('timeshift', 'read_only', '/d', '01JDZ0000000000000000000GG', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"an unknown status":                   insert + `('recordings', 'gone', '/e', '01JDZ0000000000000000000HH', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a relative path":                     insert + `('recordings', 'read_only', 'cache/x', '01JDZ0000000000000000000JJ', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a path of 1025":                      insert + `('recordings', 'read_only', '/` + strings.Repeat("p", 1024) + `', '01JDZ0000000000000000000KK', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a marker of 25":                      insert + `('recordings', 'read_only', '/f', '01JDZ000000000000000000LL', 'ext4', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"no file system type":                 insert + `('recordings', 'read_only', '/g', '01JDZ0000000000000000000MM', '', 0, NULL, NULL, 'ready', 1, 1, 1)`,
		"a negative reserve":                  insert + `('recordings', 'read_only', '/h', '01JDZ0000000000000000000NN', 'ext4', -1, NULL, NULL, 'ready', 1, 1, 1)`,
		"a reserve of 51 percent":             insert + `('recordings', 'read_only', '/i', '01JDZ0000000000000000000PP', 'ext4', 0, 51, NULL, 'ready', 1, 1, 1)`,
		"a cap of 0 on the location":          insert + `('recordings', 'read_only', '/j', '01JDZ0000000000000000000QQ', 'ext4', 0, NULL, 0, 'ready', 1, 1, 1)`,
		"an unknown health":                   insert + `('recordings', 'read_only', '/k', '01JDZ0000000000000000000RR', 'ext4', 0, NULL, NULL, 'broken', 1, 1, 1)`,
		"no health_since":                     insert + `('recordings', 'read_only', '/l', '01JDZ0000000000000000000SS', 'ext4', 0, NULL, NULL, 'ready', NULL, 1, 1)`,
		"a text as reserve (STRICT)":          insert + `('recordings', 'read_only', '/m', '01JDZ0000000000000000000TT', 'ext4', 'viel', NULL, NULL, 'ready', 1, 1, 1)`,
		"the same earlier location twice":     cleanup + `('/mnt/a', '01JDZ0000000000000000000AA', 'nfs', NULL, 3)`,
		"a relative earlier path":             cleanup + `('mnt/b', '01JDZ0000000000000000000AA', 'nfs', NULL, 3)`,
		"an earlier location without marker":  cleanup + `('/mnt/b', '', 'nfs', NULL, 3)`,
		"an earlier location without type":    cleanup + `('/mnt/b', '01JDZ0000000000000000000AA', '', NULL, 3)`,
		"an earlier location without time":    cleanup + `('/mnt/b', '01JDZ0000000000000000000AA', 'nfs', NULL, NULL)`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if got := text(`SELECT count(*) FROM live_storage_cleanup`); got != "2" {
		t.Errorf("live_storage_cleanup holds %s rows after the refused writes, want 2", got)
	}
	if got := text(`SELECT count(*) FROM live_storage`); got != "3" {
		t.Errorf("live_storage holds %s rows after the refused writes, want 3", got)
	}
}
