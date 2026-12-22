package live

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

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
// nothing of it can be decided, adopted or received before the saving, and afterwards the same targets
// are proposed.
func TestDraftGrants(t *testing.T) {
	const second = "https://198.51.100.8/zweite.m3u"
	f := newFakeCompanion()
	f.ifaces = []companion.Interface{{Name: "eth0", Default: true}, {Name: "eth1"}}
	e, _ := grantEnv(t, WithMulticast(f))
	a := e.answer()
	list := multicastList(0, 6) + "#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n#EXTINF:-1,Weit\nhttp://198.51.100.7/1.ts\n"
	a.set(listAddress, list)
	src := e.createList("TV7", listAddress, model.LiveSourceInput{Setup: true})
	single := e.createList("Einzeln", "udp://@239.193.0.1:5000", model.LiveSourceInput{Setup: true})
	mc, home, one := fmt.Sprintf("%d multicast", src.ID), fmt.Sprintf("%d local", src.ID), fmt.Sprintf("%d multicast", single.ID)

	refs := func(names ...string) []model.LiveEntryRef {
		t.Helper()
		var out []model.LiveEntryRef
		for _, n := range names {
			var id int64
			if err := e.db.Read.QueryRow(`SELECT id FROM live_source_entries WHERE stream_url_enc IS NOT NULL AND name = ?`, n).Scan(&id); err != nil {
				t.Fatal(n, err)
			}
			out = append(out, model.LiveEntryRef{EntryID: id})
		}
		return out
	}
	var names []string
	rows, err := e.db.Read.Query(`SELECT name FROM live_source_entries WHERE source_id = ? ORDER BY id`, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil || len(names) != 8 {
		t.Fatalf("entries %v %v", names, err)
	}
	draft := func(c model.LiveListChanges) {
		t.Helper()
		b, err := json.Marshal(model.LiveSetup{Step: model.LiveSetupNetwork, Changes: c})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.Write.Exec(`UPDATE live_sources SET setup = ? WHERE id = ?`, string(b), src.ID); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(id int64, kind string) {
		t.Helper()
		for _, decision := range []string{"grant", "refuse"} {
			if err := e.s.DecideGrants(t.Context(), model.Session{}, id, model.LiveGrantDecision{Kind: kind, Decision: decision}); !hasField(err, "kind", "no_proposal") {
				t.Fatalf("%s %s of a draft: %v", decision, kind, err)
			}
		}
	}

	// Without a choice only the channel of the single address.
	if got := proposals(t, e); len(got) != 1 || got[one] != "draft udp://239.193.0.1:5000 x1 eth0" {
		t.Fatalf("empty draft: %v", got)
	}

	// Two lists share an entry; one takes an entry out again; a missing entry, a deleted list and one
	// that does not exist bring nothing.
	var deleted int64
	if err := e.db.Write.QueryRow(`INSERT INTO live_groups (name, position, created_at) VALUES ('Alt', 1, 1) RETURNING id`).Scan(&deleted); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_source_entries SET missing_since = 1 WHERE name = ?`, names[4]); err != nil {
		t.Fatal(err)
	}
	draft(model.LiveListChanges{DeletedGroupIDs: []int64{deleted}, Lists: []model.LiveListChange{
		{LiveListKey: model.LiveListKey{Key: "a"}, Add: refs(names[0], names[1], names[2], names[4], names[7]), Remove: refs(names[1])},
		{LiveListKey: model.LiveListKey{Key: "b"}, Add: refs(names[0], "Heim")},
		{LiveListKey: model.LiveListKey{GroupID: deleted}, Add: refs(names[3])},
		{LiveListKey: model.LiveListKey{GroupID: 9999}, Add: refs(names[5])},
	}})
	want := map[string]string{one: "udp://239.193.0.1:5000 x1 eth0", home: "http://10.0.0.5:8080/a.ts x1 ",
		mc: "udp://239.192.0.0:5000 x1 udp://239.192.0.2:5000 x1 eth0"}
	before := proposals(t, e)
	for k, w := range want {
		if before[k] != "draft "+w {
			t.Errorf("%s: %q, want draft %q", k, before[k], w)
		}
	}
	if len(before) != len(want) {
		t.Fatalf("proposals %v", before)
	}

	// Nothing is decided, received or counted as open.
	refused(src.ID, model.LiveGrantMulticast)
	refused(src.ID, model.LiveGrantLocal)
	refused(single.ID, model.LiveGrantMulticast)
	if st, err := e.s.Status(t.Context()); err != nil || st.OpenGrants != 0 {
		t.Fatalf("open grants %d %v", st.OpenGrants, err)
	}
	if n := e.text(`SELECT count(*) FROM live_grants`); n != "0" || len(f.joins) != 0 {
		t.Fatalf("%s grants, joins %v", n, f.joins)
	}

	// Another source gets the group of the single address granted: the draft does not adopt it yet.
	a.set(second, "#EXTM3U\n#EXTINF:-1,Gleich\nudp://@239.193.0.1:5000\n")
	slots := 4
	other := e.createList("Zweite", second, model.LiveSourceInput{Slots: &slots})
	e.grant(other.ID, model.LiveGrantMulticast)
	if err := e.s.reloadAdopting(t.Context(), single.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.text(`SELECT count(*) FROM live_grants WHERE source_id = ?`, single.ID); n != "0" {
		t.Fatalf("a draft adopted %s grants", n)
	}
	delete(want, one)

	// What the saving does: the channels come, the drafts end.
	for _, n := range []string{names[0], names[2], names[7], "Heim"} {
		e.offerByName(n)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_sources SET setup = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 1`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{src.ID, single.ID} {
		if err := e.s.reloadAdopting(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	after := proposals(t, e)
	for k, w := range want {
		if after[k] != w {
			t.Errorf("saved, %s: %q, want %q", k, after[k], w)
		}
	}
	if len(after) != len(want) {
		t.Fatalf("saved: %v", after)
	}
	if n := e.text(`SELECT count(*) FROM live_grants WHERE source_id = ?`, single.ID); n != "1" {
		t.Fatalf("the saved single address adopted %s grants", n)
	}
	e.grant(src.ID, model.LiveGrantMulticast)
	e.grant(src.ID, model.LiveGrantLocal)
	if got := proposals(t, e); len(got) != 0 {
		t.Fatalf("after the decision: %v", got)
	}
}
