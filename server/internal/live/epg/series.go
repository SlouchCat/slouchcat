package epg

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// RecordingSeries is the guide as the series rules need it (dvr.SeriesGuide, concept 28 stage 6, 09
// 7.1 to 7.3, 11-dvr.md 2.1): the programmes of one normalised title in full on the visible channels
// of a rule, with the episode marks and the rerun mark of their source. Like RecordingProgrammes it
// is an adapter in this package, which main hands the recording service. Times are those the channel
// shows (with the shift of its mapping), the same as the guide's and the programmeRef's.
type RecordingSeries struct{ Guide *Guide }

var _ dvr.SeriesGuide = RecordingSeries{}

// Airings returns the programmes whose normalised title equals titleNorm in full and that start in
// [from, to) on the visible channels among channelIDs, by start and channel. A channel without
// programme data, or whose EPG channel is not in the programme data yet, has none; the recording
// service asks Programmes.Window before it concludes anything from that.
func (a RecordingSeries) Airings(ctx context.Context, titleNorm string, channelIDs []int64, from, to time.Time) ([]dvr.SeriesAiring, error) {
	if titleNorm == "" || len(channelIDs) == 0 || !from.Before(to) {
		return nil, nil
	}
	m, err := a.Guide.mappings(ctx, channelIDs)
	if err != nil {
		return nil, err
	}
	var out []dvr.SeriesAiring
	err = m.eachGroup(channelIDs, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.SeriesProgrammes(ctx, epgq.SeriesProgrammesParams{TitleNorm: titleNorm, FromUtc: from.UnixMilli() - shift,
			ToUtc: to.UnixMilli() - shift, ChannelIds: epgIDs})
		if err != nil {
			return fmt.Errorf("list programmes of a series: %w", err)
		}
		for _, r := range rows {
			p := dvr.Programme{Start: time.UnixMilli(r.StartUtc + shift).UTC(), Title: r.Title, TitleNorm: r.TitleNorm,
				Subtitle: r.Subtitle.String, EpisodeNS: r.EpisodeNs.String, Onscreen: r.EpisodeOnscreen.String, ExtID: r.ExtProgID.String}
			if r.StopUtc.Valid {
				p.Stop = time.UnixMilli(r.StopUtc.Int64 + shift).UTC()
			}
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				mp := m.byChannel[ch]
				out = append(out, dvr.SeriesAiring{ChannelID: ch, EPGSourceID: mp.sourceID, XMLTVID: mp.xmltvID, Programme: p,
					Rerun: r.IsRerun == 1})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(x, y dvr.SeriesAiring) int {
		return cmp.Or(x.Start.Compare(y.Start), cmp.Compare(x.ChannelID, y.ChannelID))
	})
	return out, nil
}

// MarksReruns returns the visible channels among channelIDs whose programme data mark at least one
// programme as a rerun (interpretation Z-13 of stage 6: otherwise «nur Erstausstrahlungen» is
// locked, 14 LD-02).
func (a RecordingSeries) MarksReruns(ctx context.Context, channelIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(channelIDs) == 0 {
		return out, nil
	}
	m, err := a.Guide.mappings(ctx, channelIDs)
	if err != nil {
		return nil, err
	}
	err = m.eachGroup(channelIDs, func(shift int64, epgIDs []int64) error {
		ids, err := m.q.SeriesRerunChannels(ctx, epgIDs)
		if err != nil {
			return fmt.Errorf("list epg channels with reruns: %w", err)
		}
		for _, id := range ids {
			for _, ch := range m.channelsOf(id, shift) {
				out[ch] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
