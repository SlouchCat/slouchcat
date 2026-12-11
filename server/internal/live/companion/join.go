package companion

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"golang.org/x/sys/unix"
)

// joinGroup is the Joiner of production (section 8.3): one socket per group, bound to group and
// port, with IP_MULTICAST_ALL (IPV6_MULTICAST_ALL) off so no other group's packets on the same
// port arrive, joined on the named interface with JoinGroup or, with a source,
// JoinSourceSpecificGroup. The kernel speaks IGMPv2 or v3 (MLDv1 or v2) as the network needs.
func joinGroup(j Join) (*os.File, error) {
	ifi, err := net.InterfaceByName(j.Interface)
	if err != nil {
		return nil, fmt.Errorf("interface: %w", err)
	}
	network := "udp6"
	if j.Group.Is4() {
		network = "udp4"
	}
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var optErr error
		err := c.Control(func(fd uintptr) {
			s := int(fd)
			if optErr = unix.SetsockoptInt(s, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); optErr != nil {
				return
			}
			if j.Group.Is4() {
				optErr = unix.SetsockoptInt(s, unix.IPPROTO_IP, unix.IP_MULTICAST_ALL, 0)
			} else {
				optErr = unix.SetsockoptInt(s, unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_ALL, 0)
			}
		})
		if err != nil {
			return err
		}
		return optErr
	}}
	pc, err := lc.ListenPacket(context.Background(), network, netip.AddrPortFrom(j.Group, j.Port).String())
	if err != nil {
		return nil, fmt.Errorf("bind: %w", err)
	}
	conn := pc.(*net.UDPConn) // ListenPacket of udp4/udp6 is a *net.UDPConn
	defer func() { _ = conn.Close() }()
	group := &net.UDPAddr{IP: j.Group.AsSlice()}
	switch {
	case j.Group.Is4() && j.Source.IsValid():
		err = ipv4.NewPacketConn(conn).JoinSourceSpecificGroup(ifi, group, &net.UDPAddr{IP: j.Source.AsSlice()})
	case j.Group.Is4():
		err = ipv4.NewPacketConn(conn).JoinGroup(ifi, group)
	case j.Source.IsValid():
		err = ipv6.NewPacketConn(conn).JoinSourceSpecificGroup(ifi, group, &net.UDPAddr{IP: j.Source.AsSlice()})
	default:
		err = ipv6.NewPacketConn(conn).JoinGroup(ifi, group)
	}
	if err != nil {
		return nil, fmt.Errorf("join: %w", err)
	}
	// The duplicate keeps the socket and its membership after conn closes.
	f, err := conn.File()
	if err != nil {
		return nil, fmt.Errorf("socket file: %w", err)
	}
	return f, nil
}
