package model

import "errors"

// Channel lists in guided steps (concept 34, ADR 0063): what is in a channel list is in television.
// A channel list is a channel group (LiveAdminGroup), an entry a row of the channel list of a source
// (concept 31 package 14). Package live implements the operations, package api maps them to the
// contract.

// ErrLiveSetupDone: the source has no draft, its channel lists were saved already (409
// live_setup_done); a draft exists only before the first saving.
var ErrLiveSetupDone = errors.New("live source is set up already")

// ErrLiveSetupChanged: the draft was stored anew since the revision of the request was read (409
// live_setup_changed); nothing is written.
var ErrLiveSetupChanged = errors.New("draft of the live source changed")

// LiveQualityInUseError: the quality updateLiveChannel should switch to is in television as Channel,
// a channel of its own (409 live_quality_in_use).
type LiveQualityInUseError struct {
	Channel LiveChannelRef
}

func (e *LiveQualityInUseError) Error() string { return "live quality is a channel of its own" }

// Bounds of the operations of the channel lists (contract 1.62.0).
const (
	LiveRefsMax        = 5000  // references in one field, and tiles of idsOnly
	LiveChangeRefsMax  = 25000 // references in all fields of LiveListChanges
	LiveChangeListsMax = 2000  // lists in one field of LiveListChanges
	LiveListKeyMax     = 64    // characters of a key
	LiveTilePageMax    = 200   // tiles of a page of searchLiveEntries
	LiveTilePageSize   = 100   // tiles of a page without a limit
	LiveListFirst      = 6     // first channels of a list, and examples of a suggestion
)

// Field codes of the operations of the channel lists (422).
const (
	LiveTooMany = "too_many" // more than a bound above
	// LiveNoGrants: setLiveGrantInterface on a source without a granted multicast group.
	LiveNoGrants = "no_grants"
)

// LiveEntryRef names a channel of a source, exactly one of both: an entry of the channel list of a list
// or a login (its id stays when it leaves television and comes back), or the channel of a single
// address. The JSON names are those of the stored draft and of the contract.
type LiveEntryRef struct {
	EntryID   int64 `json:"entryId,omitempty"`
	ChannelID int64 `json:"channelId,omitempty"`
}

// Valid reports whether the reference names exactly one of both.
func (r LiveEntryRef) Valid() bool {
	return r.EntryID >= 0 && r.ChannelID >= 0 && (r.EntryID == 0) != (r.ChannelID == 0)
}

// Themes of the suggestions for channel lists (contract LiveListTheme), in the order they are shown.
const (
	LiveThemeGerman     = "german"
	LiveThemeSport      = "sport"
	LiveThemeKids       = "kids"
	LiveThemeNews       = "news"
	LiveThemeDocs       = "docs"
	LiveThemeMusic      = "music"
	LiveThemeFilm       = "film"
	LiveThemeFrench     = "french"
	LiveThemeItalian    = "italian"
	LiveThemeEnglish    = "english"
	LiveThemeSpanish    = "spanish"
	LiveThemePortuguese = "portuguese"
	LiveThemeTurkish    = "turkish"
)

// LiveThemes are the themes in the order they are shown.
var LiveThemes = []string{LiveThemeGerman, LiveThemeSport, LiveThemeKids, LiveThemeNews, LiveThemeDocs, LiveThemeMusic,
	LiveThemeFilm, LiveThemeFrench, LiveThemeItalian, LiveThemeEnglish, LiveThemeSpanish, LiveThemePortuguese, LiveThemeTurkish}

// LiveGuideHintTV7 is programme data the server knows for a source of init7 (contract LiveGuideHint,
// «TV7 EPG»); its address stays in package live.
const LiveGuideHintTV7 = "tv7"

// LiveEntrySearch is the body of searchLiveEntries; every field that is set narrows the tiles. Refs nil
// does not narrow, an empty one matches nothing. Limit 0 is LiveTilePageSize.
type LiveEntrySearch struct {
	Q              string // every word matches, «-word» excludes
	SourceGroupIDs []int64
	Theme          string // LiveTheme*, "" = any
	OnlyNew        bool
	Refs           []LiveEntryRef
	IDsOnly        bool
	Offset, Limit  int
}

// LiveEntryPage is the answer of searchLiveEntries: Total tiles of the source, Matching the search;
// Groups only on the page at offset 0 (nil on later pages); with IDsOnly the references of every
// matching tile and no entries (Refs nil otherwise).
type LiveEntryPage struct {
	ListVersion     int64 // 0 for a single address
	Total, Matching int
	Entries         []LiveEntryTile
	Groups          []LiveEntryGroup
	Refs            []LiveEntryRef
}

// LiveEntryGroup is a group of the source with its matching tiles, without regard to SourceGroupIDs.
type LiveEntryGroup struct {
	ID    int64
	Title string
	Count int
}

// LiveEntryTile is one channel of a source in the choice of the administration: the entries that
// differ only in the quality. Ref names the quality in television, else the preselected one.
type LiveEntryTile struct {
	Ref              LiveEntryRef
	ChannelID        int64  // the channel in television, 0 for none
	Name             string // the own name, else the name in the source without its quality
	SourceGroupTitle string
	Quality          string
	Qualities        []LiveEntryQuality // empty for a single address
	GroupIDs         []int64
	Missing          bool
	New              bool
	HasLogo          bool // the source names a logo
}

// LiveEntryQuality is one quality of a channel; ChannelID is the channel in television that has it, 0
// for none.
type LiveEntryQuality struct {
	EntryID   int64
	Quality   string
	ChannelID int64
}

// LiveListSuggestion is a suggestion for a channel list: its tiles and at most LiveListFirst of them.
type LiveListSuggestion struct {
	Theme    string
	Count    int
	Examples []LiveEntryTile
}

// LiveLists is the answer of listLiveLists; WithoutList counts the enabled channels in no list.
type LiveLists struct {
	Lists       []LiveListOverview
	WithoutList int
}

// LiveListOverview is a channel list with at most LiveListFirst of its first channels.
type LiveListOverview struct {
	ID     int64
	Name   string
	Hidden bool
	Count  int
	First  []LiveListMember
}

// LiveListMember is a channel in a channel list; SourceName is the name of the source, HasLogo tells of
// a logo in the cache.
type LiveListMember struct {
	Ref        LiveEntryRef
	ChannelID  int64
	Name       string
	Number     int // 0 without one
	SourceID   int64
	SourceName string
	Quality    string
	EpgMode    string // LiveEpg*
	Enabled    bool
	Missing    bool
	HasLogo    bool
	Multicast  bool // the address is a multicast one
}

// LiveListChanges are changed channel lists, for the draft and for saving (concept 34, 5.2); what they
// do not name stays.
type LiveListChanges struct {
	Lists           []LiveListChange `json:"lists,omitempty"`
	DeletedGroupIDs []int64          `json:"deletedGroupIds,omitempty"`
	ListOrder       []LiveListKey    `json:"listOrder,omitempty"`
}

// LiveListKey names an existing channel list (GroupID) or a new one by the key the browser gave it,
// exactly one of both.
type LiveListKey struct {
	GroupID int64  `json:"groupId,omitempty"`
	Key     string `json:"key,omitempty"`
}

// Valid reports whether the key names exactly one of both.
func (k LiveListKey) Valid() bool { return k.GroupID >= 0 && (k.GroupID == 0) != (k.Key == "") }

// LiveListChange changes one channel list: Add puts channels in at the end, Remove takes them out, then
// Order arranges the members (nil: no order; members it does not name follow behind).
type LiveListChange struct {
	LiveListKey
	Name   *string        `json:"name,omitempty"`   // required for a new list
	Hidden *bool          `json:"hidden,omitempty"` // nil: unchanged, a new list is shown
	Add    []LiveEntryRef `json:"add,omitempty"`
	Remove []LiveEntryRef `json:"remove,omitempty"`
	Order  []LiveEntryRef `json:"order,omitempty"`
}

// LiveEntryMapping is programme data by hand for a channel; without EpgSourceID and EpgChannelID it is
// «Ohne Programm lassen».
type LiveEntryMapping struct {
	Ref          LiveEntryRef `json:"ref"`
	EpgSourceID  int64        `json:"epgSourceId,omitempty"`
	EpgChannelID string       `json:"epgChannelId,omitempty"`
	// Only for the draft: the name it was chosen by, and that the server's own hit is held, chosen by nobody.
	EpgName string `json:"epgName,omitempty"`
	Pinned  bool   `json:"pinned,omitempty"`
}

// Steps of a draft (LiveSetup.Step).
const (
	LiveSetupLists   = 2
	LiveSetupGuide   = 3
	LiveSetupNetwork = 4
)

// Kinds of LiveSetupGuideChoice.
const (
	LiveSetupGuideSource = "source"
	LiveSetupGuideNone   = "none"
)

// LiveSetup is the draft of a source that is not saved yet, stored as JSON in live_sources.setup; it
// never holds an address or credentials. Guide nil: not chosen yet. Revision (its own column) is the
// state that was read.
type LiveSetup struct {
	Revision int64                 `json:"-"`
	Step     int                   `json:"step"`
	Changes  LiveListChanges       `json:"changes"`
	Guide    *LiveSetupGuideChoice `json:"guide,omitempty"`
	Mappings []LiveEntryMapping    `json:"mappings,omitempty"`
}

// LiveSetupGuideChoice is the choice of programme data; SourceID with LiveSetupGuideSource.
type LiveSetupGuideChoice struct {
	Kind     string `json:"kind"`
	SourceID int64  `json:"sourceId,omitempty"`
}

// LiveListsSave is the body of saveLiveLists; SourceID (0: none) is the source whose draft it ends,
// SetupRevision the revision of that draft the request comes from (nil: not checked).
type LiveListsSave struct {
	SourceID      int64
	SetupRevision *int64
	Changes       LiveListChanges
	Mappings      []LiveEntryMapping
	DryRun        bool
}

// LiveListsSaved is the answer of saveLiveLists; Removal is nil when no channel leaves television.
// Created and NetworkOpen are empty in a dry run.
type LiveListsSaved struct {
	Created        []LiveListCreated
	Added, Removed int
	Removal        *LiveRemovalFacts
	NetworkOpen    []LiveOpenGrant
}

// LiveListCreated is a new channel list with the key the browser gave it.
type LiveListCreated struct {
	Key     string
	GroupID int64
}

// LiveOpenGrant is an open network proposal of a source: its kind and how many targets it has.
type LiveOpenGrant struct {
	SourceID int64
	Kind     string // LiveGrant*
	Count    int
}

// LiveEntryMatches is the answer of matchLiveEntries. Loading: a load of the programme data waits or
// runs. NeedsLoad: the server does not know what runs now, so hits by id may be missing.
type LiveEntryMatches struct {
	Matches            []LiveEntryMatch
	Loading, NeedsLoad bool
}

// LiveEntryMatch is the mapping of one reference: Mode is LiveEpgByID, LiveEpgByName, LiveEpgNone or
// LiveEpgManual; Hit is nil without a programme channel; Pin: Hit has to be saved by hand, since the load
// would not find it by itself.
type LiveEntryMatch struct {
	Ref        LiveEntryRef
	Mode       string
	Hit        *LiveEpgCandidate
	Pin        bool
	Candidates []LiveEpgCandidate
}
