//go:build linux

package ingest

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// bindGroup returns a UDP socket bound to the group and port itself, so the kernel delivers
// only that group's datagrams: SO_REUSEADDR, so several programs of one group each get their
// own socket (04 O-11), and IP_MULTICAST_ALL (IPV6_MULTICAST_ALL) off, so it receives only the
// groups it joined itself, not those another socket of the server joined on the same port. The
// caller joins the group.
func bindGroup(g netip.AddrPort) (*net.UDPConn, error) {
	family, level, all := unix.AF_INET, unix.IPPROTO_IP, unix.IP_MULTICAST_ALL
	var sa unix.Sockaddr = &unix.SockaddrInet4{Port: int(g.Port()), Addr: g.Addr().As4()}
	if g.Addr().Is6() {
		family, level, all = unix.AF_INET6, unix.IPPROTO_IPV6, unix.IPV6_MULTICAST_ALL
		sa = &unix.SockaddrInet6{Port: int(g.Port()), Addr: g.Addr().As16()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.IPPROTO_UDP)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		_ = unix.Close(fd)
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err := unix.SetsockoptInt(fd, level, all, 0); err != nil {
		_ = unix.Close(fd)
		return nil, os.NewSyscallError("setsockopt", err)
	}
	if err := unix.Bind(fd, sa); err != nil {
		_ = unix.Close(fd)
		return nil, os.NewSyscallError("bind", err)
	}
	f := os.NewFile(uintptr(fd), "udp-group")
	defer f.Close()
	pc, err := net.FilePacketConn(f) // duplicates the descriptor
	if err != nil {
		return nil, err
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		_ = pc.Close()
		return nil, errors.New("not a UDP socket")
	}
	return conn, nil
}

// receiveBuffer is the receive buffer the kernel granted, in the unit of the request: Linux
// reports twice the value it accepted (the extra half is its bookkeeping), so it is halved.
func receiveBuffer(c syscall.RawConn) int {
	n := 0
	_ = c.Control(func(fd uintptr) {
		if v, err := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_RCVBUF); err == nil {
			n = v / 2
		}
	})
	return n
}
