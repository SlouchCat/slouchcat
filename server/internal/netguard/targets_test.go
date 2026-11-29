package netguard

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// target is a fixed target over TCP, udpTarget one over UDP.
func target(prefix string, first, last uint16) Target {
	return Target{Proto: ProtoTCP, Prefix: netip.MustParsePrefix(prefix), Ports: Ports{First: first, Last: last}}
}

func udpTarget(prefix string, first, last uint16) Target {
	t := target(prefix, first, last)
	t.Proto = ProtoUDP
	return t
}

// AK-L-230 (stage H half, security 4.5): a fixed target lets exactly its addresses and ports
// through; every other local address stays refused, and a target never opens the classes that
// are never confirmable, the server's own addresses or, over TCP, a multicast group.
func TestGuardFixedTargets(t *testing.T) {
	g := NewGuard(Rules{Targets: []Target{
		target("192.168.1.20/32", 9981, 9981),
		target("10.0.0.16/28", 5000, 5015),
		udpTarget("239.1.1.0/28", 5000, 5000),
		target("239.2.2.0/28", 5000, 5000), // a group over TCP: neither a dial nor a group
		// never confirmable: dropped or overruled by Check
		target("127.0.0.1/32", 8096, 8096),
		target("169.254.169.254/32", 80, 80),
		target("0.0.0.0/32", 80, 80),
		target("::1/128", 80, 80),
		target("fd00:ec2::254/128", 80, 80),
		// wider than the limits: dropped
		target("192.168.0.0/16", 80, 80),
		target("10.0.1.1/32", 1, 1000),
		// malformed: dropped
		target("10.0.2.1/28", 80, 80),
		target("10.0.3.1/32", 0, 0),
	}})
	g.own = append(g.own, netip.MustParseAddr("10.0.0.17"))
	for addr, ok := range map[string]bool{
		"192.168.1.20:9981":          true,
		"[::ffff:192.168.1.20]:9981": true,
		"192.168.1.20:22":            false,
		"192.168.1.21:9981":          false,
		"192.168.1.1:80":             false,
		"10.0.0.16:5000":             true,
		"10.0.0.31:5015":             true,
		"10.0.0.32:5000":             false,
		"10.0.0.18:5016":             false,
		"10.0.0.17:5000":             false, // own address inside a target
		"239.1.1.1:5000":             false, // a group is never a TCP target
		"127.0.0.1:8096":             false,
		"169.254.169.254:80":         false,
		"0.0.0.0:80":                 false,
		"[::1]:80":                   false,
		"[fd00:ec2::254]:80":         false,
		"192.168.5.5:80":             false,
		"10.0.1.1:80":                false,
		"10.0.2.1:80":                false,
		"10.0.3.1:80":                false,
		"172.17.0.1:2375":            false,
		"203.0.113.5:80":             true,
	} {
		err := g.Check(netip.MustParseAddrPort(addr))
		if (err == nil) != ok {
			t.Errorf("Check(%s) = %v, want allowed %v", addr, err, ok)
		}
		if err != nil && !errors.Is(err, ErrRefused) {
			t.Errorf("Check(%s) = %v, not ErrRefused", addr, err)
		}
	}
	for group, ok := range map[string]bool{
		"239.1.1.1:5000":    true,
		"239.1.1.15:5000":   true,
		"239.1.1.16:5000":   false,
		"239.1.1.1:5001":    false,
		"224.0.0.251:5000":  false,
		"239.2.2.1:5000":    false, // a group target over TCP joins nothing
		"192.168.1.20:9981": false,
	} {
		if err := g.CheckGroup(netip.MustParseAddrPort(group)); (err == nil) != ok {
			t.Errorf("CheckGroup(%s) = %v, want allowed %v", group, err, ok)
		}
	}
	// A guard without targets is the guard of stage 1a: public only.
	empty := NewGuard(Rules{})
	if err := empty.Check(netip.MustParseAddrPort("192.168.1.20:9981")); !errors.Is(err, ErrRefused) {
		t.Errorf("guard without targets: %v", err)
	}
}

// SM-11, R-5: in network mode "host" the IPv6 prefixes of the host's interfaces are local: a
// global address in them is reached only as a fixed target, the host's own address never.
func TestGuardHostNetwork(t *testing.T) {
	g := &Guard{
		own:      []netip.Addr{netip.MustParseAddr("2001:db8:5b8c::77")},
		hostNets: []netip.Prefix{netip.MustParsePrefix("2001:db8:5b8c::/64")},
		targets:  []Target{target("2001:db8:5b8c::20/128", 9981, 9981)},
	}
	for addr, ok := range map[string]bool{
		"[2001:db8:5b8c::20]:9981": true,
		"[2001:db8:5b8c::21]:9981": false,
		"[2001:db8:5b8c::77]:9981": false,
		"[2001:db8:ffff::1]:443":   true,
	} {
		if err := g.Check(netip.MustParseAddrPort(addr)); (err == nil) != ok {
			t.Errorf("Check(%s) = %v, want allowed %v", addr, err, ok)
		}
	}
	h := NewGuard(Rules{HostNetwork: true})
	if slices.ContainsFunc(h.hostNets, func(p netip.Prefix) bool { return p.Contains(netip.IPv6Loopback()) }) {
		t.Errorf("host prefixes %v contain loopback", h.hostNets)
	}
	if b := NewGuard(Rules{}); len(b.hostNets) != 0 {
		t.Errorf("bridge mode has host prefixes %v", b.hostNets)
	}
}

// AK-L-352 (netguard part), security 4.4 and 4.5, A-6: what the administrator may confirm, and
// why not.
func TestConfirmable(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("::1/128")}},
		{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("172.17.0.2/16"), netip.MustParsePrefix("fd12:3456::2/64")}},
		{Name: "eth1", Prefixes: []netip.Prefix{netip.MustParsePrefix("10.9.0.2/30")}},
	}
	gateways := []netip.Addr{netip.MustParseAddr("172.17.0.1"), netip.MustParseAddr("192.168.1.1"),
		netip.MustParseAddr("fd99::1")}
	for _, c := range []struct {
		t    Target
		want Reason
	}{
		{target("192.168.1.20/32", 9981, 9981), ""},
		{target("::ffff:192.168.1.20/128", 9981, 9981), ""},
		{target("192.168.1.20/32", 9981, 9996), ""},
		{target("192.168.1.16/28", 9981, 9981), ""},
		{target("fd00::10/124", 80, 80), ""},
		{target("100.64.0.5/32", 80, 80), ""},
		{target("192.0.0.8/32", 80, 80), ""},
		{udpTarget("239.1.1.0/28", 5000, 5000), ""},
		{udpTarget("ff05::1:3/128", 5000, 5000), ""},
		{udpTarget("192.168.1.20/32", 5000, 5015), ""},
		{udpTarget("192.168.1.20/32", 1024, 1024), ""},
		// S4: a group only over UDP, UDP only from port 1024, no other protocol
		{target("239.1.1.0/28", 5000, 5000), ReasonMulticast},
		{target("ff05::1:3/128", 5000, 5000), ReasonMulticast},
		{udpTarget("192.168.1.20/32", 1023, 1023), ReasonPrivileged},
		{udpTarget("192.168.1.20/32", 1020, 1030), ReasonPrivileged},
		{udpTarget("239.1.1.1/32", 53, 53), ReasonPrivileged},
		{Target{Proto: "rtp", Prefix: netip.MustParsePrefix("192.168.1.20/32"), Ports: Ports{5000, 5000}}, ReasonInvalid},
		{Target{Prefix: netip.MustParsePrefix("192.168.1.20/32"), Ports: Ports{5000, 5000}}, ReasonInvalid},
		// a gateway as a single address and port in network mode host (warning in the dialog)
		{target("172.17.0.1/32", 2375, 2375), ""},
		{target("192.168.1.1/32", 80, 80), ""},
		{target("172.17.0.1/32", 2375, 2376), ReasonGateway},
		{target("192.168.1.0/28", 9981, 9981), ReasonGateway},
		{target("10.0.0.240/28", 9981, 9981), ReasonGateway}, // .254 in it (A-6)
		{target("10.0.0.0/28", 9981, 9981), ReasonGateway},   // .1 in it (A-6)
		{target("fd99::/124", 80, 80), ReasonGateway},
		{target("192.168.1.0/24", 9981, 9981), ReasonTooWide},
		{target("192.168.1.20/32", 9981, 10000), ReasonTooWide},
		{target("fd00::/64", 80, 80), ReasonTooWide},
		{target("172.17.0.0/16", 80, 80), ReasonOwnNetwork},
		{target("172.17.0.2/32", 80, 80), ReasonOwnAddress},
		{target("fd12:3456::2/128", 80, 80), ReasonOwnAddress},
		{target("10.9.0.0/30", 80, 80), ReasonOwnNetwork},
		{target("10.9.0.2/32", 80, 80), ReasonOwnAddress},
		{target("127.0.0.1/32", 8096, 8096), ReasonLoopback},
		{target("::1/128", 80, 80), ReasonLoopback},
		{target("0.0.0.0/32", 80, 80), ReasonUnspec},
		{target("::/128", 80, 80), ReasonUnspec},
		{target("0.1.2.3/32", 80, 80), ReasonUnspec},
		{target("64:ff9b::c0a8:101/128", 80, 80), ReasonReserved},
		{target("2001:0:4136:e378:8000:63bf:3fff:fdd2/128", 80, 80), ReasonReserved},
		{target("240.0.0.1/32", 80, 80), ReasonReserved},
		{target("255.255.255.255/32", 80, 80), ReasonReserved},
		{target("169.254.169.254/32", 80, 80), ReasonLinkLocal},
		{target("fe80::1/128", 80, 80), ReasonLinkLocal},
		{target("fd00:ec2::254/128", 80, 80), ReasonLinkLocal},
		{udpTarget("224.0.0.251/32", 5353, 5353), ReasonMulticast},
		{udpTarget("ff02::fb/128", 5353, 5353), ReasonMulticast},
		{target("8.8.8.8/32", 53, 53), ReasonPublic},
		{target("203.0.113.0/28", 80, 80), ReasonPublic},
		// every address of a range is checked, not only the first and the last
		{target("fd00:ec2::250/124", 80, 80), ReasonLinkLocal},
		{target("192.168.1.20/28", 80, 80), ReasonInvalid},
		{target("192.168.1.20/32", 0, 0), ReasonInvalid},
		{target("192.168.1.20/32", 90, 80), ReasonInvalid},
		{Target{}, ReasonInvalid},
	} {
		if got := confirmable(c.t, Env{Gateways: gateways, Interfaces: ifs, HostNetwork: true}); got != c.want {
			t.Errorf("confirmable(%v %v) = %q, want %q", c.t.Prefix, c.t.Ports, got, c.want)
		}
	}
	if got := Confirmable(ProtoTCP, netip.MustParsePrefix("127.0.0.1/32"), Ports{80, 80}, Env{}); got != ReasonLoopback {
		t.Errorf("Confirmable(loopback) = %q", got)
	}
}

// S5 of the review of stage H: in the bridge network of a container the networks of its
// interfaces are container networks (other containers, the Docker host as their gateway): no
// target may touch one, not even the gateway as a single address with a single port.
func TestConfirmableBridge(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}},
		{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("172.17.0.2/16"), netip.MustParsePrefix("fd12:3456::2/64"),
			netip.MustParsePrefix("fe80::42:acff:fe11:2/64")}},
	}
	env := Env{Gateways: []netip.Addr{netip.MustParseAddr("172.17.0.1")}, Interfaces: ifs}
	for _, c := range []struct {
		t    Target
		want Reason
	}{
		{target("172.17.0.1/32", 2375, 2375), ReasonOwnNetwork},
		{target("172.17.0.3/32", 80, 80), ReasonOwnNetwork},
		{target("172.17.5.16/28", 80, 80), ReasonOwnNetwork},
		{target("fd12:3456::20/128", 80, 80), ReasonOwnNetwork},
		{target("192.168.1.20/32", 9981, 9981), ""},
		{target("fd99::20/128", 80, 80), ""},
		{udpTarget("239.1.1.1/32", 5000, 5000), ""},
	} {
		if got := confirmable(c.t, env); got != c.want {
			t.Errorf("bridge: confirmable(%v %v) = %q, want %q", c.t.Prefix, c.t.Ports, got, c.want)
		}
	}
}

func TestValidGroup(t *testing.T) {
	for a, ok := range map[string]bool{
		"239.1.1.1": true, "224.0.1.1": true, "224.0.0.1": false, "224.0.0.251": false,
		"ff05::1:3": true, "ff0e::1": true, "ff02::1": false, "ff02::fb": false,
		// scope 0, 1 and 2 never, also with the flags of a transient or prefix-based group
		"ff00::1": false, "ff01::1": false, "ff11::1": false, "ff12::1": false, "ff32::1": false,
		"ff15::1": true, "ff3e::1": true, "ff18::1": true,
		"192.168.1.20": false, "::ffff:239.1.1.1": true,
	} {
		if got := ValidGroup(netip.MustParseAddr(a)); got != ok {
			t.Errorf("ValidGroup(%s) = %v, want %v", a, got, ok)
		}
	}
}

func TestGateways(t *testing.T) {
	route := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t600\t00FFFFFF\t0\t0\t0\n" +
		"eth1\t00000000\t0100000A\t0001\t0\t0\t600\t00000000\t0\t0\t0\n" + // no RTF_GATEWAY
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t700\t00000000\t0\t0\t0\n"
	if got := parseRoute(strings.NewReader(route)); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("192.168.1.1")}) {
		t.Errorf("parseRoute = %v", got)
	}
	v6 := "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000002 00000000 00000003 eth0\n" +
		"20010db8000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n" +
		"broken line\n"
	if got := parseIPv6Route(strings.NewReader(v6)); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("fe80::1")}) {
		t.Errorf("parseIPv6Route = %v", got)
	}
	if _, err := Gateways(); err != nil {
		t.Errorf("Gateways: %v", err)
	}
}

func TestInterfaces(t *testing.T) {
	ifs, err := Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(ifs, func(i Interface) bool {
		return i.Loopback && slices.Contains(i.Prefixes, netip.MustParsePrefix("127.0.0.1/8"))
	}) {
		t.Errorf("no loopback interface with 127.0.0.1/8 in %v", ifs)
	}
}

// In network mode "host" or "own" the network of the server's interface is the household's LAN,
// not a container network: a device in it, a small network of it and a range of ports stay
// confirmable; only the whole network, the own address and a network or range with the gateway
// are refused (the overlap rule of S5 holds in the bridge network only).
func TestConfirmableHostNetworkLAN(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}},
		{Name: "eth0", Up: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.5/24"), netip.MustParsePrefix("fd12:3456::5/64")}},
	}
	gw := netip.MustParseAddr("192.168.1.1")
	for _, mode := range []bool{true, false} {
		env := Env{Gateways: []netip.Addr{gw}, Interfaces: ifs, HostNetwork: mode}
		for _, c := range []struct {
			t          Target
			host, brid Reason
		}{
			{target("192.168.1.20/32", 9981, 9981), "", ReasonOwnNetwork},
			{target("192.168.1.20/32", 5000, 5015), "", ReasonOwnNetwork},
			{target("192.168.1.16/28", 9981, 9981), "", ReasonOwnNetwork},
			{target("fd12:3456::20/128", 80, 80), "", ReasonOwnNetwork},
			{target("192.168.1.5/32", 80, 80), ReasonOwnAddress, ReasonOwnAddress},
			{target("192.168.1.0/24", 80, 80), ReasonOwnNetwork, ReasonOwnNetwork},
			{target("192.168.1.0/28", 80, 80), ReasonOwnAddress, ReasonOwnAddress}, // holds .5
			{target("192.168.1.1/32", 80, 81), ReasonGateway, ReasonOwnNetwork},
		} {
			want := c.brid
			if mode {
				want = c.host
			}
			if got := confirmable(c.t, env); got != want {
				t.Errorf("host network %v: confirmable(%v %v) = %q, want %q", mode, c.t.Prefix, c.t.Ports, got, want)
			}
		}
	}
}

// S2 of the review of stage H: in network mode "host" or "own" the household's IPv6 networks are
// the prefixes of the interfaces and the on-link routes; a /128 is widened to its /64; link-local,
// multicast, loopback and routes over a gateway are no such network.
func TestHostPrefixes(t *testing.T) {
	routes := "20010db8000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000258 00000001 00000000 00000001 eth0\n" +
		"20010db8000100000000000000000000 30 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n" +
		"20010db8000200000000000000000005 80 00000000000000000000000000000000 00 00000000000000000000000000000000 00000000 00000001 00000000 80200001 eth0\n" +
		"00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000002 00000000 00000003 eth0\n" +
		"20010db8000900000000000000000000 40 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000002 00000000 00000003 eth0\n" +
		"fe800000000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n" +
		"ff000000000000000000000000000000 08 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n" +
		"20010db8000300000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 lo\n" +
		"20010db8000400000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 ffffffff 00000001 00000000 00200200 eth0\n"
	got := parseIPv6OnLink(strings.NewReader(routes))
	want := []netip.Prefix{netip.MustParsePrefix("2001:db8::/64"), netip.MustParsePrefix("2001:db8:1::/48"),
		netip.MustParsePrefix("2001:db8:2::5/128"), netip.MustParsePrefix("fe80::/64"), netip.MustParsePrefix("ff00::/8")}
	if !slices.Equal(got, want) {
		t.Errorf("parseIPv6OnLink = %v, want %v", got, want)
	}
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("::1/128")}},
		{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.5/24"), netip.MustParsePrefix("2001:db8:7::1d22/128"),
			netip.MustParsePrefix("2001:db8:8::5/64"), netip.MustParsePrefix("fe80::1/64")}},
	}
	hp := HostPrefixes(ifs)
	for _, p := range []string{"2001:db8:7::/64", "2001:db8:8::/64"} {
		if !slices.Contains(hp, netip.MustParsePrefix(p)) {
			t.Errorf("HostPrefixes %v without %s", hp, p)
		}
	}
	for _, p := range hp {
		if !p.Addr().Is6() || p.Bits() > 64 || p.Addr().IsLinkLocalUnicast() || p.Addr().IsMulticast() || p.Contains(netip.IPv6Loopback()) {
			t.Errorf("HostPrefixes holds %s", p)
		}
	}
}

// S3 of the review of stage H: a unicast sender passes Check and is neither a gateway nor in a
// container network; in network mode host the network of the listening interface is the
// household's.
func TestCheckSender(t *testing.T) {
	home := netip.MustParseAddr("192.168.1.20")
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}},
		{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.5/24")}},
		{Name: "docker0", Prefixes: []netip.Prefix{netip.MustParsePrefix("172.17.0.1/16")}},
	}
	targets := []Target{udpTarget("192.168.1.20/32", 5000, 5000), udpTarget("192.168.1.1/32", 5000, 5000),
		udpTarget("172.17.0.3/32", 5000, 5000)}
	host := &Guard{hostNet: true, targets: targets, ifs: ifs, gateways: []netip.Addr{netip.MustParseAddr("192.168.1.1")},
		own: []netip.Addr{netip.MustParseAddr("192.168.1.5"), netip.MustParseAddr("172.17.0.1")}}
	for addr, ok := range map[string]bool{
		"192.168.1.20:5000": true,
		"192.168.1.20:5001": false, // outside the target
		"192.168.1.1:5000":  false, // the router
		"172.17.0.3:5000":   false, // a container on docker0
		"192.168.1.21:5000": false,
		"203.0.113.5:5000":  false, // public: a UDP source is in the household's network
	} {
		if err := host.CheckSender(netip.MustParseAddrPort(addr), "eth0"); (err == nil) != ok {
			t.Errorf("host: CheckSender(%s) = %v, want allowed %v", addr, err, ok)
		}
	}
	if err := host.CheckSender(netip.AddrPortFrom(home, 5000), "eth1"); err == nil {
		t.Error("host: a sender in the network of another interface than the listening one passed")
	}
	bridge := &Guard{targets: targets, ifs: ifs[:2]}
	if err := bridge.CheckSender(netip.AddrPortFrom(home, 5000), "eth0"); err == nil {
		t.Error("bridge: a sender in the network of the container's interface passed")
	}
}

// S-small of the review of stage H: a guard reads its own addresses again every refreshEvery,
// so an address the server lost (or got) holds for at most that long.
func TestGuardRefreshesItsAddresses(t *testing.T) {
	a := netip.MustParseAddr("10.77.0.9")
	g := NewGuard(Rules{Targets: []Target{target("10.77.0.9/32", 80, 80)}})
	g.mu.Lock()
	g.own = append(g.own, a) // as if the server had this address when the guard was made
	g.mu.Unlock()
	if err := g.Check(netip.AddrPortFrom(a, 80)); err == nil {
		t.Fatal("own address passed")
	}
	g.mu.Lock()
	g.at = g.at.Add(-refreshEvery)
	g.mu.Unlock()
	if err := g.Check(netip.AddrPortFrom(a, 80)); err != nil {
		t.Errorf("after the refresh: %v", err)
	}
}

// S4 of the security review of stage H: a fixed target allows its protocol only. The sender of a
// UDP stream confirmed with its listening port opens no TCP connection to that device and port,
// and an HTTP device confirmed over TCP is no allowed UDP sender nor group; both rows together
// allow both.
func TestTargetProtocol(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}},
		{Name: "eth0", Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.5/24")}},
	}
	guard := func(targets ...Target) *Guard {
		g := &Guard{hostNet: true, ifs: ifs, own: []netip.Addr{netip.MustParseAddr("192.168.1.5")}}
		for _, t := range targets {
			if t, ok := normalize(t); ok {
				g.targets = append(g.targets, t)
			}
		}
		return g
	}
	camera := netip.MustParseAddrPort("192.168.1.50:5000")
	box := netip.MustParseAddrPort("192.168.1.20:9981")
	group := netip.MustParseAddrPort("239.1.1.1:5000")
	udp := guard(udpTarget("192.168.1.50/32", 5000, 5000), udpTarget("192.168.1.20/32", 9981, 9981), udpTarget("239.1.1.1/32", 5000, 5000))
	tcp := guard(target("192.168.1.50/32", 5000, 5000), target("192.168.1.20/32", 9981, 9981), target("239.1.1.1/32", 5000, 5000))
	both := guard(udpTarget("192.168.1.50/32", 5000, 5000), target("192.168.1.50/32", 5000, 5000))
	for _, c := range []struct {
		name string
		err  error
		ok   bool
	}{
		{"udp target, TCP dial to the sender", udp.Check(camera), false},
		{"udp target, TCP dial to the device", udp.Check(box), false},
		{"udp target, UDP sender", udp.CheckSender(camera, "eth0"), true},
		{"udp target, group", udp.CheckGroup(group), true},
		{"tcp target, TCP dial", tcp.Check(box), true},
		{"tcp target, TCP dial to the camera", tcp.Check(camera), true},
		{"tcp target, UDP sender", tcp.CheckSender(camera, "eth0"), false},
		{"tcp target, UDP sender of the device", tcp.CheckSender(box, "eth0"), false},
		{"tcp target, group", tcp.CheckGroup(group), false},
		{"both rows, TCP dial", both.Check(camera), true},
		{"both rows, UDP sender", both.CheckSender(camera, "eth0"), true},
	} {
		if (c.err == nil) != c.ok {
			t.Errorf("%s: %v, want allowed %v", c.name, c.err, c.ok)
		}
		if c.err != nil && !errors.Is(c.err, ErrRefused) {
			t.Errorf("%s: %v, not ErrRefused", c.name, c.err)
		}
	}
	// NewGuard drops a target without a known protocol: it allows nothing.
	g := NewGuard(Rules{Targets: []Target{{Prefix: netip.MustParsePrefix("192.168.1.20/32"), Ports: Ports{9981, 9981}}}})
	if len(g.targets) != 0 {
		t.Errorf("a target without a protocol was kept: %v", g.targets)
	}
	if !udpTarget("192.168.1.50/32", 5000, 5000).Contains(ProtoUDP, camera) || udpTarget("192.168.1.50/32", 5000, 5000).Contains(ProtoTCP, camera) {
		t.Error("Target.Contains ignores the protocol")
	}
}
