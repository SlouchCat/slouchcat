package model

import "time"

// EventLiveReminder: a reminder of a profile is due (concept 28 stage 2, 09 10.3, E-28-22 (a); per
// profile, prefixed with the profile name). Title and channel go out only with the profile's
// switch liveTitles and never for a profile with a PIN (03 DR-05, SM-56).
const EventLiveReminder = "live_reminder"

// LiveReminderNotice is what package live/reminder hands to the notifications (09 10.3, 10.5): the
// reminder, its profile and the programme as the reminder knows it. ProgrammeRef is the
// LiveProgrammeRef of the programme (a link of the message); Start is the programme's
// start as the guide shows it; PreviousStart the former one of a moved programme (zero
// otherwise); StartedMinutes how long the programme has been running when a reminder comes late
// (09 10.5, at most 10); Earlier marks a reminder whose programme is no longer unique in the
// guide («laut früherem Programm», 09 6.3).
type LiveReminderNotice struct {
	ReminderID     string
	AccountID      int64
	ProfileID      int64
	ChannelID      int64
	ChannelName    string
	ProgrammeRef   string
	Title          string
	Start          time.Time
	PreviousStart  time.Time
	LeadMinutes    int
	StartedMinutes int
	Earlier        bool
}
