//go:build !livetest

package netguard

import (
	"context"
	"net"
	"net/netip"
)

// testTarget is false in every build but the test build (tag livetest, guard_livetest.go): a
// release binary has no way to let a Guard reach a local address (security SM-26; the tag is
// refused by scripts/release-binary-check.sh).
func testTarget(netip.AddrPort) bool { return false }

// testDial is the dialer itself in every build but the test build: a release binary maps no
// address to another (MapTestTarget exists only with the tag livetest).
func (g *Guard) testDial(d *net.Dialer, _ ControlFunc) func(ctx context.Context, network, address string) (net.Conn, error) {
	return d.DialContext
}
