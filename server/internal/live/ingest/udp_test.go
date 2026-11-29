package ingest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// The entry of a UDP channel (A-3): a group with an optional SSM sender, or a unicast port with
// an optional sender; ports from 1024; no names, paths, queries or passwords.
func TestParseUDPURL(t *testing.T) {
	g := netip.MustParseAddr("239.1.2.3")
	s := netip.MustParseAddr("192.168.1.20")
	for raw, want := range map[string]UDPTarget{
		"udp://@239.1.2.3:5000":                  {Group: g, Port: 5000},
		"udp://239.1.2.3:5000":                   {Group: g, Port: 5000},
		"rtp://@239.1.2.3:5000":                  {Group: g, Port: 5000},
		"udp://192.168.1.20@239.1.2.3:5000":      {Group: g, Sender: s, Port: 5000},
		"udp://@:5000":                           {Port: 5000},
		"udp://192.168.1.20@:1024":               {Sender: s, Port: 1024},
		"udp://@[ff0e::1234]:5000":               {Group: netip.MustParseAddr("ff0e::1234"), Port: 5000},
		"udp://2001%3Adb8%3A%3A5@[ff3e::1]:5000": {Group: netip.MustParseAddr("ff3e::1"), Sender: netip.MustParseAddr("2001:db8::5"), Port: 5000},
		"udp://@[::ffff:239.1.2.3]:5000":         {Group: g, Port: 5000},
		"udp://@239.1.2.3:5000/":                 {Group: g, Port: 5000},
		"udp://192.168.1.20:@239.1.2.3:5000":     {}, // a password
		"udp://@239.1.2.3:1023":                  {},
		"udp://@239.1.2.3":                       {},
		"udp://@239.1.2.3:0":                     {},
		"udp://@239.1.2.3:70000":                 {},
		"udp://@192.168.1.5:5000":                {}, // a unicast host: the interface decides
		"udp://@group.example.invalid:5000":      {},
		"udp://sender.example.invalid@:5000":     {},
		"udp://239.9.9.9@239.1.2.3:5000":         {}, // a group as sender
		"udp://0.0.0.0@:5000":                    {},
		"udp://@239.1.2.3:5000?pkt_size=1316":    {},
		"udp://@239.1.2.3:5000/x":                {},
		"udp://@239.1.2.3:5000#f":                {},
		"udp://2001%3Adb8%3A%3A5@239.1.2.3:5000": {}, // families differ
		"http://239.1.2.3:5000/":                 {},
	} {
		got, err := ParseUDPURL(mustURL(t, raw))
		if want == (UDPTarget{}) {
			if err == nil {
				t.Errorf("%s: accepted as %+v", raw, got)
			} else if strings.Contains(err.Error(), "192.168.1.20") {
				t.Errorf("%s: error names the sender: %v", raw, err)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", raw, got, err, want)
		}
	}
}

// AK-L-239 (port): NewUDP refuses a port under 1024, no interface, a sender that is a group,
// and opens nothing.
// New hands a udp or rtp target to the UDP receiver with the interface, bitrate and program of
// the target; the address must be one of ParseUDPURL (stage H, P6).
func TestNewChoosesUDPReceiver(t *testing.T) {
	for raw, want := range map[string]UDPTarget{
		"udp://@239.1.1.1:5000":             {Group: netip.MustParseAddr("239.1.1.1"), Port: 5000},
		"rtp://192.168.1.50@239.1.1.2:5002": {Group: netip.MustParseAddr("239.1.1.2"), Sender: netip.MustParseAddr("192.168.1.50"), Port: 5002},
		"udp://192.168.1.30@:5004":          {Sender: netip.MustParseAddr("192.168.1.30"), Port: 5004},
	} {
		r, err := New(nil, Target{URL: mustURL(t, raw), Interface: "eth0", Bitrate: 4_000_000, Program: 3}, Options{})
		u, ok := r.(*UDPReceiver)
		if err != nil || !ok {
			t.Fatalf("%s: %T %v", raw, r, err)
		}
		want.Interface, want.Bitrate, want.Program = "eth0", 4_000_000, 3
		if u.t != want {
			t.Errorf("%s: %+v, want %+v", raw, u.t, want)
		}
	}
	for _, raw := range []string{"udp://@239.1.1.1:53", "udp://@tv.example.invalid:5000", "rtp://@239.1.1.1:5000/x"} {
		if _, err := New(nil, Target{URL: mustURL(t, raw), Interface: "eth0"}, Options{}); CodeOf(err) != CodeInvalidTarget {
			t.Errorf("%s: %v, want invalid_target", raw, err)
		}
	}
}

func TestNewUDPRefuses(t *testing.T) {
	c := NewClient(Config{})
	defer c.Close()
	for name, tg := range map[string]UDPTarget{
		"port 1023":      {Port: 1023, Interface: "lo"},
		"port 0":         {Interface: "lo"},
		"no interface":   {Port: 5000},
		"group as group": {Group: netip.MustParseAddr("192.168.1.5"), Port: 5000, Interface: "lo"},
		"group sender":   {Sender: netip.MustParseAddr("239.1.1.1"), Port: 5000, Interface: "lo"},
		"negative rate":  {Port: 5000, Interface: "lo", Bitrate: -1},
	} {
		if _, err := NewUDP(c, tg, Options{}); CodeOf(err) != CodeInvalidTarget {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A-7: loopback is a listening interface only in the test build.
func TestLoopbackListenOnlyInTestBuild(t *testing.T) {
	_, err := chooseInterface("lo", false)
	if loopbackListen != (err == nil) {
		t.Errorf("loopback with loopbackListen %v: %v", loopbackListen, err)
	}
	if _, err := chooseInterface("", false); err == nil {
		t.Error("no interface accepted")
	}
	if _, err := chooseInterface("slouchcat-none0", false); err == nil {
		t.Error("unknown interface accepted")
	}
}

// Flood limit (security 4.10): twice the bitrate, at most 50 Mbit/s, one second saved, each
// datagram at least one TS packet; above it dropped.
func TestFloodLimit(t *testing.T) {
	now := time.Unix(0, 0)
	if l := newFloodLimit(0, now); l.rate != FloodCeiling {
		t.Errorf("unknown bitrate: %v B/s", l.rate)
	}
	if l := newFloodLimit(100_000_000, now); l.rate != FloodCeiling {
		t.Errorf("100 Mbit/s: %v B/s", l.rate)
	}
	l := newFloodLimit(4_000_000, now) // 2 × 4 Mbit/s = 1 MB/s
	if l.rate != 1_000_000 {
		t.Fatalf("rate %v", l.rate)
	}
	n := 0
	for l.allow(1316, now) {
		n++
	}
	if n != 1_000_000/1316 {
		t.Errorf("%d datagrams of a full bucket", n)
	}
	later := now.Add(1316 * time.Microsecond) // 1316 bytes at 1 MB/s on top of the rest under one datagram
	if !l.allow(1316, later) || l.allow(1316, later) {
		t.Error("refill of 1.316 ms is not one datagram")
	}
	l = newFloodLimit(4_000_000, now)
	tiny := 0
	for l.allow(1, now) {
		tiny++
	}
	if tiny != 1_000_000/188 {
		t.Errorf("%d tiny datagrams: each costs one TS packet", tiny)
	}
	l.setBitrate(1_000_000, now.Add(time.Hour))
	if l.rate != 250_000 || l.tokens > 250_000 {
		t.Errorf("after measuring: rate %v, tokens %v", l.rate, l.tokens)
	}
}

// AK-L-239 (sender, release semantics, A-3): a unicast datagram counts only from a local sender
// whose address with the listening port is a fixed target of the source; never from a public
// address, loopback, another device or port; a named sender narrows it further. A group takes
// any sender unless the entry names one.
func TestUDPSenderAllowed(t *testing.T) {
	home := netip.MustParseAddr("192.168.1.20")
	c := NewClient(Config{Rules: netguard.Rules{Targets: []netguard.Target{
		{Prefix: netip.PrefixFrom(home, 32), Ports: netguard.Ports{First: 5000, Last: 5000}},
	}}})
	defer c.Close()
	run := func(tg UDPTarget) *udpRun { return &udpRun{UDPReceiver: &UDPReceiver{c: c, t: tg}} }
	uni := run(UDPTarget{Port: 5000})
	for src, want := range map[string]bool{
		"192.168.1.20:41000":          true,
		"192.168.1.20:5000":           true,
		"192.168.1.21:41000":          false,
		"203.0.113.5:41000":           false,
		"127.0.0.1:41000":             false,
		"169.254.1.1:41000":           false,
		"[::ffff:192.168.1.20]:41000": true,
	} {
		if got := uni.allowed(netip.MustParseAddrPort(src)); got != want {
			t.Errorf("unicast from %s: %v", src, got)
		}
	}
	if run(UDPTarget{Port: 5001}).allowed(netip.MustParseAddrPort("192.168.1.20:41000")) {
		t.Error("unicast on a port outside the target")
	}
	named := run(UDPTarget{Port: 5000, Sender: netip.MustParseAddr("192.168.1.30")})
	if named.allowed(netip.MustParseAddrPort("192.168.1.20:41000")) {
		t.Error("named sender: another sender of the targets passed")
	}
	g := netip.MustParseAddr("239.1.1.1")
	if !run(UDPTarget{Group: g, Port: 5000}).allowed(netip.MustParseAddrPort("10.9.9.9:1")) {
		t.Error("group without a named sender refuses a sender")
	}
	ssm := run(UDPTarget{Group: g, Port: 5000, Sender: home})
	if ssm.allowed(netip.MustParseAddrPort("10.9.9.9:1")) || !ssm.allowed(netip.MustParseAddrPort("192.168.1.20:1")) {
		t.Error("SSM sender filter")
	}
}

// AK-L-043, AK-L-239 (security 4.10): the receiver never sends. Its files call no method that
// writes or sends, the socket type has none, and the group membership is the kernel's.
func TestUDPReceiverNeverWrites(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		base := filepath.Base(f)
		receiver := strings.HasPrefix(base, "udp") || strings.HasPrefix(base, "rtp") || strings.HasPrefix(base, "listen")
		if !receiver || strings.HasSuffix(base, "_test.go") {
			continue
		}
		checked++
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				name := sel.Sel.Name
				switch {
				case strings.HasPrefix(name, "Write"), name == "Send", name == "Sendto", name == "Sendmsg",
					name == "SendmsgN", name == "Sendmmsg", name == "SetMulticastLoopback", name == "SetMulticastTTL":
					t.Errorf("%s: %s: the UDP receiver must not send", fset.Position(sel.Pos()), name)
				}
			}
			return true
		})
	}
	if checked < 5 {
		t.Fatalf("only %d receiver files checked", checked)
	}
}
