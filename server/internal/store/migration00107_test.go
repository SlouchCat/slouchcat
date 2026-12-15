package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Migration 00107 (concept 31 package 12, D1): every group is shown (hidden 0), and the channels of
// each group take positions from 0 by number (NULL last), then id, the order zapping followed so far.
func TestMigration00107LiveGroupOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(t, dir)
	opts.migrations = migrationsBefore(t, "00107")
	db, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.50', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(1, 1, 'a', 'Eins', 3, 'enc', 1), (2, 1, 'b', 'Zwei', 1, 'enc', 1), (3, 1, 'c', 'Drei', NULL, 'enc', 1),
			(4, 1, 'd', 'Vier', 2, 'enc', 1), (5, 1, 'e', 'Fünf', NULL, 'enc', 1)`,
		`INSERT INTO live_groups (id, name, position, created_at) VALUES (10, 'Sport', 0, 1), (11, 'Film', 1, 1)`,
		`INSERT INTO live_channel_groups (channel_id, group_id) VALUES (1, 10), (2, 10), (3, 10), (4, 10), (5, 10), (1, 11), (3, 11)`,
	} {
		mustExec(t, db.Write, q)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, testOptions(t, dir))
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
		`SELECT count(*) FROM goose_db_version WHERE version_id = 107 AND is_applied = 1`:                                                        "1",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                                          "0",
		`SELECT group_concat(name || '=' || hidden, ' ') FROM (SELECT * FROM live_groups ORDER BY id)`:                                           "Sport=0 Film=0",
		`SELECT group_concat(channel_id || '@' || position, ' ') FROM (SELECT * FROM live_channel_groups WHERE group_id = 10 ORDER BY position)`: "2@0 4@1 1@2 3@3 5@4",
		`SELECT group_concat(channel_id || '@' || position, ' ') FROM (SELECT * FROM live_channel_groups WHERE group_id = 11 ORDER BY position)`: "1@0 3@1",
		`SELECT count(*) FROM sqlite_master WHERE name = 'live_group_order_takeover'`:                                                            "0",
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'live_channel_groups_order'`:                                         "1",
	} {
		if got := text(query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	if _, err := db.Write.ExecContext(ctx, `UPDATE live_groups SET hidden = 2 WHERE id = 10`); err == nil {
		t.Error("hidden = 2 should be refused")
	}
}

// The queries of package 12 on the tables of 00107 (queries/live/groups.sql): a channel new to a
// group comes at its end, by number (D2); placing shifts the channels behind the place; keeping a
// set of groups keeps the place in them; hiding is stored.
func TestMigration00107LiveGroupOrderQueries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	for _, q := range []string{
		`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES (1, 'list', 'Liste', 'enc', 'http://198.51.100.50', 1, 1)`,
		`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES
			(1, 1, 'a', 'Eins', 1, 'enc', 1), (2, 1, 'b', 'Zwei', 2, 'enc', 1), (3, 1, 'c', 'Drei', 3, 'enc', 1),
			(4, 1, 'd', 'Vier', 4, 'enc', 1), (5, 1, 'e', 'Fünf', 5, 'enc', 1)`,
		`INSERT INTO live_groups (id, name, position, created_at) VALUES (10, 'Sport', 0, 1), (11, 'Film', 1, 1)`,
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
	order := func(group int64) string {
		t.Helper()
		rows, err := q.ListLiveGroupMembers(ctx, group)
		must(err)
		var parts []string
		for _, r := range rows {
			parts = append(parts, fmt.Sprintf("%d:%d@%d", r.GroupID, r.ChannelID, r.Position))
		}
		return strings.Join(parts, " ")
	}

	// In number order at the end, whatever the order of the ids; again = no row.
	n, err := q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: 10, ChannelIds: []int64{3, 1, 99}})
	must(err)
	if n != 2 {
		t.Errorf("AddLiveChannelsToGroup = %d rows, want 2", n)
	}
	n, err = q.AddLiveChannelsToGroup(ctx, liveq.AddLiveChannelsToGroupParams{GroupID: 10, ChannelIds: []int64{2, 1}})
	must(err)
	if n != 1 {
		t.Errorf("adding 2 and 1 again = %d rows, want 1", n)
	}
	if got, want := order(10), "10:1@0 10:3@1 10:2@"; !strings.HasPrefix(got, want) || strings.Count(got, " ") != 2 {
		t.Errorf("after adding = %s, want %s… (2 behind 3)", got, want)
	}
	// One channel into several groups, at the end of each.
	must(q.AddLiveChannelGroups(ctx, liveq.AddLiveChannelGroupsParams{ChannelID: 4, GroupIds: []int64{10, 11}}))
	must(q.AddLiveChannelGroups(ctx, liveq.AddLiveChannelGroupsParams{ChannelID: 5, GroupIds: []int64{11}}))
	if got := order(11); got != "11:4@0 11:5@1" {
		t.Errorf("group 11 = %s, want 11:4@0 11:5@1", got)
	}
	rows, err := q.ListLiveGroupMembers(ctx, 10)
	must(err)
	if len(rows) != 4 || rows[3].ChannelID != 4 {
		t.Fatalf("group 10 = %s, want 4 last of four", order(10))
	}

	// Place 4 in front of 3: 3 and those behind it move back.
	var at3 int64
	for _, r := range rows {
		if r.ChannelID == 3 {
			at3 = r.Position
		}
	}
	must(q.ShiftLiveGroupPositions(ctx, liveq.ShiftLiveGroupPositionsParams{Count: 1, GroupID: 10, Position: at3}))
	if n, err := q.PlaceLiveChannelInGroup(ctx, liveq.PlaceLiveChannelInGroupParams{GroupID: 10, Position: at3, ChannelID: 4}); err != nil || n != 1 {
		t.Fatalf("PlaceLiveChannelInGroup = %d, %v", n, err)
	}
	if n, err := q.PlaceLiveChannelInGroup(ctx, liveq.PlaceLiveChannelInGroupParams{GroupID: 10, Position: 0, ChannelID: 99}); err != nil || n != 0 {
		t.Errorf("an unknown channel = %d, %v; want 0 rows", n, err)
	}
	var ids []string
	for _, r := range must2(t)(q.ListLiveGroupMembers(ctx, 10)) {
		ids = append(ids, fmt.Sprint(r.ChannelID))
	}
	if got := strings.Join(ids, ","); got != "1,4,3,2" {
		t.Errorf("group 10 after placing = %s, want 1,4,3,2", got)
	}
	end, err := q.LiveGroupEndPosition(ctx, 10)
	must(err)
	if last := must2(t)(q.ListLiveGroupMembers(ctx, 10)); end != last[len(last)-1].Position+1 {
		t.Errorf("LiveGroupEndPosition = %d, want %d", end, last[len(last)-1].Position+1)
	}
	if end, err := q.LiveGroupEndPosition(ctx, 12); err != nil || end != 0 {
		t.Errorf("LiveGroupEndPosition(empty) = %d, %v; want 0", end, err)
	}
	// Every group, by group order: Sport first.
	if all := must2(t)(q.ListLiveGroupMembers(ctx, 0)); len(all) != 6 || all[0].GroupID != 10 || all[5].GroupID != 11 {
		t.Errorf("ListLiveGroupMembers(0) = %s", order(0))
	}

	// Keeping group 11 only: 4 leaves 10, keeps its place in 11.
	must(q.KeepLiveChannelGroups(ctx, liveq.KeepLiveChannelGroupsParams{ChannelID: 4, GroupIds: []int64{11}}))
	if got := order(11); got != "11:4@0 11:5@1" {
		t.Errorf("group 11 after keeping = %s, want 11:4@0 11:5@1", got)
	}
	if got := queryInt(t, db.Read, `SELECT count(*) FROM live_channel_groups WHERE channel_id = 4`); got.Int64 != 1 {
		t.Errorf("groups of 4 = %d, want 1", got.Int64)
	}

	if n, err := q.SetLiveGroupHidden(ctx, liveq.SetLiveGroupHiddenParams{Hidden: 1, ID: 11}); err != nil || n != 1 {
		t.Fatalf("SetLiveGroupHidden = %d, %v", n, err)
	}
	groups, err := q.ListLiveGroups(ctx)
	must(err)
	if len(groups) != 2 || groups[0].Hidden != 0 || groups[1].Hidden != 1 {
		t.Errorf("ListLiveGroups hidden = %+v, want Sport 0, Film 1", groups)
	}
}

// must2 fails the test on an error and returns the rows.
func must2(t *testing.T) func([]liveq.ListLiveGroupMembersRow, error) []liveq.ListLiveGroupMembersRow {
	return func(rows []liveq.ListLiveGroupMembersRow, err error) []liveq.ListLiveGroupMembersRow {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
}
