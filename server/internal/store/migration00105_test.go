package store

import (
	"context"
	"testing"
)

// Migration 00105 (concept 31 package 8, K31-F-52): the favourite channels of a profile, each once;
// a favourite goes with its profile and with its channel.
func TestMigration00105LiveFavorites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, can_request, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1, 1)`,
		`INSERT INTO profiles (id, account_id, name, max_rating, is_default, can_request, created_at, updated_at) VALUES
			(1, 1, 'Owner', 18, 1, 1, 1, 1), (2, 1, 'Zweites', 18, 0, 0, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.50', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(1, 1, 'a', 'Eins', 1, 'enc', 1), (2, 1, 'b', 'Zwei', 2, 'enc', 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id) VALUES (1, 1), (1, 2), (2, 1)`,
	} {
		mustExec(t, db.Write, q)
	}
	for _, bad := range []string{
		`INSERT INTO live_favorites (profile_id, channel_id) VALUES (1, 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id) VALUES (99, 1)`,
		`INSERT INTO live_favorites (profile_id, channel_id) VALUES (1, 99)`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	mustExec(t, db.Write, `DELETE FROM live_channels WHERE id = 2`)
	mustExec(t, db.Write, `DELETE FROM profiles WHERE id = 2`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_favorites`:                                         1,
		`SELECT count(*) FROM live_favorites WHERE profile_id = 1 AND channel_id = 1`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                               0,
		`SELECT count(*) FROM goose_db_version WHERE version_id = 105`:                1,
	} {
		if got := queryInt(t, db.Read, query); got.Int64 != want {
			t.Errorf("%s = %d, want %d", query, got.Int64, want)
		}
	}
}
