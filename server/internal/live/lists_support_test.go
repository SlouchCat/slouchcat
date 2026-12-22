package live

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Around the channel lists of concept 34 (lists_support.go): the grants of two sources with the same
// groups, the interface of the grants, the switch of the quality and creating a source for the guided
// steps.

// openMulticast lists the open multicast proposals as source:count.
func openMulticast(t *testing.T, e *env) map[int64]int {
	t.Helper()
	ov, err := e.s.ListGrants(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]int{}
	for _, p := range ov.Proposals {
		if p.Kind == model.LiveGrantMulticast {
			out[p.SourceID] = p.Count
		}
	}
	return out
}

// TestGrantWithoutInterfaceAdopted is concept 34 section 4.5: groups granted while the companion was
// off have no interface, which means the default one; a second source with the same groups takes them
// over once the companion runs, instead of asking a second time. A grant on another interface than the
// default is not taken over.
func TestGrantWithoutInterfaceAdopted(t *testing.T) {
	f := newFakeCompanion()
	f.ifaces = []companion.Interface{{Name: "eth0", Default: true}, {Name: "eth1"}}
	f.err = errors.New("off")
	e, _ := grantEnv(t, WithMulticast(f))
	e.seedViewer()
	a := e.answer()
	a.set(listAddress, multicastList(0, 3))
	slots := 8
	first := e.createList("Erste", listAddress, model.LiveSourceInput{Slots: &slots})
	admin := model.Session{ID: 1, Account: model.Account{ID: 1}}
	if err := e.s.DecideGrants(t.Context(), admin, first.ID, model.LiveGrantDecision{Kind: model.LiveGrantMulticast, Decision: "grant"}); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT group_concat(DISTINCT '[' || interface || ']') FROM live_grants`); got != "[]" {
		t.Fatalf("interfaces %s, want none", got)
	}
	f.mu.Lock()
	f.err = nil
	f.mu.Unlock()
	const second, third = "http://198.51.100.9/zweite.m3u", "http://198.51.100.9/dritte.m3u"
	a.set(second, multicastList(0, 3))
	src := e.createList("Zweite", second, model.LiveSourceInput{Slots: &slots})
	if open := openMulticast(t, e); len(open) != 0 {
		t.Fatalf("asked a second time: %v", open)
	}
	if got := e.text(`SELECT count(*) || '/' || count(account_id) || '/' || group_concat(DISTINCT '[' || interface || ']') FROM live_grants WHERE source_id = ?`, src.ID); got != "3/3/[]" {
		t.Fatalf("adopted grants %s, want 3 of the same account without an interface", got)
	}

	for _, id := range []int64{first.ID, src.ID} {
		if err := e.s.SetGrantInterface(t.Context(), id, "eth1"); err != nil {
			t.Fatal(err)
		}
	}
	a.set(third, multicastList(0, 3))
	other := e.createList("Dritte", third, model.LiveSourceInput{Slots: &slots})
	if open := openMulticast(t, e); len(open) != 1 || open[other.ID] != 3 {
		t.Fatalf("open proposals %v, want only those of the third source", open)
	}
}

// TestSetGrantInterface is setLiveGrantInterface: every granted group of the source uses the interface,
// a group granted twice stays once, grants of the home network and of other sources stay, and the
// receivers join on the new interface.
func TestSetGrantInterface(t *testing.T) {
	f := newFakeCompanion()
	f.ifaces = []companion.Interface{{Name: "eth0", Default: true}, {Name: "eth1"}}
	e, _ := grantEnv(t, WithMulticast(f))
	a := e.answer()
	a.set(listAddress, multicastList(0, 2)+"#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n")
	src := e.createList("TV7", listAddress, model.LiveSourceInput{})
	if err := e.s.SetGrantInterface(t.Context(), 999, "eth1"); !isNotFound(err) {
		t.Fatalf("unknown source: %v", err)
	}
	if err := e.s.SetGrantInterface(t.Context(), src.ID, "eth1"); !hasField(err, "interface", model.LiveNoGrants) {
		t.Fatalf("without a grant: %v", err)
	}
	e.grant(src.ID, model.LiveGrantLocal)
	e.grant(src.ID, model.LiveGrantMulticast)
	for _, name := range []string{"", "eth9"} {
		if err := e.s.SetGrantInterface(t.Context(), src.ID, name); !hasField(err, "interface", "unknown_interface") {
			t.Fatalf("interface %q: %v", name, err)
		}
	}
	// The same group on both interfaces, and a refusal on the new one.
	for _, row := range []string{"'granted','239.192.0.0'", "'refused','239.192.0.1'"} {
		if _, err := e.db.Write.Exec(`INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, interface, decided_at)
			SELECT ?, 'multicast', v.column1, v.column2, 5000, 'udp', 'eth1', 1 FROM (VALUES (`+row+`)) AS v`, src.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.SetGrantInterface(t.Context(), src.ID, "eth1"); err != nil {
		t.Fatal(err)
	}
	if got := e.text(`SELECT group_concat(kind || ' ' || state || ' ' || ip || ' ' || interface, ',') FROM (SELECT * FROM live_grants ORDER BY kind, ip)`); got !=
		"local granted 10.0.0.5 ,multicast granted 239.192.0.0 eth1,multicast granted 239.192.0.1 eth1" {
		t.Fatalf("grants %s", got)
	}
	target, err := multicastTarget("udp://@239.192.0.1:5000")
	if err != nil {
		t.Fatal(err)
	}
	if iface, ok := e.s.cat.Load().grantsOf(src.ID).set.MulticastInterface(target); !ok || iface != "eth1" {
		t.Fatalf("the receivers join on %q %v", iface, ok)
	}
	if err := e.s.SetGrantInterface(t.Context(), src.ID, "eth1"); err != nil { // again: nothing to change
		t.Fatal(err)
	}
	if open := openMulticast(t, e); len(open) != 0 {
		t.Fatalf("open proposals %v", open)
	}
}

// qualityList has one channel in three qualities, its backup and one of another group.
const qualityList = "#EXTM3U\n" +
	"#EXTINF:-1 tvg-id=\"rtl.sd\" tvg-logo=\"http://198.51.100.21/sd.png\" group-title=\"DE\",RTL SD\nhttp://198.51.100.9/sd.ts\n" +
	"#EXTINF:-1 tvg-id=\"rtl.hd\" tvg-logo=\"http://198.51.100.21/hd.png\" group-title=\"DE\",RTL HD\nhttp://198.51.100.9/hd.ts\n" +
	"#EXTINF:-1 tvg-id=\"rtl.fhd\" group-title=\"DE\",RTL FHD\nhttp://198.51.100.9/fhd.ts\n" +
	"#EXTINF:-1 group-title=\"DE\",RTL HD Backup\nhttp://198.51.100.9/backup.ts\n" +
	"#EXTINF:-1 group-title=\"AT\",RTL HD\nhttp://198.51.100.9/at.ts\n"

// TestSwitchQuality is concept 34 section 4.3: the channel keeps its id, number, own name, lists and
// favourites and takes every value of the other entry; its mapping becomes one by hand, the list version
// goes up, and a sync afterwards keeps the choice. What is no other quality is refused, a quality that is
// a channel of its own is named.
func TestSwitchQuality(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.seedViewer()
	e.s.o.queue = jobs.NewQueue(e.db.Write, time.Now) // without a worker: the jobs after the save wait
	ctx := t.Context()
	e.answer().set(listAddress, qualityList)
	src := e.createList("Anbieter", listAddress, model.LiveSourceInput{Setup: true})
	entry := func(stream string) int64 {
		t.Helper()
		var id int64
		for _, key := range []string{"id:rtl." + stream, "name:RTL HD Backup\x1fDE", "name:RTL HD\x1fAT"} {
			if err := e.db.Read.QueryRow(`SELECT id FROM live_source_entries WHERE source_key = ?`, key).Scan(&id); err == nil &&
				(stream != "backup" || strings.Contains(key, "Backup")) && (stream != "at" || strings.HasSuffix(key, "AT")) {
				return id
			}
		}
		t.Fatalf("no entry %s", stream)
		return 0
	}
	sd, hd, fhd := entry("sd"), entry("hd"), entry("fhd")
	list := "Alle"
	saved, err := e.s.SaveLists(ctx, model.LiveListsSave{SourceID: src.ID, Changes: model.LiveListChanges{
		Lists: []model.LiveListChange{{LiveListKey: newList("all"), Name: &list, Add: entryRefs(sd)}}}})
	if err != nil || saved.Added != 1 {
		t.Fatalf("save the draft: %+v %v", saved, err)
	}
	if _, err := e.db.Write.Exec(`UPDATE live_channels SET number = 7, own_name = 'Mein RTL', formats = '["h264","aac"]', unplayable = 'encrypted',
		epg_mode = 'id', epg_channel_id = 'rtl.sd', epg_source_id = source_id, logo_state = 'ok', logo_hash = 'fit-x'`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(ctx); err != nil {
		t.Fatal(err)
	}
	group, err := e.s.CreateGroup(ctx, "Sport")
	if err != nil {
		t.Fatal(err)
	}
	id := e.channelsOf(src.ID)["Mein RTL"].id
	e.s.mu.Lock()
	e.s.learned[id] = []string{"hevc"}
	e.s.mu.Unlock()
	version := e.text(`SELECT list_version FROM live_sources`)

	got, err := e.s.UpdateChannel(ctx, id, model.LiveChannelInput{EntryID: &hd, GroupIDs: &[]int64{group.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.EntryID != hd || got.Number != 7 || got.Name != "Mein RTL" || len(got.GroupIDs) != 1 || got.EpgMode != model.LiveEpgManual {
		t.Fatalf("channel %+v", got)
	}
	if q := got.Qualities; len(q) != 3 || q[0] != (model.LiveEntryQuality{EntryID: fhd, Quality: "FHD"}) ||
		q[1] != (model.LiveEntryQuality{EntryID: hd, Quality: "HD", ChannelID: id}) || q[2] != (model.LiveEntryQuality{EntryID: sd, Quality: "SD"}) {
		t.Fatalf("qualities %+v", q)
	}
	if row := e.text(`SELECT source_key || '|' || name || '|' || tvg_id || '|' || group_title || '|' || epg_channel_id || '|' ||
		coalesce(formats, '-') || '|' || coalesce(unplayable, '-') || '|' || logo_state FROM live_channels`); row != "id:rtl.hd|RTL HD|rtl.hd|DE|rtl.sd|-|-|none" {
		t.Fatalf("channel row %s", row)
	}
	c := e.s.channelOf(id)
	if c.address != "http://198.51.100.9/hd.ts" || e.s.formatsOf(c) != nil {
		t.Fatalf("catalog: address of another entry or old formats %v", e.s.formatsOf(c))
	}
	if after := e.text(`SELECT list_version FROM live_sources`); after == version {
		t.Fatal("list_version unchanged")
	}
	if e.refresh(src.ID, qualityList); e.text(`SELECT count(*) || ' ' || min(source_key) FROM live_channels`) != "1 id:rtl.hd" {
		t.Fatal("the sync changed the quality")
	}

	backup, at, unknown := entry("backup"), entry("at"), int64(9999)
	for name, target := range map[string]int64{"backup": backup, "other group": at, "unknown": unknown} {
		if _, err := e.s.UpdateChannel(ctx, id, model.LiveChannelInput{EntryID: &target}); !hasField(err, "entryId", "invalid_value") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := e.s.UpdateChannel(ctx, id, model.LiveChannelInput{EntryID: &hd}); err != nil {
		t.Fatalf("the same quality again: %v", err)
	}
	e.offerByName("RTL FHD")
	name := "Neu"
	var used *model.LiveQualityInUseError
	if _, err := e.s.UpdateChannel(ctx, id, model.LiveChannelInput{EntryID: &fhd, Name: &name}); !errors.As(err, &used) || used.Channel.Name != "RTL FHD" ||
		used.Channel.ID == 0 || used.Channel.ID == id {
		t.Fatalf("quality in use: %v", err)
	}
	if e.text(`SELECT own_name FROM live_channels WHERE number = 7`) != "Mein RTL" {
		t.Fatal("a refused change stored a part")
	}

	// The channel of a single address has no other quality.
	single := e.addSource("Einzeln", testAddress(1))
	if _, err := e.s.UpdateChannel(ctx, single.ChannelID, model.LiveChannelInput{EntryID: &hd}); !hasField(err, "entryId", "invalid_value") {
		t.Fatalf("single address: %v", err)
	}
	if got, err := e.s.adminChannelOf(ctx, single.ChannelID); err != nil || got.Qualities != nil {
		t.Fatalf("single address: %+v %v", got.Qualities, err)
	}
	// A quality the source no longer has.
	if _, err := e.db.Write.Exec(`UPDATE live_source_entries SET missing_since = 1 WHERE id = ?`, sd); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.UpdateChannel(ctx, id, model.LiveChannelInput{EntryID: &sd}); !hasField(err, "entryId", "invalid_value") {
		t.Fatalf("missing quality: %v", err)
	}
	if got, err := e.s.adminChannelOf(ctx, id); err != nil || len(got.Qualities) != 2 {
		t.Fatalf("qualities without the missing one: %+v %v", got.Qualities, err)
	}
}

// TestCreateForSetup is section 4.1: whatever the kind, the guided steps bring nothing into television
// and leave a draft; «take» is not needed.
func TestCreateForSetup(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	e.answer().set(listAddress, tvList)
	draft := func(what string, src model.LiveSource, err error) model.LiveSource {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if !src.Setup || len(e.s.cat.Load().list) != 0 {
			t.Fatalf("%s: setup %v, %d channels in television", what, src.Setup, len(e.s.cat.Load().list))
		}
		if d, err := e.s.Setup(t.Context(), src.ID); err != nil || d.Step != model.LiveSetupLists {
			t.Fatalf("%s: draft %+v %v", what, d, err)
		}
		return src
	}
	create := func(what, address string) model.LiveSource {
		src, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &what, Address: &address, Setup: true, TakeMissing: true})
		return draft(what, src, err)
	}
	if src := create("Liste", listAddress); src.Kind != model.LiveSourceList || src.Offer.Total != 5 || src.ChannelCount != 0 {
		t.Fatalf("list %+v", src)
	}
	for what, address := range map[string]string{"Einzeln": testAddress(1), "Multicast": "udp://@239.1.1.1:5000"} {
		if src := create(what, address); src.ChannelID == 0 || e.s.cat.Load().byID[src.ChannelID].enabled {
			t.Fatalf("%s: %+v", what, src)
		}
	}
	name := "Datei"
	src, err := e.s.CreateSourceFile(t.Context(), model.LiveSourceFile{Name: &name, File: strings.NewReader(tvList), Setup: true, TakeMissing: true})
	draft(name, src, err)

	xe, _, _ := panelEnv(t)
	server, user, pass := xtreamServer, xtreamUser, xtreamPass
	x, err := xe.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Setup: true, TakeMissing: true,
		Xtream: &model.LiveXtreamInput{Server: server, Username: user, Password: &pass}})
	if err != nil || !x.Setup || x.Offer.Total != 2 || x.ChannelCount != 0 {
		t.Fatalf("login %+v %v", x, err)
	}
}

// TestProbeForSetup: a probe counts the channels by multicast, not the groups, and names an address in
// the home network it did not read.
func TestProbeForSetup(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	a.set(listAddress, multicastList(0, 3)+"#EXTINF:-1,Nochmals\nudp://@239.192.0.0:5000\n#EXTINF:-1,Unicast\nhttp://198.51.100.7/1.ts\n")
	probe := func(address string) model.LiveProbe {
		t.Helper()
		p, err := e.s.Probe(t.Context(), model.Session{}, address)
		if err != nil {
			t.Fatalf("%v", err)
		}
		return p
	}
	if p := probe(listAddress); *p.Channels != 5 || *p.MulticastChannels != 4 || p.GrantsNeeded.Multicast != 3 || p.LocalRead {
		t.Fatalf("list: %d of %d, %+v", *p.MulticastChannels, *p.Channels, p.GrantsNeeded)
	}
	if p := probe("udp://@239.1.1.1:5000"); p.MulticastChannels == nil || *p.MulticastChannels != 1 {
		t.Fatalf("multicast address %+v", p)
	}
	if p := probe(testAddress(1)); p.MulticastChannels != nil || p.LocalRead {
		t.Fatalf("single address %+v", p)
	}
	n := a.count()
	if p := probe("http://10.0.0.5/liste.m3u"); !p.LocalRead || p.MulticastChannels != nil || a.count() != n {
		t.Fatalf("home network %+v, %d fetches", p, a.count()-n)
	}
}

// TestAllowLocal is section 4.1 «Adresse im Heimnetz lesen?»: the yes grants exactly this address, the
// list on it is read and synced later; another path, another port and a redirect into the home network
// stay closed, before any request. Without the yes the guided steps store nothing.
func TestAllowLocal(t *testing.T) {
	e, r := grantEnv(t)
	e.seedViewer()
	e.s.probeOpen = nil
	var paths askedPaths
	up := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		paths.add(req.URL.Path)
		switch req.URL.Path {
		case "/liste.m3u":
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Eins\nhttp://198.51.100.7/1.ts\n#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n"))
		case "/umweg.m3u":
			http.Redirect(w, req, "http://10.0.0.6:8080/liste.m3u", http.StatusFound)
		case "/pfad.m3u":
			http.Redirect(w, req, "/geheim.m3u", http.StatusFound)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(up.Close)
	for _, host := range []string{"10.0.0.5:8080", "10.0.0.6:8080", "198.51.100.9:80"} {
		r.set(host, host, up)
	}
	name := "Heim"
	create := func(address string, allow bool) (model.LiveSource, error) {
		return e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address, Setup: true, AllowLocal: allow, AccountID: 1})
	}
	const list = "http://10.0.0.5:8080/liste.m3u?key=geheim-FAKE"
	if _, err := create(list, false); !hasField(err, "address", model.LiveAddressLocal) || up.Requests() != 0 {
		t.Fatalf("without the yes: %v, %d requests", err, up.Requests())
	}
	for _, address := range []string{"http://10.0.0.5:8080/umweg.m3u", "http://10.0.0.5:8080/pfad.m3u", "http://198.51.100.9/umweg.m3u"} {
		_, err := create(address, true)
		var pe *model.LiveProbeError
		if !errors.As(err, &pe) || pe.Code != model.LiveProbeLocalNotAllowed || strings.Contains(err.Error(), "10.0.0") {
			t.Fatalf("redirect of %s: %v", address, err)
		}
	}
	if paths.has("/geheim.m3u") || paths.has("/liste.m3u") {
		t.Fatal("a redirect into the home network was followed")
	}
	if n := e.text(`SELECT (SELECT count(*) FROM live_sources) + (SELECT count(*) FROM live_grants)`); n != "0" {
		t.Fatalf("%s rows of refused addresses", n)
	}

	src, err := create(list, true)
	if err != nil || src.Kind != model.LiveSourceList || src.Offer.Total != 2 {
		t.Fatalf("with the yes: %+v %v", src, err)
	}
	if got := e.text(`SELECT group_concat(kind || ' ' || state || ' ' || scheme || ' ' || ip || ' ' || port || ' ' || path || ' ' || account_id) FROM live_grants`); got !=
		"local granted http 10.0.0.5 8080 /liste.m3u 1" {
		t.Fatalf("grants %s", got)
	}
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Refused != "" {
		t.Fatalf("sync with the grant: %+v %v", res, err)
	}
	// The channel of the list in the home network is not covered.
	e.offerByName("Heim")
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ov, err := e.s.ListGrants(t.Context()); err != nil || len(ov.Proposals) != 1 || ov.Proposals[0].Items[0].Path != "/a.ts" {
		t.Fatalf("proposals %+v %v", ov.Proposals, err)
	}
	// The yes does not open what can never be granted.
	if _, err := create("http://127.0.0.1:8096/a.m3u", true); !hasField(err, "address", model.LiveAddressLocal) {
		t.Fatalf("loopback: %v", err)
	}
}

// TestGuideHint is W-4: the server offers «TV7 EPG» for a source of init7 only, makes it without a fetch
// and without its address in an answer, and names it once it is there.
func TestGuideHint(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	a := e.answer()
	const init7 = "https://api.init7.net/tvchannels.m3u"
	for _, address := range []string{init7, "https://init7.net.example/tvchannels.m3u", listAddress} {
		a.set(address, multicastList(0, 1))
	}
	src := e.createList("TV7", init7, model.LiveSourceInput{Setup: true})
	if src.GuideHint != model.LiveGuideHintTV7 || src.GuideHintSourceID != 0 {
		t.Fatalf("init7: %+v", src)
	}
	for _, address := range []string{"https://init7.net.example/tvchannels.m3u", listAddress} {
		if other := e.createList("Andere", address, model.LiveSourceInput{Setup: true}); other.GuideHint != "" {
			t.Fatalf("%s: hint %q", address, other.GuideHint)
		}
	}
	name, n := "TV7 EPG", a.count()
	guide, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, GuideHint: model.LiveGuideHintTV7})
	if err != nil || guide.Kind != model.LiveSourceGuide || guide.Setup || a.count() != n {
		t.Fatalf("guide %+v %v, %d fetches", guide, err, a.count()-n)
	}
	if src, err = e.s.getSource(t.Context(), src.ID); err != nil || src.GuideHintSourceID != guide.ID {
		t.Fatalf("source %+v %v", src, err)
	}
	if again, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, GuideHint: model.LiveGuideHintTV7}); err != nil || again.ID != guide.ID {
		t.Fatalf("a second time: %+v %v", again, err)
	}
	if _, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, GuideHint: "other"}); !hasField(err, "guideHint", "invalid_value") {
		t.Fatalf("unknown hint: %v", err)
	}
}

// askedPaths are the paths a fake provider was asked for.
type askedPaths struct {
	mu sync.Mutex
	by map[string]bool
}

func (p *askedPaths) add(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.by == nil {
		p.by = map[string]bool{}
	}
	p.by[path] = true
}

func (p *askedPaths) has(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.by[path]
}

// TestAllowLocalFolder: an address that ends in «/» is one address, not its folder: the yes opens
// nothing below it. The folder is open only once it is granted for the segments of an HLS channel.
func TestAllowLocalFolder(t *testing.T) {
	e, r := grantEnv(t)
	e.seedViewer()
	e.s.probeOpen = nil
	var paths askedPaths
	up := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		paths.add(req.URL.Path)
		if req.URL.Path != "/tv/" {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Eins\nhttp://10.0.0.5:8080/tv/eins.ts\n#EXTINF:-1,Zwei\nhttp://10.0.0.5:8080/tv/zwei.m3u8\n"))
	}))
	t.Cleanup(up.Close)
	r.set("10.0.0.5:8080", "10.0.0.5:8080", up)
	name, address := "Heim", "http://10.0.0.5:8080/tv/"
	src, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address, Setup: true, AllowLocal: true, AccountID: 1})
	if err != nil || src.Offer.Total != 2 {
		t.Fatalf("with the yes: %+v %v", src, err)
	}
	if res, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil || res.Refused != "" {
		t.Fatalf("sync with the grant: %+v %v", res, err)
	}
	proposed := func() string {
		t.Helper()
		ov, err := e.s.ListGrants(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range ov.Proposals {
			for _, i := range p.Items {
				out = append(out, i.Path)
			}
		}
		return strings.Join(out, " ")
	}
	if got := proposed(); got != "" {
		t.Fatalf("the granted address is proposed again: %s", got)
	}
	e.offerByName("Eins")
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	eins := e.channelsOf(src.ID)["Eins"].id
	if got := proposed(); got != "/tv/eins.ts" {
		t.Fatalf("proposed %q", got)
	}
	if err := openChannel(t, e, eins); err == nil || paths.has("/tv/eins.ts") {
		t.Fatalf("a file of the folder is open: %v", err)
	}
	e.offerByName("Zwei")
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := proposed(); got != "/tv/eins.ts /tv/zwei.m3u8 /tv/" {
		t.Fatalf("proposed %q", got)
	}
	if err := e.s.DecideGrants(t.Context(), model.Session{Account: model.Account{ID: 1}}, src.ID, model.LiveGrantDecision{Kind: model.LiveGrantLocal, Decision: decisionGrant}); err != nil {
		t.Fatal(err)
	}
	set := e.s.cat.Load().grantsOf(src.ID).set
	if got := proposed(); got != "" || set.Match("http", netip.MustParseAddr("10.0.0.5"), 8080, "/tv/seg1.ts") != grants.Allowed {
		t.Fatalf("segments after the grant of the folder, proposed %q", got)
	}
}
