package store

import "testing"

// The frozen state after live TV stage 2 (concept 28, migrations 00093 to 00095;
// testdata/db/livetv-programm.sql) is livetv-gruppen.sql migrated to 00095 with invented rows of
// the programme guide in slouchcat.db (epg.db is never frozen: it is rebuilt, ADR 0049): three EPG
// sources (url with the placeholder v0: and a fixed target in the home network, file held back,
// xtream of the disabled panel failed), five runs, the four kinds of mapping (by tvg-id, by hand
// with a shift, by Xtream id from the list and orphaned, «bewusst ohne»), the guide settings
// (3 days, 48 hours, no images), the offer of a list (epg_offer_site), four reminders (planned,
// sent, dropped, moved), the three inbox kinds of stage 2 with their live block, deliveries of
// the event live_reminder (one with pushed_to), the switch live_notify_titles of a profile and a
// push channel with the event live_reminder. Stamp 30 November 2026, 18:00 UTC.
// TestFrozenStatesMigrate replays and migrates it like every state and runs this check on that
// database.
func init() {
	frozenCoverage["livetv-programm.sql"] = frozenLiveTVProgrammCoversTheStage
}

func frozenLiveTVProgrammCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migrations 00093 to 00095 recorded as applied": `SELECT count(*) = 3 FROM goose_db_version WHERE version_id IN (93, 94, 95) AND is_applied = 1`,
		"an EPG source of each kind":                    `SELECT count(DISTINCT kind) = 3 FROM live_epg_sources`,
		"the address of a url source as placeholder":    `SELECT count(*) FROM live_epg_sources WHERE kind = 'url' AND url_enc = 'v0:' AND site IS NOT NULL`,
		"a held and a failed EPG source":                `SELECT count(DISTINCT state) = 3 FROM live_epg_sources WHERE state IN ('ok', 'held', 'failed')`,
		"an xtream EPG source of a live source":         `SELECT count(*) FROM live_epg_sources e JOIN live_sources s ON s.id = e.input_source_id WHERE e.kind = 'xtream'`,
		"runs of every outcome but running":             `SELECT count(DISTINCT outcome) = 4 FROM live_epg_imports`,
		"a mapping of every mode":                       `SELECT count(DISTINCT mode) = 3 FROM live_channel_epg`,
		"a mapping by hand with a shift":                `SELECT count(*) FROM live_channel_epg WHERE mode = 'manual' AND shift_origin = 'admin' AND shift_minutes <> 0`,
		"a shift of the list":                           `SELECT count(*) FROM live_channel_epg WHERE shift_origin = 'list'`,
		"an orphaned mapping":                           `SELECT count(*) FROM live_channel_epg WHERE orphaned_since IS NOT NULL`,
		"a fixed target of an EPG source":               `SELECT count(*) FROM live_net_targets WHERE epg_source_id IS NOT NULL AND source_id IS NULL AND proto = 'tcp'`,
		"the targets of the live sources stay":          `SELECT count(*) = 5 FROM live_net_targets WHERE source_id IS NOT NULL`,
		"the guide settings":                            `SELECT count(*) FROM live_config WHERE epg_days = 3 AND epg_lookback_hours = 48 AND epg_images = 0`,
		"the offer of a list":                           `SELECT count(*) FROM live_sources WHERE epg_offer_site IS NOT NULL`,
		"reminders planned, sent and dropped":           `SELECT count(DISTINCT state) = 3 FROM live_reminders`,
		"a reminder that followed a moved programme":    `SELECT count(*) FROM live_reminders WHERE prog_match_state = 'moved_auto'`,
		"the inbox kinds of stage 2 with a live block":  `SELECT count(DISTINCT kind) = 3 FROM notifications WHERE kind GLOB 'live_*' AND live_ref IS NOT NULL AND json_valid(live_detail)`,
		"deliveries of live_reminder":                   `SELECT count(*) = 2 FROM deliveries WHERE event = 'live_reminder'`,
		"a delivery with pushed_to":                     `SELECT count(*) FROM deliveries WHERE event = 'live_reminder' AND pushed_to IS NOT NULL`,
		"a profile with titles in messages":             `SELECT count(*) FROM profiles WHERE live_notify_titles = 1`,
		"a push channel with live_reminder":             `SELECT count(*) FROM account_channels c, json_each(c.events) e WHERE c.channel = 'push' AND e.value = 'live_reminder'`,
		"foreign keys of the frozen state hold":         `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-programm state has no %s", what)
		}
	}
}
