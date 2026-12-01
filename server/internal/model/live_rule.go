package model

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The rules of the recordings of live TV (concept 28 stage 6, contract 1.53.0, 08 2.5, 3.6, 11-dvr.md
// 2.1, 2.4, 3.5, 8.2): a series takes every programme with the title of a chosen programme, a
// recurring rule a channel on weekdays at a local time. Both plan appointments of kind
// LiveRecordingRule. A rule belongs to one profile; there is no search word, person, team or free
// text rule (AK-L-178, rule 11).

// Kinds of a rule (live_recording_rules.kind).
const (
	LiveRuleSeries    = "series"
	LiveRuleRecurring = "recurring"
)

// States of a rule (live_recording_rules.state).
const (
	LiveRuleActive      = "active"
	LiveRuleSuspended   = "suspended"    // «ruht»: the right «Aufnahmen» is gone (E-28-41 (a))
	LiveRuleChannelGone = "channel_gone" // the channel of the rule was deleted (07 10.4)
)

// Reasons of an airing a rule skips (LiveRuleSkipped.reason, 09 7.2).
const (
	LiveRuleSkipAlreadyRecorded  = "already_recorded"
	LiveRuleSkipAlreadyScheduled = "already_scheduled"
	LiveRuleSkipOtherChannel     = "other_channel"
	LiveRuleSkipRuleLimit        = "rule_limit"
	LiveRuleSkipByProfile        = "by_profile"
	LiveRuleSkipNoEnd            = "no_end" // the programme data name no end (09 4)
)

// What deleteLiveRecordingRule does with the recordings of the rule (?recordings=).
const (
	LiveRuleKeepRecordings   = "keep"
	LiveRuleDeleteRecordings = "delete"
)

// LiveConflictRuleExists is the reason of a LiveRuleConflictError when a change makes a rule equal
// to another own rule (interpretation Z-25); LiveConflictRecordingChanged («changed») is the reason
// when its updatedAt changed.
const LiveConflictRuleExists = "rule_exists"

// The limits of a rule (11 2.1, 8.2; 07 3.9).
const (
	MaxLiveRuleKeepLast  = 50
	MaxLiveRuleDuration  = 720 // minutes of a recurring rule
	MaxLiveRuleNameRunes = 200
)

// LiveRuleConflictError is ErrLiveConflict of a rule: changed (UpdatedAt is the rule's now) or
// rule_exists (RuleID is the equal rule).
type LiveRuleConflictError struct {
	Reason    string
	RuleID    string
	UpdatedAt time.Time
}

func (e *LiveRuleConflictError) Error() string { return "live: rule conflict: " + e.Reason }
func (e *LiveRuleConflictError) Unwrap() error { return ErrLiveConflict }

// LiveRuleActions is what the active profile may do with a rule; the server decides (rule 12). All
// false for the primary profile on the rule of another profile (read only, E-28-43 (B)).
type LiveRuleActions struct {
	Edit, Delete, ClearEpisodes bool
}

// LiveRuleCounts are the numbers of a rule: planned appointments, recordings and their bytes.
type LiveRuleCounts struct {
	Scheduled, Recordings int
	Bytes                 int64
}

// LiveRuleEpisode is an episode as the programme data name it; Reliable for the levels A and B (09
// 7.1).
type LiveRuleEpisode struct {
	Label    string
	Reliable bool
}

// LiveRuleSkipped is an airing a rule does not record and why (LiveRuleSkip*).
type LiveRuleSkipped struct {
	Programme   LiveProgrammeBrief
	ChannelID   int64 // 0 = absent
	ChannelName string
	Episode     *LiveRuleEpisode
	Reason      string
}

// LiveRule is a rule as the profile sees it (LS-11, LS-14). Times of day are "HH:MM" in the zone TZ
// of the rule, empty = absent; Weekdays are 1 = Monday to 7 = Sunday, none = every day (a series).
// ChannelID 0 is «all channels» or a deleted channel. Upcoming and Skipped are nil in a list and set
// (maybe empty) by getLiveRecordingRule.
type LiveRule struct {
	ID                 string
	Kind               string
	Name               string
	State              string
	UpdatedAt          time.Time
	Actions            LiveRuleActions
	ChannelID          int64
	ChannelName        string
	AllChannels        bool
	StartLocal         string
	DurationMinutes    int
	Weekdays           []int
	WindowFrom         string
	WindowTo           string
	FirstRunOnly       bool
	MatchOnscreen      bool
	MatchSubtitle      bool
	PreMinutes         int
	PostMinutes        int
	RetentionDays      int // 0 = «bis ich lösche»
	KeepLast           int // 0 = all
	TZ                 string
	EpisodesDetectable bool
	FirstRunDetectable bool
	LimitReached       bool
	Counts             LiveRuleCounts
	Next               *LiveRecordingBrief
	Upcoming           []LiveRecordingBrief
	Skipped            []LiveRuleSkipped
	// OwnedBy names the owning profile for the primary profile looking at a rule of a profile with
	// an age limit (LS-14); nil otherwise.
	OwnedBy *LiveRecordingOwner
}

// LiveRuleQuery holds the parameters of listLiveRecordingRules. Kind empty = both; ProfileID 0 =
// the own, another one only for the primary profile and a profile with an age limit (07 4.3).
type LiveRuleQuery struct {
	Kind      string
	ProfileID int64
	Offset    int
	Limit     int
}

// LiveRulePage is one page of rules.
type LiveRulePage struct {
	Items  []LiveRule
	Total  int
	Offset int
}

// LiveRuleCreate is the request of createLiveRecordingRule and previewLiveRecordingRule (08 3.6).
// PreMinutes and PostMinutes nil take the default of the administration for a series and 0 for a
// recurring rule (interpretation Z-9); RetentionDays nil = «bis ich lösche», KeepLast nil = all.
type LiveRuleCreate struct {
	Kind            string
	ProgrammeRef    string // series
	AllChannels     bool   // series
	MatchOnscreen   bool   // series
	MatchSubtitle   bool   // series
	ChannelID       int64  // recurring
	Weekdays        []int  // recurring (required), series (filter)
	WindowFrom      string // series filter, with WindowTo
	WindowTo        string
	FirstRunOnly    bool   // series filter
	StartLocal      string // recurring
	DurationMinutes int    // recurring
	Name            string // recurring
	PreMinutes      *int
	PostMinutes     *int
	RetentionDays   *int
	KeepLast        *int
}

// LiveRuleCreated is the answer of createLiveRecordingRule; Created is false when the same rule
// existed already (RD-10, 200 instead of 201).
type LiveRuleCreated struct {
	Rule    LiveRule
	Created bool
}

// LiveRuleUpdate changes a rule; nil fields are unchanged. Weekdays empty is every day (a series),
// WindowFrom and WindowTo both empty remove the window, RetentionDays 0 = «bis ich lösche», KeepLast
// 0 = all. Kind and ProgrammeRef cannot change: set, they are not allowed. UpdatedAt, when set, must
// be the rule's (LiveRuleConflictError changed otherwise).
type LiveRuleUpdate struct {
	Kind            string
	ProgrammeRef    string
	Name            *string
	AllChannels     *bool
	ChannelID       *int64
	Weekdays        *[]int
	StartLocal      *string
	DurationMinutes *int
	WindowFrom      *string
	WindowTo        *string
	FirstRunOnly    *bool
	MatchOnscreen   *bool
	MatchSubtitle   *bool
	PreMinutes      *int
	PostMinutes     *int
	RetentionDays   *int
	KeepLast        *int
	UpdatedAt       *time.Time
}

// LiveRulePreviewItem is an appointment a rule would plan; Start and End are the core.
type LiveRulePreviewItem struct {
	Start, End    time.Time
	ChannelID     int64
	ChannelName   string
	Title         string
	Subtitle      string
	Episode       *LiveRuleEpisode
	ExpectedBytes *int64 // nil = unknown bitrate
}

// LiveRuleChannel is a channel a rule found.
type LiveRuleChannel struct {
	ID   int64
	Name string
}

// LiveRulePreview is the answer of previewLiveRecordingRule. DropsOnKeepLast is set for the change
// of a rule with a smaller KeepLast (interpretation Z-26).
type LiveRulePreview struct {
	Upcoming           []LiveRulePreviewItem
	Skipped            []LiveRuleSkipped
	Channels           []LiveRuleChannel
	EpisodesDetectable bool
	FirstRunDetectable bool
	LimitReached       bool
	Warnings           []LiveWarning
	DropsOnKeepLast    *int
}

// liveClock is a local time of day of a rule, "HH:MM" (08 3.6).
var liveClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// strOf is the value of an optional string, empty when absent.
func strOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// validWeekdays reports whether every day is 1 to 7 and none is twice.
func validWeekdays(days []int) bool {
	for i, d := range days {
		if d < 1 || d > 7 || slices.Contains(days[:i], d) {
			return false
		}
	}
	return true
}

// validRuleName checks the name of a recurring rule as the service stores it, trimmed: not empty or
// only white space, no control character (a line break, a bell), at most MaxLiveRuleNameRunes runes
// (security review N-4).
func validRuleName(v *ValidationError, name string) *ValidationError {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return v.Add("name", "required")
	case strings.ContainsFunc(name, unicode.IsControl):
		return v.Add("name", "invalid_value")
	case len([]rune(name)) > MaxLiveRuleNameRunes:
		return v.Add("name", "too_long")
	}
	return v
}

// validRuleCommon checks the fields both kinds have.
func validRuleCommon(v *ValidationError, pre, post, retention *int) *ValidationError {
	if pre != nil && (*pre < 0 || *pre > 30) {
		v = v.Add("preMinutes", "out_of_range")
	}
	if post != nil && (*post < 0 || *post > 60) {
		v = v.Add("postMinutes", "out_of_range")
	}
	if d := retention; d != nil && *d != 0 && !slices.Contains(LiveRetentionChoices, *d) {
		v = v.Add("retentionDays", "invalid_value")
	}
	return v
}

// validWindow checks the window of a series: both ends or none, each "HH:MM", not equal (m-6).
func validWindow(v *ValidationError, from, to string) *ValidationError {
	switch {
	case from == "" && to == "":
		return v
	case from == "":
		return v.Add("windowFrom", "required")
	case to == "":
		return v.Add("windowTo", "required")
	case !liveClock.MatchString(from):
		return v.Add("windowFrom", "invalid_value")
	case !liveClock.MatchString(to):
		return v.Add("windowTo", "invalid_value")
	case from == to:
		return v.Add("windowTo", "invalid_value")
	}
	return v
}

// Validate checks the shape of a create or preview request (08 3.6): the fields of its kind and no
// field of the other kind, no name of a series (its name is the title of its programme, AK-L-178),
// the window and the ranges. The service calls it after the right and before it resolves channel or
// programme (08 3.1: the right comes first).
func (c LiveRuleCreate) Validate() error {
	var v *ValidationError
	notAllowed := func(set bool, field string) {
		if set {
			v = v.Add(field, "not_allowed")
		}
	}
	if !validWeekdays(c.Weekdays) {
		v = v.Add("weekdays", "invalid_value")
	}
	switch c.Kind {
	case LiveRuleSeries:
		if c.ProgrammeRef == "" {
			v = v.Add("programmeRef", "required")
		}
		notAllowed(c.ChannelID != 0, "channelId")
		notAllowed(c.StartLocal != "", "startLocal")
		notAllowed(c.DurationMinutes != 0, "durationMinutes")
		notAllowed(c.Name != "", "name")
		v = validWindow(v, c.WindowFrom, c.WindowTo)
	case LiveRuleRecurring:
		if c.ChannelID <= 0 {
			v = v.Add("channelId", "required")
		}
		if len(c.Weekdays) == 0 {
			v = v.Add("weekdays", "required")
		}
		switch {
		case c.StartLocal == "":
			v = v.Add("startLocal", "required")
		case !liveClock.MatchString(c.StartLocal):
			v = v.Add("startLocal", "invalid_value")
		}
		switch {
		case c.DurationMinutes == 0:
			v = v.Add("durationMinutes", "required")
		case c.DurationMinutes < 1 || c.DurationMinutes > MaxLiveRuleDuration:
			v = v.Add("durationMinutes", "out_of_range")
		}
		v = validRuleName(v, c.Name)
		notAllowed(c.ProgrammeRef != "", "programmeRef")
		notAllowed(c.AllChannels, "allChannels")
		notAllowed(c.MatchOnscreen, "matchOnscreen")
		notAllowed(c.MatchSubtitle, "matchSubtitle")
		notAllowed(c.WindowFrom != "", "windowFrom")
		notAllowed(c.WindowTo != "", "windowTo")
		notAllowed(c.FirstRunOnly, "firstRunOnly")
	default:
		v = v.Add("kind", "invalid_value")
	}
	v = validRuleCommon(v, c.PreMinutes, c.PostMinutes, c.RetentionDays)
	if n := c.KeepLast; n != nil && (*n < 1 || *n > MaxLiveRuleKeepLast) {
		v = v.Add("keepLast", "out_of_range")
	}
	if v != nil {
		return v
	}
	return nil
}

// Validate checks a change of a rule of the kind kind (the rule's): the fields of that kind, no
// change of kind or programme, no name of a series, the window and the ranges. The service calls it
// after the right and the ownership.
func (u LiveRuleUpdate) Validate(kind string) error {
	var v *ValidationError
	notAllowed := func(set bool, field string) {
		if set {
			v = v.Add(field, "not_allowed")
		}
	}
	notAllowed(u.Kind != "", "kind")
	notAllowed(u.ProgrammeRef != "", "programmeRef")
	if u.Weekdays != nil && !validWeekdays(*u.Weekdays) {
		v = v.Add("weekdays", "invalid_value")
	}
	switch kind {
	case LiveRuleSeries:
		notAllowed(u.Name != nil, "name")
		notAllowed(u.ChannelID != nil, "channelId")
		notAllowed(u.StartLocal != nil, "startLocal")
		notAllowed(u.DurationMinutes != nil, "durationMinutes")
		if u.WindowFrom != nil || u.WindowTo != nil {
			v = validWindow(v, strOf(u.WindowFrom), strOf(u.WindowTo))
		}
	case LiveRuleRecurring:
		if u.Name != nil {
			v = validRuleName(v, *u.Name)
		}
		if u.ChannelID != nil && *u.ChannelID <= 0 {
			v = v.Add("channelId", "invalid_value")
		}
		if u.Weekdays != nil && len(*u.Weekdays) == 0 {
			v = v.Add("weekdays", "required")
		}
		if u.StartLocal != nil && !liveClock.MatchString(*u.StartLocal) {
			v = v.Add("startLocal", "invalid_value")
		}
		if d := u.DurationMinutes; d != nil && (*d < 1 || *d > MaxLiveRuleDuration) {
			v = v.Add("durationMinutes", "out_of_range")
		}
		notAllowed(u.AllChannels != nil && *u.AllChannels, "allChannels")
		notAllowed(u.MatchOnscreen != nil && *u.MatchOnscreen, "matchOnscreen")
		notAllowed(u.MatchSubtitle != nil && *u.MatchSubtitle, "matchSubtitle")
		notAllowed(strOf(u.WindowFrom) != "", "windowFrom")
		notAllowed(strOf(u.WindowTo) != "", "windowTo")
		notAllowed(u.FirstRunOnly != nil && *u.FirstRunOnly, "firstRunOnly")
	default:
		v = v.Add("kind", "invalid_value")
	}
	v = validRuleCommon(v, u.PreMinutes, u.PostMinutes, u.RetentionDays)
	if n := u.KeepLast; n != nil && (*n < 0 || *n > MaxLiveRuleKeepLast) {
		v = v.Add("keepLast", "out_of_range")
	}
	if v != nil {
		return v
	}
	return nil
}

// Validate checks the parameters of listLiveRecordingRules that only the request decides.
func (q LiveRuleQuery) Validate() error {
	if q.Kind != "" && q.Kind != LiveRuleSeries && q.Kind != LiveRuleRecurring {
		return (&ValidationError{}).Add("kind", "invalid_value")
	}
	return nil
}
