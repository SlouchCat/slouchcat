package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// recordingRow is an INSERT of a recording for the tests of migration 00111: a single recording of
// account 1 on channel 1 with a programme from 1000 to 2000, with the columns set overridden.
func recordingRow(n int, set map[string]string) string {
	cols := map[string]string{
		"public_id": fmt.Sprintf("'01KD%022d'", n), "account_id": "1", "profile_id": "1", "kind": "'single'",
		"sandbox_origin": "0", "channel_id": "1", "channel_name": "'Eins'", "home_only": "0",
		"programme_start": "1000", "programme_end": "2000", "title": "'Tatort'",
		"air_start": "1000", "air_end": "2000", "window_start": "700", "window_end": "2300",
		"state": "'planned'", "created_at": "1", "updated_at": "1",
	}
	for k, v := range set {
		cols[k] = v
	}
	names, values := "", ""
	for k, v := range cols {
		names, values = names+", "+k, values+", "+v
	}
	return `INSERT INTO recordings (` + names[2:] + `) VALUES (` + values[2:] + `)`
}

// Migration 00111 (concept 32 package 3b part 1, sections 7, 9 and 12): the table of the recordings
// with its limits, the two unique conditions of K32-T-30 (per origin, section 17.2), what happens
// when account, profile or channel go, and the view of the visibility rule.
func TestMigration00111Recordings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00111")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, live_tv, created_at, updated_at)
			VALUES (1, 'a@b.c', 'x', 'admin', 18, 1, 1, 0, 0), (2, 'g@b.c', 'x', 'user', 12, 1, 1, 0, 0)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, all_libraries, is_default, live_tv, created_at, updated_at)
			VALUES (1, 1, 'P18', 18, 1, 1, 1, 0, 0), (2, 1, 'P12', 12, 1, 0, 1, 0, 0), (3, 1, 'P6', 6, 1, 0, 1, 0, 0),
			       (4, 2, 'G18', 18, 1, 1, 1, 0, 0)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'stream', 'Eins', 'enc', 'https://tv.example', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, stream_url_enc, created_at) VALUES (1, 1, 'stream', 'Eins', 'enc', 1), (2, 1, 'zwei', 'Zwei', 'enc', 1)`,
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 111 AND is_applied = 1`:                                                      1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                                        0,
		`SELECT count(*) FROM recordings`:                                                                                                      0,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'recordings' AND name LIKE 'recordings_%'`:                     6,
		`SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'visible_recordings'`:                                               1,
		`SELECT count(*) FROM pragma_index_list('recordings') WHERE "unique" = 1 AND partial = 1`:                                              2,
		`SELECT count(*) FROM pragma_foreign_key_list('recordings') WHERE "table" = 'accounts' AND on_delete = 'CASCADE'`:                      1,
		`SELECT count(*) FROM pragma_foreign_key_list('recordings') WHERE "table" IN ('profiles', 'live_channels') AND on_delete = 'SET NULL'`: 2,
		// The rule has no table yet: a plain number, no foreign key (part 2 adds the table).
		`SELECT count(*) FROM pragma_foreign_key_list('recordings')`: 3,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	// K32-T-30: one planned, waiting or running recording per account, channel and programme start.
	mustExec(t, db.Write, recordingRow(1, nil))
	for what, q := range map[string]string{
		"a second planned recording of the programme": recordingRow(2, nil),
		"a waiting recording of a planned programme":  recordingRow(2, map[string]string{"state": "'waiting'", "reason": "'no_slot'"}),
		"a running recording of a planned programme":  recordingRow(2, map[string]string{"state": "'recording'", "profile_id": "2"}),
		"the public id of another recording":          recordingRow(1, map[string]string{"programme_start": "5000", "programme_end": "6000"}),
		"a public id that is no ULID":                 recordingRow(2, map[string]string{"public_id": "'short'", "channel_id": "2"}),
		"an unknown state":                            recordingRow(2, map[string]string{"state": "'paused'", "channel_id": "2"}),
		"an unknown reason":                           recordingRow(2, map[string]string{"state": "'failed'", "reason": "'bad_luck'", "channel_id": "2"}),
		"an unknown kind":                             recordingRow(2, map[string]string{"kind": "'manual'", "channel_id": "2"}),
		"a waiting recording without a reason":        recordingRow(2, map[string]string{"state": "'waiting'", "channel_id": "2"}),
		"a failed recording without a reason":         recordingRow(2, map[string]string{"state": "'failed'", "channel_id": "2"}),
		"a cancelled recording without a reason":      recordingRow(2, map[string]string{"state": "'cancelled'", "channel_id": "2"}),
		"an incomplete recording without a reason":    recordingRow(2, map[string]string{"state": "'incomplete'", "channel_id": "2"}),
		"a window of more than twelve hours":          recordingRow(2, map[string]string{"window_end": "43200701", "channel_id": "2"}),
		"a window that ends before it starts":         recordingRow(2, map[string]string{"window_end": "600", "channel_id": "2"}),
		"a broadcast time that ends before it starts": recordingRow(2, map[string]string{"air_end": "900", "channel_id": "2"}),
		"a programme start without an end":            recordingRow(2, map[string]string{"programme_end": "NULL", "channel_id": "2"}),
		"a programme that ends before it starts":      recordingRow(2, map[string]string{"programme_end": "900", "channel_id": "2"}),
		"a single recording without a programme":      recordingRow(2, map[string]string{"programme_start": "NULL", "programme_end": "NULL", "channel_id": "2"}),
		"an age rating above 18":                      recordingRow(2, map[string]string{"age_rating": "19", "channel_id": "2"}),
		"an empty channel name":                       recordingRow(2, map[string]string{"channel_name": "''", "channel_id": "2"}),
		"a store id that is no key":                   recordingRow(2, map[string]string{"store_id": "'store'", "channel_id": "2"}),
		"a rule number of zero":                       recordingRow(2, map[string]string{"rule_id": "0", "channel_id": "2"}),
		"a probe that is not JSON":                    recordingRow(2, map[string]string{"probe": "'x'", "channel_id": "2"}),
		"categories that are no array":                recordingRow(2, map[string]string{"categories": "'{}'", "channel_id": "2"}),
		"an account that does not exist":              recordingRow(2, map[string]string{"account_id": "9", "channel_id": "2"}),
		"an origin that is neither 0 nor 1":           recordingRow(2, map[string]string{"sandbox_origin": "2", "channel_id": "2"}),
		"negative bytes":                              recordingRow(2, map[string]string{"bytes": "-1", "channel_id": "2"}),
		"a recording without a broadcast time":        recordingRow(2, map[string]string{"air_start": "NULL", "channel_id": "2"}),
		"a recording without the value of «Heimnetz»": recordingRow(2, map[string]string{"home_only": "NULL", "channel_id": "2"}),
	} {
		if _, err := db.Write.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	// Both conditions hold per origin: on a copy an own order stands beside the planned one of
	// production (section 17.2).
	for _, index := range []string{"recordings_one_per_programme", "recordings_one_instant"} {
		if n := count(`SELECT count(*) FROM pragma_index_info(?) WHERE name = 'sandbox_origin'`, index); n != 1 {
			t.Errorf("%s does not hold per origin", index)
		}
	}
	mustExec(t, db.Write, recordingRow(9, map[string]string{"sandbox_origin": "1"}))
	if _, err := db.Write.ExecContext(ctx, recordingRow(10, map[string]string{"sandbox_origin": "1", "state": "'waiting'", "reason": "'no_slot'"})); err == nil {
		t.Error("a second order of the programme in the same origin was accepted")
	}
	mustExec(t, db.Write, `DELETE FROM recordings WHERE public_id = ?`, fmt.Sprintf("01KD%022d", 9))

	// The same programme for another account, on another channel and after the first one ended.
	mustExec(t, db.Write, recordingRow(2, map[string]string{"account_id": "2", "profile_id": "4"}))
	mustExec(t, db.Write, recordingRow(3, map[string]string{"channel_id": "2", "channel_name": "'Zwei'"}))
	mustExec(t, db.Write, `UPDATE recordings SET state = 'completed' WHERE public_id = ?`, fmt.Sprintf("01KD%022d", 1))
	mustExec(t, db.Write, recordingRow(4, map[string]string{"rule_id": "7", "kind": "'series'"}))

	// Instant recordings without a programme: one waiting or running per account and channel.
	instant := map[string]string{"kind": "'instant'", "programme_start": "NULL", "programme_end": "NULL", "title": "NULL",
		"state": "'waiting'", "reason": "'no_slot'"}
	with := func(more map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range instant {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	mustExec(t, db.Write, recordingRow(5, instant))
	if _, err := db.Write.ExecContext(ctx, recordingRow(6, with(map[string]string{"state": "'recording'", "reason": "NULL"}))); err == nil {
		t.Error("a second instant recording without a programme on the channel was accepted")
	}
	mustExec(t, db.Write, recordingRow(6, with(map[string]string{"channel_id": "2"})))
	mustExec(t, db.Write, recordingRow(9, with(map[string]string{"sandbox_origin": "1"})))
	mustExec(t, db.Write, `DELETE FROM recordings WHERE public_id = ?`, fmt.Sprintf("01KD%022d", 9))
	mustExec(t, db.Write, recordingRow(7, with(map[string]string{"account_id": "2", "profile_id": "4"})))
	mustExec(t, db.Write, `UPDATE recordings SET state = 'failed' WHERE public_id = ?`, fmt.Sprintf("01KD%022d", 5))
	mustExec(t, db.Write, recordingRow(8, instant))

	// The view: an unknown rating counts as 18; the lower limit of profile and account decides; no
	// other account; nothing without the TV right; nothing that is being deleted and no marker.
	id := func(n int) int64 {
		t.Helper()
		var v int64
		if err := db.Write.QueryRowContext(ctx, `SELECT id FROM recordings WHERE public_id = ?`, fmt.Sprintf("01KD%022d", n)).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	sees := func(profile int, n int) bool {
		t.Helper()
		return count(`SELECT count(*) FROM visible_recordings WHERE profile_id = ? AND recording_id = ?`, profile, id(n)) == 1
	}
	check := func(what string, want map[int]bool, n int) {
		t.Helper()
		for profile, w := range want {
			if got := sees(profile, n); got != w {
				t.Errorf("%s: profile %d sees recording %d = %v, want %v", what, profile, n, got, w)
			}
		}
	}
	check("unknown rating", map[int]bool{1: true, 2: false, 3: false, 4: false}, 1)
	mustExec(t, db.Write, `UPDATE recordings SET age_rating = 12 WHERE id = ?`, id(1))
	check("rating 12", map[int]bool{1: true, 2: true, 3: false, 4: false}, 1)
	mustExec(t, db.Write, `UPDATE recordings SET age_rating = 0 WHERE id = ?`, id(1))
	check("rating 0", map[int]bool{1: true, 2: true, 3: true, 4: false}, 1)
	// The guest account allows 12 although its profile allows 18.
	check("unknown rating, account ceiling 12", map[int]bool{4: false, 1: false}, 2)
	mustExec(t, db.Write, `UPDATE recordings SET age_rating = 12 WHERE id = ?`, id(2))
	check("rating 12, account ceiling 12", map[int]bool{4: true, 1: false}, 2)
	mustExec(t, db.Write, `UPDATE recordings SET age_rating = 16 WHERE id = ?`, id(2))
	check("rating 16, account ceiling 12", map[int]bool{4: false}, 2)
	mustExec(t, db.Write, `UPDATE recordings SET deleting = 1 WHERE id = ?`, id(1))
	check("being deleted", map[int]bool{1: false, 3: false}, 1)
	mustExec(t, db.Write, `UPDATE recordings SET deleting = 0, cancelled_marker = 1 WHERE id = ?`, id(1))
	check("a marker", map[int]bool{1: false}, 1)
	mustExec(t, db.Write, `UPDATE recordings SET cancelled_marker = 0 WHERE id = ?`, id(1))
	mustExec(t, db.Write, `UPDATE profiles SET live_tv = 0 WHERE id = 3`)
	check("a profile without the TV right", map[int]bool{1: true, 3: false}, 1)
	mustExec(t, db.Write, `UPDATE accounts SET live_tv = 0 WHERE id = 1`)
	check("an account without the TV right", map[int]bool{1: false, 2: false}, 1)
	mustExec(t, db.Write, `UPDATE accounts SET live_tv = 1 WHERE id = 1`)

	// A profile that goes leaves the column empty, a channel that goes leaves its copy, an account
	// takes its recordings with it.
	mustExec(t, db.Write, `UPDATE recordings SET profile_id = 2 WHERE id = ?`, id(3))
	mustExec(t, db.Write, `DELETE FROM profiles WHERE id = 2`)
	mustExec(t, db.Write, `DELETE FROM live_channels WHERE id = 2`)
	var profile, channel sql.NullInt64
	var name string
	if err := db.Write.QueryRowContext(ctx, `SELECT profile_id, channel_id, channel_name FROM recordings WHERE id = ?`, id(3)).Scan(&profile, &channel, &name); err != nil {
		t.Fatal(err)
	}
	if profile.Valid || channel.Valid || name != "Zwei" {
		t.Errorf("after profile and channel went: profile %v, channel %v, name %q; want both empty and the copy of the name", profile, channel, name)
	}
	mustExec(t, db.Write, `DELETE FROM accounts WHERE id = 2`)
	if n := count(`SELECT count(*) FROM recordings WHERE account_id = 2`); n != 0 {
		t.Errorf("%d recordings of a deleted account remain", n)
	}
	if n := count(`SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Errorf("%d foreign key violations", n)
	}
}
