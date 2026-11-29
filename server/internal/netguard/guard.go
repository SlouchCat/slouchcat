package netguard

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"syscall"
)

// Guard is the dial check of one live TV source (concept 28, architecture T-5 and 10.9, security
// 4.1 and 4.4): it sits in net.Dialer.Control of that source's transport, so it sees the address
// every connection really dials, after the name was resolved, for the list, every channel,
// redirect, sublist, segment and key, and anew for each connection of a name whose answer changes
// (DNS rebinding, SM-05). It decides on the address and port only, never on a name.
//
// A public address passes. Every address Local refuses is refused, and so are the server's own
// addresses (read from its interfaces when the guard is made), whatever class they have: they
// are never a target of a source. Stage 1a has no fixed targets (security 4.5): a source reaches
// public addresses only. Fixed targets of a source, and any other narrowly limited allowance,
// belong in Check, the one place that lets a local address through.
//
// Unlike Clients.For and LocalHost, a Guard never decides on a lookup of its own: the package
// live never uses those two (security 4.1 point 2; checked by TestLiveUsesOnlyTheGuard).
type Guard struct {
	own []netip.Addr
}

// NewGuard returns the guard of a source. Each source and rule revision gets its own guard and
// transport (SM-02), so no source dials over a connection another one opened.
func NewGuard() *Guard {
	return &Guard{own: ownAddrs()}
}

// ownAddrs reads the addresses of the server's interfaces (in a container: the container's own;
// in network mode "host": the host's). A failed read leaves the list empty; the addresses of a
// container are private and refused by Local anyway.
func ownAddrs() []netip.Addr {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out
}

// Check reports whether a connection to ap may be made: nil for a public address that is none
// of the server's own, else an error that wraps ErrRefused. The error names the address, never
// a URL.
func (g *Guard) Check(ap netip.AddrPort) error {
	a := ap.Addr().Unmap()
	if testTarget(ap) {
		// Only the test build (tag livetest) lets the source simulator on loopback through.
		return nil
	}
	if slices.Contains(g.own, a) {
		return fmt.Errorf("%w: own address %s", ErrRefused, a)
	}
	if Local(a) {
		return fmt.Errorf("%w: %s", ErrRefused, a)
	}
	return nil
}

// Control is the net.Dialer.Control of the source's transport.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparsable address", ErrRefused)
	}
	return g.Check(ap)
}
