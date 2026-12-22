package store

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

// The frozen state after package 13 of concept 31 (migration 00107; testdata/db/fernsehen-13.sql) is
// fernsehen-1.sql migrated to 00107 with invented live TV rows: a list with three groups and
// channels without a group, the group «Ausland» in disabled_groups (its channels came in off, with a
// number), a channel with an own name, one kept warm, one mapped by hand, a favourite, a missing
// channel, a group of the source deleted by hand («Sport»), one renamed («DE: Nachrichten» is
// «Nachrichten»), a group made by hand, a single address and an Xtream login with invented
// credentials and a hidden group; the group title «Doku» in both sources, in the list also as «DOKU»,
// a name «Erwachsene» in disabled_groups no channel carries, and a group «Alt» whose source title no
// channel carries any more. Migration 00108 (plan 20.3.3) must keep every channel in the offer
// with all of that, make one entry per channel of a list or a login and one row per group of a
// source, and keep target and origin of the groups.
func TestFrozenFernsehen13Migrates(t *testing.T) {
	t.Parallel()
	cfg := t.TempDir()
	replay(t, cfg+"/"+FileName, frozenState(t, "fernsehen-13.sql"))
	db, err := Open(context.Background(), Options{ConfigDir: cfg, Version: "frozen-test", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	text := func(query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRow(query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 108 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
		// Every channel stays in the offer with its number, switch, keeping warm, own name, mapping,
		// missing mark and reason.
		`SELECT group_concat(id || ':' || number || ':' || enabled || keep_warm || ':' || coalesce(own_name, '-') || ':' || epg_mode ||
			':' || (missing_since IS NOT NULL) || ':' || coalesce(unplayable, '-'), ' ') FROM (SELECT * FROM live_channels ORDER BY id)`: "1:1:10:-:none:0:- 10:2:10:Nachrichten:id:0:- 11:3:11:-:none:0:- 12:4:10:-:manual:0:- " +
			"13:5:10:-:none:0:- 14:6:10:-:none:1:- 15:7:00:-:none:0:- 16:8:00:-:none:0:drm 17:9:10:-:none:0:- 18:10:10:-:none:0:- 19:11:10:-:none:0:- 20:20:10:-:none:0:- 21:21:10:-:none:0:- 22:22:10:-:none:0:- " +
			"23:23:10:-:none:0:-",
		`SELECT epg_source_id || '/' || epg_channel_id FROM live_channels WHERE id = 12`: "3/sport1.example",
		// Groups, places and favourites as they were.
		`SELECT group_concat(channel_id || '@' || group_id || '.' || position, ' ') FROM (SELECT * FROM live_channel_groups ORDER BY group_id, position)`: "10@1.0 11@1.1 15@2.0 16@2.1 1@3.0 10@3.1 21@4.0 20@4.1 22@5.0 18@6.0 19@6.1 23@6.2",
		`SELECT group_concat(profile_id || ':' || channel_id, ' ') FROM (SELECT * FROM live_favorites ORDER BY profile_id)`:                               "1:13 3:20",
		// One entry per channel of a list or a login, linked by source and key, with the values of the
		// source; the single address has none. Nothing is new, nothing derived yet (the start fills it).
		`SELECT count(*) FROM live_source_entries`: "14",
		`SELECT count(*) FROM live_channels AS c JOIN live_source_entries AS e ON e.id = c.entry_id AND e.source_id = c.source_id
			AND e.source_key = c.source_key AND e.name = c.name AND e.stream_url_enc = c.stream_url_enc
			AND e.logo_url_enc IS c.logo_url_enc AND e.tvg_id IS c.tvg_id AND e.missing_since IS c.missing_since
			AND e.created_at = c.created_at AND e.drm = (c.unplayable IS 'drm')`: "14",
		`SELECT count(*) FROM live_channels WHERE id = 1 AND entry_id IS NULL`:                                                        "1",
		`SELECT count(*) FROM live_source_entries WHERE is_new = 0 AND derived = 0 AND list_number IS NULL AND kept_own_name IS NULL`: "14",
		`SELECT count(*) FROM live_source_entries WHERE drm = 1 AND missing_since IS NULL`:                                            "1",
		// The groups of the sources: none is chosen since 00118 (concept 34, W-2; 00108 chose all but
		// «Ausland», TestMigration00118LiveSetup); the target of a renamed group by its id with
		// its name now, the deleted «Sport» by its title to make again; no group without a title.
		`SELECT group_concat(source_id || ':' || title || ':' || prefix || ':' || chosen || is_new || ':' || coalesce(group_id, '-') || ':' || coalesce(group_name, '-'), ' | ')
			FROM (SELECT * FROM live_source_groups ORDER BY source_id, title)`: "2::" + ":00:-:- | 2:Ausland::00:2:Ausland | 2:DE: Nachrichten:DE:00:1:Nachrichten | " +
			"2:DOKU::00:6:Doku | 2:Doku::00:6:Doku | 2:Erwachsene::00:-:Erwachsene | 2:Sport::00:-:Sport | 4:Doku::00:6:Doku | 4:Filme::00:4:Filme | 4:Kinder::00:5:Kinder",
		// Titles that differ only in case are two groups of the source, both with the target «Doku».
		`SELECT count(*) FROM live_source_groups WHERE source_id = 2 AND title IN ('Doku', 'DOKU') AND group_id = 6`: "2",
		// A name of disabled_groups no channel carries: a group of the source, not chosen, no entries.
		`SELECT count(*) FROM live_source_groups AS g WHERE g.title = 'Erwachsene' AND g.chosen = 0
			AND NOT EXISTS (SELECT 1 FROM live_source_entries AS e WHERE e.source_group_id = g.id)`: "1",
		`SELECT count(*) FROM live_source_entries AS e JOIN live_source_groups AS g ON g.id = e.source_group_id
			JOIN live_channels AS c ON c.entry_id = e.id WHERE g.title = coalesce(c.group_title, '')`: "14",
		// The viewers' groups: ids, names, positions and hidden stay; the origin is the source of the
		// group, a group made by hand has none. «Doku» of two sources has the smaller one; «Alt», whose
		// source title no group of a source carries, becomes an own group (ADR 0061).
		`SELECT group_concat(id || ':' || name || ':' || position || hidden || ':' || coalesce(origin_source_id, '-'), ' ') FROM (SELECT * FROM live_groups ORDER BY id)`: "1:Nachrichten:00:2 2:Ausland:10:2 3:Familie:20:- 4:Filme:30:4 5:Kinder:41:4 " +
			"6:Doku:50:2 7:Alt:60:-",
		// The sources lose disabled_groups and start with list version 0 and no sync report.
		`SELECT count(*) FROM pragma_table_info('live_sources') WHERE name = 'disabled_groups'`:   "0",
		`SELECT count(*) FROM pragma_table_info('live_groups') WHERE name = 'source_title'`:       "0",
		`SELECT count(*) FROM live_sources WHERE list_version = 0 AND sync_report IS NULL`:        "4",
		`SELECT count(*) FROM live_sources WHERE kind = 'xtream' AND xtream_user_enc LIKE 'v1:%'`: "1",
	} {
		if got := text(query); got != want {
			t.Errorf("%s\n= %s\nwant %s", query, got, want)
		}
	}
}
