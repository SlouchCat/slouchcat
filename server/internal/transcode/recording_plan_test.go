package transcode

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// recordingProbe is the probe of a recording with H.264 and AAC.
func recordingProbe() Probe {
	return Probe{Format: Format{Name: "mpegts"}, Streams: []Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p"},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2},
	}}
}

// segs are segments of 4 s from byte 0 on, 1000 bytes each, with a seam before those named.
func segs(from, n int, seams ...int) []RecordingSegment {
	var out []RecordingSegment
	for i := from; i < from+n; i++ {
		out = append(out, RecordingSegment{Offset: int64(i) * 1000, End: int64(i+1) * 1000, At: time.Duration(i) * 4 * time.Second,
			Duration: 4 * time.Second, Seam: slices.Contains(seams, i)})
	}
	return out
}

// TestNewRecordingPlan: the plan of a recording takes the boundaries and bytes of the index's
// segments, opens a section at every seam, and resolves the target as NewPlan does.
func TestNewRecordingPlan(t *testing.T) {
	p, err := NewRecordingPlan(recordingProbe(), Target{Mode: ModeTranscode, AudioStream: -1, MaxBitrate: 3_000_000}, segs(0, 4, 2))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Segments) != 4 || p.Segments[3].Start != 12*time.Second || p.Duration != 16*time.Second {
		t.Fatalf("segments %v, duration %v", p.Segments, p.Duration)
	}
	if got := []int{p.Pieces[0].Section, p.Pieces[1].Section, p.Pieces[2].Section, p.Pieces[3].Section}; !slices.Equal(got, []int{0, 0, 1, 1}) {
		t.Errorf("sections %v", got)
	}
	if p.Pieces[2].Offset != 2000 || p.Pieces[2].End != 3000 {
		t.Errorf("bytes of segment 2: %+v", p.Pieces[2])
	}
	if p.Target.Quality != "720p" || p.VideoBitrate != 3_000_000 || p.Height != 720 || p.Cost != costHDSmallOut {
		t.Errorf("target %+v, bitrate %d, height %d, cost %v", p.Target, p.VideoBitrate, p.Height, p.Cost)
	}
	if p.Target.SubtitleBurnIn != -1 {
		t.Errorf("burn-in %d", p.Target.SubtitleBurnIn)
	}
	// AC-3 copied would need the split layout: it is encoded as AAC.
	pr := recordingProbe()
	pr.Streams[1].Codec = "ac3"
	p, err = NewRecordingPlan(pr, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: -1}, segs(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if p.Target.AudioCopy || p.Target.AudioCodec != "" || delayedInit(pr, p.Target) {
		t.Errorf("AC-3 target %+v", p.Target)
	}
	// AAC copied out of a transport stream would leave the head without its AudioSpecificConfig: it
	// is encoded, with the channels of the track and the rate of the encoder.
	pr = recordingProbe()
	pr.Streams[1].Channels = 6
	p, err = NewRecordingPlan(pr, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioRate: 96_000, AudioStream: -1}, segs(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if tg := p.Target; tg.AudioCopy || !tg.VideoCopy || tg.AudioCodec != "" || tg.AudioChannels != 6 || OutputAudioBitrate(pr, tg) != 384_000 {
		t.Errorf("AAC target %+v", tg)
	}
	for _, bad := range [][]RecordingSegment{
		nil,
		{{Offset: 0, End: 0, Duration: time.Second}},
		{{Offset: 0, End: 10, Duration: 0}},
		{{Offset: 0, End: 10, Duration: time.Second}, {Offset: 11, End: 20, At: time.Second, Duration: time.Second}},
		{{Offset: 0, End: 10, Duration: time.Second}, {Offset: 10, End: 20, At: 2 * time.Second, Duration: time.Second}},
	} {
		if _, err := NewRecordingPlan(recordingProbe(), Target{Mode: ModeRemux, VideoCopy: true, AudioStream: -1}, bad); err == nil {
			t.Errorf("plan of %v accepted", bad)
		}
	}
}

// TestRecordingPlanGrows: a growing plan appends, the known segments never change, a gap in the
// bytes or the time is refused without changing anything, and nothing follows the end.
func TestRecordingPlanGrows(t *testing.T) {
	p, err := NewRecordingPlan(recordingProbe(), Target{Mode: ModeRemux, VideoCopy: true, AudioStream: -1}, segs(0, 2))
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{rec: &recordingInput{}, plan: p, done: make([]bool, 2), changed: make(chan struct{})}
	before := slices.Clone(s.Plan().Segments)
	if err := s.Extend(segs(2, 2, 3), false); err != nil {
		t.Fatal(err)
	}
	got := s.Plan()
	if !slices.Equal(got.Segments[:2], before) || len(got.Segments) != 4 || len(s.done) != 4 || got.Pieces[3].Section != 1 {
		t.Fatalf("grown plan %v %v, done %d", got.Segments, got.Pieces, len(s.done))
	}
	if err := s.Extend(segs(5, 1), false); err == nil {
		t.Error("a gap was appended")
	}
	if n := len(s.Plan().Segments); n != 4 {
		t.Errorf("%d segments after a refused append", n)
	}
	if err := s.Extend(nil, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Extend(segs(4, 1), false); err == nil {
		t.Error("a segment followed the end")
	}
	if s.Sections() != 2 {
		t.Errorf("%d sections", s.Sections())
	}
	file := &Session{plan: p}
	if err := file.Extend(segs(2, 1), false); err == nil {
		t.Error("the plan of a file grew")
	}
}

// TestRecordingPlaylist: type EVENT from the start, the fixed target duration, a discontinuity and
// the init of the section at every seam, the end only after the recording ended.
func TestRecordingPlaylist(t *testing.T) {
	p, err := NewRecordingPlan(recordingProbe(), Target{Mode: ModeRemux, VideoCopy: true, AudioStream: -1}, segs(0, 3, 2))
	if err != nil {
		t.Fatal(err)
	}
	initURL := func(k int) string { return "init/" + string(rune('0'+k)) }
	segURL := func(i int) string { return "seg/" + string(rune('0'+i)) }
	got := string(recordingPlaylist(p, false, initURL, segURL))
	want := "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:10\n#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-START:TIME-OFFSET=0\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"init/0\"\n" +
		"#EXTINF:4.000,\nseg/0\n#EXTINF:4.000,\nseg/1\n#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"init/1\"\n#EXTINF:4.000,\nseg/2\n"
	if got != want {
		t.Errorf("playlist\n%s\nwant\n%s", got, want)
	}
	if ended := string(recordingPlaylist(p, true, initURL, segURL)); !strings.HasSuffix(ended, "seg/2\n#EXT-X-ENDLIST\n") {
		t.Errorf("ended playlist\n%s", ended)
	}
}

// TestRecordingPlanFollowsTheTime (W-3): the cutter of package recording lifts a piece without
// length to a millisecond; the next piece then begins a millisecond before it ended (two seams at
// the same time, the first entry with a seam as old as itself). The plan takes every piece: the
// segment begins where the one before ended and keeps at least a millisecond.
func TestRecordingPlanFollowsTheTime(t *testing.T) {
	ms := time.Millisecond
	pieces := []RecordingSegment{
		{Offset: 0, End: 10, At: 0, Duration: ms, Seam: true},
		{Offset: 10, End: 20, At: 0, Duration: ms, Seam: true},
		{Offset: 20, End: 30, At: 0, Duration: 4 * time.Second, Seam: true},
		{Offset: 30, End: 40, At: 4 * time.Second, Duration: 4 * time.Second},
	}
	p, err := NewRecordingPlan(recordingProbe(), remuxTarget, pieces)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Segments) != len(pieces) {
		t.Fatalf("%d segments for %d pieces", len(p.Segments), len(pieces))
	}
	want := []Segment{{Start: 0, Duration: ms}, {Start: ms, Duration: ms}, {Start: 2 * ms, Duration: 4*time.Second - 2*ms}, {Start: 4 * time.Second, Duration: 4 * time.Second}}
	if !slices.Equal(p.Segments, want) {
		t.Errorf("segments %v, want %v", p.Segments, want)
	}
	// Growing the same way.
	s := &Session{rec: &recordingInput{}, plan: p, done: make([]bool, len(p.Segments)), changed: make(chan struct{})}
	if err := s.Extend([]RecordingSegment{{Offset: 40, End: 50, At: 8 * time.Second, Duration: ms, Seam: true},
		{Offset: 50, End: 60, At: 8 * time.Second, Duration: time.Second}}, true); err != nil {
		t.Fatal(err)
	}
	if got := s.Plan(); len(got.Segments) != 6 || got.Segments[5].Start != 8*time.Second+ms || got.Duration != 9*time.Second {
		t.Errorf("grown segments %v, duration %v", got.Segments, got.Duration)
	}
}
