//go:build livetest

package ingest

import (
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// home is the fixed target of the acceptance tests (17 8.1), mapped to the simulator.
var home = netip.MustParseAddrPort("192.168.1.20:9981")

// mapHome makes the simulator of e stand in for home and lets the sensor accept home.
func (e *env) mapHome(t *testing.T) {
	t.Helper()
	remove, err := netguard.MapTestTarget(home, netip.MustParseAddrPort(e.sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	e.allow[home] = true
}

func homeRules() netguard.Rules {
	return netguard.Rules{Targets: []netguard.Target{{Proto: netguard.ProtoTCP, Prefix: netip.PrefixFrom(home.Addr(), 32),
		Ports: netguard.Ports{First: home.Port(), Last: home.Port()}}}}
}

func homeURL(path string) string { return "http://" + home.String() + path }

// AK-L-230 (stage H half, security 4.5, SM-01): a fixed target reaches itself, its redirects,
// sublists and segments inside it, and nothing else: no connection to :22 of the same device,
// the router, the server's own 127.0.0.1:8096, the metadata address or the Docker socket on
// 172.17.0.1:2375, neither as a channel nor as a redirect, a variant, a segment or a key.
func TestFixedTargetReachesOnlyItself(t *testing.T) {
	e := newEnv(t, 8)
	e.mapHome(t)
	c := e.client(t, Config{Rules: homeRules()})
	for _, raw := range []string{homeURL("/ts/a"), homeURL("/hls/a/index.m3u8"), homeURL("/redirect/2/ts/a")} {
		if err, ran := receive(t, c, target(t, raw), Options{}, newHub(t), 0); !ran {
			t.Errorf("%s inside the fixed target not running: %v", raw, err)
		}
	}
	forbidden := append([]string{
		"http://192.168.1.20:22/live.ts", "http://192.168.1.20:9982/live.ts", "http://192.168.1.21:9981/live.ts",
		"http://192.168.1.1:80/live.ts", "http://127.0.0.1:8096/live.ts", "http://169.254.169.254:80/latest/meta-data/",
		"http://172.17.0.1:2375/live.ts",
	}, livetest.Forbidden...)
	before := e.sim.TCP().Accepted
	for _, raw := range forbidden {
		err, _ := receive(t, c, target(t, raw), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
		wantCode(t, raw, err, CodeLocalNotAllowed)
	}
	if n := e.sim.TCP().Accepted - before; n != 0 {
		t.Errorf("%d connections to the simulator for forbidden targets", n)
	}
	for _, f := range forbidden {
		raw := homeURL("/redirect/to?url=" + url.QueryEscape(f))
		err, _ := receive(t, c, target(t, raw), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
		wantCode(t, "redirect from the fixed target to "+f, err, CodeLocalNotAllowed)
	}
	for _, name := range []string{"forbidden-segment", "redirect-segment", "forbidden-variant"} {
		err, _ := receive(t, c, target(t, homeURL("/hls/hostile/"+name+".m3u8")), Options{FirstByte: 3 * time.Second}, newHub(t), 0)
		wantCode(t, name+" from the fixed target", err, CodeLocalNotAllowed)
	}
	err, _ := receive(t, c, target(t, homeURL("/hls/hostile/forbidden-key.m3u8")), Options{FirstByte: 3 * time.Second}, newHub(t), 0)
	wantCode(t, "forbidden-key from the fixed target", err, CodeUnsupported)
	e.noForbidden(t)
}

// AK-L-231 (stage H half, SM-02, BD-06): the transport is the source's and the rule
// revision's. After source a fetched from its fixed target, source b without the target is
// refused there without a connection, also while a's connection is idle in a's pool; the next
// revision of a without the target is refused as well.
func TestFixedTargetTransportPerSource(t *testing.T) {
	e := newEnv(t, 8)
	e.mapHome(t)
	a := e.client(t, Config{Rules: homeRules()})
	b := e.client(t, Config{})
	if a.tr == b.tr {
		t.Fatal("two sources share one transport")
	}
	if _, ran := receive(t, a, target(t, homeURL("/ts/a")), Options{}, newHub(t), 200*time.Millisecond); !ran {
		t.Fatal("source a not running on its fixed target")
	}
	accepted := e.sim.TCP().Accepted
	err, _ := receive(t, b, target(t, homeURL("/ts/a")), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
	wantCode(t, "source b on a's target", err, CodeLocalNotAllowed)
	rev2 := e.client(t, Config{})
	if rev2.tr == a.tr {
		t.Fatal("a new rule revision reuses the transport")
	}
	err, _ = receive(t, rev2, target(t, homeURL("/ts/a")), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
	wantCode(t, "revision without the target", err, CodeLocalNotAllowed)
	if n := e.sim.TCP().Accepted - accepted; n != 0 {
		t.Errorf("%d connections for sources without the target", n)
	}
	e.noForbidden(t)
}

// S4 of the security review of stage H: a fixed target allows its protocol only. The sender of a
// UDP stream confirmed at 192.168.1.20:9981 opens no TCP connection to that address and port: no
// channel, no HLS list reaches it, the simulator accepts nothing and the sensor, which here
// counts every attempt the guard lets through (home is not allowed), counts none.
func TestUDPTargetOpensNoTCP(t *testing.T) {
	e := newEnv(t, 8)
	remove, err := netguard.MapTestTarget(home, netip.MustParseAddrPort(e.sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	rules := homeRules()
	rules.Targets[0].Proto = netguard.ProtoUDP
	c := e.client(t, Config{Rules: rules})
	before := e.sim.TCP().Accepted
	for _, raw := range []string{homeURL("/ts/a"), homeURL("/hls/a/index.m3u8")} {
		err, _ := receive(t, c, target(t, raw), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
		wantCode(t, raw+" with a udp target", err, CodeLocalNotAllowed)
	}
	if n := e.sim.TCP().Accepted - before; n != 0 {
		t.Errorf("%d connections to the simulator through a udp target", n)
	}
	e.noForbidden(t)
}
