package playback

import (
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/trackpick"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// RecordingContainer is the container of a TV recording as Decide knows it: MPEG-TS, which the
// Android apps report (concept 32 section 11.2).
const RecordingContainer = "ts"

// DecideRecording decides the form of a TV recording with Decide, from its probe, the capabilities
// of the device, the limits of the profile and the transcode host (concept 32 section 11.2): a
// recording is an MPEG-TS file with the codecs of its probe and its default audio track, without
// subtitles. Direct play (ModeDirect) is the form «Original»; every other mode is the form
// «Wandlung». caps nil stands for a client that reports nothing, like at Start. Beyond Decide:
//
//   - Both forms are HLS. A device without HLS (hls none) gets no Original: it is decided as a
//     device with MSE that plays no MPEG-TS, so the form is Wandlung (H-10 of package 5b).
//   - A bit rate the probe and the index leave unknown counts as above a bit-rate limit of the
//     profile: the form is a transcode within the limit (W-4).
//   - An interlaced picture (the probe's field order or its SPS) is deinterlaced only for a device
//     that reports no MPEG-TS, the browser (11.2, «Zeilensprung für den Browser»; E-1): there the
//     form Wandlung transcodes it instead of copying it. A device that reports MPEG-TS and falls
//     into the form Wandlung for another reason (its sound, no HLS) keeps the copy of the picture
//     and shows the fields as it shows TV. A transcode deinterlaces anyway. The form Original
//     keeps the picture as it is.
//   - The form Wandlung always encodes its sound as AAC (transcode.NewRecordingPlan): it is decided
//     as if the device reported no codec a copy or an AC-3 encode could use (AAC, AC-3, E-AC-3), so
//     the picture's share of a bit-rate limit counts the sound that is sent.
func DecideRecording(probe transcode.Probe, caps *model.PlaybackCapabilities, limits model.PlaybackLimits, host transcode.Capabilities) Decision {
	return DecideRecordingFor(probe, caps, limits, host, model.PlaybackPrefs{})
}

// DecideRecordingFor is DecideRecording with the sound chosen by the profile's languages (concept 32
// section 11.4, concept 11 11.4): DVB marks no track as the default, so the rule of the library
// (trackpick.Audio, without a remembered series choice and without an original language) picks the
// sound the form Wandlung plays; without a track in a language of the profile it is the first one,
// as before.
func DecideRecordingFor(probe transcode.Probe, caps *model.PlaybackCapabilities, limits model.PlaybackLimits, host transcode.Capabilities,
	prefs model.PlaybackPrefs,
) Decision {
	file := model.MediaFile{Container: RecordingContainer, Bitrate: probe.Format.BitRate, Available: true}
	v := mainVideo(&probe)
	if v != nil {
		file.VideoCodec, file.Width, file.Height = v.Codec, v.Width, v.Height
	}
	c := normalizeCapabilities(caps)
	playsTS := slices.Contains(c.Containers, RecordingContainer)
	audio := recordingAudio(&probe, c, prefs)
	if a := audioStream(&probe, audio); a != nil {
		file.AudioCodec = a.Codec
	}
	if c.HLS == "none" {
		c.HLS = "mse"
		c.Containers = slices.DeleteFunc(slices.Clone(c.Containers), func(s string) bool { return s == RecordingContainer })
	}
	req := Request{Caps: c, Limits: limits, AudioStream: audio, Host: host,
		ForceTranscode: probe.Format.BitRate == 0 && limits.MaxBitrateKbps > 0}
	d := Decide(file, &probe, req)
	if d.Mode == ModeRemux && v != nil && v.InterlacedPicture() && !playsTS {
		req.ForceTranscode = true
		d = Decide(file, &probe, req)
	}
	if d.Mode != ModeDirect {
		req.Caps.Audio = slices.DeleteFunc(slices.Clone(c.Audio), func(s string) bool { return s == "aac" || s == "ac3" || s == "eac3" })
		d = Decide(file, &probe, req)
	}
	return d
}

// recordingAudio is the stream index of the sound a recording plays for the profile's languages:
// the tracks are the probe's sound streams with their language; -1 without sound.
func recordingAudio(probe *transcode.Probe, c model.PlaybackCapabilities, prefs model.PlaybackPrefs) int {
	decodes := func(codec string) bool { return slices.Contains(c.Audio, codec) }
	i, _ := trackpick.Audio(probe.AudioTracks(), trackpick.Context{Prefs: prefs}, decodes)
	return i
}

// RecordingTarget is the transcode target of the form Wandlung of a recording decided by
// DecideRecording, on the host: as for an HLS output of the library, without subtitles.
func RecordingTarget(d Decision, host transcode.Capabilities) transcode.Target {
	return hlsTarget(HLSRequest{Decision: d}, host)
}
