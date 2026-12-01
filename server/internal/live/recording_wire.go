package live

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// What the planner of the recordings and the channel administration read of the stream management
// (concept 28 stage 5, wired in cmd/slouchcat): the single-stream operation of the source of a
// channel (K-7, 11 3.3a), the stored group of pictures of a channel (the effective warm-up, 11 3.3)
// and the tracks outside the TS of the source entry that runs now (LA-06, U-16).

// WithRecordings hands the sessions the recordings they play (NewRecordingSource): the recording
// service needs the stream management, which needs the sessions as owners, so it comes after
// NewSessions. Call it before Run and before any request; it returns the receiver.
func (s *Sessions) WithRecordings(src RecordingSource) *Sessions {
	s.recs = src
	return s
}

// resolveTimeout bounds the read of the entries of a channel for SingleStream and GOP.
const resolveTimeout = 5 * time.Second

// SingleStream reports the source of the first usable entry of the channel and whether the stream
// management observes single-stream operation (pattern B) of that source now
// (dvr.ServiceOptions.SingleStream, K-7). 0, false while the channel has no usable entry.
func (s *Service) SingleStream(channelID int64) (sourceID int64, single bool) {
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	entries, err := s.res.Entries(ctx, channelID)
	cancel()
	if err != nil {
		s.log.Warn("live recording: entries of a channel", "channel_id", channelID, "err", err)
		return 0, false
	}
	sourceID = usableSource(entries)
	if sourceID == 0 {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.sources[sourceID]
	return sourceID, src != nil && src.single(s.now())
}

// GOP is the stored longest group of pictures of the channel (dvr.ServiceOptions.GOP): of the
// entry that runs now, else of the first usable entry; 0 while none is known.
func (s *Service) GOP(channelID int64) time.Duration {
	s.mu.Lock()
	if st := s.streams[channelID]; st != nil && !st.ending && st.cur.GOP > 0 {
		gop := st.cur.GOP
		s.mu.Unlock()
		return gop
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	entries, err := s.res.Entries(ctx, channelID)
	cancel()
	if err != nil {
		s.log.Warn("live recording: entries of a channel", "channel_id", channelID, "err", err)
		return 0
	}
	for _, e := range entries {
		if e.Skip == "" {
			return e.GOP
		}
	}
	return 0
}

// StreamTracks returns the tracks outside the TS of the source entry streamID of the channel while
// it is the entry that runs now (AdminLiveStream.outOfStreamTracks, LA-06); nil otherwise.
func (s *Service) StreamTracks(channelID, streamID int64) []model.LiveOutOfStreamTrack {
	s.mu.Lock()
	st := s.streams[channelID]
	running := st != nil && !st.ending && st.cur.StreamID == streamID
	s.mu.Unlock()
	if !running {
		return nil
	}
	return s.OutOfStreamTracks(channelID)
}

var _ catalog.RecordingRunning = (*Service)(nil)
