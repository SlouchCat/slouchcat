package live

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// The strategy «automatisch» (architecture 6.2): «Solange jemand im Haushalt Live-TV schaut, hält
// der Server die meistgenutzten Sender der letzten 14 Tage bereit, und noch 10 Minuten danach.»
//
//  1. The rank list over the channels with the strategy automatic: first the favourites of the
//     profiles that watch now (switchable, automatic_favorites), then by the days of the last
//     14 days on which the channel was shown at least 30 s (all profiles, from the session rows),
//     on a tie the one seen last first, then by channel number.
//  2. The first N (automatic_keep, 0 to 10) are held.
//  3. The hold comes with the first live session and ends 10 minutes after the last.
//  4. The list is computed at most once a minute.
//  5. Not for a channel without an entry of a source with the switch on, nor while precautionary
//     reception of its source rests (acquireKind refuses it), nor with preloading off globally
//     (interpretation Z-1).
//
// It never runs around the clock and never starts a transcode: the hold only receives into the
// ring.

// channelUse is the use of a channel for the rank list.
type channelUse struct {
	ChannelID int64
	Days      int
	LastShown time.Time
}

// rankAutomatic returns the channels to hold «automatisch», best first: of candidates (the
// channels with the strategy automatic and the switch, in channel number order), favourites first
// when favs is set, then by use.
func rankAutomatic(candidates []planChannel, favorites []int64, use []channelUse, favs bool, n int) []int64 {
	if n <= 0 || len(candidates) == 0 {
		return nil
	}
	favPos := map[int64]int{}
	if favs {
		for i, id := range favorites {
			if _, ok := favPos[id]; !ok {
				favPos[id] = i
			}
		}
	}
	byID := map[int64]channelUse{}
	for _, u := range use {
		byID[u.ChannelID] = u
	}
	list := make([]planChannel, len(candidates))
	copy(list, candidates)
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		fa, okA := favPos[a.ID]
		fb, okB := favPos[b.ID]
		if okA != okB {
			return okA
		}
		if okA && fa != fb {
			return fa < fb
		}
		ua, ub := byID[a.ID], byID[b.ID]
		if ua.Days != ub.Days {
			return ua.Days > ub.Days
		}
		if !ua.LastShown.Equal(ub.LastShown) {
			return ua.LastShown.After(ub.LastShown)
		}
		return false // channel number order of candidates
	})
	out := make([]int64, 0, min(n, len(list)))
	for _, c := range list[:min(n, len(list))] {
		out = append(out, c.ID)
	}
	return out
}

// automaticList computes the rank list from the store (step of the reception clock, at most once
// a minute).
func (r *reception) automaticList(ctx context.Context, plan receptionPlan, now time.Time) ([]int64, error) {
	if !plan.PreloadGlobal || plan.AutomaticKeep <= 0 {
		return nil, nil
	}
	var cands []planChannel
	for _, c := range plan.Channels {
		if c.Strategy == StrategyAutomatic && c.Switched {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		return nil, nil
	}
	use, err := r.store.useDays(ctx, now.Add(-r.k.useWindow), now, r.k.useMin)
	if err != nil {
		return nil, fmt.Errorf("live channel use: %w", err)
	}
	var favs []int64
	if plan.AutomaticFavorites {
		if favs, err = r.store.watchingFavorites(ctx); err != nil {
			return nil, fmt.Errorf("live watching favourites: %w", err)
		}
	}
	return rankAutomatic(cands, favs, use, plan.AutomaticFavorites, plan.AutomaticKeep), nil
}

// watchingLocked reports «jemand schaut Live-TV»: an admitted live session now, or one that ended
// less than 10 minutes ago (6.2 rule 3).
func (s *Service) watchingLocked(now time.Time, tail time.Duration) bool {
	return s.sessions > 0 || (!s.lastSession.IsZero() && now.Sub(s.lastSession) < tail)
}

// automaticRankLocked returns the place of the channel on the rank list «automatisch»; a channel
// that is not on it comes last (8.2 step 2: the last of the list gives way first).
func (s *Service) automaticRankLocked(channelID int64) int {
	if s.rcp != nil {
		for i, id := range s.rcp.auto {
			if id == channelID {
				return i
			}
		}
	}
	return 1 << 30
}
