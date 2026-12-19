package playback

import (
	"testing"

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
