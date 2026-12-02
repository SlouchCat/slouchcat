package epg

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The details of a programme (getLiveProgramme, LS-06, 09 8.3): the programmeRef is resolved on
// every request (channel, start, title; 09 6.2). A programme no longer in epg.db, on a channel the
// profile does not see or without the right is the same model.ErrNotFound. The actions are the
// server's decision (rule 12); there is no age rating (E-28-28 (A)). Stage 5 (08 3.4): «Aufnehmen»
// with the effective right «Aufnahmen» for a programme with a known end that has not ended, and the
// own single recording of the programme (mine.recordingId, recordingState). Stage 6 (Z-19): «Serie
// aufnehmen» with the same right for a programme with an episode mark, and the own appointment of a
// rule as the own recording with its rule (mine.ruleId).

const (
	// guideMaxMoreAirings caps LiveProgramme.moreAirings (contract).
	guideMaxMoreAirings = 20
	// guideMaxGenres caps the genres of a programme (09 8.5).
	guideMaxGenres = 10
	// guideCategorySep separates the categories in epg_programmes.categories.
	guideCategorySep = "\x1f"
)

// Programme states (contract LiveProgramme.state).
const (
	guideStatePast     = "past"
	guideStateLive     = "live"
	guideStateUpcoming = "upcoming"
)

// Programme resolves ref for the session.
func (g *Guide) Programme(ctx context.Context, session model.Session, ref string) (model.LiveProgramme, error) {
	channelID, startMs, hash, ok := ParseProgrammeRef(ref)
	if err := g.channels.CheckRight(session); err != nil {
		return model.LiveProgramme{}, err
	}
	if !ok {
		return model.LiveProgramme{}, model.ErrNotFound
	}
	c, err := g.channels.Channel(ctx, session, channelID)
	if err != nil {
		return model.LiveProgramme{}, err
	}
	m, mp, err := g.guideMappingOf(ctx, channelID)
	if err != nil {
		return model.LiveProgramme{}, err
	}
	if mp == nil || mp.epgID == 0 {
		return model.LiveProgramme{}, model.ErrNotFound
	}
	rows, err := m.q.GuideProgrammesAt(ctx, epgq.GuideProgrammesAtParams{EpgChannelID: mp.epgID, StartUtc: startMs - mp.shift})
	if err != nil {
		return model.LiveProgramme{}, fmt.Errorf("get programme: %w", err)
	}
	i := slices.IndexFunc(rows, func(r epgq.GuideProgrammesAtRow) bool { return guideTitleHash(r.TitleNorm) == hash })
	if i < 0 {
		return model.LiveProgramme{}, model.ErrNotFound
	}
	r := rows[i]
	row := guideRow{ID: r.ID, EpgChannelID: r.EpgChannelID, StartUtc: r.StartUtc, StopUtc: r.StopUtc, Flags: r.Flags,
		TitleID: r.TitleID, TitleNorm: r.TitleNorm, Categories: r.Categories, IsNew: r.IsNew, IconUrl: r.IconUrl, Title: r.Title,
		Subtitle: r.Subtitle}
	now := g.now()
	out := model.LiveProgramme{LiveProgrammeBrief: guideBrief(row, channelID, mp.shift), Channel: c, Description: r.Description.String,
		Genres: guideGenres(r.Categories), Episode: guideEpisode(r.EpisodeNs.String, r.EpisodeOnscreen.String, r.ExtProgID.String),
		Year: int(r.Year.Int64), EPGAsOf: mp.asOf, EPGStale: mp.stale}
	out.State = guideState(out.LiveProgrammeBrief, now)
	out.CanWatch = out.State == guideStateLive
	out.CanRemind = out.State == guideStateUpcoming
	set, err := g.guideSettings(ctx)
	if err != nil {
		return model.LiveProgramme{}, err
	}
	if set.images && r.IconUrl.Valid {
		out.ImageKey = g.images.keyFor(ctx, r.IconUrl.String, g.epg)
	}
	rid, err := g.read.GuideOpenReminderID(ctx, liveq.GuideOpenReminderIDParams{ProfileID: session.Profile.ID,
		ChannelID: channelID, StartUtc: out.Start.UnixMilli(), TitleNorm: r.TitleNorm})
	switch {
	case err == nil:
		out.ReminderID = rid
	case !errors.Is(err, sql.ErrNoRows):
		return model.LiveProgramme{}, fmt.Errorf("get live reminder: %w", err)
	}
	if session.LiveRights().Recordings {
		out.CanRecord = out.State != guideStatePast && !out.Stop.IsZero()
		// Stage 6 (Z-19): «Serie aufnehmen» for a programme that has not ended and carries an episode
		// mark of its source (xmltv_ns, onscreen or dd_progid); without one LD-01 offers the series.
		out.CanRecordSeries = out.State != guideStatePast && (strings.TrimSpace(r.EpisodeNs.String) != "" ||
			strings.TrimSpace(r.EpisodeOnscreen.String) != "" || strings.TrimSpace(r.ExtProgID.String) != "")
		rec, err := g.read.GuideOwnRecording(ctx, liveq.GuideOwnRecordingParams{ProfileID: sql.NullInt64{Int64: session.Profile.ID, Valid: true},
			ChannelID: sql.NullInt64{Int64: channelID, Valid: true}, StartUtc: sql.NullInt64{Int64: out.Start.UnixMilli(), Valid: true},
			TitleNorm: sql.NullString{String: r.TitleNorm, Valid: true}})
		switch {
		case err == nil:
			out.RecordingID, out.RecordingState, out.RuleID = rec.ID, rec.State, rec.RuleID.String
		case !errors.Is(err, sql.ErrNoRows):
			return model.LiveProgramme{}, fmt.Errorf("get live recording: %w", err)
		}
	}
	if out.MoreAirings, err = g.moreAirings(ctx, session, r.TitleID, out.LiveProgrammeBrief, set); err != nil {
		return model.LiveProgramme{}, err
	}
	return out, nil
}

// programmeState is past, live or upcoming at now; an unknown end counts as open for 24 hours
// (09 4: the longest programme).
func guideState(p model.LiveProgrammeBrief, now time.Time) string {
	switch {
	case p.Start.After(now):
		return guideStateUpcoming
	case !p.Stop.IsZero() && !p.Stop.After(now), p.Stop.IsZero() && !p.Start.Add(guideMaxProgramme).After(now):
		return guideStatePast
	}
	return guideStateLive
}

// moreAirings returns the further airings of the title on the visible channels, from now to the
// end of the preview, by start; not the programme itself.
func (g *Guide) moreAirings(ctx context.Context, session model.Session, titleID int64, self model.LiveProgrammeBrief, set guideSettings) ([]model.LiveProgrammeCard, error) {
	chans, err := g.channels.GuideChannels(ctx, session, false, nil)
	if err != nil {
		return nil, err
	}
	ids := guideChannelIDs(chans)
	m, err := g.mappings(ctx, ids)
	if err != nil {
		return nil, err
	}
	now := g.now()
	var cards []model.LiveProgrammeCard
	byID := guideChannelsByID(chans)
	err = m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.GuideTitleAirings(ctx, epgq.GuideTitleAiringsParams{TitleID: titleID, ChannelIds: epgIDs,
			FromUtc: now.UnixMilli() - shift, ToUtc: now.Add(set.days).UnixMilli() - shift, Lim: guideMaxMoreAirings + 1})
		if err != nil {
			return fmt.Errorf("list title airings: %w", err)
		}
		for _, r := range rows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				if p := guideBrief(guideRow(r), ch, shift); p.Ref != self.Ref {
					cards = append(cards, guideCard(guideRow(r), p, byID[ch]))
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	guideSortCards(cards, chans)
	cards = cards[:min(len(cards), guideMaxMoreAirings)]
	return cards, g.cardImages(ctx, m.q, cards)
}

// card maps a programme with its channel to a card; the image key comes later (cardImages).
func guideCard(r guideRow, p model.LiveProgrammeBrief, c model.LiveChannel) model.LiveProgrammeCard {
	out := model.LiveProgrammeCard{LiveProgrammeBrief: p, Channel: c, Genres: guideGenres(r.Categories)}
	if r.IconUrl.Valid {
		out.ImageKey = imageKey(r.IconUrl.String) // kept only when stored (cardImages)
	}
	return out
}

// cardImages keeps the image key of a card only for an image that is stored and with programme
// images switched on: a card never starts a fetch (09 9: on the first call of the details).
func (g *Guide) cardImages(ctx context.Context, q *epgq.Queries, cards []model.LiveProgrammeCard) error {
	keys := map[string]bool{}
	for _, c := range cards {
		if c.ImageKey != "" {
			keys[c.ImageKey] = true
		}
	}
	ok := map[string]bool{}
	if len(keys) > 0 {
		set, err := g.guideSettings(ctx)
		if err != nil {
			return err
		}
		if set.images {
			list := make([]string, 0, len(keys))
			for k := range keys {
				list = append(list, k)
			}
			stored, err := q.GuideImagesOK(ctx, list)
			if err != nil {
				return fmt.Errorf("list programme images: %w", err)
			}
			for _, k := range stored {
				ok[k] = true
			}
		}
	}
	for i := range cards {
		if !ok[cards[i].ImageKey] {
			cards[i].ImageKey = ""
		}
	}
	return nil
}

// sortCards orders cards by start, then in the order of the channels.
func guideSortCards(cards []model.LiveProgrammeCard, chans []model.LiveChannel) {
	pos := make(map[int64]int, len(chans))
	for i, c := range chans {
		pos[c.ID] = i
	}
	slices.SortStableFunc(cards, func(a, b model.LiveProgrammeCard) int {
		return cmp.Or(a.Start.Compare(b.Start), cmp.Compare(pos[a.Channel.ID], pos[b.Channel.ID]), strings.Compare(a.Ref, b.Ref))
	})
}

func guideChannelsByID(chans []model.LiveChannel) map[int64]model.LiveChannel {
	out := make(map[int64]model.LiveChannel, len(chans))
	for _, c := range chans {
		out[c.ID] = c
	}
	return out
}

// genres splits the categories as delivered (09 8.5): trimmed, without empty ones, at most 10.
func guideGenres(categories sql.NullString) []string {
	if !categories.Valid {
		return nil
	}
	var out []string
	for _, g := range strings.Split(categories.String, guideCategorySep) {
		if g = strings.TrimSpace(g); g != "" && len(out) < guideMaxGenres {
			out = append(out, g)
		}
	}
	return out
}

// episode reads season and episode as the source names them (09 7.1): from xmltv_ns, which counts
// from zero, only when both numbers are there (A, reliable); a dd_progid with an episode part
// (EP…) is reliable without numbers (B). onscreen is shown as it comes, never parsed. nil when the
// source names nothing.
func guideEpisode(ns, onscreen, progID string) *model.LiveEpisode {
	e := &model.LiveEpisode{Onscreen: strings.TrimSpace(onscreen)}
	parts := strings.Split(strings.ReplaceAll(ns, " ", ""), ".")
	if len(parts) >= 2 {
		season, ok1 := guideNSNumber(parts[0])
		number, ok2 := guideNSNumber(parts[1])
		if ok1 && ok2 {
			e.Season, e.Number, e.Reliable = season+1, number+1, true
		}
	}
	if strings.HasPrefix(strings.TrimSpace(progID), "EP") {
		e.Reliable = true
	}
	if e.Season == 0 && e.Onscreen == "" && !e.Reliable {
		return nil
	}
	return e
}

// guideNSNumber reads one part of xmltv_ns: "4" or "4/10" (the total after the slash).
func guideNSNumber(s string) (int, bool) {
	s, _, _ = strings.Cut(s, "/")
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 9999 {
		return 0, false
	}
	return n, true
}
