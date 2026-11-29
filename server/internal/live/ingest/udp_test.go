package ingest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// The entry of a UDP channel (A-3) in the forms of VLC and FFmpeg: a group with an optional SSM
// sender, or a unicast port with its sender (a bind address ignored); a query ignored; ports from
// 1024; no names, paths, fragments or passwords, no unicast without a sender (C1, C11).
func TestParseUDPURL(t *testing.T) {
	g := netip.MustParseAddr("239.1.2.3")
	s := netip.MustParseAddr("192.168.1.20")
	for raw, want := range map[string]UDPTarget{
		"udp://@239.1.2.3:5000":                                       {Group: g, Port: 5000},
		"udp://239.1.2.3:5000":                                        {Group: g, Port: 5000},
		"rtp://@239.1.2.3:5000":                                       {Group: g, Port: 5000},
		"udp://192.168.1.20@239.1.2.3:5000":                           {Group: g, Sender: s, Port: 5000},
		"udp://192.168.1.20@:1024":                                    {Sender: s, Port: 1024},
		"udp://192.168.1.20@192.168.1.5:5000":                         {Sender: s, Port: 5000}, // VLC: the bind address is ignored
		"udp://@239.1.2.3:5000?pkt_size=1316":                         {Group: g, Port: 5000},
		"rtp://@239.1.2.3:5000/?fifo_size=1000000&overrun_nonfatal=1": {Group: g, Port: 5000},
		"udp://192.168.1.20@:5000?localaddr=10.0.0.1":                 {Sender: s, Port: 5000},
		"udp://@:5000":                                                {}, // unicast without a sender
		"udp://@192.168.1.5:5000":                                     {}, // the same with a bind address
		"udp://@[ff12::1]:5000":                                       {}, // link-local scope
		"udp://@224.0.0.5:5000":                                       {}, // a control group
		"udp://@[ff0e::1234]:5000":                                    {Group: netip.MustParseAddr("ff0e::1234"), Port: 5000},
		"udp://2001%3Adb8%3A%3A5@[ff3e::1]:5000":                      {Group: netip.MustParseAddr("ff3e::1"), Sender: netip.MustParseAddr("2001:db8::5"), Port: 5000},
		"udp://@[::ffff:239.1.2.3]:5000":                              {Group: g, Port: 5000},
		"udp://@239.1.2.3:5000/":                                      {Group: g, Port: 5000},
		"udp://192.168.1.20:@239.1.2.3:5000":                          {}, // a password
		"udp://@239.1.2.3:1023":                                       {},
		"udp://@239.1.2.3":                                            {},
		"udp://@239.1.2.3:0":                                          {},
		"udp://@239.1.2.3:70000":                                      {},
		"udp://@group.example.invalid:5000":                           {},
		"udp://sender.example.invalid@:5000":                          {},
		"udp://239.9.9.9@239.1.2.3:5000":                              {}, // a group as sender
		"udp://0.0.0.0@:5000":                                         {},
		"udp://@239.1.2.3:5000/x":                                     {},
		"udp://@239.1.2.3:5000#f":                                     {},
		"udp://2001%3Adb8%3A%3A5@239.1.2.3:5000":                      {}, // families differ
		"http://239.1.2.3:5000/":                                      {},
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
		"udp://@239.1.1.1:5000":               {Group: netip.MustParseAddr("239.1.1.1"), Port: 5000},
		"rtp://192.168.1.50@239.1.1.2:5002":   {Group: netip.MustParseAddr("239.1.1.2"), Sender: netip.MustParseAddr("192.168.1.50"), Port: 5002},
		"udp://192.168.1.30@:5004":            {Sender: netip.MustParseAddr("192.168.1.30"), Port: 5004},
		"udp://@239.1.1.3:5000?pkt_size=1316": {Group: netip.MustParseAddr("239.1.1.3"), Port: 5000},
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
	for _, raw := range []string{"udp://@239.1.1.1:53", "udp://@tv.example.invalid:5000", "rtp://@239.1.1.1:5000/x", "udp://@:5000"} {
		if _, err := New(nil, Target{URL: mustURL(t, raw), Interface: "eth0"}, Options{}); CodeOf(err) != CodeInvalidTarget {
			t.Errorf("%s: %v, want invalid_target", raw, err)
		}
	}
}

func TestNewUDPRefuses(t *testing.T) {
	c := NewClient(Config{})
	defer c.Close()
	for name, tg := range map[string]UDPTarget{
		"port 1023":      {Port: 1023, Interface: "lo", Sender: netip.MustParseAddr("192.168.1.20")},
		"port 0":         {Interface: "lo", Sender: netip.MustParseAddr("192.168.1.20")},
		"no interface":   {Port: 5000, Sender: netip.MustParseAddr("192.168.1.20")},
		"no sender":      {Port: 5000, Interface: "lo"}, // unicast from any sender (C11)
		"group as group": {Group: netip.MustParseAddr("192.168.1.5"), Port: 5000, Interface: "lo"},
		"group sender":   {Sender: netip.MustParseAddr("239.1.1.1"), Port: 5000, Interface: "lo"},
		"negative rate":  {Port: 5000, Interface: "lo", Sender: netip.MustParseAddr("192.168.1.20"), Bitrate: -1},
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

// AK-L-239 (sender, release semantics, A-3): a unicast datagram counts only from the sender of
// the entry; a group takes any sender unless the entry names one. Whether that sender may be
// received at all, CheckSender decides before the socket opens (TestUDPUnicastSenderRefused).
func TestUDPSenderAllowed(t *testing.T) {
	home := netip.MustParseAddr("192.168.1.20")
	run := func(tg UDPTarget) *udpRun { return &udpRun{UDPReceiver: &UDPReceiver{t: tg}} }
	uni := run(UDPTarget{Port: 5000, Sender: home})
	for src, want := range map[string]bool{
		"192.168.1.20:41000":          true,
		"192.168.1.20:5000":           true,
		"[::ffff:192.168.1.20]:41000": true,
		"192.168.1.21:41000":          false,
		"203.0.113.5:41000":           false,
		"127.0.0.1:41000":             false,
	} {
		if got := uni.allowed(netip.MustParseAddrPort(src)); got != want {
			t.Errorf("unicast from %s: %v", src, got)
		}
	}
	if run(UDPTarget{Port: 5000}).allowed(netip.MustParseAddrPort("192.168.1.20:41000")) {
		t.Error("unicast without a sender passed")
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

// S3 of the review of stage H: a unicast source whose sender is no fixed target, the gateway or
// an address of a container network opens no socket (CodeLocalNotAllowed); the guard's
// CheckSender decides (netguard tests).
func TestUDPUnicastSenderRefused(t *testing.T) {
	port := uint16(47811)
	c := NewClient(Config{Rules: netguard.Rules{Targets: []netguard.Target{
		{Proto: netguard.ProtoUDP, Prefix: netip.MustParsePrefix("192.168.1.20/32"), Ports: netguard.Ports{First: port, Last: port}},
	}}})
	defer c.Close()
	for _, sender := range []string{"192.168.1.21", "203.0.113.5", "127.0.0.1"} {
		r, err := NewUDP(c, UDPTarget{Port: port, Sender: netip.MustParseAddr(sender), Interface: "lo"}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(t.Context(), nil); CodeOf(err) != CodeLocalNotAllowed {
			t.Errorf("sender %s: %v", sender, err)
		}
		if r.Stats().Listen.IsValid() {
			t.Errorf("sender %s: socket opened", sender)
		}
	}
	// S4: a tcp target for the sender and the port allows no UDP reception from it, and one for a
	// group joins nothing.
	g := netip.MustParseAddr("239.255.77.9")
	tcp := NewClient(Config{Rules: netguard.Rules{HostNetwork: true, Targets: []netguard.Target{
		{Proto: netguard.ProtoTCP, Prefix: netip.MustParsePrefix("192.168.1.20/32"), Ports: netguard.Ports{First: port, Last: port}},
		{Proto: netguard.ProtoTCP, Prefix: netip.PrefixFrom(g, 32), Ports: netguard.Ports{First: port, Last: port}},
	}}})
	defer tcp.Close()
	for name, tg := range map[string]UDPTarget{
		"unicast sender":  {Port: port, Sender: netip.MustParseAddr("192.168.1.20"), Interface: "lo"},
		"multicast group": {Port: port, Group: g, Interface: "lo"},
	} {
		r, err := NewUDP(tcp, tg, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(t.Context(), nil); CodeOf(err) != CodeLocalNotAllowed {
			t.Errorf("%s with a tcp target: %v", name, err)
		}
		if r.Stats().Listen.IsValid() {
			t.Errorf("%s with a tcp target: socket opened", name)
		}
	}
}

// C12 of the review of stage H: a unicast source binds to the address of its interface whose
// network holds the sender, of the sender's family.
func TestListenAddressMatchesTheSender(t *testing.T) {
	ifi, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	if a, err := listenAddress(ifi, netip.MustParseAddr("127.0.0.9")); err != nil || a != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("IPv4 sender: %v %v", a, err)
	}
	if a, err := listenAddress(ifi, netip.IPv6Loopback()); err != nil || a != netip.IPv6Loopback() {
		t.Errorf("IPv6 sender: %v %v", a, err)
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
