package store

import "testing"

// The frozen state after live TV stage 5 (concept 28, migration 00099;
// testdata/db/livetv-aufnahmen.sql) is livetv-timeshift.sql migrated to 00099 with invented rows of
// the private recordings: the switch «Aufnahmen» as the migration sets it plus a profile without it,
// the quota of the account and of an invitation, the recording settings away from the shipped
// values, the location «Aufnahmen» in use with a limit and an earlier one read_only, a finished
// single recording with parts at both locations, a gap, tracks outside the TS and progress, an
// instant recording that ran when the server stopped (open part), an appointment of the child
// (owner with an age limit, a warning), a manual one cancelled by a merge, a failed one, one in
// deletion, and the bell entries done, deleted by the primary profile and PIN replaced. Stamp 3
// December 2026, 06:00 UTC. TestFrozenStatesMigrate replays and migrates it like every state and
// runs this check on that database (regression AK-L-279).
func init() {
	frozenCoverage["livetv-aufnahmen.sql"] = frozenLiveTVAufnahmenCoversTheStage
}

func frozenLiveTVAufnahmenCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00099 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 99 AND is_applied = 1`,
		"the administrator with Aufnahmen":    `SELECT count(*) FROM accounts WHERE role = 'admin' AND can_live_record = 1`,
		"a profile with Live-TV but without Aufnahmen": `SELECT count(*) FROM profiles WHERE can_live_tv = 1 AND can_live_record = 0
			AND account_id = 1`,
		"the quota of an account and of an invitation": `SELECT (SELECT count(*) FROM accounts WHERE live_quota_bytes > 0) *
			(SELECT count(*) FROM invitations WHERE live_quota_bytes > 0 AND can_live_record = 1)`,
		"the recording settings away from the shipped values": `SELECT count(*) FROM live_config WHERE dvr_pre_minutes = 3
			AND dvr_post_minutes = 15 AND dvr_retention_suggestion = 30 AND dvr_max_concurrent = 4 AND default_quota_bytes = 50000000000`,
		"the location Aufnahmen in use with a limit": `SELECT count(*) = 1 FROM live_storage WHERE role = 'recordings' AND status = 'active'
			AND cap_bytes > 0`,
		"an earlier location Aufnahmen read only": `SELECT count(*) = 1 FROM live_storage WHERE role = 'recordings' AND status = 'read_only'`,
		"a recording with parts at both locations": `SELECT count(DISTINCT storage_id) = 2 FROM live_recording_parts
			WHERE recording_id = '01KBFRZ0REC000000000000001'`,
		"a gap": `SELECT count(*) FROM live_recording_gaps`,
		"tracks outside the TS at a part": `SELECT count(*) FROM live_recording_parts
			WHERE json_extract(params, '$.outOfStream[0].kind') = 'subtitles'`,
		"progress of the owner":                         `SELECT count(*) FROM live_recordings WHERE position_ms > 0 AND keep = 1`,
		"a recording that ran at the stop":              `SELECT count(*) FROM live_recordings r JOIN live_recording_parts p ON p.recording_id = r.id WHERE r.state = 'recording' AND p.state = 'open'`,
		"an appointment of a profile with an age limit": `SELECT count(*) FROM live_recordings WHERE state = 'scheduled' AND owner_age_limited = 1 AND conflicts > 0`,
		"an appointment cancelled by a merge":           `SELECT count(*) FROM live_recordings WHERE cancel_reason = 'merged'`,
		"a failed recording":                            `SELECT count(*) FROM live_recordings WHERE state = 'failed' AND fail_reason = 'storage_missing'`,
		"a recording in deletion without owner":         `SELECT count(*) FROM live_recordings WHERE state = 'deleting' AND profile_id IS NULL`,
		"the bell of the recordings": `SELECT count(DISTINCT kind) = 3 FROM notifications WHERE kind IN ('live_recording_done',
			'live_recording_deleted', 'profile_pin_changed')`,
		"the stage 4 rows stay":                 `SELECT count(*) = 1 FROM live_storage WHERE role = 'timeshift'`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-aufnahmen state has no %s", what)
		}
	}
}
