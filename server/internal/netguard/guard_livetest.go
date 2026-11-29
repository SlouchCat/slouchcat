//go:build livetest

package netguard

import (
	"errors"
	"net/netip"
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
