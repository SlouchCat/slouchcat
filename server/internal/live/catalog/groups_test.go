package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// groupByName returns the group of that name; it fails the test without one.
func (h *harness) groupByName(name string) model.LiveGroup {
	h.t.Helper()
	gs, err := h.svc.Groups(h.ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, g := range gs {
		if g.Name == name {
			return g
		}
	}
	h.t.Fatalf("no group %q in %+v", name, gs)
	return model.LiveGroup{}
}

func (h *harness) groupMembers(groupID int64) []int64 {
	h.t.Helper()
	var out []int64
	h.rows(`SELECT channel_id FROM live_group_channels WHERE group_id = ? ORDER BY channel_id`, func(v []any) { out = append(out, v[0].(int64)) }, groupID)
	return out
}

// TestGroupsOfTheList covers the import part of AK-L-053 (LTV-006.02 to .04, 07 3.4): a list
// gives one group per group-title with its channels; a channel follows its entry to another
// group; a renamed group keeps its name, an own group and a channel with the lock groups stay as
// they are; take_groups off makes no group.
func TestGroupsOfTheList(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 25, nil))
	src := h.createURLSource("L", u)
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	gs, err := h.svc.Groups(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 3 {
		t.Fatalf("groups %+v", gs)
	}
	for i, g := range gs {
		want := 10
		if i == 2 {
			want = 5
		}
		if g.Name != fmt.Sprintf("Gruppe %d", i+1) || g.SourceID != src.ID || g.SourceName != "L" || g.SourceKey != g.Name ||
			!g.Visible || g.Position != i || g.Channels != want || g.NameLocked {
			t.Errorf("group %d %+v", i, g)
		}
	}
	g1, g2 := gs[0], gs[1]
	if page, _ := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{GroupIDs: []int64{g2.ID}}); page.Total != 10 {
		t.Errorf("filter groupId: %d", page.Total)
	}
	if d, _ := h.svc.AdminChannel(h.ctx, ids["s001.invalid"]); !slices.Equal(d.GroupIDs, []int64{g1.ID}) || d.LogoMode != "source" {
		t.Errorf("detail groups %v, logo mode %q", d.GroupIDs, d.LogoMode)
	}

	// Rename a group of the list, hide it; an own group with three channels, one named twice.
	if g, err := h.svc.UpdateGroup(h.ctx, g1.ID, model.LiveGroupWrite{Name: ptr("Schweiz"), Visible: ptr(false)}); err != nil ||
		!g.NameLocked || g.Visible || g.Name != "Schweiz" {
		t.Fatalf("rename %+v %v", g, err)
	}
	own, err := h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr(" Meine "), ChannelIDs: &[]int64{ids["s001.invalid"], ids["s011.invalid"], ids["s011.invalid"], ids["s021.invalid"]}})
	if err != nil {
		t.Fatal(err)
	}
	if own.Name != "Meine" || own.SourceID != 0 || own.Position != 3 || own.Channels != 3 || !own.Visible {
		t.Errorf("own group %+v", own)
	}
	// The editor locks the groups of the channels that join; channel 2 leaves Gruppe 1 by hand.
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s002.invalid"], model.LiveChannelUpdate{GroupIDs: &[]int64{}}); err != nil {
		t.Fatal(err)
	}

	// The next version: entry 3 moves to a new group, entry 2 to Gruppe 2, entry 11 is in
	// Gruppe 1 now (it is locked by the own group: it stays where it was).
	moved := map[int]string{2: "Gruppe 2", 3: "Neu", 11: "Gruppe 1"}
	list := "#EXTM3U\n"
	for i := 1; i <= 25; i++ {
		group := fmt.Sprintf("Gruppe %d", (i-1)/10+1)
		if m, ok := moved[i]; ok {
			group = m
		}
		list += fmt.Sprintf("#EXTINF:-1 tvg-id=\"s%03d.invalid\" tvg-chno=\"%d\" group-title=%q,Sender %03d\n%s/live/%d.ts\n", i, i, group, i, streamBase, i)
	}
	h.put("/l.m3u", list)
	if im := h.runImport(src.ID); im.Outcome != "ok" {
		t.Fatalf("second import %+v", im)
	}
	g1now := h.groupByName("Schweiz")
	if g1now.ID != g1.ID || !g1now.NameLocked || g1now.Visible {
		t.Errorf("renamed group after import %+v", g1now)
	}
	neu := h.groupByName("Neu")
	if neu.Position != 4 || !slices.Equal(h.groupMembers(neu.ID), []int64{ids["s003.invalid"]}) {
		t.Errorf("new group %+v members %v", neu, h.groupMembers(neu.ID))
	}
	in := func(g int64, ch string) bool { return slices.Contains(h.groupMembers(g), ids[ch]) }
	switch {
	case in(g1.ID, "s003.invalid"):
		t.Error("a moved entry stayed in its old group")
	case in(g1.ID, "s002.invalid") || in(g2.ID, "s002.invalid"):
		t.Error("the import changed the groups of a locked channel")
	case !in(g2.ID, "s011.invalid") || in(g1.ID, "s011.invalid"):
		t.Error("the import changed the groups of a channel locked by an own group")
	}
	if got := h.groupMembers(own.ID); !slices.Equal(got, []int64{ids["s001.invalid"], ids["s011.invalid"], ids["s021.invalid"]}) {
		t.Errorf("the import changed an own group: %v", got)
	}
	if n := h.count(`SELECT count(*) FROM (SELECT channel_id FROM live_group_channels GROUP BY group_id, channel_id HAVING count(*) > 1)`); n != 0 {
		t.Errorf("%d channels twice in a group", n)
	}

	// take_groups off: a second source makes no group.
	before := len(must(h.svc.Groups(h.ctx)))
	b, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("B"), TakeGroups: ptr(false),
		URL: ptr(h.put("/b.m3u", m3u(streamBase, 3, func(i int, _, tvg, path *string) bool {
			*tvg, *path = fmt.Sprintf("b%d.invalid", i), fmt.Sprintf("/b/%d.ts", i)
			return true
		})))})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(b.ID)
	if n := len(must(h.svc.Groups(h.ctx))); n != before {
		t.Errorf("take_groups off made groups: %d, want %d", n, before)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// TestGroupAdministration covers the rest of AK-L-053: an own group is created, renamed, ordered
// and deleted without deleting a channel; a group its source delivers is not deleted; an unknown
// channel or group and an incomplete order are refused; deleting the source makes its groups own
// ones in the same transaction.
func TestGroupAdministration(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("L", h.put("/l.m3u", m3u(streamBase, 12, nil)))
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	var verr *model.ValidationError
	if _, err := h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("  ")}); !errors.As(err, &verr) || verr.Fields[0].Field != "name" {
		t.Errorf("blank name: %v", err)
	}
	if _, err := h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("X"), ChannelIDs: &[]int64{99999}}); !errors.As(err, &verr) || verr.Fields[0].Code != "not_found" {
		t.Errorf("unknown channel: %v", err)
	}
	own, err := h.svc.CreateGroup(h.ctx, model.LiveGroupWrite{Name: ptr("Abend"), ChannelIDs: &[]int64{ids["s001.invalid"], ids["s002.invalid"]}})
	if err != nil {
		t.Fatal(err)
	}
	if g, err := h.svc.UpdateGroup(h.ctx, own.ID, model.LiveGroupWrite{Name: ptr("Nacht"), ChannelIDs: &[]int64{ids["s002.invalid"], ids["s003.invalid"]}}); err != nil ||
		g.Name != "Nacht" || g.NameLocked || g.Channels != 2 {
		t.Fatalf("update own %+v %v", g, err)
	}
	for _, ch := range []string{"s001.invalid", "s003.invalid"} {
		if h.count(`SELECT count(*) FROM live_channel_locks WHERE channel_id = ? AND field = 'groups'`, ids[ch]) != 1 {
			t.Errorf("%s joined or left without the lock groups", ch)
		}
	}
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s004.invalid"], model.LiveChannelUpdate{GroupIDs: &[]int64{424242}}); !errors.As(err, &verr) || verr.Fields[0].Field != "groupIds" {
		t.Errorf("unknown group: %v", err)
	}
	if _, err := h.svc.UpdateGroup(h.ctx, 424242, model.LiveGroupWrite{}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown group update: %v", err)
	}

	gs := must(h.svc.Groups(h.ctx))
	order := []int64{own.ID, gs[1].ID, gs[0].ID}
	if _, err := h.svc.SetGroupOrder(h.ctx, order[:2]); !errors.As(err, &verr) || verr.Fields[0].Field != "groupIds" {
		t.Errorf("incomplete order: %v", err)
	}
	if _, err := h.svc.SetGroupOrder(h.ctx, []int64{own.ID, own.ID, gs[0].ID}); !errors.As(err, &verr) {
		t.Errorf("order with a double: %v", err)
	}
	got, err := h.svc.SetGroupOrder(h.ctx, order)
	if err != nil {
		t.Fatal(err)
	}
	for i, g := range got {
		if g.ID != order[i] || g.Position != i {
			t.Errorf("order %d: %+v", i, g)
		}
	}

	channels := h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NULL`)
	var conflict *model.LiveConflictError
	if err := h.svc.DeleteGroup(h.ctx, gs[0].ID); !errors.As(err, &conflict) || conflict.Reason != model.LiveConflictFromSource {
		t.Errorf("delete of a delivered group: %v", err)
	}
	if err := h.svc.DeleteGroup(h.ctx, own.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.DeleteGroup(h.ctx, own.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NULL`) != channels || h.count(`SELECT count(*) FROM live_group_channels WHERE group_id = ?`, own.ID) != 0 {
		t.Error("deleting a group deleted a channel or left its memberships")
	}

	// The source no longer delivers Gruppe 2: then it may go.
	h.put("/l.m3u", m3u(streamBase, 12, func(i int, _, _, _ *string) bool { return i <= 10 }))
	h.runImport(src.ID)
	// The two missing entries still name the group: it is delivered until they are gone.
	h.exec(`DELETE FROM live_channel_streams WHERE source_id = ? AND missing_since IS NOT NULL`, src.ID)
	if err := h.svc.DeleteGroup(h.ctx, gs[1].ID); err != nil {
		t.Errorf("delete of a group no longer delivered: %v", err)
	}

	// Deleting the source keeps its groups as own groups with their channels.
	if err := h.svc.DeleteSource(h.ctx, src.ID, false, ptr(0)); err != nil {
		t.Fatal(err)
	}
	g := must(h.svc.Groups(h.ctx))
	if len(g) != 1 || g[0].SourceID != 0 || g[0].SourceKey != "" || g[0].Name != "Gruppe 1" || g[0].Channels != 10 {
		t.Errorf("groups after the source went %+v", g)
	}
	// A tombstone leaves every group.
	if err := h.svc.DeleteChannel(h.ctx, ids["s005.invalid"]); err != nil {
		t.Fatal(err)
	}
	if h.count(`SELECT count(*) FROM live_group_channels WHERE channel_id = ?`, ids["s005.invalid"]) != 0 {
		t.Error("a tombstone stayed in a group")
	}
	if n := h.count(`SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Errorf("%d foreign key violations", n)
	}
}

// TestTakeGroupsLater: turning take_groups on builds the groups of the stored entries in the same
// write, although the list stays the same (304 or the same checksum skips the import); the next
// unchanged run keeps them (review of stage 1b, finding 1).
func TestTakeGroupsLater(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 15, nil))
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("L"), URL: ptr(u), TakeGroups: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(src.ID)
	if n := h.count(`SELECT count(*) FROM live_groups`); n != 0 {
		t.Fatalf("take_groups off made %d groups", n)
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{TakeGroups: ptr(true)}, nil); err != nil {
		t.Fatal(err)
	}
	ids := h.channelIDs(src.ID)
	g1, g2 := h.groupByName("Gruppe 1"), h.groupByName("Gruppe 2")
	if len(h.groupMembers(g1.ID)) != 10 || !slices.Equal(h.groupMembers(g2.ID), []int64{ids["s011.invalid"], ids["s012.invalid"],
		ids["s013.invalid"], ids["s014.invalid"], ids["s015.invalid"]}) || g1.SourceID != src.ID {
		t.Fatalf("groups after take_groups on: %v %v", h.groupMembers(g1.ID), h.groupMembers(g2.ID))
	}
	if im := h.runImport(src.ID); im.Outcome != "unchanged" || h.count(`SELECT count(*) FROM live_group_channels`) != 15 {
		t.Errorf("the unchanged run: %s, %d memberships", im.Outcome, h.count(`SELECT count(*) FROM live_group_channels`))
	}
}

// TestNewGroupsCapped: one import creates at most maxNewGroups groups for its source and counts
// the rest in the run (security review of stage 1b, S2); the next run adds the rest.
func TestNewGroupsCapped(t *testing.T) {
	h := newHarness(t)
	const n = maxNewGroups + 3
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"g%04d.invalid\" group-title=\"G %04d\",Sender %04d\n%s/live/%d.ts\n", i, i, i, streamBase, i)
	}
	src := h.createURLSource("L", h.put("/l.m3u", b.String()))
	im := h.runImport(src.ID)
	if got := h.count(`SELECT count(*) FROM live_groups`); got != maxNewGroups || im.Counts["groupsSkipped"] != 3 {
		t.Fatalf("%d groups, counts %v", got, im.Counts)
	}
	if h.count(`SELECT count(*) FROM live_groups WHERE name IN ('G 1001', 'G 1002', 'G 1003')`) != 0 {
		t.Error("the groups beyond the cap are not the last by name")
	}
	h.exec(`UPDATE live_sources SET etag = NULL, last_modified = NULL, content_sha256 = NULL WHERE id = ?`, src.ID)
	im = h.runImport(src.ID)
	if got := h.count(`SELECT count(*) FROM live_groups`); got != n || im.Counts["groupsSkipped"] != 0 {
		t.Errorf("next run: %d groups, counts %v", got, im.Counts)
	}
	if _, ok := im.Counts["groupsSkipped"]; ok {
		t.Error("groupsSkipped without a skipped group")
	}
}
