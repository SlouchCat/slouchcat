//go:build !livetest

package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

// The release build lets no Guard reach loopback, also not a port the test build would allow
// for the simulator (security SM-26).
func TestGuardReleaseRefusesLoopback(t *testing.T) {
	g := &Guard{}
	for _, a := range []string{"127.0.0.1:8190", "[::1]:8190", "127.0.0.1:8096"} {
		if err := g.Check(netip.MustParseAddrPort(a)); !errors.Is(err, ErrRefused) {
			t.Errorf("release build: Check(%s) = %v, want refused", a, err)
		}
	}
}
