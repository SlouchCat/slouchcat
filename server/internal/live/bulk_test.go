package live

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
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
	// By source: the source, then the title of its group (none first), then the number.
	bySource := search(model.LiveAdminChannelQuery{Sort: model.LiveSortSource})
	if got := channelIDs(bySource.Channels); !slices.Equal(got, []int64{1005, 1001, 1002, 1003, 1004, 1100}) {
		t.Errorf("by source %v", got)
	}
	// «-wort» leaves out what holds the word: «Mein Sport» (1003) is out.
	if got := channelIDs(search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: "sport -mein"}}).Channels); !slices.Equal(got, []int64{1001, 1002}) {
		t.Errorf("sport -mein: %v", got)
	}
	// An offset past the end: an empty page, the counts stay.
	past := search(model.LiveAdminChannelQuery{Offset: 10, Limit: 5})
	if len(past.Channels) != 0 || past.Matching != 6 {
		t.Fatalf("past the end: %v matching %d", channelIDs(past.Channels), past.Matching)
	}
	// The logo filter: a logo not fetched yet is pending while the logo job will fetch it (on and
	// listed), else none.
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET logo_url_enc = 'x', logo_state = 'none' WHERE id IN (1002, 1004);
		UPDATE live_channels SET enabled = 0 WHERE id = 1004`); err != nil {
		t.Fatal(err)
	}
	logos := search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Logos: []string{model.LiveLogoPending}}})
	if got := channelIDs(logos.Channels); !slices.Equal(got, []int64{1002}) || logos.Facets.Logos[model.LiveLogoNone] != 4 {
		t.Fatalf("pending logos %v, facets %+v", got, logos.Facets.Logos)
	}
	// «Diese Sender zeigen»: the channels that came into the offer at or after a time.
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET created_at = 5000 WHERE id = 1005`); err != nil {
		t.Fatal(err)
	}
	since := search(model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{AddedSince: time.UnixMilli(5000)}})
	if got := channelIDs(since.Channels); !slices.Equal(got, []int64{1005}) || since.Total != 6 {
		t.Errorf("added since: %v total %d", got, since.Total)
	}

	// withinIds: which of the given channels match the filter, all of them in their order, on the
	// first page only, whatever the page, the sort and the limit; unknown ids are left out.
	within := func(q model.LiveAdminChannelQuery) []int64 {
		t.Helper()
		page := search(q)
		return page.WithinMatching
	}
	sport := model.LiveAdminChannelFilter{Q: "sport"}
	if got := within(model.LiveAdminChannelQuery{Filter: sport, Sort: "name", Limit: 1, WithinIDs: []int64{1003, 9999, 1004, 1001}}); !slices.Equal(got, []int64{1003, 1001}) {
		t.Errorf("within some: %v", got)
	}
	if got := within(model.LiveAdminChannelQuery{Filter: sport, WithinIDs: []int64{1004, 1005}}); got == nil || len(got) != 0 {
		t.Errorf("within none: %#v", got)
	}
	if got := within(model.LiveAdminChannelQuery{Filter: sport}); got != nil {
		t.Errorf("without withinIds: %v", got)
	}
	if got := within(model.LiveAdminChannelQuery{Filter: sport, Offset: 1, WithinIDs: []int64{1001}}); got != nil {
		t.Errorf("within on a later page: %v", got)
	}
	plain, withIDs := search(model.LiveAdminChannelQuery{Filter: sport}), search(model.LiveAdminChannelQuery{Filter: sport, WithinIDs: []int64{1001}})
	withIDs.WithinMatching = nil
	if !reflect.DeepEqual(plain, withIDs) {
		t.Errorf("withinIds changed the answer: %+v / %+v", plain, withIDs)
	}

	many := make([]int64, model.LiveFilterValuesMax+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	tooMany := make([]int64, bulkMax+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	for name, c := range map[string]struct {
		in   model.LiveAdminChannelQuery
		want string
	}{
		"long text":    {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: strings.Repeat("a", model.LiveSearchMaxLen+1)}}, "q/invalid_value"},
		"many words":   {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: strings.Repeat("a ", model.LiveSearchMaxWords+1)}}, "q/invalid_value"},
		"sources":      {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{SourceIDs: many}}, "filter/invalid_value"},
		"groups":       {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{GroupIDs: many}}, "filter/invalid_value"},
		"state":        {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{States: []string{"gone"}}}, "filter/invalid_value"},
		"guide":        {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Guide: []string{"auto"}}}, "filter/invalid_value"},
		"logo":         {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Logos: []string{"maybe"}}}, "filter/invalid_value"},
		"quality":      {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Qualities: []string{"8K"}}}, "filter/invalid_value"},
		"sort":         {model.LiveAdminChannelQuery{Sort: "random"}, "sort/invalid_value"},
		"negative":     {model.LiveAdminChannelQuery{Offset: -1}, "offset/invalid_value"},
		"huge offset":  {model.LiveAdminChannelQuery{Offset: math.MaxInt}, "offset/invalid_value"},
		"long prefix":  {model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Prefixes: []string{"ABCDEFGHI"}}}, "filter/invalid_value"},
		"large limit":  {model.LiveAdminChannelQuery{Limit: 100000}, "limit/invalid_value"},
		"within many":  {model.LiveAdminChannelQuery{WithinIDs: tooMany}, "withinIds/too_long"},
		"within twice": {model.LiveAdminChannelQuery{WithinIDs: []int64{1001, 1001}}, "withinIds/invalid_value"},
		"within zero":  {model.LiveAdminChannelQuery{WithinIDs: []int64{0}}, "withinIds/invalid_value"},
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
	sel := &model.LiveChannelSelection{Filter: model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}, ExceptIDs: []int64{1002}, Expected: 2}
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
		"too many":     {model.LiveChannelsInput{IDs: many, Enabled: &on}, "ids/too_long"},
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
	// With the job queue as in the server: the confirmation queues the load of the programmes.
	// Without one the load would run at once in the background, fail on the made-up source 2 and
	// mark the mapping confirmed here stale and the source loaded, racing with the checks below.
	q := jobs.NewQueue(e.db.Write, time.Now)
	e.s.o.queue = q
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
	if active, err := q.ListActive(ctx, JobEpgLoad); err != nil || len(active) != 1 {
		t.Fatalf("loads queued by the confirmation: %d %v", len(active), err)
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

// meanwhileWrite runs a statement right before the next write transaction of the service begins, as
// if another request had committed between the read of a request and its write.
func meanwhileWrite(t *testing.T, e *env, query string, args ...any) {
	t.Helper()
	f := func() {
		if _, err := e.db.Write.Exec(query, args...); err != nil {
			t.Error(err)
		}
	}
	e.s.txBegin.Store(&f)
}

// TestBulkSelectionChanged: a bulk change by selection resolves the selection again inside its
// write; a channel that came in between the count of the dialog and the write answers
// ErrLiveSelectionChanged and nothing changes; the matching count goes through; a dry run ignores
// the count.
func TestBulkSelectionChanged(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	off := false
	sel := &model.LiveChannelSelection{Filter: model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}, Expected: 3}
	enabled := func() string {
		t.Helper()
		return sqlText(t, e, `SELECT group_concat(enabled, '') FROM (SELECT enabled FROM live_channels WHERE id IN (1001, 1002, 1003, 1006) ORDER BY id)`)
	}
	// Entry 103 («CH: …», prefix CH) comes into the offer as channel 1006 between count and write.
	meanwhileWrite(t, e, `INSERT INTO live_channels (id, source_id, entry_id, source_key, name, number, stream_url_enc, created_at)
		SELECT 1006, 1, id, source_key, name, 40, stream_url_enc, 1 FROM live_source_entries WHERE id = 103`)
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, Enabled: &off}); !errors.Is(err, model.ErrLiveSelectionChanged) {
		t.Fatalf("a channel added meanwhile: %v, want ErrLiveSelectionChanged", err)
	}
	if got := enabled(); got != "1111" {
		t.Fatalf("changed although refused: %s", got)
	}
	// The other changes check inside their write too.
	state := func() string {
		t.Helper()
		return sqlText(t, e, `SELECT group_concat(id || ':' || number || ':' || epg_mode, ' ') || ' groups ' || (SELECT count(*) FROM live_groups)
			FROM (SELECT * FROM live_channels ORDER BY id)`)
	}
	before := state()
	from, name := 50, "Neu"
	for label, in := range map[string]model.LiveChannelsInput{
		"number":  {Selection: sel, NumberFrom: &from},
		"group":   {Selection: sel, AddGroupName: &name},
		"epg":     {Selection: sel, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkNone}},
		"takeOut": {Selection: sel, TakeOut: true},
	} {
		if _, err := e.s.UpdateChannels(ctx, in); !errors.Is(err, model.ErrLiveSelectionChanged) {
			t.Errorf("%s with a stale count: %v", label, err)
		}
	}
	if got := state(); got != before {
		t.Fatalf("a refused change stored: %s, before %s", got, before)
	}
	// A dry run answers with what it finds, whatever the count (the write that added 1006 reloads).
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: &model.LiveChannelSelection{Filter: sel.Filter}, Enabled: &off, DryRun: true})
	if err != nil || dry.Updated != 4 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	sel.Expected = 4
	res, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, Enabled: &off})
	if err != nil || res.Updated != 4 {
		t.Fatalf("matching count: %+v %v", res, err)
	}
	if got := enabled(); got != "0000" {
		t.Fatalf("enabled after the change: %s", got)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: &model.LiveChannelSelection{Expected: -1}, Enabled: &off}); fieldCode(err) != "selection/invalid_value" {
		t.Fatalf("a negative count: %v", err)
	}
}

// TestBulkBySelectionChanges: the changes of plan 20.3.9 through UpdateChannels by selection: taking
// out (single addresses skipped and counted, a group from the source that becomes empty stays),
// keeping warm, out of a group, numbering.
func TestBulkBySelectionChanges(t *testing.T) {
	e := listFixture(t)
	// With the job queue as in the server: it reads through the write pool, so the selection
	// resolved again inside the write must not ask it (a deadlock until the request ends).
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	by := func(f model.LiveAdminChannelFilter, n int) *model.LiveChannelSelection {
		return &model.LiveChannelSelection{Filter: f, Expected: n}
	}

	// «Kino» (from the source) holds only 1004; 1100 is a single address in no group.
	out, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: by(model.LiveAdminChannelFilter{GroupIDs: []int64{21, 0}}, 2), TakeOut: true})
	if err != nil || out.Updated != 1 || out.Skipped != 1 || len(out.GroupsDropped) != 0 || sqlText(t, e, `SELECT count(*) FROM live_groups WHERE id = 21`) != "1" {
		t.Fatalf("take out by selection: %+v %v", out, err)
	}
	if got := sqlText(t, e, `SELECT count(*) FROM live_channels WHERE id IN (1004, 1100)`); got != "1" {
		t.Fatalf("channels left of 1004 and 1100: %s", got)
	}

	// Keeping warm: 1003 is kept warm; with three slots one more may be.
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_sources SET slots = 3 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	on := true
	warm, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: by(model.LiveAdminChannelFilter{Q: "sport 1"}, 1), KeepWarm: &on})
	if err != nil || warm.Updated != 1 || !e.s.channelOf(1001).keepWarm {
		t.Fatalf("keep warm by selection: %+v %v", warm, err)
	}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: by(model.LiveAdminChannelFilter{Q: "sport 2"}, 1), KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("a third kept warm of three slots: %v", err)
	}

	// Out of a group: the dry run says what the write does.
	sportAlpin := int64(10)
	sel := by(model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}, 2)
	sel.ExceptIDs = []int64{1003}
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, RemoveGroupID: &sportAlpin, DryRun: true})
	if err != nil || dry.Updated != 2 {
		t.Fatalf("out of a group, dry: %+v %v", dry, err)
	}
	gone, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, RemoveGroupID: &sportAlpin})
	if err != nil || gone.Updated != 2 || !slices.Equal(groupOrder(t, e, sportAlpin), []int64{1003}) {
		t.Fatalf("out of a group: %+v %v, left %v", gone, err, groupOrder(t, e, sportAlpin))
	}

	// Numbering: the CH channels from 100 in the order of their numbers.
	from := 100
	num, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: by(model.LiveAdminChannelFilter{Prefixes: []string{"CH"}}, 3), NumberFrom: &from})
	if err != nil || num.Updated != 3 || num.Numbers == nil || num.Numbers.Last == nil || num.Numbers.Last.Number != 102 {
		t.Fatalf("numbering by selection: %+v %v", num, err)
	}
	if got := sqlText(t, e, `SELECT group_concat(number, ',') FROM (SELECT number FROM live_channels WHERE id IN (1001, 1002, 1003) ORDER BY id)`); got != "100,101,102" {
		t.Fatalf("numbers: %s", got)
	}
}

// TestBulkGroupDryRunCounts: the dry run of a change into a group (by id or by name) and out of one
// counts what the write changes: only channels not in the group yet, or only those in it.
func TestBulkGroupDryRunCounts(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	ids := []int64{1001, 1004, 1005, 9999} // 1001 is in «Sport Alpin» (10) already
	g := int64(10)
	name := "sport alpin"
	for label, in := range map[string]model.LiveChannelsInput{
		"addGroupId":   {IDs: ids, AddGroupID: &g},
		"addGroupName": {IDs: ids, AddGroupName: &name},
	} {
		t.Run(label, func(t *testing.T) {
			e := listFixture(t)
			dryIn := in
			dryIn.DryRun = true
			dry, err := e.s.UpdateChannels(t.Context(), dryIn)
			if err != nil {
				t.Fatal(err)
			}
			res, err := e.s.UpdateChannels(t.Context(), in)
			if err != nil || dry.Updated != 2 || res.Updated != dry.Updated {
				t.Fatalf("dry run %d, write %+v %v; want 2 both", dry.Updated, res, err)
			}
		})
	}
	dry, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, RemoveGroupID: &g, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: ids, RemoveGroupID: &g})
	if err != nil || dry.Updated != 1 || res.Updated != 1 {
		t.Fatalf("out of a group: dry run %d, write %+v %v; want 1 both", dry.Updated, res, err)
	}
}

// TestBulkKeepWarmCheckedInsideTheWrite: keeping warm is checked again inside the write against the
// database: a channel kept warm meanwhile (the catalog not reloaded yet) counts.
func TestBulkKeepWarmCheckedInsideTheWrite(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_sources SET slots = 3 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	on := true
	meanwhileWrite(t, e, `UPDATE live_channels SET keep_warm = 1 WHERE id = 1002`) // 1003 is kept warm already
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{IDs: []int64{1001}, KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("a third kept warm meanwhile: %v", err)
	}
	if got := sqlText(t, e, `SELECT keep_warm FROM live_channels WHERE id = 1001`); got != "0" {
		t.Fatalf("1001 kept warm although refused: %s", got)
	}
	// The dialog of one channel the same way: the catalog still knows only 1003 kept warm.
	if _, err := e.s.UpdateChannel(ctx, 1001, model.LiveChannelInput{KeepWarm: &on}); fieldCode(err) != "keepWarm/keep_warm_exceeds_slots" {
		t.Fatalf("one channel with a third kept warm meanwhile: %v", err)
	}
	if got := sqlText(t, e, `SELECT keep_warm FROM live_channels WHERE id = 1001`); got != "0" {
		t.Fatalf("1001 kept warm by its dialog although refused: %s", got)
	}
}

// TestSearchSourceKeepsSuggestionsOutsideTheSelection: a search in a programme source by selection
// changes the suggestions only of the channels still selected inside its write; one that left the
// selection meanwhile (another took its place, the count holds) keeps its suggestion.
func TestSearchSourceKeepsSuggestionsOutsideTheSelection(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_sources SET sync_at = 1 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	// «Favoriten» holds 1004 and 1005; meanwhile 1005 leaves it and 1001 comes in.
	e.s.suggest.Store(&map[int64][]epg.Candidate{1005: {{SourceID: 2, EpgID: "lokal.example", Name: "Lokal"}}})
	meanwhileWrite(t, e, `UPDATE live_channel_groups SET channel_id = 1001 WHERE channel_id = 1005 AND group_id = 20`)
	sel := &model.LiveChannelSelection{Filter: model.LiveAdminChannelFilter{GroupIDs: []int64{20}}, Expected: 2}
	if _, err := e.s.UpdateChannels(ctx, model.LiveChannelsInput{Selection: sel, Epg: &model.LiveChannelsEpg{Mode: model.LiveEpgBulkSearchSource, SourceID: 2}}); err != nil {
		t.Fatal(err)
	}
	if !e.s.suggested(1005) {
		t.Fatal("the search dropped the suggestion of a channel no longer selected")
	}
}

// TestNamesCollateAndFold: names sort by collation («Öko 1» before «XKT», not after it as bytes
// would), and a name stored decomposed (NFD) is found by a word typed composed (NFC).
func TestNamesCollateAndFold(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	for id, own := range map[int64]string{1001: "XKT", 1002: "Öko 1", 1004: "Münster TV"} {
		if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET own_name = ? WHERE id = ?`, own, id); err != nil {
			t.Fatal(err)
		}
	}
	byName, err := e.s.SearchAdminChannels(ctx, model.LiveAdminChannelQuery{Sort: model.LiveSortName})
	if err != nil {
		t.Fatal(err)
	}
	// Einzeln, Lokal TV, Mein Sport, Münster TV, Öko 1, XKT.
	if got := channelIDs(byName.Channels); !slices.Equal(got, []int64{1100, 1005, 1003, 1004, 1002, 1001}) {
		t.Errorf("by name %v", got)
	}
	found, err := e.s.SearchAdminChannels(ctx, model.LiveAdminChannelQuery{Filter: model.LiveAdminChannelFilter{Q: "MÜNSTER"}})
	if err != nil || !slices.Equal(channelIDs(found.Channels), []int64{1004}) {
		t.Fatalf("NFD name by an NFC word: %v %v", channelIDs(found.Channels), err)
	}
}

// TestGuideTilesAddUpToTheFacet: the counters of the programme data count the channels of the page
// «Sender», missing ones too, as its filter «Programmdaten» does.
func TestGuideTilesAddUpToTheFacet(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET missing_since = ? WHERE id = 1002`, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	e.s.dropSuggestions(nil, map[int64][]epg.Candidate{1004: {{SourceID: 2, EpgID: "kino.example", Name: "Kino", Score: 0.8}},
		1002: {{SourceID: 2, EpgID: "sport.example", Name: "Sport", Score: 0.8}}})
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	ov, err := e.s.ListEpg(ctx)
	if err != nil {
		t.Fatal(err)
	}
	page, err := e.s.SearchAdminChannels(ctx, model.LiveAdminChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	g, c := page.Facets.Guide, ov.Counts
	tiles := map[string]int{model.LiveWayByID: c.ByID, model.LiveWayByName: c.ByName, model.LiveWayManual: c.Manual, model.LiveWayStale: c.Stale,
		model.LiveWaySuggested: c.Suggested, model.LiveWayLoading: c.Loading, model.LiveWayNone: c.None}
	sum := 0
	for way, n := range tiles {
		sum += n
		if g[way] != n {
			t.Errorf("%s: tile %d, facet %d", way, n, g[way])
		}
	}
	if sum != page.Total || c.Manual != 1 || c.Suggested != 2 {
		t.Fatalf("tiles %+v add up to %d of %d channels", c, sum, page.Total)
	}
	// The list «Vorschläge» leaves out the channel missing at the source; the tile still counts it.
	if len(ov.Suggestions) != 1 || ov.Suggestions[0].ChannelID != 1004 {
		t.Fatalf("suggestions %+v", ov.Suggestions)
	}
}

// TestDeleteHiddenGroupsBecomeVisible: deleting hidden groups counts the channels switched on whose
// every group is hidden and deleted (in the dry run and in the result): they become visible.
func TestDeleteHiddenGroupsBecomeVisible(t *testing.T) {
	e := listFixture(t)
	ctx := t.Context()
	if _, err := e.s.UpdateGroups(ctx, []int64{10, 21}, true); err != nil {
		t.Fatal(err)
	}
	// 1001 to 1003 are only in «Sport Alpin» (hidden), 1002 switched off; 1004 is also in «Favoriten».
	if _, err := e.db.Write.ExecContext(ctx, `UPDATE live_channels SET enabled = 0 WHERE id = 1002`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	if e.s.channelOf(1001).enabled {
		t.Fatal("a channel only in hidden groups is on")
	}
	dry, err := e.s.DeleteGroups(ctx, []int64{10, 21}, true)
	if err != nil || dry.BecomeVisible != 2 {
		t.Fatalf("dry run %+v %v, want 2 becoming visible", dry, err)
	}
	if shown, err := e.s.DeleteGroups(ctx, []int64{20}, true); err != nil || shown.BecomeVisible != 0 {
		t.Fatalf("a group that is not hidden: %+v %v", shown, err)
	}
	res, err := e.s.DeleteGroups(ctx, []int64{10, 21}, false)
	if err != nil || res.BecomeVisible != 2 {
		t.Fatalf("delete %+v %v", res, err)
	}
	if !e.s.channelOf(1001).enabled || !e.s.channelOf(1003).enabled || e.s.channelOf(1002).enabled {
		t.Fatal("after the deletion 1001 and 1003 are on, 1002 stays off")
	}
}
