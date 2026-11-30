package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// groupViewer wraps the live service of the fixture: it records the channel queries and answers
// them with the group fields of contract 1.48.0 (stage 1b).
type groupViewer struct {
	LiveService
	mu      sync.Mutex
	queries []model.LiveChannelQuery
	noGroup bool // answer like a server without groups
}

func (v *groupViewer) record(q model.LiveChannelQuery) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.queries = append(v.queries, q)
}

func (v *groupViewer) ListChannels(_ context.Context, _ model.Session, q model.LiveChannelQuery) (model.LiveChannelPage, error) {
	v.record(q)
	ch := model.LiveChannel{ID: 1, Name: "Fiktiv Eins", State: "ok", GroupIDs: []int64{4, 9}}
	if v.noGroup {
		ch.GroupIDs = nil
	}
	return model.LiveChannelPage{Items: []model.LiveChannel{ch, {ID: 2, Name: "Fiktiv Zwei", State: "ok", GroupIDs: []int64{}}}, Total: 2}, nil
}

func (v *groupViewer) ChannelFacets(_ context.Context, _ model.Session, q model.LiveChannelQuery) (model.LiveChannelFacets, error) {
	v.record(q)
	if v.noGroup {
		return model.LiveChannelFacets{}, nil
	}
	return model.LiveChannelFacets{Group: []model.LiveGroupFacet{{ID: 9, Name: "Schweiz", Count: 6}, {ID: 4, Name: "Nachrichten", Count: 2}}}, nil
}

// groupAdmin wraps the live administration of the fixture with the stage 1b fields of sources,
// imports, the overview and the channel table, and records the writes.
type groupAdmin struct {
	LiveAdminService
	mu      sync.Mutex
	writes  []model.LiveSourceWrite
	updates []model.LiveChannelUpdate
	tables  []model.AdminLiveChannelQuery
}

func (a *groupAdmin) Source(context.Context, int64) (model.LiveSource, error) {
	at := 360
	return model.LiveSource{ID: 7, Kind: "m3u_url", Name: "Fiktiv", Enabled: true, ImportState: "held", AccessState: "ok",
		RefreshEveryMinutes: 360, RefreshAtMinute: &at, NextRefreshAt: time.UnixMilli(1_800_000_000_000), GuardIncomplete: true}, nil
}

func (a *groupAdmin) Sources(ctx context.Context) ([]model.LiveSource, error) {
	src, _ := a.Source(ctx, 7)
	return []model.LiveSource{src, {ID: 8, Kind: "single", Name: "Einzeln", ImportState: "ok", AccessState: "ok", GuardIncomplete: true}}, nil
}

func (a *groupAdmin) UpdateSource(_ context.Context, _ int64, w model.LiveSourceWrite, _ *int) (model.LiveSource, error) {
	a.mu.Lock()
	a.writes = append(a.writes, w)
	a.mu.Unlock()
	return a.Source(context.Background(), 7)
}

func (a *groupAdmin) Import(context.Context, int64) (model.LiveImport, error) {
	return model.LiveImport{ID: 5, Trigger: "schedule", Outcome: "held", StartedAt: time.UnixMilli(1), Counts: map[string]int{"missing": 61},
		HeldReason: &model.LiveHeldReason{Kind: "missing", Before: 100, After: 39}}, nil
}

func (a *groupAdmin) Overview(context.Context) (model.LiveOverview, error) {
	dup := 7
	return model.LiveOverview{Duplicates: &dup, Containment: model.LiveContainment{Available: true},
		Attention: []model.LiveAttention{{Kind: "source_held", SourceID: 7, SourceName: "Fiktiv", Since: time.UnixMilli(2)}}}, nil
}

func (a *groupAdmin) AdminChannels(_ context.Context, q model.AdminLiveChannelQuery) (model.AdminLiveChannelPage, error) {
	a.mu.Lock()
	a.tables = append(a.tables, q)
	a.mu.Unlock()
	return model.AdminLiveChannelPage{Items: []model.AdminLiveChannelRow{{ID: 1, Name: "Fiktiv Eins", Status: "available", GroupIDs: []int64{4, 9}},
		{ID: 2, Name: "Fiktiv Zwei", Status: "available"}}, Total: 2}, nil
}

func (a *groupAdmin) UpdateChannel(_ context.Context, id int64, u model.LiveChannelUpdate) (model.AdminLiveChannel, error) {
	a.mu.Lock()
	a.updates = append(a.updates, u)
	a.mu.Unlock()
	return model.AdminLiveChannel{LiveChannel: model.LiveChannel{ID: id, Name: "Fiktiv Eins", GroupIDs: []int64{4}}, Status: "available",
		Locks: []string{"groups"}, LogoMode: "url"}, nil
}

// The viewer operations carry the group filter of contract 1.48.0 to the service, answer the
// group facet and the groups of a channel, leave both out like a server without groups, and refuse
// more than 50 groups with 422 (404 without the right).
func TestLiveViewerGroupMapping(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	spy := &groupViewer{LiveService: pf.opts.Live}
	o := pf.opts
	o.Live = spy
	h := NewHandler(o)

	rec := send(t, h, http.MethodGet, BasePath+"/live/channels?group=9&group=4&country=CH", "p18", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"groupIds":[4,9]`) || !strings.Contains(rec.Body.String(), `"groupIds":[]`) {
		t.Errorf("channels: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/channels/facets?group=9", "p18", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(),
		`"group":[{"count":6,"id":9,"name":"Schweiz"},{"count":2,"id":4,"name":"Nachrichten"}]`) {
		t.Errorf("facets: %d %s", rec.Code, rec.Body.String())
	}
	if len(spy.queries) != 2 || !slices.Equal(spy.queries[0].Groups, []int64{9, 4}) || !slices.Equal(spy.queries[1].Groups, []int64{9}) ||
		!slices.Equal(spy.queries[0].Countries, []string{"CH"}) {
		t.Errorf("queries %+v", spy.queries)
	}

	spy.noGroup = true
	rec = send(t, h, http.MethodGet, BasePath+"/live/channels", "p18", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"groupIds":[4`) || strings.Count(rec.Body.String(), "groupIds") != 1 {
		t.Errorf("channels without groups: %s", rec.Body.String())
	}
	rec = send(t, h, http.MethodGet, BasePath+"/live/channels/facets", "p18", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"group"`) {
		t.Errorf("facets without groups: %s", rec.Body.String())
	}

	many := strings.Repeat("group=1&", 51)
	for _, path := range []string{"/live/channels?", "/live/channels/facets?"} {
		if rec = send(t, h, http.MethodGet, BasePath+path+many, "p18", "", nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s51 groups: %d %s, want 422", path, rec.Code, rec.Body.String())
		}
		if rec = send(t, h, http.MethodGet, BasePath+path+many, "p12", "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s51 groups without the right: %d, want 404", path, rec.Code)
		}
	}
}

// The administration maps the additive fields of contract 1.48.0: the schedule and the guard of a
// source in both directions, the held run with its reason, the duplicates of the overview, the
// group filter and the groups of the channel table, the groups of a channel update and the logo
// mode.
func TestLiveAdminGroupMapping(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	spy := &groupAdmin{LiveAdminService: pf.opts.LiveAdmin}
	o := pf.opts
	o.LiveAdmin = spy
	h := NewHandler(o)
	expect := func(method, path, body string, wants ...string) string {
		t.Helper()
		rec := send(t, h, method, BasePath+path, "p18", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		for _, want := range wants {
			if !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%s %s lacks %s: %s", method, path, want, rec.Body.String())
			}
		}
		return rec.Body.String()
	}

	expect(http.MethodGet, "/admin/live/sources/7", "", `"refresh":{"atMinute":360,"everyMinutes":360,"next":1800000000000}`,
		`"guardIncomplete":true`, `"importState":"held"`)
	if list := expect(http.MethodGet, "/admin/live/sources", ""); strings.Count(list, `"refresh"`) != 1 {
		t.Errorf("a source only by hand carries refresh: %s", list)
	}
	expect(http.MethodPatch, "/admin/live/sources/7", `{"refreshEveryMinutes":0,"refreshAtMinute":-1}`)
	expect(http.MethodPatch, "/admin/live/sources/7", `{"name":"Neu"}`)
	if len(spy.writes) != 2 || spy.writes[0].RefreshEveryMinutes == nil || *spy.writes[0].RefreshEveryMinutes != 0 ||
		spy.writes[0].RefreshAtMinute == nil || *spy.writes[0].RefreshAtMinute != -1 ||
		spy.writes[1].RefreshEveryMinutes != nil || spy.writes[1].RefreshAtMinute != nil {
		t.Errorf("source writes %+v", spy.writes)
	}
	expect(http.MethodGet, "/admin/live/imports/5", "", `"heldReason":{"after":39,"before":100,"kind":"missing"}`,
		`"outcome":"held"`, `"trigger":"schedule"`)
	expect(http.MethodGet, "/admin/live/overview", "", `"duplicates":7`, `"kind":"source_held"`)
	table := expect(http.MethodGet, "/admin/live/channels?groupId=4&groupId=9&group=Schweiz", "", `"groupIds":[4,9]`)
	if strings.Count(table, "groupIds") != 1 || len(spy.tables) != 1 || !slices.Equal(spy.tables[0].GroupIDs, []int64{4, 9}) ||
		spy.tables[0].Group != "Schweiz" {
		t.Errorf("channel table %+v: %s", spy.tables, table)
	}
	expect(http.MethodPatch, "/admin/live/channels/1", `{"groupIds":[4]}`, `"groupIds":[4]`, `"locks":["groups"]`, `"logoMode":"url"`)
	expect(http.MethodPatch, "/admin/live/channels/1", `{"name":"Neu"}`)
	if len(spy.updates) != 2 || spy.updates[0].GroupIDs == nil || !slices.Equal(*spy.updates[0].GroupIDs, []int64{4}) || spy.updates[1].GroupIDs != nil {
		t.Errorf("channel updates %+v", spy.updates)
	}
}

// TestLiveSourceRefreshByHand: a list or Xtream source by hand only answers refresh with
// everyMinutes 0 and its kept minute of the day; a single stream and an uploaded file answer none
// (review of stage 1b, finding 9).
func TestLiveSourceRefreshByHand(t *testing.T) {
	at := 360
	for _, c := range []struct {
		src  model.LiveSource
		want bool
	}{
		{model.LiveSource{Kind: "m3u_url", RefreshAtMinute: &at}, true},
		{model.LiveSource{Kind: "xtream"}, true},
		{model.LiveSource{Kind: "single"}, false},
		{model.LiveSource{Kind: "m3u_file"}, false},
	} {
		r := toLiveSource(c.src).Refresh
		if (r != nil) != c.want {
			t.Errorf("%s: refresh %+v", c.src.Kind, r)
			continue
		}
		if r != nil && (r.EveryMinutes != 0 || r.Next != nil || (c.src.RefreshAtMinute != nil && (r.AtMinute == nil || *r.AtMinute != at))) {
			t.Errorf("%s: refresh %+v", c.src.Kind, r)
		}
	}
}
