package live

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// One request per player (section 6.4, K31-F-13, K31-F-22, K31-S-07).
const (
	// playerHeader names the player instance of a request; without it the session is one player.
	playerHeader = "X-Slouchcat-Player"
	// playerWindow and playerBurst: the 21st request of a player within 10 s answers 429.
	playerWindow = 10 * time.Second
	playerBurst  = 20
	// sessionBurst bounds the requests of one login session within playerWindow over all its
	// players, since the client chooses the player header (security review K31): a session runs
	// at most maxFetchesPerSession players, each with playerBurst, so no session that keeps to
	// those limits waits. A household's devices each have a session of their own and are not
	// counted together.
	sessionBurst = maxFetchesPerSession * playerBurst
)

var playerPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// playerKey is a player: a login session and the value of its header (empty: the session).
type playerKey struct {
	sessionID int64
	player    string
}

// playerOf returns the player of a request. A value that does not match the pattern counts as
// absent.
func playerOf(r *http.Request, session model.Session) playerKey {
	v := r.Header.Get(playerHeader)
	if !playerPattern.MatchString(v) {
		v = ""
	}
	return playerKey{sessionID: session.ID, player: v}
}

// playerReq is the running request of a player.
type playerReq struct {
	channelID int64
	cancel    context.CancelFunc
	done      chan struct{} // closed when the request returned
}

// players are the running requests and the recent request times of every player and session.
type players struct {
	mu       sync.Mutex
	cur      map[playerKey]*playerReq
	recent   map[playerKey][]time.Time
	sessions map[int64][]time.Time
}

// allow counts a request of the player: model.ErrLiveTooManyRequests for the 21st of the player
// or the sessionBurst+1st of its session within playerWindow; a refused request does not count.
// Players and sessions without a request in the window are forgotten.
func (p *players) allow(k playerKey, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.recent == nil {
		p.recent = map[playerKey][]time.Time{}
		p.sessions = map[int64][]time.Time{}
	}
	stale := func(times []time.Time) bool { return len(times) == 0 || now.Sub(times[len(times)-1]) >= playerWindow }
	for o, times := range p.recent {
		if o != k && stale(times) {
			delete(p.recent, o)
		}
	}
	for id, times := range p.sessions {
		if id != k.sessionID && stale(times) {
			delete(p.sessions, id)
		}
	}
	inWindow := func(times []time.Time) []time.Time {
		for len(times) > 0 && now.Sub(times[0]) >= playerWindow {
			times = times[1:]
		}
		return times
	}
	times, all := inWindow(p.recent[k]), inWindow(p.sessions[k.sessionID])
	if len(times) >= playerBurst || len(all) >= sessionBurst {
		p.recent[k], p.sessions[k.sessionID] = times, all
		return model.ErrLiveTooManyRequests
	}
	p.recent[k], p.sessions[k.sessionID] = append(times, now), append(all, now)
	return nil
}

// takePlayer makes the request the one of its player: the older request ends (the newest wins)
// and is waited for, as is the end of its reception when it was the last viewer of it, so its slot
// is free for this one (7.3). It returns the func that ends the turn of this request and the
// channel of the older request (0: none).
func (s *Service) takePlayer(ctx context.Context, k playerKey, channelID int64, cancel context.CancelFunc) (func(), int64, error) {
	me := &playerReq{channelID: channelID, cancel: cancel, done: make(chan struct{})}
	p := &s.players
	p.mu.Lock()
	if p.cur == nil {
		p.cur = map[playerKey]*playerReq{}
	}
	old := p.cur[k]
	p.cur[k] = me
	p.mu.Unlock()
	release := func() {
		p.mu.Lock()
		if p.cur[k] == me {
			delete(p.cur, k)
		}
		p.mu.Unlock()
		close(me.done)
	}
	if old == nil {
		return release, 0, nil
	}
	old.cancel()
	select {
	case <-old.done:
	case <-ctx.Done():
		release()
		return nil, 0, ctx.Err()
	}
	if err := s.waitEnding(ctx, old.channelID); err != nil {
		release()
		return nil, 0, err
	}
	return release, old.channelID, nil
}

// waitEnding waits until a reception of the channel that is ending has ended.
func (s *Service) waitEnding(ctx context.Context, channelID int64) error {
	s.mu.Lock()
	rc, gone := s.recs[channelID], s.gone[channelID]
	s.mu.Unlock()
	if rc == nil || !rc.isEnding() {
		return nil
	}
	select {
	case <-gone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// neighboursOf reads the neighbours a request names (prev, next), the one in the direction of
// browsing first: next, unless the player came from the next channel (it moved backwards).
// Absent or invalid values are left out. next is the one the request names next (0 when absent or
// invalid): the next channel in the group the device shows (contract getLiveChannelStream).
func neighboursOf(r *http.Request, cameFrom int64) (ids []int64, next int64) {
	q := r.URL.Query()
	for _, name := range []string{"next", "prev"} {
		if id, err := strconv.ParseInt(q.Get(name), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
			if name == "next" {
				next = id
			}
		}
	}
	if len(ids) == 2 && cameFrom == ids[0] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	return ids, next
}

// busyError is the refusal for want of a slot with the channels of the login that run without a
// new slot, for the viewer to watch instead (409 live_slots_busy).
func (s *Service) busyError(ch *channel) error {
	cat := s.cat.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	var refs []model.LiveChannelRef
	for _, c := range cat.order {
		if cat.boundOf(c.login) == cat.boundOf(ch.login) && s.recs[c.id] != nil && !s.recs[c.id].isEnding() {
			refs = append(refs, model.LiveChannelRef{ID: c.id, Name: c.name})
		}
	}
	return &model.LiveSlotsBusyError{Channels: refs}
}
