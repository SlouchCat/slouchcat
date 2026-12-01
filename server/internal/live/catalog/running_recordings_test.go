package catalog

import (
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// fakeRecordingRunning is a Running that reports recordings too (stage 5, RecordingRunning): two
// viewers and one recording everywhere, and the tracks outside the TS of its running entry.
type fakeRecordingRunning struct {
	fakeRunning
	stream int64
}

func (fakeRecordingRunning) SourceRecordings(int64) int  { return 1 }
func (fakeRecordingRunning) ChannelRecordings(int64) int { return 1 }
func (f fakeRecordingRunning) StreamTracks(_, streamID int64) []model.LiveOutOfStreamTrack {
	if streamID != f.stream {
		return nil
	}
	return []model.LiveOutOfStreamTrack{{Kind: "subtitles", Language: "de"}}
}

// TestRunningRecordings (stage 5, LiveRunning.recordings, LA-06, U-16): a source and a channel name
// their running recordings beside the viewers, and the running entry of a channel its tracks outside
// the TS; a Running of stage 4 reports no recordings.
func TestRunningRecordings(t *testing.T) {
	var stream int64
	h := newHarness(t, func(_ *harness, o *Options) { o.Running = &fakeRecordingRunning{fakeRunning: fakeRunning{viewers: 2}} })
	u := h.put("/l.m3u", m3u(streamBase, 2, nil))
	src := h.createURLSource("L", u)
	h.runImport(src.ID)
	ch := h.channelIDs(src.ID)["s001.invalid"]
	h.rows(`SELECT id FROM live_channel_streams WHERE channel_id = ?`, func(v []any) { stream = v[0].(int64) }, ch)
	h.svc.running.(*fakeRecordingRunning).stream = stream

	s, err := h.svc.Source(h.ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s.RunningViewers == nil || *s.RunningViewers != 2 || s.RunningRecordings == nil || *s.RunningRecordings != 1 {
		t.Errorf("source: viewers %v, recordings %v; want 2 and 1", s.RunningViewers, s.RunningRecordings)
	}
	c, err := h.svc.AdminChannel(h.ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	if c.RunningRecordings == nil || *c.RunningRecordings != 1 {
		t.Errorf("channel: recordings %v, want 1", c.RunningRecordings)
	}
	if len(c.Streams) != 1 || !slices.Equal(c.Streams[0].OutOfStreamTracks, []model.LiveOutOfStreamTrack{{Kind: "subtitles", Language: "de"}}) {
		t.Errorf("streams of the channel %+v, want the subtitles of the running entry", c.Streams)
	}

	h2 := newHarness(t, func(_ *harness, o *Options) { o.Running = fakeRunning{viewers: 2} })
	src2 := h2.createURLSource("L", h2.put("/l.m3u", m3u(streamBase, 1, nil)))
	h2.runImport(src2.ID)
	if s, _ := h2.svc.Source(h2.ctx, src2.ID); s.RunningRecordings != nil {
		t.Errorf("a Running without recordings reports %d", *s.RunningRecordings)
	}
}
