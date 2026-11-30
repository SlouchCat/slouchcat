package live

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
)

// The timings of the stream management (architecture 5.3 and 14.1). They are knobs so that the
// tests run them faster against the simulator, whose clock runs as many times faster.
type knobs struct {
	// ladder are the waits before the reconnect attempts of one stream (1, 2, 5, 10, 20 s); after
	// the last one a stream that only viewers hold ends with an error code.
	ladder []time.Duration
	// healthy is how long a stream must run without a break before its ladder starts again.
	healthy time.Duration
	// rejectRetries are the waits of the further attempts after a rejection of pattern A (1 s,
	// then 2 s: at most three attempts in 5 s).
	rejectRetries []time.Duration
	// patternWindow is how recent another connection of the same source must be for pattern A
	// (open or closed within it) and for pattern B (built within it before the break).
	patternWindow time.Duration
	// accessGap is the least distance of the two rejections 401 or 403 that set «Zugang prüfen».
	accessGap time.Duration
	// accessRetry are the waits of «Zugang prüfen» (5 min, 30 min, then hourly).
	accessRetry []time.Duration
	// resting are the periods for which precautionary reception of a source rests after a
	// pattern (30 min, 6 h, 24 h); restingReset is the quiet time after which it starts again at
	// the first (7 days).
	resting      []time.Duration
	restingReset time.Duration
	// endWait bounds the wait for the end of a closing stream (state «Endet»): a join waits for
	// it, and a connection waits for the hold-less streams of its source.
	endWait time.Duration
	// sweep is the period of the reconciliation of holds with their owners (5.2).
	sweep time.Duration
	// firstByte, stall: deadline 1 and the stall limit of a receive (15 s, 10 s).
	firstByte, stall time.Duration
	// scale divides deadline 2 (it is computed from stream time, which the simulator speeds up).
	scale float64

	// Stage 3: fallback sources, monitoring and checks (fallback.go, monitor.go, checks.go).
	mon monKnobs

	// after replaces the timer of the waits between the attempts of a stream (tests with a set
	// clock); nil: a timer of the system.
	after func(d time.Duration) <-chan time.Time
}

// monKnobs are the timings and thresholds of the fallback sources, the monitoring of a stream
// and the checks of resting channels (architecture 5.3, 14.1, 14.2, 14.8, 14.11; streaming 9.2,
// 9.5). They are starting values (M-15), not settings.
type monKnobs struct {
	// quarantine are the periods a failed source entry of a stream is skipped (30 s, 5 min,
	// 30 min); a healthy run resets them.
	quarantine []time.Duration
	// returnAfter: a stream on a fallback without a consumer goes back to the main entry at the
	// earliest after this long (10 min).
	returnAfter time.Duration
	// warnMissing, stallMissing: an announced video or audio track without data warns after
	// 15 s and counts as a stall after 60 s.
	warnMissing, stallMissing time.Duration
	// rateSpan is the span over which the current bitrate, the share of continuity errors and
	// the rate of picture packets are measured.
	rateSpan time.Duration
	// lowWindow and lowShare: a bitrate below 20 % of the stored mean for 30 s warns.
	lowWindow time.Duration
	lowShare  float64
	// ccWindow and ccShare: continuity errors above 1 % of the packets for 30 s warn.
	ccWindow time.Duration
	ccShare  float64
	// stillWindow and stillShare: picture packets below 5 % of the usual for 60 s are the
	// suspicion «stehendes Bild» (a note only, E-28-31 (a)).
	stillWindow time.Duration
	stillShare  float64
	// outageAfter, outageEvery: a permanent or scheduled channel without reception for 10 min is
	// reported, at most once per source and hour (E-28-32 (A)).
	outageAfter, outageEvery time.Duration
	// checkPause is the least pause between two checks of resting channels (5 s), checkLead how
	// long before the window of a schedule its channel is checked (30 min), checkPlan how often
	// the candidates are read (1 min); checkNight the hours of the night window of the check of
	// the other channels (02:00 to 05:00 in checkZone; nil: the zone of the job windows,
	// Options.Location).
	checkPause, checkLead, checkPlan time.Duration
	checkNight                       [2]int
	checkZone                        *time.Location
	// Bounds of the checks (review of stage 3, S1): at most checkCap checks of favourites and other
	// channels in any idle_check_hours, and at least checkSourceGap (10 min) before one of them at a
	// source that was checked and at every source after the start of the server. A check before a
	// window is bound by neither, it waits for checkStart (1 min) after the start. Times, never a
	// number of connections per source (rule 11).
	checkSourceGap, checkStart time.Duration
	checkCap                   int

	// seams of the tests: store replaces the reads of the monitor (default: the database), and
	// observe sees every event of the fallback, the monitoring and the checks.
	store   monitorStore
	observe func(channelID int64, kind, code string)
}

func defaultMonKnobs() monKnobs {
	return monKnobs{
		quarantine:  []time.Duration{30 * time.Second, 5 * time.Minute, 30 * time.Minute},
		returnAfter: 10 * time.Minute,
		warnMissing: 15 * time.Second, stallMissing: time.Minute,
		rateSpan:  2 * time.Second,
		lowWindow: 30 * time.Second, lowShare: 0.2,
		ccWindow: 30 * time.Second, ccShare: 0.01,
		stillWindow: time.Minute, stillShare: 0.05,
		outageAfter: 10 * time.Minute, outageEvery: time.Hour,
		checkPause: 5 * time.Second, checkLead: 30 * time.Minute, checkPlan: time.Minute,
		checkNight:     [2]int{2, 5},
		checkSourceGap: 10 * time.Minute, checkStart: time.Minute, checkCap: 20,
	}
}

func defaultKnobs() knobs {
	return knobs{
		ladder:        []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second},
		healthy:       time.Minute,
		rejectRetries: []time.Duration{time.Second, 2 * time.Second},
		patternWindow: 10 * time.Second,
		accessGap:     10 * time.Second,
		accessRetry:   []time.Duration{5 * time.Minute, 30 * time.Minute, time.Hour},
		resting:       []time.Duration{30 * time.Minute, 6 * time.Hour, 24 * time.Hour},
		restingReset:  7 * 24 * time.Hour,
		endWait:       time.Second,
		sweep:         time.Minute,
		firstByte:     ingest.DefaultFirstByte,
		stall:         ingest.DefaultStall,
		scale:         1,
		mon:           defaultMonKnobs(),
	}
}

// The start deadlines that do not depend on the receive (architecture 5.3 «Fristen des Starts»,
// 14.1). Deadline 1 is the knob firstByte; deadline 2 is RunningDeadline.
const (
	// MinRunningDeadline and MaxRunningDeadline bound deadline 2 with a stored GOP.
	MinRunningDeadline = 15 * time.Second
	MaxRunningDeadline = 45 * time.Second
	// MinSegmentDeadline is the least deadline 3 on the direct path.
	MinSegmentDeadline = 10 * time.Second
	// TranscodeWait is the longest wait for transcode units within deadline 3, FFmpegStart the
	// allowance for the start of ffmpeg.
	TranscodeWait = 10 * time.Second
	FFmpegStart   = 5 * time.Second
	// StartTotal is the total deadline of a session from tuning to its first segment.
	StartTotal = 90 * time.Second
	// TuneWait is how long the answer of a tune waits for the first segment (04 9).
	TuneWait = 3 * time.Second
)

// RunningDeadline is deadline 2 (from the first byte to tables and the first keyframe): the
// stored longest GOP plus 5 s, at least 15 s, at most 45 s; 30 s without a stored GOP.
func RunningDeadline(storedGOP time.Duration) time.Duration {
	if storedGOP <= 0 {
		return ingest.DefaultRunning
	}
	return min(max(storedGOP+5*time.Second, MinRunningDeadline), MaxRunningDeadline)
}

// SegmentDeadline is deadline 3 of a session (from «running» and its admission to its first
// segment): on the direct path the stored segment duration plus 5 s, at least 10 s; with a
// transcode the wait for units (up to 10 s) plus 5 s for the start of ffmpeg plus 5 s. Package
// live's sessions apply it; the stream management only computes it.
func SegmentDeadline(storedSegment time.Duration, transcode bool) time.Duration {
	if transcode {
		return TranscodeWait + FFmpegStart + 5*time.Second
	}
	return max(storedSegment+5*time.Second, MinSegmentDeadline)
}

// runningDeadline is deadline 2 under the knobs.
func (k knobs) runningDeadline(storedGOP time.Duration) time.Duration {
	return time.Duration(float64(RunningDeadline(storedGOP)) / k.scale)
}

// ladderWait is the wait before reconnect attempt n (1-based); ok false when the ladder is
// exhausted.
func (k knobs) ladderWait(n int) (time.Duration, bool) {
	if n < 1 || n > len(k.ladder) {
		return 0, false
	}
	return k.ladder[n-1], true
}

// step returns the n-th value of an escalation (0-based), the last one from then on.
func step(vals []time.Duration, n int) time.Duration {
	return vals[min(max(n, 0), len(vals)-1)]
}
