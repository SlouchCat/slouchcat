package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// liveListFixture is the profile fixture with a live service of its own (every dial refused) and a
// list «Liste» uploaded with «Auswählen …»: two groups of the source, nothing in the offer yet.
func liveListFixture(t *testing.T) (http.Handler, int64) {
	t.Helper()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb), live.WithCacheDir(t.TempDir()),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	body := "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nListe\r\n" +
		"--registry\r\nContent-Disposition: form-data; name=\"take\"\r\n\r\nchoose\r\n" +
		"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
		"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n" +
		"#EXTINF:-1 group-title=\"CH: News\",CH: Eins HD\nhttps://liste.example/eins.ts\n" +
		"#EXTINF:-1 group-title=\"CH: News\",CH: Zwei\nhttps://liste.example/zwei.ts\n" +
		"#EXTINF:-1 group-title=\"DE: Kino\",DE: Film\nhttps://liste.example/film.ts\n\r\n--registry--\r\n"
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create list: status %d (%s)", rec.Code, rec.Body.String())
	}
	var src struct {
		ID    int64 `json:"id"`
		Offer *struct {
			Total int `json:"total"`
		} `json:"offer"`
		ListVersion *int64 `json:"listVersion"`
	}
	decodeJSON(t, rec.Body.Bytes(), &src)
	if src.Offer == nil || src.Offer.Total != 3 || src.ListVersion == nil {
		t.Fatalf("created %s", rec.Body.String())
	}
	return h, src.ID
}

type liveProblem struct {
	Code   string `json:"code"`
	Errors []struct {
		Field string `json:"field"`
		Code  string `json:"code"`
	} `json:"errors"`
	Extensions map[string]int `json:"extensions"`
}

// liveCall sends a request as the owner and checks the status; refusedWith checks a problem too.
func liveCall(t *testing.T, h http.Handler, method, path, body string, want int) []byte {
	t.Helper()
	rec := send(t, h, method, BasePath+path, "p18", body, nil)
	if rec.Code != want {
		t.Fatalf("%s %s: status %d (%s), want %d", method, path, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.Bytes()
}

func refusedWith(t *testing.T, h http.Handler, method, path, body string, want int, code, field string) liveProblem {
	t.Helper()
	var p liveProblem
	decodeJSON(t, liveCall(t, h, method, path, body, want), &p)
	if p.Code != code || (field != "" && (len(p.Errors) == 0 || p.Errors[0].Field != field)) {
		t.Fatalf("%s %s: problem %+v, want %s on %q", method, path, p, code, field)
	}
	return p
}

// TestLiveSourceListOverHTTP (package 14.4): the channel list of a source through the contract:
// groups, preview, apply with the list version (an old version is 409 live_list_changed), entries
// seen, the sync report dismissed; refusals on their fields; an unknown source 404; a profile
// without the right 403.
func TestLiveSourceListOverHTTP(t *testing.T) {
	t.Parallel()
	h, id := liveListFixture(t)
	base := "/admin/live/sources/" + strconv.FormatInt(id, 10) + "/list"

	var groups struct {
		ListVersion int64 `json:"listVersion"`
		Total       int   `json:"total"`
		Groups      []struct {
			ID      int64  `json:"id"`
			Title   string `json:"title"`
			Prefix  string `json:"prefix"`
			Entries int    `json:"entries"`
		} `json:"groups"`
		Prefixes map[string]int `json:"prefixes"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, base+"/groups", `{}`, http.StatusOK), &groups)
	if groups.Total != 2 || len(groups.Groups) != 2 || groups.Groups[0].Title != "CH: News" || groups.Groups[0].Entries != 2 ||
		groups.Prefixes["CH"] != 1 {
		t.Fatalf("groups %+v", groups)
	}
	news := strconv.FormatInt(groups.Groups[0].ID, 10)
	steps := `[{"kind":"groupMode","groupId":` + news + `,"mode":"all"}]`
	refusedWith(t, h, http.MethodPost, base+"/groups", `{"filter":{"q":"`+strings.Repeat("a ", 11)+`"}}`,
		http.StatusUnprocessableEntity, "validation_failed", "q")
	refusedWith(t, h, http.MethodPost, base+"/groups", `{"limit":100000}`, http.StatusUnprocessableEntity, "validation_failed", "limit")

	var page struct {
		Total   int `json:"total"`
		Entries []struct {
			Name   string `json:"name"`
			Mark   string `json:"mark"`
			Prefix string `json:"prefix"`
		} `json:"entries"`
		Facets *struct {
			Prefixes map[string]int `json:"prefixes"`
			Marks    map[string]int `json:"marks"`
		} `json:"facets"`
		Summary *struct {
			Added int `json:"added"`
		} `json:"summary"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, base+"/preview", `{"steps":`+steps+`}`, http.StatusOK), &page)
	if page.Total != 3 || page.Facets == nil || page.Facets.Prefixes["CH"] != 2 || page.Facets.Marks["in"] != 2 || page.Summary == nil ||
		page.Summary.Added != 2 {
		t.Fatalf("preview %+v", page)
	}
	refusedWith(t, h, http.MethodPost, base+"/preview", `{"steps":[{"kind":"groupMode","groupId":`+news+`,"mode":"half"}]}`,
		http.StatusUnprocessableEntity, "validation_failed", "steps")

	var seen struct {
		Updated int `json:"updated"`
	}
	version := strconv.FormatInt(groups.ListVersion, 10)
	decodeJSON(t, liveCall(t, h, http.MethodPost, base+"/seen", `{"all":true,"listVersion":`+version+`}`, http.StatusOK), &seen)
	if seen.Updated != 0 { // the first sync marks no entry new, so none was to be seen
		t.Fatalf("seen %+v", seen)
	}
	many := strings.Repeat(`{"entryId":1},`, 5000) + `{"entryId":1}`
	for _, body := range []string{`{"listVersion":1,"refs":[` + many + `]}`, `{"listVersion":1}`, `{"listVersion":1,"all":true,"refs":[]}`} {
		refusedWith(t, h, http.MethodPost, base+"/seen", body, http.StatusUnprocessableEntity, "validation_failed", "refs")
	}

	var applied struct {
		Added         int      `json:"added"`
		GroupsCreated []string `json:"groupsCreated"`
		ListVersion   int64    `json:"listVersion"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, base+"/apply", `{"steps":`+steps+`,"listVersion":`+version+`}`, http.StatusOK), &applied)
	if applied.Added != 2 || len(applied.GroupsCreated) != 1 || applied.ListVersion <= groups.ListVersion {
		t.Fatalf("applied %+v", applied)
	}
	refusedWith(t, h, http.MethodPost, base+"/apply", `{"steps":`+steps+`,"listVersion":`+version+`}`, http.StatusConflict, "live_list_changed", "")
	targets := make([]string, 5001)
	for i := range targets {
		targets[i] = `{"sourceGroupId":` + strconv.Itoa(i+1) + `,"target":{"kind":"none"}}`
	}
	refusedWith(t, h, http.MethodPost, base+"/apply", `{"listVersion":1,"targets":[`+strings.Join(targets, ",")+`]}`,
		http.StatusUnprocessableEntity, "validation_failed", "targets")

	srcPath := "/admin/live/sources/" + strconv.FormatInt(id, 10)
	liveCall(t, h, http.MethodDelete, srcPath+"/sync-report", "", http.StatusNoContent)
	liveCall(t, h, http.MethodDelete, srcPath+"/sync-report", "", http.StatusNoContent) // already gone

	unknown := "/admin/live/sources/9999"
	for _, c := range [][3]string{
		{http.MethodPost, unknown + "/list/groups", `{}`}, {http.MethodPost, unknown + "/list/preview", `{}`},
		{http.MethodPost, unknown + "/list/apply", `{"listVersion":1}`}, {http.MethodPost, unknown + "/list/seen", `{"refs":[{"entryId":1}],"listVersion":1}`},
		{http.MethodDelete, unknown + "/sync-report", ""},
	} {
		refusedWith(t, h, c[0], c[1], c[2], http.StatusNotFound, "not_found", "")
	}
	for _, token := range []string{"pg", "p6"} {
		for _, c := range [][3]string{
			{http.MethodPost, base + "/groups", `{}`}, {http.MethodPost, base + "/preview", `{}`},
			{http.MethodPost, base + "/apply", `{"listVersion":1}`}, {http.MethodPost, base + "/seen", `{"listVersion":1,"all":true}`},
			{http.MethodDelete, srcPath + "/sync-report", ""},
		} {
			if rec := send(t, h, c[0], BasePath+c[1], token, c[2], nil); rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s: status %d, want 403", token, c[0], c[1], rec.Code)
			}
		}
	}
}

// TestLiveAdminChannelsAndGroupsOverHTTP (package 14.4): the search of the page «Sender», the bulk
// change by selection with a dry run of numbers, the groups in bulk, moved and deleted, and the strip
// «Unterwegs»; refusals on their fields, unknown ids 404 or left out, a profile without the right 403.
func TestLiveAdminChannelsAndGroupsOverHTTP(t *testing.T) {
	t.Parallel()
	h, id := liveListFixture(t)
	base := "/admin/live/sources/" + strconv.FormatInt(id, 10) + "/list"
	var groups struct {
		ListVersion int64 `json:"listVersion"`
		Groups      []struct {
			ID int64 `json:"id"`
		} `json:"groups"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, base+"/groups", `{}`, http.StatusOK), &groups)
	steps := `[{"kind":"groupMode","groupId":` + strconv.FormatInt(groups.Groups[0].ID, 10) + `,"mode":"all"},` +
		`{"kind":"groupMode","groupId":` + strconv.FormatInt(groups.Groups[1].ID, 10) + `,"mode":"all"}]`
	liveCall(t, h, http.MethodPost, base+"/apply", `{"steps":`+steps+`,"listVersion":`+strconv.FormatInt(groups.ListVersion, 10)+`}`, http.StatusOK)

	type channel struct {
		ID                int64  `json:"id"`
		Name              string `json:"name"`
		Number            int    `json:"number"`
		SourceGroupTitle  string `json:"sourceGroupTitle"`
		SourceGroupChosen bool   `json:"sourceGroupChosen"`
		Logo              string `json:"logo"`
		AddedAt           string `json:"addedAt"`
	}
	var found struct {
		Total    int       `json:"total"`
		Matching int       `json:"matching"`
		Channels []channel `json:"channels"`
		Facets   *struct {
			Prefixes  map[string]int `json:"prefixes"`
			Qualities map[string]int `json:"qualities"`
		} `json:"facets"`
		Outside []struct {
			Entries int `json:"entries"`
		} `json:"outside"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/channels/search", `{"filter":{"prefixes":["CH"]},"sort":"name"}`, http.StatusOK), &found)
	if found.Total != 3 || found.Matching != 2 || len(found.Channels) != 2 || found.Channels[0].Name != "CH: Eins HD" ||
		found.Channels[0].SourceGroupTitle != "CH: News" || !found.Channels[0].SourceGroupChosen || found.Channels[0].Logo != "none" ||
		found.Channels[0].AddedAt == "" || found.Facets == nil || found.Facets.Prefixes["DE"] != 1 || found.Facets.Qualities["HD"] != 1 {
		t.Fatalf("search %+v", found)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/channels/search", `{"filter":{"q":"`+strings.Repeat("x", 201)+`"}}`,
		http.StatusUnprocessableEntity, "validation_failed", "q")
	refusedWith(t, h, http.MethodPost, "/admin/live/channels/search", `{"filter":{"states":["gone"]}}`,
		http.StatusUnprocessableEntity, "validation_failed", "filter")
	// withinIds: which of the given channels match the filter.
	var within struct {
		WithinMatching []int64 `json:"withinMatching"`
	}
	ids := make([]string, 0, len(found.Channels))
	for _, c := range found.Channels {
		ids = append(ids, strconv.FormatInt(c.ID, 10))
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/channels/search",
		`{"filter":{"prefixes":["CH"]},"limit":1,"withinIds":[`+strings.Join(ids, ",")+`,999999]}`, http.StatusOK), &within)
	if len(within.WithinMatching) != 2 || within.WithinMatching[0] != found.Channels[0].ID {
		t.Fatalf("within %+v", within)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/channels/search", `{"withinIds":[1,1]}`,
		http.StatusUnprocessableEntity, "validation_failed", "withinIds")
	// A bulk change by selection names how many channels the dialog showed: another number is 409.
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels", `{"selection":{"filter":{"prefixes":["CH"]},"expected":3},"keepWarm":false}`,
		http.StatusConflict, "live_selection_changed", "")
	var bySelection struct {
		Updated int `json:"updated"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPatch, "/admin/live/channels", `{"selection":{"filter":{"prefixes":["CH"]},"expected":2},"keepWarm":false}`,
		http.StatusOK), &bySelection)
	if bySelection.Updated != 2 {
		t.Fatalf("by selection %+v", bySelection)
	}

	var plan struct {
		Updated int `json:"updated"`
		Numbers struct {
			First []struct {
				Name   string `json:"name"`
				Number int    `json:"number"`
			} `json:"first"`
			Last *struct {
				Number int `json:"number"`
			} `json:"last"`
			ExceedsMax bool `json:"exceedsMax"`
		} `json:"numbers"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPatch, "/admin/live/channels",
		`{"selection":{"filter":{"prefixes":["CH"]},"exceptIds":[]},"numberFrom":100,"numberOrder":"name","dryRun":true}`, http.StatusOK), &plan)
	if plan.Updated != 2 || len(plan.Numbers.First) != 2 || plan.Numbers.First[0].Number != 100 || plan.Numbers.Last == nil ||
		plan.Numbers.Last.Number != 101 || plan.Numbers.ExceedsMax {
		t.Fatalf("number plan %+v", plan)
	}
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels", `{"ids":[1],"enabled":true,"keepWarm":true}`,
		http.StatusUnprocessableEntity, "validation_failed", "change")
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels", `{"ids":[1],"numberFrom":100000}`, http.StatusUnprocessableEntity,
		"validation_failed", "numberFrom")
	refusedWith(t, h, http.MethodPatch, "/admin/live/channels", `{"ids":[1],"epg":{"mode":"searchSource","sourceId":9999}}`,
		http.StatusUnprocessableEntity, "validation_failed", "epg")

	var admin struct {
		Groups []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"groups"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodGet, "/admin/live/groups", "", http.StatusOK), &admin)
	if len(admin.Groups) != 2 {
		t.Fatalf("groups %+v", admin)
	}
	first, second := strconv.FormatInt(admin.Groups[0].ID, 10), strconv.FormatInt(admin.Groups[1].ID, 10)
	var updated struct {
		Updated int `json:"updated"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPatch, "/admin/live/groups", `{"ids":[`+first+`,9999],"hidden":true}`, http.StatusOK), &updated)
	if updated.Updated != 1 {
		t.Fatalf("hidden %+v", updated)
	}
	refusedWith(t, h, http.MethodPatch, "/admin/live/groups", `{"ids":[],"hidden":true}`, http.StatusUnprocessableEntity, "validation_failed", "ids")

	liveCall(t, h, http.MethodPut, "/admin/live/groups/"+second+"/position", `{"position":1}`, http.StatusNoContent)
	decodeJSON(t, liveCall(t, h, http.MethodGet, "/admin/live/groups", "", http.StatusOK), &admin)
	if strconv.FormatInt(admin.Groups[0].ID, 10) != second {
		t.Fatalf("after the move %+v", admin)
	}
	refusedWith(t, h, http.MethodPut, "/admin/live/groups/"+second+"/position", `{"position":3}`, http.StatusUnprocessableEntity,
		"validation_failed", "position")
	refusedWith(t, h, http.MethodPut, "/admin/live/groups/9999/position", `{"position":1}`, http.StatusNotFound, "not_found", "")

	var deleted struct {
		Deleted        int      `json:"deleted"`
		Channels       int      `json:"channels"`
		Orphans        int      `json:"orphans"`
		Recreated      []string `json:"recreated"`
		RecreatedCount int      `json:"recreatedCount"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/groups/delete", `{"ids":[`+first+`],"dryRun":true}`, http.StatusOK), &deleted)
	if deleted.Deleted != 1 || deleted.Channels != 2 || deleted.Orphans != 2 || deleted.RecreatedCount != 1 || len(deleted.Recreated) != 1 {
		t.Fatalf("delete, dry %+v", deleted)
	}
	decodeJSON(t, liveCall(t, h, http.MethodPost, "/admin/live/groups/delete", `{"ids":[`+first+`,9999]}`, http.StatusOK), &deleted)
	if deleted.Deleted != 1 {
		t.Fatalf("deleted %+v", deleted)
	}
	refusedWith(t, h, http.MethodPost, "/admin/live/groups/delete", `{"ids":[]}`, http.StatusUnprocessableEntity, "validation_failed", "ids")

	var underway struct {
		Channels int `json:"channels"`
		Logos    struct {
			None int `json:"none"`
		} `json:"logos"`
		Guides []json.RawMessage `json:"guides"`
	}
	decodeJSON(t, liveCall(t, h, http.MethodGet, "/admin/live/underway", "", http.StatusOK), &underway)
	if underway.Guides == nil {
		t.Fatalf("underway %+v", underway)
	}

	for _, token := range []string{"pg", "p6"} {
		for _, c := range [][3]string{
			{http.MethodPost, "/admin/live/channels/search", `{}`}, {http.MethodPatch, "/admin/live/channels", `{"ids":[1],"enabled":true}`},
			{http.MethodPatch, "/admin/live/groups", `{"ids":[1],"hidden":true}`}, {http.MethodPost, "/admin/live/groups/delete", `{"ids":[1]}`},
			{http.MethodPut, "/admin/live/groups/" + second + "/position", `{"position":1}`}, {http.MethodGet, "/admin/live/underway", ""},
		} {
			if rec := send(t, h, c[0], BasePath+c[1], token, c[2], nil); rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s: status %d, want 403", token, c[0], c[1], rec.Code)
			}
		}
	}
}

// liveRefusing is a live service whose list and bulk calls fail with err, for the problems the
// fixture cannot reach (a source without a channel list, keeping warm past the slots).
type liveRefusing struct {
	LiveService
	err error
}

func (l liveRefusing) ApplySourceList(context.Context, int64, model.LiveListApply) (model.LiveListApplied, error) {
	return model.LiveListApplied{}, l.err
}

func (l liveRefusing) UpdateChannels(context.Context, model.LiveChannelsInput) (model.LiveChannelsResult, error) {
	return model.LiveChannelsResult{}, l.err
}

// TestLiveListProblems: no_source_list is 409, keep_warm_exceeds_slots of a bulk change names the
// source and its slots in the extensions.
func TestLiveListProblems(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	o := pf.opts
	o.Live = liveRefusing{err: model.ErrLiveNoSourceList}
	refusedWith(t, NewHandler(o), http.MethodPost, "/admin/live/sources/1/list/apply", `{"listVersion":1}`, http.StatusConflict, "no_source_list", "")
	o.Live = liveRefusing{err: &model.LiveFieldError{Field: "keepWarm", Code: "keep_warm_exceeds_slots", SourceID: 7, Slots: 2}}
	p := refusedWith(t, NewHandler(o), http.MethodPatch, "/admin/live/channels", `{"ids":[1],"keepWarm":true}`, http.StatusUnprocessableEntity,
		"keep_warm_exceeds_slots", "keepWarm")
	if p.Extensions["sourceId"] != 7 || p.Extensions["slots"] != 2 {
		t.Fatalf("extensions %+v", p.Extensions)
	}
}
