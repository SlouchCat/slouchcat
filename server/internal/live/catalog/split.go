package catalog

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Splitting a source entry off (splitLiveChannelStream, LA-06 «Als eigenen Sender abtrennen»,
// 07 7.4): the entry becomes the only one of a new channel with the name it has in its source;
// favourites and «zuletzt gesehen» stay with the old channel. The new channel takes over country,
// language, categories and the enabled state of the old one and joins the group of its entry in
// its source. When the receiver of the old channel runs on the entry, it ends within 5 s and
// connects again with the next entry (interpretation B-9), which needs the confirmation of its
// viewers. An import keeps the split: it matches entries, never channels.

// SplitStream makes streamID of channelID the only stream of a new channel and returns it.
func (s *Service) SplitStream(ctx context.Context, channelID, streamID int64, confirm *int) (model.AdminLiveChannel, error) {
	c, err := s.read.GetLiveChannel(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	st, err := s.read.GetLiveSplitStream(ctx, liveq.GetLiveSplitStreamParams{ID: streamID, ChannelID: channelID})
	if err != nil {
		return model.AdminLiveChannel{}, notFound(err)
	}
	ids, err := s.read.ListLiveChannelStreamIDs(ctx, channelID)
	if err != nil {
		return model.AdminLiveChannel{}, fmt.Errorf("list live streams: %w", err)
	}
	if len(ids) < 2 {
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictLastStream}
	}
	if n := s.streamViewers(channelID, streamID); n > 0 && (confirm == nil || *confirm != n) {
		return model.AdminLiveChannel{}, &model.LiveConflictError{Reason: model.LiveConflictConfirmRunning, Viewers: n}
	}
	name := truncateRunes(st.NameInSource, maxChannelName)
	p := liveq.InsertLiveSplitChannelParams{Name: name, NameNorm: nameNorm(name), SortKey: nameNorm(name), Country: c.Country,
		Language: c.Language, Enabled: c.Enabled, MissingSince: st.MissingSince, LogoState: "none"}
	if st.LogoUrlEnc.Valid {
		p.LogoState = "queued"
	}
	var newID int64
	err = s.inTx(ctx, func(q *liveq.Queries) error {
		now := s.nowMs()
		p.Now = now
		if c.Enabled == 0 {
			p.DisabledAt = sql.NullInt64{Int64: now, Valid: true}
		}
		// The entry is still on the channel and not its last one (an import may have come in between).
		if _, err := q.GetLiveSplitStream(ctx, liveq.GetLiveSplitStreamParams{ID: streamID, ChannelID: channelID}); err != nil {
			return notFound(err)
		}
		if have, err := q.ListLiveChannelStreamIDs(ctx, channelID); err != nil {
			return fmt.Errorf("list live streams: %w", err)
		} else if len(have) < 2 {
			return &model.LiveConflictError{Reason: model.LiveConflictLastStream}
		}
		cats, err := q.ListLiveChannelCategories(ctx, channelID)
		if err != nil {
			return fmt.Errorf("list live categories: %w", err)
		}
		if newID, err = q.InsertLiveSplitChannel(ctx, p); err != nil {
			return fmt.Errorf("insert live channel: %w", err)
		}
		if _, err := q.MoveLiveChannelStream(ctx, liveq.MoveLiveChannelStreamParams{ID: streamID, ChannelID: newID, Rank: 1, Now: now}); err != nil {
			return fmt.Errorf("move live stream: %w", err)
		}
		for _, cat := range cats {
			if err := q.InsertLiveChannelCategory(ctx, liveq.InsertLiveChannelCategoryParams{ChannelID: newID, Category: cat}); err != nil {
				return fmt.Errorf("copy live categories: %w", err)
			}
		}
		if err := q.SetLiveSplitOldMissing(ctx, liveq.SetLiveSplitOldMissingParams{ID: channelID, Now: now}); err != nil {
			return fmt.Errorf("live channel missing: %w", err)
		}
		if st.GroupInSource.Valid && st.GroupInSource.String != "" {
			if err := q.AddLiveSplitSourceGroup(ctx, liveq.AddLiveSplitSourceGroupParams{ChannelID: newID,
				SourceID: sql.NullInt64{Int64: st.SourceID, Valid: true}, SourceKey: st.GroupInSource}); err != nil {
				return fmt.Errorf("add live group: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return model.AdminLiveChannel{}, err
	}
	s.log.WarnContext(ctx, "live stream split off", "channel_id", channelID, "stream_id", streamID, "new_channel_id", newID)
	s.tellEnd(ReceiverEnd{ChannelID: channelID, StreamID: streamID})
	if p.LogoState == "queued" {
		s.queueLogos(ctx)
	}
	return s.AdminChannel(ctx, newID)
}

// streamViewers counts the viewers on the receiver of channelID while it runs on streamID; without
// StreamRunning those of the whole channel.
func (s *Service) streamViewers(channelID, streamID int64) int {
	switch r := s.running.(type) {
	case nil:
		return 0
	case StreamRunning:
		return r.StreamViewers(channelID, streamID)
	default:
		return r.ChannelViewers(channelID)
	}
}
