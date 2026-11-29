//go:build !linux

package ingest

import (
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// bindGroup needs Linux, the only platform of the image: elsewhere a group cannot be bound
// without also receiving the other groups of the port.
func bindGroup(netip.AddrPort) (*net.UDPConn, error) {
	return nil, errors.New("multicast reception needs Linux")
}

// receiveBuffer is unknown outside Linux.
func receiveBuffer(syscall.RawConn) int { return 0 }
