package live

import (
	"context"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Fallback sources (concept 28 stage 3; architecture 5.3 «Wiederverbindung», «Ersatzquelle und
// Rückkehr», 14.1; LTV-003.22, LTV-004.32, LTV-011.09/.10). A switch to another source entry of the
// channel is a reconnect of the same stream with another entry: no second connection, a new
// section in the distributor (the receiver gets NewSource), and the holders stay. Every attempt
// takes the entry first in rank that is not in quarantine. An entry that failed goes into
// quarantine for 30 s, 5 min, 30 min; a healthy run resets it. When every entry is in quarantine the
// stream stays on the entry it has, so no threshold causes more than one switch per quarantine
// period (streaming 9.2). Back to the entry first in rank: at the next start of the channel (a new
// stream knows no quarantine), on a running stream without a consumer at the earliest after
// 10 minutes and outside the quarantine (monitor.go), with a consumer only on the command of the
// administrator (SwitchIngestSource). All of it is in memory, per stream.

// quarantine is the state of one failed source entry of a stream.
type quarantine struct {
	until time.Time
	step  int  // index into monKnobs.quarantine of the last period
	dead  bool // an error that a retry does not heal (DRM, not a stream): never again on this stream
}

// active reports whether the entry is skipped at now.
func (q *quarantine) active(now time.Time) bool { return q != nil && (q.dead || now.Before(q.until)) }

// Codes of the event source_switched: why the stream changed its entry.
const (
	switchFallback = "fallback" // the entry failed
	switchReturn   = "return"   // back to the entry first in rank without a consumer
	switchAdmin    = "admin"    // switchLiveIngestSource
)

// usableLocked reports whether the stream may connect to e now apart from the quarantine: not
// skipped, its source not in «Zugang prüfen», allowed for the holds of the stream.
func (st *stream) usableLocked(e Entry, now time.Time) bool {
	if e.Skip != "" || now.Before(e.AccessRetryAt) || !st.entryAllowedLocked(e) {
		return false
	}
	return !now.Before(st.s.sourceLocked(e.SourceID).accessUntil)
}

// chooseLocked takes the entry of the next attempt from the entries in rank order (the usable ones
// only): the one the administrator asked for, else the first outside quarantine, else the one the
// stream has (no switch while every entry is in quarantine), else the one whose quarantine ends
// first. ok false: no usable entry, or every one is dead. It notes the entry first in rank.
func (st *stream) chooseLocked(usable []Entry, now time.Time) (Entry, bool) {
	var live []Entry
	for _, e := range usable {
		if q := st.quar[e.StreamID]; q == nil || !q.dead {
			live = append(live, e)
		}
	}
	if len(live) == 0 {
		return Entry{}, false
	}
	st.mainID = usable[0].StreamID
	if id := st.forceEntry; id != 0 {
		st.forceEntry = 0
		for _, e := range live {
			if e.StreamID == id && !st.quar[id].active(now) {
				return e, true
			}
		}
	}
	for _, e := range live {
		if !st.quar[e.StreamID].active(now) {
			return e, true
		}
	}
	for _, e := range live {
		if e.StreamID == st.cur.StreamID {
			return e, true
		}
	}
	best := live[0]
	for _, e := range live[1:] {
		if st.quar[e.StreamID].until.Before(st.quar[best.StreamID].until) {
			best = e
		}
	}
	return best, true
}

// switchedLocked notes and logs that the stream changed from an entry of rank from to its entry
// now (pick, after cur changed); why is st.switchWhy or a fallback.
func (st *stream) switchedLocked(from int, why string, now time.Time) {
	if why == "" {
		why = switchFallback
	}
	st.switches++
	st.switchedAt = now
	d := map[string]any{"fromRank": from, "toRank": st.cur.Rank}
	if h := hostOf(st.cur.Site); h != "" {
		d["host"] = h
	}
	st.s.monEvent(st, EventSourceSwitched, why, d)
}

// failedLocked puts the entry of the attempt that failed with code into quarantine, when the
// channel has another usable entry to go to (with one entry there is nothing to switch to and the
// ladder decides alone). A healthy run before resets the escalation; dead marks an error that a
// retry does not heal.
func (st *stream) failedLocked(code string, healthy, dead bool, now time.Time) {
	id := st.cur.StreamID
	if id == 0 || !st.hasOtherLocked(id, now) {
		return
	}
	k := st.s.k.mon
	q := st.quar[id]
	switch {
	case q == nil || healthy:
		q = &quarantine{step: 0}
	case !now.Before(q.until):
		q.step = min(q.step+1, len(k.quarantine)-1)
	}
	if st.quar == nil {
		st.quar = map[int64]*quarantine{}
	}
	st.quar[id] = q
	q.dead = q.dead || dead
	q.until = now.Add(step(k.quarantine, q.step))
	d := map[string]any{"rank": st.cur.Rank, "until": q.until.UnixMilli()}
	if dead {
		d["permanent"] = true
	}
	st.s.monEvent(st, EventQuarantine, code, d)
}

// hasOtherLocked reports whether the stream knows a usable entry other than id that is not dead.
func (st *stream) hasOtherLocked(id int64, now time.Time) bool {
	for _, e := range st.known {
		if e.StreamID != id && st.usableLocked(e, now) && (st.quar[e.StreamID] == nil || !st.quar[e.StreamID].dead) {
			return true
		}
	}
	return false
}

// onFallbackLocked reports a stream that runs on an entry other than the first in rank.
func (st *stream) onFallbackLocked() bool {
	return st.mainID != 0 && st.cur.StreamID != 0 && st.cur.StreamID != st.mainID
}

// returnDueLocked reports a stream that goes back to the entry first in rank: it runs on a
// fallback, has no consumer, switched at least returnAfter ago and the first entry is outside its
// quarantine (5.3 «Rückkehr» 2).
func (st *stream) returnDueLocked(now time.Time) bool {
	return !st.ending && st.state == StateRunning && st.onFallbackLocked() && st.consumersLocked() == 0 &&
		!st.switchedAt.IsZero() && now.Sub(st.switchedAt) >= st.s.k.mon.returnAfter && !st.quar[st.mainID].active(now)
}

// switchToLocked connects the stream again at once with the entry id; why is the code of the event.
func (st *stream) switchToLocked(id int64, why string) {
	st.forceEntry, st.switchWhy = id, why
	st.resetLadder = true
	if st.connCancel != nil {
		st.connCancel(errKick)
	}
	st.poke()
}

// SwitchIngestSource connects the receiver of a channel with the next usable entry in rank after
// the one it uses, wrapping round to the entries before it (so the administrator also brings a
// stream with viewers back to its first entry), outside quarantine (switchLiveIngestSource, LA-12).
// The holders stay; the viewers get the notice source_switched. model.ErrNotFound without a
// receiver; a *model.LiveConflictError no_other_source without such an entry, and nothing changes.
func (s *Service) SwitchIngestSource(ctx context.Context, channelID int64) error {
	entries, err := s.res.Entries(ctx, channelID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	if st == nil || st.ending {
		return model.ErrNotFound
	}
	now := s.now()
	var usable []Entry
	at := -1
	for _, e := range entries {
		if !st.usableLocked(e, now) {
			continue
		}
		if e.StreamID == st.cur.StreamID {
			at = len(usable)
		}
		usable = append(usable, e)
	}
	for i := 1; i <= len(usable); i++ {
		e := usable[(at+i+len(usable))%len(usable)]
		if e.StreamID == st.cur.StreamID || st.quar[e.StreamID].active(now) {
			continue
		}
		st.switchToLocked(e.StreamID, switchAdmin)
		return nil
	}
	return &model.LiveConflictError{Reason: model.LiveConflictNoOtherSource}
}

// SourceSwitches counts the changes of the stream of the hold to another source entry since it
// started (fallback, return, command); the session compares it with the count at its tune for the
// notice source_switched (LS-07).
func (h *Hold) SourceSwitches() int {
	s := h.st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	return h.st.switches
}

// OnFallback reports that the stream of the hold runs on an entry other than the first in rank.
func (h *Hold) OnFallback() bool {
	s := h.st.s
	s.mu.Lock()
	defer s.mu.Unlock()
	return h.st.onFallbackLocked()
}
