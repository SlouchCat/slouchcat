package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestLiveArgsHaveNoAddress is the review of K31-S-11 and N-08 as a test: both live calls name no
// address and no file, allow only the pipe protocol, read a fixed format and drop data and
// subtitle streams.
func TestLiveArgsHaveNoAddress(t *testing.T) {
	for name, args := range map[string][]string{
		"compat h264":            compatArgs(t, LiveCompatInput{Video: "h264"}),
		"compat hevc":            compatArgs(t, LiveCompatInput{Video: "hevc"}),
		"compat mpeg2":           compatArgs(t, LiveCompatInput{Video: "mpeg2"}),
		"compat sound":           compatArgs(t, LiveCompatInput{}),
		"compat encode software": compatArgs(t, encodeInput(BackendSoftware)),
		"compat encode qsv":      compatArgs(t, encodeInput(BackendQSV)),
		"compat encode vaapi":    compatArgs(t, encodeInput(BackendVAAPI)),
		"compat encode nvenc":    compatArgs(t, encodeInput(BackendNVENC)),
		"repack":                 LiveRepackArgs(),
	} {
		joined := strings.Join(args, " ")
		for _, want := range []string{"-protocol_whitelist pipe", "-i pipe:0", "-dn", "-sn", "-nostdin"} {
			if !strings.Contains(joined, want) {
				t.Errorf("%s: %q missing in %v", name, want, args)
			}
		}
		if i := slices.Index(args, "-i"); i < 2 || args[i-2] != "-f" {
			t.Errorf("%s: no fixed input format before -i: %v", name, args)
		}
		for _, a := range args {
			if strings.Contains(a, "://") || strings.HasPrefix(a, "/") || strings.Contains(a, "file:") && a != "-profile:v" || strings.Contains(a, "http") {
				t.Errorf("%s: argument %q names an address or a file", name, a)
			}
		}
		for _, out := range []string{"pipe:1", "pipe:3"} {
			if name == "repack" && out == "pipe:3" {
				continue
			}
			if !strings.Contains(joined, out) {
				t.Errorf("%s: output %s missing: %v", name, out, args)
			}
		}
	}
	if j := strings.Join(compatArgs(t, LiveCompatInput{Video: "h264"}), " "); !strings.Contains(j, "-tag:v avc1") || !strings.Contains(j, "-c:v copy") ||
		!strings.Contains(j, "-c:a aac") || !strings.Contains(j, "-ac 2") || strings.Contains(j, "frag_duration") {
		t.Errorf("compat h264: %s", j)
	}
	if j := strings.Join(compatArgs(t, LiveCompatInput{Video: "hevc"}), " "); !strings.Contains(j, "-tag:v hvc1") {
		t.Errorf("compat hevc: %s", j)
	}
	if j := strings.Join(compatArgs(t, LiveCompatInput{}), " "); strings.Contains(j, "-tag:v") || !strings.Contains(j, "frag_duration=2000000") {
		t.Errorf("compat sound only: %s", j)
	}
}

// compatArgs is LiveCompatArgs for an input that must be accepted.
func compatArgs(t *testing.T, in LiveCompatInput) []string {
	t.Helper()
	args, err := LiveCompatArgs(in)
	if err != nil {
		t.Fatal(err)
	}
	return args
}

// encodeInput is the encoding conversion of an MPEG-2 channel on backend b with its encoder.
func encodeInput(b Backend) LiveCompatInput {
	return LiveCompatInput{Video: "mpeg2", Encode: true, Caps: Capabilities{Backend: b, Encoders: []string{"libx264", backendEncoder[b]}}}
}

// TestLiveCompatEncodeArgs: the encoding conversion takes the encoder flags of the library's
// pipeline with a group of pictures of 1 s, deinterlaces first, uploads for qsv and vaapi, puts
// the device setup before the fixed input format and keeps sound and tee of the copy variant.
func TestLiveCompatEncodeArgs(t *testing.T) {
	copyArgs := compatArgs(t, LiveCompatInput{Video: "mpeg2"})
	copyTail := copyArgs[slices.Index(copyArgs, "-c:a"):]
	for _, b := range []Backend{BackendSoftware, BackendQSV, BackendVAAPI, BackendNVENC} {
		if !LiveCanEncode(encodeInput(b).Caps) {
			t.Errorf("%s: LiveCanEncode false with the backend's encoder", b)
		}
		args := compatArgs(t, encodeInput(b))
		t.Logf("%s: %q", b, args)
		joined := strings.Join(args, " ")
		c := videoPipeline(encodeInput(b).Caps, Stream{PixFmt: "yuv420p", FrameRate: 50}, Plan{Width: 1280, Height: 720, VideoBitrate: 4_000_000})
		enc := slices.Clone(c.enc)
		enc[slices.Index(enc, "-g")+1] = "50"
		if !strings.Contains(joined, strings.Join(enc, " ")+" -flags:v +global_header -tag:v avc1 ") {
			t.Errorf("%s: encoder flags %v then -flags:v +global_header -tag:v avc1 missing: %v", b, enc, args)
		}
		// No thread caps: ffmpeg sizes its threads itself, as in the library's runs.
		for _, f := range []string{"-threads", "-filter_threads"} {
			if slices.Contains(args, f) {
				t.Errorf("%s: %s in the arguments: %v", b, f, args)
			}
		}
		if strings.Contains(joined, "9999") || strings.Contains(joined, "-c:v copy") || !strings.Contains(joined, "-c:v "+backendEncoder[b]) {
			t.Errorf("%s: %v", b, args)
		}
		if i := slices.Index(args, "-g"); i < 0 || args[i+1] != "50" {
			t.Errorf("%s: -g not 50: %v", b, args)
		}
		vf := args[slices.Index(args, "-vf")+1]
		if !strings.HasPrefix(vf, "bwdif=mode=send_field:parity=auto:deint=interlaced,scale=w=-2:h='min(720,ih)':flags=bicubic,") {
			t.Errorf("%s: -vf %q", b, vf)
		}
		upload := map[Backend]string{BackendQSV: ",format=nv12,hwupload=extra_hw_frames=64", BackendVAAPI: ",format=nv12,hwupload"}[b]
		if upload == "" {
			upload = ",format=yuv420p"
		}
		if !strings.HasSuffix(vf, upload) {
			t.Errorf("%s: -vf %q does not end with %q", b, vf, upload)
		}
		f := slices.Index(args, "-f")
		if args[f+1] != "mpegts" || args[f+2] != "-i" || args[f+3] != "pipe:0" {
			t.Errorf("%s: -f mpegts not directly before -i pipe:0: %v", b, args)
		}
		if len(c.in) > 0 && !slices.Equal(args[:len(c.in)], c.in) {
			t.Errorf("%s: device setup %v not first: %v", b, c.in, args)
		}
		if (b == BackendQSV || b == BackendVAAPI) != (len(c.in) > 0) || slices.Contains(args, "-hwaccel") {
			t.Errorf("%s: device setup %v", b, c.in)
		}
		// Sound as in the copy variant; the TS output of tee repeats the global header before
		// every key frame.
		tail := slices.Clone(args[slices.Index(args, "-c:a"):])
		tee := strings.Replace(copyTail[len(copyTail)-1], "[f=mpegts:onfail=abort]", "[f=mpegts:onfail=abort:bsfs/v=dump_extra=freq=keyframe]", 1)
		if want := append(slices.Clone(copyTail[:len(copyTail)-1]), tee); !slices.Equal(tail, want) {
			t.Errorf("%s: sound and tee %v, want %v", b, tail, want)
		}
	}
	for name, in := range map[string]LiveCompatInput{
		"zero caps":            {Video: "mpeg2", Encode: true},
		"encoder not in build": {Video: "mpeg2", Encode: true, Caps: Capabilities{Backend: BackendQSV, Encoders: []string{"libx264"}}},
	} {
		if args, err := LiveCompatArgs(in); err == nil {
			t.Errorf("%s accepted: %v", name, args)
		}
		if LiveCanEncode(in.Caps) {
			t.Errorf("%s: LiveCanEncode true", name)
		}
		r := fakeFFmpeg(t, "echo started >&2\n")
		if c, err := r.StartLiveCompat(context.Background(), in, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil {
			_ = c.Close()
			t.Errorf("%s: StartLiveCompat started ffmpeg", name)
		}
	}
}

// fakeFFmpeg writes a shell script standing in for ffmpeg.
func fakeFFmpeg(t *testing.T, script string) Runner {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	return Runner{FFmpegPath: path}
}

// TestLiveCompatChildEnvironment: the child sees no variable of the server, runs in a new empty
// folder below the cache and has the limits of S-11. The fake waits for a line on its input, which
// comes after StartLiveCompat returned, so the limits are set by then.
func TestLiveCompatChildEnvironment(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "key-FAKE")
	r := fakeFFmpeg(t, `read line
export -p
echo "dir=$(pwd)"
set -- * .[!.]*
echo "entries=$*"
echo "nofile=$(ulimit -n)"
echo "as=$(ulimit -v)"
`)
	root := t.TempDir()
	c, err := r.StartLiveCompat(context.Background(), LiveCompatInput{Video: "h264"}, root, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(c.TS())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("Next = %v, want EOF", err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, bad := range []string{"SLOUCHCAT", "key-FAKE", "HOME=", "PATH="} {
		if strings.Contains(s, bad) {
			t.Errorf("the child sees %q:\n%s", bad, s)
		}
	}
	var dir string
	for _, l := range strings.Split(s, "\n") {
		if d, ok := strings.CutPrefix(l, "dir="); ok {
			dir = d
		}
	}
	if !strings.Contains(s, "entries=* .[!.]*\n") {
		t.Errorf("working folder not empty:\n%s", s)
	}
	if filepath.Dir(dir) != root || !strings.HasPrefix(filepath.Base(dir), "live-") {
		t.Errorf("working folder %q, want a new one below %s", dir, root)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("working folder left behind: %v", err)
	}
	if !strings.Contains(s, "nofile=64\n") || !strings.Contains(s, "as=1048576\n") {
		t.Errorf("limits missing:\n%s", s)
	}
}

// TestLiveCompatLimitsPerVariant: the open files are limited for both variants, the address space
// only for the copy variant (1 GiB); the encoding variant has none (owner's decision 15 Dec 2026),
// and keeps the empty environment.
func TestLiveCompatLimitsPerVariant(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "key-FAKE")
	r := fakeFFmpeg(t, `read line
export -p
echo "nofile=$(ulimit -n)"
echo "as=$(ulimit -v)"
`)
	enc := encodeInput(BackendSoftware)
	for _, tc := range []struct {
		name string
		in   LiveCompatInput
		as   string
	}{{"copy", LiveCompatInput{Video: "h264"}, "as=1048576\n"}, {"encode", enc, "as=unlimited\n"}} {
		c, err := r.StartLiveCompat(context.Background(), tc.in, t.TempDir(), slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("go\n")); err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(c.TS())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		s := string(out)
		if !strings.Contains(s, "nofile=64\n") || !strings.Contains(s, tc.as) {
			t.Errorf("%s: limits wrong, want nofile=64 and %q:\n%s", tc.name, tc.as, s)
		}
		if strings.Contains(s, "SLOUCHCAT") || strings.Contains(s, "key-FAKE") {
			t.Errorf("%s: the child sees the server's environment:\n%s", tc.name, s)
		}
	}
}

// TestLiveCompatPriority: the copy variant runs at the priority of library ffmpeg (nice 10), the
// encoding variant below it (nice 19).
func TestLiveCompatPriority(t *testing.T) {
	r := fakeFFmpeg(t, `read line
read -r stat < /proc/$$/stat
set -- $stat
echo "nice=${19}"
`)
	for in, want := range map[*LiveCompatInput]string{
		{Video: "h264"}: "nice=10\n",
		func() *LiveCompatInput { in := encodeInput(BackendSoftware); return &in }(): "nice=19\n",
	} {
		c, err := r.StartLiveCompat(context.Background(), *in, t.TempDir(), slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte("go\n")); err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(c.TS())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if string(out) != want {
			t.Errorf("encode %v: %q, want %q", in.Encode, out, want)
		}
	}
}

// A crash ends TS and Next and is reported by Close with the tail of the error output; a malformed
// fMP4 output is an error of Next.
func TestLiveCompatCrash(t *testing.T) {
	r := fakeFFmpeg(t, "echo 'Conversion failed: decoder exploded' >&2\nexit 3\n")
	c, err := r.StartLiveCompat(context.Background(), LiveCompatInput{Video: "h264"}, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(c.TS()); len(b) != 0 {
		t.Errorf("TS output %q", b)
	}
	if _, err := c.Next(); !errors.Is(err, io.EOF) {
		t.Errorf("Next = %v", err)
	}
	if err := c.Close(); err == nil || !strings.Contains(err.Error(), "decoder exploded") {
		t.Errorf("Close = %v, want the exit with the error output", err)
	}

	r = fakeFFmpeg(t, "printf '\\000\\000\\000\\001junk' >&3\n")
	c, err = r.StartLiveCompat(context.Background(), LiveCompatInput{Video: "h264"}, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Next(); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("Next on a malformed output = %v", err)
	}
	_ = c.Close()

	if _, err := (Runner{}).StartLiveCompat(context.Background(), LiveCompatInput{}, t.TempDir(), slog.New(slog.DiscardHandler)); err == nil {
		t.Error("no ffmpeg path accepted")
	}
}

// liveTS generates seconds of MPEG-TS from lavfi: H.264 with a group of pictures every 12 frames
// (0.48 s at 25 fps) and MPEG audio, as a DVB channel would carry.
func liveTS(t *testing.T, r Runner, seconds string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "channel.ts")
	runFFmpeg(t, r, "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=25", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", seconds, "-c:v", "libx264", "-preset", "ultrafast", "-g", "12", "-keyint_min", "12", "-sc_threshold", "0",
		"-c:a", "mp2", "-b:a", "128k", "-f", "mpegts", path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestLiveCompatSegments converts 2 s of synthetic TS: the TS output carries H.264 and AAC, the
// fMP4 output is the init part and segments that each begin with an entry point and together last
// the 2 s.
func TestLiveCompatSegments(t *testing.T) {
	r := hlsRunner(t)
	in := liveTS(t, r, "2")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := r.StartLiveCompat(ctx, LiveCompatInput{Video: "h264"}, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	tsOut := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(c.TS()); tsOut <- b }()
	go func() {
		for b := in; len(b) > 0; {
			n := min(len(b), 64<<10)
			if _, err := c.Write(b[:n]); err != nil {
				return
			}
			b = b[n:]
		}
		_ = c.Close()
	}()
	var init LiveSegment
	var segs []LiveSegment
	for {
		s, err := c.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if s.Init {
			if init.Data != nil || segs != nil {
				t.Fatal("init part not first or twice")
			}
			init = s
			continue
		}
		segs = append(segs, s)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if init.Data == nil || len(segs) < 3 {
		t.Fatalf("init %d bytes, %d segments", len(init.Data), len(segs))
	}
	var total time.Duration
	for i, s := range segs {
		if !s.Independent || string(s.Data[4:8]) != "moof" {
			t.Errorf("segment %d: independent %v, starts with %q", i, s.Independent, s.Data[4:8])
		}
		// The first segment also covers the start offset of the timestamps, the last the rest.
		if i > 0 && i < len(segs)-1 && (s.Duration < 460*time.Millisecond || s.Duration > 500*time.Millisecond) {
			t.Errorf("segment %d lasts %v, want one group of pictures (0.48 s)", i, s.Duration)
		}
		if i > 0 && s.Start != segs[i-1].Start+segs[i-1].Duration {
			t.Errorf("segment %d starts at %v, the one before ends at %v", i, s.Start, segs[i-1].Start+segs[i-1].Duration)
		}
		total += s.Duration
		// The segment alone after the init part starts with a key frame.
		if first := firstVideoFrame(t, r, slices.Concat(init.Data, s.Data)); !strings.HasPrefix(first, "1") {
			t.Errorf("segment %d: first frame key_frame=%s", i, first)
		}
	}
	if total < 1900*time.Millisecond || total > 2100*time.Millisecond {
		t.Errorf("segments last %v, want 2 s", total)
	}
	ts := <-tsOut
	path := filepath.Join(t.TempDir(), "compat.ts")
	if err := os.WriteFile(path, ts, 0o600); err != nil {
		t.Fatal(err)
	}
	probe, err := r.Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var codecs []string
	for _, s := range probe.Streams {
		codecs = append(codecs, s.Codec)
	}
	if slices.Sort(codecs); !slices.Equal(codecs, []string{"aac", "h264"}) {
		t.Errorf("TS output streams %v, want aac and h264", codecs)
	}

	// The repack turns the fMP4 back into TS with the same streams (an HLS source of fMP4).
	repacked := runPiped(t, r, LiveRepackArgs(), slices.Concat(append([][]byte{init.Data}, segData(segs)...)...))
	if len(repacked) < 188 || repacked[0] != 0x47 || repacked[188] != 0x47 {
		t.Fatalf("repack output is no MPEG-TS (%d bytes)", len(repacked))
	}
	if err := os.WriteFile(path, repacked, 0o600); err != nil {
		t.Fatal(err)
	}
	if probe, err = r.Probe(context.Background(), path); err != nil || len(probe.Streams) != 2 {
		t.Fatalf("repacked: %+v, %v", probe, err)
	}
}

// TestLiveCompatPicture encodes 3 s of an SD channel as DVB carries it (720x576, 25 interlaced
// frames/s, MPEG-2 with 16:9 display aspect, MP2 sound) on the software backend: the output is
// H.264 and AAC, 576 lines (no upscaling) with the 16:9 aspect kept, 50 progressive frames/s, in
// segments of 1 s that each start with an entry point.
func TestLiveCompatPicture(t *testing.T) {
	r := hlsRunner(t)
	path := filepath.Join(t.TempDir(), "sd.ts")
	runFFmpeg(t, r, "-f", "lavfi", "-i", "testsrc2=size=720x576:rate=50", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
		"-t", "3", "-vf", "tinterlace=mode=interleave_top,setfield=tff", "-aspect", "16:9",
		"-c:v", "mpeg2video", "-flags", "+ildct+ilme", "-top", "1", "-b:v", "4M",
		"-c:a", "mp2", "-b:a", "192k", "-f", "mpegts", path)
	in, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := r.StartLiveCompat(ctx, encodeInput(BackendSoftware), t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	tsOut := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(c.TS()); tsOut <- b }()
	go func() {
		_, _ = c.Write(in)
		_ = c.Close()
	}()
	var init LiveSegment
	var segs []LiveSegment
	for {
		s, err := c.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if s.Init {
			init = s
			continue
		}
		segs = append(segs, s)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if init.Data == nil || len(segs) < 3 {
		t.Fatalf("init %d bytes, %d segments", len(init.Data), len(segs))
	}
	for i, s := range segs {
		if !s.Independent {
			t.Errorf("segment %d not independent", i)
		}
		if i > 0 && i < len(segs)-1 && (s.Duration < 980*time.Millisecond || s.Duration > 1020*time.Millisecond) {
			t.Errorf("segment %d lasts %v, want 1 s", i, s.Duration)
		}
		if first := firstVideoFrame(t, r, slices.Concat(init.Data, s.Data)); !strings.HasPrefix(first, "1") {
			t.Errorf("segment %d: first frame key_frame=%s", i, first)
		}
	}
	mp4 := filepath.Join(t.TempDir(), "compat.mp4")
	if err := os.WriteFile(mp4, slices.Concat(append([][]byte{init.Data}, segData(segs)...)...), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, r.FFprobePath, "-v", "error", "-show_entries",
		"stream=codec_type,codec_name,width,height,display_aspect_ratio,r_frame_rate,field_order", "-of", "compact=p=0", mp4).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(string(out))
	t.Logf("fMP4 streams:\n%s", got)
	for _, want := range []string{"codec_name=h264|codec_type=video|width=720|height=576|display_aspect_ratio=16:9|field_order=progressive|r_frame_rate=50/1",
		"codec_name=aac|codec_type=audio"} {
		if !strings.Contains(got, want) {
			t.Errorf("fMP4 streams lack %q:\n%s", want, got)
		}
	}
	ts := filepath.Join(t.TempDir(), "compat.ts")
	if err := os.WriteFile(ts, <-tsOut, 0o600); err != nil {
		t.Fatal(err)
	}
	probe, err := r.Probe(context.Background(), ts)
	if err != nil {
		t.Fatal(err)
	}
	var codecs []string
	for _, s := range probe.Streams {
		codecs = append(codecs, s.Codec)
	}
	if slices.Sort(codecs); !slices.Equal(codecs, []string{"aac", "h264"}) {
		t.Errorf("TS output streams %v, want aac and h264", codecs)
	}
}

func segData(segs []LiveSegment) [][]byte {
	out := make([][]byte, 0, len(segs))
	for _, s := range segs {
		out = append(out, s.Data)
	}
	return out
}

// runPiped runs ffmpeg with args, in on its input, and returns its output.
func runPiped(t *testing.T, r Runner, args []string, in []byte) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.FFmpegPath, args...)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", args, err, stderr.String())
	}
	return out
}

// firstVideoFrame returns key_frame of the first picture of the fMP4 data.
func firstVideoFrame(t *testing.T, r Runner, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "segment.mp4")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, r.FFprobePath, "-v", "error", "-select_streams", "v:0", "-read_intervals", "%+#1",
		"-show_entries", "frame=key_frame", "-of", "csv=p=0", path).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("%v: %s", err, ee.Stderr)
		}
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

// TestLiveCompatTSOutlivesClose: Close waits for ffmpeg, and what ffmpeg wrote last to its TS
// output is still read afterwards (compat drains the output while it closes the process).
func TestLiveCompatTSOutlivesClose(t *testing.T) {
	r := fakeFFmpeg(t, "read line\ncat\n")
	c, err := r.StartLiveCompat(context.Background(), LiveCompatInput{Video: "h264"}, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("go\nthe-last-packets")); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(c.TS())
	if err != nil || string(b) != "the-last-packets" {
		t.Fatalf("TS output after Close: %q, %v", b, err)
	}
}

// withoutAudioUntil drops the packets of the sound PID (0x101, ffmpeg's mpegts default) from the
// first n packets of ts: a channel whose first sound frame comes late.
func withoutAudioUntil(ts []byte, n int) []byte {
	var out []byte
	for i := 0; i+188 <= len(ts); i += 188 {
		p := ts[i : i+188]
		if pid := int(p[1]&0x1f)<<8 | int(p[2]); pid == 0x101 && i/188 < n {
			continue
		}
		out = append(out, p...)
	}
	return out
}

// runLiveCompat feeds in to a copying conversion and returns its segments and Close's error.
func runLiveCompat(t *testing.T, r Runner, in []byte) (int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := r.StartLiveCompat(ctx, LiveCompatInput{Video: "h264"}, t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, c.TS()) }()
	go func() {
		_, _ = c.Write(in)
		_ = c.Close()
	}()
	segs := 0
	for {
		s, err := c.Next()
		if err != nil {
			break
		}
		if !s.Init {
			segs++
		}
	}
	return segs, c.Close()
}

// TestLiveCompatLateSound: the short analysis of the conversion is no problem for a channel whose
// sound parameters are unknown at its start (no sound packet in the first half, past the
// analysis): the sound filter is set up from the first decoded frame. The process fails only when
// its input ends before the first sound frame, as when the conversion's input fell out of the
// ring (ffmpeg 7.1: «Neither number of channels nor channel layout specified», 6.1: another
// message from the same setup at EOF).
func TestLiveCompatLateSound(t *testing.T) {
	r := hlsRunner(t)
	in := liveTS(t, r, "4")
	half := len(in) / 188 / 2
	late := withoutAudioUntil(in, half)
	if segs, err := runLiveCompat(t, r, late); err != nil || segs == 0 {
		t.Fatalf("sound from the second half: %d segments, %v", segs, err)
	}
	if _, err := runLiveCompat(t, r, late[:len(late)/188/3*188]); err == nil {
		t.Fatal("an input that ends before the first sound frame converted without an error")
	}
}
