package model

import (
	"errors"
	"strings"
	"time"
)

// TV recordings («Aufnahmen»), package 2 of concept 32 (sections 6.1, 6.7 and 8.1): the recording
// folder and the quotas in the administration. The contract schemas LiveRecording* in
// api/openapi.yaml (contract 1.60.0) are the source; package recording implements the service,
// package api maps these types to the contract.

// ErrRecordingFolderInvalid: the folder fails a check of K32-S-01 (409 recording_folder_invalid);
// a *RecordingFolderError names the checks.
var ErrRecordingFolderInvalid = errors.New("recording folder invalid")

// RecordingFolderError names the failed checks of K32-S-01 (codes of the contract).
type RecordingFolderError struct {
	Failed []string
}

func (e *RecordingFolderError) Error() string {
	return "recording folder invalid: " + strings.Join(e.Failed, ", ")
}

// Is makes errors.Is(err, ErrRecordingFolderInvalid) true.
func (e *RecordingFolderError) Is(target error) bool { return target == ErrRecordingFolderInvalid }

// RecordingFolder is the stored recording folder: a configured root and a path relative to it.
type RecordingFolder struct {
	RootID   string // id of the root in listBrowseRoots; "" when the root is no longer configured
	RootPath string
	Rel      string
	Path     string
}

// RecordingCheck is one check of K32-S-01 with its result (passed, failed, skipped).
type RecordingCheck struct {
	Check, Result string
}

// RecordingSettings answers getLiveRecordingSettings.
type RecordingSettings struct {
	Folder         *RecordingFolder // nil while unset
	State          string           // unset, ok, unavailable, foreign, readonly
	Checks         []RecordingCheck
	Warnings       []string
	FreeBytes      int64 // -1 when unknown
	TotalBytes     int64 // -1 when unknown
	UsedBytes      int64 // the bytes of the recordings of every account in the store set now
	QuotaDefaultGb int
	// UnknownFiles and UnknownBytes are what the last comparison found in the folder that the server
	// did not create (K32-T-19); nothing of it is ever deleted.
	UnknownFiles int
	UnknownBytes int64
}

// RecordingFolderInput is a folder from a request: a configured root by id and a relative path.
type RecordingFolderInput struct {
	RootID, Rel string
}

// RecordingSettingsInput is updateLiveRecordingSettings; nil fields keep their value.
type RecordingSettingsInput struct {
	Folder         *RecordingFolderInput
	QuotaDefaultGb *int
}

// RecordingAccount is the quota of one account with what it uses of it.
type RecordingAccount struct {
	ID         int64
	Email      string
	QuotaGb    int
	Custom     bool  // an own value; false when the default applies
	UsedBytes  int64 // the bytes of its recordings in the store set now (K32-T-37)
	Recordings int   // its recordings that run or ended with data
	Rules      int   // its series rules (package 3b part 2)
}

// The recordings themselves, package 3b part 1 of concept 32 (sections 7, 8 and 9): the contract
// schemas LiveRecording, LiveRecordingList, LiveRecordingStorage and LiveRecordingActivity.

// Errors of the viewer operations of the recordings (section 13.1).
var (
	// ErrRecordingNotYours: the profile sees the recording but neither ordered it nor is the
	// primary profile (403 recording_not_yours, section 9.2).
	ErrRecordingNotYours = errors.New("recording of another profile")
	// ErrProgrammeChanged: the programme named is no future programme of the channel any more
	// (409 programme_changed, section 7.5).
	ErrProgrammeChanged = errors.New("programme changed")
	// ErrRecordingQuota: an instant recording while the quota of the account is reached (409
	// recording_quota_reached, section 8.2).
	ErrRecordingQuota = errors.New("recording quota reached")
	// ErrRecordingStorage: no recording folder is set, or an instant recording while the folder is
	// not ok or the disk is below its reserve (409 recording_storage_unavailable, section 8.3).
	ErrRecordingStorage = errors.New("recording storage unavailable")
	// ErrProgrammeTooLong: the window would be longer than twelve hours (422 programme_too_long,
	// K32-T-54).
	ErrProgrammeTooLong = errors.New("programme too long")
	// ErrRecordingActive: a recording runs, so the recording folder does not change (409
	// recording_active, section 6.7).
	ErrRecordingActive = errors.New("recording active")
	// ErrRecordingNotPlayable: the recording has no playable data yet (less than one segment of
	// about four seconds), or its file cannot be read here (409 recording_not_playable, section
	// 11.3, package 5b).
	ErrRecordingNotPlayable = errors.New("recording not playable")
	// ErrProgressRequired: the playback of a recording reported no progress for more than 60 s, so
	// it gets no further segment until it does (409 progress_required, K32-S-22).
	ErrProgressRequired = errors.New("recording progress required")
)

// The states of a recording (section 7.1).
const (
	RecordingPlanned    = "planned"
	RecordingWaiting    = "waiting"
	RecordingRunning    = "recording"
	RecordingCompleted  = "completed"
	RecordingIncomplete = "incomplete"
	RecordingFailed     = "failed"
	RecordingCancelled  = "cancelled"
)

// The reasons of a waiting recording and of every end state but completed, in the order of
// section 7.1.
const (
	RecordingStoppedByUser      = "stopped_by_user"
	RecordingSandbox            = "sandbox"
	RecordingNoRight            = "no_right"
	RecordingChannelGone        = "channel_gone"
	RecordingSourceRefused      = "source_refused"
	RecordingDiskFull           = "disk_full"
	RecordingWriteError         = "write_error"
	RecordingStorageUnavailable = "storage_unavailable"
	RecordingQuota              = "quota"
	RecordingNoSlot             = "no_slot"
	RecordingMissed             = "missed"
	RecordingSourceFailed       = "source_failed"
	RecordingGap                = "gap"
	RecordingLateStart          = "late_start"
)

// The kinds of a recording.
const (
	RecordingSingle  = "single"
	RecordingInstant = "instant"
	RecordingSeries  = "series"
)

// The views of listLiveRecordings.
const (
	RecordingsUpcoming = "upcoming"
	RecordingsRunning  = "running"
	RecordingsLibrary  = "library"
)

// The levels of the quota (section 8.4).
const (
	RecordingLevelOK      = "ok"
	RecordingLevelNear    = "near"
	RecordingLevelReached = "reached"
)

// Recording is one recording as a profile sees it (contract LiveRecording).
type Recording struct {
	ID            string // the public id, never the row id
	Kind          string
	State         string
	Reason        string // "" = none
	ChannelID     int64  // 0 when the channel is gone
	ChannelName   string
	ChannelNumber int                 // 0 = none
	Programme     *RecordingProgramme // nil for an instant recording of a channel without a programme
	Start, End    time.Time           // the broadcast time the missing time is measured against
	WindowStart   time.Time
	WindowEnd     time.Time
	StartedAt     time.Time // zero until it begins
	EndedAt       time.Time // zero until it ends
	SizeBytes     int64
	MissingMs     int64
	Seams         int
	NotRunHere    bool // ordered in the other mode: this server never begins or resumes it (section 17.2)
	CanEdit       bool // the profile may cancel or stop it (section 9.2)
	// CreatedByProfile is the name of the profile of the account that ordered it (V-1 of section
	// 13.4), "" when that profile no longer exists.
	CreatedByProfile string
	// ProgrammeLost: the programme data no longer show its programme for sure; it keeps its times
	// (section 7.4).
	ProgrammeLost bool
	// FileMissing: the folder no longer holds its file; it cannot be played and does not count
	// (section 6.6, package 4c).
	FileMissing bool
	// SeriesKey is the group of the recording (K32-T-55), "" when it stands alone; Episodes is how
	// many recordings of the group the profile sees, set in the grouped view library only.
	SeriesKey string
	Episodes  int
	// Meta is what the match with the metadata services found (section 10, package 5a); its Match
	// is none without a match.
	Meta RecordingMeta
	// Progress is where the profile stopped in the recording (K32-T-49, package 5b); nil before its
	// first report.
	Progress *RecordingProgress
}

// RecordingProgress is the progress of a profile in a recording (recording_progress): the last
// position, the duration known at that time and the marks of the library (Progress, K32-T-49):
// Completed by the newest report (90 % of the duration of a recording with an end state; a later
// report below reopens it), WatchedAt when it was last finished, which stays. Watched is the check
// mark «gesehen»: WatchedAt is set.
type RecordingProgress struct {
	PositionMs int64
	DurationMs int64
	Completed  bool
	WatchedAt  *time.Time
	Watched    bool
	UpdatedAt  time.Time
}

// Forms of the playback of a recording (section 11.2): Original, the file in pieces between entry
// points as HLS; Wandlung through the transcoder (package 5c).
const (
	RecordingFormOriginal   = "original"
	RecordingFormConversion = "conversion"
)

// RecordingPlayInput is the body of startLiveRecordingPlayback: what the device plays (nil: a client
// that reports nothing, like the library's playback).
type RecordingPlayInput struct {
	Capabilities *PlaybackCapabilities
}

// RecordingPlayback is the answer of startLiveRecordingPlayback (section 11, package 5b).
type RecordingPlayback struct {
	Form       string // RecordingFormOriginal
	SessionID  string // random, valid only with the login of the profile that began it
	PositionMs int64  // the remembered position of the profile, 0 without one
	// AvailableMs is the recorded time the playlist covers now; Growing is set while the recording
	// runs (the playlist grows and gets its end when the recording ends).
	AvailableMs int64
	Growing     bool
}

// RecordingProgressReport is one progress report of a recording's playback (K32-T-50): a sequence
// number per report of the playback (a repeated or late one counts no more), the position, the
// time played since the previous report and the state of the player.
type RecordingProgressReport struct {
	Seq        int64
	PositionMs int64
	PlayedMs   int64
	State      string // playing, paused, ended
}

// Kinds of the assignment of a recording's metadata (recording_meta.match, K32-T-42, K32-T-44).
const (
	RecordingMatchNone       = "none"
	RecordingMatchAuto       = "auto"
	RecordingMatchManual     = "manual"
	RecordingMatchManualNone = "manual_none"
)

// RecordingMeta is the metadata of a recording in the language of the profile (section 10.3). Only
// Match is set without a match (none, manual_none).
type RecordingMeta struct {
	Match                         string
	Media                         string // movie or show
	TMDBID, TVDBID                int64  // 0 = unknown
	IMDBID                        string
	Title, OriginalTitle          string
	Overview                      string
	Year                          int // 0 = unknown
	Genres, Cast                  []string
	MinAge                        *int // nil = unknown
	Season, Episode               int  // 0 = no episode found
	EpisodeTitle, EpisodeOverview string
	Images                        []string // the kinds with an image: poster, backdrop, still
}

// RecordingMatchQuery is searchLiveRecordingMatch: a title, optionally the year and the medium
// (movie, show; "" both).
type RecordingMatchQuery struct {
	Query string
	Year  int // 0 = any
	Media string
}

// RecordingMatchHit is one hit of the search for the correction, within the age limit of the
// profile.
type RecordingMatchHit struct {
	Media         string
	TMDBID        int64
	Title         string
	OriginalTitle string
	Year          int  // 0 = unknown
	MinAge        *int // nil = unknown (only for a profile without an age limit)
}

// RecordingMatchInput is setLiveRecordingMatch: a film or a series, for a series optionally season
// and episode.
type RecordingMatchInput struct {
	Media           string
	TMDBID          int64
	Season, Episode int // 0 = none
}

// RecordingProgramme is the recording's own copy of its programme (K32-T-27).
type RecordingProgramme struct {
	Start, End                   time.Time
	Title, Subtitle, Description string
	Season, Episode              int // 0 = unknown
}

// RecordingInput is createLiveRecording: a programme of the guide by its start, or an instant
// recording, with Minutes only for a channel without a running programme.
type RecordingInput struct {
	ChannelID      int64
	ProgrammeStart *time.Time
	Instant        bool
	Minutes        *int
}

// RecordingListQuery is listLiveRecordings: the view, the group of a series, the search text and the
// kind (V-3, V-4 of section 13.4; nil when not given), the cursor and the page size.
type RecordingListQuery struct {
	View, Series, Cursor string
	Q, Media             *string
	Limit                int
}

// The kinds of the filter of the view library (V-3): a film, a series, a programme without a match.
const (
	RecordingMediaMovie     = "movie"
	RecordingMediaShow      = "show"
	RecordingMediaProgramme = "programme"
)

// RecordingList is one page of listLiveRecordings; Total counts what the profile may see in the view.
type RecordingList struct {
	Items      []Recording
	NextCursor string
	Total      int
}

// RecordingStorage answers getLiveRecordingStorage: a sum over the account that names no recording.
type RecordingStorage struct {
	UsedBytes      int64
	QuotaBytes     int64
	AvailableBytes int64
	Level          string // ok, near, reached
	State          string // the state of the recording folder
}

// RecordingMark is the mark of the guide on a programme that is planned, waits or runs.
type RecordingMark struct {
	ChannelID      int64
	ProgrammeStart time.Time
	ID             string
	State          string
	CanEdit        bool // the profile may cancel or stop it (section 9.2, V-6 of section 13.4)
}

// RecordingActivity answers getLiveRecordingActivity: what runs and waits, the next planned
// recordings and what failed or stayed incomplete lately. Never a title (section 9.2, O-13).
type RecordingActivity struct {
	Active   []RecordingActivityEntry
	Planned  []RecordingActivityEntry
	Problems []RecordingActivityEntry
}

// RecordingActivityEntry is one recording as the administration sees it.
type RecordingActivityEntry struct {
	ChannelName   string
	ChannelNumber int
	AccountID     int64
	Email         string
	Start, End    time.Time
	State, Reason string
	NotRunHere    bool
	EndedAt       time.Time // zero while it has not ended
}

// The series rules, package 3b part 2 of concept 32 (sections 7.6 and 9): the contract schemas
// LiveRecordingRule and LiveRecordingRuleMark.

// RecordingRule is one series rule as a profile sees it (contract LiveRecordingRule).
type RecordingRule struct {
	ID          string // the public id, never the row id
	ChannelID   int64  // 0 when the channel is gone
	ChannelName string
	Title       string
	CreatedAt   time.Time
	CanEdit     bool // the profile may delete it (section 9.2)
	NotRunHere  bool // created in the other mode: never applied here (section 17.2)
	// CreatedByProfile is the name of the profile that created it (V-1 of section 13.4), "" when
	// that profile no longer exists; SeriesKey is the group of its recordings as it leaves the server
	// (LiveRecording.seriesKey, V-2).
	CreatedByProfile string
	SeriesKey        string
	// The hints of section 7.6 and 17.2: the channel is gone, the last application stopped at the
	// limit of planned recordings, a rule of sandbox mode rests after 48 hours.
	ChannelMissing bool
	LimitReached   bool
	Resting        bool
	// Next is the next recording of the rule that is planned, waits or runs, Recordings how many
	// ended with data; both count only what the profile may see (section 9.3).
	Next       *RecordingRuleNext
	Recordings int
}

// RecordingRuleNext is the next recording of a rule.
type RecordingRuleNext struct {
	ID    string
	Start time.Time
	State string
}

// RecordingRuleInput is createLiveRecordingRule: a programme of the guide by its channel and start.
type RecordingRuleInput struct {
	ChannelID      int64
	ProgrammeStart time.Time
}

// RecordingRuleMark is the mark of the guide on a programme of a series rule the profile sees.
type RecordingRuleMark struct {
	ChannelID      int64
	ProgrammeStart time.Time
	ID             string // the rule
	CanEdit        bool   // the profile may delete the rule (section 9.2, V-6 of section 13.4)
}

// RecordingStats is the section «Aufnahmen» of the statistics (concept 32 package 8, section 16):
// the stock now, independent of the period, and the history of the period. It names no recording
// title and no profile; accounts as the administration shows them (id and e-mail address).
type RecordingStats struct {
	Stock  RecordingStatsStock
	Period RecordingStatsPeriod
}

// RecordingStatsStock is the stock (section 16.3): the recordings with data on the disk of the
// store set now (running ones included; not failed ones, not «Datei fehlt», not deleted ones), the
// sum of their sizes, the free and total space of the file system of the folder (-1 unknown), what
// each account uses of its quota and the number of series rules. Running counts those of the
// recordings that run now (V-5 of section 13.4).
type RecordingStatsStock struct {
	Recordings  int
	Running     int
	Bytes       int64
	FreeBytes   int64
	TotalBytes  int64
	Accounts    []RecordingStatsAccount
	SeriesRules int
}

// RecordingStatsAccount is what one account uses of its quota (Share = UsedBytes / QuotaBytes).
type RecordingStatsAccount struct {
	AccountID  int64
	Email      string
	UsedBytes  int64
	QuotaBytes int64
	Share      float64
}

// RecordingStatsPeriod is the history of the period (section 16.3): every value counts the rows of
// recording_history whose recording ended in the period, except PlayedMs and the accounts that
// played, which count the played time of the quarter hours in the period.
type RecordingStatsPeriod struct {
	// Days has one entry per calendar day of the period in the server's time zone, oldest first,
	// with the recordings that ended on it by outcome.
	Days           []RecordingStatsDay
	ActiveAccounts int
	RecordedMs     int64 // recorded duration of the recordings that ended in the period
	PlayedMs       int64 // played time of recordings in the period, every profile
	// WithData counts the recordings with data that ended in the period, Watched those of them
	// watched so far (WatchedShare = Watched / WithData, 0 without any).
	WithData     int
	Watched      int
	WatchedShare float64
	// The outcomes. The shares are of completed + incomplete + failed; cancelled is not in it.
	Completed, Incomplete, Failed, Cancelled     int
	CompletedShare, IncompleteShare, FailedShare float64
	// Channels are the channels with the most recordings with data, at most RecordingStatsChannels.
	Channels []RecordingStatsChannel
}

// RecordingStatsDay is one calendar day of the history (Date as YYYY-MM-DD).
type RecordingStatsDay struct {
	Date                                     string
	Completed, Incomplete, Failed, Cancelled int
}

// RecordingStatsChannel is a channel with how many recordings with data ended in the period.
type RecordingStatsChannel struct {
	Name       string
	Recordings int
}

// RecordingStatsChannels is the length of the list of channels (section 16.3: ten).
const RecordingStatsChannels = 10
