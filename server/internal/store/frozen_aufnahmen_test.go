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
