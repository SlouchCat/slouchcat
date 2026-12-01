package store

import "testing"

// The frozen state after live TV stage 6 (concept 28, migration of the rules;
// testdata/db/livetv-serien.sql) is livetv-aufnahmen.sql migrated to the rules with invented rows of
// the series and recurring recordings: a series on one channel with «Behalte die letzten N», a series
// on all channels with every filter and a period, a recurring rule with N, the resting rule of the
// child, a rule whose channel is gone, the memory with every system, and the appointments and
// recordings of the rules (planned, recorded, skipped, failed with the key given back, kept from an
// ended rule, resting). Stamp 4 December 2026, 06:00 UTC. TestFreezeLiveTVSerien (build tag freeze)
// writes it; when the migration of the rules gets another number it is written again. The checks
// below name no migration number. TestFrozenStatesMigrate replays and migrates it like every state and
// runs this check on that database (regression AK-L-279).
func init() {
	frozenCoverage["livetv-serien.sql"] = frozenLiveTVSerienCoversTheStage
}

func frozenLiveTVSerienCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"a series on one channel with N": `SELECT count(*) FROM live_recording_rules WHERE kind = 'series' AND channel_id = 1
			AND all_channels = 0 AND keep_last = 5 AND state = 'active'`,
		"a series on all channels with every filter": `SELECT count(*) FROM live_recording_rules WHERE kind = 'series'
			AND all_channels = 1 AND channel_id IS NULL AND weekdays = 31 AND window_from_minute > window_to_minute
			AND first_run_only = 1 AND match_onscreen = 1 AND match_subtitle = 1 AND retention_days = 30`,
		"a recurring rule with N": `SELECT count(*) FROM live_recording_rules WHERE kind = 'recurring' AND start_minute = 1170
			AND duration_minutes = 25 AND keep_last = 2 AND tz = 'Europe/Zurich'`,
		"the resting rule of the child":            `SELECT count(*) FROM live_recording_rules WHERE state = 'suspended' AND profile_id = 3`,
		"a rule whose channel is gone":             `SELECT count(*) FROM live_recording_rules WHERE state = 'channel_gone'`,
		"the memory with every system":             `SELECT count(DISTINCT system) = 4 FROM live_rule_episodes`,
		"an appointment with an id key":            `SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND state = 'scheduled' AND rule_key LIKE 'ext:%'`,
		"a recording of a series":                  `SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND state = 'completed' AND rule_key LIKE 'ns:%' AND rule_id IS NOT NULL`,
		"a recurring appointment and one recorded": `SELECT count(DISTINCT state) = 2 FROM live_recordings WHERE rule_key LIKE 'd:%' AND rule_id = '01KBFRZ0RUL000000000000003'`,
		"a skipped appointment":                    `SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND cancel_reason = 'skipped'`,
		"a failed one with its key given back": `SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND state = 'failed'
			AND rule_key = 'r:' || id`,
		"a recording of an ended rule": `SELECT count(*) FROM live_recordings WHERE kind = 'rule' AND rule_id IS NULL AND rule_key IS NOT NULL`,
		"a resting appointment of a profile with an age limit": `SELECT count(*) FROM live_recordings WHERE kind = 'rule'
			AND state = 'suspended' AND owner_age_limited = 1`,
		"the stage 5 rows stay":                 `SELECT count(*) = 6 FROM live_recordings WHERE kind <> 'rule'`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-serien state has no %s", what)
		}
	}
}
