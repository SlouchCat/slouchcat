//go:build !livetest

package netguard

import "net/netip"

// testTarget is false in every build but the test build (tag livetest, guard_livetest.go): a
// release binary has no way to let a Guard reach a local address (security SM-26; the tag is
// refused by scripts/release-binary-check.sh).
func testTarget(netip.AddrPort) bool { return false }
