//go:build livetest

package livetest

import (
	"net/url"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// The faults of the monitoring (stage 3): NoVideo keeps the clock without picture data,
// VideoShare thins the picture without continuity errors, StripAudio takes the sound out of a
// valid PMT of the next version.
func TestFaultMonitoring(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {Bitrate: 2_000_000}})
	run := func(f Fault) ([]byte, tsScan) {
		t.Helper()
		if err := s.SetFault("a", f); err != nil {
			t.Fatal(err)
		}
		_, b, err := stream(t, s.URL("/ts/a"), 600*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		return b, scanTS(b)
	}
	payload := func(b []byte, pid uint16) int {
		n := 0
		for i := 0; i+PacketSize <= len(b); i += PacketSize {
			if p := b[i : i+PacketSize]; packetPID(p) == pid && p[3]&0x10 != 0 {
				n++
			}
		}
		return n
	}
	hb, healthy := run(Fault{})
	if healthy.ccErrors != 0 || payload(hb, SynthVideoPID) == 0 {
		t.Fatalf("healthy: %+v", healthy)
	}

	nb, nv := run(Fault{NoVideo: true})
	if n := payload(nb, SynthVideoPID); n != 0 || nv.ccErrors != 0 || len(nv.pcrs) < 5 || nv.byPID[SynthAudioPID] == 0 {
		t.Fatalf("no video: %d picture packets with payload, %d continuity errors, %d PCRs", n, nv.ccErrors, len(nv.pcrs))
	}
	for i := 1; i < len(nv.pcrs); i++ {
		if nv.pcrs[i] <= nv.pcrs[i-1] {
			t.Fatalf("the clock stands without picture: %v", nv.pcrs[i-1:i+1])
		}
	}

	vb, vs := run(Fault{VideoShare: 0.05})
	ratio := func(b []byte) float64 {
		return float64(payload(b, SynthVideoPID)) / float64(max(payload(b, SynthAudioPID), 1))
	}
	if vs.ccErrors != 0 || ratio(vb) > 0.2*ratio(hb) || payload(vb, SynthVideoPID) == 0 {
		t.Fatalf("video share: %d continuity errors, picture/sound %.2f against %.2f", vs.ccErrors, ratio(vb), ratio(hb))
	}

	sb, sa := run(Fault{StripAudio: true})
	if sa.byPID[SynthAudioPID] != 0 || sa.ccErrors != 0 || len(sa.types) != 1 || len(sa.types[0]) != 1 {
		t.Fatalf("strip audio: %d sound packets, %d continuity errors, PMTs %v", sa.byPID[SynthAudioPID], sa.ccErrors, sa.types)
	}
	an := mpegts.NewAnalyzer(0)
	var progs []mpegts.Program
	an.OnProgram = func(p mpegts.Program) { progs = append(progs, p) }
	for i := 0; i+PacketSize <= len(sb); i += PacketSize {
		_, _ = an.Feed(sb[i : i+PacketSize])
	}
	if an.TableErrors() != 0 || len(progs) == 0 || len(progs[0].Streams) != 1 || progs[0].Streams[0].Kind != mpegts.KindVideo {
		t.Fatalf("the stripped PMT: %d table errors, programs %+v", an.TableErrors(), progs)
	}

	// The control API takes the three.
	q := url.Values{"novideo": {"1"}, "stripaudio": {"1"}, "videoshare": {"0.25"}}
	f, err := parseFault(q)
	if err != nil || !f.NoVideo || !f.StripAudio || f.VideoShare != 0.25 {
		t.Fatalf("parse %+v %v", f, err)
	}
}
