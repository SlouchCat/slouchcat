package live

import (
	"errors"
	"slices"
	"sync"
	"time"
)

// The warm channels of section 7.2: a channel is warm while it is watched, kept warm by the
// administrator, lingering after its last viewer, or held as a neighbour of a watched channel of a
// multicast source; that is also the order in which they give way.
const (
	// lingerDefault is the linger after the last viewer (B.11; 0 to 300 s in the settings).
	lingerDefault = 60 * time.Second
	// maxWarmDefault is the number of warm channels without a viewer in total (N-10).
	maxWarmDefault = 8
	// keepWarmEvery: a kept-warm channel that is not running is tried again this often, quietly.
	keepWarmEvery = 60 * time.Second
)

// warm reports whether the channel has a running reception.
func (s *Service) warm(channelID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recs[channelID] != nil
}

// setWarm sets the linger and the number of warm channels without a viewer (the settings of the
// administration). A lower limit is applied at once.
func (s *Service) setWarm(linger time.Duration, maxWarm int) {
	s.mu.Lock()
	s.linger, s.maxWarm = linger, maxWarm
	s.mu.Unlock()
	s.balance()
	s.keepWarm()
}

// lingerLocked is the linger of a new reception of the channel: none for a login with a single
// slot (7.3).
func (s *Service) lingerLocked(c *channel) time.Duration {
	if cat := s.cat.Load(); singleSlot(cat.logins[cat.boundOf(c.login)]) {
		return 0
	}
	return s.linger
}

// singleSlot reports a login with a limit of one slot (7.3: nothing kept, no linger, no neighbours).
func singleSlot(sp *loginSpec) bool { return sp == nil || (sp.limited && sp.capacity <= 1) }

// idleCountLocked counts the receptions without a viewer.
func (s *Service) idleCountLocked() int {
	n := 0
	for _, rc := range s.recs {
		if _, _, ok := rc.yieldRank(); ok {
			n++
		}
	}
	return n
}

// victimLocked returns the reception without a viewer that gives way first (neighbours, then
// lingering, then kept warm, the oldest first, at the same time the lower channel id), of the
// logins under the bound of the login key or, with any, of every login.
func (s *Service) victimLocked(key loginKey, any bool) (int64, *reception) {
	cat := s.cat.Load()
	var id int64
	var best *reception
	bestRank, bestSince := 0, time.Time{}
	for chID, rc := range s.recs {
		if !any {
			if c := cat.byID[chID]; c == nil || cat.boundOf(c.login) != cat.boundOf(key) {
				continue
			}
		}
		rank, since, ok := rc.yieldRank()
		if !ok {
			continue
		}
		older := since.Before(bestSince) || (since.Equal(bestSince) && chID < id)
		if best == nil || rank < bestRank || (rank == bestRank && older) {
			id, best, bestRank, bestSince = chID, rc, rank, since
		}
	}
	return id, best
}

// canYieldLocked reports whether a reception of the login would give way to a viewer.
func (s *Service) canYieldLocked(key loginKey) bool {
	_, rc := s.victimLocked(key, false)
	return rc != nil
}

// balance ends receptions without a viewer while there are more than the limit (N-10), in the
// order in which they give way.
func (s *Service) balance() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.idleCountLocked() > s.maxWarm {
		id, rc := s.victimLocked("", true)
		if rc == nil {
			return
		}
		s.giveWayLocked(id, rc)
	}
}

// giveWayLocked ends a reception without a viewer that gives way (7.2), together with the
// conversion of its channel: a conversion that reads a reception without a viewer has no viewer
// either (a viewer of the form holds the original reception too), and it cannot run without its
// input.
func (s *Service) giveWayLocked(id int64, rc *reception) {
	s.stopConversionLocked(id)
	rc.stopFor(endGaveWay)
}

// keepWarm brings the kept-warm channels in line with the catalog (7.2 point 2): per login at most
// its slots minus one, none on a login with one slot (7.3), within the limit of warm channels. A channel that cannot start now (the slots, the hold after
// a start, a final problem) is tried again by the next run, every keepWarmEvery; one whose last
// reception ended disturbed is tried again quietly (5.7, reception.retryQuietly).
func (s *Service) keepWarm() {
	cat := s.cat.Load()
	allowed := map[int64]bool{}
	perLogin := map[loginKey]int{}
	for _, c := range cat.order {
		b := cat.boundOf(c.login)
		sp := cat.logins[b]
		if !c.keepWarm || c.unplayable != "" || singleSlot(sp) || perLogin[b] >= sp.capacity-1 {
			continue
		}
		perLogin[b]++
		allowed[c.id] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	for id, rc := range s.recs {
		rc.setKept(allowed[id])
	}
	now := s.now()
	for _, c := range cat.order {
		if !allowed[c.id] || s.recs[c.id] != nil {
			continue
		}
		if s.idleCountLocked() >= s.maxWarm {
			return
		}
		rt := s.receiverLocked(c)
		if rt.refusedLocked(now) {
			continue
		}
		src := s.sourceRTLocked(c.sourceID)
		prev, prevAt, srcPrev, srcPrevAt := rt.problem, rt.problemAt, src.problem, src.problemAt
		rc, err := s.startLocked(c, rt, forWarm)
		if err != nil {
			if !errors.Is(err, errSlotsBusy) && !errors.Is(err, errRestartHold) {
				s.log.Debug("live channel not kept warm", "channel_id", c.id, "err", rt.sc.text(err.Error()))
			}
			continue
		}
		if prev != problemNone {
			// The last reception ended disturbed and nobody watches: tried again quietly, once per
			// run (5.7). The channel and its source stay disturbed with the problem until data
			// arrives; a viewer who asks for it gets the whole ladder at once (attach).
			rt.problem, rt.problemAt, src.problem, src.problemAt = prev, prevAt, srcPrev, srcPrevAt
			rc.retryQuietly(prev, func() { s.retryRecovered(c.id, rt, c.sourceID) })
		}
		rc.setKept(true)
		rc.start()
	}
}

// retryRecovered clears the problem of a kept-warm channel whose quiet retry delivered data.
func (s *Service) retryRecovered(channelID int64, rt *chanRT, sourceID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chans[channelID] == rt {
		rt.problem = problemNone
	}
	s.sourceRTLocked(sourceID).problem = problemNone
}

// holdNeighbours keeps the channels next to ch warm while the viewer of ch watches it (7.2 point
// 4), in the order given (the one in the direction of browsing first). Only for multicast channels
// of a login with more than one slot, and only channels that are switched on, multicast groups of
// the same source and next to ch in the list (all its channels, or those of its group); others are
// ignored. A multicast channel is one whose address is a group: a source of the kind multicast has
// a single channel, so in practice they are the entries of a list, which form a multicast login of
// their own (multicastLogin); a group has no provider that counts connections (5.6). The
// returned func gives the holds back once; then the neighbours linger and end.
func (s *Service) holdNeighbours(ch *channel, ids ...int64) func() {
	cat := s.cat.Load()
	sp := cat.logins[cat.boundOf(ch.login)]
	if !isMulticastAddress(ch.address) || singleSlot(sp) {
		if len(ids) > 0 && isMulticastAddress(ch.address) {
			s.log.Debug("live neighbours not held", "channel_id", ch.id, "reason", "single_slot")
		}
		return func() {}
	}
	skip := func(id int64, reason string) {
		s.log.Debug("live neighbour not held", "channel_id", id, "reason", reason)
	}
	var held []*reception
	s.mu.Lock()
	now := s.now()
	for _, id := range ids {
		n := cat.byID[id]
		if s.stopped {
			continue
		}
		if n == nil || !cat.adjacent(ch, n) {
			skip(id, "not_adjacent")
			continue
		}
		if rc := s.recs[id]; rc != nil {
			if rc.hold() {
				held = append(held, rc)
			}
			continue
		}
		if s.idleCountLocked() >= s.maxWarm {
			skip(id, "max_warm")
			continue
		}
		rt := s.receiverLocked(n)
		if rt.refusedLocked(now) {
			skip(id, "refused")
			continue
		}
		rc, err := s.startLocked(n, rt, forWarm)
		if err != nil {
			reason := "not_started"
			switch {
			case errors.Is(err, errSlotsBusy):
				reason = "slots_busy"
			case errors.Is(err, errRestartHold):
				reason = "restart_hold"
			}
			skip(id, reason)
			continue
		}
		rc.hold()
		rc.start()
		held = append(held, rc)
	}
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			for _, rc := range held {
				rc.unhold()
			}
		})
	}
}

// adjacent reports whether b is a watchable channel of the source of a right before or after a
// in the list: of all channels of the source, or of those of the source in one of a's groups (a
// channel may be in several, package 10 D9).
func (c *catalog) adjacent(a, b *channel) bool {
	if a.id == b.id || !b.enabled || b.unplayable != "" || b.sourceID != a.sourceID || !isMulticastAddress(b.address) {
		return false
	}
	next := func(match func(*channel) bool) bool {
		var prev *channel
		for i, x := range c.order {
			if !match(x) {
				continue
			}
			if x.id == a.id {
				if prev != nil && prev.id == b.id {
					return true
				}
				for _, y := range c.order[i+1:] {
					if match(y) {
						return y.id == b.id
					}
				}
				return false
			}
			prev = x
		}
		return false
	}
	if next(func(x *channel) bool { return x.sourceID == a.sourceID }) {
		return true
	}
	for _, g := range a.groups {
		if next(func(x *channel) bool { return x.sourceID == a.sourceID && slices.Contains(x.groups, g) }) {
			return true
		}
	}
	return false
}
