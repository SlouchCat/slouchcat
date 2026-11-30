//go:build !livetest

package main

import "log/slog"

// liveTestTargets is empty in every build but the test build (tag livetest, live_livetest.go):
// the catalogue keeps its rule for local hosts and the guarded dialer reaches no local address
// (concept 28 SM-26; scripts/release-binary-check.sh refuses the tag).
func liveTestTargets(*slog.Logger) (local func(host string) bool, remove func()) {
	return nil, func() {}
}

// liveTestFree is nil in every build but the test build: the location «Timeshift» asks statfs.
func liveTestFree(*slog.Logger) func(dir string) (free, total uint64, err error) { return nil }
