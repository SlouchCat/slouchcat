package hub

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// The values of architecture 14.3 and streaming 3.6.
const (
	// MinLength is the content of a ring for channels with short segments.
	MinLength = 15 * time.Second
	// MaxLength is the hard upper limit of a ring's content; no setting reaches past it.
	MaxLength = 30 * time.Second
	// MaxBytes is the largest ring.
	MaxBytes = 96 << 20
	// MinBytes is the smallest ring the hub accepts (four read blocks).
	MinBytes = 4 * BlockSize
	// ReserveFactor is the margin of a reservation over bitrate × length.
	ReserveFactor = 1.03
	// DefaultBitrate (bits per second) stands in for a channel without a stored bitrate.
	DefaultBitrate = 8_000_000
	// ResizeAbove is how far the measured reservation may exceed the current one before the
	// ring is reserved anew (more than 20 %).
	ResizeAbove = 1.20
	// BlockSize is the largest block one copy from the ring takes.
	BlockSize = 256 << 10
	// DiscontinuityJump is the clock jump that counts as a discontinuity.
	DiscontinuityJump = 2 * time.Second
	// ScrambledAfter is how long the video or audio PIDs must be scrambled before the stream
	// counts as encrypted.
	ScrambledAfter = 5 * time.Second
	// FullDirectSegment is the longest segment of which the ring holds three complete ones and
	// the running one; DirectSegment the longest that a session without session buffer takes
	// from the ring with at least two safe segments (above FullDirectSegment). Longer segments
	// go into the video transcode where containment is in force; without it they still play
	// from the ring while SafeSegments is at least one, up to 15 s in a ring of MaxLength
	// (seventh addendum to question 37, point 9).
	FullDirectSegment = 7500 * time.Millisecond
	DirectSegment     = 10 * time.Second
)

// RingLength is the content of the ring of a channel whose segments last segment: 15 s, or four
// segment durations for long segments, never more than 30 s. It is no setting (T-7).
func RingLength(segment time.Duration) time.Duration {
	return min(max(MinLength, 4*segment), MaxLength)
}

// Reservation is the size of a ring for bitrate (bits per second, the highest moving average
// over one ring length; ≤ 0 takes DefaultBitrate) and length: bitrate × length × 1.03, in whole
// packets, between MinBytes and MaxBytes.
func Reservation(bitrate int64, length time.Duration) int64 {
	if bitrate <= 0 {
		bitrate = DefaultBitrate
	}
	length = min(length, MaxLength)
	b := int64(float64(bitrate) / 8 * length.Seconds() * ReserveFactor)
	return clampBytes(b)
}

// NeedsResize reports whether a ring of reserved bytes must be reserved anew for the measured
// peak bitrate: the reservation it asks for exceeds the current one by more than 20 %, and the
// larger ring still fits the cap.
func NeedsResize(peakBitrate int64, length time.Duration, reserved int64) bool {
	want := Reservation(peakBitrate, length)
	return float64(want) > float64(reserved)*ResizeAbove && reserved < MaxBytes
}

// SafeSegments is how many complete segments of the given duration a ring of RingLength holds
// at any moment, besides the running one (streaming 3.6: (R − s) ÷ s, rounded down).
func SafeSegments(segment time.Duration) int {
	if segment <= 0 {
		return 0
	}
	r := RingLength(segment)
	return int((r - segment) / segment)
}

// DirectFromRing reports whether a session without session buffer takes segments of this
// duration from the ring with at least two safe segments (streaming 3.6: up to 10 s). Above, a
// conversion or a session buffer plays the channel, and without containment the ring itself while
// it holds one safe segment (point 9).
func DirectFromRing(segment time.Duration) bool { return segment > 0 && segment <= DirectSegment }

func clampBytes(b int64) int64 {
	b = min(max(b, MinBytes), MaxBytes)
	return b / mpegts.PacketSize * mpegts.PacketSize
}
