package live

import (
	"context"
	"errors"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// stream is the one receiver of a channel (T-2): one connection, one ring, any number of holds.
// Its goroutine runs the connection attempts, the reconnect ladder and the patterns of
// architecture 5.3; everything else talks to it through Service.mu, its context and wake.
type stream struct {
	s         *Service
	channelID int64
	hub       *hub.Hub
	ring      int64 // reserved bytes of the ring
	length    time.Duration
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{} // closed when the stream ended and its connection is closed
	ready     chan struct{} // closed when it ran for the first time
	readyOnce sync.Once
	wake      chan struct{} // one pending wake: a new holder, a command

	// under Service.mu
	ch          Channel
	cur         Entry // the entry of the current or last attempt, without its target
	holds       map[*Hold]struct{}
	state       string
	since       time.Time // start of the receiver
	stateSince  time.Time
	idleSince   time.Time // when the last hold went
	graceOwner  string
	grace       *time.Timer
	hidden      bool // channel disabled, missing or deleted: no new holder, no grace (T-29)
	ending      bool
	endErr      *StreamError
	endCause    string // event code of the end
	attempt     int    // reconnect attempt shown, 0 = none
	nextTry     time.Time
	gotByte     bool
	running     time.Time // when the current connection ran; zero before
	lastErr     string
	resetLadder bool      // a command: the ladder starts again
	lastKick    time.Time // the last attempt at once for a new holder (at most one a minute)
	prevStream  int64     // the entry of the previous attempt
	connCancel  context.CancelCauseFunc
	shortRing   bool             // the ring could not grow: «Startpuffer verkürzt»
	paramsOf    int64            // the entry whose parameters this stream wrote (T-22, stream_params.go)
	udp         *ingest.UDPStats // the counters of the last UDP or RTP receive (stage H); nil: none
	udpLive     udpStatser       // the UDP or RTP receiver running now; nil: none

	// Stage 3: fallback sources (fallback.go) and monitoring (monitor.go).
	known       []Entry               // the entries of the last pick in rank order, without targets
	quar        map[int64]*quarantine // failed entries of this stream, by entry
	mainID      int64                 // the first usable entry in rank at the last pick
	forceEntry  int64                 // the entry of the next attempt (a command, the return)
	switchWhy   string                // the code of the next event source_switched
	switches    int                   // changes to another entry since the start
	switchedAt  time.Time             // the last change to another entry
	frozenBy    string                // what ended the attempt as a stall: clock, no_audio, no_video
	downSince   time.Time             // when the stream lost its connection; zero while it runs
	paramsSince time.Time             // a new section: the parameters count from then on
	restart     bool                  // started as the restart of a deferred channel (restartingLocked)
	placeFor    *stream               // this stream ends: the viewer's stream its place counts for (claimPlaceLocked)

	// Stage 5: the tracks the source of the current attempt delivers outside the TS (U-16), which
	// a recording does not keep (recording_holds.go).
	outOfStream []dvr.Track
}

func (st *stream) isReady() bool {
	select {
	case <-st.ready:
		return true
	default:
		return false
	}
}

func (st *stream) setStateLocked(state string) {
	if st.state != state {
		st.state, st.stateSince = state, st.s.now()
	}
}

// poke wakes the stream's goroutine (non-blocking).
func (st *stream) poke() {
	select {
	case st.wake <- struct{}{}:
	default:
	}
}

// Causes of a cancelled attempt.
var (
	errKick   = errors.New("reconnect")
	errFrozen = errors.New("frozen")
)

// run is the goroutine of the stream. A panic in it is caught here: the stream ends with
// «liefert ungültige Daten», its holders get the code, and the server and every other stream run
// on (architecture 9, security 6.4).
func (st *stream) run() {
	defer st.s.wg.Done()
	defer func() {
		if p := recover(); p != nil {
			st.s.log.Error("live stream failed", "channel_id", st.channelID, "stack", string(debug.Stack()))
			st.s.mu.Lock()
			st.s.endLocked(st, &StreamError{Code: CodeInvalidData}, "invalid_data")
			st.s.mu.Unlock()
		}
		st.finish()
	}()
	if err := st.loop(); err != nil {
		cause := err.Code
		if err.cause != "" {
			cause = err.cause
		}
		st.s.mu.Lock()
		st.s.endLocked(st, err, cause)
		st.s.mu.Unlock()
	}
}

// loop connects, receives and reconnects until the stream ends. It returns the error of an end
// it decided itself; nil when someone else ended it.
func (st *stream) loop() *StreamError {
	s := st.s
	ladder := 0      // attempts on the ladder since the last healthy run
	rejectTries := 0 // further attempts after a rejection of pattern A
	gaveWay := false // a durable channel gave way in this series of attempts
	displaced := false
	stale := 0 // entries older than the known rule revision in a row
	for {
		if st.ctx.Err() != nil {
			return nil
		}
		e, ok, serr := st.pick()
		if serr != nil {
			return serr
		}
		if !ok {
			continue
		}
		src, client, serr := st.prepare(e)
		if serr != nil {
			return serr
		}
		if client == nil {
			// The entry raced with a change of its source: resolve again, a few times.
			if stale++; stale > 3 {
				return &StreamError{Code: CodeUnavailable}
			}
			if !st.sleep(s.k.ladder[0]) {
				return nil
			}
			continue
		}
		stale = 0
		err, kicked := st.receive(e, src, client)
		if st.ctx.Err() != nil {
			return nil
		}
		now := s.now()
		code := ingest.CodeOf(err)
		var ie *ingest.Error
		errors.As(err, &ie)

		s.mu.Lock()
		if st.resetLadder {
			st.resetLadder, ladder = false, 0
		}
		ran := !st.running.IsZero()
		healthy := ran && now.Sub(st.running) >= s.k.healthy
		wasRunning := st.state == StateRunning || st.state == StateGrace
		st.running = time.Time{}
		if code != "" && code != ingest.CodeStopped {
			st.lastErr = string(code)
			if !kicked && code != ingest.CodeSourceChanged {
				s.noteEntryLocked(st, string(code))
				if st.downSince.IsZero() {
					st.downSince = now
				}
				// Its recordings get a gap from the break until data comes again (11 13.3).
				s.recOutageLocked(st, outageReason(code, ran), now)
			}
		}
		if code == ingest.CodeStalled && !kicked {
			// A stall (05 9.2): no data or an HLS list that stands (the receive), a clock that stands
			// (the watch); a track without data ended it after its own event.
			switch by := st.frozenBy; by {
			case "", "clock":
				if by == "" {
					by = "no_data"
				}
				s.monEvent(st, EventFrozen, by, st.siteDetail())
			}
		}
		st.frozenBy = ""
		if ran {
			rejectTries, gaveWay = 0, false
		}
		if healthy {
			ladder = 0
		}
		holdless := len(st.holds) == 0
		s.mu.Unlock()

		switch {
		case kicked || code == ingest.CodeSourceChanged:
			// A command or a changed source: connect again at once with the rules in force.
			s.mu.Lock()
			if code == ingest.CodeSourceChanged {
				st.setStateLocked(StateConnecting)
			}
			s.mu.Unlock()
			continue
		case holdless:
			// Grace: nobody watches. A break of the source ends the stream at once, without a
			// reconnect, a ladder or a quarantine (04 5.3); it is logged.
			s.mu.Lock()
			s.endLocked(st, &StreamError{Code: CodeUnreachable}, string(code))
			s.mu.Unlock()
			return nil
		case permanent(code):
			// A retry does not heal it: this entry is done for the stream; another entry may serve.
			s.mu.Lock()
			other := st.hasOtherLocked(st.cur.StreamID, now)
			s.mu.Unlock()
			if !other {
				return &StreamError{Code: CodeUnreachable}
			}
		case code == ingest.CodeInvalidData:
			s.log.Error("live source delivers invalid data", "channel_id", st.channelID, "source_id", e.SourceID,
				"stack", string(stackOf(ie)))
		}

		if code == ingest.CodeDropped && ie.AfterData && !displaced {
			// Pattern B: a held stream broke within 10 s after another connection to the same
			// source was built. At most one change: the newer connection gives way to the
			// stream that had the viewers, which connects once at once; then single-stream
			// operation (04 5.3).
			s.mu.Lock()
			other, recent := src.recentConnector(st, now, s.k.patternWindow)
			if recent {
				s.markPatternLocked(src, st, patternDisplacement, now)
			}
			var wait <-chan struct{}
			if other != nil && st.keepsAgainstLocked(other) {
				s.endLocked(other, &StreamError{Code: CodeRejected}, "displaced")
				wait = other.done
			}
			s.mu.Unlock()
			if recent {
				displaced = true
				st.waitEnd(wait)
				continue
			}
		}

		if ie != nil && ie.Rejection() {
			s.mu.Lock()
			if st.precautionOnlyLocked() || st.restartingLocked() {
				// A precautionary attempt (the restart of a deferred channel counts as one) that is refused drops silently, without a retry and
				// never with «Zugang prüfen»; with another connection open it is pattern A (5.3).
				if src.otherOpenOrRecent(st, now, s.k.patternWindow) {
					s.markPatternLocked(src, st, patternRejection, now)
				}
				s.mu.Unlock()
				return &StreamError{Code: CodeRejected}
			}
			if src.otherOpenOrRecent(st, now, s.k.patternWindow) {
				// Pattern A: the source refuses a further connection. What is precautionary on
				// the source gives way first (giveWayLocked). A durable channel gives way only
				// for a viewer no place becomes free for, one in a series of attempts: at once,
				// or when all of them failed, so that the viewer's next one gets its connection.
				// The attempts come after 1 s and 2 s, at most three in all (AK-L-335), then it
				// gives up without a lock.
				s.markPatternLocked(src, st, patternRejection, now)
				last := rejectTries >= len(s.k.rejectRetries)
				var waits []<-chan struct{}
				if !last {
					waits = s.giveWayLocked(st, src)
				}
				if !gaveWay && st.waitsLocked() && (last || !src.claimPlaceLocked(st, now, s.k.patternWindow)) {
					if o := s.lastDurableLocked(st, src); o != nil {
						gaveWay = true
						if !last {
							o.placeFor = st
						}
						waits = append(waits, s.deferForLocked(o, src))
					}
				}
				if !last {
					d := s.k.rejectRetries[rejectTries]
					rejectTries++
					s.mu.Unlock()
					for _, w := range waits {
						st.waitEnd(w)
					}
					if !st.sleep(d) {
						return nil
					}
					continue
				}
				s.mu.Unlock()
				return &StreamError{Code: CodeRejected}
			}
			if code == ingest.CodeAuthRejected && s.accessRejectLocked(src, st, e.RulesRev, now) &&
				!st.hasOtherLocked(st.cur.StreamID, now) {
				// «Zugang prüfen» skips the source; without another entry the stream ends.
				s.mu.Unlock()
				return &StreamError{Code: CodeRejected}
			}
			s.mu.Unlock()
		}
		rejectTries, gaveWay = 0, false

		// Preloads and checks have no ladder: one attempt, then the end (04 5.3).
		s.mu.Lock()
		src.dropPlaceLocked(st)
		once := st.oneAttemptLocked()
		s.mu.Unlock()
		if once {
			return &StreamError{Code: startCode(code)}
		}

		// The failed entry goes into quarantine; the next attempt takes the next entry in rank
		// (fallback.go).
		s.mu.Lock()
		st.failedLocked(string(code), healthy, permanent(code), now)
		s.mu.Unlock()

		// The ladder: 1, 2, 5, 10, 20 s, reset after 60 s of healthy running (04 5.3).
		ladder++
		wait, ok := s.k.ladderWait(ladder)
		if !ok {
			return &StreamError{Code: startCode(code)}
		}
		s.mu.Lock()
		st.attempt = ladder
		st.nextTry = now.Add(wait)
		if wasRunning {
			s.event(st, "disturbed", string(code), st.siteDetail())
		}
		if st.isReady() {
			st.setStateLocked(StateReconnecting)
		}
		s.event(st, "reconnect", string(code), map[string]any{"attempt": ladder, "of": len(s.k.ladder)})
		s.mu.Unlock()
		if !st.sleep(wait) {
			return nil
		}
	}
}

// pick resolves the channel's entries for this attempt and takes the first usable one in rank
// order outside quarantine (fallback.go). ok false: resolve again (an entry raced with a change of
// its source).
func (st *stream) pick() (Entry, bool, *StreamError) {
	s := st.s
	rev := s.switchRev.Load()
	entries, err := s.res.Entries(st.ctx, st.channelID)
	if err != nil {
		if st.ctx.Err() != nil {
			return Entry{}, false, nil
		}
		s.log.Warn("live entries", "channel_id", st.channelID, "err", err)
		return Entry{}, false, &StreamError{Code: CodeUnavailable}
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switchRev.Load() != rev {
		return Entry{}, false, nil // the entries may have changed since the read (entriesChanged)
	}
	var usable []Entry
	known := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Skip != "" {
			continue
		}
		k := e
		k.Target = ingest.Target{} // only the goroutine keeps the secret values, for one attempt
		known = append(known, k)
		if st.usableLocked(e, now) {
			usable = append(usable, e)
		}
	}
	st.known = known
	why := st.switchWhy
	st.switchWhy = ""
	if e, ok := st.chooseLocked(usable, now); ok {
		prev := st.cur
		cur := e
		cur.Target = ingest.Target{}
		st.cur = cur
		if prev.StreamID != 0 && prev.StreamID != cur.StreamID {
			st.switchedLocked(prev.Rank, why, now)
			s.recSwitchedLocked(st, now) // a new part with «Quellwechsel» (AK-L-024)
		}
		return e, true, nil
	}
	return Entry{}, false, unusable(entries)
}

// unusable is the end of a stream none of whose entries can be connected to now, by the rule of
// model.LiveHealthOf: not_permitted when every entry that counts waits for the confirmation of its
// target in the home network, which is never connected (12 4.5). An entry of a source that is off or
// without its access does not count. The end names local_not_allowed in the log of the diagnosis
// (LA-12) when any entry that counts is.
func unusable(entries []Entry) *StreamError {
	var states []string
	skipped := true
	for _, e := range entries {
		switch e.Skip {
		case "source_disabled", "access_missing":
		case "":
			skipped = false
			states = append(states, "unknown")
		default:
			states = append(states, e.Skip)
		}
	}
	switch health, _, blocked := model.LiveHealthOf(states); {
	case health == model.LiveHealthNotPermitted:
		return &StreamError{Code: CodeNotPermitted, cause: model.LiveStreamBlocked, skipped: skipped}
	case blocked > 0:
		return &StreamError{Code: CodeUnavailable, cause: model.LiveStreamBlocked, skipped: skipped}
	}
	return &StreamError{Code: CodeUnavailable, skipped: skipped}
}

// prepare makes room for a connection to the source of e (04 5.3 «Vor einem Verbindungsaufbau»):
// streams of the same source without a hold end first and the server waits for the end of their
// connection, at most 1 s. In single-stream operation a viewer or a durable channel gets the one
// connection from what ranks below it on the source (giveWayLocked, lastDurableLocked); a holder
// that cannot gets
// «Quelle lehnt eine weitere Verbindung ab» while another connection is open. A nil client:
// resolve again.
func (st *stream) prepare(e Entry) (*source, *ingest.Client, *StreamError) {
	s := st.s
	s.mu.Lock()
	src := s.sourceLocked(e.SourceID)
	var waits []<-chan struct{}
	if src.single(s.now()) {
		waits = s.giveWayLocked(st, src)
		if o := s.lastDurableLocked(st, src); o != nil {
			waits = append(waits, s.deferForLocked(o, src))
		}
	}
	for _, o := range s.streams {
		if o == st || o.cur.SourceID != e.SourceID {
			continue
		}
		if !o.ending && len(o.holds) == 0 {
			s.endLocked(o, &StreamError{Code: CodeCapacity}, "connection")
		}
		if o.ending && !slices.Contains(waits, o.done) {
			waits = append(waits, o.done)
		}
	}
	s.mu.Unlock()
	for _, w := range waits {
		st.waitEnd(w)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if src.single(s.now()) && (src.otherConnected(st) != nil || s.reservedSourceLocked(src, st)) {
		// The one connection is taken, or a recording keeps it (11 3.3a, interpretation Z-6).
		return src, nil, &StreamError{Code: CodeRejected}
	}
	c, ok := s.clientLocked(src, e)
	if !ok {
		return src, nil, nil
	}
	return src, c, nil
}

// restartingLocked reports the restart of a deferred channel before it ran, without a consumer: it
// counts as a precautionary attempt, so it frees nothing and does not retry at once (04 5.3 rule 2,
// AK-L-337).
func (st *stream) restartingLocked() bool {
	return st.restart && !st.isReady() && st.consumersLocked() == 0
}

// giveWayLocked ends the streams on the source that are precautionary or without a hold, so that a
// viewer or a durable channel that starts gets a connection of a source that gives no further one
// (patterns A and B, 5.3; NF-3, AK-L-334, AK-L-335). A precautionary attempt, the restart of a
// deferred channel included, ends nothing. It returns the ends to wait for.
func (s *Service) giveWayLocked(st *stream, src *source) (waits []<-chan struct{}) {
	if st.stepLocked() < stepDurable || st.restartingLocked() {
		return nil
	}
	for _, o := range s.streams {
		if o != st && o.cur.SourceID == src.id && !o.ending && o.stepLocked() < stepDurable {
			s.endLocked(o, &StreamError{Code: CodeRejected}, causeGaveWay)
			waits = append(waits, o.done)
		}
	}
	return waits
}

// lastDurableLocked returns the durable channel that gives way on the source for a viewer on st: of
// those without a consumer that are connected, the one started last (8.2, AK-L-335). nil without
// one, and for a stream without a consumer (a durable channel never gives way for another one).
func (s *Service) lastDurableLocked(st *stream, src *source) *stream {
	if st.consumersLocked() == 0 {
		return nil
	}
	var last *stream
	for o := range src.open {
		if o != st && !o.ending && o.cur.SourceID == src.id && o.stepLocked() == stepDurable &&
			(last == nil || o.newestLocked(true).After(last.newestLocked(true))) {
			last = o
		}
	}
	return last
}

// deferForLocked ends the durable channel of o for a viewer who needs its connection: it is deferred
// (cause source, 5.3) and comes back by itself. It returns its end to wait for.
func (s *Service) deferForLocked(o *stream, src *source) <-chan struct{} {
	s.yieldLocked(o, src.id)
	s.endLocked(o, &StreamError{Code: CodeRejected}, causeGaveWay)
	return o.done
}

// receive makes one connection attempt and receives until it ends. kicked: a command ended it
// (reconnect now).
func (st *stream) receive(e Entry, src *source, c *ingest.Client) (err error, kicked bool) {
	s := st.s
	ctx, cancel := context.WithCancelCause(st.ctx)
	defer cancel(nil)
	s.mu.Lock()
	if st.ending {
		s.mu.Unlock()
		return &ingest.Error{Code: ingest.CodeStopped}, false
	}
	st.connCancel = cancel
	st.gotByte = false
	st.udp = nil
	st.outOfStream = nil
	newSource := st.prevStream != 0 && st.prevStream != e.StreamID
	st.prevStream = e.StreamID
	s.mu.Unlock()

	udp, group := udpEntry(e)
	var hls atomic.Bool // the source answered with a playlist
	firstByte := s.k.firstByte
	if udp {
		firstByte = s.k.stall // a UDP source without a datagram for 10 s is still (12 4.10)
	}
	o := ingest.Options{
		FirstByte: firstByte, Stall: s.k.stall, Running: s.k.runningDeadline(e.GOP),
		NewSource: newSource,
		Events: ingest.Events{
			Connect:   func() { st.onConnect(src) },
			Format:    func(f ingest.Format) { hls.Store(f == ingest.FormatHLS) },
			FirstByte: func() { st.onFirstByte(src) },
			Running:   func() { st.onRunning(src) },
			Subtitles: func(langs []string) { st.onSubtitles(langs) },
		},
	}
	rec, err := s.newReceiver(c, e.Target, o)
	if err != nil {
		return err, false
	}
	noAudio, noVideo := s.trackFlags(ctx, st.channelID)
	stop := st.watch(cancel, newSignal(s.k.mon, noAudio, noVideo, e.BitrateKbps), &hls)
	defer stop()
	u, isUDP := rec.(udpStatser)
	if isUDP && udp {
		s.mu.Lock()
		st.udpLive = u
		s.mu.Unlock()
	}
	err = rec.Run(ctx, st.hub)
	s.mu.Lock()
	if _, ok := src.open[st]; ok {
		// A connection we closed before its first byte counts as taken: the source had not refused
		// it, and it may hold its place.
		place := st.gotByte || ingest.CodeOf(err) == ingest.CodeStopped
		src.closedLocked(st, place, s.now(), s.k.patternWindow)
	}
	if isUDP && udp {
		st.udpLive = nil
		s.noteUDPLocked(st, e, group, u.Stats(), ingest.CodeOf(err), s.now())
	}
	st.connCancel = nil
	s.mu.Unlock()
	cause := context.Cause(ctx)
	if errors.Is(cause, errFrozen) && ingest.CodeOf(err) == ingest.CodeStopped {
		return &ingest.Error{Code: ingest.CodeStalled, AfterData: true}, false
	}
	return err, errors.Is(cause, errKick)
}

func (st *stream) onConnect(src *source) {
	s := st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	src.open[st] = now
	src.lastConnect, src.lastConnector = now, st
	if st.since.IsZero() {
		st.since = now
	}
	if !st.isReady() {
		st.setStateLocked(StateConnecting)
	}
}

func (st *stream) onFirstByte(src *source) {
	st.s.mu.Lock()
	st.gotByte = true
	src.takePlaceLocked(st)
	st.s.mu.Unlock()
}

func (st *stream) onRunning(src *source) {
	s := st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	st.running = s.now()
	st.attempt, st.nextTry = 0, time.Time{}
	st.downSince = time.Time{}
	delete(s.noPackets, st.channelID)
	s.accessOKLocked(src)
	s.noteEntryLocked(st, "")
	s.recRunningLocked(st)
	first := !st.isReady()
	if len(st.holds) == 0 && st.grace != nil {
		st.setStateLocked(StateGrace)
	} else {
		st.setStateLocked(StateRunning)
	}
	if first {
		st.readyOnce.Do(func() { close(st.ready) })
		s.event(st, "ingest_started", "", st.siteDetail())
	} else {
		s.event(st, "recovered", "", st.siteDetail())
	}
}

// onSubtitles notes the subtitle lists an HLS source delivers outside the TS (U-16, E-28-44 (a)):
// a recording does not keep them, and says so (AK-L-370).
func (st *stream) onSubtitles(langs []string) {
	tracks := make([]dvr.Track, 0, len(langs))
	for _, l := range langs {
		tracks = append(tracks, dvr.Track{Kind: "subtitles", Language: l})
	}
	st.s.mu.Lock()
	st.outOfStream = tracks
	st.s.mu.Unlock()
}

// watch checks the running receive once a second: a clock that stands while bytes flow ends the
// attempt like a stall (04 9 «Eingefrorener Strom»), the signal g looks at the tracks, the rates
// and the parameters (monitor.go), and a bitrate above the reservation reserves the ring anew if
// the budget allows (T-7). An HLS source delivers in bursts: its clock counts as standing only
// when segments still arrived a stall limit after it stood; a list that does not advance is the
// stall of the receiver, after the larger of the stall limit and 1.5 target durations (05 9.2).
func (st *stream) watch(cancel context.CancelCauseFunc, g *signal, hls *atomic.Bool) (stop func()) {
	s := st.s
	every := max(time.Duration(float64(time.Second)/s.k.scale), 10*time.Millisecond)
	var mu sync.Mutex
	idle := sync.NewCond(&mu)
	stopped, busy := false, false
	var t *time.Timer
	tick := func() {
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		busy = true
		mu.Unlock()
		defer func() {
			mu.Lock()
			busy = false
			if !stopped {
				t.Reset(every)
			}
			idle.Broadcast()
			mu.Unlock()
		}()
		stats := st.hub.Stats()
		now := time.Now()
		s.mu.Lock()
		runningSince := st.running
		running := !runningSince.IsZero()
		ring := st.ring
		paramsSince := st.paramsSince
		s.mu.Unlock()
		if running && paramsSince.After(runningSince) {
			runningSince = paramsSince
		}
		s.noteParams(st, stats, runningSince, s.now())
		if running {
			if fs := g.observe(stats, now); len(fs) > 0 {
				stall := false
				s.mu.Lock()
				for _, f := range fs {
					if f.params {
						st.paramsOf, st.paramsSince = 0, s.now() // a new probe of the parameters
					}
					if f.stall && !stall {
						stall, st.frozenBy = true, f.kind
					}
					s.monEvent(st, f.kind, f.code, f.detail)
				}
				s.mu.Unlock()
				if stall {
					cancel(errFrozen)
				}
			}
		}
		if running && !stats.ClockAdvance.IsZero() && now.Sub(stats.ClockAdvance) > s.k.stall &&
			(!hls.Load() || stats.LastArrival.Sub(stats.ClockAdvance) > s.k.stall) {
			s.mu.Lock()
			if st.frozenBy == "" {
				st.frozenBy = "clock"
			}
			s.mu.Unlock()
			cancel(errFrozen)
		}
		if running && hub.NeedsResize(stats.PeakBitrate, st.length, ring) {
			st.grow(hub.Reservation(stats.PeakBitrate, st.length))
		}
	}
	mu.Lock()
	t = time.AfterFunc(every, tick)
	mu.Unlock()
	// stop also waits for a tick that runs: after it no tick writes parameters or grows the ring
	// of an attempt that ended (review of stage 1a, open point).
	return func() {
		mu.Lock()
		stopped = true
		t.Stop()
		for busy {
			idle.Wait()
		}
		mu.Unlock()
	}
}

// grow reserves the ring anew with bytes. Without room the stream keeps its ring and runs on;
// a held stream never ends for this (04 5.3).
func (st *stream) grow(bytes int64) {
	s := st.s
	s.mu.Lock()
	ok := s.growLocked(st, bytes, s.limits)
	if !ok {
		st.shortRing = true
		s.mu.Unlock()
		return
	}
	old := st.ring
	st.ring = bytes
	s.mu.Unlock()
	if err := st.hub.Resize(bytes, 0); err != nil {
		s.mu.Lock()
		st.ring, st.shortRing = old, true
		s.mu.Unlock()
	}
}

// sleep waits d or until the stream is woken or ends; false when it ends.
func (st *stream) sleep(d time.Duration) bool {
	var due <-chan time.Time
	if st.s.k.after != nil {
		due = st.s.k.after(d)
	} else {
		t := time.NewTimer(d)
		defer t.Stop()
		due = t.C
	}
	select {
	case <-due:
	case <-st.wake:
	case <-st.ctx.Done():
		return false
	}
	return st.ctx.Err() == nil
}

// waitEnd waits for the end of another stream, at most endWait.
func (st *stream) waitEnd(done <-chan struct{}) {
	if done == nil {
		return
	}
	t := time.NewTimer(st.s.k.endWait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	case <-st.ctx.Done():
	}
}

// finish releases what the stream holds once its goroutine ends: the holds get the end code, the
// ring is freed, the stream leaves the registry («Endet» takes at most 1 s).
func (st *stream) finish() {
	s := st.s
	s.mu.Lock()
	if !st.ending {
		s.endLocked(st, &StreamError{Code: CodeUnreachable}, "")
	}
	if s.streams[st.channelID] == st {
		delete(s.streams, st.channelID)
	}
	for _, src := range s.sources {
		if _, ok := src.open[st]; ok {
			src.closedLocked(st, st.gotByte, s.now(), s.k.patternWindow)
		}
		src.dropPlaceLocked(st)
		if src.lastConnector == st {
			src.lastConnector = nil
		}
	}
	if src := s.sources[st.cur.SourceID]; src != nil {
		s.releaseClientLocked(src)
	}
	s.event(st, "ingest_ended", st.endCause, st.udpDetail(nil))
	close(s.streamEnded) // a recording that waits for a place or for its source tries again
	s.streamEnded = make(chan struct{})
	s.mu.Unlock()
	st.hub.Close(nil)
	close(st.done)
}

// siteDetail is the detail of an event: the host of the entry, never its address, and the
// counters of the last UDP receive (udpDetail).
func (st *stream) siteDetail() map[string]any {
	var d map[string]any
	if h := hostOf(st.cur.Site); h != "" {
		d = map[string]any{"host": h}
	}
	return st.udpDetail(d)
}

// permanent reports the errors a retry does not heal (DRM, not a stream, a forbidden target):
// they end the attempts on this source (04 5.3).
func permanent(code ingest.Code) bool {
	switch code {
	case ingest.CodeDRM, ingest.CodeUnsupported, ingest.CodeNotAStream, ingest.CodeLocalNotAllowed,
		ingest.CodeInvalidTarget, ingest.CodeUnsupportedScheme, ingest.CodeHTTPSDowngrade,
		ingest.CodeRedirectLimit, ingest.CodeRedirectLoop, ingest.CodeCertificate:
		return true
	}
	return false
}

// startCode maps the last error of an exhausted ladder to the code of the holders.
func startCode(code ingest.Code) string {
	switch code {
	case ingest.CodeNoPicture:
		return CodeNoPicture
	case ingest.CodeAuthRejected, ingest.CodeRateLimited:
		return CodeRejected
	case ingest.CodeInvalidData:
		return CodeInvalidData
	}
	return CodeUnreachable
}

func stackOf(e *ingest.Error) []byte {
	if e == nil {
		return nil
	}
	return e.Stack
}
