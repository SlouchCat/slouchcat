package live

import (
	"slices"
	"strings"
	"testing"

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
	if g, err := e.s.RenameGroup(ctx, news.ID, "NACHRICHTEN"); err != nil || g.Name != "NACHRICHTEN" || g.ChannelCount != 2 {
		t.Fatalf("rename: %+v %v", g, err)
	}
	if _, err := e.s.RenameGroup(ctx, news.ID, "sport"); fieldCode(err) != "name/taken" {
		t.Fatalf("rename to a taken name: %v", err)
	}
	if _, err := e.s.RenameGroup(ctx, news.ID, ""); fieldCode(err) != "name/required" {
		t.Fatalf("rename to nothing: %v", err)
	}
	if _, err := e.s.RenameGroup(ctx, 999, "Neu"); !isNotFound(err) {
		t.Fatalf("rename unknown: %v", err)
	}

	// The order takes exactly the groups there are.
	for _, ids := range [][]int64{{sport.ID}, {sport.ID, news.ID, 999}, {sport.ID, sport.ID}, {sport.ID, 999}, {}} {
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
	if want := []model.LiveGroup{{ID: sport.ID, Name: "Sport"}, {ID: news.ID, Name: "NACHRICHTEN"}}; err != nil || !slices.Equal(shown.Groups, want) {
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
