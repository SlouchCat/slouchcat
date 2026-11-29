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

// socket is the receiving end of a UDP source: the socket of a group (groupSocket) or the
// share of a receiver in the socket of a unicast address and port (udp_share.go). It has no
// method that sends: the receiver never writes on its socket, also no RTCP and no answer
// (security 4.10; TestUDPReceiverNeverWrites). The membership of a group is announced by the
// kernel, not by the receiver.
type socket interface {
	read(b []byte) (int, netip.AddrPort, error)
	deadline(t time.Time) error
	// close may be called more than once.
	close()
	// local is the address and port the socket is bound to.
	local() netip.AddrPort
	// takeDropped returns and resets the datagrams of the receiver's sender that the socket
	// dropped because the receiver was behind (a shared socket only).
	takeDropped() int64
}

// groupSocket is the socket of one receiver of a multicast group.
type groupSocket struct {
	conn *net.UDPConn
}

func (s groupSocket) read(b []byte) (int, netip.AddrPort, error) {
	return s.conn.ReadFromUDPAddrPort(b)
}
func (s groupSocket) deadline(t time.Time) error { return s.conn.SetReadDeadline(t) }
func (s groupSocket) close()                     { _ = s.conn.Close() }
func (s groupSocket) local() netip.AddrPort      { return localAddrPort(s.conn) }
func (s groupSocket) takeDropped() int64         { return 0 }

func localAddrPort(c *net.UDPConn) netip.AddrPort {
	if la, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return la.AddrPort()
	}
	return netip.AddrPort{}
}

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

// listenAddress is the address of ifi a unicast source with sender binds to (never 0.0.0.0 or
// ::): of the sender's family, the address whose network holds the sender, else the first one;
// never a link-local address.
func listenAddress(ifi *net.Interface, sender netip.Addr) (netip.Addr, error) {
	addrs, err := ifi.Addrs()
	if err != nil {
		return netip.Addr{}, err
	}
	var first netip.Addr
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := p.Addr().Unmap()
		if ip.Is6() != sender.Is6() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		if netip.PrefixFrom(ip, p.Bits()).Masked().Contains(sender) {
			return ip, nil
		}
		if !first.IsValid() {
			first = ip
		}
	}
	if first.IsValid() {
		return first, nil
	}
	return netip.Addr{}, errors.New("interface without an address of the family")
}

// openSocket binds the socket of t on ifi: a unicast source on the interface's address with
// the port (listenAddress; shared with the other receivers of that address and port,
// openShared), a group on the group address with the port (so the kernel delivers only that
// group; a socket on the interface's own address receives no multicast), joined on ifi only, for
// the named sender only when the entry names one (SSM, IGMPv3 or MLDv2). SO_REUSEADDR is set for
// a group only (several programs of one group, 04 O-11), IP_MULTICAST_ALL is off. It asks for
// ReceiveBuffer and returns the buffer the kernel granted.
func openSocket(ctx context.Context, t UDPTarget, ifi *net.Interface) (socket, int, error) {
	if !t.Group.IsValid() {
		bind, err := listenAddress(ifi, t.Sender)
		if err != nil {
			return nil, 0, err
		}
		return openShared(ctx, netip.AddrPortFrom(bind, t.Port), t.Sender)
	}
	// The standard library binds a socket for a group to the wildcard address (it would receive
	// every group of the port); bindGroup binds to the group itself.
	conn, err := bindGroup(netip.AddrPortFrom(t.Group, t.Port))
	if err != nil {
		return nil, 0, err
	}
	if la := localAddrPort(conn); !la.IsValid() || la.Addr().IsUnspecified() {
		_ = conn.Close()
		return nil, 0, errors.New("socket bound to an unspecified address")
	}
	_ = conn.SetReadBuffer(ReceiveBuffer) // the kernel caps it; the value reached is read below
	if err := join(conn, ifi, t.Group, t.Sender); err != nil {
		_ = conn.Close()
		return nil, 0, err
	}
	return groupSocket{conn: conn}, grantedBuffer(conn), nil
}

// grantedBuffer is the receive buffer the kernel granted conn.
func grantedBuffer(conn *net.UDPConn) int {
	if rc, err := conn.SyscallConn(); err == nil {
		return receiveBuffer(rc)
	}
	return 0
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
