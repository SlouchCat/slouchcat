package spool

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// The segmenter and the playlists of a live output (concept 28, streaming 3.6, 3.7 and 4.4; the
// unit part of AK-L-068: segments start at keyframes with PAT and PMT, the ring's packets stay
// byte for byte; AK-L-072: the track choice by dropping PIDs).

var t0 = time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)

type rig struct {
	t   *testing.T
	h   *hub.Hub
	g   *mpegtstest.Generator
	now time.Time
	s   *Segmenter
}

func newRig(t *testing.T, cfg mpegtstest.Config, bytes int64, o Options) *rig {
	t.Helper()
	h, err := hub.New(hub.Config{Bytes: bytes, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	return &rig{t: t, h: h, g: mpegtstest.New(cfg), now: t0, s: New(h, o)}
}

func (r *rig) write(d time.Duration) {
	r.t.Helper()
	fps := r.g.Config().FPS
	for range int(d * time.Duration(fps) / time.Second) {
		if err := r.h.Write(r.g.Frame(), r.now); err != nil {
			r.t.Fatal(err)
		}
		r.now = r.now.Add(time.Second / time.Duration(fps))
	}
}

// start runs the segmenter on a reader that begins at the last complete GOP.
func (r *rig) start() {
	r.t.Helper()
	rd, err := r.h.NewReader(hub.ReaderOptions{})
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(func() {
		cancel()
		<-r.s.Finished()
		rd.Close()
	})
	go func() { _ = r.s.Run(ctx, rd) }()
}

func (r *rig) waitSegments(n int) []Segment {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if segs := r.s.Segments(); len(segs) >= n {
			return segs
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("fewer than %d segments: %d", n, len(r.s.Segments()))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func pids(ts []byte) []uint16 {
	var out []uint16
	for i := 0; i+mpegts.PacketSize <= len(ts); i += mpegts.PacketSize {
		out = append(out, mpegts.PID(ts[i:]))
	}
	return out
}

func TestSegmentsStartAtKeyframesWithTables(t *testing.T) {
	r := newRig(t, mpegtstest.Config{GOP: time.Second, Audio: 2}, 8<<20, Options{})
	r.write(3 * time.Second)
	r.start()
	r.write(14 * time.Second)
	segs := r.waitSegments(5)
	for i, seg := range segs {
		if seg.Duration < MinDuration || seg.Duration > MinDuration+time.Second/10 {
			t.Errorf("segment %d lasts %v; want 2 s (two GOPs of 1 s)", i, seg.Duration)
		}
		if i > 0 && (seg.Seq != segs[i-1].Seq+1 || seg.Start != segs[i-1].End) {
			t.Errorf("segment %d: seq %d start %d after seq %d end %d", i, seg.Seq, seg.Start, segs[i-1].Seq, segs[i-1].End)
		}
		if seg.Gen != 0 || seg.Discontinuity {
			t.Errorf("segment %d: gen %d disc %v", i, seg.Gen, seg.Discontinuity)
		}
		data, err := r.s.Read(seg, nil)
		if err != nil {
			t.Fatal(err)
		}
		p := pids(data)
		if len(p) < 3 || p[0] != mpegts.PATPID || p[1] != 0x1000 {
			t.Fatalf("segment %d does not begin with PAT and PMT: %x", i, p[:min(len(p), 4)])
		}
		// Byte for byte the ring (T-12, AK-L-068): the data after the tables is the ring's range.
		ring := make([]byte, seg.End-seg.Start)
		for pos := seg.Start; pos < seg.End; {
			n, err := r.h.ReadAt(pos, ring[pos-seg.Start:])
			if err != nil {
				t.Fatal(err)
			}
			pos += int64(n)
		}
		if !bytes.Equal(data[len(seg.Tables):], ring) {
			t.Errorf("segment %d differs from the ring", i)
		}
		h, err := mpegts.ParseHeader(data[len(seg.Tables):])
		if err != nil || h.PID != 0x100 || !h.RandomAccess {
			t.Errorf("segment %d does not start with the keyframe: pid %#x rai %v", i, h.PID, h.RandomAccess)
		}
		an := mpegts.NewAnalyzer(0)
		for j := 0; j+mpegts.PacketSize <= len(data); j += mpegts.PacketSize {
			if _, err := an.Feed(data[j : j+mpegts.PacketSize]); err != nil {
				t.Fatal(err)
			}
		}
		if n := an.CCErrors(); len(n) != 0 {
			t.Errorf("segment %d: continuity errors %v (the inserted tables must fit)", i, n)
		}
	}
	if got, ok := r.s.Lookup(segs[2].Gen, segs[2].Seq); !ok || got.Start != segs[2].Start {
		t.Errorf("lookup = %+v, %v", got, ok)
	}
	if _, ok := r.s.Lookup(1, segs[2].Seq); ok {
		t.Error("lookup with another generation found a segment")
	}
}

// A GOP of 1 s at about 10 Mbit/s spans several read blocks: the segmenter follows the tables
// and counters of every packet in between, so the tables it puts before a later segment fit the
// packets after them.
func TestSegmentsOfLongGOPsKeepTheCounters(t *testing.T) {
	r := newRig(t, mpegtstest.Config{GOP: time.Second, KeyBytes: 150000, FrameBytes: 45000}, 48<<20, Options{})
	r.write(3 * time.Second)
	r.start()
	r.write(12 * time.Second)
	segs := r.waitSegments(4)
	for i, seg := range segs {
		if seg.End-seg.Start <= hub.BlockSize {
			t.Fatalf("segment %d holds %d bytes, want more than one read block", i, seg.End-seg.Start)
		}
		data, err := r.s.Read(seg, nil)
		if err != nil {
			t.Fatal(err)
		}
		an := mpegts.NewAnalyzer(0)
		for j := 0; j+mpegts.PacketSize <= len(data); j += mpegts.PacketSize {
			if _, err := an.Feed(data[j : j+mpegts.PacketSize]); err != nil {
				t.Fatal(err)
			}
		}
		if n := an.CCErrors(); len(n) != 0 {
			t.Errorf("segment %d: continuity errors %v (the inserted tables must fit)", i, n)
		}
	}
}

func TestDropRemovesTracks(t *testing.T) {
	r := newRig(t, mpegtstest.Config{GOP: time.Second, Audio: 3}, 8<<20, Options{})
	r.write(2 * time.Second)
	r.start()
	r.write(6 * time.Second)
	seg := r.waitSegments(2)[1]
	data, err := r.s.Read(seg, []uint16{0x101, 0x103})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[uint16]bool{}
	for _, p := range pids(data) {
		seen[p] = true
	}
	if seen[0x101] || seen[0x103] || !seen[0x102] || !seen[0x100] {
		t.Fatalf("PIDs after the drop: %v", seen)
	}
	an := mpegts.NewAnalyzer(0)
	for j := 0; j+mpegts.PacketSize <= len(data); j += mpegts.PacketSize {
		_, _ = an.Feed(data[j : j+mpegts.PacketSize])
	}
	prog, ok := an.Program()
	if !ok || len(prog.Streams) != 2 || prog.Streams[1].PID != 0x102 {
		t.Fatalf("PMT after the drop: %+v %v", prog, ok)
	}
}

func TestDiscontinuityStartsANewSegment(t *testing.T) {
	r := newRig(t, mpegtstest.Config{GOP: time.Second}, 8<<20, Options{})
	r.write(2 * time.Second)
	r.start()
	r.write(5 * time.Second)
	r.g.Jump(90000 * 60) // a minute forward: a discontinuity of the clock
	r.write(7 * time.Second)
	segs := r.waitSegments(5)
	disc := 0
	for i, seg := range segs {
		if seg.Discontinuity {
			disc++
			if i == 0 || seg.DiscSeq != segs[i-1].DiscSeq+1 {
				t.Errorf("segment %d: disc seq %d", i, seg.DiscSeq)
			}
		}
	}
	if disc != 1 {
		t.Fatalf("discontinuities = %d; want 1", disc)
	}
	list := string(Media(MediaList{Segments: segs, Target: r.s.Target(), Start: 0, URI: func(s Segment) string { return "seg" }}))
	if strings.Count(list, "#EXT-X-DISCONTINUITY\n") != 1 {
		t.Errorf("playlist:\n%s", list)
	}
}

func TestGoneWhenTheRingMovedOn(t *testing.T) {
	r := newRig(t, mpegtstest.Config{GOP: time.Second, KeyBytes: 40000, FrameBytes: 20000}, hub.MinBytes, Options{})
	r.write(2 * time.Second)
	r.start()
	r.write(4 * time.Second)
	first := r.waitSegments(1)[0]
	r.write(20 * time.Second)
	if _, err := r.s.Read(first, nil); !errors.Is(err, ErrGone) {
		t.Fatalf("read of an overwritten segment: %v", err)
	}
}

func TestLongerSegmentStartsAGeneration(t *testing.T) {
	s := New(nil, Options{Target: 2 * time.Second})
	s.complete(&openSeg{start: 0, at: t0}, 188, 2*time.Second)
	s.complete(&openSeg{start: 188, at: t0}, 376, 2*time.Second)
	s.complete(&openSeg{start: 376, at: t0}, 564, 5*time.Second)
	segs := s.Segments()
	if segs[1].Gen != 0 || segs[2].Gen != 1 || !segs[2].Discontinuity || s.Target() != 5 {
		t.Fatalf("segments %+v target %d", segs, s.Target())
	}
	// The first segment of a segmenter only raises the target.
	f := New(nil, Options{})
	f.complete(&openSeg{start: 0, at: t0}, 188, 4*time.Second)
	if seg := f.Segments()[0]; seg.Gen != 0 || seg.Discontinuity || f.Target() != 4 {
		t.Fatalf("first long segment: %+v target %d", seg, f.Target())
	}
	seq, gen, dsn := s.Next()
	if seq != 3 || gen != 2 || dsn != 1 {
		t.Errorf("next = %d %d %d", seq, gen, dsn)
	}
}

func TestMediaPlaylist(t *testing.T) {
	segs := []Segment{
		{Seq: 7, Gen: 0, DiscSeq: 1, Duration: 2 * time.Second, At: t0, Discontinuity: true},
		{Seq: 8, Gen: 0, DiscSeq: 1, Duration: 2040 * time.Millisecond, At: t0.Add(2 * time.Second)},
		{Seq: 9, Gen: 1, DiscSeq: 2, Duration: 2 * time.Second, At: t0.Add(4 * time.Second), Discontinuity: true},
	}
	got := string(Media(MediaList{Segments: segs, Target: 2, Start: 0, URI: func(s Segment) string {
		return "seg/" + string(rune('0'+s.Gen)) + "?lt=x"
	}}))
	want := "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:7\n#EXT-X-DISCONTINUITY-SEQUENCE:1\n" +
		"#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-START:TIME-OFFSET=0.000,PRECISE=YES\n" +
		"#EXT-X-PROGRAM-DATE-TIME:2026-11-29T20:00:00.000Z\n#EXTINF:2.000000,\nseg/0?lt=x\n" +
		"#EXT-X-PROGRAM-DATE-TIME:2026-11-29T20:00:02.000Z\n#EXTINF:2.040000,\nseg/0?lt=x\n" +
		"#EXT-X-DISCONTINUITY\n#EXT-X-PROGRAM-DATE-TIME:2026-11-29T20:00:04.000Z\n#EXTINF:2.000000,\nseg/1?lt=x\n"
	if got != want {
		t.Errorf("playlist:\n%s\nwant:\n%s", got, want)
	}
	empty := string(Media(MediaList{NextSeq: 3, DiscSeq: 2, Target: 4, Start: 0}))
	if !strings.Contains(empty, "#EXT-X-MEDIA-SEQUENCE:3\n#EXT-X-DISCONTINUITY-SEQUENCE:2\n") || strings.Contains(empty, "EXTINF") ||
		strings.Contains(empty, "EXT-X-START") {
		t.Errorf("empty playlist:\n%s", empty)
	}
	if w := Window(segs, 2, nil); len(w) != 2 || w[0].Seq != 8 {
		t.Errorf("window = %+v", w)
	}
	m := string(Master(Variant{Bandwidth: 8_000_000, Codecs: Codecs("h264", "aac"), Width: 1920, Height: 1080, FrameRate: 25, URI: "media.m3u8?lt=x"}))
	if m != "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-STREAM-INF:BANDWIDTH=8000000,CODECS=\"avc1.640028,mp4a.40.2\",RESOLUTION=1920x1080,FRAME-RATE=25.000\nmedia.m3u8?lt=x\n" {
		t.Errorf("master:\n%s", m)
	}
	if Codecs("h264", "aac_latm") != "" {
		t.Error("an unknown sound codec names codecs")
	}
}
