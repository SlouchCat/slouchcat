package model

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// The channel list of a source in the administration (concept 31 package 14, plan section 20.3.5,
// ADR 0061): every entry a list or an Xtream login delivers, the draft the browser sends as steps,
// the preview and «Übernehmen», taking channels out of the offer and the strip «Unterwegs». Package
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

// Kinds of a step of the draft (LiveListStep.Kind).
const (
	LiveStepGroupMode         = "groupMode"
	LiveStepGroupModeMatching = "groupModeMatching"
	LiveStepMark              = "mark"
	LiveStepDemark            = "demark"
	LiveStepMarkMatching      = "markMatching"
	LiveStepDemarkMatching    = "demarkMatching"
)

// Modes of a group of the source (LiveListStep.Mode, LiveListGroup.Mode): all = chosen, every entry
// marked except the exceptions, new entries follow on a sync; marked = not chosen, only the marked
// entries are in the offer; none = nothing in the offer.
const (
	LiveGroupModeAll    = "all"
	LiveGroupModeMarked = "marked"
	LiveGroupModeNone   = "none"
)

// Marks of an entry as the draft has it (LiveListEntry.Mark, filter Marks): in = marked (in the
// offer), excepted = not marked in a chosen group (an exception), out = not marked.
const (
	LiveMarkIn       = "in"
	LiveMarkExcepted = "excepted"
	LiveMarkOut      = "out"
)

// Values of LiveListGroupFilter.Show («Alle / Im Angebot / Mit Neuem»).
const (
	LiveShowAll     = "all"
	LiveShowOffered = "offered"
	LiveShowNew     = "new"
)

// Kinds of a target, the viewers' group new channels go to (LiveGroupTarget.Kind).
const (
	LiveTargetGroup = "group" // an existing group, GroupID
	LiveTargetNew   = "new"   // a group by Name: the group of that name without regard to case, else a new one
	LiveTargetNone  = "none"  // no group, only in «Alle»
)

// States of a programme source in «Unterwegs» (LiveUnderwayGuide.State).
const (
	LiveGuideWaiting = "waiting"
	LiveGuideLoading = "loading"
	LiveGuideDone    = "done"
	LiveGuideFailed  = "failed"
)

// LiveChannelFilter is the filter of the channel list (and, from package 14.4, of the page «Sender»):
// within a filter «or», between filters «and»; an empty filter takes everything. Q is the search:
// several words, all must match, «-word» excludes, without regard to case, in the name from the
// source, the own name, the title of the group of the source and the viewers' groups.
type LiveChannelFilter struct {
	Q              string
	SourceGroupIDs []int64
	Prefixes       []string // "" = without a prefix
	Qualities      []string // 4K, FHD, HD, SD, HEVC, "" = without
	Backup         []bool
	// Only the channel list.
	Marks      []string // LiveMark*
	New        []bool
	Changed    []bool // the draft changes the entry (its mark or the choice of its group)
	SourceLogo []bool // the source names a logo
	TvgID      []bool // the source names a programme id (tvg-id)
}

// LiveListGroupFilter filters the groups of a channel list: Q searches the title (words as in
// LiveChannelFilter.Q), Show is one of LiveShow* ("" = all), Prefixes as in LiveChannelFilter.
type LiveListGroupFilter struct {
	Q        string
	Show     string
	Prefixes []string
}

// LiveListStep is one step of the draft of a channel list; the server applies the steps in order to
// a copy of the stored state, never stores a draft. Unknown ids change nothing.
//   - groupMode: GroupID, Mode.
//   - groupModeMatching: Mode for every group matching Groups, except the groups ExceptIDs.
//   - mark, demark: EntryIDs (at most 5000); demarking in a chosen group makes an exception.
//   - markMatching, demarkMatching: every entry matching Filter (also those not loaded), except the
//     entries ExceptIDs.
//
// An entry missing in its source and not in the offer cannot be marked.
type LiveListStep struct {
	Kind      string
	GroupID   int64
	Mode      string
	Groups    LiveListGroupFilter
	EntryIDs  []int64
	Filter    LiveChannelFilter
	ExceptIDs []int64
}

// LiveGroupTarget is the viewers' group new channels go to: Kind is one of LiveTarget*; GroupID with
// group, Name with new (and the name of the group with group).
type LiveGroupTarget struct {
	Kind    string
	GroupID int64
	Name    string
}

// LiveListGroupQuery asks for a page of the groups of a channel list as the draft (Steps) has them.
// Limit is 1 to 100 (0: 100).
type LiveListGroupQuery struct {
	Steps         []LiveListStep
	Filter        LiveListGroupFilter
	Offset, Limit int
}

// LiveListGroupPage is a page of the groups: Total groups of the source, Matching the filter; on the
// page at offset 0 Prefixes counts the matching groups per prefix without the filter's own prefixes
// (nil on later pages).
type LiveListGroupPage struct {
	ListVersion int64
	Total       int
	Matching    int
	Prefixes    map[string]int
	Groups      []LiveListGroup
}

// LiveListGroup is a group of the source as the draft has it: its entries, how many are marked,
// the exceptions (unmarked entries of a chosen group), the new entries, the mode, whether the draft
// changes it, and the target its new channels get when nothing else is named (Suggestion: the stored
// target, else the group with the suggested name, else a new group of that name; none for entries
// without a group in the source).
type LiveListGroup struct {
	ID         int64
	Title      string
	Prefix     string
	Entries    int
	Marked     int
	Exceptions int
	New        int
	IsNew      bool
	Mode       string
	Changed    bool
	Suggestion LiveGroupTarget
}

// LiveListGroupRef names a group of a source.
type LiveListGroupRef struct {
	ID    int64
	Title string
}

// LiveListQuery asks for a page of the entries of a channel list as the draft has it, with the
// summary on the page at offset 0. NumberFrom is «Nummern ab» of the dialog (0: behind the last
// number).
type LiveListQuery struct {
	Steps         []LiveListStep
	Filter        LiveChannelFilter
	Offset, Limit int
	NumberFrom    int
}

// LiveListPage is a page of the entries: Total entries of the source, Matching the filter; on the
// page at offset 0 also Facets and Summary (nil on later pages).
type LiveListPage struct {
	ListVersion int64
	Total       int
	Matching    int
	Facets      *LiveListFacets
	Summary     *LiveListSummary
	Entries     []LiveListEntry
}

// LiveListFacets counts the matching entries per value of every filter, each without the filter's
// own choice (a count says what choosing that value would show), as runFilter in the mockup.
type LiveListFacets struct {
	SourceGroups map[int64]int
	Prefixes     map[string]int
	Qualities    map[string]int
	Marks        map[string]int
	Backup       map[bool]int
	New          map[bool]int
	Changed      map[bool]int
	SourceLogo   map[bool]int
	TvgID        map[bool]int
}

// LiveListEntry is an entry as the draft has it. ChannelID and Number belong to its channel when it
// is in the offer now (stored state), Marked and Mark to the draft.
type LiveListEntry struct {
	ID               int64
	Name             string
	OwnName          string
	SourceGroupID    int64
	SourceGroupTitle string
	ChannelID        int64
	Number           int
	Offered          bool
	Marked           bool
	Mark             string
	New              bool
	Missing          bool
	Changed          bool
	Prefix           string
	Quality          string
	Backup           bool
	SourceLogo       bool
	TvgID            bool
}

// LiveListSummary is what the bar of the draft and the dialog «Übernehmen» say: Added and Removed
// channels; the groups the draft chooses anew and no longer chooses (at most five each, with their
// counts); the chosen groups with new channels (at most five, with their count) and the singly marked
// new channels; the numbers from NumberFrom to NumberLast (NumbersExceedMax when the last would lie
// past 99999); for channels that leave the offer the facts of the take-out.
type LiveListSummary struct {
	Added               int
	Removed             int
	NewlyChosen         []LiveListGroupRef
	NewlyChosenCount    int
	NoLongerChosen      []LiveListGroupRef
	NoLongerChosenCount int
	Groups              []LiveListApplyGroup
	GroupsCount         int
	Singles             int
	NumberFrom          int
	NumberLast          int
	NumbersExceedMax    bool
	Removal             *LiveRemovalFacts
}

// LiveListApplyGroup is a chosen group with new channels in the dialog «Übernehmen»: its state and
// the target its channels get unless the dialog names another.
type LiveListApplyGroup struct {
	ID         int64
	Title      string
	Entries    int
	Marked     int
	Exceptions int
	Added      int
	Suggestion LiveGroupTarget
}

// LiveListApply stores a draft: the same steps, the target per chosen group with new channels by the
// id of the group of the source (a group left out gets its Suggestion), the target of the singly
// marked channels (zero: none), «Nummern ab» (0: behind the last number) and the version of the list
// the draft was made on.
type LiveListApply struct {
	Steps       []LiveListStep
	Targets     map[int64]LiveGroupTarget
	Single      LiveGroupTarget
	NumberFrom  int
	ListVersion int64
}

// LiveListApplied is the answer of «Übernehmen»: channels added and removed, the viewers' groups made
// and those that went because they became empty, and the new version of the list.
type LiveListApplied struct {
	Added         int
	Removed       int
	GroupsCreated []string
	GroupsDropped []string
	ListVersion   int64
}

// LiveSeenInput is «Nicht mehr zeigen»: exactly one of All, every entry of the source, and Refs, these
// entries (nil: not set). ListVersion is the version the page showed.
type LiveSeenInput struct {
	ListVersion int64
	All         bool
	Refs        []LiveEntryRef
}

// LiveTakeOut is the answer of taking channels out of the offer: Channels taken out (or, in a dry
// run, that would be), Skipped channels of a single address (they go only with their source), the
// viewers' groups that went because they became empty, and in a dry run the facts.
type LiveTakeOut struct {
	Channels      int
	Skipped       int
	GroupsDropped []string
	Facts         *LiveRemovalFacts
}

// LiveRemovalFacts are the facts of channels that leave the offer (20.3.5): who is watching them now
// (at most four rows, and the count); the numbers that become free (count, lowest, highest); places in
// own groups (at most three groups, and the count of groups); channels kept warm; favourites (marks
// and profiles); groups from a source that become empty and go (at most three names, and the count);
// chosen groups of a source in which they become exceptions (at most three, and the count); own names
// and mappings by hand that stay stored on the entry; and what stays in the offer of each source.
// RecordingRules and Recordings (concept 34) are the series rules and the planned and running
// recordings of all accounts on the channels.
type LiveRemovalFacts struct {
	Channels           int
	RecordingRules     int
	Recordings         int
	Watching           []LiveRemovalViewer
	WatchingCount      int
	Numbers            int
	NumberLow          int
	NumberHigh         int
	OwnGroups          []LiveGroupCount
	OwnGroupsCount     int
	KeepWarm           int
	Favorites          int
	FavoriteProfiles   int
	DroppedGroups      []string
	DroppedGroupsCount int
	Exceptions         []LiveListGroupRef
	ExceptionsCount    int
	KeptNames          int
	KeptMappings       int
	Remaining          []LiveRemovalRemaining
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
