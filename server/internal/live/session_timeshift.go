package live

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// The seams of a tune with a session buffer (concept 28 stage 4, 10-timeshift.md 6 and 13). P5
// builds the buffer of a tune (tune.buf) and restartOutputAt, P6 builds shiftState with the
// playlist and the seeking; until then a tune has no buffer.

// shiftState is the state of the tune with a session buffer at now: model.LiveStateShifted when
// the last request lay behind the live edge, model.LiveStatePaused when the heartbeat reported a
// pause, "" for live or without a buffer (P6).
func (t *tune) shiftState(now time.Time) string {
	_ = now
	return ""
}

// restartOutputAt starts the transcode of the tune again with the session buffer from entry e as
// its input, a new output generation with a discontinuity (fallback 05 4.5, W-1; at most two
// restarts in 10 seconds). Without a buffer it reports timeshift.ErrGone (P5).
func (t *tune) restartOutputAt(e timeshift.Entry) error {
	_ = e
	return timeshift.ErrGone
}

// The seams are called by P5 and P6; until then they are referenced here.
var (
	_ = (*tune).shiftState
	_ = (*tune).restartOutputAt
)
