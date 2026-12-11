package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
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
	"#EXTINF:-1 tvg-id=\"srf1.ch\" tvg-chno=\"1\" group-title=\"Schweiz\",SRF 1\nhttp://198.51.100.9/live/u/pw-FAKE/1.ts\n" +
	"#EXTINF:-1 tvg-id=\"srf2.ch\" tvg-chno=\"2\" group-title=\"Schweiz\",SRF zwei\nhttp://198.51.100.9/live/u/pw-FAKE/2.ts\n" +
	"#EXTINF:-1 tvg-id=\"zdf.de\" tvg-chno=\"20\" group-title=\"Deutschland\",ZDF\nhttp://198.51.100.9/live/u/pw-FAKE/20.ts\n" +
	"#EXTINF:-1 group-title=\"Deutschland\",Arte\nhttp://198.51.100.9/live/u/pw-FAKE/21.ts\n" +
	"#EXTINF:-1 tvg-id=\"pay.tv\" drm-type=\"widevine\" group-title=\"Schweiz\",Pay\nhttp://198.51.100.9/live/u/pw-FAKE/99.ts\n"

func names(list []model.LiveChannel) []string {
	var out []string
	for _, c := range list {
		out = append(out, c.Name)
	}
	return out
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

// TestListFromAddress is K31-F-02: an address that answers with a list becomes a list source with
// its channels: numbers from the list, else behind the last one; groups; a disabled group comes in
// off; an entry with DRM comes in off and unplayable (B.14); the viewers' list is ordered by number.
func TestListFromAddress(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	a.set(listAddress, tvList)
	groups := []string{"Deutschland"}
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{DisabledGroups: &groups})
	single := e.addSource("Einzeln", testAddress(1))
	if src.Kind != model.LiveSourceList || src.ChannelCount != 5 || src.ChannelID != 0 || src.LastSync == nil ||
		src.LastSync.Result != model.LiveSyncOK || len(src.DisabledGroups) != 1 || src.Origin != "http://198.51.100.9" {
		t.Fatalf("source %+v", src)
	}
	list, err := e.s.ListChannels(t.Context(), nil, viewerSession(1, 1, 10))
	if err != nil {
		t.Fatal(err)
	}
	if got := names(list); strings.Join(got, ",") != "SRF 1,SRF zwei,Einzeln" {
		t.Fatalf("channels %q", got)
	}
	if list[2].ID != single.ChannelID || list[2].Number != 23 || list[0].Number != 1 || list[0].Group != "Schweiz" {
		t.Fatalf("numbers %+v", list)
	}
	var drm, arte string
	var arteNumber int
	if err := e.db.Read.QueryRow(`SELECT coalesce(unplayable, '') || enabled FROM live_channels WHERE name = 'Pay'`).Scan(&drm); err != nil || drm != "drm0" {
		t.Fatalf("drm entry: %q %v", drm, err)
	}
	if err := e.db.Read.QueryRow(`SELECT enabled, number FROM live_channels WHERE name = 'Arte'`).Scan(&arte, &arteNumber); err != nil || arte != "0" || arteNumber != 21 {
		t.Fatalf("entry of a disabled group: enabled %q number %d %v", arte, arteNumber, err)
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
// while a viewer holds the one slot, refused in sandbox mode without slots, and free again after.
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
	sb := newEnv(t, false, WithSandbox(true))
	sb.start()
	sb.answer()
	if _, err := sb.s.Probe(t.Context(), model.Session{Account: model.Account{ID: 7}}, testAddress(2)); !errors.Is(err, model.ErrSandbox) {
		t.Fatalf("sandbox probe: %v", err)
	}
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
	next := strings.Replace(tvList, "SRF zwei", "SRF 2", 1)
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
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET own_name = 'Eigen', number = 500, group_title = 'Meine', keep_warm = 1 WHERE name = 'SRF 1';
		UPDATE live_channels SET enabled = 0 WHERE name = 'ZDF'`); err != nil {
		t.Fatal(err)
	}
	moved := strings.NewReplacer("/1.ts", "/101.ts", "/20.ts", "/120.ts", "SRF zwei", "SRF 2").Replace(tvList)
	lines := strings.SplitAfter(moved, "\n")
	reordered := lines[0] + strings.Join(lines[7:9], "") + strings.Join(lines[1:7], "") + strings.Join(lines[9:], "") // Arte first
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
	if r := read("id:srf1.ch"); r.own != "Eigen" || r.number != 500 || r.group != "Meine" || !r.warm || !r.enabled {
		t.Fatalf("srf1 %+v", r)
	}
	if r := read("id:zdf.de"); r.enabled || r.number != 20 {
		t.Fatalf("zdf %+v", r)
	}
	if r := read("id:srf2.ch"); r.name != "SRF 2" {
		t.Fatalf("srf2 %+v", r)
	}
	// ZDF goes missing: not watchable, kept; it comes back as it was.
	without := strings.Replace(reordered, "#EXTINF:-1 tvg-id=\"zdf.de\" tvg-chno=\"20\" group-title=\"Deutschland\",ZDF\nhttp://198.51.100.9/live/u/pw-FAKE/120.ts\n", "", 1)
	a.set(listAddress, without)
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Missing != 1 {
		t.Fatalf("missing: %+v %v", res, err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET enabled = 1 WHERE source_key = 'id:zdf.de'`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, _ := e.s.ListChannels(t.Context(), nil, viewerSession(1, 1, 10))
	if strings.Contains(strings.Join(names(list), ","), "ZDF") {
		t.Fatal("a missing channel is watchable")
	}
	a.set(listAddress, reordered)
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Changed != 1 {
		t.Fatalf("back: %+v %v", res, err)
	}
	if r := read("id:zdf.de"); r.number != 20 || !r.enabled {
		t.Fatalf("zdf back %+v", r)
	}
	// Missing for 14 days: removed.
	a.set(listAddress, without)
	if _, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil {
		t.Fatal(err)
	}
	now = now.Add(missingKeep + time.Minute)
	e.s.pruneMissing(t.Context())
	var n int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_channels WHERE source_key = 'id:zdf.de'`).Scan(&n); err != nil || n != 0 {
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
	half := "#EXTM3U\n#EXTINF:-1 tvg-id=\"srf1.ch\",SRF 1\nhttp://198.51.100.9/live/u/pw-FAKE/1.ts\n" +
		"#EXTINF:-1 tvg-id=\"srf2.ch\",SRF zwei\nhttp://198.51.100.9/live/u/pw-FAKE/2.ts\n"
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
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Changed != 3 || res.Added != 0 {
		t.Fatalf("whole list again: %+v %v", res, err)
	}
}
