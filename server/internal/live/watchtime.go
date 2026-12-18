package live

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// Watch time (concept 31 section 14, K31-F-61), built after the pattern of the radio's listen time
// (radio/listentime.go), not shared with it: a fetch credits the wall-clock time in which it
// writes channel data (keep-alive packets do not count) to the quarter hour it falls in, summed in
// memory per profile and quarter and written every creditFlushEvery and when a fetch ends. After
// each write the profiles concerned are checked against their daily limit; at the limit their
// fetches end.

// quarterMs is the length of a quarter hour in ms (live_watch_time.quarter = ms / quarterMs).
const quarterMs = 900_000

type creditKey struct {
	profileID int64
	quarter   int64
}

// credit adds the time since the fetch's last data write, at most keepAliveEvery per gap: a longer
// gap was silence (the device got keep-alive packets), but a source that sends in bursts (a chunk
// every two seconds) still accrues.
func (s *Service) credit(w *watcher) {
	now := s.now()
	s.vmu.Lock()
	defer s.vmu.Unlock()
	last := w.last
	w.last = now
	if last.IsZero() {
		return
	}
	s.addCreditLocked(w, last, min(now.Sub(last), keepAliveEvery))
}

// creditSpan credits d of watch time ending now (a delivered segment of the browser, plan B.25)
// and marks the fetch as credited.
func (s *Service) creditSpan(w *watcher, d time.Duration) {
	now := s.now()
	s.vmu.Lock()
	defer s.vmu.Unlock()
	w.last = now
	s.addCreditLocked(w, now.Add(-d), d)
}

// addCreditLocked adds gap from from to the quarters of the profile.
func (s *Service) addCreditLocked(w *watcher, since time.Time, gap time.Duration) {
	if gap <= 0 {
		return
	}
	from := since.UnixMilli()
	for left := gap.Milliseconds(); left > 0; {
		q := from / quarterMs
		part := min(left, (q+1)*quarterMs-from)
		s.credits[creditKey{w.profile.ID, q}] += part
		from += part
		left -= part
	}
}

// flush writes the credited watch time and ends the fetches of a profile that reached its daily
// limit.
func (s *Service) flush(ctx context.Context) {
	s.vmu.Lock()
	credits := s.credits
	s.credits = map[creditKey]int64{}
	s.vmu.Unlock()
	if len(credits) == 0 {
		return
	}
	q := liveq.New(s.db.Write)
	touched := map[int64]bool{}
	failed := map[creditKey]int64{}
	for k, ms := range credits {
		if err := q.AddLiveWatchTime(ctx, liveq.AddLiveWatchTimeParams{ProfileID: k.profileID, Quarter: k.quarter, PlayedMs: ms}); err != nil {
			s.log.WarnContext(ctx, "add live watch time", "profile_id", k.profileID, "err", err)
			failed[k] = ms
			continue
		}
		touched[k.profileID] = true
	}
	if len(failed) > 0 {
		// Retried at the next flush, while the quarter is recent.
		oldest := s.now().Add(-creditRetryKeep).UnixMilli() / quarterMs
		s.vmu.Lock()
		for k, ms := range failed {
			if k.quarter >= oldest {
				s.credits[k] += ms
			}
		}
		s.vmu.Unlock()
	}
	if s.o.watch == nil {
		return
	}
	s.vmu.Lock()
	var check []*watcher
	seen := map[int64]bool{}
	for w := range s.viewers {
		if touched[w.profile.ID] && !seen[w.profile.ID] && w.profile.Effective.WatchLimitMinutes > 0 {
			seen[w.profile.ID] = true
			check = append(check, w)
		}
	}
	s.vmu.Unlock()
	for _, w := range check {
		wt, err := s.o.watch.WatchTime(ctx, w.profile, s.now())
		if err != nil {
			s.log.WarnContext(ctx, "live watch limit", "profile_id", w.profile.ID, "err", err)
			continue
		}
		if wt != nil && wt.RemainingMinutes <= 0 {
			s.EndProfile(ctx, w.profile.ID)
			s.log.InfoContext(ctx, "watch-time limit reached, live TV ended", "profile_id", w.profile.ID,
				"limit_minutes", wt.LimitMinutes, "used_minutes", wt.UsedMinutes)
		}
	}
}

// prune deletes watch time older than watchTimeKeep and the channels missing in their source for
// 14 days, at most once per pruneEvery.
func (s *Service) prune(ctx context.Context) {
	now := s.now()
	s.vmu.Lock()
	due := s.pruned.IsZero() || now.Sub(s.pruned) >= pruneEvery
	if due {
		s.pruned = now
	}
	s.vmu.Unlock()
	if !due {
		return
	}
	if _, err := liveq.New(s.db.Write).DeleteOldLiveWatchTime(ctx, now.Add(-watchTimeKeep).UnixMilli()/quarterMs); err != nil {
		s.log.WarnContext(ctx, "delete old live watch time", "err", err)
	}
	s.pruneMissing(ctx)
}
