//go:build livetest && livemedia

package livetest

// These tests read the streams that `task testdata:live` generates (not checked in, CI does not
// make them). They build only with the tag livemedia as well: `task server:test:livemedia`
// generates the streams and runs them, so no test skips for a missing file (AK-L-309).

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The streams of `task testdata:live` index as testdata/live/expected.txt describes them: loop
// length and keyframe interval.
func TestGeneratedStreams(t *testing.T) {
	expected, err := os.ReadFile("../../../../testdata/live/expected.txt")
	if err != nil {
		t.Fatal(err)
	}
	dir := "../../../../testdata/media/live"
	if _, err := os.Stat(filepath.Join(dir, "q-b.ts")); err != nil {
		t.Fatalf("generated live streams missing (run `task server:test:livemedia`): %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(expected)), "\n") {
		fields := strings.Split(line, "|")
		name := strings.TrimSuffix(fields[0], ".ts")
		t.Run(name, func(t *testing.T) {
			var gops []float64
			var secs float64
			for _, f := range fields[1:] {
				k, v, _ := strings.Cut(f, "=")
				switch k {
				case "gop":
					for _, g := range strings.Split(v, "/") {
						n, _ := strconv.ParseFloat(g, 64)
						gops = append(gops, n)
					}
				case "seconds":
					secs, _ = strconv.ParseFloat(v, 64)
				}
			}
			b, err := os.ReadFile(filepath.Join(dir, name+".ts"))
			if err != nil {
				t.Fatalf("%s.ts missing (run `task server:test:livemedia`): %v", name, err)
			}
			l, err := ParseLoop(name, b)
			if err != nil {
				t.Fatal(err)
			}
			if d := l.Duration().Seconds(); math.Abs(d-secs) > 0.1 {
				t.Errorf("loop %.3f s, want %.0f s", d, secs)
			}
			kf := l.Keyframes()
			for i := 1; i < len(kf); i++ {
				d := (kf[i] - kf[i-1]).Seconds()
				ok := false
				for _, g := range gops {
					ok = ok || math.Abs(d-g) < 0.1
				}
				if !ok {
					t.Errorf("keyframe interval %.3f s, want %v", d, gops)
					break
				}
			}
		})
	}
}

// Q-B through the simulator: a burst from the keyframe and an HLS segment that start with PAT,
// PMT and a keyframe, and a PCR that runs on.
func TestGeneratedStreamPlays(t *testing.T) {
	b, err := os.ReadFile("../../../../testdata/media/live/q-b.ts")
	if err != nil {
		t.Fatalf("generated live streams missing (run `task server:test:livemedia`): %v", err)
	}
	l, err := ParseLoop("q-b", b)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(Options{Speed: 10})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.AddChannel(Channel{Name: "q-b", Loop: l, Burst: true}); err != nil {
		t.Fatal(err)
	}
	_, data, err := stream(t, s.URL("/ts/q-b"), 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	sc := scanTS(data)
	if sc.badSync != 0 || sc.ccErrors != 0 || !randomAccess(data[2*PacketSize:3*PacketSize]) {
		t.Errorf("stream: bad sync %d, cc errors %d, first PIDs %v", sc.badSync, sc.ccErrors, sc.firstPIDs)
	}
	for i := 1; i < len(sc.pcrs); i++ {
		if sc.pcrs[i] < sc.pcrs[i-1] {
			t.Fatalf("PCR went back at %d", i)
		}
	}
	_, pl := get(t, s.URL("/hls/q-b/index.m3u8"))
	p := parsePlaylist(t, string(pl))
	_, seg := get(t, s.URL(p.uris[len(p.uris)-1]))
	if !randomAccess(seg[2*PacketSize:3*PacketSize]) || p.target != 2 {
		t.Errorf("segment does not start with a keyframe, target %d", p.target)
	}
}
