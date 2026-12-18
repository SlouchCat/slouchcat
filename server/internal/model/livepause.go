package model

// The pause of live TV over the server (concept 31 package 11, contract setLivePause).

// States a player asks for (LivePauseRequest.state) and states of a pause (LivePause.state).
const (
	LivePausePaused  = "paused"  // paused: the server stores, the device gets nothing
	LivePausePlaying = "playing" // asked for: play behind live from the store
	LivePauseBehind  = "behind"  // playing behind live from the store
	LivePauseLive    = "live"    // no pause
)

// Why a pause store stopped writing (LivePause.end).
const (
	LivePauseEndFull   = "full"   // the most minutes, the budget or the free space
	LivePauseEndSource = "source" // the source changed its generation or ended
)

// Reasons of a refused pause (409 live_pause_unavailable, reason).
const (
	LivePauseOff      = "off"      // pauseMinutes is 0
	LivePauseFull     = "full"     // budget or free space used up
	LivePauseUnusable = "unusable" // the folder failed its check
	LivePauseLimit    = "limit"    // the account holds the most pauses at the same time
)

// LivePause is the answer of setLivePause.
type LivePause struct {
	State         string // LivePausePaused, LivePauseBehind or LivePauseLive
	BehindSeconds int
	StoredSeconds int
	End           string // "" while the store writes, else LivePauseEnd*
}

// LivePauseStore is the pause store as the settings show it (read-only).
type LivePauseStore struct {
	Dir       string
	State     string // ok, off, unusable
	UsedBytes int64
	FreeBytes int64 // -1 when unknown
	Active    int
}

// LivePauseUnavailableError refuses a new pause (409 live_pause_unavailable with reason).
type LivePauseUnavailableError struct {
	Reason string
}

func (e *LivePauseUnavailableError) Error() string { return "live pause unavailable: " + e.Reason }
