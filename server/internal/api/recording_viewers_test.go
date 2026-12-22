package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recsvc "github.com/slouchcat/slouchcat/server/internal/recording"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/secrets"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// The recordings of the viewers through the contract (concept 32 package 3b): the real TV service
// with two sources and programme data, the real recording service on a folder of its own and, as
// in the server of this package, no planner: a single recording stays planned and an instant
// recording waits for its slot.

// Titles of the programmes: none may reach the administration (O-13).
const (
	recTitleRunning = "Laufende Geheimsache"
	recTitleNext    = "Geheimer Film"
	recTitleLater   = "Verborgener Spätfilm"
	recTitleHome    = "Heimkino unter uns"
)

// recordingEnv is the profile fixture with the TV service, the channel «Eins» of an open source
// and the channel «Heim» of a source «Nur im Heimnetz», each with programmes, and the recording
// service in production mode (h) and in sandbox mode on the same store (sandbox).
type recordingEnv struct {
	t        *testing.T
	pf       profileFixture
	h        http.Handler
	sandbox  http.Handler
	open     int64
	homeOnly int64
	// Starts of the programmes of «Eins»: one that runs, the next two and one of twelve hours; and
	// the start of the next programme of «Heim».
	running, next, later, long, homeNext time.Time
	// titles stands for package metadata (package 5a, recording_match_test.go).
	titles *apiTitles
}

// recHome is a device in the home networks of the fixture; send comes from 192.0.2.1, away.
const recHome = "192.168.1.20:5000"

func newRecordingEnv(t *testing.T) *recordingEnv {
	t.Helper()
	pf := newProfileFixture(t)
	e := &recordingEnv{t: t, pf: pf, titles: &apiTitles{}}
	log := vistest.Logger()
	ring, err := secrets.Load(t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	svc := live.New(pf.f.DB, ring, log, live.WithWatch(pf.pb), live.WithCacheDir(t.TempDir()),
		live.WithDialControl(func(string, string, syscall.RawConn) error { return syscall.ECONNREFUSED }))
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Stop)
	homeNets := []string{"192.168.0.0/16"}
	if _, err := svc.UpdateSettings(context.Background(), model.LiveSettingsInput{HomeNetworks: &homeNets}); err != nil {
		t.Fatal(err)
	}
	// The TV right for a second adult profile and a limited one of the owner's account and for the
	// guest account with its primary profile (P18 has it from the fixture; P16 and PG18 stay without).
	e.exec(`UPDATE accounts SET live_tv = 1 WHERE id = ?`, pf.f.Guest.ID)
	e.exec(`UPDATE profiles SET live_tv = 1 WHERE id IN (?, ?, ?)`, pf.f.PX.ID, pf.f.P12.ID, pf.f.PG.ID)

	media := t.TempDir()
	for _, d := range []string{"tv", "tv2"} {
		if err := os.Mkdir(filepath.Join(media, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	roots := []model.BrowseRoot{{ID: "c0", Path: media, Source: model.BrowseRootConfigured}}
	space := func(recstore.Folder, recstore.Env) (int64, int64, error) { return 100 << 30, 200 << 30, nil }
	handler := func(sandbox bool) http.Handler {
		recordings := recsvc.New(pf.f.DB, log, recsvc.WithSandbox(sandbox), recsvc.WithBrowseRoots(roots), recsvc.WithSpace(space))
		recordings.UseLive(svc)
		recordings.UseTitles(e.titles, nil)
		t.Cleanup(recordings.Stop) // a pass of the delete list ends before the database closes
		o := pf.opts
		o.Live, o.Recording = svc, recordings
		return NewHandler(o)
	}
	e.h, e.sandbox = handler(false), handler(true)

	upload := func(name, tvg string, host int) (source, channel int64) {
		t.Helper()
		body := "--registry\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\n" + name + "\r\n" +
			"--registry\r\nContent-Disposition: form-data; name=\"take\"\r\n\r\nall\r\n" +
			"--registry\r\nContent-Disposition: form-data; name=\"file\"; filename=\"liste.m3u\"\r\n" +
			"Content-Type: audio/x-mpegurl\r\n\r\n#EXTM3U\n#EXTINF:-1 tvg-id=\"" + tvg + "\"," + name + "\n" +
			"https://198.51.100." + strconv.Itoa(host) + "/eins.ts\n\r\n--registry--\r\n"
		rec := send(t, e.h, http.MethodPost, BasePath+"/admin/live/sources/file", "p18", body,
			map[string]string{"Content-Type": "multipart/form-data; boundary=registry"})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s: status %d (%s), want 201", name, rec.Code, rec.Body.String())
		}
		var created struct {
			ID int64 `json:"id"`
		}
		decodeJSON(t, rec.Body.Bytes(), &created)
		if err := pf.f.DB.Read.QueryRow(`SELECT id FROM live_channels WHERE source_id = ?`, created.ID).Scan(&channel); err != nil {
			t.Fatal(err)
		}
		e.exec(`INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (?, ?, ?)`, created.ID, tvg, `["`+name+`"]`)
		return created.ID, channel
	}
	now := time.Now().UTC().Truncate(time.Second)
	e.running, e.next, e.later, e.long = now.Add(-10*time.Minute), now.Add(20*time.Minute), now.Add(80*time.Minute), now.Add(3*time.Hour)
	e.homeNext = e.next
	programme := func(source int64, tvg string, start, end time.Time, title string) {
		e.exec(`INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title) VALUES (?, ?, ?, ?, ?)`,
			source, tvg, start.UnixMilli(), end.UnixMilli(), title)
	}
	openSource, open := upload("Eins", "eins.de", 8)
	programme(openSource, "eins.de", e.running, e.next, recTitleRunning)
	programme(openSource, "eins.de", e.next, e.later, recTitleNext)
	programme(openSource, "eins.de", e.later, e.later.Add(time.Hour), recTitleLater)
	programme(openSource, "eins.de", e.long, e.long.Add(12*time.Hour), "Zwölf Stunden")
	homeSource, homeOnly := upload("Heim", "heim.de", 7)
	programme(homeSource, "heim.de", e.homeNext, e.homeNext.Add(time.Hour), recTitleHome)
	e.open, e.homeOnly = open, homeOnly
	if rec := send(t, e.h, http.MethodPatch, BasePath+"/admin/live/sources/"+jsonID(homeSource), "p18", `{"onlyAtHome":true}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("only at home: status %d (%s)", rec.Code, rec.Body.String())
	}
	// A load without a programme source maps the channels by their tvg-id to what is stored and
	// reads the table of now and next again.
	if err := svc.LoadGuides(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	var mapped int
	if err := pf.f.DB.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE epg_mode = 'id'`).Scan(&mapped); err != nil || mapped != 2 {
		t.Fatalf("%d channels mapped to their programmes, want 2 (%v)", mapped, err)
	}
	return e
}

func (e *recordingEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.pf.f.DB.Write.Exec(query, args...); err != nil {
		e.t.Fatal(err)
	}
}

// setFolder sets the recording folder as the administrator does.
func (e *recordingEnv) setFolder() {
	e.t.Helper()
	if rec := send(e.t, e.h, http.MethodPut, BasePath+"/admin/live/recordings/settings", "p18", `{"folder":{"rootId":"c0","rel":"tv"}}`, nil); rec.Code != http.StatusOK {
		e.t.Fatalf("set folder: status %d (%s)", rec.Code, rec.Body.String())
	}
}

// from sends a request of the session from the device address remote.
func (e *recordingEnv) from(remote, method, path, token, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(CSRFHeader, CSRFHeaderValue)
	req.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// recordingJSON is a LiveRecording as a test reads it.
type recordingJSON struct {
	ID, Kind, State, Reason, WaitReason, ChannelName string
	ChannelID                                        int64 `json:"channelId"`
	Programme                                        *struct {
		Title      string
		Start, End time.Time
	}
	Start, End, WindowStart, WindowEnd time.Time
	SizeBytes                          int64
	NotRunHere, CanEdit                bool
}

type recordingListJSON struct {
	Items      []recordingJSON
	NextCursor string
	Total      int
}

const recordingsPath = BasePath + "/live/recordings"

func singleOrder(channel int64, start time.Time) string {
	return `{"channelId":` + jsonID(channel) + `,"programmeStart":"` + start.Format(time.RFC3339) + `"}`
}

func instantOrder(channel int64) string {
	return `{"channelId":` + jsonID(channel) + `,"instant":true}`
}

// order sends createLiveRecording and returns the status and, with a body, the recording.
func (e *recordingEnv) order(h http.Handler, token, body string) (int, recordingJSON) {
	e.t.Helper()
	rec := send(e.t, h, http.MethodPost, recordingsPath, token, body, nil)
	var out recordingJSON
	if rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		decodeJSON(e.t, rec.Body.Bytes(), &out)
	} else if rec.Code == http.StatusAccepted && rec.Body.Len() != 0 {
		e.t.Fatalf("202 carries a body: %s", rec.Body.String())
	}
	return rec.Code, out
}

// mustOrder is order for an order that creates a recording the profile sees.
func (e *recordingEnv) mustOrder(token, body string) recordingJSON {
	e.t.Helper()
	code, rec := e.order(e.h, token, body)
	if code != http.StatusCreated || len(rec.ID) != 26 {
		e.t.Fatalf("%s orders %s: status %d, recording %+v; want 201", token, body, code, rec)
	}
	return rec
}

func (e *recordingEnv) list(token, view string) recordingListJSON {
	e.t.Helper()
	rec := send(e.t, e.h, http.MethodGet, recordingsPath+"?view="+view, token, "", nil)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s lists %s: status %d (%s)", token, view, rec.Code, rec.Body.String())
	}
	var out recordingListJSON
	decodeJSON(e.t, rec.Body.Bytes(), &out)
	return out
}

// wantProblem checks the status and the code of a refused call.
func wantProblem(t *testing.T, what string, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || problemCode(t, rec) != code {
		t.Errorf("%s: status %d (%s), want %d %s", what, rec.Code, rec.Body.String(), status, code)
	}
}

// marks reads the marks «wird aufgenommen» the session gets: of the guide by channel and programme
// start, and of now and next in the channel list.
func (e *recordingEnv) marks(remote, token string) (guide map[int64]map[time.Time]string, now, next map[int64]string) {
	e.t.Helper()
	type mark struct{ ID, State string }
	rec := e.from(remote, http.MethodGet, BasePath+"/live/guide", token, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s reads the guide: status %d (%s)", token, rec.Code, rec.Body.String())
	}
	var g struct {
		Channels []struct {
			ID         int64
			Programmes []struct {
				Start     time.Time
				Recording *mark
			}
		}
	}
	decodeJSON(e.t, rec.Body.Bytes(), &g)
	guide = map[int64]map[time.Time]string{}
	for _, c := range g.Channels {
		guide[c.ID] = map[time.Time]string{}
		for _, p := range c.Programmes {
			if p.Recording != nil {
				guide[c.ID][p.Start.UTC()] = p.Recording.ID + " " + p.Recording.State
			}
		}
	}
	rec = e.from(remote, http.MethodGet, BasePath+"/live/channels", token, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("%s lists the channels: status %d (%s)", token, rec.Code, rec.Body.String())
	}
	var l struct {
		Channels []struct {
			ID        int64
			Now, Next *struct{ Recording *mark }
		}
	}
	decodeJSON(e.t, rec.Body.Bytes(), &l)
	now, next = map[int64]string{}, map[int64]string{}
	for _, c := range l.Channels {
		if c.Now != nil && c.Now.Recording != nil {
			now[c.ID] = c.Now.Recording.ID + " " + c.Now.Recording.State
		}
		if c.Next != nil && c.Next.Recording != nil {
			next[c.ID] = c.Next.Recording.ID + " " + c.Next.Recording.State
		}
	}
	return guide, now, next
}

// TestRecordingViewers walks the operations of the viewers with the primary profile: the status
// codes of an order (201, 200, 404, 409, 422), the lists with their count and pages, the details,
// the marks in the guide and the channel list, the storage, cancelling (204), and what the
// administration gets: the activity without a title and the usage in the operations of package 2.
func TestRecordingViewers(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	storage := func(token string) (out struct {
		UsedBytes, QuotaBytes, AvailableBytes int64
		Level, State                          string
	}) {
		t.Helper()
		rec := send(t, e.h, http.MethodGet, recordingsPath+"/storage", token, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("storage: status %d (%s)", rec.Code, rec.Body.String())
		}
		decodeJSON(t, rec.Body.Bytes(), &out)
		return out
	}

	// Without a recording folder nothing is ordered; the lists and the storage answer.
	wantProblem(t, "order without a folder", send(t, e.h, http.MethodPost, recordingsPath, "p18", singleOrder(e.open, e.next), nil),
		http.StatusConflict, "recording_storage_unavailable")
	if st := storage("p18"); st.State != "unset" || st.UsedBytes != 0 {
		t.Errorf("storage without a folder: %+v", st)
	}
	if l := e.list("p18", "upcoming"); l.Total != 0 || l.Items == nil || len(l.Items) != 0 {
		t.Errorf("list without a recording: %+v", l)
	}
	e.setFolder()

	// A single recording: 201, then 200 with the same recording.
	single := e.mustOrder("p18", singleOrder(e.open, e.next))
	if single.Kind != "single" || single.State != "planned" || single.Reason != "" || single.WaitReason != "" ||
		single.ChannelID != e.open || single.ChannelName != "Eins" || single.Programme == nil || single.Programme.Title != recTitleNext ||
		!single.Start.Equal(e.next) || !single.End.Equal(e.later) || !single.WindowStart.Equal(e.next.Add(-5*time.Minute)) ||
		!single.WindowEnd.Equal(e.later.Add(5*time.Minute)) || !single.CanEdit || single.NotRunHere {
		t.Errorf("single recording: %+v", single)
	}
	if code, again := e.order(e.h, "p18", singleOrder(e.open, e.next)); code != http.StatusOK || again.ID != single.ID {
		t.Errorf("the same order again: status %d, recording %s; want 200 %s", code, again.ID, single.ID)
	}
	nextZoned := e.next.In(time.FixedZone("", 3600)).Add(500 * time.Microsecond).Format(time.RFC3339Nano)
	if code, again := e.order(e.h, "p18", `{"channelId":`+jsonID(e.open)+`,"programmeStart":"`+nextZoned+`"}`); code != http.StatusOK || again.ID != single.ID {
		t.Errorf("the same order at %s: status %d, recording %s; want 200 %s", nextZoned, code, again.ID, single.ID)
	}

	// What an order is refused for.
	open := jsonID(e.open)
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"unknown channel", singleOrder(999999, e.next), http.StatusNotFound, "not_found"},
		{"no programme at that time", singleOrder(e.open, e.next.Add(time.Second)), http.StatusConflict, "programme_changed"},
		{"a programme that runs already", singleOrder(e.open, e.running), http.StatusConflict, "programme_changed"},
		{"twelve hours", singleOrder(e.open, e.long), http.StatusUnprocessableEntity, "programme_too_long"},
		{"neither a programme nor instant", `{"channelId":` + open + `}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"instant with a programme still to come", `{"channelId":` + open + `,"instant":true,"programmeStart":"` + e.next.Format(time.RFC3339) + `"}`,
			http.StatusConflict, "programme_changed"},
		{"minutes with a programme and instant", `{"channelId":` + open + `,"instant":true,"minutes":30,"programmeStart":"` +
			e.running.Format(time.RFC3339) + `"}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"minutes with a programme", `{"channelId":` + open + `,"minutes":30,"programmeStart":"` + e.next.Format(time.RFC3339) + `"}`,
			http.StatusUnprocessableEntity, "validation_failed"},
		{"minutes while a programme runs", `{"channelId":` + open + `,"instant":true,"minutes":30}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"minutes off the list", `{"channelId":` + open + `,"instant":true,"minutes":45}`, http.StatusUnprocessableEntity, "validation_failed"},
	} {
		wantProblem(t, c.name, send(t, e.h, http.MethodPost, recordingsPath, "p18", c.body, nil), c.status, c.code)
	}

	// An instant recording takes the running programme and waits for its slot: 201, then 200.
	instant := e.mustOrder("p18", instantOrder(e.open))
	if instant.Kind != "instant" || instant.State != "waiting" || instant.WaitReason != "no_slot" || instant.Reason != "" ||
		instant.Programme == nil || instant.Programme.Title != recTitleRunning || !instant.End.Equal(e.next) ||
		!instant.WindowEnd.Equal(e.next.Add(5*time.Minute)) || !instant.CanEdit {
		t.Errorf("instant recording: %+v", instant)
	}
	if code, again := e.order(e.h, "p18", instantOrder(e.open)); code != http.StatusOK || again.ID != instant.ID {
		t.Errorf("the same instant order again: status %d, recording %s; want 200 %s", code, again.ID, instant.ID)
	}
	// With the start of the running programme it is the same order (section 7.5).
	if code, again := e.order(e.h, "p18", `{"channelId":`+open+`,"instant":true,"programmeStart":"`+e.running.Format(time.RFC3339)+`"}`); code != http.StatusOK || again.ID != instant.ID {
		t.Errorf("the instant order of the running programme: status %d, recording %s; want 200 %s", code, again.ID, instant.ID)
	}
	// The same start in another zone and with a fraction under a millisecond.
	zoned := e.running.In(time.FixedZone("", 3600)).Add(500 * time.Microsecond).Format(time.RFC3339Nano)
	if code, again := e.order(e.h, "p18", `{"channelId":`+open+`,"instant":true,"programmeStart":"`+zoned+`"}`); code != http.StatusOK || again.ID != instant.ID {
		t.Errorf("the instant order of the running programme at %s: status %d, recording %s; want 200 %s", zoned, code, again.ID, instant.ID)
	}

	// The lists: by the start of the window, counted, in pages.
	if l := e.list("p18", "upcoming"); l.Total != 2 || len(l.Items) != 2 || l.Items[0].ID != instant.ID || l.Items[1].ID != single.ID || l.NextCursor != "" {
		t.Errorf("upcoming: %+v", l)
	}
	first := e.list("p18", "upcoming&limit=1")
	if first.Total != 2 || len(first.Items) != 1 || first.Items[0].ID != instant.ID || first.NextCursor == "" {
		t.Fatalf("first page: %+v", first)
	}
	if second := e.list("p18", "upcoming&limit=1&cursor="+url.QueryEscape(first.NextCursor)); second.Total != 2 || len(second.Items) != 1 ||
		second.Items[0].ID != single.ID || second.NextCursor != "" {
		t.Errorf("second page: %+v", second)
	}
	for _, view := range []string{"running", "library"} {
		if l := e.list("p18", view); l.Total != 0 || len(l.Items) != 0 {
			t.Errorf("%s: %+v", view, l)
		}
	}
	wantProblem(t, "unknown view", send(t, e.h, http.MethodGet, recordingsPath+"?view=all", "p18", "", nil),
		http.StatusUnprocessableEntity, "validation_failed")
	wantProblem(t, "cursor of another view", send(t, e.h, http.MethodGet, recordingsPath+"?view=library&cursor="+url.QueryEscape(first.NextCursor), "p18", "", nil),
		http.StatusUnprocessableEntity, "validation_failed")
	if rec := send(t, e.h, http.MethodGet, recordingsPath, "p18", "", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("list without a view: status %d, want 400", rec.Code)
	}

	// The details, and 404 for what does not exist.
	rec := send(t, e.h, http.MethodGet, recordingsPath+"/"+single.ID, "p18", "", nil)
	var got recordingJSON
	if decodeJSON(t, rec.Body.Bytes(), &got); rec.Code != http.StatusOK || got.ID != single.ID || got.State != "planned" || !got.CanEdit {
		t.Errorf("details: status %d, %+v", rec.Code, got)
	}
	for _, path := range []string{"/01KD0000000000000000000009", "/nothing", "/01KD0000000000000000000009/stop"} {
		method := http.MethodGet
		if strings.HasSuffix(path, "/stop") {
			method = http.MethodPost
		}
		wantProblem(t, path, send(t, e.h, method, recordingsPath+path, "p18", "", nil), http.StatusNotFound, "not_found")
	}

	// «Wird aufgenommen» in the guide and in the channel list.
	guide, now, next := e.marks("", "p18")
	if want := map[time.Time]string{e.running: instant.ID + " waiting", e.next: single.ID + " planned"}; len(guide[e.open]) != 2 ||
		guide[e.open][e.running] != want[e.running] || guide[e.open][e.next] != want[e.next] {
		t.Errorf("marks of the guide: %v, want %v", guide[e.open], want)
	}
	if now[e.open] != instant.ID+" waiting" || next[e.open] != single.ID+" planned" {
		t.Errorf("marks of the channel list: now %q, next %q", now[e.open], next[e.open])
	}

	// The storage of the account.
	if st := storage("p18"); st.State != "ok" || st.UsedBytes != 0 || st.QuotaBytes != 50<<30 || st.AvailableBytes != 50<<30 || st.Level != "ok" {
		t.Errorf("storage: %+v", st)
	}

	// The administration: channel, time, state and account, never a title; only for administrators.
	const activity = BasePath + "/admin/live/recordings/activity"
	rec = send(t, e.h, http.MethodGet, activity, "p18", "", nil)
	type entry struct {
		ChannelName, Email, State, Reason, WaitReason string
		AccountID                                     int64 `json:"accountId"`
		Start, End                                    time.Time
		NotRunHere                                    bool
	}
	var act struct{ Active, Planned, Problems []entry }
	if decodeJSON(t, rec.Body.Bytes(), &act); rec.Code != http.StatusOK || len(act.Active) != 1 || len(act.Planned) != 1 ||
		act.Problems == nil || len(act.Problems) != 0 {
		t.Fatalf("activity: status %d (%s)", rec.Code, rec.Body.String())
	}
	if a := act.Active[0]; a.ChannelName != "Eins" || a.Email != e.pf.f.Account.Email || a.AccountID != e.pf.f.Account.ID ||
		a.State != "waiting" || a.WaitReason != "no_slot" || a.Reason != "" || !a.End.Equal(e.next) || a.NotRunHere {
		t.Errorf("active entry: %+v", a)
	}
	if p := act.Planned[0]; p.ChannelName != "Eins" || p.State != "planned" || !p.Start.Equal(e.next) || !p.End.Equal(e.later) {
		t.Errorf("planned entry: %+v", p)
	}
	for _, title := range []string{recTitleRunning, recTitleNext, "title", "programme"} {
		if strings.Contains(rec.Body.String(), title) {
			t.Errorf("the activity names %q: %s", title, rec.Body.String())
		}
	}
	for _, token := range []string{"px", "p12", "pg", "none"} {
		if rec := send(t, e.h, http.MethodGet, activity, token, "", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s reads the activity: status %d, want 403", token, rec.Code)
		}
	}

	// A waiting recording is cancelled and gone; a second stop finds nothing.
	stop := func(h http.Handler, token, id string) *httptest.ResponseRecorder {
		return send(t, h, http.MethodPost, recordingsPath+"/"+id+"/stop", token, "", nil)
	}
	if rec := stop(e.h, "p18", instant.ID); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("stop: status %d (%s), want 204", rec.Code, rec.Body.String())
	}
	wantProblem(t, "details after the stop", send(t, e.h, http.MethodGet, recordingsPath+"/"+instant.ID, "p18", "", nil), http.StatusNotFound, "not_found")
	wantProblem(t, "second stop", stop(e.h, "p18", instant.ID), http.StatusNotFound, "not_found")
	if _, now, _ := e.marks("", "p18"); now[e.open] != "" {
		t.Errorf("the mark of a cancelled recording stays: %q", now[e.open])
	}

	// The sandbox on the store of production (section 17.2): no instant recording into the folder,
	// and a recording of production is shown as not run here and is not changed.
	wantProblem(t, "instant order in the sandbox", send(t, e.sandbox, http.MethodPost, recordingsPath, "p18", instantOrder(e.open), nil),
		http.StatusConflict, "sandbox")
	rec = send(t, e.sandbox, http.MethodGet, recordingsPath+"/"+single.ID, "p18", "", nil)
	if decodeJSON(t, rec.Body.Bytes(), &got); rec.Code != http.StatusOK || !got.NotRunHere {
		t.Errorf("a recording of production in the sandbox: status %d, %+v", rec.Code, got)
	}
	wantProblem(t, "stop in the sandbox", stop(e.sandbox, "p18", single.ID), http.StatusConflict, "sandbox")
	if l := e.list("p18", "upcoming"); l.Total != 1 || l.Items[0].ID != single.ID || l.Items[0].NotRunHere {
		t.Errorf("after the refused stop: %+v", l)
	}

	// The recording has run (what package 4b does): it is in the library and uses the quota.
	const used = 3 << 30
	e.exec(`UPDATE recordings SET state = 'completed', bytes = ?, started_at = air_start, ended_at = window_end, whole_programme = 1,
		store_id = (SELECT value FROM settings WHERE key = 'recording.store') WHERE public_id = ?`, used, single.ID)
	if l := e.list("p18", "library"); l.Total != 1 || len(l.Items) != 1 || l.Items[0].ID != single.ID || l.Items[0].State != "completed" ||
		l.Items[0].SizeBytes != used {
		t.Errorf("library: %+v", l)
	}
	if l := e.list("p18", "upcoming"); l.Total != 0 {
		t.Errorf("upcoming after the end: %+v", l)
	}
	if st := storage("p18"); st.UsedBytes != used || st.AvailableBytes != 47<<30 || st.Level != "ok" {
		t.Errorf("storage with a recording: %+v", st)
	}
	// A recording that has ended is left as it is.
	if rec := stop(e.h, "p18", single.ID); rec.Code != http.StatusNoContent {
		t.Errorf("stop of an ended recording: status %d, want 204", rec.Code)
	}
	if l := e.list("p18", "library"); l.Total != 1 || l.Items[0].State != "completed" {
		t.Errorf("library after the stop: %+v", l)
	}

	// The usage in the operations of package 2.
	rec = send(t, e.h, http.MethodGet, BasePath+"/admin/live/recordings/accounts", "p18", "", nil)
	var accounts []struct {
		AccountID  int64 `json:"accountId"`
		UsedBytes  *int64
		Recordings *int
	}
	decodeJSON(t, rec.Body.Bytes(), &accounts)
	seen := 0
	for _, a := range accounts {
		if a.UsedBytes == nil || a.Recordings == nil {
			t.Fatalf("an account without its usage: %s", rec.Body.String())
		}
		switch a.AccountID {
		case e.pf.f.Account.ID:
			seen++
			if *a.UsedBytes != used || *a.Recordings != 1 {
				t.Errorf("usage of the owner: %d bytes, %d recordings", *a.UsedBytes, *a.Recordings)
			}
		case e.pf.f.Guest.ID:
			seen++
			if *a.UsedBytes != 0 || *a.Recordings != 0 {
				t.Errorf("usage of the guest: %d bytes, %d recordings", *a.UsedBytes, *a.Recordings)
			}
		}
	}
	if rec.Code != http.StatusOK || seen != 2 {
		t.Errorf("accounts: status %d (%s)", rec.Code, rec.Body.String())
	}
	const settings = BasePath + "/admin/live/recordings/settings"
	rec = send(t, e.h, http.MethodGet, settings, "p18", "", nil)
	var st struct{ UsedBytes *int64 }
	if decodeJSON(t, rec.Body.Bytes(), &st); rec.Code != http.StatusOK || st.UsedBytes == nil || *st.UsedBytes != used {
		t.Errorf("settings: status %d (%s)", rec.Code, rec.Body.String())
	}
	// While recordings were written into the store an empty folder is refused (section 6.7).
	rec = send(t, e.h, http.MethodPut, settings, "p18", `{"folder":{"rootId":"c0","rel":"tv2"}}`, nil)
	var problem struct {
		Code            string
		RecordingChecks []string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil || rec.Code != http.StatusConflict ||
		problem.Code != "recording_folder_invalid" || !slices.Equal(problem.RecordingChecks, []string{"empty_or_marked"}) {
		t.Errorf("an empty folder beside recordings: %d %s", rec.Code, rec.Body.String())
	}

	// The quota is reached: no further instant recording, and again one with room.
	quota := BasePath + "/admin/live/recordings/accounts/" + jsonID(e.pf.f.Account.ID) + "/quota"
	if rec := send(t, e.h, http.MethodPut, quota, "p18", `{"quotaGb":3}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("set quota: status %d (%s)", rec.Code, rec.Body.String())
	}
	if st := storage("p18"); st.Level != "reached" || st.AvailableBytes != 0 || st.QuotaBytes != used {
		t.Errorf("storage at the quota: %+v", st)
	}
	wantProblem(t, "instant order at the quota", send(t, e.h, http.MethodPost, recordingsPath, "p18", instantOrder(e.open), nil),
		http.StatusConflict, "recording_quota_reached")
	if rec := send(t, e.h, http.MethodPut, quota, "p18", `{"quotaGb":null}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("reset quota: status %d (%s)", rec.Code, rec.Body.String())
	}
	if again := e.mustOrder("p18", instantOrder(e.open)); again.ID == instant.ID || again.State != "waiting" {
		t.Errorf("instant order with room: %+v", again)
	}
}

// TestRecordingViewerRights is the rights of section 9 through the contract. Without the TV right
// of account and profile every operation answers 404. A second profile sees the recordings of its
// account and changes only its own (403 recording_not_yours), the primary profile changes all. A
// profile with an age limit gets 202 for its order and sees neither the recording nor its mark,
// in no list, no count and no detail, until the rating is within its limit. Another account gets
// 404 for everything. A recording of a source «Nur im Heimnetz» is hidden from a device away from
// home. Not visible is 404, never 403.
func TestRecordingViewerRights(t *testing.T) {
	t.Parallel()
	e := newRecordingEnv(t)
	e.setFolder()
	get := func(remote, token, id string) *httptest.ResponseRecorder {
		return e.from(remote, http.MethodGet, recordingsPath+"/"+id, token, "")
	}
	stop := func(remote, token, id string) *httptest.ResponseRecorder {
		return e.from(remote, http.MethodPost, recordingsPath+"/"+id+"/stop", token, "")
	}
	details := func(token, id string) recordingJSON {
		t.Helper()
		rec := get("", token, id)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s reads %s: status %d (%s)", token, id, rec.Code, rec.Body.String())
		}
		var out recordingJSON
		decodeJSON(t, rec.Body.Bytes(), &out)
		return out
	}
	hidden := func(what, remote, token, id string) {
		t.Helper()
		wantProblem(t, what+": details", get(remote, token, id), http.StatusNotFound, "not_found")
		wantProblem(t, what+": stop", stop(remote, token, id), http.StatusNotFound, "not_found")
	}

	// The profiles of one account.
	second := e.mustOrder("px", singleOrder(e.open, e.next))
	primary := e.mustOrder("p18", singleOrder(e.open, e.later))
	if code, again := e.order(e.h, "p18", singleOrder(e.open, e.next)); code != http.StatusOK || again.ID != second.ID || !again.CanEdit {
		t.Errorf("the primary profile orders what the second ordered: status %d, %+v", code, again)
	}
	if l := e.list("px", "upcoming"); l.Total != 2 || len(l.Items) != 2 {
		t.Errorf("the second profile lists: %+v", l)
	}
	if d := details("px", primary.ID); d.CanEdit {
		t.Error("the second profile may edit the recording of the primary profile")
	}
	if d := details("px", second.ID); !d.CanEdit {
		t.Error("the second profile may not edit its own recording")
	}
	wantProblem(t, "the second profile stops a recording of the primary", stop("", "px", primary.ID), http.StatusForbidden, "recording_not_yours")
	if d := details("p18", primary.ID); d.State != "planned" {
		t.Errorf("after the refused stop: %+v", d)
	}
	if rec := stop("", "p18", second.ID); rec.Code != http.StatusNoContent {
		t.Errorf("the primary profile stops a recording of the second: status %d (%s), want 204", rec.Code, rec.Body.String())
	}

	// Without the TV right: the profile P16 has none of its own, and the guest's PG18 none while its
	// account has none.
	withoutRight := func(token string) {
		t.Helper()
		for _, c := range []struct{ method, path, body string }{
			{http.MethodGet, "?view=upcoming", ""}, {http.MethodGet, "/storage", ""}, {http.MethodPost, "", singleOrder(e.open, e.next)},
			{http.MethodPost, "", instantOrder(e.open)}, {http.MethodGet, "/" + primary.ID, ""}, {http.MethodPost, "/" + primary.ID + "/stop", ""},
		} {
			wantProblem(t, token+" "+c.method+" "+c.path, send(t, e.h, c.method, recordingsPath+c.path, token, c.body, nil),
				http.StatusNotFound, "not_found")
		}
	}
	withoutRight("p16")
	e.exec(`UPDATE accounts SET live_tv = 0 WHERE id = ?`, e.pf.f.Guest.ID)
	withoutRight("pg18")
	e.exec(`UPDATE accounts SET live_tv = 1 WHERE id = ?`, e.pf.f.Guest.ID)

	// A profile with an age limit: its order stands (202), new or not, and it sees nothing of it.
	if code, _ := e.order(e.h, "p12", singleOrder(e.open, e.later)); code != http.StatusAccepted {
		t.Errorf("the limited profile orders what exists: status %d, want 202", code)
	}
	if code, _ := e.order(e.h, "p12", singleOrder(e.open, e.next)); code != http.StatusAccepted {
		t.Errorf("the limited profile orders a programme: status %d, want 202", code)
	}
	all := e.list("p18", "upcoming")
	if all.Total != 2 || len(all.Items) != 2 || all.Items[0].ID == second.ID || all.Items[1].ID != primary.ID {
		t.Fatalf("the primary profile lists: %+v", all)
	}
	limited := all.Items[0].ID // ordered by the limited profile
	if l := e.list("p12", "upcoming"); l.Total != 0 || len(l.Items) != 0 {
		t.Errorf("the limited profile lists: %+v", l)
	}
	hidden("the limited profile, its own order", "", "p12", limited)
	hidden("the limited profile, another order", "", "p12", primary.ID)
	if guide, now, next := e.marks("", "p12"); len(guide[e.open]) != 0 || len(now) != 0 || len(next) != 0 {
		t.Errorf("the limited profile gets marks: %v %v %v", guide, now, next)
	}
	if guide, _, next := e.marks("", "p18"); guide[e.open][e.next] != limited+" planned" || guide[e.open][e.later] != primary.ID+" planned" ||
		next[e.open] != limited+" planned" {
		t.Errorf("the primary profile gets the marks %v, next %v", guide[e.open], next)
	}
	if rec := send(t, e.h, http.MethodGet, recordingsPath+"/storage", "p12", "", nil); rec.Code != http.StatusOK {
		t.Errorf("the limited profile reads the storage: status %d, want 200", rec.Code)
	}
	// With a rating within its limit the profile sees the recording, its count and its mark.
	e.exec(`UPDATE recordings SET age_rating = 12 WHERE public_id = ?`, limited)
	if l := e.list("p12", "upcoming"); l.Total != 1 || len(l.Items) != 1 || l.Items[0].ID != limited || !l.Items[0].CanEdit {
		t.Errorf("the limited profile lists a rated recording: %+v", l)
	}
	if d := details("p12", limited); d.Programme == nil || d.Programme.Title != recTitleNext {
		t.Errorf("the limited profile reads a rated recording: %+v", d)
	}
	if guide, _, next := e.marks("", "p12"); len(guide[e.open]) != 1 || guide[e.open][e.next] != limited+" planned" || next[e.open] != limited+" planned" {
		t.Errorf("the limited profile gets the marks %v, next %v", guide[e.open], next)
	}
	if code, again := e.order(e.h, "p12", singleOrder(e.open, e.next)); code != http.StatusOK || again.ID != limited {
		t.Errorf("the limited profile orders a rated recording again: status %d, %+v", code, again)
	}
	e.exec(`UPDATE recordings SET age_rating = 16 WHERE public_id = ?`, limited)
	hidden("the limited profile, rated above its limit", "", "p12", limited)
	if l := e.list("p12", "upcoming"); l.Total != 0 {
		t.Errorf("the limited profile lists a recording above its limit: %+v", l)
	}

	// Another account: nothing of this one, whatever its rating; its own order stays its own.
	e.exec(`UPDATE recordings SET age_rating = 0 WHERE public_id = ?`, primary.ID)
	hidden("another account", "", "pg", primary.ID)
	if l := e.list("pg", "upcoming"); l.Total != 0 || len(l.Items) != 0 {
		t.Errorf("another account lists: %+v", l)
	}
	if guide, now, next := e.marks("", "pg"); len(guide[e.open]) != 0 || len(now) != 0 || len(next) != 0 {
		t.Errorf("another account gets marks: %v %v %v", guide, now, next)
	}
	// The guest account is limited to 12 and no rating is known: its order stands unseen.
	if code, _ := e.order(e.h, "pg", singleOrder(e.open, e.later)); code != http.StatusAccepted {
		t.Errorf("the guest orders: status %d, want 202", code)
	}
	if l := e.list("p18", "upcoming"); l.Total != 2 {
		t.Errorf("the order of another account is counted: %+v", l)
	}
	var orders int
	if err := e.pf.f.DB.Read.QueryRow(`SELECT count(*) FROM recordings WHERE account_id = ?`, e.pf.f.Guest.ID).Scan(&orders); err != nil || orders != 1 {
		t.Errorf("%d recordings of the guest account, want 1 (%v)", orders, err)
	}

	// «Nur im Heimnetz»: ordered at home, hidden away from home.
	if rec := e.from("", http.MethodPost, recordingsPath, "p18", singleOrder(e.homeOnly, e.homeNext)); rec.Code != http.StatusNotFound {
		t.Errorf("order of a home channel from outside: status %d, want 404", rec.Code)
	}
	rec := e.from(recHome, http.MethodPost, recordingsPath, "p18", singleOrder(e.homeOnly, e.homeNext))
	var atHome recordingJSON
	if decodeJSON(t, rec.Body.Bytes(), &atHome); rec.Code != http.StatusCreated || atHome.ChannelName != "Heim" {
		t.Fatalf("order of a home channel at home: status %d (%s)", rec.Code, rec.Body.String())
	}
	hidden("away from home", "", "p18", atHome.ID)
	if rec := get(recHome, "p18", atHome.ID); rec.Code != http.StatusOK {
		t.Errorf("details at home: status %d, want 200", rec.Code)
	}
	listFrom := func(remote string) recordingListJSON {
		t.Helper()
		rec := e.from(remote, http.MethodGet, recordingsPath+"?view=upcoming", "p18", "")
		var out recordingListJSON
		decodeJSON(t, rec.Body.Bytes(), &out)
		return out
	}
	ids := func(l recordingListJSON) (out []string) {
		for _, r := range l.Items {
			out = append(out, r.ID)
		}
		return out
	}
	if l := listFrom(""); l.Total != 2 || slices.Contains(ids(l), atHome.ID) {
		t.Errorf("list away from home: %+v", l)
	}
	if l := listFrom(recHome); l.Total != 3 || !slices.Contains(ids(l), atHome.ID) {
		t.Errorf("list at home: %+v", l)
	}
	if guide, _, _ := e.marks(recHome, "p18"); guide[e.homeOnly][e.homeNext] != atHome.ID+" planned" {
		t.Errorf("marks at home: %v", guide[e.homeOnly])
	}
	if guide, _, _ := e.marks("", "p18"); guide[e.homeOnly] != nil {
		t.Errorf("the guide away from home has the home channel: %v", guide[e.homeOnly])
	}
	if rec := stop(recHome, "p18", atHome.ID); rec.Code != http.StatusNoContent {
		t.Errorf("stop at home: status %d, want 204", rec.Code)
	}
}
