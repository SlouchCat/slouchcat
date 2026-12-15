package live

import "slices"

// Values of the setting for fast zapping (live.zapping, contract LiveZapping): which neighbours a
// viewer keeps warm (7.2 point 4; decision of 15 December 2026, one setting for every device).
const (
	zapOff       = "off"       // none
	zapNext      = "next"      // the next channel of the list only
	zapDirection = "direction" // the channel that follows in the direction the viewer last zapped
	zapBoth      = "both"      // the previous and the next channel (the default, as before)
)

// validZapping reports whether v is a value of the setting for fast zapping.
func validZapping(v string) bool {
	switch v {
	case zapOff, zapNext, zapDirection, zapBoth:
		return true
	}
	return false
}

// zapNeighbours selects the neighbours a viewer holds from the candidates ids (in the order they
// are held today), for the setting z: next is the candidate that is the next channel of the list
// (0 when there is none or it is unknown), cameFrom the channel the player watched before (0 when
// none). both keeps ids as they are; off holds none; next holds only next; direction holds the
// candidate on the other side of the one the player came from, and next when it came from no
// candidate. A side without a candidate (an end of the list) holds nothing; the list does not wrap.
func zapNeighbours(z string, ids []int64, next, cameFrom int64) []int64 {
	switch z {
	case zapOff:
		return nil
	case zapNext:
		return only(ids, next)
	case zapDirection:
		if cameFrom == 0 || !slices.Contains(ids, cameFrom) {
			return only(ids, next)
		}
		var out []int64
		for _, id := range ids {
			if id != cameFrom {
				out = append(out, id)
			}
		}
		return out
	}
	return ids
}

// only is [id] when id is one of ids, else nil.
func only(ids []int64, id int64) []int64 {
	if id != 0 && slices.Contains(ids, id) {
		return []int64{id}
	}
	return nil
}

// zapSelect applies the setting for fast zapping to the neighbours ids of the watched channel ch
// (zapNeighbours), read once per channel start: a change reaches a running viewer with its next
// channel. A neighbour of a multicast channel left out by the setting gets a Debug line with
// reason zapping_setting, except for off, where the operator chose none at all.
func (s *Service) zapSelect(ch *channel, ids []int64, next, cameFrom int64) []int64 {
	s.mu.Lock()
	z := s.zapping
	s.mu.Unlock()
	held := zapNeighbours(z, ids, next, cameFrom)
	if z != zapOff && isMulticastAddress(ch.address) {
		for _, id := range ids {
			if !slices.Contains(held, id) {
				s.log.Debug("live neighbour not held", "channel_id", id, "reason", "zapping_setting")
			}
		}
	}
	return held
}
