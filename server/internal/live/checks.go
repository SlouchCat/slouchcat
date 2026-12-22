package live

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// «Sender prüfen» (plan B.28; concept 34, section 4.5): the channel is received briefly without a
// viewer. The result belongs to this check alone: it is good once a start point arrives after the
// check began, never by what was learned before. Checks and results are in memory only, one per
// channel, unknown after a restart.

const (
	// checkEvery is how often the checks waiting for a slot try again.
	checkEvery = 2 * time.Second
	// checkLimit ends a check that began to receive and has no start point: the reception itself goes
	// through the ladder of recoveryWaits, or never ends while others hold it.
	checkLimit = 30 * time.Second
	// checksAtOnce is how many receptions the checks start at a time; the others wait.
	checksAtOnce = 4
	// checkKept is how long a result is kept.
	checkKept = time.Hour
)

// States of a check (contract LiveChannelCheck.state).
const (
	checkQueuedState = "queued"
	checkRunning     = "running"
	checkOK          = "ok"
	checkNoSignal    = "no_signal"
	checkFailed      = "failed"
)

// channelCheck is the last check of a channel.
type channelCheck struct {
	model.LiveChannelCheck
	rc      *reception // that a running check watches
	own     bool       // the check started rc and holds it
	since   time.Time  // since when rc tries to receive for the check
	address string     // of the channel (a secret): a result says nothing about another one
}

// CheckChannel answers checkLiveChannel: the channel is received once without a viewer (its
// formats are learned, a final problem is found anew); a running reception is the check as well, with its
// next start point. Without a free slot the check waits in memory until one is free (plan B.28). A
// check that waits or runs already is answered as it is, else a new one replaces the last result.
// model.ErrNotFound.
func (s *Service) CheckChannel(_ context.Context, channelID int64) (model.LiveChannelCheck, error) {
	c := s.channelOf(channelID)
	if c == nil {
		return model.LiveChannelCheck{}, model.ErrNotFound
	}
	s.cmu.Lock()
	k := s.checks[channelID]
	if k == nil || k.done() {
		now := s.now()
		// Above every id of the process before, so no page takes this check for one of those.
		s.checkSeq = max(s.checkSeq+1, now.UnixMilli())
		k = &channelCheck{LiveChannelCheck: model.LiveChannelCheck{ID: s.checkSeq, ChannelID: channelID, State: checkQueuedState, RequestedAt: now}}
		s.checks[channelID] = k
	}
	s.cmu.Unlock()
	s.startCheck(c, k)
	s.cmu.Lock()
	defer s.cmu.Unlock()
	return k.LiveChannelCheck, nil
}

func (k *channelCheck) done() bool { return k.State != checkQueuedState && k.State != checkRunning }

// startCheck begins a waiting check: it watches the reception of the channel, or starts one. Without a
// slot it goes on waiting; an address without a receiver fails it.
func (s *Service) startCheck(c *channel, k *channelCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.cmu.Lock()
	waiting := k.State == checkQueuedState
	running := 0
	for _, o := range s.checks {
		if o.State == checkRunning && o.own {
			running++
		}
	}
	s.cmu.Unlock()
	rc := s.recs[c.id]
	if !waiting || (rc == nil && running >= checksAtOnce) {
		return
	}
	own := rc == nil
	if own {
		rt := s.receiverLocked(c)
		rt.problem = problemNone // the administrator asks again: a final problem does not refuse it
		var err error
		if rc, err = s.startLocked(c, rt, forWarm); err != nil {
			if !errors.Is(err, errSlotsBusy) && !errors.Is(err, errRestartHold) {
				s.cmu.Lock()
				k.address = c.address
				s.finishLocked(k, problemUnsupported)
				s.cmu.Unlock()
			}
			return
		}
		rc.hold()
	}
	s.cmu.Lock()
	k.State, k.rc, k.own, k.since, k.address = checkRunning, rc, own, time.Time{}, c.address
	s.cmu.Unlock()
	if !rc.onEntryPoint(func() { s.endCheck(k, rc, problemNone) }) {
		s.cmu.Lock()
		s.requeueLocked(k) // it is ending: the next run starts a new one
		s.cmu.Unlock()
		return
	}
	if own {
		rc.start()
	}
}

// endCheck ends the check k that watches rc with p, problemNone for a good one, and lets rc go.
func (s *Service) endCheck(k *channelCheck, rc *reception, p problem) {
	s.cmu.Lock()
	if k.State != checkRunning || k.rc != rc {
		s.cmu.Unlock()
		return
	}
	own := k.own
	s.finishLocked(k, p)
	s.cmu.Unlock()
	if own {
		rc.releaseCheck()
	}
}

// checkEnded ends the check that watches rc after rc ended with p. A reception that was only stopped
// (it gave way, its source changed) says nothing: the check waits again.
func (s *Service) checkEnded(channelID int64, rc *reception, p problem) {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	k := s.checks[channelID]
	if k == nil || k.State != checkRunning || k.rc != rc {
		return
	}
	if p == problemNone {
		s.requeueLocked(k)
		return
	}
	s.finishLocked(k, p)
}

func (s *Service) requeueLocked(k *channelCheck) { k.State, k.rc, k.own = checkQueuedState, nil, false }

// finishLocked stores the result: silence is «no signal», every other problem a failure.
func (s *Service) finishLocked(k *channelCheck, p problem) {
	switch p {
	case problemNone:
		k.State = checkOK
	case problemNoData, problemNoMulticastData, problemMulticastStopped:
		k.State = checkNoSignal
	default:
		k.State = checkFailed
	}
	k.Problem, k.FinishedAt, k.rc, k.own = string(p), s.now(), nil, false
}

// runChecks tries the waiting checks again, the oldest first, ends those that receive nothing for
// checkLimit, and drops checks of channels that are gone and results after checkKept.
func (s *Service) runChecks() {
	now := s.now()
	type run struct {
		k  *channelCheck
		rc *reception
	}
	var waiting []*channelCheck
	var running []run
	s.cmu.Lock()
	for id, k := range s.checks {
		switch {
		case s.channelOf(id) == nil && k.State != checkRunning, k.done() && now.Sub(k.FinishedAt) >= checkKept:
			delete(s.checks, id)
		case k.State == checkQueuedState:
			waiting = append(waiting, k)
		case k.State == checkRunning:
			running = append(running, run{k, k.rc})
		}
	}
	s.cmu.Unlock()
	for _, r := range running {
		p, trying := r.rc.lastFault()
		if !trying {
			continue // it waits for the lock time of its login, or connects
		}
		s.cmu.Lock()
		if r.k.since.IsZero() {
			r.k.since = now
		}
		late := now.Sub(r.k.since) >= checkLimit
		s.cmu.Unlock()
		if late {
			s.endCheck(r.k, r.rc, p)
		}
	}
	slices.SortFunc(waiting, func(a, b *channelCheck) int { return cmp.Compare(a.ID, b.ID) })
	for _, k := range waiting {
		if c := s.channelOf(k.ChannelID); c != nil {
			s.startCheck(c, k)
		}
	}
}

// checkResults are the checks in the order they were asked for, without results of an address the
// channel no longer has.
func (s *Service) checkResults() []model.LiveChannelCheck {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	out := make([]model.LiveChannelCheck, 0, len(s.checks))
	for id, k := range s.checks {
		if c := s.channelOf(id); c == nil || (k.done() && k.address != "" && k.address != c.address) {
			continue
		}
		out = append(out, k.LiveChannelCheck)
	}
	slices.SortFunc(out, func(a, b model.LiveChannelCheck) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// onEntryPoint calls f once, at the next start point a viewer could begin at; f runs on the goroutine
// of the reception and must not block. It replaces an f that was not called yet; false when the
// reception is ending.
func (rc *reception) onEntryPoint(f func()) bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ending {
		return false
	}
	rc.onEntry = f
	return true
}

// entryPoint tells onEntryPoint of a start point.
func (rc *reception) entryPoint() {
	rc.mu.Lock()
	f := rc.onEntry
	rc.onEntry = nil
	rc.mu.Unlock()
	if f != nil {
		f()
	}
}

// broke records the class of a connection that failed or broke, problemNone once data arrives.
func (rc *reception) broke(p problem) {
	rc.mu.Lock()
	rc.fault = p
	rc.mu.Unlock()
}

// lastFault is why the reception receives nothing: the class of its last break since data arrived, else
// no data; trying is false while it never opened a connection nor failed to.
func (rc *reception) lastFault() (p problem, trying bool) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.fault != problemNone {
		return rc.fault, true
	}
	return problemNoData, rc.opened.Load()
}

// releaseCheck gives back the hold of the check that started the reception. One nobody watched, keeps
// warm or records meanwhile ends at once, so its slot is free for the next check; else 7.2 applies.
func (rc *reception) releaseCheck() {
	rc.mu.Lock()
	rc.holds--
	idle := rc.viewers == 0 && rc.holds == 0 && !rc.ending
	switch {
	case !idle:
	case !rc.watched && !rc.kept && rc.taps == 0:
		rc.stopLocked(endIdle)
	default:
		rc.idleLocked(false)
	}
	onIdle := rc.onIdle
	rc.mu.Unlock()
	if idle && onIdle != nil {
		onIdle()
	}
}
