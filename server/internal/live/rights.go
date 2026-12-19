package live

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The first checks of a fetch (concept 31 section 5.8, build plan D.5 step 2). Each failure is
// model.ErrNotFound, before every other code (K31-F-60, K31-S-04), and reads only the session, the
// catalog and the place of the request. «Nur im Heimnetz» is the last check (8.6, K31-S-10): every
// viewer operation hides such a channel from a device away from home, so nothing reveals it.

// mayWatch reports the right of the account and of the active profile (14: two levels; no age
// rule, a child profile with the right may watch).
func mayWatch(session model.Session) bool {
	return session.HasProfile() && session.Account.LiveTV && session.Profile.LiveTV
}

// crossSite reports a cookie request another site started; CrossSite.
func crossSite(r *http.Request, session model.Session) bool { return CrossSite(r, session) }

// CrossSite reports a cookie request another site started: Sec-Fetch-Site is present and neither
// same-origin nor none. A bearer request (app, TV) carries no ambient credentials and is exempt.
// Package recording checks the images and the playback of the recordings with it (K32-S-21).
func CrossSite(r *http.Request, session model.Session) bool {
	if session.IsBearer() {
		return false
	}
	switch v := r.Header.Get("Sec-Fetch-Site"); v {
	case "", "same-origin", "none":
		return false
	}
	return true
}

// admitChannel returns the channel a fetch may watch, or model.ErrNotFound.
func (s *Service) admitChannel(r *http.Request, session model.Session, channelID int64) (*channel, error) {
	if crossSite(r, session) || !mayWatch(session) {
		return nil, model.ErrNotFound
	}
	c := s.channelOf(channelID)
	if c == nil || !c.enabled {
		return nil, model.ErrNotFound
	}
	if c.onlyHome && !s.atHome(r) { // the last check of 5.8, still 404 (B.29)
		return nil, model.ErrNotFound
	}
	return c, nil
}

// seenFrom returns the watchable channels of the catalog a device at the place of r sees: away
// from home without the channels «Nur im Heimnetz». The place is decided once, by atHome.
func (s *Service) seenFrom(r *http.Request) []model.LiveChannel {
	return s.seenIn(s.cat.Load(), r)
}

// seenIn is seenFrom on one snapshot of the catalog.
func (s *Service) seenIn(cat *catalog, r *http.Request) []model.LiveChannel {
	home, decided := false, false
	out := make([]model.LiveChannel, 0, len(cat.list))
	for i, c := range cat.list {
		if cat.order[i].onlyHome {
			if !decided {
				home, decided = s.atHome(r), true
			}
			if !home {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// ListChannels returns the enabled channels the device at the place of r sees, ordered by number,
// then id, and the shown groups with at least one of them in the order of the administration (package
// 10 D7, package 12 D5), each with those channels in its own order (package 12 D8): no group name
// gives away a channel hidden away from home (D10). model.ErrNotFound without
// the right of the account and of the profile. A favourite of a channel hidden away from home is
// kept, only not listed.
func (s *Service) ListChannels(ctx context.Context, r *http.Request, session model.Session) (model.LiveChannelList, error) {
	if !mayWatch(session) {
		return model.LiveChannelList{}, model.ErrNotFound
	}
	cat := s.cat.Load()
	out := s.seenIn(cat, r)
	s.withNowNext(out, s.now()) // from the table in memory (13.4)
	if err := s.withFavorites(ctx, session.Profile.ID, out); err != nil {
		return model.LiveChannelList{}, err
	}
	seen := make(map[int64]bool, len(out))
	for _, c := range out {
		seen[c.ID] = true
	}
	// Each shown group with its channels of this answer in the order of the group (package 12, D8).
	groups := make([]model.LiveGroup, 0, len(cat.groups))
	for _, g := range cat.groups {
		var ids []int64
		for _, c := range cat.members[g.ID] {
			if seen[c.id] {
				ids = append(ids, c.id)
			}
		}
		if len(ids) > 0 {
			groups = append(groups, model.LiveGroup{ID: g.ID, Name: g.Name, ChannelIDs: ids})
		}
	}
	return model.LiveChannelList{Channels: out, Groups: groups}, nil
}

// Enabled reports SessionInfo.liveTv: the right of the account and of the profile and at least
// one enabled channel the device at the place of r sees (the rule of seenFrom: away from home not
// the channels «Nur im Heimnetz», the place decided once by atHome). In memory only.
func (s *Service) Enabled(r *http.Request, session model.Session) bool {
	if !mayWatch(session) {
		return false
	}
	cat := s.cat.Load()
	onlyHome := false
	for _, c := range cat.order {
		if !c.onlyHome {
			return true
		}
		onlyHome = true
	}
	return onlyHome && s.atHome(r)
}
