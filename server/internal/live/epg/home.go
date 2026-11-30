package epg

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// The programme parts of the channel list and the start page for package live (live.Viewer):
// LiveChannel.now and next of listLiveChannels with now (09 8.2) and the rows «Läuft jetzt»,
// «Demnächst» and «Nach Genre» of getLiveHome (LS-01). The channels come from the viewer service,
// which checked the right and the visibility; this file only adds the programmes.

const (
	// guideHomeRow is the length of a row of the start page (contract LiveHome: at most 24).
	guideHomeRow = 24
	// guideSoon is the window of «Demnächst» (contract: the next 60 minutes).
	guideSoon = time.Hour
	// guideGenreWindow is the window of the genres of the start page (contract: the next 3 hours).
	guideGenreWindow = 3 * time.Hour
	// guideHomeRows caps the programmes read for «Demnächst».
	guideHomeRows = 500
)

// FillNowNext sets Now and Next of every channel of channels that has programme data: the
// programme running now (of overlapping ones the one begun last, 09 4) and the next one within 24
// hours. A channel without programme data keeps neither.
func (g *Guide) FillNowNext(ctx context.Context, channels []model.LiveChannel) error {
	ids := guideChannelIDs(channels)
	m, err := g.mappings(ctx, ids)
	if err != nil {
		return err
	}
	now := g.now().UnixMilli()
	running, next := map[int64]model.LiveProgrammeBrief{}, map[int64]model.LiveProgrammeBrief{}
	err = m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.GuideRunningProgrammes(ctx, epgq.GuideRunningProgrammesParams{ChannelIds: epgIDs, NowUtc: now - shift})
		if err != nil {
			return fmt.Errorf("list running programmes: %w", err)
		}
		for _, r := range rows { // by start: the one begun last wins
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				running[ch] = guideBrief(guideRow(r), ch, shift)
			}
		}
		nrows, err := m.q.GuideNextProgrammes(ctx, epgq.GuideNextProgrammesParams{ChannelIds: epgIDs, NowUtc: now - shift})
		if err != nil {
			return fmt.Errorf("list next programmes: %w", err)
		}
		for _, r := range nrows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				if _, ok := next[ch]; !ok {
					next[ch] = guideBrief(guideRow(r), ch, shift)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := range channels {
		if p, ok := running[channels[i].ID]; ok {
			channels[i].Now = &p
		}
		if p, ok := next[channels[i].ID]; ok {
			channels[i].Next = &p
		}
	}
	return nil
}

// HomeRows returns the programme rows of the start page for the visible channels of a profile,
// in their order (favourites first): EPGAvailable when one of them has programmes at all, then
// «Läuft jetzt» (the running programme of the first 24 channels with one), «Demnächst» (beginning
// in the next 60 minutes, by start) and the genres of the next 3 hours (most programmes first).
// Only those four fields are set.
func (g *Guide) HomeRows(ctx context.Context, channels []model.LiveChannel) (model.LiveHome, error) {
	out := model.LiveHome{Now: []model.LiveProgrammeCard{}, Soon: []model.LiveProgrammeCard{}, Genres: []model.LiveGenreCount{}}
	ids := guideChannelIDs(channels)
	m, err := g.mappings(ctx, ids)
	if err != nil {
		return model.LiveHome{}, err
	}
	var all []int64
	for _, epgIDs := range m.groups(ids) {
		all = append(all, epgIDs...)
	}
	for chunk := range slices.Chunk(all, guideIDChunk) {
		has, err := m.q.GuideHasProgrammes(ctx, chunk)
		if err != nil {
			return model.LiveHome{}, fmt.Errorf("live programme data present: %w", err)
		}
		if has {
			out.EPGAvailable = true
			break
		}
	}
	if !out.EPGAvailable {
		return out, nil
	}
	byID := guideChannelsByID(channels)
	now := g.now()
	running := map[int64]model.LiveProgrammeCard{}
	var soon, upcoming []model.LiveProgrammeCard
	err = m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.GuideRunningProgrammes(ctx, epgq.GuideRunningProgrammesParams{ChannelIds: epgIDs, NowUtc: now.UnixMilli() - shift})
		if err != nil {
			return fmt.Errorf("list running programmes: %w", err)
		}
		for _, r := range rows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				running[ch] = guideCard(guideRow(r), guideBrief(guideRow(r), ch, shift), byID[ch])
			}
		}
		srows, err := m.q.GuideProgrammesStarting(ctx, epgq.GuideProgrammesStartingParams{ChannelIds: epgIDs,
			FromUtc: now.UnixMilli() + 1 - shift, ToUtc: now.Add(guideGenreWindow).UnixMilli() - shift, Lim: guideSearchRows})
		if err != nil {
			return fmt.Errorf("list coming programmes: %w", err)
		}
		for _, r := range srows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				c := guideCard(guideRow(r), guideBrief(guideRow(r), ch, shift), byID[ch])
				upcoming = append(upcoming, c)
				if c.Start.Before(now.Add(guideSoon)) && len(soon) < guideHomeRows {
					soon = append(soon, c)
				}
			}
		}
		return nil
	})
	if err != nil {
		return model.LiveHome{}, err
	}
	var genreCards []model.LiveProgrammeCard
	for _, c := range channels {
		if p, ok := running[c.ID]; ok {
			genreCards = append(genreCards, p)
			if len(out.Now) < guideHomeRow {
				out.Now = append(out.Now, p)
			}
		}
	}
	guideSortCards(soon, channels)
	out.Soon = append(out.Soon, soon[:min(len(soon), guideHomeRow)]...)
	genreCards = append(genreCards, upcoming...)
	counts := genreCounts(genreCards)
	out.Genres = counts[:min(len(counts), guideHomeRow)]
	if err := g.cardImages(ctx, m.q, out.Now); err != nil {
		return model.LiveHome{}, err
	}
	return out, g.cardImages(ctx, m.q, out.Soon)
}
