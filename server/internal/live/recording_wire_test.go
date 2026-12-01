package live

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestRecordingWireSingleStream (K-7, 11 3.3a): the planner learns the source of the first usable
// entry and whether the stream management observes single-stream operation of it now.
func TestRecordingWireSingleStream(t *testing.T) {
	e := rcsEnv(t, 2, 8)
	e.res.chans[2].entries[0].Skip = "source_disabled"
	if src, single := e.s.SingleStream(1); src != 1 || single {
		t.Fatalf("channel 1 before pattern B: %d %v, want 1 false", src, single)
	}
	e.s.mu.Lock()
	e.s.sourceLocked(1).singleUntil = e.now().Add(time.Hour)
	e.s.mu.Unlock()
	if src, single := e.s.SingleStream(1); src != 1 || !single {
		t.Fatalf("channel 1 in single-stream operation: %d %v, want 1 true", src, single)
	}
	if src, single := e.s.SingleStream(2); src != 0 || single {
		t.Fatalf("channel 2 without a usable entry: %d %v, want 0 false", src, single)
	}
	e.at(e.now().Add(2 * time.Hour))
	if _, single := e.s.SingleStream(1); single {
		t.Fatal("single-stream operation after its end")
	}
}

// TestRecordingWireGOP (11 3.3, RB-02): the stored group of pictures of the first usable entry, 0
// without one.
func TestRecordingWireGOP(t *testing.T) {
	e := rcsEnv(t, 2, 8)
	e.res.chans[1].entries = append([]Entry{{StreamID: 9, SourceID: 9, Skip: "access_missing", GOP: time.Minute}},
		e.res.chans[1].entries...)
	e.res.chans[1].entries[1].GOP = 4 * time.Second
	if got := e.s.GOP(1); got != 4*time.Second {
		t.Fatalf("GOP of channel 1 %v, want 4s of the first usable entry", got)
	}
	if got := e.s.GOP(2); got != 0 {
		t.Fatalf("GOP of channel 2 %v, want 0 (none stored)", got)
	}
}

// TestRecordingWireStreamTracks (LA-06, U-16): the tracks outside the TS belong to the source entry
// that runs now, no other entry of the channel shows them.
func TestRecordingWireStreamTracks(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	inner := e.s.newRec
	var subtitles atomic.Bool
	subtitles.Store(true)
	e.s.newRec = func(c *ingest.Client, tg ingest.Target, o ingest.Options) (ingest.Receiver, error) {
		if subtitles.Load() {
			o.Events.Subtitles([]string{"de"})
		}
		return inner(c, tg, o)
	}
	if got := e.s.StreamTracks(1, 1); got != nil {
		t.Fatalf("tracks of a channel that is not received %+v", got)
	}
	r := rcsHold(t, e, 1, 1)
	e.settle()
	if got := e.s.StreamTracks(1, 1); !slices.Equal(got, []model.LiveOutOfStreamTrack{{Kind: "subtitles", Language: "de"}}) {
		t.Fatalf("tracks of the running entry %+v", got)
	}
	if got := e.s.StreamTracks(1, 2); got != nil {
		t.Fatalf("tracks of an entry that does not run %+v", got)
	}
	r.Release()
}
