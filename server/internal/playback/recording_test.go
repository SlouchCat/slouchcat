package playback

import (
	"slices"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// DecideRecording: a device that plays MPEG-TS and the codecs of the recording gets the form
// Original (direct play); a browser (no ts), a codec the device lacks or a height above the limit
// of the profile is the form Wandlung.
func TestDecideRecording(t *testing.T) {
	t.Parallel()
	probe := transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: 8_000_000}, Streams: []transcode.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080, PixFmt: "yuv420p"},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2},
	}}
	app := &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "native"}
	for _, c := range []struct {
		name   string
		caps   *model.PlaybackCapabilities
		limits model.PlaybackLimits
		direct bool
	}{
		{"app", app, model.PlaybackLimits{}, true},
		{"browser without ts", nil, model.PlaybackLimits{}, false},
		{"no aac", &model.PlaybackCapabilities{Containers: []string{"ts"}, Video: []string{"h264"}, Audio: []string{"ac3"}}, model.PlaybackLimits{}, false},
		{"height limit", app, model.PlaybackLimits{MaxHeight: 720}, false},
	} {
		d := DecideRecording(probe, c.caps, c.limits, transcode.Capabilities{})
		if (d.Mode == ModeDirect) != c.direct {
			t.Errorf("%s: mode %s (%s), want direct %v", c.name, d.Mode, d.Reason, c.direct)
		}
	}
}

// DecideRecording beyond Decide (package 5c): a device without HLS gets the form Wandlung even with
// MPEG-TS (H-10); an unknown bit rate under a bit-rate limit is transcoded within it; an
// interlaced picture is transcoded (deinterlaced) instead of copied, and stays in the form Original
// on a device that plays it; the target carries the host's backend.
func TestDecideRecordingConversion(t *testing.T) {
	t.Parallel()
	probe := func(bitrate int64, field string) transcode.Probe {
		return transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: bitrate}, Streams: []transcode.Stream{
			{Index: 0, Type: "video", Codec: "h264", Width: 720, Height: 576, PixFmt: "yuv420p", FieldOrder: field},
			{Index: 1, Type: "audio", Codec: "aac", Channels: 2},
		}}
	}
	app := &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "native"}
	noHLS := &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "none"}
	appAC3 := &model.PlaybackCapabilities{Containers: []string{"mp4", "ts"}, Video: []string{"h264"}, Audio: []string{"ac3"}, HLS: "native"}
	spsInterlaced := func(p transcode.Probe) transcode.Probe {
		p.Streams[0].Interlaced = true
		return p
	}
	host := transcode.Capabilities{Backend: transcode.BackendVAAPI}
	for _, c := range []struct {
		name   string
		probe  transcode.Probe
		caps   *model.PlaybackCapabilities
		limits model.PlaybackLimits
		mode   string
	}{
		{"no HLS", probe(4_000_000, "progressive"), noHLS, model.PlaybackLimits{}, ModeRemux},
		{"unknown bit rate under a limit", probe(0, "progressive"), app, model.PlaybackLimits{MaxBitrateKbps: 3000}, ModeTranscode},
		{"unknown bit rate without a limit", probe(0, "progressive"), app, model.PlaybackLimits{}, ModeDirect},
		{"interlaced in the browser", probe(4_000_000, "tt"), nil, model.PlaybackLimits{}, ModeTranscode},
		{"interlaced on the app", probe(4_000_000, "tt"), app, model.PlaybackLimits{}, ModeDirect},
		{"progressive in the browser", probe(4_000_000, "progressive"), nil, model.PlaybackLimits{}, ModeRemux},
		// E-1: a device that reports MPEG-TS keeps the copy of an interlaced picture when only its
		// sound or the missing HLS bring it into the form Wandlung.
		{"interlaced, sound the app lacks", probe(4_000_000, "tt"), appAC3, model.PlaybackLimits{}, ModeRemux},
		{"interlaced without HLS, with ts", probe(4_000_000, "tt"), noHLS, model.PlaybackLimits{}, ModeRemux},
		// H-4: the SPS says interlaced where ffprobe's field order does not.
		{"interlaced by its SPS in the browser", spsInterlaced(probe(4_000_000, "progressive")), nil, model.PlaybackLimits{}, ModeTranscode},
		{"interlaced by its SPS, unknown field order", spsInterlaced(probe(4_000_000, "")), nil, model.PlaybackLimits{}, ModeTranscode},
	} {
		d := DecideRecording(c.probe, c.caps, c.limits, host)
		if d.Mode != c.mode {
			t.Errorf("%s: mode %s (%s), want %s", c.name, d.Mode, d.Reason, c.mode)
		}
		if d.Mode == ModeTranscode {
			target := RecordingTarget(d, host)
			if target.Backend != transcode.BackendVAAPI || target.VideoCopy || target.SubtitleBurnIn != -1 {
				t.Errorf("%s: target %+v", c.name, target)
			}
			if c.limits.MaxBitrateKbps > 0 && (target.MaxBitrate == 0 || target.MaxBitrate > c.limits.MaxBitrateKbps*1000) {
				t.Errorf("%s: bit rate %d above the limit", c.name, target.MaxBitrate)
			}
		}
	}
	// The capabilities a caller passes are not changed.
	if !slices.Equal(noHLS.Containers, []string{"mp4", "ts"}) || noHLS.HLS != "none" {
		t.Errorf("caps changed: %+v", noHLS)
	}
}

// DecideRecordingFor (W-1): DVB marks no track as the default; the sound follows the languages of the
// profile, as in the library, and the target of the form Wandlung carries it. Without a track in a
// language of the profile it is the first one.
func TestDecideRecordingAudioLanguage(t *testing.T) {
	t.Parallel()
	probe := transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: 4_000_000}, Streams: []transcode.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, PixFmt: "yuv420p"},
		{Index: 1, Type: "audio", Codec: "mp2", Channels: 2, Language: "fra", PID: 257},
		{Index: 2, Type: "audio", Codec: "mp2", Channels: 2, Language: "deu", PID: 258},
	}}
	host := transcode.Capabilities{Backend: transcode.BackendSoftware}
	for _, c := range []struct {
		name  string
		langs []string
		want  int
	}{
		{"german profile", []string{"de"}, 2},
		{"french profile", []string{"fr"}, 1},
		{"no language matches", []string{"it"}, 1},
		{"no languages", nil, 1},
	} {
		d := DecideRecordingFor(probe, nil, model.PlaybackLimits{}, host, model.PlaybackPrefs{AudioLanguages: c.langs})
		if d.Mode == ModeDirect {
			t.Fatalf("%s: the browser plays the recording directly", c.name)
		}
		if target := RecordingTarget(d, host); target.AudioStream != c.want {
			t.Errorf("%s: sound %d, want %d", c.name, target.AudioStream, c.want)
		}
	}
}

// The form Wandlung sends AAC whatever the track and the device: the decision counts that encode, so
// picture and sound fill a bit-rate limit without exceeding it, and 5.1 gives way to stereo where it
// does not fit. A device that reports 6 channels gets them, a browser gets stereo.
func TestDecideRecordingSoundWithinTheLimit(t *testing.T) {
	t.Parallel()
	browser := &model.PlaybackCapabilities{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse"}
	surround := &model.PlaybackCapabilities{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac"}, HLS: "mse", MaxAudioChannels: 6}
	dolby := &model.PlaybackCapabilities{Containers: []string{"mp4"}, Video: []string{"h264"}, Audio: []string{"aac", "ac3", "eac3"}, HLS: "mse", MaxAudioChannels: 6}
	host := transcode.Capabilities{Backend: transcode.BackendSoftware}
	segs := []transcode.RecordingSegment{{Offset: 0, End: 1000, Duration: 4 * time.Second}}
	for _, codec := range []string{"aac", "ac3", "eac3"} {
		probe := transcode.Probe{Format: transcode.Format{Name: "mpegts", BitRate: 8_000_000}, Streams: []transcode.Stream{
			{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080, PixFmt: "yuv420p"},
			{Index: 1, Type: "audio", Codec: codec, Channels: 6, BitRate: 256_000},
		}}
		for _, c := range []struct {
			name     string
			caps     *model.PlaybackCapabilities
			limit    int
			mode     string
			channels int
			video    int // kbit/s of the picture under the limit
		}{
			{"browser", browser, 0, ModeRemux, 0, 0},
			{"browser, limit", browser, 1000, ModeTranscode, 0, 840},
			{"browser, smallest limit", browser, 200, ModeTranscode, 0, 40},
			{"5.1", surround, 0, ModeRemux, 6, 0},
			{"5.1, limit", surround, 1000, ModeTranscode, 6, 616},
			{"5.1, smallest limit", surround, 200, ModeTranscode, 0, 40},
			{"Dolby", dolby, 0, ModeRemux, 6, 0},
			{"Dolby, limit", dolby, 700, ModeTranscode, 6, 316},
			{"Dolby, smallest limit", dolby, 200, ModeTranscode, 0, 40},
		} {
			d := DecideRecording(probe, c.caps, model.PlaybackLimits{MaxBitrateKbps: c.limit}, host)
			if d.Mode != c.mode || d.AudioCopy || d.AudioCodec != "" || d.AudioChannels != c.channels {
				t.Errorf("%s, %s: mode %s, copy %v, encoder %q, %d channels; want %s, an AAC encode, %d", codec, c.name,
					d.Mode, d.AudioCopy, d.AudioCodec, d.AudioChannels, c.mode, c.channels)
			}
			p, err := transcode.NewRecordingPlan(probe, RecordingTarget(d, host), segs)
			if err != nil {
				t.Fatal(err)
			}
			if p.VideoBitrate != c.video*1000 {
				t.Errorf("%s, %s: picture %d bit/s, want %d kbit/s", codec, c.name, p.VideoBitrate, c.video)
			}
			if got := p.VideoBitrate + transcode.OutputAudioBitrate(probe, p.Target); c.limit > 0 && got != c.limit*1000 {
				t.Errorf("%s, %s: %d bit/s, want the limit of %d kbit/s", codec, c.name, got, c.limit)
			}
		}
	}
	// The capabilities a caller passes are not changed.
	if !slices.Equal(dolby.Audio, []string{"aac", "ac3", "eac3"}) {
		t.Errorf("caps changed: %+v", dolby)
	}
}
