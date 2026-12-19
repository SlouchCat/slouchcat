package playback

import (
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// RecordingContainer is the container of a TV recording as Decide knows it: MPEG-TS, which the
// Android apps report (concept 32 section 11.2).
const RecordingContainer = "ts"

// DecideRecording decides the form of a TV recording with Decide, from its probe, the capabilities
// of the device and the limits of the profile (concept 32 section 11.2): a recording is an MPEG-TS
// file with the codecs of its probe and its default audio track, without subtitles. Direct play
// (ModeDirect) is the form «Original»; every other mode is the form «Wandlung». caps nil stands for a
// client that reports nothing, like at Start.
func DecideRecording(probe transcode.Probe, caps *model.PlaybackCapabilities, limits model.PlaybackLimits, host transcode.Capabilities) Decision {
	file := model.MediaFile{Container: RecordingContainer, Bitrate: probe.Format.BitRate, Available: true}
	if v := mainVideo(&probe); v != nil {
		file.VideoCodec, file.Width, file.Height = v.Codec, v.Width, v.Height
	}
	if a := audioStream(&probe, defaultAudio(&probe)); a != nil {
		file.AudioCodec = a.Codec
	}
	return Decide(file, &probe, Request{Caps: normalizeCapabilities(caps), Limits: limits, AudioStream: -1, Host: host})
}
