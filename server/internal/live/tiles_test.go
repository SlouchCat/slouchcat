package live

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// addEntries adds entries with their derived values to source 1 of listFixture.
func addEntries(t *testing.T, e *env, group int64, first int64, names ...string) {
	t.Helper()
	for i, name := range names {
		id := first + int64(i)
		dbExec(t, e, `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, prefix, quality, backup, derived,
			stream_url_enc, created_at) SELECT ?, 1, ?, ?, ?, ?, ?, ?, derived, stream_url_enc, 1 FROM live_source_entries WHERE id = 101`,
			id, fmt.Sprintf("k%d", id), group, name, namePrefix(name), nameQuality(name), boolInt(nameBackup(name)))
	}
	e.s.list.touch()
}

func search(t *testing.T, e *env, in model.LiveEntrySearch) model.LiveEntryPage {
	t.Helper()
	p, err := e.s.SearchEntries(t.Context(), 1, in)
	if err != nil {
		t.Fatalf("search %+v: %v", in, err)
	}
	return p
}

// shown returns the tiles as «entry name quality».
func shown(p model.LiveEntryPage) string {
	var out []string
	for _, tile := range p.Entries {
		out = append(out, fmt.Sprintf("%d %s [%s]", tile.Ref.EntryID, tile.Name, tile.Quality))
	}
	return strings.Join(out, ", ")
}

// TestEntryTilesQualities: the qualities of a channel are one tile with the preselected one; a backup
// and an entry of another group are tiles of their own; the quality in television goes first, and two of
// them in television stay two tiles that name each other.
func TestEntryTilesQualities(t *testing.T) {
	e := savingFixture(t)
	addEntries(t, e, 5, 511, "FR: RTL SD", "FR: RTL HD", "FR: rtl  FHD", "FR: RTL HD backup", "FR: RTL 4K")
	addEntries(t, e, 6, 520, "FR: RTL HD")
	rtl := model.LiveEntrySearch{Q: "rtl"}
	p := search(t, e, rtl)
	if got := shown(p); got != "513 FR: rtl [FHD], 514 FR: RTL HD backup [HD], 520 FR: RTL [HD]" {
		t.Fatalf("tiles: %s", got)
	}
	qualities := func(tile model.LiveEntryTile) string {
		var out []string
		for _, q := range tile.Qualities {
			out = append(out, fmt.Sprintf("%d%s:%t", q.EntryID, q.Quality, q.ChannelID != 0))
		}
		return strings.Join(out, " ")
	}
	if got := qualities(p.Entries[0]); got != "511SD:false 512HD:false 513FHD:false 5154K:false" {
		t.Fatalf("qualities: %s", got)
	}

	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(511)}, model.LiveListChange{LiveListKey: inList(10), Add: entryRefs(511)})
	p = search(t, e, rtl)
	if got := shown(p); got != "511 FR: RTL [SD], 514 FR: RTL HD backup [HD], 520 FR: RTL [HD]" {
		t.Fatalf("with SD in television: %s", got)
	}
	if tile := p.Entries[0]; tile.ChannelID == 0 || !slices.Equal(tile.GroupIDs, []int64{10, 21}) {
		t.Fatalf("the tile in television: %+v", tile)
	}

	saveLists(t, e, model.LiveListChange{LiveListKey: inList(21), Add: entryRefs(512)})
	p = search(t, e, rtl)
	if got := shown(p); got != "511 FR: RTL [SD], 512 FR: RTL [HD], 514 FR: RTL HD backup [HD], 520 FR: RTL [HD]" {
		t.Fatalf("with two in television: %s", got)
	}
	if got := qualities(p.Entries[1]); got != "511SD:true 512HD:true 513FHD:false 5154K:false" || qualities(p.Entries[0]) != got {
		t.Fatalf("qualities of both: %s", got)
	}
	// A reference to any quality finds its one tile.
	if got := shown(search(t, e, model.LiveEntrySearch{Refs: entryRefs(513, 512, 9999)})); got != "511 FR: RTL [SD], 512 FR: RTL [HD]" {
		t.Fatalf("by reference: %s", got)
	}
}

// TestSearchEntries: search, groups with counts, new, references, pages, identifiers only and the
// refusals. A missing entry comes only in television or by reference.
func TestSearchEntries(t *testing.T) {
	e := savingFixture(t)
	p := search(t, e, model.LiveEntrySearch{Limit: 2})
	if p.Total != 14 || p.Matching != 14 || len(p.Entries) != 2 || p.ListVersion != listVersion(t, e, 1) || p.Refs != nil {
		t.Fatalf("first page: %+v", p)
	}
	if tile := p.Entries[0]; tile.Name != "CH: Sport 1" || tile.SourceGroupTitle != "CH| SPORT ALPIN" || tile.ChannelID != 1001 || !tile.HasLogo {
		t.Fatalf("first tile: %+v", tile)
	}
	groups := func(p model.LiveEntryPage) string {
		var out []string
		for _, g := range p.Groups {
			out = append(out, fmt.Sprintf("%d=%d", g.ID, g.Count))
		}
		return strings.Join(out, " ")
	}
	if got := groups(p); got != "1=4 2=2 3=2 4=2 5=2 6=2" {
		t.Fatalf("groups: %s", got)
	}
	if p = search(t, e, model.LiveEntrySearch{Offset: 13}); len(p.Entries) != 1 || p.Groups != nil {
		t.Fatalf("last page: %+v", p)
	}
	if p = search(t, e, model.LiveEntrySearch{Offset: 99}); len(p.Entries) != 0 || p.Entries == nil {
		t.Fatalf("behind the end: %+v", p)
	}
	// The groups count without the chosen ones; the group is part of the search, the own name too.
	p = search(t, e, model.LiveEntrySearch{Q: "sport", SourceGroupIDs: []int64{6}})
	if got := shown(p); got != "601 IT: Sport 1 [], 602 IT: Sport 2 []" || groups(p) != "1=4 6=2" {
		t.Fatalf("sport in group 6: %s, groups %s", got, groups(p))
	}
	if got := shown(search(t, e, model.LiveEntrySearch{Q: "alpin -backup mein"})); got != "104 Mein Sport [4K]" {
		t.Fatalf("own name: %s", got)
	}
	if got := shown(search(t, e, model.LiveEntrySearch{OnlyNew: true, SourceGroupIDs: []int64{2, 3}})); got != "202 DE: Kino Zwei [], 301 UK: News 24 [], 302 UK: News +1 []" {
		t.Fatalf("new: %s", got)
	}

	if p = search(t, e, model.LiveEntrySearch{Refs: entryRefs()}); p.Matching != 0 {
		t.Fatalf("no references: %+v", p)
	}
	p = search(t, e, model.LiveEntrySearch{Refs: append(entryRefs(203, 101), singleRef)})
	if got := shown(p); got != "101 CH: Sport 1 [HD], 203 DE: Kino Drei [SD]" || !p.Entries[1].Missing {
		t.Fatalf("a missing entry by reference: %s", got)
	}
	dbExec(t, e, `UPDATE live_source_entries SET missing_since = 1 WHERE id = 201`)
	e.s.list.touch()
	if p = search(t, e, model.LiveEntrySearch{Q: "kino eins"}); p.Matching != 1 || !p.Entries[0].Missing {
		t.Fatalf("missing in television: %+v", p)
	}
	p = search(t, e, model.LiveEntrySearch{IDsOnly: true, Q: "kino"})
	if !slices.Equal(p.Refs, entryRefs(201, 202)) || p.Matching != 2 || len(p.Entries) != 0 {
		t.Fatalf("identifiers only: %+v", p)
	}

	for want, in := range map[string]model.LiveEntrySearch{
		"q/invalid_value":              {Q: strings.Repeat("a", 201)},
		"sourceGroupIds/invalid_value": {SourceGroupIDs: make([]int64, 501)},
		"theme/invalid_value":          {Theme: "klingon"},
		"refs/invalid_value":           {Refs: []model.LiveEntryRef{{}}},
		"offset/invalid_value":         {Offset: -1},
		"limit/invalid_value":          {Limit: 201},
	} {
		if _, err := e.s.SearchEntries(t.Context(), 1, in); fieldCode(err) != want {
			t.Errorf("%v, want %s", err, want)
		}
	}
	if _, err := e.s.SearchEntries(t.Context(), 2, model.LiveEntrySearch{}); !errors.Is(err, model.ErrLiveNoSourceList) {
		t.Errorf("programme data: %v", err)
	}
	if _, err := e.s.ListSuggestions(t.Context(), 9); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown source: %v", err)
	}
}

// TestSearchEntriesTooMany: «Alle n hinzufügen» gives at most 5000 references.
func TestSearchEntriesTooMany(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5001)
		INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT 1, 'm' || i, 4, 'Masse ' || i, 'x', 1 FROM n`)
	e.s.list.touch()
	if _, err := e.s.SearchEntries(t.Context(), 1, model.LiveEntrySearch{Q: "masse", IDsOnly: true}); fieldCode(err) != "idsOnly/too_many" {
		t.Fatalf("5001 tiles: %v", err)
	}
	if p := search(t, e, model.LiveEntrySearch{Q: "masse -5001", IDsOnly: true}); len(p.Refs) != 5000 {
		t.Fatalf("%d references", len(p.Refs))
	}
	if p := search(t, e, model.LiveEntrySearch{Q: "masse"}); p.Matching != 5001 || len(p.Entries) != model.LiveTilePageSize {
		t.Fatalf("a page: %d of %d", len(p.Entries), p.Matching)
	}
}

// TestSearchSingleAddress: one tile named by its channel, with its lists.
func TestSearchSingleAddress(t *testing.T) {
	e := savingFixture(t)
	saveLists(t, e, model.LiveListChange{LiveListKey: inList(20), Add: []model.LiveEntryRef{singleRef}})
	for _, c := range []struct {
		in   model.LiveEntrySearch
		hits int
	}{{model.LiveEntrySearch{}, 1}, {model.LiveEntrySearch{Q: "einz"}, 1}, {model.LiveEntrySearch{Q: "zwei"}, 0}, {model.LiveEntrySearch{OnlyNew: true}, 0},
		{model.LiveEntrySearch{Refs: []model.LiveEntryRef{singleRef}}, 1}, {model.LiveEntrySearch{Refs: entryRefs(101)}, 0},
		{model.LiveEntrySearch{Offset: 1}, 1}, {model.LiveEntrySearch{IDsOnly: true}, 1}} {
		p, err := e.s.SearchEntries(t.Context(), 3, c.in)
		if err != nil || p.Total != 1 || p.Matching != c.hits || p.ListVersion != 0 {
			t.Fatalf("%+v: %+v %v", c.in, p, err)
		}
		if len(p.Entries) == 1 && (p.Entries[0].Ref != singleRef || !slices.Equal(p.Entries[0].GroupIDs, []int64{20}) || p.Entries[0].Name != "Einzeln") {
			t.Fatalf("tile %+v", p.Entries[0])
		}
		if c.in.IDsOnly != (len(p.Refs) == 1) {
			t.Fatalf("references %+v", p.Refs)
		}
	}
}

// TestListSuggestions: every suggestion has the tiles the search finds with its theme.
func TestListSuggestions(t *testing.T) {
	e := savingFixture(t)
	list, err := e.s.ListSuggestions(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range list {
		got = append(got, fmt.Sprintf("%s=%d", g.Theme, g.Count))
		p := search(t, e, model.LiveEntrySearch{Theme: g.Theme, Limit: model.LiveListFirst})
		if p.Matching != g.Count || fmt.Sprintf("%+v", p.Entries) != fmt.Sprintf("%+v", g.Examples) {
			t.Errorf("%s: %+v, the search has %+v", g.Theme, g, p)
		}
	}
	if want := []string{"german=6", "sport=6", "news=2", "film=4", "french=2", "italian=2", "english=2"}; !slices.Equal(got, want) {
		t.Fatalf("suggestions %v, want %v", got, want)
	}
}

// TestThemes: the rules on names as providers write them.
func TestThemes(t *testing.T) {
	for _, c := range []struct{ group, name, want string }{
		{"EU | GERMANY SPORTS", "Sky Sport 1 FHD", "german sport"},
		{"DE | Kinder", "KiKA", "german kids"},
		{"de", "3+", "german"},
		{"fr", "RTS 1", "french"},
		{"EU | SWITZERLAND FR", "CH: RTS 1", "french"},
		{"Schweiz", "SRF info", "german news"},
		{"FRANCE | INFORMATIONS", "BFM TV", "news french"},
		{"TÜRKİYE SPOR", "TRT Spor", "sport turkish"},
		{"TR | BELGESEL", "TR: Belgesel", "docs turkish"},
		{"Österreich", "ORF 1", "german"},
		{"Música", "MTV España", "music"},
		{"UK| MOVIES", "Film4", "film english"},
		{"PORTUGAL", "PT: RTP 1", "portuguese"},
		{"España", "La 1", "spanish"},
		{"DE: Doku", "N24 Doku", "german docs"},
		{"", "Welt der Wunder TV", "docs"},
		{"", "WELT", "news"},
		{"", "Transport TV", ""},
		{"", "DE-LUXE TV", ""},
		{"Infos", "Lokal TV", ""},
	} {
		languages, topics := groupThemes(c.group)
		bits := entryThemes(c.name, languages, topics)
		var got []string
		for _, theme := range model.LiveThemes {
			if bits&themeBit(theme) != 0 {
				got = append(got, theme)
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%q in %q: %q, want %q", c.name, c.group, s, c.want)
		}
	}
}

// TestListMembers: every channel in the order of the list with its reference, also one switched off.
func TestListMembers(t *testing.T) {
	e := savingFixture(t)
	dbExec(t, e, `UPDATE live_channels SET enabled = 0, number = NULL WHERE id = 1002`)
	list, err := e.s.ListMembers(t.Context(), 10)
	if err != nil || len(list) != 3 {
		t.Fatalf("members: %+v %v", list, err)
	}
	want := model.LiveListMember{Ref: model.LiveEntryRef{EntryID: 101}, ChannelID: 1001, Name: "CH: Sport 1 HD", Number: 1, SourceID: 1,
		SourceName: "Anbieter", Quality: "HD", EpgMode: list[0].EpgMode, Enabled: true, HasLogo: true}
	if list[0] != want {
		t.Fatalf("first: %+v, want %+v", list[0], want)
	}
	if m := list[1]; m.Enabled || m.Number != 0 || m.HasLogo {
		t.Fatalf("switched off: %+v", m)
	}
	if m := list[2]; m.Name != "Mein Sport" || m.EpgMode != model.LiveEpgManual {
		t.Fatalf("own name: %+v", m)
	}
}
