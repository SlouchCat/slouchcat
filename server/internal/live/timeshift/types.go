package timeshift

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The values of architecture 14.5 and 14.6 and of 10-timeshift.md 3 and 9.
const (
	// PieceDuration is the length of a piece: it ends at the first keyframe after it (Z-1: a
	// constant; tests set Options.PieceDuration).
	PieceDuration = 60 * time.Second
	// BlockSize is the size of one write: 1 MiB in whole packets, so the readable end of a piece
	// is a packet boundary for a cursor at the live edge.
	BlockSize = 1 << 20 / mpegts.PacketSize * mpegts.PacketSize
	// MaxBacklog is the most a writer holds in memory before it drops up to the next keyframe.
	MaxBacklog = 16 << 20
	// MinKeep is the shortest window the cap leaves a buffer with (an assumption of 04 14.6).
	MinKeep = 5 * time.Minute
	// OrphanAfter is how long a folder of the own pattern stays without an active tune.
	OrphanAfter = 60 * time.Second
	// RecoverAfter is how long the location must be in order again before every running tune
	// with the right gets a new buffer (04 9, 14.6).
	RecoverAfter = 60 * time.Second
	// DefaultMaxMinutes is the factory setting of the longest time shift.
	DefaultMaxMinutes = 60
)

// MaxMinutesChoices are the settings of the longest time shift (04 14.6, DR-07).
var MaxMinutesChoices = []int{15, 30, 60, 120, 240}

// Reason says why a tune has no buffer (LiveTimeshift.reason).
type Reason string

// The reasons of the contract.
const (
	ReasonNone           Reason = ""
	ReasonNoRight        Reason = model.LiveTimeshiftNoRight
	ReasonDisabled       Reason = model.LiveTimeshiftDisabled
	ReasonStorageFull    Reason = model.LiveTimeshiftStorageFull
	ReasonStorageMissing Reason = model.LiveTimeshiftStorageMissing
)

// Notice is a heartbeat notice of a buffer (LiveHeartbeat.notices). «Älteste Minute weggefallen»
// has no notice: the client sees it at windowStart (Z-3).
type Notice string

// The notices of the contract.
const (
	NoticeShortened   Notice = model.LiveNoticeTimeshiftShortened   // the cap shortened the buffer
	NoticeUnavailable Notice = model.LiveNoticeTimeshiftUnavailable // the buffer ended; the tune plays on from the ring
)

// Errors of the package. ReasonOf maps them to a Reason.
var (
	// ErrStorageFull: the cap or the reserve leaves no room, or the disk is full.
	ErrStorageFull = errors.New("timeshift: storage full")
	// ErrStorageMissing: the location is missing, unwritable, carries another marker or file system.
	ErrStorageMissing = errors.New("timeshift: storage missing")
	// ErrNotResponding: the file system of the location does not answer (a network share that
	// hangs); the call went on without it.
	ErrNotResponding = errors.New("timeshift: storage not responding")
	// ErrClosed: the buffer or the pool is closed.
	ErrClosed = errors.New("timeshift: closed")
	// ErrGone: the segment or entry is not in the window (dropped, never there).
	ErrGone = errors.New("timeshift: not in the window")
	// ErrOwner: the owner is no session identifier and tune number.
	ErrOwner = errors.New("timeshift: invalid owner")
)

// ReasonOf maps an error of Pool.Open or Buffer.Err to its reason: ReasonStorageFull,
// ReasonStorageMissing, ReasonDisabled for any other error and ReasonNone for nil.
func ReasonOf(err error) Reason {
	switch {
	case err == nil:
		return ReasonNone
	case errors.Is(err, ErrStorageFull):
		return ReasonStorageFull
	case errors.Is(err, ErrStorageMissing):
		return ReasonStorageMissing
	default:
		return ReasonDisabled
	}
}

// Owner is the tune a buffer belongs to: the live session (a ULID) and its tune number. The
// folder of the buffer is Owner.Dir.
type Owner struct {
	Session string
	Tune    int
}

// ownerPattern is the name of a buffer folder; nothing else below the location is ever deleted
// as a folder of a buffer.
var ownerPattern = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}-[1-9][0-9]{0,9}$`)

// Dir is the name of the buffer folder: identifiers only (T-25).
func (o Owner) Dir() string { return fmt.Sprintf("%s-%d", o.Session, o.Tune) }

// Valid reports whether the owner names a session identifier (ULID) and a tune number.
func (o Owner) Valid() bool { return ownerPattern.MatchString(o.Dir()) }

// IsBufferDir reports whether name is that of a buffer folder (the own pattern).
func IsBufferDir(name string) bool { return ownerPattern.MatchString(name) }

// Place is a storage location as a buffer uses it. A buffer keeps the place it started on for
// its life; a switch of the location (another ID) leaves running buffers where they are.
type Place struct {
	ID   int64      // the row of live_storage; another ID is another location
	Root paths.Root // the folder; every file of a buffer lies below it
}

// Space is the storage location «Timeshift» (package storage fulfils it, P3). Its methods may
// be called from any goroutine.
type Space interface {
	// Place returns the location in use, or an error wrapping ErrStorageMissing while it is
	// missing, unwritable or carries another marker or file system.
	Place() (Place, error)
	// Room checks p before need more bytes: marker, file system type and the reserve (max of
	// reserve_bytes and reserve_pct of the volume). The error is nil or wraps ErrStorageFull (the
	// free space would fall below the reserve) or ErrStorageMissing. With nil and ErrStorageFull
	// spare is the free space above the reserve now, without need; negative below it.
	Room(p Place, need int64) (spare int64, err error)
	// Volume identifies the volume of p (its device number): locations with the same number share
	// their free space. 0 is unknown.
	Volume(p Place) int64
	// Do runs fn, one short step on the file system of p, one at a time per location. When fn
	// does not return in time, Do returns an error wrapping ErrNotResponding and fn may still run:
	// the caller must not read what it writes. Until it returns, every further step on that
	// location is refused at once, so at most one is ever stuck.
	Do(p Place, fn func() error) error
	// DoChecked is Do right after marker, file system and mount of p were checked in the same
	// step; else fn does not run and the error wraps ErrStorageMissing. Sweeps delete through it.
	DoChecked(p Place, fn func() error) error
	// Earlier returns the locations before the one in use that may still hold folders of ended
	// buffers, also from before a crash. Each is a place of its own; its folder may be missing,
	// hang, or be in use again under another marker.
	Earlier(ctx context.Context) []Place
	// Cleaned says that the earlier location p was checked, that it holds no folder of a buffer
	// any more and that no buffer uses it: Earlier leaves it out from now on.
	Cleaned(ctx context.Context, p Place)
	// Failed reports a write error on p: the location takes its health (full on ENOSPC,
	// unwritable otherwise) and the administrators get the notice «Speicher».
	Failed(p Place, err error)
	// Health is the health of the location in use (model.LiveStorageReady …) and since when.
	Health() (health string, since time.Time)
	// FactoryCap is the factory cap of p, the location in use or an earlier one
	// (live_storage.cap_bytes of the row timeshift, W-7); 0 when none is known. The zero Place
	// stands for the location in use, also while it is missing.
	FactoryCap(p Place) int64
}

// Budget is the byte budget of the live service (admission.go fulfils it, P5): the backlog of a
// writer counts against it while it is in use.
type Budget interface {
	// TakeBacklog reserves n bytes; false leaves them unreserved, and the writer drops them.
	TakeBacklog(n int64) bool
	// GiveBacklog returns n bytes taken before.
	GiveBacklog(n int64)
}

// Entry is a keyframe of the directory: where it lies in the buffer and when it came.
type Entry struct {
	Piece  int   // number of the piece (0 = the run-up)
	Offset int64 // byte offset of its first packet in the piece (after the tables of a piece start)
	// Tables are PAT and PMT to put before the keyframe when reading from here.
	Tables []byte
	PTS    int64     // its PTS on the hub's timeline (90 kHz, unfolded)
	At     time.Time // arrival at the server (EXT-X-PROGRAM-DATE-TIME)
	Open   bool      // an open entry point
	// Discontinuity: the data before it is not continuous with it (a clock jump, a gap of the
	// reader, a dropped backlog, a new section).
	Discontinuity bool
	NewSection    bool
	Section       uint64
}

// Segment is a complete segment of a buffer (direct path): a byte range of one piece from a
// keyframe, at least the least segment length, never across a piece (10 3.2).
type Segment struct {
	Entry
	Seq      int64 // number, rising over the buffer from 0; dropped segments never come back
	DiscSeq  int64 // discontinuities up to this segment, its own included (RFC 8216 6.2.2)
	Length   int64 // bytes in the piece from Entry.Offset
	Duration time.Duration
}

// End is the arrival time of the end of the segment.
func (s Segment) End() time.Time { return s.At.Add(s.Duration) }

// Chunk is what Cursor.Read returns: whole packets from a buffer.
type Chunk struct {
	// Data holds whole packets; it aliases the caller's buffer. The first Tables bytes are PAT
	// and PMT put before an entry.
	Data   []byte
	Tables int
	// Entry is set when Data[Tables:] starts at a keyframe.
	Entry *Entry
	// Discontinuity and NewSection as with the entry where the chunk starts.
	Discontinuity bool
	NewSection    bool
}

// Stats are the sums of the pool for the administration (no buffer per profile or channel).
type Stats struct {
	Bytes int64 // the pieces of all buffers on disk, deletions in progress included
	// PlaceBytes is the part of Bytes at the location in use, which the cap counts; buffers may
	// still run at an earlier one.
	PlaceBytes int64
	Buffers    int // open buffers
	// PlaceBuffers is the part of Buffers at the location in use (review N1).
	PlaceBuffers int
	// Orphans are folders of the own pattern without an active tune at the last scan.
	OrphanBytes   int64
	OrphanBuffers int
	LastCleanup   time.Time // the last sweep that ran; zero = never
	MaxMinutes    int
	CapBytes      int64 // the setting; 0 = the factory cap
	EffectiveCap  int64 // the cap in force; 0 = none known
	// CapReached: in the last capRecent the cap left no room for a piece or a new buffer, so
	// buffers were shortened, stopped growing or were refused. Bytes alone do not show it: they
	// lie below the cap again after each shortening.
	CapReached bool
}

// Options configure a Pool.
type Options struct {
	Space  Space
	Budget Budget // nil: the backlog counts against MaxBacklog only
	Logger *slog.Logger
	Now    func() time.Time // nil: time.Now
	// Alive reports whether the tune of an open buffer still runs (the live sessions, P5); a
	// buffer whose owner is not alive for OrphanAfter is closed. nil: every open buffer is alive.
	Alive func(Owner) bool
	// OnRecover is called from the clock (Run) once the location has been in order for
	// RecoverAfter after buffers ended on it: every running tune with the right gets a new
	// buffer (P5), its rewind limit is that moment.
	OnRecover func()
	// MaxMinutes and CapBytes are the settings at the start (live_config, P8 keeps them with
	// SetSettings); 0 = DefaultMaxMinutes and the factory cap.
	MaxMinutes int
	CapBytes   int64
	// Test values only (Z-1): 0 takes the constant.
	PieceDuration time.Duration
	MinKeep       time.Duration
	MinSegment    time.Duration // 0 = spool.MinDuration
	Tick          time.Duration // the clock of Run: recovery and liveness (1 s)
	OrphanTick    time.Duration // the orphan sweep (1 minute)
}
