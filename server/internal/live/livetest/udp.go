//go:build livetest

package livetest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// UDP senders of the simulator (stage H, AK-L-043, AK-L-239): a channel's live timeline as
// datagrams of seven TS packets, plain or in RTP (payload type 33), to a unicast receiver or a
// multicast group. A group is sent with TTL 0 and loopback on, on the named interface, so no
// datagram leaves the machine. Loss, a spoofed sender and a flood come on command. Each sender
// counts what reached its own sockets or the group from anyone else: the receiver sends nothing,
// so that count stays 0.

// PacketsPerDatagram is the number of TS packets in one datagram (1316 bytes, the usual size).
const PacketsPerDatagram = 7

// RTPPayloadTS is the RTP payload type of MPEG-TS (RFC 3551).
const RTPPayloadTS = 33

// UDPOptions configure a UDP sender.
type UDPOptions struct {
	// Channel is the channel to play (its live timeline, as at /ts/<Channel>).
	Channel string
	// To is the receiver (unicast) or the group with its port (multicast).
	To netip.AddrPort
	// From is the sender's own address; default the loopback address of the family, for a group
	// on another interface its first address.
	From netip.Addr
	// Interface is the outgoing interface of a group (default "lo": Linux joins and loops a group
	// on loopback without the MULTICAST flag when the interface is named).
	Interface string
	// RTP wraps the datagrams in RTP.
	RTP bool
}

// UDPStats count what a UDP sender did.
type UDPStats struct {
	Datagrams int64 `json:"datagrams"` // sent from the sender's own address, stream and flood
	Bytes     int64 `json:"bytes"`
	Packets   int64 `json:"packets"` // TS packets of the stream sent
	// LostPackets are TS packets with payload left out on command (plain UDP), LostJumps the
	// jumps of the continuity counter they make on the tracks: lost packets of one PID with none
	// of it sent in between are one jump, which is what a receiver can count; PAT and PMT are
	// left out of it, as the receiver writes them anew for its program. LostDatagrams are RTP
	// datagrams left out (each one a gap in the sequence).
	LostPackets   int64 `json:"lostPackets"`
	LostJumps     int64 `json:"lostJumps"`
	LostDatagrams int64 `json:"lostDatagrams"`
	Spoofed       int64 `json:"spoofed"` // datagrams sent from the spoofed address
	Flooded       int64 `json:"flooded"` // flood datagrams
	// Back are the datagrams that reached the sender's sockets, or the group from an address
	// that is not the sender's: what the receiver sent. It must stay 0 (the receiver never
	// writes).
	Back int64 `json:"back"`
}

// UDPSender is a running UDP sender.
type UDPSender struct {
	s      *Sim
	o      UDPOptions
	ch     *channel
	ifi    *net.Interface
	conn   *net.UDPConn
	watch  *net.UDPConn // a group's own member, to see datagrams of others
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu         sync.Mutex
	stats      UDPStats
	lossEvery  int
	spoof      *net.UDPConn
	spoofEvery int
	seq        uint16
	sent       int64 // stream datagrams sent, for spoofEvery
	rtpN       int64 // RTP datagrams made, for lossEvery
}

// StartUDP starts a sender of a channel. It runs until Close or the simulator's Close.
func (s *Sim) StartUDP(o UDPOptions) (*UDPSender, error) {
	s.mu.Lock()
	ch := s.channels[o.Channel]
	s.mu.Unlock()
	if ch == nil {
		return nil, fmt.Errorf("livetest: no channel %q", o.Channel)
	}
	o.To = netip.AddrPortFrom(o.To.Addr().Unmap(), o.To.Port())
	if !o.To.IsValid() || o.To.Port() == 0 {
		return nil, errors.New("livetest: a UDP sender needs an address with a port")
	}
	u := &UDPSender{s: s, o: o, ch: ch, seq: 0x4000}
	group := o.To.Addr().IsMulticast()
	if group {
		if u.o.Interface == "" {
			u.o.Interface = "lo"
		}
		ifi, err := net.InterfaceByName(u.o.Interface)
		if err != nil {
			return nil, err
		}
		u.ifi = ifi
	}
	if !u.o.From.IsValid() {
		from, err := u.defaultFrom()
		if err != nil {
			return nil, err
		}
		u.o.From = from
	}
	conn, err := u.open(u.o.From)
	if err != nil {
		return nil, err
	}
	u.conn = conn
	if group {
		if u.watch, err = u.watcher(); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	u.ctx, u.cancel = context.WithCancel(s.ctx)
	context.AfterFunc(u.ctx, u.closeSockets)
	s.wg.Add(1)
	u.wg.Add(1)
	go func() { defer s.wg.Done(); defer u.wg.Done(); u.run() }()
	u.listen(conn, nil)
	if u.watch != nil {
		u.listen(u.watch, u.own)
	}
	return u, nil
}

// defaultFrom is the loopback address of the family, or for a group on another interface its
// first address of the family.
func (u *UDPSender) defaultFrom() (netip.Addr, error) {
	v6 := u.o.To.Addr().Is6()
	if u.ifi == nil || u.ifi.Flags&net.FlagLoopback != 0 {
		if v6 {
			return netip.IPv6Loopback(), nil
		}
		return netip.AddrFrom4([4]byte{127, 0, 0, 1}), nil
	}
	addrs, err := u.ifi.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap().Is6() == v6 {
			return p.Addr().Unmap(), nil
		}
	}
	return netip.Addr{}, fmt.Errorf("livetest: interface %s has no address of the family", u.ifi.Name)
}

// open binds a sending socket on from; for a group it sends on the interface with TTL 0 and
// loopback on.
func (u *UDPSender) open(from netip.Addr) (*net.UDPConn, error) {
	network := "udp4"
	if from.Is6() {
		network = "udp6"
	}
	addr := net.UDPAddrFromAddrPort(netip.AddrPortFrom(from, 0))
	if from.Is6() && from.IsLinkLocalUnicast() && u.ifi != nil {
		addr.Zone = u.ifi.Name
	}
	conn, err := net.ListenUDP(network, addr)
	if err != nil {
		return nil, err
	}
	if u.ifi == nil {
		return conn, nil
	}
	if from.Is4() {
		p := ipv4.NewPacketConn(conn)
		err = errors.Join(p.SetMulticastInterface(u.ifi), p.SetMulticastTTL(0), p.SetMulticastLoopback(true))
	} else {
		p := ipv6.NewPacketConn(conn)
		err = errors.Join(p.SetMulticastInterface(u.ifi), p.SetMulticastHopLimit(0), p.SetMulticastLoopback(true))
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// watcher joins the group itself (SO_REUSEADDR, next to the receiver) to count datagrams from
// addresses that are not the sender's.
func (u *UDPSender) watcher() (*net.UDPConn, error) {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		}); err != nil {
			return err
		}
		return serr
	}}
	network := "udp4"
	if u.o.To.Addr().Is6() {
		network = "udp6"
	}
	pc, err := lc.ListenPacket(context.Background(), network, u.o.To.String())
	if err != nil {
		return nil, err
	}
	conn := pc.(*net.UDPConn)
	g := &net.UDPAddr{IP: u.o.To.Addr().AsSlice()}
	if u.o.To.Addr().Is4() {
		err = ipv4.NewPacketConn(conn).JoinGroup(u.ifi, g)
	} else {
		err = ipv6.NewPacketConn(conn).JoinGroup(u.ifi, g)
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// own reports the sender's own addresses (stream and spoofed), which the watcher ignores.
func (u *UDPSender) own(src netip.AddrPort) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if src == u.conn.LocalAddr().(*net.UDPAddr).AddrPort() {
		return true
	}
	return u.spoof != nil && src == u.spoof.LocalAddr().(*net.UDPAddr).AddrPort()
}

// listen counts every datagram that arrives at conn (skip: datagrams to ignore) as Back.
func (u *UDPSender) listen(conn *net.UDPConn, skip func(netip.AddrPort) bool) {
	u.s.wg.Add(1)
	u.wg.Add(1)
	go func() {
		defer u.s.wg.Done()
		defer u.wg.Done()
		buf := make([]byte, 64<<10)
		for {
			_, src, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
			if skip != nil && skip(src) {
				continue
			}
			u.mu.Lock()
			u.stats.Back++
			u.mu.Unlock()
		}
	}()
}

// Addr is the sender's own address and port.
func (u *UDPSender) Addr() netip.AddrPort {
	a := u.conn.LocalAddr().(*net.UDPAddr).AddrPort()
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}

// Stats returns the counters.
func (u *UDPSender) Stats() UDPStats {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stats
}

// SetLoss leaves out every n-th TS packet (plain UDP) or every n-th datagram (RTP, its sequence
// number is used up); 0 heals.
func (u *UDPSender) SetLoss(every int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.lossEvery = max(every, 0)
}

// SetSpoof sends after every n-th datagram of the stream one more datagram of stuffing packets
// from the address from (on loopback any 127.0.0.0/8 address stands in for a forged sender; a
// real forgery needs a raw socket). n 0 ends it.
func (u *UDPSender) SetSpoof(from netip.Addr, every int) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.spoof != nil {
		_ = u.spoof.Close()
		u.spoof = nil
	}
	u.spoofEvery = 0
	if every <= 0 {
		return nil
	}
	conn, err := u.open(from.Unmap())
	if err != nil {
		return err
	}
	u.spoof, u.spoofEvery = conn, every
	u.listen(conn, nil)
	return nil
}

// Flood sends n datagrams of stuffing packets at once from the sender's own address: above the
// flood limit of the receiver they are dropped and counted there.
func (u *UDPSender) Flood(n int) error {
	d := stuffing()
	for range n {
		if _, err := u.conn.WriteToUDPAddrPort(d, u.o.To); err != nil {
			return err
		}
		u.mu.Lock()
		u.stats.Flooded++
		u.stats.Datagrams++
		u.stats.Bytes += int64(len(d))
		u.mu.Unlock()
	}
	return nil
}

// Close stops the sender and closes its sockets.
func (u *UDPSender) Close() {
	u.cancel()
	u.wg.Wait()
}

func (u *UDPSender) closeSockets() {
	_ = u.conn.Close()
	if u.watch != nil {
		_ = u.watch.Close()
	}
	u.mu.Lock()
	if u.spoof != nil {
		_ = u.spoof.Close()
	}
	u.mu.Unlock()
}

// stuffing is one datagram of stuffing packets.
func stuffing() []byte {
	d := make([]byte, 0, PacketsPerDatagram*PacketSize)
	for range PacketsPerDatagram {
		d = append(d, nullPacket...)
	}
	return d
}

// run plays the channel's live timeline: the packets due by the simulator's clock, in datagrams
// of PacketsPerDatagram.
func (u *UDPSender) run() {
	s := u.s
	s.mu.Lock()
	eras := u.ch.eras
	now := s.Now()
	s.mu.Unlock()
	r := &tsReader{k: startCursor(eras, now, false), cc: map[uint16]byte{}}
	pending := make([]byte, 0, 64*PacketSize)
	var count int64
	jumped := map[uint16]bool{} // PIDs with a lost packet since their last sent one
	for u.ctx.Err() == nil {
		s.mu.Lock()
		f, eras := u.ch.fault, u.ch.eras
		clock := s.Now()
		s.mu.Unlock()
		if !f.Stall {
			for r.k.due(eras) <= clock {
				start := len(pending)
				pmt := eras[r.k.era].loop.pmtPID
				pending = r.packet(eras, f, pending)
				if len(pending) == start {
					continue
				}
				count++
				u.mu.Lock()
				every := u.lossEvery
				pid, payload := packetPID(pending[start:]), pending[start+3]&0x10 != 0
				switch {
				case !u.o.RTP && every > 0 && count%int64(every) == 0:
					if payload {
						u.stats.LostPackets++
						if pid != PIDPAT && pid != pmt && !jumped[pid] {
							u.stats.LostJumps++
							jumped[pid] = true
						}
					}
					pending = pending[:start]
				case payload:
					jumped[pid] = false
				}
				u.mu.Unlock()
				for len(pending) >= PacketsPerDatagram*PacketSize {
					if !u.send(pending[:PacketsPerDatagram*PacketSize], clock) {
						return
					}
					pending = append(pending[:0], pending[PacketsPerDatagram*PacketSize:]...)
				}
			}
		}
		if !s.sleep(u.ctx, 2*time.Millisecond) {
			return
		}
	}
}

// send sends one datagram of the stream, in RTP when asked, and a spoofed one after every n-th.
func (u *UDPSender) send(ts []byte, clock time.Duration) bool {
	u.mu.Lock()
	d := ts
	if u.o.RTP {
		seq := u.seq
		u.seq++
		u.rtpN++
		if u.lossEvery > 0 && u.rtpN%int64(u.lossEvery) == 0 {
			u.stats.LostDatagrams++
			u.mu.Unlock()
			return true
		}
		h := make([]byte, 12, 12+len(ts))
		h[0], h[1] = 0x80, RTPPayloadTS
		binary.BigEndian.PutUint16(h[2:4], seq)
		binary.BigEndian.PutUint32(h[4:8], uint32(clock.Microseconds()*9/100&0xFFFFFFFF)) // 90 kHz, wrapping
		binary.BigEndian.PutUint32(h[8:12], 0x51C0CA7)
		d = append(h, ts...)
	}
	u.sent++
	var spoof *net.UDPConn
	if u.spoof != nil && u.sent%int64(u.spoofEvery) == 0 {
		spoof = u.spoof
	}
	u.mu.Unlock()
	if _, err := u.conn.WriteToUDPAddrPort(d, u.o.To); err != nil {
		return u.ctx.Err() == nil
	}
	u.mu.Lock()
	u.stats.Datagrams++
	u.stats.Bytes += int64(len(d))
	u.stats.Packets += int64(len(ts) / PacketSize)
	u.mu.Unlock()
	if spoof != nil {
		if _, err := spoof.WriteToUDPAddrPort(stuffing(), u.o.To); err == nil {
			u.mu.Lock()
			u.stats.Spoofed++
			u.mu.Unlock()
		}
	}
	return true
}
