package model

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// The channel list of a source in the administration (concept 31 package 14, plan section 20.3.5,
// ADR 0061 and 0063): bounds of its search, taking channels out of the offer and the strip «Unterwegs». Package
// live implements them; package api maps them to the contract (package 14.4).

// Errors of the channel list (mapped in package api).
var (
	// ErrLiveNoSourceList: the source is a single address or a programme source, which have no
	// channel list (409 no_source_list).
	ErrLiveNoSourceList = errors.New("live source has no channel list")
	// ErrLiveListChanged: the channel list changed since the version the draft names, a sync in
	// between (409 live_list_changed); the browser fetches the preview again with the same steps.
	ErrLiveListChanged = errors.New("live channel list changed")
	// ErrLiveSelectionChanged: a bulk change by selection found another number of channels inside
	// the write than the dialog showed (409 live_selection_changed); nothing changed.
	ErrLiveSelectionChanged = errors.New("live channel selection changed")
)

// Bounds of a search text and of the value lists of a filter, for the channel list of a source and
// the search of channels alike (more is 422 invalid_value on the field). They are settings, not
// measured: a search box holds a few words, and a list of chosen values beyond a few hundred is a
// mistake or an attack, never a choice made by hand.
const (
	LiveSearchMaxLen    = 200 // characters
	LiveSearchMaxWords  = 10
	LiveFilterValuesMax = 500
)

// LiveSearchValid reports whether a search text keeps the bounds.
func LiveSearchValid(q string) bool {
	return utf8.RuneCountInString(q) <= LiveSearchMaxLen && len(strings.Fields(q)) <= LiveSearchMaxWords
}

// Field code of «Nummern ab» when the last number of the new channels would lie past 99999 (422 on
// numberFrom).
const LiveNumbersExceedMax = "numbers_exceed_max"

// States of a programme source in «Unterwegs» (LiveUnderwayGuide.State).
const (
	LiveGuideWaiting = "waiting"
	LiveGuideLoading = "loading"
	LiveGuideDone    = "done"
	LiveGuideFailed  = "failed"
)

// LiveSeenInput is «Nicht mehr zeigen»: exactly one of All, every entry of the source, and Refs, these
// entries (nil: not set). ListVersion is the version the page showed.
type LiveSeenInput struct {
	ListVersion int64
	All         bool
	Refs        []LiveEntryRef
}

// LiveTakeOut is the answer of taking channels out of the offer: Channels taken out (or, in a dry
// run, that would be), Skipped channels of a single address (they go only with their source), and in
// a dry run the facts.
type LiveTakeOut struct {
	Channels int
	Skipped  int
	Facts    *LiveRemovalFacts
}

// LiveRemovalFacts are the facts of channels that leave the offer (20.3.5): who is watching them now
// (at most four rows, and the count); the numbers that become free (count, lowest, highest); places in
// channel lists (at most three, and the count of lists); channels kept warm; favourites (marks
// and profiles); own names and mappings by hand that stay stored on the entry; and what stays in the offer of each source.
// RecordingRules and Recordings (concept 34) are the series rules and the planned and running
// recordings of all accounts on the channels.
type LiveRemovalFacts struct {
	Channels         int
	RecordingRules   int
	Recordings       int
	Watching         []LiveRemovalViewer
	WatchingCount    int
	Numbers          int
	NumberLow        int
	NumberHigh       int
	OwnGroups        []LiveGroupCount
	OwnGroupsCount   int
	KeepWarm         int
	Favorites        int
	FavoriteProfiles int
	KeptNames        int
	KeptMappings     int
	Remaining        []LiveRemovalRemaining
}

// LiveRemovalViewer is a profile watching a channel that leaves the offer.
type LiveRemovalViewer struct {
	ProfileName string
	ChannelName string
	Since       time.Time
}

// LiveGroupCount is a viewers' group with a count of channels.
type LiveGroupCount struct {
	ID       int64
	Name     string
	Channels int
}

// LiveRemovalRemaining is what of a source stays in the offer: its channels and at most three of the
// groups that hold them.
type LiveRemovalRemaining struct {
	SourceID   int64
	SourceName string
	Channels   int
	Groups     []LiveGroupCount
}

// LiveUnderway is the strip «Unterwegs» (20.3.5): Since is the time of the newest channels (zero
// without channels), Channels how many came then and their logos; the state of every programme
// source with its progress (0 to 1) while it downloads and its size is known; LogosOutstanding the
// logos still due for the whole offer.
type LiveUnderway struct {
	Since            time.Time
	Channels         int
	Logos            LiveLogoCounts
	Guides           []LiveUnderwayGuide
	LogosOutstanding int
}

// LiveLogoCounts counts logos: there, being fetched (or not yet), none in the source, failed.
type LiveLogoCounts struct {
	OK, Pending, None, Failed int
}

// LiveUnderwayGuide is the state of one programme source: one of LiveGuide*, Progress only while it
// downloads with a known size.
type LiveUnderwayGuide struct {
	SourceID int64
	Name     string
	State    string
	Progress *float64
}
