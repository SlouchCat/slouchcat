//go:build livetest

package catalog

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// TestNetTargetsWithSimulator (AK-L-352 end to end, catalogue parts of AK-L-230, -231 and -235,
// AK-L-270): the simulator stands in for a device at 192.168.1.20:9981 (netguard.MapTestTarget);
// the fetcher has the guard of the server with the target sensor behind it. A source with that
// fixed target imports its list and its Xtream panel from there; a source without it is refused
// without a connection and its test names the address; the 500 entries on 10.0.0.1-250 get one
// state and two summary rows, never a connection; after the revocation the next import is
// refused without a connection.
func TestNetTargetsWithSimulator(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	for _, name := range []string{"q-a", "q-b"} {
		l, err := livetest.ParseLoop(name, livetest.Synthetic(livetest.SynthOptions{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := sim.AddChannel(livetest.Channel{Name: name, Loop: l}); err != nil {
			t.Fatal(err)
		}
	}
	home := netip.MustParseAddrPort("192.168.1.20:9981")
	remove, err := netguard.MapTestTarget(home, netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	sensor := livetest.NewSensor(func(ap netip.AddrPort) bool { return ap != home })
	f := NewHTTPFetcher(FetcherOptions{Next: sensor.Control(nil)})
	n := newNetHarness(t, func(_ *harness, o *Options) {
		o.Fetcher = f
		o.LocalTarget = LocalHost // the rule of the server: the simulator on loopback is local too
	})

	res, err := n.resolve(home.Addr().String(), nil, int(home.Port()), nil)
	if err != nil || len(res.Addresses) != 1 {
		t.Fatalf("resolve %+v %v", res, err)
	}
	list := "http://" + home.String() + "/m3u/private-500.m3u"
	src, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Heimnetz"), URL: ptr(list),
		LocalTargets: &[]model.LiveNetTargetWrite{write(res, 0, "")}, AdminID: n.admin})
	if err != nil {
		t.Fatal(err)
	}
	im := n.runImport(src.ID)
	if im.Outcome != "ok" || im.Counts["new"] != 500 || im.Counts["blockedLocal"] != 500 {
		t.Fatalf("import %+v", im)
	}
	s, _ := n.svc.Source(n.ctx, src.ID)
	// One row per /28 and port (contract 1.55.0): 10.0.0.1-250 on ports 1 and 2 are 16 networks.
	if len(s.LocalNotAllowed) != 32 || s.LocalNotAllowed[0].Network != "10.0.0.16/28" || s.LocalNotAllowed[0].Entries != 16 ||
		s.LocalNotAllowed[31].Network != "10.0.0.240/28" || s.LocalNotAllowed[31].Entries != 11 || len(s.LocalTargets) != 1 {
		t.Errorf("source %+v", s)
	}

	// An Xtream panel on the same device, with its own target: its requests use its transport.
	res, _ = n.resolve(home.Addr().String(), nil, int(home.Port()), nil)
	panel, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr("http://" + home.String()),
		Username: ptr(livetest.XtreamUser), Password: ptr(livetest.XtreamPass),
		LocalTargets: &[]model.LiveNetTargetWrite{write(res, 0, "")}, AdminID: n.admin})
	if err != nil {
		t.Fatal(err)
	}
	if im := n.runImport(panel.ID); im.Outcome != "ok" || im.Counts["new"] != 2 || im.Counts["blockedLocal"] != 0 {
		t.Errorf("panel %+v", im)
	}

	// Without the target: refused when saved and tested, no connection.
	accepted := sim.TCP().Accepted
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Ohne"), URL: ptr(list), AdminID: n.admin}); firstCode(err) != "url:local_not_allowed" {
		t.Errorf("without target: %s", firstCode(err))
	}
	// S4: a udp target at the same address and port is no target for the list.
	ru, err := n.resolveFor(0, model.LiveNetProtoUDP, home.Addr().String(), nil, int(home.Port()), nil)
	if err != nil || len(ru.Addresses) != 1 {
		t.Fatalf("resolve udp %+v %v", ru, err)
	}
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("UDP"), URL: ptr(list),
		LocalTargets: &[]model.LiveNetTargetWrite{write(ru, 0, "")}, AdminID: n.admin}); firstCode(err) != "url:local_not_allowed" {
		t.Errorf("with a udp target: %s", firstCode(err))
	}
	tr, err := n.svc.TestSource(n.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(list), AdminID: n.admin})
	if err != nil || tr.Error != codeLocalNotAllowed || tr.LocalHint == nil || tr.LocalHint.Address != "192.168.1.20" || tr.LocalHint.Port != 9981 {
		t.Errorf("test without target: %+v %v", tr, err)
	}
	// Revoked: the next import is refused at the guard, before any connection.
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &[]model.LiveNetTargetWrite{}, AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if im := n.runImport(src.ID); im.Outcome != "failed" || im.Error != codeLocalNotAllowed {
		t.Errorf("after the revocation %+v", im)
	}
	if got := sim.TCP().Accepted - accepted; got != 0 {
		t.Errorf("%d connections without a target", got)
	}
	if c := sensor.Count(); c != 0 {
		t.Errorf("%d connections to targets outside the confirmed one: %v", c, sensor.Attempts())
	}
	if n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND detail LIKE '%"host":"192.168.1.20"%'`, eventNetConfirmed) != 2 ||
		n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ?`, eventNetRevoked) != 1 {
		t.Error("log of the administration")
	}
}

// TestProbeUDPWithSimulator: «Senderquelle testen» of a confirmed multicast entry receives it on
// the listening interface of the source (loopback in the test build, A-7) and reports the stream;
// a group outside the targets is local_not_allowed and the sender sees no member join from the
// probe (P6).
func TestProbeUDPWithSimulator(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	l, err := livetest.ParseLoop("u", livetest.Synthetic(livetest.SynthOptions{GOP: time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "u", Loop: l}); err != nil {
		t.Fatal(err)
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := c.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	_ = c.Close()
	group := netip.AddrFrom4([4]byte{239, 255, 78, 1})
	s, err := sim.StartUDP(livetest.UDPOptions{Channel: "u", To: netip.AddrPortFrom(group, port), Interface: "lo"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	rules := netguard.Rules{Targets: []netguard.Target{{Proto: netguard.ProtoUDP, Prefix: netip.PrefixFrom(group, 32), Ports: netguard.Ports{First: port, Last: port}}}}
	target := func(g netip.Addr) Target {
		raw := "udp://@" + netip.AddrPortFrom(g, port).String()
		return Target{URL: secretURL(raw), Scheme: schemeUDP, UDP: &UDPTarget{Group: g, Port: port}, ListenInterface: "lo", Rules: rules}
	}
	res, err := NewStreamProber(nil).Probe(context.Background(), target(group))
	if err != nil || !res.Reachable || res.Code != "" || res.Params == nil || res.Params.VideoCodec == "" || res.FirstFrameMs == nil {
		t.Fatalf("confirmed group: %+v %v", res, err)
	}
	res, err = NewStreamProber(nil).Probe(context.Background(), target(netip.AddrFrom4([4]byte{239, 255, 78, 2})))
	if err != nil || res.Reachable || res.Code != codeLocalNotAllowed {
		t.Errorf("group outside the targets: %+v %v", res, err)
	}
	noIf := target(group)
	noIf.ListenInterface = ""
	if res, err := NewStreamProber(nil).Probe(context.Background(), noIf); err != nil || res.Reachable || res.Code != "invalid_target" {
		t.Errorf("without a listening interface: %+v %v", res, err)
	}
	if b := s.Stats().Back; b != 0 {
		t.Errorf("the probe sent %d datagrams", b)
	}
}
