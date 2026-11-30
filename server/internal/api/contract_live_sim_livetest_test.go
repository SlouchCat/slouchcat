//go:build livetest

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// The live API against a running stream (concept 28 stage 1a, test build with the source
// simulator): the server as main wires it, a single source per channel on the simulator, the
// HTTP of the contract from the start of a session to its end, the stream overview and the
// dashboard of the administration. Runs with `go test -tags livetest ./internal/api -run Sim`.

// simLive is the fixture with live services that may reach the simulator.
type simLive struct {
	pf       profileFixture
	h        http.Handler
	sim      *livetest.Sim
	ls       *liveServices
	ch1, ch2 int64
}

func newSimLive(t *testing.T) *simLive {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	for _, name := range []string{"sim-eins", "sim-zwei"} {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 8 * time.Second}))
		if err != nil {
			t.Fatal(err)
		}
		if err := sim.AddChannel(livetest.Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	pf := newProfileFixture(t)
	simHost := netip.MustParseAddrPort(sim.Addr()).Addr().String()
	ls := newLiveServices(t, pf.f, pf.ring, pf.queue, pf.pb, pf.admin, pf.a, liveOptions{local: func(host string) bool {
		return host != simHost && catalog.LocalHost(host)
	}})
	s := &simLive{pf: pf, sim: sim, ls: ls}
	str := func(v string) *string { return &v }
	for i, name := range []string{"sim-eins", "sim-zwei"} {
		n := 11 + i
		if _, err := ls.cat.CreateSource(context.Background(), model.LiveSourceWrite{Kind: str("single"), Name: str("Simulator " + name),
			URL: str(sim.URL("/ts/" + name)), NewChannelName: str("Sim " + name), NewChannelNumber: &n}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := ls.cat.AdminChannels(context.Background(), model.AdminLiveChannelQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range page.Items {
		switch c.Name {
		case "Sim sim-eins":
			s.ch1 = c.ID
		case "Sim sim-zwei":
			s.ch2 = c.ID
		}
	}
	if s.ch1 == 0 || s.ch2 == 0 {
		t.Fatalf("simulator channels %+v", page.Items)
	}
	o := pf.opts
	o.Live, o.LiveAdmin = ls.api()
	ls.wireManage(&o) // stage 1b: the channel management of the catalogue that reaches the simulator
	s.h = NewHandler(o)
	return s
}

// segments returns the segment URIs of a media playlist.
func segments(body string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// waitLive beats until the session is live and its media playlist lists a segment.
func (s *simLive) waitLive(t *testing.T, ls gen.LiveSession, token string) (base string, segs []string) {
	t.Helper()
	u, _ := url.Parse(ls.PlaylistUrl)
	lt := u.Query().Get("lt")
	base = BasePath + "/live/play/" + ls.Id + "/" + fmt.Sprint(ls.Tune) + "/"
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		rec := send(t, s.h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", token, `{"playing":true}`, nil)
		var hb gen.LiveHeartbeat
		if rec.Code == http.StatusOK {
			decode(t, rec, &hb)
		}
		if rec.Code == http.StatusOK && hb.State == gen.LiveSessionStateLive {
			media := sendPlain(t, s.h, base+"media.m3u8?lt="+url.QueryEscape(lt), nil)
			if segs = segments(media.Body.String()); media.Code == http.StatusOK && len(segs) > 0 {
				return base, segs
			}
		}
		time.Sleep(2100 * time.Millisecond) // the heartbeat allows one call every 2 s on average
	}
	t.Fatalf("session %s not live within 20 s", ls.Id)
	return "", nil
}

// A live session from start to end against the simulator (08 3.4, 4.2): the playlist URL carries
// lt, the routes take no cookie and answer 404 (never 401) for a bad, foreign, old or missing
// token; a tune makes a new token; another profile's session is 404; the own ended session is 410
// at the heartbeat; the stream overview lists the session with its channel and ends it (AK-L-168,
// AK-L-289), the dashboard and the overview count the receiver.
func TestLiveSessionFlowSim(t *testing.T) {
	s := newSimLive(t)
	h := s.h
	rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, s.ch1), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	var ls gen.LiveSession
	decode(t, rec, &ls)
	if ls.Channel == nil || ls.Channel.Id != s.ch1 || ls.Tune != 1 || !strings.HasPrefix(ls.PlaylistUrl, BasePath+"/live/play/"+ls.Id+"/1/index.m3u8?lt=") {
		t.Fatalf("session %+v", ls)
	}
	base, segs := s.waitLive(t, ls, "p18")
	master := sendPlain(t, h, ls.PlaylistUrl, nil)
	if master.Code != http.StatusOK || master.Header().Get("Content-Type") != mediaTypeHLS || master.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("master: %d %v", master.Code, master.Header())
	}
	seg := sendPlain(t, h, base+segs[len(segs)-1], map[string]string{"Range": "bytes=0-187"})
	if seg.Code != http.StatusPartialContent || seg.Header().Get("Content-Type") != mediaTypeMPEGTS || seg.Body.Len() != 188 ||
		seg.Body.Bytes()[0] != 0x47 {
		t.Errorf("segment range: %d %v %d", seg.Code, seg.Header(), seg.Body.Len())
	}
	u, _ := url.Parse(ls.PlaylistUrl)
	lt := u.Query().Get("lt")
	for name, path := range map[string]string{
		"no token":         base + "index.m3u8",
		"forged token":     base + "index.m3u8?lt=forged",
		"other tune":       BasePath + "/live/play/" + ls.Id + "/2/index.m3u8?lt=" + url.QueryEscape(lt),
		"unknown session":  BasePath + "/live/play/" + liveUnknownSession + "/1/index.m3u8?lt=" + url.QueryEscape(lt),
		"outside the ring": base + "seg/0/999999?lt=" + url.QueryEscape(lt),
	} {
		if rec := sendPlain(t, h, path, nil); rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s: %d %s, want 404 not_found (never 401)", name, rec.Code, rec.Body.String())
		}
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", "pg18", `{}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("heartbeat on another profile's session: %d, want 404", rec.Code)
	}

	// The administration sees the session and the receiver (LA-01, LA-20, LA-26).
	var streams []gen.AdminStream
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/streams", "p18", "", nil), &streams)
	var found *gen.AdminStream
	for i := range streams {
		if streams[i].Id == ls.Id {
			found = &streams[i]
		}
	}
	if found == nil || found.Kind != gen.AdminStreamKindLive || found.LiveChannel == nil || found.LiveChannel.Id != s.ch1 ||
		found.Source != gen.AdminStreamSourceFeed || found.Mode != gen.AdminStreamModeDirect {
		t.Errorf("stream overview %+v", streams)
	}
	var dash struct {
		Live *gen.DashboardLive `json:"live"`
	}
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/dashboard", "p18", "", nil), &dash)
	if dash.Live == nil || dash.Live.Ingests != 1 || dash.Live.Viewers != 1 || dash.Live.Containment == nil {
		t.Errorf("dashboard live %+v", dash.Live)
	}
	var ov gen.LiveOverview
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
	if ov.Counts.Ingests != 1 || ov.Counts.Viewers != 1 || ov.Counts.Sources < 2 || !ov.Setup.HasSource || ov.Setup.AccountsEnabled != 3 {
		b, _ := json.Marshal(ov)
		t.Errorf("overview %s", b)
	}

	// Tune: a new token, the old one is 404.
	tune := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/tune", "p18", fmt.Sprintf(`{"channelId":%d}`, s.ch2), nil)
	var tuned gen.LiveSession
	decode(t, tune, &tuned)
	if tune.Code != http.StatusOK || tuned.Id != ls.Id || tuned.Tune != 2 || tuned.PlaylistUrl == ls.PlaylistUrl {
		t.Fatalf("tune: %d %s", tune.Code, tune.Body.String())
	}
	if rec := sendPlain(t, h, ls.PlaylistUrl, nil); rec.Code != http.StatusNotFound {
		t.Errorf("token of the old tune: %d, want 404", rec.Code)
	}
	s.waitLive(t, tuned, "p18")

	// The administration ends it (stopStream with kind live): the next heartbeat is 410, the
	// playlist 404.
	if rec := send(t, h, http.MethodDelete, BasePath+"/admin/streams/"+ls.Id, "p18", "", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("stopStream: %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPost, BasePath+"/live/sessions/"+ls.Id+"/heartbeat", "p18", `{}`, nil); rec.Code != http.StatusGone ||
		problemCode(t, rec) != "live_session_gone" {
		t.Errorf("heartbeat after stopStream: %d %s, want 410", rec.Code, rec.Body.String())
	}
	if rec := sendPlain(t, h, tuned.PlaylistUrl, nil); rec.Code != http.StatusNotFound {
		t.Errorf("playlist after the end: %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodDelete, BasePath+"/admin/streams/"+ls.Id, "p18", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("stopStream again: %d, want 404", rec.Code)
	}
	// The channel watched last.
	var recent []gen.LiveChannel
	decode(t, send(t, h, http.MethodGet, BasePath+"/live/recent", "p18", "", nil), &recent)
	if len(recent) == 0 || (recent[0].Id != s.ch2 && recent[0].Id != s.ch1) {
		t.Errorf("recent %+v", recent)
	}
}
