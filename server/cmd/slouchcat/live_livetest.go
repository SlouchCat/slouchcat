//go:build livetest

package main

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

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

// liveFreeEnv names a file for the e2e binary whose two numbers «free total» (bytes) are the free
// space of the location «Timeshift»: the test free space of stage 4 (O-7, Marco's list 18 4.7 (5)),
// which a spec writes to fill the location to its reserve. Without the variable the server asks
// statfs; while the file is missing too. Only this build reads it.
const liveFreeEnv = "SLOUCHCAT_TEST_LIVE_FREE"

// liveTestFree returns the free space of the location for storage.Options.Free: nil (statfs)
// without SLOUCHCAT_TEST_LIVE_FREE.
func liveTestFree(log *slog.Logger) func(dir string) (free, total uint64, err error) {
	file := strings.TrimSpace(os.Getenv(liveFreeEnv))
	if file == "" {
		return nil
	}
	log.Warn("test build: the free space of the timeshift location comes from a file", "env", liveFreeEnv)
	return func(dir string) (free, total uint64, err error) {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the file of the test build's own variable
		if os.IsNotExist(err) {
			var st unix.Statfs_t
			if err := unix.Statfs(dir, &st); err != nil {
				return 0, 0, err
			}
			bs := uint64(st.Bsize) //nolint:gosec // G115: the block size is positive
			return st.Bavail * bs, st.Blocks * bs, nil
		}
		if err != nil {
			return 0, 0, err
		}
		f := strings.Fields(string(b))
		if len(f) != 2 {
			return 0, 0, fmt.Errorf("%s: want «free total»", liveFreeEnv)
		}
		if free, err = strconv.ParseUint(f[0], 10, 64); err == nil {
			total, err = strconv.ParseUint(f[1], 10, 64)
		}
		return free, total, err
	}
}
