package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Times of a reception (concept 31 sections 5.3 and 5.7, build plan D.2 and D.4).
const (
	// readChunk is the reception's read buffer.
	readChunk = 64 << 10
	// noDataTimeout: a connection that delivers nothing for this long is broken (5.3).
	noDataTimeout = 10 * time.Second
	// pcrJumpAhead and pcrJumpBack: a PCR step that runs this much ahead of the wall clock, or
	// goes back this much, starts a new generation (5.7).
	pcrJumpAhead = 2 * time.Second
	pcrJumpBack  = time.Second
	// recoveredAfter: a connection that ran this long and delivered a start point ends a
	// recovery; the next break starts the sequence of recoveryWaits from the beginning. A source
	// that breaks sooner each time (a file behind a stream address) runs out of attempts.
	recoveredAfter = 10 * time.Second
	// rejoinWait: when the server ended the last fetch (new generation, slow viewer), the device
	// fetches again at once (5.7); the reception waits this long for it before it ends.
	rejoinWait = 2 * time.Second
)

// recoveryWaits are the waits before the attempts after a break: 0, 0.5, 1, 2, 5, 10 s (5.7).
// After the last failed attempt the source is disturbed and the reception ends.
var recoveryWaits = []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}

// Reception states (contract LiveSource.state).
type state string

const (
	stateIdle       state = "idle"
	stateReceiving  state = "receiving"
	stateRecovering state = "recovering"
	stateDisturbed  state = "disturbed"
)

// problem is the error class of a disturbed source (contract LiveSource.problem); the
// administration gets only this, never a text of the other side (K31-S-03).
type problem string

const (
	problemNone         problem = ""
	problemUnreachable  problem = "unreachable"
	problemLocalRefused problem = "local_address_refused"
	problemNotMPEGTS    problem = "not_mpegts"
	problemAuthRejected problem = "auth_rejected"
	problemHTTPStatus   problem = "http_status"
	problemNoData       problem = "no_data"
	problemEncrypted    problem = "encrypted"
	problemUnsupported  problem = "unsupported" // an HLS source the server cannot receive (separate sound, fMP4 without repack, limits)
	// Multicast (package 2, section 8.5).
	problemCompanionMissing problem = "companion_missing"
	problemNoMulticastData  problem = "no_multicast_data"
	problemMulticastStopped problem = "multicast_stopped"
	problemSomeGroupsSilent problem = "some_groups_silent"
	// Network grants (package 2, section 8.4).
	problemGrantMissing   problem = "grant_missing"
	problemAddressChanged problem = "address_changed"
)

var (
	// errNoData: noDataTimeout passed without a byte.
	errNoData = errors.New("live: no data from the source")
	// errEncrypted: the program is encrypted (K31-S-14); the reception ends (plan A.3 no. 14).
	errEncrypted = errors.New("live: the channel is encrypted")
	// errStopped: the reception was stopped (no viewer left, source changed or removed).
	errStopped = errors.New("live: reception stopped")
	// errPanic: the reception's goroutine panicked; it ends as unreachable.
	errPanic = errors.New("live: the reception failed")
	// errNoReceiver: the channel has no receiver of its kind yet (no HTTP address).
	errNoReceiver = errors.New("live: no receiver for the channel")
	// errLimitRefused: the provider refused the connection for its limit twice (5.7: the lock
	// time is set, one more attempt after it, then the viewer gets «Empfangsplätze belegt»).
	errLimitRefused = errors.New("live: the provider refused the connection for its limit")
)

// receiver is the receiver of a channel: its HTTP receiver (*source.HTTP) or its multicast
// receiver (*source.Multicast).
type receiver interface {
	Open(ctx context.Context) (io.ReadCloser, error)
	CloseIdle()
	Close()
}

// opener opens one connection to the source and returns its stream. The HTTP receiver of package
// source is one; tests use a pipe.
type opener func(ctx context.Context) (io.ReadCloser, error)

// reception is the one reception of a warm channel (K31-F-12): one goroutine owns the connection,
// the aligner, the checker and the write side of the ring. It never waits for a viewer.
type reception struct {
	open  opener
	log   *slog.Logger
	scrub func(string) string // makes an error text safe to log (K31-S-01)
	waits []time.Duration
	onEnd func(problem)

	ring   *ring
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu      sync.Mutex
	viewers int
	// feeds counts the viewers among viewers through which a conversion reads the reception
	// (attachFeed). They keep it running but are no viewers of 7.2: a viewer of the form holds the
	// original reception with a viewer of its own.
	feeds   int
	ending  bool
	state   state
	problem problem
	rejoin  *time.Timer

	// Warm without a viewer (7.2): kept (its channel is kept warm), holds (viewers of the
	// channels next to it hold it as a neighbour), linger (how long it runs on after the last
	// viewer or hold), idleSince (since when it runs without a viewer: the oldest gives way first)
	// and onIdle (told outside the lock when it became idle, so the service keeps its limits).
	kept      bool
	holds     int
	linger    time.Duration
	idleSince time.Time
	onIdle    func()
	// onFormats, if not nil, gets the formats of the programme tables whenever they change (plan
	// B.23); it runs on the reception's goroutine and must not block.
	onFormats func([]string)
	// endReason is why the reception was stopped (stopLocked): stopped, gave_way or idle.
	endReason string
	// A kept-warm channel without signal is tried again quietly (5.7, retryQuietly): quiet makes one
	// attempt without the ladder of recoveryWaits, logged at Debug, until a viewer attaches or data
	// arrives; pending holds while the retry has not delivered, and onRecover tells the service
	// when it did (outside the lock).
	quiet, pending bool
	onRecover      func()
	// The taps of recordings (concept 32 section 5.1, tap.go): taps counts them. A reception with a
	// tap gives way to nobody, does not linger and, when its source stays disturbed after the ladder,
	// holds on instead of ending (holdOn): parked while it waits for its next attempt, wake ends
	// that wait early, and onPark tells the service the problem (outside the lock). mayTry, if not
	// nil, is asked before the attempt that follows a wait of the hold (outside the lock); heldErr
	// and heldWait are the error and the wait of the last hold, and heldErr marks a reception that
	// held on once: its attempts while it runs for its taps alone, the one after a wait of the hold
	// included, are those of a hold (attemptCtx). watched: a viewer attached at some time (untap).
	taps     int
	parked   bool
	wake     chan struct{}
	onPark   func(problem)
	mayTry   func() bool
	heldErr  error
	heldWait time.Duration
	watched  bool

	// groups, if not nil (a multicast reception), counts the joined groups of the service and those
	// that delivered since their join. joined, joinDelivered and delivered belong to the
	// reception's goroutine: its group is counted as open, it delivered since the join, and the
	// reception delivered data at all.
	groups        *groupCounts
	joined        bool
	joinDelivered bool
	delivered     bool
	// loss is what the reception lost over all its connections, for the line «live reception
	// ended»; it belongs to the reception's goroutine.
	loss losses
	// opened is set once a connection of the reception opened (read by the admission of a viewer,
	// startWait: before it the reception may still wait for the lock time of its login).
	opened atomic.Bool
	// onEntry, if not nil, is told of the next start point, and fault is the class of the last break
	// since data arrived (checks.go); guarded by mu.
	onEntry func()
	fault   problem
}

// losses are the losses of a reception: gaps of the video PID seen by the checker, access points
// dropped as damaged, and for a multicast stream (multicast) the gaps its receiver counted on the
// reception's own sockets and the datagrams their readers dropped because the reception fell
// behind.
type losses struct {
	videoGaps, damaged       uint64
	multicast                bool
	sourceGaps, queueDropped int64
}

// attrs are the fields of the losses, counts only (K31-S-01).
func (l losses) attrs() []any {
	a := []any{"video_gaps", l.videoGaps, "damaged_raps", l.damaged}
	if l.multicast {
		a = append(a, "source_gaps", l.sourceGaps, "queue_dropped", l.queueDropped)
	}
	return a
}

// groupCounts counts the multicast receptions of the service that hold a joined group (open) and
// those of them whose group delivered data since the join (delivering). Logged with a fault of
// 8.5, they tell one silent group from a network in which no group delivers.
type groupCounts struct{ open, delivering atomic.Int64 }

// Reasons of a reception that ends without a problem (the line «live reception ended»).
const (
	endStopped = "stopped"  // stopped by the service: the source changed or went, the server stops
	endGaveWay = "gave_way" // gave way to a viewer or to the limit of warm channels (7.2)
	endIdle    = "idle"     // no viewer, hold or keeping warm left, after the linger
)

// newReception returns a reception that opens its connections with open. onEnd, if not nil, is
// called once when it ended, with the problem of a disturbed source (problemNone when stopped).
func newReception(open opener, log *slog.Logger, scrub func(string) string, onEnd func(problem)) *reception {
	ctx, cancel := context.WithCancel(context.Background())
	return &reception{
		open: open, log: log, scrub: scrub, waits: recoveryWaits, onEnd: onEnd,
		ring: newRing(), ctx: ctx, cancel: cancel, done: make(chan struct{}), state: stateReceiving,
	}
}

// prepare takes a reception slot of the login for p and returns a reception of src that does
// not run yet (5.6: the slot is taken before the connection opens). The caller attaches its viewer
// and starts it afterwards: a reception that ends at once takes no viewer any more. Every
// connection of a limited login waits for its turn and the lock time (slots.setup). When the
// reception ended, its transport's idle connections are closed, the slot is given back, and then
// onEnd (if not nil) gets the problem of a disturbed source. Error texts of the reception are
// logged only through the source's scrubber. open replaces src.Open when it is not nil (the
// opener seam of the service tests, build plan D.9); src may then be nil.
func prepare(sl *slots, key loginKey, p purpose, src receiver, open opener, sc *scrubber, log *slog.Logger, onEnd func(problem)) (*reception, error) {
	if err := sl.acquire(key, p); err != nil {
		return nil, err
	}
	if open == nil {
		if src == nil {
			sl.release(key, false)
			return nil, errNoReceiver
		}
		open = src.Open
	}
	var opened atomic.Bool
	return newReception(gated(sl, key, open, &opened), log, sc.text, func(pr problem) {
		if src != nil {
			src.CloseIdle()
		}
		sl.release(key, opened.Load())
		if onEnd != nil {
			onEnd(pr)
		}
	}), nil
}

// gated sets every connection of open up through the queue and the lock time of its login, and
// tells the login when the provider refused one for its limit. opened, if not nil, is set once a
// connection opened: the slot then gives the lock time a new start when it is given back.
func gated(sl *slots, key loginKey, open opener, opened *atomic.Bool) opener {
	return func(ctx context.Context) (io.ReadCloser, error) {
		if ctx.Value(heldAttempt{}) != nil {
			// The attempt of a reception that holds on for a recording teaches the login no lock
			// time and gives the queue up to any other setup (concept 32, tap.go).
			return sl.openHeld(ctx, key, open, opened)
		}
		done, err := sl.setup(ctx, key)
		if err != nil {
			return nil, err
		}
		body, err := open(ctx)
		if err == nil && opened != nil {
			opened.Store(true)
		}
		done(limitRefusal(err))
		return body, err
	}
}

// limitRefusal reports an answer with which a provider refuses a connection for the limit of the
// login (build plan B.10): 429, 458, 509 and 503. 401 and 403 stay a rejected login.
func limitRefusal(err error) bool {
	var status *source.StatusError
	if !errors.As(err, &status) {
		return false
	}
	switch status.Code {
	case 429, 458, 509, 503:
		return true
	}
	return false
}

// start runs the reception in its goroutine.
func (rc *reception) start() { go rc.run() }

// attach adds a viewer; false when the reception is ending (wait for done, then start a new one).
func (rc *reception) attach() (*viewer, bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ending {
		return nil, false
	}
	rc.viewers++
	rc.watched = true
	rc.idleSince = time.Time{}
	rc.quiet = false // a viewer gets the whole ladder and the normal lines (5.7)
	// And at once, also of a reception that holds on for a recording (holdOn).
	rc.resumeLocked()
	rc.stopRejoinLocked()
	return &viewer{r: rc.ring, release: rc.detach}, true
}

// attachFeed adds the viewer through which a conversion reads the reception (conversionInput). It
// keeps the reception running as long as the conversion runs, but it is no viewer of 7.2: a
// reception read only by conversions gives way like one without a viewer (yieldRank), since a
// viewer of the form holds the original reception with a viewer of its own.
func (rc *reception) attachFeed() (*viewer, bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ending || rc.parked { // parked (holdOn): it does not receive, as one that ended disturbed
		return nil, false
	}
	rc.viewers++
	rc.feeds++
	if rc.viewers == rc.feeds && rc.idleSince.IsZero() {
		rc.idleSince = time.Now()
	}
	// A running linger goes on: a conversion keeps no reception warm beyond it (7.2).
	return &viewer{r: rc.ring, release: rc.detachFeed}, true
}

// detach removes a viewer. The last one leaves the reception to idleLocked.
func (rc *reception) detach(byServer bool) { rc.drop(byServer, false) }

// detachFeed removes the viewer of a conversion (attachFeed).
func (rc *reception) detachFeed(byServer bool) { rc.drop(byServer, true) }

func (rc *reception) drop(byServer, feed bool) {
	rc.mu.Lock()
	rc.viewers--
	if feed {
		rc.feeds--
	}
	idle := rc.viewers == 0 && !rc.ending
	switch {
	case idle:
		rc.idleLocked(byServer)
	case !feed && rc.viewers == rc.feeds && !rc.ending:
		// Only conversions read it on: it is without a viewer from now, and its linger starts now
		// (7.2), not again when the conversions went.
		idle = true
		rc.idleLocked(byServer)
	}
	onIdle := rc.onIdle
	rc.mu.Unlock()
	if idle && onIdle != nil {
		onIdle()
	}
}

// hold keeps the reception warm as a neighbour; false when it is ending.
func (rc *reception) hold() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ending {
		return false
	}
	rc.holds++
	if rc.viewers == 0 && rc.idleSince.IsZero() {
		rc.idleSince = time.Now()
	}
	rc.stopRejoinLocked()
	return true
}

// unhold gives a neighbour hold back; the last one leaves the reception to idleLocked.
func (rc *reception) unhold() {
	rc.mu.Lock()
	rc.holds--
	idle := rc.viewers == 0 && rc.holds == 0 && !rc.ending
	if idle {
		rc.idleLocked(false)
	}
	onIdle := rc.onIdle
	rc.mu.Unlock()
	if idle && onIdle != nil {
		onIdle()
	}
}

// setKept switches keeping warm on or off; off leaves an idle reception to idleLocked.
func (rc *reception) setKept(on bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.kept == on || rc.ending {
		return
	}
	rc.kept = on
	if rc.viewers == 0 && rc.idleSince.IsZero() {
		rc.idleSince = time.Now()
	}
	switch {
	case on:
		rc.stopRejoinLocked()
	case rc.viewers == 0 && rc.holds == 0:
		rc.idleLocked(false)
	}
}

// idleLocked decides what a reception without a viewer does (7.2): kept warm or held by a
// neighbour it runs on; otherwise it lingers for linger (after a fetch the server ended at least
// rejoinWait, so the device can come back) and then ends, or it ends at once. The inputs of
// conversions (attachFeed) do not hold it beyond the linger.
func (rc *reception) idleLocked(byServer bool) {
	if rc.idleSince.IsZero() {
		rc.idleSince = time.Now()
	}
	if rc.kept || rc.holds > 0 || rc.taps > 0 { // a recording holds it as well (concept 32, untap)
		return
	}
	if rc.rejoin != nil {
		return // the linger runs since the last viewer left; only conversions read on meanwhile
	}
	wait := rc.linger
	if byServer {
		wait = max(wait, rejoinWait)
	}
	if wait <= 0 {
		rc.stopLocked(endIdle)
		return
	}
	rc.stopRejoinLocked()
	rc.rejoin = time.AfterFunc(wait, func() {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		if rc.viewers == rc.feeds && rc.holds == 0 && !rc.kept && rc.taps == 0 {
			rc.stopLocked(endIdle)
		}
	})
}

func (rc *reception) stopRejoinLocked() {
	if rc.rejoin != nil {
		rc.rejoin.Stop()
		rc.rejoin = nil
	}
}

// isEnding reports a reception that was stopped and has not ended yet.
func (rc *reception) isEnding() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.ending
}

// yieldRank tells how a reception without a viewer gives way to a viewer (7.2): neighbours (0)
// before lingering (1) before kept-warm receptions (2), the oldest first (since). ok is false
// for a reception with a viewer, which never gives way, and for one that is ending. The viewers of
// conversions (attachFeed) do not count: a reception read only by them lingers (rank 1) unless
// it is kept or held. A reception with the tap of a recording never gives way either (concept 32,
// K32-T-01).
func (rc *reception) yieldRank() (rank int, since time.Time, ok bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.viewers > rc.feeds || rc.taps > 0 || rc.ending {
		return 0, time.Time{}, false
	}
	switch {
	case rc.kept:
		rank = 2
	case rc.holds > 0:
		rank = 0
	default:
		rank = 1
	}
	return rank, rc.idleSince, true
}

// stop ends the reception; viewers end with errStopped.
func (rc *reception) stop() { rc.stopFor(endStopped) }

// stopFor is stop with the reason the line «live reception ended» names.
func (rc *reception) stopFor(reason string) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.stopLocked(reason)
}

func (rc *reception) stopLocked(reason string) {
	if rc.endReason == "" {
		rc.endReason = reason
	}
	rc.ending = true
	rc.cancel()
}

// retryQuietly makes the reception the quiet retry of a kept-warm channel whose last reception
// ended disturbed with p (5.7 «ruhig alle 60 s»): one attempt, logged at Debug, the channel stays
// disturbed with p until data arrives; then it logs that it recovered and calls onRecover. Call it
// before start.
func (rc *reception) retryQuietly(p problem, onRecover func()) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.quiet, rc.pending, rc.onRecover = true, true, onRecover
	rc.state, rc.problem = stateDisturbed, p
}

// ladder returns the waits of the recovery: none for a quiet retry.
func (rc *reception) ladder() []time.Duration {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.quiet {
		return nil
	}
	return rc.waits
}

func (rc *reception) isQuiet() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.quiet
}

// retryPending reports a quiet retry that has not delivered yet: its end keeps the channel's
// problem.
func (rc *reception) retryPending() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.pending
}

// recovered ends a quiet retry once data arrived: from now on the reception recovers and logs as
// any other.
func (rc *reception) recovered() {
	rc.mu.Lock()
	was, onRecover := rc.pending, rc.onRecover
	rc.quiet, rc.pending = false, false
	rc.mu.Unlock()
	if !was {
		return
	}
	rc.log.Info("live reception recovered")
	if onRecover != nil {
		onRecover()
	}
}

// status returns the state and, when disturbed, the problem.
func (rc *reception) status() (state, problem) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.state, rc.problem
}

func (rc *reception) setState(s state, p problem) {
	rc.mu.Lock()
	rc.state, rc.problem = s, p
	rc.mu.Unlock()
}

func (rc *reception) run() {
	defer close(rc.done)
	err := rc.guardedLoop()
	p := problemNone
	if !errors.Is(err, errStopped) {
		p = classify(err)
		rc.setState(stateDisturbed, p)
		attrs := []any{"problem", string(p), "err", rc.scrub(err.Error())}
		var nt *notTSError
		if errors.As(err, &nt) {
			// What the source sent instead, as a computed class and a count, never its bytes.
			attrs = append(attrs, "content", nt.content, "received_bytes", nt.received)
		}
		attrs = append(attrs, rc.faultAttrs(err)...)
		if rc.isQuiet() {
			// The quiet retry of a kept-warm channel (5.7): its state did not change.
			rc.log.Debug("live reception still disturbed", attrs...)
		} else {
			rc.log.Warn("live reception disturbed", attrs...)
		}
	} else {
		rc.mu.Lock()
		reason := rc.endReason
		rc.mu.Unlock()
		if reason == "" {
			reason = endStopped // the receiver was closed (source changed or removed)
		}
		rc.log.Info("live reception ended", append([]any{"reason", reason, "delivered", rc.delivered}, rc.loss.attrs()...)...)
	}
	rc.leaveGroup()
	rc.mu.Lock()
	rc.ending = true
	if rc.rejoin != nil {
		rc.rejoin.Stop()
	}
	rc.mu.Unlock()
	rc.cancel()
	rc.ring.end(err)
	if rc.onEnd != nil {
		rc.onEnd(p)
	}
}

// guardedLoop runs loop and turns a panic (a broken reader, a bug in the checker) into the end of
// this reception as unreachable, so the server, the slot and the other receptions stay intact.
// The panic value is not logged: it may hold bytes of the other side.
func (rc *reception) guardedLoop() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errPanic
		}
	}()
	return rc.loop()
}

// loop connects, pumps and recovers until the reception is stopped or the source is disturbed.
func (rc *reception) loop() error {
	failures, refusals := 0, 0
	connected := false
	fault := problemNone // the multicast fault of the last attempt (8.5)
	for {
		body, err := rc.open(rc.attemptCtx())
		if err == nil {
			rc.opened.Store(true)
			rc.joinGroup()
		}
		// A conversion whose original reception ended ends as stopped (compat.ErrInputEnded).
		if rc.ctx.Err() != nil || errors.Is(err, source.ErrClosed) || errors.Is(err, compat.ErrInputEnded) {
			if err == nil {
				_ = body.Close()
			}
			return errStopped
		}
		if limitRefusal(err) {
			// The login learned its lock time (gated); the next setup waits for it.
			if refusals++; refusals >= 2 {
				err = fmt.Errorf("%w: %w", errLimitRefused, err)
				// With the tap of a recording it holds on: one attempt after the highest lock time.
				if end := rc.holdOn(err, max(tapRetryEvery, lockMax)); end != nil {
					return end
				}
				refusals, failures = 1, 0
			}
			continue
		}
		if err == nil {
			refusals = 0 // two refusals in a row end the reception, not two over its whole life
			if connected {
				rc.newGenerationFor("reconnect") // a new connection is a new generation (5.7)
			}
			connected = true
			if fault == problemNone && !rc.retryPending() {
				rc.setState(stateReceiving, problemNone)
			} // else the fault, or the problem of a quiet retry, stays visible until data arrives (pump, 8.5)
			began := time.Now()
			var started bool
			started, err = rc.pump(body)
			_ = body.Close()
			if rc.ctx.Err() != nil || errors.Is(err, compat.ErrInputEnded) {
				return errStopped
			}
			if started && time.Since(began) >= recoveredAfter {
				failures = 0
			}
		}
		if final(err) || failures == len(rc.ladder()) {
			// With the tap of a recording it holds on after the ladder: one attempt every
			// tapRetryEvery, never after a final problem (concept 32, K32-T-06).
			if final(err) {
				return err
			}
			if end := rc.holdOn(err, tapRetryEvery); end != nil {
				return end
			}
			failures = 0
			continue
		}
		fault = multicastFault(err)
		rc.broke(classify(err))
		rc.setState(stateRecovering, fault)
		rc.log.Info("live reception broken, reconnecting", append([]any{"attempt", failures + 1, "err", rc.scrub(err.Error())},
			rc.faultAttrs(err)...)...)
		rc.leaveGroup()
		t := time.NewTimer(rc.ladder()[failures])
		failures++
		select {
		case <-t.C:
		case <-rc.ctx.Done():
			t.Stop()
			return errStopped
		}
	}
}

// joinGroup counts the group of a multicast reception as open after a connection opened.
func (rc *reception) joinGroup() {
	if rc.groups == nil || rc.joined {
		return
	}
	rc.joined, rc.joinDelivered = true, false
	rc.groups.open.Add(1)
}

// leaveGroup stops counting the group of the last connection, once its fault was logged.
func (rc *reception) leaveGroup() {
	if !rc.joined {
		return
	}
	rc.joined = false
	rc.groups.open.Add(-1)
	if rc.joinDelivered {
		rc.joinDelivered = false
		rc.groups.delivering.Add(-1)
	}
}

// arrived records that the connection delivered data: the reception delivered, and its group
// delivers since the join.
func (rc *reception) arrived() {
	rc.delivered = true
	if rc.joined && !rc.joinDelivered {
		rc.joinDelivered = true
		rc.groups.delivering.Add(1)
	}
}

// faultAttrs are the fields of a problem line beyond the error: what a silent multicast socket
// received (source.SilenceError) and, for a multicast reception, how many groups of the service
// are open and deliver. Counts only, never an address, a group or a port (K31-S-01).
func (rc *reception) faultAttrs(err error) []any {
	var attrs []any
	var se *source.SilenceError
	if errors.As(err, &se) {
		attrs = append(attrs, "datagrams", se.Datagrams, "foreign", se.Foreign, "queue_dropped", se.QueueDropped)
		if se.ForeignType >= 0 {
			attrs = append(attrs, "foreign_rtp_type", se.ForeignType)
		}
	}
	if rc.groups != nil {
		attrs = append(attrs, "groups_open", rc.groups.open.Load(), "groups_delivering", rc.groups.delivering.Load())
	}
	return attrs
}

func (rc *reception) newGeneration() { rc.newGenerationFor("") }

// newGenerationFor starts a new generation and records why (ring.genReason).
func (rc *reception) newGenerationFor(reason string) {
	rc.ring.mu.Lock()
	rc.ring.newGenerationLocked()
	rc.ring.genReason = reason
	rc.ring.mu.Unlock()
	rc.ring.notify()
}

// pump reads one connection until it breaks. It reports whether the connection delivered a start
// point. The connection is closed from outside when the reception stops or no packet passed the
// checker for noDataTimeout (bytes alone, null packets or garbage after the lock, do not count),
// which ends the blocked read.
func (rc *reception) pump(body io.ReadCloser) (bool, error) {
	stop := context.AfterFunc(rc.ctx, func() { _ = body.Close() })
	defer stop()
	var silent atomic.Bool
	watchdog := time.AfterFunc(noDataTimeout, func() {
		silent.Store(true)
		_ = body.Close()
	})
	defer watchdog.Stop()

	if hs, ok := body.(interface{ TargetDuration() time.Duration }); ok {
		// A viewer of an HLS source starts at least one target duration back (5.3), else the
		// picture stops at every segment change.
		rc.ring.mu.Lock()
		rc.ring.lead = hs.TargetDuration()
		rc.ring.mu.Unlock()
	}
	f := feeder{ring: rc.ring, checker: ts.NewChecker()}
	lossy, _ := body.(interface {
		Losses() (gaps, queueDropped int64)
	}) // a multicast stream
	defer func() {
		rc.loss.videoGaps += f.checker.VideoGaps()
		rc.loss.damaged += f.damaged
		if lossy != nil {
			gaps, dropped := lossy.Losses()
			rc.loss.multicast = true
			rc.loss.sourceGaps += gaps
			rc.loss.queueDropped += dropped
		}
	}()
	var damagedLogged uint64
	buf := make([]byte, readChunk)
	arrived := false
	// head and received tell what an answer without a packet grid was (notTSError).
	head := make([]byte, 0, contentHead)
	var received int64
	notTS := func(err error) error {
		return &notTSError{err: err, content: contentClass(head, received), received: received}
	}
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if received == 0 {
				rc.arrived()
			}
			received += int64(n)
			if !f.aligner.Locked() && len(head) < contentHead {
				head = append(head, buf[:min(n, contentHead-len(head))]...)
			}
			passed, ferr := f.feed(buf[:n])
			if f.damaged > damagedLogged {
				rc.log.Debug("live access point dropped as damaged", "dropped", f.damaged-damagedLogged)
				damagedLogged = f.damaged
			}
			if f.learned {
				f.learned = false
				if rc.onFormats != nil {
					rc.onFormats(f.formats)
				}
			}
			if passed > 0 {
				watchdog.Reset(noDataTimeout)
				if !arrived {
					arrived = true
					rc.setState(stateReceiving, problemNone) // ends a fault of 8.5 shown while recovering
					rc.broke(problemNone)
					rc.recovered()
				}
			}
			if f.entry && ferr == nil {
				f.entry = false
				rc.entryPoint()
			}
			if ferr != nil {
				if errors.Is(ferr, ts.ErrNotMPEGTS) {
					ferr = notTS(ferr)
				}
				return f.started, ferr
			}
		}
		if err != nil {
			switch {
			case silent.Load():
				return f.started, errNoData
			case multicastFault(err) != problemNone:
				return f.started, err // a group without data is no answer of another kind (8.5)
			case !f.aligner.Locked():
				// A source that ends before a packet grid answered with something else.
				return f.started, notTS(fmt.Errorf("%w: %w", ts.ErrNotMPEGTS, err))
			case errors.Is(err, io.EOF):
				return f.started, errors.New("live: the source closed the stream")
			}
			return f.started, fmt.Errorf("live: read from the source: %w", err)
		}
	}
}

// feeder is the write path of one connection: aligner, checker, stream clock, ring.
type feeder struct {
	ring      *ring
	aligner   ts.Aligner
	checker   *ts.Checker
	clock     streamClock
	encrypted bool
	started   bool // a start point arrived on this connection
	entry     bool // one arrived since the reception was told last
	passed    int  // packets of the current feed that went into the ring
	formats   []string
	learned   bool   // formats changed with the tables of the current feed
	damaged   uint64 // access points dropped as damaged on this connection
}

// feed writes one read into the ring under one lock and wakes the viewers once. It returns how
// many packets passed the checker into the ring.
func (f *feeder) feed(b []byte) (int, error) {
	r := f.ring
	r.mu.Lock()
	f.passed = 0
	err := f.aligner.Feed(b, f.packet)
	passed := f.passed
	r.mu.Unlock()
	r.notify()
	if err != nil {
		return passed, err
	}
	if f.encrypted {
		return passed, errEncrypted
	}
	return passed, nil
}

// packet handles one packet with the ring's write lock held.
func (f *feeder) packet(pkt []byte) {
	if f.encrypted {
		return
	}
	res := f.checker.Feed(pkt)
	if res.Encrypted {
		f.encrypted = true
		return
	}
	r := f.ring
	if res.FormatChange {
		r.newGenerationLocked()
		r.genReason = "format_change"
		f.clock = streamClock{}
	}
	now := time.Now()
	if f.clock.observe(now, res.PCR, res.HasPCR) {
		r.newGenerationLocked()
		r.genReason = "clock_jump"
		f.clock = streamClock{}
		f.clock.observe(now, res.PCR, res.HasPCR)
	}
	if res.TablesChanged {
		r.setTablesLocked(f.checker.Tables())
		if nf := f.checker.Formats(); f.formats == nil || !slices.Equal(nf, f.formats) {
			f.formats, f.learned = nf, true
			r.formats = nf
		}
	}
	if !res.Pass() {
		return
	}
	r.appendLocked(pkt, f.clock.now)
	f.passed++
	// The access unit of the last access point ended: an intact one becomes a start point, a
	// damaged one leaves the ring (5.4). Before a new mark: RAPEnd belongs to the earlier one.
	if res.RAPEnd != ts.RAPEndNone && r.endRAPLocked(res.RAPEndBack, res.RAPEnd == ts.RAPEndDamaged) {
		f.damaged++
	}
	if res.RAP != ts.RAPNone {
		r.markRAPLocked(res.RAPBack, res.RAP, true)
		r.scan = scanOf(f.checker.Interlaced()) // before the viewers wake (feed notifies them)
		f.started, f.entry = true, true
	}
}

// streamClock is the stream time of one generation: PCR deltas once the program clock is seen;
// before that, and for sources without PCR, the arrival time (arrival substitute, 5.4).
type streamClock struct {
	began    bool
	base     time.Time // wall clock at the first packet (arrival substitute)
	pcrSeen  bool
	lastPCR  uint64
	lastWall time.Time
	now      time.Duration
}

// observe advances the clock by one packet; true if the PCR jumped against the wall clock: more
// than pcrJumpAhead ahead of the wall time since the last PCR, or more than pcrJumpBack back. A
// stall of the source (stream time behind the wall clock) is no jump, nor is the wrap of the PCR.
func (c *streamClock) observe(wall time.Time, pcr uint64, has bool) bool {
	if !c.began {
		c.began, c.base = true, wall
	}
	if !has {
		if !c.pcrSeen {
			c.now = wall.Sub(c.base)
		}
		return false
	}
	if !c.pcrSeen {
		c.pcrSeen, c.lastPCR, c.lastWall = true, pcr, wall
		c.now = wall.Sub(c.base)
		return false
	}
	d := ts.PCRDelta(c.lastPCR, pcr)
	if d-wall.Sub(c.lastWall) > pcrJumpAhead || d < -pcrJumpBack {
		return true
	}
	if d < 0 {
		// A small step back (reordered or jittered PCR) is no jump; the clock keeps its last PCR,
		// or the step forward after it would be counted twice and the clock would run ahead.
		return false
	}
	c.now += d
	c.lastPCR, c.lastWall = pcr, wall
	return false
}

// multicastFault returns the fault of section 8.5 that err names (companion missing, a group
// without data, a group that stopped), problemNone for every other error. A reception shows it
// while it recovers, so the administration names it 5 s after the join (K31-F-33).
func multicastFault(err error) problem {
	switch p := classify(err); p {
	case problemCompanionMissing, problemNoMulticastData, problemMulticastStopped:
		return p
	}
	return problemNone
}

// unplayableOf is the reason a channel is marked unplayable after its reception ended with err
// (B.14, 9.4), "" when the end says nothing about the channel itself.
func unplayableOf(err error) string {
	switch {
	case errors.Is(err, errEncrypted):
		return model.LiveUnplayableEncrypted
	case errors.Is(err, source.ErrHLSEncrypted):
		return model.LiveUnplayableEncryptedHLS
	case errors.Is(err, source.ErrHLSSeparateAudio):
		return model.LiveUnplayableSeparateAudio
	}
	return ""
}

// endErr is why the reception ended, nil while it runs.
func (rc *reception) endErr() error {
	rc.ring.mu.RLock()
	defer rc.ring.mu.RUnlock()
	return rc.ring.err
}

// final reports whether err ends the reception without a new attempt (5.7, plan D.4).
func final(err error) bool {
	switch classify(err) {
	case problemAuthRejected, problemNotMPEGTS, problemEncrypted, problemGrantMissing, problemAddressChanged, problemConversionFailed,
		problemUnsupported:
		return true
	}
	return false
}

// classify maps the error of a reception to its problem class.
func classify(err error) problem {
	var status *source.StatusError
	switch {
	case errors.Is(err, source.ErrAuthRejected):
		return problemAuthRejected
	case errors.Is(err, grants.ErrAddressChanged):
		return problemAddressChanged
	case errors.Is(err, grants.ErrGrantMissing):
		return problemGrantMissing
	case errors.Is(err, netguard.ErrRefused):
		return problemLocalRefused
	case errors.As(err, &status):
		return problemHTTPStatus
	case errors.Is(err, ts.ErrNotMPEGTS), errors.Is(err, source.ErrHLSContent), errors.Is(err, source.ErrHLSPlaylist):
		return problemNotMPEGTS
	case errors.Is(err, source.ErrHLSEncrypted):
		return problemEncrypted
	case errors.Is(err, source.ErrHLSSeparateAudio), errors.Is(err, source.ErrHLSFMP4), errors.Is(err, source.ErrHLSLimit):
		return problemUnsupported
	case errors.Is(err, errEncrypted):
		return problemEncrypted
	case errors.Is(err, errNoData):
		return problemNoData
	case errors.Is(err, companion.ErrMissing):
		return problemCompanionMissing
	case errors.Is(err, source.ErrNoMulticastData):
		return problemNoMulticastData
	case errors.Is(err, source.ErrMulticastStopped):
		return problemMulticastStopped
	case errors.Is(err, compat.ErrDisturbed):
		return problemConversionFailed
	}
	return problemUnreachable
}
