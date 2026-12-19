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

// aufnahmen-3b1.sql (concept 32 package 3b part 1, migration 00111): aufnahmen-3a.sql migrated to 00111
// with four recordings: a planned single recording of the owner with the copy of its programme, a
// completed one with what the writer measured and an age rating, a waiting instant recording of the
// guest without a programme on a channel «Nur im Heimnetz», and a failed one of the other mode whose
// profile and channel are gone. After the later migrations all four are still there as they were, and
// the view still hides what a profile may not see.
func frozenAufnahmen3b1CoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00111 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 111 AND is_applied = 1`,
		"the planned recording with its programme": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000001'
			AND account_id = 1 AND profile_id = 1 AND rule_id IS NULL AND kind = 'single' AND sandbox_origin = 0 AND channel_id = 10
			AND channel_name = 'Nachrichten' AND channel_number = 2 AND home_only = 0 AND programme_start = 1797683400000
			AND programme_end = 1797687000000 AND title = 'Die Reporter' AND subtitle = 'Spur im Schnee' AND season = 2 AND episode = 5
			AND episode_id = 'EP01234567.0012' AND series_id = 'EP01234567' AND categories = '["Dokumentation","Serie"]' AND year = 2024
			AND window_start = 1797683100000 AND window_end = 1797687300000 AND state = 'planned' AND reason IS NULL AND age_rating IS NULL`,
		"the completed recording with its file": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000002'
			AND state = 'completed' AND store_id = (SELECT value FROM settings WHERE key = 'recording.store')
			AND rel_path = 'accounts/0123456789ABCDEFGHJKMNPQRS/01KD0000000000000000000002' AND bytes = 3221225472
			AND duration_ms = 4200000 AND seams = 1 AND missing_ms = 4000 AND whole_programme = 1 AND age_rating = 12
			AND started_at = 1797594900000 AND ended_at = 1797599100000`,
		"the waiting instant recording": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000003'
			AND account_id = 2 AND profile_id = 4 AND kind = 'instant' AND programme_start IS NULL AND title IS NULL AND home_only = 1
			AND state = 'waiting' AND reason = 'no_slot' AND air_end - air_start = 3600000`,
		"the failed recording of the other mode": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000004'
			AND sandbox_origin = 1 AND profile_id IS NULL AND channel_id IS NULL AND channel_name = 'Kino Eins' AND state = 'failed'
			AND reason = 'missed'`,
		"the owner's profile sees three recordings":   `SELECT count(*) = 3 FROM visible_recordings WHERE profile_id = 1`,
		"the child profile sees no recording":         `SELECT count(*) = 0 FROM visible_recordings WHERE profile_id = 3`,
		"the guest sees nothing of unknown rating":    `SELECT count(*) = 0 FROM visible_recordings WHERE profile_id = 4`,
		"the programmes of aufnahmen-3a.sql":          `SELECT count(*) = 3 FROM live_programmes WHERE source_id = 3`,
		"the folder key of aufnahmen-2.sql":           `SELECT count(*) FROM accounts WHERE id = 1 AND recording_key = '0123456789ABCDEFGHJKMNPQRS'`,
		"foreign keys of the frozen state hold":       `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
		"the two unique conditions of the recordings": `SELECT count(*) = 2 FROM pragma_index_list('recordings') WHERE "unique" = 1 AND partial = 1`,
		"both unique conditions hold per origin": `SELECT count(*) = 2 FROM pragma_index_list('recordings') AS l
			WHERE l.name IN ('recordings_one_per_programme', 'recordings_one_instant')
			AND EXISTS (SELECT 1 FROM pragma_index_info(l.name) WHERE name = 'sandbox_origin')`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-3b1 state has no %s", what)
		}
	}
}
