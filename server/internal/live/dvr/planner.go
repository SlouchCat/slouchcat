package dvr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The planner (11 3.1 to 3.4, 3.7; T-1): one timer in the service, not a job. It keeps in memory,
// per appointment and running recording, the next events: the reservation of its place (2 minutes
// before writing, E-28-40 (a), interpretation Z-5), the check of its conflicts 10 minutes before
// (11 4.3), «Empfang öffnen» (the start of writing minus the warm-up, the hold «Aufnahme»), «Schreiben
// beginnen» (the start transition RD-14 and the writer) and «Schreiben beenden» (the writer stops,
// the end state comes from its result). It waits with the monotonic clock, compares it every minute
// with the wall clock and reads its list again after a jump of more than 2 seconds (11 3.2 step 5).
// A recording runs in the name of its profile without a sign-in (LTV-008.15): the right, the channel
// and the quota are checked at the start, never a token.

const (
	// reserveBefore is when a recording reserves its place before writing (E-28-40 (a), Z-5).
	reserveBefore = 2 * time.Minute
	// checkBefore is the check of the conflicts before the start (11 4.3).
	checkBefore = 10 * time.Minute
	// maxWarmup bounds the effective warm-up (11 3.3: at most 120 s).
	maxWarmup = 120 * time.Second
	// jumpCheck is how often the planner compares its clocks; jumpLimit the deviation that rebuilds
	// the list (11 3.2 step 5).
	jumpCheck = time.Minute
	jumpLimit = 2 * time.Second
	// blockedRetry is how soon a start a deletion blocks is tried again (RD-01: the block falls when
	// the deletion fails).
	blockedRetry = 5 * time.Second
	// stopTimeout bounds the wait for a writer at its end (11 12: the parts close within seconds).
	stopTimeout = 30 * time.Second
	// dailyHour is the hour of the daily check of the conflicts in the zone of the server (Z-23).
	dailyHour = 4
)

type phase uint8

const (
	phasePlanned phase = iota // waiting for its events
	phaseHeld                 // the hold «Aufnahme» is set, writing has not begun
	phaseWriting              // its writer runs
)

// planEntry is one appointment or running recording in the planner.
type planEntry struct {
	rec                                     Recording
	reserveAt, checkAt, openAt, writeAt, at time.Time
	endAt                                   time.Time
	phase                                   phase
	busy                                    bool // an action runs on it
	reserved, checked                       bool
	release                                 func() // the reservation
	stream                                  Stream
	writer                                  *Writer
	stopped                                 chan struct{} // closed when its end began (the watcher leaves)
	// resume: the recording was running when the server stopped (11 3.7): no start transition,
	// its writer continues at placeID from from with a gap fromReason.
	resume     bool
	placeID    int64
	from       time.Time
	fromReason Reason
}

// Start runs the recovery of the writers, loads the appointments and the running recordings and
// starts the timer (07 8.4 step 4: the list is loaded after the recovery). The check of the
// conflicts runs once at the start (interpretation Z-23: a daily check missed while the server was
// off runs at once).
func (s *Service) Start(ctx context.Context) error {
	recovered, err := s.o.Recorder.Recover(ctx)
	if err != nil {
		return fmt.Errorf("recover live recordings: %w", err)
	}
	byID := make(map[string]Recovered, len(recovered))
	for _, r := range recovered {
		byID[r.RecordingID] = r
	}
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return errors.New("dvr: service started twice")
	}
	s.started = true
	now, mono := s.o.Clock.Now(), s.o.Clock.Mono()
	s.checked.wall, s.checked.mono = now, mono
	s.daily = nextDaily(now, s.o.Location)
	s.mu.Unlock()
	if err := s.load(ctx, byID, true); err != nil {
		return err
	}
	s.spawn(func(ctx context.Context) { s.checkAll(ctx) })
	s.arm()
	return nil
}

// Close stops the planner and waits for its actions; the writers stay (Recorder.Shutdown closes
// their parts, and the recordings stay «recording» for the next start, 11 12).
func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		close(s.closing)
	}
	s.closed = true
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	for _, e := range s.entries {
		if e.stopped != nil {
			select {
			case <-e.stopped:
			default:
				close(e.stopped)
			}
		}
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// spawn runs fn in a goroutine of the service with a context of its own.
func (s *Service) spawn(fn func(ctx context.Context)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		fn(context.Background())
	}()
}

// nextDaily is the next 04:00 in loc after now.
func nextDaily(now time.Time, loc *time.Location) time.Time {
	l := now.In(loc)
	d := time.Date(l.Year(), l.Month(), l.Day(), dailyHour, 0, 0, 0, loc)
	if !d.After(l) {
		d = time.Date(l.Year(), l.Month(), l.Day()+1, dailyHour, 0, 0, 0, loc)
	}
	return d.UTC()
}

// load reads the appointments and the running recordings into the planner. At the start (boot)
// it applies 11 3.7: a recording that ran continues (or ends with a gap when its end is over), an
// appointment whose end is over fails «server_not_running» with a message, a missed start records
// from now with a gap. Later loads (a jump of the clock, a change of the settings) keep the
// entries that run and replace the planned ones whose rev changed.
func (s *Service) load(ctx context.Context, recovered map[string]Recovered, boot bool) error {
	cfg, err := s.config(ctx)
	if err != nil {
		return err
	}
	rows, err := s.read.DvpDue(ctx)
	if err != nil {
		return fmt.Errorf("list live recordings due: %w", err)
	}
	now := s.o.Clock.Now()
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		r := recordingOf(row)
		seen[r.ID] = true
		if isRunning(r.State) {
			if !boot {
				continue // its entry runs
			}
			rv := recovered[r.ID]
			if !r.WriteEnd().After(now) {
				s.endAfterRestart(ctx, row, rv)
				continue
			}
			e := s.entryOf(r, cfg)
			e.resume, e.placeID, e.from, e.fromReason = true, rv.PlaceID, rv.From, GapServerNotRunning
			if e.from.IsZero() {
				e.from = r.WriteStart()
			}
			e.openAt, e.writeAt = now, now
			s.put(e, false)
			continue
		}
		if r.State != StateScheduled {
			continue
		}
		if !r.WriteEnd().After(now) {
			if boot {
				s.failScheduled(ctx, row, FailServerNotRunning)
			}
			continue
		}
		e := s.entryOf(r, cfg)
		if boot && e.writeAt.Before(now) {
			e.fromReason = GapServerNotRunning // a missed start: from now, with a gap (11 3.7)
		}
		s.put(e, true)
	}
	if !boot {
		s.mu.Lock()
		for id, e := range s.entries {
			if !seen[id] && e.phase == phasePlanned && !e.busy {
				s.drop(e)
			}
		}
		s.mu.Unlock()
	}
	return nil
}

// entryOf plans the row r with the settings cfg.
func (s *Service) entryOf(r Recording, cfg config) *planEntry {
	warm := cfg.warmup
	if s.o.GOP != nil {
		warm = max(warm, s.o.GOP(r.ChannelID)+10*time.Second)
	}
	warm = min(warm, maxWarmup)
	e := &planEntry{rec: r, writeAt: r.WriteStart(), endAt: r.WriteEnd()}
	e.openAt, e.reserveAt, e.checkAt = e.writeAt.Add(-warm), e.writeAt.Add(-reserveBefore), e.writeAt.Add(-checkBefore)
	e.from = e.writeAt
	return e
}

// put adds e to the planner. A planned entry replaces one of the same recording only while that
// one has not begun; replace false keeps a running one.
func (s *Service) put(e *planEntry, replace bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.entries[e.rec.ID]; ok {
		// A running entry stays; and a row read before the newest change never replaces the entry of
		// that change (two Replan at once, the older read last: RD-15).
		if old.phase != phasePlanned || old.busy || !replace || old.rec.Rev > e.rec.Rev {
			return
		}
		if old.rec.Rev == e.rec.Rev && old.endAt.Equal(e.endAt) && old.openAt.Equal(e.openAt) {
			return
		}
		s.drop(old)
	}
	s.entries[e.rec.ID] = e
}

// drop removes e and lets go of its reservation. The caller holds s.mu.
func (s *Service) drop(e *planEntry) {
	if s.entries[e.rec.ID] == e {
		delete(s.entries, e.rec.ID)
	}
	if e.release != nil {
		e.release()
		e.release = nil
	}
}

// Replan reads the row of a recording again and plans it anew (a change, the matching to the
// guide P11, a woken appointment). A running one keeps its writer and takes a new end.
func (s *Service) Replan(ctx context.Context, recordingID string) error {
	row, err := s.read.DvpGet(ctx, recordingID)
	if errors.Is(err, sql.ErrNoRows) {
		s.forget(recordingID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("get live recording: %w", err)
	}
	r := recordingOf(row)
	switch {
	case r.State == StateScheduled:
		cfg, err := s.config(ctx)
		if err != nil {
			return err
		}
		e := s.entryOf(r, cfg)
		if now := s.o.Clock.Now(); e.writeAt.Before(now) {
			e.from = now
		}
		s.put(e, true)
	case isRunning(r.State):
		s.mu.Lock()
		if e, ok := s.entries[r.ID]; ok {
			e.rec, e.endAt = r, r.WriteEnd()
		}
		s.mu.Unlock()
	default:
		s.forget(recordingID)
	}
	s.arm()
	return nil
}

// forget removes a planned entry (a deleted or suspended appointment).
func (s *Service) forget(recordingID string) {
	s.mu.Lock()
	if e, ok := s.entries[recordingID]; ok && e.phase == phasePlanned && !e.busy {
		s.drop(e)
	}
	s.mu.Unlock()
}

// ConfigChanged takes changed recording settings at once (LA-14): the warm-up of the planned
// entries follows. The pre- and post-roll of an appointment stay as they were stored.
func (s *Service) ConfigChanged(ctx context.Context) error {
	s.mu.Lock()
	for _, e := range s.entries {
		if e.phase == phasePlanned && !e.busy {
			s.drop(e)
		}
	}
	s.mu.Unlock()
	if err := s.load(ctx, nil, false); err != nil {
		return err
	}
	s.arm()
	return nil
}

// arm sets the one timer to the next event, at the latest to the next comparison of the clocks.
func (s *Service) arm() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.started {
		return
	}
	now := s.o.Clock.Now()
	next := s.checked.wall.Add(jumpCheck)
	if s.daily.Before(next) {
		next = s.daily
	}
	for _, e := range s.entries {
		if e.busy {
			continue
		}
		for _, t := range e.events() {
			if t.Before(next) {
				next = t
			}
		}
	}
	if s.stop != nil {
		s.stop()
	}
	s.wake = next
	s.stop = s.o.Clock.AfterFunc(max(next.Sub(now), 0), s.tick)
}

// events are the times of the next events of e.
func (e *planEntry) events() []time.Time {
	switch e.phase {
	case phasePlanned:
		out := make([]time.Time, 0, 4)
		if !e.reserved && !e.resume {
			out = append(out, e.reserveAt)
		}
		if !e.checked && !e.resume {
			out = append(out, e.checkAt)
		}
		if !e.at.IsZero() {
			return append(out, e.at)
		}
		return append(out, e.openAt)
	case phaseHeld:
		return []time.Time{e.writeAt}
	default:
		return []time.Time{e.endAt}
	}
}

// tick is the timer: it compares the clocks, runs the daily check and starts the actions of every
// entry that is due, then sets the timer again.
func (s *Service) tick() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.stop = nil
	now, mono := s.o.Clock.Now(), s.o.Clock.Mono()
	var jumped, daily bool
	if mono-s.checked.mono >= jumpCheck || now.Sub(s.checked.wall) >= jumpCheck {
		expected := s.checked.wall.Add(mono - s.checked.mono)
		if d := now.Sub(expected); d > jumpLimit || d < -jumpLimit {
			jumped = true
			s.daily = nextDaily(now, s.o.Location)
		}
		s.checked.wall, s.checked.mono = now, mono
	}
	if !now.Before(s.daily) {
		daily = true
		s.daily = nextDaily(now, s.o.Location)
	}
	var actions []func(context.Context)
	for _, e := range s.entries {
		if e.busy {
			continue
		}
		if a := s.dueLocked(e, now); a != nil {
			e.busy = true
			actions = append(actions, a)
		}
	}
	s.mu.Unlock()
	if jumped {
		s.reloads.Add(1)
		s.o.Logger.Warn("live recording planner: the wall clock jumped, list rebuilt")
		s.spawn(func(ctx context.Context) {
			if err := s.load(ctx, nil, false); err != nil {
				s.o.Logger.Warn("live recording planner reload", "err", err)
			}
			s.arm()
		})
	}
	if daily {
		s.spawn(func(ctx context.Context) { s.checkAll(ctx) })
	}
	for _, a := range actions {
		s.spawn(a)
	}
	s.arm()
}

// dueLocked returns the action of e that is due at now, or nil. The caller holds s.mu.
func (s *Service) dueLocked(e *planEntry, now time.Time) func(context.Context) {
	switch e.phase {
	case phasePlanned:
		if !e.resume && !e.reserved && !now.Before(e.reserveAt) {
			e.reserved = true
			if s.o.Streams != nil {
				e.release = s.o.Streams.Reserve(e.rec.ID, e.rec.ChannelID)
			}
		}
		if !e.resume && !e.checked && !now.Before(e.checkAt) {
			e.checked = true
			id := e.rec.ID
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.checkOne(context.Background(), id)
			}()
		}
		at := e.openAt
		if !e.at.IsZero() {
			at = e.at
		}
		if now.Before(at) {
			return nil
		}
		if s.blocked(e.rec.AccountID, e.rec.ProfileID) {
			e.at = now.Add(blockedRetry)
			return nil
		}
		e.at = time.Time{}
		return func(ctx context.Context) { s.open(ctx, e) }
	case phaseHeld:
		if now.Before(e.writeAt) {
			return nil
		}
		return func(ctx context.Context) { s.begin(ctx, e) }
	default:
		if now.Before(e.endAt) {
			return nil
		}
		return func(ctx context.Context) { s.end(ctx, e, e.endAt, "") }
	}
}

// done ends an action on e and sets the timer again.
func (s *Service) done(e *planEntry) {
	s.mu.Lock()
	e.busy = false
	s.mu.Unlock()
	s.arm()
}

// open is «Empfang öffnen» (11 3.3, 3.3a): the channel, the location (interpretation Z-24: without
// one the recording fails before the hold and no reception opens) and the hold «Aufnahme». When
// writing is due already, it begins at once.
func (s *Service) open(ctx context.Context, e *planEntry) {
	s.opens.Add(1)
	if err := s.hold(ctx, e); err != nil {
		if errors.Is(err, errRetry) {
			// The failed state could not be written: try again after a pause, never on every tick.
			s.mu.Lock()
			e.at = s.o.Clock.Now().Add(blockedRetry)
			s.mu.Unlock()
			s.done(e)
			return
		}
		s.finishEntry(e)
		if errors.Is(err, errStale) {
			// The row changed after the entry was planned (another rev or state): plan what it is
			// now, so a moved appointment still runs at its new time (RD-15).
			if err := s.Replan(ctx, e.rec.ID); err != nil {
				s.o.Logger.WarnContext(ctx, "replan live recording", "recording_id", e.rec.ID, "err", err)
			}
		}
		return
	}
	if !s.o.Clock.Now().Before(e.writeAt) {
		s.begin(ctx, e)
		return
	}
	s.done(e)
}

// hold checks channel and location and sets the hold; on an error the row failed already.
func (s *Service) hold(ctx context.Context, e *planEntry) error {
	row, err := s.read.DvpGet(ctx, e.rec.ID)
	if err != nil || (row.State != StateScheduled && !isRunning(row.State)) || (!e.resume && row.Rev != e.rec.Rev) {
		if err == nil {
			err = errStale
		}
		return err
	}
	if reason, ok := s.startable(ctx, e); !ok {
		return s.cannotStart(ctx, e, row, reason)
	}
	st, err := s.o.Streams.Hold(ctx, e.rec.ID, e.rec.ChannelID)
	s.mu.Lock()
	if e.release != nil {
		e.release()
		e.release = nil
	}
	s.mu.Unlock()
	if err != nil {
		if ferr := s.cannotStart(ctx, e, row, FailReasonOf(err)); errors.Is(ferr, errRetry) {
			return ferr
		}
		return err
	}
	s.mu.Lock()
	e.stream, e.phase = st, phaseHeld
	s.mu.Unlock()
	return nil
}

var (
	errStale = errors.New("dvr: appointment changed")
	// errFailed: the appointment cannot start and failed: its entry goes and is not planned again.
	errFailed = errors.New("dvr: appointment cannot start")
	// errRetry: the appointment cannot start, but the write of its failed state was refused (the
	// database): the entry stays and tries again after blockedRetry, never on every tick.
	errRetry = errors.New("dvr: failed state not written")
)

// cannotStart ends an entry that cannot start for reason. An appointment fails with its message
// (errFailed, or errRetry when that write was refused). A recording that ran when the server
// stopped and cannot continue (its channel or stream is gone, 11 3.7) ends at once: the time since
// its saved stand is a gap «server_not_running», then «incomplete», or «failed» with reason without
// a part, with its message; it never stays «recording» without a writer.
func (s *Service) cannotStart(ctx context.Context, e *planEntry, row liveq.LiveRecording, reason Reason) error {
	if e.resume {
		s.endWithGap(ctx, row, e.from, s.o.Clock.Now(), reason)
		return errFailed
	}
	if !s.failScheduled(ctx, row, reason) {
		return errRetry
	}
	return errFailed
}

// startable checks the channel and, for a new recording, the location (K-4, Z-24, 11 8.3: below
// the reserve no new recording).
func (s *Service) startable(ctx context.Context, e *planEntry) (Reason, bool) {
	ch, err := s.read.DvpChannel(ctx, e.rec.ChannelID)
	if e.rec.ChannelID == 0 || err != nil || ch.Usable != 1 {
		return FailChannelUnavailable, false
	}
	if e.resume {
		return "", true
	}
	p, err := s.o.Space.Place()
	if err != nil {
		return FailStorageMissing, false
	}
	if err := s.o.Space.Room(p, 0); err != nil {
		return FailReasonOf(err), false
	}
	return "", true
}

// begin is «Schreiben beginnen»: the start transition (RD-14, RD-15) and the writer.
func (s *Service) begin(ctx context.Context, e *planEntry) {
	if !e.resume {
		reason, err := s.transition(ctx, e.rec.ID, e.rec.Rev)
		if err != nil || reason != "" {
			e.stream.Release()
			if err == nil {
				s.rejected(ctx, e.rec.ID, reason)
			} else {
				s.o.Logger.WarnContext(ctx, "live recording start", "recording_id", e.rec.ID, "err", err)
			}
			s.finishEntry(e)
			if errors.Is(err, errStale) {
				_ = s.Replan(ctx, e.rec.ID)
			}
			return
		}
	}
	w, err := s.o.Recorder.Start(ctx, Job{RecordingID: e.rec.ID, Stream: e.stream, PlaceID: e.placeID, From: e.from,
		FromReason: e.fromReason})
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording writer", "recording_id", e.rec.ID, "err", err)
		e.stream.Release()
		row, gerr := s.read.DvpGet(ctx, e.rec.ID)
		if gerr == nil {
			_ = s.cannotStart(ctx, e, row, FailReasonOf(err)) // a resumed one ends with its gap (O-A)
		}
		s.finishEntry(e)
		return
	}
	s.mu.Lock()
	e.writer, e.phase, e.stopped = w, phaseWriting, make(chan struct{})
	stopped := e.stopped
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.watch(e, w, stopped)
	}()
	s.done(e)
}

// transition is the start transition in one write transaction (07 5.1a, 8.3; RD-14): the use of
// the quota and the number of running recordings are read in the transaction that moves the row,
// so two starts of one account never both fit. It returns a fail reason (quota_full, server_busy)
// or errStale when the appointment changed.
func (s *Service) transition(ctx context.Context, id string, rev int64) (Reason, error) {
	cfg, err := s.config(ctx)
	if err != nil {
		return "", err
	}
	var reason Reason
	err = s.tx(ctx, func(q *liveq.Queries) error {
		row, err := q.DvpGet(ctx, id)
		if err != nil {
			return err
		}
		if row.State != StateScheduled || row.Rev != rev {
			return errStale
		}
		use, err := q.LiveAccountUsage(ctx, liveq.LiveAccountUsageParams{AccountID: row.AccountID})
		if err != nil {
			return err
		}
		quota, err := q.DvpAccountQuota(ctx, row.AccountID.Int64)
		if err != nil {
			return err
		}
		running, err := q.DvpCountRunning(ctx)
		if err != nil {
			return err
		}
		n, err := q.DvpStart(ctx, liveq.DvpStartParams{Now: s.o.Clock.Now().UnixMilli(), ID: id, Rev: rev, UsedBytes: use.UsedBytes,
			QuotaBytes: quota.QuotaBytes, MaxConcurrent: int64(cfg.maxConcurrent), Running: running})
		if err != nil {
			return err
		}
		if n == 1 {
			return nil
		}
		if use.UsedBytes+row.ExpectedBytes.Int64 > quota.QuotaBytes {
			reason = FailQuotaFull
		} else {
			reason = FailServerBusy
		}
		if _, err = q.DvpFailScheduled(ctx, liveq.DvpFailScheduledParams{FailReason: nstr(string(reason)), Now: nint(s.o.Clock.Now().UnixMilli()), ID: id}); err != nil {
			return err
		}
		return ruleEnded(ctx, q, row, StateFailed, s.o.Clock.Now())
	})
	return reason, err
}

// rejected sends the messages of a start that was refused (11 8.1, 11): the profile, and for a
// full quota also the primary profile of the account (RD-07, its own kind).
func (s *Service) rejected(ctx context.Context, id string, reason Reason) {
	row, err := s.read.DvpGet(ctx, id)
	if err != nil {
		return
	}
	if reason != FailQuotaFull {
		s.note(ctx, noteOf(NoteFailed, row, reason))
		return
	}
	s.note(ctx, noteOf(NoteRejected, row, reason))
	if primary, err := s.read.DvpProfileIsPrimary(ctx, row.ProfileID.Int64); err == nil && primary == 0 {
		s.note(ctx, noteOf(NoteQuotaRejected, row, reason))
	}
}

// failScheduled lets an appointment that cannot start fail with reason and its message; false when
// the write was refused.
func (s *Service) failScheduled(ctx context.Context, row liveq.LiveRecording, reason Reason) bool {
	n, err := s.ended(ctx, row, StateFailed, func(q *liveq.Queries) (int64, error) {
		return q.DvpFailScheduled(ctx, liveq.DvpFailScheduledParams{FailReason: nstr(string(reason)),
			Now: nint(s.o.Clock.Now().UnixMilli()), ID: row.ID})
	})
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording failed", "recording_id", row.ID, "err", err)
		return false
	}
	if n == 1 {
		s.note(ctx, noteOf(NoteFailed, row, reason))
	}
	return true
}

// finishEntry removes e after its last action.
func (s *Service) finishEntry(e *planEntry) {
	s.mu.Lock()
	e.busy = false
	s.drop(e)
	s.mu.Unlock()
	s.arm()
}

// watch waits for a hold the server ended (Writer.Done: «sofort beenden» after disabling the
// channel, the source removed): the recording ends then with its gap (11 3.6, K-4a, T-29). A shut
// down server ends nothing (the recording stays «recording»).
func (s *Service) watch(e *planEntry, w *Writer, stopped <-chan struct{}) {
	select {
	case <-stopped:
		return
	case <-s.closing:
		return
	case <-w.Done():
	}
	if e.stream.End() == "" {
		return
	}
	s.mu.Lock()
	if e.busy || s.entries[e.rec.ID] != e {
		s.mu.Unlock()
		return
	}
	e.busy = true
	s.mu.Unlock()
	s.end(context.Background(), e, s.o.Clock.Now(), "")
}

// end is «Schreiben beenden»: the writer stops at at, the hold goes at once (no grace after a
// recording, T-17), and the end state comes from the result of the writer: no part is «failed»
// with the reason of its gap, a part and a gap «incomplete», else «completed» (11 3.6). cancel is
// set when the profile stopped it or the right went (a stopped instant recording with data is
// «completed», 11 3.6).
func (s *Service) end(ctx context.Context, e *planEntry, at time.Time, cancel Reason) {
	s.mu.Lock()
	if e.stopped != nil {
		select {
		case <-e.stopped:
		default:
			close(e.stopped)
		}
	}
	s.mu.Unlock()
	sctx, stop := context.WithTimeout(ctx, stopTimeout)
	res, err := e.writer.Stop(sctx, at)
	stop()
	e.stream.Release()
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording stop", "recording_id", e.rec.ID, "err", err)
	}
	if res.Parts == 0 && rejectedBySource(e.stream) {
		res.Reason = FailSourceRejected
	}
	s.finish(ctx, e.rec.ID, at, res, cancel)
	s.finishEntry(e)
}

// stopByProfile is the cancel of a stop by the profile itself (stopLiveRecording): a stopped
// instant recording with data is «completed», another one «cancelled» with the reason profile
// (11 3.6). A deletion ends a running recording «cancelled» with the reason profile (07 10.1).
const stopByProfile Reason = "stop_by_profile"

// finish writes the end state of a recording whose writer stopped and sends its message.
func (s *Service) finish(ctx context.Context, id string, at time.Time, res Result, cancel Reason) {
	parts, err := s.read.DvpPartRows(ctx, id)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording parts", "recording_id", id, "err", err)
	}
	withData := 0
	for _, p := range parts {
		if p.State != PartMissing {
			withData++
		}
	}
	gaps, err := s.read.DvpGaps(ctx, id)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording gaps", "recording_id", id, "err", err)
	}
	row, err := s.read.DvpGet(ctx, id)
	if err != nil {
		return
	}
	byProfile := cancel == stopByProfile
	if byProfile {
		cancel = CancelProfile
	}
	var (
		state             string
		fail, cancelled   sql.NullString
		kind              NoteKind
		noteReason        Reason
		instantStopped    = byProfile && row.Kind == KindInstant
		cancelledWithData = cancel != "" && !instantStopped
	)
	switch {
	case cancelledWithData || (cancel != "" && withData == 0):
		state, cancelled = StateCancelled, nstr(string(cancel))
	case withData == 0:
		state, noteReason, kind = StateFailed, failReasonOfGap(res.Reason, gaps), NoteFailed
		fail = nstr(string(noteReason))
	case len(gaps) > 0:
		state, kind, noteReason = StateIncomplete, NoteIncomplete, Reason(gaps[0].Reason)
	default:
		state, kind = StateCompleted, NoteDone
	}
	n, err := s.ended(ctx, row, state, func(q *liveq.Queries) (int64, error) {
		return q.DvpFinish(ctx, liveq.DvpFinishParams{State: state, FailReason: fail, CancelReason: cancelled,
			EndedAt: nint(at.UnixMilli()), Now: s.o.Clock.Now().UnixMilli(), ID: id})
	})
	if err != nil {
		s.o.Logger.WarnContext(ctx, "live recording end", "recording_id", id, "err", err)
		return
	}
	if n == 1 && kind != "" {
		s.note(ctx, noteOf(kind, row, noteReason))
	}
}

// rejectedBySource reports whether the source refused the further connection of the hold (11
// 3.3a: pattern A after three tries, or the single stream mode until the end); the stream
// management of package live says so through Rejected (P6). A recording without data then fails
// «source_rejected», which is no reason of a gap.
func rejectedBySource(st Stream) bool {
	r, ok := st.(interface{ Rejected() bool })
	return ok && r.Rejected()
}

// failReasonOfGap is the fail reason of a recording without data from the reason of its gap.
func failReasonOfGap(r Reason, gaps []liveq.LiveRecordingGap) Reason {
	if r == "" && len(gaps) > 0 {
		r = Reason(gaps[len(gaps)-1].Reason)
	}
	switch r {
	case FailSourceRejected, FailChannelUnavailable, FailServerBusy:
		return r
	case GapStorageFull:
		return FailStorageFull
	case GapStorageMissing:
		return FailStorageMissing
	case GapSourceEncrypted:
		return FailSourceEncrypted
	case GapServerNotRunning:
		return FailServerNotRunning
	default:
		return FailSourceUnreachable
	}
}

// endAfterRestart ends a recording that ran when the server stopped and whose end passed meanwhile
// (11 3.7): the gap «server_not_running» from its saved stand to its end, then «incomplete» (or
// «failed» without a part).
func (s *Service) endAfterRestart(ctx context.Context, row liveq.LiveRecording, rv Recovered) {
	s.endWithGap(ctx, row, rv.From, recordingOf(row).WriteEnd(), GapServerNotRunning)
}

// endWithGap ends a recording that ran when the server stopped at end: the gap «server_not_running»
// from its saved stand from (its start without one) to end, then «incomplete» with a part, «failed»
// with reason without one (11 3.7), with its message.
func (s *Service) endWithGap(ctx context.Context, row liveq.LiveRecording, from, end time.Time, reason Reason) {
	r := recordingOf(row)
	if from.IsZero() {
		from = r.WriteStart()
	}
	if end.After(from) {
		seq, err := s.write.DvwNextGap(ctx, r.ID)
		if err == nil {
			var after sql.NullInt64
			if parts, _ := s.read.DvpPartRows(ctx, r.ID); len(parts) > 0 {
				after = nint(parts[len(parts)-1].Seq)
			}
			err = s.write.DvwOpenGap(ctx, liveq.DvwOpenGapParams{RecordingID: r.ID, Seq: seq, StartedAt: from.UnixMilli(),
				Reason: string(GapServerNotRunning), AfterPart: after})
			if err == nil {
				err = s.write.DvwCloseGap(ctx, liveq.DvwCloseGapParams{EndedAt: end.UnixMilli(), RecordingID: r.ID, Seq: seq})
			}
		}
		if err != nil {
			s.o.Logger.WarnContext(ctx, "live recording gap after restart", "recording_id", r.ID, "err", err)
		}
	}
	s.finish(ctx, r.ID, end, Result{Reason: reason}, "")
}
