package transcode

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// Live transcodes with the real ffmpeg inside the containment, software backend (concept 28
// 17-test-und-abnahme, the CI part of AK-L-002, -030, -069, -070, -071, -091, -181, -248, -251,
// -253, -277, -320, -342). The test binary is the launcher (live_main_test.go). Without ffmpeg
// these tests skip like the other ffmpeg tests of the package; without Landlock they fail
// (AK-L-341: a runner without the containment is red, never skipped).

// bytesInput is a LiveInput over fixed bytes: blocks of 64 packets, then the end (io.EOF), or,
// with hold, it waits for the run to stop (a live stream does not end).
type bytesInput struct {
	mu   sync.Mutex
	data []byte
	pos  int
	hold bool
}

func (b *bytesInput) Next(ctx context.Context, _ bool) ([]byte, error) {
	b.mu.Lock()
	if b.pos < len(b.data) {
		n := min(len(b.data)-b.pos, 64*mpegts.PacketSize)
		out := b.data[b.pos : b.pos+n]
		b.pos += n
		b.mu.Unlock()
		return out, nil
	}
	b.mu.Unlock()
	if !b.hold {
		return nil, io.EOF
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// drainInput passes the chunks of an input on and tells when the input waits for more after
// it has returned data: a hub reader waits only once it has read everything that is ready.
type drainInput struct {
	in      LiveInput
	mu      sync.Mutex
	chunks  int
	waiting time.Time // start of the call to in.Next that has not returned yet; zero when none
}

func (d *drainInput) Next(ctx context.Context, cut bool) ([]byte, error) {
	d.mu.Lock()
	d.waiting = time.Now()
	d.mu.Unlock()
	b, err := d.in.Next(ctx, cut)
	d.mu.Lock()
	d.waiting = time.Time{}
	if len(b) > 0 {
		d.chunks++
	}
	d.mu.Unlock()
	return b, err
}

// waitDrained waits until the input has returned data and has waited 200 ms in its next call.
func (d *drainInput) waitDrained(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		d.mu.Lock()
		done := d.chunks > 0 && !d.waiting.IsZero() && time.Since(d.waiting) >= 200*time.Millisecond
		d.mu.Unlock()
		if done {
			return
		}
	}
	t.Fatal("the input did not take the whole stream")
}

type liveRig struct {
	t       *testing.T
	ffmpeg  string
	ffprobe string
	secret  string
	dir     string
	live    *Live
}

func newLiveRig(t *testing.T) *liveRig {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	fp, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "config", "secret.key")
	if err := os.MkdirAll(filepath.Dir(secret), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte("not-a-secret-test-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := contain.Check(context.Background(), contain.CheckOptions{Self: self, FFmpeg: ff, DenyProbe: secret})
	if !st.Available {
		t.Fatalf("containment not available on this host (%s: %s): live ffmpeg cannot be proven here (AK-L-341)", st.Reason, st.Detail)
	}
	l := NewLive(LiveOptions{Self: self, FFmpeg: ff, FFprobe: fp, DenyProbe: secret, Caps: Capabilities{Backend: BackendSoftware}, Containment: st})
	t.Cleanup(l.Close)
	return &liveRig{t: t, ffmpeg: ff, ffprobe: fp, secret: secret, dir: dir, live: l}
}

// makeTS writes a test stream with ffmpeg (outside the containment) and returns its bytes.
func (r *liveRig) makeTS(name string, args ...string) []byte {
	r.t.Helper()
	out := filepath.Join(r.dir, name+".ts")
	full := slices.Concat([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, args,
		[]string{"-f", "mpegts", "-mpegts_start_pid", "0x100", out})
	if b, err := exec.Command(r.ffmpeg, full...).CombinedOutput(); err != nil {
		r.t.Fatalf("make %s: %v\n%s", name, err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		r.t.Fatal(err)
	}
	return data
}

// Test streams after 17 Q-B, Q-E, Q-F, Q-H, small and short.
func (r *liveRig) qb() []byte {
	return r.makeTS("qb", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "96k")
}

func (r *liveRig) qe() []byte { // H.264 interlaced (from 50 fields per second), MP2
	return r.makeTS("qe", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=50", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "4", "-vf", "tinterlace=mode=interleave_top,setfield=tff", "-c:v", "libx264", "-preset", "ultrafast",
		"-flags", "+ildct+ilme", "-x264opts", "tff=1", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "mp2", "-b:a", "192k")
}

func (r *liveRig) qf() []byte { // MPEG-2 interlaced, MP2
	return r.makeTS("qf", "-f", "lavfi", "-i", "testsrc2=size=352x288:rate=50", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "4", "-vf", "tinterlace=mode=interleave_top,setfield=tff", "-c:v", "mpeg2video", "-flags", "+ildct+ilme", "-top", "1",
		"-b:v", "2M", "-g", "12", "-c:a", "mp2", "-b:a", "192k")
}

func (r *liveRig) qh() []byte { // H.264 with AC-3 and a second track AAC
	return r.makeTS("qh", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-f", "lavfi", "-i", "sine=frequency=880:sample_rate=48000", "-map", "0", "-map", "1", "-map", "2",
		"-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a:0", "ac3", "-b:a:0", "192k", "-c:a:1", "aac", "-b:a:1", "96k")
}

// run starts a live run on in and collects its output.
func (r *liveRig) run(owner string, t LiveTarget, in LiveInput) (*LiveProcess, <-chan []byte) {
	r.t.Helper()
	p, err := r.live.Start(owner, t, in)
	if err != nil {
		r.t.Fatalf("start %s: %v", owner, err)
	}
	out := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(p)
		out <- b
	}()
	return p, out
}

// result waits for the output of a run that ends by itself.
func (r *liveRig) result(p *LiveProcess, out <-chan []byte) []byte {
	r.t.Helper()
	select {
	case b := <-out:
		if err := p.Wait(); err != nil {
			r.t.Fatalf("run ended with %v (reason %v)", err, p.Reason())
		}
		return b
	case <-time.After(60 * time.Second):
		r.t.Fatal("run did not end")
		return nil
	}
}

type probeStream struct {
	ID         string `json:"id"`
	CodecType  string `json:"codec_type"`
	CodecName  string `json:"codec_name"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	FieldOrder string `json:"field_order"`
	Channels   int    `json:"channels"`
}

// probeTS runs ffprobe (outside the containment) on TS bytes.
func (r *liveRig) probeTS(ts []byte) []probeStream {
	r.t.Helper()
	cmd := exec.Command(r.ffprobe, "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0",
		"-show_entries", "stream=id,codec_type,codec_name,width,height,field_order,channels", "-of", "json")
	cmd.Stdin = bytes.NewReader(ts)
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("ffprobe: %v", err)
	}
	var v struct{ Streams []probeStream }
	if err := json.Unmarshal(out, &v); err != nil {
		r.t.Fatal(err)
	}
	return v.Streams
}

// elementary returns the SHA-256 of one stream copied out of TS bytes (spec "v:0", "a:0").
func (r *liveRig) elementary(ts []byte, spec, format string) [32]byte {
	r.t.Helper()
	cmd := exec.Command(r.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0",
		"-map", "0:"+spec, "-c", "copy", "-f", format, "pipe:1")
	cmd.Stdin = bytes.NewReader(ts)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		r.t.Fatalf("extract %s: %v", spec, err)
	}
	return sha256.Sum256(out)
}

var idetLine = regexp.MustCompile(`Multi frame detection:\s+TFF:\s+(\d+)\s+BFF:\s+(\d+)\s+Progressive:\s+(\d+)`)

// combed returns the interlaced and progressive frame counts of the idet filter: a measure of
// combing in the picture, not only of the flag.
func (r *liveRig) combed(ts []byte) (interlaced, progressive int) {
	r.t.Helper()
	cmd := exec.Command(r.ffmpeg, "-nostdin", "-hide_banner", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v", "-vf", "idet", "-f", "null", "-")
	cmd.Stdin = bytes.NewReader(ts)
	out, _ := cmd.CombinedOutput()
	all := idetLine.FindAllSubmatch(out, -1)
	if all == nil {
		r.t.Fatalf("no idet result:\n%s", out)
	}
	m := all[len(all)-1] // ffmpeg prints a first, empty instance of the filter as well
	tff, _ := strconv.Atoi(string(m[1]))
	bff, _ := strconv.Atoi(string(m[2]))
	prog, _ := strconv.Atoi(string(m[3]))
	return tff + bff, prog
}

// feedHub writes ts into a new hub after creating n readers and returns the hub and the inputs;
// closing the hub ends the inputs.
func feedHub(t *testing.T, ts []byte, n int, drop ...uint16) (*hub.Hub, []*HubInput) {
	t.Helper()
	h, err := hub.New(hub.Config{Bytes: 32 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	ins := make([]*HubInput, n)
	for i := range ins {
		rd, err := h.NewReader(hub.ReaderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(rd.Close)
		ins[i] = NewHubInput(rd, drop...)
	}
	if len(ts) > 0 {
		if err := h.Write(ts, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return h, ins
}

type child struct {
	pid    int
	state  string
	parent int
}

// childProcs lists the processes whose parent is this test process.
func childProcs(t *testing.T) []child {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var out []child
	me := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		s := string(b)
		rest := s[strings.LastIndexByte(s, ')')+2:]
		f := strings.Fields(rest)
		if len(f) < 2 {
			continue
		}
		pp, _ := strconv.Atoi(f[1])
		if pp == me {
			out = append(out, child{pid: pid, state: f[0], parent: pp})
		}
	}
	return out
}

func openFDs(t *testing.T) int {
	t.Helper()
	e, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(e)
}

// waitExec waits until pid runs the target (the launcher has replaced itself) and returns its
// /proc status.
func waitExec(pid int, target string) (string, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); err == nil && exe == target {
			st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
			if err == nil {
				return string(st), nil
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return "", errors.New("pid " + strconv.Itoa(pid) + " never became " + target)
}

func statusField(status, key string) string {
	for line := range strings.SplitSeq(status, "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && k == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func realFFmpeg(t *testing.T, ff string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(ff)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// AK-L-002, AK-L-181: one ffmpeg per session that transcodes, none for the original, two sessions
// with the same output never share a process; each output has its own size.
func TestLiveOneProcessPerTranscodingSession(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qe()
	h, ins := feedHub(t, ts, 3, 0) // A, C, D; B (original) needs no input from here
	video := LiveVideo{Codec: "h264", Width: 640, Height: 360, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1, PixFmt: "yuv420p"}
	a := LiveTarget{VideoPID: 0x100, Video: video, Width: 640, Height: 360, VideoBitrate: 2_000_000, Deinterlace: true, AudioPID: 0x101, AudioCodec: "mp2"}
	c := a
	c.Width, c.Height, c.VideoBitrate = 320, 180, 1_000_000
	before := len(childProcs(t))
	ia, ic, id := &drainInput{in: ins[0]}, &drainInput{in: ins[1]}, &drainInput{in: ins[2]}
	pa, oa := r.run("A", a, ia)
	pc, oc := r.run("C", c, ic)
	pd, od := r.run("D", a, id)
	if got := len(childProcs(t)) - before; got != 3 {
		t.Fatalf("%d live processes for three transcoding sessions, want 3", got)
	}
	if pa.PID() == pd.PID() || pa.PID() == pc.PID() || pc.PID() == pd.PID() {
		t.Fatalf("sessions share a process: %d %d %d", pa.PID(), pc.PID(), pd.PID())
	}
	// Close drops what a reader has not read yet: wait until every input has taken the whole
	// stream and waits for more, or an ffmpeg that has not read anything yet sees no input.
	for _, in := range []*drainInput{ia, ic, id} {
		in.waitDrained(t)
	}
	h.Close(nil) // the source ends: the inputs end, every ffmpeg drains and exits
	outA, outC, outD := r.result(pa, oa), r.result(pc, oc), r.result(pd, od)
	for name, c := range map[string]struct {
		out []byte
		h   int
	}{"A": {outA, 360}, "C": {outC, 180}, "D": {outD, 360}} {
		s := r.probeTS(c.out)
		i := slices.IndexFunc(s, func(s probeStream) bool { return s.CodecType == "video" })
		if i < 0 || s[i].Height != c.h || s[i].CodecName != "h264" {
			t.Errorf("%s: output streams %+v, want H.264 with %d lines", name, s, c.h)
		}
	}
	if r.live.Running() != 0 || len(childProcs(t)) != before {
		t.Fatalf("processes left: %d running, %d children", r.live.Running(), len(childProcs(t))-before)
	}
}

// spans returns the first and the last packet time in seconds of the video and of the sound.
func (r *liveRig) spans(ts []byte) (video, audio [2]float64) {
	r.t.Helper()
	cmd := exec.Command(r.ffprobe, "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0",
		"-show_entries", "packet=codec_type,pts_time", "-of", "csv=p=0")
	cmd.Stdin = bytes.NewReader(ts)
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("ffprobe: %v", err)
	}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, ",") // a packet with side data has a field more
		if len(f) < 2 {
			continue
		}
		kind := f[0]
		v, err := strconv.ParseFloat(f[1], 64)
		if err != nil {
			continue
		}
		span := &video
		if kind == "audio" {
			span = &audio
		} else if kind != "video" {
			continue
		}
		if !seen[kind] {
			*span, seen[kind] = [2]float64{v, v}, true
		}
		span[0], span[1] = min(span[0], v), max(span[1], v)
	}
	return video, audio
}

// 05 5.1 row 7: a run that copies the video and converts the sound probes only 32 KiB. In an HD
// stream of 10 Mbit/s that is a few milliseconds; the sound still comes from the start, for MP2,
// AC-3 and AAC in LATM (which keeps the full probe, see liveArgs).
func TestLiveAudioTranscodeStartsWithTheSmallProbe(t *testing.T) {
	r := newLiveRig(t)
	for _, tc := range []struct {
		codec string
		audio []string
	}{
		{"mp2", []string{"-c:a", "mp2", "-b:a", "192k"}},
		{"ac3", []string{"-c:a", "ac3", "-b:a", "384k"}},
		{"aac_latm", []string{"-c:a", "aac", "-b:a", "128k", "-mpegts_flags", "latm"}},
	} {
		args := slices.Concat([]string{"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=25", "-f", "lavfi", "-i",
			"sine=frequency=440:sample_rate=48000", "-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-x264opts", "nal-hrd=cbr",
			"-b:v", "10M", "-minrate", "10M", "-maxrate", "10M", "-bufsize", "2M", "-g", "25", "-pix_fmt", "yuv420p"}, tc.audio)
		ts := r.makeTS("hd-"+tc.codec, args...)
		target := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 1920, Height: 1080}, VideoCopy: true,
			AudioPID: 0x101, AudioCodec: tc.codec}
		p, out := r.run("SMALLPROBE", target, &bytesInput{data: ts})
		got := r.result(p, out)
		video, audio := r.spans(got)
		if video[1]-video[0] < 3 || audio[0]-video[0] > 0.2 || audio[1] < video[1]-0.3 {
			t.Errorf("%s: video %.3f to %.3f s, sound %.3f to %.3f s; want the sound from the start to the end",
				tc.codec, video[0], video[1], audio[0], audio[1])
		}
	}
}

// A sound track the 32 KiB do not name (here AAC in LATM where the stored parameters say AAC):
// the run with the small analysis ends before its first output, which is what the pump tries once
// more; the run with FullProbe plays the sound.
func TestLiveFullProbeFindsWhatTheSmallMissed(t *testing.T) {
	r := newLiveRig(t)
	ts := r.makeTS("hd-latm-late", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=25", "-f", "lavfi", "-i",
		"sine=frequency=440:sample_rate=48000", "-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-x264opts", "nal-hrd=cbr",
		"-b:v", "10M", "-minrate", "10M", "-maxrate", "10M", "-bufsize", "2M", "-g", "25", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k", "-mpegts_flags", "latm")
	target := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 1920, Height: 1080}, VideoCopy: true,
		AudioPID: 0x101, AudioCodec: "aac"}
	p, out := r.run("SMALLMISS", target, &bytesInput{data: ts})
	if got := <-out; len(got) != 0 || p.Wait() == nil || p.Reason() != nil {
		t.Fatalf("small analysis: %d bytes, %v, reason %v; want an error before the first output", len(got), p.Wait(), p.Reason())
	}
	target.FullProbe = true
	p, out = r.run("FULLPROBE", target, &bytesInput{data: ts})
	video, audio := r.spans(r.result(p, out))
	if video[1]-video[0] < 3 || audio[1]-audio[0] < 3 {
		t.Fatalf("full analysis: video %.3f to %.3f s, sound %.3f to %.3f s", video[0], video[1], audio[0], audio[1])
	}
}

// AK-L-069: audio transcode keeps the video bit for bit, the sound becomes AAC; it costs 0.25.
func TestLiveAudioTranscodeKeepsTheVideo(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qh()
	target := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 320, Height: 180}, VideoCopy: true,
		AudioPID: 0x101, AudioCodec: "ac3"}
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	res, err := m.ReserveLive(context.Background(), "AUDIO", LiveCost(r.live.o.Caps, target))
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Stats(); st.LiveUsed != 0.25 || st.LiveReservations != 1 {
		t.Fatalf("budget %+v, want 0.25 in one reservation", st)
	}
	p, out := r.run("AUDIO", target, &bytesInput{data: ts})
	got := r.result(p, out)
	res.Release()
	streams := r.probeTS(got)
	var audio []string
	for _, s := range streams {
		if s.CodecType == "audio" {
			audio = append(audio, s.CodecName)
		}
	}
	if !slices.Equal(audio, []string{"aac"}) {
		t.Fatalf("output audio %v, want one AAC track", audio)
	}
	if r.elementary(ts, "v:0", "h264") != r.elementary(got, "v:0", "h264") {
		t.Fatal("audio transcode changed the video stream")
	}
}

// AK-L-070, AK-L-078 (server part), T-15: interlaced H.264 and MPEG-2 come out progressive
// without combing; the picture is measured with idet, not only the flag.
func TestLiveVideoTranscodeRemovesTheInterlacing(t *testing.T) {
	r := newLiveRig(t)
	for name, c := range map[string]struct {
		ts    []byte
		video LiveVideo
	}{
		"h264 interlaced": {r.qe(), LiveVideo{Codec: "h264", Width: 640, Height: 360, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1}},
		"mpeg2 576i":      {r.qf(), LiveVideo{Codec: "mpeg2video", Width: 352, Height: 288, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			if in, prog := r.combed(c.ts); in <= prog {
				t.Fatalf("test source not interlaced: %d interlaced, %d progressive frames", in, prog)
			}
			target := LiveTarget{VideoPID: 0x100, Video: c.video, Width: c.video.Width, Height: c.video.Height, VideoBitrate: 2_000_000,
				Deinterlace: true, AudioPID: 0x101, AudioCodec: "mp2"}
			p, out := r.run("DEINT", target, &bytesInput{data: c.ts})
			got := r.result(p, out)
			for _, s := range r.probeTS(got) {
				if s.CodecType == "video" && (s.CodecName != "h264" || (s.FieldOrder != "progressive" && s.FieldOrder != "")) {
					t.Fatalf("output video %+v, want progressive H.264", s)
				}
			}
			in, prog := r.combed(got)
			if prog == 0 || in*10 > prog {
				t.Fatalf("output combed: %d interlaced, %d progressive frames", in, prog)
			}
		})
	}
}

// AK-L-071: the output follows the limits of the profile: height and the bit rate cap (averaged
// over the run, at most 1.1 × the cap).
func TestLiveVideoTranscodeKeepsTheLimits(t *testing.T) {
	r := newLiveRig(t)
	ts := r.makeTS("qg", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=25", "-t", "4",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p")
	src := LiveVideo{Codec: "h264", Width: 1280, Height: 720, FrameRateNum: 25, FrameRateDen: 1}
	for name, c := range map[string]struct{ w, h, rate int }{"A": {640, 360, 300_000}, "B": {1280, 720, 800_000}} {
		t.Run(name, func(t *testing.T) {
			target := LiveTarget{VideoPID: 0x100, Video: src, Width: c.w, Height: c.h, VideoBitrate: c.rate}
			p, out := r.run("LIMIT"+name, target, &bytesInput{data: ts})
			got := r.result(p, out)
			s := r.probeTS(got)
			if len(s) != 1 || s[0].Height > c.h {
				t.Fatalf("output %+v, want at most %d lines", s, c.h)
			}
			cmd := exec.Command(r.ffprobe, "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0",
				"-select_streams", "v:0", "-show_entries", "packet=size,pts_time", "-of", "csv=p=0")
			cmd.Stdin = bytes.NewReader(got)
			csv, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var bytesSum int
			var first, last float64 = -1, 0
			sc := bufio.NewScanner(bytes.NewReader(csv))
			for sc.Scan() {
				pts, size, _ := strings.Cut(sc.Text(), ",")
				ts, _ := strconv.ParseFloat(pts, 64)
				n, _ := strconv.Atoi(size)
				bytesSum += n
				if first < 0 {
					first = ts
				}
				last = ts
			}
			if d := last - first; d > 0 {
				if rate := float64(bytesSum*8) / d; rate > float64(c.rate)*1.1 {
					t.Fatalf("mean video rate %.0f bit/s over the cap %d × 1.1", rate, c.rate)
				}
			}
		})
	}
}

// AK-L-248, AK-L-251, AK-L-342: every live ffmpeg carries the containment (no_new_privs,
// seccomp filter, limits, no RLIMIT_NPROC), its environment holds no SLOUCHCAT_* and no test value,
// its command line neither, and it writes no report file.
func TestLiveProcessesCarryTheContainment(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qb()
	t.Setenv("SLOUCHCAT_TEST_SECRET", "test-value-must-not-pass")
	t.Setenv("FFREPORT", "file="+filepath.Join(r.dir, "ffmpeg.log"))
	t.Setenv("http_proxy", "http://proxy.example.invalid")
	target := realFFmpeg(t, r.ffmpeg)
	var own syscall.Rlimit
	if err := syscall.Getrlimit(6 /* RLIMIT_NPROC */, &own); err != nil {
		t.Fatal(err)
	}
	const starts = 100
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := range starts {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			tg := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 320, Height: 180}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
			p, err := r.live.Start("C"+strconv.Itoa(i), tg, &bytesInput{data: ts, hold: true})
			if err != nil {
				t.Errorf("start %d: %v", i, err)
				return
			}
			go func() { _, _ = io.Copy(io.Discard, p) }()
			defer p.Stop()
			st, err := waitExec(p.PID(), target)
			if err != nil {
				t.Errorf("start %d: %v", i, err)
				return
			}
			if statusField(st, "NoNewPrivs") != "1" || statusField(st, "Seccomp") != "2" {
				t.Errorf("start %d: NoNewPrivs %q Seccomp %q", i, statusField(st, "NoNewPrivs"), statusField(st, "Seccomp"))
			}
			proc := "/proc/" + strconv.Itoa(p.PID())
			env, _ := os.ReadFile(proc + "/environ")
			cmdline, _ := os.ReadFile(proc + "/cmdline")
			for _, bad := range []string{"SLOUCHCAT_", "test-value-must-not-pass", "FFREPORT", "http_proxy"} {
				if bytes.Contains(env, []byte(bad)) || bytes.Contains(cmdline, []byte(bad)) {
					t.Errorf("start %d: %q in the environment or command line", i, bad)
				}
			}
			if i == 0 {
				limits, err := os.ReadFile(proc + "/limits")
				if err != nil {
					t.Error(err)
					return
				}
				checkLimit(t, string(limits), "Max core file size", "0")
				checkLimit(t, string(limits), "Max open files", "256")
				checkLimit(t, string(limits), "Max address space", strconv.Itoa(liveAddressSpace))
				checkLimit(t, string(limits), "Max processes", limitString(own.Max))
			}
		})
	}
	wg.Wait()
	if _, err := os.Stat(filepath.Join(r.dir, "ffmpeg.log")); err == nil {
		t.Error("a live ffmpeg wrote a report file")
	}
}

func limitString(v uint64) string {
	if v == ^uint64(0) {
		return "unlimited"
	}
	return strconv.FormatUint(v, 10)
}

func checkLimit(t *testing.T, limits, name, want string) {
	t.Helper()
	for line := range strings.SplitSeq(limits, "\n") {
		if strings.HasPrefix(line, name) {
			f := strings.Fields(strings.TrimPrefix(line, name))
			if len(f) < 2 || f[1] != want {
				t.Errorf("%s: %q, want hard limit %s", name, line, want)
			}
			return
		}
	}
	t.Errorf("no line %q in limits", name)
}

// AK-L-251: inside the containment ffmpeg can neither read secret.key nor write the database.
func TestContainedLiveFFmpegCannotReadSecretsOrWriteTheDatabase(t *testing.T) {
	r := newLiveRig(t)
	db := filepath.Join(filepath.Dir(r.secret), "slouchcat.db")
	if err := os.WriteFile(db, []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"read secret.key": {"-nostdin", "-hide_banner", "-loglevel", "error", "-f", "data", "-i", r.secret, "-f", "null", "-"},
		"write the db": {"-nostdin", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=64x64:rate=1", "-t", "1",
			"-y", "-f", "mpegts", db},
	} {
		cmd, err := contain.Command(context.Background(), r.live.o.Self, r.live.spec(r.ffmpeg, args))
		if err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := runProcess(cmd); err == nil || !strings.Contains(stderr.String(), "Permission denied") {
			t.Errorf("%s: err %v, stderr %q; want Permission denied", name, err, stderr.String())
		}
	}
	if b, _ := os.ReadFile(db); string(b) != "SQLite format 3\x00" {
		t.Error("the database changed")
	}
}

// AK-L-030, AK-L-253: 100 switches between original, audio and video transcode with stops,
// kills from outside and the end of the input leave no process, no zombie, no extra goroutine or
// file descriptor, and the budget at its start value.
func TestLive100SwitchesLeaveNothingBehind(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qb()
	m := newTestManager(t, "exec sleep 30\n", 8, time.Minute)
	m.admitWait = 10 * time.Second
	video := LiveVideo{Codec: "h264", Width: 320, Height: 180, FrameRateNum: 25, FrameRateDen: 1}
	targets := []*LiveTarget{
		nil, // original: no process
		{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"},
		{VideoPID: 0x100, Video: video, Width: 160, Height: 90, VideoBitrate: 300_000, AudioPID: 0x101, AudioCodec: "aac", AudioCopy: true},
	}
	runtime.GC()
	baseG, baseFD, baseC := runtime.NumGoroutine(), openFDs(t), len(childProcs(t))
	const sessions, switches = 10, 10
	var wg sync.WaitGroup
	for s := range sessions {
		wg.Go(func() {
			owner := "SW" + strconv.Itoa(s)
			var res *LiveReservation
			defer func() {
				if res != nil {
					res.Release()
				}
			}()
			for i := range switches {
				tg := targets[(s+i)%len(targets)]
				if tg == nil {
					continue
				}
				cost := LiveCost(r.live.o.Caps, *tg)
				var err error
				if res == nil {
					res, err = m.ReserveLive(context.Background(), owner, cost)
				} else {
					err = res.Rebook(context.Background(), cost)
				}
				if err != nil {
					t.Errorf("%s switch %d: budget %v", owner, i, err)
					return
				}
				p, err := r.live.Start(owner, *tg, &bytesInput{data: ts, hold: i%3 != 2})
				if err != nil {
					t.Errorf("%s switch %d: %v", owner, i, err)
					return
				}
				go func() { _, _ = io.Copy(io.Discard, p) }()
				time.Sleep(50 * time.Millisecond)
				switch i % 3 {
				case 0:
					p.Stop()
				case 1:
					_ = syscall.Kill(p.PID(), syscall.SIGKILL) // from outside
					<-p.Done()
					p.Stop()
				default:
					if err := p.Wait(); err != nil { // input ended: the run ends by itself
						t.Errorf("%s switch %d: %v", owner, i, err)
					}
					p.Stop()
				}
			}
		})
	}
	wg.Wait()
	if st := m.Stats(); st.LiveUsed != 0 || st.LiveReservations != 0 {
		t.Errorf("budget not back: %+v", st)
	}
	waitFor(t, "no live process", func() bool { return r.live.Running() == 0 })
	if c := childProcs(t); len(c) != baseC {
		t.Errorf("child processes %+v, %d before", c, baseC)
	}
	waitFor(t, "goroutines back", func() bool { runtime.GC(); return runtime.NumGoroutine() <= baseG+5 })
	if fd := openFDs(t); fd > baseFD+5 {
		t.Errorf("%d open files, %d before", fd, baseFD)
	}
}

// A run that ends by itself and is read to its end leaves no file descriptor behind, also without
// Stop: the read end of stdout closes with the end of the output (review of stage 1a, finding 9;
// the pump of a session reads a run to its end and starts the next one).
func TestLiveRunReadToItsEndLeavesNoDescriptor(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qb()
	video := LiveVideo{Codec: "h264", Width: 320, Height: 180, FrameRateNum: 25, FrameRateDen: 1}
	tg := LiveTarget{VideoPID: 0x100, Video: video, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	runtime.GC()
	base := openFDs(t)
	const runs = 5
	var ps []*LiveProcess // reachable, so no finalizer of os.File closes what the run left open
	for i := range runs {
		p, out := r.run("EOF"+strconv.Itoa(i), tg, &bytesInput{data: ts})
		if b := r.result(p, out); len(b) == 0 {
			t.Fatalf("run %d wrote nothing", i)
		}
		ps = append(ps, p)
	}
	waitFor(t, "descriptors back", func() bool { return openFDs(t) <= base+1 })
	runtime.KeepAlive(ps)
}

// AK-L-277, AK-L-253 (hard abort): when the server dies by SIGKILL, its live ffmpeg dies with it.
func TestLiveFFmpegDiesWithTheServer(t *testing.T) {
	r := newLiveRig(t)
	ts := filepath.Join(r.dir, "server.ts")
	if err := os.WriteFile(ts, r.qb(), 0o600); err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	for range 10 { // SIGKILL of the server ten times (AK-L-277)
		cmd := exec.Command(self, liveServerArg, r.ffmpeg, r.secret, ts)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "pid ") {
			_ = cmd.Process.Kill()
			t.Fatalf("server child: %q %v", line, err)
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "pid ")))
		if _, err := waitExec(pid, realFFmpeg(t, r.ffmpeg)); err != nil {
			_ = cmd.Process.Kill()
			t.Fatal(err)
		}
		_ = cmd.Process.Signal(syscall.SIGKILL)
		_ = cmd.Wait()
		deadline := time.Now().Add(5 * time.Second)
		for {
			b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
			if err != nil || strings.Contains(string(b), ") Z ") {
				break // gone (or a zombie of the dead server, reaped by init)
			}
			if time.Now().After(deadline) {
				t.Fatalf("live ffmpeg %d outlived the killed server", pid)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// AK-L-320 with a shortened clock: a run hands over at a keyframe before its limit, the next run
// starts with the same input and reservation; a run without a keyframe for the handover is ended
// at the limit.
func TestLiveRunRenewsBeforeItsLimit(t *testing.T) {
	r := newLiveRig(t)
	r.live.maxRuntime, r.live.renewLead = 3*time.Second, 2*time.Second
	ts := r.makeTS("long", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "8", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "96k")
	h, ins := feedHub(t, nil, 1)
	defer h.Close(nil)
	// Write the stream at real time in 80 pieces of 100 ms.
	stopWrite := make(chan struct{})
	go func() {
		step := len(ts) / mpegts.PacketSize / 80 * mpegts.PacketSize
		for off := 0; off < len(ts); off += step {
			select {
			case <-stopWrite:
				return
			case <-time.After(100 * time.Millisecond):
			}
			_ = h.Write(ts[off:min(off+step, len(ts))], time.Now())
		}
	}()
	defer close(stopWrite)
	target := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 320, Height: 180}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	start := time.Now()
	p1, o1 := r.run("RENEW", target, ins[0])
	select {
	case <-p1.Restart():
	case <-time.After(10 * time.Second):
		t.Fatal("no handover")
	}
	if d := time.Since(start); d > r.live.maxRuntime {
		t.Fatalf("handover after %v, over the limit %v", d, r.live.maxRuntime)
	}
	if !errors.Is(p1.Reason(), ErrRunRenewal) {
		t.Fatalf("reason %v, want ErrRunRenewal", p1.Reason())
	}
	p2, o2 := r.run("RENEW", target, ins[0]) // starts while the first one drains
	out1 := r.result(p1, o1)
	if len(out1) == 0 {
		t.Fatal("first run wrote nothing")
	}
	time.Sleep(3 * time.Second)
	p2.Stop()
	out2 := <-o2
	if s := r.probeTS(out2); len(s) != 2 {
		t.Fatalf("second run output %+v, want video and audio", s)
	}

	// Without a keyframe after the renewal time the run is ended at the limit.
	r.live.maxRuntime, r.live.renewLead = time.Second, 0
	p3, o3 := r.run("HARD", target, &bytesInput{data: r.qb(), hold: true})
	select {
	case <-p3.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("run not ended at its limit")
	}
	<-o3
	if !errors.Is(p3.Reason(), ErrMaxRuntime) || p3.Wait() != nil {
		t.Fatalf("hard limit: reason %v, err %v", p3.Reason(), p3.Wait())
	}
}

// AK-L-091 (server part), AK-L-320: no run goes across the wrap of the source clock; the next run
// starts at the first keyframe after it.
func TestLiveRunEndsAtTheWrapOfTheSourceClock(t *testing.T) {
	r := newLiveRig(t)
	// 95441 s is 2.7 s before the 33-bit wrap (95443.72 s).
	ts := r.makeTS("wrap", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "96k",
		"-output_ts_offset", "95441")
	h, ins := feedHub(t, ts, 1)
	target := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264", Width: 320, Height: 180}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	p1, o1 := r.run("WRAP", target, ins[0])
	select {
	case <-p1.Restart():
	case <-time.After(20 * time.Second):
		t.Fatal("no handover at the wrap")
	}
	if !errors.Is(p1.Reason(), ErrSourceWrap) {
		t.Fatalf("reason %v, want ErrSourceWrap", p1.Reason())
	}
	out1 := r.result(p1, o1)
	p2, o2 := r.run("WRAP", target, ins[0])
	h.Close(nil)
	out2 := r.result(p2, o2)
	if len(out1) == 0 || len(out2) == 0 {
		t.Fatalf("outputs %d and %d bytes", len(out1), len(out2))
	}
	if s := r.probeTS(out2); len(s) != 2 {
		t.Fatalf("run after the wrap: %+v", s)
	}
}

// A burst of an interlaced HD channel like Q-E (1080i, 10 Mbit/s, GOP of 1 s, MP2) in the ring:
// the feeder reads more than one block between two keyframes, at the start of a reader from the
// last complete GOP and over the whole stream. It hands over nowhere (no clock wrap read from a
// packet cut in two) and hands ffmpeg whole packets only.
func TestHubInputTakesAnInterlacedHDBurstWithoutHandover(t *testing.T) {
	r := newLiveRig(t)
	ts := r.makeTS("qe1080", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=50", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "4", "-vf", "tinterlace=mode=interleave_top,setfield=tff", "-c:v", "libx264", "-preset", "ultrafast",
		"-flags", "+ildct+ilme", "-x264opts", "tff=1:nal-hrd=cbr", "-b:v", "10M", "-minrate", "10M", "-maxrate", "10M",
		"-bufsize", "2M", "-g", "25", "-pix_fmt", "yuv420p", "-c:a", "mp2", "-b:a", "192k")
	h, ins := feedHub(t, ts, 1) // the first reader starts at the first keyframe and reads it all
	defer h.Close(nil)
	rd, err := h.NewReader(hub.ReaderOptions{}) // the second at the last complete GOP of the ring
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	for i, in := range []*HubInput{ins[0], NewHubInput(rd)} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		var out []byte
		for {
			data, err := in.Next(ctx, false)
			var ho *HandoverError
			if errors.As(err, &ho) {
				cancel()
				t.Fatalf("reader %d handed over with %v after %d bytes", i, ho.Reason, len(out))
			}
			if err != nil {
				break
			}
			out = append(out, data...)
		}
		cancel()
		if len(out) <= 2*hub.BlockSize {
			t.Fatalf("reader %d: %d bytes, want more than two read blocks", i, len(out))
		}
		for j := 0; j < len(out); j += mpegts.PacketSize {
			if len(out)-j < mpegts.PacketSize || out[j] != mpegts.SyncByte {
				t.Fatalf("reader %d: no whole packet at byte %d of %d", i, j, len(out))
			}
		}
	}
}

// handoverInput hands over at once, before ffmpeg got a byte: ffmpeg ends with an error.
type handoverInput struct{}

func (handoverInput) Next(context.Context, bool) ([]byte, error) {
	return nil, &HandoverError{Reason: ErrRunRenewal}
}

var liveExitErr = regexp.MustCompile(`^live ffmpeg (exit \d+|killed by [a-z ]+)$`)

// Rule 10, architecture 10.4: the error output of a live ffmpeg reaches neither its error nor the
// log, not even cleaned (it may name the source); a run that fails logs its exit, and a run that
// ends at a handover, where an exit other than 0 is expected, logs no warning.
func TestLiveRunLogsNoErrorOutputOfFFmpeg(t *testing.T) {
	r := newLiveRig(t)
	var logs bytes.Buffer
	o := r.live.o
	o.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	l := NewLive(o)
	defer l.Close()

	missing := LiveTarget{VideoPID: 0x1F0, Video: LiveVideo{Codec: "h264"}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	p, err := l.Start("FAIL", missing, &bytesInput{data: r.qb()})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, p) }()
	err = p.Wait()
	stderr := strings.TrimSpace(p.stderr.String())
	if err == nil || !liveExitErr.MatchString(err.Error()) || stderr == "" {
		t.Fatalf("failed run: error %v, error output %d bytes; want the exit only", err, len(stderr))
	}
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); len(line) > 8 && (strings.Contains(logs.String(), line) ||
			strings.Contains(logs.String(), sanitizeLine(line))) {
			t.Fatalf("the log holds the error output of ffmpeg: %q\n%s", line, logs.String())
		}
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "live ffmpeg exit") {
		t.Fatalf("a failed run logs no warning with its exit:\n%s", logs.String())
	}

	logs.Reset()
	h, err := l.Start("HANDOVER", missing, handoverInput{})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, h) }()
	if err := h.Wait(); err == nil || !errors.Is(h.Reason(), ErrRunRenewal) {
		t.Fatalf("handover run: error %v, reason %v; want an exit other than 0 at the renewal", err, h.Reason())
	}
	if strings.Contains(logs.String(), "level=WARN") || strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("a run that ended at a handover logged a warning:\n%s", logs.String())
	}
}

// The probe runs contained over a pipe and reads codec, size and interlacing (T-14).
func TestLiveProbeReadsTheStream(t *testing.T) {
	r := newLiveRig(t)
	p, err := r.live.Probe(context.Background(), r.qe())
	if err != nil {
		t.Fatal(err)
	}
	v, ok := p.Video()
	if !ok || v.Codec != "h264" || v.Width != 640 || v.Height != 360 || !v.Interlaced || v.PID != 0x100 {
		t.Fatalf("probe video %+v", v)
	}
	if len(p.Streams) != 2 || p.Streams[1].Codec != "mp2" || p.Streams[1].Channels != 1 {
		t.Fatalf("probe streams %+v", p.Streams)
	}
}

// A run that fails by itself reports it, and a launcher that refuses at start time is a
// containment error, never a silent run without the restrictions (AK-L-321, «kein stiller
// Rückfall»).
func TestLiveRunFailuresAreReported(t *testing.T) {
	r := newLiveRig(t)
	ts := r.qb()
	missing := LiveTarget{VideoPID: 0x1F0, Video: LiveVideo{Codec: "h264"}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	p, out := r.run("FAIL", missing, &bytesInput{data: ts})
	<-out
	if err := p.Wait(); err == nil || errors.Is(err, ErrContainment) {
		t.Fatalf("run with a PID the stream lacks: %v, want an ffmpeg error", err)
	}
	// A deny probe the containment can read: the launcher's self check refuses to start ffmpeg.
	readable := realFFmpeg(t, r.ffmpeg)
	l := NewLive(LiveOptions{Self: r.live.o.Self, FFmpeg: r.ffmpeg, DenyProbe: readable, Caps: Capabilities{Backend: BackendSoftware},
		Containment: contain.Status{Available: true}})
	defer l.Close()
	ok := LiveTarget{VideoPID: 0x100, Video: LiveVideo{Codec: "h264"}, VideoCopy: true, AudioPID: 0x101, AudioCodec: "aac"}
	p, err := l.Start("REFUSED", ok, &bytesInput{data: ts})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, p) }()
	var ce *ContainmentError
	if err := p.Wait(); !errors.As(err, &ce) || ce.Part != contain.PartSelfCheck {
		t.Fatalf("refused launcher: %v, want a containment error of the self check", err)
	}
}
