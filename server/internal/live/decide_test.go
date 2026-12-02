package live

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The decision per session (AK-L-298 every cell of the matrix in 04 7.6, the decision parts of
// AK-L-002, -068, -069, -070, -071, -072, -078, -250, -321, -341 (a)).

// Test channels after 17 Q-A … Q-P (parameters as the tables and the probe report them).
func h264(interlaced bool, h int) transcode.LiveVideo {
	return transcode.LiveVideo{Codec: "h264", Width: h * 16 / 9, Height: h, Interlaced: interlaced, FrameRateNum: 25, FrameRateDen: 1, PixFmt: "yuv420p"}
}

func channel(v transcode.LiveVideo, audio ...string) ChannelParams {
	ch := ChannelParams{VideoPID: 0x100, Video: v, Bitrate: 8_000_000, Segment: 2 * time.Second}
	for i, a := range audio {
		ch.Audio = append(ch.Audio, ChannelAudio{PID: 0x101 + uint16(i), Codec: a, Channels: 2, Language: "deu"})
	}
	return ch
}

var (
	qB    = channel(h264(false, 1080), "aac")
	qMP2  = channel(h264(false, 1080), "mp2")
	qLATM = channel(h264(false, 1080), "aac_latm")
	qAC3  = channel(h264(false, 720), "ac3")
	qEAC3 = channel(h264(false, 720), "eac3")
	qE    = channel(h264(true, 1080), "mp2")
	qF    = channel(transcode.LiveVideo{Codec: "mpeg2video", Width: 720, Height: 576, Interlaced: true, FrameRateNum: 25, FrameRateDen: 1}, "mp2")
	qG    = channel(transcode.LiveVideo{Codec: "hevc", Width: 3840, Height: 2160, FrameRateNum: 50, FrameRateDen: 1, PixFmt: "yuv420p10le"}, "eac3")
	qP    = func() ChannelParams { c := qB; c.Segment = 12 * time.Second; return c }()
)

// Clients of the matrix: a browser (hls.js) that reports what a desktop Chrome would, MP3
// included; Safari; a Media3 device that decodes everything; a Media3 device that decodes little.
type client struct {
	player     Player
	caps       *model.PlaybackCapabilities
	interlaced bool
}

var (
	browser = client{PlayerHLSJS, &model.PlaybackCapabilities{Video: []string{"h264", "hevc", "av1"}, Audio: []string{"aac", "mp3", "ac3", "eac3", "opus"}, HLS: "mse"}, true}
	// browserNoMP3 reports no MP3 (MP2 then needs the audio transcode).
	browserNoMP3 = client{PlayerHLSJS, &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse"}, false}
	safari       = client{PlayerNative, &model.PlaybackCapabilities{Video: []string{"h264", "hevc"}, Audio: []string{"aac", "ac3", "eac3"}, HLS: "native"}, true}
	media3Full   = client{PlayerMedia3, &model.PlaybackCapabilities{Video: []string{"h264", "hevc", "mpeg2video"},
		Audio: []string{"aac", "mp2", "aac_latm", "ac3", "eac3"}, HLS: "mse", HDR: true}, true}
	media3Basic = client{PlayerMedia3, &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse"}, false}
)

var host = Host{Available: true, Caps: transcode.Capabilities{Backend: transcode.BackendSoftware}}

func decideFor(ch ChannelParams, c client) Decision {
	return Decide(DecideRequest{Channel: ch, Caps: c.caps, InterlacedOK: c.interlaced, Player: c.player, Transcode: host})
}

// TestDecisionMatrix is the table of 04 7.6 cell by cell (AK-L-298, 0 deviations).
func TestDecisionMatrix(t *testing.T) {
	type cell struct {
		c      client
		path   string
		reason string
	}
	rows := []struct {
		name  string
		ch    ChannelParams
		cells []cell
	}{
		{"H.264 progressive, AAC", qB, []cell{
			{browser, PathOriginal, ""}, {safari, PathOriginal, ""}, {media3Full, PathOriginal, ""}, {media3Basic, PathOriginal, ""}}},
		{"H.264 progressive, MP2", qMP2, []cell{
			{browser, PathOriginal, ""}, {browserNoMP3, PathAudioTranscode, ReasonAudioCodec},
			{safari, PathAudioTranscode, ReasonAudioCodec}, {media3Full, PathOriginal, ""}, {media3Basic, PathAudioTranscode, ReasonAudioCodec}}},
		{"H.264 progressive, AAC-LATM", qLATM, []cell{
			{browser, PathAudioTranscode, ReasonAudioCodec}, {safari, PathAudioTranscode, ReasonAudioCodec},
			{media3Full, PathOriginal, ""}, {media3Basic, PathAudioTranscode, ReasonAudioCodec}}},
		{"H.264 progressive, AC-3", qAC3, []cell{
			{browser, PathAudioTranscode, ReasonAudioCodec}, {safari, PathOriginal, ""},
			{media3Full, PathOriginal, ""}, {media3Basic, PathAudioTranscode, ReasonAudioCodec}}},
		{"H.264 progressive, E-AC-3", qEAC3, []cell{
			{browser, PathAudioTranscode, ReasonAudioCodec}, {safari, PathOriginal, ""},
			{media3Full, PathOriginal, ""}, {media3Basic, PathAudioTranscode, ReasonAudioCodec}}},
		{"H.264 interlaced (1080i)", qE, []cell{
			{browser, PathVideoTranscode, ReasonInterlaced}, {safari, PathVideoTranscode, ReasonInterlaced},
			{media3Full, PathOriginal, ""}, {media3Basic, PathVideoTranscode, ReasonInterlaced}}},
		{"MPEG-2 576i", qF, []cell{
			{browser, PathVideoTranscode, ReasonVideoCodec}, {safari, PathVideoTranscode, ReasonVideoCodec},
			{media3Full, PathOriginal, ""}, {media3Basic, PathVideoTranscode, ReasonVideoCodec}}},
		{"HEVC 2160p", qG, []cell{
			{browser, PathVideoTranscode, ReasonVideoCodec}, {safari, PathVideoTranscode, ReasonVideoCodec},
			{media3Full, PathOriginal, ""}, {media3Basic, PathVideoTranscode, ReasonVideoCodec}}},
		{"segments over 10 s, no session buffer, containment", qP, []cell{
			{browser, PathVideoTranscode, ReasonLongSegment}, {safari, PathVideoTranscode, ReasonLongSegment},
			{media3Full, PathVideoTranscode, ReasonLongSegment}, {media3Basic, PathVideoTranscode, ReasonLongSegment}}},
	}
	for _, row := range rows {
		for _, c := range row.cells {
			d := decideFor(row.ch, c.c)
			if d.Path != c.path || d.Reason != c.reason || !d.Playable {
				t.Errorf("%s on %s %v: path %s reason %q playable %v, want %s %q", row.name, c.c.player, c.c.caps.Audio, d.Path, d.Reason, d.Playable, c.path, c.reason)
			}
			if (d.Path == PathOriginal) != (d.Target == nil) {
				t.Errorf("%s on %s: path %s with target %v", row.name, c.c.player, d.Path, d.Target)
			}
		}
	}
	// With a session buffer (stage 4) the long segments play in the original on Media3.
	d := Decide(DecideRequest{Channel: qP, Caps: media3Full.caps, InterlacedOK: true, Player: PlayerMedia3, SessionBuffer: true, Transcode: host})
	if d.Path != PathOriginal {
		t.Errorf("long segments with session buffer: %s", d.Path)
	}
}

// AK-L-068, AK-L-069: the original costs nothing and needs no ffmpeg; the audio transcode copies
// the picture and costs 0.25.
func TestDecisionCosts(t *testing.T) {
	if d := decideFor(qB, browser); d.Path != PathOriginal || d.Cost != 0 || d.Target != nil {
		t.Errorf("original: %+v", d)
	}
	d := decideFor(qAC3, browser)
	if d.Path != PathAudioTranscode || d.Cost != 0.25 || !d.Target.VideoCopy || d.Target.AudioCopy || d.Target.AudioCodec != "ac3" {
		t.Errorf("audio transcode: %+v %+v", d, d.Target)
	}
	d = decideFor(qE, browser)
	if d.Path != PathVideoTranscode || d.Cost != 2 || !d.Target.Deinterlace || d.Target.Height != 1080 || d.Target.VideoCopy {
		t.Errorf("1080i video transcode: %+v %+v", d, d.Target)
	}
	if d.Hardware {
		t.Error("software backend reported as hardware")
	}
}

// AK-L-078, T-15: a browser never shows interlacing cleanly, whatever it reports; Media3 only
// when it reports interlacedOk.
func TestDecisionInterlacingNeverOriginalInTheBrowser(t *testing.T) {
	caps := &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac", "mp2"}, HLS: "mse"}
	for _, p := range []Player{PlayerHLSJS, PlayerNative} {
		d := Decide(DecideRequest{Channel: qE, Caps: caps, InterlacedOK: true, Player: p, Transcode: host})
		if d.Path != PathVideoTranscode || d.Reason != ReasonInterlaced || !d.Target.Deinterlace {
			t.Errorf("%s reporting interlacedOk: %+v", p, d)
		}
	}
	if d := Decide(DecideRequest{Channel: qE, Caps: caps, InterlacedOK: false, Player: PlayerMedia3, Transcode: host}); d.Path != PathVideoTranscode {
		t.Errorf("Media3 without interlacedOk: %s", d.Path)
	}
	if d := Decide(DecideRequest{Channel: qE, Caps: caps, InterlacedOK: true, Player: PlayerMedia3, Transcode: host}); d.Path != PathOriginal {
		t.Errorf("Media3 with interlacedOk: %s", d.Path)
	}
	// Without a report: the cautious assumption (H.264 without interlacing, AAC).
	if d := Decide(DecideRequest{Channel: qMP2, Player: PlayerMedia3, Transcode: host}); d.Path != PathAudioTranscode {
		t.Errorf("no report, MP2: %s", d.Path)
	}
}

// AK-L-002 (decision part): A browser → video transcode, B Media3 with interlacing and MP2 →
// original, C browser with the 720p limit → 720 lines, D like A gets its own decision.
func TestDecisionPerSessionOnOneChannel(t *testing.T) {
	a := decideFor(qE, browser)
	b := decideFor(qE, media3Full)
	c := Decide(DecideRequest{Channel: qE, Caps: browser.caps, Player: PlayerHLSJS, Limits: model.PlaybackLimits{MaxHeight: 720}, Transcode: host})
	d := decideFor(qE, browser)
	if a.Path != PathVideoTranscode || a.Target.Height != 1080 || b.Path != PathOriginal || c.Target.Height != 720 || c.CappedTo != model.Quality720 {
		t.Fatalf("A %+v, B %+v, C %+v", a.Target, b, c)
	}
	if a.Target == d.Target || !reflect.DeepEqual(*a.Target, *d.Target) {
		t.Fatal("A and D share a target or decide differently")
	}
}

// AK-L-071: the limits of account and profile cap height and bit rate of the output (no live rule
// of its own: the PlaybackLimits of file playback).
func TestDecisionKeepsTheLimits(t *testing.T) {
	cases := []struct {
		name   string
		limits model.PlaybackLimits
		ch     ChannelParams
		height int
		rate   int
		reason string
	}{
		{"A 720p 3 Mbit/s from 2160p", model.PlaybackLimits{MaxHeight: 720, MaxBitrateKbps: 3000}, qG, 720, 3_000_000 - 160_000, ReasonVideoCodec},
		{"B 1080p 8 Mbit/s from 2160p", model.PlaybackLimits{MaxHeight: 1080, MaxBitrateKbps: 8000}, qG, 1080, 8_000_000 - 160_000, ReasonVideoCodec},
		{"height limit on H.264", model.PlaybackLimits{MaxHeight: 480}, qB, 480, 2_000_000, ReasonMaxHeight},
		{"bit rate limit on H.264", model.PlaybackLimits{MaxBitrateKbps: 4000}, qB, 1080, 4_000_000 - 160_000, ReasonBandwidth},
	}
	for _, c := range cases {
		d := Decide(DecideRequest{Channel: c.ch, Caps: media3Basic.caps, Player: PlayerMedia3, Limits: c.limits, Transcode: host})
		if d.Path != PathVideoTranscode || d.Reason != c.reason || d.Target.Height != c.height || d.Target.VideoBitrate > c.rate {
			t.Errorf("%s: %+v, target %+v; want %d lines, ≤ %d bit/s", c.name, d, d.Target, c.height, c.rate)
		}
	}
	// A chosen quality below the source.
	d := Decide(DecideRequest{Channel: qB, Caps: browser.caps, Player: PlayerHLSJS, Quality: model.Quality480, Transcode: host})
	if d.Path != PathVideoTranscode || d.Reason != ReasonQuality || d.Target.Height != 480 {
		t.Errorf("quality 480p: %+v %+v", d, d.Target)
	}
	if d := Decide(DecideRequest{Channel: qB, Caps: browser.caps, Player: PlayerHLSJS, Quality: model.Quality1080, Transcode: host}); d.Path != PathOriginal {
		t.Errorf("quality of the source: %s", d.Path)
	}
}

// AK-L-072: the audio choice drops the other audio PIDs in the original (no ffmpeg); teletext and
// subtitles reach only a player that draws them.
func TestDecisionTrackChoiceByDroppingPIDs(t *testing.T) {
	ch := channel(h264(false, 1080), "aac", "aac", "aac")
	ch.Subtitles = []ChannelSubtitle{{PID: 0x200, Codec: "dvb_subtitle", Language: "deu"}, {PID: 0x201, Codec: "dvb_teletext", Language: "deu"}}
	two, three, sub := 1, 2, 0
	a := Decide(DecideRequest{Channel: ch, Caps: browser.caps, Player: PlayerHLSJS, AudioTrack: &two, SubtitleTrack: &sub, Transcode: host})
	if a.Path != PathOriginal || a.Audio != 1 || a.Subtitle != -1 || !slices.Equal(a.Drop, []uint16{0x101, 0x103, 0x200, 0x201}) {
		t.Errorf("browser, track 2: %+v", a)
	}
	b := Decide(DecideRequest{Channel: ch, Caps: browser.caps, Player: PlayerHLSJS, AudioTrack: &three, Transcode: host})
	if b.Audio != 2 || !slices.Equal(b.Drop, []uint16{0x101, 0x102, 0x200, 0x201}) {
		t.Errorf("browser, track 3: %+v", b)
	}
	m3 := &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse", Subtitles: []string{"dvb_subtitle", "dvb_teletext"}}
	c := Decide(DecideRequest{Channel: ch, Caps: m3, Player: PlayerMedia3, SubtitleTrack: &sub, Transcode: host})
	if c.Subtitle != 0 || !slices.Equal(c.Drop, []uint16{0x102, 0x103, 0x201}) {
		t.Errorf("Media3 with DVB subtitle: %+v", c)
	}
	m3.SelectsTracks = true
	if d := Decide(DecideRequest{Channel: ch, Caps: m3, Player: PlayerMedia3, Transcode: host}); !slices.Equal(d.Drop, []uint16{0x201}) {
		t.Errorf("Media3 that picks tracks itself: drop %v", d.Drop)
	}
	// A transcode gets the video and the chosen sound, nothing else.
	e := Decide(DecideRequest{Channel: ch, Caps: browser.caps, Player: PlayerHLSJS, AudioTrack: &two, Limits: model.PlaybackLimits{MaxHeight: 720}, Transcode: host})
	if e.Target.AudioPID != 0x102 || !slices.Equal(e.Drop, []uint16{0x101, 0x103, 0x200, 0x201}) {
		t.Errorf("transcode tracks: %+v %+v", e, e.Target)
	}
}

// AK-L-321, AK-L-341 (a): without containment the original keeps playing, a channel whose picture
// needs a transcode is not playable for this client, with a stable refusal; nothing would start.
// Long segments alone need no transcode there (point 9).
// A channel whose picture plays and only whose sound needs a transcode plays on the original path
// without its sound, with the reason (Auslegung der Bau-Session, 29 November 2026); with
// containment the sound rule applies as before.
func TestDecisionWithoutContainment(t *testing.T) {
	off := Host{Available: false, Caps: transcode.Capabilities{Backend: transcode.BackendSoftware}}
	b := Decide(DecideRequest{Channel: qB, Caps: browser.caps, Player: PlayerHLSJS, Transcode: off})
	if b.Path != PathOriginal || !b.Playable || b.Refusal != "" || b.AudioOmitted != "" {
		t.Errorf("Q-B without containment: %+v", b)
	}
	d := Decide(DecideRequest{Channel: qE, Caps: browser.caps, Player: PlayerHLSJS, Transcode: off})
	if d.Playable || d.Refusal != ReasonContainment || d.Cost != 0 {
		t.Errorf("Q-E without containment: %+v", d)
	}
	for _, c := range []client{browser, media3Basic} {
		a := Decide(DecideRequest{Channel: qAC3, Caps: c.caps, Player: c.player, Transcode: off})
		if a.Path != PathOriginal || !a.Playable || a.Target != nil || a.Cost != 0 || a.Reason != ReasonAudioCodec ||
			a.AudioOmitted != ReasonContainment || a.Audio != -1 || !slices.Contains(a.Drop, qAC3.Audio[0].PID) {
			t.Errorf("AC-3 without containment for %s: %+v", c.player, a)
		}
		on := Decide(DecideRequest{Channel: qAC3, Caps: c.caps, Player: c.player, Transcode: host})
		if on.Path != PathAudioTranscode || on.AudioOmitted != "" || on.Target == nil {
			t.Errorf("AC-3 with containment for %s: %+v", c.player, on)
		}
	}
	// Point 9 of the seventh addendum to question 37 (AK-L-338): without containment segments over
	// 10 s play the original from the ring instead of a refusal while the ring of 30 s holds the
	// newest complete segment with the margin of the list (hub.NewestHeld, up to 12 s); longer ones
	// are refused as before (review M-1). Any other reason for the video transcode (here the
	// height limit) still refuses.
	for _, c := range []client{browser, safari, media3Full, media3Basic} {
		for _, seg := range []time.Duration{10*time.Second + time.Millisecond, 12 * time.Second} {
			ch := qP
			ch.Segment = seg
			p := Decide(DecideRequest{Channel: ch, Caps: c.caps, InterlacedOK: c.interlaced, Player: c.player, Transcode: off})
			if p.Path != PathOriginal || p.Reason != "" || !p.Playable || p.Refusal != "" || p.Target != nil || p.Cost != 0 {
				t.Errorf("segments of %v without containment for %s: %+v", seg, c.player, p)
			}
		}
		for _, seg := range []time.Duration{12*time.Second + time.Millisecond, 15 * time.Second, 20 * time.Second} {
			ch := qP
			ch.Segment = seg
			p := Decide(DecideRequest{Channel: ch, Caps: c.caps, InterlacedOK: c.interlaced, Player: c.player, Transcode: off})
			if p.Path != PathVideoTranscode || p.Reason != ReasonLongSegment || p.Playable || p.Refusal != ReasonContainment || p.Cost != 0 {
				t.Errorf("segments of %v without containment for %s: %+v, want the refusal", seg, c.player, p)
			}
		}
		m := Decide(DecideRequest{Channel: qP, Caps: c.caps, InterlacedOK: c.interlaced, Player: c.player,
			Limits: model.PlaybackLimits{MaxHeight: 720}, Transcode: off})
		if m.Path != PathVideoTranscode || m.Reason != ReasonMaxHeight || m.Playable || m.Refusal != ReasonContainment {
			t.Errorf("long segments over the height limit without containment for %s: %+v", c.player, m)
		}
	}
}

// AK-L-250 (decision part): text of the source (a language with a filter, a strange codec name)
// never becomes part of the target; an unknown codec only makes a transcode that refuses to start.
func TestDecisionCarriesNoSourceText(t *testing.T) {
	ch := channel(h264(false, 1080), "ac3")
	ch.Audio[0].Language = "deu,movie=/etc/passwd"
	ch.Subtitles = []ChannelSubtitle{{PID: 0x200, Codec: "dvb_subtitle", Language: "x;[y]"}}
	d := Decide(DecideRequest{Channel: ch, Caps: browser.caps, Player: PlayerHLSJS, Transcode: host})
	if s := fmt.Sprintf("%+v", *d.Target); strings.Contains(s, "passwd") || strings.Contains(s, "[y]") {
		t.Fatalf("source text in the target: %s", s)
	}
}

func TestPlayerFor(t *testing.T) {
	if PlayerFor(nil, true) != PlayerMedia3 || PlayerFor(&model.PlaybackCapabilities{HLS: "native"}, false) != PlayerNative ||
		PlayerFor(&model.PlaybackCapabilities{HLS: "mse"}, false) != PlayerHLSJS || PlayerFor(nil, false) != PlayerHLSJS {
		t.Fatal("PlayerFor")
	}
}
