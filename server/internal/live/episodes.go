package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Episode data of the programmes (concept 32 section 7.7, K32-T-33): what the reader keeps beyond title,
// subtitle and description is stored with each programme and read back here for the recordings. The
// guide does not show it (13.1): its queries and answers stay as they were.

// ChannelProgramme is a stored programme of a channel with its episode data; times are UTC. Each episode
// datum is empty (0, "", nil) when the programme data had none that reads safely: Season and Episode are
// one-based; SeriesID is the part of dd_progid before the dot, EpisodeID the whole dd_progid, only when
// it has an episode part that is not all zeros; Categories are in the order of the file; Year comes from
// date.
type ChannelProgramme struct {
	Start, End                   time.Time
	Title, Subtitle, Description string
	Season, Episode              int
	EpisodeID, SeriesID          string
	Categories                   []string
	Year                         int
	// EPGSourceID and EPGChannelID are the programme channel the programme was found in: the source
	// of the programme data and the channel id in it, never an address.
	EPGSourceID  int64
	EPGChannelID string
}

// ChannelProgrammes returns the stored programmes of a channel that overlap [from, until), by start,
// with their episode data. They are read through the programme channel the channel is mapped to now
// (by id, by name or by hand), whether the channel is switched on or not; a channel without a mapping
// or unknown has none. It is meant for the recordings (concept 32 sections 7.3 and 7.4) and checks no
// rights: the caller decides who may see what it returns.
func (s *Service) ChannelProgrammes(ctx context.Context, channelID int64, from, until time.Time) ([]ChannelProgramme, error) {
	rows, err := liveq.New(s.db.Read).ListLiveChannelEpisodes(ctx, liveq.ListLiveChannelEpisodesParams{ChannelID: channelID,
		From: from.UnixMilli(), Until: until.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("live: programmes of channel %d: %w", channelID, err)
	}
	out := make([]ChannelProgramme, 0, len(rows))
	for _, r := range rows {
		p := ChannelProgramme{Start: time.UnixMilli(r.StartMs).UTC(), End: time.UnixMilli(r.StopMs).UTC(), Title: r.Title,
			Subtitle: r.Subtitle.String, Description: r.Description.String, Season: int(r.Season.Int64),
			Episode: int(r.Episode.Int64), EpisodeID: r.EpisodeID.String, SeriesID: r.SeriesID.String, Year: int(r.Year.Int64),
			EPGSourceID: r.SourceID, EPGChannelID: r.EpgChannelID}
		if r.Categories.Valid {
			if err := json.Unmarshal([]byte(r.Categories.String), &p.Categories); err != nil {
				return nil, fmt.Errorf("live: categories of a programme: %w", err)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// RecordingProgrammes returns the stored programmes that overlap [from, until) as a recording finds its
// programme again after a programme load (concept 32 section 7.4): through the programme channel the
// channel is mapped to now, and only when the channel has no mapping (or is gone) through the
// programme channel the recording remembers (sourceID, epgChannelID). It checks no rights.
func (s *Service) RecordingProgrammes(ctx context.Context, channelID, sourceID int64, epgChannelID string, from, until time.Time) ([]ChannelProgramme, error) {
	q := liveq.New(s.db.Read)
	m, err := q.GetLiveChannelEpgMapping(ctx, channelID)
	switch {
	case err == nil:
		sourceID, epgChannelID = m.EpgSourceID.Int64, m.EpgChannelID.String
	case !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("live: mapping of channel %d: %w", channelID, err)
	}
	if sourceID == 0 || epgChannelID == "" {
		return nil, nil
	}
	rows, err := q.ListLiveEpgEpisodes(ctx, liveq.ListLiveEpgEpisodesParams{SourceID: sourceID, EpgChannelID: epgChannelID,
		From: from.UnixMilli(), Until: until.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("live: programmes of a programme channel: %w", err)
	}
	out := make([]ChannelProgramme, 0, len(rows))
	for _, r := range rows {
		p := ChannelProgramme{Start: time.UnixMilli(r.StartMs).UTC(), End: time.UnixMilli(r.StopMs).UTC(), Title: r.Title,
			Subtitle: r.Subtitle.String, Description: r.Description.String, Season: int(r.Season.Int64),
			Episode: int(r.Episode.Int64), EpisodeID: r.EpisodeID.String, SeriesID: r.SeriesID.String, Year: int(r.Year.Int64),
			EPGSourceID: r.SourceID, EPGChannelID: r.EpgChannelID}
		if r.Categories.Valid {
			if err := json.Unmarshal([]byte(r.Categories.String), &p.Categories); err != nil {
				return nil, fmt.Errorf("live: categories of a programme: %w", err)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// episodeCategories is the column categories of a programme: a JSON array, NULL without categories.
func episodeCategories(cs []string) (sql.NullString, error) {
	if len(cs) == 0 {
		return sql.NullString{}, nil
	}
	raw, err := json.Marshal(cs)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("categories: %w", err)
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}

// nullCount is a season, an episode or a year of a programme; NULL when unknown (0).
func nullCount(v int) sql.NullInt64 { return sql.NullInt64{Int64: int64(v), Valid: v > 0} }
