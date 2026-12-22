package transcode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The runs of a recording (concept 32 sections 11.3 and 11.6, K32-S-16). A run reads the bytes of
// the file from the entry point of its first segment up to a fixed byte: the end of the last
// segment of its section known at its start. So every run ends at the next seam at the latest, and
// at the place up to which the recording was written when it started; ffmpeg never follows the end
// of the file. The bytes reach ffmpeg only over a pipe, from the session's Feeder: ffmpeg gets no
// path and no address, a fixed input format, the pipe as its only input protocol, an empty
// environment (but for the fixed list a hardware encoder needs), its run folder below the cache as
// working folder (empty at the start; the outputs have relative names) and the limits of the live
// calls (open files always; the address space only when the picture is copied, the decision of
// 15 Dec 2026). startRecordingFFmpeg is the only start of these runs; the library's startFFmpeg
// never runs one.

const (
	// recordingProbeSize and recordingAnalyze are ffmpeg's analysis of a run's input: long enough
	// for sound that begins late (assumption 5 of 19.3).
	recordingProbeSize = "5000000"
	recordingAnalyze   = "5000000"
	// cutChunk is how much of a boundary's bytes a run reads at a time for the picture's timestamp
	// (cutTime): the tables and the PES header lie at the entry point, so one read is the rule.
	cutChunk = 64 << 10
	// sectionDrift bounds how far the timestamps of an entry point may lie from the index's time,
	// measured from the first entry point of its section, for the run to keep the section's anchor
	// (all runs of a section then give a segment the same times). A larger difference is a jump of
	// the stream's time without a seam: the run takes its own entry point as anchor.
	sectionDrift = 2 * time.Second
	// maxRunSegments bounds the segments one run covers (Manager.runSegments). Its argument list
	// names every boundary twice (-force_key_frames, -segment_times), and Linux refuses a single
	// argument above 128 KiB (MAX_ARG_STRLEN): a section of 12 h without a seam has some 10 800
	// boundaries. A run that reaches its stop leaves the rest of the section to the next run, which
	// anchors on the same section and writes no new init segment.
	maxRunSegments = 150
	// segmentsFile and segmentsList are the relative output names of a run in its working folder.
	segmentsFile = "seg%05d.m4s"
	segmentsList = "list.txt"
)

// hardwareEnv is the fixed list of variables of the server's environment a run hands on to ffmpeg
// when it encodes the picture on a hardware backend; everything else stays out.
var hardwareEnv = map[Backend][]string{
	BackendNVENC: {"CUDA_VISIBLE_DEVICES", "NVIDIA_VISIBLE_DEVICES", "NVIDIA_DRIVER_CAPABILITIES"},
	BackendQSV:   {"LIBVA_DRIVER_NAME", "LIBVA_DRIVERS_PATH"},
	BackendVAAPI: {"LIBVA_DRIVER_NAME", "LIBVA_DRIVERS_PATH"},
}

// recordingEnv is the environment of a run: empty when it copies the picture or encodes on the CPU,
// else the variables of hardwareEnv the server has (getenv).
func recordingEnv(b Backend, encode bool, getenv func(string) string) []string {
	env := []string{} // not nil: nil would hand ffmpeg the server's environment
	if !encode {
		return env
	}
	for _, k := range hardwareEnv[b] {
		if v := getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// interlaced reports whether ffprobe's field order names an interlaced picture.
func interlaced(fieldOrder string) bool {
	switch fieldOrder {
	case "tt", "bb", "tb", "bt":
		return true
	}
	return false
}

// recordingArgs is the argument list of a run of a recording that writes the segments start up to
// stop-1 of plan (one section) into its working folder. ffmpeg reads MPEG-TS on pipe:0 without a
// seek and keeps the stream's timestamps (-copyts); -output_ts_offset (offset) puts the picture at
// the recording time of the index. Picture and sound are chosen by their PID in the tables at the
// entry point (the anchor): the sound of the target's track when the tables still name its PID,
// else the first sound. The sound is always encoded (NewRecordingPlan). An interlaced picture is
// decoded on the CPU and deinterlaced (bwdif, as the live conversion) before the backend's chain.
// cuts are the boundaries start+1..stop-1 as the time of their entry point's picture after the
// anchor's (runCuts): the segment muxer counts from the run's first picture, so every cut meets the
// picture of its entry point in every run. encode reports whether the run encodes the picture: the
// limits and the environment of the run follow it (K32-S-16).
func recordingArgs(caps Capabilities, pr Probe, p Plan, start, stop int, a recordingAnchor, offset time.Duration, cuts []time.Duration) (args []string, encode bool, err error) {
	if start < 0 || stop <= start || stop > len(p.Segments) {
		return nil, false, fmt.Errorf("segments %d..%d out of range (0..%d)", start, stop-1, len(p.Segments)-1)
	}
	if len(cuts) != stop-start-1 {
		return nil, false, fmt.Errorf("%d cuts for segments %d..%d", len(cuts), start, stop-1)
	}
	t := p.Target
	v, hasVideo := videoStream(pr)
	hasVideo = hasVideo && a.video != 0
	src, wantAudio := selectedAudio(pr, t)
	es, hasAudio := a.audio(uint16(src.PID)) //nolint:gosec // G115: a PID has 13 bits
	hasAudio = hasAudio && wantAudio
	encode = hasVideo && !t.VideoCopy
	deint := encode && v.InterlacedPicture()

	args = []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	var c chain
	if encode {
		vs := v
		if deint {
			// Decoded on the CPU for bwdif, which sends a frame per field.
			vs.Codec, vs.FrameRate = "", 2*v.FrameRate
		}
		c = videoPipeline(caps, vs, p)
		args = append(args, c.in...)
	}
	args = append(args, "-protocol_whitelist", "pipe", "-probesize", recordingProbeSize, "-analyzeduration", recordingAnalyze,
		"-f", "mpegts", "-i", "pipe:0")
	if hasVideo {
		args = append(args, "-map", "0:i:"+strconv.Itoa(int(a.video)))
	}
	if hasAudio {
		args = append(args, "-map", "0:i:"+strconv.Itoa(int(es.PID)))
	}
	if !hasVideo && !hasAudio {
		return nil, false, errors.New("recording: the tables at the entry point name neither picture nor sound")
	}
	args = append(args, "-map_metadata", "-1", "-map_chapters", "-1", "-dn", "-sn", "-copyts")
	switch {
	case hasVideo && t.VideoCopy:
		args = append(args, "-c:v", "copy")
		if t.VideoTag != "" {
			args = append(args, "-tag:v", t.VideoTag)
		}
	case encode:
		var vf []string
		if deint {
			vf = append(vf, liveDeinterlace)
		}
		vf = append(vf, c.filters(burnIn{})...)
		if len(vf) > 0 {
			args = append(args, "-vf", strings.Join(vf, ","))
		}
		// passthrough and the input's time base keep every frame at its own time: the default
		// constant frame rate would put the frames on a grid from 0 in steps of a frame, shift them
		// by up to half a frame and drop those before 0 (in the last minute before the 33-bit
		// overflow ffmpeg counts the time as negative).
		args = append(append(args, c.enc...), "-fps_mode", "passthrough", "-enc_time_base:v", "-1")
		// The encoder counts in the stream's time: the boundaries from the entry point's picture on,
		// a millisecond early so that the rounding to microseconds never misses the frame.
		base := time.Duration(a.pts) * time.Second / ptsHz
		var kf []string
		for _, c := range cuts {
			kf = append(kf, seconds6(base+c-time.Millisecond))
		}
		if len(kf) > 0 {
			args = append(args, "-force_key_frames", strings.Join(kf, ","))
		}
	}
	if hasAudio {
		channels := 2
		if t.AudioChannels > 0 {
			channels = min(t.AudioChannels, max(src.Channels, 2))
		}
		// ffmpeg's layouts of 3 and 7 channels have no AAC channel configuration of their own: the
		// head would describe them by a program config element. The next lower count has one.
		if channels == 3 || channels == 7 {
			channels--
		}
		kbps := EncodeAudioBitrate("", channels) / 1000
		if t.AudioBitrate > 0 {
			kbps = t.AudioBitrate
		}
		args = append(args, "-c:a", "aac", "-b:a", strconv.Itoa(kbps)+"k", "-ac", strconv.Itoa(channels))
	}
	args = append(args, "-output_ts_offset", seconds6(offset))
	// The segment muxer measures -segment_times from the first picture of the run.
	var times []string
	for _, c := range cuts {
		times = append(times, seconds6(c))
	}
	last := p.Duration - p.Segments[start].Start
	if len(cuts) > 0 {
		last = max(last, cuts[len(cuts)-1])
	}
	times = append(times, seconds6(last+time.Hour)) // never reached: no default 2-s cuts
	delta := transcodeCutDelta
	if !encode {
		delta = remuxCutDelta
	}
	return append(args,
		"-max_muxing_queue_size", "4096",
		"-avoid_negative_ts", "disabled",
		"-f", "segment",
		"-segment_format", "mp4",
		"-segment_format_options", movFlags,
		"-segment_times", strings.Join(times, ","),
		"-segment_time_delta", seconds6(delta),
		"-segment_start_number", strconv.Itoa(start),
		"-individual_header_trailer", "0",
		"-reset_timestamps", "0",
		"-segment_list", segmentsList,
		"-segment_list_type", "flat",
		segmentsFile,
	), encode, nil
}

// startRecordingFFmpeg starts a run of a recording (K32-S-16): args, the environment env, the
// working folder dir, the pipe in as its only input. The limits hold before the caller writes the
// first byte; copy keeps the address space below liveAddressSpace. Canceling ctx sends SIGTERM,
// SIGKILL follows after killGrace.
func startRecordingFFmpeg(ctx context.Context, ffmpeg string, args, env []string, dir string, in *os.File, copyVideo bool, log *slog.Logger) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, args...) //nolint:gosec // G204: configured binary, argument list from recordingArgs
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killGrace
	cmd.Env = env
	cmd.Dir = dir
	cmd.Stdin = in
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard // the error output may name what the broadcast carries: never kept
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	if err := limitLive(cmd.Process.Pid, copyVideo); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	deprioritize(cmd.Process.Pid, log)
	return cmd, nil
}

// sectionAnchor is the anchor of the first entry point of a section: the run anchors on it while
// its own entry point keeps within sectionDrift of the index.
type sectionAnchor struct {
	pts int64
	at  time.Duration
}

// runOffset is -output_ts_offset of a run anchored on own at the recording time at: the section's
// anchor sec when the distance of the two timestamps matches the index within sectionDrift (every
// run of the section then gives a segment the same times), else its own entry point.
func runOffset(own recordingAnchor, at time.Duration, sec sectionAnchor, haveSec bool) time.Duration {
	if haveSec {
		d := time.Duration(wrapDelta(own.pts, sec.pts)) * time.Second / ptsHz
		if drift := d - (at - sec.at); drift.Abs() <= sectionDrift {
			return sec.at + timelineOffset + d - time.Duration(own.pts)*time.Second/ptsHz
		}
	}
	return own.offset(at)
}

// startRecordingRunLocked starts a run of a recording at segment i in its new empty folder dir.
// It reads the anchor (and, once per section, the section's) ahead from the feed without holding
// mu (S-4): a slow store holds up neither the session's other requests nor Stop, and while it reads
// no other request starts a run (starting). Back under mu it starts ffmpeg only when the session
// still runs, and a feeder that writes the bytes read ahead first and then the rest, unchanged. The
// feeder ends with the run: when ffmpeg exits its input breaks, when the run is killed its context
// closes the pipe; watch waits for it. A start that fails counts as a failed run from i, so the
// session stops retrying after maxFailures. mu is held on entry and on return.
func (s *Session) startRecordingRunLocked(i int, dir string) (*run, error) {
	p := s.plan // appendRecording never changes the slices of a plan handed out
	stop := runStop(p, i, s.m.runSegments)
	section := p.Pieces[i].Section
	first := slices.IndexFunc(p.Pieces, func(r RecordingPiece) bool { return r.Section == section })
	sec, haveSec := s.rec.sections[section]
	known := map[int]cutPoint{}
	for k := i + 1; k < stop; k++ {
		if c, ok := s.rec.cuts[k]; ok {
			known[k] = c
		}
	}
	ctx, cancel := context.WithCancel(s.m.ctx)
	s.preparing = cancel
	s.mu.Unlock()
	in, err := s.prepareRun(ctx, p, i, stop, first, sec, haveSec, known)
	s.mu.Lock()
	s.preparing = nil
	s.broadcastLocked() // requests that waited for the preparation look again
	if s.closed {
		err = ErrClosed
	}
	if err == nil {
		var r *run
		if r, err = s.launchRunLocked(ctx, cancel, in, p, i, dir); err == nil {
			return r, nil
		}
	}
	cancel()
	in.close()
	if !s.closed && !errors.Is(err, context.Canceled) {
		// Only the class: the reader's error may name the recording's path (rule 10).
		class := runFailureOf(err)
		err = class
		f := s.failures[i]
		s.failures[i] = failure{n: f.n + 1, err: class}
		s.log.Warn("ffmpeg start failed", "session", s.id, "segment", i, "class", string(class))
	}
	return nil, err
}

// runFailure is the class of a failed start of a recording's run: the only thing its error, its
// log line and the session's failures keep of it (rule 10: an error of the store's reader carries
// the recording's path).
type runFailure string

const (
	failOpen   runFailure = "open"   // the feed did not open the recording's bytes
	failRead   runFailure = "read"   // the recording's bytes were not read
	failAnchor runFailure = "anchor" // no picture with a timestamp at the entry point
	failArgs   runFailure = "args"   // the argument list was not built
	failStart  runFailure = "start"  // ffmpeg or its pipe did not start
)

func (f runFailure) Error() string { return "recording: the run did not start: " + string(f) }

// runFailureOf is the class of err.
func runFailureOf(err error) runFailure {
	var f runFailure
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, errNoAnchor):
		return failAnchor
	}
	return failStart
}

// runInput is what a run of a recording reads before ffmpeg starts: the open reader of its bytes,
// the bytes read ahead, the anchors and the times of its boundaries.
type runInput struct {
	rc        FeedReader
	base      int64     // the byte of the recording rc starts at
	closeRC   func()    // closes rc once
	rest      io.Reader // what follows head up to the end of segment stop-1
	head      []byte
	a         recordingAnchor
	sec       sectionAnchor
	haveSec   bool // sec is the section's anchor
	sectionAt bool // sec was read now and is kept for the section
	stop      int  // first segment the run does not write
	cuts      []time.Duration
	read      map[int]cutPoint // boundary times read now, kept for the session's later runs
}

// cutPoint is the picture at a boundary's entry point: its PID and its PTS on the 33-bit clock.
type cutPoint struct {
	pid uint16
	pts int64
}

// close closes the reader; on a nil input it does nothing.
func (in *runInput) close() {
	if in != nil && in.closeRC != nil {
		in.closeRC()
	}
}

// prepareRun reads what a run from segment i needs before ffmpeg starts, without mu. It opens the
// feed once, from the section's first entry point when the section's anchor is still to be read,
// else from segment i, up to the end of segment stop-1: the anchors and the boundaries are read at
// their places in that reader, and the run reads its bytes from it. Canceling ctx closes the
// reader, so a store that hangs does not hold it. known are boundary times an earlier run read.
func (s *Session) prepareRun(ctx context.Context, p Plan, i, stop, first int, sec sectionAnchor, haveSec bool, known map[int]cutPoint) (*runInput, error) {
	in := &runInput{sec: sec, haveSec: haveSec, read: map[int]cutPoint{}}
	readSec := !haveSec && first != i
	off, end := p.Pieces[i].Offset, p.Pieces[stop-1].End
	in.base = off
	if readSec {
		in.base = p.Pieces[first].Offset
	}
	rc, err := s.rec.feed(ctx, in.base, end-in.base)
	if err != nil {
		if ctx.Err() != nil {
			return in, ctx.Err()
		}
		return in, failOpen
	}
	var once sync.Once
	in.rc = rc
	in.closeRC = func() { once.Do(func() { _ = rc.Close() }) }
	stopClose := context.AfterFunc(ctx, in.closeRC)
	defer stopClose() // the feeder installs its own
	if readSec {
		head := make([]byte, min(p.Pieces[first].End-p.Pieces[first].Offset, anchorBytes))
		if err := readFullAt(rc, head, 0); err == nil {
			if a, aerr := readAnchor(head); aerr == nil {
				in.sec, in.haveSec, in.sectionAt = sectionAnchor{pts: a.pts, at: p.Segments[first].Start}, true, true
			}
		} else if ctx.Err() != nil {
			return in, ctx.Err()
		}
	}
	in.head = make([]byte, min(end-off, anchorBytes))
	if err := readFullAt(rc, in.head, off-in.base); err != nil {
		if ctx.Err() != nil {
			return in, ctx.Err()
		}
		return in, failRead
	}
	if in.a, err = readAnchor(in.head); err != nil {
		return in, err
	}
	if !in.haveSec && first == i {
		in.sec, in.haveSec, in.sectionAt = sectionAnchor{pts: in.a.pts, at: p.Segments[i].Start}, true, true
	}
	if err := runCuts(ctx, in, p, i, stop, known); err != nil {
		return in, err
	}
	// The run reads up to the end of its last segment.
	n := p.Pieces[in.stop-1].End - off
	if int64(len(in.head)) >= n {
		in.head, in.rest = in.head[:n], eofReader{}
	} else {
		in.rest = io.NewSectionReader(rc, off-in.base+int64(len(in.head)), n-int64(len(in.head)))
	}
	return in, nil
}

// readFullAt fills b from r at off.
func readFullAt(r io.ReaderAt, b []byte, off int64) error {
	n, err := r.ReadAt(b, off)
	if n == len(b) {
		return nil // ReadAt may report io.EOF with the last byte
	}
	if err == nil {
		err = io.ErrUnexpectedEOF
	}
	return err
}

type eofReader struct{}

func (eofReader) Read([]byte) (int, error) { return 0, io.EOF }

// runCuts sets the boundaries of a run from segment i (W-2): the index chooses the entry points,
// the time of each cut is the PTS of the picture at its entry point after the anchor's, read in
// the run's reader (the index's times follow the program clock on arrival, and PTS - PCR varies by
// some 100 ms, so a cut from the index's times may miss the picture). A recording without a
// picture cuts at the index's times. A boundary whose picture has no readable PTS takes the
// index's distance to the last boundary with a read one (N-2): its segment may be a GOP longer or
// shorter, the cuts after it meet their pictures again; that time is not kept, a later run reads
// the boundary again. The run ends before a boundary that was not read, whose picture has another
// PID, whose time does not follow the one before, or whose time lies more than sectionDrift from
// the index's (the stream's time jumped without a seam: the next run takes its own anchor there).
func runCuts(ctx context.Context, in *runInput, p Plan, i, stop int, known map[int]cutPoint) error {
	in.stop = stop
	at := p.Segments[i].Start
	prev := time.Duration(0)
	lastCut, lastAt := time.Duration(0), at // the last cut with a read time and its index time
	for k := i + 1; k < stop; k++ {
		c := p.Segments[k].Start - at
		if in.a.video != 0 {
			cp, ok := known[k]
			if !ok {
				var err error
				cp, err = cutTime(in.rc, p.Pieces[k].Offset-in.base, p.Pieces[k].End-p.Pieces[k].Offset)
				switch {
				case err == nil:
					ok = true
					in.read[k] = cp
				case ctx.Err() != nil:
					return ctx.Err()
				case !errors.Is(err, errNoAnchor):
					in.stop = k // not read: the run's own bytes from here are not either
					return nil
				}
			}
			if ok {
				if cp.pid != in.a.video {
					in.stop = k
					break
				}
				pic := time.Duration(wrapDelta(cp.pts, in.a.pts)) * time.Second / ptsHz
				if (pic - c).Abs() > sectionDrift {
					in.stop = k
					break
				}
				c = pic
				lastCut, lastAt = pic, p.Segments[k].Start
			} else {
				c = lastCut + p.Segments[k].Start - lastAt
			}
		}
		if c <= prev {
			in.stop = k
			break
		}
		in.cuts = append(in.cuts, c)
		prev = c
	}
	return nil
}

// cutTime reads the picture at the entry point off of r: the tables and the first PES of the
// picture, in pieces of cutChunk up to anchorBytes (but never beyond n). It is errNoAnchor when
// they name no picture with a PTS, at once when the picture's PES carries none, and failRead when
// the bytes are not read. Each piece is scanned again from the entry point: the rule is one piece
// (the tables and the PES header lie at the entry point), at most anchorBytes/cutChunk = 16, and a
// packet cut by a piece's end is read whole with the next.
func cutTime(r io.ReaderAt, off, n int64) (cutPoint, error) {
	limit := min(n, anchorBytes)
	var buf []byte
	for int64(len(buf)) < limit {
		next := make([]byte, min(cutChunk, limit-int64(len(buf))))
		k, rerr := r.ReadAt(next, off+int64(len(buf)))
		buf = append(buf, next[:k]...)
		a, err := scanAnchor(buf, 0)
		if err == nil {
			return cutPoint{pid: a.video, pts: a.pts}, nil
		}
		if errors.Is(err, errPictureWithoutTime) {
			return cutPoint{}, err
		}
		if k < len(next) {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return cutPoint{}, failRead
		}
	}
	return cutPoint{}, errNoAnchor
}

// launchRunLocked starts ffmpeg for a prepared run and its feeder. mu is held.
func (s *Session) launchRunLocked(ctx context.Context, cancel context.CancelFunc, in *runInput, p Plan, i int, dir string) (*run, error) {
	stop := in.stop
	for k, c := range in.read {
		s.rec.cuts[k] = c
	}
	section := p.Pieces[i].Section
	sec, haveSec := s.rec.sections[section]
	if !haveSec && in.sectionAt {
		sec, haveSec = in.sec, true
		s.rec.sections[section] = sec
	}
	offset := runOffset(in.a, p.Segments[i].Start, sec, haveSec)
	args, encode, err := recordingArgs(s.m.caps, s.src.Probe, p, i, stop, in.a, offset, in.cuts)
	if err != nil {
		return nil, failArgs
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("recording pipe: %w", err)
	}
	cmd, err := startRecordingFFmpeg(ctx, s.m.runner.FFmpegPath, args, recordingEnv(s.m.caps.Backend, encode, s.rec.getenv), dir, pr, !encode, s.log)
	_ = pr.Close() // ffmpeg holds its copy
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	fed := make(chan struct{})
	var closeOnce sync.Once
	closeFeed := func() {
		closeOnce.Do(func() {
			_ = pw.Close()
			in.close()
		})
	}
	// A killed run closes both ends at once: a write or a read that waits returns.
	stopFeed := context.AfterFunc(ctx, closeFeed)
	go func() {
		defer close(fed)
		defer closeFeed()
		defer stopFeed()
		if _, err := pw.Write(in.head); err != nil {
			return
		}
		_, _ = io.Copy(pw, in.rest) // a broken pipe or a closed one ends the run's input
	}()
	s.log.Debug("ffmpeg started", "session", s.id, "segment", i, "stop", stop, "pid", cmd.Process.Pid)
	return &run{start: i, next: i, stop: stop, dir: dir, cmd: cmd, cancel: cancel, exited: make(chan struct{}),
		stderr: &tailWriter{}, fed: fed}, nil
}

// runStop is the first segment a run from segment i does not write: the next seam, the end of the
// plan known now, or i+most.
func runStop(p Plan, i, most int) int {
	stop := i + 1
	for stop < len(p.Segments) && stop < i+most && p.Pieces[stop].Section == p.Pieces[i].Section {
		stop++
	}
	return stop
}
