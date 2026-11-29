//go:build livetest

package livetest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHLSMediaPlaylistAndSegments(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {Duration: 4 * time.Second, GOP: 2 * time.Second}})
	resp, b := get(t, s.URL("/hls/a/index.m3u8"))
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != mpegURL {
		t.Fatalf("status %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	pl := parsePlaylist(t, string(b))
	if pl.target != 2 || pl.seq < SeqStart || len(pl.uris) != 6 {
		t.Fatalf("playlist target %d seq %d segments %d:\n%s", pl.target, pl.seq, len(pl.uris), b)
	}
	for _, d := range pl.durations {
		if d != "2.000" {
			t.Errorf("segment duration %s, want 2.000", d)
		}
	}
	var lastPTS int64 = -1
	for _, u := range pl.uris[len(pl.uris)-2:] {
		_, seg := get(t, s.URL(u))
		sc := scanTS(seg)
		if sc.firstPIDs[0] != PIDPAT || sc.firstPIDs[1] != SynthPMTPID || !randomAccess(seg[2*PacketSize:3*PacketSize]) {
			t.Fatalf("segment %s starts with %v, want PAT, PMT, keyframe", u, sc.firstPIDs)
		}
		if sc.ccErrors != 0 {
			t.Errorf("segment %s: %d continuity errors", u, sc.ccErrors)
		}
		if sc.pcrs[0] <= lastPTS {
			t.Errorf("segment %s starts at PCR %d, not after %d", u, sc.pcrs[0], lastPTS)
		}
		lastPTS = sc.pcrs[len(sc.pcrs)-1]
	}
	// Not yet there, and long gone.
	for _, seq := range []int{pl.seq + 100, pl.seq - 100} {
		if r, _ := get(t, s.URL(fmt.Sprintf("/hls/a/%d.ts", seq))); r.StatusCode != http.StatusNotFound {
			t.Errorf("segment %d: %d, want 404", seq, r.StatusCode)
		}
	}
}

// Segment length 6 s on a 2 s GOP: three keyframes per segment.
func TestHLSSixSecondSegments(t *testing.T) {
	s, _ := Start(Options{})
	t.Cleanup(s.Close)
	l, _ := ParseLoop("a", Synthetic(SynthOptions{Duration: 12 * time.Second, GOP: 2 * time.Second}))
	if err := s.AddChannel(Channel{Name: "a", Loop: l, Segment: 6 * time.Second, Window: 3}); err != nil {
		t.Fatal(err)
	}
	_, b := get(t, s.URL("/hls/a/index.m3u8"))
	pl := parsePlaylist(t, string(b))
	if pl.target != 6 || len(pl.uris) != 3 || pl.durations[0] != "6.000" {
		t.Errorf("target %d, %d segments, durations %v:\n%s", pl.target, len(pl.uris), pl.durations, b)
	}
}

// The list advances with the clock; FreezePlaylist stops it (05 9.1 "Liste rückt nicht vor").
func TestHLSAdvancesAndFreezes(t *testing.T) {
	s := startSim(t, 20, map[string]SynthOptions{"a": {Duration: 2 * time.Second, GOP: time.Second}})
	seq := func() int { _, b := get(t, s.URL("/hls/a/index.m3u8")); return parsePlaylist(t, string(b)).seq }
	first := seq()
	eventually(t, "the playlist to advance", func() bool { return seq() > first })
	if err := s.SetFault("a", Fault{FreezePlaylist: true}); err != nil {
		t.Fatal(err)
	}
	frozen := seq()
	time.Sleep(200 * time.Millisecond) // 4 s of simulator time
	if got := seq(); got != frozen {
		t.Errorf("frozen playlist moved from %d to %d", frozen, got)
	}
	_ = s.SetFault("a", Fault{})
	eventually(t, "the healed playlist to advance", func() bool { return seq() > frozen })
}

func TestHLSMasterPlaylist(t *testing.T) {
	s, _ := Start(Options{})
	t.Cleanup(s.Close)
	for _, n := range []string{"hd", "sd"} {
		l, _ := ParseLoop(n, Synthetic(SynthOptions{}))
		c := Channel{Name: n, Loop: l}
		if n == "hd" {
			c.Variants = []string{"sd"}
		}
		if err := s.AddChannel(c); err != nil {
			t.Fatal(err)
		}
	}
	_, b := get(t, s.URL("/hls/hd/master.m3u8"))
	text := string(b)
	if strings.Count(text, "#EXT-X-STREAM-INF:BANDWIDTH=") != 2 || !strings.Contains(text, "/hls/hd/index.m3u8") || !strings.Contains(text, "/hls/sd/index.m3u8") {
		t.Errorf("master:\n%s", text)
	}
}

func TestHostilePlaylists(t *testing.T) {
	s := startSim(t, 1, map[string]SynthOptions{"a": {}})
	for _, name := range HostileCases {
		t.Run(name, func(t *testing.T) {
			resp, b := get(t, s.URL("/hls/hostile/"+name+".m3u8"))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			text := string(b)
			want := map[string]string{
				"forbidden-segment": "http://10.0.0.1:1/", "forbidden-variant": "http://192.168.1.1/",
				"forbidden-key": "169.254.169.254", "redirect-segment": "/redirect/private/rfc1918",
				"bad-scheme": "file:///etc/passwd", "target-zero": "TARGETDURATION:0", "target-huge": "TARGETDURATION:3600",
				"loop": "/hls/hostile/loop.m3u8", "deep": "deep-4", "html": "<!DOCTYPE html>",
				"drm-sample-aes": "METHOD=SAMPLE-AES", "drm-fairplay": "com.apple.streamingkeydelivery",
				"drm-widevine": "edef8ba9-79d6-4ace-a3c8-27dcd51d21ed", "drm-session-key": "EXT-X-SESSION-KEY",
				"seq-jump": "MEDIA-SEQUENCE:100",
			}[name]
			if !strings.Contains(text, want) {
				t.Errorf("does not contain %q:\n%.300s", want, text)
			}
			switch name {
			case "many-variants":
				if n := strings.Count(text, "EXT-X-STREAM-INF"); n != 40 {
					t.Errorf("%d variants, want 40", n)
				}
			case "oversize":
				if len(b) <= 1<<20 {
					t.Errorf("%d bytes, want more than 1 MiB", len(b))
				}
			case "empty":
				if len(b) != 0 {
					t.Errorf("%d bytes, want none", len(b))
				}
			}
		})
	}
	// seq-jump moves by 20 per reload; deep is five master levels above a media playlist.
	_, b := get(t, s.URL("/hls/hostile/seq-jump.m3u8"))
	if !strings.Contains(string(b), "MEDIA-SEQUENCE:120") {
		t.Errorf("second reload of seq-jump:\n%s", b)
	}
	next, hops := "/hls/hostile/deep.m3u8", 0
	for strings.HasPrefix(next, "/hls/hostile/") {
		_, b := get(t, s.URL(next))
		next = strings.TrimSpace(string(b[strings.LastIndexByte(strings.TrimSpace(string(b)), '\n')+1:]))
		hops++
	}
	if hops != 5 || next != "/hls/a/index.m3u8" {
		t.Errorf("deep chain: %d levels to %q", hops, next)
	}
}
