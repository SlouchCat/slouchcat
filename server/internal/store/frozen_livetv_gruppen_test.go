package store

import "testing"

// The frozen state after live TV stage 1b (concept 28, migration 00092;
// testdata/db/livetv-gruppen.sql) is livetv-heimnetz.sql migrated to 00092 with invented rows of
// the channel management: the groups of the carry-over (one renamed by hand, name locked), an own
// visible group with three channels by hand and an own hidden one, a channel whose groups are
// locked, a tombstone of a merge (merged_into), a pair marked «Kein Duplikat», an own logo (logo
// mode upload with the lock logo), the refresh on a schedule of two sources (one with a minute of
// the day), and three runs of the held list: one held for renamed channels, the apply_held run
// that took it over, and the newest held for missing streams, with its source held. Stamp 30
// November 2026, 12:00 UTC. TestFrozenStatesMigrate replays and migrates it like every state and
// runs this check on that database.
func init() {
	frozenCoverage["livetv-gruppen.sql"] = frozenLiveTVGruppenCoversTheStage
}

func frozenLiveTVGruppenCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00092 recorded as applied":         `SELECT count(*) FROM goose_db_version WHERE version_id = 92 AND is_applied = 1`,
		"groups of the carry-over from a source":      `SELECT count(*) = 2 FROM live_groups WHERE source_id IS NOT NULL`,
		"a group of a source renamed by hand":         `SELECT count(*) FROM live_groups WHERE source_id IS NOT NULL AND name_locked = 1 AND name <> source_key`,
		"an own visible group with channels":          `SELECT count(*) FROM live_groups g WHERE source_id IS NULL AND visible = 1 AND (SELECT count(*) FROM live_group_channels WHERE group_id = g.id) = 3`,
		"an own hidden group":                         `SELECT count(*) FROM live_groups WHERE source_id IS NULL AND visible = 0`,
		"memberships from the source and by hand":     `SELECT count(DISTINCT origin) = 2 FROM live_group_channels`,
		"a channel in several groups":                 `SELECT count(*) FROM (SELECT channel_id FROM live_group_channels GROUP BY channel_id HAVING count(*) > 1)`,
		"a channel whose groups are locked":           `SELECT count(*) FROM live_channel_locks WHERE field = 'groups'`,
		"a tombstone of a merge":                      `SELECT count(*) FROM live_channels WHERE merged_into IS NOT NULL AND deleted_at IS NOT NULL`,
		"a tombstone in no group":                     `SELECT count(*) = 0 FROM live_group_channels gc JOIN live_channels c ON c.id = gc.channel_id WHERE c.deleted_at IS NOT NULL`,
		"a pair marked as no duplicate":               `SELECT count(*) FROM live_duplicate_dismissals WHERE channel_a < channel_b`,
		"an own logo with its lock":                   `SELECT count(*) FROM live_channels c JOIN live_channel_locks l ON l.channel_id = c.id AND l.field = 'logo' WHERE c.logo_mode = 'upload' AND c.logo_state = 'ok'`,
		"a refresh on a schedule at a minute":         `SELECT count(*) FROM live_sources WHERE refresh_minutes = 360 AND refresh_at_minute IS NOT NULL AND next_refresh_at IS NOT NULL`,
		"a refresh on a schedule of a disabled panel": `SELECT count(*) FROM live_sources WHERE kind = 'xtream' AND enabled = 0 AND refresh_minutes = 720`,
		"sources by hand only":                        `SELECT count(*) FROM live_sources WHERE refresh_minutes IS NULL`,
		"the guard against a shrunk list on":          `SELECT count(*) = 0 FROM live_sources WHERE guard_incomplete <> 1`,
		"held runs for missing and renamed":           `SELECT count(DISTINCT json_extract(counters, '$.held_kind')) = 2 FROM live_source_imports WHERE outcome = 'held'`,
		"a held list taken over":                      `SELECT count(*) FROM live_source_imports WHERE trigger = 'apply_held' AND outcome = 'ok'`,
		"a held source":                               `SELECT count(*) FROM live_sources WHERE import_state = 'held'`,
		"the stage H rows stay":                       `SELECT count(*) = 5 FROM live_net_targets`,
		"foreign keys of the frozen state hold":       `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen livetv-gruppen state has no %s", what)
		}
	}
}
