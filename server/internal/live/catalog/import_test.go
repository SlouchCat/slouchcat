package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
)

const streamBase = "http://stream.example.invalid"

// TestImportKeepsIdentityAndHandData covers AK-L-022 and AK-L-047: a second version with changed
// addresses, names in other case, a new order, 5 missing, 5 new and 2 doubles keeps the ids,
// favourites, numbers and hand names of the 45 that stay; the missing ones are marked, never
// deleted; doubles give one channel; new channels follow the setting of the source.
func TestImportKeepsIdentityAndHandData(t *testing.T) {
	h := newHarness(t)
	u := h.put("/list.m3u", m3u(streamBase, 50, nil))
	src := h.createURLSource("Liste", u)
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["new"] != 50 {
		t.Fatalf("first import %+v", im)
	}
	before := h.channelIDs(src.ID)
	p := h.profile(1)
	for i, tvg := range []string{"s001.invalid", "s002.invalid", "s010.invalid"} {
		h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, ?, 0)`, p, before[tvg], i)
	}
	if _, err := h.svc.UpdateChannel(h.ctx, before["s003.invalid"], model.LiveChannelUpdate{Name: ptr("Mein Name"), Number: ptr(333)}); err != nil {
		t.Fatal(err)
	}
	numbers := func() map[int64]int64 {
		out := map[int64]int64{}
		h.rows(`SELECT id, coalesce(number, 0) FROM live_channels`, func(v []any) { out[v[0].(int64)] = v[1].(int64) })
		return out
	}
	numBefore := numbers()

	// Second version: entries 46-50 gone, 51-55 new, every address and the case of every name
	// changed, reversed order, two doubles of 51.
	second := m3u(streamBase, 55, func(i int, name, tvg, path *string) bool {
		*name = strings.ToUpper(*name)
		*path = fmt.Sprintf("/neu/%d.ts", i)
		return i <= 45 || i > 50
	})
	lines := strings.Split(strings.TrimPrefix(second, "#EXTM3U\n"), "\n")
	var rev []string
	for i := len(lines) - 3; i >= 0; i -= 2 {
		rev = append(rev, lines[i], lines[i+1])
	}
	rev = append(rev, lines[len(lines)-3], lines[len(lines)-2]) // a double of the last entry
	rev = append(rev, lines[len(lines)-3], lines[len(lines)-2])
	h.put("/list.m3u", "#EXTM3U\n"+strings.Join(rev, "\n")+"\n")
	// Every name changes: the guard of stage 1b would hold the run (TestHeldListChangesNothing).
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	im := h.runImport(src.ID)
	if im.Outcome != "ok" || im.Counts["new"] != 5 || im.Counts["missing"] != 5 || im.Counts["duplicates"] != 2 || im.Counts["changed"] != 45 {
		t.Fatalf("second import %+v", im)
	}
	after := h.channelIDs(src.ID)
	for i := 1; i <= 45; i++ {
		tvg := fmt.Sprintf("s%03d.invalid", i)
		if after[tvg] != before[tvg] {
			t.Errorf("%s: channel %d became %d", tvg, before[tvg], after[tvg])
		}
	}
	if n := h.count(`SELECT count(*) FROM live_favorites`); n != 3 {
		t.Errorf("%d favourites, want 3", n)
	}
	numAfter := numbers()
	for id, n := range numBefore {
		if numAfter[id] != n {
			t.Errorf("channel %d number %d became %d", id, n, numAfter[id])
		}
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE name = 'Mein Name' AND number = 333`); n != 1 {
		t.Error("hand name or number lost")
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND name = 'SENDER 004'`, before["s004.invalid"]); n != 1 {
		t.Error("an unlocked name did not follow the source")
	}
	missing := h.count(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL AND deleted_at IS NULL`)
	if missing != 5 || h.count(`SELECT count(*) FROM live_channels`) != 55 {
		t.Errorf("missing %d of %d channels", missing, h.count(`SELECT count(*) FROM live_channels`))
	}
	if h.count(`SELECT count(*) FROM live_visible_channels`) != 50 {
		t.Errorf("%d visible channels, want 50", h.count(`SELECT count(*) FROM live_visible_channels`))
	}

	// A missing channel comes back with its id when the entry returns (03 DR-16).
	h.put("/list.m3u", m3u(streamBase, 50, nil))
	h.runImport(src.ID)
	if back := h.channelIDs(src.ID); back["s047.invalid"] != before["s047.invalid"] ||
		h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND missing_since IS NULL`, before["s047.invalid"]) != 1 {
		t.Error("a returning entry did not bring its channel back")
	}
}

// TestImportNewChannelsDisabled: with «Neue Sender sofort anbieten» off new channels come
// disabled and have the status "new" (DR-16).
func TestImportNewChannelsDisabled(t *testing.T) {
	h := newHarness(t)
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Aus"),
		URL: ptr(h.put("/l.m3u", m3u(streamBase, 3, nil))), NewChannelsEnabled: ptr(false), TakeNumbers: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(src.ID)
	page, err := h.svc.AdminChannels(h.ctx, model.AdminLiveChannelQuery{Statuses: []string{"new"}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || h.count(`SELECT count(*) FROM live_visible_channels`) != 0 || h.count(`SELECT count(*) FROM live_channels WHERE number IS NOT NULL`) != 0 {
		t.Errorf("new %d, visible %d", page.Total, h.count(`SELECT count(*) FROM live_visible_channels`))
	}
}

// TestIdentityStages is the table of AK-L-048: which change keeps a channel and which gives a
// new one (07 7.1 with the counter-check RD-02).
func TestIdentityStages(t *testing.T) {
	type entry struct{ name, tvg, path, group string }
	base := entry{"Sender Eins", "eins.invalid", "/a.ts", "G"}
	cases := []struct {
		name     string
		next     entry
		keep     bool
		conflict bool // RD-02: not applied, reported as identity_conflict
	}{
		{"same entry", base, true, false},
		{"name in other case", entry{"SENDER EINS", "eins.invalid", "/a.ts", "G"}, true, false},
		{"new address, same tvg-id", entry{"Sender Eins", "eins.invalid", "/b.ts", "G"}, true, false},
		{"new tvg-id, same address", entry{"Sender Eins", "anders.invalid", "/a.ts", "G"}, true, false},
		{"tvg-id missing, same address", entry{"Sender Eins", "", "/a.ts", "G"}, true, false},
		{"tvg-id missing, new address, same name", entry{"Sender Eins", "", "/b.ts", "G"}, true, false},
		{"new name and address, same tvg-id", entry{"Ganz Anders", "eins.invalid", "/b.ts", "G"}, true, true},
		{"new name, same address", entry{"Ganz Anders", "eins.invalid", "/a.ts", "G"}, true, false},
		{"token in the query only", entry{"Sender Eins", "eins.invalid", "/a.ts?token=FAKE", "G"}, true, false},
		{"everything new", entry{"Ganz Anders", "anders.invalid", "/b.ts", "H"}, false, false},
	}
	line := func(e entry) string {
		return fmt.Sprintf("#EXTM3U\n#EXTINF:-1 tvg-id=%q group-title=%q,%s\n%s%s\n", e.tvg, e.group, e.name, streamBase, e.path)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			src := h.createURLSource("Q", h.put("/l.m3u", line(base)))
			h.runImport(src.ID)
			var first int64
			_ = h.db.Read.QueryRow(`SELECT id FROM live_channels`).Scan(&first)
			h.put("/l.m3u", line(c.next))
			im := h.runImport(src.ID)
			var now int64
			_ = h.db.Read.QueryRow(`SELECT channel_id FROM live_channel_streams WHERE missing_since IS NULL`).Scan(&now)
			if got := now == first; got != c.keep {
				t.Errorf("kept %v, want %v (counts %v)", got, c.keep, im.Counts)
			}
			items, _ := h.svc.ImportItems(h.ctx, im.ID, model.LiveImportItemQuery{Kinds: []string{itemChanged}})
			conflict := len(items.Items) == 1 && len(items.Items[0].Changes) == 1 && items.Items[0].Changes[0] == changeIdentity
			if conflict != c.conflict || (conflict && im.Counts["new"]+im.Counts["missing"] != 0) {
				t.Errorf("conflict %v, want %v (counts %v)", conflict, c.conflict, im.Counts)
			}
		})
	}
}

// TestImportRenumberedNothingMoves (AK-L-323, RD-02): the provider renumbers 20 Xtream streams
// (ids swapped in pairs, names unchanged): every channel keeps its id and its favourite. When the
// names change too, the entries are held as identity_conflict and nothing moves.
func TestImportRenumberedNothingMoves(t *testing.T) {
	h := newHarness(t)
	type st struct {
		id   int
		name string
	}
	list := make([]st, 20)
	for i := range list {
		list[i] = st{id: 100 + i, name: fmt.Sprintf("Kanal %02d", i)}
	}
	p := &fakePanel{login: `{"user_info":{"auth":1}}`, categories: `[{"category_id":"1","category_name":"Alle"}]`}
	render := func() {
		var b strings.Builder
		b.WriteString("[")
		for i, s := range list {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"num":%d,"name":%q,"stream_type":"live","stream_id":%d,"category_id":"1"}`, i+1, s.name, s.id)
		}
		b.WriteString("]")
		p.streams = b.String()
	}
	render()
	srv := newTestServer(t, p)
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr(srv),
		Username: ptr("FAKE-u"), Password: ptr("FAKE-p")})
	if err != nil {
		t.Fatal(err)
	}
	h.runImport(src.ID)
	byName := func() map[string]int64 {
		out := map[string]int64{}
		h.rows(`SELECT name_in_source, channel_id FROM live_channel_streams WHERE missing_since IS NULL`, func(v []any) { out[v[0].(string)] = v[1].(int64) })
		return out
	}
	before := byName()
	pr := h.profile(1)
	for i, id := range before {
		_ = i
		h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0)`, pr, id)
	}
	for i := 0; i < len(list); i += 2 {
		list[i].id, list[i+1].id = list[i+1].id, list[i].id
	}
	render()
	im := h.runImport(src.ID)
	after := byName()
	for n, id := range before {
		if after[n] != id {
			t.Errorf("%s moved from channel %d to %d", n, id, after[n])
		}
	}
	if im.Counts["new"] != 0 || im.Counts["missing"] != 0 {
		t.Errorf("renumbering %v", im.Counts)
	}
	// Ids swapped again and names changed: nothing is applied, 20 conflicts in the report.
	hash := h.tableHash()
	for i := 0; i < len(list); i += 2 {
		list[i].id, list[i+1].id = list[i+1].id, list[i].id
		list[i].name, list[i+1].name = list[i].name+" neu", list[i+1].name+" neu"
	}
	render()
	runID, err := h.svc.RunImport(h.ctx, src.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	items, err := h.svc.ImportItems(h.ctx, runID, model.LiveImportItemQuery{Kinds: []string{itemChanged}})
	if err != nil {
		t.Fatal(err)
	}
	conflicts := 0
	for _, it := range items.Items {
		if len(it.Changes) == 1 && it.Changes[0] == changeIdentity {
			conflicts++
		}
	}
	if conflicts != 20 {
		t.Errorf("%d identity conflicts, want 20", conflicts)
	}
	if h.tableHash() != hash {
		t.Error("an import with unsure identities changed channels")
	}
}

// TestImportFailuresChangeNothing (AK-L-021, AK-L-256): HTML, an empty answer, a cut file, a line
// of 10 MB, 300'000 entries and a timeout leave every table as it was, with a stable code; a valid
// list afterwards is taken normally. A list with 90 % fewer entries is held since stage 1b
// (TestHeldListChangesNothing).
func TestImportFailuresChangeNothing(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 100, nil))
	src := h.createURLSource("Liste", u)
	h.runImport(src.ID)
	p := h.profile(1)
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) SELECT ?, id, 0, 0 FROM live_channels LIMIT 10`, p)
	ids := h.channelIDs(src.ID)
	if _, err := h.svc.UpdateChannel(h.ctx, ids["s005.invalid"], model.LiveChannelUpdate{Name: ptr("Gesperrt")}); err != nil {
		t.Fatal(err)
	}
	var huge strings.Builder
	huge.WriteString("#EXTM3U\n")
	for i := range 300_000 {
		fmt.Fprintf(&huge, "#EXTINF:-1,S%d\nhttp://s.example.invalid/%d\n", i, i)
	}
	hash := h.tableHash()
	for _, c := range []struct{ name, body, code string }{
		{"html", "<!DOCTYPE html><html><body>Login</body></html>", codeNotAPlaylist},
		{"empty", "", codeNotAPlaylist},
		{"cut", m3u(streamBase, 100, nil)[:3000], codeTruncated},
		{"long line", "#EXTM3U\n#EXTINF:-1," + strings.Repeat("x", 10<<20) + "\nhttp://s.example.invalid/1\n", codeLineTooLong},
		{"300000 entries", huge.String(), codeTooManyEntries},
	} {
		h.put("/l.m3u", c.body)
		im := h.runImport(src.ID)
		if im.Outcome != "failed" || im.Error != c.code {
			t.Errorf("%s: outcome %s error %q, want %s", c.name, im.Outcome, im.Error, c.code)
		}
		if got := h.tableHash(); got != hash {
			t.Errorf("%s: tables changed", c.name)
		}
		s, _ := h.svc.Source(h.ctx, src.ID)
		if s.ImportState != "failed" || s.ImportError != c.code {
			t.Errorf("%s: source state %s %s", c.name, s.ImportState, s.ImportError)
		}
	}
	// A hanging server: the deadline ends the run as timeout.
	hang := make(chan struct{})
	defer close(hang)
	slow := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{URL: ptr(slow + "/l.m3u")}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	hash = h.tableHash()
	ctx, cancel := context.WithTimeout(h.ctx, 300*time.Millisecond)
	runID, err := h.svc.RunImport(ctx, src.ID, "manual")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if im, _ := h.svc.Import(h.ctx, runID); im.Outcome != "failed" || im.Error != codeTimeout {
		t.Errorf("timeout: %+v", im)
	}
	if h.tableHash() != hash {
		t.Error("timeout: tables changed")
	}
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{URL: ptr(u)}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	h.put("/l.m3u", m3u(streamBase, 101, nil))
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["new"] != 1 {
		t.Errorf("valid list afterwards: %+v", im)
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE name = 'Gesperrt'`) != 1 {
		t.Error("lock lost")
	}
}

// TestImportTenThousandOneTransaction (AK-L-049 CI part, RD-03, R-12): 10'000 entries are
// applied in one write transaction within the limit of O-8 (2 s; the HDD measurement is gone).
func TestImportTenThousandOneTransaction(t *testing.T) {
	h := newHarness(t)
	u := h.put("/big.m3u", m3u(streamBase, 10_000, nil))
	src := h.createURLSource("Gross", u)
	im := h.runImport(src.ID)
	if im.Counts["new"] != 10_000 || h.count(`SELECT count(*) FROM live_channels`) != 10_000 {
		t.Fatalf("import %+v", im)
	}
	first := h.svc.lastApply
	if raceEnabled {
		// The race detector instruments the pure-Go SQLite and makes every statement 15 to 40
		// times slower (7.7 s with checkptr off as in task server:test): the limit is checked by
		// the runs without -race (task server:check:fast, go test of the package).
		t.Logf("write transaction under -race: %v (not measured)", first)
		return
	}
	h.put("/big.m3u", m3u(streamBase, 10_000, func(i int, name, _, _ *string) bool {
		*name += " HD"
		return true
	}))
	im = h.runImport(src.ID)
	if im.Counts["changed"] != 10_000 {
		t.Fatalf("second import %+v", im)
	}
	const limit = 2 * time.Second
	t.Logf("write transaction: first %v, update %v", first, h.svc.lastApply)
	if first > limit || h.svc.lastApply > limit {
		t.Errorf("write transaction %v / %v, limit %v", first, h.svc.lastApply, limit)
	}
	if n := h.count(`SELECT count(*) FROM live_source_import_items WHERE import_id = ?`, im.ID); n != maxImportItems {
		t.Errorf("%d items, want %d", n, maxImportItems)
	}
}

// TestApplyReadsLocksInTheTransaction (AK-L-324, RD-03): a lock set between the comparison and
// the write is kept; a fault in the middle of the write leaves every table as it was.
func TestApplyReadsLocksInTheTransaction(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 20, nil))
	src := h.createURLSource("L", u)
	h.runImport(src.ID)
	ids := h.channelIDs(src.ID)
	h.put("/l.m3u", m3u(streamBase, 20, func(_ int, name, _, _ *string) bool { *name += " neu"; return true }))
	row, err := h.svc.loadSource(h.ctx, h.svc.read, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	sp, _ := h.svc.specOf(row)
	sp.sha = ""
	lr, err := h.svc.readList(h.ctx, sp)
	if err != nil {
		t.Fatal(err)
	}
	ex, locks, favs, _ := h.svc.readState(h.ctx, src.ID)
	pl := h.svc.compare(lr.list, nil, nil, ex, locks, favs)
	h.exec(`INSERT INTO live_channel_locks (channel_id, field, locked_at) VALUES (?, 'name', 1)`, ids["s001.invalid"])
	run, srcRow, err := h.svc.startRun(h.ctx, src.ID, "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.apply(h.ctx, src.ID, srcRow.LiveSource, pl, run, nil); err != nil {
		t.Fatal(err)
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND name = 'Sender 001'`, ids["s001.invalid"]) != 1 {
		t.Error("a lock set after the comparison was overwritten")
	}
	if h.count(`SELECT count(*) FROM live_channels WHERE id = ? AND name = 'Sender 002 neu'`, ids["s002.invalid"]) != 1 {
		t.Error("an unlocked name did not follow")
	}

	// A fault in the middle of the write: nothing of the run stays. Every name changes: past the
	// guard of stage 1b (TestHeldListChangesNothing).
	h.exec(`UPDATE live_sources SET guard_incomplete = 0 WHERE id = ?`, src.ID)
	h.put("/l.m3u", m3u(streamBase, 25, func(_ int, name, _, _ *string) bool { *name += " x"; return true }))
	hash := h.tableHash()
	calls := 0
	h.svc.applyFault = func() error {
		calls++
		if calls == 10 {
			return fmt.Errorf("injected fault")
		}
		return nil
	}
	if _, err := h.svc.RunImport(h.ctx, src.ID, "manual"); err == nil {
		t.Fatal("fault not reported")
	}
	h.svc.applyFault = nil
	if h.tableHash() != hash {
		t.Error("an aborted write left changes")
	}
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["new"] != 5 {
		t.Errorf("repeat after the fault: %+v", im)
	}
}

// TestDeleteSource (AK-L-060 server part, AK-L-325 CI part, 07 10.3): the numbers of the question
// match the rows; keep leaves disabled channels with favourites, delete makes tombstones; every
// child lookup of the cascade uses an index (RD-04).
func TestDeleteSource(t *testing.T) {
	h := newHarness(t)
	a := h.createURLSource("A", h.put("/a.m3u", m3u(streamBase, 10, nil)))
	b := h.createURLSource("B", h.put("/b.m3u", m3u(streamBase, 3, func(i int, _, _, path *string) bool {
		*path = fmt.Sprintf("/b/%d.ts", i)
		return true
	})))
	h.runImport(a.ID)
	h.runImport(b.ID)
	idsA := h.channelIDs(a.ID)
	// Channel 1 of A also gets the entry 1 of B: it is no orphan of A.
	h.exec(`UPDATE live_channel_streams SET channel_id = ?, rank = 2 WHERE source_id = ? AND tvg_id = 's001.invalid'`, idsA["s001.invalid"], b.ID)
	p := h.profile(1)
	h.exec(`INSERT INTO live_favorites (profile_id, channel_id, position, created_at) VALUES (?, ?, 0, 0), (?, ?, 1, 0)`, p, idsA["s001.invalid"], p, idsA["s002.invalid"])
	got, err := h.svc.Source(h.ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Orphans != 9 || got.OrphanFavorites != 1 || got.Channels != 10 {
		t.Errorf("question numbers %+v", got)
	}
	if err := h.svc.DeleteSource(h.ctx, a.ID, false, nil); err == nil {
		t.Error("delete without confirm accepted")
	}
	var changes []SourceChange
	h.svc.OnSourceChange(func(c SourceChange) { changes = append(changes, c) })
	if err := h.svc.DeleteSource(h.ctx, a.ID, false, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || !changes[0].Removed || changes[0].SourceID != a.ID {
		t.Errorf("source change %+v", changes)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE enabled = 0 AND deleted_at IS NULL`); n != 9 {
		t.Errorf("%d disabled channels kept, want 9", n)
	}
	if h.count(`SELECT count(*) FROM live_favorites`) != 2 || h.count(`SELECT count(*) FROM live_channel_streams WHERE source_id = ?`, a.ID) != 0 {
		t.Error("keep lost favourites or left entries")
	}
	if err := h.svc.DeleteSource(h.ctx, b.ID, true, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE deleted_at IS NOT NULL AND number IS NULL`); n != 3 {
		t.Errorf("%d tombstones, want 3", n)
	}
	if h.count(`SELECT count(*) FROM live_favorites WHERE channel_id = ?`, idsA["s001.invalid"]) != 0 {
		t.Error("favourites of a tombstone stayed")
	}
	if _, err := h.db.Write.ExecContext(h.ctx, "PRAGMA foreign_key_check"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT 1 FROM live_channel_streams WHERE source_id = 1`,
		`SELECT 1 FROM live_source_headers WHERE source_id = 1`,
		`SELECT 1 FROM live_source_origins WHERE source_id = 1`,
		`SELECT 1 FROM live_source_imports WHERE source_id = 1`,
		`SELECT 1 FROM live_source_import_items WHERE stream_id = 1`,
		`SELECT 1 FROM live_source_import_items WHERE channel_id = 1`,
		`SELECT 1 FROM live_favorites WHERE channel_id = 1`,
		`SELECT 1 FROM live_recent_channels WHERE channel_id = 1`,
		`SELECT 1 FROM live_channel_categories WHERE channel_id = 1`,
		`SELECT 1 FROM live_channel_locks WHERE channel_id = 1`,
		`SELECT 1 FROM live_channel_streams WHERE channel_id = 1`,
	} {
		for _, detail := range h.plan(q) {
			if strings.HasPrefix(detail, "SCAN ") {
				t.Errorf("%s: %s", q, detail)
			}
		}
	}
}

// TestRefreshIsOneJob (AK-L-046 «jetzt aktualisieren»): two calls give one job of the type
// livetv.sources.refresh in the group livetv; a running import refuses a third.
func TestRefreshIsOneJob(t *testing.T) {
	h := newHarness(t, withQueue)
	src := h.createURLSource("Q", h.put("/l.m3u", m3u(streamBase, 3, nil)))
	a, err := h.svc.RefreshSource(h.ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.svc.RefreshSource(h.ctx, src.ID)
	if err != nil || a != b {
		t.Fatalf("two refreshes: %d, %d (%v)", a, b, err)
	}
	if n := h.count(`SELECT count(*) FROM jobs WHERE type = ? AND state = 'queued'`, JobRefresh); n != 1 {
		t.Errorf("%d queued jobs", n)
	}
	h.exec(`UPDATE live_sources SET import_state = 'running' WHERE id = ?`, src.ID)
	if _, err := h.svc.RefreshSource(h.ctx, src.ID); !errors.Is(err, model.ErrLiveImportRunning) {
		t.Errorf("refresh during an import: %v", err)
	}
	if _, err := h.svc.RunImport(h.ctx, src.ID, "manual"); !errors.Is(err, model.ErrLiveImportRunning) {
		t.Errorf("second run: %v", err)
	}
	if typ, ok := h.reg.Lookup(JobRefresh); !ok || typ.Group != "livetv" {
		t.Errorf("job type %+v", typ)
	}
}

// The kept list of a URL source (07 7.3 step 1) holds the stream addresses with their tokens: on
// disk it is sealed and bound to its source, it reads again with the key loaded anew (a restart),
// and a list of another source or a preview file does not open as this source's list (review of
// stage 1a, S9).
func TestKeptListIsSealed(t *testing.T) {
	h := newHarness(t)
	listA := m3u(streamBase, 3, func(i int, _, _, path *string) bool {
		*path = fmt.Sprintf("/live/%d.ts?token=FAKE-kept-token-%d", i, i)
		return true
	})
	a := h.createURLSource("A", h.put("/a.m3u", listA))
	b := h.createURLSource("B", h.put("/b.m3u", m3u(streamBase, 2, nil)))
	for _, id := range []int64{a.ID, b.ID} {
		if im := h.runImport(id); im.Outcome != "ok" {
			t.Fatalf("import of source %d: %+v", id, im)
		}
	}
	read := func(id int64) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(h.cache, "live", "sources", sourceFile(id)))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	fileA, fileB := read(a.ID), read(b.ID)
	if !strings.HasPrefix(fileA, "v2:") || strings.Contains(fileA, "FAKE-kept-token") || strings.Contains(fileA, "stream.example.invalid") {
		t.Errorf("kept list in the clear: %.80s", fileA)
	}
	if _, err := os.Stat(filepath.Join(h.cache, "live", "sources", sourceFile(a.ID)+".part")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("clipboard .part left behind: %v", err)
	}
	keys, err := secrets.Load(h.kdir, discardLog())
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := keys.DecryptBound(fileA, sourceListBinding(a.ID)); err != nil || plain != listA {
		t.Errorf("kept list after a restart: %v (%d of %d bytes)", err, len(plain), len(listA))
	}
	foreign := map[string]struct {
		file string
		bind secrets.Binding
	}{
		"list of another source": {fileB, sourceListBinding(a.ID)},
		"list read as a preview": {fileA, previewBinding(a.ID)},
		"list of A as B's":       {fileA, sourceListBinding(b.ID)},
	}
	for name, c := range foreign {
		if _, err := keys.DecryptBound(c.file, c.bind); !errors.Is(err, secrets.ErrCorrupt) {
			t.Errorf("%s: %v, want ErrCorrupt", name, err)
		}
	}
	// A second import of the same list compares checksums and writes nothing.
	if im := h.runImport(a.ID); im.Outcome != "unchanged" {
		t.Errorf("second import of the same list: %+v", im)
	}
	if read(a.ID) != fileA {
		t.Error("an unchanged list rewrote the kept file")
	}
}

// An error of the server itself during an import (here the cache directory of the lists cannot
// be made) ends the run as failed with «interrupted»: the source never stays «running», so the
// next import starts (review of stage 1a, finding 4).
func TestImportServerErrorEndsTheRun(t *testing.T) {
	h := newHarness(t)
	src := h.createURLSource("Liste", h.put("/l.m3u", m3u(streamBase, 10, nil)))
	blocked := filepath.Join(h.cache, "live", "sources")
	if err := os.MkdirAll(filepath.Dir(blocked), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.RunImport(h.ctx, src.ID, "manual"); err == nil {
		t.Fatal("import without its cache directory succeeded")
	}
	s, err := h.svc.Source(h.ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.ImportState != "failed" || s.ImportError != codeInterrupted {
		t.Fatalf("source after the error: %s %q, want failed %q", s.ImportState, s.ImportError, codeInterrupted)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if im := h.runImport(src.ID); im.Outcome != "ok" {
		t.Fatalf("the next import: %+v", im)
	}
}

// comparePlan reads the list of the source as a run would and returns the comparison.
func (h *harness) comparePlan(sourceID int64) *plan {
	h.t.Helper()
	row, err := h.svc.loadSource(h.ctx, h.svc.read, sourceID)
	if err != nil {
		h.t.Fatal(err)
	}
	sp, _ := h.svc.specOf(row)
	sp.sha = ""
	lr, err := h.svc.readList(h.ctx, sp)
	if err != nil {
		h.t.Fatal(err)
	}
	ex, locks, favs, err := h.svc.readState(h.ctx, sourceID)
	if err != nil {
		h.t.Fatal(err)
	}
	return h.svc.compare(lr.list, nil, nil, ex, locks, favs)
}

// TestCompareCountsStageOneRenames: the comparison counts the stage 1 hits and those of them with
// a new name (07 7.3 step 3 (b)); hits of stage 2 or 3 and new entries do not count.
func TestCompareCountsStageOneRenames(t *testing.T) {
	h := newHarness(t)
	u := h.put("/l.m3u", m3u(streamBase, 20, nil))
	src := h.createURLSource("L", u)
	h.runImport(src.ID)
	h.put("/l.m3u", m3u(streamBase, 22, func(i int, name, tvg, _ *string) bool {
		switch {
		case i <= 3:
			*name += " neu" // stage 1 (tvg-id and address), renamed
		case i <= 5:
			*tvg, *name = "", *name+" anders" // stage 2 (address), renamed: not a stage 1 hit
		}
		return true
	}))
	pl := h.comparePlan(src.ID)
	if pl.stage1 != 15+3 || pl.stage1Renamed != 3 {
		t.Errorf("stage 1 hits %d, renamed %d; want 18, 3", pl.stage1, pl.stage1Renamed)
	}
}
