package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// The tap of a recording (concept 32 section 5, «Mitschnitt»): a reader of a channel's reception
// that is no viewer. It has no watcher, no watch time and no stream of a profile (K32-T-02); it
// holds the reception and its slot from OpenTap to Close (K32-T-53) and reads the ring with a read
// pointer of its own. Package live knows nothing of recordings: it offers the tap and the hint
// «Platz verfügbar» (NotifySlots), the recording service does the rest.

// Times and bounds of a tap (concept 32 sections 5.3 and 5.4).
const (
	// tapRetryEvery: a reception with a tap whose source stays disturbed after the ladder of
	// recoveryWaits tries again this often, with one attempt (K32-T-06).
	tapRetryEvery = 30 * time.Second
	// tapGrace: a tap takes a slot at the earliest this long after one was given back, and a
	// reception gives way to it only this long after its last viewer left. A viewer who switches
	// channels gives its slot back for a moment and must find it again (K32-T-52).
	tapGrace = 2 * time.Second
	// tapLag is how many of the newest packets of the ring a tap leaves unread. An access point is
	// marked on the packet that decides it, a few packets after its first one (ts.Result.RAPBack);
	// a tap that had read up to the newest packet would have handed on the first packets of such an
	// access point before it was known as one. It is a setting with room for the parameter sets
	// and SEI messages before a picture, not a measured value; an access point decided later than
	// this is not named.
	tapLag = 64
)

// Errors of a tap.
var (
	// ErrTapNoSlot is «kein Platz»: the login has no slot for the recording now (taken by viewers,
	// recordings or a fetch of the administration, inside the grace of K32-T-52, or a limited login
	// right after a start of the server). Nothing was opened and nobody gave way; the recording
	// waits and tries again (NotifySlots).
	ErrTapNoSlot = errors.New("live: no slot for the recording")
	// ErrTapChannelGone: the channel does not exist or is switched off. It is final.
	ErrTapChannelGone = errors.New("live: the channel of the recording is gone")
	// ErrTapRefused: the channel is not playable, or its last reception ended with a final problem
	// and it is not connected again yet (chanRT.refusedLocked). No connection was opened.
	ErrTapRefused = errors.New("live: the channel of the recording is not received")
	// ErrTapNotReady: the service has not loaded its channels yet or has stopped. It says nothing
	// about the channel.
	ErrTapNotReady = errors.New("live: the service does not run")
	// ErrTapClosed: the tap was closed.
	ErrTapClosed = errors.New("live: the tap is closed")
	// errTapYielded: the attempt of a reception that holds on did not begin, or was given up before
	// its connection stood, because another connection of its login was being set up or waited for
	// its turn (openHeld). The round counts as failed, with the problem of before.
	errTapYielded = errors.New("live: the attempt of a held reception gave way")
)

// TapReason is why the reception of a tap ended: a fixed value, never a text of the other side
// (K32-S-11).
type TapReason string

// Reasons of the end of a tap's reception.
const (
	// TapShutdown: the server stops.
	TapShutdown TapReason = "shutdown"
	// TapSourceChanged: the address or a grant of the source changed and the reception was closed
	// for it; the channel can be opened again at once.
	TapSourceChanged TapReason = "source_changed"
	// TapChannelGone: the channel was switched off or deleted, or its source was removed.
	TapChannelGone TapReason = "channel_gone"
	// TapFinal: the source ended with a final problem (login rejected, no MPEG-TS, encrypted, grant
	// missing, kind not supported); no further attempt.
	TapFinal TapReason = "final"
	// TapDisturbed and TapLimit: the reception ended disturbed, or refused by the provider for its
	// limit, before the tap could hold it (it had decided to end when the tap attached), or it
	// failed. Open again no sooner than after tapRetryEvery.
	TapDisturbed TapReason = "disturbed"
	TapLimit     TapReason = "limit"
)

// TapEndError is the error of Tap.Read when the reception ended.
type TapEndError struct{ Reason TapReason }

func (e *TapEndError) Error() string {
	return "live: the reception of the tap ended: " + string(e.Reason)
}

// TapSeam is why data is missing before a run (a seam of the recording).
type TapSeam string

// Seams of a tap.
const (
	TapSeamNone TapSeam = ""
	// TapSeamGeneration: the stream started a new generation (a new connection, another set of
	// streams, a jump of its clock).
	TapSeamGeneration TapSeam = "generation"
	// TapSeamOverrun: the ring overtook the read pointer of the tap (its reader was too slow).
	TapSeamOverrun TapSeam = "overrun"
	// TapSeamDisturbed and TapSeamLimit: the source was disturbed, or the provider refused the
	// connection for its limit, and the reception tried again until data came back.
	TapSeamDisturbed TapSeam = "disturbed"
	TapSeamLimit     TapSeam = "limit"
)

// TapStart is one completed access point in a run: a decoder can start at Offset.
type TapStart struct {
	Offset int           // where in TapRun.Data its first packet begins
	Kind   ts.RAP        // whether a decoder starts there without what came before
	At     time.Duration // the stream time of the ring when it was found
}

// TapRun is one run of whole packets of one generation, as the ring holds them. Data, Starts and
// Tables are valid until the next Read.
type TapRun struct {
	Data       []byte
	Generation uint64
	// At is the stream time of the ring block the run lies in (of the block's first packet). The
	// stream time starts anew with every generation.
	At time.Duration
	// Starts are the completed access points in Data, in order. An access point whose access unit
	// has not ended is not in a run: the tap waits for it.
	Starts []TapStart
	// Tables are the PAT and PMT packets when they differ from the ones handed out last (always
	// with the first run), else nil. They hold for the run they come with: when the tables change
	// in the stream, the run before ends at the change and the next one brings the new ones. Two
	// bounds, since the ring keeps only its newest tables: of several changes within what the tap
	// has not read yet only the last one is handed out, at its place; and a first run that lies
	// before a change already carries the tables after it.
	Tables []byte
	// Seam is not empty when data is missing between the run before and this one.
	Seam TapSeam
}

// Tap is the tap of one recording on the reception of a channel. Read is for one goroutine; Close
// may come from any.
type Tap struct {
	rc     *reception
	reason func(error) TapReason
	closed chan struct{}
	once   sync.Once

	// The read state belongs to the goroutine that reads.
	from    uint64 // the number of the first packet after the open: nothing before it is read
	gen     uint64
	pos     uint64
	synced  bool    // pos follows a completed access point of gen
	started bool    // a run was handed out
	seam    TapSeam // the seam before the next run
	tables  []byte
	starts  []TapStart
}

// Read copies the next run into p (at least one packet) and waits for it. The first run begins at
// the first completed access point that began after the tap was opened; nothing older is read,
// whatever the ring holds. After a new generation it goes on at the first completed access point
// of the new one, after an overrun at the oldest completed one the ring still holds, both with
// Seam set. While the reception holds on for a disturbed source Read waits; the run after it has
// Seam set. It returns a *TapEndError when the reception ended, ErrTapClosed after Close, or the
// error of ctx. It takes the read lock of the ring only for the copy and never keeps the reception
// from writing.
func (t *Tap) Read(ctx context.Context, p []byte) (TapRun, error) {
	if len(p) < ts.PacketSize {
		return TapRun{}, fmt.Errorf("live: read buffer of %d bytes, want at least %d", len(p), ts.PacketSize)
	}
	r := t.rc.ring
	for {
		select {
		case <-t.closed:
			return TapRun{}, ErrTapClosed
		default:
		}
		if err := ctx.Err(); err != nil {
			return TapRun{}, err
		}
		r.mu.RLock()
		changed := r.changed
		if r.ended {
			cause := r.err
			r.mu.RUnlock()
			if t.rc.isEnding() {
				// The reception ends: its last word is the reason.
				select {
				case <-t.rc.done:
				case <-t.closed:
					return TapRun{}, ErrTapClosed
				case <-ctx.Done():
					return TapRun{}, ctx.Err()
				}
				return TapRun{}, &TapEndError{Reason: t.reason(t.rc.endErr())}
			}
			// The reception holds on for its taps (holdOn) and tries again; what comes then follows
			// a seam.
			t.synced, t.seam = false, TapSeamDisturbed
			if errors.Is(cause, errLimitRefused) {
				t.seam = TapSeamLimit
			}
		} else {
			run, ok := t.nextLocked(r, p)
			r.mu.RUnlock()
			if ok {
				return run, nil
			}
		}
		select {
		case <-changed:
		case <-t.closed:
			return TapRun{}, ErrTapClosed
		case <-ctx.Done():
			return TapRun{}, ctx.Err()
		}
	}
}

// nextLocked copies the next run into p with the read lock of the ring held; false when there is
// none yet. The access points are searched from the read pointer, never all of them.
func (t *Tap) nextLocked(r *ring, p []byte) (TapRun, bool) {
	if t.gen != r.gen {
		// A new generation emptied the ring (5.7): what the tap had not read of the old one is gone.
		if t.synced && t.seam == TapSeamNone {
			t.seam = TapSeamGeneration
		}
		t.gen, t.synced = r.gen, false
	}
	if t.synced && t.pos < r.tail {
		if t.seam == TapSeamNone {
			t.seam = TapSeamOverrun
		}
		t.synced = false
	}
	raps := r.raps
	if !t.synced {
		// The first access point after the open, or the oldest one the ring still holds. Only the
		// newest entry can be open; it is none yet.
		lower := max(t.from, r.tail)
		i := sort.Search(len(raps), func(i int) bool { return raps[i].num >= lower })
		if i == len(raps) || raps[i].open {
			return TapRun{}, false
		}
		t.pos, t.synced = raps[i].num, true
	}
	// Up to the open access point, which may still leave the ring as damaged, and never the newest
	// packets (tapLag).
	var limit uint64
	if r.head > tapLag {
		limit = r.head - tapLag
	}
	if n := len(raps); n > 0 && raps[n-1].open && raps[n-1].num >= t.pos {
		limit = min(limit, raps[n-1].num)
	}
	// The tables of the ring hold from tablesFrom on. What lies before it followed the tables before:
	// the run ends there, and the new ones come with the run that begins there.
	before := t.pos < r.tablesFrom
	if before {
		limit = min(limit, r.tablesFrom)
	}
	if limit <= t.pos {
		return TapRun{}, false
	}
	// Every block but the last is full, so the block of pos follows from the first one. A run stays
	// within its block: At is the block's time.
	b := r.blocks[(t.pos-r.blocks[0].first)/blockPackets]
	off := t.pos - b.first
	k := min(b.n-off, limit-t.pos, uint64(len(p)/ts.PacketSize))
	n := copy(p, b.data[off*ts.PacketSize:(off+k)*ts.PacketSize])
	end := t.pos + k
	t.starts = t.starts[:0]
	// The place of an access point in the run is counted, packets and bytes side by side, so that
	// no packet number is cut to an int.
	num, at := t.pos, 0
	for i := sort.Search(len(raps), func(i int) bool { return raps[i].num >= t.pos }); i < len(raps) && raps[i].num < end; i++ {
		for ; num < raps[i].num; num++ {
			at += ts.PacketSize
		}
		t.starts = append(t.starts, TapStart{Offset: at, Kind: raps[i].kind, At: raps[i].at})
	}
	run := TapRun{Data: p[:n], Generation: t.gen, At: b.at, Starts: t.starts}
	// A tap without tables yet gets the ones of the ring also before their place: the ring keeps
	// none older.
	if len(r.tables) > 0 && (!before || len(t.tables) == 0) && !sameTables(r.tables, t.tables) {
		t.tables = append(t.tables[:0], r.tables...)
		run.Tables = t.tables
	}
	if t.started {
		run.Seam = t.seam // the first run has nothing before it
	}
	t.seam, t.started, t.pos = TapSeamNone, true, end
	return run, true
}

// sameTables reports whether two sets of PAT and PMT packets carry the same tables: equal but for
// the continuity counters, which count on with every repetition of a table.
func sameTables(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i+ts.PacketSize <= len(a); i += ts.PacketSize {
		if a[i+3]&^0x0f != b[i+3]&^0x0f || !bytes.Equal(a[i:i+3], b[i:i+3]) ||
			!bytes.Equal(a[i+4:i+ts.PacketSize], b[i+4:i+ts.PacketSize]) {
			return false
		}
	}
	return true
}

// Close ends the tap and gives its hold back: once, from any goroutine, also while Read waits
// (which then returns ErrTapClosed). A reception without a viewer and without another tap then
// follows the existing rule (7.2); one that never had a viewer ends at once.
func (t *Tap) Close() {
	t.once.Do(func() {
		close(t.closed)
		t.rc.untap()
	})
}

// --- the reception ------------------------------------------------------------------------------

// tap adds the tap of a recording: from now on the reception gives way to nobody, does not linger
// and holds on when its source is disturbed (holdOn). It returns the number of the next packet of
// the ring and its generation; false when the reception is ending. onPark, mayTry and onRecover are
// kept when the reception has none yet: they tell the service that it holds on with a problem, ask
// it whether an attempt of the hold may begin, and tell it that data came back.
func (rc *reception) tap(onPark func(problem), mayTry func() bool, onRecover func()) (from, gen uint64, ok bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ending {
		return 0, 0, false
	}
	rc.taps++
	rc.stopRejoinLocked()
	if rc.onPark == nil {
		rc.onPark = onPark
	}
	if rc.mayTry == nil {
		rc.mayTry = mayTry
	}
	if rc.onRecover == nil {
		rc.onRecover = onRecover
	}
	rc.ring.mu.RLock()
	from, gen = rc.ring.head, rc.ring.gen
	rc.ring.mu.RUnlock()
	return from, gen, true
}

// untap removes a tap. Without a viewer and another tap the existing rule holds (7.2), counted
// from when the last viewer left: kept or held it runs on, else it lingers for what is left of
// its linger; a reception that never had a viewer ends at once, so it takes no place among the
// warm channels (concept 32 section 5.1). Never had a viewer is watched, not idleSince: a
// neighbour hold, keeping warm and the input of a conversion set idleSince as well, and none of
// them is a viewer of the channel. One that holds on for a disturbed source ends.
func (rc *reception) untap() {
	rc.mu.Lock()
	rc.taps--
	idle := false
	switch {
	case rc.taps > 0 || rc.ending:
	case rc.parked:
		rc.wakeLocked() // nobody waits for the source any more (holdOn)
	case rc.viewers == rc.feeds:
		idle = true
		if rc.kept || rc.holds > 0 {
			break
		}
		rest := rc.linger - time.Since(rc.idleSince)
		switch {
		case !rc.watched || rc.idleSince.IsZero() || rest <= 0:
			rc.stopLocked(endIdle)
		case rc.rejoin == nil:
			rc.rejoin = time.AfterFunc(rest, func() {
				rc.mu.Lock()
				defer rc.mu.Unlock()
				if rc.viewers == rc.feeds && rc.holds == 0 && !rc.kept && rc.taps == 0 {
					rc.stopLocked(endIdle)
				}
			})
		}
	}
	onIdle := rc.onIdle
	rc.mu.Unlock()
	if idle && onIdle != nil {
		onIdle()
	}
}

// recording reports a reception that only the tap of a recording holds: no viewer watches it. The
// overview of the administration names it so (Status).
func (rc *reception) recording() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.taps > 0 && rc.viewers == rc.feeds && !rc.ending
}

// holdOn is asked when the reception would end disturbed with err: after the ladder of
// recoveryWaits, or after the provider refused it twice for its limit. It returns the error the
// reception ends with, or nil when it goes on with one more attempt. Without a tap it returns err
// and the reception ends as ever. With one it holds on (concept 32, K32-T-06): the ring ends with
// err, so viewers, conversions and pauses see the end they see today; the reception keeps its
// slot (K32-T-53), stays disturbed with the problem and waits wait for one attempt, without the
// ladder, logged at Debug after the first time (as the quiet retry of a kept-warm channel, 5.7).
//
// That attempt is one of a hold, marked through heldErr (attemptCtx, openHeld): it teaches the login no lock time and
// never stands before a viewer. It begins only when mayTry allows it, else the round is skipped and
// the next one follows after wait; one that gave way (errTapYielded) is a failed round with the
// error and the wait of before. A viewer who attaches meanwhile gets the whole ladder at once
// (attach), with attempts as ever. From its first hold on, every attempt of a reception that runs
// for its taps alone is one of a hold, also on the ladder after it recovered (attemptCtx).
//
// A reception that was stopped while a tap holds it ends as stopped, whether the stop came during
// the wait or just before holdOn was asked: its tap learns why it was stopped (tapReason), not
// «disturbed», and neither the log nor the channel get a problem for a stop. Without a tap the
// answer is err also then, as ever. When the last tap went and nobody waits any more it ends with
// err, as without a tap. It runs on the reception's goroutine.
func (rc *reception) holdOn(err error, wait time.Duration) error {
	rc.mu.Lock()
	if errors.Is(err, errTapYielded) && rc.heldErr != nil {
		err, wait = rc.heldErr, rc.heldWait
	}
	if rc.taps == 0 {
		rc.mu.Unlock()
		return err
	}
	if rc.ending {
		rc.mu.Unlock()
		return errStopped // stopLocked set it and ended the context under the same lock
	}
	was, p := rc.quiet, classify(err)
	rc.parked, rc.quiet, rc.pending = true, true, true
	rc.state, rc.problem = stateDisturbed, p
	rc.heldErr, rc.heldWait = err, wait
	wake := make(chan struct{})
	rc.wake = wake
	onPark, mayTry := rc.onPark, rc.mayTry
	// A viewer who comes now is admitted as to a reception without a connection (startWait).
	rc.opened.Store(false)
	rc.ring.end(err)
	rc.mu.Unlock()

	attrs := append([]any{"problem", string(p), "err", rc.scrub(err.Error())}, rc.faultAttrs(err)...)
	if was {
		rc.log.Debug("live reception still disturbed", attrs...)
	} else {
		rc.log.Warn("live reception disturbed", attrs...)
	}
	rc.leaveGroup()
	if onPark != nil {
		onPark(p)
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for waiting := true; waiting; {
		select {
		case <-t.C:
			if mayTry == nil || mayTry() {
				waiting = false
			} else {
				t.Reset(wait) // a viewer of the login starts, or a connection of it is being set up
			}
		case <-wake:
			waiting = false
		case <-rc.ctx.Done():
			waiting = false
		}
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	switch {
	case rc.ctx.Err() != nil:
		return errStopped
	case rc.taps == 0 && rc.viewers == rc.feeds:
		// It ends disturbed, as without a tap; nobody attaches to it any more.
		rc.parked, rc.wake, rc.ending = false, nil, true
		return err
	}
	rc.resumeLocked() // nothing to do when a viewer came (attach)
	return nil
}

// heldAttempt is the key that marks the context of an attempt of a hold (attemptCtx). Its value
// asks whether a viewer watches the reception now (viewed, openHeld).
type heldAttempt struct{}

// attemptCtx returns the context of the next connection attempt: the reception's own, marked as an
// attempt of a hold for every one of a reception that held on once (heldErr) and runs for its taps
// alone, the one that follows a wait of holdOn included. The opener of a slot sets a marked attempt up
// apart (gated, openHeld).
//
// Such a reception teaches its login no lock time until it ends, also on the ladder after it
// recovered. A provider that takes the connection and refuses it in turn would else add two
// lessons with every ladder and drive the lock time of the login to lockMax, behind a recording
// nobody watches, where a reception without a tap ends after its first ladder. The first ladder of
// a reception is as ever, and so are the attempts while a viewer watches. It runs on the
// reception's goroutine.
func (rc *reception) attemptCtx() context.Context {
	rc.mu.Lock()
	held := rc.heldErr != nil && rc.taps > 0 && rc.viewers == rc.feeds
	rc.mu.Unlock()
	if !held {
		return rc.ctx
	}
	return context.WithValue(rc.ctx, heldAttempt{}, rc.viewed)
}

// viewed reports whether a viewer watches the reception now, a conversion that reads it not
// counted: one who attached during an attempt of a hold (openHeld).
func (rc *reception) viewed() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.viewers > rc.feeds
}

// resumeLocked ends the wait of holdOn: the ring takes data again and the reception tries now.
func (rc *reception) resumeLocked() {
	if !rc.parked {
		return
	}
	rc.parked = false
	rc.ring.reopen()
	rc.wakeLocked()
}

func (rc *reception) wakeLocked() {
	if rc.wake != nil {
		close(rc.wake)
		rc.wake = nil
	}
}

// reopen makes an ended ring take data again, for the next attempt of a reception that holds on
// (holdOn). It is a new generation, so a reader of the ended ring that looks only now ends as at
// any new generation; it is not counted as a generation of the channel (17.3), the connection that
// follows is.
func (r *ring) reopen() {
	r.mu.Lock()
	r.ended, r.err = false, nil
	r.gen++
	r.now = 0
	r.genReason = "reconnect"
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

// --- the slots ----------------------------------------------------------------------------------

// restartHeld reports a limited login right after a start of the server: as a kept-warm channel
// (restartHold), a recording opens no connection of it yet (concept 32, K32-T-25).
func (s *slots) restartHeld(k loginKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginLocked(k).limited && time.Since(s.started) < restartHold
}

// restartLeft returns how long the hold of the limited logins after a start of the server still
// lasts (restartHeld); 0 afterwards.
func (s *slots) restartLeft() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, restartHold-time.Since(s.started))
}

// settled reports whether no slot under the bound of the login was given back within d (K32-T-52).
func (s *slots) settled(k loginKey, d time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settledLocked(k, d)
}

func (s *slots) settledLocked(k loginKey, d time.Duration) bool {
	bk := k
	if l := s.loginLocked(k); l.pool != "" && s.logins[l.pool] != nil {
		bk = l.pool
	}
	for key, l := range s.logins {
		if (key == bk || l.pool == bk) && time.Since(l.freedAt) < d {
			return false
		}
	}
	return true
}

// queued reports whether a connection of the login is being set up or waits for its turn (setup).
func (s *slots) queued(k loginKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.logins[k]
	return l != nil && len(l.queue) > 0
}

// openHeld opens the connection of an attempt of a reception that holds on for a recording
// (holdOn, attemptCtx), in place of setup and done of gated. It differs in two ways, both for the
// viewers of the login (concept 32, K32-T-06):
//
// It teaches the login nothing. A provider that refuses the attempt for its limit does not make the
// lock time longer, start it anew or store it: the hold tries without end, and every lesson would
// hold the lock time of the login at lockMax, for every viewer of it and beyond the recording. The
// attempts wait their own time (tapRetryEvery, lockMax), and the ladder before them learned what
// a reception without a tap learns. The attempts of a hold keep the lock time among themselves all
// the same: after such a refusal the next of them waits the lock time of the login, at least
// lockFirst, as the setup after a lesson would (heldRefused). No other setup waits for that. When
// a viewer attached to the reception during the attempt (attach does not end it), a refusal for the
// limit teaches the login as on the way of the viewers: the viewer's next attempt waits the lock
// time it learned, as it would have had it set the attempt up itself. The context of the attempt
// carries the question (attemptCtx, viewed).
//
// It never stands before another setup of the login. It begins only when the queue is empty, and
// when another setup joins the queue while it waits for the lock time or its connection is not
// up yet, it is given up (yield, set under the lock of the slots): its context ends, the connection
// attempt returns, and the queue goes on. The context is one of the setup alone: once the
// connection is up nobody ends it any more, a stream that stands is never cut. It then lives as
// long as the context of the reception. Either way the attempt answers errTapYielded and the
// round counts as failed.
//
// Logins without a limit set up side by side and learn nothing (setup): there it only opens.
func (s *slots) openHeld(ctx context.Context, k loginKey, open opener, opened *atomic.Bool) (io.ReadCloser, error) {
	s.mu.Lock()
	l := s.loginLocked(k)
	if !l.limited {
		s.mu.Unlock()
		body, err := open(ctx)
		if err == nil && opened != nil {
			opened.Store(true)
		}
		return body, err
	}
	if len(l.queue) > 0 {
		s.mu.Unlock()
		return nil, errTapYielded
	}
	sctx, cancel := context.WithCancel(ctx)
	turn := make(chan struct{})
	close(turn)
	l.queue = append(l.queue, turn)
	l.yield = cancel
	s.mu.Unlock()

	// The lock time since the last closed connection, as setup waits for it, and since the provider
	// refused an attempt of a hold for its limit.
	for sctx.Err() == nil {
		s.mu.Lock()
		wait := time.Until(l.lastFree.Add(l.lock))
		if !l.heldRefused.IsZero() {
			wait = max(wait, time.Until(l.heldRefused.Add(max(l.lock, lockFirst))))
		}
		s.mu.Unlock()
		if wait <= 0 {
			break
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-sctx.Done():
			t.Stop()
		}
	}
	var body io.ReadCloser
	err := sctx.Err()
	if err == nil {
		body, err = open(sctx)
	}

	// Asked outside the lock of the slots: no lock of a reception is taken under it.
	viewed, _ := ctx.Value(heldAttempt{}).(func() bool)
	watched := limitRefusal(err) && viewed != nil && viewed()

	s.mu.Lock()
	yielded := sctx.Err() != nil
	l.yield = nil // from here on nobody ends sctx
	taught := !yielded && watched
	switch {
	case taught:
		s.learnLocked(l)
	case !yielded && limitRefusal(err):
		l.heldRefused = time.Now()
	}
	for i, q := range l.queue {
		if q == turn {
			l.queue = append(l.queue[:i], l.queue[i+1:]...)
			if i == 0 && len(l.queue) > 0 {
				close(l.queue[0])
			}
			break
		}
	}
	s.mu.Unlock()
	if taught {
		s.store(k) // after the queue went on: it does not wait for the database
	}
	switch {
	case yielded:
		if body != nil {
			_ = body.Close()
		}
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err() // the reception was stopped
		}
		return nil, errTapYielded
	case err != nil:
		cancel()
		return nil, err
	}
	if opened != nil {
		opened.Store(true)
	}
	return body, nil
}

// --- the service --------------------------------------------------------------------------------

// OpenTap opens the tap of a recording on the channel (concept 32, K32-T-01). A running reception
// is joined: no second connection to the provider. Otherwise the reception starts the way it does
// for a viewer, the slot taken before the connection (forTap, K32-T-04), with the lock time and
// the order of its login, and a reception without a viewer gives way (neighbours, lingering, kept
// warm, 7.2). A viewer or another recording never gives way: without a slot it returns
// ErrTapNoSlot, as it does inside the grace of K32-T-52 (a slot given back or a reception left by
// its last viewer less than tapGrace ago, a start of a viewer of the login under way) and for a
// limited login right after a start of the server (K32-T-25). ErrTapChannelGone and ErrTapRefused
// are what the way of the viewers checks before it (channel on, playable, source not refused);
// ErrTapNotReady before the channels are loaded and after Stop. ctx bounds only the wait for a
// reception that is ending.
func (s *Service) OpenTap(ctx context.Context, channelID int64) (*Tap, error) {
	displaced := false
	for {
		s.mu.Lock()
		if s.stopped || !s.loaded.Load() {
			s.mu.Unlock()
			return nil, ErrTapNotReady
		}
		ch := s.channelOf(channelID)
		if ch == nil || !ch.enabled {
			s.mu.Unlock()
			return nil, ErrTapChannelGone
		}
		if ch.unplayable != "" {
			s.mu.Unlock()
			return nil, ErrTapRefused
		}
		rt := s.receiverLocked(ch)
		if rc := s.recs[ch.id]; rc != nil {
			if t, ok := s.tapLocked(rc, ch, rt); ok {
				s.mu.Unlock()
				return t, nil
			}
			gone := s.gone[ch.id]
			s.mu.Unlock()
			select {
			case <-gone:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if rt.refusedLocked(s.now()) {
			s.mu.Unlock()
			return nil, ErrTapRefused
		}
		if !s.tapMayStartLocked(ch, displaced) {
			s.mu.Unlock()
			return nil, ErrTapNoSlot
		}
		p := forTap
		if displaced {
			p = forViewer // the slot was given back for this tap
		}
		rc, err := s.startLocked(ch, rt, p)
		if errors.Is(err, errTapGrace) {
			s.mu.Unlock()
			return nil, ErrTapNoSlot // given back since tapMayStartLocked looked
		}
		if errors.Is(err, errSlotsBusy) {
			id, victim := s.victimLocked(ch.login, false)
			if victim == nil {
				s.mu.Unlock()
				return nil, ErrTapNoSlot
			}
			if _, since, _ := victim.yieldRank(); time.Since(since) < tapGrace {
				s.mu.Unlock()
				return nil, ErrTapNoSlot // its viewer may be switching channels (K32-T-52)
			}
			s.giveWayLocked(id, victim)
			gone := s.gone[id]
			s.mu.Unlock()
			displaced = true // the slot it gives back is for this tap
			select {
			case <-gone:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if err != nil {
			s.mu.Unlock()
			if errors.Is(err, errNoReceiver) {
				return nil, ErrTapRefused
			}
			return nil, err
		}
		// The tap attaches before the reception runs, as the first viewer does (attach).
		t, ok := s.tapLocked(rc, ch, rt)
		rc.start()
		s.mu.Unlock()
		if !ok { // cannot happen: nothing ends a reception that does not run yet; kept as a guard
			return nil, ErrTapNoSlot
		}
		return t, nil
	}
}

// tapLocked attaches a tap to the reception of ch; false when it is ending.
func (s *Service) tapLocked(rc *reception, ch *channel, rt *chanRT) (*Tap, bool) {
	from, gen, ok := rc.tap(
		func(p problem) { s.tapParked(ch, rt, p) },
		func() bool { return s.tapMayRetry(ch) },
		func() { s.retryRecovered(ch.id, rt, ch.sourceID) })
	if !ok {
		return nil, false
	}
	return &Tap{rc: rc, closed: make(chan struct{}), from: from, gen: gen,
		reason: func(err error) TapReason { return s.tapReason(ch.id, err) }}, true
}

// tapMayStartLocked reports whether a tap may take a new slot of the channel's login now: not on
// a limited login right after a start (K32-T-25), not while a viewer of the login starts, and not
// within tapGrace after a slot of it was given back (K32-T-52), unless a reception just gave way to
// this very tap (displaced).
func (s *Service) tapMayStartLocked(ch *channel, displaced bool) bool {
	if s.slots.restartHeld(ch.login) {
		return false
	}
	key := s.cat.Load().boundOf(ch.login)
	s.tmu.Lock()
	starting := s.starting[key] > 0
	if starting {
		// The end of the start tells the recording (viewerStart): nothing else may.
		if s.startRefused == nil {
			s.startRefused = map[loginKey]bool{}
		}
		s.startRefused[key] = true
	}
	s.tmu.Unlock()
	if starting {
		return false
	}
	return displaced || s.slots.settled(ch.login, tapGrace)
}

// tapMayRetry reports whether a reception that holds on for a recording may try its source now
// (holdOn): not while a viewer of its login starts, and not while a connection of the login is
// being set up or waits for its turn. Its attempt would hold the queue of the login for as long as
// the provider takes to answer, every tapRetryEvery without end; a viewer never waits for that.
// It takes no lock of a reception.
func (s *Service) tapMayRetry(ch *channel) bool {
	key := s.cat.Load().boundOf(ch.login)
	s.tmu.Lock()
	starting := s.starting[key] > 0
	s.tmu.Unlock()
	return !starting && !s.slots.queued(ch.login)
}

// tapParked records the problem of a reception that holds on for its taps, as the end of a
// disturbed reception does; the time only when the problem changed.
func (s *Service) tapParked(ch *channel, rt *chanRT, p problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.chans[ch.id] == rt && rt.problem != p {
		rt.problem, rt.problemAt = p, now
	}
	if src := s.sourceRTLocked(ch.sourceID); src.problem != p {
		src.problem, src.problemAt = p, now
	}
}

// tapReason maps the end of a tap's reception with err to its reason. A stopped reception was
// stopped by Stop, or by a reload of the catalog that had replaced it before the reception ended:
// a channel that is missing or off is gone, else its source changed.
func (s *Service) tapReason(channelID int64, err error) TapReason {
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	switch {
	case stopped:
		return TapShutdown
	case err == nil || errors.Is(err, errStopped):
		if c := s.channelOf(channelID); c == nil || !c.enabled {
			return TapChannelGone
		}
		return TapSourceChanged
	case final(err):
		return TapFinal
	case errors.Is(err, errLimitRefused):
		return TapLimit
	}
	return TapDisturbed
}

// viewerStart counts a start of a viewer of the channel's login as under way until the returned
// func is called (once; more calls do nothing). Meanwhile no tap takes a slot of the login: the
// viewer gives its slot back for a moment when it switches channels (K32-T-52). When the last
// start of the login ended and a recording was refused for it meanwhile (tapMayStartLocked), the
// recording may try again (slotHint): the start may have ended without a slot given back or a
// reception left, so nothing else would tell.
func (s *Service) viewerStart(ch *channel) func() {
	key := s.cat.Load().boundOf(ch.login)
	s.tmu.Lock()
	if s.starting == nil {
		s.starting = map[loginKey]int{}
	}
	s.starting[key]++
	s.tmu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.tmu.Lock()
			refused := false
			if s.starting[key]--; s.starting[key] <= 0 {
				delete(s.starting, key)
				refused = s.startRefused[key]
				delete(s.startRefused, key)
			}
			s.tmu.Unlock()
			if refused {
				s.slotHint()
			}
		})
	}
}

// wentIdle is the onIdle of the receptions: the limit of warm channels is kept (balance), and a
// reception without a viewer may give way to a waiting recording (slotHint).
func (s *Service) wentIdle() {
	s.balance()
	s.slotHint()
}

// NotifySlots registers c for the hint «Platz verfügbar» (concept 32, K32-T-05): a slot of a
// login may have become available, because one was given back, a reception lost its last viewer,
// the number of slots of a login changed, the start of a viewer for which a recording was refused
// ended, or the hold of the limited logins after a start of the server ended (once, for a
// listener registered before its end). The hint has no content and never blocks: it is dropped
// when c is full. It comes tapGrace after its cause, when OpenTap no longer refuses for the grace
// of K32-T-52, from a goroutine of its own that holds no lock of a reception or of the slots. It
// is a hint, no promise: register before the first OpenTap, and expect ErrTapNoSlot after it as
// well. The returned func ends it.
//
// Without a listener nothing is kept and no timer runs.
func (s *Service) NotifySlots(c chan<- struct{}) (stop func()) {
	left := s.slots.restartLeft()
	s.tmu.Lock()
	if s.slotSubs == nil {
		s.slotSubs = map[chan<- struct{}]struct{}{}
	}
	s.slotSubs[c] = struct{}{}
	if left > 0 && s.holdTimer == nil {
		s.holdTimer = time.AfterFunc(left, s.slotHint) // the end of restartHold (K32-T-25)
	}
	s.tmu.Unlock()
	return func() {
		s.tmu.Lock()
		delete(s.slotSubs, c)
		if len(s.slotSubs) == 0 && s.holdTimer != nil {
			s.holdTimer.Stop()
			s.holdTimer = nil
		}
		s.tmu.Unlock()
	}
}

// slotHint notes a cause of the hint «Platz verfügbar»; without a listener it does nothing.
func (s *Service) slotHint() {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	if len(s.slotSubs) == 0 {
		return
	}
	s.hintAt = time.Now()
	if s.hintTimer == nil {
		s.hintTimer = time.AfterFunc(tapGrace, s.slotSignal)
	}
}

// slotSignal sends the hint, and once more after the last cause that came meanwhile.
func (s *Service) slotSignal() {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	s.hintTimer = nil
	for c := range s.slotSubs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	if rest := tapGrace - time.Since(s.hintAt); rest > 0 {
		s.hintTimer = time.AfterFunc(rest, s.slotSignal)
	}
}
