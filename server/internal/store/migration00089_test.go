package store

import (
	"context"
	"testing"
)

// Migration 00089 (concept 28, 07-datenmodell.md 3.11 and 4.4, E-28-09 (a) with (i), RD-05): the
// switch «Live-TV» on accounts, profiles and invitations. Factory setting: accounts with the role
// admin on; a profile on only when neither it nor its account has an age limit, so a profile with
// 18 in an account with 12 stays off (AK-L-326, migration part); invitations off. No trigger ties
// the switch to max_rating: changing a rating or switching the account on later leaves every
// stored switch as it is.
func TestMigration00089LiveTVRights(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00089")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1),
			(2, 'admin2@example.test', 'x', 'admin', 0, 18, 1, 1),
			(3, 'adult@example.test', 'x', 'user', 0, 18, 1, 1),
			(4, 'teen@example.test', 'x', 'user', 0, 12, 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES
			(1, 1, 'Owner', 18, 1, 1, 1),
			(2, 1, 'Teen', 12, 0, 1, 1),
			(3, 1, 'Child', 6, 0, 1, 1),
			(4, 2, 'Admin 2', 18, 1, 1, 1),
			(5, 3, 'Adult', 18, 1, 1, 1),
			(6, 4, 'Above the ceiling', 18, 1, 1, 1),
			(7, 4, 'Teen guest', 12, 0, 1, 1)`,
		`INSERT INTO invitations (id, token_hash, max_rating, all_libraries, created_at, expires_at) VALUES
			(1, 'a', 18, 1, 1, 9999999999999), (2, 'b', 12, 1, 1, 9999999999999)`,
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
	text := func(query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 89 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                  "0",
		// Accounts: the role admin only.
		`SELECT group_concat(id, ',') FROM (SELECT id FROM accounts WHERE can_live_tv = 1 ORDER BY id)`: "1,2",
		// Profiles: min(profile, account) = 18; profile 6 has 18 itself but its account 12 (AK-L-326).
		// Profile 5 is stored on; it acts only with its account's switch (07 4.2).
		`SELECT group_concat(id, ',') FROM (SELECT id FROM profiles WHERE can_live_tv = 1 ORDER BY id)`: "1,4,5",
		`SELECT count(*) FROM invitations WHERE can_live_tv = 1`:                                        "0",
		// No trigger on the switch (unlike 00086 for the request right).
		`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND sql LIKE '%can_live_tv%'`: "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	for _, step := range []struct {
		exec, check, want string
	}{
		// The administrator gives the account with 12 the right later: its profiles stay off until
		// the primary profile switches them on (AK-L-326).
		{`UPDATE accounts SET can_live_tv = 1 WHERE id = 4`, `SELECT group_concat(can_live_tv, ',') FROM (SELECT can_live_tv FROM profiles WHERE account_id = 4 ORDER BY id)`, "0,0"},
		// A rating crossing 18 leaves the switch alone, both ways.
		{`UPDATE profiles SET max_rating = 12 WHERE id = 5`, `SELECT can_live_tv FROM profiles WHERE id = 5`, "1"},
		{`UPDATE profiles SET max_rating = 18 WHERE id = 2`, `SELECT can_live_tv FROM profiles WHERE id = 2`, "0"},
		{`UPDATE accounts SET max_rating = 12 WHERE id = 3`, `SELECT can_live_tv FROM accounts WHERE id = 3`, "0"},
		{`UPDATE accounts SET role = 'user' WHERE id = 2`, `SELECT can_live_tv FROM accounts WHERE id = 2`, "1"},
		// A new row starts off; the service sets it with the same function as the factory setting.
		{`INSERT INTO profiles (id, account_id, name, max_rating, is_default, created_at, updated_at) VALUES (8, 1, 'Neu', 18, 0, 1, 1)`, `SELECT can_live_tv FROM profiles WHERE id = 8`, "0"},
		{`INSERT INTO invitations (id, token_hash, max_rating, all_libraries, created_at, expires_at) VALUES (3, 'c', 18, 1, 1, 2)`, `SELECT can_live_tv FROM invitations WHERE id = 3`, "0"},
	} {
		mustExec(t, db.Write, step.exec)
		if got := text(step.check); got != step.want {
			t.Errorf("after %s: %s = %s, want %s", step.exec, step.check, got, step.want)
		}
	}
	for _, bad := range []string{
		`UPDATE accounts SET can_live_tv = 2 WHERE id = 1`,
		`UPDATE profiles SET can_live_tv = -1 WHERE id = 1`,
		`UPDATE invitations SET can_live_tv = 2 WHERE id = 1`,
		`UPDATE profiles SET can_live_tv = NULL WHERE id = 1`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
}
