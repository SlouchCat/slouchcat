package store

import (
	"context"
	"strings"
	"testing"
)

// Migration 00091 (concept 28 stage H, 07-datenmodell.md 3.2 and 11.2, RT-05): the fixed targets in
// the home network of a source and its receiving interface. The schema holds form and size: by
// default one address with one port; a network of at most /28 or /124 or a range of at most 16
// ports only with the second confirmation, and the second confirmation only for those. Deleting a
// source takes its targets along; deleting the confirming account keeps the target without it.
// The table has one owner column (interpretation A-2; the EPG owner comes with stage 2). A row
// allows one protocol, tcp or udp, and a udp row listens on a port from 1024 (S4 of the security
// review of stage H).
func TestMigration00091LiveNetTargets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00091")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO accounts (id, email, password_hash, role, is_owner, max_rating, created_at, updated_at) VALUES
			(1, 'owner@example.test', 'x', 'admin', 1, 18, 1, 1),
			(2, 'admin2@example.test', 'x', 'admin', 0, 18, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, url_enc, site, created_at, updated_at) VALUES
			(1, 'm3u_url', 'Heimnetz', 'v2:a', 'http://tv.example.invalid', 1, 1),
			(2, 'single', 'Zweite', 'v2:b', 'http://two.example.invalid', 1, 1)`,
	} {
		mustExec(t, db.Write, q)
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM sqlite_master WHERE name = 'live_net_targets'`:                     0,
		`SELECT count(*) FROM pragma_table_info('live_sources') WHERE name = 'listen_interface'`: 0,
	} {
		if got := queryInt(t, db.Read, query).Int64; got != want {
			t.Errorf("before 00091: %s = %d, want %d", query, got, want)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Up to 00093: 00094 rebuilds the table with the second owner epg_source_id (stage 2), tested in
	// migration00094_test.go.
	opts = testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00094")
	db, err = Open(ctx, opts)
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 91 AND is_applied = 1`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                  0,
		// The existing sources keep their rows, without an interface.
		`SELECT count(*) FROM live_sources WHERE listen_interface IS NULL`: 2,
		// One owner column only (A-2); the EPG owner is stage 2 (rule 11).
		`SELECT count(*) FROM pragma_table_info('live_net_targets') WHERE name = 'epg_source_id'`:      0,
		`SELECT "notnull" FROM pragma_table_info('live_net_targets') WHERE name = 'source_id'`:         1,
		`SELECT "notnull" FROM pragma_table_info('live_net_targets') WHERE name = 'proto'`:             1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_net_targets_source'`: 1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_net_targets_confirmed_by'
			AND sql LIKE '%WHERE confirmed_by IS NOT NULL'`: 1,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	insert := `INSERT INTO live_net_targets (source_id, proto, family, address, prefix_len, port_from, port_to, hostname,
		confirmed_by, confirmed_at, wide_confirmed_at) VALUES `
	for _, q := range []string{
		// The default: one address, one port, one confirmation (AK-L-352 (a)).
		insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		insert + `(1, 'udp', 4, '10.0.0.5', 32, 5000, 5000, 'tuner.example.invalid', 2, 10, NULL)`,
		insert + `(1, 'tcp', 6, 'fd00::20', 128, 9981, 9981, NULL, 1, 10, NULL)`,
		// A short IPv6 address (review of stage H, C5).
		insert + `(1, 'tcp', 6, 'fd::5', 128, 9981, 9981, NULL, 1, 10, NULL)`,
		// A /28 and 16 ports only with the second confirmation (AK-L-352 (b)).
		insert + `(1, 'tcp', 4, '192.168.1.16', 28, 9981, 9981, NULL, 1, 10, 11)`,
		insert + `(1, 'udp', 4, '192.168.1.21', 32, 5000, 5015, NULL, 1, 10, 11)`,
		insert + `(1, 'tcp', 6, 'fd00::10', 124, 9981, 9981, NULL, 1, 10, 11)`,
		insert + `(1, 'udp', 4, '239.0.0.0', 28, 5000, 5015, NULL, 1, 10, 11)`,
		insert + `(2, 'tcp', 4, '192.168.1.30', 32, 80, 80, NULL, NULL, 10, NULL)`,
		// One address and port over both protocols are two rows (S4 of the security review).
		insert + `(2, 'udp', 4, '192.168.1.30', 32, 5004, 5004, NULL, NULL, 10, NULL)`,
		insert + `(2, 'tcp', 4, '192.168.1.30', 32, 5004, 5004, NULL, NULL, 10, NULL)`,
		`UPDATE live_sources SET listen_interface = 'eth0' WHERE id = 1`,
		`UPDATE live_sources SET listen_interface = '` + strings.Repeat("i", 64) + `' WHERE id = 2`,
	} {
		mustExec(t, w, q)
	}

	for what, q := range map[string]string{
		// AK-L-352 (c): too wide.
		"a /24":                        insert + `(1, 'tcp', 4, '192.168.1.0', 24, 9981, 9981, NULL, 1, 10, 11)`,
		"a /27":                        insert + `(1, 'tcp', 4, '192.168.1.0', 27, 9981, 9981, NULL, 1, 10, 11)`,
		"a /64":                        insert + `(1, 'tcp', 6, 'fd00::', 64, 9981, 9981, NULL, 1, 10, 11)`,
		"a /123":                       insert + `(1, 'tcp', 6, 'fd00::', 123, 9981, 9981, NULL, 1, 10, 11)`,
		"17 ports":                     insert + `(1, 'tcp', 4, '192.168.1.20', 32, 5000, 5016, NULL, 1, 10, 11)`,
		"20 ports":                     insert + `(1, 'tcp', 4, '192.168.1.20', 32, 5000, 5019, NULL, 1, 10, 11)`,
		"an IPv4 prefix above 32":      insert + `(1, 'tcp', 4, '192.168.1.20', 33, 9981, 9981, NULL, 1, 10, NULL)`,
		"an IPv6 prefix above 128":     insert + `(1, 'tcp', 6, 'fd00::20', 129, 9981, 9981, NULL, 1, 10, NULL)`,
		"a network without the second": insert + `(1, 'tcp', 4, '192.168.1.16', 28, 9981, 9981, NULL, 1, 10, NULL)`,
		"a range without the second":   insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9982, NULL, 1, 10, NULL)`,
		"the second for one address":   insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, 11)`,
		"an unknown family":            insert + `(1, 'tcp', 5, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"an IPv6 address as family 4":  insert + `(1, 'tcp', 4, 'fd00::20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"an IPv4 address as family 6":  insert + `(1, 'tcp', 6, '192.168.1.20', 128, 9981, 9981, NULL, 1, 10, NULL)`,
		"a too short address":          insert + `(1, 'tcp', 4, '1', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"a too long address":           insert + `(1, 'tcp', 6, '` + strings.Repeat("f", 37) + `::1', 128, 9981, 9981, NULL, 1, 10, NULL)`,
		"port 0":                       insert + `(1, 'tcp', 4, '192.168.1.20', 32, 0, 0, NULL, 1, 10, NULL)`,
		"a port above 65535":           insert + `(1, 'tcp', 4, '192.168.1.20', 32, 65536, 65536, NULL, 1, 10, NULL)`,
		"a range backwards":            insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9982, 9981, NULL, 1, 10, 11)`,
		"an empty hostname":            insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, '', 1, 10, NULL)`,
		"a too long hostname":          insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, '` + strings.Repeat("h", 254) + `', 1, 10, NULL)`,
		"no confirmation time":         insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, NULL, NULL)`,
		"no source":                    insert + `(NULL, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"an unknown source":            insert + `(9, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"an unknown account":           insert + `(1, 'tcp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 9, 10, NULL)`,
		"a port as text":               insert + `(1, 'tcp', 4, '192.168.1.20', 32, '9981a', 9981, NULL, 1, 10, NULL)`,
		"no protocol":                  `INSERT INTO live_net_targets (source_id, family, address, prefix_len, port_from, port_to, confirmed_at) VALUES (1, 4, '192.168.1.20', 32, 9981, 9981, 10)`,
		"an unknown protocol":          insert + `(1, 'rtp', 4, '192.168.1.20', 32, 9981, 9981, NULL, 1, 10, NULL)`,
		"a protocol in capitals":       insert + `(1, 'UDP', 4, '192.168.1.20', 32, 5000, 5000, NULL, 1, 10, NULL)`,
		"a udp port below 1024":        insert + `(1, 'udp', 4, '192.168.1.20', 32, 1023, 1023, NULL, 1, 10, NULL)`,
		"an empty interface":           `UPDATE live_sources SET listen_interface = '' WHERE id = 1`,
		"a too long interface":         `UPDATE live_sources SET listen_interface = '` + strings.Repeat("i", 65) + `' WHERE id = 1`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// Deleting the confirming account keeps the target; deleting the source takes its targets.
	mustExec(t, w, `DELETE FROM accounts WHERE id = 2`)
	mustExec(t, w, `DELETE FROM live_sources WHERE id = 2`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_net_targets WHERE address = '10.0.0.5' AND confirmed_by IS NULL`: 1,
		`SELECT count(*) FROM live_net_targets WHERE source_id = 1`:                                 8,
		`SELECT count(*) FROM live_net_targets WHERE source_id = 2`:                                 0,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                             0,
	} {
		if got := count(query); got != want {
			t.Errorf("after deleting: %s = %d, want %d", query, got, want)
		}
	}
}
