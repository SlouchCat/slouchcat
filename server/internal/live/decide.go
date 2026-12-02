package live

import (
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The decision per live session (concept 28, architecture T-12, T-14, T-15 and 7.1 to 7.6;
// client compatibility 16): from the stored parameters of the channel, the capabilities the
// client reports for live TV («what my player plays in TS segments», contract 1.46.0), the limits
// of account and profile and the chosen output, the server picks one of three paths with a
// stable reason. The client implements no part of it (CLAUDE.md rule 12).
//
//   - original: Go cuts the segments; tracks are chosen by dropping PIDs, no ffmpeg (T-12).
//   - audio_transcode: the picture is copied, the sound becomes AAC (0.25 units).
//   - video_transcode: H.264 through the video chain of the backend, with the deinterlacer for
//     an interlaced source (T-15), on the quality ladder of file playback.
//
// Without containment no live ffmpeg runs (E-28-04 (b)): a channel whose picture needs a transcode
// is not playable for this client, with the refusal ReasonContainment. A channel whose picture
// plays and only whose sound needs a transcode (AC-3 in the browser) plays on the original path
// without its sound: Go drops the audio PIDs (mpegts.Filter), and the decision names why
// (AudioOmitted ReasonContainment, the notice audio_needs_transcode). Auslegung der Bau-Session
// on request of the main session, 29 November 2026. A channel with segments over 10 s and no session
// buffer goes into the video transcode where containment is in force; without it the session takes
// the original from the ring as long as the newest complete segment stays in it with a margin
// (seventh addendum to question 37, point 9; up to 12 s, hub.NewestHeld): the ring keeps its
// length of T-7 (at most 30 s), and the session lists the complete segments it still holds. Longer
// segments without containment are refused as before (Auslegung der Bau-Session, review M-1).
//
// The browser plays through the slim build of hls.js, which reads in TS segments only H.264 with
// AAC, and MP2/MP3 where the browser reports MP3 (04 7.1, 7.3). The server keeps to that even if a
// browser reports more: HEVC, AC-3 and E-AC-3 in TS give a black picture or silent sound without
// an error there (finding V-2), so the rule applies before the player sees the stream. A browser
// never shows interlacing cleanly (T-15). Safari's own player takes HEVC only in fMP4 and
// removes interlacing by assumption only (M-6): both go into the video transcode as well.

// Paths of a live decision (LiveDecision.path).
const (
	PathOriginal       = "original"
	PathAudioTranscode = "audio_transcode"
	PathVideoTranscode = "video_transcode"
)

// Reasons of a live decision (LiveDecision.reason), the words of the playback decision where they
// mean the same.
const (
	ReasonAudioCodec  = "audio_codec"  // the player cannot play the sound codec in TS
	ReasonVideoCodec  = "video_codec"  // the player cannot play the picture codec in TS
	ReasonInterlaced  = "interlaced"   // interlaced source, the player does not show it cleanly
	ReasonHDR         = "hdr"          // HDR source, the display shows no HDR: tonemap to SDR
	ReasonLongSegment = "long_segment" // segments over 10 s without session buffer: with containment, or over 12 s (T-7)
	ReasonMaxHeight   = "max_height"   // higher than the limit of account or profile
	ReasonBandwidth   = "bandwidth"    // above the bit rate limit of account or profile
	ReasonQuality     = "quality"      // a quality below the source was chosen
	// ReasonContainment is the refusal of a decision that needs a transcode on a host without
	// containment: «auf diesem Server nicht abspielbar: Eindämmung nicht verfügbar».
	ReasonContainment = "containment_unavailable"
)

// Player is the player of the client, which decides what plays in TS segments.
type Player string

const (
	PlayerHLSJS  Player = "hlsjs"  // the web app: slim build of hls.js
	PlayerNative Player = "native" // the system's HLS player (Safari, iPhone, iPad; not promised, E-28-12 (b))
	PlayerMedia3 Player = "media3" // the Android apps
)

// PlayerFor returns the player of a session: the apps (bearer kinds app and tv) play with Media3;
// a browser that reports native HLS uses the system's player, every other browser hls.js.
func PlayerFor(caps *model.PlaybackCapabilities, appClient bool) Player {
	switch {
	case appClient:
		return PlayerMedia3
	case caps != nil && caps.HLS == "native":
		return PlayerNative
	default:
		return PlayerHLSJS
	}
}

// ChannelAudio is an audio track of a channel (stored stream parameters).
type ChannelAudio struct {
	PID      uint16
	Codec    string // mpegts codec names
	Channels int
	Language string
}

// ChannelSubtitle is a subtitle or teletext track of a channel.
type ChannelSubtitle struct {
	PID      uint16
	Codec    string // dvb_subtitle, dvb_teletext
	Language string
}

// ChannelParams are the stored stream parameters of a channel: the tables Go read and the probe
// (T-14). Changing parameters start a new section and a new decision (T-6).
type ChannelParams struct {
	VideoPID  uint16
	Video     transcode.LiveVideo
	Audio     []ChannelAudio
	Subtitles []ChannelSubtitle
	Bitrate   int64         // bit/s, the moving average of the ring; 0 = unknown
	Segment   time.Duration // longest GOP of the ring (the segment of the direct path); 0 = unknown
}

// DecideRequest is the input of Decide.
type DecideRequest struct {
	Channel ChannelParams
	// Caps are the live capabilities of the device (nil: H.264 and AAC, the cautious assumption of
	// 04 7.1); InterlacedOK is PlaybackCapabilities.interlacedOk.
	Caps         *model.PlaybackCapabilities
	InterlacedOK bool
	Player       Player
	Limits       model.PlaybackLimits // effective limits of account and profile
	Quality      string               // "", auto or a rung of the ladder
	AudioTrack   *int                 // index into Channel.Audio; nil = the first track
	// SubtitleTrack is an index into Channel.Subtitles; nil or -1 = none.
	SubtitleTrack *int
	// SessionBuffer: the session has its own buffer (right «Timeshift», stage 4); false in 1a.
	SessionBuffer bool
	// Transcode is the host: whether live ffmpeg runs contained, and its backend.
	Transcode Host
}

// Host is what the server offers for live transcodes.
type Host struct {
	Available bool // containment in force (transcode.Live.Available)
	Caps      transcode.Capabilities
}

// Decision is how the server delivers the channel to the device.
type Decision struct {
	Path   string
	Reason string // why not the original; "" for the original
	// Playable is false when the path needs a transcode and the host has no containment; Refusal
	// then says why (ReasonContainment).
	Playable bool
	Refusal  string
	// AudioOmitted names why the sound is left out of a playable original (ReasonContainment:
	// it needs a transcode and the host has no containment); "" when it plays.
	AudioOmitted string
	Hardware     bool    // a video transcode on a GPU
	CappedTo     string  // the rung the limits capped the output to («Höchstens 720p»), else ""
	Cost         float64 // admission units (0 for the original)
	// Audio and Subtitle are the chosen indexes into the channel's tracks (-1 = none).
	Audio, Subtitle int
	// Drop are the PIDs the session's stream leaves out: the direct path's track choice, and for a
	// transcode everything ffmpeg does not need.
	Drop []uint16
	// Target is the ffmpeg output of a transcode path, nil for the original.
	Target *transcode.LiveTarget
}

// What the slim hls.js build reads in TS segments (04 7.1; Nachprüfung Nr. 13).
var (
	hlsjsVideo = []string{mpegts.CodecH264}
	hlsjsAudio = []string{mpegts.CodecAAC, mpegts.CodecMP2, "mp3"}
)

// audioCopyTS are the source codecs a transcode may copy next to an encoded picture when the
// player plays them (the TS muxer carries all of them).
var audioCopyTS = []string{mpegts.CodecAAC, mpegts.CodecMP2, mpegts.CodecAACLATM, mpegts.CodecAC3, mpegts.CodecEAC3}

// defaultLiveCaps is the cautious assumption without a report: H.264 without interlacing, AAC.
var defaultLiveCaps = model.PlaybackCapabilities{Video: []string{mpegts.CodecH264}, Audio: []string{mpegts.CodecAAC}, HLS: "mse"}

// effective is what the player of the session plays in TS, from the report and the player.
type effective struct {
	video, audio, subtitles []string
	interlaced, hdr         bool
	maxAudioChannels        int
	selectsTracks           bool
}

func effectiveCaps(req DecideRequest) effective {
	c := defaultLiveCaps
	if req.Caps != nil {
		c = *req.Caps
	}
	e := effective{video: c.Video, audio: c.Audio, subtitles: c.Subtitles, interlaced: req.InterlacedOK, hdr: c.HDR,
		maxAudioChannels: c.MaxAudioChannels, selectsTracks: c.SelectsTracks}
	switch req.Player {
	case PlayerMedia3:
	case PlayerNative:
		// Apple's player takes HEVC only in fMP4, never in TS (Nachprüfung Nr. 8); interlacing:
		// video transcode until M-6 shows otherwise.
		e.video = intersect(e.video, []string{mpegts.CodecH264})
		e.interlaced, e.subtitles, e.selectsTracks = false, nil, false
	default:
		e.video = intersect(e.video, hlsjsVideo)
		e.audio = intersect(e.audio, hlsjsAudio)
		// MP2 plays where the browser reports MP3 (04 7.3).
		if slices.Contains(e.audio, "mp3") && !slices.Contains(e.audio, mpegts.CodecMP2) {
			e.audio = append(e.audio, mpegts.CodecMP2)
		}
		e.interlaced, e.subtitles, e.selectsTracks = false, nil, false
	}
	return e
}

func intersect(have, allowed []string) []string {
	var out []string
	for _, v := range have {
		if slices.Contains(allowed, v) {
			out = append(out, v)
		}
	}
	return out
}

// Decide decides the path of a live session. It is a pure function of its input.
func Decide(req DecideRequest) Decision {
	ch := req.Channel
	e := effectiveCaps(req)
	d := Decision{Path: PathOriginal, Playable: true, Audio: -1, Subtitle: -1}

	// Tracks: the chosen audio track (else the first), a subtitle only where the player draws it.
	if n := len(ch.Audio); n > 0 {
		d.Audio = 0
		if req.AudioTrack != nil && *req.AudioTrack >= 0 && *req.AudioTrack < n {
			d.Audio = *req.AudioTrack
		}
	}
	if s := req.SubtitleTrack; s != nil && *s >= 0 && *s < len(ch.Subtitles) &&
		slices.Contains(e.subtitles, ch.Subtitles[*s].Codec) && ch.Subtitles[*s].Codec == mpegts.CodecDVBSubtitle {
		d.Subtitle = *s
	}

	v := ch.Video
	videoReason := ""
	switch {
	case !slices.Contains(e.video, v.Codec):
		videoReason = ReasonVideoCodec
	case v.Interlaced && !e.interlaced:
		videoReason = ReasonInterlaced
	case v.HDR && !e.hdr:
		videoReason = ReasonHDR
	case ch.Segment > 0 && !hub.DirectFromRing(ch.Segment) && !req.SessionBuffer &&
		(req.Transcode.Available || !hub.NewestHeld(ch.Segment)):
		// Without containment long segments play directly from the ring while it holds the
		// newest complete one with a margin (point 9, up to 12 s); the other reasons below still
		// apply and, without containment, refuse.
		videoReason = ReasonLongSegment
	case req.Limits.MaxHeight > 0 && v.Height > req.Limits.MaxHeight:
		videoReason = ReasonMaxHeight
	case req.Limits.MaxBitrateKbps > 0 && ch.Bitrate > int64(req.Limits.MaxBitrateKbps)*1000:
		videoReason = ReasonBandwidth
	case qualityBelow(req.Quality, v.Height):
		videoReason = ReasonQuality
	}
	audioOK := d.Audio < 0 || slices.Contains(e.audio, ch.Audio[d.Audio].Codec)

	switch {
	case videoReason != "":
		d.Path, d.Reason = PathVideoTranscode, videoReason
		t := videoTarget(req, e, d.Audio, audioOK)
		d.Target, d.Hardware = &t, req.Transcode.Caps.Backend != transcode.BackendSoftware && req.Transcode.Caps.Backend != ""
		if m := req.Limits.MaxHeight; m > 0 && v.Height > m {
			d.CappedTo = transcode.QualityFor(m)
		}
	case !audioOK && !req.Transcode.Available:
		// The picture plays as it comes; the sound would need ffmpeg, which runs only contained.
		d.Reason, d.AudioOmitted, d.Audio = ReasonAudioCodec, ReasonContainment, -1
	case !audioOK:
		d.Path, d.Reason = PathAudioTranscode, ReasonAudioCodec
		a := ch.Audio[d.Audio]
		t := transcode.LiveTarget{VideoPID: ch.VideoPID, Video: v, VideoCopy: true, AudioPID: a.PID, AudioCodec: a.Codec,
			AudioChannels: audioChannels(e, a)}
		d.Target = &t
	}
	if d.Target != nil {
		d.Cost = transcode.LiveCost(req.Transcode.Caps, *d.Target)
		if !req.Transcode.Available {
			d.Playable, d.Refusal, d.Cost = false, ReasonContainment, 0
		}
	}
	d.Drop = dropList(ch, d, e)
	return d
}

// qualityBelow reports whether q names a rung below the rung of a source of height h.
func qualityBelow(q string, h int) bool {
	if q == "" || q == model.QualityAuto || q == model.QualityOriginal {
		return false
	}
	return rungHeight(q) > 0 && rungHeight(q) < rungHeight(transcode.QualityFor(h))
}

// rungHeight is the height of a rung name, 0 for an unknown name.
func rungHeight(q string) int {
	for _, r := range transcode.Rungs(transcode.MaxOutputHeight(transcode.BackendNVENC, false)) {
		if r.Quality == q {
			return r.Height
		}
	}
	return 0
}

// videoTarget is the output of a video transcode: the source height lowered to the limit of
// account and profile, to the chosen rung and to what the backend encodes; the bit rate of that
// rung, lowered to the bit rate limit minus the sound.
func videoTarget(req DecideRequest, e effective, audio int, audioOK bool) transcode.LiveTarget {
	ch := req.Channel
	v := ch.Video
	src := v.Height
	if src <= 0 {
		src = 1080
	}
	height := min(src, transcode.MaxOutputHeight(req.Transcode.Caps.Backend, v.HDR && !e.hdr && !req.Transcode.Caps.HWTonemap))
	if req.Limits.MaxHeight > 0 {
		height = min(height, req.Limits.MaxHeight)
	}
	if h := rungHeight(req.Quality); h > 0 {
		height = min(height, h)
	}
	var rate int
	for _, r := range transcode.Rungs(transcode.MaxOutputHeight(transcode.BackendNVENC, false)) {
		if r.Height >= height {
			rate = r.Bitrate
		}
	}
	t := transcode.LiveTarget{VideoPID: ch.VideoPID, Video: v, Deinterlace: v.Interlaced, Tonemap: v.HDR && !e.hdr}
	if audio >= 0 {
		a := ch.Audio[audio]
		t.AudioPID, t.AudioCodec = a.PID, a.Codec
		t.AudioCopy = audioOK && slices.Contains(audioCopyTS, a.Codec)
		if !t.AudioCopy {
			t.AudioChannels = audioChannels(e, a)
		}
	}
	if req.Limits.MaxBitrateKbps > 0 {
		sound := 0
		if audio >= 0 {
			sound = transcode.EncodeAudioBitrate("", max(t.AudioChannels, 2))
		}
		rate = min(rate, max(req.Limits.MaxBitrateKbps*1000-sound, 100_000))
	}
	w := v.Width
	if w <= 0 {
		w = (src*16/9 + 1) &^ 1
	}
	t.Width, t.Height = transcode.FitSize(w, src, height)
	t.VideoBitrate = rate
	return t
}

// audioChannels is the channel count of an AAC encode: 5.1 when the device reports 6 or more
// channels and the source has them, else stereo (0).
func audioChannels(e effective, a ChannelAudio) int {
	if e.maxAudioChannels >= 6 && a.Channels >= 6 {
		return 6
	}
	return 0
}

// dropList returns the PIDs the stream of the session leaves out. The original keeps the video,
// the chosen sound (all sounds for a player that picks tracks itself) and the chosen DVB
// subtitle; teletext reaches no client before stage E. A transcode gets video and sound only.
func dropList(ch ChannelParams, d Decision, e effective) []uint16 {
	var drop []uint16
	for i, a := range ch.Audio {
		if d.AudioOmitted != "" || (i != d.Audio && (d.Target != nil || !e.selectsTracks)) {
			drop = append(drop, a.PID)
		}
	}
	for i, s := range ch.Subtitles {
		keep := d.Target == nil && s.Codec == mpegts.CodecDVBSubtitle && (i == d.Subtitle || (e.selectsTracks && slices.Contains(e.subtitles, s.Codec)))
		if !keep {
			drop = append(drop, s.PID)
		}
	}
	return drop
}
