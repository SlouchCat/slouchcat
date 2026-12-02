package model

import (
	"errors"
	"slices"
	"time"
)

// Private recordings of live TV (concept 28 stage 5, contract 1.52.0, 11-dvr.md, ADR 0053): the
// values the recording services (package live/dvr) hand to package api. A recording belongs to one
// profile and counts against the quota of its account; nobody shares, invites or publishes one
// (rule 11). Stage 6 (contract 1.53.0) adds the appointments of the rules (kind rule, live_rule.go),
// «keep the last N» and the skipped appointment.

// Errors of the recording services (08 3.1, 3.5).
var (
	// ErrLiveQuotaFull: an instant recording while the quota of the account is used up, also above
	// the quota after a recording that ran on (507 live_quota_full, E-28-46 (a)).
	ErrLiveQuotaFull = errors.New("live: recording quota full")
	// ErrLiveStorageFull: an instant recording while the location «Aufnahmen» is at its reserve (507
	// live_storage_full).
	ErrLiveStorageFull = errors.New("live: recording storage full")
	// ErrLiveRecordingsRunning: installUpdate without confirmLiveRecordings while recordings run or
	// start within 15 minutes (409 live_recordings_running, E-28-48 (a)).
	ErrLiveRecordingsRunning = errors.New("live: recordings running")
)

// Reasons of a LiveRecordingConflictError (Problem.reason, 08 3.5).
const (
	LiveConflictRunning = "running" // deleteLiveRecording of a running recording: stop it first
	// LiveConflictRecordingChanged: updateLiveRecording with a rev the row no longer has.
	LiveConflictRecordingChanged = "changed"
)

// LiveRecordingConflictError is ErrLiveConflict of a recording with its reason and the rev of the
// row now (extensions rev), so the client can read the row again.
type LiveRecordingConflictError struct {
	Reason string
	Rev    int
}

func (e *LiveRecordingConflictError) Error() string { return "live: recording conflict: " + e.Reason }
func (e *LiveRecordingConflictError) Unwrap() error { return ErrLiveConflict }

// Kinds of a recording (live_recordings.kind).
const (
	LiveRecordingInstant = "instant" // started at the live edge (LD-04)
	LiveRecordingSingle  = "single"  // one programme of the guide (LD-01)
	LiveRecordingManual  = "manual"  // channel, start and end by hand (LD-03)
	// LiveRecordingRule is an appointment of a series or recurring rule (stage 6, contract 1.53.0);
	// only the rules create it, createLiveRecording refuses it (422).
	LiveRecordingRule = "rule"
)

// States of a recording (11 3.6, 07 3.9). deleting is never answered: such a row is not found.
const (
	LiveRecStateScheduled  = "scheduled"
	LiveRecStateSuspended  = "suspended" // the right «Aufnahmen» is gone (E-28-41 (a))
	LiveRecStateWaiting    = "waiting"   // the reception opened, writing has not begun
	LiveRecStateRecording  = "recording"
	LiveRecStateGap        = "recording_gap" // running, inside a gap
	LiveRecStateCompleted  = "completed"
	LiveRecStateIncomplete = "incomplete" // ended with at least one gap
	LiveRecStateFailed     = "failed"
	LiveRecStateCancelled  = "cancelled"
	LiveRecStateDeleting   = "deleting"
)

// Reasons of a failed recording (live_recordings.fail_reason, 07 3.9, Z-13).
const (
	LiveRecFailQuotaFull          = "quota_full"
	LiveRecFailServerBusy         = "server_busy"
	LiveRecFailChannelUnavailable = "channel_unavailable"
	LiveRecFailSourceUnreachable  = "source_unreachable"
	LiveRecFailSourceRejected     = "source_rejected"
	LiveRecFailSourceEncrypted    = "source_encrypted"
	LiveRecFailStorageFull        = "storage_full"
	LiveRecFailStorageMissing     = "storage_missing"
	LiveRecFailServerNotRunning   = "server_not_running"
)

// Reasons of a cancelled recording (live_recordings.cancel_reason).
const (
	LiveRecCancelProfile        = "profile"
	LiveRecCancelRightRevoked   = "right_revoked"
	LiveRecCancelChannelDeleted = "channel_deleted"
	LiveRecCancelMerged         = "merged" // the channel was merged and the appointment was a double
	// LiveRecCancelSkipped: the profile left out an appointment of a rule; it does not come back
	// (stage 6, 07 W-17, interpretation Z-7).
	LiveRecCancelSkipped = "skipped"
)

// Reasons of a gap (live_recording_gaps.reason, 07 3.9, Z-13).
const (
	LiveRecGapSourceInterrupted = "source_interrupted"
	LiveRecGapSourceSwitched    = "source_switched"
	LiveRecGapSourceUnreachable = "source_unreachable"
	LiveRecGapSourceEncrypted   = "source_encrypted"
	LiveRecGapStorageFull       = "storage_full"
	LiveRecGapStorageMissing    = "storage_missing"
	LiveRecGapDiskTooSlow       = "disk_too_slow"
	LiveRecGapServerNotRunning  = "server_not_running"
	LiveRecGapStoppedByAdmin    = "stopped_by_admin"
	LiveRecGapChannelDisabled   = "channel_disabled"
	LiveRecGapSourceRemoved     = "source_removed"
)

// States of the match of a recording to the guide after an EPG import (07 3.10, 11 2.3).
const (
	LiveRecMatchExact     = "exact"
	LiveRecMatchMovedAuto = "moved_auto"
	LiveRecMatchAmbiguous = "ambiguous"
	LiveRecMatchMissing   = "missing"
)

// Kinds of a warning of an appointment (11 4.1, 14 LS-12): the conflicts K-1 to K-5 and K-7 and the
// notes that are no conflict. K-6 (right gone) never appears: without the right the page is gone.
const (
	LiveWarnQuota         = "quota"          // K-1
	LiveWarnStorage       = "storage"        // K-2
	LiveWarnServerBusy    = "server_busy"    // K-3, also the maximum of concurrent recordings
	LiveWarnChannelGone   = "channel_gone"   // K-4
	LiveWarnProgrammeGone = "programme_gone" // K-5
	LiveWarnSingleStream  = "single_stream"  // K-7, the source allows one connection only
	LiveWarnOverlap       = "overlap"
	LiveWarnDuplicate     = "duplicate"
	LiveWarnTimeChanged   = "time_changed"
	LiveWarnDSTGap        = "dst_gap"
)

// Severities of a warning.
const (
	LiveWarnInfo    = "info"
	LiveWarnWarning = "warning"
	LiveWarnDanger  = "danger"
)

// Modes of the retention of a recording (11 8.2). The mode of a row is the first of kept, days and
// keep_last (interpretation Z-12).
const (
	LiveRetentionUnlimited = "unlimited" // «bis ich lösche»
	LiveRetentionDays      = "days"
	LiveRetentionKept      = "kept"      // marked «behalten»
	LiveRetentionKeepLast  = "keep_last" // «Behalte die letzten N» of its rule (stage 6)
)

// LiveRetentionChoices are the retention days a recording may have; 0 = «bis ich lösche».
var LiveRetentionChoices = []int{7, 14, 30, 90}

// Ends of an instant recording (LiveRecordingCreate.until, X-1: no fixed minutes).
const (
	LiveUntilProgrammeEnd = "programme_end"
	LiveUntilStopped      = "until_stopped"
)

// Views and sorts of listLiveRecordings.
const (
	LiveRecViewLibrary  = "library"
	LiveRecViewUpcoming = "upcoming"
)

// LiveRecSorts are the sorts of listLiveRecordings; the first is the default.
var LiveRecSorts = []string{"newest", "oldest", "channel", "title", "size", "expiring"}

// Session kinds and the states of a recording session (LiveSession.kind, .state).
const (
	LiveSessionKindLive      = "live"
	LiveSessionKindRecording = "recording"
	LiveStateRecordingLive   = "recording_live" // the recording runs on, the playlist grows
	LiveStateRecordingDone   = "recording_done" // the recording ended, the playlist is complete
)

// The hold reason of a receiver that records (LiveHoldReason, 04 5.2).
const LiveHoldRecording = "recording"

// StreamKindLiveRecording is the AdminStream.Kind of the playback of a recording (contract 1.52.0):
// no title, no channel and only coarse technique (SM-45, RT-19).
const StreamKindLiveRecording = "live_recording"

// The storage role of the recordings (LiveStorageRole since contract 1.52.0) and the status of a
// location of that role: the active one takes new recordings, a read_only one keeps the recordings
// that lie there until they are gone (E-28-51 (A)).
const (
	LiveStorageRoleRecordings = "recordings"
	LiveStorageActive         = "active"
	LiveStorageReadOnly       = "read_only"
)

// Use states of an account in the location «Aufnahmen» (LiveStorage.accounts.state).
const (
	LiveQuotaOK   = "ok"
	LiveQuotaHigh = "high" // above 90 % of the quota
	LiveQuotaFull = "full"
)

// Events of the channels of an account for recordings (contract EventType, 07 W-21). Outside the
// bell they name title and channel only with the profile's liveTitles, never for a profile with a
// PIN (SM-56).
const (
	EventLiveRecordingDone   = "live_recording_done"
	EventLiveRecordingFailed = "live_recording_failed"
)

// The job types of stage 5 (15 LA-23, interpretation Z-18) and of stage 6: JobLiveDVRExpand plans
// the appointments of the rules, daily after livetv.epg.reconcile and on events (11 2.1).
const (
	JobLiveDVRRetention = "livetv.dvr.retention"
	JobLiveDVRPurge     = "livetv.dvr.purge"
	JobLiveDVRExpand    = "livetv.dvr.expand"
)

// LiveRecordingActions is what the active profile may do with a row; the server decides (rule 12,
// RD-17). The primary profile on a recording of a profile with an age limit may play it (only with
// its own «Live-TV») and delete it (also without, A-12), never edit or stop it; on an appointment of
// such a profile every action is false (E-28-43 (B)).
type LiveRecordingActions struct {
	Play, Resume, Delete, Stop, Extend, Edit, Retention bool
}

// LiveRecordingRetention is the retention of a recording: Mode with DeleteAt (zero = none) and
// Days for LiveRetentionDays; KeepLast is the N of its rule (0 = none), set with every mode.
type LiveRecordingRetention struct {
	Mode     string
	DeleteAt time.Time
	Days     int
	KeepLast int
}

// LiveRecordingProgress is the own position in a recording; never another profile's (DR-21).
type LiveRecordingProgress struct {
	Position time.Duration
	Watched  bool
}

// LiveRecordingBrief is a recording or an appointment in a list. Start and End are the core of the
// programme, not the pre-roll; a zero End is «bis ich stoppe» (UntilStopped).
type LiveRecordingBrief struct {
	ID            string
	Kind          string
	State         string
	Rev           int
	CreatedAt     time.Time
	Actions       LiveRecordingActions
	Title         string
	Subtitle      string
	ChannelID     int64 // 0 = the channel was deleted
	ChannelName   string
	ChannelNumber int // 0 = none
	Start, End    time.Time
	PreMinutes    int
	PostMinutes   int
	UntilStopped  bool
	Bytes         int64
	ExpectedBytes *int64 // nil = unknown bitrate
	Progress      *LiveRecordingProgress
	Retention     LiveRecordingRetention
	FailReason    string
	CancelReason  string
	Warnings      []string // LiveWarn* kinds
	MatchState    string
	AdjustedFrom  time.Time // the core start before the last EPG adjustment; zero = none
	ImageKey      string    // the stored programme image (epg_images.url_sha256); empty = none
	FilesMissing  bool
	// OutOfStreamTracks are tracks of the source outside the transport stream that were not
	// recorded (U-16, E-28-44 (a), interpretation Z-17).
	OutOfStreamTracks []LiveOutOfStreamTrack
	// Stage 6: the rule of a row of kind rule (empty when the rule was ended), its kind and name;
	// EpisodeReliable for a row of a series (nil for the other kinds, 09 7.2).
	RuleID          string
	RuleKind        string
	RuleName        string
	EpisodeReliable *bool
	// ProgrammeRef is the programme the row was planned from or last matched to (07 3.10, 09 6.2),
	// for «Zur Sendung» (14 LS-11); empty without one.
	ProgrammeRef string
}

// LiveOutOfStreamTrack is a track a source delivers outside the transport stream (an own subtitle
// list of an HLS source, U-16). Only subtitles are recognised (X-7).
type LiveOutOfStreamTrack struct {
	Kind     string // subtitles
	Language string
}

// LiveRecordingGap is a gap of a recording; a zero To is a running gap.
type LiveRecordingGap struct {
	From, To time.Time
	Reason   string
}

// LiveRecording is the detail of a recording (LS-09).
type LiveRecording struct {
	LiveRecordingBrief
	Description    string
	Gaps           []LiveRecordingGap
	Audio          []LiveTrack
	Subtitles      []LiveTrack
	SourceSwitches []time.Time // times only, never a source name
	Candidates     []LiveProgrammeBrief
	// OwnedBy names the owning profile for the primary profile looking at a profile with an age
	// limit (LS-14); nil otherwise.
	OwnedBy *LiveRecordingOwner
}

// LiveRecordingOwner is the profile a recording of another profile belongs to.
type LiveRecordingOwner struct {
	ProfileID   int64
	ProfileName string
}

// LiveRecordingQuery holds the parameters of listLiveRecordings. ProfileID 0 = the own; another one
// only for the primary profile and a profile with an age limit (07 4.3), otherwise not found.
type LiveRecordingQuery struct {
	View      string
	States    []string
	Kinds     []string
	RuleID    string // stage 6: one own rule; another, unknown or foreign rule is not found
	ProfileID int64
	Q         string
	Sort      string
	Offset    int
	Limit     int
}

// LiveRecordingCounts are the numbers of the filter bar of LS-08.
type LiveRecordingCounts struct {
	All, Recording, Completed, Incomplete, Failed int
}

// LiveRecordingPage is one page of recordings; Series are the stacks of the own rules (LS-08,
// stage 6).
type LiveRecordingPage struct {
	Items  []LiveRecordingBrief
	Total  int
	Offset int
	Counts LiveRecordingCounts
	Series []LiveRecordingSeries
}

// LiveRecordingSeries is the stack of the recordings of one rule (LS-08 «Tatort · 6 Folgen»).
type LiveRecordingSeries struct {
	RuleID string
	Title  string
	Count  int
	// Bytes of the recordings together, the core start of the newest one with data, the finished ones
	// never watched (nil for the primary profile looking at another profile, LS-14), the incomplete
	// ones, «Behalte die letzten N» of the rule (0: all) and the channel and picture of the newest one
	// (14 3.8).
	Bytes           int64
	LatestStart     time.Time
	NewCount        *int
	IncompleteCount int
	KeepLast        int
	ChannelID       int64
	ChannelName     string
	ChannelNumber   int
	ImageKey        string
	// LogoHash of the channel as LiveChannel has it (visible, a stored logo); "" without.
	LogoHash string
}

// LiveRecordingCreate is the request of createLiveRecording and previewLiveRecording. Instant and
// manual name the channel, single the programme. PreMinutes and PostMinutes nil take the default
// of the administration for single and instant and 0 for manual (interpretation Z-7);
// RetentionDays nil = «bis ich lösche».
type LiveRecordingCreate struct {
	Kind          string
	ChannelID     int64
	ProgrammeRef  string
	Until         string // instant: LiveUntilProgrammeEnd, LiveUntilStopped
	Start, End    time.Time
	Name          string
	PreMinutes    *int
	PostMinutes   *int
	RetentionDays *int
}

// LiveWarning is a warning of an appointment (11 4).
type LiveWarning struct {
	Kind             string
	Severity         string
	RecordingIDs     []string
	FreeBytes        *int64
	NeededBytes      *int64
	OtherRecordingID string
}

// LiveRecordingDefaults are the defaults of the administration at the time of the request.
type LiveRecordingDefaults struct {
	PreMinutes, PostMinutes int
	RetentionDays           int // 0 = «bis ich lösche»
}

// LiveRecordingPreview is the answer of previewLiveRecording: the times with pre- and post-roll,
// the expected size (nil = unknown bitrate) and the warnings.
type LiveRecordingPreview struct {
	Start, End    time.Time
	StartsNow     bool
	ExpectedBytes *int64
	Warnings      []LiveWarning
	Defaults      LiveRecordingDefaults
}

// LiveRecordingCreated is the answer of createLiveRecording; Created is false when the same
// recording existed already (RD-10, 200 instead of 201).
type LiveRecordingCreated struct {
	Recording LiveRecording
	Warnings  []LiveWarning
	Created   bool
}

// LiveRecordingUpdate changes a recording; nil fields are unchanged. RetentionDays 0 = «bis ich
// lösche». Rev, when set, must be the row's rev (LiveRecordingConflictError changed otherwise).
type LiveRecordingUpdate struct {
	PreMinutes, PostMinutes *int
	Start, End              *time.Time
	ChannelID               *int64
	Rev                     *int
	RetentionDays           *int
	Keep                    *bool
	ExtendToProgrammeEnd    bool
	Acknowledge             []string
	ChooseCandidate         string
}

// LiveRecordingUsage is the storage of the account as the profile sees it: the own recordings,
// the sum of the other profiles (no names, 14 3.8) and what is left of the quota.
type LiveRecordingUsage struct {
	QuotaBytes, OwnBytes, OtherProfilesBytes, FreeBytes int64
	ScheduledBytes                                      *int64 // forecast of the own appointments
}

// LiveRecordingSkipped is a recording deleteLiveRecordings did not delete: not_found (also for a
// foreign one) or running.
type LiveRecordingSkipped struct {
	ID, Reason string
}

// LiveRecordingsDeleted is the answer of deleteLiveRecordings.
type LiveRecordingsDeleted struct {
	Deleted int
	Skipped []LiveRecordingSkipped
}

// LiveRecordingWarnings are the warnings of one appointment (LS-12).
type LiveRecordingWarnings struct {
	Recording LiveRecordingBrief
	Warnings  []LiveWarning
}

// LiveProfileRecordings is one profile with an age limit in the overview of the primary profile
// (LS-14): numbers only. Scheduled and Rules (stage 6) are nil without the own «Live-TV» of the
// primary profile.
type LiveProfileRecordings struct {
	ProfileID int64
	Name      string
	Accent    string
	Count     int
	Bytes     int64
	Scheduled *int
	Rules     *int
}

// ProfileLiveUsage is the number and the size of the recordings of a profile for the dialog that
// deletes it (DR-04): no titles.
type ProfileLiveUsage struct {
	Recordings int
	Bytes      int64
}

// LiveRecordingConfig is the recording section of the settings (LA-14, 07 3.1).
// RetentionSuggestionDays 0 = «bis ich lösche»; MaxConcurrent 0 = no limit (E-28-49 (B)).
type LiveRecordingConfig struct {
	PreMinutes, PostMinutes int
	RetentionSuggestionDays int
	InstantMaxHours         int
	FollowEPG               bool
	WarmupSeconds           int
	MaxConcurrent           int
	DefaultQuotaBytes       int64
	ServerTimeZone          string
}

// LiveRecordingConfigUpdate changes the recording section; nil fields are unchanged.
type LiveRecordingConfigUpdate struct {
	PreMinutes, PostMinutes, RetentionSuggestionDays, InstantMaxHours, WarmupSeconds, MaxConcurrent *int
	FollowEPG                                                                                       *bool
	DefaultQuotaBytes                                                                               *int64
}

// LiveUpdateImpact is what an update would interrupt (04 14.8, LA-27).
type LiveUpdateImpact struct {
	Running, StartingWithin15Min int
}

// LiveOverviewRecordings are the recording numbers of the overview (LA-01).
type LiveOverviewRecordings struct {
	Running, Scheduled int
}

// LiveStorageAccount is the use of one account in the location «Aufnahmen» (LA-16): sums only, no
// titles, profiles or channels (07 5.1).
type LiveStorageAccount struct {
	AccountID       int64
	Email           string
	QuotaBytes      int64
	UsedBytes       int64
	Recordings      int
	Forecast7dBytes int64
	State           string // LiveQuotaOK, LiveQuotaHigh, LiveQuotaFull
}

// LiveOrphanRecordingsDeleted is what deleteLiveOrphanRecordingFiles removed.
type LiveOrphanRecordingsDeleted struct {
	Files int
	Bytes int64
}

// LiveRecordOf decides the right «Aufnahmen» (07 4.2): effective only with the right «Live-TV»
// and the switch «Aufnahmen» of the account and of the profile.
func LiveRecordOf(accountTV, profileTV, accountRecord, profileRecord bool) bool {
	return LiveRightsOf(accountTV, profileTV).TV && accountRecord && profileRecord
}

// MaxLiveManualRecording is the longest manual recording (interpretation Z-9, 17 AK-L-132).
const MaxLiveManualRecording = 24 * time.Hour

// Validate checks the shape of a create or preview request (08 3.5): the fields of its kind and no
// field of another kind, the ranges of pre- and post-roll and the retention. The service calls it
// after the right and before it resolves channel or programme (08 3.1: the right comes first).
func (c LiveRecordingCreate) Validate() error {
	var v *ValidationError
	notAllowed := func(set bool, field string) {
		if set {
			v = v.Add(field, "not_allowed")
		}
	}
	switch c.Kind {
	case LiveRecordingInstant:
		if c.ChannelID <= 0 {
			v = v.Add("channelId", "required")
		}
		if c.Until != "" && c.Until != LiveUntilProgrammeEnd && c.Until != LiveUntilStopped {
			v = v.Add("until", "invalid_value")
		}
		notAllowed(c.ProgrammeRef != "", "programmeRef")
		notAllowed(!c.Start.IsZero(), "start")
		notAllowed(!c.End.IsZero(), "end")
		notAllowed(c.Name != "", "name")
	case LiveRecordingSingle:
		if c.ProgrammeRef == "" {
			v = v.Add("programmeRef", "required")
		}
		notAllowed(c.ChannelID != 0, "channelId")
		notAllowed(c.Until != "", "until")
		notAllowed(!c.Start.IsZero(), "start")
		notAllowed(!c.End.IsZero(), "end")
		notAllowed(c.Name != "", "name")
	case LiveRecordingManual:
		if c.ChannelID <= 0 {
			v = v.Add("channelId", "required")
		}
		switch {
		case c.Start.IsZero():
			v = v.Add("start", "required")
		case c.End.IsZero():
			v = v.Add("end", "required")
		case !c.End.After(c.Start):
			v = v.Add("end", "before_start")
		case c.End.Sub(c.Start) > MaxLiveManualRecording:
			v = v.Add("end", "too_long")
		}
		if c.Name == "" {
			v = v.Add("name", "required")
		} else if len([]rune(c.Name)) > 200 {
			v = v.Add("name", "too_long")
		}
		notAllowed(c.ProgrammeRef != "", "programmeRef")
		notAllowed(c.Until != "", "until")
	default:
		v = v.Add("kind", "invalid_value")
	}
	if c.PreMinutes != nil && (*c.PreMinutes < 0 || *c.PreMinutes > 30) {
		v = v.Add("preMinutes", "out_of_range")
	}
	if c.PostMinutes != nil && (*c.PostMinutes < 0 || *c.PostMinutes > 60) {
		v = v.Add("postMinutes", "out_of_range")
	}
	if d := c.RetentionDays; d != nil && *d != 0 && !slices.Contains(LiveRetentionChoices, *d) {
		v = v.Add("retentionDays", "invalid_value")
	}
	if v != nil {
		return v
	}
	return nil
}
