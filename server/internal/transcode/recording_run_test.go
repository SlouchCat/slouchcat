package transcode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	return func(_ context.Context, off, n int64) (FeedReader, error) {
		open.Add(1)
		return &closeCounter{Reader: bytes.NewReader(data[off : off+n]), open: open}, nil
	}
}

type closeCounter struct {
	*bytes.Reader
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
		Runner: Runner{FFmpegPath: fakeBinary(t, segmentScript(1, "30"))}, WorkDir: filepath.Join(t.TempDir(), "transcode"),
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

// TestRecordingArgsStayBelowArgMax (S-1): a run of a section of 12 h without a seam covers at most
// maxRunSegments segments, so no argument reaches Linux's limit of a single argument (128 KiB) and
// the whole list stays far below the limit of all of them; from the start and from the middle, with
// the anchor a tick before the wrap, copying and encoding.
func TestRecordingArgsStayBelowArgMax(t *testing.T) {
	const n = 12 * 3600 / 4
	a, err := readAnchor(start(-1, 10*ptsHz, -1))
	if err != nil {
		t.Fatal(err)
	}
	a.pts = ptsWrap - 1
	pr := recordingProbe()
	pr.Streams[0].PID, pr.Streams[1].PID = videoPID, audioPID
	for _, target := range []Target{remuxTarget, {Mode: ModeTranscode, AudioStream: -1}} {
		p, err := NewRecordingPlan(pr, target, segs(0, n))
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range []int{0, n / 2, n - 3} {
			stop := runStop(p, i, maxRunSegments)
			if stop-i > maxRunSegments || stop <= i {
				t.Fatalf("%s from %d: stop %d", target.Mode, i, stop)
			}
			var cuts []time.Duration
			for k := i + 1; k < stop; k++ {
				cuts = append(cuts, p.Segments[k].Start-p.Segments[i].Start)
			}
			args, _, err := recordingArgs(Capabilities{Backend: BackendSoftware}, pr, p, i, stop, a, a.offset(p.Segments[i].Start), cuts)
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			for _, arg := range args {
				if len(arg) >= 128<<10 {
					t.Errorf("%s from %d: an argument of %d bytes", target.Mode, i, len(arg))
				}
				total += len(arg) + 1
			}
			if total >= 1<<20 {
				t.Errorf("%s from %d: %d bytes of arguments", target.Mode, i, total)
			}
		}
	}
}

// TestRecordingRunLimitsFollowTheArgs (S-3): the limits and the environment of a run follow what its
// arguments do. A probe without a picture while the tables at the entry point name one: the run of
// a transcode maps only the sound and encodes no picture, so it runs with an empty environment and
// below the address space limit.
func TestRecordingRunLimitsFollowTheArgs(t *testing.T) {
	t.Setenv("LIBVA_DRIVER_NAME", "iHD")
	report := filepath.Join(t.TempDir(), "report")
	r := fakeFFmpeg(t, `head -c 188 >/dev/null
{
echo "args=$*"
env
echo "as=$(ulimit -v)"
} >`+report+`
cat >/dev/null
exit 1
`)
	m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode"),
		Caps: Capabilities{Backend: BackendVAAPI, Encoders: []string{backendEncoder[BackendVAAPI]}}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, data := fakeRecording()
	pr.Streams = pr.Streams[1:] // the probe saw no picture
	p, err := NewRecordingPlan(pr, Target{Mode: ModeTranscode, AudioStream: -1}, segs)
	if err != nil {
		t.Fatal(err)
	}
	var open atomic.Int64
	s, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(data, &open), true, 0, os.Getenv)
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
	if !strings.Contains(out, " -map 0:i:"+strconv.Itoa(audioPID)+" ") || strings.Count(out, "-map 0:i:") != 1 {
		t.Errorf("maps:\n%s", out)
	}
	if strings.Contains(out, "LIBVA_DRIVER_NAME") {
		t.Errorf("a run without a picture to encode got the hardware environment:\n%s", out)
	}
	if !strings.Contains(out, "as=1048576\n") {
		t.Errorf("a run that encodes no picture runs without the address space limit:\n%s", out)
	}
	m.Stop("rec1")
	waitOpen(t, &open)
}

// TestRecordingStartFailureCountsAndBacksOff (S-4): a start that fails before ffmpeg runs (the
// entry point's picture carries no timestamp) counts as a failed run from its segment: after
// maxFailures the session answers without reading the feed again.
func TestRecordingStartFailureCountsAndBacksOff(t *testing.T) {
	r := fakeFFmpeg(t, "cat >/dev/null\nexit 0\n")
	m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, good := fakeRecording()
	bad := start(-1, -1, -1) // the picture at the second entry point has no PTS
	data := append(slices.Clone(good), bad...)
	segs = append(segs, RecordingSegment{Offset: int64(len(good)), End: int64(len(data)), At: segs[0].Duration, Duration: 4 * time.Second})
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	var open, calls atomic.Int64
	feed := countingFeed(data, &open)
	counted := func(ctx context.Context, off, n int64) (FeedReader, error) {
		if off == segs[1].Offset {
			calls.Add(1)
		}
		return feed(ctx, off, n)
	}
	m.runSegments = 1 // the first run ends before the second entry point
	s, err := m.StartRecording(context.Background(), "rec1", pr, p, counted, true, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 * maxFailures {
		if _, err := s.OpenSegment(context.Background(), 1); err == nil {
			t.Fatal("a segment without an anchor was delivered")
		}
	}
	if n := calls.Load(); n != maxFailures {
		t.Errorf("the feed of segment 1 was opened %d times, want %d", n, maxFailures)
	}
	m.Stop("rec1")
	waitOpen(t, &open)
}

// hangingReader blocks every read until it is closed, as a store that hangs.
type hangingReader struct {
	once    sync.Once
	closed  chan struct{}
	reading chan struct{}
}

func (h *hangingReader) Read([]byte) (int, error) {
	select {
	case h.reading <- struct{}{}:
	default:
	}
	<-h.closed
	return 0, io.ErrClosedPipe
}

func (h *hangingReader) ReadAt(b []byte, _ int64) (int, error) { return h.Read(b) }

func (h *hangingReader) Close() error {
	h.once.Do(func() { close(h.closed) })
	return nil
}

// TestRecordingFeedHangDoesNotBlockStop (S-4): the anchor is read without the session's lock, so a
// store that hangs holds up neither Stop nor the session: Stop returns at once, the start ends with
// ErrClosed and the reader is closed.
func TestRecordingFeedHangDoesNotBlockStop(t *testing.T) {
	m, err := NewManager(ManagerOptions{Runner: Runner{FFmpegPath: "ffmpeg"}, WorkDir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, _ := fakeRecording()
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	h := &hangingReader{closed: make(chan struct{}), reading: make(chan struct{}, 1)}
	feed := func(context.Context, int64, int64) (FeedReader, error) { return h, nil }
	started := make(chan error, 1)
	go func() {
		_, err := m.StartRecording(context.Background(), "rec1", pr, p, feed, true, 0, nil)
		started <- err
	}()
	<-h.reading
	stopped := make(chan struct{})
	go func() {
		m.Stop("rec1")
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(killGrace):
		t.Fatal("Stop waits for a store that hangs")
	}
	select {
	case err := <-started:
		if !errors.Is(err, ErrClosed) {
			t.Errorf("start: %v, want ErrClosed", err)
		}
	case <-time.After(killGrace):
		t.Fatal("the start waits for a store that hangs")
	}
	select {
	case <-h.closed:
	default:
		t.Error("the reader of a stopped start is still open")
	}
}

// TestRecordingRunNeverPublishesBeyondItsStop (S-2): a run whose list names the segment at its
// stop (the first of the next section here) publishes neither that segment nor the next
// section's init segment from it: the file is dropped and the run ends.
func TestRecordingRunNeverPublishesBeyondItsStop(t *testing.T) {
	r := fakeFFmpeg(t, `cat >/dev/null
printf '\0\0\0\010ftyp\0\0\0\010moov\0\0\0\010moof\0\0\0\011mdatX' > seg00000.m4s
echo seg00000.m4s >> list.txt
printf '\0\0\0\010moof\0\0\0\011mdatX' > seg00001.m4s
echo seg00001.m4s >> list.txt
exec sleep 60
`)
	m, err := NewManager(ManagerOptions{Runner: r, WorkDir: filepath.Join(t.TempDir(), "transcode")})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pr, segs, data := fakeRecording()
	n := int64(len(data))
	data = append(slices.Clone(data), data...)
	segs = append(segs, RecordingSegment{Offset: n, End: 2 * n, At: segs[0].Duration, Duration: 4 * time.Second, Seam: true})
	p, err := NewRecordingPlan(pr, remuxTarget, segs)
	if err != nil {
		t.Fatal(err)
	}
	var open atomic.Int64
	s, err := m.StartRecording(context.Background(), "rec1", pr, p, countingFeed(data, &open), true, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	read := reader(t)
	read(s.OpenSegment(context.Background(), 0))
	deadline := time.Now().Add(killGrace + 3*time.Second)
	for {
		s.mu.Lock()
		live := len(s.live)
		s.mu.Unlock()
		if live == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run that ran past its stop still runs")
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	done1, init1 := s.done[1], s.inits[1]
	s.mu.Unlock()
	if done1 || init1 {
		t.Errorf("segment 1 published %v, init of section 1 %v: want neither", done1, init1)
	}
	if _, err := os.Stat(s.segmentPath(1)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("segment 1 in the session: %v", err)
	}
	m.Stop("rec1")
	waitOpen(t, &open)
}

// waitIdle waits until no run of s is alive.
func waitIdle(t *testing.T, s *Session) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s.mu.Lock()
		live := len(s.live)
		s.mu.Unlock()
		if live == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a run is still alive")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestRecordingRunReleasesItsContext (H-3, H-5): ffmpeg that ends before the end of its input
// (it reads one packet of a feed larger than a pipe holds) and one that reads it all: each run
// ends, its feeder closes the reader, and its context is released with it, run after run.
func TestRecordingRunReleasesItsContext(t *testing.T) {
	for _, c := range []struct{ name, script string }{
		{"ends early", "head -c 188 >/dev/null\nexit 0\n"},
		{"reads all", "cat >/dev/null\nexit 0\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, err := NewManager(ManagerOptions{Runner: fakeFFmpeg(t, c.script), WorkDir: filepath.Join(t.TempDir(), "transcode")})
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
			feed := countingFeed(big, &open)
			var mu sync.Mutex
			var ctxs []context.Context
			s, err := m.StartRecording(context.Background(), "rec1", pr, p, func(ctx context.Context, off, n int64) (FeedReader, error) {
				mu.Lock()
				ctxs = append(ctxs, ctx)
				mu.Unlock()
				return feed(ctx, off, n)
			}, true, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			for range maxFailures {
				waitIdle(t, s)
				s.mu.Lock()
				s.missing = map[int]bool{} // let the next request start another run
				s.mu.Unlock()
				_, _ = s.OpenSegment(context.Background(), 0)
			}
			waitIdle(t, s)
			waitOpen(t, &open)
			mu.Lock()
			defer mu.Unlock()
			if len(ctxs) < 2 {
				t.Fatalf("%d runs", len(ctxs))
			}
			for i, ctx := range ctxs {
				if ctx.Err() == nil {
					t.Errorf("the context of run %d lives on after the run", i)
				}
			}
		})
	}
}
