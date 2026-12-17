package live

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/epg"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The search of the page «Sender», the bulk changes and the groups in bulk (concept 31 package 14.4,
// plan 20.3.6), on listFixture.

func channelIDs(list []model.LiveAdminChannel) []int64 {
	out := make([]int64, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}

// TestAdminChannelSearch: the search filters, counts every facet without its own choice, sorts and
// pages; a search text finds own names, names from the source and groups, and counts the entries
// outside the offer per source; every bound is 422 invalid_value on its field.
func TestAdminChannelSearch(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	search := func(in model.LiveAdminChannelQuery) model.LiveAdminChannelPage {
		t.Helper()
		p, err := e.s.SearchAdminChannels(ctx, in)
		if err != nil {
			t.Fatalf("search %+v: %v", in, err)
		}
		return p
	}

	all := search(model.LiveAdminChannelQuery{})
	if all.Total != 6 || all.Matching != 6 || !slices.Equal(channelIDs(all.Channels), []int64{1001, 1002, 1003, 1004, 1005, 1100}) {
		t.Fatalf("all: total %d matching %d %v", all.Total, all.Matching, channelIDs(all.Channels))
	}
	if f := all.Facets; f == nil || f.Sources["1"] != 5 || f.Sources["3"] != 1 || f.Prefixes["CH"] != 3 || f.Prefixes["DE"] != 1 ||
		f.Groups["10"] != 3 || f.Groups["20"] != 2 || f.KeepWarm["true"] != 1 || f.Logos[model.LiveLogoOK] != 1 {
		t.Fatalf("facets %+v", all.Facets)
	}
	if all.Outside != nil {
		t.Fatalf("outside without a search text %+v", all.Outside)
	}
	c := all.Channels[0]
	if !c.HasSourceGroup || c.SourceGroupTitle != "CH| SPORT ALPIN" || !c.SourceGroupChosen || c.Logo != model.LiveLogoOK || c.AddedAt.IsZero() {
		t.Fatalf("channel 1001 %+v", c)
	}
	if single := all.Channels[5]; single.HasSourceGroup {
		t.Fatalf("a single address has no group of a source: %+v", single)
	}

	// A facet counts without its own choice, the others with theirs.
	ch := search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}})
	if ch.Matching != 3 || ch.Facets.Prefixes["DE"] != 1 || ch.Facets.Prefixes["CH"] != 3 || ch.Facets.Sources["3"] != 0 || ch.Facets.Groups["20"] != 0 {
		t.Fatalf("CH: matching %d facets %+v", ch.Matching, ch.Facets)
	}

	// The search text: an own name, a group, a name from the source.
	for q, want := range map[string][]int64{
		"mein sport": {1003},
		"favoriten":  {1004, 1005},
		"sport 4k":   {1003}, // its name from the source, under the own name «Mein Sport»
		"lokal":      {1005},
		"%":          {},
		"_":          {},
	} {
		got := search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: q}})
		if ids := channelIDs(got.Channels); !slices.Equal(ids, want) {
			t.Errorf("q %q: %v, want %v", q, ids, want)
		}
	}
	kino := search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: "kino"}})
	if !slices.Equal(channelIDs(kino.Channels), []int64{1004}) || len(kino.Outside) != 1 || kino.Outside[0].SourceID != 1 ||
		kino.Outside[0].SourceName != "Anbieter" || kino.Outside[0].Entries != 2 {
		t.Fatalf("kino: %v outside %+v", channelIDs(kino.Channels), kino.Outside)
	}

	// Sorting and pages; only the first page counts.
	byName := search(model.LiveAdminChannelQuery{Sort: model.LiveSortName})
	if got := channelIDs(byName.Channels); !slices.Equal(got, []int64{1001, 1002, 1004, 1100, 1005, 1003}) {
		t.Errorf("by name %v", got)
	}
	page := search(model.LiveAdminChannelQuery{Offset: 2, Limit: 2})
	if !slices.Equal(channelIDs(page.Channels), []int64{1003, 1004}) || page.Facets != nil || page.Matching != 6 {
		t.Fatalf("page 2: %v facets %v", channelIDs(page.Channels), page.Facets)
	}

	many := make([]int64, model.LiveFilterValuesMax+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for name, c := range map[string]struct {
		in   model.LiveAdminChannelQuery
		want string
	}{
		"long text":   {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: strings.Repeat("a", model.LiveSearchMaxLen+1)}}, "q/invalid_value"},
		"many words":  {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: strings.Repeat("a ", model.LiveSearchMaxWords+1)}}, "q/invalid_value"},
		"sources":     {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{SourceIDs: many}}, "filter/invalid_value"},
		"groups":      {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{GroupIDs: many}}, "filter/invalid_value"},
		"state":       {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{States: []string{"gone"}}}, "filter/invalid_value"},
		"guide":       {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Guide: []string{"auto"}}}, "filter/invalid_value"},
		"logo":        {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Logos: []string{"maybe"}}}, "filter/invalid_value"},
		"quality":     {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Qualities: []string{"8K"}}}, "filter/invalid_value"},
		"sort":        {model.LiveAdminChannelQuery{Sort: "random"}, "sort/invalid_value"},
		"negative":    {model.LiveAdminChannelQuery{Offset: -1}, "offset/invalid_value"},
		"large limit": {model.LiveAdminChannelQuery{Limit: 100000}, "limit/invalid_value"},
	} {
		if _, err := e.s.SearchAdminChannels(ctx, c.in); fieldCode(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
}

// TestBulkBySelectionExcept: a bulk change by selection takes the channels matching the filter now
// except the exceptions; a dry run stores nothing; ids and a selection together, no change or two,
// and bounds are refused.
func TestBulkBySelectionExcept(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	off := false
	sel := &model.LiveChannelSelection{Filter: model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}, ExceptIDs: []int64{1002}}
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, Enabled: &off, DryRun: true})
	if err != nil || dry.Updated != 2 || dry.Watching == nil {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if got := sqlText(t, e, `SELECT group_concat(enabled, '') FROM (SELECT enabled FROM live_channels WHERE id IN (1001, 1002, 1003) ORDER BY id)`); got != "111" {
		t.Fatalf("dry run stored: %s", got)
	}
	res, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, Enabled: &off})
	if err != nil || res.Updated != 2 {
		t.Fatalf("by selection: %+v %v", res, err)
	}
	if got := sqlText(t, e, `SELECT group_concat(enabled, '') FROM (SELECT enabled FROM live_channels WHERE id IN (1001, 1002, 1003, 1004) ORDER BY id)`); got != "0101" {
		t.Fatalf("enabled after the change: %s", got)
	}

	// Into a group by name: made at the end when missing, found without regard to case.
	name := "  sport  "
	in, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1004, 1005, 9999}, AddGroupName: &name})
	if err != nil || in.Updated != 2 || in.GroupID == 0 {
		t.Fatalf("into a named group: %+v %v", in, err)
	}
	again := "SPORT"
	if dup, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001}, AddGroupName: &again, DryRun: true}); err != nil || dup.GroupID != in.GroupID {
		t.Fatalf("same name: %+v %v", dup, err)
	}

	many := make([]int64, bulkMax+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	on := true
	bad := ""
	for name, c := range map[string]struct {
		in   model.LiveChannelsInput
		want string
	}{
		"nothing":      {model.LiveChannelsInput{Enabled: &on}, "ids/required"},
		"both":         {model.LiveChannelsInput{IDs: []int64{1001}, Selection: sel, Enabled: &on}, "ids/invalid_value"},
		"too many":     {model.LiveChannelsInput{IDs: many, Enabled: &on}, "ids/invalid_value"},
		"exceptions":   {model.LiveChannelsInput{Selection: &model.LiveChannelSelection{ExceptIDs: many}, Enabled: &on}, "selection/invalid_value"},
		"long text":    {model.LiveChannelsInput{Selection: &model.LiveChannelSelection{Filter: model.LiveAdminChannelFilter{Q: strings.Repeat("a", 201)}}, Enabled: &on}, "selection/invalid_value"},
		"no change":    {model.LiveChannelsInput{IDs: []int64{1001}}, "change/required"},
		"two changes":  {model.LiveChannelsInput{IDs: []int64{1001}, Enabled: &on, KeepWarm: &on}, "change/invalid_value"},
		"empty name":   {model.LiveChannelsInput{IDs: []int64{1001}, AddGroupName: &bad}, "addGroupName/invalid_value"},
		"epg mode":     {model.LiveChannelsInput{IDs: []int64{1001}, Epg: &model.LiveChannelsEpg{Mode: "auto"}}, "epg/invalid_value"},
		"keep warm":    {model.LiveChannelsInput{IDs: []int64{1001, 1002}, KeepWarm: &on}, "keepWarm/keep_warm_exceeds_slots"},
		"order alone":  {model.LiveChannelsInput{IDs: []int64{1001}, Enabled: &on, NumberOrder: model.LiveSortName}, "numberOrder/invalid_value"},
		"number range": {model.LiveChannelsInput{IDs: []int64{1001}, NumberFrom: new(int)}, "numberFrom/invalid_value"},
	} {
		if _, err := e.s.UpdateChannels(ctx, c.in); fieldCode(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	var refused *model.LiveFieldError
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001, 1002}, KeepWarm: &on}); !errors.As(err, &refused) ||
		refused.SourceID != 1 {
		t.Fatalf("keep warm names its source: %+v", refused)
	}
}

// TestBulkNumberPlan: «Nummern ab» numbers the channels in the order of their numbers or names,
// skips the numbers of the others, names the first four and the last; a dry run stores nothing; past
// 99999 a dry run says so and the write is 422 numbers_exceed_max.
func TestBulkNumberPlan(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	from := 10
	ids := []int64{1003, 1001, 1002}
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, NumberFrom: &from, DryRun: true})
	if err != nil || dry.Updated != 3 || dry.Numbers == nil {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	p := dry.Numbers
	want := []model.LiveNumberItem{{ChannelID: 1001, Name: "CH: Sport 1 HD", Before: 1, Number: 11}, {ChannelID: 1002, Name: "CH: Sport 2 FHD", Before: 2, Number: 12},
		{ChannelID: 1003, Name: "Mein Sport", Before: 3, Number: 13}}
	if !slices.Equal(p.First, want) || p.Last == nil || *p.Last != want[2] || p.Skipped != 1 || p.ExceedsMax {
		t.Fatalf("plan %+v last %+v", p, p.Last)
	}
	if got := sqlText(t, e, `SELECT group_concat(number, ',') FROM (SELECT number FROM live_channels WHERE id IN (1001, 1002, 1003) ORDER BY id)`); got != "1,2,3" {
		t.Fatalf("dry run stored: %s", got)
	}
	byName, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, NumberFrom: &from, NumberOrder: model.LiveSortName})
	if err != nil || byName.Numbers.First[2].ChannelID != 1003 || byName.Numbers.First[0].ChannelID != 1001 {
		t.Fatalf("by name: %+v %v", byName.Numbers, err)
	}
	if got := sqlText(t, e, `SELECT group_concat(number, ',') FROM (SELECT number FROM live_channels WHERE id IN (1001, 1002, 1003) ORDER BY id)`); got != "11,12,13" {
		t.Fatalf("numbers: %s", got)
	}
	if got := e.s.channelOf(1003).number; got != 13 {
		t.Fatalf("catalog number %d", got)
	}

	high := numberMax - 1
	over, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, NumberFrom: &high, DryRun: true})
	if err != nil || !over.Numbers.ExceedsMax || over.Numbers.Last.Number != numberMax+1 {
		t.Fatalf("past the end, dry: %+v %v", over.Numbers, err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, NumberFrom: &high}); fieldCode(err) != "numberFrom/"+model.LiveNumbersExceedMax {
		t.Fatalf("past the end: %v", err)
	}
}

// TestBulkEpg: «Keine» stores a mapping by hand without a source; confirming takes the best
// suggestion as a mapping by hand; a search in a source never loaded queues it (dry: only says so);
// a source that is no programme source or unknown is 422 on epg.
func TestBulkEpg(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	none, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001, 9999}, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkNone}})
	if err != nil || none.Updated != 1 {
		t.Fatalf("none: %+v %v", none, err)
	}
	if got := sqlText(t, e, `SELECT epg_mode || ':' || coalesce(epg_source_id, '-') FROM live_channels WHERE id = 1001`); got != "manual:-" {
		t.Fatalf("mapping of «Keine»: %s", got)
	}

	e.s.dropSuggestions(nil, map[int64][]epg.Candidate{1002: {{SourceID: 2, EpgID: "sport2.example", Name: "Sport 2", Score: 0.9}}})
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001, 1002}, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkConfirm}, DryRun: true})
	if err != nil || dry.Suggested == nil || *dry.Suggested != 1 {
		t.Fatalf("confirm, dry: %+v %v", dry, err)
	}
	conf, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001, 1002}, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkConfirm}})
	if err != nil || conf.Updated != 1 {
		t.Fatalf("confirm: %+v %v", conf, err)
	}
	if got := sqlText(t, e, `SELECT epg_mode || ':' || epg_source_id || ':' || epg_channel_id FROM live_channels WHERE id = 1002`); got != "manual:2:sport2.example" {
		t.Fatalf("confirmed mapping: %s", got)
	}

	queued, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1004}, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkSearchSource, SourceID: 2}, DryRun: true})
	if err != nil || !queued.LoadQueued || queued.Updated != 0 {
		t.Fatalf("search in a source never loaded: %+v %v", queued, err)
	}
	for _, src := range []int64{1, 9999} {
		if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1004}, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkSearchSource, SourceID: src}}); fieldCode(err) != "epg/invalid_value" {
			t.Errorf("source %d: %v", src, err)
		}
	}
}

// TestGroupsBulkAndMove: groups are hidden and shown in bulk (unknown ids left out) and one moves to
// a place, the others keeping their order; an unknown group is 404, a place outside 422.
func TestGroupsBulkAndMove(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	n, err := e.s.UpdateGroups(ctx, []int64{10, 20, 10, 9999}, true)
	if err != nil || n != 2 {
		t.Fatalf("hide: %d %v", n, err)
	}
	if got := sqlText(t, e, `SELECT group_concat(id || '=' || hidden, ' ') FROM (SELECT id, hidden FROM live_groups ORDER BY id)`); got != "10=1 20=1 21=0" {
		t.Fatalf("hidden %s", got)
	}
	if c := e.s.channelOf(1001); c.enabled {
		t.Fatal("a channel only in hidden groups is on")
	}
	if n, err := e.s.UpdateGroups(ctx, []int64{20}, false); err != nil || n != 1 {
		t.Fatalf("show: %d %v", n, err)
	}
	for _, ids := range [][]int64{nil, make([]int64, groupBulkMax+1)} {
		if _, err := e.s.UpdateGroups(ctx, ids, true); fieldCode(err) != "ids/invalid_value" {
			t.Errorf("%d ids: %v", len(ids), err)
		}
	}

	if err := e.s.MoveGroup(ctx, 21, 1); err != nil {
		t.Fatal(err)
	}
	order := func() string {
		t.Helper()
		gs, err := e.s.ListGroups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, g := range gs {
			names = append(names, g.Name)
		}
		return strings.Join(names, ",")
	}
	if got := order(); got != "Kino,Sport Alpin,Favoriten" {
		t.Fatalf("after moving Kino to 1: %s", got)
	}
	if err := e.s.MoveGroup(ctx, 21, 3); err != nil || order() != "Sport Alpin,Favoriten,Kino" {
		t.Fatalf("to the end: %s %v", order(), err)
	}
	if err := e.s.MoveGroup(ctx, 9999, 1); !isNotFound(err) {
		t.Fatalf("unknown: %v", err)
	}
	for _, pos := range []int{0, 4} {
		if err := e.s.MoveGroup(ctx, 21, pos); fieldCode(err) != "position/invalid_value" {
			t.Errorf("position %d: %v", pos, err)
		}
	}
}

// TestDeleteGroupKeepsNameForRecreation: deleting groups in bulk names the facts in a dry run (the
// channels, those left without a group, the groups a source makes again) and stores nothing; the
// write deletes through dropGroups, so a chosen group of a source keeps the name of its group; the
// single delete does the same.
func TestDeleteGroupKeepsNameForRecreation(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	dry, err := e.s.DeleteGroups(ctx, []int64{10, 21, 9999}, true)
	want := model.LiveGroupsDeleted{Deleted: 2, Channels: 4, Orphans: 3, Recreated: []string{"Sport Alpin"}, RecreatedCount: 1}
	if err != nil || dry.Deleted != want.Deleted || dry.Channels != want.Channels || dry.Orphans != want.Orphans ||
		!slices.Equal(dry.Recreated, want.Recreated) || dry.RecreatedCount != want.RecreatedCount {
		t.Fatalf("dry run %+v %v, want %+v", dry, err, want)
	}
	if got := sqlText(t, e, `SELECT count(*) FROM live_groups`); got != "3" {
		t.Fatalf("dry run deleted: %s groups", got)
	}
	gs, err := e.s.ListGroups(ctx)
	if err != nil || gs[0].RecreatedBy != 1 || gs[0].OriginSourceID != 1 || gs[1].OriginSourceID != 0 {
		t.Fatalf("groups %+v %v", gs, err)
	}
	if _, err := e.s.DeleteGroups(ctx, []int64{10}, false); err != nil {
		t.Fatal(err)
	}
	if got := sqlText(t, e, `SELECT coalesce(group_id, '-') || ':' || coalesce(group_name, '-') FROM live_source_groups WHERE id = 1`); got != "-:Sport Alpin" {
		t.Fatalf("source group after deleting its group: %s", got)
	}
	if err := e.s.DeleteGroup(ctx, 21); err != nil {
		t.Fatal(err)
	}
	if got := sqlText(t, e, `SELECT group_concat(name, ',') FROM live_groups`); got != "Favoriten" {
		t.Fatalf("groups left: %s", got)
	}
	if _, err := e.s.DeleteGroups(ctx, nil, true); fieldCode(err) != "ids/invalid_value" {
		t.Fatalf("no ids: %v", err)
	}
}
