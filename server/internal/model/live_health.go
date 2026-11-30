package model

import "slices"

// Health of a channel from the states of its source entries (LiveChannelState for the viewers,
// AdminLiveChannelStatus for the administration).
const (
	LiveHealthOK           = "ok"
	LiveHealthDisturbed    = "disturbed"
	LiveHealthUnknown      = "unknown"
	LiveHealthNotPermitted = "not_permitted"
)

// LiveStreamBlocked is the state of a source entry that points to a target in the home network that
// is not confirmed («Ziel im Heimnetz nicht freigegeben», 12 4.5): it is never connected.
const LiveStreamBlocked = "local_not_allowed"

var liveDisturbedStreams = []string{"failing", "drm", "encrypted", "unsupported"}

// LiveHealthOf is the one rule for the health of a channel (15 LA-05, LA-06; 14 3.2): states are
// those of its present source entries in rank order. The first entry that is not blocked decides,
// because the server never connects to a blocked one: a channel with a blocked and a working entry
// is no outage. Only when every entry is blocked is the channel not_permitted, a missing
// confirmation. decides is the index of the entry that decides (-1 without entries), blocked the
// number of blocked entries. The query of the viewers picks the same entry
// (queries/live/viewer.sql) and passes its state alone.
func LiveHealthOf(states []string) (health string, decides, blocked int) {
	if len(states) == 0 {
		return LiveHealthUnknown, -1, 0
	}
	for _, s := range states {
		if s == LiveStreamBlocked {
			blocked++
		}
	}
	decides = max(slices.IndexFunc(states, func(s string) bool { return s != LiveStreamBlocked }), 0)
	switch s := states[decides]; {
	case s == LiveStreamBlocked:
		return LiveHealthNotPermitted, decides, blocked
	case s == "ok":
		return LiveHealthOK, decides, blocked
	case slices.Contains(liveDisturbedStreams, s):
		return LiveHealthDisturbed, decides, blocked
	}
	return LiveHealthUnknown, decides, blocked
}
