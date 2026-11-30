package catalog

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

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

// dupCountAge bounds how long the overview shows a cached number of suggestions: favourites of the
// viewers (package live) change which channel stays, outside the transactions of the catalogue.
const dupCountAge = 30 * time.Second

type dupCount struct {
	writes uint64
	at     time.Time
	total  int
	ok     bool
}

// DuplicateCount is the number of suggestions for the overview (getLiveOverview). It is computed
// again only after a write of the catalogue (an import, a merge, a split, «Kein Duplikat», a change
// of a channel) or after dupCountAge, not on every request (review of stage 1b, finding 11).
func (s *Service) DuplicateCount(ctx context.Context) (int, error) {
	writes, now := s.writes.Load(), s.now()
	s.dupMu.Lock()
	c := s.dupCount
	s.dupMu.Unlock()
	if c.ok && c.writes == writes && now.Sub(c.at) < dupCountAge {
		return c.total, nil
	}
	all, err := s.duplicates(ctx)
	if err != nil {
		return 0, err
	}
	s.dupMu.Lock()
	s.dupCount = dupCount{writes: writes, at: now, total: len(all), ok: true}
	s.dupMu.Unlock()
	return len(all), nil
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

	// Links between two channels with their reasons. A channel of a key is linked to every earlier
	// channel of the key it may be linked to (not itself, not a dismissed pair, for epg_id another
	// source), at most maxDuplicateChannels of them: a dismissed pair never cuts a third channel of
	// the key off (A, B, C of one name with A–B dismissed keep A–C and B–C), and a key of many
	// channels stays bounded.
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
			n := 0
			for _, o := range ids[:i] {
				if n < maxDuplicateChannels && linkable(o, ids[i]) {
					link(o, ids[i], why)
					n++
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
			n := 0
			for _, o := range es[:i] {
				if n < maxDuplicateChannels && o.source != es[i].source && linkable(o.channel, es[i].channel) {
					link(o.channel, es[i].channel, dupEPGID)
					if p := pairOf(o.channel, es[i].channel); epg[p] == "" {
						epg[p] = tvg
					}
					n++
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
		for _, bucket := range splitDismissed(ids, dismissed, reasons) {
			if d, ok := suggestion(bucket, chans, reasons, epg); ok {
				out = append(out, d)
			}
		}
	}
	slices.SortFunc(out, func(x, y model.LiveDuplicate) int {
		if c := keepOrder(chans[x.KeepID], chans[y.KeepID]); c != 0 {
			return c
		}
		return cmp.Compare(x.Channels[1].ID, y.Channels[1].ID)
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
// maxDuplicateChannels channels. Each channel (in the order of ids) joins every part it fits in
// and is linked to; one that joins none starts a part with the earlier channels it is linked to
// that fit together. So a channel linked to both channels of a dismissed pair is suggested with
// each of them (A, B, C with A–B dismissed: A with C and B with C). A part another one holds
// completely is left out.
func splitDismissed(ids []int64, dismissed map[dupPair]bool, reasons map[dupPair][]string) [][]int64 {
	fits := func(part []int64, id int64) bool {
		if len(part) >= maxDuplicateChannels {
			return false
		}
		for _, o := range part {
			if dismissed[pairOf(id, o)] {
				return false
			}
		}
		return true
	}
	linked := func(part []int64, id int64) bool {
		return slices.ContainsFunc(part, func(o int64) bool { return len(reasons[pairOf(id, o)]) > 0 })
	}
	var parts [][]int64
	for i, id := range ids {
		joined := false
		for j, part := range parts {
			if fits(part, id) && linked(part, id) {
				parts[j] = append(part, id)
				joined = true
			}
		}
		if joined {
			continue
		}
		part := []int64{id}
		for _, o := range ids[:i] {
			if len(reasons[pairOf(id, o)]) > 0 && fits(part, o) {
				part = append(part, o)
			}
		}
		slices.SortFunc(part, func(x, y int64) int { return cmp.Compare(slices.Index(ids, x), slices.Index(ids, y)) })
		parts = append(parts, part)
	}
	var out [][]int64
	for i, p := range parts {
		inner := false
		for j, q := range parts {
			if i != j && len(q) >= len(p) && (len(q) > len(p) || j < i) &&
				!slices.ContainsFunc(p, func(id int64) bool { return !slices.Contains(q, id) }) {
				inner = true
				break
			}
		}
		if !inner {
			out = append(out, p)
		}
	}
	return out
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
	err := s.inTx(ctx, func(q *liveq.Queries) error {
		for i, a := range ids {
			for _, b := range ids[i+1:] {
				if err := q.DismissLiveDuplicatePair(ctx, liveq.DismissLiveDuplicatePairParams{ChannelA: a, ChannelB: b, Now: now}); err != nil {
					return fmt.Errorf("dismiss live duplicate: %w", err)
				}
			}
		}
		return nil
	})
	if err == nil {
		s.log.WarnContext(ctx, "live duplicate dismissed", "channel_ids", ids)
	}
	return err
}
