package dvr

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The values of 11-dvr.md 5.3, 5.4 and architecture 14.5.
const (
	// BlockSize is the size of one write: 1 MiB in whole packets, so the readable end of an open
	// part is a packet boundary.
	BlockSize = 1 << 20 / mpegts.PacketSize * mpegts.PacketSize
	// MaxBacklog is the most a writer holds in memory; BacklogTime bounds it further at the
	// stored bitrate of the channel (the smaller counts).
	MaxBacklog  = 64 << 20
	BacklogTime = 60 * time.Second
	// MinBacklog is the least part of each running writer in the byte budget: neither a transcode
	// nor a session buffer takes it (11 5.3), and no recording fails at its start for the budget.
	MinBacklog = 16 << 20
	// SyncEvery is the distance of two fdatasync of a part; the saved stand goes to the database
	// after each.
	SyncEvery = 10 * time.Second
	// StorageRetry is how often a recording in a gap of its location checks it again (11 5.4).
	StorageRetry = 30 * time.Second
	// StorageFullRetry is how often a recording in a gap for a full disk checks the room again
	// (eighth addendum to question 37, 1 December 2026: every second during the gap, AK-L-027 (b)).
	StorageFullRetry = time.Second
	// MaxPart is the highest part number (live_recording_parts.seq).
	MaxPart = 999999
)

// States of a recording (live_recordings.state, 11 3.6).
const (
	StateScheduled    = "scheduled"
	StateSuspended    = "suspended"
	StateWaiting      = "waiting"
	StateRecording    = "recording"
	StateRecordingGap = "recording_gap"
	StateCompleted    = "completed"
	StateIncomplete   = "incomplete"
	StateFailed       = "failed"
	StateCancelled    = "cancelled"
	StateDeleting     = "deleting"
)

// Kinds of a recording (live_recordings.kind).
const (
	KindInstant = "instant"
	KindSingle  = "single"
	KindManual  = "manual"
	// KindRule is an appointment a rule created (stage 6): rule_id and rule_key are set, the key
	// only with this kind (07 3.9).
	KindRule = "rule"
)

// States of a part (live_recording_parts.state).
const (
	PartOpen    = "open"    // being written, or the server stopped while it was
	PartClosed  = "closed"  // complete; its length and index are final
	PartHung    = "hung"    // a write call on it has not returned (11 5.4)
	PartMissing = "missing" // its file is gone (after a restore, 10.6)
)

// Reason is the reason of a gap, of a failed or of a cancelled recording (07 3.9). Each column
// takes only its own values.
type Reason string

// Reasons of a gap (live_recording_gaps.reason).
const (
	GapSourceInterrupted Reason = "source_interrupted" // the same source broke off and came back
	GapSourceSwitched    Reason = "source_switched"    // the stream changed to another source entry
	GapSourceUnreachable Reason = "source_unreachable" // no data from the source (also before the first keyframe)
	GapSourceEncrypted   Reason = "source_encrypted"
	GapStorageFull       Reason = "storage_full"
	GapStorageMissing    Reason = "storage_missing"
	GapDiskTooSlow       Reason = "disk_too_slow" // the backlog ran full, the reader was overtaken
	GapServerNotRunning  Reason = "server_not_running"
	GapStoppedByAdmin    Reason = "stopped_by_admin" // LA-12 «Beenden»: the stream reconnects
	GapChannelDisabled   Reason = "channel_disabled" // «sofort beenden» after disabling (T-29)
	GapSourceRemoved     Reason = "source_removed"
)

// Reasons of a failed recording (live_recordings.fail_reason).
const (
	FailQuotaFull          Reason = "quota_full"
	FailServerBusy         Reason = "server_busy"
	FailChannelUnavailable Reason = "channel_unavailable"
	FailSourceUnreachable  Reason = "source_unreachable"
	FailSourceRejected     Reason = "source_rejected"
	FailSourceEncrypted    Reason = "source_encrypted"
	FailStorageFull        Reason = "storage_full"
	FailStorageMissing     Reason = "storage_missing"
	FailServerNotRunning   Reason = "server_not_running"
)

// Reasons of a cancelled recording (live_recordings.cancel_reason).
const (
	CancelProfile        Reason = "profile"
	CancelRightRevoked   Reason = "right_revoked"
	CancelChannelDeleted Reason = "channel_deleted"
	CancelMerged         Reason = "merged"
	// CancelSkipped is an appointment of a rule the profile left out (stage 6): the row stays until
	// the end of its appointment, so expand does not create it again (07 3.9, W-17).
	CancelSkipped Reason = "skipped"
)

// Errors of the package and of its seams.
var (
	// ErrStorageFull: the reserve of the location (or its limit «insgesamt höchstens») leaves no
	// room, or the disk is full.
	ErrStorageFull = errors.New("dvr: storage full")
	// ErrStorageMissing: there is no location «Aufnahmen» (interpretation Z-3), or it is missing,
	// unwritable, read only, carries another marker or file system, or does not answer.
	ErrStorageMissing = errors.New("dvr: storage missing")
	// ErrClosed: the writer, the stream or the recorder ended.
	ErrClosed = errors.New("dvr: closed")
	// ErrNotFound: no such recording or part.
	ErrNotFound = errors.New("dvr: not found")

	// The errors of Streams.Hold: why the stream cannot start for the recording (11 3.3a). They
	// become the fail reason of a recording that never got data (FailReasonOf).
	ErrServerBusy         = errors.New("dvr: server busy")
	ErrSourceRejected     = errors.New("dvr: source rejects a further connection")
	ErrChannelUnavailable = errors.New("dvr: channel unavailable")
	ErrSourceUnreachable  = errors.New("dvr: source unreachable")
	ErrSourceEncrypted    = errors.New("dvr: source encrypted")
)

// FailReasonOf maps an error of the seams to the fail reason of a recording: one of the errors
// above, and FailSourceUnreachable for any other.
func FailReasonOf(err error) Reason {
	switch {
	case errors.Is(err, ErrStorageFull):
		return FailStorageFull
	case errors.Is(err, ErrStorageMissing):
		return FailStorageMissing
	case errors.Is(err, ErrServerBusy):
		return FailServerBusy
	case errors.Is(err, ErrSourceRejected):
		return FailSourceRejected
	case errors.Is(err, ErrChannelUnavailable):
		return FailChannelUnavailable
	case errors.Is(err, ErrSourceEncrypted):
		return FailSourceEncrypted
	default:
		return FailSourceUnreachable
	}
}

// Recording is a row of live_recordings as the planner and the writer see it (07 3.9). Times are
// UTC; a zero CoreEnd is «bis ich stoppe» of an instant recording, which MaxEnd bounds.
type Recording struct {
	ID              string
	Kind            string
	ProfileID       int64
	AccountID       int64
	OwnerAgeLimited bool
	ChannelID       int64 // 0: the channel was deleted
	ChannelName     string
	ChannelNumber   int    // 0: none
	RuleID          string // the rule of a KindRule appointment; "": none, or the rule ended with «keep»
	RuleKey         string // the key of a KindRule appointment (RD-09); "" for the other kinds
	Rev             int64
	CoreStart       time.Time
	CoreEnd         time.Time
	MaxEnd          time.Time
	PreMinutes      int
	PostMinutes     int
	Title           string
	State           string
	FailReason      Reason
	CancelReason    Reason
	ExpectedBytes   int64 // 0: unknown
	Bytes           int64
	FilesMissing    bool
	RetentionDays   int // 0: «bis ich lösche»
	Keep            bool
	CreatedAt       time.Time
	StartedAt       time.Time
	EndedAt         time.Time
}

// WriteStart is the start of writing: the core start minus the pre-roll (11 3.3).
func (r Recording) WriteStart() time.Time {
	return r.CoreStart.Add(-time.Duration(r.PreMinutes) * time.Minute)
}

// WriteEnd is the end of writing: the core end plus the post-roll, or MaxEnd for «bis ich
// stoppe».
func (r Recording) WriteEnd() time.Time {
	if r.CoreEnd.IsZero() {
		return r.MaxEnd
	}
	return r.CoreEnd.Add(time.Duration(r.PostMinutes) * time.Minute)
}

// Part is a row of live_recording_parts: one TS file and its index (11 5.2). Its path follows
// from the location, the recording and the number: <location>/<recording>/<seq:06>.ts and .idx.
type Part struct {
	RecordingID string
	Seq         int
	StorageID   int64
	StreamID    int64 // the source entry (live_channel_streams.id); 0: unknown or gone
	StartedAt   time.Time
	EndedAt     time.Time // zero while open
	FirstPTS    int64     // unfolded 90-kHz time of its first keyframe
	LastPTS     int64
	Bytes       int64 // the saved stand: synced to the disk
	DataErrors  int64 // continuity errors and packets flagged with errors by the source (11 5.5)
	Params      PartParams
	State       string
}

// PartParams are the parameters of the section a part holds (live_recording_parts.params, JSON):
// the stream parameters the playback decides on (LTV-020.22) and the tracks of the source outside
// the TS that are not in the part (U-16, interpretation Z-17).
type PartParams struct {
	Stream      *model.LiveStreamParams `json:"stream,omitempty"`
	OutOfStream []Track                 `json:"outOfStream,omitempty"`
}

// Track is a track a source delivers outside the TS (an own subtitle list of an HLS source):
// not recorded, shown as missing (E-28-44 (a)). Kind is subtitles (X-7: an own audio list the
// receiver refuses already).
type Track struct {
	Kind     string `json:"kind"`
	Language string `json:"language,omitempty"`
}

// Gap is a row of live_recording_gaps: a time without data with its reason, after part
// AfterPart (0: before the first). A zero EndedAt is a gap that runs.
type Gap struct {
	RecordingID string
	Seq         int
	StartedAt   time.Time
	EndedAt     time.Time
	Reason      Reason
	AfterPart   int
}

// Place is a storage location «Aufnahmen» as a recording uses it. Every part keeps the place it
// was written on; a running recording writes its parts to the end at the place it started on, a
// new one goes to the location in use (10.5, E-28-51 (A)).
type Place struct {
	ID   int64      // the row of live_storage
	Root paths.Root // the folder
}

// Space is the role recordings of the storage locations (package storage fulfils it, P3). Its
// methods may be called from any goroutine and come back within a bounded time.
type Space interface {
	// Place returns the location in use for new recordings, or an error wrapping
	// ErrStorageMissing while there is none (Z-3) or it is missing, unwritable or does not answer.
	Place() (Place, error)
	// Lookup returns the place of the row id, also of a location that is read only now (its
	// recordings play and are deleted there). The error wraps ErrNotFound for an unknown row and
	// ErrStorageMissing for a location that is missing.
	Lookup(id int64) (Place, error)
	// OpenRoot checks marker, file system and mount of p and returns its folder opened in the same
	// step: every file of a part is created relative to it, so a share that went away afterwards
	// gives errors instead of writing into the empty mount point (10.3). In sandbox mode only a
	// place below the cache opens (interpretation Z-2). The error wraps ErrStorageMissing.
	OpenRoot(p Place) (*os.Root, error)
	// Room checks p before need more bytes: marker, file system, the reserve max(20 GB, 5 %) of the
	// volume and the limit «insgesamt höchstens» of the location. The error is nil or wraps
	// ErrStorageFull or ErrStorageMissing.
	Room(p Place, need int64) error
	// Failed reports a write error on p: the location takes its health (full on ENOSPC, missing or
	// unwritable otherwise) and the administrators get the notice «Speicher».
	Failed(p Place, err error)
}

// Streams is the stream management of package live for recordings (P6 fulfils it in
// recording_holds.go). A recording is a consumer («Abnehmer»): its hold «Aufnahme» starts the
// stream at once and without staggering, ranks above durable channels without consumers and never
// ends a running playback or recording (11 3.3a, T-17, T-19).
type Streams interface {
	// Hold sets the hold «Aufnahme» of the recording on the channel. It returns once the hold is
	// set, not once the stream runs; the error wraps ErrServerBusy, ErrSourceRejected,
	// ErrChannelUnavailable, ErrSourceUnreachable or ErrSourceEncrypted.
	Hold(ctx context.Context, recordingID string, channelID int64) (Stream, error)
	// Reserve keeps the place of the recording on the channel from 2 minutes before its start
	// (E-28-40 (a), interpretation Z-5) until release is called or the hold is set.
	Reserve(recordingID string, channelID int64) (release func())
}

// Stream is the hold «Aufnahme» of one recording on its channel.
type Stream interface {
	// Reader returns a new reader at the ring of the stream. It waits while the stream has no
	// ring (it connects, or starts anew after an end of its source) and fails with ErrClosed once
	// the hold ended. The caller closes the reader.
	Reader(ctx context.Context) (*hub.Reader, error)
	// Params are the parameters of the stream now: the source entry, the stream parameters, the
	// measured bitrate and the tracks outside the TS.
	Params() StreamParams
	// Events reports what the ring does not show: outages of the source and switches to another
	// source entry. The channel is never closed; events that find it full are dropped, so read it
	// at all times.
	Events() <-chan Event
	// Done is closed when the hold ended from the server's side; End says why.
	Done() <-chan struct{}
	// End is the reason of an ended hold: GapChannelDisabled («sofort beenden»), GapSourceRemoved
	// (no source entry is left), and "" when the server shuts down.
	End() Reason
	// Release lets go of the hold, at once and without grace (T-17: no grace after a recording).
	// It is idempotent.
	Release()
}

// StreamParams are the parameters of a stream.
type StreamParams struct {
	StreamID    int64 // the source entry in use (live_channel_streams.id); 0: unknown
	Stream      *model.LiveStreamParams
	Bitrate     int64 // measured, bit/s; 0: unknown
	OutOfStream []Track
}

// EventKind is the kind of an Event.
type EventKind uint8

// The kinds of events.
const (
	// EventOutage: the source stopped delivering at At, for Reason (GapSourceInterrupted,
	// GapSourceUnreachable, GapSourceEncrypted, GapSourceRemoved, GapStoppedByAdmin). The gap runs
	// until data comes again.
	EventOutage EventKind = iota + 1
	// EventSwitched: from At the stream runs on another source entry (Params().StreamID). The next
	// keyframe starts a new part, the time without data is a gap GapSourceSwitched.
	EventSwitched
)

// Event is something that happened to the stream of a recording.
type Event struct {
	Kind   EventKind
	At     time.Time
	Reason Reason
}

// Budget is the byte budget of the live service (P6 fulfils it in admission.go).
type Budget interface {
	// Join reserves the least part (MinBacklog) of one running writer until leave is called. It
	// never refuses; when not even the least parts fit, the administration shows «Byte-Budget
	// knapp: Aufnahmen ohne Reserve» (13 8.2).
	Join() (leave func())
	// TakeBacklog reserves n bytes beyond the least part from the rest of the budget; false
	// leaves them unreserved, and the writer drops them.
	TakeBacklog(n int64) bool
	// GiveBacklog returns n bytes taken before.
	GiveBacklog(n int64)
}

// Clock is the clock of the planner and the writers: the wall clock in UTC, which may jump (NTP,
// a clock set by hand), and the monotonic one, which never does (11 3.2).
type Clock interface {
	Now() time.Time
	// Mono is the monotonic time since an arbitrary start.
	Mono() time.Duration
	// AfterFunc calls f in a goroutine of its own after d on the monotonic clock; stop reports
	// whether it stopped f from running.
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

// SystemClock is the clock of the system.
func SystemClock() Clock { return systemClock{start: time.Now()} }

type systemClock struct{ start time.Time }

func (systemClock) Now() time.Time        { return time.Now().UTC() }
func (c systemClock) Mono() time.Duration { return time.Since(c.start) }
func (systemClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// NoteKind is the kind of a message about a recording (11 11, U-14): the kinds of the bell
// (notifications.kind) and, for done and failed, the events of the channels of the account.
type NoteKind string

// The kinds of messages.
const (
	NoteDone            NoteKind = "live_recording_done"
	NoteIncomplete      NoteKind = "live_recording_incomplete"
	NoteFailed          NoteKind = "live_recording_failed"
	NoteRejected        NoteKind = "live_recording_rejected"
	NoteQuotaRejected   NoteKind = "live_quota_rejected_profile" // to the primary profile, RD-07
	NoteScheduleMoved   NoteKind = "live_schedule_moved"         // upsert on one entry (RD-25)
	NoteScheduleUnclear NoteKind = "live_schedule_unclear"
	NoteConflict        NoteKind = "live_schedule_conflict" // upsert on one entry (RD-25)
	NoteDeleted         NoteKind = "live_recording_deleted" // deleted by the primary profile
)

// Note is a message about a recording. Notifier decides what each receiver sees: the profile name
// first, the title and the channel only by its choice (SM-56), never for a profile with a PIN, and
// to the primary profile no title, channel or time (RD-07).
type Note struct {
	Kind          NoteKind
	RecordingID   string
	AccountID     int64
	ProfileID     int64 // the profile the recording belongs to
	ChannelID     int64
	ChannelName   string
	Title         string
	Start         time.Time // the core start
	PreviousStart time.Time // NoteScheduleMoved: the start before
	Reason        Reason    // NoteFailed, NoteRejected, NoteIncomplete: the fail reason or the first gap's
}

// Notifier writes the messages of the recordings (package notify fulfils it, P9): the bell of the
// profile, and the channels of the account as the kind says. Each is idempotent per recording and
// kind; an error means nothing was stored.
type Notifier interface {
	LiveRecording(ctx context.Context, n Note) error
}

// Job starts the writer of a recording (Recorder.Start; the planner calls it at the start of
// writing, after the hold is set).
type Job struct {
	RecordingID string
	Stream      Stream
	// PlaceID is the location the recording wrote to before (after a restart); 0 takes the
	// location in use. A running recording never moves (10.5).
	PlaceID int64
	// From: when the first keyframe arrives after From, the time in between is a gap FromReason
	// (GapSourceUnreachable when empty): the start of writing, a missed start or the saved stand
	// before a restart (GapServerNotRunning, 3.7).
	From       time.Time
	FromReason Reason
}

// Result is what a writer left once it stopped.
type Result struct {
	Parts int   // parts with data
	Bytes int64 // the sum of their saved stands
	Gaps  int
	// Reason is the reason of the last gap, and for a recording without parts why it got no
	// data: the planner takes it as the fail reason.
	Reason Reason
}

// Recovered is a recording that was running when the server stopped (Recorder.Recover): its open
// parts are closed, and From is the saved stand from which the gap GapServerNotRunning runs.
type Recovered struct {
	RecordingID string
	PlaceID     int64 // the location of its last part; 0: none
	From        time.Time
	Parts       int
}

// Segment is a segment of a recording for the playback (11 6.2): a byte range of one part from a
// keyframe, at least spool.MinDuration long, never across a part. Read puts PAT and PMT before it.
type Segment struct {
	Part     int
	Offset   int64
	Length   int64
	PTS      int64     // unfolded 90-kHz time of its keyframe
	At       time.Time // arrival of the keyframe (EXT-X-PROGRAM-DATE-TIME)
	Duration time.Duration
	// Discontinuity: it starts a part, follows a discontinuity of the source or a wrap of the
	// 33-bit time (EXT-X-DISCONTINUITY).
	Discontinuity bool
	Open          bool // an open entry point
}

// Listing is the playlist of a recording: complete once it has ended (EXT-X-ENDLIST), growing
// while it runs.
type Listing struct {
	Segments []Segment
	Target   int // the target duration in seconds
	Complete bool
}
