package store

import (
	"context"
	"strings"
	"testing"
)

// Migration 00092 (concept 28 stage 1b, 07-datenmodell.md 3.2, 3.4 and 11.2): groups of channels,
// dismissed duplicate pairs and the automatic refresh of a source. The groups of the lists are
// carried over from live_channel_streams.group_in_source for every source with take_groups = 1,
// ordered by name, with the memberships of their channels (origin 'source'). Existing sources stay
// «by hand only» with the guard of an incomplete list on (interpretation B-7). A single stream and
// an uploaded file never get an interval. A source that still delivers groups cannot be deleted
// before the service turns them into own groups; deleting a group keeps its channels.
func TestMigration00092LiveChannelManagement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00092")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("g", 250)
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, url_enc, site, username_enc, password_enc, take_groups, created_at, updated_at) VALUES
			(1, 'm3u_url', 'Liste', 'v2:a', 'http://one.example.invalid', NULL, NULL, 1, 1, 1),
			(2, 'xtream', 'Anbieter', 'v2:b', 'http://two.example.invalid', 'v2:u', 'v2:p', 1, 1, 1),
			(3, 'm3u_url', 'Ohne Gruppen', 'v2:c', 'http://three.example.invalid', NULL, NULL, 0, 1, 1),
			(4, 'single', 'Einzeln', 'v2:d', 'http://four.example.invalid', NULL, NULL, 1, 1, 1)`,
		`INSERT INTO live_sources (id, kind, name, file_sha256, created_at, updated_at)
			VALUES (5, 'm3u_file', 'Datei', '` + strings.Repeat("a", 64) + `', 1, 1)`,
		`INSERT INTO live_channels (id, name, name_norm, sort_key, number, created_at, updated_at) VALUES
			(1, 'Eins', 'eins', 'eins', 1, 1, 1), (2, 'Zwei', 'zwei', 'zwei', 2, 1, 1),
			(3, 'Drei', 'drei', 'drei', 3, 1, 1), (4, 'Vier', 'vier', 'vier', NULL, 1, 1),
			(5, 'Grab', 'grab', 'grab', NULL, 1, 1), (6, 'Sechs', 'sechs', 'sechs', NULL, 1, 1)`,
		`UPDATE live_channels SET enabled = 0, disabled_at = 5, deleted_at = 5, merged_into = 1 WHERE id = 5`,
	} {
		mustExec(t, db.Write, q)
	}
	stream := `INSERT INTO live_channel_streams (channel_id, source_id, rank, url_enc, name_in_source, name_key,
		group_in_source, scheme, state_since, seen_at, created_at, updated_at) VALUES `
	for _, v := range []string{
		// Source 1: «sport» and «Nachrichten» (two entries of channel 1 in «Nachrichten» are one
		// membership), an entry without a group, an empty and a blank group, a too long name.
		`(1, 1, 1, 'v2:s1', 'Eins', 'eins|', 'Nachrichten', 'http', 1, 1, 1, 1)`,
		`(1, 1, 2, 'v2:s2', 'Eins HD', 'eins hd|', 'Nachrichten', 'http', 1, 1, 1, 1)`,
		`(2, 1, 1, 'v2:s3', 'Zwei', 'zwei|', 'sport', 'http', 1, 1, 1, 1)`,
		`(3, 1, 1, 'v2:s4', 'Drei', 'drei|', NULL, 'http', 1, 1, 1, 1)`,
		`(3, 1, 2, 'v2:s5', 'Drei B', 'drei b|', '', 'http', 1, 1, 1, 1)`,
		`(3, 1, 3, 'v2:s6', 'Drei C', 'drei c|', '   ', 'http', 1, 1, 1, 1)`,
		`(4, 1, 1, 'v2:s7', 'Vier', 'vier|', '` + long + `', 'http', 1, 1, 1, 1)`,
		// The name of a group is its group-title without the spaces around it (like the import).
		`(6, 1, 3, 'v2:s13', 'Sechs B', 'sechs b|', '  Kultur ', 'http', 1, 1, 1, 1)`,
		// A tombstone keeps its entry but joins no group.
		`(5, 1, 1, 'v2:s8', 'Grab', 'grab|', 'sport', 'http', 1, 1, 1, 1)`,
		// Source 2: the same name «Nachrichten» is a group of its own; «Ausland» sorts first.
		`(2, 2, 2, 'v2:s9', 'Zwei', 'zwei|', 'Nachrichten', 'http', 1, 1, 1, 1)`,
		`(6, 2, 1, 'v2:s10', 'Sechs', 'sechs|', 'Ausland', 'http', 1, 1, 1, 1)`,
		// Source 3 does not take groups; the single stream takes them like every kind.
		`(6, 3, 2, 'v2:s11', 'Sechs', 'sechs|', 'Kino', 'http', 1, 1, 1, 1)`,
		`(6, 4, 3, 'v2:s12', 'Sechs', 'sechs|', 'Einzel', 'http', 1, 1, 1, 1)`,
	} {
		mustExec(t, db.Write, stream+v)
	}
	for _, table := range []string{"live_groups", "live_group_channels", "live_duplicate_dismissals"} {
		if n := queryInt(t, db.Read, `SELECT count(*) FROM sqlite_master WHERE name = ?`, table).Int64; n != 0 {
			t.Errorf("before 00092: table %s exists", table)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(ctx, testOptions(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := db.Write
	count := func(query string) int64 {
		t.Helper()
		return queryInt(t, db.Read, query).Int64
	}
	for query, want := range map[string]int64{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 92 AND is_applied = 1`: 1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                                  0,
		// Existing sources: by hand only, nothing due, the guard on (B-7, 07 3.2).
		`SELECT count(*) FROM live_sources WHERE refresh_minutes IS NULL AND refresh_at_minute IS NULL
			AND next_refresh_at IS NULL AND guard_incomplete = 1`: 5,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_sources_due'
			AND sql LIKE '%(next_refresh_at)%WHERE enabled = 1 AND refresh_minutes IS NOT NULL'`: 1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_groups_source'
			AND sql LIKE '%WHERE source_id IS NOT NULL'`: 1,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name IN ('live_groups_order',
			'live_group_channels_channel', 'live_duplicate_dismissals_b')`: 3,
		// Groups only from sources that take them, only with a name, never twice per source.
		`SELECT count(*) FROM live_groups`:                                                                      7,
		`SELECT count(*) FROM live_groups WHERE source_id IN (3, 5)`:                                            0,
		`SELECT count(*) FROM live_groups WHERE trim(source_key) = ''`:                                          0,
		`SELECT count(*) FROM live_groups WHERE name_locked = 0 AND visible = 1 AND created_at > 0`:             7,
		`SELECT count(*) FROM live_groups WHERE source_id = 1 AND source_key = '  Kultur ' AND name = 'Kultur'`: 1,
		`SELECT count(*) FROM live_groups WHERE source_id = 1 AND source_key = '` + long + `'
			AND name = '` + long[:200] + `'`: 1,
		// Memberships: channel 1 once in «Nachrichten», no tombstone, no entry without a group.
		`SELECT count(*) FROM live_group_channels`:                            7,
		`SELECT count(*) FROM live_group_channels WHERE origin <> 'source'`:   0,
		`SELECT count(*) FROM live_group_channels WHERE channel_id IN (3, 5)`: 0,
		`SELECT count(*) FROM live_group_channels gc JOIN live_groups g ON g.id = gc.group_id
			WHERE g.source_id = 1 AND g.source_key = 'Nachrichten' AND gc.channel_id = 1`: 1,
		`SELECT count(*) FROM live_group_channels gc JOIN live_groups g ON g.id = gc.group_id
			WHERE g.source_id = 1 AND g.source_key = 'sport' AND gc.channel_id = 2`: 1,
		`SELECT count(*) FROM live_group_channels WHERE channel_id = 2`: 2,
		`SELECT count(*) FROM live_duplicate_dismissals`:                0,
	} {
		if got := count(query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	// Ordered by name without regard to case, from position 0 (B-11).
	if got := queryText(t, db, `SELECT group_concat(source_id || ':' || substr(name, 1, 12) || ':' || position, ',')
		FROM (SELECT * FROM live_groups ORDER BY position, id)`); got != "1:Kultur:0,2:Ausland:1,4:Einzel:2,1:gggggggggggg:3,1:Nachrichten:4,2:Nachrichten:5,1:sport:6" {
		t.Errorf("groups in order %q", got)
	}

	for _, q := range []string{
		// The interval from 1 hour to 1 week, the time of day from 00:00 to 23:59 (07 3.2).
		`UPDATE live_sources SET refresh_minutes = 60, refresh_at_minute = 0, next_refresh_at = 10 WHERE id = 1`,
		`UPDATE live_sources SET refresh_minutes = 10080, refresh_at_minute = 1439, guard_incomplete = 0 WHERE id = 2`,
		`UPDATE live_sources SET refresh_minutes = 1440 WHERE id = 3`,
		// An own group and a group of the same name from another source; a channel in many groups.
		`INSERT INTO live_groups (id, name, position, created_at, updated_at) VALUES (100, 'Nachrichten', 5, 1, 1), (101, 'Meine', 6, 1, 1)`,
		`INSERT INTO live_groups (name, source_id, source_key, name_locked, visible, position, created_at, updated_at)
			VALUES ('Umbenannt', 3, 'Kino', 1, 0, 7, 1, 1)`,
		`INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (100, 1, 'manual'), (100, 2, 'manual'), (101, 1, 'manual')`,
		`INSERT INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (1, 2, 1), (1, 6, 1)`,
	} {
		mustExec(t, w, q)
	}

	for what, q := range map[string]string{
		"an interval below 1 hour":                            `UPDATE live_sources SET refresh_minutes = 59 WHERE id = 1`,
		"an interval above 1 week":                            `UPDATE live_sources SET refresh_minutes = 10081 WHERE id = 1`,
		"an interval for a single stream":                     `UPDATE live_sources SET refresh_minutes = 60 WHERE id = 4`,
		"an interval for an uploaded file":                    `UPDATE live_sources SET refresh_minutes = 60 WHERE id = 5`,
		"a single stream with an interval":                    `INSERT INTO live_sources (kind, name, url_enc, refresh_minutes, created_at, updated_at) VALUES ('single', 'x', 'v2:x', 60, 1, 1)`,
		"a file with an interval":                             `INSERT INTO live_sources (kind, name, file_sha256, refresh_minutes, created_at, updated_at) VALUES ('m3u_file', 'x', '` + strings.Repeat("b", 64) + `', 60, 1, 1)`,
		"a file source with an interval by changing the kind": `UPDATE live_sources SET kind = 'single' WHERE id = 3`,
		"a time of day below 00:00":                           `UPDATE live_sources SET refresh_at_minute = -1 WHERE id = 1`,
		"a time of day after 23:59":                           `UPDATE live_sources SET refresh_at_minute = 1440 WHERE id = 1`,
		"an interval as text":                                 `UPDATE live_sources SET refresh_minutes = '60a' WHERE id = 1`,
		"a guard other than 0 or 1":                           `UPDATE live_sources SET guard_incomplete = 2 WHERE id = 1`,
		"no guard":                                            `UPDATE live_sources SET guard_incomplete = NULL WHERE id = 1`,
		"a source key without source":                         `INSERT INTO live_groups (name, source_key, position, created_at, updated_at) VALUES ('x', 'x', 0, 1, 1)`,
		"a source without a key":                              `INSERT INTO live_groups (name, source_id, position, created_at, updated_at) VALUES ('x', 1, 0, 1, 1)`,
		"an empty source key":                                 `INSERT INTO live_groups (name, source_id, source_key, position, created_at, updated_at) VALUES ('x', 1, '', 0, 1, 1)`,
		"a too long source key":                               `INSERT INTO live_groups (name, source_id, source_key, position, created_at, updated_at) VALUES ('x', 1, '` + strings.Repeat("k", 501) + `', 0, 1, 1)`,
		"a source group twice":                                `INSERT INTO live_groups (name, source_id, source_key, position, created_at, updated_at) VALUES ('x', 1, 'sport', 0, 1, 1)`,
		"an unknown source":                                   `INSERT INTO live_groups (name, source_id, source_key, position, created_at, updated_at) VALUES ('x', 99, 'x', 0, 1, 1)`,
		"an empty name":                                       `INSERT INTO live_groups (name, position, created_at, updated_at) VALUES ('', 0, 1, 1)`,
		"a too long name":                                     `INSERT INTO live_groups (name, position, created_at, updated_at) VALUES ('` + strings.Repeat("n", 201) + `', 0, 1, 1)`,
		"a negative position":                                 `INSERT INTO live_groups (name, position, created_at, updated_at) VALUES ('x', -1, 1, 1)`,
		"no position":                                         `INSERT INTO live_groups (name, created_at, updated_at) VALUES ('x', 1, 1)`,
		"a visibility other than 0/1":                         `UPDATE live_groups SET visible = 2 WHERE id = 100`,
		"a name lock other than 0/1":                          `UPDATE live_groups SET name_locked = 2 WHERE id = 100`,
		"a channel twice in a group":                          `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (100, 1, 'source')`,
		"an unknown origin":                                   `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (100, 3, 'import')`,
		"an unknown group":                                    `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (999, 3, 'manual')`,
		"an unknown channel":                                  `INSERT INTO live_group_channels (group_id, channel_id, origin) VALUES (100, 999, 'manual')`,
		"a pair in the wrong order":                           `INSERT INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (3, 2, 1)`,
		"a pair of one channel":                               `INSERT INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (3, 3, 1)`,
		"a pair twice":                                        `INSERT INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (1, 2, 2)`,
		"a pair with an unknown one":                          `INSERT INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (1, 999, 1)`,
		// The service turns the groups of a source into own groups first (07 3.4).
		"deleting a source with groups": `DELETE FROM live_sources WHERE id = 1`,
	} {
		if _, err := w.ExecContext(ctx, q); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}

	// Own groups after the source is gone; deleting a group takes its memberships, not the channels.
	mustExec(t, w, `UPDATE live_groups SET source_id = NULL, source_key = NULL WHERE source_id = 1`)
	mustExec(t, w, `DELETE FROM live_sources WHERE id = 1`)
	mustExec(t, w, `DELETE FROM live_groups WHERE id = 100`)
	for query, want := range map[string]int64{
		`SELECT count(*) FROM live_groups WHERE source_id IS NULL`:      5,
		`SELECT count(*) FROM live_group_channels WHERE group_id = 100`: 0,
		`SELECT count(*) FROM live_group_channels WHERE channel_id = 1`: 2,
		`SELECT count(*) FROM live_channels`:                            6,
		`SELECT count(*) FROM live_duplicate_dismissals`:                2,
		`SELECT count(*) FROM pragma_foreign_key_check`:                 0,
	} {
		if got := count(query); got != want {
			t.Errorf("after deleting: %s = %d, want %d", query, got, want)
		}
	}
}
