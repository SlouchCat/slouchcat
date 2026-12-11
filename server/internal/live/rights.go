package live

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The first checks of a fetch (concept 31 section 5.8, build plan D.5 step 2). Each failure is
// model.ErrNotFound, before every other code (K31-F-60, K31-S-04), and reads only the session and
// the catalog. «Nur im Heimnetz» belongs to package 8 and is left out (plan A.3 no. 5).

// mayWatch reports the right of the account and of the active profile (14: two levels; no age
// rule, a child profile with the right may watch).
func mayWatch(session model.Session) bool {
	return session.HasProfile() && session.Account.LiveTV && session.Profile.LiveTV
}

// crossSite reports a cookie request another site started: Sec-Fetch-Site is present and neither
// same-origin nor none. A bearer request (app, TV) carries no ambient credentials and is exempt.
func crossSite(r *http.Request, session model.Session) bool {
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

// ListChannels returns the enabled channels, ordered by number, then id; model.ErrNotFound without
// the right of the account and of the profile.
func (s *Service) ListChannels(ctx context.Context, session model.Session) ([]model.LiveChannel, error) {
	if !mayWatch(session) {
		return nil, model.ErrNotFound
	}
	list := s.cat.Load().list
	out := append(make([]model.LiveChannel, 0, len(list)), list...)
	s.withNowNext(out, s.now()) // from the table in memory (13.4)
	if err := s.withFavorites(ctx, session.Profile.ID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Enabled reports SessionInfo.liveTv: the right of the account and of the profile and at least
// one enabled channel. In memory only.
func (s *Service) Enabled(session model.Session) bool {
	return mayWatch(session) && len(s.cat.Load().list) > 0
}
