package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Migration 00106 (concept 31 package 10, D1 and D2): channel groups as a managed list. Every
// group_title becomes one group (values that differ only in case fall together, the first by the
// order gives the name), name = source_title, in the order of the viewers' group choice (smallest
// number among the enabled channels that are not missing, then the groups of hidden channels); every
// channel is in its group, a channel without group_title in none.
func TestMigration00106LiveGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00106")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.50', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, group_title, enabled, missing_since, stream_url_enc, created_at) VALUES
			(8, 1, 'h', 'Film aus', 1, 'Film', 0, NULL, 'enc', 1),
			(2, 1, 'b', 'Sport', 2, 'Sport', 1, NULL, 'enc', 1),
			(3, 1, 'c', 'Nachrichten klein', 3, 'news', 1, NULL, 'enc', 1),
			(1, 1, 'a', 'Nachrichten', 4, 'News', 1, NULL, 'enc', 1),
			(4, 1, 'd', 'Ohne Gruppe', 5, NULL, 1, NULL, 'enc', 1),
			(5, 1, 'e', 'Kinder aus', 6, 'Kinder', 0, NULL, 'enc', 1),
			(6, 1, 'f', 'Doku weg', 7, 'Doku', 1, 1000, 'enc', 1),
			(9, 1, 'i', 'Film', 8, 'Film', 1, NULL, 'enc', 1),
			(7, 1, 'g', 'Musik', NULL, 'Musik', 1, NULL, 'enc', 1)`,
	} {
		mustExec(t, db.Write, q)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Up to 00107: 00108 drops columns this test checks (TestFrozenFernsehen13Migrates covers it).
	opts = testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00108")
	db, err = Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	text := func(query string) string {
		t.Helper()
		var s string
		if err := db.Read.QueryRowContext(ctx, query).Scan(&s); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return s
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM goose_db_version WHERE version_id = 106 AND is_applied = 1`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
		// The order of the viewers' choice, «news» and «News» as one group named by the first.
		`SELECT group_concat(position || ':' || name || '/' || source_title, ' ') FROM (SELECT * FROM live_groups ORDER BY position)`: "0:Sport/Sport 1:news/news 2:Film/Film 3:Musik/Musik 4:Kinder/Kinder 5:Doku/Doku",
		`SELECT count(*) FROM live_groups WHERE created_at > 0`:                                                                       "6",
		// Every channel in its group, the one without group_title in none.
		`SELECT group_concat(g.name || '=' || ids, ' ') FROM (SELECT cg.group_id, group_concat(cg.channel_id, ',') AS ids
			FROM (SELECT * FROM live_channel_groups ORDER BY channel_id) AS cg GROUP BY cg.group_id) AS x
			JOIN live_groups AS g ON g.id = x.group_id ORDER BY g.position`: "Sport=2 news=1,3 Film=8,9 Musik=7 Kinder=5 Doku=6",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = 4`: "0",
		// group_title stays as the value from the source.
		`SELECT group_title FROM live_channels WHERE id = 1`: "News",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// Names and source groups are unique without case; a group made by hand has no source group.
	mustExec(t, db.Write, `INSERT INTO live_groups (id, name, position, source_title, created_at) VALUES (20, 'Eigene', 6, NULL, 1), (21, 'Zweite', 7, NULL, 1)`)
	for _, bad := range []string{
		`INSERT INTO live_groups (name, position, created_at) VALUES ('SPORT', 8, 1)`,
		`INSERT INTO live_groups (name, position, source_title, created_at) VALUES ('Anders', 8, 'FILM', 1)`,
		`INSERT INTO live_groups (name, position, created_at) VALUES ('', 8, 1)`,
		`INSERT INTO live_groups (name, position, source_title, created_at) VALUES ('Leer', 8, '', 1)`,
		`INSERT INTO live_channel_groups (channel_id, group_id) VALUES (2, 20), (2, 20)`,
		`INSERT INTO live_channel_groups (channel_id, group_id) VALUES (99, 20)`,
		`INSERT INTO live_channel_groups (channel_id, group_id) VALUES (2, 99)`,
	} {
		if _, err := db.Write.ExecContext(ctx, bad); err == nil {
			t.Errorf("%s: should be refused", bad)
		}
	}

	// A channel may be in several groups; deleting a group keeps its channels, deleting a channel
	// takes it out of its groups.
	mustExec(t, db.Write, `INSERT INTO live_channel_groups (channel_id, group_id) VALUES (2, 20), (3, 20)`)
	mustExec(t, db.Write, `DELETE FROM live_groups WHERE name = 'Sport'`)
	mustExec(t, db.Write, `DELETE FROM live_channels WHERE id = 3`)
	for query, want := range map[string]string{
		`SELECT count(*) FROM live_channels WHERE id = 2`:                                                                            "1",
		`SELECT group_concat(group_id) FROM live_channel_groups WHERE channel_id = 2`:                                                "20",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = 3`:                                                              "0",
		`SELECT group_concat(channel_id) FROM live_channel_groups WHERE group_id = (SELECT id FROM live_groups WHERE name = 'news')`: "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                              "0",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
}

// The queries of package 10 on the tables of 00106 (queries/live/groups.sql): a new group goes behind
// the last one, the lookups ignore case, the assignments add, replace and remove. Since 00108 a group
// names the source it came from, and the group of a source title stands on live_source_groups.
func TestMigration00106LiveGroupQueries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.50', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(1, 1, 'a', 'Eins', 1, 'enc', 1), (2, 1, 'b', 'Zwei', 2, 'enc', 1), (3, 1, 'c', 'Drei', 3, 'enc', 1)`,
	} {
		mustExec(t, db.Write, q)
	}
	q := liveq.New(db.Write)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	news, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: "News", OriginSourceID: sql.NullInt64{Int64: 1, Valid: true}, Now: 1})
	must(err)
	own, err := q.InsertLiveGroup(ctx, liveq.InsertLiveGroupParams{Name: "Eigene", Now: 1})
	must(err)
	if news.Position != 0 || own.Position != 1 || own.OriginSourceID.Valid {
		t.Errorf("positions %d, %d, origin %v; want 0, 1, none", news.Position, own.Position, own.OriginSourceID)
	}
	if id, err := q.LiveGroupWithName(ctx, "eigene"); err != nil || id != own.ID {
		t.Errorf("LiveGroupWithName(eigene) = %d, %v; want %d", id, err, own.ID)
	}
	sg, err := q.UpsertLiveSourceGroup(ctx, liveq.UpsertLiveSourceGroupParams{SourceID: 1, Title: "News", Chosen: 1, Now: 1})
	must(err)
	must(q.SetLiveSourceGroupTarget(ctx, liveq.SetLiveSourceGroupTargetParams{GroupID: sql.NullInt64{Int64: news.ID, Valid: true},
		GroupName: sql.NullString{String: "News", Valid: true}, ID: sg.ID}))
	if row, err := q.LiveGroupForSourceTitle(ctx, "NEWS"); err != nil || row.ID != news.ID {
		t.Errorf("LiveGroupForSourceTitle(NEWS) = %d, %v; want %d", row.ID, err, news.ID)
	}
	if _, err := q.LiveGroupForSourceTitle(ctx, "Sport"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("LiveGroupForSourceTitle(Sport) = %v; want no row", err)
	}

	n, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: news.ID, ChannelIds: []int64{1, 2, 99}})
	must(err)
	if n != 2 {
		t.Errorf("AddLiveChannelsToGroup = %d rows, want 2", n)
	}
	n, err = q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: news.ID, ChannelIds: []int64{1}})
	must(err)
	if n != 0 {
		t.Errorf("adding again = %d rows, want 0", n)
	}
	must(q.AddLiveChannelGroups(ctx, liveq.AddLiveChannelGroupsParams{ChannelID: 3, GroupIds: []int64{own.ID, news.ID, 99}}))
	must(q.ClearLiveChannelGroups(ctx, 1))
	must(q.AddLiveChannelGroups(ctx, liveq.AddLiveChannelGroupsParams{ChannelID: 1, GroupIds: []int64{own.ID}}))
	n, err = q.RemoveLiveChannelsFromGroup(ctx, liveq.RemoveLiveChannelsFromGroupParams{GroupID: news.ID, ChannelIds: []int64{2}})
	must(err)
	if n != 1 {
		t.Errorf("RemoveLiveChannelsFromGroup = %d rows, want 1", n)
	}

	// The new order: Eigene first.
	for id, pos := range map[int64]int64{own.ID: 0, news.ID: 1} {
		if n, err := q.SetLiveGroupPosition(ctx, liveq.SetLiveGroupPositionParams{Position: pos, ID: id}); err != nil || n != 1 {
			t.Fatalf("SetLiveGroupPosition(%d) = %d, %v", id, n, err)
		}
	}
	if n, err := q.RenameLiveGroup(ctx, liveq.RenameLiveGroupParams{Name: "Nachrichten", ID: news.ID}); err != nil || n != 1 {
		t.Fatalf("RenameLiveGroup = %d, %v", n, err)
	}
	groups, err := q.ListLiveGroups(ctx)
	must(err)
	var got []string
	for _, g := range groups {
		got = append(got, fmt.Sprintf("%s/%d=%d", g.Name, g.OriginSourceID.Int64, g.ChannelCount))
	}
	if want := []string{"Eigene/0=2", "Nachrichten/1=1"}; !slices.Equal(got, want) {
		t.Errorf("ListLiveGroups = %v, want %v", got, want)
	}
	pairs, err := q.ListLiveChannelGroups(ctx)
	must(err)
	if want := []liveq.ListLiveChannelGroupsRow{{ChannelID: 1, GroupID: own.ID}, {ChannelID: 3, GroupID: own.ID}, {ChannelID: 3, GroupID: news.ID}}; !slices.Equal(pairs, want) {
		t.Errorf("ListLiveChannelGroups = %v, want %v", pairs, want)
	}

	if n, err := q.DeleteLiveGroup(ctx, own.ID); err != nil || n != 1 {
		t.Fatalf("DeleteLiveGroup = %d, %v", n, err)
	}
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_channels`); got.Int64 != 3 {
		t.Errorf("channels after deleting a group = %d, want 3", got.Int64)
	}
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_channel_groups`); got.Int64 != 1 {
		t.Errorf("assignments after deleting a group = %d, want 1", got.Int64)
	}
}
