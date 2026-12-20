package transcode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Probe is the parsed result of ffprobe for one media file (plan 3.4 step 3). It is stored as
// JSON in media_files.probe, so its field names are part of the stored format.
type Probe struct {
	Format   Format    `json:"format"`
	Streams  []Stream  `json:"streams"`
	Chapters []Chapter `json:"chapters"`
	// partDurations are the durations of the parts of a book whose parts differ in their streams
	// (ConcatProbe; never stored): ffmpeg joins them with the concat filter.
	partDurations []time.Duration
}

// Format describes the container.
type Format struct {
	Name     string        `json:"name"`     // ffprobe format_name, for example "matroska,webm"
	Duration time.Duration `json:"duration"` // nanoseconds in JSON
	Size     int64         `json:"size"`
	BitRate  int64         `json:"bitRate"`
	// Tags are the container tags (ffprobe format.tags) with lower-case keys: title, album,
	// artist, album_artist, composer, show, episode_id, track, date, genre, description, comment
	// and the like; nil when the file has none. Audiobooks take their metadata from them (M6).
	Tags map[string]string `json:"tags,omitempty"`
}

// Stream is one elementary stream of the container.
type Stream struct {
	Index          int    `json:"index"`
	Type           string `json:"type"` // video, audio, subtitle, attachment, data
	Codec          string `json:"codec"`
	Profile        string `json:"profile,omitempty"`
	Level          int    `json:"level,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	PixFmt         string `json:"pixFmt,omitempty"`
	ColorTransfer  string `json:"colorTransfer,omitempty"`
	ColorPrimaries string `json:"colorPrimaries,omitempty"`
	Channels       int    `json:"channels,omitempty"`
	ChannelLayout  string `json:"channelLayout,omitempty"`
	SampleRate     int    `json:"sampleRate,omitempty"` // audio; 0 in probes stored before M6
	// BitRate is the bit rate of an audio stream in bit/s (ffprobe bit_rate, else the Matroska
	// statistics tag BPS); 0 when unknown, for video streams and in probes stored before contract
	// 1.43.0 (CopyAudioBitrate then takes the format's upper bound).
	BitRate  int64  `json:"bitRate,omitempty"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Default  bool   `json:"default,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
	// HearingImpaired is the disposition flag of subtitles for the deaf and hard of hearing.
	HearingImpaired bool `json:"hearingImpaired,omitempty"`
	AttachedPic     bool `json:"attachedPic,omitempty"` // cover art stored as a video stream
	// Dolby Vision (M4): the profile of the DOVI configuration record (5, 7, 8; 0 = none) and the
	// base-layer compatibility id (1 = HDR10 base layer, profile 8.1; 2 = SDR, 8.2/9.2; 4 = HLG,
	// 8.4). Profile 8 plays its base layer like HDR10 (or SDR, HLG); profiles 5 and 7 are
	// transcoded.
	DolbyVisionProfile  int `json:"dvProfile,omitempty"`
	DolbyVisionBLCompat int `json:"dvBLCompat,omitempty"`
	// HDR10Plus is set when the first frame carries SMPTE ST 2094-40 dynamic metadata (M4).
	HDR10Plus bool `json:"hdr10plus,omitempty"`
	// FrameRate is the average frame rate of a video stream in frames per second (ffprobe
	// avg_frame_rate, for the H.264 level); 0 when unknown and in probes stored before concept 13
	// step 11.
	FrameRate float64 `json:"frameRate,omitempty"`
	// SAR is the sample aspect ratio of a video stream as ffprobe reports it ("32:27"; empty when
	// unknown and in probes stored before contract 1.23.0); see SampleAspect.
	SAR string `json:"sar,omitempty"`
	// PID and FieldOrder are set by the probe of a recording only (ProbeRecording, concept 32
	// section 11.6): the stream's PID in the transport stream and ffprobe's field order ("tt",
	// "bb", "tb", "bt" for interlaced pictures, "progressive"). 0 and "" elsewhere and in probes
	// of recordings stored before package 5c.
	PID        int    `json:"pid,omitempty"`
	FieldOrder string `json:"fieldOrder,omitempty"`
	// Interlaced is set by the probe of a recording when the SPS of its H.264 picture allows
	// interlaced pictures (frame_mbs_only_flag 0), read as the live reception reads it
	// (ts.Checker.Interlaced); the picture counts as interlaced when this or FieldOrder says so.
	Interlaced bool `json:"interlaced,omitempty"`
}

// InterlacedPicture reports whether a recording's picture counts as interlaced: ffprobe's field
// order ("tt", "bb", "tb", "bt") or the SPS (Interlaced), the stricter of the two.
func (s Stream) InterlacedPicture() bool {
	return interlaced(s.FieldOrder) || s.Interlaced
}

// HDR formats of HDRFormat.
const (
	HDRNone        = ""
	HDR10          = "hdr10"
	HDR10Plus      = "hdr10plus"
	HDRDolbyVision = "dolby_vision"
	HDRHLG         = "hlg"
)

// dvCompatSDR is the Dolby Vision base-layer compatibility id of an SDR (BT.709) base layer
// (profiles 8.2 and 9.2); 0 is none (profile 5), 1 HDR10, 4 HLG, 6 Blu-ray HDR10 (profile 7).
const dvCompatSDR = 2

// IsHDR reports whether the stream is HDR: PQ (HDR10, HDR10+, a Dolby Vision HDR10 base layer) or
// HLG transfer, or Dolby Vision without such a tag unless its base layer is SDR (compatibility id
// 2). Profiles 5 and 7 count as HDR whatever they signal. BT.2020 primaries alone do not count.
func (s Stream) IsHDR() bool {
	switch s.ColorTransfer {
	case "smpte2084", "arib-std-b67":
		return true
	}
	if s.DolbyVisionProfile == 0 {
		return false
	}
	return s.DolbyVisionProfile == 5 || s.DolbyVisionProfile == 7 || s.DolbyVisionBLCompat != dvCompatSDR
}

// HDRFormat classifies the stream: Dolby Vision when a DOVI record exists and the stream is HDR
// (a Dolby Vision stream with an SDR base layer is SDR), HLG by transfer, HDR10+ by dynamic
// metadata, HDR10 for any other PQ stream, empty for SDR.
func (s Stream) HDRFormat() string {
	switch {
	case s.DolbyVisionProfile > 0 && s.IsHDR():
		return HDRDolbyVision
	case s.ColorTransfer == "arib-std-b67":
		return HDRHLG
	case s.ColorTransfer != "smpte2084":
		return HDRNone
	case s.HDR10Plus:
		return HDR10Plus
	default:
		return HDR10
	}
}

// Chapter is one chapter mark.
type Chapter struct {
	Start time.Duration `json:"start"`
	End   time.Duration `json:"end"`
	Title string        `json:"title,omitempty"`
}

// AudioTracks returns the audio streams of p as tracks for the track choice (package trackpick):
// stream index, codec, language, title, default flag and channels, in stream order. Nil without a
// probe.
func (p *Probe) AudioTracks() []model.Track {
	if p == nil {
		return nil
	}
	var out []model.Track
	for _, s := range p.Streams {
		if s.Type == "audio" {
			out = append(out, model.Track{Index: s.Index, Kind: "audio", Codec: s.Codec, Language: s.Language,
				Title: s.Title, Default: s.Default, Forced: s.Forced, Channels: s.Channels})
		}
	}
	return out
}

// ChapterMarks maps the chapter marks of p onto the API's chapters, on the source timeline that HLS
// outputs and downloads keep (ADR 0003; the client maps both back to it). Empty, never nil, without
// a probe. Playback and the download manifest of a film or an episode read their chapters here.
func (p *Probe) ChapterMarks() []model.Chapter {
	out := []model.Chapter{}
	if p == nil {
		return out
	}
	for _, c := range p.Chapters {
		out = append(out, model.Chapter{StartMs: c.Start.Milliseconds(), EndMs: c.End.Milliseconds(), Title: c.Title})
	}
	return out
}

// ffprobe JSON output; numbers that ffprobe prints as strings stay strings here.
type rawProbe struct {
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		Size       string            `json:"size"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
	Streams []struct {
		Index          int    `json:"index"`
		CodecType      string `json:"codec_type"`
		CodecName      string `json:"codec_name"`
		Profile        string `json:"profile"`
		Level          int    `json:"level"`
		Width          int    `json:"width"`
		Height         int    `json:"height"`
		AvgFrameRate   string `json:"avg_frame_rate"`
		PixFmt         string `json:"pix_fmt"`
		SAR            string `json:"sample_aspect_ratio"`
		ColorTransfer  string `json:"color_transfer"`
		ColorPrimaries string `json:"color_primaries"`
		Channels       int    `json:"channels"`
		ChannelLayout  string `json:"channel_layout"`
		SampleRate     string `json:"sample_rate"`
		BitRate        string `json:"bit_rate"`
		Tags           struct {
			Language string `json:"language"`
			Title    string `json:"title"`
			BPS      string `json:"BPS"`     // mkvmerge statistics tag of Matroska streams
			BPSEng   string `json:"BPS-eng"` // the same tag in older mkvmerge files
		} `json:"tags"`
		Disposition struct {
			Default         int `json:"default"`
			Forced          int `json:"forced"`
			HearingImpaired int `json:"hearing_impaired"`
			AttachedPic     int `json:"attached_pic"`
		} `json:"disposition"`
		SideData []struct {
			Type       string `json:"side_data_type"`
			DVProfile  int    `json:"dv_profile"`
			DVBLCompat int    `json:"dv_bl_signal_compatibility_id"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Chapters []struct {
		StartTime string `json:"start_time"`
		EndTime   string `json:"end_time"`
		Tags      struct {
			Title string `json:"title"`
		} `json:"tags"`
	} `json:"chapters"`
}

// Probe runs `ffprobe -v error -print_format json -show_format -show_streams -show_chapters` on
// the absolute path (resolved through package paths by the caller) and parses the result.
//
// A failure that is a property of the file (ffprobe ran and exited with an error, or its output
// does not parse) is a *FileError; any other failure (ffprobe missing or not configured, the
// process could not start, the context ended) is returned as is, so the caller can retry it.
//
// HDR10+ metadata is per frame (SEI), invisible in the stream list: for a PQ main video stream a
// second ffprobe call reads the side data of its first frame (ParseFrameSideData) and sets
// Stream.HDR10Plus. A file error of that call leaves HDR10Plus false.
func (r Runner) Probe(ctx context.Context, path string) (Probe, error) {
	out, err := r.ffprobe(ctx, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "-show_chapters", path)
	if err != nil {
		return Probe{}, err
	}
	p, err := ParseProbe(out)
	if err != nil {
		return Probe{}, &FileError{err: err}
	}
	i := slices.IndexFunc(p.Streams, func(s Stream) bool { return s.Type == "video" && !s.AttachedPic })
	if i < 0 || p.Streams[i].ColorTransfer != "smpte2084" {
		return p, nil
	}
	out, err = r.ffprobe(ctx, "-v", "error", "-print_format", "json", "-select_streams", strconv.Itoa(p.Streams[i].Index),
		"-read_intervals", "%+#1", "-show_entries", "frame=side_data_list:frame_side_data=side_data_type", path)
	var fe *FileError
	switch {
	case errors.As(err, &fe):
		return p, nil
	case err != nil:
		return Probe{}, err
	}
	hdr10Plus, perr := ParseFrameSideData(out) // unreadable side data only means no HDR10+
	p.Streams[i].HDR10Plus = perr == nil && hdr10Plus
	return p, nil
}

// hdr10PlusSideData is the prefix ffprobe prints for SMPTE ST 2094-40 dynamic metadata, for
// example "HDR Dynamic Metadata SMPTE2094-40 (HDR10+)".
const hdr10PlusSideData = "HDR Dynamic Metadata SMPTE2094-40"

// ParseFrameSideData parses the JSON of `ffprobe -show_entries
// frame=side_data_list:frame_side_data=side_data_type` and reports whether a frame carries HDR10+
// (SMPTE ST 2094-40) dynamic metadata.
func ParseFrameSideData(data []byte) (hdr10Plus bool, err error) {
	var raw struct {
		Frames []struct {
			SideData []struct {
				Type string `json:"side_data_type"`
			} `json:"side_data_list"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return false, fmt.Errorf("parse ffprobe frame side data: %w", err)
	}
	for _, f := range raw.Frames {
		for _, sd := range f.SideData {
			if strings.HasPrefix(sd.Type, hdr10PlusSideData) {
				return true, nil
			}
		}
	}
	return false, nil
}

// FileError is a probe failure caused by the file itself: ffprobe exited with an error (not a
// media file, damaged) or printed output that does not parse.
type FileError struct{ err error }

// systemFailures are the operating system messages ffprobe prints when it cannot open or read its
// input (a network share that dropped, a file gone for a moment); such an exit says nothing about
// the file, so it is not a FileError.
var systemFailures = []string{
	"Input/output error", "No such file or directory", "Permission denied", "Resource temporarily unavailable",
	"Stale file handle", "Host is down", "Connection timed out",
}

func (e *FileError) Error() string { return e.err.Error() }

func (e *FileError) Unwrap() error { return e.err }

// ParseProbe parses the JSON output of ffprobe.
func ParseProbe(data []byte) (Probe, error) {
	var raw rawProbe
	if err := json.Unmarshal(data, &raw); err != nil {
		return Probe{}, fmt.Errorf("parse ffprobe output: %w", err)
	}
	p := Probe{
		Format: Format{
			Name:     raw.Format.FormatName,
			Duration: seconds(raw.Format.Duration),
			Size:     integer(raw.Format.Size),
			BitRate:  integer(raw.Format.BitRate),
			Tags:     lowerKeys(raw.Format.Tags),
		},
		Streams:  make([]Stream, 0, len(raw.Streams)),
		Chapters: make([]Chapter, 0, len(raw.Chapters)),
	}
	for _, s := range raw.Streams {
		dvProfile, dvCompat := 0, 0
		for _, sd := range s.SideData {
			if strings.HasPrefix(sd.Type, "DOVI configuration") {
				dvProfile, dvCompat = sd.DVProfile, sd.DVBLCompat
			}
		}
		p.Streams = append(p.Streams, Stream{
			DolbyVisionProfile:  dvProfile,
			DolbyVisionBLCompat: dvCompat,
			Index:               s.Index,
			Type:                s.CodecType,
			Codec:               s.CodecName,
			Profile:             s.Profile,
			Level:               s.Level,
			Width:               s.Width,
			Height:              s.Height,
			FrameRate:           frameRate(s.CodecType, s.AvgFrameRate),
			PixFmt:              s.PixFmt,
			SAR:                 videoSAR(s.CodecType, s.SAR),
			ColorTransfer:       s.ColorTransfer,
			ColorPrimaries:      s.ColorPrimaries,
			Channels:            s.Channels,
			ChannelLayout:       s.ChannelLayout,
			SampleRate:          int(integer(s.SampleRate)),
			BitRate:             audioBitRate(s.CodecType, s.BitRate, s.Tags.BPS, s.Tags.BPSEng),
			Language:            s.Tags.Language,
			Title:               s.Tags.Title,
			Default:             s.Disposition.Default == 1,
			Forced:              s.Disposition.Forced == 1,
			HearingImpaired:     s.Disposition.HearingImpaired == 1,
			AttachedPic:         s.Disposition.AttachedPic == 1,
		})
	}
	for _, c := range raw.Chapters {
		p.Chapters = append(p.Chapters, Chapter{Start: seconds(c.StartTime), End: seconds(c.EndTime), Title: c.Tags.Title})
	}
	if p.Format.Name == "" && len(p.Streams) == 0 {
		return Probe{}, errors.New("ffprobe found no format and no streams")
	}
	return p, nil
}

// audioBitRate is the bit rate of an audio stream from ffprobe's bit_rate or the Matroska tag BPS
// (BPS-eng); 0 for other stream types and when neither is a positive number.
func audioBitRate(codecType string, values ...string) int64 {
	if codecType != "audio" {
		return 0
	}
	for _, v := range values {
		if n := integer(v); n > 0 {
			return n
		}
	}
	return 0
}

// CopyableVideo reports whether a video codec (the ffprobe codec_name, lower case) can be copied
// into an HLS remux: H.264, HEVC, AV1 and VP9. Playback decisions and the keyframe index both
// ask it, so a file the server never remuxes is not indexed either. Whether a given client plays
// the copied stream (HEVC on Safari) is the playback decision, not this one.
func CopyableVideo(codec string) bool {
	switch codec {
	case "h264", "hevc", "av1", "vp9":
		return true
	}
	return false
}

// Keyframes returns the presentation times of the key frames of the first video stream, sorted.
// It only demuxes (`-show_entries packet=pts_time,flags`), so it reads the file once without
// decoding; packets whose flags contain K are key frames. A remux plan needs this index
// (Source.Keyframes): NewPlan returns ErrNoKeyframes without it.
func (r Runner) Keyframes(ctx context.Context, path string) ([]time.Duration, error) {
	out, err := r.ffprobe(ctx, "-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", path)
	if err != nil {
		return nil, err
	}
	return ParseKeyframes(out), nil
}

// ErrKeyframeMismatch: VerifyKeyframes found an entry of the index that is not a keyframe of the
// file (or not at its time); the caller discards the index and falls back to the full read.
var ErrKeyframeMismatch = errors.New("keyframe index does not match the file")

// Sample of VerifyKeyframes (concept 14, 6.2).
const (
	verifyHeadPackets = 30 // video packets read from the start of the file
	verifySamples     = 2  // random entries checked behind entry 0
	// verifySeekSlack is added to each sampled entry for the seek: ffprobe seeks to the keyframe
	// at or before the target, and an entry is rounded to milliseconds, so the real keyframe may
	// lie up to half a millisecond behind it.
	verifySeekSlack = time.Millisecond
)

// VerifyKeyframes checks a keyframe index from the container (package mediaindex) against the
// packets ffmpeg demuxes from the file at abs (concept 14, 6.2, I-2), in one ffprobe call with
// three read intervals: the first keyframe among the first video packets must be entry 0, and
// the first video packet at two random entries (chosen by seed, so a file is always checked at
// the same entries) must be a keyframe within remuxCutDelta of the entry. A mismatch is
// ErrKeyframeMismatch; a failure of ffprobe is returned as Probe returns it.
func (r Runner) VerifyKeyframes(ctx context.Context, abs string, at []time.Duration, seed uint64) error {
	if len(at) == 0 {
		return fmt.Errorf("%w: empty index", ErrKeyframeMismatch)
	}
	picks := verifyPicks(at, seed)
	out, err := r.ffprobe(ctx, verifyKeyframesArgs(abs, picks)...)
	if err != nil {
		return err
	}
	return checkVerifyPackets(out, at[0], picks)
}

// verifyPicks returns up to verifySamples distinct entries of at behind entry 0, sorted, chosen
// by a generator seeded with seed.
func verifyPicks(at []time.Duration, seed uint64) []time.Duration {
	rest := at[1:]
	n := min(verifySamples, len(rest))
	rng := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // G404: a repeatable sample, not a secret
	idx := rng.Perm(len(rest))[:n]
	slices.Sort(idx)
	picks := make([]time.Duration, n)
	for i, j := range idx {
		picks[i] = rest[j]
	}
	return picks
}

// verifyKeyframesArgs is the ffprobe argument list of VerifyKeyframes: the head interval, then one
// packet at each pick; the times are formatted from time.Duration, the path is its own argument.
func verifyKeyframesArgs(abs string, picks []time.Duration) []string {
	intervals := []string{"%+#" + strconv.Itoa(verifyHeadPackets)}
	for _, p := range picks {
		intervals = append(intervals, intervalSeconds(p+verifySeekSlack)+"%+#1")
	}
	return []string{"-v", "error", "-select_streams", "v:0", "-show_entries", "packet=pts_time,flags",
		"-read_intervals", strings.Join(intervals, ","), "-of", "csv=p=0", abs}
}

// intervalSeconds formats a non-negative time as seconds with millisecond precision ("75.001").
func intervalSeconds(d time.Duration) string {
	ms := max(d.Milliseconds(), 0)
	return fmt.Sprintf("%d.%03d", ms/1000, ms%1000)
}

// verifyPacket is one `pts_time,flags` line of VerifyKeyframes.
type verifyPacket struct {
	pts time.Duration
	key bool
	ok  bool // false when the line has no time
}

// checkVerifyPackets checks the output of verifyKeyframesArgs: the last len(picks) packets belong
// to the picks (one each), the ones before them to the head.
func checkVerifyPackets(out []byte, first time.Duration, picks []time.Duration) error {
	var packets []verifyPacket
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		pts, flags, _ := strings.Cut(line, ",")
		f, err := strconv.ParseFloat(pts, 64)
		ok := err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
		packets = append(packets, verifyPacket{pts: time.Duration(math.Round(f * float64(time.Second))), key: strings.Contains(flags, "K"), ok: ok})
	}
	if len(packets) < len(picks)+1 {
		return fmt.Errorf("%w: %d packets for %d intervals", ErrKeyframeMismatch, len(packets), len(picks)+1)
	}
	head, tail := packets[:len(packets)-len(picks)], packets[len(packets)-len(picks):]
	near := func(p verifyPacket, want time.Duration) bool {
		return p.ok && p.key && p.pts-want <= remuxCutDelta && want-p.pts <= remuxCutDelta
	}
	i := slices.IndexFunc(head, func(p verifyPacket) bool { return p.ok && p.key })
	switch {
	case i < 0:
		return fmt.Errorf("%w: no keyframe among the first %d packets", ErrKeyframeMismatch, len(head))
	case !near(head[i], first):
		return fmt.Errorf("%w: first keyframe at %v, entry 0 at %v", ErrKeyframeMismatch, head[i].pts, first)
	}
	for j, p := range tail {
		if !near(p, picks[j]) {
			return fmt.Errorf("%w: packet at entry %v is at %v, keyframe %v", ErrKeyframeMismatch, picks[j], p.pts, p.key)
		}
	}
	return nil
}

// ParseKeyframes parses `pts_time,flags` CSV lines and keeps the key frames, sorted and without
// duplicates. Lines without a time (N/A) are skipped.
func ParseKeyframes(data []byte) []time.Duration {
	var res []time.Duration
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		pts, flags, ok := strings.Cut(strings.TrimSpace(sc.Text()), ",")
		if !ok || !strings.Contains(flags, "K") {
			continue
		}
		f, err := strconv.ParseFloat(pts, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		res = append(res, time.Duration(math.Round(f*float64(time.Second))))
	}
	slices.Sort(res)
	return slices.Compact(res)
}

func (r Runner) ffprobe(ctx context.Context, args ...string) ([]byte, error) {
	if r.FFprobePath == "" {
		return nil, errors.New("ffprobe path is not configured")
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, r.FFprobePath, args...) //nolint:gosec // G204: configured binary, fixed argument list, path resolved by package paths
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		wrapped := fmt.Errorf("ffprobe: %w: %s", err, msg)
		var exit *exec.ExitError
		if errors.As(err, &exit) && ctx.Err() == nil && !slices.ContainsFunc(systemFailures, func(s string) bool { return strings.Contains(msg, s) }) {
			return nil, &FileError{err: wrapped}
		}
		return nil, wrapped
	}
	return out, nil
}

// lowerKeys returns the tags with lower-case keys and trimmed values, without empty values; nil
// for none. Of two keys that differ in case only, the first in key order wins.
func lowerKeys(tags map[string]string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	out := make(map[string]string, len(tags))
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := strings.TrimSpace(tags[k])
		lk := strings.ToLower(k)
		if _, dup := out[lk]; v == "" || dup {
			continue
		}
		out[lk] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func seconds(s string) time.Duration {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0
	}
	return time.Duration(math.Round(f * float64(time.Second)))
}

// frameRate parses the ffprobe avg_frame_rate of a video stream ("24000/1001", "25/1") into
// frames per second, rounded to three decimals; 0 for other streams and for "0/0" or garbage.
func frameRate(codecType, s string) float64 {
	if codecType != "video" {
		return 0
	}
	num, den, ok := strings.Cut(strings.TrimSpace(s), "/")
	if !ok {
		den = "1"
	}
	n, errN := strconv.ParseFloat(num, 64)
	d, errD := strconv.ParseFloat(den, 64)
	if errN != nil || errD != nil || n <= 0 || d <= 0 || math.IsInf(n/d, 0) {
		return 0
	}
	return math.Round(n/d*1000) / 1000
}

func integer(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// videoSAR keeps the sample aspect ratio of a video stream when it is known and not square
// ("0:1" is unknown, "1:1" the default), so probes of square-pixel files stay as they were.
func videoSAR(codecType, sar string) string {
	if codecType != "video" || sar == "" || sar == "0:1" || sar == "1:1" || sar == "N/A" {
		return ""
	}
	return sar
}
