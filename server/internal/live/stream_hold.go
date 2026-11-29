package live

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
)

// Hold reasons of a stream (T-17, architecture 5.2). In stage 1a only viewers hold a stream.
const (
	ReasonViewer = "viewer"
)

// Ingest states of the contract (LiveIngestState).
const (
	StateConnecting   = "connecting"
	StateRunning      = "running"
	StateReconnecting = "reconnecting"
	StateDisturbed    = "disturbed"
	StateGrace        = "grace"
)

// Codes with which a hold ends (StreamError.Code). The first five are the codes of
// LiveStartError; the others end a hold that was running. All are stable codes for the contract
// and the log ([a-z0-9_] only).
const (
	CodeUnreachable = "live_source_unreachable" // no first byte, or the source broke and the ladder ran out
	CodeNoPicture   = "live_source_no_picture"  // no tables and keyframe within deadline 2
	CodeRejected    = "live_source_rejected"    // the source refuses a further connection (04 5.3)
	CodeCapacity    = "live_capacity"           // a server cap is reached (T-19, 04 8.2 step 6)
	// CodeUnavailable: the channel has no usable source entry (removed source, address in the
	// home network, the access missing): «Sender nicht verfügbar».
	CodeUnavailable = "live_channel_unavailable"
	// CodeInvalidData: the source made the analysis fail (a programming error caught at the root).
	CodeInvalidData = "live_source_invalid_data"
	CodeEndedNow    = "live_ended_now"  // endLiveChannelNow on a disabled or missing channel (T-29)
	CodeStopped     = "live_stopped"    // stopLiveIngest of the administration
	CodeShutdown    = "live_shutdown"   // the server shuts down
	CodeOwnerGone   = "live_owner_gone" // the reconciliation found no owner (04 5.2)
)

// StreamError is how a hold ended from the server's side. Its text is the code only.
type StreamError struct {
	Code string
	// cause is the code of the end in the log when it says more than Code (local_not_allowed:
	// every entry of the channel is a target in the home network that is not confirmed).
	cause string
}

func (e *StreamError) Error() string { return "live stream: " + e.Code }

// End says why a holder lets go of its stream (architecture 5.3 «Freigabe»): only when a viewer
// leaves on his own and could come back at once does the stream stay in grace.
type End int

const (
	// EndByViewer: the session ended by the client or by a missing heartbeat (stop, app closed,
	// app in the background, 60 s without heartbeat, a reported pause without session buffer,
	// no segment requests). The stream stays for the grace time.
	EndByViewer End = iota + 1
	// EndOther: switching within the session, and every end by the server (a right revoked,
	// signed out, profile or account deleted, daily limit, stop by the administration, token
	// maximum). No grace.
	EndOther
)

// Hold is one hold reason (viewer, owner) on the stream of a channel. A live session (P8)
// gets it from Service.Acquire and lets go with Release.
type Hold struct {
	st    *stream
	owner string
	at    time.Time
	done  chan struct{} // closed when the server ended the hold
	err   error         // *StreamError, set before done closes
	gone  bool          // released or ended, under Service.mu
}

// Hub is the distributor of the channel; it stays the same for the life of the stream.
func (h *Hold) Hub() *hub.Hub { return h.st.hub }

// ChannelID is the channel of the hold.
func (h *Hold) ChannelID() int64 { return h.st.channelID }

// Ready is closed once the stream runs (tables and a first keyframe in the ring); for a channel
// that was already received it is closed at once (start from the ring).
func (h *Hold) Ready() <-chan struct{} { return h.st.ready }

// Done is closed when the server ended the hold; Err says why.
func (h *Hold) Done() <-chan struct{} { return h.done }

// Err is the *StreamError of an ended hold, nil before.
func (h *Hold) Err() error {
	select {
	case <-h.done:
		return h.err
	default:
		return nil
	}
}

// Wait waits until the stream runs, the hold ends or ctx ends.
func (h *Hold) Wait(ctx context.Context) error {
	select {
	case <-h.st.ready:
		return nil
	case <-h.done:
		return h.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Status is the state of the stream for the heartbeat of a session.
type Status struct {
	// State is starting, live or reconnecting (LiveSession.state).
	State string
	// Reason while starting: connecting, waiting_keyframe.
	Reason string
	// Attempt n of Of while reconnecting.
	Attempt, Of int
	// RetryIn is the time until the next connection attempt while reconnecting (0: now or
	// unknown).
	RetryIn time.Duration
}

// Status returns the state of the stream as its holder sees it.
func (h *Hold) Status() Status {
	s := h.st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	st := h.st
	switch {
	case st.state == StateReconnecting || st.state == StateDisturbed:
		out := Status{State: "reconnecting", Attempt: st.attempt, Of: len(s.k.ladder)}
		if !st.nextTry.IsZero() {
			out.RetryIn = max(st.nextTry.Sub(s.now()), 0)
		}
		return out
	case st.isReady():
		return Status{State: "live"}
	case st.gotByte:
		return Status{State: "starting", Reason: "waiting_keyframe"}
	}
	return Status{State: "starting", Reason: "connecting"}
}

// Release lets go of the hold; it is idempotent. With EndByViewer the stream stays in grace when
// this was its last hold (at most one stream in grace per owner), otherwise it ends at once.
func (h *Hold) Release(e End) {
	s := h.st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.gone {
		return
	}
	h.gone = true
	s.dropHoldLocked(h, e)
}
