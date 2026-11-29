package store

import "testing"

// The frozen state after live TV stage H (concept 28, migration 00091;
// testdata/db/livetv-heimnetz.sql) is livetv.sql migrated to 00091 with invented rows of the home
// network: listening interfaces of two sources, five fixed targets (one address with a hostname,
// a /28 network with a port range and a multicast /28 group with the second confirmation, an IPv6
// /124 whose administrator is gone, the allowed sender of a unicast RTP source; the group and the
// sender over udp, the others over tcp, S4 of the security review), source entries
// over UDP and RTP in the states ok, local_not_allowed and unknown, and the log with confirmed and
// revoked targets (port range, hostname, administrator) and the UDP counters of an ended receive.
// Every host lies below .invalid or in the private and organisation-local ranges of the tests of
// 17 (192.168.1.0/24, fd00::/8, 239.255.0.0/16). TestFrozenStatesMigrate replays and migrates it
// like every state and runs this check on that database.
func init() {
	frozenCoverage["livetv-heimnetz.sql"] = frozenLiveTVHeimnetzCoversTheStage
}

func frozenLiveTVHeimnetzCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00091 recorded as applied":      `SELECT count(*) FROM goose_db_version WHERE version_id = 91 AND is_applied = 1`,
		"listening interfaces of sources":          `SELECT count(*) = 2 FROM live_sources WHERE listen_interface IS NOT NULL`,
		"a raised rule revision with targets":      `SELECT count(*) FROM live_sources s WHERE rules_rev > 1 AND EXISTS (SELECT 1 FROM live_net_targets WHERE source_id = s.id)`,
		"one address with a hostname":              `SELECT count(*) FROM live_net_targets WHERE prefix_len = 32 AND hostname IS NOT NULL AND wide_confirmed_at IS NULL`,
		"a network with a port range, confirmed":   `SELECT count(*) FROM live_net_targets WHERE family = 4 AND prefix_len = 28 AND port_to > port_from AND wide_confirmed_at IS NOT NULL`,
		"a multicast group network":                `SELECT count(*) FROM live_net_targets WHERE address LIKE '239.%' AND prefix_len < 32`,
		"targets over tcp and udp":                 `SELECT count(DISTINCT proto) = 2 FROM live_net_targets`,
		"the groups only over udp":                 `SELECT count(*) = 0 FROM live_net_targets WHERE address LIKE '239.%' AND proto <> 'udp'`,
		"an IPv6 network":                          `SELECT count(*) FROM live_net_targets WHERE family = 6 AND prefix_len = 124`,
		"a target whose administrator is gone":     `SELECT count(*) FROM live_net_targets WHERE confirmed_by IS NULL`,
		"targets of two sources":                   `SELECT count(DISTINCT source_id) = 2 FROM live_net_targets`,
		"entries over UDP and RTP":                 `SELECT count(DISTINCT scheme) = 2 FROM live_channel_streams WHERE scheme IN ('udp', 'rtp')`,
		"UDP and RTP entries in three states":      `SELECT count(DISTINCT state) = 3 FROM live_channel_streams WHERE scheme IN ('udp', 'rtp')`,
		"confirmed and revoked targets in the log": `SELECT count(DISTINCT kind) = 2 FROM live_stream_events WHERE kind IN ('net_target_confirmed', 'net_target_revoked')`,
		"a port range and a hostname in the log":   `SELECT (SELECT count(*) FROM live_stream_events WHERE json_extract(detail, '$.port_to') = 9982) * (SELECT count(*) FROM live_stream_events WHERE json_extract(detail, '$.hostname') IS NOT NULL)`,
		"UDP counters of an ended receive":         `SELECT count(*) FROM live_stream_events WHERE kind = 'ingest_ended' AND json_extract(detail, '$.udp.buffer') > 0`,
		"secrets only as the placeholder v0:":      `SELECT count(*) = 0 FROM live_channel_streams WHERE url_enc <> 'v0:'`,
		"the stage 1a rows stay":                   `SELECT count(*) = 3 FROM live_sources`,
		"foreign keys of the frozen state hold":    `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
		"targets reference only live sources":      `SELECT count(*) = 0 FROM live_net_targets WHERE source_id NOT IN (SELECT id FROM live_sources)`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-heimnetz state has no %s", what)
		}
	}
}
