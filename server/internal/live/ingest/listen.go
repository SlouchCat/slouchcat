package ingest

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// Values of the UDP socket (security 4.10, assumptions).
const (
	// MinUDPPort is the lowest port a UDP source may listen on.
	MinUDPPort = 1024
	// ReceiveBuffer is the receive buffer the socket asks for. Without CAP_NET_ADMIN the kernel
	// grants at most net.core.rmem_max of the host; the value reached is in UDPStats (R-H5).
	ReceiveBuffer = 4 << 20
)

// socket is the receiving end of a UDP source. It has no method that sends: the receiver never
// writes on its socket, also no RTCP and no answer (security 4.10; TestUDPReceiverNeverWrites).
// The membership of a group is announced by the kernel, not by the receiver.
type socket struct {
	conn *net.UDPConn
}

func (s socket) read(b []byte) (int, netip.AddrPort, error) { return s.conn.ReadFromUDPAddrPort(b) }
func (s socket) deadline(t time.Time) error                 { return s.conn.SetReadDeadline(t) }
func (s socket) close()                                     { _ = s.conn.Close() }

// chooseInterface returns the listening interface of a source: the one the administrator chose
// (live_sources.listen_interface), up, not loopback in the release build (A-7), with the
// MULTICAST flag to join a group (the loopback of the test build excepted, which joins without
// it).
func chooseInterface(name string, multicast bool) (*net.Interface, error) {
	if name == "" {
		return nil, errors.New("no listening interface")
	}
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	loopback := ifi.Flags&net.FlagLoopback != 0
	switch {
	case ifi.Flags&net.FlagUp == 0:
		return nil, errors.New("interface down")
	case loopback && !loopbackListen:
		return nil, errors.New("loopback is no listening interface")
	case multicast && !loopback && ifi.Flags&net.FlagMulticast == 0:
		return nil, errors.New("interface without multicast")
	}
	return ifi, nil
}

// listenAddress is the address of ifi a unicast source binds to (never 0.0.0.0 or ::): the first
// IPv4 address that is not link-local, with v6 the first such IPv6 address.
func listenAddress(ifi *net.Interface, v6 bool) (netip.Addr, error) {
	addrs, err := ifi.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := p.Addr().Unmap()
		if ip.Is6() == v6 && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() {
			return ip, nil
		}
	}
	return netip.Addr{}, errors.New("interface without an address of the family")
}

// openSocket binds the socket of t on ifi: a unicast source on the interface's address with
// the port, a group on the group address with the port (so the kernel delivers only that group;
// a socket on the interface's own address receives no multicast), joined on ifi only, for the
// named sender only when the entry names one (SSM, IGMPv3 or MLDv2). SO_REUSEADDR is set for a
// group only (several programs of one group, 04 O-11), IP_MULTICAST_ALL is off. It asks for
// ReceiveBuffer and returns the buffer the kernel granted.
func openSocket(ctx context.Context, t UDPTarget, ifi *net.Interface) (socket, int, error) {
	multicast := t.Group.IsValid()
	var bind netip.Addr
	if multicast {
		bind = t.Group
	} else {
		v6 := t.Sender.IsValid() && t.Sender.Is6()
		a, err := listenAddress(ifi, v6)
		if err != nil && !t.Sender.IsValid() {
			a, err = listenAddress(ifi, true)
		}
		if err != nil {
			return socket{}, 0, err
		}
		bind = a
	}
	if bind.IsUnspecified() || !bind.IsValid() {
		return socket{}, 0, errors.New("unspecified listening address")
	}
	var conn *net.UDPConn
	if multicast {
		// The standard library binds a socket for a group to the wildcard address (it would
		// receive every group of the port); bindGroup binds to the group itself.
		c, err := bindGroup(netip.AddrPortFrom(bind, t.Port))
		if err != nil {
			return socket{}, 0, err
		}
		conn = c
	} else {
		network := "udp4"
		if bind.Is6() {
			network = "udp6"
		}
		var lc net.ListenConfig
		pc, err := lc.ListenPacket(ctx, network, netip.AddrPortFrom(bind, t.Port).String())
		if err != nil {
			return socket{}, 0, err
		}
		c, ok := pc.(*net.UDPConn)
		if !ok {
			_ = pc.Close()
			return socket{}, 0, errors.New("not a UDP socket")
		}
		conn = c
	}
	if la, ok := conn.LocalAddr().(*net.UDPAddr); !ok || la.IP.IsUnspecified() {
		_ = conn.Close()
		return socket{}, 0, errors.New("socket bound to an unspecified address")
	}
	_ = conn.SetReadBuffer(ReceiveBuffer) // the kernel caps it; the value reached is read below
	if multicast {
		if err := join(conn, ifi, t.Group, t.Sender); err != nil {
			_ = conn.Close()
			return socket{}, 0, err
		}
	}
	got := 0
	if rc, err := conn.SyscallConn(); err == nil {
		got = receiveBuffer(rc)
	}
	return socket{conn: conn}, got, nil
}

// join makes conn a member of group on ifi, for sender only when it is set (SSM).
func join(conn *net.UDPConn, ifi *net.Interface, group, sender netip.Addr) error {
	g := &net.UDPAddr{IP: group.AsSlice()}
	if group.Is4() {
		p := ipv4.NewPacketConn(conn)
		if sender.IsValid() {
			return p.JoinSourceSpecificGroup(ifi, g, &net.UDPAddr{IP: sender.AsSlice()})
		}
		return p.JoinGroup(ifi, g)
	}
	p := ipv6.NewPacketConn(conn)
	if sender.IsValid() {
		return p.JoinSourceSpecificGroup(ifi, g, &net.UDPAddr{IP: sender.AsSlice()})
	}
	return p.JoinGroup(ifi, g)
}
