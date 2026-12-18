package live

import (
	"context"
	"slices"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// recheck checks every running fetch against its login session, the rights of the account and of
// the profile, and its channel (K31-S-04): one query for all, outside the data path, every
// recheckEvery. A fetch whose session ended or changed its profile, whose right was taken away or
// whose channel is gone or off ends, and so does one of a device that is away from home by the
// current home networks (its address at admission, deviceAt) while its channel is «Nur im
// Heimnetz» (8.6). Without fetches it reads nothing.
func (s *Service) recheck(ctx context.Context) {
	s.vmu.Lock()
	ids := make([]int64, 0, len(s.viewers))
	for w := range s.viewers {
		if !slices.Contains(ids, w.sessionID) {
			ids = append(ids, w.sessionID)
		}
	}
	s.vmu.Unlock()
	s.pmu.Lock()
	for _, p := range s.pauses { // a pause between two fetches (D5) is checked too (D7)
		if !slices.Contains(ids, p.who.sessionID) {
			ids = append(ids, p.who.sessionID)
		}
	}
	s.pmu.Unlock()
	if len(ids) == 0 {
		return
	}
	rows, err := liveq.New(s.db.Read).LiveViewerRights(ctx, liveq.LiveViewerRightsParams{SessionIds: ids, Now: s.now().UnixMilli()})
	if err != nil {
		s.log.WarnContext(ctx, "live recheck", "err", err)
		return
	}
	rights := make(map[int64]liveq.LiveViewerRightsRow, len(rows))
	for _, r := range rows {
		rights[r.SessionID] = r
	}
	cat := s.cat.Load()
	s.endWhere(func(w *watcher) bool {
		r, ok := rights[w.sessionID]
		c := cat.byID[w.channelID]
		return !ok || !r.ProfileID.Valid || r.ProfileID.Int64 != w.profile.ID ||
			r.AccountLiveTv != 1 || r.ProfileLiveTv != 1 || c == nil || !c.enabled || (c.onlyHome && !s.homeAddr(w.device))
	})
}
