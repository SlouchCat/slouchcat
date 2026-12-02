package model

import (
	"errors"
	"time"
)

// Live TV of concept 28 stage 1a (contract 1.46.0, ADR 0046): the values the live services hand
// to package api, which maps them to the contract. Times are absent as the zero time; strings are
// absent when empty. No type here carries an address, a user, a password or a header value of a
// source (T-28): the write types take them, the read types name only the site and header names.

// Errors of the live services. A missing right, an invisible channel and an object of another
// profile are ErrNotFound (never a 403, 08 3.1).
var (
	// ErrLiveConflict: the state does not allow the action (409 live_conflict); a
	// *LiveConflictError names the reason.
	ErrLiveConflict = errors.New("live: conflict")
	// ErrLiveSuperseded: a newer tune of the same session overtook a waiting one (409).
	ErrLiveSuperseded = errors.New("live: superseded by a newer tune")
	// ErrLiveImportRunning: an import of the source runs (409).
	ErrLiveImportRunning = errors.New("live: import running")
	// ErrLiveSessionGone: the own live session ended (410); the client opens a new one.
	ErrLiveSessionGone = errors.New("live: session gone")
	// ErrLiveTooFast: throttled (429 with Retry-After); a *LiveTooFastError names the pause.
	ErrLiveTooFast = errors.New("live: too fast")
	// ErrLiveCapacity: a server cap of receivers, sessions or the byte budget is reached (503); a
	// *LiveCapacityError names the cap.
	ErrLiveCapacity = errors.New("live: capacity reached")
	// ErrLiveUploadTooLarge: an uploaded list is larger than MaxLiveUploadBytes (413).
	ErrLiveUploadTooLarge = errors.New("live: upload too large")
	// ErrLiveStorageUnavailable: the location «Timeshift» does not answer while a segment of a
	// session buffer is read (503 live_storage_unavailable with Retry-After, 08 3.1); the segment is
	// still in the window, so it is no 404. Since stage 5 also an instant recording without a ready
	// location «Aufnahmen» (Z-24).
	ErrLiveStorageUnavailable = errors.New("live: storage location unavailable")
)

// MaxLiveUploadBytes caps an uploaded M3U file (uploadLiveFile, 04 14.9).
const MaxLiveUploadBytes = 200 << 20

// Reasons of a LiveConflictError (Problem.reason).
const (
	LiveConflictConfirmRunning = "confirm_running" // confirmation missing or the viewers changed
	LiveConflictActive         = "active"          // endLiveChannelNow on an enabled channel
	LiveConflictChanged        = "changed"         // the number of viewers changed since the question
	LiveConflictHasSource      = "has_source"      // deleteLiveChannel of a channel with a source
	LiveConflictSessionKind    = "session_kind"    // the session cannot be tuned
	// LiveConflictOrphansChanged: deleteLiveOrphanRecordingFiles with a number of files that no
	// longer fits (stage 5).
	LiveConflictOrphansChanged = "orphans_changed"
	// LiveConflictRecording: mergeLiveChannels while a channel given up records (08 3.8, contract
	// 1.52.0); merging works once the recording ended.
	LiveConflictRecording = "recording"
)

// LiveConflictError is ErrLiveConflict with its reason and, for a confirmation, the current
// number of viewers.
type LiveConflictError struct {
	Reason  string
	Viewers int
	// Files is the number of orphan recording files now (reason LiveConflictOrphansChanged, stage 5).
	Files int
}

func (e *LiveConflictError) Error() string { return "live: conflict: " + e.Reason }
func (e *LiveConflictError) Unwrap() error { return ErrLiveConflict }

// LiveTooFastError is ErrLiveTooFast with the pause before the next attempt.
type LiveTooFastError struct{ RetryAfter time.Duration }

func (e *LiveTooFastError) Error() string { return "live: too fast" }
func (e *LiveTooFastError) Unwrap() error { return ErrLiveTooFast }

// LiveCapacityError is ErrLiveCapacity with the cap that is reached.
type LiveCapacityError struct{ Limit int }

func (e *LiveCapacityError) Error() string { return "live: capacity reached" }
func (e *LiveCapacityError) Unwrap() error { return ErrLiveCapacity }

// LiveCategories is the fixed category list of the channels (E-28-18 (a)).
var LiveCategories = []string{"general", "news", "sports", "movies_series", "documentary", "kids", "music",
	"culture", "regional", "entertainment", "other"}

// LiveRights is what the active profile may do in live TV (SessionInfo.live).
type LiveRights struct {
	TV     bool
	Reason string // account_not_allowed, profile_not_allowed; empty with TV
	// Timeshift is the effective right «Timeshift» (stage 4, contract 1.51.0): «Live-TV» and the switch
	// «Timeshift» of account and profile.
	Timeshift bool
	// Recordings is the effective right «Aufnahmen» (stage 5, contract 1.52.0): «Live-TV» and the
	// switch «Aufnahmen» of account and profile. ProfileRecordings: the primary profile may open
	// LS-14 (also without its own «Live-TV», A-12).
	Recordings        bool
	ProfileRecordings bool
}

// LiveChannel is a channel as the viewers see it.
type LiveChannel struct {
	ID         int64
	Number     int // 0 = none
	Name       string
	Country    string
	Language   string
	Categories []string
	State      string // ok, disturbed, unknown
	NoAudio    bool
	NoVideo    bool
	Favorite   bool
	LogoHash   string // content hash of the stored logo; empty = initials
	// GroupIDs are the groups of the channel (stage 1b, contract 1.48.0): for the viewers only the
	// visible ones, for the administration all; nil = absent (a server without groups).
	GroupIDs []int64
	// Stage 2 (contract 1.49.0): HasEPG says the channel has programme data; Now and Next are the
	// programme running now and the next one, only with LiveChannelQuery.Now (nil = none).
	HasEPG    bool
	Now, Next *LiveProgrammeBrief
}

// LiveChannelQuery holds the filters of listLiveChannels and getLiveChannelFacets.
type LiveChannelQuery struct {
	Q          string
	Countries  []string
	Languages  []string
	Categories []string
	Favorites  bool
	// Groups keeps the channels of these groups (stage 1b); an unknown or hidden group matches
	// none.
	Groups []int64
	IDs    []int64
	// Now adds the programme running now and the next one (stage 2, contract 1.49.0).
	Now    bool
	Sort   string // number (default), name
	Offset int
	Limit  int
}

// LiveChannelPage is one page of channels.
type LiveChannelPage struct {
	Items  []LiveChannel
	Total  int
	Offset int
}

// LiveFacetCount is a value of a facet with its count.
type LiveFacetCount struct {
	Value string
	Count int
}

// LiveChannelFacets are the counts per country, language and category.
type LiveChannelFacets struct {
	Country, Language, Category []LiveFacetCount
	// Group are the visible groups in their order (stage 1b); nil leaves the facet out of the
	// answer (a server without groups), an empty slice answers an empty list.
	Group []LiveGroupFacet
}

// LiveHome is the start page of live TV (LS-01) in stage 1a. Since stage 2 (contract 1.49.0)
// EPGAvailable says programme data exist for a visible channel; Now («Läuft jetzt»), Soon (start in
// the next 60 minutes) and Genres (the next 3 hours) are answered only with it.
type LiveHome struct {
	Recent, Favorites []LiveChannel
	EPGAvailable      bool
	Now, Soon         []LiveProgrammeCard
	Genres            []LiveGenreCount
	// Counts are the recording numbers of the start page (stage 5, contract 1.52.0), only with the
	// right «Aufnahmen»; nil = absent.
	Counts *LiveHomeCounts
}

// LiveHomeCounts are the numbers of the entries of LS-01: running recordings, appointments and the
// appointments with a warning.
type LiveHomeCounts struct {
	RecordingsRunning, Scheduled, Warnings int
}

// LiveOutput is the output a live session asks for; nil fields keep the current value.
type LiveOutput struct {
	Quality       string
	AudioTrack    *int
	SubtitleTrack *int // -1 = off
}

// LiveSessionRequest opens a live session on exactly one channel or, since stage 5 (contract
// 1.52.0), one recording (RecordingID; ChannelID is then 0). The device comes from the sign-in
// (Session.DeviceID), never from the request.
type LiveSessionRequest struct {
	ChannelID    int64
	RecordingID  string
	Capabilities *PlaybackCapabilities // nil = H.264/AAC with MSE
	// InterlacedOK is PlaybackCapabilities.interlacedOk: the player shows interlaced video itself.
	InterlacedOK bool
	Output       LiveOutput
	// ZapList is the list the client switches through, for the preload of the neighbours (stage 3,
	// contract 1.50.0); nil = not named.
	ZapList *LiveZapList
}

// LiveTrack is an audio or subtitle track of a live session.
type LiveTrack struct {
	Index    int
	Language string
	Codec    string
	Channels int
	Label    string
}

// LiveDecision is how the server delivers the channel to the device.
type LiveDecision struct {
	Path     string // original, audio_transcode, video_transcode
	Reason   string
	Hardware bool
	CappedTo string
	// AudioOmitted is why the original plays without its sound (containment_unavailable: the
	// sound needs a transcode and the server has no containment); "" when the sound plays.
	AudioOmitted string
}

// LiveSession is a live session with its current tune.
type LiveSession struct {
	ID string
	// Kind is LiveSessionKindLive or, for the playback of a recording, LiveSessionKindRecording
	// with Recording (stage 5); empty counts as live.
	Kind             string
	Recording        *LiveRecordingBrief
	Tune             int
	Token            string // the live token lt of the tune; the handler builds playlistUrl
	StartPosition    float64
	HeartbeatSeconds int
	State            string // starting, start_failed, live, reconnecting
	StartingReason   string
	StartError       string // a LiveStartError code
	Channel          *LiveChannel
	Decision         LiveDecision
	Audio, Subtitles []LiveTrack
	Qualities        []string
	// Timing are the partial times of this tune for the header Server-Timing of createLiveSession
	// and tuneLiveSession (stage 3, contract 1.50.0); nil = none.
	Timing []LiveTiming
	// Timeshift is the session buffer of this tune and Actions what the player may offer (stage 4,
	// contract 1.51.0); nil = absent (no timeshift, W-5).
	Timeshift *LiveTimeshift
	Actions   *LiveSessionActions
	// OutOfStreamTracks are the tracks of the source outside the transport stream that a recording
	// of this channel would not keep (U-16, Z-17); nil = none.
	OutOfStreamTracks []LiveOutOfStreamTrack
}

// LiveHeartbeatRequest is what the player reports.
type LiveHeartbeatRequest struct {
	Playing          bool // absent in the request = true
	PositionDateTime time.Time
	// ZapUIOpen says the channel list or the zap overlay is open (stage 3, contract 1.50.0).
	ZapUIOpen bool
	// Position is the playback position in a recording session for its progress (stage 5); nil =
	// not reported, ignored in a live session.
	Position *time.Duration
}

// LiveHeartbeat is the state the heartbeat answers.
type LiveHeartbeat struct {
	State                 string
	StartingReason        string
	StartError            string
	ExpiresInSeconds      int
	LiveEdge              time.Time
	Notices               []string // transcode_too_slow, retry_in, audio_needs_transcode; source_switched since stage 3
	RetryInSeconds        int
	RemainingWatchMinutes *int
	// Token is a new live token lt for Tune after 11 hours; empty = unchanged.
	Token string
	Tune  int
	// WindowStart is the program date-time of the rewind limit with a session buffer (stage 4); zero =
	// absent.
	WindowStart time.Time
}

// LiveGrant is what a valid live token lt authorises: one tune of one live session.
type LiveGrant struct {
	SessionID string
	Tune      int
	ProfileID int64
	// Skip asks the media playlist for a delta update (_HLS_skip, stage 4, W-2).
	Skip bool
}

// LiveContainment says whether the containment of live ffmpeg is in force (T-27).
type LiveContainment struct {
	Available bool
	Reason    string // why not, a stable code
}

// LiveAttention is one entry of «Braucht Aufmerksamkeit».
type LiveAttention struct {
	Kind        string
	ChannelID   int64
	ChannelName string
	SourceID    int64
	SourceName  string
	Code        string
	Since       time.Time
	// Stage 2 (contract 1.49.0): the EPG source of epg_import_failed and epg_held, and the number
	// of channels_without_epg; zero = absent.
	EPGSourceID   int64
	EPGSourceName string
	Count         *int
	// Role is the storage role of storage_problem since stage 5 (LiveStorageRoleRecordings); empty =
	// absent.
	Role string
}

// LiveOverview is the administration overview (LA-01).
type LiveOverview struct {
	Sources, Channels, ActiveChannels, Ingests, Viewers, Disturbed int
	Transcodes                                                     *int
	Attention                                                      []LiveAttention
	// Resources; nil when the server cannot read the value.
	CPUPct, GPUPct      *int
	RAMBytes, RingBytes *int64
	HasSource           bool
	HasChannels         bool
	AccountsEnabled     int
	Containment         LiveContainment
	// Stage H (contract 1.47.0): fixed targets of all sources, the sources with one, and the
	// network mode; Network nil = not reported.
	LocalTargets, LocalTargetSources int
	Network                          *LiveNetwork
	// Duplicates is the number of duplicate suggestions (stage 1b, contract 1.48.0); nil = not
	// reported.
	Duplicates *int
	// Stage 2 (contract 1.49.0): the number of EPG sources and of enabled channels without
	// programme data (nil = not reported), whether an EPG source exists, and the card
	// «Programmdaten» (nil = absent).
	EPGSources, ChannelsWithoutEPG *int
	HasEPG                         bool
	EPG                            *LiveOverviewEPG
	// Stage 3 (contract 1.50.0): the receivers without a viewer for preload, automatic or a check,
	// and the card of the deferred permanent channels; nil = not reported.
	PrecautionIngests *int
	DeferredPermanent *LiveDeferredPermanent
	// PreloadsSkippedForRoom counts the preloads that stayed away for lack of room since the start
	// of the server (contract 1.52.0, AK-L-361, X-3); nil = not reported.
	PreloadsSkippedForRoom *int64
	// NotPermitted is the number of channels the viewers see as not_permitted (contract 1.50.0);
	// nil = not reported.
	NotPermitted *int
	// Stage 4 (contract 1.51.0): the bytes and the number of the session buffers (nil = not reported)
	// and the health of the location «Timeshift» (empty = not reported).
	TimeshiftBytes   *int64
	TimeshiftBuffers *int
	TimeshiftStorage string
	// Stage 5 (contract 1.52.0): the running and scheduled recordings (nil = not reported), the bytes
	// in the write queues of the running recordings (nil = not reported) and the health of the
	// location «Aufnahmen» (empty = not reported or not set up).
	Recordings     *LiveOverviewRecordings
	RecordingBytes *int64
	// RecordingStorageBytes and RecordingStorageLimitBytes are the StorageMeter of the location
	// «Aufnahmen» in LA-01 (stage 5, 15 3.1 point 7): the bytes of its recordings and its limit
	// «insgesamt höchstens», else the size of its volume; nil while unknown.
	RecordingStorageBytes, RecordingStorageLimitBytes *int64
	RecordingStorage                                  string
}

// LiveStreamParams are the stored parameters of a stream.
type LiveStreamParams struct {
	VideoCodec     string
	Width, Height  int
	FPS            float64
	Interlaced     bool
	Audio          []LiveAudioParams
	Subtitles      []string
	BitrateKbps    int
	SegmentSeconds float64
}

// LiveAudioParams is an audio track of a stream.
type LiveAudioParams struct {
	Codec    string
	Channels int
	Language string
}

// LiveIngestQuery filters listLiveIngests.
type LiveIngestQuery struct {
	Reasons, States []string
}

// LiveIngestViewer is a viewer of a receiver.
type LiveIngestViewer struct {
	AccountEmail, ProfileName, DeviceName string
	Mode                                  string // original, audio_transcode, video_transcode
	AudioOmitted                          string // as LiveDecision.AudioOmitted
	// Shifted says the viewer watches behind the live edge from the session buffer (stage 4).
	Shifted bool
}

// LiveIngest is a running receiver of a channel.
type LiveIngest struct {
	ChannelID     int64
	ChannelName   string
	Number        int
	SourceName    string
	SourceRank    int
	SourceSite    string // scheme, host and port
	State         string
	Attempt, OfN  int // reconnect attempt n of OfN; 0 = none
	Reasons       []string
	Since         time.Time
	Viewers       int
	Params        *LiveStreamParams
	Direct        int
	Transcoded    int
	Hardware      string
	RingBytes     int64
	Error         string
	ViewersDetail []LiveIngestViewer
	// UDP are the counters of a receiver of a UDP or RTP source so far (stage H; contract 1.47.0);
	// nil for HTTP and HLS.
	UDP *LiveUDPCounters
	// Stage 3 (contract 1.50.0): the deferral of a channel in state deferred (nil otherwise) and
	// the schedule of a channel with the strategy scheduled.
	Deferred     *LiveDeferral
	ScheduleName string
	// Recordings is the number of recordings on the receiver (stage 5): the contract shows it as a
	// number only from 2 on, one as recordingsActive (SM-45, RD-06). No account, profile or title.
	Recordings int
}

// LiveUDPCounters are the counters of a receive from a UDP or RTP source (stage H, security
// 4.10): accepted datagrams, the ones missing in or out of the RTP sequence, the dropped floods,
// foreign senders and invalid datagrams, and the receive buffer the kernel granted.
type LiveUDPCounters struct {
	Datagrams, Lost, Late, Flood, Foreign, Invalid int64
	ReceiveBuffer                                  int
}

// LiveSourceRuntime is the runtime state of a source from memory (empty after a restart).
type LiveSourceRuntime struct {
	RestingSince, RestingUntil time.Time
	RestingPattern             string // rejection, displacement; empty = not resting
	SingleSince, SingleUntil   time.Time
}

// LiveDisturbance is a channel disturbed right now.
type LiveDisturbance struct {
	ChannelID   int64
	Name        string
	Kind        string // unreachable, no_audio, reconnecting
	Since       time.Time
	NextAttempt time.Time
}

// LiveSourceDiagnosis is the access and runtime state of a source.
type LiveSourceDiagnosis struct {
	SourceID      int64
	Name          string
	AccessState   string
	AccessRetryAt time.Time
	Runtime       *LiveSourceRuntime
	// Stage 3 (contract 1.50.0): the switch preload of the source and the hint single_connection.
	PreloadEnabled bool
	Hint           string
}

// LiveChannelDiagnosis are the numbers of a channel over 7 days.
type LiveChannelDiagnosis struct {
	ChannelID              int64
	Name                   string
	Outages7d, Reconnects7 int
	LastError              string
}

// LiveDiagnostics is the diagnosis page (LA-13, basic part).
type LiveDiagnostics struct {
	Now                 []LiveDisturbance
	Sources             []LiveSourceDiagnosis
	Outages, Reconnects int
	Heat                [][]int // 7 days × 24 hours
	PerChannel          []LiveChannelDiagnosis
	// Stage 3 (contract 1.50.0): the deferred channels now and the switches to a fallback source in
	// 7 days (nil = not reported).
	Deferred []LiveDeferredChannel
	Switches *int
}

// LiveEventQuery filters listLiveEvents.
type LiveEventQuery struct {
	ChannelID, SourceID int64
	Kinds               []string
	From, To            time.Time
	Offset, Limit       int
}

// LiveEvent is one entry of the stream log.
type LiveEvent struct {
	ID          int64
	At          time.Time
	Kind        string
	ChannelID   int64
	ChannelName string
	SourceID    int64
	SourceName  string
	Code        string
	Host        string
	// Port and AccountEmail of a fixed target confirmed or revoked (net_target_confirmed,
	// net_target_revoked; contract 1.47.0).
	Port         int
	AccountEmail string
	// PortTo is the last port of a target with a port range, Hostname the hostname the
	// administrator entered; UDP the counters of a UDP or RTP receive that ended (contract 1.47.0).
	PortTo   int
	Hostname string
	UDP      *LiveUDPCounters
}

// LiveEventPage is one page of the log.
type LiveEventPage struct {
	Items         []LiveEvent
	Total, Offset int
}

// LiveSource is a source without its secrets.
type LiveSource struct {
	ID                 int64
	Kind               string
	Name               string
	Enabled            bool
	Site               string
	HasCredentials     bool
	HeaderNames        []string
	HasCustomUserAgent bool
	Origins            []string
	NewChannelsEnabled bool
	TakeGroups         bool
	TakeNumbers        bool
	ImportState        string
	ImportError        string
	LastImportAt       time.Time
	Progress           *LiveProgress
	AccessState        string
	AccessRetryAt      time.Time
	HostMismatch       bool
	RunningViewers     *int // nil = not reported
	// RunningRecordings is the number of running recordings on its channels (stage 5); nil = not
	// reported.
	RunningRecordings                                           *int
	Runtime                                                     *LiveSourceRuntime
	Channels, Active, Missing, Groups, Orphans, OrphanFavorites int
	// NotPermitted counts the visible channels with a present entry of the source that the viewers
	// see as not_permitted (contract 1.50.0), Offered all visible channels with one: the
	// denominator of the attention source_not_permitted.
	// NotPermittedAttention decides from them.
	NotPermitted, Offered int
	// Stage H (contract 1.47.0): the fixed targets in the home network, the interface UDP and RTP
	// listen on, and the entries of the list outside the targets counted per network and port.
	LocalTargets    []LiveNetTarget
	ListenInterface string
	LocalNotAllowed []LiveLocalNotAllowed
	// Stage 1b (contract 1.48.0): the refresh on a schedule (RefreshEveryMinutes 0 = only by hand;
	// RefreshAtMinute nil = any time; NextRefreshAt zero = none due) and the guard against an
	// incomplete list, always on.
	RefreshEveryMinutes int
	RefreshAtMinute     *int
	NextRefreshAt       time.Time
	GuardIncomplete     bool
	// EPGOffer is scheme, host and port of the XMLTV address the list names (url-tvg, stage 2,
	// Z-6); empty = none or taken by an EPG source already.
	EPGOffer string
	// Stage 3 (contract 1.50.0): the switch «Vorladen für Sender dieser Quelle» and the hint
	// single_connection (empty = none).
	PreloadEnabled bool
	Hint           string
}

// LiveProgress is the progress of a running import.
type LiveProgress struct{ Done, Total int }

// LiveSourceHeader is a header of a source to write; a nil Value keeps the stored one.
type LiveSourceHeader struct {
	Name  string
	Value *string
}

// LiveSourceWrite creates or changes a source. Nil fields are unchanged; for the secrets an empty
// string removes the value.
type LiveSourceWrite struct {
	Kind, Name                                           *string
	URL, Username, Password, UserAgent                   *string
	Headers                                              *[]LiveSourceHeader
	UploadID                                             *string
	PreviewImportID                                      *int64
	ExcludeEntries                                       []int
	NewChannelName                                       *string // single: a new channel
	NewChannelNumber                                     *int
	AddToChannelID                                       *int64 // single: a further stream of this channel
	Origins                                              *[]string
	NewChannelsEnabled, TakeGroups, TakeNumbers, Enabled *bool
	// Stage H (contract 1.47.0): LocalTargets replaces the whole list (nil = unchanged);
	// ListenInterface "" = none. AdminID is the administrator who sends the write, set by the API
	// from the session: a confirmToken is bound to it.
	LocalTargets    *[]LiveNetTargetWrite
	ListenInterface *string
	AdminID         int64
	// Stage 1b (contract 1.48.0): RefreshEveryMinutes 0 = only by hand, otherwise 60 to 10080;
	// RefreshAtMinute -1 = any time, otherwise 0 to 1439. Nil = unchanged (on create: the default).
	RefreshEveryMinutes *int
	RefreshAtMinute     *int
	// PreloadEnabled is the switch preload of the source (stage 3); nil = unchanged (on create: off).
	PreloadEnabled *bool
}

// LiveStreamTest is the result of one check of a stream; it carries no address.
type LiveStreamTest struct {
	Reachable    bool
	ResponseMs   *int
	FirstFrameMs *int
	Params       *LiveStreamParams
	NoAudio      bool
	Code         string
}

// LiveSourceTest is the result of testLiveSource.
type LiveSourceTest struct {
	Result          string // playlist, single_stream, xtream_ok, error
	Error           string
	ErrorLine       int
	Entries         *int // playlist
	Groups          *int
	WithLogo        *int
	XtreamChannels  *int
	XtreamGroups    *int
	Stream          *LiveStreamTest
	PreviewImportID int64
	LocalHint       *LiveLocalHint // stage H: only for an address the request itself names (12 O-10)
	// LocalNotAllowed are the rows of LiveSource.LocalNotAllowed as they would be after the import of
	// the preview, with the targets of the request (contract 1.50.0, 15 3.4). Only in this answer,
	// never stored or logged.
	LocalNotAllowed []LiveLocalNotAllowed
}

// LiveImport is an import run or a preview.
type LiveImport struct {
	ID               int64
	Trigger, Outcome string
	StartedAt        time.Time
	FinishedAt       time.Time
	Counts           map[string]int // new, changed, missing, duplicates, faulty, unchanged, blockedLocal, drm
	Error            string
	ErrorLine        int
	// HeldReason says why the run was held back (outcome held, stage 1b); nil otherwise.
	HeldReason *LiveHeldReason
}

// LiveImportItemQuery filters listLiveSourceImportItems.
type LiveImportItemQuery struct {
	Kinds         []string
	Offset, Limit int
}

// LiveImportItem is one entry of an import run.
type LiveImportItem struct {
	Seq         int
	Kind        string
	ChannelID   int64
	EntryName   string
	Line        int
	Changes     []string
	Excluded    bool
	Kept        []string
	Favorites   int
	DuplicateOf int64
	Reason      string
}

// LiveImportItemPage is one page of entries.
type LiveImportItemPage struct {
	Items         []LiveImportItem
	Total, Offset int
}

// LiveUpload is a stored upload of a list.
type LiveUpload struct {
	ID     string
	Bytes  int64
	SHA256 string
}

// AdminLiveChannelQuery holds the filters of listAdminLiveChannels.
type AdminLiveChannelQuery struct {
	Q          string
	Statuses   []string
	SourceIDs  []int64
	Group      string
	GroupIDs   []int64 // stage 1b: the channels of these groups, hidden ones too
	Countries  []string
	Languages  []string
	Categories []string
	// Strategies keeps the channels with these strategies (stage 3): LiveStrategyDefault,
	// LiveStrategyCustom or a strategy.
	Strategies []string
	Sort       string // number (default), name, status
	Offset     int
	Limit      int
}

// AdminLiveChannelRow is one row of the channel table.
type AdminLiveChannelRow struct {
	ID               int64
	Number           int
	Name             string
	SourceName       string
	LogoHash         string
	GroupNames       []string
	Country          string
	Language         string
	Categories       []string
	StreamCount      int
	ActiveSourceName string
	// NotPermittedStreams counts the present entries that are LiveStreamBlocked (contract 1.50.0).
	NotPermittedStreams int
	Enabled             bool
	Status              string
	StatusSince         time.Time
	GroupIDs            []int64 // stage 1b: all groups of the channel; nil = absent
	// Stage 3: the strategy (LiveStrategyDefault or an exception; empty = absent) and the schedule
	// of the strategy scheduled.
	Strategy   string
	ScheduleID int64
}

// AdminLiveChannelPage is one page of the channel table.
type AdminLiveChannelPage struct {
	Items         []AdminLiveChannelRow
	Total, Offset int
	Active, All   int
	ByStatus      map[string]int
}

// AdminLiveStream is a stream of a channel without its address.
type AdminLiveStream struct {
	ID           int64
	Rank         int
	SourceID     int64
	SourceName   string
	NameInSource string
	Site         string
	Scheme       string
	Format       string
	State        string
	StateSince   time.Time
	LastError    string
	MissingSince time.Time
	// OutOfStreamTracks are the tracks the stream delivers outside the transport stream, which a
	// recording does not keep (stage 5, U-16, Z-17); nil = none or not known.
	OutOfStreamTracks []LiveOutOfStreamTrack
}

// AdminLiveChannel is everything about a channel for the administration.
type AdminLiveChannel struct {
	LiveChannel
	Enabled        bool
	DisabledAt     time.Time
	RunningViewers *int
	// RunningRecordings is the number of running recordings of the channel (stage 5); nil = not
	// reported.
	RunningRecordings *int
	Playability       []string
	Status            string
	MissingSince      time.Time
	DisturbedSince    time.Time
	SourceName        string
	GroupNames        []string
	Locks             []string
	LogoMode          string // stage 1b: source, url, upload; empty = absent
	Streams           []AdminLiveStream
	Technical         *LiveStreamParams
	Outages7d         *int
	Reconnects7d      *int
	Favorites         *int // usage
	Rules             *int // usage: the rules of all profiles on the channel (stage 6, LA-06); a number only
	// EPG is the mapping of the channel to an EPG channel (stage 2, contract 1.49.0); nil = none.
	EPG *LiveEPGMappingState
	// Stage 3 (contract 1.50.0): the strategy (as AdminLiveChannelRow) and its schedule.
	Strategy   string
	ScheduleID int64
}

// LiveChannelUpdate changes a channel; nil fields are unchanged. Number 0 removes the number, an
// empty Country or Language the value.
type LiveChannelUpdate struct {
	Name       *string
	ResetName  bool
	Number     *int
	Country    *string
	Language   *string
	Categories *[]string
	Enabled    *bool
	NoAudio    *bool
	NoVideo    *bool
	LogoMode   *string // source, url
	LogoURL    *string
	// GroupIDs is the whole set of groups of the channel and sets the lock groups (stage 1b).
	GroupIDs *[]int64
	// Strategy sets the reception strategy (stage 3; LiveStrategyDefault back to the default),
	// ScheduleID its schedule with LiveStrategyScheduled.
	Strategy   *string
	ScheduleID *int64
}

// LiveConfig holds the settings of stage 1a (table live_config).
type LiveConfig struct {
	GraceSeconds          int
	MaxIngests            int
	RingBudgetMB          int // 0 = automatic
	EffectiveRingBudgetMB int
	MaxSessions           int
	TranscodeSharePct     int
	AlertAfterMinutes     int
	AlertUsedOnly         bool
	// Stage 2 (contract 1.49.0, 07 3.1): the preview in days, the look-back in hours and whether
	// programme images are loaded.
	EPGDays, EPGLookbackHours int
	EPGImages                 bool
	// Stage 3 (contract 1.50.0, 07 3.1): the default strategy (empty = a server without stage 3,
	// the fields are left out) with its schedule, the global preload and its caps, «automatisch»,
	// and the checks of idle channels every IdleCheckHours (0 = off) with CheckOthers.
	DefaultStrategy                 string
	DefaultScheduleID               int64
	Preload                         bool
	PreloadPerDirection, PreloadMax int
	AutomaticKeep                   int
	AutomaticFavorites              bool
	IdleCheckHours                  int
	CheckOthers                     bool
	// Stage 4 (contract 1.51.0, 07 3.1): the longest time shift in minutes (0 = a server without stage
	// 4, the section is left out), the cap over all session buffers (0 = the factory cap of the
	// location, W-7) and the cap in force.
	TimeshiftMaxMinutes        int
	TimeshiftCapBytes          int64
	EffectiveTimeshiftCapBytes int64
	// Recordings is the section of stage 5 (contract 1.52.0); nil = a server without stage 5, the
	// section is left out.
	Recordings *LiveRecordingConfig
}

// LiveConfigUpdate changes the settings; nil fields are unchanged.
type LiveConfigUpdate struct {
	GraceSeconds, MaxIngests, RingBudgetMB, MaxSessions, TranscodeSharePct, AlertAfterMinutes *int
	AlertUsedOnly                                                                             *bool
	EPGDays, EPGLookbackHours                                                                 *int // stage 2
	EPGImages                                                                                 *bool
	// Stage 3: DefaultScheduleID with DefaultStrategy scheduled; IdleCheckHours 0 = off.
	DefaultStrategy                                                *string
	DefaultScheduleID                                              *int64
	Preload, AutomaticFavorites, CheckOthers                       *bool
	PreloadPerDirection, PreloadMax, AutomaticKeep, IdleCheckHours *int
	// Stage 4: TimeshiftCapBytes 0 = the factory cap of the location.
	TimeshiftMaxMinutes *int
	TimeshiftCapBytes   *int64
	// Recordings changes the section of stage 5; nil = unchanged.
	Recordings *LiveRecordingConfigUpdate
}
