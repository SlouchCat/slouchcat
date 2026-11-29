package live

import (
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// UDP and RTP sources of stage H (concept 28, 04 10.9, 12 4.10): what the stream management keeps
// of their receives, for the diagnosis and the hint «Vermutlich fehlt das Netz für Multicast»
// (interpretation A-5).

// noPacketsKeep is how long a channel keeps the hint multicast_no_packets without a new attempt.
const noPacketsKeep = 24 * time.Hour

// noPacketMark is a channel whose multicast group sent nothing within deadline 1 of an attempt:
// since the first such attempt, last the latest one (C10 of the review of stage H: the hint
// expires noPacketsKeep after the last attempt, not after the first).
type noPacketMark struct {
	sourceID            int64
	channel, sourceName string
	since, last         time.Time
}

// udpStatser is the UDP receiver (ingest.UDPReceiver) as the stream management reads it.
type udpStatser interface{ Stats() ingest.UDPStats }

// udpEntry reports whether e is received over UDP or RTP, and whether from a multicast group.
func udpEntry(e Entry) (udp, group bool) {
	u := e.Target.URL
	if u == nil || (u.Scheme != "udp" && u.Scheme != "rtp") {
		return false, false
	}
	ut, err := ingest.ParseUDPURL(u)
	return true, err == nil && ut.Group.IsValid()
}

// noteUDPLocked records the end of a UDP receive of st: its counters for the events of the
// diagnosis, and for a group that sent no datagram within deadline 1 the hint
// multicast_no_packets (attention list, LiveOverview.network.multicastSuspectMissing).
func (s *Service) noteUDPLocked(st *stream, e Entry, group bool, stats ingest.UDPStats, code ingest.Code, now time.Time) {
	st.udp = &stats
	if group && code == ingest.CodeTimeout && stats.Datagrams == 0 {
		m, ok := s.noPackets[st.channelID]
		if !ok || m.sourceID != e.SourceID {
			m = noPacketMark{sourceID: e.SourceID, channel: st.ch.Name, sourceName: e.SourceName, since: now}
		}
		m.last = now
		s.noPackets[st.channelID] = m
	}
}

// NoPackets returns the hints multicast_no_packets of the attention list (LA-01), oldest first;
// hints whose last attempt is older than noPacketsKeep go. A channel that is deleted or disabled
// loses its hint at once (ChannelChanged).
func (s *Service) NoPackets() []model.LiveAttention {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := make([]model.LiveAttention, 0, len(s.noPackets))
	for ch, m := range s.noPackets {
		if now.Sub(m.last) > noPacketsKeep {
			delete(s.noPackets, ch)
			continue
		}
		out = append(out, model.LiveAttention{Kind: AttentionNoPackets, ChannelID: ch, ChannelName: m.channel,
			SourceID: m.sourceID, SourceName: m.sourceName, Since: m.since})
	}
	slices.SortFunc(out, func(a, b model.LiveAttention) int { return a.Since.Compare(b.Since) })
	return out
}

// AttentionNoPackets is the kind of the hint: a multicast channel received no packet for 10 s,
// the network for multicast is probably missing (LiveOverview.network.multicastSuspectMissing).
const AttentionNoPackets = "multicast_no_packets"

// udpDetail adds the counters of the last UDP receive of st to the detail of an event: numbers
// only (lost and late RTP datagrams, dropped floods, foreign senders, invalid datagrams, the
// receive buffer the kernel granted). nil detail stays nil without UDP counters.
func (st *stream) udpDetail(detail map[string]any) map[string]any {
	if st.udp == nil {
		return detail
	}
	if detail == nil {
		detail = map[string]any{}
	}
	u := st.udp
	detail["udp"] = map[string]any{"datagrams": u.Datagrams, "lost": u.RTPLost, "late": u.RTPLate, "flood": u.Flood,
		"foreign": u.Foreign, "invalid": u.Invalid, "buffer": u.ReceiveBuffer}
	return detail
}

// udpCounters are the counters of a UDP or RTP receive as the administration shows them
// (LiveIngest.udp, LiveEvent.udp; contract 1.47.0).
func udpCounters(u ingest.UDPStats) *model.LiveUDPCounters {
	return &model.LiveUDPCounters{Datagrams: u.Datagrams, Lost: u.RTPLost, Late: u.RTPLate, Flood: u.Flood,
		Foreign: u.Foreign, Invalid: u.Invalid, ReceiveBuffer: u.ReceiveBuffer}
}

// udpIngest returns the counters of st for listLiveIngests: those of the receiver running now,
// else those of the last receive; nil without UDP. Called with s.mu held; the receiver's own lock
// is never held while it takes s.mu.
func (st *stream) udpIngest() *model.LiveUDPCounters {
	switch {
	case st.udpLive != nil:
		return udpCounters(st.udpLive.Stats())
	case st.udp != nil:
		return udpCounters(*st.udp)
	}
	return nil
}
