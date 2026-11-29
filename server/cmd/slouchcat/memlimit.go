package main

import (
	"strconv"
	"strings"
)

// The memory limit of the Go runtime (concept 28, architecture 8.1 and O-31, resources 13 M-13,
// security SM-25; review of stage 1a, S4). Without a limit the garbage collector lets the heap grow
// to about twice what is live; the backlog, the feeders and the output pieces of live TV are in
// that heap, the rings are not (anonymous mappings outside it, streaming 3.2).
//
// The server sets the limit only when the operator set none (GOMEMLIMIT) and the container has a
// memory limit of its own (cgroup v2 memory.max, else v1 memory.limit_in_bytes): half of it. The
// architecture asks for «measured baseline plus the part of the byte budget beside the rings»;
// M-13, the measurement of that baseline, was dropped with the build approval (29 November 2026).
// Half is the assumption in its place: the other half of the container holds the rings (at most
// three quarters of the byte budget, 384 MiB with the default of 512), the live and film ffmpeg
// processes and the relays of the radio, which all live outside the Go heap. The limit is soft:
// near it the collector runs more often, it never stops an allocation. Below memLimitFloor the
// server sets nothing, a collector that runs all the time would cost more than it saves. Without
// a container limit nothing is set either: the host's RAM is no budget of this process.

const (
	memLimitShare = 0.5
	memLimitFloor = 256 << 20
)

// cgroupMemoryFiles are the memory limits of the container, cgroup v2 first.
var cgroupMemoryFiles = []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"}

// goMemoryLimit returns the limit the server sets and the file it came from; 0 when it sets none
// (GOMEMLIMIT set, no container limit, a limit below the floor).
func goMemoryLimit(getenv func(string) string, readFile func(string) ([]byte, error)) (int64, string) {
	if getenv("GOMEMLIMIT") != "" {
		return 0, ""
	}
	for _, f := range cgroupMemoryFiles {
		b, err := readFile(f)
		if err != nil {
			continue
		}
		v := strings.TrimSpace(string(b))
		n, err := strconv.ParseInt(v, 10, 64)
		if v == "max" || err != nil || n <= 0 || n >= 1<<62 { // v1 writes a huge number for «none»
			return 0, ""
		}
		limit := int64(float64(n) * memLimitShare)
		if limit < memLimitFloor {
			return 0, ""
		}
		return limit, f
	}
	return 0, ""
}
