package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// liveManageFake stands in for the channel management of stage 1b (LiveGroupService,
// LiveBulkService, LiveMergeService, LiveLogoUploadService, LiveHeldImportService) until the
// catalog implements it (packages P3, P4, P5); package P6 wires the real services and deletes this
// file (plan of stage 1b, R-7). It keeps groups in memory, starting with one group the fixture
// source delivers, records the last bulk and merge request, asks for the confirmation of the
// viewers (always 0) on merge and split, knows the fixture channels and the fixture import (which
// is not held) and accepts a logo that starts with the PNG signature.
type liveManageFake struct {
	mu        sync.Mutex
	groups    []model.LiveGroup
	nextID    int64
	lastBulk  model.LiveBulkRequest
	lastMerge model.LiveMergeRequest
	dismissed [][]int64
	logo      []byte
}

// liveFakeSourceGroup is the group the fixture source delivers.
const liveFakeSourceGroup int64 = 1

func newLiveManageFake() *liveManageFake {
	return &liveManageFake{nextID: 2, groups: []model.LiveGroup{{ID: liveFakeSourceGroup, Name: "CH | Allgemein", SourceID: liveSource,
		SourceName: "Fiktivquelle", SourceKey: "CH | Allgemein", Visible: true, Channels: 2}}}
}

// wire sets the fake as every service of stage 1b in o.
func (f *liveManageFake) wire(o *Options) {
	o.LiveGroups, o.LiveBulk, o.LiveMerge, o.LiveLogoUpload, o.LiveHeldImports = f, f, f, f, f
}

func liveFakeChannel(id int64) bool {
	return id == liveChannel1 || id == liveChannel2 || id == liveHidden
}

func (f *liveManageFake) Groups(context.Context) ([]model.LiveGroup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.groups), nil
}

func (f *liveManageFake) checkChannels(ids []int64) error {
	for _, id := range ids {
		if !liveFakeChannel(id) {
			return (&model.ValidationError{}).Add("channelIds", "not_found")
		}
	}
	return nil
}

func (f *liveManageFake) CreateGroup(_ context.Context, w model.LiveGroupWrite) (model.LiveGroup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if w.Name == nil || strings.TrimSpace(*w.Name) == "" {
		return model.LiveGroup{}, (&model.ValidationError{}).Add("name", "required")
	}
	g := model.LiveGroup{ID: f.nextID, Name: *w.Name, Visible: w.Visible == nil || *w.Visible, Position: len(f.groups)}
	if w.ChannelIDs != nil {
		if err := f.checkChannels(*w.ChannelIDs); err != nil {
			return model.LiveGroup{}, err
		}
		g.Channels = len(*w.ChannelIDs)
	}
	f.nextID++
	f.groups = append(f.groups, g)
	return g, nil
}

func (f *liveManageFake) UpdateGroup(_ context.Context, id int64, w model.LiveGroupWrite) (model.LiveGroup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.groups, func(g model.LiveGroup) bool { return g.ID == id })
	if i < 0 {
		return model.LiveGroup{}, model.ErrNotFound
	}
	g := &f.groups[i]
	if w.Name != nil {
		g.Name, g.NameLocked = *w.Name, g.SourceID > 0
	}
	if w.Visible != nil {
		g.Visible = *w.Visible
	}
	if w.ChannelIDs != nil {
		if err := f.checkChannels(*w.ChannelIDs); err != nil {
			return model.LiveGroup{}, err
		}
		g.Channels = len(*w.ChannelIDs)
	}
	return *g, nil
}

func (f *liveManageFake) DeleteGroup(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := slices.IndexFunc(f.groups, func(g model.LiveGroup) bool { return g.ID == id })
	switch {
	case i < 0:
		return model.ErrNotFound
	case f.groups[i].SourceID > 0:
		return &model.LiveConflictError{Reason: model.LiveConflictFromSource}
	}
	f.groups = slices.Delete(f.groups, i, i+1)
	return nil
}

func (f *liveManageFake) SetGroupOrder(_ context.Context, ids []int64) ([]model.LiveGroup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	have := make([]int64, 0, len(f.groups))
	for _, g := range f.groups {
		have = append(have, g.ID)
	}
	if !slices.Equal(slices.Sorted(slices.Values(ids)), slices.Sorted(slices.Values(have))) {
		return nil, (&model.ValidationError{}).Add("groupIds", "invalid_value")
	}
	out := make([]model.LiveGroup, 0, len(ids))
	for pos, id := range ids {
		g := f.groups[slices.IndexFunc(f.groups, func(g model.LiveGroup) bool { return g.ID == id })]
		g.Position = pos
		out = append(out, g)
	}
	f.groups = out
	return slices.Clone(out), nil
}

func (f *liveManageFake) BulkUpdateChannels(_ context.Context, req model.LiveBulkRequest) (model.LiveBulkResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastBulk = req
	if req.Action == model.LiveBulkAssignNumbers && req.NumberStart == 2 && !req.NumberOverwrite {
		// Number 2 belongs to «Fiktiv Zwei»: no silent overwrite.
		return model.LiveBulkResult{Changed: len(req.IDs) - 1, Errors: []model.LiveBulkError{{ChannelID: req.IDs[0], Code: "number_taken",
			OtherChannelID: liveChannel2}}}, nil
	}
	return model.LiveBulkResult{Changed: len(req.IDs)}, nil
}

func (f *liveManageFake) Duplicates(_ context.Context, q model.LiveDuplicateQuery) (model.LiveDuplicatePage, error) {
	items := []model.LiveDuplicate{{KeepID: liveChannel1, Reasons: []string{"epg_id", "name"}, EPGID: "Fiktiv1.invalid",
		Channels: []model.LiveDuplicateChannel{{ID: liveChannel1, Number: 1, Name: "Fiktiv Eins", SourceName: "Fiktivquelle", Enabled: true,
			Favorites: 4, LogoHash: "abc"}, {ID: liveHidden, Name: "Fiktiv Aus"}}}}
	if q.Offset >= len(items) {
		return model.LiveDuplicatePage{Items: []model.LiveDuplicate{}, Total: len(items), Offset: q.Offset}, nil
	}
	return model.LiveDuplicatePage{Items: items, Total: len(items), Offset: q.Offset}, nil
}

func (f *liveManageFake) DismissDuplicate(_ context.Context, ids []int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		if !liveFakeChannel(id) {
			return model.ErrNotFound
		}
	}
	f.dismissed = append(f.dismissed, ids)
	return nil
}

func (f *liveManageFake) checkMerge(req model.LiveMergeRequest) error {
	if slices.Contains(req.MergeIDs, req.KeepID) {
		return (&model.ValidationError{}).Add("mergeIds", "invalid_value")
	}
	for _, id := range append([]int64{req.KeepID}, req.MergeIDs...) {
		if !liveFakeChannel(id) {
			return model.ErrNotFound
		}
	}
	return nil
}

func (f *liveManageFake) PreviewMerge(_ context.Context, req model.LiveMergeRequest) (model.LiveMergePreview, error) {
	if err := f.checkMerge(req); err != nil {
		return model.LiveMergePreview{}, err
	}
	return model.LiveMergePreview{KeepID: req.KeepID, FavoritesMoved: 4, DuplicatesDropped: 1, StreamIDs: []int64{liveStream, 3}}, nil
}

func (f *liveManageFake) MergeChannels(_ context.Context, req model.LiveMergeRequest, confirm *int) (model.AdminLiveChannel, error) {
	if err := f.checkMerge(req); err != nil {
		return model.AdminLiveChannel{}, err
	}
	if confirm == nil || *confirm != 0 {
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning}
	}
	f.mu.Lock()
	f.lastMerge = req
	f.mu.Unlock()
	return model.AdminLiveChannel{LiveChannel: model.LiveChannel{ID: req.KeepID, Name: "Fiktiv Eins", GroupIDs: []int64{liveFakeSourceGroup}},
		Enabled: true, Status: "available", Locks: []string{"name", "groups"}}, nil
}

func (f *liveManageFake) SplitStream(_ context.Context, channelID, streamID int64, confirm *int) (model.AdminLiveChannel, error) {
	switch {
	case !liveFakeChannel(channelID):
		return model.AdminLiveChannel{}, model.ErrNotFound
	case streamID == liveStream:
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictLastStream}
	case confirm == nil || *confirm != 0:
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning}
	}
	return model.AdminLiveChannel{LiveChannel: model.LiveChannel{ID: 100, Name: "Fiktiv Abgetrennt", GroupIDs: []int64{}},
		Enabled: true, Status: "available", Locks: []string{}}, nil
}

func (f *liveManageFake) UploadLogo(_ context.Context, channelID int64, r io.Reader) (model.AdminLiveChannel, error) {
	if !liveFakeChannel(channelID) {
		return model.AdminLiveChannel{}, model.ErrNotFound
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return model.AdminLiveChannel{}, (&model.ValidationError{}).Add("file", "unsupported_format")
	}
	f.mu.Lock()
	f.logo = data
	f.mu.Unlock()
	return model.AdminLiveChannel{LiveChannel: model.LiveChannel{ID: channelID, Name: "Fiktiv Eins", LogoHash: "neu"},
		Enabled: true, Status: "available", Locks: []string{"logo"}, LogoMode: "upload"}, nil
}

func (f *liveManageFake) ApplyHeldImport(_ context.Context, importID int64) (int64, error) {
	switch importID {
	case liveImport:
		return 0, &model.LiveConflictError{Reason: model.LiveConflictNotHeld}
	case 2: // a held run of the fake
		return 77, nil
	}
	return 0, model.ErrNotFound
}

// liveFakePNG is the PNG signature with a few bytes; the fake checks only the signature.
var liveFakePNG = "\x89PNG\r\n\x1a\nfiktiv"

// The 13 operations of stage 1b through their handlers: the bodies reach the services mapped, the
// answers carry the fields of contract 1.48.0, the conflicts of 08 3.8 map to 409 with their
// reason, and without the services every operation answers 501.
func TestLiveManageHandlers(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	fake := newLiveManageFake()
	o := pf.opts
	fake.wire(&o)
	h := NewHandler(o)
	call := func(method, path, body string, header map[string]string, want int) *bytes.Buffer {
		t.Helper()
		rec := send(t, h, method, BasePath+path, "p18", body, header)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body
	}
	reason := func(body *bytes.Buffer) string {
		var p struct{ Code, Reason string }
		_ = json.Unmarshal(body.Bytes(), &p)
		return p.Code + "/" + p.Reason
	}

	// Groups.
	var group struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		Visible      bool   `json:"visible"`
		Position     int    `json:"position"`
		ChannelCount int    `json:"channelCount"`
	}
	body := call(http.MethodPost, "/admin/live/groups", `{"name":"Eigene","visible":false,"channelIds":[1,2]}`, nil, http.StatusCreated)
	if err := json.Unmarshal(body.Bytes(), &group); err != nil || group.ID != 2 || group.Name != "Eigene" || group.Visible || group.ChannelCount != 2 ||
		!strings.Contains(body.String(), `"origin":"own"`) || strings.Contains(body.String(), "sourceId") {
		t.Errorf("created group %s", body.String())
	}
	call(http.MethodPost, "/admin/live/groups", `{"channelIds":[1]}`, nil, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/groups", `{"name":"X","channelIds":[9999]}`, nil, http.StatusUnprocessableEntity)
	body = call(http.MethodPatch, "/admin/live/groups/1", `{"name":"Schweiz"}`, nil, http.StatusOK)
	for _, want := range []string{`"origin":"source"`, `"sourceId":1`, `"sourceKey":"CH | Allgemein"`, `"sourceName":"Fiktivquelle"`,
		`"nameLocked":true`, `"name":"Schweiz"`} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("renamed group from a source lacks %s: %s", want, body.String())
		}
	}
	call(http.MethodPatch, "/admin/live/groups/9999", `{"visible":false}`, nil, http.StatusNotFound)
	if r := reason(call(http.MethodDelete, "/admin/live/groups/1", "", nil, http.StatusConflict)); r != "live_conflict/from_source" {
		t.Errorf("delete of a group from a source: %s", r)
	}
	call(http.MethodPut, "/admin/live/groups/order", `{"groupIds":[1]}`, nil, http.StatusUnprocessableEntity)
	body = call(http.MethodPut, "/admin/live/groups/order", `{"groupIds":[2,1]}`, nil, http.StatusOK)
	var order []struct {
		ID       int64 `json:"id"`
		Position int   `json:"position"`
	}
	if err := json.Unmarshal(body.Bytes(), &order); err != nil || len(order) != 2 || order[0].ID != 2 || order[0].Position != 0 || order[1].Position != 1 {
		t.Errorf("order %s", body.String())
	}
	call(http.MethodDelete, "/admin/live/groups/2", "", nil, http.StatusNoContent)
	if body = call(http.MethodGet, "/admin/live/groups", "", nil, http.StatusOK); !strings.HasPrefix(body.String(), `[{"channelCount":2`) {
		t.Errorf("groups %s", body.String())
	}

	// Bulk changes: ids or filter, exactly one; the partial success of assign_numbers.
	body = call(http.MethodPost, "/admin/live/channels/bulk",
		`{"ids":[1,3],"action":"assign_numbers","sort":"name","numbers":{"start":2,"step":5}}`, nil, http.StatusOK)
	if !strings.Contains(body.String(), `"changed":1`) || !strings.Contains(body.String(), `{"channelId":1,"code":"number_taken","otherChannelId":2}`) {
		t.Errorf("assign numbers: %s", body.String())
	}
	if b := fake.lastBulk; b.Action != "assign_numbers" || !slices.Equal(b.IDs, []int64{1, 3}) || b.Filter != nil || b.Sort != "name" ||
		b.NumberStart != 2 || b.NumberStep != 5 || b.NumberOverwrite {
		t.Errorf("bulk request %+v", b)
	}
	body = call(http.MethodPost, "/admin/live/channels/bulk",
		`{"filter":{"q":"fiktiv","status":["inactive"],"groupId":[1],"country":["CH"],"category":["news"]},"action":"add_group","groupId":1}`,
		nil, http.StatusOK)
	if b := fake.lastBulk; b.IDs != nil || b.Filter == nil || b.Filter.Q != "fiktiv" || !slices.Equal(b.Filter.Statuses, []string{"inactive"}) ||
		!slices.Equal(b.Filter.GroupIDs, []int64{1}) || !slices.Equal(b.Filter.Countries, []string{"CH"}) ||
		!slices.Equal(b.Filter.Categories, []string{"news"}) || b.GroupID != 1 || !strings.Contains(body.String(), `"errors":[]`) {
		t.Errorf("bulk with a filter %+v %+v: %s", b, b.Filter, body.String())
	}
	call(http.MethodPost, "/admin/live/channels/bulk", `{"action":"enable"}`, nil, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[1],"filter":{},"action":"enable"}`, nil, http.StatusUnprocessableEntity)

	// Duplicates, merge and split.
	body = call(http.MethodGet, "/admin/live/duplicates?limit=10", "", nil, http.StatusOK)
	for _, want := range []string{`"keepId":1`, `"reasons":["epg_id","name"]`, `"epgId":"Fiktiv1.invalid"`, `"favorites":4`,
		`"url":"/api/v1/live/images/channel/1/w256?v=abc"`, `"total":1`} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("duplicates lack %s: %s", want, body.String())
		}
	}
	call(http.MethodGet, "/admin/live/duplicates?limit=201", "", nil, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,3]}`, nil, http.StatusNoContent)
	call(http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,9999]}`, nil, http.StatusNotFound)
	merge := `{"keepId":1,"mergeIds":[3],"take":{"name":3,"logo":1},"unionGroups":false,"streamOrder":[3,1]}`
	body = call(http.MethodPost, "/admin/live/channels/merge/preview", merge, nil, http.StatusOK)
	if body.String() != `{"duplicatesDropped":1,"favoritesMoved":4,"keepId":1,"running":{"viewers":0},"streamIds":[1,3]}`+"\n" {
		t.Errorf("preview %s", body.String())
	}
	call(http.MethodPost, "/admin/live/channels/merge/preview", `{"keepId":1,"mergeIds":[1]}`, nil, http.StatusUnprocessableEntity)
	if r := reason(call(http.MethodPost, "/admin/live/channels/merge", merge, nil, http.StatusConflict)); r != "live_conflict/confirm_running" {
		t.Errorf("merge without confirm: %s", r)
	}
	body = call(http.MethodPost, "/admin/live/channels/merge?confirm=0", merge, nil, http.StatusOK)
	if m := fake.lastMerge; m.KeepID != 1 || !slices.Equal(m.MergeIDs, []int64{3}) || m.TakeName != 3 || m.TakeLogo != 1 || m.TakeNumber != 0 ||
		m.UnionGroups || !slices.Equal(m.StreamOrder, []int64{3, 1}) || !strings.Contains(body.String(), `"groupIds":[1]`) {
		t.Errorf("merge %+v: %s", m, body.String())
	}
	call(http.MethodPost, "/admin/live/channels/merge?confirm=0", `{"keepId":1,"mergeIds":[2]}`, nil, http.StatusOK)
	if !fake.lastMerge.UnionGroups || fake.lastMerge.StreamOrder != nil {
		t.Errorf("merge defaults: %+v", fake.lastMerge)
	}
	if r := reason(call(http.MethodPost, "/admin/live/channels/1/streams/1/split?confirm=0", "", nil, http.StatusConflict)); r != "live_conflict/last_stream" {
		t.Errorf("split of the only stream: %s", r)
	}
	call(http.MethodPost, "/admin/live/channels/1/streams/7/split", "", nil, http.StatusConflict)
	if body = call(http.MethodPost, "/admin/live/channels/1/streams/7/split?confirm=0", "", nil, http.StatusCreated); !strings.Contains(body.String(), `"id":100`) ||
		!strings.Contains(body.String(), `"groupIds":[]`) {
		t.Errorf("split: %s", body.String())
	}
	call(http.MethodPost, "/admin/live/channels/9999/streams/7/split?confirm=0", "", nil, http.StatusNotFound)

	// The logo upload: raw body, at most 10 MiB, the format by content.
	png := map[string]string{"Content-Type": "image/png"}
	body = call(http.MethodPut, "/admin/live/channels/1/logo", liveFakePNG, png, http.StatusOK)
	if !strings.Contains(body.String(), `"logoMode":"upload"`) || !strings.Contains(body.String(), `"locks":["logo"]`) || string(fake.logo) != liveFakePNG {
		t.Errorf("logo upload: %s", body.String())
	}
	call(http.MethodPut, "/admin/live/channels/1/logo", "<svg/>", png, http.StatusUnprocessableEntity)
	call(http.MethodPut, "/admin/live/channels/1/logo", "", png, http.StatusUnprocessableEntity)
	call(http.MethodPut, "/admin/live/channels/9999/logo", liveFakePNG, png, http.StatusNotFound)
	call(http.MethodPut, "/admin/live/channels/x/logo", liveFakePNG, png, http.StatusNotFound)
	big := liveFakePNG + strings.Repeat("x", model.MaxLiveLogoBytes)
	if r := reason(call(http.MethodPut, "/admin/live/channels/1/logo", big, png, http.StatusRequestEntityTooLarge)); r != "body_too_large/" {
		t.Errorf("logo over 10 MiB: %s", r)
	}

	// The held back list.
	if body = call(http.MethodPost, "/admin/live/imports/2/apply", "", nil, http.StatusAccepted); body.String() != `{"jobId":77}`+"\n" {
		t.Errorf("apply held: %s", body.String())
	}
	if r := reason(call(http.MethodPost, "/admin/live/imports/1/apply", "", nil, http.StatusConflict)); r != "live_conflict/not_held" {
		t.Errorf("apply of a run that is not held: %s", r)
	}
	call(http.MethodPost, "/admin/live/imports/9999/apply", "", nil, http.StatusNotFound)

	// Without the services of stage 1b.
	bare := pf.opts
	bare.LiveGroups, bare.LiveBulk, bare.LiveMerge, bare.LiveLogoUpload, bare.LiveHeldImports = nil, nil, nil, nil, nil
	none := NewHandler(bare)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/admin/live/groups", ""},
		{http.MethodPost, "/admin/live/groups", `{"name":"X"}`},
		{http.MethodPatch, "/admin/live/groups/1", `{}`},
		{http.MethodDelete, "/admin/live/groups/1", ""},
		{http.MethodPut, "/admin/live/groups/order", `{"groupIds":[]}`},
		{http.MethodPost, "/admin/live/channels/bulk", `{"ids":[1],"action":"enable"}`},
		{http.MethodGet, "/admin/live/duplicates", ""},
		{http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,2]}`},
		{http.MethodPost, "/admin/live/channels/merge/preview", `{"keepId":1,"mergeIds":[2]}`},
		{http.MethodPost, "/admin/live/channels/merge", `{"keepId":1,"mergeIds":[2]}`},
		{http.MethodPost, "/admin/live/channels/1/streams/1/split", ""},
		{http.MethodPut, "/admin/live/channels/1/logo", liveFakePNG},
		{http.MethodPost, "/admin/live/imports/1/apply", ""},
	} {
		if rec := send(t, none, c.method, BasePath+c.path, "p18", c.body, nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s without the services: %d %s, want 501", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}
