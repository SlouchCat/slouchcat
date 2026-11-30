package epg

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/live/epg/xmltv"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/ratelimit"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/epgq"
)

// The programme search (searchLiveProgrammes, LS-05, 09 8.4, E-28-23 (a)): a prefix search over
// the title dictionary of epg.db (titles and episode titles, never the description, Z-4), then the
// programmes of those titles on the visible channels of the filter; or, without a text, the
// programmes of the genres (09 8.5, the row «Nach Genre»). Every word of the text becomes a quoted
// FTS5 string, so no input changes the search syntax, and an input that matches nothing (or that
// FTS5 refuses all the same) is an empty page, never an error (AK-L-259, R-7).

const (
	// guideMaxHits caps the hits in all (09 8.4).
	guideMaxHits = 100
	// guideSearchTitles caps the titles taken from the dictionary.
	guideSearchTitles = 2000
	// guideSearchRows caps the programmes read per query before the genres and the cap of 100.
	guideSearchRows = 1000
	// guideSearchTerms caps the words of a search.
	guideSearchTerms = 10
	// guideMaxGenreCounts caps LiveProgrammeSearchPage.genres (contract).
	guideMaxGenreCounts = 50
	// guideSearchPerSecond and guideSearchBurst throttle the search per profile (08 8).
	guideSearchPerSecond = 5
	guideSearchBurst     = 10
	// guideSearchBack is how far back a search reaches (09 8.4: from now minus 3 hours); a
	// programme must not be over.
	guideSearchBack = 3 * time.Hour
)

// guideMatch builds the FTS5 expression of a search: every word of the normalised text (the
// folding of the titles, xmltv.NormTitle) as a quoted prefix string, all of them required. ""
// when no word is left.
func guideMatch(text string) string {
	words := strings.Fields(xmltv.NormTitle(text))
	terms := make([]string, 0, min(len(words), guideSearchTerms))
	for _, w := range words[:min(len(words), guideSearchTerms)] {
		terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	return strings.Join(terms, " ")
}

// guideSearcher is the bucket of one profile with the time of its last search.
type guideSearcher struct {
	l    *ratelimit.Limiter
	last time.Time
}

// guideSearchIdle is how long a bucket stays after the last search of its profile. A bucket is
// full again after guideSearchBurst/guideSearchPerSecond (2 s), so a bucket idle this long is
// the same as a new one, and the map does not grow with every profile that ever searched.
const guideSearchIdle = time.Minute

// allowSearch takes one search of the profile from its bucket.
func (g *Guide) allowSearch(profileID int64) error {
	now := g.now()
	g.searchMu.Lock()
	if now.Sub(g.searchSwept) >= guideSearchIdle {
		for id, b := range g.search {
			if now.Sub(b.last) >= guideSearchIdle {
				delete(g.search, id)
			}
		}
		g.searchSwept = now
	}
	b, ok := g.search[profileID]
	if !ok {
		b = &guideSearcher{l: ratelimit.New("live-programme-search", guideSearchPerSecond, guideSearchBurst, ratelimit.WithClock(g.now))}
		g.search[profileID] = b
	}
	b.last = now
	l := b.l
	g.searchMu.Unlock()
	if !l.Allow() {
		return &model.LiveTooFastError{RetryAfter: time.Second / guideSearchPerSecond}
	}
	return nil
}

// guideWindow is the start window [from, to) of a search and the moment a hit must not be over at.
type guideWindow struct{ from, to, notOver time.Time }

// searchWindow turns when into a window: now running now, today and tomorrow cut in the zone loc,
// week the next 7 days; every hit begins at most 3 hours ago (except a running one) and is not
// over.
func searchWindow(when string, now time.Time, loc *time.Location) (guideWindow, bool) {
	local := now.In(loc)
	midnight := func(days int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+days, 0, 0, 0, 0, loc)
	}
	switch when {
	case "now":
		return guideWindow{from: now.Add(-guideMaxProgramme), to: now.Add(time.Millisecond), notOver: now}, true
	case "today":
		return guideWindow{from: now.Add(-guideSearchBack), to: midnight(1), notOver: now}, true
	case "tomorrow":
		return guideWindow{from: midnight(1), to: midnight(2), notOver: now}, true
	case "week", "":
		return guideWindow{from: now.Add(-guideSearchBack), to: now.Add(7 * guideDay), notOver: now}, true
	}
	return guideWindow{}, false
}

// SearchProgrammes searches the programmes of the visible channels of the filter by text or lists
// them by genre (q.Genres combine with OR); at most 100 hits, by start. Genres counts the genres of
// every hit before the genre filter; MissingEPGChannels the channels of the filter without
// programme data.
func (g *Guide) SearchProgrammes(ctx context.Context, session model.Session, q model.LiveProgrammeSearch) (model.LiveProgrammeSearchPage, error) {
	chans, err := g.channels.GuideChannels(ctx, session, q.Favorites, q.Groups)
	if err != nil {
		return model.LiveProgrammeSearchPage{}, err
	}
	text := strings.TrimSpace(q.Q)
	var verr *model.ValidationError
	switch n := utf8.RuneCountInString(text); {
	case text == "" && len(q.Genres) == 0:
		verr = verr.Add("q", "required")
	case text != "" && n < 2:
		verr = verr.Add("q", "too_short")
	}
	loc := time.Local
	if q.TZ != "" {
		if loc, err = guideZone(q.TZ); err != nil {
			verr, loc = verr.Add("tz", "invalid_value"), time.UTC
		}
	}
	now := g.now()
	win, ok := searchWindow(q.When, now, loc)
	if !ok {
		verr = verr.Add("when", "invalid_value")
	}
	if q.Offset < 0 || q.Limit <= 0 {
		verr = verr.Add("limit", "invalid_value")
	}
	if verr != nil {
		return model.LiveProgrammeSearchPage{}, verr
	}
	if err := g.allowSearch(session.Profile.ID); err != nil {
		return model.LiveProgrammeSearchPage{}, err
	}
	page := model.LiveProgrammeSearchPage{Items: []model.LiveProgrammeCard{}, Offset: q.Offset, Genres: []model.LiveGenreCount{}}
	ids := guideChannelIDs(chans)
	m, err := g.mappings(ctx, ids)
	if err != nil {
		return model.LiveProgrammeSearchPage{}, err
	}
	for _, c := range chans {
		if mp := m.byChannel[c.ID]; mp == nil || mp.epgID == 0 {
			page.MissingEPGChannels++
		}
	}
	if len(m.groups(ids)) == 0 {
		return page, nil
	}
	var hits []model.LiveProgrammeCard
	byID := guideChannelsByID(chans)
	collect := func(shift int64, rows []guideRow) {
		for _, r := range rows {
			for _, ch := range m.channelsOf(r.EpgChannelID, shift) {
				hits = append(hits, guideCard(r, guideBrief(r, ch, shift), byID[ch]))
			}
		}
	}
	if text != "" {
		err = g.searchText(ctx, m, ids, text, win, collect)
	} else {
		err = g.searchGenres(ctx, m, ids, q.Genres, win, collect)
	}
	if err != nil {
		return model.LiveProgrammeSearchPage{}, err
	}
	guideSortCards(hits, chans)
	hits = slices.CompactFunc(hits, func(a, b model.LiveProgrammeCard) bool { return a.Ref == b.Ref })
	page.Genres = genreCounts(hits)
	if text != "" && len(q.Genres) > 0 {
		hits = slices.DeleteFunc(hits, func(c model.LiveProgrammeCard) bool { return !hasGenre(c.Genres, q.Genres) })
	}
	hits = hits[:min(len(hits), guideMaxHits)]
	page.Total = len(hits)
	page.Items = append(page.Items, hits[min(q.Offset, len(hits)):min(q.Offset+q.Limit, len(hits))]...)
	return page, g.cardImages(ctx, m.q, page.Items)
}

// searchText reads the matching titles and their programmes.
func (g *Guide) searchText(ctx context.Context, m guideMapped, ids []int64, text string, win guideWindow, collect func(int64, []guideRow)) error {
	expr := guideMatch(text)
	if expr == "" {
		return nil
	}
	titles, err := m.q.GuideSearchTitleIDs(ctx, epgq.GuideSearchTitleIDsParams{Expr: expr, Lim: guideSearchTitles})
	switch {
	case store.FTSQueryRefused(err):
		// A refused expression is no hit (AK-L-259); nothing of the input goes into the log.
		g.log.Debug("live programme search refused by fts5")
		return nil
	case err != nil:
		// Any other error (busy, I/O, a damaged index) is one of the server (C8 of the review).
		return fmt.Errorf("search programme titles: %w", err)
	}
	if len(titles) == 0 {
		return nil
	}
	subtitles := make([]sql.NullInt64, 0, len(titles))
	for _, id := range titles {
		subtitles = append(subtitles, sql.NullInt64{Int64: id, Valid: true})
	}
	return m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		rows, err := m.q.GuideProgrammesOfTitles(ctx, epgq.GuideProgrammesOfTitlesParams{TitleIds: titles, SubtitleIds: subtitles,
			ChannelIds: epgIDs, FromUtc: win.from.UnixMilli() - shift, ToUtc: win.to.UnixMilli() - shift,
			NowUtc: win.notOver.UnixMilli() - shift, Lim: guideSearchRows})
		if err != nil {
			return fmt.Errorf("search programmes: %w", err)
		}
		list := make([]guideRow, 0, len(rows))
		for _, r := range rows {
			list = append(list, guideRow(r))
		}
		collect(shift, list)
		return nil
	})
}

// searchGenres reads the programmes of every genre (OR).
func (g *Guide) searchGenres(ctx context.Context, m guideMapped, ids []int64, wanted []string, win guideWindow, collect func(int64, []guideRow)) error {
	return m.eachGroup(ids, func(shift int64, epgIDs []int64) error {
		for _, genre := range wanted {
			if genre = strings.TrimSpace(genre); genre == "" || strings.Contains(genre, guideCategorySep) {
				continue
			}
			rows, err := m.q.GuideProgrammesOfGenre(ctx, epgq.GuideProgrammesOfGenreParams{ChannelIds: epgIDs,
				FromUtc: win.from.UnixMilli() - shift, ToUtc: win.to.UnixMilli() - shift, NowUtc: win.notOver.UnixMilli() - shift,
				Genre: genre, Lim: guideSearchRows})
			if err != nil {
				return fmt.Errorf("list programmes of genre: %w", err)
			}
			list := make([]guideRow, 0, len(rows))
			for _, r := range rows {
				list = append(list, guideRow(r))
			}
			collect(shift, list)
		}
		return nil
	})
}

func hasGenre(have, wanted []string) bool {
	return slices.ContainsFunc(have, func(h string) bool {
		return slices.ContainsFunc(wanted, func(w string) bool { return strings.EqualFold(h, strings.TrimSpace(w)) })
	})
}

// genreCounts counts the genres of the cards without regard to case (the first spelling names
// it), most programmes first, at most 50.
func genreCounts(cards []model.LiveProgrammeCard) []model.LiveGenreCount {
	idx := map[string]int{}
	out := []model.LiveGenreCount{}
	for _, c := range cards {
		seen := map[string]bool{}
		for _, name := range c.Genres {
			k := strings.ToLower(name)
			if seen[k] {
				continue
			}
			seen[k] = true
			i, ok := idx[k]
			if !ok {
				i = len(out)
				idx[k] = i
				out = append(out, model.LiveGenreCount{Name: name})
			}
			out[i].Count++
		}
	}
	slices.SortStableFunc(out, func(a, b model.LiveGenreCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out[:min(len(out), guideMaxGenreCounts)]
}
