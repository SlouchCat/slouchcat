//go:build livetest

package live

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// UDP and RTP sources in the stream management (concept 28 stage H, P6): a multicast group of the
// organisation-local scope on loopback (239.255.79.0/24, never routed; the simulator sends with
// TTL 0), received on the listening interface of the source.

func udpGroup(last byte) netip.Addr { return netip.AddrFrom4([4]byte{239, 255, 79, last}) }

func udpFreePort(t *testing.T) uint16 {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Port()
}

// udpEntryOf is the entry of a multicast group with its port on source 1 in revision rev; the
// rules hold the group when confirmed is true.
func (e *env) udpEntryOf(id int64, scheme string, g netip.Addr, port uint16, rev int64, confirmed bool) Entry {
	e.t.Helper()
	u, err := url.Parse(scheme + "://@" + netip.AddrPortFrom(g, port).String())
	if err != nil {
		e.t.Fatal(err)
	}
	en := Entry{StreamID: id*10 + 1, SourceID: 1, Rank: 1, SourceName: "Heimnetz", Site: scheme + "://" + netip.AddrPortFrom(g, port).String(),
		RulesRev: rev, Target: ingest.Target{URL: u, Interface: "lo"}}
	if confirmed {
		en.Rules = netguard.Rules{Targets: []netguard.Target{{Proto: netguard.ProtoUDP, Prefix: netip.PrefixFrom(g, 32), Ports: netguard.Ports{First: port, Last: port}}}}
	} else {
		en.Skip = "local_not_allowed"
	}
	return en
}

// udpChannel adds simulator channel name as channel id whose one entry is the group.
func (e *env) udpChannel(id int64, name string, en Entry) {
	e.t.Helper()
	e.channel(id, name, 1, livetest.Channel{}, time.Second)
	e.res.setEntries(id, []Entry{en})
}

func (e *env) udpSender(name string, g netip.Addr, port uint16, rtp bool) *livetest.UDPSender {
	e.t.Helper()
	s, err := e.sim.StartUDP(livetest.UDPOptions{Channel: name, To: netip.AddrPortFrom(g, port), Interface: "lo", RTP: rtp})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(s.Close)
	return s
}

// Stats hands the counters of a UDP receiver through the counting wrapper of the tests.
func (r *countingReceiver) Stats() ingest.UDPStats {
	if u, ok := r.Receiver.(udpStatser); ok {
		return u.Stats()
	}
	return ingest.UDPStats{}
}

// udpBound counts the sockets of this machine bound to port (/proc/net/udp): the receiver closes
// its socket when its receive ends. The simulator's own member of the group is one of them.
func udpBound(t *testing.T, port uint16) int {
	t.Helper()
	f, err := os.Open("/proc/net/udp")
	if err != nil {
		t.Fatalf("/proc/net/udp: %v (the check of the socket needs Linux)", err)
	}
	defer f.Close()
	want := fmt.Sprintf(":%04X", port)
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fields := strings.Fields(sc.Text()); len(fields) > 1 && strings.HasSuffix(fields[1], want) {
			n++
		}
	}
	return n
}

// TestUDPSourceRevoked is AK-L-340 (d) for UDP and RTP: a held multicast channel runs on its
// confirmed group; when the target is revoked (the catalogue raises the rule revision and marks the
// entry «Ziel im Heimnetz nicht freigegeben») the receive ends within 5 s, its socket is closed and
// the viewer gets «Sender nicht verfügbar»; an entry of the old revision never connects again, a
// new reception needs the new revision with the target confirmed again. The receiver never sent a
// datagram.
func TestUDPSourceRevoked(t *testing.T) {
	for _, scheme := range []string{"udp", "rtp"} {
		t.Run(scheme, func(t *testing.T) {
			e := newEnv(t, speed)
			g, port := udpGroup(1), udpFreePort(t)
			if scheme == "rtp" {
				g = udpGroup(2)
			}
			e.udpChannel(1, "u", e.udpEntryOf(1, scheme, g, port, 1, true))
			s := e.udpSender("u", g, port, scheme == "rtp")
			base := udpBound(t, port)
			h := e.acquire(1, "s1")
			readSome(t, h, 64<<10)
			if n := udpBound(t, port); n != base+1 {
				t.Fatalf("%d sockets on the port of the group while the channel runs, %d before", n, base)
			}
			// listLiveIngests shows the counters of the running receiver (contract 1.47.0).
			if ins, _ := e.svc.Ingests(t.Context(), model.LiveIngestQuery{}); len(ins) != 1 || ins[0].UDP == nil ||
				ins[0].UDP.Datagrams == 0 || ins[0].UDP.ReceiveBuffer == 0 {
				t.Errorf("ingests while receiving %+v", ins)
			}
			runs := e.runs.Load()

			e.res.setEntries(1, []Entry{e.udpEntryOf(1, scheme, g, port, 2, false)})
			t0 := time.Now()
			e.svc.SourceChanged(1, 2, false)
			if c := waitHoldEnd(t, h, 5*time.Second); c != CodeNotPermitted {
				t.Fatalf("revoked target: %q, want %q", c, CodeNotPermitted)
			}
			eventually(t, 5*time.Second-time.Since(t0), "socket closed", func() bool { return udpBound(t, port) == base })
			eventually(t, time.Second, "no stream", func() bool { return e.streams() == 0 })

			// The old revision with the target: never connected again.
			e.res.setEntries(1, []Entry{e.udpEntryOf(1, scheme, g, port, 1, true)})
			if hold, err := e.svc.Acquire(t.Context(), 1, "s2"); err == nil {
				if c := waitHoldEnd(t, hold, 5*time.Second); c != CodeUnavailable {
					t.Fatalf("entry of the old revision: %q", c)
				}
			}
			if n := e.runs.Load(); n != runs {
				t.Fatalf("%d receives with the revoked rules", n-runs)
			}
			// Confirmed again in revision 3: received again.
			e.res.setEntries(1, []Entry{e.udpEntryOf(1, scheme, g, port, 3, true)})
			e.svc.SourceChanged(1, 3, false)
			h = e.acquire(1, "s3")
			readSome(t, h, 64<<10)
			h.Release(EndOther)
			eventually(t, 5*time.Second, "socket closed after the release", func() bool { return udpBound(t, port) == base })
			if b := s.Stats().Back; b != 0 {
				t.Errorf("the receiver sent %d datagrams", b)
			}
		})
	}
}

// TestMulticastNoPackets: a confirmed group that sends nothing ends the attempt after the stall
// limit with a timeout and leaves the hint multicast_no_packets (A-5); once the group delivers, the
// channel runs and the hint goes. The counters of the last UDP receive go into the events.
func TestMulticastNoPackets(t *testing.T) {
	e := newEnv(t, speed)
	g, port := udpGroup(3), udpFreePort(t)
	e.udpChannel(1, "m", e.udpEntryOf(1, "udp", g, port, 1, true))
	h, err := e.svc.Acquire(t.Context(), 1, "s1")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "hint multicast_no_packets", func() bool {
		n := e.svc.NoPackets()
		return len(n) == 1 && n[0].Kind == AttentionNoPackets && n[0].ChannelID == 1 && n[0].SourceID == 1 &&
			n[0].ChannelName == "Testsender m" && n[0].SourceName == "Heimnetz"
	})
	e.svc.mu.Lock()
	d := e.svc.streams[1].siteDetail()
	e.svc.mu.Unlock()
	if u, ok := d["udp"].(map[string]any); !ok || d["host"] != g.String() || u["datagrams"] != int64(0) {
		t.Errorf("event detail %v", d)
	}
	e.udpSender("m", g, port, false)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := h.Wait(ctx); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if n := e.svc.NoPackets(); len(n) != 0 {
		t.Errorf("hint after the channel ran: %+v", n)
	}
	h.Release(EndOther)
}
