//go:build livetest

package catalog

import (
	"errors"
	"io"
	"net/netip"
	"net/url"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// TestEPGSourceInHomeNetwork (AK-L-367, H part, and the dialer of 09 3.2): the simulator stands in
// for a device at 192.168.1.20:9981 (netguard.MapTestTarget); the fetcher has the guard of the
// server with the target sensor behind it. An EPG file there loads only after its target was
// confirmed for this EPG source; the same target of a live source does not count. Another port,
// another device, loopback, the server itself, a redirect to another home address and an image of
// the file into the home network are refused with local_not_allowed and 0 connections; a change
// of the targets ends a running fetch with interrupted; the log names the resolved address.
func TestEPGSourceInHomeNetwork(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	l, err := livetest.ParseLoop("q-a", livetest.Synthetic(livetest.SynthOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "q-a", Loop: l}); err != nil {
		t.Fatal(err)
	}
	home := netip.MustParseAddrPort("192.168.1.20:9981")
	remove, err := netguard.MapTestTarget(home, netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	sensor := livetest.NewSensor(func(ap netip.AddrPort) bool { return ap != home })
	n := newNetHarness(t, func(_ *harness, o *Options) {
		o.Fetcher = NewHTTPFetcher(FetcherOptions{Next: sensor.Control(nil)})
		o.LocalTarget = LocalHost
	})
	epg := n.epgSource("Heimnetz")
	file := "http://" + home.String() + "/m3u/private-500.m3u"
	code := func(err error) string {
		var fe *FetchError
		if errors.As(err, &fe) {
			return fe.Code
		}
		return "no fetch error: " + errString(err)
	}
	// refused fetches rawURL for the EPG source and expects local_not_allowed with no connection
	// (accepted: the connections the simulator may still see, a redirect itself).
	refused := func(what, rawURL string, accepted int) {
		t.Helper()
		before := sim.TCP().Accepted
		resp, err := n.svc.FetchEPG(n.ctx, epg, EPGFetch{URL: rawURL, MaxBytes: 1 << 20})
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if code(err) != codeLocalNotAllowed {
			t.Errorf("%s: %s", what, code(err))
		}
		if got := sim.TCP().Accepted - before; got != accepted {
			t.Errorf("%s: %d connections", what, got)
		}
	}

	refused("without a target", file, 0)

	// The same target confirmed for a live source does not hold for the EPG source.
	res, err := n.resolve(home.Addr().String(), nil, int(home.Port()), nil)
	if err != nil || len(res.Addresses) != 1 {
		t.Fatalf("resolve %+v %v", res, err)
	}
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Liste"), URL: ptr(file),
		LocalTargets: &[]model.LiveNetTargetWrite{write(res, 0, "")}, AdminID: n.admin}); err != nil {
		t.Fatal(err)
	}
	refused("with the target of a live source", file, 0)
	u, _ := url.Parse(file)
	if blocked, hint := n.svc.BlockedEPGURL(nil, u); !blocked || hint == nil {
		t.Error("the save of the address without a target")
	}

	// Confirmed for the EPG source: the file loads, as it is (Accept-Encoding: identity).
	res, err = n.resolveEPG(epg, model.LiveNetProtoTCP, "tvheadend.home.invalid", nil, int(home.Port()))
	if err != nil || len(res.Addresses) != 1 {
		t.Fatalf("resolve for the EPG source %+v %v", res, err)
	}
	if err := n.saveEPG(epg, []model.LiveNetTargetWrite{write(res, 0, "")}); err != nil {
		t.Fatal(err)
	}
	resp, err := n.svc.FetchEPG(n.ctx, epg, EPGFetch{URL: file, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("confirmed: %v", err)
	}
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || len(b) == 0 {
		t.Fatalf("body %d %v", len(b), err)
	}
	if reqs := sim.Requests("/m3u/private-500.m3u"); len(reqs) == 0 || reqs[len(reqs)-1].Header.Get("Accept-Encoding") != "identity" {
		t.Errorf("request %+v", reqs)
	}

	refused("another port", "http://192.168.1.20:9982/m3u/private-500.m3u", 0)
	refused("another device", "http://192.168.1.21:9981/m3u/private-500.m3u", 0)
	refused("loopback", "http://"+sim.Addr()+"/m3u/private-500.m3u", 0)
	refused("the server on loopback", "http://127.0.0.1:8096/xmltv.xml", 0)
	if ifs, err := netguard.Interfaces(); err == nil {
		for _, i := range ifs {
			for _, p := range i.Prefixes {
				if a := p.Addr(); !i.Loopback && a.Is4() && !a.IsLinkLocalUnicast() {
					refused("the server itself "+a.String(), "http://"+netip.AddrPortFrom(a, 9981).String()+"/xmltv.xml", 0)
				}
			}
		}
	}
	refused("a redirect to another device", "http://"+home.String()+"/redirect/to?url="+
		url.QueryEscape("http://192.168.1.21:9981/m3u/private-500.m3u"), 1)
	refused("a redirect to loopback", "http://"+home.String()+"/redirect/to?url="+
		url.QueryEscape("http://"+sim.Addr()+"/m3u/private-500.m3u"), 1)

	// An image of the file (<icon src>) goes through the transport of no source: never home.
	before := sim.TCP().Accepted
	if _, err := n.svc.fetch.Get(n.ctx, Request{URL: "http://" + home.String() + "/logo/q-a.png", Accept: acceptImage}); code(err) != codeLocalNotAllowed {
		t.Errorf("image into the home network: %s", code(err))
	}
	if got := sim.TCP().Accepted - before; got != 0 {
		t.Errorf("image: %d connections", got)
	}

	// A change of the targets ends a running fetch, the body too; then the address is refused.
	resp, err = n.svc.FetchEPG(n.ctx, epg, EPGFetch{URL: "http://" + home.String() + "/ts/q-a", MaxBytes: 1 << 30})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, 188)); err != nil {
		t.Fatalf("first bytes: %v", err)
	}
	if err := n.saveEPG(epg, []model.LiveNetTargetWrite{}); err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if code(err) != codeInterrupted {
		t.Errorf("running fetch after the revocation: %s", code(err))
	}
	refused("after the revocation", file, 0)

	if c := sensor.Count(); c != 0 {
		t.Errorf("%d connections outside the confirmed target: %v", c, sensor.Attempts())
	}
	if n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND json_extract(detail, '$.epg_source_id') = ?
		AND json_extract(detail, '$.host') = '192.168.1.20' AND json_extract(detail, '$.hostname') = 'tvheadend.home.invalid'`, eventNetConfirmed, epg) != 1 ||
		n.count(`SELECT count(*) FROM live_stream_events WHERE kind = ? AND json_extract(detail, '$.epg_source_id') = ?`, eventNetRevoked, epg) != 1 {
		t.Error("log of the administration")
	}
}

// TestXtreamEPGWithSimulator: xmltv.php of an Xtream source in the home network goes through the
// transport and the fixed target of that source, with its credentials; without the target it is
// refused without a connection.
func TestXtreamEPGWithSimulator(t *testing.T) {
	sim, err := livetest.Start(livetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	home := netip.MustParseAddrPort("192.168.1.20:9981")
	remove, err := netguard.MapTestTarget(home, netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	sensor := livetest.NewSensor(func(ap netip.AddrPort) bool { return ap != home })
	n := newNetHarness(t, func(_ *harness, o *Options) {
		o.Fetcher = NewHTTPFetcher(FetcherOptions{Next: sensor.Control(nil)})
		o.LocalTarget = LocalHost
	})
	res, _ := n.resolve(home.Addr().String(), nil, int(home.Port()), nil)
	panel, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindXtream), Name: ptr("Panel"), URL: ptr("http://" + home.String()),
		Username: ptr(livetest.XtreamUser), Password: ptr(livetest.XtreamPass),
		LocalTargets: &[]model.LiveNetTargetWrite{write(res, 0, "")}, AdminID: n.admin})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := n.svc.FetchXtreamEPG(n.ctx, panel.ID, EPGFetch{MaxBytes: 1 << 20})
	var fe *FetchError
	switch {
	case err == nil:
		_ = resp.Body.Close()
	case !errors.As(err, &fe) || fe.Code != codeHTTPStatus:
		t.Fatalf("xmltv.php: %v", err) // the simulator may not serve xmltv.php: a status is a connection
	}
	reqs := sim.Requests("/xmltv.php")
	if len(reqs) != 1 {
		t.Fatalf("requests %+v", reqs)
	}
	if q, _ := url.ParseQuery(reqs[0].Query); q.Get("username") != livetest.XtreamUser || q.Get("password") != livetest.XtreamPass {
		t.Error("credentials of the input source")
	}
	if _, err := n.svc.FetchXtreamEPG(n.ctx, 999, EPGFetch{}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("unknown input source: %v", err)
	}
	if _, err := n.svc.UpdateSource(n.ctx, panel.ID, model.LiveSourceWrite{LocalTargets: &[]model.LiveNetTargetWrite{}, AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	before := sim.TCP().Accepted
	if _, err := n.svc.FetchXtreamEPG(n.ctx, panel.ID, EPGFetch{MaxBytes: 1 << 20}); !errors.As(err, &fe) || fe.Code != codeLocalNotAllowed {
		t.Errorf("without the target: %v", err)
	}
	if got := sim.TCP().Accepted - before; got != 0 || sensor.Count() != 0 {
		t.Errorf("%d connections, sensor %d", got, sensor.Count())
	}
}

func errString(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}
