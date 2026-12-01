//go:build livetest

package ingest

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// udpSim is a simulator with channel "a" for the UDP senders.
func udpSim(t *testing.T, speed float64) *livetest.Sim {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{Speed: speed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	l, err := livetest.ParseLoop("a", livetest.Synthetic(livetest.SynthOptions{GOP: time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "a", Loop: l}); err != nil {
		t.Fatal(err)
	}
	return sim
}

// freePort returns a UDP port of 127.0.0.1 that was free a moment ago (at least 1024: the
// ephemeral range).
func freePort(t *testing.T) uint16 {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Port()
}

// allowLoopbackSender lets 127.0.0.1 with the listening port through the guard of the test build
// (netguard.AllowTestTarget): the simulator stands in for the device in the household's network.
// 127.0.0.2 stays refused and is the spoofed sender.
func allowLoopbackSender(t *testing.T, port uint16) {
	t.Helper()
	remove, err := netguard.AllowTestTarget(netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
}

// udpRunning is a receive in the background with the times of its events.
type udpRunning struct {
	r      *UDPReceiver
	cancel context.CancelFunc
	done   chan error
	mu     sync.Mutex
	first  time.Time
	run    time.Time
}

func startUDP(t *testing.T, c *Client, tg UDPTarget, o Options, h *hub.Hub) *udpRunning {
	t.Helper()
	u := &udpRunning{done: make(chan error, 1)}
	o.Events.FirstByte = func() { u.mu.Lock(); u.first = time.Now(); u.mu.Unlock() }
	o.Events.Running = func() { u.mu.Lock(); u.run = time.Now(); u.mu.Unlock() }
	r, err := NewUDP(c, tg, o)
	if err != nil {
		t.Fatal(err)
	}
	u.r = r
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	u.cancel = cancel
	t.Cleanup(cancel)
	go func() { u.done <- r.Run(ctx, h) }()
	return u
}

// waitFor polls cond every 10 ms for at most d; the receive must not end meanwhile.
func (u *udpRunning) waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		select {
		case err := <-u.done:
			t.Fatalf("%s: receive ended: %v (stats %+v)", what, err, u.r.Stats())
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v (stats %+v)", what, d, u.r.Stats())
		}
	}
}

func (u *udpRunning) bound(t *testing.T) {
	t.Helper()
	u.waitFor(t, "socket bound", 5*time.Second, func() bool { return u.r.Stats().Listen.IsValid() })
}

// running waits for tables and a keyframe and returns the time from the first datagram.
func (u *udpRunning) running(t *testing.T) time.Duration {
	t.Helper()
	u.waitFor(t, "running", 20*time.Second, func() bool { u.mu.Lock(); defer u.mu.Unlock(); return !u.run.IsZero() })
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.run.Sub(u.first)
}

func (u *udpRunning) stop(t *testing.T) error {
	t.Helper()
	u.cancel()
	select {
	case err := <-u.done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("receive did not end within 5 s of its cancel")
		return nil
	}
}

func startSender(t *testing.T, sim *livetest.Sim, o livetest.UDPOptions) *livetest.UDPSender {
	t.Helper()
	if o.Channel == "" {
		o.Channel = "a"
	}
	s, err := sim.StartUDP(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// boundUDP returns the local addresses of the kernel's UDP sockets on port (/proc/net/udp and
// udp6): what the socket really listens on, whatever the receiver reports.
func boundUDP(t *testing.T, port uint16) []netip.Addr {
	t.Helper()
	var out []netip.Addr
	for _, f := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		file, err := os.Open(f)
		if err != nil {
			t.Fatalf("%s: %v (the check of the bound address needs Linux)", f, err)
		}
		sc := bufio.NewScanner(file)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 || fields[0] == "sl" {
				continue
			}
			host, p, ok := strings.Cut(fields[1], ":")
			if !ok || p != fmt.Sprintf("%04X", port) {
				continue
			}
			b, err := hex.DecodeString(host)
			if err != nil {
				continue
			}
			// The kernel prints the address as 32-bit words in host byte order (little-endian).
			for i := 0; i+4 <= len(b); i += 4 {
				binary.BigEndian.PutUint32(b[i:], binary.LittleEndian.Uint32(b[i:]))
			}
			if a, ok := netip.AddrFromSlice(b); ok {
				out = append(out, a.Unmap())
			}
		}
		_ = file.Close()
	}
	return out
}

func notAll(t *testing.T, port uint16, want netip.Addr) {
	t.Helper()
	got := boundUDP(t, port)
	if len(got) == 0 {
		t.Fatalf("no socket on port %d", port)
	}
	for _, a := range got {
		if a.IsUnspecified() {
			t.Errorf("a socket on port %d listens on %s", port, a)
		}
		if a != want {
			t.Errorf("socket on port %d bound to %s, want %s", port, a, want)
		}
	}
}

var loopback4 = netip.AddrFrom4([4]byte{127, 0, 0, 1})

// fastRate is the bitrate the tests with a fast simulator give the receiver: the hub measures
// the bitrate in stream time, the flood limit counts wall time, so a simulator at speed n sends
// n times the measured rate.
const fastRate = 40_000_000

// AK-L-043 (CI part, LTV-003.14, SM-10): UDP from the simulator on loopback. The stream runs
// within 5 s of the first datagram; the continuity errors in the hub match the packets the
// simulator left out (± 1 %); the socket listens on 127.0.0.1 of the chosen interface, not on
// 0.0.0.0; the receiver sends no datagram; the receive buffer reached is reported.
func TestUDPUnicastLoopback(t *testing.T) {
	sim := udpSim(t, 8)
	port := freePort(t)
	allowLoopbackSender(t, port)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	h := newHub(t)
	u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, Options{}, h)
	u.bound(t)
	st := u.r.Stats()
	if st.Listen != netip.AddrPortFrom(loopback4, port) || st.ReceiveBuffer <= 0 {
		t.Fatalf("socket %+v", st)
	}
	notAll(t, port, loopback4)
	s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
	if d := u.running(t); d > 5*time.Second {
		t.Errorf("running %v after the first datagram, want at most 5 s", d)
	}
	// Loss from here on: before the hub knows the program it counts no continuity of its PIDs.
	base := h.Stats().CCErrors
	s.SetLoss(50)
	u.waitFor(t, "1000 packets left out", 30*time.Second, func() bool { return s.Stats().LostPackets >= 1000 })
	s.SetLoss(0)
	time.Sleep(300 * time.Millisecond) // the last left-out packet is followed by one of its PID
	ss, cc := s.Stats(), h.Stats().CCErrors-base
	if diff := cc - ss.LostJumps; diff*100 > ss.LostJumps || -diff*100 > ss.LostJumps {
		t.Errorf("continuity errors %d, jumps of the %d packets left out %d: more than 1 %% apart", cc, ss.LostPackets, ss.LostJumps)
	}
	if err := u.stop(t); CodeOf(err) != CodeStopped {
		t.Errorf("end %v", err)
	}
	rs := u.r.Stats()
	if rs.Format != FormatTS || rs.Datagrams == 0 || rs.Foreign != 0 || rs.Flood != 0 || rs.Invalid != 0 {
		t.Errorf("stats %+v", rs)
	}
	if b := s.Stats().Back; b != 0 {
		t.Errorf("the receiver sent %d datagrams", b)
	}
	t.Logf("receive buffer %d of %d bytes, %d datagrams, %d continuity errors for %d packets left out (%d jumps)",
		rs.ReceiveBuffer, ReceiveBuffer, rs.Datagrams, cc, ss.LostPackets, ss.LostJumps)
}

// AK-L-043 (RTP): MPEG-TS in RTP, detected by its content; the gaps of the sequence match the
// datagrams the simulator left out (± 1 %); no RTCP or any other datagram is sent.
func TestRTPUnicastLoopback(t *testing.T) {
	sim := udpSim(t, 4)
	port := freePort(t)
	allowLoopbackSender(t, port)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	h := newHub(t)
	var format Format
	u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, Options{Events: Events{Format: func(f Format) { format = f }}}, h)
	u.bound(t)
	s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port), RTP: true})
	if d := u.running(t); d > 5*time.Second {
		t.Errorf("running %v after the first datagram", d)
	}
	s.SetLoss(20)
	u.waitFor(t, "100 datagrams left out", 30*time.Second, func() bool { return s.Stats().LostDatagrams >= 100 })
	s.SetLoss(0)
	time.Sleep(200 * time.Millisecond)
	lost, gaps := s.Stats().LostDatagrams, u.r.Stats().RTPLost
	if diff := gaps - lost; diff*100 > lost || -diff*100 > lost {
		t.Errorf("RTP gaps %d, datagrams left out %d", gaps, lost)
	}
	_ = u.stop(t)
	if format != FormatRTP || u.r.Stats().Format != FormatRTP {
		t.Errorf("format %q", format)
	}
	if rs := u.r.Stats(); rs.RTPLate != 0 || rs.Invalid != 0 || h.Stats().CCErrors == 0 {
		t.Errorf("stats %+v, continuity errors %d (each lost datagram is some)", rs, h.Stats().CCErrors)
	}
	if b := s.Stats().Back; b != 0 {
		t.Errorf("the receiver sent %d datagrams", b)
	}
}

// AK-L-239 (sender, flood limit): datagrams of a spoofed sender (127.0.0.2, not a fixed target)
// are counted and dropped; a flood from the allowed sender above twice the bitrate is counted
// and dropped, the stream goes on.
func TestUDPSpoofedSenderAndFlood(t *testing.T) {
	sim := udpSim(t, 1)
	port := freePort(t)
	allowLoopbackSender(t, port)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	h := newHub(t)
	const bitrate = 4_000_000 // limit 1 MB/s
	u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: bitrate}, Options{}, h)
	u.bound(t)
	if l := u.r.Stats().Limit; l != 2*bitrate/8 {
		t.Errorf("limit %d B/s", l)
	}
	s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
	if err := s.SetSpoof(netip.AddrFrom4([4]byte{127, 0, 0, 2}), 3); err != nil {
		t.Fatal(err)
	}
	u.running(t)
	u.waitFor(t, "20 spoofed datagrams", 20*time.Second, func() bool { return s.Stats().Spoofed >= 20 })
	if err := s.SetSpoof(netip.Addr{}, 0); err != nil {
		t.Fatal(err)
	}
	// Every spoofed datagram reaches the socket on loopback and is counted as foreign; the last
	// ones may still be on their way.
	u.waitFor(t, "every spoofed datagram foreign", 5*time.Second, func() bool { return u.r.Stats().Foreign == s.Stats().Spoofed })
	before := u.r.Stats()
	const flood = 3000 // 3.9 MB at once, four times the bucket
	if err := s.Flood(flood); err != nil {
		t.Fatal(err)
	}
	// A loaded machine leaves datagrams in the queue of the shared socket that the receiver did
	// not take in time; they count as flood at its next tick (once a second), so the test waits
	// for the count, not for a fixed time.
	var after UDPStats
	u.waitFor(t, "half the flood counted", 5*time.Second, func() bool { after = u.r.Stats(); return after.Flood >= flood/2 })
	accepted := (after.Datagrams - before.Datagrams) * 1316
	if after.Flood < flood/2 || accepted > 1_000_000+2*1_000_000 {
		t.Errorf("flood: %d dropped (%d bytes), %d bytes accepted", after.Flood, after.FloodBytes, accepted)
	}
	lastBytes := h.Stats().Bytes
	u.waitFor(t, "stream goes on", 5*time.Second, func() bool { return h.Stats().Bytes > lastBytes })
	if err := u.stop(t); CodeOf(err) != CodeStopped {
		t.Errorf("end %v", err)
	}
	if b := s.Stats().Back; b != 0 {
		t.Errorf("the receiver sent %d datagrams", b)
	}
}

// Flood limit with a measured bitrate: without a given bitrate the receiver holds twice the
// first peak bitrate of the hub, far under 50 Mbit/s for the 1 Mbit/s channel.
func TestUDPFloodLimitMeasured(t *testing.T) {
	sim := udpSim(t, 1)
	port := freePort(t)
	allowLoopbackSender(t, port)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo"}, Options{}, newHub(t))
	u.bound(t)
	if l := u.r.Stats().Limit; l != FloodCeiling {
		t.Errorf("limit before measuring %d", l)
	}
	startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
	u.running(t)
	u.waitFor(t, "measured limit", 10*time.Second, func() bool { return u.r.Stats().Limit < FloodCeiling })
	if l := u.r.Stats().Limit; l > 1_000_000 {
		t.Errorf("measured limit %d B/s for a channel of about 1 Mbit/s", l)
	}
	_ = u.stop(t)
}

// mcastGroup is a group of the organisation-local scope (239.255.0.0/16), never routed.
func mcastGroup(last byte) netip.Addr {

	return netip.AddrFrom4([4]byte{239, 255, 77, last})
}

func groupRules(g netip.Addr, port uint16) netguard.Rules {
	return netguard.Rules{Targets: []netguard.Target{{Proto: netguard.ProtoUDP, Prefix: netip.PrefixFrom(g, 32), Ports: netguard.Ports{First: port, Last: port}}}}
}

// AK-L-043, AK-L-239 (multicast on loopback): the receiver joins only the confirmed group, on
// the chosen interface, bound to the group (not 0.0.0.0); the simulator sends with TTL 0. Any
// sender of the group is taken (R-2: a spoofed sender is not detectable); with a sender in the
// entry the join is source-specific and the spoofed datagrams never arrive. The receiver sends
// nothing, also not to the group.
func TestMulticastLoopback(t *testing.T) {
	sim := udpSim(t, 4)
	spoof := netip.AddrFrom4([4]byte{127, 0, 0, 2})
	for _, ssm := range []bool{false, true} {
		t.Run(fmt.Sprintf("ssm=%v", ssm), func(t *testing.T) {
			port := freePort(t)
			g := mcastGroup(1)
			c := NewClient(Config{Rules: groupRules(g, port)})
			t.Cleanup(c.Close)
			h := newHub(t)
			tg := UDPTarget{Group: g, Port: port, Interface: "lo", Bitrate: fastRate}
			if ssm {
				tg.Sender = loopback4
			}
			u := startUDP(t, c, tg, Options{}, h)
			u.bound(t)
			if l := u.r.Stats().Listen; l != netip.AddrPortFrom(g, port) {
				t.Fatalf("bound to %s", l)
			}
			notAll(t, port, g)
			s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(g, port), Interface: "lo"})
			if err := s.SetSpoof(spoof, 4); err != nil {
				t.Fatal(err)
			}
			u.running(t)
			u.waitFor(t, "spoofed datagrams", 20*time.Second, func() bool { return s.Stats().Spoofed >= 20 })
			s.Close()
			// Any-source takes the stream and the spoofed datagrams; SSM the stream only, the
			// kernel never delivers the spoofed ones. Wait until the last datagrams arrived.
			ss := s.Stats()
			want := ss.Datagrams
			if !ssm {
				want += ss.Spoofed
			}
			u.waitFor(t, "every datagram of the group", 5*time.Second, func() bool { return u.r.Stats().Datagrams == want })
			if rs := u.r.Stats(); ssm && rs.Foreign != 0 {
				t.Errorf("SSM: %d foreign datagrams reached the socket", rs.Foreign)
			}
			if ss.Back != 0 {
				t.Errorf("the receiver sent %d datagrams", ss.Back)
			}
			_ = u.stop(t)
		})
	}
}

// Multicast on a real interface with the MULTICAST flag (the setup of the household's network,
// R-H6): the simulator sends with TTL 0, so nothing leaves the machine. The test needs such an
// interface with an IPv4 address; a machine without one fails here with that reason, it is not
// skipped.
func TestMulticastOnInterface(t *testing.T) {
	ifs, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var ifi *net.Interface
	for i := range ifs {
		f := ifs[i].Flags
		if f&net.FlagUp == 0 || f&net.FlagLoopback != 0 || f&net.FlagMulticast == 0 {
			continue
		}
		if _, err := listenAddress(&ifs[i], netip.IPv4Unspecified()); err == nil {
			ifi = &ifs[i]
			break
		}
	}
	if ifi == nil {
		t.Fatal("no interface that is up, not loopback, has the MULTICAST flag and an IPv4 address: " +
			"multicast outside loopback cannot be tested on this machine (R-H6)")
	}
	sim := udpSim(t, 4)
	port := freePort(t)
	g := mcastGroup(2)
	c := NewClient(Config{Rules: groupRules(g, port)})
	t.Cleanup(c.Close)
	u := startUDP(t, c, UDPTarget{Group: g, Port: port, Interface: ifi.Name, Bitrate: fastRate}, Options{}, newHub(t))
	u.bound(t)
	s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(g, port), Interface: ifi.Name})
	if d := u.running(t); d > 5*time.Second {
		t.Errorf("running %v after the first datagram", d)
	}
	_ = u.stop(t)
	if s.Stats().Back != 0 {
		t.Errorf("the receiver sent %d datagrams", s.Stats().Back)
	}
	t.Logf("interface %s", ifi.Name)
}

// AK-L-239 (group): no socket and no join for a group outside the fixed targets, a control
// group, a port outside the target or an interface that does not exist.
func TestMulticastGroupRefused(t *testing.T) {
	port := freePort(t)
	g := mcastGroup(3)
	c := NewClient(Config{Rules: groupRules(g, port)})
	t.Cleanup(c.Close)
	for name, tg := range map[string]UDPTarget{
		"other group":   {Group: mcastGroup(4), Port: port, Interface: "lo"},
		"other port":    {Group: g, Port: port + 1, Interface: "lo"},
		"control group": {Group: netip.MustParseAddr("224.0.0.5"), Port: port, Interface: "lo"},
	} {
		r, err := NewUDP(c, tg, Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		err = r.Run(t.Context(), newHub(t))
		wantCode(t, name, err, CodeLocalNotAllowed)
		if got := boundUDP(t, tg.Port); len(got) != 0 {
			t.Errorf("%s: socket on %v", name, got)
		}
	}
	r, err := NewUDP(c, UDPTarget{Group: g, Port: port, Interface: "slouchcat-none0"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, "unknown interface", r.Run(t.Context(), newHub(t)), CodeInvalidTarget)
}

// C2 of the review of stage H: receivers of one listening address and port share one socket;
// each gets the datagrams of its own sender (a channel and the test of its source both, two
// senders each their own), a sender none of them names counts as foreign for all, and the socket
// closes with the last receiver. The kernel holds exactly one socket on the port throughout.
func TestUDPUnicastSharedSocket(t *testing.T) {
	sim := udpSim(t, 4)
	port := freePort(t)
	allowLoopbackSender(t, port)
	other := netip.AddrFrom4([4]byte{127, 0, 0, 3})
	remove, err := netguard.AllowTestTarget(netip.AddrPortFrom(other, port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	channel := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, Options{}, newHub(t))
	channel.bound(t)
	test := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, Options{}, newHub(t))
	test.bound(t)
	quiet := startUDP(t, c, UDPTarget{Port: port, Sender: other, Interface: "lo", Bitrate: fastRate}, Options{FirstByte: time.Minute}, newHub(t))
	quiet.bound(t)
	if got := boundUDP(t, port); len(got) != 1 || got[0] != loopback4 {
		t.Fatalf("sockets on the port: %v", got)
	}
	startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
	channel.running(t)
	test.running(t)
	stranger, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 4)}, net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback4, port)))
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	for range 3 {
		_, _ = stranger.Write([]byte("stray"))
	}
	for name, u := range map[string]*udpRunning{"channel": channel, "test": test, "quiet": quiet} {
		u.waitFor(t, name+": the stray datagrams foreign", 5*time.Second, func() bool { return u.r.Stats().Foreign == 3 })
	}
	if st := quiet.r.Stats(); st.Datagrams != 0 {
		t.Errorf("the receiver of another sender took %d datagrams", st.Datagrams)
	}
	if err := test.stop(t); CodeOf(err) != CodeStopped {
		t.Errorf("test end %v", err)
	}
	before := channel.r.Stats().Datagrams
	channel.waitFor(t, "channel goes on", 5*time.Second, func() bool { return channel.r.Stats().Datagrams > before })
	_ = quiet.stop(t)
	_ = channel.stop(t)
	if got := boundUDP(t, port); len(got) != 0 {
		t.Errorf("socket still open after the last receiver: %v", got)
	}
}

// AK-L-239, C2: a port another socket holds on the same address is CodePortInUse, not a
// generic failure.
func TestUDPPortInUse(t *testing.T) {
	hold, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	port := hold.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	allowLoopbackSender(t, port)
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	r, err := NewUDP(c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, "port in use", r.Run(t.Context(), newHub(t)), CodePortInUse)
}

// T-29: Client.Close ends a running UDP receive at once, a stale rule revision within about a
// second (Current is asked every second), and no receive starts on a closed client.
func TestUDPEndsOnSourceChange(t *testing.T) {
	sim := udpSim(t, 4)
	for _, how := range []string{"close", "revision"} {
		t.Run(how, func(t *testing.T) {
			port := freePort(t)
			allowLoopbackSender(t, port)
			var mu sync.Mutex
			current := true
			c := NewClient(Config{Current: func() bool { mu.Lock(); defer mu.Unlock(); return current }})
			t.Cleanup(c.Close)
			u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, Options{}, newHub(t))
			u.bound(t)
			startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
			u.running(t)
			start := time.Now()
			if how == "close" {
				c.Close()
			} else {
				mu.Lock()
				current = false
				mu.Unlock()
			}
			select {
			case err := <-u.done:
				wantCode(t, how, err, CodeSourceChanged)
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: receive still running after 5 s", how)
			}
			if d := time.Since(start); d > 2500*time.Millisecond {
				t.Errorf("%s: ended after %v", how, d)
			}
			if got := boundUDP(t, port); len(got) != 0 {
				t.Errorf("%s: socket still open on %v", how, got)
			}
			r, _ := NewUDP(c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo"}, Options{})
			wantCode(t, how+": next receive", r.Run(t.Context(), newHub(t)), CodeSourceChanged)
		})
	}
}

// Deadlines: no datagram (CodeTimeout), only datagrams that are no stream (CodeNotAStream), and
// silence after the stream ran (CodeStalled after data).
func TestUDPDeadlines(t *testing.T) {
	c := NewClient(Config{})
	t.Cleanup(c.Close)
	o := Options{FirstByte: time.Second, Stall: time.Second}

	port := freePort(t)
	allowLoopbackSender(t, port)
	r, _ := NewUDP(c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo"}, o)
	start := time.Now()
	wantCode(t, "silence", r.Run(t.Context(), newHub(t)), CodeTimeout)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("deadline 1 of 1 s took %v", d)
	}

	port = freePort(t)
	allowLoopbackSender(t, port)
	u := startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo"}, o, newHub(t))
	u.bound(t)
	junk, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(loopback4, port)))
	if err != nil {
		t.Fatal(err)
	}
	defer junk.Close()
	for range 5 {
		_, _ = junk.Write([]byte("<html>no stream</html>"))
	}
	select {
	case err := <-u.done:
		wantCode(t, "junk", err, CodeNotAStream)
	case <-time.After(5 * time.Second):
		t.Fatal("junk: still running")
	}
	if inv := u.r.Stats().Invalid; inv != 5 {
		t.Errorf("invalid %d", inv)
	}

	sim := udpSim(t, 4)
	port = freePort(t)
	allowLoopbackSender(t, port)
	u = startUDP(t, c, UDPTarget{Port: port, Sender: loopback4, Interface: "lo", Bitrate: fastRate}, o, newHub(t))
	u.bound(t)
	s := startSender(t, sim, livetest.UDPOptions{To: netip.AddrPortFrom(loopback4, port)})
	u.running(t)
	s.Close()
	select {
	case err := <-u.done:
		wantCode(t, "stall", err, CodeStalled)
		var e *Error
		if !asError(err, &e) || !e.AfterData {
			t.Errorf("stall without AfterData: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stall: still running")
	}
}

func asError(err error, e **Error) bool {
	v, ok := err.(*Error) //nolint:errorlint // Run returns *Error itself
	*e = v
	return ok
}
