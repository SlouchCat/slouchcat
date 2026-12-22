package live

import (
	"net/http"
	"slices"
)

// What the recordings need of the channels (concept 32 sections 7.3, 7.5 and 9.5): the channel as
// a recording remembers it and as the planner checks it before a begin, the channels «Nur im
// Heimnetz» of today and the place of a request. Package recording reads them through a narrow
// interface of its own; live never imports recording.

// RecordingChannel is a channel of the catalog as the recordings see it.
type RecordingChannel struct {
	Name     string // what viewers see: the own name, else the name from the source
	Number   int    // 0 = none
	Enabled  bool   // on for the viewers (effectiveOn)
	OnlyHome bool   // its source is «Nur im Heimnetz» today (8.6)
}

// RecordingChannel returns the channel with the id from the catalog; false when there is none.
func (s *Service) RecordingChannel(id int64) (RecordingChannel, bool) {
	c := s.channelOf(id)
	if c == nil {
		return RecordingChannel{}, false
	}
	return RecordingChannel{Name: c.name, Number: c.number, Enabled: c.enabled, OnlyHome: c.onlyHome}, true
}

// ChannelsLoaded reports whether Start loaded the catalog. Before it RecordingChannel knows no
// channel, and a channel it does not know is not gone, only not loaded yet (concept 32 section 5.4).
func (s *Service) ChannelsLoaded() bool { return s.loaded.Load() }

// HomeOnlyChannels returns the ids of the channels whose source is «Nur im Heimnetz» today, in
// ascending order.
func (s *Service) HomeOnlyChannels() []int64 {
	ids := []int64{}
	for id, c := range s.cat.Load().byID {
		if c.onlyHome {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// AtHome reports whether the request comes from a device in the home network: the one decision
// of atHome, for the recordings of a channel «Nur im Heimnetz» (concept 32 section 9.5).
func (s *Service) AtHome(r *http.Request) bool { return s.atHome(r) }
