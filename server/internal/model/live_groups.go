package model

// Channel management of live TV (concept 28 stage 1b, contract 1.48.0): groups, bulk changes,
// duplicates with merge and split, the own logo of a channel and the held back list. The values
// the live services hand to package api; like live.go none carries an address of a source.

// MaxLiveLogoBytes caps an uploaded channel logo (uploadLiveChannelLogo, 1a limits of logo.go).
const MaxLiveLogoBytes = 10 << 20

// Reasons of a LiveConflictError of stage 1b (Problem.reason).
const (
	LiveConflictFromSource = "from_source" // deleteLiveGroup of a group a source still delivers
	LiveConflictNotHeld    = "not_held"    // applyHeldLiveSourceImport of a run that is not the newest held one
	LiveConflictLastStream = "last_stream" // splitLiveChannelStream of the only stream of a channel
)

// LiveGroup is a channel group from a list (SourceID set) or an own one.
type LiveGroup struct {
	ID         int64
	Name       string
	SourceID   int64  // 0 = own group
	SourceName string // of SourceID
	SourceKey  string // group-title or Xtream category in the list
	NameLocked bool   // an own name of a group from a source
	Visible    bool
	Position   int
	Channels   int
}

// LiveGroupWrite creates or changes a group; nil fields are unchanged. ChannelIDs is the whole set
// of the group's channels.
type LiveGroupWrite struct {
	Name       *string
	Visible    *bool
	ChannelIDs *[]int64
}

// LiveGroupFacet is a visible group of the viewers' filter with its count.
type LiveGroupFacet struct {
	ID    int64
	Name  string
	Count int
}

// Actions of bulkUpdateLiveChannels (LiveBulkRequest.Action).
const (
	LiveBulkEnable         = "enable"
	LiveBulkDisable        = "disable"
	LiveBulkAddGroup       = "add_group"
	LiveBulkRemoveGroup    = "remove_group"
	LiveBulkSetCountry     = "set_country"
	LiveBulkSetLanguage    = "set_language"
	LiveBulkAddCategory    = "add_category"
	LiveBulkRemoveCategory = "remove_category"
	LiveBulkAssignNumbers  = "assign_numbers"
	LiveBulkSetStrategy    = "set_strategy" // stage 3: Value a strategy, ScheduleID with scheduled
	// LiveBulkDelete deletes channels without a present source entry or missing ones, all or
	// nothing (contract 1.56.0, tenth addendum to question 37).
	LiveBulkDelete = "delete"
)

// LiveBulkRequest is one action on the channels IDs or on every channel of Filter (exactly one of
// the two; Filter nil = IDs).
type LiveBulkRequest struct {
	IDs     []int64
	Filter  *AdminLiveChannelQuery // offset and limit are unused
	Action  string
	GroupID int64  // add_group, remove_group
	Value   string // set_country, set_language, add_category, remove_category, set_strategy
	// ScheduleID is the schedule of set_strategy with LiveStrategyScheduled (stage 3).
	ScheduleID int64
	Sort       string // assign_numbers: number (default), name, status
	// NumberStart, NumberStep and NumberOverwrite configure assign_numbers (0 is invalid; the
	// handler maps an absent step to 1).
	NumberStart, NumberStep int
	NumberOverwrite         bool
}

// LiveBulkResult is the result of a bulk action: the number of changed channels and, for an
// assign_numbers or a delete that changed nothing (all or nothing), every channel that failed with
// a stable code.
type LiveBulkResult struct {
	Changed int
	Errors  []LiveBulkError
}

// LiveBulkError is a channel a bulk action left unchanged (number_taken with OtherChannelID).
type LiveBulkError struct {
	ChannelID      int64
	Code           string
	OtherChannelID int64
}

// LiveMergeRequest merges MergeIDs into KeepID. Take* name the channel whose value the one that
// stays takes over (0 = its own). StreamOrder nil = the streams of KeepID first, then the others in
// the order of MergeIDs.
type LiveMergeRequest struct {
	KeepID                         int64
	MergeIDs                       []int64
	TakeName, TakeLogo, TakeNumber int64
	TakeCountryLanguageCategories  int64
	TakeEPG                        int64 // stage 2 (contract 1.49.0): the channel whose EPG mapping the one that stays takes
	UnionGroups                    bool  // absent in the request = true
	StreamOrder                    []int64
}

// LiveMergePreview is what a merge would do.
type LiveMergePreview struct {
	KeepID            int64
	FavoritesMoved    int
	DuplicatesDropped int
	RunningViewers    int // viewers whose receivers end
	StreamIDs         []int64
	// ScheduledMoved are the appointments of recordings of the given up channels that move to the
	// channel that stays (stage 5, 08 3.8); doubles count in DuplicatesDropped.
	ScheduledMoved int
}

// LiveDuplicateQuery pages listLiveDuplicates.
type LiveDuplicateQuery struct {
	Offset, Limit int
}

// LiveDuplicate is a suggestion of channels that are probably the same.
type LiveDuplicate struct {
	Channels []LiveDuplicateChannel
	Reasons  []string // epg_id, name, stream
	EPGID    string   // the shared tvg-id for epg_id
	KeepID   int64
}

// LiveDuplicateChannel is a channel of a suggestion.
type LiveDuplicateChannel struct {
	ID         int64
	Number     int
	Name       string
	SourceName string
	LogoHash   string
	Enabled    bool
	Favorites  int
}

// LiveDuplicatePage is one page of suggestions.
type LiveDuplicatePage struct {
	Items         []LiveDuplicate
	Total, Offset int
}

// LiveHeldReason says why an import run was held back: missing (Before streams of the source,
// After of them still in the list) or renamed (Before matched channels, After renamed).
type LiveHeldReason struct {
	Kind          string
	Before, After int
}
