package store

import (
	"context"
	"fmt"
	"testing"
)

// ruleRow is an INSERT of a series rule for the tests of migration 00112: a rule of account 1 on
// channel 1, with the columns set overridden.
func ruleRow(n int, set map[string]string) string {
	cols := map[string]string{
		"id": fmt.Sprint(n), "public_id": fmt.Sprintf("'01KR%022d'", n), "account_id": "1", "profile_id": "1",
		"sandbox_origin": "0", "channel_id": "1", "channel_name": "'Eins'", "title": "'Tatort'",
		"series_key": fmt.Sprintf("'%032d'", n), "created_at": "1", "updated_at": "1",
	}
	for k, v := range set {
		cols[k] = v
	}
	names, values := "", ""
	for k, v := range cols {
		names, values = names+", "+k, values+", "+v
	}
	return `INSERT INTO recording_rules (` + names[2:] + `) VALUES (` + values[2:] + `)`
}

// Migration 00112 (concept 32 package 3b part 2, sections 7.6, 9.3 and 12): the table of the series
// rules with its limits, one rule per account, origin, channel and series, one row per rule and
// programme start, the reference of a recording emptied when its rule goes, and the view of the
// visibility of a rule.
func TestMigration00112RecordingRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00112")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, live_tv, created_at, updated_at)
			VALUES (1, 'a@b.c', 'x', 'admin', 18, 1, 1, 0, 0), (2, 'g@b.c', 'x', 'user', 18, 1, 1, 0, 0)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, live_tv, created_at, updated_at)
			VALUES (1, 1, 'P18', 18, 1, 1, 1, 0, 0), (2, 1, 'P12', 12, 1, 0, 1, 0, 0), (4, 2, 'G18', 18, 1, 1, 1, 0, 0)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'stream', 'Eins', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, created_at) VALUES (1, 1, 'stream', 'Eins', 'enc', 1), (2, 1, 'zwei', 'Zwei', 'enc', 1)`,
		// A recording of 00111 with a rule number: it keeps it through the migration.
		recordingRow(1, map[string]string{"rule_id": "1", "kind": "'series'"}),
	} {
		mustExec(t, db.Write, q)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := db.Write.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 112 AND is_applied = 1`:                                                           1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                                             0,
		`SELECT count(*) FROM recording_rules`:                                                                                                      0,
		`SELECT count(*) FROM recordings WHERE rule_id = 1`:                                                                                         1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'visible_recording_rules'`:                                               1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'recording_rules_gone'`:                                               1,
		`SELECT count(*) FROM pragma_index_list('recordings') WHERE name = 'rule_recordings_one_per_airing' AND "unique" = 1`:                       1,
		`SELECT count(*) FROM pragma_index_list('recording_rules') WHERE name = 'recording_rules_one_per_series' AND "unique" = 1`:                  1,
		`SELECT count(*) FROM pragma_foreign_key_list('recording_rules') WHERE "table" = 'accounts' AND on_delete = 'CASCADE'`:                      1,
		`SELECT count(*) FROM pragma_foreign_key_list('recording_rules') WHERE "table" IN ('profiles', 'live_channels') AND on_delete = 'SET NULL'`: 2,
		// The table of the recordings is not rebuilt: rule_id stays a plain number.
		`SELECT count(*) FROM pragma_foreign_key_list('recordings')`: 3,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	mustExec(t, db.Write, `DELETE FROM recordings`)

	mustExec(t, db.Write, ruleRow(1, nil))
	for what, q := range map[string]string{
		"a second rule of the series on the channel": ruleRow(2, map[string]string{"series_key": fmt.Sprintf("'%032d'", 1), "profile_id": "2"}),
		"the public id of another rule":              ruleRow(2, map[string]string{"public_id": fmt.Sprintf("'01KR%022d'", 1)}),
		"a public id that is no ULID":                ruleRow(2, map[string]string{"public_id": "'short'"}),
		"a series key that is no digest":             ruleRow(2, map[string]string{"series_key": "'abc'"}),
		"an empty title":                             ruleRow(2, map[string]string{"title": "''"}),
		"an empty channel name":                      ruleRow(2, map[string]string{"channel_name": "''"}),
		"an origin that is neither 0 nor 1":          ruleRow(2, map[string]string{"sandbox_origin": "2"}),
		"a hint that is neither 0 nor 1":             ruleRow(2, map[string]string{"limit_reached": "2"}),
		"an account that does not exist":             ruleRow(2, map[string]string{"account_id": "9"}),
		"an empty series id":                         ruleRow(2, map[string]string{"series_id": "''"}),
	} {
		if _, err := db.Write.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	// The same series in the other origin, on another channel and for another account.
	mustExec(t, db.Write, ruleRow(2, map[string]string{"series_key": fmt.Sprintf("'%032d'", 1), "sandbox_origin": "1"}))
	mustExec(t, db.Write, ruleRow(3, map[string]string{"series_key": fmt.Sprintf("'%032d'", 1), "channel_id": "2", "channel_name": "'Zwei'"}))
	mustExec(t, db.Write, ruleRow(4, map[string]string{"series_key": fmt.Sprintf("'%032d'", 1), "account_id": "2", "profile_id": "4"}))

	// One row per rule and programme start, whatever its state; rows without a rule never collide.
	mustExec(t, db.Write, recordingRow(1, map[string]string{"rule_id": "1", "kind": "'series'"}))
	if _, err := db.Write.ExecContext(ctx, recordingRow(2, map[string]string{"rule_id": "1", "kind": "'series'",
		"state": "'cancelled'", "reason": "'stopped_by_user'", "cancelled_marker": "1", "channel_id": "2"})); err == nil {
		t.Error("a second row of the rule at the same programme start was accepted")
	}
	mustExec(t, db.Write, recordingRow(2, map[string]string{"rule_id": "1", "kind": "'series'", "programme_start": "3000",
		"programme_end": "4000", "air_start": "3000", "air_end": "4000", "window_start": "2700", "window_end": "4300"}))
	mustExec(t, db.Write, recordingRow(3, map[string]string{"channel_id": "2", "channel_name": "'Zwei'"}))
	mustExec(t, db.Write, recordingRow(4, map[string]string{"channel_id": "2", "channel_name": "'Zwei'", "state": "'failed'", "reason": "'missed'"}))

	// The view: a profile of the limit 18 sees every rule of its account; one below 18 only a rule
	// with a recording it may see; no other account, nothing without the TV right.
	sees := func(profile, rule int) bool {
		t.Helper()
		return count(`SELECT count(*) FROM visible_recording_rules WHERE profile_id = ? AND rule_id = ?`, profile, rule) == 1
	}
	if !sees(1, 1) || !sees(1, 3) || sees(1, 4) || !sees(4, 4) {
		t.Error("the profile of the limit 18 does not see exactly the rules of its account")
	}
	if sees(2, 1) || sees(2, 3) {
		t.Error("the profile with the limit 12 sees a rule without a recording it may see")
	}
	mustExec(t, db.Write, `UPDATE recordings SET age_rating = 12 WHERE public_id = ?`, fmt.Sprintf("01KD%022d", 2))
	if !sees(2, 1) || sees(2, 3) {
		t.Error("the profile with the limit 12 does not see the rule of a recording it may see")
	}
	mustExec(t, db.Write, `UPDATE profiles SET live_tv = 0 WHERE id = 1`)
	if sees(1, 1) {
		t.Error("a profile without the TV right sees a rule")
	}
	mustExec(t, db.Write, `UPDATE profiles SET live_tv = 1 WHERE id = 1`)

	// A rule that goes empties the reference of its recordings, the recordings stay.
	mustExec(t, db.Write, `DELETE FROM recording_rules WHERE id = 1`)
	if n := count(`SELECT count(*) FROM recordings WHERE rule_id IS NULL AND kind = 'series'`); n != 2 {
		t.Errorf("%d recordings of the deleted rule without a rule, want 2", n)
	}
	// A profile and a channel that go leave the columns empty; an account takes its rules.
	mustExec(t, db.Write, ruleRow(5, map[string]string{"profile_id": "2", "series_key": fmt.Sprintf("'%032d'", 5)}))
	mustExec(t, db.Write, `DELETE FROM profiles WHERE id = 2`)
	mustExec(t, db.Write, `DELETE FROM live_channels WHERE id = 2`)
	if n := count(`SELECT count(*) FROM recording_rules WHERE id = 5 AND profile_id IS NULL`); n != 1 {
		t.Error("the profile of a rule was not emptied")
	}
	if n := count(`SELECT count(*) FROM recording_rules WHERE id = 3 AND channel_id IS NULL AND channel_name = 'Zwei'`); n != 1 {
		t.Error("the channel of a rule was not emptied with its copy kept")
	}
	mustExec(t, db.Write, `DELETE FROM accounts WHERE id = 2`)
	if n := count(`SELECT count(*) FROM recording_rules WHERE account_id = 2`); n != 0 {
		t.Errorf("%d rules of a deleted account remain", n)
	}
	if n := count(`SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Errorf("%d foreign key violations", n)
	}
}
