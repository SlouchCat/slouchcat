package store

import "testing"

// The frozen state after live TV stage 3 (concept 28, migrations 00096 and 00097;
// testdata/db/livetv-empfang.sql) is livetv-programm.sql migrated to 00097 with invented rows of the
// reception: two schedules («Fiktiv-Abends» in Europe/Zurich with a window over midnight at the
// weekend, «Fiktiv-Nacht» in UTC to 24:00), a channel of each strategy (permanent, scheduled on
// «Fiktiv-Abends», automatic, on demand as an exception), the switch «Vorladen» of a source on, the
// settings away from the shipped values (default scheduled on «Fiktiv-Nacht», preload globally off,
// 2 per direction, 6 at most, «automatisch» 5 without favourites, checks every 6 h, since 00097 no
// longer the shipped 24 h, and of the other channels), the log of every stage 3 kind that a run
// writes (deferred, resume_failed, resumed, quarantine, source_switched as fallback and return with
// the host only, frozen, no_audio, still_picture, check_ok, check_failed), the last check of three
// channels, one for each reason, and the three reports of the reception as deliveries of the event
// errors (outage, deferred, after the start).
// Stamp 1 December 2026, 06:00 UTC. TestFrozenStatesMigrate replays and migrates it like every
// state and runs this check on that database (regression AK-L-279).
func init() {
	frozenCoverage["livetv-empfang.sql"] = frozenLiveTVEmpfangCoversTheStage
}

func frozenLiveTVEmpfangCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00096 recorded as applied":  `SELECT count(*) FROM goose_db_version WHERE version_id = 96 AND is_applied = 1`,
		"migration 00097 recorded as applied":  `SELECT count(*) FROM goose_db_version WHERE version_id = 97 AND is_applied = 1`,
		"a last check for every reason":        `SELECT count(DISTINCT reason) = 3 FROM live_channel_checks`,
		"two schedules":                        `SELECT count(*) = 2 FROM live_reception_schedules`,
		"a window over midnight":               `SELECT count(*) FROM live_reception_windows WHERE end_minute < start_minute`,
		"a window to 24:00":                    `SELECT count(*) FROM live_reception_windows WHERE end_minute = 1440`,
		"a channel of every strategy":          `SELECT count(DISTINCT strategy) = 4 FROM live_channels WHERE strategy IS NOT NULL`,
		"a scheduled channel on its schedule":  `SELECT count(*) FROM live_channels c JOIN live_reception_schedules s ON s.id = c.schedule_id WHERE c.strategy = 'scheduled'`,
		"a source with the switch Vorladen on": `SELECT count(*) = 1 FROM live_sources WHERE preload_enabled = 1`,
		"the default on a schedule":            `SELECT count(*) FROM live_config WHERE default_strategy = 'scheduled' AND default_schedule_id = 2`,
		"the reception settings away from the shipped values": `SELECT count(*) FROM live_config WHERE preload_global = 0 AND preload_per_direction = 2 AND preload_max = 6
			AND automatic_keep = 5 AND automatic_favorites = 0 AND idle_check_hours = 6 AND idle_check_others = 1`,
		"the log of the stage 3 kinds": `SELECT count(DISTINCT kind) = 10 FROM live_stream_events WHERE kind IN ('deferred', 'resume_failed', 'resumed',
			'quarantine', 'source_switched', 'frozen', 'no_audio', 'still_picture', 'check_ok', 'check_failed')`,
		"switches with the host only":           `SELECT count(*) = 2 FROM live_stream_events WHERE kind = 'source_switched' AND json_extract(detail, '$.host') NOT GLOB '*/*'`,
		"the reports of the reception":          `SELECT count(*) = 3 FROM deliveries WHERE event = 'errors' AND source GLOB 'live:*'`,
		"the stage 2 rows stay":                 `SELECT count(*) = 4 FROM live_reminders`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-empfang state has no %s", what)
		}
	}
}
