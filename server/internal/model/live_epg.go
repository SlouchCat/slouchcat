package model

import (
	"errors"
	"time"
)

// The programme guide of live TV (concept 28 stage 2, contract 1.49.0, 09): programmes for the
// viewers, their reminders and the EPG sources and mappings of the administration. Programmes are
// no titles: they never reach items, and no age rating applies to them (LTV-015).

var (
	// ErrLiveNoEPG: the action needs programme data the channel does not have (422 live_no_epg,
	// 03 DR-09).
	ErrLiveNoEPG = errors.New("live: no programme data")
	// ErrLiveProgrammePast: the programme is over (422 live_programme_past).
	ErrLiveProgrammePast = errors.New("live: programme is over")
	// ErrLiveEPGRebuilding: the programme data are rebuilt after a change of their version (503
	// live_epg_rebuilding, 09 3.6); the channels keep playing.
	ErrLiveEPGRebuilding = errors.New("live: programme data rebuilding")
)

// MaxLiveXMLTVUploadBytes caps an uploaded XMLTV file as it is, packed or not (uploadLiveFile kind
// xmltv, 09 12).
const MaxLiveXMLTVUploadBytes = 1 << 30

// MaxLiveOpenReminders caps the open reminders of a profile (09 10.1).
const MaxLiveOpenReminders = 200

// LiveProgrammeBrief is a programme in a list. Ref is the LiveProgrammeRef; a zero Stop is an
// unknown end; Flags are the contract's LiveProgrammeFlag values.
type LiveProgrammeBrief struct {
	Ref         string
	Title       string
	Subtitle    string
	Start, Stop time.Time
	Flags       []string
}

// LiveProgrammeCard is a programme with its channel (rows of the start page, search hits, further
// airings). ImageKey is the content key of a stored programme image; empty = none.
type LiveProgrammeCard struct {
	LiveProgrammeBrief
	Channel  LiveChannel
	Genres   []string
	ImageKey string
}

// LiveEpisode is season and episode as the source names them (09 7.1); 0 = absent.
type LiveEpisode struct {
	Season, Number int
	Onscreen       string
	Reliable       bool
}

// LiveProgramme is the details of a programme (LS-06). State is past, live or upcoming; CanWatch
// and CanRemind are the server's decision (rule 12); ReminderID is the open reminder of the
// active profile.
type LiveProgramme struct {
	LiveProgrammeBrief
	Channel     LiveChannel
	Description string
	Genres      []string
	Episode     *LiveEpisode
	Year        int // 0 = absent
	ImageKey    string
	EPGAsOf     time.Time // the last successful import of its source; zero = absent
	EPGStale    bool
	State       string
	CanWatch    bool
	CanRemind   bool
	ReminderID  string
	MoreAirings []LiveProgrammeCard
	// Stage 5 (contract 1.52.0): CanRecord is the server's decision on «Aufnehmen» (rule 12),
	// RecordingID and RecordingState the recording of the active profile of this programme.
	CanRecord      bool
	RecordingID    string
	RecordingState string
	// Stage 6 (contract 1.53.0): CanRecordSeries is the server's decision on «Serie aufnehmen»
	// (rule 12, interpretation Z-19), RuleID the own rule that plans this programme.
	CanRecordSeries bool
	RuleID          string
}

// LiveGuideQuery is a request of getLiveGuide: the window and one page of the channels of the
// filter.
type LiveGuideQuery struct {
	From, To      time.Time
	Favorites     bool
	Groups        []int64
	Offset, Limit int
}

// LiveGuideRow is one channel of the guide with its programmes in the window.
type LiveGuideRow struct {
	Channel    LiveChannel
	Programmes []LiveProgrammeBrief
	EPGAsOf    time.Time
	EPGStale   bool
}

// LiveGuide is one page of the programme guide.
type LiveGuide struct {
	From, To      time.Time
	Rows          []LiveGuideRow
	Total, Offset int
}

// LiveDayEntry is a programme of the day, or a gap (Programme nil, GapFrom and GapTo set).
type LiveDayEntry struct {
	Programme      *LiveProgrammeBrief
	GapFrom, GapTo time.Time
}

// LiveDayProgramme is the programme of a channel on one day in the time zone TZ (LS-15).
type LiveDayProgramme struct {
	Channel  LiveChannel
	Day      string // YYYY-MM-DD
	TZ       string
	HasEPG   bool
	Entries  []LiveDayEntry
	EPGAsOf  time.Time
	EPGStale bool
}

// LiveProgrammeSearch is a request of searchLiveProgrammes. When is now, today, tomorrow or week
// (the default); TZ is the zone of the device, empty = the zone of the server.
type LiveProgrammeSearch struct {
	Q             string
	Genres        []string
	When          string
	TZ            string
	Favorites     bool
	Groups        []int64
	Offset, Limit int
}

// LiveGenreCount is a genre with its number of programmes.
type LiveGenreCount struct {
	Name  string
	Count int
}

// LiveProgrammeSearchPage is one page of searchLiveProgrammes.
type LiveProgrammeSearchPage struct {
	Items              []LiveProgrammeCard
	Total, Offset      int
	Genres             []LiveGenreCount
	MissingEPGChannels int
}

// LiveReminder is a reminder of the active profile (07 3.6). State is planned, sent, missed,
// cancelled or dropped; MatchState exact, moved_auto, ambiguous or missing.
type LiveReminder struct {
	ID          string
	LeadMinutes int
	RemindAt    time.Time
	State       string
	MatchState  string
	Programme   LiveProgrammeBrief
	Channel     LiveChannel
}

// LiveReminderPage is one page of listLiveReminders.
type LiveReminderPage struct {
	Items         []LiveReminder
	Total, Offset int
}

// NotificationLive is the live TV part of an inbox entry of a kind live_* (07 3.11): the
// reminder Ref and the programme as the entry was written; zero fields are absent.
type NotificationLive struct {
	Ref         string
	Title       string
	ChannelID   int64
	ChannelName string
	At          time.Time
	PreviousAt  time.Time
	LeadMinutes *int
	Reason      string // missing, moved; for a recording its fail, cancel or gap reason
	// ProfileName names the profile of an entry of the primary profile about another profile
	// (live_quota_rejected_profile, stage 5); empty otherwise.
	ProfileName string
	// Count is the number of cancelled appointments of live_channel_gone (the channel was deleted;
	// eighth amendment to question 37); 0 otherwise.
	Count int
}

// LiveNotifyTitles is the switch of the active profile for titles in reminders outside the bell
// (SM-56): Enabled is the stored value, PINLocked says it never takes effect (a profile with a PIN).
type LiveNotifyTitles struct {
	Enabled, PINLocked bool
}

// LiveEPGProgrammePreview is a programme as a check in the administration.
type LiveEPGProgrammePreview struct {
	Title       string
	Start, Stop time.Time // a zero Stop is an unknown end
}

// LiveEPGSource is an EPG source without its address (T-28). EveryMinutes is nil for a file and
// 0 for «only by hand».
type LiveEPGSource struct {
	ID                                        int64
	Kind                                      string // file, url, xtream
	Name                                      string
	Position                                  int
	Enabled                                   bool
	Site                                      string
	InputSourceID                             int64
	InputSourceName                           string
	FileMissing                               bool
	NaiveTZ                                   string
	ShiftMinutes                              int
	PreferredLanguage                         string
	EveryMinutes                              *int
	State, StateReason                        string
	LastSuccessAt, LastAttemptAt, NextFetchAt time.Time
	Until                                     time.Time
	Stale                                     bool
	Channels, Programmes, Mapped              int
	LocalTargets                              []LiveNetTarget
}

// LiveEPGSourceWrite creates or changes an EPG source; nil fields are unchanged. URL is write-only;
// AdminID is the calling administrator, to whom a confirmToken of a fixed target is bound.
type LiveEPGSourceWrite struct {
	Kind, Name        *string
	Enabled           *bool
	URL               *string
	OfferSourceID     *int64
	UploadID          *string
	InputSourceID     *int64
	NaiveTZ           *string
	ShiftMinutes      *int
	PreferredLanguage *string
	EveryMinutes      *int
	LocalTargets      *[]LiveNetTargetWrite
	AdminID           int64
}

// LiveEPGNowSample is «laut dieser Quelle läuft jetzt …» for one EPG channel of a test.
type LiveEPGNowSample struct {
	XMLTVID, DisplayName string
	Now                  *LiveEPGProgrammePreview
}

// LiveEPGSourceTest is the result of testLiveEpgSource (at most the first 5 MiB). Result is ok or
// error; Error a stable code of the contract.
type LiveEPGSourceTest struct {
	Result, Error        string
	ErrorOffset          *int64
	Compression          string // none, gzip, zip, bzip2; empty = not reached
	BytesRead            int64
	Truncated            bool
	Channels, Programmes int
	From, To             time.Time
	Offsets              []string
	NowSamples           []LiveEPGNowSample
	LocalHint            *LiveLocalHint
}

// LiveEPGHeld is why an import run was held back: no_programmes or shrunk (After instead of Before
// programmes).
type LiveEPGHeld struct {
	Kind          string
	Before, After *int
}

// LiveEPGImport is one import run of an EPG source (07 3.5). Counters count the rules of 09 4.
type LiveEPGImport struct {
	ID, EPGSourceID              int64
	Outcome                      string // running, ok, unchanged, failed, held
	StartedAt, FinishedAt        time.Time
	BytesPacked, BytesUnpacked   *int64
	ChannelsSeen, ProgrammesKept *int
	Counters                     map[string]int
	Error                        string
	ErrorOffset                  *int64
	Held                         *LiveEPGHeld
}

// LiveEPGSuggestion is a suggestion by name (rank 50 to 90, 09 5.1).
type LiveEPGSuggestion struct {
	EPGSourceID                      int64
	SourceName, XMLTVID, DisplayName string
	Rank                             int
}

// LiveEPGMappingState is the mapping of a channel to an EPG channel (09 5). Mode is auto,
// suggested, manual, missing, none or orphaned; Reason xtream_id, tvg_id, suggestion or admin;
// ShiftOrigin none, list or admin.
type LiveEPGMappingState struct {
	Mode, Reason                     string
	EPGSourceID                      int64
	SourceName, XMLTVID, DisplayName string
	ShiftMinutes                     int
	ShiftOrigin                      string
	OrphanedSince, Until             time.Time
	Preview                          []LiveEPGProgrammePreview
	Suggestions                      []LiveEPGSuggestion
}

// LiveEPGMapping is one row of LA-11.
type LiveEPGMapping struct {
	ChannelID     int64
	ChannelNumber int // 0 = none
	ChannelName   string
	Enabled       bool
	LogoHash      string
	LiveEPGMappingState
}

// LiveEPGMappingQuery filters listLiveEpgMappings; several modes combine with OR.
type LiveEPGMappingQuery struct {
	Modes         []string
	Q             string
	Offset, Limit int
}

// LiveEPGMappingCounts are the numbers per mode without the filter of the modes.
type LiveEPGMappingCounts struct {
	All, Auto, Suggested, Manual, Missing, None, Orphaned int
}

// LiveEPGMappingPage is one page of listLiveEpgMappings.
type LiveEPGMappingPage struct {
	Items         []LiveEPGMapping
	Total, Offset int
	Counts        LiveEPGMappingCounts
}

// LiveEPGMappingWrite sets a mapping by hand (Mode manual with EPGSourceID and XMLTVID) or
// «bewusst ohne» (Mode none).
type LiveEPGMappingWrite struct {
	Mode         string
	EPGSourceID  *int64
	XMLTVID      *string
	ShiftMinutes *int
}

// LiveEPGSuggestionAccept accepts the best suggestion of ChannelIDs, or with AllRank 90 every
// unique suggestion by name; exactly one of both.
type LiveEPGSuggestionAccept struct {
	ChannelIDs []int64
	AllRank    int
}

// LiveEPGAutoMappingResult is the answer of runLiveEpgAutoMapping.
type LiveEPGAutoMappingResult struct {
	Mapped, Remaining int
}

// LiveEPGChannel is an EPG channel of a source with its next two programmes.
type LiveEPGChannel struct {
	EPGSourceID                      int64
	SourceName, XMLTVID, DisplayName string
	Next                             []LiveEPGProgrammePreview
}

// LiveOverviewEPG is the card «Programmdaten» of LA-01.
type LiveOverviewEPG struct {
	AsOf, Until       time.Time // zero = absent
	Sources, Warnings int
}
