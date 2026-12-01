package dvr

import (
	"context"
	"time"
)

// The seams of the rules of stage 6 (concept 28, 11-dvr.md 2.1, 2.4, 3.5, 8.2; 07-datenmodell.md
// 3.9; plan of stage 6, P3 to P6). A rule is a row of live_recording_rules; its appointments are rows
// of live_recordings of kind rule with rule_id and rule_key. Who fills what is in doc.go.

// RuleKind is the kind of a rule (live_recording_rules.kind).
type RuleKind string

// The kinds of a rule. There is no search word, person, team or free text rule (AK-L-178).
const (
	// RuleSeries takes every programme with the same normalised title (full equality) on the channel
	// of the chosen programme or on all channels the profile sees (09 7.3), within its filters.
	RuleSeries RuleKind = "series"
	// RuleRecurring takes the chosen weekdays at a local start time with a duration (11 3.5).
	RuleRecurring RuleKind = "recurring"
)

// States of a rule (live_recording_rules.state).
const (
	RuleActive      = "active"
	RuleSuspended   = "suspended"    // «ruht»: the right «Aufnahmen» is gone (E-28-41 (a))
	RuleChannelGone = "channel_gone" // the channel of the rule was deleted or merged (07 10.4)
)

// The limits of the rules (11 2.1, 8.2; interpretation Z-16).
const (
	// MaxRuleScheduled is the most appointments in the state scheduled one rule holds; a rule at it
	// shows «weitere Termine folgen» (LiveRule.limitReached).
	MaxRuleScheduled = 50
	// RecurringHorizon is how far a recurring rule plans ahead; a series plans as far as the
	// programme data go.
	RecurringHorizon = 14 * 24 * time.Hour
	// MaxKeepLast is the highest N of «Behalte die letzten N» (07 3.9 keep_last).
	MaxKeepLast = 50
)

// Rule is a row of live_recording_rules as the service sees it (07 3.9). Times are UTC.
type Rule struct {
	ID        string
	Kind      RuleKind
	ProfileID int64
	AccountID int64
	// ChannelID is the channel of a recurring rule and of a series on one channel; 0 with
	// AllChannels.
	ChannelID   int64
	AllChannels bool
	Name        string // a series: the title of its programme, never a search criterion
	// TitleNorm is the normalised title a series selects by (series only).
	TitleNorm string
	// EPGSourceID is the source of the episode marks of the programme the series started from;
	// marks are compared only within one source (09 7.1). 0: none.
	EPGSourceID     int64
	OriginProgStart time.Time // the programme the series started from (11 14.1); zero: none
	MatchOnscreen   bool      // level C counts (09 7.1)
	MatchSubtitle   bool      // level D counts
	// Weekdays are bits, bit 0 = Monday (as live_reception_windows); 0: every day (a series without
	// the filter). A recurring rule always has some.
	Weekdays        uint8
	StartMinute     int // recurring: the local start, minutes after midnight
	DurationMinutes int // recurring
	// TZ is the zone of the server when the rule was created (11 3.5, interpretation Z-15); the
	// weekdays, the window and the key count in it.
	TZ string
	// HasWindow: a series starts only within WindowFrom to WindowTo (local minutes; from > to runs
	// over midnight: start >= from or start < to).
	HasWindow            bool
	WindowFrom, WindowTo int
	FirstRunOnly         bool // «nur Erstausstrahlungen»: leaves out programmes marked as reruns
	PreMinutes           int
	PostMinutes          int
	RetentionDays        int // 0: «bis ich lösche»; copied into each appointment when it is created
	KeepLast             int // 0: all
	State                string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// SeriesAiring is a programme of the guide a series may take, with its channel, its source and
// whether the source marks it as a rerun (epg_programmes.is_rerun, XMLTV previously-shown).
type SeriesAiring struct {
	ChannelID   int64
	EPGSourceID int64
	XMLTVID     string
	Programme
	// Rerun: the source marks it as a rerun. false is also «no statement»: Slouchcat never assumes
	// a rerun the source does not name (09 4).
	Rerun bool
}

// SeriesGuide is the part of the programme guide the series rules need (the guide of package
// live/epg through an adapter in main, as Programmes; dvr does not import epg).
type SeriesGuide interface {
	// Airings returns the programmes whose normalised title equals titleNorm in full (no part of a
	// word, no similar title, 09 7.3) and that start in [from, to) on one of the channels, ordered by
	// start and channel. A channel without programme data has none.
	Airings(ctx context.Context, titleNorm string, channelIDs []int64, from, to time.Time) ([]SeriesAiring, error)
	// MarksReruns returns the channels among channelIDs whose programme data hold at least one
	// programme marked as a rerun (interpretation Z-13: otherwise «nur Erstausstrahlungen» is locked).
	MarksReruns(ctx context.Context, channelIDs []int64) (map[int64]bool, error)
}

// SkipReason is why a rule plans no appointment for an airing (LiveRuleSkipped.reason, 09 7.2).
type SkipReason string

// The reasons of a skipped airing.
const (
	SkipAlreadyRecorded  SkipReason = "already_recorded"  // the episode is in the memory of the rule (11 2.4)
	SkipAlreadyScheduled SkipReason = "already_scheduled" // an earlier airing of the episode is planned
	SkipOtherChannel     SkipReason = "other_channel"     // the same programme at the same time on another channel (11 2.1)
	SkipRuleLimit        SkipReason = "rule_limit"        // MaxRuleScheduled reached
	SkipByProfile        SkipReason = "by_profile"        // the profile left the appointment out (cancelled, skipped)
	SkipNoEnd            SkipReason = "no_end"            // the programme data name no end of the airing (09 4)
)

// RuleAppointment is an appointment a rule plans: its key (RD-09), channel and core times. Airing
// is the programme of a series, nil for a recurring rule.
type RuleAppointment struct {
	Key                string
	ChannelID          int64
	CoreStart, CoreEnd time.Time
	Airing             *SeriesAiring
	// DSTGap: the local start fell into the gap of the spring change and moved to the first minute
	// after it (11 3.5; warning dst_gap).
	DSTGap bool
}

// RuleSkip is an airing a rule does not plan, and why.
type RuleSkip struct {
	Airing SeriesAiring
	Reason SkipReason
}

// RulePlan is what a rule plans at a moment: the appointments in the order of their start (at most
// MaxRuleScheduled) and the airings it skips. expand writes it; the preview of LD-02 and LD-03 shows
// it without writing.
type RulePlan struct {
	Upcoming     []RuleAppointment
	Skipped      []RuleSkip
	LimitReached bool
	// EpisodesDetectable: the programme of the series has level A or B (09 7.1); otherwise «Folgen
	// nicht erkennbar» and every airing that fits is taken (E-28-52 (a)).
	EpisodesDetectable bool
	// FirstRunDetectable: at least one channel of the rule marks reruns (Z-13).
	FirstRunDetectable bool
}
