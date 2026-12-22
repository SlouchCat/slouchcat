package transcode

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// These tests run the real ffmpeg (skipped when it is missing, as the other ffmpeg tests of the
// package) on short transport streams the test generates: a recording is built from them as the
// writer of package recording builds it, with the PAT and PMT before every entry point, and the
// segments are cut from the entry points as package recording cuts them (about 4 s, a boundary at
// every seam). They check the assumptions of concept 32 section 19.3 that a test can settle.

// recEntry is an entry point of a test recording: where its tables begin, its recording time and
// whether a seam lies before it.
type recEntry struct {
	off  int64
	at   time.Duration
	seam bool
}

// testRecording is a recording built in memory.
type testRecording struct {
	data    []byte
	entries []recEntry
	probe   Probe
}

// genTS generates a transport stream with ffmpeg; args are everything between the inputs and the
// output (codecs, lengths, offsets).
func genTS(t *testing.T, r Runner, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.ts")
	runFFmpeg(t, r, append(args, "-f", "mpegts", path)...)
	return path
}

// avTS is a stream of secs seconds: H.264 at 25 fps with a keyframe every second and B-frames, AAC
// stereo; extra are more output options.
func avTS(t *testing.T, r Runner, secs int, extra ...string) string {
	t.Helper()
	args := []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", strconv.Itoa(secs), "-c:v", "libx264", "-preset", "ultrafast", "-bf", "2", "-g", "25", "-keyint_min", "25",
		"-sc_threshold", "0", "-c:a", "aac", "-b:a", "96k"}
	return genTS(t, r, append(args, extra...)...)
}

// appendTS appends the stream at path to the recording as the writer does: the PAT and PMT packets
// of the stream before every keyframe of the picture, a seam before the first one when the
// recording already has data. The recording time goes on across the seam without a gap.
func (rec *testRecording) appendTS(t *testing.T, r Runner, path string) {
	t.Helper()
	rec.appendStream(t, r, path, len(rec.data) > 0)
}

// appendStream is appendTS with the seam given: without one the stream joins the recording as if
// its time had jumped without the reception noticing, and the index's time goes on by the time
// between the keyframes (1 s).
func (rec *testRecording) appendStream(t *testing.T, r Runner, path string, seam bool) {
	t.Helper()
	data := readFile(t, path)
	var tables []byte
	pmt := -1
	for off := 0; off+188 <= len(data); off += 188 {
		pkt := data[off : off+188]
		pid := int(pkt[1]&0x1f)<<8 | int(pkt[2])
		switch {
		case pid == 0 && len(tables) == 0:
			tables = append(tables, pkt...)
			pmt = int(pkt[15]&0x1f)<<8 | int(pkt[16]) // the first program of a one-section PAT
		case pid == pmt && len(tables) == 188:
			tables = append(tables, pkt...)
		}
	}
	if len(tables) != 376 {
		t.Fatalf("no PAT and PMT in %s", path)
	}
	out, err := exec.Command(r.FFprobePath, "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts,pos,flags",
		"-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	base := time.Duration(0)
	if n := len(rec.entries); n > 0 {
		base = rec.entries[n-1].at + time.Second // keyframes lie 1 s apart
	}
	var first int64
	seen := false
	var kf [][2]int64
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(line), ",")
		if len(f) < 3 || !strings.Contains(f[2], "K") {
			continue
		}
		pts, _ := strconv.ParseInt(f[0], 10, 64)
		pos, _ := strconv.ParseInt(f[1], 10, 64)
		kf = append(kf, [2]int64{pts, pos})
	}
	for i, k := range kf {
		end := int64(len(data) / 188 * 188)
		if i+1 < len(kf) {
			end = kf[i+1][1]
		}
		if !seen {
			first, seen = k[0], true
		}
		at := base + time.Duration(k[0]-first)*time.Second/90000
		rec.entries = append(rec.entries, recEntry{off: int64(len(rec.data)), at: at, seam: seam})
		seam = false
		rec.data = append(append(rec.data, tables...), data[k[1]:end]...)
	}
	if len(rec.probe.Streams) == 0 {
		p, err := r.ProbeRecording(context.Background(), t.TempDir(), rec.data[:min(len(rec.data), RecordingProbeBytes)])
		if err != nil {
			t.Fatal(err)
		}
		rec.probe = p
	}
}

// segments cuts the entries into segments of at least 4 s, with a boundary at every seam; the last
// one ends at the data's end and lasts one second past its last entry point. upTo (0: all) keeps
// only the segments that end at an entry point before that byte, as a running recording.
func (rec *testRecording) segments() []RecordingSegment {
	var out []RecordingSegment
	start := 0
	for i := 1; i <= len(rec.entries); i++ {
		if i < len(rec.entries) && !rec.entries[i].seam && rec.entries[i].at-rec.entries[start].at < 4*time.Second {
			continue
		}
		s := RecordingSegment{Offset: rec.entries[start].off, At: rec.entries[start].at, Seam: rec.entries[start].seam}
		if i < len(rec.entries) {
			s.End, s.Duration = rec.entries[i].off, rec.entries[i].at-s.At
		} else {
			s.End, s.Duration = int64(len(rec.data)), rec.entries[i-1].at+time.Second-s.At
		}
		out = append(out, s)
		start = i
	}
	return out
}

// feed hands the bytes of the recording and counts the open readers.
func (rec *testRecording) feed(open *int64) Feeder {
	return func(_ context.Context, off, n int64) (FeedReader, error) {
		if open != nil {
			*open++
		}
		return &countedReader{Reader: bytes.NewReader(rec.data[off : off+n]), open: open}, nil
	}
}

type countedReader struct {
	*bytes.Reader
	open *int64
}

func (c *countedReader) Close() error {
	if c.open != nil {
		*c.open--
	}
	return nil
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// startRec starts the form Wandlung of rec with target on m at segment start.
func startRec(t *testing.T, m *Manager, rec *testRecording, segs []RecordingSegment, target Target, ended bool, start int) *Session {
	t.Helper()
	p, err := NewRecordingPlan(rec.probe, target, segs)
	if err != nil {
		t.Fatal(err)
	}
	recSessions++
	s, err := m.StartRecording(context.Background(), "rec"+strconv.Itoa(recSessions), rec.probe, p, rec.feed(nil), ended, start, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// recSessions numbers the sessions of startRec.
var recSessions int

var remuxTarget = Target{Mode: ModeRemux, VideoCopy: true, AudioStream: -1}

// TestRecordingRunsMeetAtTheIndex is 19.3 rows 1 and 2 with the anchor: a run fed over the pipe
// from an entry point begins with a keyframe at the recording time of the index (+ the timeline
// offset), the sound within the overlap of a library remux, and two runs from different entry
// points give the same segment the same picture time and fit the same init segment.
func TestRecordingRunsMeetAtTheIndex(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 12))
	segs := rec.segments()
	if len(segs) != 3 {
		t.Fatalf("%d segments", len(segs))
	}
	m := newFFmpegManager(t, r, BackendSoftware)
	read := reader(t)
	ctx := context.Background()
	a := startRec(t, m, rec, segs, remuxTarget, true, 0)
	initA := read(a.OpenSectionInit(ctx, 0))
	tracks := parseInit(t, initA)
	segA := [][]byte{read(a.OpenSegment(ctx, 0)), read(a.OpenSegment(ctx, 1)), read(a.OpenSegment(ctx, 2))}
	b := startRec(t, m, rec, segs, remuxTarget, true, 1)
	segB := read(b.OpenSegment(ctx, 1))
	for i, seg := range segA {
		f := parseFragment(t, seg, tracks)
		want := (segs[i].At + timelineOffset).Seconds()
		if v := f[true]; !v.sync || v.pts < want-0.001 || v.pts > want+0.001 {
			t.Errorf("segment %d: picture %+v, want a keyframe at %.3f s", i, v, want)
		}
		if au := f[false]; au.pts > want+0.05 || au.pts < want-0.3 {
			t.Errorf("segment %d: sound at %.3f s, want near %.3f s", i, au.pts, want)
		}
	}
	fa, fb := parseFragment(t, segA[1], tracks), parseFragment(t, segB, tracks)
	if fa[true].pts != fb[true].pts {
		t.Errorf("segment 1: picture at %.4f s in run A, %.4f s in run B", fa[true].pts, fb[true].pts)
	}
	overlap := fa[false].pts - fb[false].pts
	t.Logf("segment 1: picture %.4f s; sound %.4f s (run from 0) and %.4f s (run from 1), overlap %.0f ms",
		fa[true].pts, fa[false].pts, fb[false].pts, overlap*1000)
	if overlap < 0 || overlap > 0.3 {
		t.Errorf("sound of run B begins %.0f ms before run A's, want 0..300 ms", overlap*1000)
	}
	if n := decodes(t, r, initA, segA[0], segB, segA[2]); n != 300 {
		t.Errorf("init of run A with segment 1 of run B decodes %d frames, want 300", n)
	}
}

// segmentsOf opens init and segments from..to-1 of section 0 or 1 of s.
func segmentsOf(t *testing.T, s *Session, section, from, to int) (init []byte, segs [][]byte) {
	t.Helper()
	read := reader(t)
	ctx := context.Background()
	for i := from; i < to; i++ {
		segs = append(segs, read(s.OpenSegment(ctx, i)))
	}
	return read(s.OpenSectionInit(ctx, section)), segs
}

// checkTimes asserts that every segment from..to-1 begins with a keyframe at the index's time.
func checkTimes(t *testing.T, name string, init []byte, segs [][]byte, plan []RecordingSegment, from int) {
	t.Helper()
	checkTimesWithin(t, name, init, segs, plan, from, 0.001)
}

// checkTimesWithin is checkTimes with a tolerance in seconds: an encode places its keyframes on
// the frames of its output (one frame at 50p: 20 ms).
func checkTimesWithin(t *testing.T, name string, init []byte, segs [][]byte, plan []RecordingSegment, from int, tol float64) {
	t.Helper()
	tracks := parseInit(t, init)
	for k, seg := range segs {
		i := from + k
		v := parseFragment(t, seg, tracks)[true]
		want := (plan[i].At + timelineOffset).Seconds()
		if !v.sync || v.pts < want-tol || v.pts > want+tol {
			t.Errorf("%s: segment %d: picture %+v, want a keyframe at %.3f s", name, i, v, want)
		}
	}
}

// TestRecordingSeam is 19.3 row 3 (in ffmpeg; the browser follows with package 6): a run ends at
// the seam, the section after it has its own init segment with the new picture size, and both
// sections decode with their own init.
func TestRecordingSeam(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 6))
	rec.appendTS(t, r, genTS(t, r, "-f", "lavfi", "-i", "testsrc2=size=480x270:rate=25", "-f", "lavfi", "-i", "sine=frequency=220:sample_rate=48000",
		"-t", "6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-sc_threshold", "0", "-c:a", "aac", "-output_ts_offset", "5000"))
	segs := rec.segments()
	sec1 := -1
	for i, s := range segs {
		if s.Seam {
			sec1 = i
		}
	}
	if sec1 <= 0 {
		t.Fatalf("no seam in %v", segs)
	}
	m := newFFmpegManager(t, r, BackendSoftware)
	s := startRec(t, m, rec, segs, remuxTarget, true, 0)
	init0, segs0 := segmentsOf(t, s, 0, 0, sec1)
	s.mu.Lock()
	stop := s.runs
	s.mu.Unlock()
	init1, segs1 := segmentsOf(t, s, 1, sec1, len(segs))
	s.mu.Lock()
	runs := s.runs
	s.mu.Unlock()
	if stop != 1 || runs != 2 {
		t.Errorf("runs: %d for section 0, %d in all; want 1 and 2 (a run ends at the seam)", stop, runs)
	}
	checkTimes(t, "section 0", init0, segs0, segs, 0)
	checkTimes(t, "section 1", init1, segs1, segs, sec1)
	if bytes.Equal(init0, init1) {
		t.Error("both sections have the same init segment")
	}
	if n := decodes(t, r, init0, segs0...); n != 150 {
		t.Errorf("section 0 decodes %d frames, want 150", n)
	}
	if n := decodes(t, r, init1, segs1...); n != 150 {
		t.Errorf("section 1 decodes %d frames, want 150", n)
	}
	pl := string(s.RecordingPlaylist(func(k int) string { return "init/" + strconv.Itoa(k) }, func(i int) string { return "seg/" + strconv.Itoa(i) }))
	if !strings.Contains(pl, "#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"init/1\"\n") {
		t.Errorf("playlist without the new head at the seam:\n%s", pl)
	}
}

// TestRecordingPTSWrap is 19.3 row 4 with the anchor: the 33-bit stream time overflows within a
// section. A run across the overflow, a run whose entry point lies shortly before it (in the last
// minute, where ffmpeg counts the time as negative) and one whose entry point lies after it all put
// their segments at the index's time, and the runs fit together. The form Original delivers the
// bytes as they are.
func TestRecordingPTSWrap(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	// 2^33 / 90 kHz = 95443.717 s: the stream time overflows 6.3 s in.
	rec.appendTS(t, r, avTS(t, r, 14, "-output_ts_offset", "95437.4"))
	segs := rec.segments()
	if len(segs) != 4 {
		t.Fatalf("%d segments", len(segs))
	}
	m := newFFmpegManager(t, r, BackendSoftware)
	read := reader(t)
	ctx := context.Background()
	across := startRec(t, m, rec, segs, remuxTarget, true, 0)
	init, all := segmentsOf(t, across, 0, 0, len(segs))
	checkTimes(t, "across the overflow", init, all, segs, 0)
	before := startRec(t, m, rec, segs, remuxTarget, true, 1) // entry 4 s in: 2.3 s before the overflow
	after := startRec(t, m, rec, segs, remuxTarget, true, 2)  // entry 8 s in: after it
	b, a := read(before.OpenSegment(ctx, 1)), read(after.OpenSegment(ctx, 2))
	checkTimes(t, "entry before the overflow", init, [][]byte{b}, segs, 1)
	checkTimes(t, "entry after the overflow", init, [][]byte{a}, segs, 2)
	if n := decodes(t, r, init, all[0], b, a, all[3]); n != 350 {
		t.Errorf("runs across the overflow decode %d frames, want 350", n)
	}
	// Transcoded the same.
	tc := startRec(t, m, rec, segs, Target{Mode: ModeTranscode, AudioStream: -1}, true, 1)
	tinit, tsegs := segmentsOf(t, tc, 0, 1, 4)
	checkTimesWithin(t, "transcode across the overflow", tinit, tsegs, segs, 1, 0.001)
}

// TestRecordingLateSound is 19.3 row 5: sound (AC-3) that begins 3 s after the picture does not
// stop the start over the pipe; the run encodes it to AAC from where it begins.
func TestRecordingLateSound(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, genTS(t, r, "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-itsoffset", "3", "-f", "lavfi",
		"-i", "sine=frequency=440:sample_rate=48000", "-t", "10", "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-preset", "ultrafast",
		"-g", "25", "-sc_threshold", "0", "-c:a", "ac3", "-shortest"))
	if a, ok := audioStream(rec.probe); !ok || a.Codec != "ac3" {
		t.Fatalf("probe of the late sound: %+v", rec.probe.Streams)
	}
	segs := rec.segments()
	m := newFFmpegManager(t, r, BackendSoftware)
	s := startRec(t, m, rec, segs, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: -1}, true, 0)
	init, all := segmentsOf(t, s, 0, 0, len(segs))
	checkTimes(t, "late sound", init, all, segs, 0)
	tracks := parseInit(t, init)
	if len(tracks) != 2 {
		t.Fatalf("init has %d tracks, want picture and sound", len(tracks))
	}
	if a, ok := parseFragment(t, all[1], tracks)[false]; !ok || a.pts > (segs[1].At+timelineOffset).Seconds()+0.05 {
		t.Errorf("segment 1: sound %+v", a)
	}
	if !s.Plan().Target.AudioCopy && audioStart(t, r, init, all[0]) < 12.9 {
		t.Errorf("the sound begins before it does in the stream")
	}
}

// TestRecordingAACHeadNamesTheSound: AAC of a transport stream (ADTS) carries no
// AudioSpecificConfig in its tables, and a head written without it is refused by the browser's MSE
// (CHUNK_DEMUXER_ERROR_APPEND_FAILED in Chromium). The head of every section names the sound, also
// when the decision was to copy it, and the sound keeps its channels (3 become 2: 2.1 has no channel
// configuration of its own).
func TestRecordingAACHeadNamesTheSound(t *testing.T) {
	r := hlsRunner(t)
	for channels, want := range map[int]int{1: 1, 2: 2, 3: 2, 6: 6} {
		t.Run(strconv.Itoa(channels)+" channels", func(t *testing.T) {
			rec := &testRecording{}
			rec.appendTS(t, r, avTS(t, r, 5, "-ac", strconv.Itoa(channels)))
			rec.appendTS(t, r, avTS(t, r, 5, "-ac", strconv.Itoa(channels), "-output_ts_offset", "5000"))
			segs := rec.segments()
			m := newFFmpegManager(t, r, BackendSoftware)
			s := startRec(t, m, rec, segs, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: -1}, true, 0)
			sec1 := slices.IndexFunc(segs, func(s RecordingSegment) bool { return s.Seam })
			if sec1 <= 0 {
				t.Fatalf("no seam in %v", segs)
			}
			for section, first := range []int{0, sec1} {
				init, all := segmentsOf(t, s, section, first, first+1)
				checkTimes(t, "section "+strconv.Itoa(section), init, all, segs, first)
				asc, err := audioSpecificConfig(soundOnly(t, init))
				if err != nil || len(asc) < 2 || asc[0]>>3 != 2 {
					t.Errorf("section %d: AudioSpecificConfig %x, %v; want AAC-LC", section, asc, err)
				}
				if ch := initChannels(t, r, init); ch != want {
					t.Errorf("section %d: %d channels, want %d", section, ch, want)
				}
			}
		})
	}
}

// soundOnly is a moov box with only the sound track of init, for audioSpecificConfig.
func soundOnly(t *testing.T, init []byte) []byte {
	t.Helper()
	for _, trak := range childList(t, children(t, init)["moov"], "trak") {
		if string(children(t, children(t, trak)["mdia"])["hdlr"][8:12]) == "soun" {
			return testBox("moov", testBox("trak", trak))
		}
	}
	t.Fatal("init has no sound track")
	return nil
}

// testBox is an MP4 box of the type name around payload.
func testBox(name string, payload []byte) []byte {
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(payload)+8)), name...), payload...)
}

// audioStart is the time of the first sound sample of init and seg.
func audioStart(t *testing.T, r Runner, init, seg []byte) float64 {
	t.Helper()
	start, _ := audioSpan(t, r, init, seg)
	return start
}

// TestRecordingPIDAfterTableChange is 19.3 row 6: the sound is chosen by its PID. After a seam whose
// tables list the sound tracks in the other order, the run still maps the chosen PID; a PID the
// tables no longer name falls back to the first sound.
func TestRecordingPIDAfterTableChange(t *testing.T) {
	r := hlsRunner(t)
	// A stereo track on PID 257 and a mono track on PID 258; monoFirst lists the mono track first in
	// the PMT, so its stream index changes, its PID does not.
	two := func(monoFirst bool, offset string) string {
		stereo, mono := []string{"-map", "1:a"}, []string{"-map", "2:a"}
		order, ac, ids := append(stereo, mono...), []string{"-ac:a:0", "2", "-ac:a:1", "1"}, []string{"-streamid", "1:257", "-streamid", "2:258"}
		if monoFirst {
			order, ac, ids = append(mono, stereo...), []string{"-ac:a:0", "1", "-ac:a:1", "2"}, []string{"-streamid", "1:258", "-streamid", "2:257"}
		}
		args := []string{"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
			"-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000", "-t", "5", "-map", "0:v"}
		args = append(append(append(args, order...), ac...), "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-sc_threshold", "0",
			"-c:a", "aac", "-streamid", "0:256")
		return genTS(t, r, append(append(args, ids...), "-output_ts_offset", offset)...)
	}
	rec := &testRecording{}
	rec.appendTS(t, r, two(false, "0"))
	rec.appendTS(t, r, two(true, "100"))
	mono := -1
	for _, s := range rec.probe.Streams {
		if s.Type == "audio" && s.PID == 258 {
			mono = s.Index
		}
	}
	if mono != 2 {
		t.Fatalf("PID 258 is not stream 2 in the probe: %+v", rec.probe.Streams)
	}
	segs := rec.segments()
	m := newFFmpegManager(t, r, BackendSoftware)
	target := Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: mono}
	s := startRec(t, m, rec, segs, target, true, 0)
	sec1 := -1
	for i := range segs {
		if segs[i].Seam {
			sec1 = i
		}
	}
	init0, segs0 := segmentsOf(t, s, 0, 0, 1)
	init1, segs1 := segmentsOf(t, s, 1, sec1, sec1+1)
	// The encode gives either track the channels of the chosen one, so the tone tells them apart:
	// 440 Hz on PID 257, 880 Hz on PID 258.
	for name, part := range map[string][]byte{"before the change": append(slices.Clone(init0), segs0[0]...), "after it": append(slices.Clone(init1), segs1[0]...)} {
		if hz := toneOf(t, r, part); hz < 800 || hz > 960 {
			t.Errorf("%s: a tone of %.0f Hz, want the 880 Hz of PID 258", name, hz)
		}
	}
	for name, init := range map[string][]byte{"before the change": init0, "after it": init1} {
		if ch := initChannels(t, r, init); ch != 1 {
			t.Errorf("%s: sound with %d channels, want the mono track of PID 258", name, ch)
		}
	}
	// The anchor falls back to the first sound when the PID is gone.
	a := recordingAnchor{streams: []ts.ES{{PID: 300, StreamType: 0x0f, Codec: "aac"}}}
	if es, ok := a.audio(258); !ok || es.PID != 300 {
		t.Errorf("fallback %+v %v", es, ok)
	}
}

// toneOf is the frequency of the sine in the sound of an init segment with a segment, from its
// zero crossings.
func toneOf(t *testing.T, r Runner, mp4 []byte) float64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "part.mp4")
	if err := os.WriteFile(path, mp4, 0o600); err != nil {
		t.Fatal(err)
	}
	pcm, err := exec.Command(r.FFmpegPath, "-v", "error", "-i", path, "-map", "0:a:0", "-ac", "1", "-ar", "48000", "-f", "s16le", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	n, crossings := len(pcm)/2, 0
	if n < 48000 {
		t.Fatalf("%d samples of sound, want at least a second", n)
	}
	positive := func(i int) bool { return pcm[2*i+1]&0x80 == 0 }
	for i := 1; i < n; i++ {
		if positive(i) != positive(i-1) {
			crossings++
		}
	}
	return float64(crossings) / 2 * 48000 / float64(n)
}

// initChannels is the channel count of the sound of an init segment.
func initChannels(t *testing.T, r Runner, init []byte) int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "init.mp4")
	if err := os.WriteFile(path, init, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(r.FFprobePath, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=channels", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// TestRecordingProbeOverThePipe is 19.3 row 7: ffprobe over the pipe gives a usable probe from the
// first megabytes: the formats, the size, the PIDs and the field order of the picture.
func TestRecordingProbeOverThePipe(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 4))
	v, ok := videoStream(rec.probe)
	a, aok := audioStream(rec.probe)
	if !ok || !aok || v.Codec != "h264" || v.Width != 320 || v.Height != 180 || v.PID != 256 || v.FieldOrder != "progressive" ||
		a.Codec != "aac" || a.PID != 257 || a.Channels != 1 {
		t.Errorf("probe %+v", rec.probe.Streams)
	}
}

// TestRecordingDeinterlace is 19.3 row 10 on the software path: an interlaced recording is
// transcoded with bwdif: the output is progressive with a frame per field (50 per second).
func TestRecordingDeinterlace(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, genTS(t, r, "-f", "lavfi", "-i", "testsrc2=size=720x576:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "5", "-c:v", "libx264", "-preset", "ultrafast", "-flags", "+ildct+ilme", "-x264-params", "tff=1", "-g", "25",
		"-sc_threshold", "0", "-c:a", "aac"))
	if v, _ := videoStream(rec.probe); !interlaced(v.FieldOrder) {
		t.Fatalf("the test stream is not interlaced: %+v", v)
	}
	segs := rec.segments()
	m := newFFmpegManager(t, r, BackendSoftware)
	s := startRec(t, m, rec, segs, Target{Mode: ModeTranscode, AudioStream: -1}, true, 0)
	init, all := segmentsOf(t, s, 0, 0, len(segs))
	checkTimesWithin(t, "deinterlaced", init, all, segs, 0, 0.001)
	if n := decodes(t, r, init, all...); n != 250 {
		t.Errorf("decodes %d frames, want 250 (a frame per field)", n)
	}
	path := filepath.Join(t.TempDir(), "out.mp4")
	if err := os.WriteFile(path, append(append([]byte{}, init...), bytes.Join(all, nil)...), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(r.FFprobePath, "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=field_order", "-of", "csv=p=0", path).Output()
	if err != nil || strings.TrimSpace(string(out)) != "progressive" {
		t.Errorf("output field order %q, %v", out, err)
	}
}

// TestRecordingGrowing is 19.3 row 12 and 11.3: a run of a running recording ends at the byte up to
// which it was recorded when the run started, and its last segment is complete without an entry
// point after it. Segments appended later are written by a new run; the known ones stay.
func TestRecordingGrowing(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 12))
	all := rec.segments()
	m := newFFmpegManager(t, r, BackendSoftware)
	s := startRec(t, m, rec, all[:2], remuxTarget, false, 0)
	init, first := segmentsOf(t, s, 0, 0, 2)
	checkTimes(t, "known part", init, first, all, 0)
	if _, err := s.OpenSegment(context.Background(), 2); err == nil {
		t.Error("a segment beyond the known end was delivered")
	}
	if err := s.Extend(all[2:], true); err != nil {
		t.Fatal(err)
	}
	_, last := segmentsOf(t, s, 0, 2, 3)
	checkTimes(t, "appended part", init, last, all, 2)
	if runCount(s) != 2 {
		t.Errorf("%d runs, want 2: the first ends at the known end", runCount(s))
	}
	if n := decodes(t, r, init, first[0], first[1], last[0]); n != 300 {
		t.Errorf("decodes %d frames, want 300", n)
	}
	if pl := string(s.RecordingPlaylist(func(int) string { return "i" }, func(i int) string { return strconv.Itoa(i) })); !strings.HasSuffix(pl, "#EXT-X-ENDLIST\n") {
		t.Errorf("ended recording's playlist without its end:\n%s", pl)
	}
}

// TestRecordingJumpWithoutSeam is condition 5 of the coordinator's decision on the anchor: the
// stream time jumps (13 s ahead, 16 s back) inside a section without a seam, as when the reception
// does not see it (a jump of the picture's time alone, or of the clock below the thresholds of
// the reception; larger clock jumps begin a new generation, which the writer marks as a seam). The
// disturbance stays local: ffmpeg does not abort, every segment is delivered, nothing hangs, and a
// run that starts after the jump puts its segments at the index's time again. Since the cuts come
// from the pictures (W-2), a run ends before the first boundary after the jump (its picture lies
// more than sectionDrift beside the index), and the next run anchors there: only the segment that
// holds the jump plays at a wrong time (documented as a known limit).
func TestRecordingJumpWithoutSeam(t *testing.T) {
	r := hlsRunner(t)
	for _, jump := range []struct{ name, before, after string }{{"ahead", "1", "20"}, {"back", "20", "1"}} {
		rec := &testRecording{}
		rec.appendTS(t, r, avTS(t, r, 6, "-output_ts_offset", jump.before))
		rec.appendStream(t, r, avTS(t, r, 6, "-output_ts_offset", jump.after), false)
		segs := rec.segments()
		if len(segs) != 3 || segs[1].Seam || segs[2].Seam {
			t.Fatalf("%s: segments %+v", jump.name, segs)
		}
		m := newFFmpegManager(t, r, BackendSoftware)
		for _, target := range []Target{remuxTarget, {Mode: ModeTranscode, AudioStream: -1}} {
			across := startRec(t, m, rec, segs, target, true, 0)
			init, all := segmentsOf(t, across, 0, 0, len(segs))
			checkTimes(t, jump.name+" "+string(target.Mode)+", before the jump", init, all[:1], segs, 0)
			after := startRec(t, m, rec, segs, target, true, 2)
			_, seg := segmentsOf(t, after, 0, 2, 3)
			checkTimes(t, jump.name+" "+string(target.Mode)+", run after the jump", init, seg, segs, 2)
			checkTimes(t, jump.name+" "+string(target.Mode)+", run across the jump, after it", init, all[2:], segs, 2)
			got := parseFragment(t, all[2], parseInit(t, init))[true].pts
			t.Logf("jump %s, %s: segment 2 at %.3f s in the run across the jump, %.3f s in the index", jump.name, target.Mode, got,
				(segs[2].At + timelineOffset).Seconds())
		}
	}
}

// TestRecordingRunsInPieces (S-1): with runs of at most two segments a section is written by
// several runs one after the other; they give every segment the same picture times as one run
// over the section, without a gap, under the init segment of the first run.
func TestRecordingRunsInPieces(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 20))
	segs := rec.segments()
	if len(segs) != 5 {
		t.Fatalf("%d segments", len(segs))
	}
	for _, target := range []Target{remuxTarget, {Mode: ModeTranscode, AudioStream: -1}} {
		whole := newFFmpegManager(t, r, BackendSoftware)
		pieces := newFFmpegManager(t, r, BackendSoftware)
		pieces.runSegments = 2
		one := startRec(t, whole, rec, segs, target, true, 0)
		several := startRec(t, pieces, rec, segs, target, true, 0)
		initA, a := segmentsOf(t, one, 0, 0, len(segs))
		initB, b := segmentsOf(t, several, 0, 0, len(segs))
		if n := runCount(several); n != 3 {
			t.Errorf("%s: %d runs, want 3", target.Mode, n)
		}
		checkTimes(t, string(target.Mode)+" in pieces", initB, b, segs, 0)
		ta, tb := parseInit(t, initA), parseInit(t, initB)
		for i := range segs {
			if pa, pb := parseFragment(t, a[i], ta)[true].pts, parseFragment(t, b[i], tb)[true].pts; pa != pb {
				t.Errorf("%s: segment %d: picture at %.4f s in one run, %.4f s in pieces", target.Mode, i, pa, pb)
			}
		}
		if n := decodes(t, r, initB, b...); n != 500 {
			t.Errorf("%s: runs in pieces decode %d frames, want 500", target.Mode, n)
		}
	}
}

// shifted is segs with the time of every boundary k moved by dev[k] (the first and the last end stay):
// an index whose times lie beside the pictures' timestamps, as one from the program clock does.
func shifted(segs []RecordingSegment, dev []time.Duration) []RecordingSegment {
	out := slices.Clone(segs)
	for k := range out {
		out[k].At = segs[k].At + dev[k]
	}
	for k := range out {
		end := segs[k].At + segs[k].Duration
		if k+1 < len(out) {
			end = out[k+1].At
		}
		out[k].Duration = end - out[k].At
	}
	return out
}

// framesOf is the number of pictures each segment decodes to with init.
func framesOf(t *testing.T, r Runner, init []byte, segs [][]byte) []int {
	t.Helper()
	var n []int
	for _, s := range segs {
		n = append(n, decodes(t, r, init, s))
	}
	return n
}

// checkCuts runs the form Wandlung of rec over the index idx twice, from segment 0 and from from,
// copying and encoding: both runs give every segment the same pictures (same first picture time
// and number), the pictures lie at their own time (truth: the index from the pictures'
// timestamps), and the second run's segments join the first run's without a picture missing or
// twice.
func checkCuts(t *testing.T, r Runner, rec *testRecording, idx, truth []RecordingSegment, from int, frames int) {
	t.Helper()
	for _, target := range []Target{remuxTarget, {Mode: ModeTranscode, AudioStream: -1}} {
		m := newFFmpegManager(t, r, BackendSoftware)
		a := startRec(t, m, rec, idx, target, true, 0)
		b := startRec(t, m, rec, idx, target, true, from)
		initA, sa := segmentsOf(t, a, 0, 0, len(idx))
		_, sb := segmentsOf(t, b, 0, from, len(idx))
		name := string(target.Mode)
		checkTimes(t, name+" from 0", initA, sa, truth, 0)
		checkTimes(t, name+" from "+strconv.Itoa(from), initA, sb, truth, from)
		fa, fb := framesOf(t, r, initA, sa), framesOf(t, r, initA, sb)
		if !slices.Equal(fa[from:], fb) {
			t.Errorf("%s: pictures per segment %v from 0, %v from %d", name, fa, fb, from)
		}
		if n := decodes(t, r, initA, append(slices.Clone(sa[:from]), sb...)...); n != frames {
			t.Errorf("%s: the runs joined at segment %d decode %d pictures, want %d", name, from, n, frames)
		}
	}
}

// TestRecordingCutsFollowThePictures is W-2: the index's times lie beside the pictures' timestamps
// (-800 ms to +800 ms at the boundaries). The index still chooses the entry points, but every cut
// falls on the picture of its entry point, in every run.
func TestRecordingCutsFollowThePictures(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 30))
	truth := rec.segments()
	if len(truth) != 8 {
		t.Fatalf("%d segments", len(truth))
	}
	ms := time.Millisecond
	idx := shifted(truth, []time.Duration{0, -800 * ms, -300 * ms, -50 * ms, 50 * ms, 300 * ms, 800 * ms, 0})
	checkCuts(t, r, rec, idx, truth, 3, 750)
}

// pcrIndex is the index of rec with the times the writer of a recording takes: the program clock
// at each entry point's picture (truth chooses the entry points), and how far PTS - PCR varies.
func pcrIndex(t *testing.T, rec *testRecording, truth []RecordingSegment) ([]RecordingSegment, time.Duration) {
	t.Helper()
	clock := map[int64]time.Duration{}
	var first, lo, hi time.Duration
	for k, e := range rec.entries {
		var pcr uint64
		found := false
		for off := 0; off+188 <= int(e.off)+188*3 && off+188 <= len(rec.data); off += 188 {
			p, err := ts.ParsePacket(rec.data[off : off+188])
			if err == nil && p.HasPCR {
				pcr, found = p.PCR, true
			}
		}
		if !found {
			t.Fatalf("no PCR before entry %d", k)
		}
		at := time.Duration(pcr) * time.Microsecond / 27
		if k == 0 {
			first = at
		}
		d := e.at - (at - first)
		if k == 0 || d < lo {
			lo = d
		}
		if k == 0 || d > hi {
			hi = d
		}
		clock[e.off] = at - first
	}
	dev := make([]time.Duration, len(truth))
	for k := 1; k < len(truth); k++ {
		dev[k] = clock[truth[k].Offset] - truth[k].At
	}
	return shifted(truth, dev), hi - lo
}

// TestRecordingCutsOverAFixedMultiplex is W-2 with the index of a real recording: a multiplex at a
// fixed rate delays the large keyframes, so PTS - PCR at the entry points varies; the index's times
// come from the program clock at each entry point's picture.
func TestRecordingCutsOverAFixedMultiplex(t *testing.T) {
	r := hlsRunner(t)
	rec := &testRecording{}
	rec.appendTS(t, r, avTS(t, r, 30, "-b:v", "900k", "-maxrate", "3000k", "-bufsize", "6000k", "-muxrate", "1100k"))
	truth := rec.segments()
	idx, spread := pcrIndex(t, rec, truth)
	var devs []string
	for k := range idx {
		devs = append(devs, (idx[k].At - truth[k].At).String())
	}
	// EXTINF comes from the index; a segment's pictures last from its cut to the next: they differ by
	// the change of PTS - PCR between two entry points, which does not add up (the times stay the
	// pictures' own).
	var worst time.Duration
	for k := range idx {
		worst = max(worst, (idx[k].Duration - truth[k].Duration).Abs())
	}
	t.Logf("PTS - PCR at the entry points varies by %v; index - picture at the boundaries: %v; EXTINF - duration at most %v",
		spread, devs, worst)
	if spread < 100*time.Millisecond {
		t.Fatalf("PTS - PCR varies by %v only", spread)
	}
	if worst > spread {
		t.Errorf("EXTINF lies %v beside a segment's duration, more than PTS - PCR varies (%v)", worst, spread)
	}
	checkCuts(t, r, rec, idx, truth, 3, 750)
}

// TestRecordingProbeSPS (H-4): the probe of a recording keeps what the SPS says about the picture:
// interlaced for a stream coded with fields, not for a progressive one.
func TestRecordingProbeSPS(t *testing.T) {
	r := hlsRunner(t)
	for _, c := range []struct {
		name  string
		extra []string
		want  bool
	}{
		{"interlaced", []string{"-flags", "+ildct+ilme", "-x264-params", "tff=1"}, true},
		{"progressive", nil, false},
	} {
		args := append([]string{"-f", "lavfi", "-i", "testsrc2=size=720x576:rate=25", "-t", "2", "-c:v", "libx264", "-preset", "ultrafast"}, c.extra...)
		rec := &testRecording{}
		rec.appendTS(t, r, genTS(t, r, args...))
		if v, _ := videoStream(rec.probe); v.Interlaced != c.want || v.InterlacedPicture() != c.want {
			t.Errorf("%s: probe %+v", c.name, v)
		}
	}
}
