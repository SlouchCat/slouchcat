package transcode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// Live TV transcodes (concept 28, architecture T-13, T-15, T-27, 7.2 to 7.5 and 10.8; security
// 6.1 to 6.5). One ffmpeg per live session that needs one, TS in on stdin, TS out on stdout, never
// a file or a network address. Every start goes through the containment (package contain): a
// host without it runs no live ffmpeg at all (E-28-04 (b)), and Start says so with
// ErrContainment. The argument lists hold only numbers and values of fixed lists, never a value
// of the source (liveArgs, TestLiveArgumentsMatchTheAllowList).

// ErrContainment is returned when live ffmpeg cannot run contained: no transcode and no probe for
// live TV; the original path without ffmpeg stays (04 10.8). A *ContainmentError says why.
var ErrContainment = errors.New("live ffmpeg containment not available")

// ContainmentError is ErrContainment with the part of the containment that is missing.
type ContainmentError struct {
	Part   contain.Part
	Detail string
}

func (e *ContainmentError) Error() string {
	return "live ffmpeg containment not available: " + string(e.Part) + ": " + e.Detail
}

func (e *ContainmentError) Unwrap() error { return ErrContainment }

// Containment reason codes of the contract (LiveContainmentState.reason, LA-01).
const (
	ContainmentLandlockMissing = "landlock_missing"
	ContainmentSeccompMissing  = "seccomp_missing"
	ContainmentNoNewPrivs      = "no_new_privs_missing"
	ContainmentPlatform        = "platform_unsupported"
	ContainmentFFmpegMissing   = "ffmpeg_missing"
	ContainmentFFmpegRefused   = "ffmpeg_refused" // ffmpeg started but died inside the containment
	ContainmentLauncher        = "launcher_failed"
)

// ContainmentReason maps a containment status to its stable code; "" when it is available.
func ContainmentReason(st contain.Status) string {
	if st.Available {
		return ""
	}
	switch st.Reason {
	case contain.PartLandlock:
		return ContainmentLandlockMissing
	case contain.PartSeccomp, contain.PartSelfCheck:
		return ContainmentSeccompMissing
	case contain.PartNoNewPrivs:
		return ContainmentNoNewPrivs
	case contain.PartPlatform:
		return ContainmentPlatform
	case contain.PartFFmpeg:
		return ContainmentFFmpegMissing
	case contain.PartTarget:
		return ContainmentFFmpegRefused
	default:
		return ContainmentLauncher
	}
}

// Handover reasons: a run ends at a source keyframe and the next run of the same session starts
// there with the same reservation and the same input (04 7.5).
var (
	// ErrSourceWrap: the 33-bit clock of the source wrapped; no run goes across it.
	ErrSourceWrap = errors.New("live: source clock wrapped")
	// ErrRunRenewal: the run reached its renewal time before the 24-hour limit.
	ErrRunRenewal = errors.New("live: run renewal before the 24-hour limit")
	// ErrNewSection: the stream changed its tracks, codecs or picture parameters; the session
	// decides again before the next run (T-6).
	ErrNewSection = errors.New("live: new section")
	// ErrMaxRuntime: the run was killed at the 24-hour limit (no keyframe came for the handover).
	ErrMaxRuntime = errors.New("live: run reached the 24-hour limit")
)

// HandoverError is returned by a LiveInput instead of packets when the run must end before them;
// the input keeps them for the next run.
type HandoverError struct{ Reason error }

func (e *HandoverError) Error() string { return "live handover: " + e.Reason.Error() }
func (e *HandoverError) Unwrap() error { return e.Reason }

// LiveInput feeds whole TS packets to a live ffmpeg. The input belongs to the session and
// survives the run: after a HandoverError the next run reads on from the kept packets (with the
// tables first). HubInput reads a hub.Reader. Not used concurrently.
type LiveInput interface {
	// Next returns the next packets; they stay valid until the next call. With cut set it stops
	// before the next entry point with a HandoverError (ErrRunRenewal) instead.
	Next(ctx context.Context, cut bool) ([]byte, error)
}

const (
	// liveMaxRuntime is the longest run of a live ffmpeg (04 7.5, 14.7). liveRenewLead is how
	// long before it the run hands over at the next keyframe.
	liveMaxRuntime = 24 * time.Hour
	liveRenewLead  = time.Minute
	// liveAddressSpace is RLIMIT_AS of a software live transcode (security 6.3: 2 GiB); the
	// hardware backends run without one until M-25 shows that QSV and NVENC bear it.
	liveAddressSpace = 2 << 30
	// liveThreads is the -threads of a live encode (no RLIMIT_NPROC, RT-16).
	liveThreads = 4
	// liveKeyframeSeconds is the keyframe interval of a live encode: the 2-second grid of the
	// Go segmenter (05 3.6).
	liveKeyframeSeconds = 2
	// liveProbeTimeout and liveProbeBytes bound a probe (security 6.5).
	liveProbeTimeout = 10 * time.Second
	liveProbeBytes   = 2 << 20
	// liveCopyProbeBytes and liveCopyAnalyze are the analysis of a run that copies the video and
	// converts only the sound: the stored parameters describe the stream (05 5.1 row 7), the
	// demuxer needs no more than the first audio frames.
	liveCopyProbeBytes = 32 << 10
	liveCopyAnalyze    = 500_000
)

// LiveOptions configures live transcodes.
type LiveOptions struct {
	Self      string // absolute path of the server binary (os.Executable), the launcher
	FFmpeg    string
	FFprobe   string
	DenyProbe string       // <config>/secret.key, must not open inside the containment
	Caps      Capabilities // backend and tonemapper of the Manager
	// Containment is the result of contain.Check at server start. Without it no live ffmpeg
	// starts; there is no switch to start one anyway.
	Containment contain.Status
	Log         *slog.Logger
}

// Live starts and tracks the live ffmpeg processes of the server.
type Live struct {
	o      LiveOptions
	log    *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc

	maxRuntime time.Duration // liveMaxRuntime; tests shorten it
	renewLead  time.Duration

	mu     sync.Mutex
	procs  map[*LiveProcess]struct{}
	closed bool
	wg     sync.WaitGroup
}

// NewLive returns the live transcoder.
func NewLive(o LiveOptions) *Live {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if !o.Containment.Available {
		log.Warn("live transcode off: containment not available", "reason", ContainmentReason(o.Containment),
			"detail", sanitizeLine(o.Containment.Detail))
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Live{o: o, log: log, ctx: ctx, cancel: cancel, maxRuntime: liveMaxRuntime, renewLead: liveRenewLead,
		procs: map[*LiveProcess]struct{}{}}
}

// Containment returns the status the server checked at its start.
func (l *Live) Containment() contain.Status { return l.o.Containment }

// Available reports whether live transcodes and probes can run (containment in force).
func (l *Live) Available() bool { return l.o.Containment.Available }

func (l *Live) containmentErr() error {
	return &ContainmentError{Part: l.o.Containment.Reason, Detail: l.o.Containment.Detail}
}

// spec returns the containment of one live start of the binary bin.
func (l *Live) spec(bin string, args []string) contain.Spec {
	s := contain.Spec{Profile: contain.ProfileTranscode, FFmpeg: bin, Args: args, DenyProbe: l.o.DenyProbe}
	if l.o.Caps.Backend == BackendSoftware || l.o.Caps.Backend == "" {
		s.AddressSpace = liveAddressSpace
	}
	return s
}

// Running returns how many live ffmpeg processes run.
func (l *Live) Running() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.procs)
}

// Reconcile stops every process whose owner is no longer alive and logs it; the live service
// calls it once a minute (04 9 «Verwaiste Prozesse», AK-L-030). It returns how many it stopped.
func (l *Live) Reconcile(alive func(owner string) bool) int {
	l.mu.Lock()
	var orphans []*LiveProcess
	for p := range l.procs {
		if !alive(p.owner) {
			orphans = append(orphans, p)
		}
	}
	l.mu.Unlock()
	for _, p := range orphans {
		l.log.Warn("live ffmpeg without owner stopped", "session", p.owner, "pid", p.PID())
		p.Stop()
	}
	return len(orphans)
}

// Close stops every live ffmpeg and waits for them (server shutdown).
func (l *Live) Close() {
	l.mu.Lock()
	l.closed = true
	procs := make([]*LiveProcess, 0, len(l.procs))
	for p := range l.procs {
		procs = append(procs, p)
	}
	l.mu.Unlock()
	l.cancel()
	for _, p := range procs {
		p.Stop()
	}
	l.wg.Wait()
}

// LiveProcess is one run of a live ffmpeg: it reads its input from the session's LiveInput and
// writes TS that the session's segmenter reads with Read.
type LiveProcess struct {
	l      *Live
	owner  string
	cmd    *exec.Cmd
	out    *os.File // read end of stdout
	outEnd sync.Once
	ctx    context.Context
	cancel context.CancelFunc
	stderr *tailWriter

	restart chan struct{} // closed on a handover
	done    chan struct{} // closed when ffmpeg exited and the feeder stopped

	mu     sync.Mutex
	reason error // why the run ended (handover reason, input error, limit)
	err    error // result of the process
}

// Start starts the live ffmpeg of the session owner for target t, fed from in. The run ends at a
// handover (Restart), when Stop is called, when the input ends, at the 24-hour limit or when
// ffmpeg fails. Without containment it returns ErrContainment and starts nothing.
func (l *Live) Start(owner string, t LiveTarget, in LiveInput) (*LiveProcess, error) {
	if !validID.MatchString(owner) {
		return nil, fmt.Errorf("invalid live session id %q", owner)
	}
	if !l.Available() {
		return nil, l.containmentErr()
	}
	args, err := liveArgs(l.o.Caps, t)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, ErrClosed
	}
	l.mu.Unlock()

	ctx, cancel := context.WithCancel(l.ctx)
	cmd, err := contain.Command(ctx, l.o.Self, l.spec(l.o.FFmpeg, args))
	if err != nil {
		cancel()
		return nil, err
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("live ffmpeg stdin: %w", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = inR.Close()
		_ = inW.Close()
		return nil, fmt.Errorf("live ffmpeg stdout: %w", err)
	}
	p := &LiveProcess{l: l, owner: owner, cmd: cmd, out: outR, ctx: ctx, cancel: cancel, stderr: &tailWriter{},
		restart: make(chan struct{}), done: make(chan struct{})}
	cmd.Stdin, cmd.Stdout = inR, outW
	// stderr stays a pipe: with RLIMIT_FSIZE 0 a write to a file would fail (contain.Run).
	cmd.Stderr = p.stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killGrace
	err = startProcess(cmd)
	_ = inR.Close()
	_ = outW.Close()
	if err != nil {
		cancel()
		_ = inW.Close()
		_ = outR.Close()
		return nil, fmt.Errorf("start live ffmpeg: %w", err)
	}
	deprioritize(cmd.Process.Pid, l.log)

	l.mu.Lock()
	l.procs[p] = struct{}{}
	l.mu.Unlock()
	l.wg.Add(1)
	feeding := make(chan struct{})
	go p.feed(in, inW, feeding)
	go p.wait(feeding)
	l.log.Info("live ffmpeg started", "session", owner, "pid", cmd.Process.Pid, "video_copy", t.VideoCopy,
		"deinterlace", t.Deinterlace, "backend", l.o.Caps.Backend)
	return p, nil
}

// feed copies the input to ffmpeg's stdin until the input hands over or ends, the run must
// renew or the process ends. A panic of the input ends this run only (architecture 10.8).
func (p *LiveProcess) feed(in LiveInput, stdin *os.File, feeding chan<- struct{}) {
	defer close(feeding)
	defer func() { _ = stdin.Close() }() // ffmpeg drains its input and ends
	defer func() {
		if v := recover(); v != nil {
			p.l.log.Error("live ffmpeg feeder panicked", "session", p.owner, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			p.setReason(fmt.Errorf("live input panicked: %v", v))
			p.cancel()
		}
	}()
	start := time.Now()
	renewAt := start.Add(p.l.maxRuntime - p.l.renewLead)
	hard := time.AfterFunc(p.l.maxRuntime, func() {
		p.setReason(ErrMaxRuntime)
		p.cancel()
	})
	defer hard.Stop()
	for {
		data, err := in.Next(p.ctx, !time.Now().Before(renewAt))
		if err != nil {
			var h *HandoverError
			if errors.As(err, &h) {
				p.setReason(h.Reason)
				close(p.restart)
			} else if p.ctx.Err() == nil {
				p.setReason(err)
			}
			return
		}
		if _, err := stdin.Write(data); err != nil {
			return // ffmpeg is gone; wait reports why
		}
	}
}

// wait reaps ffmpeg, then waits for the feeder and unregisters the run.
func (p *LiveProcess) wait(feeding <-chan struct{}) {
	defer p.l.wg.Done()
	err := p.cmd.Wait()
	stopped := p.ctx.Err() != nil // Stop, Close or the 24-hour limit, before the cancel below
	p.cancel()                    // the feeder stops waiting for input
	<-feeding
	err = p.classify(err, stopped)
	p.mu.Lock()
	p.err = err
	p.mu.Unlock()
	p.l.mu.Lock()
	delete(p.l.procs, p)
	p.l.mu.Unlock()
	switch {
	case err == nil || stopped:
	case isHandover(p.Reason()):
		// The feeder ended the run at a source keyframe and closed its input: ffmpeg may end
		// with an error there, and the next run follows.
		p.l.log.Debug("live ffmpeg ended at a handover", "session", p.owner, "reason", p.Reason(), "err", err)
	default:
		p.l.log.Warn("live ffmpeg failed", "session", p.owner, "err", err)
	}
	close(p.done)
}

// classify turns the result of Wait into the run's error: nil for a normal end and a stop, a
// *ContainmentError when the launcher refused, else the exit code or the signal. The error output
// of ffmpeg stays out of it, also cleaned: it may name the source (architecture 10.4, AK-L-248).
func (p *LiveProcess) classify(err error, stopped bool) error {
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	tail := p.stderr.String()
	if part, detail, ok := contain.ParseAbort([]byte(tail)); ok && exit.ExitCode() == contain.ExitAbort {
		p.l.log.Error("live ffmpeg refused by the containment", "session", p.owner, "part", part, "detail", sanitizeLine(detail))
		return &ContainmentError{Part: part, Detail: detail}
	}
	if stopped {
		return nil // stopped on purpose (Stop, Close, the 24-hour limit)
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return fmt.Errorf("live ffmpeg killed by %s", ws.Signal())
	}
	return fmt.Errorf("live ffmpeg exit %d", exit.ExitCode())
}

// isHandover reports whether reason ends a run at a source keyframe for the next one.
func isHandover(reason error) bool {
	return errors.Is(reason, ErrSourceWrap) || errors.Is(reason, ErrRunRenewal) || errors.Is(reason, ErrNewSection)
}

func (p *LiveProcess) setReason(err error) {
	p.mu.Lock()
	if p.reason == nil {
		p.reason = err
	}
	p.mu.Unlock()
}

// PID returns the process ID of ffmpeg (the launcher replaced itself, the PID stays).
func (p *LiveProcess) PID() int { return p.cmd.Process.Pid }

// Read reads the TS ffmpeg writes; io.EOF after the run ended and its output was read. The read
// end of stdout closes with the first error, so a run that ends by itself and is read to its end
// leaves no descriptor behind, also without Stop.
func (p *LiveProcess) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if err != nil {
		p.closeOut()
	}
	return n, err
}

func (p *LiveProcess) closeOut() { p.outEnd.Do(func() { _ = p.out.Close() }) }

// Restart is closed when the run hands over (ErrSourceWrap, ErrRunRenewal, ErrNewSection): the
// owner starts the next run with the same input and reservation; this run drains its output and
// ends by itself.
func (p *LiveProcess) Restart() <-chan struct{} { return p.restart }

// Done is closed when ffmpeg has exited.
func (p *LiveProcess) Done() <-chan struct{} { return p.done }

// Reason returns why the run ended or is ending: a handover reason, ErrMaxRuntime, the input's
// error, or nil (stopped, or still running).
func (p *LiveProcess) Reason() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reason
}

// Wait waits for the end of the run and returns its error (nil after a normal end or a stop; a
// *ContainmentError when the launcher refused).
func (p *LiveProcess) Wait() error {
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// Stop ends ffmpeg (SIGTERM, SIGKILL after 2 s), waits for it and closes the output.
func (p *LiveProcess) Stop() {
	p.cancel()
	<-p.done
	p.closeOut()
}

// LiveVideo describes the video of a channel from its tables and its probe; only values of fixed
// lists and numbers.
type LiveVideo struct {
	Codec        string // mpegts codec names: h264, hevc, mpeg2video, mpeg1video
	Width        int
	Height       int
	Interlaced   bool
	FrameRateNum int // 0 = unknown
	FrameRateDen int
	PixFmt       string // one of livePixFmts, "" = unknown (8-bit 4:2:0)
	HDR          bool   // PQ or HLG
}

// LiveTarget is the output of one live run. The live decision (internal/live) builds it.
type LiveTarget struct {
	VideoPID uint16
	Video    LiveVideo
	// VideoCopy keeps the video (audio transcode); otherwise it is encoded to H.264 at Width ×
	// Height with at most VideoBitrate bit/s.
	VideoCopy    bool
	Width        int
	Height       int
	VideoBitrate int
	Deinterlace  bool // T-15
	Tonemap      bool // HDR source on a device without HDR
	// AudioPID is the audio track (0 = the channel has none). AudioCopy keeps it; else it is
	// encoded to AAC with AudioChannels (0 = stereo).
	AudioPID      uint16
	AudioCodec    string // source codec, mpegts names
	AudioCopy     bool
	AudioChannels int
	// FullProbe analyzes as much as a run that encodes the picture (liveProbeBytes) also when the
	// video is copied: the second try of a run that ended before its first output, and a run that
	// reads a recording from disk, where the analysis waits for nothing.
	FullProbe bool
}

// Fixed lists of the live argument lists (security 6.1).
var (
	liveVideoCodecs = []string{"h264", "hevc", "mpeg2video", "mpeg1video"}
	liveAudioCodecs = []string{"aac", "aac_latm", "mp2", "ac3", "eac3", "mp3"}
	livePixFmts     = []string{"yuv420p", "yuvj420p", "yuv420p10le", "yuv422p", "yuv422p10le", "yuv444p", "nv12", "p010le"}
)

const (
	minPID = 0x10
	maxPID = 0x1FFE
)

// validate checks that t holds only numbers in range and values of the fixed lists.
func (t LiveTarget) validate() error {
	if t.VideoPID < minPID || t.VideoPID > maxPID {
		return fmt.Errorf("video PID %d out of range", t.VideoPID)
	}
	if t.AudioPID != 0 && (t.AudioPID < minPID || t.AudioPID > maxPID || t.AudioPID == t.VideoPID) {
		return fmt.Errorf("audio PID %d out of range", t.AudioPID)
	}
	if !slices.Contains(liveVideoCodecs, t.Video.Codec) {
		return fmt.Errorf("video codec %q not in the list", t.Video.Codec)
	}
	if t.Video.PixFmt != "" && !slices.Contains(livePixFmts, t.Video.PixFmt) {
		return fmt.Errorf("pixel format %q not in the list", t.Video.PixFmt)
	}
	if t.AudioPID != 0 && !slices.Contains(liveAudioCodecs, t.AudioCodec) {
		return fmt.Errorf("audio codec %q not in the list", t.AudioCodec)
	}
	if t.Video.FrameRateNum < 0 || t.Video.FrameRateDen < 0 || t.Video.FrameRateNum > 1000*max(t.Video.FrameRateDen, 1) {
		return errors.New("frame rate out of range")
	}
	if t.AudioChannels != 0 && t.AudioChannels != 2 && t.AudioChannels != 6 && t.AudioChannels != 8 {
		return fmt.Errorf("audio channels %d not 2, 6 or 8", t.AudioChannels)
	}
	switch {
	case t.VideoCopy && (t.Deinterlace || t.Tonemap):
		return errors.New("a copied video is neither deinterlaced nor tonemapped")
	case t.VideoCopy && t.AudioCopy:
		return errors.New("nothing to transcode: the original path needs no ffmpeg")
	case !t.VideoCopy && (t.Width < 16 || t.Height < 16 || t.Width > 7680 || t.Height > 4320 || t.Width%2 != 0 || t.Height%2 != 0):
		return fmt.Errorf("output size %dx%d out of range", t.Width, t.Height)
	case !t.VideoCopy && (t.VideoBitrate < 100_000 || t.VideoBitrate > 100_000_000):
		return fmt.Errorf("video bit rate %d out of range", t.VideoBitrate)
	}
	return nil
}

// stream is the video of t as the shared video chain reads it (only fixed values).
func (t LiveTarget) stream() Stream {
	s := Stream{Type: "video", Codec: t.Video.Codec, Width: t.Video.Width, Height: t.Video.Height, PixFmt: t.Video.PixFmt}
	if t.Video.FrameRateNum > 0 && t.Video.FrameRateDen > 0 {
		s.FrameRate = float64(t.Video.FrameRateNum) / float64(t.Video.FrameRateDen)
	}
	if t.Video.HDR {
		s.ColorTransfer = "smpte2084"
	}
	return s
}

// LiveCost is the admission cost of the live run t on backend caps (04 7.1, 14.7): 0.25 for an
// audio transcode with copied video, else what a file transcode to the same output costs (2, 1.5
// up to 720 lines, 3 from a 4K source, 5 above 1080 lines, 6 for HDR tonemapped on the CPU).
// Interlacing adds nothing until M-8 measures it.
func LiveCost(caps Capabilities, t LiveTarget) float64 {
	if t.VideoCopy {
		return LiveCostAudio
	}
	v := t.stream()
	switch {
	case t.Tonemap && !caps.HWTonemap:
		return costHDRCPU
	case t.Height > defaultMaxHeight:
		return cost2160p
	case is4K(v) && t.Tonemap:
		return cost4KHDR
	case is4K(v):
		return cost4KSDR
	case t.Height <= 720:
		return costHDSmallOut
	default:
		return costHD
	}
}

// liveKeyframes forces a keyframe at the first frame and then every liveKeyframeSeconds of
// output time (the timestamps are the source's, -copyts).
var liveKeyframes = "expr:if(isnan(prev_forced_t),1,gte(t,prev_forced_t+" + strconv.Itoa(liveKeyframeSeconds) + "))"

// liveArgs builds the argument list of a live run: the shared video chain of the backend
// (videoPipeline, with the deinterlacer of T-15), the AAC rules of file playback, TS from pipe:0
// to pipe:1 with the source timestamps (-copyts), the PIDs as stream ids.
func liveArgs(caps Capabilities, t LiveTarget) ([]string, error) {
	if err := t.validate(); err != nil {
		return nil, fmt.Errorf("live target: %w", err)
	}
	args := []string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", "error",
		"-protocol_whitelist", "pipe", "-fflags", "+discardcorrupt", "-copyts"}
	var c chain
	if !t.VideoCopy {
		target := Target{Mode: ModeTranscode, Deinterlace: t.Deinterlace, Tonemap: t.Tonemap, Backend: caps.Backend, HWTonemap: caps.HWTonemap}
		c = videoPipeline(caps, t.stream(), Plan{Target: target, Width: t.Width, Height: t.Height, VideoBitrate: t.VideoBitrate})
		args = append(args, c.in...)
	}
	// The tables and the stored parameters describe the stream already: ffmpeg probes one second at
	// most, so a run starts without waiting five (04 7.5, Fall 4 of the benchmark). With the video
	// copied it probes 32 KiB (05 5.1 row 7: small analysis values), but not for AAC in LATM: the
	// demuxer names that codec only after more data (measured with ffmpeg 6.1: 256 KiB) and the run
	// would fail. FullProbe takes the whole analysis.
	probe, analyze := liveProbeBytes, 1_000_000
	if t.VideoCopy && !t.FullProbe && t.AudioCodec != "aac_latm" {
		probe, analyze = liveCopyProbeBytes, liveCopyAnalyze
	}
	args = append(args, "-probesize", strconv.Itoa(probe), "-analyzeduration", strconv.Itoa(analyze),
		"-f", "mpegts", "-i", "pipe:0",
		"-map", "0:i:"+strconv.Itoa(int(t.VideoPID)))
	if t.AudioPID != 0 {
		args = append(args, "-map", "0:i:"+strconv.Itoa(int(t.AudioPID)))
	}
	args = append(args, "-map_metadata", "-1", "-sn", "-dn")
	if t.VideoCopy {
		args = append(args, "-c:v", "copy")
	} else {
		if vf := c.filters(burnIn{}); len(vf) > 0 {
			args = append(args, "-vf", strings.Join(vf, ","))
		}
		args = append(args, c.enc...)
		args = append(args, "-force_key_frames", liveKeyframes, "-threads", strconv.Itoa(liveThreads))
	}
	if t.AudioPID != 0 {
		if t.AudioCopy {
			args = append(args, "-c:a", "copy")
		} else {
			channels := 2
			if t.AudioChannels > 2 {
				channels = t.AudioChannels
			}
			kbps := EncodeAudioBitrate("", channels) / 1000
			args = append(args, "-c:a", "aac", "-b:a", strconv.Itoa(kbps)+"k", "-ac", strconv.Itoa(channels))
		}
	}
	return append(args,
		"-max_muxing_queue_size", "1024",
		"-avoid_negative_ts", "disabled",
		"-muxdelay", "0", "-muxpreload", "0",
		"-mpegts_copyts", "1",
		"-flush_packets", "1",
		"-f", "mpegts", "pipe:1",
	), nil
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9 .,:;_()\[\]/+=-]`)

// sanitizeLine makes a line of ffmpeg's stderr fit for the log (architecture 10.4, AK-L-248: the
// error output never raw): printable ASCII without quotes, at most 160 characters.
func sanitizeLine(s string) string {
	s = unsafeChars.ReplaceAllString(s, "?")
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}
