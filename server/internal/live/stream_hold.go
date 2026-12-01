package live

import (
	"context"
	"errors"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Hold reasons of a stream (T-17, architecture 5.2): viewers, and since stage 3 the reasons in
// reception_kinds.go.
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
	// StateNotPermitted: a durable channel without a receiver that waits for the confirmation of
	// its targets in the home network (CodeNotPermitted, contract 1.50.0), no outage.
	StateNotPermitted = model.LiveHealthNotPermitted
)

// Codes with which a hold ends (StreamError.Code). The first five are the codes of
// LiveStartError; the others end a hold that was running. All are stable codes for the contract
// and the log ([a-z0-9_] only).
const (
	CodeUnreachable = "live_source_unreachable" // no first byte, or the source broke and the ladder ran out
	CodeNoPicture   = "live_source_no_picture"  // no tables and keyframe within deadline 2
	CodeRejected    = "live_source_rejected"    // the source refuses a further connection (04 5.3)
	CodeCapacity    = "live_capacity"           // a server cap is reached (T-19, 04 8.2 step 6)
	// CodeUnavailable: the channel has no usable source entry (removed source, the access
	// missing): «Sender nicht verfügbar».
	CodeUnavailable = "live_channel_unavailable"
	// CodeNotPermitted: every entry of the channel is a target in the home network the
	// administrator has not confirmed (12 4.5): a missing confirmation, not an outage.
	CodeNotPermitted = "live_channel_not_permitted"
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
	// cause is the code of the end in the log when it says more than Code (local_not_allowed: an
	// entry of the channel is a target in the home network that is not confirmed).
	cause string
	// skipped: no entry of the channel could be connected to at all (Entry.Skip), so only a change
	// of the catalogue helps (unusable).
	skipped bool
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

// Hold is one hold reason (kind, owner) on the stream of a channel. A live session gets a viewer
// hold from Service.Acquire and lets go with Release; the other kinds come from acquireKind.
type Hold struct {
	st    *stream
	kind  holdKind
	owner string
	at    time.Time
	done  chan struct{} // closed when the server ended the hold
	err   error         // *StreamError, set before done closes
	moved bool          // ended because the switch of its source is off, no failure; set before done closes
	gone  bool          // released or ended, under Service.mu
}

// Hub is the distributor of the channel; it stays the same for the life of the stream.
func (h *Hold) Hub() *hub.Hub { return h.st.hub }

// Kind is the hold reason (ReasonViewer, ReasonPreload, …).
func (h *Hold) Kind() string { return string(h.kind) }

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

// The holds of a stream as the rules of stage 3 see them (architecture 5): «Abnehmer» are the
// viewers and since stage 5 the recordings (closes interpretation Z-4 of stage 3), «Dauersender» a stream with a permanent
// or scheduled hold, «vorsorglich» the kinds preload, automatic and check. All under Service.mu.

// viewersLocked counts the viewer holds.
func (st *stream) viewersLocked() int {
	n := 0
	for h := range st.holds {
		if h.kind == holdViewer {
			n++
		}
	}
	return n
}

// recordingsLocked counts the recording holds (stage 5).
func (st *stream) recordingsLocked() int {
	n := 0
	for h := range st.holds {
		if h.kind == holdRecording {
			n++
		}
	}
	return n
}

// consumersLocked counts the consumers («Abnehmer»): the viewers and the recordings (11 3.3a).
func (st *stream) consumersLocked() int {
	n := 0
	for h := range st.holds {
		if h.kind.consumer() {
			n++
		}
	}
	return n
}

// durableLocked reports a permanent or scheduled hold on the stream.
func (st *stream) durableLocked() bool {
	for h := range st.holds {
		if h.kind.durable() {
			return true
		}
	}
	return false
}

// precautionOnlyLocked reports a stream that is held, and only by precautionary holds.
func (st *stream) precautionOnlyLocked() bool {
	if len(st.holds) == 0 {
		return false
	}
	for h := range st.holds {
		if !h.kind.precautionary() {
			return false
		}
	}
	return true
}

// oneAttemptLocked reports a stream held only by preloads and checks: they get one connection
// attempt and no ladder (architecture 5.3 «Für Vorladen und Prüfung gibt es keine Leiter»).
func (st *stream) oneAttemptLocked() bool {
	if len(st.holds) == 0 {
		return false
	}
	for h := range st.holds {
		if h.kind != holdPreload && h.kind != holdCheck {
			return false
		}
	}
	return true
}

// switchedOnlyLocked reports a stream held only by preloads and automatic holds: it connects only
// to entries whose source has the switch «Vorladen für Sender dieser Quelle» on (architecture 6.1).
func (st *stream) switchedOnlyLocked() bool {
	if len(st.holds) == 0 {
		return false
	}
	for h := range st.holds {
		if !h.kind.switched() {
			return false
		}
	}
	return true
}

// entryAllowedLocked reports whether the stream may connect to e: a stream held only by preloads
// and automatic holds takes the first entry of a source with the switch on; every other stream
// takes any entry (the ranking and the quarantine decide, 5.3).
func (st *stream) entryAllowedLocked(e Entry) bool {
	return e.PreloadEnabled || !st.switchedOnlyLocked()
}

// switchedAllowedLocked reports whether holds of the switched kinds (preload, «automatisch») may
// be on the stream: its current entry comes from a source with the switch «Vorladen für Sender
// dieser Quelle» on, or another hold (a viewer, a durable channel, a check) keeps the stream anyway
// (E-28-02 (b); review of stage 3, M4). They never keep a connection to a source with the switch
// off by themselves. A stream that has not picked its first entry yet takes them: held only by them
// it picks an entry of a source with the switch on (entryAllowedLocked).
func (st *stream) switchedAllowedLocked() bool {
	if st.cur.StreamID == 0 || st.cur.PreloadEnabled {
		return true
	}
	for h := range st.holds {
		if !h.kind.switched() {
			return true
		}
	}
	return false
}

// moveSwitchedLocked ends the holds of a stream that only preloads and «automatisch» hold while the
// switch of its source is off. They are no failures: the preloading and the reception start them
// again on an entry of a source with the switch on, if the channel has one (6.1).
func (st *stream) moveSwitchedLocked() {
	for o := range st.holds {
		o.gone, o.moved = true, true
		o.err = &StreamError{Code: CodeUnavailable}
		close(o.done)
	}
	clear(st.holds)
}

// refreshSwitches reads the switches of the sources again for every stream after Reconcile. A
// stream keeps the switch it read with its entry until then: without this a stream held only by
// preloads and «automatisch» would stay on a source whose switch went off (E-28-02 (b), NF-2, 5.3
// and 6.1; second review of stage 3, finding 2). Such a stream ends. An attempt that read its entries
// before the change reads them again (pick). On the clock goroutine.
func (s *Service) refreshSwitches(ctx context.Context) {
	rev := s.switchRev.Load()
	if rev == s.switchSeen {
		return
	}
	s.switchSeen = rev
	s.mu.Lock()
	streams := make([]*stream, 0, len(s.streams))
	for _, st := range s.streams {
		if !st.ending {
			streams = append(streams, st)
		}
	}
	s.mu.Unlock()
	for _, st := range streams {
		entries, err := s.res.Entries(ctx, st.channelID)
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, model.ErrNotFound) {
				s.log.Warn("live switches", "channel_id", st.channelID, "err", err)
				s.switchSeen = rev - 1 // again at the next tick
			}
			continue
		}
		on := map[int64]bool{}
		for _, e := range entries {
			on[e.SourceID] = e.PreloadEnabled
		}
		s.mu.Lock()
		if v, ok := on[st.cur.SourceID]; ok {
			st.cur.PreloadEnabled = v
		}
		for i, e := range st.known {
			if v, ok := on[e.SourceID]; ok {
				st.known[i].PreloadEnabled = v
			}
		}
		if !st.ending && len(st.holds) > 0 && !st.switchedAllowedLocked() {
			st.moveSwitchedLocked()
			s.endLocked(st, nil, "precaution")
		}
		s.mu.Unlock()
	}
}

// keepsAgainstLocked decides pattern B (architecture 5.3): st broke right after other built a
// connection to the same source. st keeps the one connection when it has a consumer, or when it is
// a durable channel and other serves no consumer; otherwise the newer connection stays (a durable
// channel without consumer is then deferred, E-28-30 (a)).
func (st *stream) keepsAgainstLocked(other *stream) bool {
	if st.consumersLocked() > 0 {
		return true
	}
	return st.durableLocked() && other.consumersLocked() == 0
}

// holdKindOrder is the order of LiveIngest.reasons.
var holdKindOrder = []holdKind{holdViewer, holdRecording, holdPermanent, holdScheduled, holdAutomatic, holdCheck, holdPreload}

// reasonsLocked returns the hold reasons of the stream in a fixed order, each once.
func (st *stream) reasonsLocked() []string {
	have := map[holdKind]bool{}
	for h := range st.holds {
		have[h.kind] = true
	}
	out := []string{}
	for _, k := range holdKindOrder {
		if have[k] {
			out = append(out, string(k))
		}
	}
	return out
}

// holdOfLocked returns the hold of kind and owner on the stream, nil without one.
func (st *stream) holdOfLocked(kind holdKind, owner string) *Hold {
	for h := range st.holds {
		if h.kind == kind && h.owner == owner {
			return h
		}
	}
	return nil
}
