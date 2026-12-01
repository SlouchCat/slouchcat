package model

import "time"

// Personal timeshift of live TV (concept 28 stage 4, contract 1.51.0, 10-timeshift.md): a session
// buffer per tune of one profile, never shared, and the storage location «Timeshift» of the
// administration. The API knows only the role timeshift (W-6); recordings come with stage 5.

// States of a live session with a session buffer (LiveSessionState since stage 4, 10 13).
const (
	LiveStateShifted = "shifted" // the player is behind the live edge
	LiveStatePaused  = "paused"  // the player reported a pause
)

// Reasons of LiveTimeshift without a buffer (10 5, 10.3).
const (
	LiveTimeshiftNoRight        = "no_right"        // the effective right «Timeshift» is missing
	LiveTimeshiftDisabled       = "disabled"        // the buffer ended (write error, revocation of «Timeshift»)
	LiveTimeshiftStorageFull    = "storage_full"    // the cap or the reserve leaves no room (W-10)
	LiveTimeshiftStorageMissing = "storage_missing" // the location is missing, unwritable or another file system
)

// Heartbeat notices of stage 4 (LiveHeartbeat.notices). The client recognises «älteste Minute
// weggefallen» by windowStart (Z-3).
const (
	LiveNoticeTimeshiftShortened   = "timeshift_shortened"   // the cap shortened the own buffer
	LiveNoticeTimeshiftUnavailable = "timeshift_unavailable" // the buffer ended; the session plays on from the ring
)

// LiveTimeshift is the session buffer of a tune as the session reports it (LiveSession.timeshift).
type LiveTimeshift struct {
	Enabled bool
	// Reason says why Enabled is false (LiveTimeshiftNoRight …); empty with Enabled.
	Reason string
	// MaxMinutes is the longest time shift of the settings; 0 = absent.
	MaxMinutes int
	// WindowStart is the program date-time of the rewind limit (the tune, E-28-35 (a)); zero = absent.
	WindowStart time.Time
}

// LiveSessionActions are the controls the player may offer (rule 12).
type LiveSessionActions struct {
	Pause bool // pause and seek: only with a session buffer
	// Record: the player may offer «Aufnehmen» (stage 5): the right «Aufnahmen», a live session and
	// no running instant recording of the profile on this channel.
	Record bool
}

// The storage role of the session buffers. Since stage 5 (contract 1.52.0) the API knows
// LiveStorageRoleRecordings too; startbuffer is not found (E-28-10 (b)).
const LiveStorageRoleTimeshift = "timeshift"

// LiveConflictNoLocation: updateLiveStorageLocation while the location has no row, because its
// set-up failed; the administrator chooses a folder first.
const LiveConflictNoLocation = "no_location"

// Health of a storage location (live_storage.health, 10 10.2).
const (
	LiveStorageReady      = "ready"
	LiveStorageLow        = "low"  // free space below reserve plus 10 % (W-8)
	LiveStorageFull       = "full" // free space at the reserve: no new piece
	LiveStorageMissing    = "missing"
	LiveStorageUnwritable = "unwritable"
)

// LiveStorageReportMedia is the report «Speicher» of a location that is unwritable because a media
// folder or /config came to cover it (review of P9, N-3): the health stays unwritable, the report
// says why. It is no health of the contract.
const LiveStorageReportMedia = "media"

// LiveStorageLocation is the location of a role with its health and its use (LA-16).
type LiveStorageLocation struct {
	Role string
	// Status is LiveStorageActive or, for an earlier location «Aufnahmen» that still holds
	// recordings, LiveStorageReadOnly (stage 5); empty counts as active.
	Status       string
	Path         string
	FSType       string // statfs type name (ext4, xfs, btrfs, tmpfs …); empty = unknown
	Health       string
	HealthSince  time.Time
	LastCheck    time.Time // zero = not checked yet
	FreeBytes    int64
	TotalBytes   int64
	UsedBytes    int64 // the session buffers or the recordings on this location
	ReserveBytes int64 // the reserve in force on the volume
	// Reserve is the reserve the administrator set (LTV-019.13); nil while the location is not set
	// up.
	Reserve  *LiveStorageReserve
	CapBytes int64 // the cap in force over all session buffers
	Buffers  int   // running session buffers (role timeshift)
	// CapReached: in the last two minutes the cap left no room for a piece or a new buffer.
	CapReached bool
	// NotResponding: the file system does not answer (a network share that hangs). The numbers are
	// then not known, and a check in that time answers «missing».
	NotResponding bool
}

// LiveStorageReserve is the free space a location always keeps (LTV-019.13, 04 10.10): the larger
// of Bytes and Pct percent of its volume. The factory sets 5 GB and 5 %.
type LiveStorageReserve struct {
	Bytes int64
	Pct   int // 0 to 50
}

// LiveStorageReserveUpdate changes the reserve; nil fields are unchanged.
type LiveStorageReserveUpdate struct {
	Bytes *int64
	Pct   *int
}

// LiveStorageOrphans are files of ended buffers that are still on the location.
type LiveStorageOrphans struct {
	TimeshiftBytes   int64
	TimeshiftBuffers int
	LastCleanup      time.Time // zero = never
	// RecordingFiles and RecordingBytes are files in the location «Aufnahmen» without a row (stage
	// 5): only counted, deleted only on deleteLiveOrphanRecordingFiles (E-28-45 (A)).
	RecordingFiles int
	RecordingBytes int64
}

// LiveStorage is the answer of getLiveStorage: sums only, no buffer per profile or channel.
type LiveStorage struct {
	Locations []LiveStorageLocation
	Orphans   LiveStorageOrphans
	// Accounts is the use of the location «Aufnahmen» per account (stage 5); nil for timeshift.
	Accounts []LiveStorageAccount
}

// LiveStorageCandidate is a writable mounted folder the location may move to (rule 4: no free
// typing of a path).
type LiveStorageCandidate struct {
	Path       string
	FSType     string
	FreeBytes  int64
	TotalBytes int64
	Current    bool // the location in use
	// NotResponding: the file system does not answer; type, space and rights are not known.
	NotResponding bool
}

// Names of the checks of validateLiveStorageLocation (15 LA-16).
const (
	LiveStorageCheckWritable = "writable"  // exists and a write probe succeeds
	LiveStorageCheckSpace    = "space"     // free space above the reserve
	LiveStorageCheckKind     = "kind"      // file system kind (tmpfs with a warning, Z-7)
	LiveStorageCheckMounted  = "mounted"   // not an empty mount point
	LiveStorageCheckNotMedia = "not_media" // not inside a media root, not /config
	LiveStorageCheckNotSame  = "not_same"  // not the location in use
)

// LiveStorageCheck is one check of a folder; Warning marks a passed check the client explains
// (tmpfs counts against the memory of the container).
type LiveStorageCheck struct {
	Name                    string
	OK                      bool
	Warning                 bool
	Code                    string // stable code of the result, translated by the client; empty without one
	FreeBytes, ReserveBytes *int64
	FSType                  string
}

// LiveStorageValidation is the answer of validateLiveStorageLocation.
type LiveStorageValidation struct {
	OK     bool // every check passed; setLiveStorageLocation accepts the path, with Renewal only confirmed
	Checks []LiveStorageCheck
	// Renewal is set when path was the location and is not proven to be the same folder.
	Renewal *LiveStorageRenewal
}

// Reasons of LiveStorageRenewal.
const (
	LiveStorageRenewalNoProof     = "no_proof"          // the marker is lost; type and device number fit, which proves nothing
	LiveStorageRenewalOtherDevice = "other_device"      // the marker is lost and the device number differs (also after a remount)
	LiveStorageRenewalOtherFS     = "other_file_system" // another type of file system than at the set-up
	LiveStorageRenewalOtherMarker = "other_marker"      // the marker of another location
)

// LiveStorageRenewal is what differs at a path that was the location before. The folder may be the
// disk below a missing drive, so the administrator confirms that it is the right one.
type LiveStorageRenewal struct {
	Reason         string
	FSType         string // now
	PreviousFSType string // at the set-up
	// Confirmation goes back with setLiveStorageLocation; it holds for the folder as it is now.
	Confirmation string
}

// LiveStorageCleanup is what cleanupLiveStorage removed.
type LiveStorageCleanup struct {
	Buffers int
	Bytes   int64
	At      time.Time
	// NotResponding: the location did not answer, so files may be left.
	NotResponding bool
}
