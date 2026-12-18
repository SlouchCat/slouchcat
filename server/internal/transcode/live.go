package transcode

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Live TV (concept 31 section 5.5, K31-S-11, K31-N-08): two ffmpeg calls, both on pipes only. The
// conversion «Kompatibel» reads the MPEG-TS of a channel on pipe:0, copies the picture, encodes the
// sound once as AAC stereo and writes it through the tee muxer twice: MPEG-TS on pipe:1 (a second
// reception in package live) and fragmented MP4 on pipe:3, which Go cuts into the init part and
// one segment per group of pictures (HLS for the browser). The repack «HLS-fMP4 → TS» turns the
// fMP4 segments of an HLS source into MPEG-TS. ffmpeg never opens an address: a fixed input
// format, only the pipe protocol, no data and subtitle streams, an empty environment, an empty
// working folder, limits for open files (and for memory, except with an encoded picture) set right after the start (a window of
// microseconds before them remains, plan B.21), and it ends when its input closes.

const (
	// liveMaxBox caps one box of the fMP4 output: a group of pictures of a high-bitrate channel
	// with a long GOP stays below the 32 MB of the ring (section 5.4).
	liveMaxBox = 32 << 20
	// liveSegmentQueue is how many segments wait for Next before the reader blocks.
	liveSegmentQueue = 8
	// liveCloseWait is how long Close waits for ffmpeg to end after its input closed.
	liveCloseWait = 5 * time.Second
	// liveAddressSpace and liveOpenFiles are the limits of the ffmpeg process (S-11). The open
	// files hold for every variant. The address space holds for the copy variant and the repack;
	// the conversion with an encoded picture runs without it: hardware encoders and their drivers
	// map more address space than 1 GiB (the MFX session of qsv fails to allocate), which the
	// owner decided on 15 Dec 2026. Under memory pressure the kernel ends the process first,
	// because deprioritize sets its oom_score_adj to 500.
	liveAddressSpace = 1 << 30
	liveOpenFiles    = 64
	// liveAudioBitrate is the bitrate of the AAC stereo sound.
	liveAudioBitrate = "128k"
	// liveAudioFragment is the fragment length when a channel has no picture (radio on TV): with
	// frag_keyframe alone every audio frame would be a fragment.
	liveAudioFragment = "2000000"
	// sampleNonSync is the sample_is_non_sync_sample bit of the ISO BMFF sample flags.
	sampleNonSync = 0x00010000
	// liveGOP is the group of pictures of the encoding conversion: 1 s at 50p, so the browser's
	// HLS segments last about 1 s.
	liveGOP = "50"
	// liveEncodeHeight caps the encoded picture (section 16: 1080i to 720p50); smaller pictures
	// keep their size.
	liveEncodeHeight = 720
	// liveEncodeNice is the priority of the encoding conversion: below library ffmpeg (nice 10),
	// the library is never displaced (R-14).
	liveEncodeNice = 19
)

// LiveCompatInput is what the conversion needs to know about a channel: the codec of its picture
// ("h264", "hevc", "mpeg2", "" for none), from its programme tables. Encode asks for the form
// with a newly encoded picture (section 5.5: for browsers with MPEG-2, interlaced or HEVC
// without a decoder) on the backend of Caps; without it the picture is copied.
type LiveCompatInput struct {
	Video  string
	Encode bool
	Caps   Capabilities
}

// liveDeinterlace and liveScale are the CPU filters before the backend's upload: bwdif
// turns each field of a frame flagged interlaced into a frame (25i becomes 50p) and passes
// progressive frames through; scale caps the height at liveEncodeHeight without upscaling, the
// width follows the stored aspect (even), and scale adjusts the sample aspect ratio, so an
// anamorphic picture keeps its display aspect.
const (
	liveDeinterlace = "bwdif=mode=send_field:parity=auto:deint=interlaced"
	liveScale       = "scale=w=-2:h='min(720,ih)':flags=bicubic"
)

// liveVideoTags are the MP4 sample entries of the copied picture; MPEG-TS stream types are no
// MP4 tags, so the tag must be given.
var liveVideoTags = map[string]string{"h264": "avc1", "hevc": "hvc1", "mpeg2": "mp4v"}

// liveInputArgs are the common input options: fixed format, short analysis, only pipes.
func liveInputArgs(format string) []string {
	return []string{
		"-hide_banner", "-nostats", "-nostdin", "-loglevel", "error",
		"-protocol_whitelist", "pipe",
		"-probesize", "1000000", "-analyzeduration", "1000000",
		"-f", format, "-i", "pipe:0",
	}
}

// LiveCanEncode reports whether the conversion «Kompatibel» can encode the picture (Encode) on
// the backend of caps: the backend's H.264 encoder is among the detected encoders.
func LiveCanEncode(caps Capabilities) bool {
	enc := backendEncoder[caps.Backend]
	return enc != "" && slices.Contains(caps.Encoders, enc)
}

// LiveCompatArgs returns the ffmpeg arguments of the conversion «Kompatibel» (plan B.22): the
// first picture and sound stream, picture copied, sound AAC stereo, timestamps kept, written by
// tee as MPEG-TS to pipe:1 and as fragmented MP4 (a fragment per group of pictures) to pipe:3.
// A failing output aborts the whole process. With Encode the picture is decoded on the CPU,
// deinterlaced, scaled to at most 720 lines and encoded as H.264 with the library's encoder flags
// of the backend (videoPipeline), a group of pictures of liveGOP frames (1 s at 50p; a progressive
// 25p source passes bwdif once per frame and gets 2-s groups); a backend
// without its encoder is an error.
func LiveCompatArgs(in LiveCompatInput) ([]string, error) {
	var args []string
	if in.Encode {
		if !LiveCanEncode(in.Caps) {
			return nil, fmt.Errorf("live conversion: no H.264 encoder for backend %q", in.Caps.Backend)
		}
		// Codec "" keeps the library's hardware decode out: the picture is decoded on the CPU.
		c := videoPipeline(in.Caps, Stream{PixFmt: "yuv420p", FrameRate: 50},
			Plan{Width: 1280, Height: liveEncodeHeight, VideoBitrate: rungFor(liveEncodeHeight).Bitrate})
		flags := slices.Clone(c.enc)
		g := slices.Index(flags, "-g")
		if g < 0 || g+1 >= len(flags) {
			return nil, fmt.Errorf("live conversion: encoder flags of backend %q without -g", in.Caps.Backend)
		}
		flags[g+1] = liveGOP
		vf := []string{liveDeinterlace, liveScale}
		if len(c.upload) > 0 {
			vf = append(vf, c.upload...) // begins with the encoder's pixel format
		} else {
			vf = append(vf, "format=yuv420p")
		}
		args = slices.Concat(c.in, liveInputArgs("mpegts"),
			[]string{"-map", "0:v:0?", "-map", "0:a:0?", "-dn", "-sn", "-vf", strings.Join(vf, ",")},
			flags, []string{"-flags:v", "+global_header", "-tag:v", "avc1"})
	} else {
		args = append(liveInputArgs("mpegts"),
			"-map", "0:v:0?", "-map", "0:a:0?", "-dn", "-sn",
			"-c:v", "copy")
		if tag := liveVideoTags[in.Video]; tag != "" {
			args = append(args, "-tag:v", tag)
		}
	}
	args = append(args, "-c:a", "aac", "-b:a", liveAudioBitrate, "-ac", "2", "-copyts")
	movflags := "movflags=+frag_keyframe+empty_moov+default_base_moof+skip_trailer"
	if in.Video == "" {
		movflags += ":frag_duration=" + liveAudioFragment
	}
	ts := "[f=mpegts:onfail=abort]pipe:1"
	if in.Encode {
		// tee cannot pick the encoder's header mode per output (ffmpeg muxers documentation, tee):
		// the encoder writes its parameter sets as global header for the empty moov of the fMP4,
		// and dump_extra puts them before every key frame of the MPEG-TS.
		ts = "[f=mpegts:onfail=abort:bsfs/v=dump_extra=freq=keyframe]pipe:1"
	}
	return append(args, "-f", "tee", ts+"|[f=mp4:onfail=abort:"+movflags+"]pipe:3"), nil
}

// LiveRepackArgs returns the ffmpeg arguments of the repack «HLS-fMP4 → TS» (section 5.3): the
// init part and the fragments of an HLS source on pipe:0, all picture and sound streams copied
// into MPEG-TS on pipe:1, timestamps kept.
func LiveRepackArgs() []string {
	return append(liveInputArgs("mp4"),
		"-map", "0:v?", "-map", "0:a?", "-dn", "-sn",
		"-c", "copy", "-copyts", "-f", "mpegts", "pipe:1")
}

// LiveSegment is one part of the fMP4 output: the init part (Init, ftyp and moov) or a segment
// of the fragments of one group of pictures. Independent says it starts with an entry point
// (a sync sample of the picture); Start is the decode time of its first picture, Duration its
// length.
type LiveSegment struct {
	Init        bool
	Independent bool
	Data        []byte
	Start       time.Duration
	Duration    time.Duration
}

// LiveCompat is one running conversion. Write feeds the MPEG-TS of the channel, TS reads the
// MPEG-TS with AAC, Next returns the fMP4 parts; all three run on their own goroutines. Close
// ends it. When ffmpeg ends on its own (a crash), TS and Next end with an error.
type LiveCompat struct {
	ctx    context.Context
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *liveTSReader
	stderr *tailWriter
	dir    string
	segs   chan LiveSegment
	done   chan struct{} // closed when the fMP4 reader has read its pipe to the end
	err    error         // reader error, written before segs closes

	closeOnce sync.Once
	closeErr  error
}

// StartLiveCompat starts the conversion with LiveCompatArgs in a new empty folder below workRoot
// (the cache; removed again by Close). Canceling ctx stops ffmpeg.
func (r Runner) StartLiveCompat(ctx context.Context, in LiveCompatInput, workRoot string, log *slog.Logger) (*LiveCompat, error) {
	if r.FFmpegPath == "" {
		return nil, errors.New("ffmpeg path is not configured")
	}
	args, err := LiveCompatArgs(in)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(workRoot, "live-")
	if err != nil {
		return nil, fmt.Errorf("live conversion folder: %w", err)
	}
	fmp4R, fmp4W, err := os.Pipe()
	if err != nil {
		_ = os.Remove(dir)
		return nil, fmt.Errorf("fmp4 pipe: %w", err)
	}
	// An own pipe for the TS output, not StdoutPipe: Close waits for ffmpeg, and Wait would close
	// the reading end of StdoutPipe under its reader and drop what ffmpeg wrote last.
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = fmp4R.Close()
		_ = fmp4W.Close()
		_ = os.Remove(dir)
		return nil, fmt.Errorf("ts pipe: %w", err)
	}
	cmd := exec.CommandContext(ctx, r.FFmpegPath, args...) //nolint:gosec // G204: configured binary, argument list from LiveCompatArgs
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = killGrace
	cmd.Env = []string{} // not nil: nil would hand ffmpeg the server's environment (S-11)
	cmd.Dir = dir
	cmd.ExtraFiles = []*os.File{fmp4W} // file descriptor 3
	cmd.Stdout = outW
	stderr := &tailWriter{}
	cmd.Stderr = stderr
	fail := func(err error) (*LiveCompat, error) {
		_ = fmp4R.Close()
		_ = fmp4W.Close()
		_ = outR.Close()
		_ = outW.Close()
		_ = os.Remove(dir)
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(fmt.Errorf("ffmpeg stdin: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return fail(fmt.Errorf("start ffmpeg: %w", err))
	}
	_ = fmp4W.Close() // ffmpeg holds its copy; the reader sees EOF when ffmpeg ends
	_ = outW.Close()  // the same for the TS output
	if err := limitLive(cmd.Process.Pid, !in.Encode); err != nil {
		_ = cmd.Process.Kill()
		_ = stdin.Close()
		_ = cmd.Wait()
		_ = fmp4R.Close()
		_ = outR.Close()
		_ = os.Remove(dir)
		return nil, err
	}
	deprioritize(cmd.Process.Pid, log)
	if in.Encode {
		if err := syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, liveEncodeNice); err != nil {
			log.Debug("set live ffmpeg priority", "pid", cmd.Process.Pid, "err", err)
		}
	}
	c := &LiveCompat{ctx: ctx, cmd: cmd, stdin: stdin, stdout: &liveTSReader{f: outR}, stderr: stderr, dir: dir,
		segs: make(chan LiveSegment, liveSegmentQueue), done: make(chan struct{})}
	go c.read(fmp4R)
	return c, nil
}

// limitLive sets the limits of S-11 on the running ffmpeg (Go cannot set them at the start): the
// open files always, the address space only with addressSpace (not for the encoded picture).
func limitLive(pid int, addressSpace bool) error {
	limits := []struct {
		resource int
		value    uint64
	}{{unix.RLIMIT_NOFILE, liveOpenFiles}}
	if addressSpace {
		limits = append(limits, struct {
			resource int
			value    uint64
		}{unix.RLIMIT_AS, liveAddressSpace})
	}
	for _, l := range limits {
		if err := unix.Prlimit(pid, l.resource, &unix.Rlimit{Cur: l.value, Max: l.value}, nil); err != nil {
			return fmt.Errorf("limit ffmpeg: %w", err)
		}
	}
	return nil
}

// Write feeds MPEG-TS to ffmpeg.
func (c *LiveCompat) Write(b []byte) (int, error) {
	n, err := c.stdin.Write(b)
	if err != nil {
		return n, fmt.Errorf("write to ffmpeg: %w", err)
	}
	return n, nil
}

// TS is the MPEG-TS with AAC ffmpeg writes; it must be read on, or ffmpeg stops. It ends with
// io.EOF after ffmpeg ended, also after Close, once the rest is read.
func (c *LiveCompat) TS() io.Reader { return c.stdout }

// Next blocks until the next fMP4 part; the first is the init part. It returns io.EOF once ffmpeg
// ended its output, another error for a malformed output.
func (c *LiveCompat) Next() (LiveSegment, error) {
	if s, ok := <-c.segs; ok {
		return s, nil
	}
	if c.err != nil {
		return LiveSegment{}, c.err
	}
	return LiveSegment{}, io.EOF
}

// Close closes ffmpeg's input, so it flushes and exits, waits for it (killing it liveCloseWait
// after the input closed), removes the working folder and returns the exit error with the tail of
// its error output; nil after a clean end or a cancelled context.
func (c *LiveCompat) Close() error {
	c.closeOnce.Do(func() {
		_ = c.stdin.Close()
		t := time.NewTimer(liveCloseWait)
		defer t.Stop()
		killed := false
		select {
		case <-c.done:
		case <-t.C:
			killed = true
			_ = c.cmd.Process.Kill()
			<-c.done
		}
		err := c.cmd.Wait()
		_ = os.RemoveAll(c.dir) // the conversion's own working folder in the cache
		switch {
		case killed:
			c.closeErr = fmt.Errorf("ffmpeg live conversion killed %v after its input closed: %s", liveCloseWait, c.stderr.String())
		case err != nil && c.ctx.Err() == nil:
			c.closeErr = fmt.Errorf("ffmpeg live conversion: %w: %s", err, c.stderr.String())
		}
	})
	return c.closeErr
}

// read cuts the fMP4 output until EOF; on a malformed box it records the error and discards the
// rest, so ffmpeg never blocks on a full pipe. The TS output is not drained here: its reader is
// the caller.
func (c *LiveCompat) read(r *os.File) {
	defer close(c.done)
	defer func() { _ = r.Close() }()
	br := bufio.NewReaderSize(r, 256<<10)
	err := cutLiveSegments(br, func(s LiveSegment) error {
		select {
		case c.segs <- s:
			return nil
		case <-c.ctx.Done():
			return c.ctx.Err()
		}
	})
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if err != nil {
		c.err = fmt.Errorf("ffmpeg live conversion output: %w", err)
		_, _ = io.Copy(io.Discard, br)
	}
	close(c.segs)
}

// liveTrack is what the cutter needs of a track of the moov.
type liveTrack struct {
	timescale             uint32
	defDuration, defFlags uint32
	video                 bool
}

// cutLiveSegments reads fMP4 boxes from br and emits the init part (ftyp and moov) and one
// segment per fragment (moof and mdat). Fragments before the first entry point are dropped. It
// returns io.EOF at the clean end of the output.
func cutLiveSegments(br *bufio.Reader, emit func(LiveSegment) error) error {
	var head, moof []byte
	var tracks map[uint32]liveTrack
	var main uint32 // the track timing is read from: the picture, else the first
	seenEntry := false
	for {
		typ, data, err := readLiveBox(br)
		if err != nil {
			return err
		}
		switch {
		case typ == "moov":
			tracks, main = liveTracks(data)
			if err := emit(LiveSegment{Init: true, Data: append(head, data...)}); err != nil {
				return err
			}
			head = nil
		case tracks == nil:
			head = append(head, data...)
		case typ == "moof":
			moof = data
		case typ == "mdat" && moof != nil:
			start, dur, sync := liveFragment(moof, tracks, main)
			seg := LiveSegment{Independent: sync, Data: append(moof, data...), Start: start, Duration: dur}
			moof = nil
			if sync {
				seenEntry = true
			}
			if !seenEntry {
				continue
			}
			if err := emit(seg); err != nil {
				return err
			}
		}
	}
}

// readLiveBox reads one top-level box, header included; a box without size or above liveMaxBox
// is an error.
func readLiveBox(br *bufio.Reader) (string, []byte, error) {
	var buf [16]byte
	hdr := buf[:8]
	if _, err := io.ReadFull(br, hdr); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return "", nil, fmt.Errorf("truncated box header: %w", err)
		}
		return "", nil, err
	}
	size := uint64(binary.BigEndian.Uint32(hdr))
	typ := string(hdr[4:8])
	switch size {
	case 0:
		return "", nil, fmt.Errorf("box %q without size", typ)
	case 1:
		hdr = buf[:]
		if _, err := io.ReadFull(br, hdr[8:]); err != nil {
			return "", nil, fmt.Errorf("truncated large box header: %w", unexpected(err))
		}
		size = binary.BigEndian.Uint64(hdr[8:])
	}
	if size < uint64(len(hdr)) || size > liveMaxBox {
		return "", nil, fmt.Errorf("box %q has invalid size %d", typ, size)
	}
	data := make([]byte, size)
	copy(data, hdr)
	if _, err := io.ReadFull(br, data[len(hdr):]); err != nil {
		return "", nil, fmt.Errorf("truncated box %q: %w", typ, unexpected(err))
	}
	return typ, data, nil
}

// unexpected turns io.EOF inside a box into io.ErrUnexpectedEOF: only the end between two boxes
// is the clean end of the output.
func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// liveChildren returns the child boxes of type typ of the payload p, each as a whole box.
func liveChildren(p []byte, typ string) [][]byte {
	boxes, _ := walkBoxes(p)
	var out [][]byte
	for _, b := range boxes {
		if b.Type == typ {
			out = append(out, p[b.Offset:b.Offset+b.Size])
		}
	}
	return out
}

// liveTracks reads track ID, timescale and kind of every track of a moov and the trex defaults;
// main is the picture track, else the first.
func liveTracks(moov []byte) (map[uint32]liveTrack, uint32) {
	tracks := map[uint32]liveTrack{}
	var main uint32
	body := boxBody(moov)
	for _, trak := range liveChildren(body, "trak") {
		tkhd := boxPayload(trak, "tkhd")
		if len(tkhd) < 4 {
			continue
		}
		off := 12 // version 0: flags, creation, modification
		if tkhd[0] == 1 {
			off = 20
		}
		if len(tkhd) < off+4 {
			continue
		}
		id := binary.BigEndian.Uint32(tkhd[off:])
		var t liveTrack
		if mdhd := boxPayload(trak, "mdia", "mdhd"); len(mdhd) >= 4 {
			o := 12
			if mdhd[0] == 1 {
				o = 20
			}
			if len(mdhd) >= o+4 {
				t.timescale = binary.BigEndian.Uint32(mdhd[o:])
			}
		}
		if hdlr := boxPayload(trak, "mdia", "hdlr"); len(hdlr) >= 12 {
			t.video = string(hdlr[8:12]) == "vide"
		}
		if t.timescale == 0 {
			t.timescale = 1 // a broken moov: absurd durations, never a division by zero
		}
		tracks[id] = t
		if main == 0 || t.video && !tracks[main].video {
			main = id
		}
	}
	for _, trex := range liveChildren(boxPayload(moov, "mvex"), "trex") {
		b := boxBody(trex)
		if len(b) < 24 {
			continue
		}
		id := binary.BigEndian.Uint32(b[4:])
		if t, ok := tracks[id]; ok {
			t.defDuration = binary.BigEndian.Uint32(b[12:])
			t.defFlags = binary.BigEndian.Uint32(b[20:])
			tracks[id] = t
		}
	}
	return tracks, main
}

// liveFragment returns the decode time of the first sample of track main in a moof, the sum of
// its sample durations and whether that first sample is a sync sample. A moof without the track
// counts as starting with an entry point when the channel has no picture.
func liveFragment(moof []byte, tracks map[uint32]liveTrack, main uint32) (time.Duration, time.Duration, bool) {
	t := tracks[main]
	for _, traf := range liveChildren(boxBody(moof), "traf") {
		p := boxBody(traf)
		tfhd := boxPayload(traf, "tfhd")
		if len(tfhd) < 8 || binary.BigEndian.Uint32(tfhd[4:]) != main {
			continue
		}
		flags := binary.BigEndian.Uint32(tfhd) & 0xFFFFFF
		defDur, defFlags := t.defDuration, t.defFlags
		off := 8
		if flags&0x01 != 0 {
			off += 8
		}
		if flags&0x02 != 0 {
			off += 4
		}
		if flags&0x08 != 0 && len(tfhd) >= off+4 {
			defDur = binary.BigEndian.Uint32(tfhd[off:])
			off += 4
		}
		if flags&0x10 != 0 {
			off += 4
		}
		if flags&0x20 != 0 && len(tfhd) >= off+4 {
			defFlags = binary.BigEndian.Uint32(tfhd[off:])
		}
		var base uint64
		if tfdt := boxPayload(traf, "tfdt"); len(tfdt) >= 8 {
			if tfdt[0] == 1 && len(tfdt) >= 12 {
				base = binary.BigEndian.Uint64(tfdt[4:])
			} else {
				base = uint64(binary.BigEndian.Uint32(tfdt[4:]))
			}
		}
		var units uint64
		first, sync := true, !t.video
		for _, trun := range liveChildren(p, "trun") {
			u, firstFlags := trunUnits(boxBody(trun), defDur, defFlags)
			units += u
			if first {
				sync = firstFlags&sampleNonSync == 0
				first = false
			}
		}
		return liveDuration(base, t.timescale), liveDuration(units, t.timescale), sync
	}
	return 0, 0, !t.video
}

func liveDuration(units uint64, timescale uint32) time.Duration {
	return time.Duration(units/uint64(timescale)*uint64(time.Second) + units%uint64(timescale)*uint64(time.Second)/uint64(timescale)) //nolint:gosec // G115: media time of a live channel
}

// trunUnits sums the sample durations of a trun payload and returns the flags of its first sample.
func trunUnits(b []byte, defDur, defFlags uint32) (uint64, uint32) {
	if len(b) < 8 {
		return 0, defFlags
	}
	flags := binary.BigEndian.Uint32(b) & 0xFFFFFF
	count := binary.BigEndian.Uint32(b[4:])
	off := 8
	if flags&0x01 != 0 {
		off += 4
	}
	firstFlags := defFlags
	if flags&0x04 != 0 && len(b) >= off+4 {
		firstFlags = binary.BigEndian.Uint32(b[off:])
		off += 4
	}
	fields := slices.DeleteFunc([]uint32{0x100, 0x200, 0x400, 0x800}, func(f uint32) bool { return flags&f == 0 })
	if len(fields) == 0 {
		return uint64(count) * uint64(defDur), firstFlags
	}
	stride := 4 * len(fields)
	var units uint64
	for i := uint32(0); i < count; i++ {
		dur := defDur
		pos := off
		for _, f := range fields {
			if len(b) < pos+4 {
				return units, firstFlags
			}
			v := binary.BigEndian.Uint32(b[pos:])
			switch f {
			case 0x100:
				dur = v
			case 0x400:
				if i == 0 && flags&0x04 == 0 {
					firstFlags = v
				}
			}
			pos += 4
		}
		units += uint64(dur)
		off += stride
	}
	return units, firstFlags
}
