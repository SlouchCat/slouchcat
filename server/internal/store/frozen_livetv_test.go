package store

import "testing"

// The frozen state after live TV stage 1a (concept 28, migrations 00087 to 00090;
// testdata/db/livetv.sql) is android.sql migrated to 00090 with invented rows of live TV: the
// settings, three sources (an M3U address with credentials, a header and an origin of the
// administrator, a single stream in «Zugang prüfen», a disabled Xtream panel whose last import
// failed and whose host differs), three import runs with entries, channels enabled, disabled,
// missing and deleted (a tombstone), a channel with an own logo address, locks and categories,
// source entries in the states ok, failing, local_not_allowed, unknown and drm with stored
// parameters, favourites and channels watched last, two ended live sessions with tunes, watch
// time per quarter hour and the diagnosis log; the right «Live-TV» on accounts, profiles and an
// invitation and the entry livetv of «Meine Medien». Every secret carries the placeholder v0: of
// a backup without secrets (RD-08) and every host lies below .invalid. TestFrozenStatesMigrate
// replays and migrates it like every state and runs this check on that database.
func init() {
	frozenCoverage["livetv.sql"] = frozenLiveTVCoversTheStage
}

func frozenLiveTVCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00090 recorded as applied":      `SELECT count(*) FROM goose_db_version WHERE version_id = 90 AND is_applied = 1`,
		"changed settings of live TV":              `SELECT count(*) FROM live_config WHERE id = 1 AND max_ingests = 6 AND transcode_share_pct = 40`,
		"sources of three kinds":                   `SELECT count(DISTINCT kind) = 3 FROM live_sources`,
		"secrets only as the placeholder v0:":      `SELECT count(*) = 0 FROM live_sources WHERE url_enc <> 'v0:' OR username_enc <> 'v0:' OR password_enc <> 'v0:'`,
		"a source in «Zugang prüfen»":              `SELECT count(*) FROM live_sources WHERE access_state = 'check' AND access_retry_at IS NOT NULL`,
		"a failed import with its code":            `SELECT count(*) FROM live_sources WHERE import_state = 'failed' AND import_error = 'auth_rejected'`,
		"a source whose host differs":              `SELECT count(*) FROM live_sources WHERE host_mismatch = 1`,
		"a header and an origin of the admin":      `SELECT (SELECT count(*) FROM live_source_headers) * (SELECT count(*) FROM live_source_origins WHERE added_by = 'admin')`,
		"import runs with entries":                 `SELECT count(DISTINCT kind) = 3 FROM live_source_import_items`,
		"channels enabled, disabled and missing":   `SELECT count(*) FROM live_channels WHERE enabled = 0 AND deleted_at IS NULL AND (SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL) = 1`,
		"a tombstone of a deleted channel":         `SELECT count(*) FROM live_channels WHERE deleted_at IS NOT NULL AND number IS NULL`,
		"a channel with an own logo address":       `SELECT count(*) FROM live_channels WHERE logo_mode = 'url' AND logo_url_enc = 'v0:'`,
		"locks and categories":                     `SELECT (SELECT count(*) FROM live_channel_locks) * (SELECT count(*) FROM live_channel_categories)`,
		"entries in five states":                   `SELECT count(DISTINCT state) = 5 FROM live_channel_streams`,
		"stored parameters of an entry":            `SELECT count(*) FROM live_channel_streams WHERE json_extract(params, '$.bitrateKbps') = 4200`,
		"the visible channels":                     `SELECT count(*) = 3 FROM live_visible_channels`,
		"favourites and channels watched last":     `SELECT (SELECT count(*) FROM live_favorites) * (SELECT count(*) FROM live_recent_channels)`,
		"ended live sessions with tunes":           `SELECT count(*) FROM live_sessions s WHERE ended_by IS NOT NULL AND (SELECT count(*) FROM live_session_tunes WHERE session_id = s.id) > 0`,
		"watch time of live TV":                    `SELECT count(*) FROM live_watch_time`,
		"the diagnosis log":                        `SELECT count(DISTINCT kind) = 4 FROM live_stream_events`,
		"the right on accounts, profiles, invites": `SELECT (SELECT count(*) FROM accounts WHERE can_live_tv = 1) * (SELECT count(*) FROM profiles WHERE can_live_tv = 1) * (SELECT count(*) FROM invitations WHERE can_live_tv = 1)`,
		"the entry livetv of «Meine Medien»":       `SELECT count(*) FROM my_media WHERE key = 'livetv'`,
		"foreign keys of the frozen state hold":    `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
		"the live tables reference only live rows": `SELECT count(*) = 0 FROM live_channel_streams WHERE source_id NOT IN (SELECT id FROM live_sources)`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv state has no %s", what)
		}
	}
}
