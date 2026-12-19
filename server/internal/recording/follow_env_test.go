package recording

import (
	"context"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
)

// mappings holds, per fake TV service, the channels whose programme channel changed: their
// programmes are now those of the other channel given (setMapping).
var mappings = struct {
	sync.Mutex
	m map[*fakeLive]map[int64]int64
}{m: map[*fakeLive]map[int64]int64{}}

// setMapping maps a channel of the fake TV service to the programmes of another channel, as a new
// mapping of its programme channel does.
func (f *fakeLive) setMapping(channel, programmesOf int64) {
	mappings.Lock()
	defer mappings.Unlock()
	if mappings.m[f] == nil {
		mappings.m[f] = map[int64]int64{}
	}
	mappings.m[f][channel] = programmesOf
}

// RecordingProgrammes of the fake TV service: every channel of the tests is mapped, so the
// programmes of a recording are those of its channel, or those of the channel setMapping gave it.
// The fallback to the programme channel a recording remembers is tested against the database in
// package live (TestRecordingProgrammesFallBackToTheCopy).
func (f *fakeLive) RecordingProgrammes(ctx context.Context, channelID, _ int64, _ string, from, until time.Time) ([]live.ChannelProgramme, error) {
	mappings.Lock()
	if to, ok := mappings.m[f][channelID]; ok {
		channelID = to
	}
	mappings.Unlock()
	return f.ChannelProgrammes(ctx, channelID, from, until)
}
