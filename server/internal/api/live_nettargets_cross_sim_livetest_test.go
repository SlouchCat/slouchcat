//go:build livetest

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// TestLiveNetTargetEndToEndSim is AK-L-045 over the API (concept 28 stage H, P9, test build): the
// simulator stands in for two devices of the home network, 192.168.1.20:9981 and
// 192.168.1.21:9981 (netguard.MapTestTarget), with one channel each; the catalogue's fetcher has
// the target sensor behind the guard, which stops everything but 192.168.1.20:9981. Without a
// confirmation both channels are «Ziel im Heimnetz nicht freigegeben» and no connection is made;
// after the administrator confirms 192.168.1.20:9981 the source reaches exactly that device (its
// channel plays, the other device's channel and list are never connected), and the log has the
// confirmation with the administrator, the time, the address and the port, without a secret.
func TestLiveNetTargetEndToEndSim(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	for _, name := range []string{"geraet-a", "geraet-b"} {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 8 * time.Second}))
		if err != nil {
			t.Fatal(err)
		}
		if err := sim.AddChannel(livetest.Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	home, other := netip.MustParseAddrPort("192.168.1.20:9981"), netip.MustParseAddrPort("192.168.1.21:9981")
	for _, ap := range []netip.AddrPort{home, other} {
		unmap, err := netguard.MapTestTarget(ap, netip.MustParseAddrPort(sim.Addr()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(unmap)
	}
	sensor := livetest.NewSensor(func(ap netip.AddrPort) bool { return ap != home })

	pf := newProfileFixture(t)
	ls := newLiveServices(t, pf.f, pf.ring, pf.queue, pf.pb, pf.admin, pf.a, liveOptions{local: catalog.LocalHost,
		fetcher: catalog.NewHTTPFetcher(catalog.FetcherOptions{Next: sensor.Control(nil)}), lookup: liveFixtureLookup})
	o := pf.opts
	o.Live, o.LiveAdmin = ls.api()
	o.LiveNetTargets = ls.cat
	h := NewHandler(o)
	ctx := t.Context()
	accepted := sim.TCP().Accepted

	// The list names a channel on each device; the source has no fixed target yet.
	list := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"geraet-a.livetest\",Geraet A\nhttp://" + home.String() + "/ts/geraet-a\n" +
		"#EXTINF:-1 tvg-id=\"geraet-b.livetest\",Geraet B\nhttp://" + other.String() + "/ts/geraet-b\n"
	rec := send(t, h, http.MethodPut, BasePath+"/admin/live/uploads/m3u", "p18", list, map[string]string{"Content-Type": "application/octet-stream"})
	var up struct {
		UploadID string `json:"uploadId"`
	}
	decode(t, rec, &up)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18", fmt.Sprintf(`{"kind":"m3u_file","name":"Heimnetz","uploadId":%q}`, up.UploadID), nil)
	var src gen.LiveSource
	decode(t, rec, &src)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSource: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := ls.cat.RunImport(ctx, src.Id, "manual"); err != nil && !errors.Is(err, model.ErrLiveImportRunning) {
		t.Fatal(err)
	}
	var chA, chB int64
	waitFor(t, 10*time.Second, "imported channels", func() bool {
		page, err := ls.cat.AdminChannels(ctx, model.AdminLiveChannelQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Items {
			switch c.Name {
			case "Geraet A":
				chA = c.ID
			case "Geraet B":
				chB = c.ID
			}
		}
		return chA != 0 && chB != 0
	})
	state := func(ch int64) string {
		ts, err := ls.cat.Targets(ctx, ch)
		if err != nil || len(ts) != 1 {
			t.Fatalf("targets of %d: %+v %v", ch, ts, err)
		}
		return ts[0].State
	}
	startSession := func(ch int64, token string) gen.LiveSession {
		t.Helper()
		rec := send(t, h, http.MethodPost, BasePath+"/live/sessions", token, fmt.Sprintf(`{"channelId":%d,"capabilities":`+
			`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, ch), nil)
		var s gen.LiveSession
		decode(t, rec, &s)
		if rec.Code != http.StatusCreated {
			t.Fatalf("createLiveSession %d: %d %s", ch, rec.Code, rec.Body.String())
		}
		return s
	}
	refused := func(what string, s gen.LiveSession) {
		t.Helper()
		if s.State != gen.LiveSessionStateStartFailed || s.StartError == nil || s.StartError.Code != gen.LiveChannelNotPermitted ||
			s.Channel == nil || s.Channel.State != gen.LiveChannelStateNotPermitted {
			b, _ := json.Marshal(s)
			t.Errorf("%s: %s, want start_failed live_channel_not_permitted", what, b)
		}
	}

	// Without a confirmation: «nicht freigegeben», no connection to either device.
	if a, b := state(chA), state(chB); a != "local_not_allowed" || b != "local_not_allowed" {
		t.Fatalf("states without a target: %s, %s", a, b)
	}
	refused("device A without a target", startSession(chA, "p18"))
	if n := sim.TCP().Accepted - accepted; n != 0 {
		t.Errorf("%d connections without a confirmed target", n)
	}

	// The administrator confirms exactly 192.168.1.20:9981.
	res := resolveTarget(t, h, fmt.Sprintf(`{"protocol":"tcp","sourceId":%d,"host":"192.168.1.20","portFrom":9981}`, src.Id))
	before := time.Now().UnixMilli()
	rec = send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/sources/%d?confirm=0", BasePath, src.Id), "p18",
		fmt.Sprintf(`{"localTargets":[{"protocol":"tcp","address":"192.168.1.20","portFrom":9981,"confirmToken":%q}]}`, *res.ConfirmToken), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	if a, b := state(chA), state(chB); a == "local_not_allowed" || b != "local_not_allowed" {
		t.Fatalf("states with the target: %s, %s", a, b)
	}
	sess := startSession(chA, "pg18")
	s := &simLive{h: h}
	base, segs := s.waitLive(t, sess, "pg18")
	seg := sendPlain(t, h, base+segs[len(segs)-1], map[string]string{"Range": "bytes=0-187"})
	if seg.Code != http.StatusPartialContent || seg.Body.Len() != 188 || seg.Body.Bytes()[0] != 0x47 {
		t.Fatalf("segment of device A: %d %d", seg.Code, seg.Body.Len())
	}
	if st := sim.ChannelStats("geraet-a"); st.Requests == 0 {
		t.Errorf("device A was never reached: %+v", st)
	}

	// The other device stays unconfirmed: its channel and a list there are never connected.
	refused("device B", startSession(chB, "p18"))
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18",
		`{"kind":"m3u_url","name":"Anderes Geraet","url":"http://`+other.String()+`/m3u/valid-100.m3u"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "local_not_allowed") {
		t.Errorf("list on device B: %d %s", rec.Code, rec.Body.String())
	}
	if st := sim.ChannelStats("geraet-b"); st.Requests != 0 || st.Open != 0 {
		t.Errorf("device B was reached: %+v", st)
	}
	if c := sensor.Count(); c != 0 {
		t.Errorf("%d connections of the catalogue outside the confirmed target: %v", c, sensor.Attempts())
	}

	// The log of the administration: administrator, time, address and port, no secret.
	var evs gen.LiveEventPage
	rec = send(t, h, http.MethodGet, BasePath+"/admin/live/events?kind=net_target_confirmed", "p18", "", nil)
	decode(t, rec, &evs)
	if len(evs.Items) != 1 || evs.Items[0].Host == nil || *evs.Items[0].Host != "192.168.1.20" || evs.Items[0].Port == nil ||
		*evs.Items[0].Port != 9981 || evs.Items[0].AccountEmail == nil || *evs.Items[0].AccountEmail != pf.f.Account.Email ||
		evs.Items[0].At < before || evs.Items[0].SourceId == nil || *evs.Items[0].SourceId != src.Id {
		t.Errorf("log %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), *res.ConfirmToken) || strings.Contains(rec.Body.String(), "/ts/") {
		t.Errorf("the log carries the token or a path: %s", rec.Body.String())
	}
}
