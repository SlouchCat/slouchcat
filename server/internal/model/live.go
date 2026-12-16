package model

import (
	"errors"
	"io"
	"time"
)

// Live TV («Fernsehen»), package 1 of concept 31 (ADR 0059): channels a profile may watch and the
// sources of the kind «single address» of the administration. The contract schemas of the same
// names in api/openapi.yaml (contract 1.58.0) are the source; package live implements the service,
// package api maps these types to the contract. A zero time or an empty string is "absent".

// Errors of the live service (mapped in api/session.go).
var (
	// ErrLiveSlotsBusy: the channel is not received yet and no reception slot is free, of its source
	// or of the sandbox cap (409 live_slots_busy).
	ErrLiveSlotsBusy = errors.New("live reception slots busy")
	// ErrLiveNoSignal: the channel delivers no picture: no entry point within the cold start time,
	// the source is disturbed, refused the login, delivers no MPEG-TS or an encrypted programme
	// (503 live_no_signal).
	ErrLiveNoSignal = errors.New("live channel has no signal")
	// ErrLiveTooManyRequests: more than 20 requests of one player within 10 s (429
	// live_too_many_requests, section 6.4).
	ErrLiveTooManyRequests = errors.New("live too many requests")
	// ErrLiveNotPlayable: the device cannot decode the channel and the server cannot convert it
	// (415 live_not_playable, section 11.4).
	ErrLiveNotPlayable = errors.New("live channel not playable here")
	// ErrLiveConversionsBusy: the conversion «compatible» is needed and the limit of conversions is
	// reached (409 live_conversions_busy, K31-N-10).
	ErrLiveConversionsBusy = errors.New("live conversions busy")
)

// LiveSlotsBusyError is ErrLiveSlotsBusy with the channels that run without a new slot, for the
// viewer to watch instead (409 live_slots_busy with channels, section 5.6).
type LiveSlotsBusyError struct {
	Channels []LiveChannelRef
}

func (e *LiveSlotsBusyError) Error() string        { return ErrLiveSlotsBusy.Error() }
func (e *LiveSlotsBusyError) Is(target error) bool { return target == ErrLiveSlotsBusy }

// LiveChannelRef is a channel by id and name.
type LiveChannelRef struct {
	ID   int64
	Name string
}

// LiveProbeError is an input that cannot become a source (422 with Code as the problem code,
// section 9.1): one of LiveProbe* codes; never a text of the other side.
type LiveProbeError struct {
	Code string
}

func (e *LiveProbeError) Error() string { return "live probe: " + e.Code }

// Codes of LiveProbeError.
const (
	LiveProbeRTSPNotSupported = "rtsp_not_supported"
	LiveProbeNotTVData        = "not_tv_data"
	LiveProbeHTMLPage         = "html_page"
	LiveProbeEncryptedHLS     = "encrypted_hls"
	LiveProbeSeparateAudio    = "separate_audio"
	LiveProbeLocalNotAllowed  = "local_not_allowed"
	LiveProbeUnreachable      = "unreachable"
	LiveProbeTimeout          = "timeout"
	LiveProbeLoginFailed      = "login_failed"
	LiveProbeAccountExpired   = "account_expired"
	LiveProbeNotSyncable      = "not_syncable" // 409: a source without a sync
)

// LiveFieldError is a refusal of a channel or source change with its own problem code (422 Code,
// with Field as the field error): number_taken, keep_warm_exceeds_slots.
type LiveFieldError struct {
	Field, Code string
}

func (e *LiveFieldError) Error() string { return "live: " + e.Field + ": " + e.Code }

// Codes of LiveFieldError.
const (
	LiveNumberTaken          = "number_taken"
	LiveKeepWarmExceedsSlots = "keep_warm_exceeds_slots"
	LiveGroupTaken           = "taken"           // another group has the name (field name)
	LiveTooManyGroups        = "too_many_groups" // there are 2000 groups already (field name)
)

// Kinds of source (contract LiveSourceKind). LiveSourceStream is the one kind of package 1: a
// single address of an MPEG-TS stream over HTTP or HTTPS (since contract 1.59.0 also HLS).
const (
	LiveSourceStream    = "stream"
	LiveSourceMulticast = "multicast"
	LiveSourceList      = "list"
	LiveSourceXtream    = "xtream"
	LiveSourceGuide     = "guide"
)

// Reasons a channel cannot play here (contract LiveUnplayable).
const (
	LiveUnplayableEncrypted     = "encrypted"
	LiveUnplayableDRM           = "drm"
	LiveUnplayableNotMPEGTS     = "not_mpegts"
	LiveUnplayableSeparateAudio = "separate_audio"
	LiveUnplayableEncryptedHLS  = "encrypted_hls"
)

// Runtime states of a source (contract LiveSourceState).
const (
	LiveStateIdle       = "idle"
	LiveStateReceiving  = "receiving"
	LiveStateRecovering = "recovering"
	LiveStateDisturbed  = "disturbed"
)

// Failure classes of a disturbed source (contract LiveSourceProblem); never a text of the other side.
const (
	LiveProblemUnreachable         = "unreachable"
	LiveProblemLocalAddressRefused = "local_address_refused"
	LiveProblemNotMPEGTS           = "not_mpegts"
	LiveProblemAuthRejected        = "auth_rejected"
	LiveProblemHTTPStatus          = "http_status"
	LiveProblemNoData              = "no_data"
	LiveProblemEncrypted           = "encrypted"
	// Since contract 1.59.0 (packages 2 to 5).
	LiveProblemGrantMissing     = "grant_missing"
	LiveProblemAddressChanged   = "address_changed"
	LiveProblemCompanionMissing = "companion_missing"
	LiveProblemNoMulticastData  = "no_multicast_data"
	LiveProblemMulticastStopped = "multicast_stopped"
	LiveProblemSomeGroupsSilent = "some_groups_silent"
	LiveProblemSyncRefused      = "sync_refused"
	LiveProblemUnsupported      = "unsupported"
	LiveProblemLoginFailed      = "login_failed"
	LiveProblemAccountExpired   = "account_expired"
	LiveProblemConversionFailed = "conversion_failed"
)

// Field codes of an address the administration may not store (422 on field address).
const (
	LiveAddressInvalid            = "invalid_address"
	LiveAddressSchemeNotSupported = "scheme_not_supported"
	LiveAddressLocal              = "local_not_allowed"
)

// LiveChannel is a TV channel as a viewer sees it (contract LiveChannel). Since contract 1.59.0
// with number, groups, scarce and unplayable (package 3, groups package 10), logo version, now and
// next (package 6) and the favourite of the profile (package 8).
type LiveChannel struct {
	ID          int64
	Name        string
	Number      int
	GroupIDs    []int64 // the groups of the channel, in the order of the administration; empty without one
	Scarce      bool    // the login of the source has at most two reception slots (6.4)
	Unplayable  string  // LiveUnplayable*, "" when it plays
	LogoVersion string  // "" without a logo in the cache
	Now, Next   *LiveProgrammeBrief
	Favorite    bool
}

// LiveChannelList is the answer of listLiveChannels: the channels by number and, in the order of
// the administration, the groups with at least one of them (contract LiveChannelList, package 10).
type LiveChannelList struct {
	Channels []LiveChannel
	Groups   []LiveGroup
}

// LiveGroup is a channel group as a viewer sees it (contract LiveGroup, package 10): ChannelIDs are
// its channels of the answer in the order of the administrator (package 12, D8).
type LiveGroup struct {
	ID         int64
	Name       string
	ChannelIDs []int64
}

// LiveAdminGroup is a channel group as the administration sees it (contract LiveAdminGroup): its
// channels count the disabled and the missing ones too.
type LiveAdminGroup struct {
	ID           int64
	Name         string
	ChannelCount int
	Hidden       bool // hidden from the viewers (package 12, D3)
}

// LiveGroupPlace is the body of placeLiveGroupChannels (package 12, D8): the channels in their new
// order go in front of Before (0 = at the end); From != 0 takes them out of that group.
type LiveGroupPlace struct {
	ChannelIDs   []int64
	Before, From int64
}

// LiveProgrammeBrief is a programme now or next (contract LiveProgrammeBrief).
type LiveProgrammeBrief struct {
	Title      string
	Start, End time.Time
}

// LiveSource is a source as the administration sees it (contract LiveSource). The address never
// leaves package live; Origin is scheme://host[:port] without user, password, path and query.
type LiveSource struct {
	ID        int64
	Kind      string // LiveSource*
	Name      string
	Origin    string
	ChannelID int64  // the one channel of a single address or multicast stream, 0 for the other kinds
	State     string // LiveState*
	Problem   string // LiveProblem*, only with LiveStateDisturbed
	CreatedAt time.Time
	// Since contract 1.59.0.
	Slots           int
	SlotsInUse      int
	LockSeconds     int
	SharesSlotsWith int64 // 0 = own slots
	ChannelCount    int
	DisabledGroups  []string
	LastSync        *LiveSyncState
	Xtream          *LiveXtreamState
	GuideTimezone   string // "" = UTC
	OnlyAtHome      bool
	UserAgent       string
}

// LiveSyncState is the last sync of a list or a login, or the last fetch of programme data.
type LiveSyncState struct {
	At     time.Time
	Result string // LiveSync*
	// Problem is the class of a failed load of programme data (LiveGuideProblem*); "" otherwise.
	Problem string
}

// Classes of a failed load of programme data (contract LiveGuideProblem) beyond the probe codes
// (LiveProbeUnreachable, LiveProbeTimeout, LiveProbeLocalNotAllowed, LiveProbeLoginFailed,
// LiveProbeNotTVData), which keep their names.
const (
	LiveGuideProblemHTTPStatus = "http_status"
	LiveGuideProblemTooLarge   = "too_large"
	LiveGuideProblemTruncated  = "truncated"
)

// LiveStatusGuideFailed is the overview problem of a programme source whose last load failed
// (contract LiveStatusProblem.kind); its detail is the class.
const LiveStatusGuideFailed = "guide_failed"

// Results of a sync (contract LiveSyncState.result).
const (
	LiveSyncOK        = "ok"
	LiveSyncUnchanged = "unchanged"
	LiveSyncRefused   = "refused"
	LiveSyncFailed    = "failed"
)

// LiveXtreamState is the state of an Xtream login; the password never appears.
type LiveXtreamState struct {
	Status            string // LiveXtream*
	Username          string
	ExpiresAt         time.Time // zero = no end named
	MaxConnections    *int
	ActiveConnections *int
	HTTPOnly          bool
	Server            string // scheme, host, port and path of the stored server; no user info, no query
}

// States of an Xtream login (contract LiveXtreamState.status).
const (
	LiveXtreamActive      = "active"
	LiveXtreamLoginFailed = "login_failed"
	LiveXtreamExpired     = "expired"
	LiveXtreamUnknown     = "unknown"
)

// LiveSourceInput is the body of createLiveSource (Name set) and of updateLiveSource (nil keeps the
// stored value). Address and Xtream.Password are secrets: never logged, never returned.
type LiveSourceInput struct {
	Name    *string
	Address *string
	// Since contract 1.59.0. In an update 0 or "" goes back to the default (contract
	// LiveSourceUpdate).
	AsXtream        bool
	Xtream          *LiveXtreamInput
	Slots           *int
	LockSeconds     *int
	SharesSlotsWith *int64
	DisabledGroups  *[]string
	GuideTimezone   *string
	OnlyAtHome      *bool
	UserAgent       *string
	// Choose creates a list or a login with «Auswählen …»: no group chosen, nothing in the offer.
	// false is «Alles übernehmen»: every group chosen (but DisabledGroups) and every entry in the
	// offer (package 14.2, plan 20.3.4; the contract carries it from package 14.4).
	Choose bool
}

// LiveXtreamInput is the three fields of an Xtream login; Password nil keeps the stored one.
type LiveXtreamInput struct {
	Server, Username string
	Password         *string
}

// LiveSourceFile is the body of createLiveSourceFile and updateLiveSourceFile: the list as a
// stream, read at most to the limit of section 9.2. Force takes it although the protection rule
// refuses it (update only).
type LiveSourceFile struct {
	Name  *string
	File  io.Reader
	Force bool
	// Choose as in LiveSourceInput (create only).
	Choose bool
}

// MaxLiveListBytes caps an M3U list after unpacking (section 9.2, K31-S-05).
const MaxLiveListBytes = 50 << 20

// LiveProbe is what an input is (contract LiveProbe); Kind is one of LiveProbe*.
type LiveProbe struct {
	Kind           string
	Channels       *int
	Groups         []string
	GrantsNeeded   *LiveProbeGrants
	XtreamServer   string // with XtreamUsername: an Xtream login found, never its password
	XtreamUsername string
}

// Kinds of an input (contract LiveProbe.kind).
const (
	LiveProbeStream    = "stream"
	LiveProbeHLS       = "hls"
	LiveProbeMulticast = "multicast"
	LiveProbeList      = "list"
	LiveProbeXtream    = "xtream"
	LiveProbeGuide     = "guide"
)

// LiveProbeGrants counts the targets of an input that need a network grant.
type LiveProbeGrants struct {
	Multicast, Local int
}

// LiveSyncResult is the result of a sync (contract LiveSyncResult); Refused is one of
// LiveRefused*, "" when it was taken.
//
// Since package 14.2 (plan 20.3.4) Added, Changed and Missing count the entries of the channel list of
// the source; Offered, not in the contract, counts the channels the sync brought into the offer (the
// caller then queues the programme loads).
type LiveSyncResult struct {
	Added, Changed, Missing int
	Refused                 string
	Offered                 int
}

// LiveSyncReport is the result of the last sync of a list or a login that read the list (plan
// 20.3.4), stored as JSON on the source until the next one replaces it or the administrator closes
// it. A part with nothing in it is absent; none at all is «nichts Neues». The browser builds the
// sentence from these numbers.
type LiveSyncReport struct {
	At        time.Time `json:"at"`
	Scheduled bool      `json:"scheduled"`
	// NewChosen: new entries of chosen groups, in the offer and switched on.
	NewChosen *LiveSyncPart `json:"newChosen,omitempty"`
	// NewMarked: new entries of groups that are not chosen but have entries in the offer
	// («teils markiert»), only in the channel list.
	NewMarked *LiveSyncPart `json:"newMarked,omitempty"`
	// NewOther: new entries of the other groups that existed before, only in the channel list.
	NewOther *LiveSyncPart `json:"newOther,omitempty"`
	// NewGroups: groups the source names for the first time; Channels counts their entries.
	NewGroups *LiveSyncPart `json:"newGroups,omitempty"`
	// Missing: entries the source no longer lists since this sync; they go after 14 days.
	Missing *LiveSyncPart `json:"missing,omitempty"`
}

// LiveSyncPart is one part of a LiveSyncReport: the count of entries, at most three titles of their
// groups in the source in the order of the list and the count of the other groups.
type LiveSyncPart struct {
	Channels   int      `json:"channels"`
	Groups     []string `json:"groups"`
	MoreGroups int      `json:"moreGroups,omitempty"`
}

// Reasons the protection rule refuses a sync (section 9.3).
const (
	LiveRefusedEmpty     = "empty"
	LiveRefusedNotAList  = "not_a_list"
	LiveRefusedTruncated = "truncated"
	LiveRefusedShrunk    = "shrunk"
)

// LiveAdminChannelFilter narrows listLiveAdminChannels; zero values do not narrow.
type LiveAdminChannelFilter struct {
	SourceID int64
	Q        string
	Filter   string // contract ListLiveAdminChannelsParamsFilter, "" = all
}

// LiveAdminChannel is a channel as the administration sees it (contract LiveAdminChannel).
type LiveAdminChannel struct {
	ID, SourceID      int64
	SourceName        string // the name in the source
	OwnName           string // "" = the name of the source applies
	Name              string // what viewers see
	Number            int
	GroupIDs          []int64 // in the order of the administration, empty without a group
	Enabled, KeepWarm bool
	// GroupHidden: Enabled, but every group of the channel is hidden (package 12, D8).
	GroupHidden        bool
	Unplayable         string
	MissingSince       time.Time // zero = listed by the source
	EpgMode            string    // LiveEpg*
	EpgSourceID        int64
	EpgChannelID       string
	Formats            []string
	GenerationsPerHour int
	EntriesWithoutIDR  int
}

// LiveChannelInput is the body of updateLiveChannel; nil keeps the value, an empty Name goes back
// to the name from the source, GroupIDs replaces the groups (empty: none).
type LiveChannelInput struct {
	Name     *string
	Number   *int
	GroupIDs *[]int64
	Enabled  *bool
	KeepWarm *bool
}

// LiveChannelsInput is the body of updateLiveChannels.
type LiveChannelsInput struct {
	IDs      []int64
	Enabled  *bool
	KeepWarm *bool
	// AddGroupID puts the channels into a group too, RemoveGroupID takes them out of one (package 10).
	AddGroupID, RemoveGroupID *int64
}

// LiveSettings are the settings of live TV (contract LiveSettings), stored in the table settings
// (live.linger_seconds, live.max_warm, live.max_conversions, live.home_networks, live.zapping).
type LiveSettings struct {
	LingerSeconds  int
	MaxWarm        int
	MaxConversions int
	HomeNetworks   []string
	Zapping        string // off, next, direction, both (the neighbours kept warm, 7.2 point 4)
	// PauseMinutes (0 = off) and PauseBudgetGb (GiB) are the limits of the pause (package 11,
	// live.pause_minutes, live.pause_budget_gb); PauseStore is the store, read-only.
	PauseMinutes  int
	PauseBudgetGb int
	PauseStore    LivePauseStore
}

// LiveSettingsInput is the body of updateLiveSettings; nil keeps the value.
type LiveSettingsInput struct {
	LingerSeconds  *int
	MaxWarm        *int
	MaxConversions *int
	HomeNetworks   *[]string
	Zapping        *string
	PauseMinutes   *int
	PauseBudgetGb  *int
}

// LiveGrantOverview is the answer of listLiveGrants.
type LiveGrantOverview struct {
	Proposals []LiveGrantProposal
	Grants    []LiveGrant
}

// Kinds and states of a network grant (section 8.4).
const (
	LiveGrantMulticast = "multicast"
	LiveGrantLocal     = "local"
	LiveGrantGranted   = "granted"
	LiveGrantRefused   = "refused"
)

// LiveGrantProposal is the open proposal of one kind for one source.
type LiveGrantProposal struct {
	SourceID  int64
	Kind      string // LiveGrantMulticast, LiveGrantLocal
	Summary   string // the summarised range, display only
	Count     int    // channels
	Interface string
	Items     []LiveGrantTarget
}

// LiveGrantTarget is one target of a proposal.
type LiveGrantTarget struct {
	Target        string
	Port          int
	Scheme        string
	Path          string
	SourceAddress string
	Channels      int
}

// LiveGrant is a decided grant.
type LiveGrant struct {
	ID, SourceID  int64
	Kind, State   string
	Target        string
	Port          int
	Scheme        string
	Path          string
	SourceAddress string
	Interface     string
	DecidedBy     string // "" when the account is gone
	DecidedAt     time.Time
}

// LiveGrantDecision is the body of decideLiveGrants; Decision is "grant" or "refuse".
type LiveGrantDecision struct {
	Kind, Decision string
	Interface      string
}

// LiveMulticast is the state of the multicast companion (contract LiveMulticast).
type LiveMulticast struct {
	Running    bool
	Interfaces []LiveMulticastInterface
}

// LiveMulticastInterface is an interface the companion allows.
type LiveMulticastInterface struct {
	Name      string
	IsDefault bool
}

// Ways a channel got its programme data (contract LiveEpgMode).
const (
	LiveEpgByID   = "id"
	LiveEpgByName = "name"
	LiveEpgManual = "manual"
	LiveEpgNone   = "none"
	LiveEpgStale  = "stale"
)

// LiveEpgOverview is the answer of listLiveEpg.
type LiveEpgOverview struct {
	Sources     []LiveEpgSource
	Counts      LiveEpgCounts
	Suggestions []LiveEpgSuggestion
}

// LiveEpgSource is a programme source with its last fetch and counts.
type LiveEpgSource struct {
	ID, DerivedFrom      int64 // DerivedFrom 0 = an own address
	Name                 string
	LastFetch            *LiveSyncState
	Channels, Programmes int
	Load                 string // "queued", "running" or "" (LiveEpgSource.load)
}

// LiveEpgCounts counts the channels per way of mapping.
type LiveEpgCounts struct {
	Automatic, Manual, Suggested, None, Stale int
}

// LiveEpgSuggestion is a channel whose mapping waits for a decision, with its candidates by
// similarity.
type LiveEpgSuggestion struct {
	ChannelID   int64
	ChannelName string
	Number      int
	Candidates  []LiveEpgCandidate
}

// LiveEpgCandidate is a programme channel a suggestion offers.
type LiveEpgCandidate struct {
	EpgSourceID  int64
	EpgChannelID string
	Name         string
	Now          *LiveProgrammeBrief
}

// LiveEpgChannelHit is a channel of the programme data the search of the administration found
// (searchLiveEpgChannels).
type LiveEpgChannelHit struct {
	SourceID   int64
	SourceName string
	ID         string
	Name       string
	Now        *LiveProgrammeBrief
}

// LiveEpgMapping is the body of setLiveChannelEpg; both zero is «Keine».
type LiveEpgMapping struct {
	EpgSourceID  int64
	EpgChannelID string
}

// LiveGuideWindow is the window of getLiveGuide; a zero From is now, Hours 0 the default.
type LiveGuideWindow struct {
	From  time.Time
	Hours int
}

// LiveGuideChannel is the programmes of one channel in the window.
type LiveGuideChannel struct {
	ChannelID  int64
	Programmes []LiveProgramme
}

// LiveProgramme is one programme of the guide; Description is cut to 1000 characters.
type LiveProgramme struct {
	Start, End                   time.Time
	Title, Subtitle, Description string
}

// LiveStatus is the overview of the administration (contract LiveStatus).
type LiveStatus struct {
	Sources    []LiveStatusSource
	Viewers    []LiveViewer
	Warm       []LiveWarmChannel
	OpenGrants int
	Problems   []LiveStatusProblem
}

// LiveStatusSource is a source with its reception slots; Notice is "" or "active_cons".
type LiveStatusSource struct {
	ID                int64
	Name, Kind, State string
	Slots, SlotsInUse int
	Notice            string
}

// LiveViewer is who watches what; Form is "original", "compatible" or "hls".
type LiveViewer struct {
	ID, ChannelID                    int64
	ChannelName, ProfileName, Device string
	Since                            time.Time
	Form                             string
	LogoVersion                      string              // "" without a logo in the cache
	Now                              *LiveProgrammeBrief // nil without a programme now
	// Paused and BehindSeconds: the viewer is in a pause (package 11) and how far behind live.
	Paused        bool
	BehindSeconds int
}

// LiveWarmChannel is a channel received without a viewer; Reason is "keep_warm", "linger" or
// "neighbour".
type LiveWarmChannel struct {
	ChannelID   int64
	ChannelName string
	Reason      string
}

// LiveStatusProblem is one cause of trouble, once per cause; Kind is a LiveProblem* value or
// "unsteady", Detail is free of credentials.
type LiveStatusProblem struct {
	Kind     string
	Since    time.Time
	SourceID int64 // 0 = not one source
	Channels int
	Detail   string
}

// LiveChannelCheck is the state of a check of a channel: "queued" or "running".
type LiveChannelCheck struct {
	State string
}
