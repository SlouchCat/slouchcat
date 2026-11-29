//go:build livetest

package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// simHarness is a catalogue whose fetcher has the dial control of the server (netguard.Guard)
// behind the target sensor; only the simulator's ports are allowed on loopback.
func simHarness(t *testing.T) (*harness, *livetest.Sim, *livetest.Sensor) {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{TLSAddr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	for _, name := range []string{"q-a", "q-b", "q-c"} {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := sim.AddChannel(livetest.Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{sim.Addr(), strings.TrimPrefix(sim.TLSURL(""), "https://")} {
		remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(a))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(remove)
	}
	sensor := livetest.NewSensor(nil)
	f := NewHTTPFetcher(FetcherOptions{
		Control: sensor.Control(netguard.NewGuard().Control),
		Refused: func(err error) bool {
			return errors.Is(err, netguard.ErrRefused) || errors.Is(err, livetest.ErrForbiddenTarget)
		},
		RootCAs: sim.CertPool(),
	})
	h := newHarness(t, func(_ *harness, o *Options) { o.Fetcher = f })
	return h, sim, sensor
}

// TestSimulatorXtream (AK-L-037, AK-L-177): live channels are imported, numbers as strings
// too; auth 0 and an HTML page give stable codes; the host of server_info is shown, never asked;
// no request goes to a film or series endpoint; no answer carries user or password.
func TestSimulatorXtream(t *testing.T) {
	h, sim, sensor := simHarness(t)
	sim.SetXtream(livetest.Xtream{StringNumbers: true, ForeignServer: true})
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"),
		URL: ptr(sim.URL("")), Username: ptr(livetest.XtreamUser), Password: ptr(livetest.XtreamPass)})
	if err != nil {
		t.Fatal(err)
	}
	im := h.runImport(src.ID)
	if im.Outcome != "ok" || im.Counts["new"] != 3 {
		t.Fatalf("import %+v", im)
	}
	s, _ := h.svc.Source(h.ctx, src.ID)
	if !s.HostMismatch {
		t.Error("foreign host of server_info not reported")
	}
	ts, err := h.svc.Targets(h.ctx, int64(h.count(`SELECT min(channel_id) FROM live_channel_streams`)))
	if err != nil || len(ts) != 1 || !strings.HasPrefix(ts[0].URL.Reveal(), sim.URL("/live/")) {
		t.Errorf("target %+v %v", ts, err)
	}
	for _, r := range sim.Requests("/player_api.php") {
		if strings.Contains(r.Query, "vod") || strings.Contains(r.Query, "series") {
			t.Errorf("request to %s", r.Query)
		}
	}
	if sensor.Count() != 0 {
		t.Errorf("%d forbidden attempts", sensor.Count())
	}
	answers, _ := h.svc.Sources(h.ctx)
	b, _ := json.Marshal(answers)
	if bytes.Contains(b, []byte(livetest.XtreamUser)) || bytes.Contains(b, []byte(livetest.XtreamPass)) {
		t.Error("an answer carries the credentials")
	}
	hash := h.tableHash()
	for _, c := range []struct {
		x    livetest.Xtream
		code string
	}{
		{livetest.Xtream{AuthZero: true}, codeAuthRejected},
		{livetest.Xtream{HTML: true}, codeInvalidResponse},
		{livetest.Xtream{WrongPassStatus: 401, Pass: "FAKE-other"}, codeAuthRejected},
	} {
		sim.SetXtream(c.x)
		if im := h.runImport(src.ID); im.Outcome != "failed" || im.Error != c.code {
			t.Errorf("%+v: %+v", c.x, im)
		}
		if h.tableHash() != hash {
			t.Errorf("%+v changed the tables", c.x)
		}
	}
}

// TestSimulatorListRedirects (AK-L-051): a list follows at most 5 redirects, never from https to
// http; a redirect of the list to a forbidden target makes no connection (target sensor) and
// keeps the state.
func TestSimulatorListRedirects(t *testing.T) {
	h, sim, sensor := simHarness(t)
	src := h.createURLSource("L", sim.URL("/redirect/5/m3u/valid-100.m3u"))
	if im := h.runImport(src.ID); im.Outcome != "ok" || im.Counts["new"] != livetest.CorpusEntries(100) {
		t.Fatalf("5 redirects: %+v", im)
	}
	var hash string
	for _, c := range []struct{ url, code string }{
		{sim.URL("/redirect/6/m3u/valid-100.m3u"), codeTooManyRedirects},
		{sim.URL("/redirect/private/rfc1918"), codeLocalNotAllowed},
		{sim.URL("/redirect/private/metadata"), codeLocalNotAllowed},
		{sim.URL("/redirect/private/loopback"), codeLocalNotAllowed},
		{sim.URL("/redirect/to?url=http://2130706433/l.m3u"), codeLocalNotAllowed},
		{sim.TLSURL("/redirect/downgrade/m3u/valid-100.m3u"), codeRedirectDowngrade},
		{sim.URL("/redirect/loop"), codeTooManyRedirects},
	} {
		sensor.Reset()
		if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{URL: ptr(c.url)}, ptr(0)); err != nil {
			t.Fatal(err)
		}
		hash = h.tableHash() // the address itself is part of the hash
		if im := h.runImport(src.ID); im.Outcome != "failed" || im.Error != c.code {
			t.Errorf("%s: %+v", c.url, im)
		}
		if h.tableHash() != hash {
			t.Errorf("%s changed the tables", c.url)
		}
		if strings.Contains(c.url, "private/rfc1918") && sensor.Count() != 1 {
			t.Errorf("%s: %d stopped attempts, want 1", c.url, sensor.Count())
		}
	}
}

// TestSimulatorFileAndAddress (AK-L-034): the corpus of 10'000 entries as an address and as an
// uploaded file gives the expected number of channels and the same rows; umlauts of a legacy
// list survive; the logos of the list come through the server only.
func TestSimulatorFileAndAddress(t *testing.T) {
	h, sim, _ := simHarness(t)
	a := h.createURLSource("Adresse", sim.URL("/m3u/valid-10000.m3u"))
	if im := h.runImport(a.ID); im.Counts["new"] != livetest.CorpusEntries(10000) {
		t.Fatalf("address: %+v", im)
	}
	var b bytes.Buffer
	if err := livetest.WriteCorpus(&b, livetest.CorpusValid10000, "http://"+sim.Addr(), sim.Channels()); err != nil {
		t.Fatal(err)
	}
	up, err := h.svc.Upload(h.ctx, "m3u", &b)
	if err != nil {
		t.Fatal(err)
	}
	f, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindFile), Name: ptr("Datei"), UploadID: ptr(up.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if im := h.runImport(f.ID); im.Counts["new"] != livetest.CorpusEntries(10000) {
		t.Fatalf("file: %+v", im)
	}
	if n := h.count(`SELECT count(*) FROM live_channel_streams a JOIN live_channel_streams b ON a.url_fp = b.url_fp AND a.name_in_source = b.name_in_source
		AND a.group_in_source = b.group_in_source AND a.number_in_source = b.number_in_source WHERE a.source_id = ? AND b.source_id = ?`, a.ID, f.ID); n != livetest.CorpusEntries(10000) {
		t.Errorf("%d rows alike, want %d", n, livetest.CorpusEntries(10000))
	}
	l := h.createURLSource("Latin", sim.URL("/m3u/latin1.m3u"))
	h.runImport(l.ID)
	if h.count(`SELECT count(*) FROM live_channels WHERE name = 'Fernsehen Zürich'`) != 1 {
		t.Error("umlaut lost")
	}
	// Logos of the first 30 channels.
	h.exec(`UPDATE live_channels SET logo_state = 'none' WHERE id > 30`)
	if err := h.svc.handleLogos(h.ctx, nil); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM live_channels WHERE logo_state = 'ok'`); n < 25 {
		t.Errorf("%d logos stored", n)
	}
}
