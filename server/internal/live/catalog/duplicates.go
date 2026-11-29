package catalog

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Duplicate suggestions (listLiveDuplicates, dismissLiveDuplicate; LA-07, 07 7.4, LTV-006.11).
// They are computed per request from three keys and never stored: the same EPG id (tvg-id) of
// entries in two different sources, the same name after folding (name_norm) and the same address
// fingerprint (url_fp). Two channels sharing a key are linked unless the administrator marked the
// pair «Kein Duplikat»; linked channels form one suggestion. Nothing here changes a channel: only
// mergeLiveChannels merges, on command (LTV-006.18, AK-L-048).

// Reasons of a suggestion (contract LiveDuplicate.reasons).
const (
	dupEPGID  = "epg_id"
	dupName   = "name"
	dupStream = "stream"
)

// maxDuplicateChannels caps one suggestion (contract LiveDuplicate.channels, 20 like mergeIds).
const maxDuplicateChannels = 20

type dupPair struct{ a, b int64 } // a < b

func pairOf(x, y int64) dupPair {
	if x > y {
		x, y = y, x
	}
	return dupPair{x, y}
}

// Duplicates returns one page of the suggestions; Total counts all of them.
func (s *Service) Duplicates(ctx context.Context, q model.LiveDuplicateQuery) (model.LiveDuplicatePage, error) {
	all, err := s.duplicates(ctx)
	if err != nil {
		return model.LiveDuplicatePage{}, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	out := model.LiveDuplicatePage{Items: []model.LiveDuplicate{}, Total: len(all), Offset: q.Offset}
	if q.Offset < len(all) {
		out.Items = all[q.Offset:min(len(all), q.Offset+limit)]
	}
	return out, nil
}

// duplicates computes every suggestion, in the order of the channel that would stay (number, then
// name, then id).
func (s *Service) duplicates(ctx context.Context) ([]model.LiveDuplicate, error) {
	rows, err := s.read.ListLiveDuplicateChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live channels for duplicates: %w", err)
	}
	keys, err := s.read.ListLiveDuplicateKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live duplicate keys: %w", err)
	}
	dis, err := s.read.ListLiveDuplicateDismissals(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live duplicate dismissals: %w", err)
	}
	chans := make(map[int64]*liveq.ListLiveDuplicateChannelsRow, len(rows))
	for i := range rows {
		chans[rows[i].ID] = &rows[i]
	}
	dismissed := make(map[dupPair]bool, len(dis))
	for _, d := range dis {
		dismissed[dupPair{d.ChannelA, d.ChannelB}] = true
	}

	// The channels per key; an EPG id remembers the sources of each channel, because only entries of
	// two different sources make the reason epg_id (07 7.4 «über Quellen»).
	byName := map[string][]int64{}
	for _, r := range rows {
		if r.NameNorm != "" {
			byName[r.NameNorm] = append(byName[r.NameNorm], r.ID)
		}
	}
	type tvgEntry struct{ channel, source int64 }
	byTvg := map[string][]tvgEntry{}
	byFP := map[string][]int64{}
	for _, k := range keys {
		if k.TvgID.Valid && k.TvgID.String != "" {
			byTvg[k.TvgID.String] = append(byTvg[k.TvgID.String], tvgEntry{k.ChannelID, k.SourceID})
		}
		if k.UrlFp.Valid && k.UrlFp.String != "" && !slices.Contains(byFP[k.UrlFp.String], k.ChannelID) {
			byFP[k.UrlFp.String] = append(byFP[k.UrlFp.String], k.ChannelID)
		}
	}

	// Links between two channels with their reasons. A channel of a key is linked to the first
	// earlier channel of the key it may be linked to (not itself, not a dismissed pair, for epg_id
	// another source), which is enough for the components and stays linear in the usual case.
	reasons := map[dupPair][]string{}
	epg := map[dupPair]string{}
	link := func(x, y int64, why string) {
		p := pairOf(x, y)
		if !slices.Contains(reasons[p], why) {
			reasons[p] = append(reasons[p], why)
		}
	}
	linkable := func(x, y int64) bool { return x != y && !dismissed[pairOf(x, y)] }
	linkKey := func(ids []int64, why string) {
		for i := 1; i < len(ids); i++ {
			for _, o := range ids[:i] {
				if linkable(o, ids[i]) {
					link(o, ids[i], why)
					break
				}
			}
		}
	}
	for _, ids := range byName {
		linkKey(ids, dupName)
	}
	for _, ids := range byFP {
		linkKey(ids, dupStream)
	}
	for tvg, es := range byTvg {
		for i := 1; i < len(es); i++ {
			for _, o := range es[:i] {
				if o.source != es[i].source && linkable(o.channel, es[i].channel) {
					link(o.channel, es[i].channel, dupEPGID)
					if p := pairOf(o.channel, es[i].channel); epg[p] == "" {
						epg[p] = tvg
					}
					break
				}
			}
		}
	}

	// Components over the links (union-find).
	parent := map[int64]int64{}
	var find func(int64) int64
	find = func(x int64) int64 {
		p, ok := parent[x]
		if !ok || p == x {
			return x
		}
		r := find(p)
		parent[x] = r
		return r
	}
	for p := range reasons {
		ra, rb := find(p.a), find(p.b)
		if ra != rb {
			parent[max(ra, rb)] = min(ra, rb)
		}
	}
	members := map[int64]bool{}
	comps := map[int64][]int64{}
	for p := range reasons {
		for _, id := range []int64{p.a, p.b} {
			if !members[id] {
				members[id] = true
				r := find(id)
				comps[r] = append(comps[r], id)
			}
		}
	}

	var out []model.LiveDuplicate
	for _, ids := range comps {
		slices.SortFunc(ids, func(x, y int64) int { return keepOrder(chans[x], chans[y]) })
		for _, bucket := range splitDismissed(ids, dismissed) {
			if d, ok := suggestion(bucket, chans, reasons, epg); ok {
				out = append(out, d)
			}
		}
	}
	slices.SortFunc(out, func(x, y model.LiveDuplicate) int {
		return keepOrder(chans[x.KeepID], chans[y.KeepID])
	})
	return out, nil
}

// keepOrder sorts the channel that should stay first: the one with a number, then the one with
// more favourites (LA-07 step 1), then the lower number, the name and the id.
func keepOrder(x, y *liveq.ListLiveDuplicateChannelsRow) int {
	if c := cmp.Compare(boolInt(y.Number.Valid), boolInt(x.Number.Valid)); c != 0 {
		return c
	}
	if c := cmp.Compare(y.Favorites, x.Favorites); c != 0 {
		return c
	}
	if c := cmp.Compare(x.Number.Int64, y.Number.Int64); c != 0 {
		return c
	}
	if c := cmp.Compare(x.NameNorm, y.NameNorm); c != 0 {
		return c
	}
	return cmp.Compare(x.ID, y.ID)
}

// splitDismissed parts a component so that no part holds a dismissed pair and none more than
// maxDuplicateChannels channels: each channel joins the first part it fits in.
func splitDismissed(ids []int64, dismissed map[dupPair]bool) [][]int64 {
	var parts [][]int64
next:
	for _, id := range ids {
		for i, part := range parts {
			if len(part) >= maxDuplicateChannels {
				continue
			}
			ok := true
			for _, o := range part {
				if dismissed[pairOf(id, o)] {
					ok = false
					break
				}
			}
			if ok {
				parts[i] = append(part, id)
				continue next
			}
		}
		parts = append(parts, []int64{id})
	}
	return parts
}

// suggestion builds one suggestion from a part; a part without a link inside it is none.
func suggestion(ids []int64, chans map[int64]*liveq.ListLiveDuplicateChannelsRow, reasons map[dupPair][]string,
	epg map[dupPair]string) (model.LiveDuplicate, bool) {
	if len(ids) < 2 {
		return model.LiveDuplicate{}, false
	}
	d := model.LiveDuplicate{KeepID: ids[0]}
	linked := map[int64]bool{}
	for i, a := range ids {
		for _, b := range ids[i+1:] {
			p := pairOf(a, b)
			rs := reasons[p]
			if len(rs) == 0 {
				continue
			}
			linked[a], linked[b] = true, true
			for _, r := range rs {
				if !slices.Contains(d.Reasons, r) {
					d.Reasons = append(d.Reasons, r)
				}
			}
			if d.EPGID == "" {
				d.EPGID = epg[p]
			}
		}
	}
	for _, id := range ids {
		if !linked[id] {
			continue
		}
		c := chans[id]
		d.Channels = append(d.Channels, model.LiveDuplicateChannel{ID: c.ID, Number: int(c.Number.Int64), Name: c.Name,
			SourceName: c.SourceName, LogoHash: logoHash(c.LogoState, c.LogoHash), Enabled: c.Enabled == 1, Favorites: int(c.Favorites)})
	}
	if len(d.Channels) < 2 {
		return model.LiveDuplicate{}, false
	}
	d.KeepID = d.Channels[0].ID
	slices.SortFunc(d.Reasons, func(x, y string) int { return cmp.Compare(reasonRank(x), reasonRank(y)) })
	return d, true
}

func reasonRank(r string) int {
	switch r {
	case dupEPGID:
		return 0
	case dupName:
		return 1
	}
	return 2
}

// DismissDuplicate remembers every pair of channelIDs as «Kein Duplikat» (idempotent); an unknown
// channel or a tombstone is model.ErrNotFound, fewer than two distinct channels a validation error.
func (s *Service) DismissDuplicate(ctx context.Context, channelIDs []int64) error {
	ids := slices.Clone(channelIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) < 2 || len(ids) > maxDuplicateChannels {
		var verr *model.ValidationError
		return verr.Add("channelIds", "invalid")
	}
	for _, id := range ids {
		if _, err := s.read.GetLiveChannel(ctx, id); err != nil {
			return notFound(err)
		}
	}
	now := s.nowMs()
	return s.inTx(ctx, func(q *liveq.Queries) error {
		for i, a := range ids {
			for _, b := range ids[i+1:] {
				if err := q.DismissLiveDuplicatePair(ctx, liveq.DismissLiveDuplicatePairParams{ChannelA: a, ChannelB: b, Now: now}); err != nil {
					return fmt.Errorf("dismiss live duplicate: %w", err)
				}
			}
		}
		return nil
	})
}
