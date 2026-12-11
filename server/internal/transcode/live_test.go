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
		"compat h264":  LiveCompatArgs(LiveCompatInput{Video: "h264"}),
		"compat hevc":  LiveCompatArgs(LiveCompatInput{Video: "hevc"}),
		"compat mpeg2": LiveCompatArgs(LiveCompatInput{Video: "mpeg2"}),
		"compat sound": LiveCompatArgs(LiveCompatInput{}),
		"repack":       LiveRepackArgs(),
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
			if strings.Contains(a, "://") || strings.HasPrefix(a, "/") || strings.Contains(a, "file:") || strings.Contains(a, "http") {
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
	if j := strings.Join(LiveCompatArgs(LiveCompatInput{Video: "h264"}), " "); !strings.Contains(j, "-tag:v avc1") || !strings.Contains(j, "-c:v copy") ||
		!strings.Contains(j, "-c:a aac") || !strings.Contains(j, "-ac 2") || strings.Contains(j, "frag_duration") {
		t.Errorf("compat h264: %s", j)
	}
	if j := strings.Join(LiveCompatArgs(LiveCompatInput{Video: "hevc"}), " "); !strings.Contains(j, "-tag:v hvc1") {
		t.Errorf("compat hevc: %s", j)
	}
	if j := strings.Join(LiveCompatArgs(LiveCompatInput{}), " "); strings.Contains(j, "-tag:v") || !strings.Contains(j, "frag_duration=2000000") {
		t.Errorf("compat sound only: %s", j)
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
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}
