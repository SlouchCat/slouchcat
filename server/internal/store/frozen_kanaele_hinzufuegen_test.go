package store

import "testing"

// kanaele-hinzufuegen.sql (concept 34, state before migration 00118): aufnahmen-8.sql migrated to
// 00117, with a list, an Xtream login and a single address whose channels are in the offer, eight
// groups of the sources still chosen. TestMigration00118LiveSetup compares before and after.
func frozenKanaeleHinzufuegenCoversTheStage(t *testing.T, db *DB) {
	t.Helper()
	for what, query := range map[string]string{
		"migration 00117 recorded as applied":   `SELECT count(*) FROM goose_db_version WHERE version_id = 117 AND is_applied = 1`,
		"channels of a list and a login":        `SELECT count(DISTINCT source_id) = 2 FROM live_channels WHERE entry_id IS NOT NULL`,
		"a single address with its channel":     `SELECT count(*) FROM live_channels AS c JOIN live_sources AS s ON s.id = c.source_id WHERE s.kind = 'stream' AND c.enabled = 1`,
		"no group of a source followed":         `SELECT count(*) > 0 AND sum(chosen) = 0 FROM live_source_groups`,
		"every source set up":                   `SELECT count(*) > 0 AND count(setup) = 0 FROM live_sources`,
		"foreign keys of the frozen state hold": `SELECT count(*) = 0 FROM pragma_foreign_key_check`,
	} {
		var n int
		if err := db.Read.QueryRow(query).Scan(&n); err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if n == 0 {
			t.Errorf("frozen kanaele-hinzufuegen state has no %s", what)
		}
	}
}
