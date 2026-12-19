package recording

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
)

// RecordingProgrammes of the fake TV service: every channel of the tests is mapped, so the
// programmes of a recording are those of its channel. The fallback to the programme channel a
// recording remembers is tested against the database in package live
// (TestRecordingProgrammesFallBackToTheCopy).
func (f *fakeLive) RecordingProgrammes(ctx context.Context, channelID, _ int64, _ string, from, until time.Time) ([]live.ChannelProgramme, error) {
	return f.ChannelProgrammes(ctx, channelID, from, until)
}
