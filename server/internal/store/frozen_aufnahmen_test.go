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

// aufnahmen-3b2.sql (concept 32 package 3b part 2, migration 00112): aufnahmen-3b1.sql migrated to 00112
// with two series rules (one of the owner on «Nachrichten» for «Die Reporter» with series id and key, one
// of sandbox mode of the guest whose profile and channel are gone, at the limit of planned recordings)
// and two recordings of the owner's rule: a planned episode with the hint «Sendung nicht mehr gefunden»
// and the marker «abgesagt» of another one. After the later migrations everything is still there, the
// rule of a recording still empties when the rule goes, and the view of the rules still hides what a
// profile may not see.
func frozenAufnahmen3b2CoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00112 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 112 AND is_applied = 1`,
		"the rule of the owner": `SELECT count(*) FROM recording_rules WHERE public_id = '01KR0000000000000000000001' AND account_id = 1
			AND profile_id = 1 AND sandbox_origin = 0 AND channel_id = 10 AND channel_name = 'Nachrichten' AND epg_source_id = 3
			AND epg_channel_id = 'nachrichten24.example' AND title = 'Die Reporter' AND series_id = 'EP01234567'
			AND series_key = '4c545ac7c91b69522703878a0af62530' AND limit_reached = 0`,
		"the rule of sandbox mode without profile and channel": `SELECT count(*) FROM recording_rules WHERE public_id = '01KR0000000000000000000002'
			AND account_id = 2 AND profile_id IS NULL AND sandbox_origin = 1 AND channel_id IS NULL AND channel_name = 'Kino Eins'
			AND series_id IS NULL AND limit_reached = 1`,
		"the planned episode of the rule": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000005' AND kind = 'series'
			AND rule_id = (SELECT id FROM recording_rules WHERE public_id = '01KR0000000000000000000001') AND state = 'planned'
			AND programme_lost = 1 AND episode_id = 'EP01234567.0013' AND series_key = '4c545ac7c91b69522703878a0af62530'`,
		"the marker of the rule": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000006' AND kind = 'series'
			AND state = 'cancelled' AND reason = 'stopped_by_user' AND cancelled_marker = 1 AND rule_id IS NOT NULL`,
		"the four recordings of aufnahmen-3b1.sql":   `SELECT count(*) = 4 FROM recordings WHERE public_id <= '01KD0000000000000000000004'`,
		"the owner's profile sees the owner's rule":  `SELECT count(*) = 1 FROM visible_recording_rules WHERE profile_id = 1`,
		"the child profile sees no rule":             `SELECT count(*) = 0 FROM visible_recording_rules WHERE profile_id = 3`,
		"the guest sees no rule without a recording": `SELECT count(*) = 0 FROM visible_recording_rules WHERE profile_id = 4`,
		"the owner's profile sees no marker":         `SELECT count(*) = 4 FROM visible_recordings WHERE profile_id = 1`,
		"one row per rule and programme start":       `SELECT count(*) FROM pragma_index_list('recordings') WHERE name = 'rule_recordings_one_per_airing' AND "unique" = 1`,
		"the trigger that empties the rule":          `SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'recording_rules_gone'`,
		"foreign keys of the frozen state hold":      `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
		"the programmes of aufnahmen-3a.sql":         `SELECT count(*) = 3 FROM live_programmes WHERE source_id = 3`,
		"the remembered restriction of the rules": `SELECT count(*) = 2 FROM recording_rules WHERE (public_id = '01KR0000000000000000000001' AND home_only = 0)
			OR (public_id = '01KR0000000000000000000002' AND home_only = 1)`,
		"rule ids that never come back": `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'recording_rules' AND sql LIKE '%AUTOINCREMENT%'`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-3b2 state has no %s", what)
		}
	}
}

// aufnahmen-4c.sql (concept 32 package 4c, migration 00113): aufnahmen-3b2.sql migrated to 00113, then
// what the package writes: «Datei fehlt» on the completed recording, two entries of the delete list
// (a recording of production and an account folder of the sandbox), three rows of the history (one
// of a deleted recording, without the reference), the inbox entry and the e-mail of the failed
// recording, and the unknown files of the last comparison. After the later migrations every value is
// still there.
func frozenAufnahmen4cCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00113 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 113 AND is_applied = 1`,
		"«Datei fehlt» on the completed recording": `SELECT count(*) FROM recordings WHERE public_id = '01KD0000000000000000000002'
			AND state = 'completed' AND file_missing = 1 AND deleting = 0`,
		"the entry of a recording on the delete list": `SELECT count(*) FROM recording_deletions WHERE kind = 'recording'
			AND store_id = 'TVZ6XJ3M8D0K2Q5R7S9T1V4W6Y' AND rel_path = 'accounts/0123456789ABCDEFGHJKMNPQRS/01KD0000000000000000000007'
			AND sandbox_origin = 0`,
		"the entry of an account folder of the sandbox": `SELECT count(*) FROM recording_deletions WHERE kind = 'account'
			AND rel_path = 'accounts/ABCDEFGHJKMNPQRST012345678' AND sandbox_origin = 1`,
		"the history of the completed recording": `SELECT count(*) FROM recording_history WHERE account_id = 1 AND recording_id = 2
			AND channel_id = 10 AND channel_name = 'Nachrichten' AND kind = 'single' AND outcome = 'completed' AND duration_ms = 4200000
			AND bytes = 3221225472 AND deleted_at IS NULL`,
		"the history of the failed recording": `SELECT count(*) FROM recording_history WHERE recording_id = 4 AND channel_id IS NULL
			AND outcome = 'failed' AND reason = 'missed' AND started_at IS NULL`,
		"the history of a deleted recording": `SELECT count(*) FROM recording_history WHERE recording_id IS NULL AND kind = 'instant'
			AND outcome = 'incomplete' AND reason = 'gap' AND deleted_at = 1797600000000`,
		"the inbox entry of the failed recording": `SELECT count(*) FROM notifications WHERE profile_id = 1 AND kind = 'recording_failed'
			AND recording_id = 4 AND item_id IS NULL AND dedupe_key = 'recording:4:recording_failed'`,
		"the e-mail of the failed recording": `SELECT count(*) FROM deliveries WHERE account_id = 1 AND channel = 'email'
			AND event = 'recording_failed' AND state = 'sent'`,
		"the unknown files of the last comparison": `SELECT count(*) FROM settings WHERE key = 'recording.unknown'
			AND json_extract(value, '$.files') = 2 AND json_extract(value, '$.bytes') = 288`,
		"the series rules of aufnahmen-3b2.sql": `SELECT count(*) = 2 FROM recording_rules`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-4c state has no %s", what)
		}
	}
}

// aufnahmen-5a.sql (concept 32 package 5a, migration 00114): aufnahmen-4c.sql migrated to 00114, then
// what the match writes: an automatic film match with texts in two languages, genres, cast,
// certifications and its age rating, a series chosen by hand with season, episode and episode texts,
// a match removed by hand, a try without a match, and the images (poster, backdrop, still) by their
// TMDB paths. After the later migrations every value is still there.
func frozenAufnahmen5aCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00114 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 114 AND is_applied = 1`,
		"the automatic film match": `SELECT count(*) FROM recording_meta WHERE recording_id = 2 AND match = 'auto' AND media = 'movie'
			AND tmdb_id = 550 AND imdb_id = 'tt0000550' AND year = 1999 AND json_extract(texts, '$.de.title') = 'Erster Film'
			AND json_extract(genres, '$[0].names.en') = 'Drama' AND json_array_length(cast_names) = 2
			AND json_extract(certifications, '$.DE') = '12' AND tried_at = 1797600000000`,
		"the series chosen by hand": `SELECT count(*) FROM recording_meta WHERE recording_id = 5 AND match = 'manual' AND media = 'show'
			AND tmdb_id = 900 AND tvdb_id = 81189 AND season = 1 AND episode = 2 AND json_extract(episode_texts, '$.de.title') = 'Zweite'`,
		"the match removed by hand": `SELECT count(*) FROM recording_meta WHERE recording_id = 4 AND match = 'manual_none' AND tmdb_id IS NULL`,
		"the try without a match":   `SELECT count(*) FROM recording_meta WHERE recording_id = 1 AND match = 'none' AND tried_at IS NOT NULL`,
		"the images by their TMDB paths": `SELECT count(*) = 4 FROM recording_images WHERE (recording_id = 2 AND kind IN ('poster', 'backdrop'))
			OR (recording_id = 5 AND kind = 'still' AND source = '/still1-2.jpg') OR (recording_id = 5 AND kind = 'poster')`,
		"the age rating of the matches":         `SELECT count(*) = 2 FROM recordings WHERE id IN (2, 5) AND age_rating = 12`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-5a state has no %s", what)
		}
	}
}

// aufnahmen-5b.sql (concept 32 package 5b, migration 00115): aufnahmen-5a.sql migrated to 00115, then
// what the playback writes: the probe of a completed recording (once), the progress of two profiles
// in it with the marks of the library (one finished past 90 %, one reopened below 90 % after it was
// finished once: completed 0, its check mark stays), their played time per quarter hour and its sum
// in the history row. After the later migrations every value is still there.
func frozenAufnahmen5bCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00115 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 115 AND is_applied = 1`,
		"the probe of the completed recording": `SELECT count(*) FROM recordings WHERE id = 2
			AND json_extract(probe, '$.format.name') = 'mpegts' AND json_array_length(probe, '$.streams') = 2`,
		"the watched progress of a profile": `SELECT count(*) FROM recording_progress WHERE profile_id = 2 AND recording_id = 2
			AND position_ms = 3800000 AND duration_ms = 4200000 AND completed = 1 AND watched_at = 1797610000000`,
		"the reopened progress of another profile": `SELECT count(*) FROM recording_progress WHERE profile_id = 1 AND recording_id = 2
			AND position_ms = 600000 AND completed = 0 AND watched_at = 1797605000000`,
		"the played time per quarter hour": `SELECT count(*) = 3 FROM recording_watch_time WHERE (profile_id = 2 AND quarter IN (1997344, 1997345))
			OR (profile_id = 1 AND quarter = 1997346 AND played_ms = 600000)`,
		"the sum in the history row": `SELECT count(*) FROM recording_history WHERE recording_id = 2
			AND played_ms = (SELECT SUM(played_ms) FROM recording_watch_time)`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-5b state has no %s", what)
		}
	}
}

// aufnahmen-8.sql (concept 32 package 8, migration 00116): aufnahmen-5b.sql migrated to 00116. The
// migration adds only the index on the quarter hour of the played time; the played time of the
// stage before and its sum in the history row are still there.
func frozenAufnahmen8CoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00116 recorded as applied": `SELECT count(*) FROM goose_db_version WHERE version_id = 116 AND is_applied = 1`,
		"the index on the quarter hour": `SELECT count(*) FROM sqlite_master WHERE type = 'index'
			AND name = 'recording_watch_time_quarter' AND tbl_name = 'recording_watch_time'
			AND sql LIKE '%(quarter, played_ms)'`,
		"the played time per quarter hour": `SELECT count(*) = 3 FROM recording_watch_time WHERE (profile_id = 2 AND quarter IN (1997344, 1997345))
			OR (profile_id = 1 AND quarter = 1997346 AND played_ms = 600000)`,
		"the sum in the history row": `SELECT count(*) FROM recording_history WHERE recording_id = 2
			AND played_ms = (SELECT SUM(played_ms) FROM recording_watch_time)`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen aufnahmen-8 state has no %s", what)
		}
	}
}
