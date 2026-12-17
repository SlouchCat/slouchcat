package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// TestLiveGroupsThroughTheContract is package 10 of concept 31 (D7, D8) over HTTP: a list brings
// its groups; the administrator adds, renames, orders and deletes groups and puts channels into
// them one by one or in bulk; an unknown group answers 404, a taken name 422 taken, another set of
// ids in the order 422 on groupIds; viewers get the groups by id in the order of the administration.
func TestLiveGroupsThroughTheContract(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	call := func(method, path, body string, want int) []byte {
		t.Helper()
		rec := send(t, h, method, BasePath+path, "p18", body, nil)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d (%s), want %d", method, path, rec.Code, rec.Body.String(), want)
		}
		return rec.Body.Bytes()
	}
	type problem struct {
		Code   string `json:"code"`
		Errors []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"errors"`
	}
	refused := func(method, path, body string, want int, code, field, fieldCode string) {
		t.Helper()
		var p problem
		decodeJSON(t, call(method, path, body, want), &p)
		if p.Code != code || (field != "" && (len(p.Errors) != 1 || p.Errors[0].Field != field || p.Errors[0].Code != fieldCode)) {
			t.Fatalf("%s %s: problem %+v, want %s %s/%s", method, path, p, code, field, fieldCode)
		}
	}

	body := "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nListe\r\n" +
		"--registry\r\nContent-Disposition: form-data; name=\"take\"\r\n\r\nall\r\n" +
		"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
		"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n" +
		"#EXTINF:-1 tvg-chno=\"1\" group-title=\"Nachrichten\",Eins\nhttps://198.51.100.7/eins.ts\n" +
		"#EXTINF:-1 tvg-chno=\"2\" group-title=\"Nachrichten\",Zwei\nhttps://198.51.100.7/zwei.ts\n\r\n--registry--\r\n"
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
		map[string]string{"Content-Type": "multipart/form-data; boundary=registry"}); rec.Code != http.StatusCreated {
		t.Fatalf("create list: status %d (%s)", rec.Code, rec.Body.String())
	}

	type group struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		ChannelCount int    `json:"channelCount"`
	}
	var groups struct {
		Groups []group `json:"groups"`
	}
	decodeJSON(t, call(http.MethodGet, "/admin/live/groups", "", http.StatusOK), &groups)
	if len(groups.Groups) != 1 || groups.Groups[0].Name != "Nachrichten" || groups.Groups[0].ChannelCount != 2 {
		t.Fatalf("groups of the list %+v", groups)
	}
	news := groups.Groups[0]
	var sport group
	decodeJSON(t, call(http.MethodPost, "/admin/live/groups", `{"name":" Sport "}`, http.StatusCreated), &sport)
	if sport.Name != "Sport" || sport.ChannelCount != 0 {
		t.Fatalf("created %+v", sport)
	}
	newsPath := "/admin/live/groups/" + strconv.FormatInt(news.ID, 10)
	refused(http.MethodPost, "/admin/live/groups", `{"name":"SPORT"}`, http.StatusUnprocessableEntity, "taken", "name", "taken")
	refused(http.MethodPatch, newsPath, `{"name":"sport"}`, http.StatusUnprocessableEntity, "taken", "name", "taken")
	refused(http.MethodPatch, "/admin/live/groups/9999", `{"name":"Kino"}`, http.StatusNotFound, "not_found", "", "")
	refused(http.MethodPut, "/admin/live/groups/order", `{"groupIds":[`+strconv.FormatInt(sport.ID, 10)+`,9999]}`,
		http.StatusUnprocessableEntity, "validation_failed", "groupIds", "invalid_value")
	var renamed group
	decodeJSON(t, call(http.MethodPatch, newsPath, `{"name":"News"}`, http.StatusOK), &renamed)
	if renamed.Name != "News" || renamed.ChannelCount != 2 {
		t.Fatalf("renamed %+v", renamed)
	}

	type channels struct {
		Channels []struct {
			ID       int64   `json:"id"`
			GroupIDs []int64 `json:"groupIds"`
		} `json:"channels"`
		Groups []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"groups"`
	}
	var admin channels
	decodeJSON(t, call(http.MethodPost, "/admin/live/channels/search", `{}`, http.StatusOK), &admin)
	if len(admin.Channels) != 2 || len(admin.Channels[0].GroupIDs) != 1 || admin.Channels[0].GroupIDs[0] != news.ID {
		t.Fatalf("administration's channels %+v", admin)
	}
	one, two := strconv.FormatInt(admin.Channels[0].ID, 10), strconv.FormatInt(admin.Channels[1].ID, 10)
	refused(http.MethodPatch, "/admin/live/channels", `{"ids":[`+one+`],"addGroupId":9999}`, http.StatusNotFound, "not_found", "", "")
	refused(http.MethodPatch, "/admin/live/channels/"+one, `{"groupIds":[9999]}`, http.StatusNotFound, "not_found", "", "")
	var updated struct {
		Updated int `json:"updated"`
	}
	decodeJSON(t, call(http.MethodPatch, "/admin/live/channels", `{"ids":[`+two+`],"addGroupId":`+strconv.FormatInt(sport.ID, 10)+`}`,
		http.StatusOK), &updated)
	if updated.Updated != 1 {
		t.Fatalf("bulk into a group: %+v", updated)
	}
	call(http.MethodPut, "/admin/live/groups/order", `{"groupIds":[`+strconv.FormatInt(sport.ID, 10)+`,`+strconv.FormatInt(news.ID, 10)+`]}`,
		http.StatusNoContent)
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels/"+one, "p18", `{"groupIds":[]}`, nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"groupIds":[]`) {
		t.Fatalf("no group: status %d (%s)", rec.Code, rec.Body.String())
	}
	decodeJSON(t, call(http.MethodPost, "/admin/live/channels/search", `{"filter":{"q":"sport"}}`, http.StatusOK), &admin)
	if len(admin.Channels) != 1 || strconv.FormatInt(admin.Channels[0].ID, 10) != two {
		t.Fatalf("search by group name %+v", admin)
	}

	var viewer channels
	decodeJSON(t, call(http.MethodGet, "/live/channels", "", http.StatusOK), &viewer)
	if len(viewer.Groups) != 2 || viewer.Groups[0].Name != "Sport" || viewer.Groups[1].Name != "News" ||
		len(viewer.Channels) != 2 || viewer.Channels[0].GroupIDs == nil || len(viewer.Channels[0].GroupIDs) != 0 ||
		len(viewer.Channels[1].GroupIDs) != 2 || viewer.Channels[1].GroupIDs[0] != sport.ID {
		t.Fatalf("viewers' list %+v", viewer)
	}

	call(http.MethodDelete, "/admin/live/groups/"+strconv.FormatInt(sport.ID, 10), "", http.StatusNoContent)
	refused(http.MethodDelete, "/admin/live/groups/"+strconv.FormatInt(sport.ID, 10), "", http.StatusNotFound, "not_found", "", "")
	decodeJSON(t, call(http.MethodGet, "/live/channels", "", http.StatusOK), &viewer)
	if len(viewer.Groups) != 1 || viewer.Groups[0].Name != "News" || len(viewer.Channels) != 2 {
		t.Fatalf("viewers' list after deleting %+v", viewer)
	}

	// Package 12: News holds channel two only (one left it above). Channel one comes in front of it,
	// the group's order reaches the viewers in channelIds; hiding News turns off both channels.
	call(http.MethodPost, newsPath+"/channels", `{"channelIds":[`+one+`],"beforeChannelId":`+two+`}`, http.StatusNoContent)
	refused(http.MethodPost, newsPath+"/channels", `{"channelIds":[`+one+`],"beforeChannelId":9999}`,
		http.StatusUnprocessableEntity, "validation_failed", "beforeChannelId", "invalid_value")
	refused(http.MethodPost, newsPath+"/channels", `{"channelIds":[`+one+`],"fromGroupId":9999}`, http.StatusNotFound, "not_found", "", "")
	refused(http.MethodPost, "/admin/live/groups/9999/channels", `{"channelIds":[`+one+`]}`, http.StatusNotFound, "not_found", "", "")
	refused(http.MethodGet, "/admin/live/groups/9999/channels", "", http.StatusNotFound, "not_found", "", "")
	refused(http.MethodPatch, newsPath, `{}`, http.StatusUnprocessableEntity, "validation_failed", "name", "required")
	decodeJSON(t, call(http.MethodGet, newsPath+"/channels", "", http.StatusOK), &admin)
	if len(admin.Channels) != 2 || strconv.FormatInt(admin.Channels[0].ID, 10) != one {
		t.Fatalf("channels of News %+v", admin)
	}
	var ordered struct {
		Groups []struct {
			ID         int64   `json:"id"`
			ChannelIDs []int64 `json:"channelIds"`
		} `json:"groups"`
	}
	decodeJSON(t, call(http.MethodGet, "/live/channels", "", http.StatusOK), &ordered)
	if len(ordered.Groups) != 1 || len(ordered.Groups[0].ChannelIDs) != 2 || strconv.FormatInt(ordered.Groups[0].ChannelIDs[0], 10) != one {
		t.Fatalf("viewers' ring of News %+v", ordered)
	}
	var hidden struct {
		Hidden bool `json:"hidden"`
	}
	decodeJSON(t, call(http.MethodPatch, newsPath, `{"hidden":true}`, http.StatusOK), &hidden)
	if !hidden.Hidden {
		t.Fatal("not hidden")
	}
	decodeJSON(t, call(http.MethodGet, "/live/channels", "", http.StatusOK), &viewer)
	if len(viewer.Groups) != 0 || len(viewer.Channels) != 0 {
		t.Fatalf("viewers' list with News hidden %+v", viewer)
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/admin/live/channels/search", "p18", `{"filter":{"states":["off","hidden","missing"]}}`, nil); rec.Code != http.StatusOK ||
		strings.Count(rec.Body.String(), `"groupHidden":true`) != 2 {
		t.Fatalf("hidden channels for the administration: status %d (%s)", rec.Code, rec.Body.String())
	}
}

// TestLiveBulkAtTheContractLimit: updateLiveChannels takes the 5000 ids of its contract and
// placeLiveGroupChannels the 50000 of its contract, both beyond the default body limit; one id
// more than updateLiveChannels allows is 422 on ids.
func TestLiveBulkAtTheContractLimit(t *testing.T) {
	t.Parallel()
	pf := newProfileFixture(t)
	ring, err := secrets.Load(t.TempDir(), vistest.Logger())
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, vistest.Logger(), live.WithWatch(pf.pb),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	o := pf.opts
	o.Live = svc
	h := NewHandler(o)
	ids := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = strconv.Itoa(1_000_000 + i) // unknown ids are skipped
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels", "p18", `{"ids":`+ids(5000)+`,"enabled":true}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("5000 ids: status %d (%s)", rec.Code, rec.Body.String()[:min(rec.Body.Len(), 300)])
	}
	if rec := send(t, h, http.MethodPatch, BasePath+"/admin/live/channels", "p18", `{"ids":`+ids(5001)+`,"enabled":true}`, nil); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), `"field":"ids"`) {
		t.Fatalf("5001 ids: status %d (%s)", rec.Code, rec.Body.String()[:min(rec.Body.Len(), 300)])
	}
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/groups", "p18", `{"name":"Alle"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group: status %d (%s)", rec.Code, rec.Body.String())
	}
	var g struct {
		ID int64 `json:"id"`
	}
	decodeJSON(t, rec.Body.Bytes(), &g)
	place := BasePath + "/admin/live/groups/" + strconv.FormatInt(g.ID, 10) + "/channels"
	if rec := send(t, h, http.MethodPost, place, "p18", `{"channelIds":`+ids(50000)+`}`, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("50000 ids: status %d (%s)", rec.Code, rec.Body.String()[:min(rec.Body.Len(), 300)])
	}
}
