package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// answers is the probe seam of these tests: the content an address answers with (MPEG-TS when
// absent), and how often it was fetched.
type answers struct {
	mu      sync.Mutex
	by      map[string]string
	fetches int
}

func (a *answers) set(address, content string) {
	a.mu.Lock()
	a.by[address] = content
	a.mu.Unlock()
}

func (a *answers) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fetches
}

func (e *env) answer() *answers {
	a := &answers{by: map[string]string{}}
	e.s.probeOpen = func(address string) opener {
		return func(ctx context.Context) (io.ReadCloser, error) {
			a.mu.Lock()
			a.fetches++
			content, ok := a.by[address]
			a.mu.Unlock()
			if !ok {
				return tsAnswer(ctx)
			}
			return io.NopCloser(strings.NewReader(content)), nil
		}
	}
	return a
}

const listAddress = "http://iptvuser:pw-FAKE@198.51.100.9/liste.m3u?token=tok-FAKE"

// tvList is a list of five channels in two groups: one with DRM, one without number.
const tvList = "#EXTM3U url-tvg=\"http://198.51.100.9/epg.xml\"\n" +
	"#EXTINF:-1 tvg-id=\"alpen1.example\" tvg-chno=\"1\" group-title=\"Schweiz\",Alpen 1\nhttp://198.51.100.9/live/u/pw-FAKE/1.ts\n" +
	"#EXTINF:-1 tvg-id=\"alpen2.example\" tvg-chno=\"2\" group-title=\"Schweiz\",Alpen zwei\nhttp://198.51.100.9/live/u/pw-FAKE/2.ts\n" +
	"#EXTINF:-1 tvg-id=\"xkt.example\" tvg-chno=\"20\" group-title=\"Deutschland\",XKT\nhttp://198.51.100.9/live/u/pw-FAKE/20.ts\n" +
	"#EXTINF:-1 group-title=\"Deutschland\",Atelier\nhttp://198.51.100.9/live/u/pw-FAKE/21.ts\n" +
	"#EXTINF:-1 tvg-id=\"pay.tv\" drm-type=\"widevine\" group-title=\"Schweiz\",Pay\nhttp://198.51.100.9/live/u/pw-FAKE/99.ts\n"

// groupNames lists the groups of the administration as name:channels.
func groupNames(t *testing.T, e *env) string {
	t.Helper()
	groups, err := e.s.ListGroups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, g := range groups {
		out = append(out, g.Name+":"+strconv.Itoa(g.ChannelCount))
	}
	return strings.Join(out, ",")
}

func names(list []model.LiveChannel) []string {
	var out []string
	for _, c := range list {
		out = append(out, c.Name)
	}
	return out
}

// createListWithout creates a list with «Auswählen …» and then, through the channel list, chooses
// every group of the source but the titles named («Übernehmen» with the suggested targets), as
// disabledGroups at creation did before package 14.4.
func (e *env) createListWithout(name, address string, without ...string) model.LiveSource {
	e.t.Helper()
	ctx := e.t.Context()
	src := e.createList(name, address, model.LiveSourceInput{Choose: true})
	page, err := e.s.ListSourceGroups(ctx, src.ID, model.LiveListGroupQuery{})
	if err != nil {
		e.t.Fatalf("groups of the list: %v", err)
	}
	var steps []model.LiveListStep
	for _, g := range page.Groups {
		if !slices.Contains(without, g.Title) {
			steps = append(steps, model.LiveListStep{Kind: model.LiveStepGroupMode, GroupID: g.ID, Mode: model.LiveGroupModeAll})
		}
	}
	if _, err := e.s.ApplySourceList(ctx, src.ID, model.LiveListApply{Steps: steps, ListVersion: page.ListVersion}); err != nil {
		e.t.Fatalf("choose the groups: %v", err)
	}
	all, err := e.s.ListSources(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range all {
		if s.ID == src.ID {
			return s
		}
	}
	e.t.Fatalf("source %d gone", src.ID)
	return model.LiveSource{}
}

func (e *env) createList(name, address string, in model.LiveSourceInput) model.LiveSource {
	e.t.Helper()
	in.Name, in.Address = &name, &address
	src, err := e.s.CreateSource(e.t.Context(), in)
	if err != nil {
		e.t.Fatalf("create list: %v", err)
	}
	return src
}

// TestListTakeAllNumbersFromList: «Alles übernehmen» at creation numbers the channels by tvg-chno of
// the list, the others behind the last number in the order of the list.
func TestListTakeAllNumbersFromList(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if src.ChannelCount != 5 {
		t.Fatalf("source %+v", src)
	}
	if got := e.text(`SELECT group_concat(name || '=' || number, ',') FROM (SELECT * FROM live_channels ORDER BY id)`); got != "Alpen 1=1,Alpen zwei=2,XKT=20,Atelier=21,Pay=22" {
		t.Fatalf("numbers %s", got)
	}
}

// TestListFromAddress is K31-F-02: an address that answers with a list becomes a list source with
// its channels: numbers from the list, else behind the last one; groups; a disabled group is not
// chosen and its entries stay in the channel list only (20.3.4); an entry with DRM comes in off and
// unplayable (B.14); the viewers' list is ordered by number.
func TestListFromAddress(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createListWithout("Anbieter", listAddress, "Deutschland")
	single := e.addSource("Einzeln", testAddress(1))
	if src.Kind != model.LiveSourceList || src.ChannelCount != 3 || src.ChannelID != 0 || src.LastSync == nil ||
		src.LastSync.Result != model.LiveSyncOK || src.Offer == nil || src.Offer.ChosenGroups != 1 || src.Origin != "http://198.51.100.9" {
		t.Fatalf("source %+v", src)
	}
	list, err := e.channels(t.Context(), nil, viewerSession(1, 1, 10))
	if err != nil {
		t.Fatal(err)
	}
	if got := names(list); strings.Join(got, ",") != "Alpen 1,Alpen zwei,Einzeln" {
		t.Fatalf("channels %q", got)
	}
	// The groups are chosen through the channel list (package 14.4): «Übernehmen» numbers Alpen 1 and
	// Alpen zwei from the list and Pay behind them (3), so the single channel comes after it (4).
	if list[2].ID != single.ChannelID || list[2].Number != 4 || list[0].Number != 1 || len(list[0].GroupIDs) != 1 || len(list[2].GroupIDs) != 0 {
		t.Fatalf("numbers %+v", list)
	}
	// A group per chosen group of the list; «Deutschland» is not chosen and makes none.
	if got := groupNames(t, e); got != "Schweiz:3" {
		t.Fatalf("groups %s", got)
	}
	if shown, _ := e.s.ListChannels(t.Context(), nil, viewerSession(1, 1, 10)); len(shown.Groups) != 1 || shown.Groups[0].Name != "Schweiz" ||
		shown.Groups[0].ID != list[0].GroupIDs[0] {
		t.Fatalf("viewers' groups %+v", shown.Groups)
	}
	var drm, atelier string
	if err := e.db.Read.QueryRow(`SELECT coalesce(unplayable, '') || enabled FROM live_channels WHERE name = 'Pay'`).Scan(&drm); err != nil || drm != "drm0" {
		t.Fatalf("drm entry: %q %v", drm, err)
	}
	if err := e.db.Read.QueryRow(`SELECT e.name || ':' || e.is_new || ':' || count(c.id) FROM live_source_entries AS e
		LEFT JOIN live_channels AS c ON c.entry_id = e.id WHERE e.name = 'Atelier'`).Scan(&atelier); err != nil || atelier != "Atelier:0:0" {
		t.Fatalf("entry of a disabled group: %q %v", atelier, err)
	}
	// Nothing of the list's secrets reaches an answer.
	sources, err := e.s.ListSources(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"pw-FAKE", "tok-FAKE", "iptvuser"} {
		for _, s := range sources {
			if strings.Contains(s.Origin+s.Name, secret) {
				t.Fatalf("%q in a source", secret)
			}
		}
	}
}

// TestProbe: the kind of an address without storing it (K31-F-01): a list with its channels and
// groups, a stream, multicast by its scheme without a fetch, RTSP and a web page with their codes,
// a local address refused before a fetch; 10 probes a minute per administrator, then 429; every
// probe logged with account and origin, never with a secret.
func TestProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs syncBuffer
		e := newEnv(t, false)
		e.s.log = slog.New(slog.NewTextHandler(&logs, nil))
		e.start()
		a := e.answer()
		a.set(listAddress, tvList)
		a.set("http://198.51.100.9/page", "<!DOCTYPE html><html></html>")
		admin := model.Session{ID: 5, Account: model.Account{ID: 7}}
		p, err := e.s.Probe(t.Context(), admin, listAddress)
		if err != nil || p.Kind != model.LiveProbeList || p.Channels == nil || *p.Channels != 5 || strings.Join(p.Groups, ",") != "Schweiz,Deutschland" {
			t.Fatalf("list: %+v %v", p, err)
		}
		if p, err := e.s.Probe(t.Context(), admin, testAddress(1)); err != nil || p.Kind != model.LiveProbeStream {
			t.Fatalf("stream: %+v %v", p, err)
		}
		fetches := a.count()
		if p, err := e.s.Probe(t.Context(), admin, "udp://@239.1.1.1:1234"); err != nil || p.Kind != model.LiveProbeMulticast || a.count() != fetches {
			t.Fatalf("multicast: %+v %v, %d fetches", p, err, a.count()-fetches)
		}
		var pe *model.LiveProbeError
		if _, err := e.s.Probe(t.Context(), admin, "rtsp://198.51.100.9/x"); !errors.As(err, &pe) || pe.Code != model.LiveProbeRTSPNotSupported {
			t.Fatalf("rtsp: %v", err)
		}
		if _, err := e.s.Probe(t.Context(), admin, "http://198.51.100.9/page"); !errors.As(err, &pe) || pe.Code != model.LiveProbeHTMLPage {
			t.Fatalf("page: %v", err)
		}
		// Since package 2: a home address is not fetched before its grant; it needs one, and a target
		// that can never be granted is refused (K31-S-02, S-08).
		if p, err := e.s.Probe(t.Context(), admin, "http://192.168.1.5/a.ts"); err != nil || p.Kind != model.LiveProbeStream ||
			p.GrantsNeeded == nil || p.GrantsNeeded.Local != 1 || a.count() != fetches+1 {
			t.Fatalf("local: %+v %v, %d fetches", p, err, a.count()-fetches)
		}
		if _, err := e.s.Probe(t.Context(), admin, "http://169.254.169.254/latest"); !errors.As(err, &pe) || pe.Code != model.LiveProbeLocalNotAllowed {
			t.Fatalf("metadata address: %v", err)
		}
		for range 3 {
			if _, err := e.s.Probe(t.Context(), admin, testAddress(2)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.s.Probe(t.Context(), admin, testAddress(2)); !errors.Is(err, model.ErrLiveTooManyRequests) {
			t.Fatalf("11th probe: %v", err)
		}
		other := model.Session{ID: 6, Account: model.Account{ID: 8}}
		if _, err := e.s.Probe(t.Context(), other, testAddress(2)); err != nil {
			t.Fatalf("another administrator: %v", err)
		}
		time.Sleep(time.Minute)
		if _, err := e.s.Probe(t.Context(), admin, testAddress(2)); err != nil {
			t.Fatalf("after a minute: %v", err)
		}
		out := logs.String()
		if !strings.Contains(out, "live probe") || !strings.Contains(out, "account_id=7") || !strings.Contains(out, "origin=http://198.51.100.9") {
			t.Fatalf("log %s", out)
		}
		for _, secret := range []string{"pw-FAKE", "tok-FAKE", "iptvuser"} {
			if strings.Contains(out, secret) {
				t.Fatalf("%q in the log", secret)
			}
		}
	})
}

// TestProbeTakesASlot (B.17): the probe of an http(s) address takes a slot of its login: busy
// while a viewer holds the one slot, and free again after.
func TestProbeTakesASlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.answer()
		admin := model.Session{ID: 5, Account: model.Account{ID: 7}}
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		f := e.fetch(viewerSession(1, 1, 10), ch)
		f.waitData(t)
		if _, err := e.s.Probe(t.Context(), admin, testAddress(2)); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("probe with the slot taken: %v", err)
		}
		f.stop(t)
		for e.s.slots.inUse() != 0 {
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := e.s.Probe(t.Context(), admin, testAddress(2)); err != nil {
			t.Fatalf("probe with the slot free: %v", err)
		}
	})
}

// TestListFile (B.19): a list from a file has no address and no sync; a new version is synced by
// the stable keys; a web page or an oversized list is refused.
func TestListFile(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	name := "Datei"
	src, err := e.s.CreateSourceFile(t.Context(), model.LiveSourceFile{Name: &name, File: strings.NewReader(tvList)})
	if err != nil || src.Kind != model.LiveSourceList || src.Origin != "" || src.ChannelCount != 5 {
		t.Fatalf("create: %+v %v", src, err)
	}
	var pe *model.LiveProbeError
	if _, err := e.s.RefreshSource(t.Context(), src.ID, false); !errors.As(err, &pe) || pe.Code != model.LiveProbeNotSyncable {
		t.Fatalf("refresh of a file: %v", err)
	}
	next := strings.Replace(tvList, "Alpen zwei", "Alpen 2", 1)
	res, err := e.s.UpdateSourceFile(t.Context(), src.ID, model.LiveSourceFile{File: strings.NewReader(next)})
	if err != nil || res.Changed != 1 || res.Added != 0 || res.Missing != 0 || res.Refused != "" {
		t.Fatalf("update: %+v %v", res, err)
	}
	if _, err := e.s.UpdateSourceFile(t.Context(), src.ID, model.LiveSourceFile{File: strings.NewReader("<html><body>x</body></html>")}); !errors.As(err, &pe) || pe.Code != model.LiveProbeHTMLPage {
		t.Fatalf("web page: %v", err)
	}
	var verr *model.ValidationError
	big := io.MultiReader(strings.NewReader("#EXTM3U\n"), bytes.NewReader(bytes.Repeat([]byte("#\n"), model.MaxLiveListBytes/2+1)))
	if _, err := e.s.UpdateSourceFile(t.Context(), src.ID, model.LiveSourceFile{File: big}); !errors.As(err, &verr) || verr.Fields[0].Code != "too_large" {
		t.Fatalf("oversized: %v", err)
	}
	single := e.addSource("Einzeln", testAddress(1))
	if _, err := e.s.UpdateSourceFile(t.Context(), single.ID, model.LiveSourceFile{File: strings.NewReader(tvList)}); !errors.As(err, &verr) || verr.Fields[0].Code != "not_a_file_source" {
		t.Fatalf("file for a stream: %v", err)
	}
	if _, err := e.s.RefreshSource(t.Context(), single.ID, false); !errors.As(err, &pe) || pe.Code != model.LiveProbeNotSyncable {
		t.Fatalf("refresh of a stream: %v", err)
	}
	if _, err := e.s.RefreshSource(t.Context(), 999, false); !isNotFound(err) {
		t.Fatalf("refresh unknown: %v", err)
	}
}

// TestRefreshKeepsOwnSettings is K31-F-03: the own name, number, group, on/off and keeping warm
// hang on the stable key and survive a sync in which the stream addresses, the order and a name
// in the source change; a channel missing in the source stays «missing» and is not watchable,
// comes back as before, and is removed after 14 days.
func TestRefreshKeepsOwnSettings(t *testing.T) {
	e := newEnv(t, false)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	e.start()
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET own_name = 'Eigen', number = 500, keep_warm = 1 WHERE name = 'Alpen 1';
		UPDATE live_channels SET enabled = 0 WHERE name = 'XKT'`); err != nil {
		t.Fatal(err)
	}
	mine, err := e.s.CreateGroup(t.Context(), "Meine")
	if err != nil {
		t.Fatal(err)
	}
	var alpen1 int64
	if err := e.db.Read.QueryRow(`SELECT id FROM live_channels WHERE source_key = 'id:alpen1.example'`).Scan(&alpen1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannel(t.Context(), alpen1, model.LiveChannelInput{GroupIDs: &[]int64{mine.ID}}); err != nil {
		t.Fatal(err)
	}
	moved := strings.NewReplacer("/1.ts", "/101.ts", "/20.ts", "/120.ts", "Alpen zwei", "Alpen 2").Replace(tvList)
	lines := strings.SplitAfter(moved, "\n")
	reordered := lines[0] + strings.Join(lines[7:9], "") + strings.Join(lines[1:7], "") + strings.Join(lines[9:], "") // Atelier first
	a.set(listAddress, reordered)
	res, err := e.s.RefreshSource(t.Context(), src.ID, false)
	if err != nil || res.Added != 0 || res.Changed != 3 || res.Missing != 0 || res.Refused != "" {
		t.Fatalf("sync: %+v %v", res, err)
	}
	type row struct {
		name, own, group string
		number           int
		enabled, warm    bool
	}
	read := func(key string) row {
		var r row
		var own, group *string
		if err := e.db.Read.QueryRow(`SELECT name, own_name, number, group_title, enabled, keep_warm FROM live_channels WHERE source_key = ?`, key).
			Scan(&r.name, &own, &r.number, &group, &r.enabled, &r.warm); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if own != nil {
			r.own = *own
		}
		if group != nil {
			r.group = *group
		}
		return r
	}
	// The group in the source stays its own value (D3); the groups are the administrator's.
	if r := read("id:alpen1.example"); r.own != "Eigen" || r.number != 500 || r.group != "Schweiz" || !r.warm || !r.enabled {
		t.Fatalf("alpen1 %+v", r)
	}
	if got := e.s.channelOf(alpen1).groups; len(got) != 1 || got[0] != mine.ID {
		t.Fatalf("alpen1 groups %v, want only «Meine»", got)
	}
	if r := read("id:xkt.example"); r.enabled || r.number != 20 {
		t.Fatalf("xkt %+v", r)
	}
	if r := read("id:alpen2.example"); r.name != "Alpen 2" {
		t.Fatalf("alpen2 %+v", r)
	}
	// XKT goes missing: not watchable, kept; it comes back as it was.
	without := strings.Replace(reordered, "#EXTINF:-1 tvg-id=\"xkt.example\" tvg-chno=\"20\" group-title=\"Deutschland\",XKT\nhttp://198.51.100.9/live/u/pw-FAKE/120.ts\n", "", 1)
	a.set(listAddress, without)
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Missing != 1 {
		t.Fatalf("missing: %+v %v", res, err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 1 WHERE source_key = 'id:xkt.example'`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, _ := e.channels(t.Context(), nil, viewerSession(1, 1, 10))
	if strings.Contains(strings.Join(names(list), ","), "XKT") {
		t.Fatal("a missing channel is watchable")
	}
	a.set(listAddress, reordered)
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Changed != 1 {
		t.Fatalf("back: %+v %v", res, err)
	}
	if r := read("id:xkt.example"); r.number != 20 || !r.enabled {
		t.Fatalf("xkt back %+v", r)
	}
	// Missing for 14 days: removed.
	a.set(listAddress, without)
	if _, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(missingKeep + time.Minute)
	e.s.pruneMissing(t.Context())
	var n int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE source_key = 'id:xkt.example'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("after 14 days: %d %v", n, err)
	}
}

// TestRefreshProtection is K31-F-04: a sync whose answer is empty, a web page, cut inside an entry
// or less than half the channels so far is refused; the old state stays and the source shows it.
// «Trotzdem übernehmen» (force) takes the short and the cut list, never a page.
func TestRefreshProtection(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	half := "#EXTM3U\n#EXTINF:-1 tvg-id=\"alpen1.example\",Alpen 1\nhttp://198.51.100.9/live/u/pw-FAKE/1.ts\n" +
		"#EXTINF:-1 tvg-id=\"alpen2.example\",Alpen zwei\nhttp://198.51.100.9/live/u/pw-FAKE/2.ts\n"
	cut := tvList + "#EXTINF:-1 tvg-id=\"neu\",Neu\n"
	for _, tc := range []struct {
		name, content, refused string
	}{
		{"empty", "#EXTM3U\n", model.LiveRefusedEmpty},
		{"web page", "<html><body>Wartung</body></html>", model.LiveRefusedNotAList},
		{"cut", cut, model.LiveRefusedTruncated},
		{"less than half", half, model.LiveRefusedShrunk},
	} {
		a.set(listAddress, tc.content)
		res, err := e.s.RefreshSource(t.Context(), src.ID, false)
		if err != nil || res.Refused != tc.refused || res.Added+res.Changed+res.Missing != 0 {
			t.Fatalf("%s: %+v %v", tc.name, res, err)
		}
		got, _ := e.s.getSource(t.Context(), src.ID)
		if got.ChannelCount != 5 || got.LastSync == nil || got.LastSync.Result != model.LiveSyncRefused {
			t.Fatalf("%s: source %+v", tc.name, got)
		}
	}
	a.set(listAddress, "<html></html>")
	if res, err := e.s.RefreshSource(t.Context(), src.ID, true); err != nil || res.Refused != model.LiveRefusedNotAList {
		t.Fatalf("forced page: %+v %v", res, err)
	}
	a.set(listAddress, half)
	if res, err := e.s.RefreshSource(t.Context(), src.ID, true); err != nil || res.Refused != "" || res.Missing != 3 {
		t.Fatalf("forced short list: %+v %v", res, err)
	}
	a.set(listAddress, tvList)
	// The three missing come back; Alpen 1 and Alpen zwei get their group in the source again (the short
	// list named none; the sync writes it, D3).
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Changed != 5 || res.Added != 0 {
		t.Fatalf("whole list again: %+v %v", res, err)
	}
}

// TestSyncGroups is D4 and D5 of package 10 with the rule of package 14.2 (plan 20.3.4): only a
// new channel gets a group, the target of its group in the source, also after renaming it, at the
// end of the group; a deleted target comes back at the end for a new channel; a new group of the
// source stays in the channel list, not chosen and «neu»; a channel the provider moves to another
// group keeps its groups and stays in the offer.
func TestSyncGroups(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	ctx := t.Context()
	a := e.answer()
	a.set(listAddress, tvList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	groups, err := e.s.ListGroups(ctx)
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups %+v %v", groups, err)
	}
	swiss, german := groups[0], groups[1]
	if _, err := e.s.UpdateGroup(ctx, swiss.ID, ptr("CH"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.CreateGroup(ctx, "Kino"); err != nil { // the name of a group of the source to come
		t.Fatal(err)
	}
	if err := e.s.DeleteGroup(ctx, german.ID); err != nil {
		t.Fatal(err)
	}
	// Package 12 (D2): the administrator puts the last channel of CH first; a new one comes last.
	before := groupOrder(t, e, swiss.ID)
	last := before[len(before)-1]
	if err := e.s.PlaceGroupChannels(ctx, swiss.ID, model.LiveGroupPlace{ChannelIDs: []int64{last}, Before: before[0], From: swiss.ID}); err != nil {
		t.Fatal(err)
	}
	entry := func(id, group, name string) string {
		return "#EXTINF:-1 tvg-id=\"" + id + "\" group-title=\"" + group + "\"," + name + "\nhttp://198.51.100.9/live/u/pw-FAKE/" + id + ".ts\n"
	}
	// Alpen zwei moves to «Sport» in the source; four new entries, two of them in chosen groups.
	next := strings.Replace(tvList, "group-title=\"Schweiz\",Alpen zwei", "group-title=\"Sport\",Alpen zwei", 1) +
		entry("tlx", "Schweiz", "TLX") + entry("sport1", "Sport", "Sport 1") + entry("kino1", "Kino", "Kino 1") + entry("3tal", "Deutschland", "3tal")
	a.set(listAddress, next)
	if res, err := e.s.RefreshSource(ctx, src.ID, false); err != nil || res.Added != 4 || res.Changed != 1 || res.Offered != 2 {
		t.Fatalf("sync: %+v %v", res, err)
	}
	// CH: Alpen 1, Alpen zwei (kept), Pay, TLX (new, renamed group); Kino stays without channel; the
	// deleted «Deutschland» is made again at the end for 3tal; «Sport» and «Kino» of the source
	// make no group.
	if got := groupNames(t, e); got != "CH:4,Kino:0,Deutschland:1" {
		t.Fatalf("groups %s", got)
	}
	var tlx int64
	if err := e.db.Read.QueryRow(`SELECT id FROM live_channels WHERE source_key = 'id:tlx'`).Scan(&tlx); err != nil {
		t.Fatal(err)
	}
	if want := append(append([]int64{last}, before[:len(before)-1]...), tlx); !slices.Equal(groupOrder(t, e, swiss.ID), want) {
		t.Fatalf("order of CH %v, want %v (TLX last)", groupOrder(t, e, swiss.ID), want)
	}
	var title string
	if err := e.db.Read.QueryRow(`SELECT group_title FROM live_channels WHERE source_key = 'id:alpen2.example'`).Scan(&title); err != nil || title != "Sport" {
		t.Fatalf("group in the source of Alpen zwei %q %v", title, err)
	}
	var sourceGroups string
	if err := e.db.Read.QueryRow(`SELECT group_concat(title || '=' || chosen || is_new, ' ') FROM (SELECT * FROM live_source_groups ORDER BY id)`).Scan(&sourceGroups); err != nil ||
		sourceGroups != "Schweiz=10 Deutschland=10 Sport=01 Kino=01" {
		t.Fatalf("groups of the source %q %v", sourceGroups, err)
	}
	// A second sync of the same list changes no group.
	if res, err := e.s.RefreshSource(ctx, src.ID, false); err != nil || res.Added+res.Changed != 0 {
		t.Fatalf("second sync: %+v %v", res, err)
	}
	if got := groupNames(t, e); got != "CH:4,Kino:0,Deutschland:1" {
		t.Fatalf("groups after the second sync %s", got)
	}
}

// TestSyncNumbersPastTheLast: a channel at 99999 does not stop later syncs; a new channel without
// a number of its own takes the lowest free number from 1 once none is left above the last.
func TestSyncNumbersPastTheLast(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	list := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-chno=\"1\",Eins\nhttp://198.51.100.9/live/1.ts\n" +
		"#EXTINF:-1 tvg-chno=\"99999\",Letzter\nhttp://198.51.100.9/live/99999.ts\n"
	a.set(listAddress, list)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	if src.ChannelCount != 2 {
		t.Fatalf("source %+v", src)
	}
	list += "#EXTINF:-1,Neu A\nhttp://198.51.100.9/live/a.ts\n" + "#EXTINF:-1,Neu B\nhttp://198.51.100.9/live/b.ts\n"
	a.set(listAddress, list)
	res, err := e.s.RefreshSource(t.Context(), src.ID, false)
	if err != nil || res.Added != 2 {
		t.Fatalf("sync: %+v %v", res, err)
	}
	for name, want := range map[string]int{"Neu A": 2, "Neu B": 3} {
		var n int
		if err := e.db.Read.QueryRow(`SELECT number FROM live_channels WHERE name = ?`, name).Scan(&n); err != nil || n != want {
			t.Errorf("%s: number %d, want %d (%v)", name, n, want, err)
		}
	}
}

// TestSyncMarksManyMissing: a sync that loses more entries than SQLite takes variables in one
// statement (32766) marks them all missing, and their channels in the offer.
func TestSyncMarksManyMissing(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	list := "#EXTM3U\n#EXTINF:-1 tvg-chno=\"1\",Eins\nhttp://198.51.100.9/live/1.ts\n"
	a.set(listAddress, list)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{})
	enc, err := e.s.keys.Encrypt("http://198.51.100.9/live/x.ts")
	if err != nil {
		t.Fatal(err)
	}
	const many = 33000
	// Entries of the channel list, every other one with its channel in the offer.
	if _, err := e.db.Write.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, stream_url_enc, created_at)
		SELECT ?, 'alt' || i, (SELECT id FROM live_source_groups WHERE source_id = ?), 'Alt ' || i, ?, 1 FROM n`, many, src.ID, src.ID, enc); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Write.Exec(`INSERT INTO live_channels (source_id, source_key, entry_id, name, stream_url_enc, enabled, created_at)
		SELECT source_id, source_key, id, name, stream_url_enc, 1, 1 FROM live_source_entries WHERE source_key LIKE 'alt%' AND id % 2 = 0`); err != nil {
		t.Fatal(err)
	}
	res, err := e.s.RefreshSource(t.Context(), src.ID, true)
	if err != nil || res.Missing != many {
		t.Fatalf("sync: %+v %v", res, err)
	}
	var n, channels int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_source_entries WHERE missing_since IS NOT NULL`).Scan(&n); err != nil || n != many {
		t.Fatalf("missing entries %d, want %d (%v)", n, many, err)
	}
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE missing_since IS NOT NULL`).Scan(&channels); err != nil || channels != many/2 {
		t.Fatalf("missing channels %d, want %d (%v)", channels, many/2, err)
	}
}
