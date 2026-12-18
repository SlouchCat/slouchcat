package store

import (
	"context"
	"testing"
)

// Migration 00103 (concept 31 package 2, section 8.4): the network grants of a source. A grant is
// exact (kind, address, port, scheme, path, source of the group, interface), belongs to one source
// and goes with it; the administrator who decided may go without the grant going.
func TestMigration00103LiveGrants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, can_request, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1, 1), (2, 'admin@example.test', 'x', 'admin', 0, 18, 1, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES
			(1, 'list', 'Liste', 'enc', 'http://198.51.100.20', 1, 1), (2, 'list', 'Zweite', 'enc', 'http://198.51.100.21', 1, 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, source_ip, interface, account_id, decided_at) VALUES
			(1, 'multicast', 'granted', '239.192.0.1', 5000, 'udp', '', 'eth0', 1, 1),
			(1, 'multicast', 'granted', '232.1.1.1', 5000, 'rtp', '198.51.100.30', 'eth0', 1, 1),
			(2, 'multicast', 'granted', '239.192.0.1', 5000, 'udp', '', 'eth0', NULL, 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, account_id, decided_at) VALUES
			(1, 'local', 'granted', '192.168.1.50', 8080, 'http', '/live/index.m3u8', 2, 1),
			(1, 'local', 'granted', '192.168.1.50', 8080, 'http', '/live/', 2, 1),
			(1, 'local', 'refused', '192.168.1.51', 80, 'http', '/tv.m3u', 2, 1)`,
	} {
		mustExec(t, db.Write, q)
	}
	for _, bad := range []string{
		// The same target twice for one source.
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, interface, decided_at) VALUES (1, 'multicast', 'refused', '239.192.0.1', 5000, 'udp', 'eth0', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, decided_at) VALUES (1, 'local', 'granted', '192.168.1.50', 8080, 'http', '/live/', 1)`,
		// Kinds, states, ports and the shape of each kind.
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (1, 'network', 'granted', '10.0.0.0', 1, 'udp', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (1, 'multicast', 'maybe', '239.0.0.2', 1, 'udp', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (1, 'multicast', 'granted', '239.0.0.2', 0, 'udp', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (1, 'multicast', 'granted', '239.0.0.2', 65536, 'udp', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (1, 'multicast', 'granted', '239.0.0.2', 5000, 'http', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, decided_at) VALUES (1, 'multicast', 'granted', '239.0.0.2', 5000, 'udp', '/x', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, decided_at) VALUES (1, 'local', 'granted', '192.168.1.9', 80, 'udp', '/x', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, decided_at) VALUES (1, 'local', 'granted', '192.168.1.9', 80, 'http', 'x', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, interface, decided_at) VALUES (1, 'local', 'granted', '192.168.1.9', 80, 'http', '/x', 'eth0', 1)`,
		`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, decided_at) VALUES (99, 'multicast', 'granted', '239.0.0.2', 5000, 'udp', 1)`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	mustExec(t, db.Write, `DELETE FROM accounts WHERE id = 2`)
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 1`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_grants`:                             1,
		`SELECT count(*) FROM live_grants WHERE source_id = 2`:         1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                0,
		`SELECT count(*) FROM goose_db_version WHERE version_id = 103`: 1,
	} {
		if got := queryInt(t, db.Read, query); got.Int64 != want {
			t.Errorf("%s = %d, want %d", query, got.Int64, want)
		}
	}
}
