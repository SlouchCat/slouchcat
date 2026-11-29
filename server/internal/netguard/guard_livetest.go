//go:build livetest

package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
)

// The test build (tag livetest: the Go tests of live TV and the e2e binary) lets a Guard reach
// the source simulator, and nothing else local: exactly the loopback addresses and ports that
// AllowTestTarget registered. Another port on loopback (the server's own 127.0.0.1:8096, a
// database, a debugger) stays refused, as in the release build, which has neither this file nor
// the function (concept 28 test plan 2.1, pattern internal/radio/dialer_radiotest.go). No
// environment variable switches it.
var testTargets struct {
	sync.Mutex
	set map[netip.AddrPort]int
}

// AllowTestTarget lets every Guard of the test build reach ap, a loopback address and port of
// the source simulator, until remove is called. Any other address is an error.
func AllowTestTarget(ap netip.AddrPort) (remove func(), err error) {
	ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	if !ap.Addr().IsLoopback() || ap.Port() == 0 {
		return nil, errors.New("netguard: a test target is a loopback address with a port")
	}
	testTargets.Lock()
	defer testTargets.Unlock()
	if testTargets.set == nil {
		testTargets.set = map[netip.AddrPort]int{}
	}
	testTargets.set[ap]++
	var once sync.Once
	return func() {
		once.Do(func() {
			testTargets.Lock()
			defer testTargets.Unlock()
			if testTargets.set[ap]--; testTargets.set[ap] <= 0 {
				delete(testTargets.set, ap)
			}
		})
	}, nil
}

func testTarget(ap netip.AddrPort) bool {
	ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	testTargets.Lock()
	defer testTargets.Unlock()
	return testTargets.set[ap] > 0
}

// testMaps are the home network addresses of the tests (stage H) and the simulator addresses
// that stand in for them.
var testMaps struct {
	sync.Mutex
	m map[netip.AddrPort]testMap
}

type testMap struct {
	sim netip.AddrPort
	n   int
}

// MapTestTarget makes the dialers of the test build (Guard.DialContext) dial sim, a loopback
// address and port of the source simulator, whenever they are to dial home, an address and port
// in the household's network (192.168.1.20:9981 of the acceptance tests), until remove is called.
// The guard still decides on home: a source reaches the simulator only when home is one of its
// fixed targets, and the simulator address itself stays refused unless AllowTestTarget opened
// it. So the tests of stage H run with the addresses of the concept on a machine that has none
// of them. The release build has no mapping (guard_release.go).
func MapTestTarget(home, sim netip.AddrPort) (remove func(), err error) {
	home = netip.AddrPortFrom(home.Addr().Unmap(), home.Port())
	sim = netip.AddrPortFrom(sim.Addr().Unmap(), sim.Port())
	if !sim.Addr().IsLoopback() || sim.Port() == 0 {
		return nil, errors.New("netguard: a mapped simulator address is a loopback address with a port")
	}
	if home.Port() == 0 || !Local(home.Addr()) || neverReason(home.Addr()) != "" || home.Addr().IsMulticast() {
		return nil, errors.New("netguard: a mapped test target is a confirmable home network address with a port")
	}
	testMaps.Lock()
	defer testMaps.Unlock()
	if testMaps.m == nil {
		testMaps.m = map[netip.AddrPort]testMap{}
	}
	if cur, ok := testMaps.m[home]; ok && cur.sim != sim {
		return nil, fmt.Errorf("netguard: %s is already mapped to another simulator", home)
	}
	cur := testMaps.m[home]
	testMaps.m[home] = testMap{sim: sim, n: cur.n + 1}
	var once sync.Once
	return func() {
		once.Do(func() {
			testMaps.Lock()
			defer testMaps.Unlock()
			cur := testMaps.m[home]
			if cur.n--; cur.n <= 0 {
				delete(testMaps.m, home)
			} else {
				testMaps.m[home] = cur
			}
		})
	}, nil
}

func mappedTarget(ap netip.AddrPort) (netip.AddrPort, bool) {
	testMaps.Lock()
	defer testMaps.Unlock()
	m, ok := testMaps.m[ap]
	return m.sim, ok
}

func anyMapped() bool {
	testMaps.Lock()
	defer testMaps.Unlock()
	return len(testMaps.m) > 0
}

// testDial dials as d does, except for an address that MapTestTarget mapped: the name is
// resolved here, and for each address the guard checks the mapped home address first and next
// sees it (the target sensor counts home, not the simulator); only then is the simulator
// dialled. Every address that is not mapped is dialled through d, whose Control is the guard.
func (g *Guard) testDial(d *net.Dialer, next ControlFunc) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if !anyMapped() {
			return d.DialContext(ctx, network, address)
		}
		host, portText, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		port, err := strconv.ParseUint(portText, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("%w: unparsable port", ErrRefused)
		}
		var addrs []netip.Addr
		if a, err := netip.ParseAddr(host); err == nil {
			addrs = []netip.Addr{a}
		} else {
			r := d.Resolver
			if r == nil {
				r = net.DefaultResolver
			}
			if addrs, err = r.LookupNetIP(ctx, "ip", host); err != nil {
				return nil, &net.OpError{Op: "dial", Net: network, Err: err}
			}
		}
		var first error
		for _, a := range addrs {
			ap := netip.AddrPortFrom(a.Unmap(), uint16(port))
			sim, mapped := mappedTarget(ap)
			var c net.Conn
			if !mapped {
				c, err = d.DialContext(ctx, network, ap.String())
			} else if err = g.Check(ap); err == nil {
				if next != nil {
					err = next(network, ap.String(), nil)
				}
				if err == nil {
					plain := net.Dialer{Timeout: d.Timeout, KeepAlive: d.KeepAlive}
					c, err = plain.DialContext(ctx, network, sim.String())
				}
			}
			if err == nil {
				return c, nil
			}
			if first == nil {
				first = err
			}
		}
		if first == nil {
			first = &net.OpError{Op: "dial", Net: network, Err: errors.New("no address")}
		}
		return nil, first
	}
}
