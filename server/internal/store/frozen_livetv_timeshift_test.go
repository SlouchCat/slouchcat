package store

import "testing"

// The frozen state after live TV stage 4 (concept 28, migration 00098;
// testdata/db/livetv-timeshift.sql) is livetv-empfang.sql migrated to 00098 with invented rows of
// the personal timeshift: the switch «Timeshift» as the migration sets it (the administrator's
// account and its adult profiles on, the guest with the age limit 12 off), the profile «Original»
// with «Live-TV» but without «Timeshift», the redeemed invitation with it, the settings away from
// the shipped values (120 minutes, a cap of 30 GB), the location «Timeshift» below the cache with
// its marker, file system, device, reserve, factory cap and the health «low», and an earlier
// location left to clean up (live_storage_cleanup). Stamp 2 December 2026, 06:00 UTC.
// TestFrozenStatesMigrate replays and migrates it like every state and runs this check on that
// database (regression AK-L-279).
func init() {
	frozenCoverage["livetv-timeshift.sql"] = frozenLiveTVTimeshiftCoversTheStage
}

func frozenLiveTVTimeshiftCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00098 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 98 AND is_applied = 1`,
		"the administrator with Timeshift":    `SELECT count(*) FROM accounts WHERE role = 'admin' AND can_live_timeshift = 1`,
		"the guest with the age limit 12 without it": `SELECT count(*) FROM accounts WHERE role = 'user' AND max_rating = 12
			AND can_live_timeshift = 0`,
		"a profile with Live-TV but without Timeshift": `SELECT count(*) FROM profiles WHERE can_live_tv = 1 AND can_live_timeshift = 0`,
		"a profile with both":                          `SELECT count(*) FROM profiles WHERE can_live_tv = 1 AND can_live_timeshift = 1`,
		"an invitation with Timeshift":                 `SELECT count(*) FROM invitations WHERE can_live_timeshift = 1`,
		"the timeshift settings away from the shipped values": `SELECT count(*) FROM live_config WHERE timeshift_max_minutes = 120
			AND timeshift_cap_bytes = 30000000000`,
		"the location Timeshift in use": `SELECT count(*) = 1 FROM live_storage WHERE role = 'timeshift' AND status = 'active'
			AND length(marker_id) = 26 AND cap_bytes > 0 AND reserve_pct = 5 AND health = 'low'`,
		"an earlier location left to clean up":  `SELECT count(*) = 1 FROM live_storage_cleanup`,
		"the stage 3 rows stay":                 `SELECT count(*) = 2 FROM live_reception_schedules`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-timeshift state has no %s", what)
		}
	}
}
