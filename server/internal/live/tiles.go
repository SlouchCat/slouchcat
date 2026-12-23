package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The tiles of a source (concept 34, sections 4.2 and 4.3): one per channel, the qualities of it
// together. They are part of the list in memory (listState) and computed when it is read.

// listTile is one tile, by indices into listState.entries. Every entry the tiles show belongs to
// exactly one tile (own); all are the qualities the tile names. They differ only when two qualities of
// a channel are in television, each with a tile of its own: both name all.
type listTile struct {
	main     int
	own, all []int
	themes   uint16
}

// buildTiles returns the tiles of a list in the order of the source. An entry missing in the source is
// only in them while it is in television.
func (st *listState) buildTiles() []listTile {
	tiles := make([]listTile, 0, len(st.entries))
	for g := range st.groups {
		grp := &st.groups[g]
		languages, topics := groupThemes(grp.title)
		clusters := map[tileKey]int{}
		var members [][]int
		for i := grp.first; i < grp.end; i++ {
			e := &st.entries[i]
			if e.has(entMissing) && !e.has(entOffered) {
				continue
			}
			key, shared := tileKeyOf(grp.id, e.name)
			at, ok := clusters[key]
			if !shared || !ok {
				at = len(members)
				members = append(members, nil)
				if shared {
					clusters[key] = at
				}
			}
			members[at] = append(members[at], i)
		}
		for _, all := range members {
			first := len(tiles)
			var rest []int // not in television
			for _, i := range all {
				if st.entries[i].has(entOffered) {
					tiles = append(tiles, listTile{main: i, own: []int{i}, all: all})
				} else {
					rest = append(rest, i)
				}
			}
			switch {
			case len(tiles) == first:
				tiles = append(tiles, listTile{main: st.preselected(all), own: all, all: all})
			case len(rest) > 0:
				t := &tiles[first]
				t.own = append(t.own, rest...)
				slices.Sort(t.own)
			}
			for n := first; n < len(tiles); n++ {
				tiles[n].themes = entryThemes(st.entries[tiles[n].main].name, languages, topics)
			}
		}
	}
	slices.SortStableFunc(tiles, func(a, b listTile) int { return a.own[0] - b.own[0] })
	return tiles
}

// preselected returns the best quality of entries (qualityRank), the first of equal ones.
func (st *listState) preselected(entries []int) int {
	return slices.MinFunc(entries, func(a, b int) int {
		return qualityRank(st.entries[a].quality) - qualityRank(st.entries[b].quality)
	})
}

// tileFilter is a compiled model.LiveEntrySearch without the groups, the page and the references.
type tileFilter struct {
	q       listQuery
	theme   uint16 // 0 = any
	onlyNew bool
}

func (st *listState) tileMatches(t *listTile, f tileFilter) bool {
	if f.theme != 0 && t.themes&f.theme == 0 {
		return false
	}
	if f.onlyNew && !slices.ContainsFunc(t.own, func(i int) bool { return st.entries[i].has(entNew) }) {
		return false
	}
	return f.q.empty() || slices.ContainsFunc(t.own, func(i int) bool {
		return f.q.match(st.entries[i].hay, st.groups[st.entries[i].group].hay)
	})
}

// withRefs narrows the tiles to those of the references. An entry missing in the source and not in
// television, which has no tile, gets one of its own: the draft that names it shows it as missing.
func (st *listState) withRefs(tiles []listTile, refs []model.LiveEntryRef) []listTile {
	wanted := map[int]bool{}
	for _, r := range refs {
		if i, ok := st.entryIdx[r.EntryID]; ok {
			wanted[i] = true
		}
	}
	var out []listTile
	for _, t := range tiles {
		hit := false
		for _, i := range t.own {
			if wanted[i] {
				hit = true
				delete(wanted, i)
			}
		}
		if hit {
			out = append(out, t)
		}
	}
	for i := range wanted {
		if e := &st.entries[i]; e.has(entMissing) {
			languages, topics := groupThemes(st.groups[e.group].title)
			out = append(out, listTile{main: i, own: []int{i}, all: []int{i}, themes: entryThemes(e.name, languages, topics)})
		}
	}
	slices.SortStableFunc(out, func(a, b listTile) int { return a.own[0] - b.own[0] })
	return out
}

// tile returns a tile as the administration shows it, without its channel lists.
func (st *listState) tile(t *listTile) model.LiveEntryTile {
	e := &st.entries[t.main]
	out := model.LiveEntryTile{Ref: model.LiveEntryRef{EntryID: e.id}, ChannelID: e.channelID, Name: e.own,
		SourceGroupTitle: st.groups[e.group].title, Quality: e.quality, Qualities: make([]model.LiveEntryQuality, 0, len(t.all)),
		GroupIDs: []int64{}, Missing: e.has(entMissing), HasLogo: e.has(entSourceLogo)}
	if out.Name == "" {
		out.Name = tileName(e.name)
	}
	for _, i := range t.all {
		q := &st.entries[i]
		out.Qualities = append(out.Qualities, model.LiveEntryQuality{EntryID: q.id, Quality: q.quality, ChannelID: q.channelID})
	}
	for _, i := range t.own {
		out.New = out.New || st.entries[i].has(entNew)
	}
	return out
}

// withLists fills the channel lists of tiles, in the order of the administration.
func (s *Service) withLists(ctx context.Context, tiles []model.LiveEntryTile) error {
	at := map[int64][]int{}
	for i, t := range tiles {
		if t.ChannelID != 0 {
			at[t.ChannelID] = append(at[t.ChannelID], i)
		}
	}
	ids := make([]int64, 0, len(at))
	for id := range at {
		ids = append(ids, id)
	}
	rows, err := liveq.New(s.db.Read).ListLiveListsOfChannels(ctx, ids)
	if err != nil {
		return fmt.Errorf("live: lists of channels: %w", err)
	}
	for _, r := range rows {
		for _, i := range at[r.ChannelID] {
			tiles[i].GroupIDs = append(tiles[i].GroupIDs, r.GroupID)
		}
	}
	return nil
}

// singleTile returns the one tile of a source of a single address with its themes; ok is false for a
// list or a login. model.ErrNotFound, model.ErrLiveNoSourceList for programme data.
func (s *Service) singleTile(ctx context.Context, sourceID int64) (tile model.LiveEntryTile, themes uint16, ok bool, err error) {
	q := liveq.New(s.db.Read)
	head, err := q.GetLiveSourceListHead(ctx, sourceID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return tile, 0, false, model.ErrNotFound
	case err != nil:
		return tile, 0, false, fmt.Errorf("live: source: %w", err)
	case head.Kind == model.LiveSourceList || head.Kind == model.LiveSourceXtream:
		return tile, 0, false, nil
	case head.Kind == model.LiveSourceGuide:
		return tile, 0, false, model.ErrLiveNoSourceList
	}
	rows, err := q.ListLiveAdminChannels(ctx, liveq.ListLiveAdminChannelsParams{SourceID: sourceID})
	if err != nil {
		return tile, 0, false, fmt.Errorf("live: channel of the source: %w", err)
	}
	if len(rows) == 0 { // deleted between the two reads
		return tile, 0, false, model.ErrNotFound
	}
	r := rows[0]
	tile = model.LiveEntryTile{Ref: model.LiveEntryRef{ChannelID: r.ID}, ChannelID: r.ID, Name: r.Name,
		Qualities: []model.LiveEntryQuality{}, GroupIDs: []int64{}, Missing: r.MissingSince.Valid}
	if r.OwnName.Valid {
		tile.Name = r.OwnName.String
	}
	page := []model.LiveEntryTile{tile}
	if err := s.withLists(ctx, page); err != nil {
		return tile, 0, false, err
	}
	return page[0], entryThemes(tile.Name, 0, 0), true, nil
}

func validateEntrySearch(in model.LiveEntrySearch) *model.ValidationError {
	var verr *model.ValidationError
	if !model.LiveSearchValid(in.Q) {
		verr = verr.Add("q", "invalid_value")
	}
	if len(in.SourceGroupIDs) > model.LiveFilterValuesMax {
		verr = verr.Add("sourceGroupIds", "invalid_value")
	}
	if in.Theme != "" && themeBit(in.Theme) == 0 {
		verr = verr.Add("theme", "invalid_value")
	}
	if len(in.Refs) > model.LiveRefsMax || slices.ContainsFunc(in.Refs, func(r model.LiveEntryRef) bool { return !r.Valid() }) {
		verr = verr.Add("refs", "invalid_value")
	}
	if in.Offset < 0 || in.Offset > pageOffsetMax {
		verr = verr.Add("offset", "invalid_value")
	}
	if in.Limit < 0 || in.Limit > model.LiveTilePageMax {
		verr = verr.Add("limit", "invalid_value")
	}
	return verr
}

// SearchEntries answers searchLiveEntries: the tiles of a source narrowed by in, a page of them or with
// in.IDsOnly the references of all. Computed on the list in memory (listState); the browser never loads
// every entry. The tiles of a list or a login are in the order of the source; a single address has one
// tile. An entry missing in the source comes only when it is in television or named in in.Refs.
// model.ErrNotFound; model.ErrLiveNoSourceList for programme data; *model.ValidationError (q,
// sourceGroupIds, theme, refs, offset, limit; idsOnly with model.LiveTooMany above model.LiveRefsMax).
func (s *Service) SearchEntries(ctx context.Context, sourceID int64, in model.LiveEntrySearch) (model.LiveEntryPage, error) {
	single, themes, isSingle, err := s.singleTile(ctx, sourceID)
	if err != nil {
		return model.LiveEntryPage{}, err
	}
	if verr := validateEntrySearch(in); verr != nil {
		return model.LiveEntryPage{}, verr
	}
	if in.Limit == 0 {
		in.Limit = model.LiveTilePageSize
	}
	f := tileFilter{q: parseListQuery(in.Q), theme: themeBit(in.Theme), onlyNew: in.OnlyNew}
	if isSingle {
		return searchSingle(single, themes, f, in), nil
	}
	st, err := s.listState(ctx, sourceID)
	if err != nil {
		return model.LiveEntryPage{}, err
	}
	tiles := st.tiles
	if in.Refs != nil {
		tiles = st.withRefs(tiles, in.Refs)
	}
	inGroups := idSet(in.SourceGroupIDs)
	counts := make([]int, len(st.groups))
	var hits []*listTile
	for i := range tiles {
		t := &tiles[i]
		if !st.tileMatches(t, f) {
			continue
		}
		g := st.entries[t.main].group
		counts[g]++
		if len(in.SourceGroupIDs) == 0 || inGroups[st.groups[g].id] {
			hits = append(hits, t)
		}
	}
	out := model.LiveEntryPage{ListVersion: st.version, Total: len(st.tiles), Matching: len(hits), Entries: []model.LiveEntryTile{}}
	if in.IDsOnly {
		if len(hits) > model.LiveRefsMax {
			return model.LiveEntryPage{}, (&model.ValidationError{}).Add("idsOnly", model.LiveTooMany)
		}
		out.Refs = make([]model.LiveEntryRef, 0, len(hits))
		for _, t := range hits {
			out.Refs = append(out.Refs, model.LiveEntryRef{EntryID: st.entries[t.main].id})
		}
		return out, nil
	}
	if in.Offset == 0 {
		out.Groups = []model.LiveEntryGroup{}
		for g, n := range counts {
			if n > 0 {
				out.Groups = append(out.Groups, model.LiveEntryGroup{ID: st.groups[g].id, Title: st.groups[g].title, Count: n})
			}
		}
	}
	for _, t := range hits[min(in.Offset, len(hits)):min(in.Offset+in.Limit, len(hits))] {
		out.Entries = append(out.Entries, st.tile(t))
	}
	return out, s.withLists(ctx, out.Entries)
}

// searchSingle is SearchEntries for a single address, which has no groups and is never new.
func searchSingle(tile model.LiveEntryTile, themes uint16, f tileFilter, in model.LiveEntrySearch) model.LiveEntryPage {
	out := model.LiveEntryPage{Total: 1, Entries: []model.LiveEntryTile{}}
	hit := !f.onlyNew && len(in.SourceGroupIDs) == 0 && (f.theme == 0 || themes&f.theme != 0) &&
		f.q.match(foldText(tile.Name)) && (in.Refs == nil || slices.Contains(in.Refs, tile.Ref))
	if hit {
		out.Matching = 1
	}
	switch {
	case in.IDsOnly:
		out.Refs = []model.LiveEntryRef{}
		if hit {
			out.Refs = append(out.Refs, tile.Ref)
		}
		return out
	case in.Offset == 0:
		out.Groups = []model.LiveEntryGroup{}
		if hit {
			out.Entries = append(out.Entries, tile)
		}
	}
	return out
}

// ListSuggestions answers listLiveListSuggestions: the themes (in the order of model.LiveThemes) with at
// least one tile that SearchEntries finds with the same theme, each with its count and at most
// model.LiveListFirst examples. The rules are in themes.go. Errors as SearchEntries, without the
// validation.
func (s *Service) ListSuggestions(ctx context.Context, sourceID int64) ([]model.LiveListSuggestion, error) {
	single, themes, isSingle, err := s.singleTile(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	out := []model.LiveListSuggestion{}
	if isSingle {
		for _, theme := range model.LiveThemes {
			if themes&themeBit(theme) != 0 {
				out = append(out, model.LiveListSuggestion{Theme: theme, Count: 1, Examples: []model.LiveEntryTile{single}})
			}
		}
		return out, nil
	}
	st, err := s.listState(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	for _, theme := range model.LiveThemes {
		g := model.LiveListSuggestion{Theme: theme, Examples: []model.LiveEntryTile{}}
		for i := range st.tiles {
			t := &st.tiles[i]
			if t.themes&themeBit(theme) == 0 {
				continue
			}
			if g.Count++; len(g.Examples) < model.LiveListFirst {
				g.Examples = append(g.Examples, st.tile(t))
			}
		}
		if g.Count == 0 {
			continue
		}
		if err := s.withLists(ctx, g.Examples); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}
