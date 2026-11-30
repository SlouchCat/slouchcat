package model

import "time"

// Live TV reception of concept 28 stage 3 (contract 1.50.0): reception strategies, named schedules,
// preloading along the zap list of a session, deferred permanent channels and fallback sources.
// The values here are the ones of the contract; the live services produce them.

// Reception strategies (LiveConfig.DefaultStrategy, LiveChannelUpdate.Strategy,
// AdminLiveChannel.Strategy). LiveStrategyDefault is only a channel value: the channel follows the
// default strategy («Standard»); it is never the default itself.
const (
	LiveStrategyDefault   = "default"
	LiveStrategyOnDemand  = "on_demand"
	LiveStrategyPermanent = "permanent"
	LiveStrategyAutomatic = "automatic"
	LiveStrategyScheduled = "scheduled"
)

// LiveStrategyCustom is a filter of the channel table (AdminLiveChannelQuery.Strategies): every
// channel whose strategy is not LiveStrategyDefault (LA-09 «Ausnahmen je Sender»).
const LiveStrategyCustom = "custom"

// Further reasons of a LiveConflictError (stage 3).
const (
	LiveConflictDefaultSchedule = "default_schedule" // deleteLiveSchedule of the default schedule
	LiveConflictNoOtherSource   = "no_other_source"  // switchLiveIngestSource without a further stream
)

// Causes of a deferred permanent or scheduled channel (LiveDeferral.Cause, 04 5.3, 8.2).
const (
	LiveDeferredCapacity       = "capacity"
	LiveDeferredSourceRejected = "source_rejected"
	LiveDeferredMemory         = "memory"
	LiveDeferredYielded        = "yielded"
)

// LiveSourceHintSingleConnection is LiveSource.Hint for a source with preload on that refused a
// further connection or cut the older one (15 V-7).
const LiveSourceHintSingleConnection = "single_connection"

// LiveNoticeSourceSwitched is the heartbeat notice after a switch to a fallback source (LS-07).
const LiveNoticeSourceSwitched = "source_switched"

// Kinds of a LiveZapList and directions of a tune (05 6).
const (
	LiveZapAll       = "all"
	LiveZapGroup     = "group"
	LiveZapFavorites = "favorites"

	LiveTuneNext     = "next"
	LiveTunePrevious = "previous"
	LiveTuneDirect   = "direct"
)

// Names of the partial times of createLiveSession and tuneLiveSession in the header Server-Timing
// (05 8.5, AK-L-086): fixed names, only numbers as values (rule 10).
const (
	LiveTimingAdmit   = "admit"
	LiveTimingReceive = "receive"
	LiveTimingParams  = "params"
	LiveTimingSegment = "segment"
	LiveTimingTotal   = "total"
)

// LiveTiming is one partial time of a tune.
type LiveTiming struct {
	Name     string // one of the LiveTiming* names
	Duration time.Duration
}

// LiveZapList is the channel list a client switches through: Kind LiveZapAll, LiveZapGroup (with
// GroupID) or LiveZapFavorites.
type LiveZapList struct {
	Kind    string
	GroupID int64
}

// LiveTuneRequest tunes another channel in a live session. Direction is LiveTuneNext,
// LiveTunePrevious or LiveTuneDirect (absent in the request = direct); ZapList nil = not named.
type LiveTuneRequest struct {
	ChannelID int64
	Direction string
	ZapList   *LiveZapList
}

// LiveScheduleWindow is a weekly window of a schedule in its zone: Weekdays 1 (Monday) to 7
// (Sunday); StartMinute 0 to 1439 and EndMinute 1 to 1440 as minute of the day, an end before the
// start ends on the next day.
type LiveScheduleWindow struct {
	Weekdays    []int
	StartMinute int
	EndMinute   int
}

// LiveSchedule is a named reception schedule (07 3.4) with the number of channels on it; IsDefault
// says it is the default schedule (LiveConfig.DefaultScheduleID).
type LiveSchedule struct {
	ID        int64
	Name      string
	TimeZone  string // IANA name
	Windows   []LiveScheduleWindow
	Channels  int
	IsDefault bool
}

// LiveScheduleWrite creates or changes a schedule; nil fields are unchanged (on create Name and
// Windows are required, TimeZone nil = the zone of the server). Windows replaces every window.
type LiveScheduleWrite struct {
	Name     *string
	TimeZone *string
	Windows  *[]LiveScheduleWindow
}

// LiveDeferral says why and since when a permanent or scheduled channel is «zurückgestellt»
// (cause one of the LiveDeferred* values); NextAttempt zero = none planned.
type LiveDeferral struct {
	Cause       string
	Since       time.Time
	Attempts    int
	NextAttempt time.Time
}

// LiveDeferredChannel is a channel «zurückgestellt» right now (getLiveDiagnostics).
type LiveDeferredChannel struct {
	ChannelID int64
	Name      string
	LiveDeferral
}

// LiveDeferredPermanent is the card of the overview: the deferred permanent and scheduled
// channels now, and whether those channels take more than half of the receivers (04 8.2).
type LiveDeferredPermanent struct {
	Count    int
	OverHalf bool
}
