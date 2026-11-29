//go:build livetest

package netguard

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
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

// MapTestTarget (stage H): a home network address is dialled at the simulator only for a guard
// whose fixed targets contain it, after the guard checked it; the sensor sees the home address;
// the simulator address itself stays refused; nothing is mapped after remove.
func TestMapTestTarget(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	sim := netip.MustParseAddrPort(ln.Addr().String())
	home := netip.MustParseAddrPort("192.168.1.20:9981")
	remove, err := MapTestTarget(home, sim)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	sensor := func(_, address string, _ syscall.RawConn) error {
		seen = append(seen, address)
		if address != home.String() {
			return errors.New("sensor: forbidden")
		}
		return nil
	}
	d := &net.Dialer{Timeout: 2 * time.Second}
	with := NewGuard(Rules{Targets: []Target{{Proto: ProtoTCP, Prefix: netip.PrefixFrom(home.Addr(), 32), Ports: Ports{9981, 9981}}}})
	without := NewGuard(Rules{})
	dial := func(g *Guard, address string) error {
		c, err := g.DialContext(d, sensor)(t.Context(), "tcp", address)
		if err == nil {
			_ = c.Close()
		}
		return err
	}
	if err := dial(with, home.String()); err != nil {
		t.Fatalf("source with the target: %v", err)
	}
	for _, c := range []struct {
		g    *Guard
		addr string
	}{{without, home.String()}, {with, "192.168.1.20:22"}, {with, sim.String()}, {without, sim.String()}} {
		if err := dial(c.g, c.addr); !errors.Is(err, ErrRefused) {
			t.Errorf("dial %s: %v, want refused", c.addr, err)
		}
	}
	if !slices.Equal(seen, []string{home.String()}) {
		t.Errorf("sensor saw %v", seen)
	}
	deadline := time.Now().Add(2 * time.Second)
	for accepted.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := accepted.Load(); n != 1 {
		t.Errorf("simulator accepted %d connections, want 1", n)
	}
	if _, err := MapTestTarget(home, netip.MustParseAddrPort("127.0.0.1:1")); err == nil {
		t.Error("second simulator for the same home address accepted")
	}
	for _, c := range [][2]string{
		{"127.0.0.1:9981", sim.String()}, {"169.254.169.254:80", sim.String()}, {"203.0.113.5:80", sim.String()},
		{"192.168.1.21:0", sim.String()}, {"239.1.1.1:5000", sim.String()}, {"192.168.1.21:80", "192.168.1.5:80"},
	} {
		if _, err := MapTestTarget(netip.MustParseAddrPort(c[0]), netip.MustParseAddrPort(c[1])); err == nil {
			t.Errorf("MapTestTarget(%s, %s) accepted", c[0], c[1])
		}
	}
	remove()
	remove()
	seen = nil
	refuse := func(_, address string, _ syscall.RawConn) error {
		seen = append(seen, address)
		return errors.New("sensor: stop")
	}
	if _, err := with.DialContext(d, refuse)(t.Context(), "tcp", home.String()); err == nil {
		t.Error("dial after remove reached something")
	}
	if !slices.Equal(seen, []string{home.String()}) || accepted.Load() != 1 {
		t.Errorf("after remove: sensor %v, accepted %d", seen, accepted.Load())
	}
}
