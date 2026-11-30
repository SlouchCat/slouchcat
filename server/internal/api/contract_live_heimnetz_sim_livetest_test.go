//go:build livetest

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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

// Live TV from the home network over the API (concept 28 stage H, P6, test build with the source
// simulator): the administrator resolves and confirms a multicast group as a fixed target of a
// source with the listening interface loopback (A-7), the source's list has the group and a second
// channel on another device of the home network (192.168.1.21:9981, mapped to the simulator by
// netguard.MapTestTarget, never confirmed); the group is watched through a live session, the
// other channel is never connected (checklist item 2), and the revocation of the target ends the
// stream within 5 s (T-29, AK-L-340 (d)). Runs with `go test -tags livetest ./internal/api -run Sim`.

// heimnetzGroup is a group of the organisation-local scope, never routed; the simulator sends to
// it with TTL 0 on loopback.
var heimnetzGroup = netip.AddrFrom4([4]byte{239, 255, 80, 1})

func TestLiveHomeNetworkUDPSim(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	l, err := livetest.ParseLoop("heim", livetest.Synthetic(livetest.SynthOptions{GOP: time.Second, Duration: 8 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "heim", Loop: l}); err != nil {
		t.Fatal(err)
	}
	other := netip.MustParseAddrPort("192.168.1.21:9981")
	unmap, err := netguard.MapTestTarget(other, netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unmap)
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	_ = pc.Close()
	sender, err := sim.StartUDP(livetest.UDPOptions{Channel: "heim", To: netip.AddrPortFrom(heimnetzGroup, port), Interface: "lo"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sender.Close)

	pf := newProfileFixture(t)
	ls := newLiveServices(t, pf.f, pf.ring, pf.queue, pf.pb, pf.admin, pf.a, liveOptions{local: catalog.LocalHost})
	o := pf.opts
	o.Live, o.LiveAdmin = ls.api()
	o.LiveNetTargets = ls.cat
	h := NewHandler(o)
	ctx := context.Background()

	// Resolve and confirm the group (resolveLiveNetTarget, createLiveSource with localTargets).
	rec := send(t, h, http.MethodPost, BasePath+"/admin/live/net-targets/resolve", "p18",
		fmt.Sprintf(`{"protocol":"udp","host":%q,"portFrom":%d}`, heimnetzGroup, port), nil)
	var res gen.LiveNetTargetResolution
	decode(t, rec, &res)
	if rec.Code != http.StatusOK || len(res.Addresses) != 1 || res.ConfirmToken == nil || res.Addresses[0].Address != heimnetzGroup.String() {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	list := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"heim-udp.livetest\",Heim Multicast\nudp://@" + netip.AddrPortFrom(heimnetzGroup, port).String() + "\n" +
		"#EXTINF:-1 tvg-id=\"heim-http.livetest\",Heim Anderes Geraet\nhttp://" + other.String() + "/ts/heim\n"
	rec = send(t, h, http.MethodPut, BasePath+"/admin/live/uploads/m3u", "p18", list, map[string]string{"Content-Type": "application/octet-stream"})
	var up struct {
		UploadID string `json:"uploadId"`
	}
	decode(t, rec, &up)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	body, _ := json.Marshal(map[string]any{"kind": "m3u_file", "name": "Heimnetz", "uploadId": up.UploadID, "listenInterface": "lo",
		"localTargets": []map[string]any{{"protocol": "udp", "address": heimnetzGroup.String(), "portFrom": port, "confirmToken": *res.ConfirmToken}}})
	rec = send(t, h, http.MethodPost, BasePath+"/admin/live/sources", "p18", string(body), nil)
	var src gen.LiveSource
	decode(t, rec, &src)
	if rec.Code != http.StatusCreated || src.LocalTargets == nil || len(*src.LocalTargets) != 1 || src.ListenInterface == nil || *src.ListenInterface != "lo" {
		t.Fatalf("createLiveSource: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := ls.cat.RunImport(ctx, src.Id, "manual"); err != nil && !errors.Is(err, model.ErrLiveImportRunning) {
		t.Fatal(err)
	}
	var udpCh, httpCh int64
	waitFor(t, 10*time.Second, "imported channels", func() bool {
		page, err := ls.cat.AdminChannels(ctx, model.AdminLiveChannelQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Items {
			switch c.Name {
			case "Heim Multicast":
				udpCh = c.ID
			case "Heim Anderes Geraet":
				httpCh = c.ID
			}
		}
		return udpCh != 0 && httpCh != 0
	})
	if ts, err := ls.cat.Targets(ctx, httpCh); err != nil || len(ts) != 1 || ts[0].State != "local_not_allowed" {
		t.Fatalf("other device: %+v %v", ts, err)
	}
	if ts, err := ls.cat.Targets(ctx, udpCh); err != nil || len(ts) != 1 || ts[0].State == "local_not_allowed" || ts[0].UDP == nil {
		t.Fatalf("group: %+v %v", ts, err)
	}

	// The overview counts the target and names the network mode and the interfaces (LA-01).
	var ov gen.LiveOverview
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/overview", "p18", "", nil), &ov)
	if ov.Counts.LocalTargets == nil || *ov.Counts.LocalTargets != 1 || ov.Counts.LocalTargetSources == nil || *ov.Counts.LocalTargetSources != 1 ||
		ov.Network == nil || ov.Network.Mode != gen.LiveNetworkModeBridge || ov.Network.MulticastSuspectMissing || !hasInterface(ov.Network.Interfaces, "lo") {
		b, _ := json.Marshal(ov)
		t.Errorf("overview %s", b)
	}

	// Watch the group: a session, segments.
	rec = send(t, h, http.MethodPost, BasePath+"/live/sessions", "p18", fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, udpCh), nil)
	var sess gen.LiveSession
	decode(t, rec, &sess)
	if rec.Code != http.StatusCreated {
		t.Fatalf("createLiveSession: %d %s", rec.Code, rec.Body.String())
	}
	s := &simLive{h: h}
	base, segs := s.waitLive(t, sess, "p18")
	seg := sendPlain(t, h, base+segs[len(segs)-1], map[string]string{"Range": "bytes=0-187"})
	if seg.Code != http.StatusPartialContent || seg.Body.Len() != 188 || seg.Body.Bytes()[0] != 0x47 {
		t.Fatalf("segment: %d %d", seg.Code, seg.Body.Len())
	}
	var ingests []gen.LiveIngest
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/ingests", "p18", "", nil), &ingests)
	if len(ingests) != 1 || ingests[0].ChannelId != udpCh || ingests[0].Source == nil || ingests[0].Source.Site == nil ||
		*ingests[0].Source.Site != "udp://"+netip.AddrPortFrom(heimnetzGroup, port).String() {
		t.Errorf("ingests %+v", ingests)
	}

	// Checklist item 2: the channel on the other device is never connected.
	accepted := sim.TCP().Accepted
	rec = send(t, h, http.MethodPost, BasePath+"/live/sessions/"+sess.Id+"/tune", "pg18", fmt.Sprintf(`{"channelId":%d}`, httpCh), nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("tune on another profile's session: %d", rec.Code)
	}
	rec = send(t, h, http.MethodPost, BasePath+"/live/sessions", "pg18", fmt.Sprintf(`{"channelId":%d,"capabilities":`+
		`{"video":["h264"],"audio":["aac"],"hls":"mse"}}`, httpCh), nil)
	var refused gen.LiveSession
	decode(t, rec, &refused)
	if rec.Code != http.StatusCreated || refused.State != gen.LiveSessionStateStartFailed || refused.StartError == nil ||
		refused.StartError.Code != gen.LiveChannelNotPermitted || refused.Channel == nil ||
		refused.Channel.State != gen.LiveChannelStateNotPermitted {
		t.Errorf("session on the other device: %d %s", rec.Code, rec.Body.String())
	}
	if n := sim.TCP().Accepted - accepted; n != 0 {
		t.Errorf("%d connections to the device that is no confirmed target", n)
	}

	// T-29: revoking the target ends the stream within 5 s; the session is no longer live.
	rec = send(t, h, http.MethodPatch, fmt.Sprintf("%s/admin/live/sources/%d?confirm=1", BasePath, src.Id), "p18", `{"localTargets":[]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	t0 := time.Now()
	waitFor(t, 5*time.Second, "stream ended after the revocation", func() bool {
		var in []gen.LiveIngest
		decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/ingests", "p18", "", nil), &in)
		return len(in) == 0
	})
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("stream ended after %v", d)
	}
	if ts, err := ls.cat.Targets(ctx, udpCh); err != nil || len(ts) != 1 || ts[0].State != "local_not_allowed" {
		t.Errorf("group after the revocation: %+v %v", ts, err)
	}
	if b := sender.Stats().Back; b != 0 {
		t.Errorf("the receiver sent %d datagrams", b)
	}

	// The log of the administration has the confirmation and the revocation with port and
	// administrator (A-11), and the end of the stream names the reason.
	var evs gen.LiveEventPage
	decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/events?kind=net_target_confirmed&kind=net_target_revoked&kind=ingest_ended", "p18", "", nil), &evs)
	kinds := map[string]gen.LiveEvent{}
	for _, e := range evs.Items {
		kinds[e.Kind] = e
	}
	for _, k := range []string{"net_target_confirmed", "net_target_revoked"} {
		e, ok := kinds[k]
		if !ok || e.Host == nil || *e.Host != heimnetzGroup.String() || e.Port == nil || *e.Port != int(port) ||
			e.AccountEmail == nil || *e.AccountEmail != pf.f.Account.Email {
			b, _ := json.Marshal(evs)
			t.Errorf("%s in the log: %s", k, b)
		}
	}
	waitFor(t, 5*time.Second, "end of the stream in the log", func() bool {
		decode(t, send(t, h, http.MethodGet, BasePath+"/admin/live/events?kind=ingest_ended", "p18", "", nil), &evs)
		for _, e := range evs.Items {
			if e.ChannelId != nil && *e.ChannelId == udpCh && e.Code != nil && *e.Code == "local_not_allowed" {
				return true
			}
		}
		return false
	})
	if strings.Contains(rec.Body.String(), *res.ConfirmToken) {
		t.Error("the answer carries the confirm token")
	}
}

func hasInterface(list []gen.LiveNetInterface, name string) bool {
	for _, i := range list {
		if i.Name == name {
			return true
		}
	}
	return false
}

// waitFor waits until cond holds, at most d.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("not within %v: %s", d, what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
