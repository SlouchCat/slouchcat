package live

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The channel list and its facets for the viewers (listLiveChannels, getLiveChannelFacets; 08 3.2,
// LS-02). The visible channels are read in two static queries and filtered in memory, like the
// administration's list (10 000 channels); the counts of a facet ignore its own selection (the
// pattern of getRadioFacets).

// disturbedStreamStates are the states of the first present source entry that make a channel
// «gestört» for the viewers; the administration's list (catalog, LA-05) without
// local_not_allowed, which is a state of its own: a missing confirmation, not an outage.
var disturbedStreamStates = []string{"failing", "drm", "encrypted", "unsupported"}

// Sort orders of listLiveChannels.
const (
	sortNumber = "number"
	sortName   = "name"
)

// viewerChannel maps a visible channel row (without categories and favourite mark).
func viewerChannel(r liveq.ListLiveVisibleChannelsRow) model.LiveChannel {
	c := model.LiveChannel{ID: r.ID, Number: int(r.Number.Int64), Name: r.Name, Country: r.Country.String,
		Language: r.Language.String, NoAudio: r.NoAudio == 1, NoVideo: r.NoVideo == 1, State: "unknown"}
	switch {
	case r.StreamState == "ok":
		c.State = "ok"
	case r.StreamState == "local_not_allowed": // every present entry is (the query)
		c.State = "not_permitted"
	case slices.Contains(disturbedStreamStates, r.StreamState):
		c.State = "disturbed"
	}
	if r.LogoState == "ok" || r.LogoState == "queued" {
		c.LogoHash = r.LogoHash.String
	}
	return c
}

// catalogEntry is a visible channel with what the filters need.
type catalogEntry struct {
	model.LiveChannel
	nameNorm, sortKey string
	favPos            int // position among the favourites; -1 when none
}

// entries returns every visible channel with its categories and the favourite marks of profileID.
func (v *Viewer) entries(ctx context.Context, profileID int64) ([]catalogEntry, error) {
	rows, err := v.read.ListLiveVisibleChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channels: %w", err)
	}
	cats, err := v.read.ListLiveVisibleChannelCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channel categories: %w", err)
	}
	favs, err := v.read.ListLiveFavoriteRows(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("list live favourites: %w", err)
	}
	pos := make(map[int64]int, len(favs))
	for i, f := range favs {
		pos[f.ChannelID] = i
	}
	byCat := map[int64][]string{}
	for _, c := range cats {
		byCat[c.ChannelID] = append(byCat[c.ChannelID], c.Category)
	}
	members, err := v.read.ListLiveVisibleGroupMemberships(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channel groups: %w", err)
	}
	byGroup := map[int64][]int64{}
	for _, m := range members {
		byGroup[m.ChannelID] = append(byGroup[m.ChannelID], m.GroupID)
	}
	mapped, err := v.read.GuideListChannelEPG(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channel programme data: %w", err)
	}
	hasEPG := make(map[int64]bool, len(mapped))
	for _, m := range mapped {
		hasEPG[m.ChannelID] = true
	}
	out := make([]catalogEntry, 0, len(rows))
	for _, r := range rows {
		e := catalogEntry{LiveChannel: viewerChannel(r), nameNorm: r.NameNorm, sortKey: r.SortKey, favPos: -1}
		e.Categories = byCat[r.ID]
		e.GroupIDs = visibleGroupIDs(byGroup[r.ID])
		e.HasEPG = hasEPG[r.ID]
		if p, ok := pos[r.ID]; ok {
			e.Favorite, e.favPos = true, p
		}
		out = append(out, e)
	}
	return out, nil
}

// visibleGroupIDs returns the visible groups of a channel; an empty list for none, since this
// server has groups (contract 1.48.0: absent only on a server without groups).
func visibleGroupIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// catalog returns every visible channel of entries as model values.
func (v *Viewer) catalog(ctx context.Context, profileID int64) ([]model.LiveChannel, error) {
	es, err := v.entries(ctx, profileID)
	if err != nil {
		return nil, err
	}
	out := make([]model.LiveChannel, 0, len(es))
	for _, e := range es {
		out = append(out, e.LiveChannel)
	}
	return out, nil
}

// channelFilter is a validated LiveChannelQuery.
type channelFilter struct {
	q                              string // folded
	number                         int    // q as a channel number; 0 = none
	countries, languages, category map[string]bool
	favorites                      bool
	ids                            map[int64]bool
	// groups keeps the channels of these groups; a hidden or unknown group matches no channel
	// (no oracle, like ids). nil = no group filter.
	groups map[int64]bool
}

// facets of a channelFilter: the facet whose own selection a count ignores.
const (
	facetNone = iota
	facetCountry
	facetLanguage
	facetCategory
	facetGroup
)

// newChannelFilter validates q; *model.ValidationError for an unknown category or sort order.
func newChannelFilter(q model.LiveChannelQuery) (channelFilter, error) {
	var verr *model.ValidationError
	for _, c := range q.Categories {
		if !slices.Contains(model.LiveCategories, c) {
			verr = verr.Add("category", "invalid_value")
			break
		}
	}
	if q.Sort != "" && q.Sort != sortNumber && q.Sort != sortName {
		verr = verr.Add("sort", "invalid_value")
	}
	if q.Offset < 0 {
		verr = verr.Add("offset", "invalid_value")
	}
	if q.Limit < 0 {
		verr = verr.Add("limit", "invalid_value")
	}
	if verr != nil {
		return channelFilter{}, verr
	}
	f := channelFilter{q: foldName(q.Q), countries: lowerSet(q.Countries), languages: lowerSet(q.Languages),
		category: lowerSet(q.Categories), favorites: q.Favorites}
	if n, err := strconv.Atoi(strings.TrimSpace(q.Q)); err == nil && n > 0 {
		f.number = n
	}
	if len(q.IDs) > 0 {
		f.ids = make(map[int64]bool, len(q.IDs))
		for _, id := range q.IDs {
			f.ids[id] = true
		}
	}
	if len(q.Groups) > 0 {
		f.groups = make(map[int64]bool, len(q.Groups))
		for _, id := range q.Groups {
			f.groups[id] = true
		}
	}
	return f, nil
}

// match reports whether e passes every filter except the one of facet skip.
func (f channelFilter) match(e catalogEntry, skip int) bool {
	switch {
	case f.ids != nil && !f.ids[e.ID],
		f.favorites && !e.Favorite,
		f.q != "" && !strings.Contains(e.nameNorm, f.q) && (f.number == 0 || e.Number != f.number),
		skip != facetCountry && len(f.countries) > 0 && !f.countries[strings.ToLower(e.Country)],
		skip != facetLanguage && len(f.languages) > 0 && !f.languages[strings.ToLower(e.Language)],
		skip != facetGroup && f.groups != nil && !slices.ContainsFunc(e.GroupIDs, func(g int64) bool { return f.groups[g] }):
		return false
	}
	if skip != facetCategory && len(f.category) > 0 {
		return slices.ContainsFunc(e.Categories, func(c string) bool { return f.category[c] })
	}
	return true
}

// ListChannels returns one page of the visible channels that pass the filters of q, by number
// (channels without a number after them, by name; E-28-17 (A)) or by name. A search (q.Q) is
// throttled per profile after the right check (*model.LiveTooFastError).
func (v *Viewer) ListChannels(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelPage, error) {
	if err := v.rights.Check(session); err != nil {
		return model.LiveChannelPage{}, err
	}
	f, err := newChannelFilter(q)
	if err != nil {
		return model.LiveChannelPage{}, err
	}
	if strings.TrimSpace(q.Q) != "" {
		if err := v.allowSearch(session.Profile.ID); err != nil {
			return model.LiveChannelPage{}, err
		}
	}
	es, err := v.entries(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveChannelPage{}, err
	}
	shown := slices.DeleteFunc(es, func(e catalogEntry) bool { return !f.match(e, facetNone) })
	sortEntries(shown, q.Sort)
	limit := q.Limit
	if limit == 0 {
		limit = defaultChannelPage
	}
	page := model.LiveChannelPage{Items: []model.LiveChannel{}, Total: len(shown), Offset: q.Offset}
	for _, e := range shown[min(q.Offset, len(shown)):min(q.Offset+limit, len(shown))] {
		page.Items = append(page.Items, e.LiveChannel)
	}
	if q.Now && v.programmes != nil {
		if err := v.programmes.FillNowNext(ctx, page.Items); err != nil {
			// The channels play without programme data (AK-L-113): the list stays, without now.
			v.log.Warn("live channel list without programme data", "error", err)
			for i := range page.Items {
				page.Items[i].Now, page.Items[i].Next = nil, nil
			}
		}
	}
	return page, nil
}

// GuideChannels returns every visible channel of the favourites and groups filter in the order of
// listLiveChannels, with HasEPG, for the programme guide (stage 2, epg.Channels): without the
// right model.ErrNotFound; a hidden or unknown group matches no channel.
func (v *Viewer) GuideChannels(ctx context.Context, session model.Session, favorites bool, groups []int64) ([]model.LiveChannel, error) {
	if err := v.rights.Check(session); err != nil {
		return nil, err
	}
	f, err := newChannelFilter(model.LiveChannelQuery{Favorites: favorites, Groups: groups})
	if err != nil {
		return nil, err
	}
	es, err := v.entries(ctx, session.Profile.ID)
	if err != nil {
		return nil, err
	}
	shown := slices.DeleteFunc(es, func(e catalogEntry) bool { return !f.match(e, facetNone) })
	sortEntries(shown, "")
	out := make([]model.LiveChannel, 0, len(shown))
	for _, e := range shown {
		out = append(out, e.LiveChannel)
	}
	return out, nil
}

// sortEntries orders es for sort (number when empty).
func sortEntries(es []catalogEntry, sort string) {
	byName := func(a, b catalogEntry) int {
		return cmp.Or(strings.Compare(a.sortKey, b.sortKey), cmp.Compare(a.ID, b.ID))
	}
	if sort == sortName {
		slices.SortFunc(es, byName)
		return
	}
	slices.SortFunc(es, func(a, b catalogEntry) int {
		switch {
		case a.Number != 0 && b.Number != 0:
			return cmp.Or(cmp.Compare(a.Number, b.Number), byName(a, b))
		case a.Number != 0:
			return -1
		case b.Number != 0:
			return 1
		}
		return byName(a, b)
	})
}

// ChannelFacets counts the visible channels per country, language, category and visible group
// under the filters of q; each facet ignores its own selection. A value without channels is left
// out; the groups keep their order (stage 1b).
func (v *Viewer) ChannelFacets(ctx context.Context, session model.Session, q model.LiveChannelQuery) (model.LiveChannelFacets, error) {
	if err := v.rights.Check(session); err != nil {
		return model.LiveChannelFacets{}, err
	}
	q.Sort, q.Offset, q.Limit = "", 0, 0
	f, err := newChannelFilter(q)
	if err != nil {
		return model.LiveChannelFacets{}, err
	}
	es, err := v.entries(ctx, session.Profile.ID)
	if err != nil {
		return model.LiveChannelFacets{}, err
	}
	groups, err := v.read.ListLiveVisibleGroups(ctx)
	if err != nil {
		return model.LiveChannelFacets{}, fmt.Errorf("list live groups: %w", err)
	}
	country, language, category, group := map[string]int{}, map[string]int{}, map[string]int{}, map[int64]int{}
	for _, e := range es {
		if e.Country != "" && f.match(e, facetCountry) {
			country[strings.ToLower(e.Country)]++
		}
		if e.Language != "" && f.match(e, facetLanguage) {
			language[strings.ToLower(e.Language)]++
		}
		if f.match(e, facetCategory) {
			for _, c := range e.Categories {
				category[c]++
			}
		}
		if f.match(e, facetGroup) {
			for _, g := range e.GroupIDs {
				group[g]++
			}
		}
	}
	out := model.LiveChannelFacets{Country: facetCounts(country), Language: facetCounts(language), Category: facetCounts(category),
		Group: []model.LiveGroupFacet{}}
	for _, g := range groups {
		if n := group[g.ID]; n > 0 {
			out.Group = append(out.Group, model.LiveGroupFacet{ID: g.ID, Name: g.Name, Count: n})
		}
	}
	return out, nil
}

// facetCounts orders the counts: most channels first, then by value.
func facetCounts(m map[string]int) []model.LiveFacetCount {
	out := make([]model.LiveFacetCount, 0, len(m))
	for v, n := range m {
		out = append(out, model.LiveFacetCount{Value: v, Count: n})
	}
	slices.SortFunc(out, func(a, b model.LiveFacetCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Value, b.Value))
	})
	return out
}

func lowerSet(vs []string) map[string]bool {
	if len(vs) == 0 {
		return nil
	}
	out := make(map[string]bool, len(vs))
	for _, v := range vs {
		out[strings.ToLower(strings.TrimSpace(v))] = true
	}
	return out
}

// foldName folds a search like the catalog folds a channel name into live_channels.name_norm
// (catalog nameNorm): lower case, runs of anything but letters and digits as one space.
func foldName(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}
