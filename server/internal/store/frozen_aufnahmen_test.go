package store

import "testing"

// aufnahmen-2.sql (concept 32 package 2, migration 00109): fernsehen-13.sql migrated to 00109 with the
// storage of the recordings: the folder key of the owner's account, an own quota of the guest's
// account and the three settings recording.root, recording.store and recording.quota_default_gb.
// After the later migrations every value is still there and the live TV rows of the state before.
func frozenAufnahmen2CoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00109 recorded as applied":      `SELECT count(*) FROM goose_db_version WHERE version_id = 109 AND is_applied = 1`,
		"the folder key of the owner's account":    `SELECT count(*) FROM accounts WHERE id = 1 AND recording_key = '0123456789ABCDEFGHJKMNPQRS'`,
		"no key and an own quota of the guest":     `SELECT count(*) FROM accounts WHERE id = 2 AND recording_key IS NULL AND recording_quota_gb = 120`,
		"the default quota of the owner's account": `SELECT count(*) FROM accounts WHERE id = 1 AND recording_quota_gb IS NULL`,
		"the recording folder as root and path":    `SELECT count(*) FROM settings WHERE key = 'recording.root' AND json_extract(value, '$.root') = '/recordings' AND json_extract(value, '$.rel') = 'tv'`,
		"the store id of the folder":               `SELECT count(*) FROM settings WHERE key = 'recording.store' AND length(value) = 26`,
		"the default quota of 80 GB":               `SELECT count(*) FROM settings WHERE key = 'recording.quota_default_gb' AND value = '80'`,
		"the live TV channels of fernsehen-13.sql": `SELECT count(*) = 15 FROM live_channels`,
		"foreign keys of the frozen state hold":    `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-2 state has no %s", what)
		}
	}
}

// aufnahmen-3a.sql (concept 32 package 3a, migration 00110): aufnahmen-2.sql with a programme stored
// before 00110 (it keeps every value and has no episode data), migrated to 00110, then two programmes with
// the episode data of the reader: one with season, episode, both ids, categories and year, one with only
// a series id and a category. After the later migrations all three are still there as they were.
func frozenAufnahmen3aCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00110 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 110 AND is_applied = 1`,
		"the programme stored before 00110": `SELECT count(*) FROM live_programmes WHERE source_id = 3 AND epg_channel_id = 'nachrichten24.example'
			AND start_ms = 1797681600000 AND stop_ms = 1797683400000 AND title = 'Nachrichten am Mittag' AND subtitle IS NULL
			AND description = 'Die Meldungen des Tages.' AND season IS NULL AND episode IS NULL AND episode_id IS NULL
			AND series_id IS NULL AND categories IS NULL AND year IS NULL`,
		"a programme with every episode datum": `SELECT count(*) FROM live_programmes WHERE source_id = 3 AND start_ms = 1797683400000
			AND title = 'Die Reporter' AND subtitle = 'Spur im Schnee' AND season = 2 AND episode = 5
			AND episode_id = 'EP01234567.0012' AND series_id = 'EP01234567' AND categories = '["Dokumentation","Serie"]' AND year = 2024`,
		"a programme with only a series id": `SELECT count(*) FROM live_programmes WHERE source_id = 3 AND epg_channel_id = 'sport1.example'
			AND series_id = 'SP07654321' AND episode_id IS NULL AND season IS NULL AND episode IS NULL AND categories = '["Sport"]'`,
		"the folder key of aufnahmen-2.sql":     `SELECT count(*) FROM accounts WHERE id = 1 AND recording_key = '0123456789ABCDEFGHJKMNPQRS'`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-3a state has no %s", what)
		}
	}
}
