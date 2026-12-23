package live

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// proposals are the open proposals by source and kind: their targets with the channels, sorted, and
// «draft» in front of one that cannot be decided yet.
func proposals(t *testing.T, e *env) map[string]string {
	t.Helper()
	ov, err := e.s.ListGrants(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, p := range ov.Proposals {
		var items []string
		for _, i := range p.Items {
			items = append(items, fmt.Sprintf("%s://%s:%d%s x%d", i.Scheme, i.Target, i.Port, i.Path, i.Channels))
		}
		slices.SortFunc(items, cmp.Compare[string])
		s := strings.Join(items, " ") + " " + p.Interface
		if p.Draft {
			s = "draft " + s
		}
		out[fmt.Sprintf("%d %s", p.SourceID, p.Kind)] = s
	}
	return out
}

// TestDraftGrants is concept 34 section 4.5: the proposals name what the draft of a source will need;
// nothing of it can be decided, adopted or received before saveLiveLists, and afterwards the same targets
// are proposed and can be decided.
func TestDraftGrants(t *testing.T) {
	const second = "https://198.51.100.8/zweite.m3u"
	f := newFakeCompanion()
	f.ifaces = []companion.Interface{{Name: "eth0", Default: true}, {Name: "eth1"}}
	e, _ := grantEnv(t, WithMulticast(f))
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now) // without a worker: the jobs after the save wait
	ctx := t.Context()
	a := e.answer()
	a.set(listAddress, multicastList(0, 6)+"#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n#EXTINF:-1,Weit\nhttp://198.51.100.7/1.ts\n")
	src := e.createList("TV7", listAddress, model.LiveSourceInput{Setup: true})
	single := e.createList("Einzeln", "udp://@239.193.0.1:5000", model.LiveSourceInput{Setup: true})
	shared := e.createList("Geteilt", "udp://@239.193.0.2:5000", model.LiveSourceInput{Setup: true})
	mc, home := fmt.Sprintf("%d multicast", src.ID), fmt.Sprintf("%d local", src.ID)
	one, two := fmt.Sprintf("%d multicast", single.ID), fmt.Sprintf("%d multicast", shared.ID)

	var ids []int64 // the entries of src in the order of its list
	for _, v := range strings.Split(e.text(`SELECT group_concat(id) FROM (SELECT id FROM live_source_entries WHERE source_id = ? ORDER BY id)`, src.ID), ",") {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if len(ids) != 8 {
		t.Fatalf("entries %v", ids)
	}
	draft := func(id int64, c model.LiveListChanges) {
		t.Helper()
		before, err := e.s.Setup(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.SaveSetup(ctx, id, model.LiveSetup{Revision: before.Revision, Step: model.LiveSetupNetwork, Changes: c}); err != nil {
			t.Fatal(err)
		}
	}
	save := func(id int64, c model.LiveListChanges) model.LiveListsSaved {
		t.Helper()
		out, err := e.s.SaveLists(ctx, model.LiveListsSave{SourceID: id, Changes: c})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	refused := func(id int64, kind string) {
		t.Helper()
		for _, decision := range []string{decisionGrant, decisionRefuse} {
			if err := e.s.DecideGrants(ctx, model.Session{}, id, model.LiveGrantDecision{Kind: kind, Decision: decision}); !hasField(err, "kind", "no_proposal") {
				t.Fatalf("%s %s of a draft: %v", decision, kind, err)
			}
		}
	}
	expect := func(when string, want map[string]string) {
		t.Helper()
		if got := proposals(t, e); !maps.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", when, got, want)
		}
	}

	// Without a choice only the channels of the single addresses.
	want := map[string]string{one: "draft udp://239.193.0.1:5000 x1 eth0", two: "draft udp://239.193.0.2:5000 x1 eth0"}
	expect("empty drafts", want)

	// A list that was deleted after the draft named it brings nothing.
	gone, err := e.s.CreateGroup(ctx, "Alt")
	if err != nil {
		t.Fatal(err)
	}
	draft(src.ID, model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: model.LiveListKey{GroupID: gone.ID}, Add: entryRefs(ids[3])}}})
	want[mc] = "draft udp://239.192.0.3:5000 x1 eth0"
	expect("into a stored list", want)
	if _, err := e.db.Write.Exec(`DELETE FROM live_groups WHERE id = ?`, gone.ID); err != nil {
		t.Fatal(err)
	}
	delete(want, mc)
	expect("the list deleted", want)

	// Two lists share an entry; one takes an entry out again; a missing entry brings nothing.
	if _, err := e.db.Write.Exec(`UPDATE live_source_entries SET missing_since = 1 WHERE id = ?`, ids[4]); err != nil {
		t.Fatal(err)
	}
	nameA, nameB, nameC := "A", "B", "C"
	changes := model.LiveListChanges{Lists: []model.LiveListChange{
		{LiveListKey: newList("a"), Name: &nameA, Add: entryRefs(ids[0], ids[1], ids[2], ids[4], ids[7]), Remove: entryRefs(ids[1])},
		{LiveListKey: newList("b"), Name: &nameB, Add: entryRefs(ids[0], ids[6])},
	}}
	draft(src.ID, changes)
	groups, address := "udp://239.192.0.0:5000 x1 udp://239.192.0.2:5000 x1 eth0", "http://10.0.0.5:8080/a.ts x1 "
	want[mc], want[home] = "draft "+groups, "draft "+address
	expect("two lists", want)

	// Nothing is decided, received or counted as open.
	refused(src.ID, model.LiveGrantMulticast)
	refused(src.ID, model.LiveGrantLocal)
	refused(single.ID, model.LiveGrantMulticast)
	if st, err := e.s.Status(ctx); err != nil || st.OpenGrants != 0 {
		t.Fatalf("open grants %d %v", st.OpenGrants, err)
	}
	if n := e.text(`SELECT count(*) FROM live_grants`); n != "0" || len(f.joins) != 0 {
		t.Fatalf("%s grants, joins %v", n, f.joins)
	}

	// Saved, the same targets are proposed and open; the other drafts wait on.
	saved := save(src.ID, changes)
	if n := saved.NetworkOpen; len(n) != 2 || n[0].Count+n[1].Count != 3 {
		t.Fatalf("open after the save %+v", n)
	}
	want[mc], want[home] = groups, address
	expect("saved", want)
	refused(single.ID, model.LiveGrantMulticast)
	e.grant(src.ID, model.LiveGrantMulticast)
	e.grant(src.ID, model.LiveGrantLocal)
	delete(want, mc)
	delete(want, home)
	expect("decided", want)

	own := func(id int64, name *string) model.LiveListChanges {
		return model.LiveListChanges{Lists: []model.LiveListChange{{LiveListKey: newList("c"), Name: name, Add: []model.LiveEntryRef{{ChannelID: id}}}}}
	}
	save(single.ID, own(single.ChannelID, &nameC))
	want[one] = "udp://239.193.0.1:5000 x1 eth0"
	expect("single address saved", want)
	e.grant(single.ID, model.LiveGrantMulticast)
	delete(want, one)

	// Another source has the group of the last draft granted: it is adopted with the saving, not before.
	a.set(second, "#EXTM3U\n#EXTINF:-1,Gleich\nudp://@239.193.0.2:5000\n")
	slots := 4
	other := e.createList("Zweite", second, model.LiveSourceInput{Slots: &slots})
	e.grant(other.ID, model.LiveGrantMulticast)
	delete(want, two)
	expect("granted for another source", want)
	if err := e.s.reloadAdopting(ctx, shared.ID); err != nil {
		t.Fatal(err)
	}
	adopted := func() string { return e.text(`SELECT count(*) FROM live_grants WHERE source_id = ?`, shared.ID) }
	if n := adopted(); n != "0" {
		t.Fatalf("a draft adopted %s grants", n)
	}
	name := "D"
	if saved := save(shared.ID, own(shared.ChannelID, &name)); len(saved.NetworkOpen) != 0 || adopted() != "1" {
		t.Fatalf("saved: open %+v, %s adopted", saved.NetworkOpen, adopted())
	}
	expect("all saved", want)
}
