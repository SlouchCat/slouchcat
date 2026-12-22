package live

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// guideOf is XMLTV data with a channel per line «id|name|title»: the title runs now (an hour) and
// another programme follows; without a title the channel has no programme.
func guideOf(lines ...string) string {
	var chans, progs strings.Builder
	at := func(d time.Duration) string { return time.Now().Add(d).UTC().Format("20060102150405 +0000") }
	for _, l := range lines {
		f := strings.Split(l, "|")
		fmt.Fprintf(&chans, `<channel id="%s"><display-name>%s</display-name></channel>`, f[0], f[1])
		if f[2] != "" {
			fmt.Fprintf(&progs, `<programme start="%s" stop="%s" channel="%s"><title>%s</title></programme>`, at(-30*time.Minute), at(30*time.Minute), f[0], f[2])
			fmt.Fprintf(&progs, `<programme start="%s" stop="%s" channel="%s"><title>Danach</title></programme>`, at(30*time.Minute), at(90*time.Minute), f[0])
		}
	}
	return "<tv>" + chans.String() + progs.String() + "</tv>"
}

// guideFiles answers each path with its data and an ETag; the same ETag in the request gets 304.
type guideFiles map[string]string

func (g guideFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("ETag", `"v1"`)
	if r.Header.Get("If-None-Match") == `"v1"` {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write([]byte(g[r.URL.Path]))
}

// TestMatchEntries is concept 34 section 4.4: the mapping of chosen entries before saving, by the rules
// of the load and together with the channels in television.
func TestMatchEntries(t *testing.T) {
	const listA, listB = "http://198.51.100.20/a.xml", "http://198.51.100.20/b.xml"
	files := guideFiles{
		"/a.xml": guideOf("rtl.de|RTL|Punkt 12", "sat1.a|SAT.1|Akte", "arte.a|arte|", "drei.a|3sat|Kultur"),
		"/b.xml": guideOf("rtl.de|RTL|Das Andere", "drei.b|3sat|Zeit im Bild"),
	}
	e, r := grantEnv(t, WithCacheDir(t.TempDir()))
	up := livetest.NewUpstream(files)
	t.Cleanup(up.Close)
	r.set(guideHost, guideHost, up)
	a := e.answer()
	a.set(listA, files["/a.xml"])
	a.set(listB, files["/b.xml"])
	a.set(listAddress, "#EXTM3U\n"+
		"#EXTINF:-1 tvg-id=\"rtl.de\",RTL FHD\nhttp://198.51.100.7/1.ts\n"+
		"#EXTINF:-1,SAT.1 HEVC\nhttp://198.51.100.7/2.ts\n"+
		"#EXTINF:-1 tvg-id=\"arte.a\",Arthe\nhttp://198.51.100.7/3.ts\n"+
		"#EXTINF:-1,Unbekannt\nhttp://198.51.100.7/4.ts\n"+
		"#EXTINF:-1,SAT.1 HD\nhttp://198.51.100.7/5.ts\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{Setup: true})
	single := e.createList("3sat", testAddress(1), model.LiveSourceInput{Setup: true})
	ref := func(name string) model.LiveEntryRef {
		t.Helper()
		var id int64
		if err := e.db.Read.QueryRow(`SELECT id FROM live_source_entries WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatal(name, err)
		}
		return model.LiveEntryRef{EntryID: id}
	}
	rtl, sat, arte, other := ref("RTL FHD"), ref("SAT.1 HEVC"), ref("Arthe"), ref("Unbekannt")
	refs := []model.LiveEntryRef{other, rtl, {EntryID: 9999}, sat, arte, {ChannelID: single.ChannelID}}
	// show is a match as mode, hit with its programme, pin and candidates.
	cand := func(c model.LiveEpgCandidate) string {
		out := fmt.Sprintf("%d/%s", c.EpgSourceID, c.EpgChannelID)
		if c.Now != nil {
			out += "=" + c.Now.Title
		}
		return out
	}
	match := func(guide int64) (map[model.LiveEntryRef]string, model.LiveEntryMatches) {
		t.Helper()
		got, err := e.s.MatchEntries(t.Context(), refs, nil, guide)
		if err != nil {
			t.Fatal(err)
		}
		out := map[model.LiveEntryRef]string{}
		for _, m := range got.Matches {
			s := m.Mode
			if m.Hit != nil {
				s += " " + cand(*m.Hit)
			}
			if m.Pin {
				s += " pin"
			}
			for _, c := range m.Candidates {
				s += " ?" + cand(c)
			}
			out[m.Ref] = s
		}
		return out, got
	}

	if _, got := match(0); got.NeedsLoad || got.Loading || len(got.Matches) != 5 || got.Matches[0].Ref != other || got.Matches[4].Ref.ChannelID != single.ChannelID {
		t.Fatalf("without a programme source: %+v", got)
	}
	ga := e.createList("A", listA, model.LiveSourceInput{}).ID
	if _, got := match(ga); !got.NeedsLoad {
		t.Fatal("a source never loaded needs a load")
	}
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	by, got := match(0)
	if got.NeedsLoad {
		t.Fatal("needs a load after the load")
	}
	hit := func(g int64, rest string) string { return fmt.Sprintf(rest, g) }
	for r, want := range map[model.LiveEntryRef]string{rtl: hit(ga, "id %d/rtl.de=Punkt 12"), sat: hit(ga, "name %d/sat1.a=Akte"), other: "none",
		// Rule 1 needs a programme in the next 24 hours; nothing runs on «arte».
		arte: hit(ga, "none ?%d/arte.a"), {ChannelID: single.ChannelID}: hit(ga, "name %d/drei.a=Kultur")} {
		if by[r] != want {
			t.Errorf("one source, %+v: %q, want %q", r, by[r], want)
		}
	}

	// A second source with the same id and name: neither is unique any more, the chosen source decides
	// and its hit has to be saved by hand. A hit only another source has stays what it is.
	gb := e.createList("B", listB, model.LiveSourceInput{}).ID
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if by, got = match(0); got.NeedsLoad || !strings.HasPrefix(by[rtl], "none ?") || !strings.Contains(by[rtl], hit(gb, "?%d/rtl.de=Das Andere")) ||
		!strings.Contains(by[rtl], hit(ga, "?%d/rtl.de=Punkt 12")) {
		t.Fatalf("two sources, no choice: %q", by[rtl])
	}
	by, _ = match(gb)
	if by[rtl] != hit(gb, "id %d/rtl.de=Das Andere pin") || by[sat] != hit(ga, "name %d/sat1.a=Akte") ||
		by[model.LiveEntryRef{ChannelID: single.ChannelID}] != hit(gb, "name %d/drei.b=Zeit im Bild pin") {
		t.Fatalf("source B chosen: %v", by)
	}

	// The preview is what the load maps once the channels are in television.
	e.offerByName("RTL FHD")
	e.offerByName("SAT.1 HEVC")
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET tvg_id = 'rtl.de' WHERE name = 'RTL FHD'`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if again, _ := match(gb); again[rtl] != by[rtl] || again[sat] != by[sat] {
		t.Fatalf("in television: %v, before %v", again, by)
	}
	if err := e.s.LoadGuides(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if m := e.text(`SELECT group_concat(epg_mode, ',') FROM (SELECT epg_mode FROM live_channels WHERE source_id = ? ORDER BY name)`, list.ID); m != "none,name" {
		t.Fatalf("the load mapped %s", m)
	}
	// With a channel of the same name in television the name is not unique.
	e.offerByName("SAT.1 HD")
	if by, _ = match(0); by[sat] != hit(ga, "none ?%d/sat1.a=Akte") {
		t.Fatalf("name twice: %q", by[sat])
	}

	// A mapping by hand stays, «Ohne Programm lassen» too; one whose channel is gone is matched anew.
	set := func(mode string, source any, id any) {
		t.Helper()
		if _, err := e.db.Write.Exec(`UPDATE live_channels SET epg_mode = ?, epg_source_id = ?, epg_channel_id = ? WHERE name = 'RTL FHD'`, mode, source, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		mode       string
		source, id any
		want       string
	}{
		{"manual", ga, "sat1.a", hit(ga, "manual %d/sat1.a=Akte")},
		{"manual", nil, nil, "manual"},
		{"stale", ga, "gone", hit(gb, "id %d/rtl.de=Das Andere pin")},
	} {
		set(c.mode, c.source, c.id)
		if by, _ = match(gb); by[rtl] != c.want {
			t.Errorf("%s %v: %q, want %q", c.mode, c.id, by[rtl], c.want)
		}
	}
	// What an entry kept when it left television counts as well.
	if _, err := e.db.Write.Exec(`UPDATE live_source_entries SET kept_own_name = 'Mein', kept_epg_source_id = ?, kept_epg_channel_id = 'sat1.a' WHERE id = ?`,
		ga, other.EntryID); err != nil {
		t.Fatal(err)
	}
	if by, _ = match(0); by[other] != hit(ga, "manual %d/sat1.a=Akte") {
		t.Fatalf("kept mapping: %q", by[other])
	}

	// After a restart nothing is in memory; «unchanged» brings nothing back, a load by hand does.
	e.s.guideSeen.mu.Lock()
	e.s.guideSeen.by = nil
	e.s.guideSeen.mu.Unlock()
	if err := e.s.LoadGuides(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, got = match(0); !got.NeedsLoad {
		t.Fatal("«unchanged» after a restart: no load asked for")
	}
	if err := e.s.LoadGuides(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, got = match(0); got.NeedsLoad {
		t.Fatal("still needs a load")
	}
	e.s.guideSeen.mu.Lock()
	e.s.guideSeen.by[ga].at = time.Now().Add(-nowNextSpan)
	e.s.guideSeen.mu.Unlock()
	if _, got = match(0); !got.NeedsLoad {
		t.Fatal("an old read says what runs now")
	}

	if _, err := e.s.MatchEntries(t.Context(), refs, []model.LiveEntryRef{{}}, 0); !hasField(err, "removed", "invalid_value") {
		t.Fatalf("invalid removed: %v", err)
	}
	for _, bad := range [][]model.LiveEntryRef{nil, {{}}, {{EntryID: 1, ChannelID: 1}}, make([]model.LiveEntryRef, model.LiveRefsMax+1)} {
		if _, err := e.s.MatchEntries(t.Context(), bad, nil, 0); !hasField(err, "refs", "invalid_value") {
			t.Fatalf("%d refs: %v", len(bad), err)
		}
	}
	if _, err := e.s.MatchEntries(t.Context(), refs, nil, list.ID); !hasField(err, "guideSourceId", "invalid_value") {
		t.Fatalf("a list as programme source: %v", err)
	}
}

// TestMatchEntriesAsLoad: what the step «Programm» shows is what the channels have after the change is
// saved, with the mappings of the pins, and the programme data are loaded.
func TestMatchEntriesAsLoad(t *testing.T) {
	const listA, listB = "http://198.51.100.20/a.xml", "http://198.51.100.20/b.xml"
	files := guideFiles{
		"/a.xml": guideOf("eins.a|Kanal Eins|E", "zwei.a|Zwei|Z", "drei.a|Drei|D", "vier.a|Vier|V", "vier.b|Vier|W", "heim.a|Heim|H"),
		"/b.xml": guideOf("eins.a|Eins|F", "zwei.b|Zwei|Y", "fuenf.b|Fuenf|G"),
	}
	const channels = "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"eins.a\",Erstes HD\nhttp://198.51.100.7/1.ts\n" +
		"#EXTINF:-1,Zwei HD\nhttp://198.51.100.7/2.ts\n" +
		"#EXTINF:-1,Drei HD\nhttp://198.51.100.7/3.ts\n" +
		"#EXTINF:-1,Drei FHD\nhttp://198.51.100.7/4.ts\n" +
		"#EXTINF:-1,Vier HD\nhttp://198.51.100.7/5.ts\n" +
		"#EXTINF:-1,Fuenf HD\nhttp://198.51.100.7/6.ts\n" +
		"#EXTINF:-1,Heim HD\nhttp://198.51.100.7/7.ts\n"
	for _, tc := range []struct {
		what            string
		guides          int    // how many of the two sources there are
		choice          string // the source chosen
		in, add, remove string // names by comma: in television before, put in, taken out; «Heim» is the single address
		want            string // name=mode:source/channel of those put in, * for a pin
	}{
		{"id and name", 1, "", "", "Erstes HD,Zwei HD", "", "Erstes HD=id:A/eins.a Zwei HD=name:A/zwei.a"},
		{"two channels, one name", 1, "", "", "Drei HD,Drei FHD", "", "Drei FHD=none Drei HD=none"},
		{"one of them in television", 1, "", "Drei HD", "Drei FHD", "", "Drei FHD=none"},
		{"that one taken out", 1, "", "Drei HD", "Drei FHD", "Drei HD", "Drei FHD=name:A/drei.a"},
		{"a single address taken out still counts", 1, "", "Heim", "Heim HD", "Heim", "Heim HD=none"},
		{"two programme channels, one name", 1, "", "", "Vier HD", "", "Vier HD=none"},
		{"two sources, no choice", 2, "", "", "Erstes HD,Zwei HD,Fuenf HD", "", "Erstes HD=none Fuenf HD=name:B/fuenf.b Zwei HD=none"},
		{"two sources, A", 2, "A", "", "Erstes HD,Zwei HD,Fuenf HD", "", "Erstes HD=id:A/eins.a* Fuenf HD=name:B/fuenf.b Zwei HD=name:A/zwei.a*"},
		{"two sources, B, one taken out", 2, "B", "Drei HD,Zwei HD", "Erstes HD,Drei FHD", "Drei HD", "Drei FHD=name:A/drei.a Erstes HD=id:B/eins.a*"},
	} {
		t.Run(tc.what, func(t *testing.T) {
			e, r := grantEnv(t)
			e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now) // without a worker: the loads are those below
			up := livetest.NewUpstream(files)
			t.Cleanup(up.Close)
			r.set(guideHost, guideHost, up)
			a := e.answer()
			for address, body := range map[string]string{listA: files["/a.xml"], listB: files["/b.xml"], listAddress: channels} {
				a.set(address, body)
			}
			e.createList("Liste", listAddress, model.LiveSourceInput{Choose: true})
			single := e.addSource("Heim", testAddress(1)).ChannelID
			source, nameOf := map[string]int64{}, map[int64]string{}
			for i, name := range []string{"A", "B"}[:tc.guides] {
				id := e.createList(name, []string{listA, listB}[i], model.LiveSourceInput{}).ID
				source[name], nameOf[id] = id, name
			}
			refs := func(names string) []model.LiveEntryRef {
				var out []model.LiveEntryRef
				for _, n := range strings.FieldsFunc(names, func(r rune) bool { return r == ',' }) {
					if n == "Heim" {
						out = append(out, model.LiveEntryRef{ChannelID: single})
						continue
					}
					id, err := strconv.ParseInt(e.text(`SELECT id FROM live_source_entries WHERE name = ?`, n), 10, 64)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, model.LiveEntryRef{EntryID: id})
				}
				return out
			}
			list := saveLists(t, e, model.LiveListChange{LiveListKey: newList("l"), Name: ptr("Liste"), Add: refs(tc.in)}).Created[0].GroupID
			if err := e.s.LoadGuides(t.Context(), true); err != nil {
				t.Fatal(err)
			}

			add, remove := refs(tc.add), refs(tc.remove)
			got, err := e.s.MatchEntries(t.Context(), add, remove, source[tc.choice])
			if err != nil || len(got.Matches) != len(add) {
				t.Fatalf("%+v %v", got, err)
			}
			var shown, after []string
			var pins []model.LiveEntryMapping
			for _, m := range got.Matches {
				line := e.text(`SELECT name FROM live_source_entries WHERE id = ?`, m.Ref.EntryID) + "=" + m.Mode
				if m.Hit != nil {
					line += ":" + nameOf[m.Hit.EpgSourceID] + "/" + m.Hit.EpgChannelID
				}
				if m.Pin {
					line += "*"
					pins = append(pins, model.LiveEntryMapping{Ref: m.Ref, EpgSourceID: m.Hit.EpgSourceID, EpgChannelID: m.Hit.EpgChannelID})
				}
				shown = append(shown, line)
			}
			slices.Sort(shown)
			if s := strings.Join(shown, " "); s != tc.want {
				t.Errorf("shown %s\nwant  %s", s, tc.want)
			}

			save(t, e, model.LiveListsSave{Mappings: pins, Changes: model.LiveListChanges{
				Lists: []model.LiveListChange{{LiveListKey: inList(list), Add: add, Remove: remove}}}})
			if err := e.s.LoadGuides(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			for i, m := range got.Matches {
				var name, mode, id string
				var from int64
				if err := e.db.Read.QueryRow(`SELECT name, epg_mode, coalesce(epg_source_id, 0), coalesce(epg_channel_id, '') FROM live_channels WHERE entry_id = ?`,
					m.Ref.EntryID).Scan(&name, &mode, &from, &id); err != nil {
					t.Fatal(i, err)
				}
				line := name + "=" + mode
				if m.Pin && mode == model.LiveEpgManual {
					line = name + "=" + m.Mode // by hand is what the pin asks for
				}
				if from != 0 {
					line += ":" + nameOf[from] + "/" + id
				}
				if m.Pin {
					line += "*"
				}
				after = append(after, line)
			}
			slices.Sort(after)
			if !slices.Equal(after, shown) {
				t.Errorf("after saving and loading %v\nshown before             %v", after, shown)
			}
		})
	}
}
