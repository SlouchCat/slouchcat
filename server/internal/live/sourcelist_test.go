package live

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The channel list of a source in the service (concept 31 package 14.3, plan 20.3.9). Every test
// starts from listFixture, made-up rows with addresses of .example hosts:
//
//	sources       1 list «Anbieter»; 2 programme source «Programm A»; 3 single address «Einzeln» (channel 1100, number 30)
//	viewers'      10 «Sport Alpin» (from source 1): 1001, 1002, 1003; 20 «Favoriten» (own): 1004, 1005;
//	groups        21 «Kino» (from source 1): 1004
//	source groups 1 «CH| SPORT ALPIN» chosen, target 10 (no name stored); 2 «DE: Kino»; 3 «UK | News» new;
//	              4 without a title; 5 «FR: Films»; 6 «IT: Sport» new
//	entries       101 «CH: Sport 1 HD» (1001, nr 1, logo ok) · 102 «CH: Sport 2 FHD» (1002, nr 2) ·
//	              103 «CH: Sport Alpin backup» (an exception) · 104 «CH: Sport 4K» (1003, nr 3, own name
//	              «Mein Sport», kept warm, mapped by hand) · 201 «DE: Kino Eins HD» (1004, nr 10) ·
//	              202 «DE: Kino Zwei» (new, tvg-id) · 203 «DE: Kino Drei SD» (missing) · 301 «UK: News 24»
//	              (new, logo) · 302 «UK: News +1» (new) · 401 «Lokal TV» (1005, nr 20) · 402 «Lokal Zwei» ·
//	              501 «FR: Film 1» · 502 «FR: Film 2» · 601 «IT: Sport 1» (new) · 602 «IT: Sport 2» (new)
//	favourites    profile 10 «P»: 1001, 1003
//
// The derived values (prefix, quality, backup) come from the backfill at start.
func listFixture(t *testing.T, opts ...Option) *env {
	t.Helper()
	e := newEnv(t, false, opts...)
	e.seedViewer()
	seal := func(v string) string {
		t.Helper()
		s, err := e.s.keys.Encrypt(v)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at) VALUES
		(1, 'list', 'Anbieter', ?, 'http://liste.example', 1, 1), (2, 'guide', 'Programm A', ?, 'http://programm.example', 1, 1),
		(3, 'stream', 'Einzeln', ?, 'http://einzeln.example', 1, 1)`,
		seal("http://liste.example/tv.m3u"), seal("http://programm.example/epg.xml"), seal("http://einzeln.example/live.ts"))
	exec(`INSERT INTO live_groups (id, name, position, origin_source_id, created_at) VALUES
		(10, 'Sport Alpin', 0, 1, 1), (20, 'Favoriten', 1, NULL, 1), (21, 'Kino', 2, 1, 1)`)
	exec(`INSERT INTO live_source_groups (id, source_id, title, prefix, chosen, is_new, group_id, created_at) VALUES
		(1, 1, 'CH| SPORT ALPIN', 'CH', 1, 0, 10, 1), (2, 1, 'DE: Kino', 'DE', 0, 0, NULL, 1), (3, 1, 'UK | News', 'UK', 0, 1, NULL, 1),
		(4, 1, '', '', 0, 0, NULL, 1), (5, 1, 'FR: Films', 'FR', 0, 0, NULL, 1), (6, 1, 'IT: Sport', 'IT', 0, 1, NULL, 1)`)
	type entry struct {
		id, group      int64
		name           string
		isNew, missing bool
		logo           bool
		tvg            string
	}
	for _, en := range []entry{
		{101, 1, "CH: Sport 1 HD", false, false, true, ""}, {102, 1, "CH: Sport 2 FHD", false, false, false, ""},
		{103, 1, "CH: Sport Alpin backup", false, false, false, ""}, {104, 1, "CH: Sport 4K", false, false, false, ""},
		{201, 2, "DE: Kino Eins HD", false, false, false, ""}, {202, 2, "DE: Kino Zwei", true, false, false, "zwei.example"},
		{203, 2, "DE: Kino Drei SD", false, true, false, ""}, {301, 3, "UK: News 24", true, false, true, ""},
		{302, 3, "UK: News +1", true, false, false, ""}, {401, 4, "Lokal TV", false, false, false, ""},
		{402, 4, "Lokal Zwei", false, false, false, ""}, {501, 5, "FR: Film 1", false, false, false, ""},
		{502, 5, "FR: Film 2", false, false, false, ""}, {601, 6, "IT: Sport 1", true, false, false, ""},
		{602, 6, "IT: Sport 2", true, false, false, ""},
	} {
		var logo, tvg, missing any
		if en.logo {
			logo = seal("http://logos.example/" + strconv.FormatInt(en.id, 10) + ".png")
		}
		if en.tvg != "" {
			tvg = en.tvg
		}
		if en.missing { // recent: an entry missing for long is purged at start
			missing = time.Now().UnixMilli()
		}
		exec(`INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name, tvg_id, logo_url_enc, stream_url_enc,
			is_new, missing_since, created_at) VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			en.id, "k"+strconv.FormatInt(en.id, 10), en.group, en.name, tvg, logo,
			seal("http://liste.example/live/"+strconv.FormatInt(en.id, 10)+".ts"), boolInt(en.isNew), missing)
	}
	for _, c := range []struct {
		id, entry, number int64
	}{{1001, 101, 1}, {1002, 102, 2}, {1003, 104, 3}, {1004, 201, 10}, {1005, 401, 20}} {
		exec(`INSERT INTO live_channels (id, source_id, entry_id, source_key, name, number, logo_url_enc, stream_url_enc, created_at)
			SELECT ?, 1, id, source_key, name, ?, logo_url_enc, stream_url_enc, 1 FROM live_source_entries WHERE id = ?`, c.id, c.number, c.entry)
	}
	exec(`INSERT INTO live_channels (id, source_id, source_key, name, number, stream_url_enc, created_at) VALUES (1100, 3, 'stream', 'Einzeln', 30, ?, 1)`,
		seal("http://einzeln.example/live.ts"))
	exec(`UPDATE live_channels SET logo_state = 'ok', logo_hash = 'fit-1' WHERE id = 1001`)
	exec(`UPDATE live_channels SET own_name = 'Mein Sport', keep_warm = 1, epg_mode = 'manual', epg_source_id = 2,
		epg_channel_id = 'sport.example' WHERE id = 1003`)
	exec(`INSERT INTO live_channel_groups (channel_id, group_id, position) VALUES
		(1001, 10, 0), (1002, 10, 1), (1003, 10, 2), (1004, 20, 0), (1005, 20, 1), (1004, 21, 0)`)
	exec(`INSERT INTO live_favorites (profile_id, channel_id) VALUES (10, 1001), (10, 1003)`)
	e.start()
	return e
}

func dbExec(t *testing.T, e *env, query string, args ...any) {
	t.Helper()
	if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// seedRecordings adds recordings and series rules of two accounts to listFixture: four count (planned,
// waiting, running), a completed and a deleted one do not.
func seedRecordings(t *testing.T, e *env) {
	t.Helper()
	dbExec(t, e, `INSERT INTO accounts (id, email, password_hash, role, max_rating, all_libraries, created_at, updated_at, live_tv)
		VALUES (2, 'b@b.c', 'x', 'user', 18, 1, 0, 0, 1)`)
	for i, r := range []struct {
		account, channel int64
		state            string
		reason           any
		deleting         int
	}{{1, 1001, "planned", nil, 0}, {2, 1001, "recording", nil, 0}, {1, 1003, "waiting", "no_slot", 0}, {2, 1004, "planned", nil, 0},
		{1, 1002, "completed", nil, 0}, {1, 1002, "planned", nil, 1}} {
		dbExec(t, e, `INSERT INTO recordings (public_id, account_id, kind, sandbox_origin, channel_id, channel_name, home_only, air_start,
			air_end, window_start, window_end, state, reason, deleting, created_at, updated_at)
			VALUES (?, ?, 'instant', 0, ?, 'x', 0, 1, 2, 1, 2, ?, ?, ?, 1, 1)`,
			fmt.Sprintf("%026d", i), r.account, r.channel, r.state, r.reason, r.deleting)
	}
	for i, r := range [][2]int64{{1, 1003}, {2, 1004}, {1, 1005}} {
		dbExec(t, e, `INSERT INTO recording_rules (public_id, account_id, sandbox_origin, channel_id, channel_name, title, series_key, created_at,
			updated_at) VALUES (?, ?, 0, ?, 'x', 'Serie', ?, 1, 1)`, fmt.Sprintf("%026d", i), r[0], r[1], strings.Repeat("a", 32))
	}
}

// listVersion returns the list_version of a source, as the page of its channel list shows it.
func listVersion(t *testing.T, e *env, sourceID int64) int64 {
	t.Helper()
	v, err := strconv.ParseInt(sqlText(t, e, `SELECT list_version FROM live_sources WHERE id = ?`, sourceID), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// sqlText returns the one value of a query as text.
func sqlText(t *testing.T, e *env, query string, args ...any) string {
	t.Helper()
	var s string
	if err := e.db.Read.QueryRowContext(t.Context(), query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return s
}

// preview returns a page of the whole list as the steps have it.
func preview(t *testing.T, e *env, in model.LiveListQuery) model.LiveListPage {
	t.Helper()
	p, err := e.s.PreviewSourceList(t.Context(), 1, in)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	return p
}

// marks returns the mark of every entry on a page by id («in», «excepted», «out»).
func marks(p model.LiveListPage) map[int64]string {
	out := map[int64]string{}
	for _, en := range p.Entries {
		out[en.ID] = en.Mark
	}
	return out
}

// ids returns the ids of the entries of a page.
func ids(p model.LiveListPage) []int64 {
	out := []int64{}
	for _, en := range p.Entries {
		out = append(out, en.ID)
	}
	return out
}

// TestListStepsDraft: groupMode all, marked and none; mark and demark; markMatching with exceptions;
// groupModeMatching; the stored state stays as it was.
func TestListStepsDraft(t *testing.T) {
	e := listFixture(t)
	step := func(kind string, f func(*model.LiveListStep)) model.LiveListStep {
		s := model.LiveListStep{Kind: kind}
		if f != nil {
			f(&s)
		}
		return s
	}
	mode := func(group int64, m string) model.LiveListStep {
		return step(model.LiveStepGroupMode, func(s *model.LiveListStep) { s.GroupID, s.Mode = group, m })
	}
	stored := preview(t, e, model.LiveListQuery{})
	want := map[int64]string{101: "in", 102: "in", 103: "excepted", 104: "in", 201: "in", 202: "out", 203: "out", 401: "in"}
	for id, m := range want {
		if got := marks(stored)[id]; got != m {
			t.Errorf("stored mark of %d %q, want %q", id, got, m)
		}
	}
	if s := stored.Summary; s.Added != 0 || s.Removed != 0 {
		t.Fatalf("no steps: %+v", s)
	}

	for _, c := range []struct {
		name         string
		steps        []model.LiveListStep
		want         map[int64]string
		added, gone  int
		newlyChosen  []int64
		noLongerUsed []int64
	}{
		// all: chosen, every entry marked except the missing one, which cannot be marked and is no
		// exception either.
		{"group all", []model.LiveListStep{mode(2, model.LiveGroupModeAll)},
			map[int64]string{201: "in", 202: "in", 203: "out"}, 1, 0, []int64{2}, nil},
		// marked: not chosen, the marks stay; the exception is simply not marked.
		{"group marked", []model.LiveListStep{mode(1, model.LiveGroupModeMarked)},
			map[int64]string{101: "in", 103: "out", 104: "in"}, 0, 0, nil, []int64{1}},
		// none: not chosen, every entry unmarked.
		{"group none", []model.LiveListStep{mode(1, model.LiveGroupModeNone)},
			map[int64]string{101: "out", 102: "out", 103: "out", 104: "out"}, 0, 3, nil, []int64{1}},
		// demark in a chosen group: an exception; mark elsewhere: a single mark.
		{"mark and demark", []model.LiveListStep{step(model.LiveStepDemark, func(s *model.LiveListStep) { s.EntryIDs = []int64{101} }),
			step(model.LiveStepMark, func(s *model.LiveListStep) { s.EntryIDs = []int64{301, 9999} })},
			map[int64]string{101: "excepted", 301: "in"}, 1, 1, nil, nil},
		// every match of a filter, except one.
		{"mark matching", []model.LiveListStep{step(model.LiveStepMarkMatching, func(s *model.LiveListStep) {
			s.Filter, s.ExceptIDs = model.LiveChannelFilter{Prefixes: []string{"UK", "IT"}}, []int64{302}
		})}, map[int64]string{301: "in", 302: "out", 601: "in", 602: "in"}, 3, 0, nil, nil},
		// demark the matches of a search.
		{"demark matching", []model.LiveListStep{step(model.LiveStepDemarkMatching, func(s *model.LiveListStep) {
			s.Filter = model.LiveChannelFilter{Q: "sport 2"}
		})}, map[int64]string{102: "excepted", 101: "in"}, 0, 1, nil, nil},
		// «Alle n wählen» for the groups matching «Film» and «News», except group 3.
		{"group mode matching", []model.LiveListStep{step(model.LiveStepGroupModeMatching, func(s *model.LiveListStep) {
			s.Mode, s.Groups, s.ExceptIDs = model.LiveGroupModeAll, model.LiveListGroupFilter{Prefixes: []string{"FR", "UK"}}, []int64{3}
		})}, map[int64]string{501: "in", 502: "in", 301: "out"}, 2, 0, []int64{5}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := preview(t, e, model.LiveListQuery{Steps: c.steps})
			for id, m := range c.want {
				if got := marks(p)[id]; got != m {
					t.Errorf("mark of %d %q, want %q", id, got, m)
				}
			}
			s := p.Summary
			if s.Added != c.added || s.Removed != c.gone {
				t.Errorf("added %d removed %d, want %d %d", s.Added, s.Removed, c.added, c.gone)
			}
			refs := func(r []model.LiveListGroupRef) []int64 {
				var out []int64
				for _, g := range r {
					out = append(out, g.ID)
				}
				return out
			}
			if !slices.Equal(refs(s.NewlyChosen), c.newlyChosen) || !slices.Equal(refs(s.NoLongerChosen), c.noLongerUsed) {
				t.Errorf("chosen anew %v, no longer %v", refs(s.NewlyChosen), refs(s.NoLongerChosen))
			}
		})
	}

	// The missing entry of group 2 is no exception in the count of the group either.
	g, err := e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Steps: []model.LiveListStep{mode(2, model.LiveGroupModeAll)},
		Filter: model.LiveListGroupFilter{Prefixes: []string{"DE"}}})
	if err != nil || g.Groups[0].Exceptions != 0 || g.Groups[0].Marked != 2 {
		t.Fatalf("group 2 all: %+v %v", g.Groups, err)
	}
	if s := preview(t, e, model.LiveListQuery{Steps: []model.LiveListStep{mode(2, model.LiveGroupModeAll)}}).Summary; s.Groups[0].Exceptions != 0 {
		t.Fatalf("summary of group 2: %+v", s.Groups)
	}

	// The stored state is unchanged by every preview.
	if again := preview(t, e, model.LiveListQuery{}); !slices.Equal(ids(again), ids(stored)) || !maps.Equal(marks(again), marks(stored)) {
		t.Fatalf("stored marks changed: %v", marks(again))
	}
	if got := sqlText(t, e, `SELECT group_concat(chosen, '') FROM (SELECT chosen FROM live_source_groups ORDER BY id)`); got != "100000" {
		t.Fatalf("chosen groups stored %s", got)
	}
	// Invalid steps are refused.
	for _, bad := range []model.LiveListStep{{Kind: "flip"}, mode(1, "half"), {Kind: model.LiveStepMark, EntryIDs: make([]int64, listIDsMax+1)}} {
		var verr *model.ValidationError
		if _, err := e.s.PreviewSourceList(t.Context(), 1, model.LiveListQuery{Steps: []model.LiveListStep{bad}}); !errors.As(err, &verr) {
			t.Errorf("step %+v: %v, want a validation error", bad.Kind, err)
		}
	}
	if _, err := e.s.PreviewSourceList(t.Context(), 1, model.LiveListQuery{Steps: make([]model.LiveListStep, listStepsMax+1)}); err == nil {
		t.Error("201 steps accepted")
	}
	// A single address and a programme source have no list; an unknown source is 404.
	for id, want := range map[int64]error{3: model.ErrLiveNoSourceList, 2: model.ErrLiveNoSourceList, 99: model.ErrNotFound} {
		if _, err := e.s.PreviewSourceList(t.Context(), id, model.LiveListQuery{}); !errors.Is(err, want) {
			t.Errorf("source %d: %v, want %v", id, err, want)
		}
	}
}

// TestListFacetsCountWithoutOwnChoice: every facet counts the entries that pass the other filters,
// without its own choice, as runFilter in the mockup.
func TestListFacetsCountWithoutOwnChoice(t *testing.T) {
	e := listFixture(t)
	p := preview(t, e, model.LiveListQuery{Filter: model.LiveChannelFilter{Prefixes: []string{"CH"}}})
	if p.Matching != 4 || p.Total != 15 {
		t.Fatalf("matching %d of %d, want 4 of 15", p.Matching, p.Total)
	}
	f := p.Facets
	for k, want := range map[string]int{"CH": 4, "DE": 3, "UK": 2, "": 2, "FR": 2, "IT": 2} {
		if f.Prefixes[k] != want {
			t.Errorf("prefix %q: %d, want %d (all prefixes, the own choice left out)", k, f.Prefixes[k], want)
		}
	}
	for k, want := range map[string]int{"HD": 1, "FHD": 1, "": 1, "4K": 1} {
		if f.Qualities[k] != want {
			t.Errorf("quality %q: %d, want %d", k, f.Qualities[k], want)
		}
	}
	if f.Marks[model.LiveMarkIn] != 3 || f.Marks[model.LiveMarkExcepted] != 1 || f.Backup[true] != 1 || f.SourceGroups[1] != 4 {
		t.Errorf("facets of «CH» %+v", f)
	}

	p = preview(t, e, model.LiveListQuery{Filter: model.LiveChannelFilter{Prefixes: []string{"CH"}, Qualities: []string{"HD"}}})
	if !slices.Equal(ids(p), []int64{101}) {
		t.Fatalf("CH and HD: %v", ids(p))
	}
	if f := p.Facets; f.Prefixes["CH"] != 1 || f.Prefixes["DE"] != 1 || len(f.Prefixes) != 2 || f.Qualities["4K"] != 1 || f.Marks[model.LiveMarkIn] != 1 {
		t.Errorf("facets of «CH» and «HD»: prefixes %v, qualities %v, marks %v", f.Prefixes, f.Qualities, f.Marks)
	}
	// Facets of the list only: new, logo in the source, programme id, draft.
	p = preview(t, e, model.LiveListQuery{Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{202}}},
		Filter: model.LiveChannelFilter{New: []bool{true}}})
	if !slices.Equal(ids(p), []int64{202, 301, 302, 601, 602}) {
		t.Fatalf("new: %v", ids(p))
	}
	if f := p.Facets; f.New[true] != 5 || f.New[false] != 10 || f.SourceLogo[true] != 1 || f.TvgID[true] != 1 || f.Changed[true] != 1 {
		t.Errorf("facets of «neu»: %+v", f)
	}
	var verr *model.ValidationError
	if _, err := e.s.PreviewSourceList(t.Context(), 1, model.LiveListQuery{Filter: model.LiveChannelFilter{Qualities: []string{"8K"}}}); !errors.As(err, &verr) {
		t.Errorf("unknown quality: %v", err)
	}
	// Bounds of the search text and of the value lists (model.LiveSearchMaxLen and so on).
	for name, f := range map[string]model.LiveChannelFilter{
		"q":       {Q: strings.Repeat("x", model.LiveSearchMaxLen+1)},
		"q ":      {Q: strings.Repeat("a ", model.LiveSearchMaxWords+1)},
		"filter":  {Prefixes: make([]string, model.LiveFilterValuesMax+1)},
		"filter ": {New: []bool{true, false, true}},
	} {
		_, err := e.s.PreviewSourceList(t.Context(), 1, model.LiveListQuery{Filter: f})
		if !errors.As(err, &verr) || verr.Fields[0].Field != strings.TrimSpace(name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := e.s.PreviewSourceList(t.Context(), 1, model.LiveListQuery{Filter: model.LiveChannelFilter{
		Q: strings.Repeat("a ", model.LiveSearchMaxWords)}}); err != nil {
		t.Errorf("ten words: %v", err)
	}
	_, err := e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Q: strings.Repeat("x", 201)}})
	if !errors.As(err, &verr) || verr.Fields[0].Field != "q" {
		t.Errorf("long group search: %v", err)
	}
}

// TestListSearchWords: several words must all match, «-word» excludes, the title of the group of the
// source and the viewers' groups of the channel are in the text.
func TestListSearchWords(t *testing.T) {
	e := listFixture(t)
	for q, want := range map[string][]int64{
		"kino -zwei":   {201, 203},           // the group title «DE: Kino» matches every entry of it
		"KINO drei":    {203},                // without regard to case
		"alpin":        {101, 102, 103, 104}, // the title of the group of the source
		"sport -alpin": {601, 602},           // the title excludes every entry of group 1
		"favoriten":    {201, 401},           // a viewers' group of the channel
		"mein":         {104},                // the own name
		"-":            {},                   // a lone «-» is no word: everything
	} {
		p := preview(t, e, model.LiveListQuery{Filter: model.LiveChannelFilter{Q: q}, Limit: 100})
		if q == "-" {
			if p.Matching != 15 {
				t.Errorf("%q: %d matches, want 15", q, p.Matching)
			}
			continue
		}
		if !slices.Equal(ids(p), want) {
			t.Errorf("%q: %v, want %v", q, ids(p), want)
		}
	}
	// The groups of the list search their title.
	g, err := e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Q: "sport -alpin"}})
	if err != nil || g.Matching != 1 || g.Groups[0].ID != 6 {
		t.Fatalf("groups «sport -alpin»: %+v %v", g, err)
	}
}

// TestListPaging: the page at offset 0 carries the counts, later pages the window only; the last page
// is short; the state in memory serves the next page and is renewed by a new list_version, a write of
// this file and after 10 minutes without a request. The groups come in pages too, with the prefixes.
func TestListPaging(t *testing.T) {
	e := listFixture(t)
	first := preview(t, e, model.LiveListQuery{Limit: 2})
	if !slices.Equal(ids(first), []int64{101, 102}) || first.Facets == nil || first.Summary == nil || first.Matching != 15 {
		t.Fatalf("first page %v, facets %v", ids(first), first.Facets != nil)
	}
	middle := preview(t, e, model.LiveListQuery{Offset: 8, Limit: 2})
	if !slices.Equal(ids(middle), []int64{302, 401}) || middle.Facets != nil || middle.Summary != nil || middle.Matching != 15 {
		t.Fatalf("page at 8: %v", ids(middle))
	}
	if last := preview(t, e, model.LiveListQuery{Offset: 14, Limit: 5}); !slices.Equal(ids(last), []int64{602}) {
		t.Fatalf("last page %v", ids(last))
	}
	if past := preview(t, e, model.LiveListQuery{Offset: 40}); len(past.Entries) != 0 || past.Matching != 15 {
		t.Fatalf("past the end %v", ids(past))
	}
	for _, bad := range []model.LiveListQuery{{Offset: -1}, {Limit: listPageMax + 1}, {NumberFrom: m3u100000}} {
		if _, err := e.s.PreviewSourceList(t.Context(), 1, bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}

	// An entry written behind the service's back: the state in memory still serves.
	if _, err := e.db.Write.ExecContext(t.Context(), `INSERT INTO live_source_entries (id, source_id, source_key, source_group_id, name,
		stream_url_enc, created_at) VALUES (503, 1, 'k503', 5, 'FR: Film 3', 'x', 1)`); err != nil {
		t.Fatal(err)
	}
	if p := preview(t, e, model.LiveListQuery{}); p.Total != 15 {
		t.Fatalf("%d entries before the version changed, want the 15 in memory", p.Total)
	}
	// A new list_version (as a sync writes it) renews it.
	if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	p := preview(t, e, model.LiveListQuery{})
	if p.Total != 16 || p.ListVersion != 1 {
		t.Fatalf("after a new version: %d entries, version %d", p.Total, p.ListVersion)
	}
	// After 10 minutes without a request it is read again.
	if _, err := e.db.Write.ExecContext(t.Context(), `DELETE FROM live_source_entries WHERE id = 503`); err != nil {
		t.Fatal(err)
	}
	if p := preview(t, e, model.LiveListQuery{}); p.Total != 16 {
		t.Fatalf("%d entries within 10 minutes", p.Total)
	}
	later := time.Now().Add(listKeep)
	e.s.now = func() time.Time { return later }
	if p := preview(t, e, model.LiveListQuery{}); p.Total != 15 {
		t.Fatalf("%d entries after 10 minutes", p.Total)
	}

	// The groups in pages: the prefixes on the first page only, counted without their own choice.
	g, err := e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Prefixes: []string{"DE"}}, Limit: 1})
	if err != nil || g.Total != 6 || g.Matching != 1 || len(g.Groups) != 1 || g.Prefixes["CH"] != 1 || g.Prefixes[""] != 1 {
		t.Fatalf("groups: %+v %v", g, err)
	}
	k := g.Groups[0]
	if k.ID != 2 || k.Entries != 3 || k.Marked != 1 || k.Mode != model.LiveGroupModeMarked || k.New != 1 ||
		k.Suggestion != (model.LiveGroupTarget{Kind: model.LiveTargetGroup, GroupID: 21, Name: "Kino"}) {
		t.Fatalf("group «DE: Kino» %+v", k)
	}
	g, err = e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Show: model.LiveShowNew}, Offset: 1})
	if err != nil || g.Matching != 3 || g.Prefixes != nil || len(g.Groups) != 2 || g.Groups[0].ID != 3 || g.Groups[1].ID != 6 {
		t.Fatalf("groups with something new, from the second: %+v %v", g, err)
	}
	g, err = e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Show: model.LiveShowOffered}})
	if err != nil || g.Matching != 3 {
		t.Fatalf("groups in the offer: %+v %v", g, err)
	}
	sport := g.Groups[0]
	if sport.ID != 1 || sport.Mode != model.LiveGroupModeAll || sport.Exceptions != 1 ||
		sport.Suggestion != (model.LiveGroupTarget{Kind: model.LiveTargetGroup, GroupID: 10, Name: "Sport Alpin"}) {
		t.Fatalf("group «CH| SPORT ALPIN» %+v", sport)
	}
}

// m3u100000 is one past the last channel number.
const m3u100000 = 100000

// apply stores a draft on the current version of the list.
func apply(t *testing.T, e *env, in model.LiveListApply) (model.LiveListApplied, error) {
	t.Helper()
	p := preview(t, e, model.LiveListQuery{Limit: 1})
	in.ListVersion = p.ListVersion
	return e.s.ApplySourceList(t.Context(), 1, in)
}

// channelOfEntry returns «number:enabled:groups» of the channel of an entry, "-" without one.
func channelOfEntry(t *testing.T, e *env, entry int64) string {
	t.Helper()
	return sqlText(t, e, `SELECT coalesce((SELECT c.number || ':' || c.enabled || ':' ||
		coalesce((SELECT group_concat(g.name, ',') FROM live_channel_groups AS cg JOIN live_groups AS g ON g.id = cg.group_id
		          WHERE cg.channel_id = c.id), '') FROM live_channels AS c WHERE c.entry_id = ?), '-')`, entry)
}

// TestApplyNumbersFrom: new channels count up from «Nummern ab», numbers in use are skipped, the order
// is group of the source, then entry; a last number past 99999 is refused and nothing changes. The
// preview names the same numbers; without «Nummern ab» they start behind the last number.
func TestApplyNumbersFrom(t *testing.T) {
	e := listFixture(t)
	steps := []model.LiveListStep{{Kind: model.LiveStepGroupMode, GroupID: 3, Mode: model.LiveGroupModeAll},
		{Kind: model.LiveStepMark, EntryIDs: []int64{202}}}
	if s := preview(t, e, model.LiveListQuery{Steps: steps}).Summary; s.NumberFrom != 31 || s.NumberLast != 33 || s.Added != 3 {
		t.Fatalf("preset numbers %d to %d", s.NumberFrom, s.NumberLast)
	}
	if s := preview(t, e, model.LiveListQuery{Steps: steps, NumberFrom: 2}).Summary; s.NumberFrom != 2 || s.NumberLast != 6 {
		t.Fatalf("numbers from 2: %d to %d", s.NumberFrom, s.NumberLast)
	}
	if s := preview(t, e, model.LiveListQuery{Steps: steps, NumberFrom: 99998}).Summary; !s.NumbersExceedMax {
		t.Fatalf("numbers from 99998 for three: %+v", s)
	}
	_, err := apply(t, e, model.LiveListApply{Steps: steps, NumberFrom: 99998})
	var verr *model.ValidationError
	if !errors.As(err, &verr) || verr.Fields[0] != (model.FieldError{Field: "numberFrom", Code: model.LiveNumbersExceedMax}) {
		t.Fatalf("past 99999: %v", err)
	}
	if got := sqlText(t, e, `SELECT count(*) || ':' || (SELECT list_version FROM live_sources WHERE id = 1) FROM live_channels`); got != "6:0" {
		t.Fatalf("after the refusal: %s channels:version", got)
	}
	res, err := apply(t, e, model.LiveListApply{Steps: steps, NumberFrom: 2})
	if err != nil || res.Added != 3 || res.Removed != 0 || res.ListVersion != 1 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	// 202 (group 2, a single mark: no group) first, then 301 and 302; 2 and 3 are in use.
	for entry, want := range map[int64]string{202: "4:1:", 301: "5:1:News", 302: "6:1:News"} {
		if got := channelOfEntry(t, e, entry); got != want {
			t.Errorf("channel of %d %s, want %s", entry, got, want)
		}
	}
	if _, err := apply(t, e, model.LiveListApply{NumberFrom: -1}); err == nil {
		t.Error("numbers from -1 accepted")
	}

	// One draft takes 102 (number 2) out and brings 301 in from 2: the number it frees is free, in the
	// preview as in the apply.
	e = listFixture(t)
	swap := []model.LiveListStep{{Kind: model.LiveStepDemark, EntryIDs: []int64{102}}, {Kind: model.LiveStepMark, EntryIDs: []int64{301}}}
	s := preview(t, e, model.LiveListQuery{Steps: swap, NumberFrom: 2}).Summary
	if _, err := apply(t, e, model.LiveListApply{Steps: swap, NumberFrom: 2}); err != nil {
		t.Fatal(err)
	}
	if got, want := channelOfEntry(t, e, 301), strconv.Itoa(s.NumberLast)+":1:"; s.NumberFrom != 2 || got != want || s.NumberLast != 2 {
		t.Fatalf("preview %d to %d, applied %s", s.NumberFrom, s.NumberLast, got)
	}
	// From 99999 the one number it frees is enough: no refusal in the preview.
	if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET number = 99999 WHERE id = 1001`); err != nil {
		t.Fatal(err)
	}
	drop := []model.LiveListStep{{Kind: model.LiveStepDemark, EntryIDs: []int64{101}}, {Kind: model.LiveStepMark, EntryIDs: []int64{302}}}
	if s := preview(t, e, model.LiveListQuery{Steps: drop, NumberFrom: 99999}).Summary; s.NumbersExceedMax || s.NumberLast != 99999 {
		t.Fatalf("from 99999 with 99999 freed: %+v", s)
	}
	if _, err := apply(t, e, model.LiveListApply{Steps: drop, NumberFrom: 99999}); err != nil || channelOfEntry(t, e, 302) != "99999:1:" {
		t.Fatalf("apply from 99999: %v %s", err, channelOfEntry(t, e, 302))
	}
}

// TestApplyTargets: a named existing group, a new name (made, with the source as its origin), a name
// that is taken (that group), none, and the default: the stored target of a chosen group, else the
// group with the suggested name. A chosen group keeps the target for later syncs; an unknown group
// is refused.
func TestApplyTargets(t *testing.T) {
	e := listFixture(t)
	mode := func(g int64) model.LiveListStep {
		return model.LiveListStep{Kind: model.LiveStepGroupMode, GroupID: g, Mode: model.LiveGroupModeAll}
	}
	_, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{mode(3)},
		Targets: map[int64]model.LiveGroupTarget{3: {Kind: model.LiveTargetGroup, GroupID: 9999}}})
	var verr *model.ValidationError
	if !errors.As(err, &verr) || verr.Fields[0].Field != "targets" {
		t.Fatalf("unknown group: %v", err)
	}
	for _, bad := range []model.LiveGroupTarget{{Kind: model.LiveTargetNew, Name: " "}, {Kind: "later"}} {
		if _, err := apply(t, e, model.LiveListApply{Single: bad}); !errors.As(err, &verr) || verr.Fields[0].Field != "targets" {
			t.Errorf("target %+v: %v", bad, err)
		}
	}

	// Group 3 into a new group by name; group 2 by default into «Kino» (its suggested name «Kino»,
	// an existing group); group 5 into none.
	res, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{mode(3), mode(2), mode(5)},
		Targets: map[int64]model.LiveGroupTarget{3: {Kind: model.LiveTargetNew, Name: "Nachrichten"}, 5: {Kind: model.LiveTargetNone}}})
	if err != nil || res.Added != 5 || !slices.Equal(res.GroupsCreated, []string{"Nachrichten"}) {
		t.Fatalf("first apply: %+v %v", res, err)
	}
	for entry, want := range map[int64]string{202: "31:1:Kino", 301: "32:1:Nachrichten", 302: "33:1:Nachrichten", 501: "34:1:", 502: "35:1:"} {
		if got := channelOfEntry(t, e, entry); got != want {
			t.Errorf("channel of %d %s, want %s", entry, got, want)
		}
	}
	for query, want := range map[string]string{
		`SELECT origin_source_id || ':' || position FROM live_groups WHERE name = 'Nachrichten'`: "1:3",
		`SELECT group_concat(id || '=' || chosen || ':' || coalesce(group_id, '-') || ':' || coalesce(group_name, '-'), ' ')
			FROM (SELECT * FROM live_source_groups WHERE id IN (2, 3, 5) ORDER BY id)`: "2=1:21:Kino 3=1:" + sqlText(t, e, `SELECT id FROM live_groups WHERE name = 'Nachrichten'`) + ":Nachrichten 5=1:-:-",
	} {
		if got := sqlText(t, e, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}

	// The exception of chosen group 1 goes by default to its stored target; the single mark of 402
	// to a name that is taken without regard to case: that group, none made.
	res, err = apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{103, 402}}},
		Single: model.LiveGroupTarget{Kind: model.LiveTargetNew, Name: "FAVORITEN"}})
	if err != nil || res.Added != 2 || len(res.GroupsCreated) != 0 {
		t.Fatalf("second apply: %+v %v", res, err)
	}
	for entry, want := range map[int64]string{103: "36:1:Sport Alpin", 402: "37:1:Favoriten"} {
		if got := channelOfEntry(t, e, entry); got != want {
			t.Errorf("channel of %d %s, want %s", entry, got, want)
		}
	}
	if got := sqlText(t, e, `SELECT chosen FROM live_source_groups WHERE id = 4`); got != "0" {
		t.Errorf("a single mark chose its group: %s", got)
	}
}

// TestApplyChecksInsideTheWrite: «Übernehmen» works the draft out before its write; the write checks
// the list version again (a sync in between refuses it, nothing changes) and reads the targets of
// the source's groups again (a viewers' group deleted in between: the channels go to the group made
// again by the kept name, not to the stale id).
func TestApplyChecksInsideTheWrite(t *testing.T) {
	mark := []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{103}}}
	t.Run("version", func(t *testing.T) {
		e := listFixture(t)
		v := listVersion(t, e, 1)
		meanwhileWrite(t, e, `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`)
		if _, err := e.s.ApplySourceList(t.Context(), 1, model.LiveListApply{Steps: mark, ListVersion: v}); !errors.Is(err, model.ErrLiveListChanged) {
			t.Fatalf("apply with a sync in between: %v", err)
		}
		if got := sqlText(t, e, `SELECT count(*) || ':' || (SELECT count(*) FROM live_channels WHERE entry_id = 103) FROM live_channels`); got != "6:0" {
			t.Fatalf("after the refusal: %s", got)
		}
	})
	t.Run("target", func(t *testing.T) {
		e := listFixture(t)
		v := listVersion(t, e, 1)
		// As DeleteGroups does it: the source groups keep the name, the target id goes (SET NULL).
		meanwhileWrite(t, e, `UPDATE live_source_groups SET group_name = 'Sport Alpin' WHERE group_id = 10;
			DELETE FROM live_groups WHERE id = 10`)
		res, err := e.s.ApplySourceList(t.Context(), 1, model.LiveListApply{Steps: mark, ListVersion: v})
		if err != nil || res.Added != 1 {
			t.Fatalf("apply with the target deleted in between: %+v %v", res, err)
		}
		if got := sqlText(t, e, `SELECT g.name || ':' || (g.id != 10) FROM live_channels AS c
			JOIN live_channel_groups AS cg ON cg.channel_id = c.id JOIN live_groups AS g ON g.id = cg.group_id WHERE c.entry_id = 103`); got != "Sport Alpin:1" {
			t.Fatalf("group of the new channel: %q", got)
		}
	})
}

// TestApplyVersionConflict: a sync between preview and «Übernehmen» (a new list_version) refuses the
// draft with model.ErrLiveListChanged and changes nothing; the same steps on the new version pass.
func TestApplyVersionConflict(t *testing.T) {
	e := listFixture(t)
	steps := []model.LiveListStep{{Kind: model.LiveStepGroupMode, GroupID: 1, Mode: model.LiveGroupModeNone}}
	v := preview(t, e, model.LiveListQuery{Steps: steps}).ListVersion
	if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ApplySourceList(t.Context(), 1, model.LiveListApply{Steps: steps, ListVersion: v}); !errors.Is(err, model.ErrLiveListChanged) {
		t.Fatalf("apply on an old version: %v", err)
	}
	if got := sqlText(t, e, `SELECT count(*) || ':' || (SELECT chosen FROM live_source_groups WHERE id = 1) FROM live_channels`); got != "6:1" {
		t.Fatalf("after the conflict: %s", got)
	}
	res, err := e.s.ApplySourceList(t.Context(), 1, model.LiveListApply{Steps: steps, ListVersion: v + 1})
	if err != nil || res.Removed != 3 || res.ListVersion != v+2 {
		t.Fatalf("apply on the new version: %+v %v", res, err)
	}
	// The daily purge of entries missing for 14 days raises the version of the source it touched.
	v = preview(t, e, model.LiveListQuery{}).ListVersion
	old := time.Now().Add(-15 * 24 * time.Hour).UnixMilli()
	if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_source_entries SET missing_since = ? WHERE id = 203`, old); err != nil {
		t.Fatal(err)
	}
	e.s.pruneMissing(t.Context())
	if got := sqlText(t, e, `SELECT count(*) FROM live_source_entries WHERE id = 203`); got != "0" {
		t.Fatalf("entry 203 not purged")
	}
	if _, err := e.s.ApplySourceList(t.Context(), 1, model.LiveListApply{ListVersion: v}); !errors.Is(err, model.ErrLiveListChanged) {
		t.Fatalf("apply after the purge: %v", err)
	}
	for id, want := range map[int64]error{3: model.ErrLiveNoSourceList, 99: model.ErrNotFound} {
		if _, err := e.s.ApplySourceList(t.Context(), id, model.LiveListApply{}); !errors.Is(err, want) {
			t.Errorf("source %d: %v, want %v", id, err, want)
		}
	}
}

// TestTakeOutKeepsAndLoses: number, groups, keeping warm, favourites and the logo folder go; the own
// name and the mapping by hand stay on the entry and come back with it, on a new channel with a new
// number.
func TestTakeOutKeepsAndLoses(t *testing.T) {
	cache := t.TempDir()
	e := listFixture(t, WithCacheDir(cache))
	folder := filepath.Join(cache, "images", "live", "1003")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "logo.webp"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1003}, false)
	if err != nil || res.Channels != 1 || res.Skipped != 0 {
		t.Fatalf("take out: %+v %v", res, err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("logo folder: %v", err)
	}
	for query, want := range map[string]string{
		`SELECT count(*) FROM live_channels WHERE id = 1003`:                                                                      "0",
		`SELECT count(*) FROM live_channel_groups WHERE channel_id = 1003`:                                                        "0",
		`SELECT count(*) FROM live_favorites WHERE channel_id = 1003`:                                                             "0",
		`SELECT kept_own_name || ':' || kept_epg_source_id || ':' || kept_epg_channel_id FROM live_source_entries WHERE id = 104`: "Mein Sport:2:sport.example",
		`SELECT list_version FROM live_sources WHERE id = 1`:                                                                      "1",
	} {
		if got := sqlText(t, e, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	if e.s.channelOf(1003) != nil {
		t.Error("the catalog still has the channel")
	}
	res2, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{104}}}})
	if err != nil || res2.Added != 1 {
		t.Fatalf("back: %+v %v", res2, err)
	}
	if got := sqlText(t, e, `SELECT (id <> 1003) || ':' || number || ':' || own_name || ':' || keep_warm || ':' || epg_mode || ':' ||
		epg_source_id || ':' || epg_channel_id FROM live_channels WHERE entry_id = 104`); got != "1:31:Mein Sport:0:manual:2:sport.example" {
		t.Errorf("channel back: %s", got)
	}
	if got := sqlText(t, e, `SELECT coalesce(kept_own_name, '-') || ':' || coalesce(kept_epg_source_id, '-') FROM live_source_entries WHERE id = 104`); got != "-:-" {
		t.Errorf("kept values after coming back: %s", got)
	}
}

// TestTakeOutMakesException: a channel of a chosen group taken out under «Sender» becomes an
// exception there; the group stays chosen, and the next sync does not bring it back.
func TestTakeOutMakesException(t *testing.T) {
	t.Run("sync", func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.answer().set(listAddress, tvList)
		src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
		if _, err := e.s.TakeOutChannels(t.Context(), []int64{e.channelsOf(src.ID)["Alpen zwei"].id}, false); err != nil {
			t.Fatal(err)
		}
		if res := e.refresh(src.ID, tvList); res.Offered != 0 {
			t.Fatalf("sync after the take-out: %+v", res)
		}
		if e.channelsOf(src.ID)["Alpen zwei"] != nil {
			t.Fatal("the sync brought the channel back")
		}
		p, err := e.s.PreviewSourceList(t.Context(), src.ID, model.LiveListQuery{Filter: model.LiveChannelFilter{Q: "zwei"}})
		if err != nil || len(p.Entries) != 1 || p.Entries[0].Mark != model.LiveMarkExcepted {
			t.Fatalf("entry after the sync: %+v %v", p.Entries, err)
		}
	})
	e := listFixture(t)
	if _, err := e.s.TakeOutChannels(t.Context(), []int64{1002}, false); err != nil {
		t.Fatal(err)
	}
	p := preview(t, e, model.LiveListQuery{Filter: model.LiveChannelFilter{SourceGroupIDs: []int64{1}}})
	if got := marks(p); got[102] != model.LiveMarkExcepted || got[103] != model.LiveMarkExcepted {
		t.Fatalf("marks of group 1 after the take-out: %v", got)
	}
	if got := sqlText(t, e, `SELECT chosen FROM live_source_groups WHERE id = 1`); got != "1" {
		t.Fatalf("group 1 chosen %s", got)
	}
	g, err := e.s.ListSourceGroups(t.Context(), 1, model.LiveListGroupQuery{Filter: model.LiveListGroupFilter{Prefixes: []string{"CH"}}})
	if err != nil || g.Groups[0].Exceptions != 2 || g.Groups[0].Mode != model.LiveGroupModeAll {
		t.Fatalf("group 1: %+v %v", g, err)
	}
}

// TestTakeOutKeepsEmptyGroups: viewers' groups stay when their last channel is taken out, own ones and
// those from a source, and a group of the source keeps its target (concept 34, section 3 point 7). A
// single address is skipped and counted.
func TestTakeOutKeepsEmptyGroups(t *testing.T) {
	e := listFixture(t)
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1001, 1002, 1003, 1004, 1005, 1100, 9999}, false)
	if err != nil || res.Channels != 5 || res.Skipped != 1 || len(res.GroupsDropped) != 0 {
		t.Fatalf("take out: %+v %v", res, err)
	}
	for query, want := range map[string]string{
		`SELECT group_concat(name, ',') FROM (SELECT name FROM live_groups ORDER BY id)`:       "Sport Alpin,Favoriten,Kino",
		`SELECT coalesce(group_id, '-') || ':' || chosen FROM live_source_groups WHERE id = 1`: "10:1",
		`SELECT count(*) FROM live_channels`:                                                   "1",
	} {
		if got := sqlText(t, e, query); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	// «Übernehmen» brings group 1 back into the same group.
	if _, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{{Kind: model.LiveStepGroupMode, GroupID: 1, Mode: model.LiveGroupModeAll}}}); err != nil {
		t.Fatal(err)
	}
	if got := sqlText(t, e, `SELECT g.id || ':' || g.name || ':' || (SELECT count(*) FROM live_channel_groups WHERE group_id = g.id)
		FROM live_groups AS g JOIN live_source_groups AS sg ON sg.group_id = g.id WHERE sg.id = 1`); got != "10:Sport Alpin:4" {
		t.Errorf("group filled again: %s", got)
	}
}

// TestTakeOutEndsStreams: the fetch and the pause of a channel taken out end at once (the reload of
// the catalog, package 12 D9), and its reception with them.
func TestTakeOutEndsStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newPauseEnv(t)
		e.seedViewer()
		ctx := t.Context()
		var other int64
		if err := e.db.Read.QueryRowContext(ctx, `SELECT id FROM live_channels WHERE id <> ?`, e.ch).Scan(&other); err != nil {
			t.Fatal(err)
		}
		// Both channels get an entry of a group of their source (made up: the source has no list).
		for _, q := range []string{
			`INSERT INTO live_source_groups (id, source_id, title, chosen, created_at) SELECT 1, source_id, 'Gruppe', 1, 1 FROM live_channels LIMIT 1`,
			`INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, created_at)
				SELECT source_id, source_key, 1, name, stream_url_enc, 1 FROM live_channels`,
			`UPDATE live_channels SET entry_id = (SELECT e.id FROM live_source_entries AS e WHERE e.source_key = live_channels.source_key)`,
		} {
			if _, err := e.db.Write.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		viewer := viewerSession(1, 1, 10)

		f := e.fetch(viewer, e.ch, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.s.TakeOutChannels(ctx, []int64{e.ch}, false); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-f.done:
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("the fetch runs on")
		}
		settle()
		if n := e.receptions(); n != 0 {
			t.Fatalf("%d receptions after the take-out", n)
		}

		f = e.fetch(viewer, other, playerHeader, "phone")
		f.waitData(t)
		if _, err := e.setPause(viewer, other, "phone", model.LivePausePaused); err != nil {
			t.Fatal(err)
		}
		f.stop(t)
		settle()
		if e.s.pauseOf(playerKey{1, "phone"}, other) == nil {
			t.Fatal("no pause")
		}
		if _, err := e.s.TakeOutChannels(ctx, []int64{other}, false); err != nil {
			t.Fatal(err)
		}
		settle()
		if got := e.spools(); len(got) != 0 || e.receptions() != 0 || e.s.pauseOf(playerKey{1, "phone"}, other) != nil {
			t.Fatalf("after the take-out: %v, %d receptions", got, e.receptions())
		}
	})
}

// TestRemovalFacts: the dry run names the numbers, the own groups, keeping warm, favourites, who is
// watching, the recordings of every profile, the exceptions, what stays stored and what stays in the offer, and
// changes nothing; the preview names the same facts with the choice of the draft.
func TestRemovalFacts(t *testing.T) {
	e := listFixture(t)
	for i, ch := range []int64{1001, 1002} {
		e.s.vmu.Lock()
		e.s.viewers[&watcher{channelID: ch, seq: int64(i + 1), profile: model.Profile{Name: "Kind"}, cancel: func() {}}] = struct{}{}
		e.s.vmu.Unlock()
	}
	seedRecordings(t, e)
	res, err := e.s.TakeOutChannels(t.Context(), []int64{1001, 1002, 1003, 1004, 1100}, true)
	if err != nil || res.Channels != 4 || res.Skipped != 1 || res.Facts == nil {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	f := *res.Facts
	check := func(what string, got, want any) {
		t.Helper()
		if !equalAny(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	check("channels", f.Channels, 4)
	check("watching", f.WatchingCount, 2)
	check("watching rows", len(f.Watching), 2)
	check("first viewer", f.Watching[0].ProfileName+"@"+f.Watching[0].ChannelName, "Kind@CH: Sport 1 HD")
	check("numbers", [3]int{f.Numbers, f.NumberLow, f.NumberHigh}, [3]int{4, 1, 10})
	check("own groups", f.OwnGroups, []model.LiveGroupCount{{ID: 20, Name: "Favoriten", Channels: 1}})
	check("own groups count", f.OwnGroupsCount, 1)
	check("kept warm", f.KeepWarm, 1)
	check("favourites", [2]int{f.Favorites, f.FavoriteProfiles}, [2]int{2, 1})
	check("dropped", f.DroppedGroups, []string{}) // an empty group stays
	check("recordings", [2]int{f.Recordings, f.RecordingRules}, [2]int{4, 2})
	check("exceptions", f.Exceptions, []model.LiveListGroupRef{{ID: 1, Title: "CH| SPORT ALPIN"}})
	check("kept", [2]int{f.KeptNames, f.KeptMappings}, [2]int{1, 1})
	check("remaining", f.Remaining, []model.LiveRemovalRemaining{{SourceID: 1, SourceName: "Anbieter", Channels: 1,
		Groups: []model.LiveGroupCount{{ID: 20, Name: "Favoriten", Channels: 1}}}})
	if got := sqlText(t, e, `SELECT count(*) FROM live_channels`); got != "6" {
		t.Fatalf("the dry run took %s channels out", got)
	}

	// The preview of a draft that drops group 1: no exceptions, it is no longer chosen.
	s := preview(t, e, model.LiveListQuery{Steps: []model.LiveListStep{{Kind: model.LiveStepGroupMode, GroupID: 1, Mode: model.LiveGroupModeNone}}}).Summary
	if s.Removal == nil || s.Removal.Channels != 3 || s.Removal.ExceptionsCount != 0 || s.Removal.WatchingCount != 2 ||
		s.Removal.Recordings != 3 || s.Removal.RecordingRules != 1 || s.Removal.DroppedGroupsCount != 0 {
		t.Fatalf("preview facts %+v", s.Removal)
	}
}

func equalAny(a, b any) bool {
	switch x := a.(type) {
	case []model.LiveGroupCount:
		return slices.Equal(x, b.([]model.LiveGroupCount))
	case []string:
		return slices.Equal(x, b.([]string))
	case []model.LiveListGroupRef:
		return slices.Equal(x, b.([]model.LiveListGroupRef))
	case []model.LiveRemovalRemaining:
		y := b.([]model.LiveRemovalRemaining)
		return len(x) == len(y) && slices.EqualFunc(x, y, func(p, q model.LiveRemovalRemaining) bool {
			return p.SourceID == q.SourceID && p.SourceName == q.SourceName && p.Channels == q.Channels && slices.Equal(p.Groups, q.Groups)
		})
	}
	return a == b
}

// TestNewLifecycle is the list's part of «neu» (the sync's part is TestNewLifecycleSync): it goes when the
// entry comes into the offer, or with «Nicht mehr als neu zeigen» by filter with exceptions or by ids;
// a group is new until it has no new entry or one of its entries is in the offer; no time limit.
func TestNewLifecycle(t *testing.T) {
	e := listFixture(t)
	newOnes := func() []int64 {
		return ids(preview(t, e, model.LiveListQuery{Filter: model.LiveChannelFilter{New: []bool{true}}}))
	}
	newGroups := func() string {
		return sqlText(t, e, `SELECT coalesce(group_concat(id, ','), '') FROM (SELECT id FROM live_source_groups WHERE is_new = 1 ORDER BY id)`)
	}
	if got := newOnes(); !slices.Equal(got, []int64{202, 301, 302, 601, 602}) || newGroups() != "3,6" {
		t.Fatalf("new at the start: %v, groups %s", got, newGroups())
	}
	// Taken over: 301 is no longer new, nor its group (an entry of it is in the offer).
	if _, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{301}}}}); err != nil {
		t.Fatal(err)
	}
	if got := newOnes(); !slices.Equal(got, []int64{202, 302, 601, 602}) || newGroups() != "6" {
		t.Fatalf("after taking 301: %v, groups %s", got, newGroups())
	}
	refs := func(ids ...int64) model.LiveSeenInput {
		in := model.LiveSeenInput{ListVersion: listVersion(t, e, 1), Refs: []model.LiveEntryRef{}}
		for _, id := range ids {
			in.Refs = append(in.Refs, model.LiveEntryRef{EntryID: id})
		}
		return in
	}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(302)); err != nil || n != 1 {
		t.Fatalf("seen 302: %d %v", n, err)
	}
	// No references are none, not all; neither or both of all and refs, or a single address, is refused.
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs()); err != nil || n != 0 {
		t.Fatalf("no references: %d %v", n, err)
	}
	both := refs(601)
	both.All = true
	for label, in := range map[string]model.LiveSeenInput{"neither": {ListVersion: 1}, "both": both,
		"single address": {ListVersion: 1, Refs: []model.LiveEntryRef{{ChannelID: 1}}}} {
		var invalid *model.ValidationError
		if _, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, in); !errors.As(err, &invalid) {
			t.Errorf("%s: %v, want a validation error", label, err)
		}
	}
	// Group 6 stays new while one entry of it is.
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(601)); err != nil || n != 1 || newGroups() != "6" {
		t.Fatalf("seen 601: %d %v, groups %s", n, err, newGroups())
	}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, refs(602, 101)); err != nil || n != 1 || newGroups() != "" {
		t.Fatalf("seen 602: %d %v, groups %s", n, err, newGroups())
	}
	// No time limit: a year later 202 is still new.
	later := time.Now().AddDate(1, 0, 0)
	e.s.now = func() time.Time { return later }
	if got := newOnes(); !slices.Equal(got, []int64{202}) {
		t.Fatalf("a year later: %v", got)
	}
	all := model.LiveSeenInput{ListVersion: listVersion(t, e, 1), All: true}
	if n, err := e.s.MarkSourceEntriesSeen(t.Context(), 1, all); err != nil || n != 1 || len(newOnes()) != 0 {
		t.Fatalf("all seen: %d %v, new %v", n, err, newOnes())
	}
	if _, err := e.s.MarkSourceEntriesSeen(t.Context(), 3, refs(1)); !errors.Is(err, model.ErrLiveNoSourceList) {
		t.Errorf("single address: %v", err)
	}
}

// TestUnderway: since the newest channels with their logos; the state of every programme source
// (waiting before its first load or while a job waits, loading with its progress while it downloads
// or its job runs, failed, done); the logos due for the whole offer.
func TestUnderway(t *testing.T) {
	e := listFixture(t)
	queue := jobs.NewQueue(e.db.Write, nil)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := e.db.Write.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec(`INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at, sync_at, sync_result) VALUES
		(4, 'guide', 'Programm B', 'x', 'http://b.example', 1, 1, 5, 'failed'), (5, 'guide', 'Programm C', 'x', 'http://c.example', 1, 1, 5, 'ok')`)
	states := func() string {
		t.Helper()
		u, err := e.s.Underway(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, g := range u.Guides {
			b.WriteString(g.Name[len(g.Name)-1:] + "=" + g.State)
			if g.Progress != nil {
				b.WriteString("@" + strconv.FormatFloat(*g.Progress, 'f', 2, 64))
			}
			b.WriteString(" ")
		}
		return strings.TrimSpace(b.String())
	}
	if got := states(); got != "A=waiting B=failed C=done" {
		t.Fatalf("states before %s", got)
	}
	// A download of C with a known size: loading with its share.
	body, done := e.s.guideProg.track(5, 200, strings.NewReader(strings.Repeat("x", 200)))
	if _, err := body.Read(make([]byte, 50)); err != nil {
		t.Fatal(err)
	}
	if got := states(); got != "A=waiting B=failed C=loading@0.25" {
		t.Fatalf("states while C downloads %s", got)
	}
	done()

	// The time of the service stays near the real one: with a far one, a prune of the service's loop
	// that runs late takes entry 203 as missing for long, removes it, and the list changes between
	// the preview and «Übernehmen». Whole milliseconds, as the database keeps them.
	at := time.UnixMilli(time.Now().UnixMilli())
	e.s.now = func() time.Time { return at }
	e.s.o.queue = queue
	res, err := apply(t, e, model.LiveListApply{Steps: []model.LiveListStep{{Kind: model.LiveStepGroupMode, GroupID: 3, Mode: model.LiveGroupModeAll}}})
	if err != nil || res.Added != 2 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	u, err := e.s.Underway(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// 301 names a logo (being fetched), 302 none; 1001 has its logo, so only 301 is due.
	if !u.Since.Equal(at) || u.Channels != 2 || u.Logos != (model.LiveLogoCounts{Pending: 1, None: 1}) || u.LogosOutstanding != 1 {
		t.Fatalf("underway %+v", u)
	}
	// «Übernehmen» queued a load of every programme source: all wait; the one a worker takes loads.
	if got := states(); got != "A=waiting B=waiting C=waiting" {
		t.Fatalf("states after «Übernehmen» %s", got)
	}
	j, err := queue.Claim(t.Context(), "w", []string{JobEpgLoad})
	if err != nil || j == nil {
		t.Fatalf("claim: %v %v", j, err)
	}
	want := map[string]string{`{"sourceId":2}`: "A=loading B=waiting C=waiting",
		`{"sourceId":4}`: "A=waiting B=loading C=waiting", `{"sourceId":5}`: "A=waiting B=waiting C=loading"}
	if got := states(); got != want[string(j.Payload)] {
		t.Fatalf("states with job %s running: %s", j.Payload, got)
	}
	// Switched off, the channel of 301 is no longer fetched: its logo is none, nothing is due.
	exec(`UPDATE live_channels SET enabled = 0 WHERE entry_id = 301`)
	if u, err = e.s.Underway(t.Context()); err != nil || u.Logos != (model.LiveLogoCounts{None: 2}) || u.LogosOutstanding != 0 {
		t.Fatalf("underway with the channel switched off %+v %v", u, err)
	}
	// An older download of C that ends after a newer one began leaves the newer one loading.
	_, oldDone := e.s.guideProg.track(5, 0, strings.NewReader(""))
	_, newDone := e.s.guideProg.track(5, 0, strings.NewReader(""))
	oldDone()
	if _, reading := e.s.guideProg.progress(5); !reading {
		t.Fatal("the end of the older download ended the newer one")
	}
	newDone()
	if _, reading := e.s.guideProg.progress(5); reading {
		t.Fatal("the newer download still reads after its end")
	}
}

// TestOnlyOfferedGetLogosAndGuide: entries outside the offer get no logo fetch and no programmes;
// back in the offer they get both.
func TestOnlyOfferedGetLogosAndGuide(t *testing.T) {
	t.Run("logos", func(t *testing.T) {
		e, c, chs := logoEnv(t, 3, nil)
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET logo_state = 'none'`); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.TakeOutChannels(t.Context(), []int64{chs[0]}, false); err != nil {
			t.Fatal(err)
		}
		c.reset(nil)
		if err := e.s.FetchLogos(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := c.counts(); len(got) != 2 || got["/k0.png"] != 0 {
			t.Fatalf("logos fetched %v, want those of K1 and K2", got)
		}
	})
	t.Run("guide", func(t *testing.T) {
		e, _, _, a := guideEnv(t)
		a.set(listAddress, "#EXTM3U url-tvg=\"http://198.51.100.20/epg.xml\"\n#EXTINF:-1 tvg-id=\"eins.de\",Eins\nhttp://198.51.100.7/1.ts\n"+
			"#EXTINF:-1 tvg-id=\"andere.de\",Andere\nhttp://198.51.100.7/2.ts\n")
		a.set(guideURL, xmltvAround(time.Now()))
		list := e.createList("Liste", listAddress, model.LiveSourceInput{})
		eins := e.channelsOf(list.ID)["Eins"]
		if _, err := e.s.TakeOutChannels(t.Context(), []int64{eins.id}, false); err != nil {
			t.Fatal(err)
		}
		programmes := func() string {
			e.s.bg.Wait()
			return sqlText(t, e, `SELECT count(*) FROM live_programmes WHERE epg_channel_id = 'eins.de'`)
		}
		if err := e.s.LoadGuides(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		if got := programmes(); got != "0" {
			t.Fatalf("%s programmes for an entry outside the offer", got)
		}
		entry := sqlText(t, e, `SELECT id FROM live_source_entries WHERE name = 'Eins'`)
		id, _ := strconv.ParseInt(entry, 10, 64)
		p, err := e.s.PreviewSourceList(t.Context(), list.ID, model.LiveListQuery{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.ApplySourceList(t.Context(), list.ID, model.LiveListApply{ListVersion: p.ListVersion,
			Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{id}}}}); err != nil {
			t.Fatal(err)
		}
		if err := e.s.LoadGuides(context.WithoutCancel(t.Context()), true); err != nil {
			t.Fatal(err)
		}
		if got := programmes(); got == "0" {
			t.Fatal("no programmes for the channel back in the offer")
		}
	})
}

// TestListStateRebuiltOnlyByListWrites: the state in memory survives the reload of a logo portion
// and is rebuilt after each write the list shows: own name, number, groups of a channel, a group's
// name, a sync, «Übernehmen», the take-out and «Nicht mehr als neu zeigen».
func TestListStateRebuiltOnlyByListWrites(t *testing.T) {
	e, c, chs := logoEnv(t, 3, nil)
	ctx := t.Context()
	src, _ := strconv.ParseInt(sqlText(t, e, `SELECT id FROM live_sources WHERE kind = 'list'`), 10, 64)
	group, err := e.s.CreateGroup(ctx, "Eigene")
	if err != nil {
		t.Fatal(err)
	}
	state := func() *listState {
		t.Helper()
		st, err := e.s.listState(ctx, src)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET logo_state = 'none'`); err != nil {
		t.Fatal(err)
	}
	before := state()
	c.reset(nil)
	if err := e.s.FetchLogos(ctx); err != nil {
		t.Fatal(err)
	}
	if len(c.counts()) != 3 || logoState(t, e, chs[0]) != logoOK {
		t.Fatalf("logos fetched %v", c.counts())
	}
	if state() != before {
		t.Fatal("the reload of a logo portion rebuilt the state")
	}
	name, number, entry := "Mein K", 77, sqlText(t, e, `SELECT entry_id FROM live_channels WHERE id = ?`, chs[2])
	entryID, _ := strconv.ParseInt(entry, 10, 64)
	for _, w := range []struct {
		name  string
		write func() error
	}{
		{"own name", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{Name: &name})
			return err
		}},
		{"number", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{Number: &number})
			return err
		}},
		{"groups of a channel", func() error {
			_, err := e.s.UpdateChannel(ctx, chs[0], model.LiveChannelInput{GroupIDs: &[]int64{group.ID}})
			return err
		}},
		{"group in bulk", func() error {
			_, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{chs[1]}, AddGroupID: &group.ID})
			return err
		}},
		{"group name", func() error { n := "Andere"; _, err := e.s.UpdateGroup(ctx, group.ID, &n, nil); return err }},
		{"sync", func() error { _, err := e.s.RefreshSource(ctx, src, false); return err }},
		{"take-out", func() error { _, err := e.s.TakeOutChannels(ctx, []int64{chs[2]}, false); return err }},
		{"apply", func() error {
			_, err := e.s.ApplySourceList(ctx, src, model.LiveListApply{ListVersion: state().version,
				Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{entryID}}}})
			return err
		}},
		{"seen", func() error {
			if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_source_entries SET is_new = 1`); err != nil {
				return err
			}
			_, err := e.s.MarkSourceEntriesSeen(ctx, src, model.LiveSeenInput{Refs: []model.LiveEntryRef{{EntryID: entryID}}, ListVersion: listVersion(t, e, src)})
			return err
		}},
	} {
		st := state()
		if err := w.write(); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		if state() == st {
			t.Errorf("%s: the state was not rebuilt", w.name)
		}
	}
}

// TestApplyKeepsTarget: the target «Übernehmen» stores for a chosen group also holds for a group
// without a title, so an entry of it taken over after a later sync lands there; beyond groupsMax the named target
// keeps its name (no group now) for later instead of forgetting it.
func TestApplyKeepsTarget(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	list := syncList("/Lokal Eins", "News/Nachrichten Eins")
	e.answer().set(listAddress, list)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	untitled, _ := strconv.ParseInt(e.text(`SELECT id FROM live_source_groups WHERE title = ''`), 10, 64)
	lokal := e.channelsOf(src.ID)["Lokal Eins"]
	if _, err := e.s.TakeOutChannels(t.Context(), []int64{lokal.id}, false); err != nil {
		t.Fatal(err)
	}
	entry, _ := strconv.ParseInt(e.text(`SELECT id FROM live_source_entries WHERE name = 'Lokal Eins'`), 10, 64)
	p, err := e.s.PreviewSourceList(t.Context(), src.ID, model.LiveListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ApplySourceList(t.Context(), src.ID, model.LiveListApply{ListVersion: p.ListVersion,
		Steps:   []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{entry}}},
		Targets: map[int64]model.LiveGroupTarget{untitled: {Kind: model.LiveTargetNew, Name: "Lokal"}}}); err != nil {
		t.Fatal(err)
	}
	e.refresh(src.ID, list+syncList("/Lokal Zwei")[len("#EXTM3U url-tvg=\"http://198.51.100.9/epg.xml\"\n"):])
	entry, _ = strconv.ParseInt(e.text(`SELECT id FROM live_source_entries WHERE name = 'Lokal Zwei'`), 10, 64)
	if _, err := e.s.ApplySourceList(t.Context(), src.ID, model.LiveListApply{ListVersion: listVersion(t, e, src.ID),
		Steps: []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{entry}}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT group_concat(c.name, ',') FROM live_channels AS c JOIN live_channel_groups AS cg ON cg.channel_id = c.id
		JOIN live_groups AS g ON g.id = cg.group_id WHERE g.name = 'Lokal' ORDER BY c.id`); got != "Lokal Eins,Lokal Zwei" {
		t.Fatalf("group «Lokal» %q", got)
	}

	// No room for a new group: the name stays on the group of the source, no group now.
	if _, err := e.db.Write.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO live_groups (name, position, created_at) SELECT 'G' || i, 100 + i, 1 FROM n`, groupsMax); err != nil {
		t.Fatal(err)
	}
	news, _ := strconv.ParseInt(e.text(`SELECT id FROM live_source_groups WHERE title = 'News'`), 10, 64)
	nachrichten := e.channelsOf(src.ID)["Nachrichten Eins"]
	if _, err := e.s.TakeOutChannels(t.Context(), []int64{nachrichten.id}, false); err != nil {
		t.Fatal(err)
	}
	entry, _ = strconv.ParseInt(e.text(`SELECT id FROM live_source_entries WHERE name = 'Nachrichten Eins'`), 10, 64)
	p, err = e.s.PreviewSourceList(t.Context(), src.ID, model.LiveListQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ApplySourceList(t.Context(), src.ID, model.LiveListApply{ListVersion: p.ListVersion,
		Steps:   []model.LiveListStep{{Kind: model.LiveStepMark, EntryIDs: []int64{entry}}},
		Targets: map[int64]model.LiveGroupTarget{news: {Kind: model.LiveTargetNew, Name: "Voll"}}}); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT coalesce(group_id, '-') || ':' || coalesce(group_name, '-') FROM live_source_groups WHERE id = ?`, news); got != "-:Voll" {
		t.Fatalf("target beyond the limit %s", got)
	}
}

// TestSeenVersionConflict: «Nicht mehr zeigen» names the list_version the page showed; for all or by
// references, another version (also one a sync commits right before the write) is
// ErrLiveListChanged and no entry changes.
func TestSeenVersionConflict(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	newCount := func() string { return sqlText(t, e, `SELECT count(*) FROM live_source_entries WHERE is_new = 1`) }
	before := newCount()
	v := listVersion(t, e, 1)
	for label, in := range map[string]model.LiveSeenInput{
		"all":  {ListVersion: v + 1, All: true},
		"refs": {ListVersion: v + 1, Refs: []model.LiveEntryRef{{EntryID: 301}}},
	} {
		if _, err := e.s.MarkSourceEntriesSeen(ctx, 1, in); !errors.Is(err, model.ErrLiveListChanged) {
			t.Errorf("%s with another version: %v", label, err)
		}
	}
	meanwhileWrite(t, e, `UPDATE live_sources SET list_version = list_version + 1 WHERE id = 1`)
	if _, err := e.s.MarkSourceEntriesSeen(ctx, 1, model.LiveSeenInput{ListVersion: v, All: true}); !errors.Is(err, model.ErrLiveListChanged) {
		t.Fatalf("a sync right before the write: %v", err)
	}
	if got := newCount(); got != before {
		t.Fatalf("new entries %s, before %s", got, before)
	}
	n, err := e.s.MarkSourceEntriesSeen(ctx, 1, model.LiveSeenInput{ListVersion: v + 1, Refs: []model.LiveEntryRef{{EntryID: 301}, {EntryID: 302}}})
	if err != nil || n != 2 {
		t.Fatalf("the current version: %d %v", n, err)
	}
}
