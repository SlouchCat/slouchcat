package live

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestGroupAdmin is D8 of package 10: the administrator adds, renames, orders and deletes groups;
// a name is unique without regard to case, 1 to 100 characters; the order takes only the complete
// set; deleting a group keeps its channels; the viewers' list follows at once.
func TestGroupAdmin(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 0, 2, 1)

	news, err := e.s.CreateGroup(ctx, "  Nachrichten ")
	if err != nil || news.Name != "Nachrichten" || news.ChannelCount != 0 {
		t.Fatalf("create: %+v %v", news, err)
	}
	sport, err := e.s.CreateGroup(ctx, "Sport")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"nachrichten": "name/taken", " ": "name/required",
		strings.Repeat("x", nameMaxLen+1): "name/too_long"} {
		if _, err := e.s.CreateGroup(ctx, name); fieldCode(err) != want {
			t.Errorf("create %q: %v, want %s", name, err, want)
		}
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch, AddGroupID: &news.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch[1:], AddGroupID: &sport.ID}); err != nil {
		t.Fatal(err)
	}
	if got := groupNames(t, e); got != "Nachrichten:2,Sport:1" {
		t.Fatalf("groups %s", got)
	}

	// Renaming: another case of the own name is fine, the name of another group is not.
	if g, err := e.s.UpdateGroup(ctx, news.ID, ptr("NACHRICHTEN"), nil); err != nil || g.Name != "NACHRICHTEN" || g.ChannelCount != 2 {
		t.Fatalf("rename: %+v %v", g, err)
	}
	if _, err := e.s.UpdateGroup(ctx, news.ID, ptr("sport"), nil); fieldCode(err) != "name/taken" {
		t.Fatalf("rename to a taken name: %v", err)
	}
	if _, err := e.s.UpdateGroup(ctx, news.ID, ptr(""), nil); fieldCode(err) != "name/required" {
		t.Fatalf("rename to nothing: %v", err)
	}
	if _, err := e.s.UpdateGroup(ctx, 999, ptr("Neu"), nil); !isNotFound(err) {
		t.Fatalf("rename unknown: %v", err)
	}

	// The order takes only groups there are, each once, at least one.
	for _, ids := range [][]int64{{sport.ID, news.ID, 999}, {sport.ID, sport.ID}, {sport.ID, 999}, {}} {
		if err := e.s.SetGroupOrder(ctx, ids); fieldCode(err) != "groupIds/invalid_value" {
			t.Errorf("order %v: %v", ids, err)
		}
	}
	if err := e.s.SetGroupOrder(ctx, []int64{sport.ID, news.ID}); err != nil {
		t.Fatal(err)
	}
	if got := groupNames(t, e); got != "Sport:1,NACHRICHTEN:2" {
		t.Fatalf("groups after the order %s", got)
	}
	shown, err := e.s.ListChannels(ctx, nil, viewerSession(1, 1, 10))
	if want := []model.LiveGroup{{ID: sport.ID, Name: "Sport", ChannelIDs: ch[1:]}, {ID: news.ID, Name: "NACHRICHTEN", ChannelIDs: ch}}; err != nil || !reflect.DeepEqual(shown.Groups, want) {
		t.Fatalf("viewers' groups %+v %v", shown.Groups, err)
	}
	if got := shown.Channels[1].GroupIDs; !slices.Equal(got, []int64{sport.ID, news.ID}) { // in the order of the administration
		t.Fatalf("groups of the channel %v", got)
	}

	// Deleting keeps the channels.
	if err := e.s.DeleteGroup(ctx, sport.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteGroup(ctx, sport.ID); !isNotFound(err) {
		t.Fatalf("delete twice: %v", err)
	}
	if got := groupNames(t, e); got != "NACHRICHTEN:2" {
		t.Fatalf("groups after deleting %s", got)
	}
	shown, err = e.s.ListChannels(ctx, nil, viewerSession(1, 1, 10))
	if err != nil || len(shown.Channels) != 2 || !slices.Equal(shown.Channels[1].GroupIDs, []int64{news.ID}) {
		t.Fatalf("channels after deleting %+v %v", shown, err)
	}
}

// TestGroupLimit: at most groupsMax groups (too_many_groups); a sync beyond it leaves a new channel
// without a group instead of failing.
func TestGroupLimit(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	if _, err := e.db.Write.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO live_groups (name, position, created_at) SELECT 'G' || i, i - 1, 1 FROM n`, groupsMax); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateGroup(t.Context(), "Eine zu viel"); fieldCode(err) != "name/too_many_groups" {
		t.Fatalf("beyond the limit: %v", err)
	}
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if src.ChannelCount != 5 {
		t.Fatalf("source %+v", src)
	}
	var n int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_channel_groups`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("assignments beyond the limit: %d %v", n, err)
	}
}

// groupOrder lists the channels of a group as the administration sees them, in its order.
func groupOrder(t *testing.T, e *env, group int64) []int64 {
	t.Helper()
	list, err := e.s.ListGroupChannels(t.Context(), group)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids
}

// viewerGroups lists the viewers' groups as id:channels in order.
func viewerGroups(t *testing.T, e *env) map[int64][]int64 {
	t.Helper()
	shown, err := e.s.ListChannels(t.Context(), nil, viewerSession(1, 1, 10))
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64][]int64{}
	for _, g := range shown.Groups {
		out[g.ID] = g.ChannelIDs
	}
	return out
}

// TestGroupPlace is D2, D6 and D8 of package 12: a channel new to a group comes at its end; placing
// puts channels in front of another or at the end, orders within a group and moves between two
// groups; the viewers' ring of a group follows that order, «Alle» stays by number; keeping a group
// in updateLiveChannel keeps the place; an unknown group is 404, a place outside the group 422.
func TestGroupPlace(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 0, 5, 1) // numbers rise with the ids
	a, err := e.s.CreateGroup(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.s.CreateGroup(ctx, "B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{ch[3], ch[0], ch[2]}, AddGroupID: &a.ID}); err != nil {
		t.Fatal(err)
	}
	if got, want := groupOrder(t, e, a.ID), []int64{ch[0], ch[2], ch[3]}; !slices.Equal(got, want) {
		t.Fatalf("added by number: %v, want %v", got, want)
	}
	if _, err := e.s.UpdateChannel(ctx, ch[1], model.LiveChannelInput{GroupIDs: &[]int64{a.ID}}); err != nil {
		t.Fatal(err)
	}
	if got, want := groupOrder(t, e, a.ID), []int64{ch[0], ch[2], ch[3], ch[1]}; !slices.Equal(got, want) {
		t.Fatalf("a new member at the end: %v, want %v", got, want)
	}

	place := func(group int64, in model.LiveGroupPlace) {
		t.Helper()
		if err := e.s.PlaceGroupChannels(ctx, group, in); err != nil {
			t.Fatalf("place %+v: %v", in, err)
		}
	}
	// Ordering: 1 and 3 in front of 0; then 2 to the end.
	place(a.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[1], ch[3]}, Before: ch[0], From: a.ID})
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[3], ch[0], ch[2]}; !slices.Equal(got, want) {
		t.Fatalf("ordered: %v, want %v", got, want)
	}
	place(a.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[2]}})
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[3], ch[0], ch[2]}; !slices.Equal(got, want) {
		t.Fatalf("to the end: %v, want %v", got, want)
	}
	// In front of a channel of the selection: in front of the next one that is not.
	place(a.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[2], ch[3]}, Before: ch[3]})
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[2], ch[3], ch[0]}; !slices.Equal(got, want) {
		t.Fatalf("in front of the selection: %v, want %v", got, want)
	}
	// Keeping group a in updateLiveChannel keeps the place; adding b puts it at b's end.
	if _, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{GroupIDs: &[]int64{a.ID, b.ID}}); err != nil {
		t.Fatal(err)
	}
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[2], ch[3], ch[0]}; !slices.Equal(got, want) {
		t.Fatalf("after keeping a: %v, want %v", got, want)
	}
	// Adding to b without leaving a, in front of ch[2]; then moving ch[0] from a to b's end.
	place(b.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[4], 999}, Before: ch[2]})
	place(b.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[0]}, From: a.ID})
	if got, want := groupOrder(t, e, b.ID), []int64{ch[4], ch[2], ch[0]}; !slices.Equal(got, want) {
		t.Fatalf("b: %v, want %v", got, want)
	}
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[2], ch[3]}; !slices.Equal(got, want) {
		t.Fatalf("a after the move: %v, want %v", got, want)
	}

	// The viewers: each group in its order, «Alle» by number.
	groups := viewerGroups(t, e)
	if !slices.Equal(groups[a.ID], []int64{ch[1], ch[2], ch[3]}) || !slices.Equal(groups[b.ID], []int64{ch[4], ch[2], ch[0]}) {
		t.Fatalf("viewers' groups %v", groups)
	}
	shown, err := e.s.ListChannels(ctx, nil, viewerSession(1, 1, 10))
	if err != nil || len(shown.Channels) != 5 || shown.Channels[0].ID != ch[0] || shown.Channels[4].ID != ch[4] {
		t.Fatalf("«Alle» %+v %v", shown.Channels, err)
	}

	// Refusals.
	many := make([]int64, placeMax+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for _, tc := range []struct {
		group int64
		in    model.LiveGroupPlace
		want  string
	}{
		{a.ID, model.LiveGroupPlace{}, "channelIds/invalid_value"},
		{a.ID, model.LiveGroupPlace{ChannelIDs: many}, "channelIds/invalid_value"},
		{a.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[0]}, Before: ch[4]}, "beforeChannelId/invalid_value"},
	} {
		if err := e.s.PlaceGroupChannels(ctx, tc.group, tc.in); fieldCode(err) != tc.want {
			t.Errorf("place %d %+v: %v, want %s", tc.group, tc.in.Before, err, tc.want)
		}
	}
	if err := e.s.PlaceGroupChannels(ctx, 999, model.LiveGroupPlace{ChannelIDs: []int64{ch[0]}}); !isNotFound(err) {
		t.Errorf("unknown group: %v", err)
	}
	if err := e.s.PlaceGroupChannels(ctx, a.ID, model.LiveGroupPlace{ChannelIDs: []int64{ch[0]}, From: 999}); !isNotFound(err) {
		t.Errorf("unknown fromGroupId: %v", err)
	}
	if _, err := e.s.ListGroupChannels(ctx, 999); !isNotFound(err) {
		t.Errorf("list of an unknown group: %v", err)
	}
	if got, want := groupOrder(t, e, a.ID), []int64{ch[1], ch[2], ch[3]}; !slices.Equal(got, want) {
		t.Fatalf("a after the refusals: %v, want %v", got, want)
	}
}

// TestGroupHidden is D3, D5 and D8 of package 12: a hidden group leaves the viewers' list and every
// groupIds; a channel only in hidden groups is off (groupHidden, filter disabled) and refused, one
// also in a shown group stays; a new channel of a hidden group is off; showing restores everything.
func TestGroupHidden(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	ch := e.insertChannels(model.LiveSourceList, 0, 3, 1)
	hid, err := e.s.CreateGroup(ctx, "Verborgen")
	if err != nil {
		t.Fatal(err)
	}
	shown, err := e.s.CreateGroup(ctx, "Sichtbar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch[:2], AddGroupID: &hid.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ch[1:2], AddGroupID: &shown.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateGroup(ctx, hid.ID, nil, nil); fieldCode(err) != "name/required" {
		t.Fatalf("update without a field: %v", err)
	}
	if _, err := e.s.UpdateGroup(ctx, 999, nil, ptr(true)); !isNotFound(err) {
		t.Fatalf("hide unknown: %v", err)
	}
	g, err := e.s.UpdateGroup(ctx, hid.ID, nil, ptr(true))
	if err != nil || !g.Hidden || g.Name != "Verborgen" || g.ChannelCount != 2 {
		t.Fatalf("hide: %+v %v", g, err)
	}

	list, err := e.s.ListChannels(ctx, nil, viewerSession(1, 1, 10))
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range list.Channels {
		ids = append(ids, c.ID)
		if slices.Contains(c.GroupIDs, hid.ID) {
			t.Errorf("channel %d names the hidden group", c.ID)
		}
	}
	if !slices.Equal(ids, ch[1:]) || len(list.Groups) != 1 || list.Groups[0].ID != shown.ID {
		t.Fatalf("viewers: channels %v, groups %+v", ids, list.Groups)
	}
	if c := e.s.channelOf(ch[0]); c == nil || c.enabled {
		t.Fatalf("channel only in the hidden group is on: %+v", c)
	}

	admin, err := e.adminChannels(model.LiveAdminChannelFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range admin {
		if want := c.ID == ch[0]; c.GroupHidden != want || !c.Enabled {
			t.Errorf("channel %d: groupHidden %v, enabled %v", c.ID, c.GroupHidden, c.Enabled)
		}
	}
	for state, want := range map[string]int{model.LiveChannelStateOn: 2, model.LiveChannelStateHidden: 1} {
		if got, err := e.adminChannels(model.LiveAdminChannelFilter{States: []string{state}}); err != nil || len(got) != want {
			t.Errorf("state %s: %d, want %d (%v)", state, len(got), want, err)
		}
	}

	// A channel newly in the hidden group only is off too.
	if _, err := e.s.UpdateChannel(ctx, ch[2], model.LiveChannelInput{GroupIDs: &[]int64{hid.ID}}); err != nil {
		t.Fatal(err)
	}
	if c := e.s.channelOf(ch[2]); c.enabled {
		t.Fatal("a new channel of the hidden group is on")
	}

	if g, err := e.s.UpdateGroup(ctx, hid.ID, nil, ptr(false)); err != nil || g.Hidden {
		t.Fatalf("show: %+v %v", g, err)
	}
	groups := viewerGroups(t, e)
	if !slices.Equal(groups[hid.ID], []int64{ch[0], ch[1], ch[2]}) || !slices.Equal(groups[shown.ID], []int64{ch[1]}) {
		t.Fatalf("after showing: %v", groups)
	}
	if got, _ := e.s.ListGroups(ctx); len(got) != 2 || got[0].Hidden || got[1].Hidden {
		t.Fatalf("groups after showing %+v", got)
	}
}

// TestOffEndsAtOnce is D9 of package 12: switching a channel off ends its fetch at once, hiding its
// only group ends its pause at once, both without waiting for the recheck.
func TestOffEndsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.seedViewer() // the recheck keeps the session: only the change ends the fetch
		ctx := t.Context()
		viewer := viewerSession(1, 1, 10)
		ended := func(f *fetch, what string) {
			t.Helper()
			select {
			case err := <-f.done:
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			case <-time.After(time.Second):
				t.Fatalf("%s: the fetch runs on", what)
			}
		}

		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.s.UpdateChannel(ctx, e.ch, model.LiveChannelInput{Enabled: ptr(false)}); err != nil {
			t.Fatal(err)
		}
		ended(f, "switched off")
		settle()
		if n := e.receptions(); n != 0 {
			t.Fatalf("%d receptions after switching off", n)
		}

		if _, err := e.s.UpdateChannel(ctx, e.ch, model.LiveChannelInput{Enabled: ptr(true)}); err != nil {
			t.Fatal(err)
		}
		g, err := e.s.CreateGroup(ctx, "Nur eine")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{e.ch}, AddGroupID: &g.ID}); err != nil {
			t.Fatal(err)
		}
		f = e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, e.ch, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		f.stop(t)
		settle()
		if e.s.pauseOf(playerKey{1, "phone"}, e.ch) == nil {
			t.Fatal("no pause")
		}
		if _, err := e.s.UpdateGroup(ctx, g.ID, nil, ptr(true)); err != nil {
			t.Fatal(err)
		}
		settle()
		if got := e.spools(); len(got) != 0 || e.receptions() != 0 || e.s.pauseOf(playerKey{1, "phone"}, e.ch) != nil {
			t.Fatalf("after hiding the group: %v, %d receptions", got, e.receptions())
		}
	})
}

// TestGroupOrderWithANewGroup: a group the order leaves out, such as one a sync made after the
// administration read the list, goes behind the named groups instead of refusing the order.
func TestGroupOrderWithANewGroup(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	var ids []int64
	for _, name := range []string{"A", "B", "C", "Neu"} {
		g, err := e.s.CreateGroup(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, g.ID)
	}
	if err := e.s.SetGroupOrder(ctx, []int64{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatalf("order without the new group: %v", err)
	}
	if got := groupNames(t, e); got != "C:0,A:0,B:0,Neu:0" {
		t.Fatalf("groups %s", got)
	}
}
