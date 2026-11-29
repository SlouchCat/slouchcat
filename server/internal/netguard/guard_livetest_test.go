//go:build livetest

package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

// The test build lets exactly the registered simulator address through: another port on
// loopback and every other local address stay refused, and the allowance ends with remove.
func TestGuardTestTarget(t *testing.T) {
	g := &Guard{own: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}
	sim := netip.MustParseAddrPort("127.0.0.1:8190")
	remove, err := AllowTestTarget(sim)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Check(sim); err != nil {
		t.Errorf("simulator refused: %v", err)
	}
	for _, a := range []string{"127.0.0.1:8096", "127.0.0.2:8190", "192.168.1.1:8190"} {
		if err := g.Check(netip.MustParseAddrPort(a)); !errors.Is(err, ErrRefused) {
			t.Errorf("Check(%s) = %v, want refused", a, err)
		}
	}
	remove()
	remove()
	if err := g.Check(sim); !errors.Is(err, ErrRefused) {
		t.Errorf("after remove: %v", err)
	}
	for _, a := range []string{"192.168.1.20:8190", "127.0.0.1:0"} {
		if _, err := AllowTestTarget(netip.MustParseAddrPort(a)); err == nil {
			t.Errorf("AllowTestTarget(%s) accepted", a)
		}
	}
}
