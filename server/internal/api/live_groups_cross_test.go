package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
)

// Cross-cutting tests of live TV stage 1b (concept 28, plan of stage 1b, package P6): the 13
// operations of the channel management through the real catalogue of the contract fixture, as
// main wires it; the 403 for a profile that is no administrator and the 404 of unknown or deleted
// ids at every operation that takes one; the group filter of the viewers, which never shows a
// hidden group and answers an unknown or hidden group with an empty list, never a 404 or 422
// (interpretation B-3); answers without a secret of the source (AK-L-245, also through
// TestLiveAnswersCarryNoSecret over liveAdminRegistry). The merge and the held list against the
// simulator are in live_groups_cross_sim_livetest_test.go.

// liveTestPNG is a real PNG of 4 x 4 pixels for the logo upload.
var liveTestPNG = func() string {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range 4 {
		img.Set(i, i, color.NRGBA{R: 200, G: 40, B: 40, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.String()
}()

// liveManageCalls are one request per operation of stage 1b.
var liveManageCalls = []liveCall{
	{http.MethodGet, "/admin/live/groups", ""},
	{http.MethodPost, "/admin/live/groups", `{"name":"X"}`},
	{http.MethodPatch, fmt.Sprintf("/admin/live/groups/%d", liveGroupNews), `{"visible":false}`},
	{http.MethodDelete, fmt.Sprintf("/admin/live/groups/%d", liveGroupSport), ""},
	{http.MethodPut, "/admin/live/groups/order", fmt.Sprintf(`{"groupIds":[%d,%d]}`, liveGroupSport, liveGroupNews)},
	{http.MethodPost, "/admin/live/channels/bulk", `{"ids":[` + liveCh1 + `],"action":"disable"}`},
	{http.MethodGet, "/admin/live/duplicates", ""},
	{http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,2]}`},
	{http.MethodPost, "/admin/live/channels/merge/preview", `{"keepId":1,"mergeIds":[2]}`},
	{http.MethodPost, "/admin/live/channels/merge?confirm=0", `{"keepId":1,"mergeIds":[2]}`},
	{http.MethodPost, "/admin/live/channels/1/streams/1/split?confirm=0", ""},
	{http.MethodPut, "/admin/live/channels/1/logo", liveTestPNG},
	{http.MethodPost, fmt.Sprintf("/admin/live/imports/%d/apply", liveImport), ""},
}

// liveConflict returns code/reason of a problem.
func liveConflict(rec *bytes.Buffer) string {
	var p struct{ Code, Reason string }
	_ = json.Unmarshal(rec.Bytes(), &p)
	return p.Code + "/" + p.Reason
}

// The 13 operations of stage 1b through the catalogue: groups from the list and own groups,
// a bulk change with the refusal of assign_numbers (all or nothing, 409), duplicates, merge and split with their
// conflicts, the PNG upload and the held list; without the services every operation answers 501.
// A profile that is no administrator gets 403 at all 13 and changes nothing.
func TestLiveManageThroughTheCatalogue(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	call := func(method, path, body string, want int) *bytes.Buffer {
		t.Helper()
		var header map[string]string
		if strings.HasSuffix(path, "/logo") {
			header = map[string]string{"Content-Type": "image/png"}
		}
		rec := send(t, h, method, BasePath+path, "p18", body, header)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		for _, s := range liveSecrets {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("%s %s carries %q: %.300s", method, path, s, rec.Body.String())
			}
		}
		return rec.Body
	}

	// Not an administrator: 403 at every operation, nothing changes.
	before := call(http.MethodGet, "/admin/live/groups", "", http.StatusOK).String()
	for _, c := range liveManageCalls {
		if rec := send(t, h, c.method, BasePath+c.path, "pg18", c.body, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as a viewer: %d %s, want 403", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	if after := call(http.MethodGet, "/admin/live/groups", "", http.StatusOK).String(); after != before {
		t.Errorf("groups changed by refused calls: %s -> %s", before, after)
	}

	// Groups: the two of the fixture list, an own group, a rename that locks the name.
	var groups []gen.LiveGroup
	if err := json.Unmarshal([]byte(before), &groups); err != nil || len(groups) != 2 || groups[0].Origin != gen.LiveGroupOriginSource ||
		deref(groups[0].SourceId) != liveSource || deref(groups[0].SourceKey) != "Nachrichten" || groups[0].ChannelCount != 1 {
		t.Fatalf("groups of the fixture %s", before)
	}
	var own gen.LiveGroup
	if err := json.Unmarshal(call(http.MethodPost, "/admin/live/groups", `{"name":"Eigene","visible":false,"channelIds":[1,2]}`,
		http.StatusCreated).Bytes(), &own); err != nil || own.Origin != gen.LiveGroupOriginOwn || own.Visible || own.ChannelCount != 2 ||
		own.SourceId != nil || own.Position != 2 {
		t.Fatalf("own group %+v %v", own, err)
	}
	call(http.MethodPost, "/admin/live/groups", `{"channelIds":[1]}`, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/groups", `{"name":"X","channelIds":[9999]}`, http.StatusUnprocessableEntity)
	body := call(http.MethodPatch, fmt.Sprintf("/admin/live/groups/%d", liveGroupNews), `{"name":"Schweiz"}`, http.StatusOK)
	if !strings.Contains(body.String(), `"nameLocked":true`) || !strings.Contains(body.String(), `"name":"Schweiz"`) {
		t.Errorf("renamed group from the source: %s", body.String())
	}
	if r := liveConflict(call(http.MethodDelete, fmt.Sprintf("/admin/live/groups/%d", liveGroupNews), "", http.StatusConflict)); r != "live_conflict/from_source" {
		t.Errorf("delete of a group the source delivers: %s", r)
	}
	call(http.MethodPut, "/admin/live/groups/order", fmt.Sprintf(`{"groupIds":[%d]}`, own.Id), http.StatusUnprocessableEntity)
	var order []gen.LiveGroup
	if err := json.Unmarshal(call(http.MethodPut, "/admin/live/groups/order", fmt.Sprintf(`{"groupIds":[%d,%d,%d]}`, own.Id, liveGroupSport,
		liveGroupNews), http.StatusOK).Bytes(), &order); err != nil || len(order) != 3 || order[0].Id != own.Id || order[0].Position != 0 ||
		order[2].Id != liveGroupNews {
		t.Errorf("order %+v %v", order, err)
	}

	// Bulk changes: a language on two channels, then a number another channel keeps.
	if b := call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[1,2],"action":"set_language","value":"de"}`, http.StatusOK); !strings.Contains(b.String(),
		`"changed":2`) || !strings.Contains(b.String(), `"errors":[]`) {
		t.Errorf("bulk language: %s", b.String())
	}
	if b := call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[2],"action":"assign_numbers","sort":"name","numbers":{"start":1,"overwrite":true}}`,
		http.StatusConflict); b.String() != `{"changed":0,"errors":[{"channelId":2,"code":"number_taken","otherChannelId":1}]}`+"\n" {
		t.Errorf("assign a taken number (all or nothing): %q", b.String())
	}
	call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[2],"action":"assign_numbers","numbers":{"start":1,"step":0}}`, http.StatusUnprocessableEntity)
	// delete (contract 1.56.0) of a channel that has a source: all or nothing, 409 with has_source.
	if b := call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[1],"action":"delete"}`,
		http.StatusConflict); b.String() != `{"changed":0,"errors":[{"channelId":1,"code":"has_source"}]}`+"\n" {
		t.Errorf("delete a channel with a source (all or nothing): %q", b.String())
	}
	call(http.MethodPost, "/admin/live/channels/bulk", `{"action":"enable"}`, http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/channels/bulk", `{"ids":[1],"filter":{},"action":"enable"}`, http.StatusUnprocessableEntity)

	// Duplicates: the same name makes a suggestion, the overview counts it, «Kein Duplikat» ends it.
	duplicates := func() (list, overview int) {
		t.Helper()
		var page gen.LiveDuplicatePage
		if err := json.Unmarshal(call(http.MethodGet, "/admin/live/duplicates?limit=10", "", http.StatusOK).Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var ov gen.LiveOverview
		if err := json.Unmarshal(call(http.MethodGet, "/admin/live/overview", "", http.StatusOK).Bytes(), &ov); err != nil {
			t.Fatal(err)
		}
		return page.Total, deref(ov.Counts.Duplicates)
	}
	call(http.MethodPatch, "/admin/live/channels/2", `{"name":"Fiktiv Eins"}`, http.StatusOK)
	if list, ov := duplicates(); list != 1 || ov != 1 {
		t.Errorf("duplicates with the same name: list %d, overview %d, want 1 and 1", list, ov)
	}
	call(http.MethodGet, "/admin/live/duplicates?limit=201", "", http.StatusUnprocessableEntity)
	call(http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,2]}`, http.StatusNoContent)
	if list, ov := duplicates(); list != 0 || ov != 0 {
		t.Errorf("duplicates after «Kein Duplikat»: list %d, overview %d, want 0 and 0", list, ov)
	}
	call(http.MethodPatch, "/admin/live/channels/2", `{"name":"Fiktiv Zwei"}`, http.StatusOK)

	// Merge and split.
	merge := `{"keepId":1,"mergeIds":[2],"take":{"name":2},"unionGroups":true}`
	var preview gen.LiveMergePreview
	if err := json.Unmarshal(call(http.MethodPost, "/admin/live/channels/merge/preview", merge, http.StatusOK).Bytes(), &preview); err != nil ||
		preview.KeepId != 1 || preview.Running.Viewers != 0 || len(preview.StreamIds) != 2 {
		t.Errorf("preview %+v %v", preview, err)
	}
	call(http.MethodPost, "/admin/live/channels/merge/preview", `{"keepId":1,"mergeIds":[1]}`, http.StatusUnprocessableEntity)
	if r := liveConflict(call(http.MethodPost, "/admin/live/channels/merge", merge, http.StatusConflict)); r != "live_conflict/confirm_running" {
		t.Errorf("merge without confirm: %s", r)
	}
	var kept gen.AdminLiveChannel
	if err := json.Unmarshal(call(http.MethodPost, "/admin/live/channels/merge?confirm=0", merge, http.StatusOK).Bytes(), &kept); err != nil ||
		kept.Id != 1 || kept.Name != "Fiktiv Zwei" || len(kept.Streams) != 2 || !slices.Contains(kept.Locks, "name") ||
		!slices.Contains(deref(kept.GroupIds), liveGroupSport) {
		t.Fatalf("merged channel %+v %v", kept, err)
	}
	split := kept.Streams[1].Id
	if r := liveConflict(call(http.MethodPost, fmt.Sprintf("/admin/live/channels/1/streams/%d/split", 9999), "", http.StatusNotFound)); r != "not_found/" {
		t.Errorf("split of an unknown stream: %s", r)
	}
	var parted gen.AdminLiveChannel
	if err := json.Unmarshal(call(http.MethodPost, fmt.Sprintf("/admin/live/channels/1/streams/%d/split", split), "", http.StatusCreated).Bytes(),
		&parted); err != nil || parted.Id == 1 || len(parted.Streams) != 1 || parted.Streams[0].Id != split {
		t.Fatalf("split channel %+v %v", parted, err)
	}
	if r := liveConflict(call(http.MethodPost, fmt.Sprintf("/admin/live/channels/1/streams/%d/split?confirm=0", kept.Streams[0].Id), "",
		http.StatusConflict)); r != "live_conflict/last_stream" {
		t.Errorf("split of the last stream: %s", r)
	}

	// The logo upload: PNG only, by content.
	if b := call(http.MethodPut, "/admin/live/channels/1/logo", liveTestPNG, http.StatusOK); !strings.Contains(b.String(), `"logoMode":"upload"`) ||
		!strings.Contains(b.String(), `"logo"`) {
		t.Errorf("logo upload: %s", b.String())
	}
	for name, file := range map[string]string{"svg": `<svg xmlns="http://www.w3.org/2000/svg"/>`, "jpeg": "\xff\xd8\xff\xe0\x00\x10JFIF\x00",
		"webp": "RIFF\x10\x00\x00\x00WEBPVP8 "} {
		if b := call(http.MethodPut, "/admin/live/channels/1/logo", file, http.StatusUnprocessableEntity); !strings.Contains(b.String(), "unsupported_format") {
			t.Errorf("logo upload %s: %s", name, b.String())
		}
	}
	call(http.MethodPut, "/admin/live/channels/1/logo", "", http.StatusUnprocessableEntity)

	// The held list: the fixture import is not held.
	if r := liveConflict(call(http.MethodPost, fmt.Sprintf("/admin/live/imports/%d/apply", liveImport), "", http.StatusConflict)); r != "live_conflict/not_held" {
		t.Errorf("apply of a run that is not held: %s", r)
	}

	// Without the services of stage 1b.
	bare := pf.opts
	bare.LiveGroups, bare.LiveBulk, bare.LiveMerge, bare.LiveLogoUpload, bare.LiveHeldImports = nil, nil, nil, nil, nil
	none := NewHandler(bare)
	for _, c := range liveManageCalls {
		if rec := send(t, none, c.method, BasePath+c.path, "p18", c.body, nil); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s without the services: %d %s, want 501", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}

// Unknown ids answer the same 404 at every operation of stage 1b that takes one in its path or
// names channels to dismiss; a channel given up in a merge (a tombstone) is unknown from then on.
// The merge and its preview answer an unknown or deleted channel with 422 (contract, the request is
// wrong), never with a change.
func TestLiveManageUnknownIDs404(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/admin/live/channels/9999", "p18", "", nil).Body.Bytes())
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/channels/merge?confirm=0", "p18", `{"keepId":1,"mergeIds":[2]}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body.String())
	}
	png := map[string]string{"Content-Type": "image/png"}
	// Channel 9999 is unknown, channel 2 the tombstone of the merge; groups and imports get a 9
	// appended (99999, 29), which no row has.
	for _, gone := range []string{"9999", "2"} {
		for _, c := range []struct {
			liveCall
			header map[string]string
		}{
			{liveCall{http.MethodPatch, "/admin/live/groups/" + gone + "9", `{"visible":false}`}, nil},
			{liveCall{http.MethodDelete, "/admin/live/groups/" + gone + "9", ""}, nil},
			{liveCall{http.MethodPost, "/admin/live/channels/" + gone + "/streams/1/split?confirm=0", ""}, nil},
			{liveCall{http.MethodPost, "/admin/live/duplicates/dismiss", `{"channelIds":[1,` + gone + `]}`}, nil},
			{liveCall{http.MethodPut, "/admin/live/channels/" + gone + "/logo", liveTestPNG}, png},
			{liveCall{http.MethodPost, "/admin/live/imports/" + gone + "9/apply", ""}, nil},
		} {
			rec := send(t, h, c.method, BasePath+c.path, "p18", c.body, c.header)
			if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
				t.Errorf("%s %s: %d %s, want the 404 of an unknown channel", c.method, c.path, rec.Code, rec.Body.String())
			}
		}
		for _, path := range []string{"/admin/live/channels/merge/preview", "/admin/live/channels/merge?confirm=0"} {
			if rec := send(t, h, http.MethodPost, BasePath+path, "p18", `{"keepId":1,"mergeIds":[`+gone+`]}`, nil); rec.Code != http.StatusUnprocessableEntity {
				t.Errorf("%s with channel %s: %d %s, want 422", path, gone, rec.Code, rec.Body.String())
			}
		}
	}
	// Ids that are no number are 404 too, before any value is read.
	for _, path := range []string{"/admin/live/channels/x/logo", "/admin/live/channels/0/logo", "/admin/live/channels/01/logo"} {
		if rec := send(t, h, http.MethodPut, BasePath+path, "p18", liveTestPNG, png); rec.Code != http.StatusNotFound {
			t.Errorf("PUT %s: %d, want 404", path, rec.Code)
		}
	}
	// A split stream of another channel is unknown at this channel.
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/channels/3/streams/1/split?confirm=0", "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("split of a stream of another channel: %d %s, want 404", rec.Code, rec.Body.String())
	}
}

// liveGroupPage lists the viewer's channels with the group filter and returns their ids.
func liveGroupPage(t *testing.T, h http.Handler, token, query string) (ids []int64, page gen.LiveChannelPage) {
	t.Helper()
	rec := send(t, h, http.MethodGet, BasePath+"/live/channels?"+query, token, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("listLiveChannels?%s as %s: %d %s", query, token, rec.Code, rec.Body.String())
	}
	decode(t, rec, &page)
	for _, c := range page.Items {
		ids = append(ids, c.Id)
	}
	return ids, page
}

// The group filter of the viewers (LS-02, B-1, B-3): a visible group gives exactly its channels, a
// hidden or unknown group an empty list (never a 404 or 422, no oracle), the facet lists only the
// visible groups with their visible channels in their order, a channel carries only its visible
// groups. Without the right the filter answers the 404 of every live request, also for a hidden
// group.
func TestLiveViewerGroupFilterHidesHiddenGroups(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	h := pf.h
	// An own hidden group with both channels and the disabled channel; Sport hidden too.
	var hidden gen.LiveGroup
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/groups", "p18", fmt.Sprintf(`{"name":"Verborgen","visible":false,"channelIds":[%d,%d,%d]}`,
		liveChannel1, liveChannel2, liveHidden), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create hidden group: %d %s", rec.Code, rec.Body.String())
	}
	decode(t, rec, &hidden)
	if rec := send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/groups/%d", BasePath, liveGroupSport), "p18", `{"visible":false}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("hide Sport: %d %s", rec.Code, rec.Body.String())
	}

	for _, token := range []string{"p18", "pg18"} {
		if ids, _ := liveGroupPage(t, h, token, fmt.Sprintf("group=%d", liveGroupNews)); !slices.Equal(ids, []int64{liveChannel1}) {
			t.Errorf("%s group News: %v, want [%d]", token, ids, liveChannel1)
		}
		for _, g := range []int64{hidden.Id, liveGroupSport, 9999} {
			ids, page := liveGroupPage(t, h, token, fmt.Sprintf("group=%d", g))
			if len(ids) != 0 || page.Total != 0 {
				t.Errorf("%s group %d (hidden or unknown): %v total %d, want empty", token, g, ids, page.Total)
			}
		}
		// Several groups combine with OR; a hidden one adds nothing.
		if ids, _ := liveGroupPage(t, h, token, fmt.Sprintf("group=%d&group=%d", liveGroupNews, hidden.Id)); !slices.Equal(ids, []int64{liveChannel1}) {
			t.Errorf("%s News or hidden: %v", token, ids)
		}
		_, page := liveGroupPage(t, h, token, "")
		for _, c := range page.Items {
			for _, g := range deref(c.GroupIds) {
				if g != liveGroupNews {
					t.Errorf("%s channel %d carries the hidden group %d", token, c.Id, g)
				}
			}
		}
		var facets gen.LiveChannelFacets
		decode(t, send(t, h, http.MethodGet, BasePath+"/live/channels/facets", token, "", nil), &facets)
		if facets.Group == nil || len(*facets.Group) != 1 || (*facets.Group)[0].Id != liveGroupNews || (*facets.Group)[0].Count != 1 {
			t.Errorf("%s facet group %+v, want only News with one channel", token, facets.Group)
		}
		var one gen.LiveChannel
		decode(t, send(t, h, http.MethodGet, fmt.Sprintf("%s/live/channels/%d", BasePath, liveChannel2), token, "", nil), &one)
		if len(deref(one.GroupIds)) != 0 {
			t.Errorf("%s channel 2 carries groups %v, all of them hidden", token, deref(one.GroupIds))
		}
	}
	want := liveProblemBody(t, send(t, h, http.MethodGet, BasePath+"/live/channels/9999", "p18", "", nil).Body.Bytes())
	for _, q := range []string{fmt.Sprintf("group=%d", liveGroupNews), fmt.Sprintf("group=%d", hidden.Id), "group=9999"} {
		for _, path := range []string{"/live/channels?", "/live/channels/facets?"} {
			rec := send(t, h, http.MethodGet, BasePath+path+q, "p12", "", nil)
			if rec.Code != http.StatusNotFound || liveProblemBody(t, rec.Body.Bytes()) != want {
				t.Errorf("%s%s without the right: %d %s, want the 404 of an unknown channel", path, q, rec.Code, rec.Body.String())
			}
		}
	}
	// No answer of a viewer names the hidden group.
	for _, path := range []string{"/live/channels", "/live/channels/facets", "/live/home", "/live/favorites", "/live/recent"} {
		for _, token := range []string{"p18", "pg18"} {
			if b := send(t, h, http.MethodGet, BasePath+path, token, "", nil).Body.String(); strings.Contains(b, "Verborgen") || strings.Contains(b, `"Sport"`) {
				t.Errorf("%s as %s names a hidden group: %.300s", path, token, b)
			}
		}
	}
}
