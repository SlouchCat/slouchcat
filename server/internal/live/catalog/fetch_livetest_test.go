//go:build livetest

package catalog

import (
	"io"
	"net/netip"
	"net/url"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// AK-L-230 and AK-L-231 (stage H halves, SM-02): the fetcher has a transport per source and
// rule revision with a guard of the source's fixed targets. A list on a fixed target is fetched
// for its source only: another source, a request of no source (a logo) and the next revision
// without the target are refused there without a connection, and a redirect from the target to
// another local address is refused. A request of an older revision is refused once a newer one
// was made. A udp target at the list's address and port opens no TCP connection (S4).
func TestFetchPerSourceAndRevision(t *testing.T) {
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
	f := NewHTTPFetcher(FetcherOptions{Next: sensor.Control(nil)})
	rules := netguard.Rules{Targets: []netguard.Target{{Proto: netguard.ProtoTCP, Prefix: netip.PrefixFrom(home.Addr(), 32),
		Ports: netguard.Ports{First: home.Port(), Last: home.Port()}}}}
	udpRules := netguard.Rules{Targets: []netguard.Target{rules.Targets[0]}}
	udpRules.Targets[0].Proto = netguard.ProtoUDP
	list := "http://" + home.String() + "/m3u/valid-10000.m3u"
	get := func(s Scope, u string) error {
		resp, err := f.Get(t.Context(), Request{URL: u, Scope: s})
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		return err
	}
	a1 := Scope{SourceID: 1, RulesRev: 1, Rules: rules}
	if err := get(a1, list); err != nil {
		t.Fatalf("source with the target: %v", err)
	}
	if err := get(a1, list); err != nil {
		t.Fatalf("source with the target, second fetch: %v", err)
	}
	accepted := sim.TCP().Accepted
	for _, c := range []struct {
		name string
		s    Scope
		want string
	}{
		{"another source", Scope{SourceID: 2, RulesRev: 1}, codeLocalNotAllowed},
		{"no source", Scope{}, codeLocalNotAllowed},
		{"next revision", Scope{SourceID: 1, RulesRev: 2}, codeLocalNotAllowed},
		{"udp target (S4)", Scope{SourceID: 3, RulesRev: 1, Rules: udpRules}, codeLocalNotAllowed},
		{"revision before", a1, codeInterrupted},
	} {
		if code := fetchCode(get(c.s, list)); code != c.want {
			t.Errorf("%s: %s, want %s", c.name, code, c.want)
		}
	}
	if n := sim.TCP().Accepted - accepted; n != 0 {
		t.Errorf("%d connections for requests without the target", n)
	}
	a3 := Scope{SourceID: 1, RulesRev: 3, Rules: rules}
	for _, to := range []string{"http://192.168.1.1/x.m3u", "http://192.168.1.20:22/x.m3u", "http://127.0.0.1:8096/x.m3u"} {
		u := "http://" + home.String() + "/redirect/to?url=" + url.QueryEscape(to)
		if code := fetchCode(get(a3, u)); code != codeLocalNotAllowed {
			t.Errorf("redirect to %s: %s", to, code)
		}
	}
	f.Forget(1)
	if err := get(Scope{SourceID: 1, RulesRev: 1, Rules: rules}, list); err != nil {
		t.Errorf("after Forget, the source starts anew: %v", err)
	}
	if n := sensor.Count(); n != 0 {
		t.Errorf("%d connections to forbidden targets: %v", n, sensor.Attempts())
	}
}
