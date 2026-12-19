package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRecording is a recording of hand-built packets (recording_anchor_test.go): tables, a sound
// PES and the picture's PES at 10 s, in one segment of 4 s.
func fakeRecording() (Probe, []RecordingSegment, []byte) {
	data := start(-1, 10*ptsHz, 10*ptsHz-3600)
	pr := recordingProbe()
	pr.Streams[0].PID, pr.Streams[1].PID = videoPID, audioPID
	return pr, []RecordingSegment{{Offset: 0, End: int64(len(data)), At: 0, Duration: 4 * time.Second}}, data
}

// countingFeed hands data and counts the readers that are open.
func countingFeed(data []byte, open *atomic.Int64) Feeder {
	return func(_ context.Context, off, n int64) (io.ReadCloser, error) {
		open.Add(1)
		return &closeCounter{Reader: bytes.NewReader(data[off : off+n]), open: open}, nil
	}
}

type closeCounter struct {
	io.Reader
	open   *atomic.Int64
	closed atomic.Bool
}

func (c *closeCounter) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.open.Add(-1)
	}
	return nil
}

// TestRecordingRunChild (K32-S-16): a run of a recording reads only its pipe: no path and no address
// in its arguments, the input format fixed and the pipe the only protocol; its environment is empty
// when it copies or encodes on the CPU and holds only the fixed list on a hardware backend; it works
// in its own empty folder below the cache; its open files are limited, its address space only when
// it copies the picture; its feeder ends with it.
func TestRecordingRunChild(t *testing.T) {
	t.Setenv("SLOUCHCAT_TMDB_API_KEY", "key-FAKE")
	t.Setenv("LIBVA_DRIVER_NAME", "iHD")
	for _, tc := range []struct {
		name    string
		backend Backend
		target  Target
		env     string
		as      string
	}{
		{"copy", BackendSoftware, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: -1}, "", "1048576"},
		{"software encode", BackendSoftware, Target{Mode: ModeTranscode, AudioStream: -1}, "", "unlimited"},
		{"vaapi encode", BackendVAAPI, Target{Mode: ModeTranscode, AudioStream: -1}, "LIBVA_DRIVER_NAME=iHD", "unlimited"},
		{"vaapi copy", BackendVAAPI, Target{Mode: ModeRemux, VideoCopy: true, AudioCopy: true, AudioStream: -1}, "", "1048576"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := filepath.Join(t.TempDir(), "report")
			r := fakeFFmpeg(t, `head -c 188 >/dev/null
{
echo "args=$*"
env
echo "dir=$(pwd)"
set -- * .[!.]*
echo "entries=$*"
echo "nofile=$(ulimit -n)"
echo "as=$(ulimit -v)"
} >`+report+`
cat >/dev/null
exit 1
`)
			work := filepath.Join(t.TempDir(), "transcode")
			m, err := NewManager(ManagerOptions{Runner: r, WorkDir: work, Caps: Capabilities{Backend: tc.backend, Encoders: []string{backendEncoder[tc.backend]}}})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			pr, segs, data := fakeRecording()
			p, err := NewRecordingPlan(pr, tc.target, segs)
			if err != nil {
				t.Fatal(err)
			}
			var open atomic.Int64
			s, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(data, &open), true, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.OpenSegment(context.Background(), 0); err == nil {
				t.Fatal("a segment of a failed run was delivered")
			}
			b, err := os.ReadFile(report)
			if err != nil {
				t.Fatal(err)
			}
			out := string(b)
			lines := strings.Split(out, "\n")
			args := strings.TrimPrefix(lines[0], "args=")
			// No path and no address: the only slash may name the hardware device of the backend.
			for _, a := range strings.Fields(args) {
				if strings.Contains(a, "://") || strings.HasPrefix(a, "file:") || strings.HasPrefix(a, "tcp:") || strings.HasPrefix(a, "udp:") ||
					strings.Contains(a, "/") && !strings.HasPrefix(a, "vaapi=va:/dev/dri/") {
					t.Errorf("argument %q names a path or an address: %s", a, args)
				}
			}
			for _, want := range []string{"-protocol_whitelist pipe ", "-f mpegts -i pipe:0 ", " seg%05d.m4s"} {
				if !strings.Contains(args+" ", want) {
					t.Errorf("argument list without %q: %s", want, args)
				}
			}
			var env []string
			for _, l := range lines[1:] {
				if strings.HasPrefix(l, "dir=") {
					break
				}
				if l != "" && !strings.HasPrefix(l, "PWD=") && !strings.HasPrefix(l, "SHLVL=") && !strings.HasPrefix(l, "_=") && !strings.HasPrefix(l, "OLDPWD=") {
					env = append(env, l)
				}
			}
			if want := slices.DeleteFunc([]string{tc.env}, func(s string) bool { return s == "" }); !slices.Equal(env, want) {
				t.Errorf("environment %q, want %q", env, want)
			}
			if !strings.Contains(out, "entries=* .[!.]*\n") {
				t.Errorf("working folder not empty:\n%s", out)
			}
			if !strings.Contains(out, "dir="+work+"/") {
				t.Errorf("working folder not below the cache:\n%s", out)
			}
			if !strings.Contains(out, "nofile=64\n") || !strings.Contains(out, "as="+tc.as+"\n") {
				t.Errorf("limits:\n%s", out)
			}
			m.Stop("rec1")
			waitOpen(t, &open)
		})
	}
}

// waitOpen waits until no reader of the feed is open.
func waitOpen(t *testing.T, open *atomic.Int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for open.Load() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d readers of the recording still open", open.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestRecordingFeederEndsWithTheRun: a run that hangs on its input (ffmpeg reads nothing more) is
// killed by Stop; its feeder, blocked writing into the pipe, ends with it and closes its reader.
// A run that ends by itself ends its feeder too.
func TestRecordingFeederEndsWithTheRun(t *testing.T) {
	r := fakeFFmpeg(t, `head -c 188 >/dev/null
exec sleep 60
`)
	m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, data := fakeRecording()
	big := append(slices.Clone(data), make([]byte, 4<<20)...) // more than a pipe holds
	segs[0].End = int64(len(big))
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	var open atomic.Int64
	s, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(big, &open), true, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := s.OpenSegment(ctx, 0); err == nil {
		t.Fatal("a segment was delivered")
	}
	if open.Load() != 1 {
		t.Fatalf("%d readers open while the run lives, want 1", open.Load())
	}
	begun := time.Now()
	m.Stop("rec1")
	waitOpen(t, &open)
	if d := time.Since(begun); d > 2*killGrace {
		t.Errorf("Stop took %v", d)
	}
	if _, err := s.OpenSegment(context.Background(), 0); !errors.Is(err, ErrClosed) {
		t.Errorf("after Stop: %v, want ErrClosed", err)
	}
}

// TestStartRefusesARecordingPlan: the library's Start never runs a recording, and StartRecording
// needs a recording's plan and feed.
func TestStartRefusesARecordingPlan(t *testing.T) {
	m, err := NewManager(ManagerOptions{Runner: Runner{FFmpegPath: "ffmpeg"}, WorkDir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, data := fakeRecording()
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(context.Background(), "a", Source{Probe: pr}, p, 0); err == nil {
		t.Error("Start ran a recording's plan")
	}
	var open atomic.Int64
	lib := p
	lib.Pieces = nil
	if _, err := m.StartRecording(context.Background(), "b", pr, lib, countingFeed(data, &open), true, 0, nil); err == nil {
		t.Error("StartRecording took a plan without pieces")
	}
	if _, err := m.StartRecording(context.Background(), "c", pr, p, nil, true, 0, nil); err == nil {
		t.Error("StartRecording took no feed")
	}
}

// TestRecordingEnv: the fixed list per backend, nothing for a copy or the CPU.
func TestRecordingEnv(t *testing.T) {
	get := func(k string) string {
		return map[string]string{"LIBVA_DRIVER_NAME": "iHD", "CUDA_VISIBLE_DEVICES": "0", "HOME": "/root"}[k]
	}
	for _, c := range []struct {
		b      Backend
		encode bool
		want   []string
	}{
		{BackendSoftware, true, []string{}},
		{BackendQSV, false, []string{}},
		{BackendQSV, true, []string{"LIBVA_DRIVER_NAME=iHD"}},
		{BackendNVENC, true, []string{"CUDA_VISIBLE_DEVICES=0"}},
	} {
		if got := recordingEnv(c.b, c.encode, get); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s encode %v: %q, want %q", c.b, c.encode, got, c.want)
		}
	}
}

// TestRecordingSharesTheBudget: the form Wandlung of a recording takes the one budget of the
// library's transcoder: while a library session holds it, a recording waits and is refused with
// ErrBusy, and the other way round; once one stops the other starts.
func TestRecordingSharesTheBudget(t *testing.T) {
	m, err := NewManager(ManagerOptions{
		Runner: Runner{FFmpegPath: fakeBinary(t, segmentScript(30, "0.1"))}, WorkDir: filepath.Join(t.TempDir(), "transcode"),
		Backend: BackendSoftware, Budget: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.admitWait = 200 * time.Millisecond
	src := videoSource("hevc", 1920, 1080, "", sec(120))
	libPlan := testPlan(t, src)
	pr, segs, data := fakeRecording()
	recPlan, err := NewRecordingPlan(pr, Target{Mode: ModeTranscode, AudioStream: -1}, segs)
	if err != nil {
		t.Fatal(err)
	}
	if m.cost(libPlan)+m.cost(recPlan) <= 3 || m.cost(libPlan) > 3 || m.cost(recPlan) > 3 {
		t.Fatalf("costs %v and %v: want each within the budget of 3, both together above it", m.cost(libPlan), m.cost(recPlan))
	}
	var open atomic.Int64
	if _, err := m.Start(context.Background(), "lib", src, libPlan, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StartRecording(context.Background(), "rec", pr, recPlan, countingFeed(data, &open), true, 0, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("recording beside the library's session: %v, want ErrBusy", err)
	}
	if open.Load() != 0 {
		t.Errorf("a refused recording keeps %d readers open", open.Load())
	}
	m.Stop("lib")
	if _, err := m.StartRecording(context.Background(), "rec", pr, recPlan, countingFeed(data, &open), true, 0, nil); err != nil {
		t.Fatalf("recording after the library's session: %v", err)
	}
	if _, err := m.Start(context.Background(), "lib2", src, libPlan, 0); !errors.Is(err, ErrBusy) {
		t.Errorf("library beside the recording: %v, want ErrBusy", err)
	}
	m.Stop("rec")
	waitOpen(t, &open)
}
