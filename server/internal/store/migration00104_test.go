package store

import (
	"context"
	"testing"
)

// Migration 00104 (concept 31 package 6, section 13): the channels and programmes of a programme
// source. One programme per channel and start; the programmes go with their channel, both with the
// programme source.
func TestMigration00104LiveGuide(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES
			(1, 'guide', 'Programm', 'enc', 'http://198.51.100.40', 1, 1), (2, 'guide', 'Zweites', 'enc', 'http://198.51.100.41', 1, 1)`,
		`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES
			(1, 'eins.example', '["Eins","Eins HD"]'), (1, 'zwei.example', '[]'), (2, 'eins.example', '["Eins"]')`,
		`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title, subtitle, description) VALUES
			(1, 'eins.example', 1000, 2000, 'Nachrichten', NULL, NULL),
			(1, 'eins.example', 2000, 3000, 'Wetter', 'Mit Karte', 'Das Wetter von morgen.'),
			(1, 'zwei.example', 1000, 5000, 'Film', NULL, NULL),
			(2, 'eins.example', 1000, 2000, 'Nachrichten', NULL, NULL)`,
	} {
		mustExec(t, db.Write, q)
	}
	for _, bad := range []string{
		`INSERT INTO live_epg_channels (source_id, epg_channel_id) VALUES (1, 'eins.example')`,
		`INSERT INTO live_epg_channels (source_id, epg_channel_id) VALUES (1, '')`,
		`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (1, 'drei.example', 'Drei')`,
		`INSERT INTO live_epg_channels (source_id, epg_channel_id) VALUES (99, 'x')`,
		`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title) VALUES (1, 'eins.example', 1000, 1500, 'Doppelt')`,
		`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title) VALUES (1, 'eins.example', 4000, 4000, 'Ohne Dauer')`,
		`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title) VALUES (1, 'eins.example', 4000, 5000, '')`,
		`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title) VALUES (1, 'fehlt.example', 4000, 5000, 'Ohne Kanal')`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}
	mustExec(t, db.Write, `DELETE FROM live_epg_channels WHERE source_id = 1 AND epg_channel_id = 'zwei.example'`)
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_programmes WHERE source_id = 1`); got.Int64 != 2 {
		t.Errorf("programmes of source 1 after deleting a channel = %d, want 2", got.Int64)
	}
	mustExec(t, db.Write, `DELETE FROM live_sources WHERE id = 1`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_epg_channels`:                       1,
		`SELECT count(*) FROM live_programmes`:                         1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                0,
		`SELECT count(*) FROM goose_db_version WHERE version_id = 104`: 1,
	} {
		if got := queryInt(t, db.Read, query); got.Int64 != want {
			t.Errorf("%s = %d, want %d", query, got.Int64, want)
		}
	}
}
