package mpegts

import "time"

const (
	// ClockRate is the rate of PTS, DTS and the PCR base: 90 kHz.
	ClockRate = 90_000
	// wrapPeriod is the period of a 33-bit timestamp (about 26.5 hours).
	wrapPeriod int64 = 1 << 33
)

// Ticks converts a duration to 90-kHz ticks (without overflow for any duration).
func Ticks(d time.Duration) int64 {
	return int64(d/time.Second)*ClockRate + int64(d%time.Second)*ClockRate/int64(time.Second)
}

// Duration converts 90-kHz ticks to a duration (without overflow for any duration).
func Duration(ticks int64) time.Duration {
	return time.Duration(ticks/ClockRate)*time.Second + time.Duration(ticks%ClockRate)*time.Second/ClockRate
}

// WrapDiff returns b − a for two 33-bit timestamps, folded into [−2³², 2³²): the shortest way
// around the wrap.
func WrapDiff(a, b int64) int64 {
	d := (b - a) & (wrapPeriod - 1)
	if d >= wrapPeriod/2 {
		d -= wrapPeriod
	}
	return d
}

// Unwrapper unfolds 33-bit timestamps into a 64-bit time that does not jump back at the wrap
// (streaming 3.4). Each value moves the time by the shortest way around the wrap from the
// previous one. The zero value starts at the first value it sees.
type Unwrapper struct {
	started bool
	last    int64 // last 33-bit value
	ext     int64 // its unfolded value
}

// Unwrap returns the unfolded value of the 33-bit timestamp ts.
func (u *Unwrapper) Unwrap(ts int64) int64 {
	ts &= wrapPeriod - 1
	if !u.started {
		u.started, u.last, u.ext = true, ts, ts
		return ts
	}
	u.ext += WrapDiff(u.last, ts)
	u.last = ts
	return u.ext
}

// Relative unfolds a 33-bit timestamp near the last value without moving the unwrapper (a PTS
// next to the clock).
func (u *Unwrapper) Relative(ts int64) int64 {
	if !u.started {
		return ts & (wrapPeriod - 1)
	}
	return u.ext + WrapDiff(u.last, ts&(wrapPeriod-1))
}

// Started reports whether the unwrapper has seen a value.
func (u *Unwrapper) Started() bool { return u.started }
