//go:build livetest

package livetest

import (
	"net/http"
	"time"
)

// AccessMode is how an access group (a provider account) treats a connection over its limit
// (architecture 04 section 5.3, patterns A and B).
type AccessMode int

const (
	// Unlimited takes every connection.
	Unlimited AccessMode = iota
	// RejectNext is pattern A: a connection over the limit is refused with Code.
	RejectNext
	// DropOlder is pattern B: a connection over the limit is taken, the oldest open one is cut.
	DropOlder
)

// Access is the connection limit of an access group. Channels join a group with Channel.Access;
// Xtream streams use Xtream.Access. Only HTTP-TS streams take a place; HLS requests do not.
type Access struct {
	Mode AccessMode
	// Max is the number of places, default 1.
	Max int
	// Code is the answer of a refusal, default 403; -1 closes the connection before the first
	// byte.
	Code int
	// ReleaseDelay keeps a place taken that long after its connection closed (3 s at providers
	// that free a place late). Pattern A only.
	ReleaseDelay time.Duration
	// Foreign means someone outside holds every place: every connection is refused, also when
	// nothing of the client under test is open.
	Foreign bool
	// MaxConnections is what Xtream reports in user_info.max_connections (default Max).
	MaxConnections int
}

// AccessStats counts what an access group decided.
type AccessStats struct {
	Admitted int `json:"admitted"`
	Rejected int `json:"rejected"`
	Evicted  int `json:"evicted"`
	Open     int `json:"open"`
	MaxOpen  int `json:"maxOpen"`
}

type access struct {
	Access
	open      []*conn         // oldest first
	releasing []time.Duration // simulator times at which a closed connection's place frees
	stats     AccessStats
}

// SetAccess creates or changes an access group. Open connections stay.
func (s *Sim) SetAccess(name string, a Access) {
	if a.Max <= 0 {
		a.Max = 1
	}
	if a.Code == 0 {
		a.Code = http.StatusForbidden
	}
	if a.MaxConnections == 0 {
		a.MaxConnections = a.Max
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.access[name]; g != nil {
		g.Access = a
		return
	}
	s.access[name] = &access{Access: a}
}

// AccessStats returns the counters of an access group.
func (s *Sim) AccessStats(name string) AccessStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.access[name]; g != nil {
		return g.stats
	}
	return AccessStats{}
}

// admit takes a place in the access group for c. It answers a refusal itself and returns
// ok=false then; release frees the place when the stream ends.
func (s *Sim) admit(c *conn, group string) (release func(), ok bool) {
	s.mu.Lock()
	g := s.access[group]
	if g == nil {
		s.mu.Unlock()
		return func() {}, true
	}
	now := s.Now()
	kept := g.releasing[:0]
	for _, t := range g.releasing {
		if t > now {
			kept = append(kept, t)
		}
	}
	g.releasing = kept
	var evict []*conn
	refuse := g.Foreign
	if !refuse {
		switch g.Mode {
		case RejectNext:
			refuse = len(g.open)+len(g.releasing) >= g.Max
		case DropOlder:
			for len(g.open) >= g.Max {
				evict = append(evict, g.open[0])
				g.open = g.open[1:]
				g.stats.Evicted++
			}
		}
	}
	if refuse {
		g.stats.Rejected++
		code := g.Code
		s.mu.Unlock()
		if code < 0 {
			s.countReject(c)
			return nil, false
		}
		s.reject(c, code, "connection limit reached")
		return nil, false
	}
	for _, o := range evict {
		s.paths[o.path].Evicted++
		if o.ch != nil {
			o.ch.stats.Evicted++
		}
	}
	g.open = append(g.open, c)
	g.stats.Admitted++
	g.stats.Open = len(g.open)
	g.stats.MaxOpen = max(g.stats.MaxOpen, g.stats.Open)
	s.mu.Unlock()
	for _, o := range evict {
		_ = o.Close()
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for i, o := range g.open {
			if o == c {
				g.open = append(g.open[:i], g.open[i+1:]...)
				if g.Mode == RejectNext && g.ReleaseDelay > 0 {
					g.releasing = append(g.releasing, s.Now()+g.ReleaseDelay)
				}
				break
			}
		}
		g.stats.Open = len(g.open)
	}, true
}
