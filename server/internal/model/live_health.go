package model

import "slices"

// Health of a channel from the states of its source entries (LiveChannelState for the viewers,
// AdminLiveChannelStatus for the administration).
const (
	LiveHealthOK           = "ok"
	LiveHealthDisturbed    = "disturbed"
	LiveHealthUnknown      = "unknown"
	LiveHealthNotPermitted = "not_permitted"
	// LiveHealthSourceOff (contract 1.54.0, seventh addendum to question 37, point 7): every present
	// entry of the channel belongs to a source that is turned off (LiveSourcesOff).
	LiveHealthSourceOff = "source_off"
)

// LiveStreamBlocked is the state of a source entry that points to a target in the home network that
// is not confirmed («Ziel im Heimnetz nicht freigegeben», 12 4.5): it is never connected.
const LiveStreamBlocked = "local_not_allowed"

// liveBarredStreams are the states of source entries whose content the server cannot use.
var liveBarredStreams = []string{"drm", "encrypted", "unsupported"}

// LiveStreamConnects reports whether the server connects to a source entry in this state.
func LiveStreamConnects(state string) bool {
	return state != LiveStreamBlocked && !slices.Contains(liveBarredStreams, state)
}

// LiveHealthOf is the one rule for the health of a channel (15 LA-05, LA-06; 14 3.2), for the
// viewers, the administration and the start of a stream (Entry.Skip). states are those of its
// entries that count, in rank order. An entry counts when it is present, its source is turned on
// and its access is there: one that went missing, one of a source that is off and one without its
// access say nothing about the channel, since the server never connects to them. The first entry the
// server connects to decides (LiveStreamConnects), so a channel with a blocked and a working entry is
// no outage. Without one the channel is not_permitted when every entry is blocked, a missing
// confirmation, and disturbed otherwise; without any entry that counts it is unknown. decides is the
// index of the entry that decides (-1 without entries), blocked the number of blocked entries.
// The queries of the viewers and of the counts of not_permitted apply the same rule
// (queries/live/viewer.sql, catalog.sql); TestChannelHealthEveryCombination compares all of them.
func LiveHealthOf(states []string) (health string, decides, blocked int) {
	if len(states) == 0 {
		return LiveHealthUnknown, -1, 0
	}
	for _, s := range states {
		if s == LiveStreamBlocked {
			blocked++
		}
	}
	decides = slices.IndexFunc(states, LiveStreamConnects)
	if decides < 0 {
		decides = max(slices.IndexFunc(states, func(s string) bool { return s != LiveStreamBlocked }), 0)
	}
	switch s := states[decides]; {
	case s == LiveStreamBlocked:
		return LiveHealthNotPermitted, decides, blocked
	case s == "ok":
		return LiveHealthOK, decides, blocked
	case s == "failing" || !LiveStreamConnects(s):
		return LiveHealthDisturbed, decides, blocked
	}
	return LiveHealthUnknown, decides, blocked
}

// LiveSourcesOff is the one rule of source_off (contract 1.54.0, seventh addendum to question 37,
// point 7, interpretation Z-7a of the build session): a channel is source_off when it has at least
// one present entry and every present entry belongs to a source that is turned off. present counts
// its present entries, on those of a source that is turned on. A mix (one source off and one
// without its access, or one off and one on) keeps the health of LiveHealthOf. The administration
// ranks it after inactive and before disturbed and not_permitted (catalog classify); a start ends
// as without an entry that counts. The queries of the viewers give both numbers
// (queries/live/viewer.sql); TestChannelHealthEveryCombination compares the places.
func LiveSourcesOff(present, on int) bool {
	return present > 0 && on == 0
}

// LiveInterfaceMissing is the one rule of «Schnittstelle fehlt» (S-13; contract 1.54.0, seventh
// addendum to question 37, point 8, interpretation Z-8a of the build session): the source has at
// least one confirmed fixed target with the protocol udp (UDP, RTP, multicast) and no listening
// interface, so it receives nothing over them. protocols are those of its confirmed targets.
func LiveInterfaceMissing(listen string, protocols []string) bool {
	return listen == "" && slices.Contains(protocols, LiveNetProtoUDP)
}

// InterfaceMissing applies LiveInterfaceMissing to the stored source (LiveSource.interfaceMissing).
func (s LiveSource) InterfaceMissing() bool {
	protocols := make([]string, len(s.LocalTargets))
	for i, t := range s.LocalTargets {
		protocols[i] = t.Protocol
	}
	return LiveInterfaceMissing(s.ListenInterface, protocols)
}

// NotPermittedAttention reports whether the source needs «Ziele im Heimnetz» (attention
// source_not_permitted, LiveSource.notPermittedAttention): it is turned on, and at least one and at
// least half of the visible channels it still delivers are not_permitted for the viewers. The one
// place of this decision. It is made from the database at every read, so it is there right after an
// import or a revocation and gone right after the confirmation.
func (s LiveSource) NotPermittedAttention() bool {
	return s.Enabled && s.NotPermitted > 0 && 2*s.NotPermitted >= s.Offered
}
