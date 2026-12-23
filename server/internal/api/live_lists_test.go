package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// liveListsFake is a live service that keeps what the handlers of concept 34 pass on and answers with
// fixed values, or with err.
type liveListsFake struct {
	LiveService
	err     error
	search  model.LiveEntrySearch
	page    model.LiveEntryPage
	setup   model.LiveSetup
	save    model.LiveListsSave
	saved   model.LiveListsSaved
	refs    []model.LiveEntryRef
	removed []model.LiveEntryRef
	guide   int64
	matches model.LiveEntryMatches
	channel model.LiveChannelInput
	create  model.LiveSourceInput
	checks  []model.LiveChannelCheck
}

func (l *liveListsFake) CheckChannel(context.Context, int64) (model.LiveChannelCheck, error) {
	return l.checks[0], l.err
}

func (l *liveListsFake) Status(context.Context) (model.LiveStatus, error) {
	return model.LiveStatus{Checks: l.checks}, l.err
}

func (l *liveListsFake) SearchEntries(_ context.Context, _ int64, in model.LiveEntrySearch) (model.LiveEntryPage, error) {
	l.search = in
	return l.page, l.err
}

func (l *liveListsFake) Setup(context.Context, int64) (model.LiveSetup, error) { return l.setup, l.err }

func (l *liveListsFake) SaveSetup(_ context.Context, _ int64, in model.LiveSetup) (int64, error) {
	l.setup = in
	return in.Revision + 1, l.err
}

func (l *liveListsFake) SaveLists(_ context.Context, in model.LiveListsSave) (model.LiveListsSaved, error) {
	l.save = in
	return l.saved, l.err
}

func (l *liveListsFake) MatchEntries(_ context.Context, refs, removed []model.LiveEntryRef, guide int64) (model.LiveEntryMatches, error) {
	l.refs, l.removed, l.guide = refs, removed, guide
	return l.matches, l.err
}

func (l *liveListsFake) UpdateChannel(_ context.Context, _ int64, in model.LiveChannelInput) (model.LiveAdminChannel, error) {
	l.channel = in
	return model.LiveAdminChannel{}, l.err
}

func (l *liveListsFake) CreateSource(_ context.Context, in model.LiveSourceInput) (model.LiveSource, error) {
	l.create = in
	return model.LiveSource{ID: 1, Setup: true, GuideHint: model.LiveGuideHintTV7, GuideHintSourceID: 4}, l.err
}

func liveListsServer(t *testing.T) (http.Handler, *liveListsFake) {
	t.Helper()
	pf := newProfileFixture(t)
	fake := &liveListsFake{}
	o := pf.opts
	o.Live = fake
	return NewHandler(o), fake
}

// jsonEqual compares two JSON documents without regard to the order of the fields.
func jsonEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	decodeJSON(t, got, &g)
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("answer %s\nwant %s", got, want)
	}
}

// TestLiveSetupOverHTTP: a draft comes back as it was sent, empty fields left out; what the service
// stores as JSON is the same draft again.
func TestLiveSetupOverHTTP(t *testing.T) {
	t.Parallel()
	h, fake := liveListsServer(t)
	const path = "/admin/live/sources/1/setup"
	const draft = `{"revision":4,"step":3,"changes":{
		"lists":[{"key":"n1","name":"Sport","add":[{"entryId":5},{"channelId":6}]},
			{"groupId":7,"hidden":true,"remove":[{"entryId":8}],"order":[{"entryId":9}]}],
		"deletedGroupIds":[10],"listOrder":[{"key":"n1"},{"groupId":7}]},
		"guide":{"kind":"source","sourceId":11},
		"mappings":[{"ref":{"entryId":5},"epgSourceId":11,"epgChannelId":"x","epgName":"X","pinned":true},{"ref":{"channelId":6}}]}`
	jsonEqual(t, liveCall(t, h, http.MethodPut, path, draft, http.StatusOK), `{"revision":5}`)
	stored, err := json.Marshal(fake.setup)
	if err != nil {
		t.Fatal(err)
	}
	fake.setup = model.LiveSetup{Revision: fake.setup.Revision} // a column of its own, not in the JSON
	if err := json.Unmarshal(stored, &fake.setup); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, liveCall(t, h, http.MethodGet, path, "", http.StatusOK), draft)

	fake.setup = model.LiveSetup{Step: model.LiveSetupLists}
	jsonEqual(t, liveCall(t, h, http.MethodGet, path, "", http.StatusOK), `{"revision":0,"step":2,"changes":{},"mappings":[]}`)

	fake.err = model.ErrLiveSetupDone
	refusedWith(t, h, http.MethodGet, path, "", http.StatusConflict, "live_setup_done", "")
	refusedWith(t, h, http.MethodPut, path, draft, http.StatusConflict, "live_setup_done", "")
	fake.err = model.ErrLiveSetupChanged
	refusedWith(t, h, http.MethodPut, path, draft, http.StatusConflict, "live_setup_changed", "")
}

// TestLiveListsOverHTTP: search, saving and mapping reach the service with every field and answer with
// every field; an absent reference field is not an empty one.
func TestLiveListsOverHTTP(t *testing.T) {
	t.Parallel()
	h, fake := liveListsServer(t)
	fake.page = model.LiveEntryPage{ListVersion: 3, Total: 9, Matching: 1, Groups: []model.LiveEntryGroup{{ID: 2, Title: "DE", Count: 1}},
		Entries: []model.LiveEntryTile{{Ref: model.LiveEntryRef{EntryID: 5}, ChannelID: 6, Name: "RTL", SourceGroupTitle: "DE", Quality: "FHD",
			Qualities: []model.LiveEntryQuality{{EntryID: 5, Quality: "FHD", ChannelID: 6}, {EntryID: 7, Quality: "SD"}}, New: true, HasLogo: true}}}
	jsonEqual(t, liveCall(t, h, http.MethodPost, "/admin/live/sources/1/entries/search",
		`{"q":"rtl","sourceGroupIds":[2],"theme":"german","onlyNew":true,"refs":[],"offset":100,"limit":50}`, http.StatusOK),
		`{"listVersion":3,"total":9,"matching":1,"groups":[{"id":2,"title":"DE","count":1}],"entries":[{"ref":{"entryId":5},"channelId":6,
		"name":"RTL","sourceGroupTitle":"DE","quality":"FHD","qualities":[{"entryId":5,"quality":"FHD","channelId":6},{"entryId":7,"quality":"SD"}],
		"groupIds":[],"missing":false,"new":true,"hasLogo":true}]}`)
	if want := (model.LiveEntrySearch{Q: "rtl", SourceGroupIDs: []int64{2}, Theme: "german", OnlyNew: true, Refs: []model.LiveEntryRef{},
		Offset: 100, Limit: 50}); !reflect.DeepEqual(fake.search, want) {
		t.Fatalf("search %+v, want %+v", fake.search, want)
	}
	fake.page = model.LiveEntryPage{Refs: []model.LiveEntryRef{{ChannelID: 4}}}
	jsonEqual(t, liveCall(t, h, http.MethodPost, "/admin/live/sources/1/entries/search", `{"idsOnly":true}`, http.StatusOK),
		`{"listVersion":0,"total":0,"matching":0,"entries":[],"refs":[{"channelId":4}]}`)
	if fake.search.Refs != nil || !fake.search.IDsOnly {
		t.Fatalf("search %+v", fake.search)
	}

	fake.saved = model.LiveListsSaved{Created: []model.LiveListCreated{{Key: "n1", GroupID: 3}}, Added: 2, Removed: 1,
		NetworkOpen: []model.LiveOpenGrant{{SourceID: 1, Kind: model.LiveGrantMulticast, Count: 5}}}
	jsonEqual(t, liveCall(t, h, http.MethodPost, "/admin/live/lists",
		`{"sourceId":1,"dryRun":true,"changes":{"lists":[{"key":"n1","name":"Sport","add":[{"entryId":5}]}]},"mappings":[{"ref":{"entryId":5}}]}`,
		http.StatusOK), `{"created":[{"key":"n1","groupId":3}],"added":2,"removed":1,"networkOpen":[{"sourceId":1,"kind":"multicast","count":5}]}`)
	if in := fake.save; in.SourceID != 1 || !in.DryRun || len(in.Changes.Lists) != 1 || *in.Changes.Lists[0].Name != "Sport" ||
		len(in.Mappings) != 1 || in.Mappings[0].Ref.EntryID != 5 {
		t.Fatalf("save %+v", in)
	}

	fake.matches = model.LiveEntryMatches{NeedsLoad: true, Matches: []model.LiveEntryMatch{{Ref: model.LiveEntryRef{EntryID: 5}, Mode: model.LiveEpgByName,
		Hit: &model.LiveEpgCandidate{EpgSourceID: 8, EpgChannelID: "rtl", Name: "RTL"}, Pin: true}}}
	jsonEqual(t, liveCall(t, h, http.MethodPost, "/admin/live/epg/match", `{"refs":[{"entryId":5}],"removed":[{"entryId":7}],"guideSourceId":8}`, http.StatusOK),
		`{"loading":false,"needsLoad":true,"matches":[{"ref":{"entryId":5},"mode":"name","pin":true,"candidates":[],
		"hit":{"epgSourceId":8,"epgChannelId":"rtl","name":"RTL"}}]}`)
	if fake.guide != 8 || len(fake.refs) != 1 || len(fake.removed) != 1 || fake.removed[0].EntryID != 7 {
		t.Fatalf("match %v %d", fake.refs, fake.guide)
	}
}

// TestLiveQualityInUse: switching to a quality that is a channel of its own is 409 and names it.
func TestLiveQualityInUse(t *testing.T) {
	t.Parallel()
	h, fake := liveListsServer(t)
	fake.err = &model.LiveQualityInUseError{Channel: model.LiveChannelRef{ID: 12, Name: "RTL HD"}}
	var p gen.Problem
	decodeJSON(t, liveCall(t, h, http.MethodPatch, "/admin/live/channels/1", `{"entryId":7}`, http.StatusConflict), &p)
	if p.Code != "live_quality_in_use" || p.Channels == nil || (*p.Channels)[0].Id != 12 || fake.channel.EntryID == nil || *fake.channel.EntryID != 7 {
		t.Fatalf("problem %+v, input %+v", p, fake.channel)
	}
}

// TestLiveCreateForSetup: the fields of the guided steps reach the service; a guide hint stands instead
// of an address.
func TestLiveCreateForSetup(t *testing.T) {
	t.Parallel()
	h, fake := liveListsServer(t)
	var src gen.LiveSource
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/sources", `{"name":"","address":"http://192.0.2.1/l.m3u","setup":true,"allowLocal":true}`,
		http.StatusCreated), &src)
	if !fake.create.Setup || !fake.create.AllowLocal || src.Setup == nil || !*src.Setup || src.GuideHint == nil || *src.GuideHintSourceId != 4 {
		t.Fatalf("input %+v, source %+v", fake.create, src)
	}
	liveCall(t, h, http.MethodPost, "/admin/live/sources", `{"name":"TV7 EPG","guideHint":"tv7"}`, http.StatusCreated)
	if fake.create.GuideHint != model.LiveGuideHintTV7 || fake.create.Address != nil {
		t.Fatalf("input %+v", fake.create)
	}
	for _, body := range []string{`{"name":"x","guideHint":"other"}`, `{"name":"x","guideHint":"tv7","address":"http://192.0.2.1/g.xml"}`} {
		refusedWith(t, h, http.MethodPost, "/admin/live/sources", body, http.StatusUnprocessableEntity, "validation_failed", "guideHint")
	}
}

// TestLiveChannelCheckResults: the states of a check with their fields, in both answers.
func TestLiveChannelCheckResults(t *testing.T) {
	t.Parallel()
	h, fake := liveListsServer(t)
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	fake.checks = []model.LiveChannelCheck{{ID: 5, ChannelID: 1, State: "running", RequestedAt: at}, {ID: 6, ChannelID: 2, State: "ok", RequestedAt: at, FinishedAt: at},
		{ID: 7, ChannelID: 3, State: "no_signal", Problem: "no_multicast_data", RequestedAt: at, FinishedAt: at}}
	running := `{"id":5,"channelId":1,"state":"running","requestedAt":"2026-12-22T12:00:00Z"}`
	jsonEqual(t, liveCall(t, h, http.MethodPost, "/admin/live/channels/1/check", "", http.StatusAccepted), running)
	jsonEqual(t, liveCall(t, h, http.MethodGet, "/admin/live/status", "", http.StatusOK),
		`{"sources":[],"viewers":[],"warm":[],"openGrants":0,"problems":[],"checks":[`+running+`,
		{"id":6,"channelId":2,"state":"ok","requestedAt":"2026-12-22T12:00:00Z","finishedAt":"2026-12-22T12:00:00Z"},
		{"id":7,"channelId":3,"state":"no_signal","problem":"no_multicast_data","requestedAt":"2026-12-22T12:00:00Z","finishedAt":"2026-12-22T12:00:00Z"}]}`)
}

// TestLiveListsBodyLimit: the bodies with many references may be larger than others, up to 4 MiB.
func TestLiveListsBodyLimit(t *testing.T) {
	t.Parallel()
	h, _ := liveListsServer(t)
	for path, method := range map[string]string{"/admin/live/sources/1/entries/search": http.MethodPost, "/admin/live/sources/1/setup": http.MethodPut,
		"/admin/live/lists": http.MethodPost, "/admin/live/epg/match": http.MethodPost} {
		body := func(size int) string {
			return fmt.Sprintf(`{"step":2,"changes":{},"mappings":[],"refs":[{"entryId":1}],"q":%q}`, strings.Repeat("a", size))
		}
		if rec := send(t, h, method, BasePath+path, "p18", body(3<<20), nil); rec.Code >= http.StatusBadRequest {
			t.Errorf("%s with 3 MiB: status %d", path, rec.Code)
		}
		if rec := send(t, h, method, BasePath+path, "p18", body(MaxLiveDraftBodyBytes), nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s above 4 MiB: status %d, want 400", path, rec.Code)
		}
	}
}

// TestLiveListsRealAnswers runs concept 34 through the contract with the real service: tiles and
// suggestions, saving with a dry run before it, the lists and their members, taking out, the refusals.
func TestLiveListsRealAnswers(t *testing.T) {
	t.Parallel()
	h, id := liveListFixture(t)
	source := fmt.Sprintf("/admin/live/sources/%d", id)

	var page gen.LiveEntryPage
	decodeJSON(t, liveCall(t, h, http.MethodPost, source+"/entries/search", `{"theme":"german"}`, http.StatusOK), &page)
	if page.Total != 3 || page.Matching != 3 || len(page.Entries) != 3 || page.Groups == nil || len(*page.Groups) != 2 || page.ListVersion == 0 ||
		page.Refs != nil {
		t.Fatalf("page %+v", page)
	}
	one := page.Entries[0]
	if one.Name != "CH: Eins" || one.Quality != gen.LiveQuality("HD") || !one.Quality.Valid() || len(one.Qualities) != 1 || one.ChannelId != nil ||
		one.GroupIds == nil || one.Ref.EntryId == nil || one.Ref.ChannelId != nil {
		t.Fatalf("tile %+v", one)
	}
	var ids gen.LiveEntryPage
	decodeJSON(t, liveCall(t, h, http.MethodPost, source+"/entries/search", `{"idsOnly":true,"q":"ch:"}`, http.StatusOK), &ids)
	if ids.Refs == nil || len(*ids.Refs) != 2 || len(ids.Entries) != 0 {
		t.Fatalf("identifiers %+v", ids)
	}
	refusedWith(t, h, http.MethodPost, source+"/entries/search", `{"refs":[{}]}`, http.StatusUnprocessableEntity, "validation_failed", "refs")
	var suggested gen.LiveListSuggestions
	decodeJSON(t, liveCall(t, h, http.MethodGet, source+"/suggestions", "", http.StatusOK), &suggested)
	if len(suggested.Suggestions) != 3 || suggested.Suggestions[0].Theme != gen.LiveListTheme("german") || len(suggested.Suggestions[0].Examples) != 3 {
		t.Fatalf("suggestions %+v", suggested)
	}

	refs, err := json.Marshal(*ids.Refs)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"changes":{"lists":[{"key":"n","name":"News","add":` + string(refs) + `}]}`
	var saved gen.LiveListsSaved
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/lists", body+`,"dryRun":true}`, http.StatusOK), &saved)
	if saved.Added != 2 || saved.Removed != 0 || saved.Removal != nil || len(saved.Created) != 0 {
		t.Fatalf("dry run %+v", saved)
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/lists", body+`}`, http.StatusOK), &saved)
	if saved.Added != 2 || len(saved.Created) != 1 || saved.Created[0].Key != "n" {
		t.Fatalf("saved %+v", saved)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/lists", body+`}`, http.StatusUnprocessableEntity, "taken", "")

	var lists gen.LiveLists
	decodeJSON(t, liveCall(t, h, http.MethodGet, "/admin/live/lists", "", http.StatusOK), &lists)
	if len(lists.Lists) != 1 || lists.Lists[0].Count != 2 || len(lists.Lists[0].First) != 2 || lists.WithoutList != 0 {
		t.Fatalf("lists %+v", lists)
	}
	list := saved.Created[0].GroupId
	var members gen.LiveListMembers
	decodeJSON(t, liveCall(t, h, http.MethodGet, fmt.Sprintf("/admin/live/lists/%d/members", list), "", http.StatusOK), &members)
	if len(members.Members) != 2 || members.Members[0].Number != 1 || !members.Members[1].Quality.Valid() || !members.Members[0].EpgMode.Valid() ||
		members.Members[0].SourceName != "Liste" {
		t.Fatalf("members %+v", members)
	}

	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/lists", fmt.Sprintf(`{"changes":{"deletedGroupIds":[%d]}}`, list), http.StatusOK), &saved)
	if saved.Removed != 2 || saved.Removal == nil || saved.Removal.Channels != 2 {
		t.Fatalf("list deleted %+v", saved)
	}
	refusedWith(t, h, http.MethodGet, fmt.Sprintf("/admin/live/lists/%d/members", list), "", http.StatusNotFound, "not_found", "")
	refusedWith(t, h, http.MethodPut, source+"/setup", `{"revision":1,"step":2,"changes":{},"mappings":[]}`, http.StatusConflict, "live_setup_done", "")
	refusedWith(t, h, http.MethodPost, "/admin/live/lists", fmt.Sprintf(`{"sourceId":%d,"changes":{}}`, id), http.StatusConflict, "live_setup_done", "")
}
