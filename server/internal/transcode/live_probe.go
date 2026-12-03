package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/transcode/contain"
)

// The probe of a live channel (architecture T-14): ffprobe reads a piece of the ring from a pipe
// inside the containment (security 6.2: -protocol_whitelist pipe, -f mpegts), at most 2 MiB and
// 10 s. What it reports is source data: the parser keeps only numbers in range and values of the
// fixed lists, so nothing of it can reach a later argument list as text.

// LiveProbe is what the probe found, per elementary stream in PID order.
type LiveProbe struct {
	Streams []LiveProbeStream
}

// LiveProbeStream is one elementary stream of a probe.
type LiveProbeStream struct {
	PID   uint16
	Kind  string // video, audio, subtitle, data
	Codec string // from liveVideoCodecs, liveAudioCodecs, dvb_subtitle, dvb_teletext; "" = other
	// Video
	Width, Height              int
	Interlaced                 bool
	FrameRateNum, FrameRateDen int
	PixFmt                     string // from livePixFmts, "" = other
	HDR                        bool
	// Audio
	Channels   int
	SampleRate int
}

// Video returns the first video stream of the probe.
func (p LiveProbe) Video() (LiveProbeStream, bool) {
	i := slices.IndexFunc(p.Streams, func(s LiveProbeStream) bool { return s.Kind == "video" })
	if i < 0 {
		return LiveProbeStream{}, false
	}
	return p.Streams[i], true
}

// liveProbeArgs is the fixed argument list of the probe.
func liveProbeArgs() []string {
	return []string{"-hide_banner", "-loglevel", "error", "-protocol_whitelist", "pipe",
		"-probesize", strconv.Itoa(liveProbeBytes), "-analyzeduration", "5000000",
		"-f", "mpegts", "-i", "pipe:0",
		"-show_entries", "stream=index,id,codec_type,codec_name,width,height,field_order,pix_fmt,avg_frame_rate,channels,sample_rate,color_transfer",
		"-of", "json"}
}

// Probe runs the contained ffprobe on data (whole TS packets from the ring, at most 2 MiB; more
// is cut). Without containment it returns ErrContainment: the server then decides from the
// tables Go reads (security 6.3).
func (l *Live) Probe(ctx context.Context, data []byte) (LiveProbe, error) {
	if !l.Available() {
		return LiveProbe{}, l.containmentErr()
	}
	if len(data) > liveProbeBytes {
		data = data[:liveProbeBytes]
	}
	ctx, cancel := context.WithTimeout(ctx, liveProbeTimeout)
	defer cancel()
	cmd, err := contain.Command(ctx, l.o.Self, l.spec(l.o.FFprobe, liveProbeArgs()))
	if err != nil {
		return LiveProbe{}, err
	}
	stderr := &tailWriter{}
	cmd.Stdin, cmd.Stderr = bytes.NewReader(data), stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGKILL) }
	out, err := processOutput(cmd)
	if err != nil {
		if part, detail, ok := contain.ParseAbort([]byte(stderr.String())); ok {
			return LiveProbe{}, &ContainmentError{Part: part, Detail: detail}
		}
		if ctx.Err() != nil {
			return LiveProbe{}, fmt.Errorf("live probe: %w", ctx.Err())
		}
		return LiveProbe{}, fmt.Errorf("live probe: %w", err) // the error output of ffprobe stays out (10.4)
	}
	return parseLiveProbe(out)
}

// maxProbeStreams bounds what a probe may report (a hostile stream with many PIDs).
const maxProbeStreams = 64

// parseLiveProbe reads ffprobe's JSON and keeps only checked values.
func parseLiveProbe(out []byte) (LiveProbe, error) {
	var raw struct {
		Streams []struct {
			ID            string `json:"id"`
			CodecType     string `json:"codec_type"`
			CodecName     string `json:"codec_name"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
			FieldOrder    string `json:"field_order"`
			PixFmt        string `json:"pix_fmt"`
			AvgFrameRate  string `json:"avg_frame_rate"`
			Channels      int    `json:"channels"`
			SampleRate    string `json:"sample_rate"`
			ColorTransfer string `json:"color_transfer"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return LiveProbe{}, fmt.Errorf("live probe output: %w", err)
	}
	if len(raw.Streams) > maxProbeStreams {
		return LiveProbe{}, errors.New("live probe: too many streams")
	}
	var p LiveProbe
	for _, r := range raw.Streams {
		pid, err := strconv.ParseUint(strings.TrimPrefix(r.ID, "0x"), 16, 16)
		if err != nil || pid < minPID || pid > maxPID {
			continue
		}
		s := LiveProbeStream{PID: uint16(pid)}
		switch r.CodecType {
		case "video":
			s.Kind = "video"
			s.Codec = listed(liveVideoCodecs, r.CodecName)
			if r.Width > 0 && r.Width <= 16384 && r.Height > 0 && r.Height <= 16384 {
				s.Width, s.Height = r.Width, r.Height
			}
			switch r.FieldOrder {
			case "tt", "bb", "tb", "bt":
				s.Interlaced = true
			}
			s.PixFmt = listed(livePixFmts, r.PixFmt)
			s.FrameRateNum, s.FrameRateDen = parseRate(r.AvgFrameRate)
			s.HDR = r.ColorTransfer == "smpte2084" || r.ColorTransfer == "arib-std-b67"
		case "audio":
			s.Kind = "audio"
			s.Codec = listed(liveAudioCodecs, r.CodecName)
			if r.Channels > 0 && r.Channels <= 16 {
				s.Channels = r.Channels
			}
			if sr, err := strconv.Atoi(r.SampleRate); err == nil && sr > 0 && sr <= 192000 {
				s.SampleRate = sr
			}
		case "subtitle":
			s.Kind = "subtitle"
			s.Codec = listed([]string{"dvb_subtitle", "dvb_teletext"}, r.CodecName)
		default:
			s.Kind = "data"
		}
		p.Streams = append(p.Streams, s)
	}
	slices.SortFunc(p.Streams, func(a, b LiveProbeStream) int { return int(a.PID) - int(b.PID) })
	return p, nil
}

// listed returns v when the list holds it, else "".
func listed(list []string, v string) string {
	if slices.Contains(list, v) {
		return v
	}
	return ""
}

// parseRate reads "num/den" with both in range; 0, 0 when it is not a usable rate.
func parseRate(s string) (int, int) {
	n, d, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0
	}
	num, err1 := strconv.Atoi(n)
	den, err2 := strconv.Atoi(d)
	if err1 != nil || err2 != nil || num <= 0 || den <= 0 || num > 1_000_000 || den > 1_000_000 || num > 1000*den {
		return 0, 0
	}
	return num, den
}
