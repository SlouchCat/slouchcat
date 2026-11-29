//go:build livetest

package livetest

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/net/ipv4"
)

var lo4 = netip.AddrFrom4([4]byte{127, 0, 0, 1})

// sink is a plain UDP socket on 127.0.0.1 standing in for the receiver.
func sink(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func addrOf(c *net.UDPConn) netip.AddrPort { return c.LocalAddr().(*net.UDPAddr).AddrPort() }

// read returns the next datagram within 3 s.
func read(t *testing.T, c *net.UDPConn) ([]byte, netip.AddrPort) {
	t.Helper()
	buf := make([]byte, 64<<10)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, src, err := c.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatal(err)
	}
	return buf[:n], netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
}

func waitStats(t *testing.T, u *UDPSender, what string, cond func(UDPStats) bool) UDPStats {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := u.Stats()
		if cond(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %+v", what, st)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Plain UDP: datagrams of seven TS packets from the sender's address; loss on command is counted
// per packet and per continuity jump; a datagram sent back to the sender counts as Back.
func TestUDPSenderUnicast(t *testing.T) {
	s := startSim(t, 4, map[string]SynthOptions{"a": {}})
	rx := sink(t)
	u, err := s.StartUDP(UDPOptions{Channel: "a", To: addrOf(rx)})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	d, src := read(t, rx)
	if len(d) != PacketsPerDatagram*PacketSize || d[0] != 0x47 || d[PacketSize] != 0x47 {
		t.Fatalf("datagram of %d bytes starting %#x", len(d), d[0])
	}
	if src != u.Addr() || src.Addr() != lo4 {
		t.Errorf("source %s, sender %s", src, u.Addr())
	}
	u.SetLoss(10)
	st := waitStats(t, u, "loss", func(st UDPStats) bool { return st.LostPackets >= 20 })
	if st.LostJumps == 0 || st.LostJumps > st.LostPackets || st.LostDatagrams != 0 {
		t.Errorf("loss counters %+v", st)
	}
	if st.Back != 0 {
		t.Fatalf("back %d before anything was sent back", st.Back)
	}
	if _, err := rx.WriteToUDPAddrPort([]byte("answer"), src); err != nil {
		t.Fatal(err)
	}
	waitStats(t, u, "back", func(st UDPStats) bool { return st.Back == 1 })
	if _, err := s.StartUDP(UDPOptions{Channel: "none", To: addrOf(rx)}); err == nil {
		t.Error("sender of an unknown channel")
	}
}

// RTP: version 2, payload type 33, rising sequence numbers; a datagram left out uses up its
// number; spoofed datagrams come from the other address; a flood comes at once.
func TestUDPSenderRTPSpoofFlood(t *testing.T) {
	s := startSim(t, 4, map[string]SynthOptions{"a": {}})
	rx := sink(t)
	u, err := s.StartUDP(UDPOptions{Channel: "a", To: addrOf(rx), RTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	d, _ := read(t, rx)
	if len(d) != 12+PacketsPerDatagram*PacketSize || d[0] != 0x80 || d[1] != RTPPayloadTS || d[12] != 0x47 {
		t.Fatalf("RTP datagram of %d bytes: % x", len(d), d[:13])
	}
	u.SetLoss(5)
	prev := binary.BigEndian.Uint16(d[2:4])
	gaps := 0
	for range 40 {
		d, _ = read(t, rx)
		seq := binary.BigEndian.Uint16(d[2:4])
		gaps += int(seq - prev - 1)
		prev = seq
	}
	if gaps == 0 || u.Stats().LostDatagrams == 0 {
		t.Errorf("gaps %d, lost %d", gaps, u.Stats().LostDatagrams)
	}
	u.SetLoss(0)
	spoof := netip.AddrFrom4([4]byte{127, 0, 0, 2})
	if err := u.SetSpoof(spoof, 2); err != nil {
		t.Fatal(err)
	}
	seen := false
	for range 20 {
		if _, src := read(t, rx); src.Addr() == spoof {
			seen = true
			break
		}
	}
	if !seen || u.Stats().Spoofed == 0 {
		t.Errorf("no spoofed datagram: %+v", u.Stats())
	}
	if err := u.SetSpoof(netip.Addr{}, 0); err != nil {
		t.Fatal(err)
	}
	if err := u.Flood(50); err != nil || u.Stats().Flooded != 50 {
		t.Errorf("flood: %v, %+v", err, u.Stats())
	}
}

// Multicast on loopback with TTL 0: a member of the group gets the datagrams; a datagram to the
// group from another address counts as Back, the sender's own and the spoofed ones do not.
func TestUDPSenderMulticast(t *testing.T) {
	s := startSim(t, 4, map[string]SynthOptions{"a": {}})
	g := netip.AddrFrom4([4]byte{239, 255, 78, 1})
	probe := sink(t)
	port := addrOf(probe).Port()
	_ = probe.Close()
	to := netip.AddrPortFrom(g, port)
	u, err := s.StartUDP(UDPOptions{Channel: "a", To: to})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	if err := u.SetSpoof(netip.AddrFrom4([4]byte{127, 0, 0, 3}), 3); err != nil {
		t.Fatal(err)
	}
	waitStats(t, u, "spoofed", func(st UDPStats) bool { return st.Spoofed > 3 })
	if b := u.Stats().Back; b != 0 {
		t.Fatalf("back %d from the sender's own datagrams", b)
	}
	other, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 4)})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	p := ipv4.NewPacketConn(other)
	if err := p.SetMulticastInterface(lo); err != nil {
		t.Fatal(err)
	}
	_ = p.SetMulticastTTL(0)
	if _, err := other.WriteToUDPAddrPort([]byte("from the receiver"), to); err != nil {
		t.Fatal(err)
	}
	waitStats(t, u, "back from another member", func(st UDPStats) bool { return st.Back == 1 })
}
