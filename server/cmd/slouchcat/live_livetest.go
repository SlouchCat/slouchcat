//go:build livetest

package main

import (
	"log/slog"
	"net/netip"
	"os"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// liveSimEnv names the address of the live TV source simulator (cmd/livesim) for the e2e binary
// bin/slouchcat-e2e (tag livetest): a loopback address with a port, for example 127.0.0.1:8188.
// Only this build reads it; the release binary has neither this file nor the variable.
const liveSimEnv = "SLOUCHCAT_TEST_LIVE_SIM"

// liveTestTargets lets the catalogue and the guarded dialer of the test build reach the
// simulator at the address of SLOUCHCAT_TEST_LIVE_SIM, and nothing else local (pattern
// internal/radio/dialer_radiotest.go): the catalogue treats only that host and port as public,
// netguard.AllowTestTarget opens only that address and port.
func liveTestTargets(log *slog.Logger) (local func(host string) bool, remove func()) {
	raw := strings.TrimSpace(os.Getenv(liveSimEnv))
	if raw == "" {
		return nil, func() {}
	}
	ap, err := netip.ParseAddrPort(raw)
	if err != nil {
		log.Warn("live simulator address ignored", "env", liveSimEnv, "err", err)
		return nil, func() {}
	}
	rm, err := netguard.AllowTestTarget(ap)
	if err != nil {
		log.Warn("live simulator address ignored", "env", liveSimEnv, "err", err)
		return nil, func() {}
	}
	log.Warn("test build: live TV may reach the source simulator", "addr", ap.String())
	sim := ap.Addr().Unmap().String()
	return func(host string) bool {
		if strings.Trim(host, "[]") == sim {
			return false
		}
		return catalog.LocalHost(host)
	}, rm
}
