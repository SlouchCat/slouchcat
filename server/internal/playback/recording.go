package playback

import (
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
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
//   - An interlaced picture (the probe's field order) is never copied into the form Wandlung: it
//     is transcoded with deinterlacing (11.2, «Zeilensprung»). The form Original keeps it.
func DecideRecording(probe transcode.Probe, caps *model.PlaybackCapabilities, limits model.PlaybackLimits, host transcode.Capabilities) Decision {
	file := model.MediaFile{Container: RecordingContainer, Bitrate: probe.Format.BitRate, Available: true}
	v := mainVideo(&probe)
	if v != nil {
		file.VideoCodec, file.Width, file.Height = v.Codec, v.Width, v.Height
	}
	if a := audioStream(&probe, defaultAudio(&probe)); a != nil {
		file.AudioCodec = a.Codec
	}
	c := normalizeCapabilities(caps)
	if c.HLS == "none" {
		c.HLS = "mse"
		c.Containers = slices.DeleteFunc(slices.Clone(c.Containers), func(s string) bool { return s == RecordingContainer })
	}
	req := Request{Caps: c, Limits: limits, AudioStream: -1, Host: host,
		ForceTranscode: probe.Format.BitRate == 0 && limits.MaxBitrateKbps > 0}
	d := Decide(file, &probe, req)
	if d.Mode == ModeRemux && v != nil && interlacedField(v.FieldOrder) {
		req.ForceTranscode = true
		d = Decide(file, &probe, req)
	}
	return d
}

// interlacedField reports whether ffprobe's field order names an interlaced picture.
func interlacedField(order string) bool {
	switch order {
	case "tt", "bb", "tb", "bt":
		return true
	}
	return false
}

// RecordingTarget is the transcode target of the form Wandlung of a recording decided by
// DecideRecording, on the host: as for an HLS output of the library, without subtitles.
func RecordingTarget(d Decision, host transcode.Capabilities) transcode.Target {
	return hlsTarget(HLSRequest{Decision: d}, host)
}
