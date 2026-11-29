//go:build livetest

package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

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
		Control: sensor.Control(netguard.NewGuard(netguard.Rules{}).Control),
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

// TestSimulatorStreamTest (AK-L-036, LTV-003.05): «Quelle testen, ohne sie zu speichern» for a
// single stream writes no row, names codec and tracks from the stream (the size needs a
// decodable picture, which the synthetic channels of the simulator do not carry), makes exactly one
// connection and closes it; the stored channel keeps its id when its address changes; a page
// that is no stream gives a stable code; «Senderquelle testen» works on a stored entry.
func TestSimulatorStreamTest(t *testing.T) {
	h, sim, _ := simHarness(t)
	h.svc.prober = NewStreamProber(nil)
	before := h.count(`SELECT (SELECT count(*) FROM live_sources) + (SELECT count(*) FROM live_channels) + (SELECT count(*) FROM live_source_imports)`)
	res, err := h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindSingle), URL: ptr(sim.URL("/ts/q-a"))})
	if err != nil {
		t.Fatal(err)
	}
	if res.Result != "single_stream" || res.Stream == nil || !res.Stream.Reachable || res.Stream.FirstFrameMs == nil ||
		res.Stream.Params == nil || res.Stream.Params.VideoCodec != "h264" || len(res.Stream.Params.Audio) != 1 {
		t.Fatalf("test %+v %+v %+v", res, res.Stream, res.Stream.Params)
	}
	// The simulator counts the close when its reader sees the client hang up, after TestSource
	// returned: wait for it (as the tests of livetest do), a connection left open never gets there.
	closed := time.Now().Add(3 * time.Second)
	for sim.Stats("/ts/q-a").Open != 0 && time.Now().Before(closed) {
		time.Sleep(10 * time.Millisecond)
	}
	if st := sim.Stats("/ts/q-a"); st.Requests != 1 || st.Open != 0 {
		t.Errorf("simulator %+v", st)
	}
	if after := h.count(`SELECT (SELECT count(*) FROM live_sources) + (SELECT count(*) FROM live_channels) + (SELECT count(*) FROM live_source_imports)`); after != before {
		t.Errorf("a test without saving wrote %d rows", after-before)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	res, err = h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindSingle), URL: ptr(sim.URL("/hls/q-a/index.m3u8"))})
	if err != nil || res.Result != "single_stream" || res.Stream.Params == nil || res.Stream.Params.VideoCodec != "h264" {
		t.Errorf("HLS-TS: %+v %v", res, err)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	res, err = h.svc.TestSource(h.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindSingle), URL: ptr(sim.URL("/m3u/html-login.m3u"))})
	if err != nil || res.Result != "error" || res.Error != codeNotAPlaylist {
		t.Errorf("html page: %+v %v", res, err)
	}
	src, err := h.svc.CreateSource(h.ctx, model.LiveSourceWrite{Kind: ptr(kindSingle), Name: ptr("Einzel"), URL: ptr(sim.URL("/ts/q-b"))})
	if err != nil {
		t.Fatal(err)
	}
	ch := int64(h.count(`SELECT channel_id FROM live_channel_streams WHERE source_id = ?`, src.ID))
	if _, err := h.svc.UpdateSource(h.ctx, src.ID, model.LiveSourceWrite{URL: ptr(sim.URL("/ts/q-c"))}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if got := int64(h.count(`SELECT channel_id FROM live_channel_streams WHERE source_id = ?`, src.ID)); got != ch {
		t.Errorf("channel id changed with the address: %d -> %d", ch, got)
	}
	h.svc.lastTest = h.svc.lastTest.Add(-testInterval)
	st, err := h.svc.TestStream(h.ctx, int64(h.count(`SELECT id FROM live_channel_streams WHERE source_id = ?`, src.ID)))
	if err != nil || !st.Reachable || st.Code != "" || sim.Stats("/ts/q-c").Requests != 1 {
		t.Errorf("stream test %+v %v", st, err)
	}
	// The measured parameters stay with the entry (T-22) and show as «Technik» (LA-06).
	if h.count(`SELECT count(*) FROM live_channel_streams WHERE source_id = ? AND params IS NOT NULL AND params_at IS NOT NULL`, src.ID) != 1 {
		t.Error("stream test stored no parameters")
	}
	if c, err := h.svc.AdminChannel(h.ctx, ch); err != nil || c.Technical == nil || c.Technical.VideoCodec != "h264" {
		t.Errorf("technique of the channel %+v %v", c.Technical, err)
	}
}
