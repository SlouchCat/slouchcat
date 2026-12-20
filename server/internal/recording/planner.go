package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The planner (concept 32 section 7.3, K32-T-23 to K32-T-26). Its whole stock is the table
// recordings; in memory it keeps one alarm for the next due event and the table of the runs. Every
// transition is a conditional change of one row (K32-T-24). The planner records nothing itself: it
// asks an Engine to hold the reception and to write, and stores what the engine measured.

// The constants of the planner. None of them is a setting (K32-T-22).
const (
	// Lead and Lag: a window is the programme with five minutes before and after it.
	Lead = 5 * time.Minute
	Lag  = 5 * time.Minute
	// MaxWindow is the longest window (K32-T-54).
	MaxWindow = 12 * time.Hour
	// Tolerance is the broadcast time a completed recording may miss (O-10).
	Tolerance = 10 * time.Second
	// checkInterval is the safety check of the planner, retryInterval the next attempt of a
	// recording that waits (K32-T-23, K32-T-26).
	checkInterval = 30 * time.Second
	retryInterval = 10 * time.Second
	// stopWait bounds the wait of a profile's stop for the end of a run, shutdownWait all of Stop:
	// an engine that does not answer keeps neither the round of the planner nor the shutdown of the
	// server. shutdownWait stays below the 10 s the server gives its shutdown, so the TV service
	// still stops after it; the writer closes its files within stopGrace.
	stopWait     = 15 * time.Second
	shutdownWait = 6 * time.Second
)

// Engine holds the reception of a recording and writes its file. The planner decides when; the
// engine never changes a row but the summary of a running one. Writer (writer.go) is the engine of
// the server; the tests have a fake one.
type Engine interface {
	// Begin takes the slot and the reception of the recording (K32-T-26, check 4) and writes
	// nothing yet. It returns the run, or no run and why: model.RecordingNoSlot,
	// model.RecordingStorageUnavailable or model.RecordingDiskFull (the recording waits and tries
	// again) or model.RecordingChannelGone or model.RecordingSourceRefused (it ends). It returns as
	// soon as the slot is decided and does not wait for the first entry point; a reception that
	// fails later is the affair of the run. With job.Resume the recording ran before the server
	// stopped: the run continues its file with a new section and a seam for the time in between.
	Begin(ctx context.Context, job Job) (Run, string)
	// Settle reports what is on disk of a recording that was found running without a run: after a
	// restart when its window has passed, or when a profile ends it before it could be resumed. It
	// closes the file as far as that is still open and takes no reception.
	Settle(ctx context.Context, job Job) Result
}

// Run is one reception of a recording, from Begin to its end.
type Run interface {
	// Write starts the writer. The planner calls it once, after the admission (K32-T-26, check 5).
	Write()
	// Stop ends the run and releases the reception: at the end of the window, when a profile ends
	// the recording, when the admission fails and when the server stops. It may be called from any
	// goroutine and more than once, and it never waits for the writer (K32-T-10).
	Stop()
	// Done is closed when the run has ended: soon after Stop, also when the writer does not
	// answer, or by itself when the reception or the writer ended for good.
	Done() <-chan struct{}
	// Result is what the run recorded; valid once Done is closed.
	Result() Result
}

// Job is what the engine needs to know of a recording. It names no title and no address.
type Job struct {
	RecordingID string // the public id, the key of the recording's folder
	AccountID   int64
	ChannelID   int64
	StoreID     string // the store the recording is written into
	// AirStart and AirEnd are the broadcast time the missing time is measured against (K32-T-20);
	// ProgrammeStart is the start of the programme for «ganze Sendung», zero without a programme.
	AirStart, AirEnd time.Time
	ProgrammeStart   time.Time
	Resume           bool

	id      int64 // the row
	instant bool  // an instant recording: measured from its first entry point (K32-T-20)
}

// Result is what an engine measured of a recording (section 6.4).
type Result struct {
	// Data: the file holds an entry point, so there is something to play.
	Data     bool
	Bytes    int64
	Duration time.Duration
	Seams    int
	// Missing is the missing broadcast time (K32-T-20); Late is the part of it before the first
	// entry point.
	Missing, Late time.Duration
	// Whole: the recording holds the whole programme (section 7.1).
	Whole bool
	// Reason is why the run ended by itself: model.RecordingChannelGone,
	// model.RecordingSourceRefused, model.RecordingDiskFull, model.RecordingWriteError or
	// model.RecordingStorageUnavailable; empty when Stop ended it.
	Reason string
	// RelPath is the folder of the recording relative to the recording folder, empty when
	// nothing was written.
	RelPath string
}

// activeRun is the run of one recording in the table of the planner.
type activeRun struct {
	run     Run
	account int64 // the account of the recording (EndAccount)
	// user: a profile ended the recording (guarded by Service.pmu).
	user bool
	// ended is closed when the end state is stored.
	ended chan struct{}
}

// Start starts the planner with the engine that records. It restores from the database first
// (K32-T-25): the first round treats every row as it finds it. The TV service must be set
// (UseLive); until it has loaded its channels, a recording whose channel it does not know keeps its
// state and is tried again, so none ends as channel_gone before (section 5.4).
func (s *Service) Start(engine Engine) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if s.engine != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.engine, s.planCtx, s.cancel, s.done = engine, ctx, cancel, make(chan struct{})
	go s.loop(ctx, s.done)
}

// Stop stops the planner before the TV service stops. Every run is stopped first, so its tap is
// given back at once and its writer closes the file and the index as far as the disk answers; the
// recording stays in the state recording, so the next start resumes it (K32-T-25). All of Stop
// takes at most shutdownWait: the loop of the planner, a begin under way (s.begin, also a profile's
// stop that waits for its run) and the ends of the runs share that time.
func (s *Service) Stop() {
	s.stopPlayback() // the playbacks only live in memory: nothing of them runs on
	s.pmu.Lock()
	if s.stopBy.IsZero() {
		s.stopBy = time.Now().Add(shutdownWait)
	}
	stopBy := s.stopBy
	// The delete list first: no new pass, no further entry, its context ends (W-2).
	s.sweepClosed = true
	s.sweepCancel()
	if s.engine == nil || s.closing {
		// A second call (main stops on shutdown and when it returns) waits only for the rest of
		// the one deadline (W-1).
		s.pmu.Unlock()
		s.waitSweeps(stopBy)
		s.waitPlayWork(stopBy)
		return
	}
	s.closing = true
	cancel, done, unhint := s.cancel, s.done, s.unhint
	s.pmu.Unlock()
	if unhint != nil {
		defer unhint()
	}
	deadline := time.NewTimer(time.Until(stopBy))
	defer deadline.Stop()
	wait := func(c <-chan struct{}) bool {
		select {
		case <-c:
			return true
		case <-deadline.C:
			return false
		}
	}
	cancel()
	stopped := map[*activeRun]bool{}
	s.stopRuns(stopped)
	ok := wait(done)
	if ok {
		// A begin that is under way (an order's kick, a stop) holds s.begin; once it is through,
		// every later one sees closing and begins nothing, so no watcher is added after
		// watchers.Wait. The semaphore is waited for with the deadline, by Stop itself.
		select {
		case s.begin <- struct{}{}:
			s.unlockBegin()
		case <-deadline.C:
			ok = false
		}
	}
	s.stopRuns(stopped) // a run that a begin under way entered
	if ok {
		ended := make(chan struct{})
		go func() {
			s.watchers.Wait()
			close(ended)
		}()
		ok = wait(ended)
	}
	if !ok {
		s.log.Warn("recording planner: the stop did not end in time")
	}
	// A pass of the delete list under way: its context has ended; within the same deadline (H-4).
	s.waitSweeps(stopBy)
	// The probes and credits of the playback under way, within the same deadline (H-7).
	s.waitPlayWork(stopBy)
}

// lockBegin takes s.begin; unlockBegin gives it back.
func (s *Service) lockBegin()   { s.begin <- struct{}{} }
func (s *Service) unlockBegin() { <-s.begin }

// stopRuns stops every run in the table that is not in stopped, and adds it there.
func (s *Service) stopRuns(stopped map[*activeRun]bool) {
	s.pmu.Lock()
	runs := make([]*activeRun, 0, len(s.runs))
	for _, ar := range s.runs {
		if !stopped[ar] {
			stopped[ar] = true
			runs = append(runs, ar)
		}
	}
	s.pmu.Unlock()
	for _, ar := range runs {
		ar.run.Stop()
	}
}

// SlotAvailable is the signal of the TV service that a slot may have become available (section
// 5.3): a hint without content. It never blocks and starts nothing itself; the planner makes its
// next round at once.
func (s *Service) SlotAvailable() { s.signal() }

// signal wakes the planner: something changed, the alarm is set anew (K32-T-23).
func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// planner returns the engine and the context of the planner, nil while it does not run.
func (s *Service) planner() (Engine, context.Context) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if s.closing {
		return nil, nil
	}
	return s.engine, s.planCtx
}

func (s *Service) loop(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		t := time.NewTimer(s.round(ctx))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// round works on every recording that is planned, waits or runs, in the order of their windows,
// and returns how long the planner may sleep.
func (s *Service) round(ctx context.Context) time.Duration {
	s.lockBegin()
	defer s.unlockBegin()
	rows, err := recordingq.New(s.db.Read).ListActiveRecordings(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("recording planner: recordings not read", "err", err)
		}
		return retryInterval
	}
	now := s.now()
	wait := checkInterval
	var c roundCache
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		if d := s.advance(ctx, row.ID, now, &c); d > 0 && d < wait {
			wait = d
		}
	}
	return wait
}

// roundCache keeps the state of the storage for one round: the checks read the file system.
type roundCache struct {
	st   storageState
	err  error
	read bool
}

func (c *roundCache) storage(ctx context.Context, s *Service) (storageState, error) {
	if !c.read {
		c.st, c.err = s.storage(ctx)
		c.read = true
	}
	return c.st, c.err
}

// until is the time to t, at least a millisecond.
func until(now, t time.Time) time.Duration {
	return max(t.Sub(now), time.Millisecond)
}

func ms(v int64) time.Time { return time.UnixMilli(v).UTC() }

// foreign reports a recording that was ordered in the other mode (K32-S-17).
func (s *Service) foreign(row recordingq.Recording) bool {
	return (row.SandboxOrigin == 1) != s.sandbox
}

// advance moves one recording as far as it can go now and returns when it needs the planner
// again (0: not by itself). The caller holds s.begin. The row is read here, so a recording that
// moved on since the round listed it is seen as it is.
func (s *Service) advance(ctx context.Context, id int64, now time.Time, c *roundCache) time.Duration {
	// The run first, then the row: a watcher stores the end state before it takes its run out of
	// the table, so a recording that is seen without a run and still as running has none.
	ar := s.runOf(id)
	row, err := recordingq.New(s.db.Write).GetRecording(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0
	}
	if err != nil {
		s.warn(ctx, "recording not read", id, err)
		return retryInterval
	}
	start, end := ms(row.WindowStart), ms(row.WindowEnd)
	if s.foreign(row) {
		// First of all (K32-T-25, K32-T-26 check 1): never begun, never resumed, the row untouched
		// while its window is open, the file never touched.
		if now.Before(end) {
			return until(now, end)
		}
		s.endForeign(ctx, row)
		return 0
	}
	switch row.State {
	case model.RecordingPlanned:
		if now.Before(start) {
			return until(now, start)
		}
		if !now.Before(end) {
			s.fail(ctx, row, model.RecordingMissed)
			return 0
		}
		return s.attempt(ctx, row, now, c)
	case model.RecordingWaiting:
		if !now.Before(end) {
			s.fail(ctx, row, row.Reason.String)
			return 0
		}
		return s.attempt(ctx, row, now, c)
	case model.RecordingRunning:
		if ar != nil {
			if now.Before(end) {
				return until(now, end)
			}
			ar.run.Stop() // the end of the window; the run's watcher stores the end state
			return 0
		}
		// Found running without a run: the server stopped in between (K32-T-25).
		engine, _ := s.planner()
		if engine == nil {
			return 0
		}
		if !now.Before(end) {
			s.conclude(ctx, id, engine.Settle(ctx, s.job(row, row.StoreID.String, true)), false, true)
			return 0
		}
		return s.resume(ctx, row, now, c)
	}
	return 0
}

// attempt is the begin of a recording that is planned or waits, in the order of K32-T-26 (check 1,
// the origin, is done).
func (s *Service) attempt(ctx context.Context, row recordingq.Recording, now time.Time, c *roundCache) time.Duration {
	end := ms(row.WindowEnd)
	retry := min(retryInterval, until(now, end))
	engine, planCtx := s.planner()
	if engine == nil {
		return 0
	}
	q := recordingq.New(s.db.Write)
	// 2. The TV right of the account, the channel present and switched on.
	right, err := q.GetRecordingAccountRight(ctx, row.AccountID)
	if err != nil {
		s.warn(ctx, "account not read", row.ID, err)
		return retry
	}
	if right != 1 {
		s.fail(ctx, row, model.RecordingNoRight)
		return 0
	}
	if ch, ok := s.channel(row.ChannelID); !ok || !ch.Enabled {
		if !ok && s.channelNotLoaded(row.ChannelID) {
			return retry // not decidable yet: the recording keeps its state (section 5.4)
		}
		s.fail(ctx, row, model.RecordingChannelGone)
		return 0
	}
	// 3. The folder, the disk and the quota, without any effect outwards: while the quota is
	// reached no reception is opened.
	st, err := c.storage(ctx, s)
	if err != nil {
		s.warn(ctx, "storage not checked", row.ID, err)
		return retry
	}
	if reason := st.blocks(); reason != "" {
		s.wait(ctx, row, reason)
		return retry
	}
	used, quota, err := usageOf(ctx, q, row.AccountID, st.settings)
	if err != nil {
		s.warn(ctx, "quota not read", row.ID, err)
		return retry
	}
	if used >= quota {
		s.wait(ctx, row, model.RecordingQuota)
		return retry
	}
	// 4. The engine: slot and reception.
	ar, reason := s.open(planCtx, engine, row.ID, s.job(row, st.settings.store, false))
	if ar == nil {
		switch reason {
		case "": // it has a run already, or the planner stops
			return retry
		case model.RecordingChannelGone, model.RecordingSourceRefused:
			s.fail(ctx, row, reason)
			return 0
		case model.RecordingStorageUnavailable, model.RecordingDiskFull, model.RecordingNoSlot:
		default:
			s.log.WarnContext(ctx, "recording planner: the engine named an unknown reason", "recording", row.ID, "reason", reason)
			reason = model.RecordingNoSlot
		}
		s.wait(ctx, row, reason)
		return retry
	}
	// 5. The admission: the quota once more and the state, in one transaction. Only then the
	// writer writes; a recording that is not admitted gives its reception back at once.
	admitted, reached, err := s.admit(ctx, row.ID, row.AccountID, st.settings.store)
	if !admitted {
		s.drop(row.ID, ar)
		if err != nil {
			s.warn(ctx, "admission failed", row.ID, err)
		}
		if reached {
			s.wait(ctx, row, model.RecordingQuota)
		}
		return retry
	}
	ar.run.Write()
	s.watchers.Go(func() { s.watch(row.ID, ar) })
	s.log.InfoContext(ctx, "recording began", "recording", row.ID, "account_id", row.AccountID)
	return until(now, end)
}

// resume continues a recording that was found running while its window is open (K32-T-25). It was
// admitted when it began: neither the quota nor the state is checked again (K32-T-38). The TV right
// of the account and the channel are checked as before a begin (K32-T-26 check 2, section 9.4):
// without them it ends by the withdrawal, with what is on disk (K32-T-21).
//
// Without a slot or a folder it keeps the state recording, like a recording whose reception is
// disturbed (O-8, K32-T-53): the planner tries again at every round, at the signal «Platz
// verfügbar» and every 10 s, and at the end of the window advance settles it after K32-T-21.
func (s *Service) resume(ctx context.Context, row recordingq.Recording, now time.Time, c *roundCache) time.Duration {
	engine, planCtx := s.planner()
	if engine == nil {
		return 0
	}
	job := s.job(row, row.StoreID.String, true)
	settle := func(reason string) {
		res := engine.Settle(ctx, job)
		if res.Reason == "" {
			res.Reason = reason
		}
		s.conclude(ctx, row.ID, res, false, false)
	}
	right, err := recordingq.New(s.db.Write).GetRecordingAccountRight(ctx, row.AccountID)
	if err != nil {
		s.warn(ctx, "account not read", row.ID, err)
		return min(retryInterval, until(now, ms(row.WindowEnd)))
	}
	if right != 1 {
		settle(model.RecordingNoRight)
		return 0
	}
	retry := min(retryInterval, until(now, ms(row.WindowEnd)))
	if ch, ok := s.channel(row.ChannelID); !ok || !ch.Enabled {
		if !ok && s.channelNotLoaded(row.ChannelID) {
			return retry // not decidable yet: the recording keeps its state (section 5.4)
		}
		settle(model.RecordingChannelGone)
		return 0
	}
	// The folder of its store before the reception (a share not mounted yet after a restart of the
	// host): without it the recording keeps its state and no connection is opened.
	st, err := c.storage(ctx, s)
	if err != nil {
		s.warn(ctx, "storage not checked", row.ID, err)
		return retry
	}
	if st.blocks() != "" || st.settings.store != row.StoreID.String {
		return retry
	}
	ar, reason := s.open(planCtx, engine, row.ID, job)
	if ar == nil {
		if reason == model.RecordingChannelGone || reason == model.RecordingSourceRefused {
			settle(reason)
			return 0
		}
		return retry // it keeps its state and tries again
	}
	ar.run.Write()
	s.watchers.Go(func() { s.watch(row.ID, ar) })
	s.log.InfoContext(ctx, "recording resumed", "recording", row.ID, "account_id", row.AccountID)
	return until(now, ms(row.WindowEnd))
}

// job describes a recording for the engine.
func (s *Service) job(row recordingq.Recording, storeID string, resume bool) Job {
	j := Job{RecordingID: row.PublicID, AccountID: row.AccountID, ChannelID: row.ChannelID.Int64, StoreID: storeID,
		AirStart: ms(row.AirStart), AirEnd: ms(row.AirEnd), Resume: resume, id: row.ID, instant: row.Kind == model.RecordingInstant}
	if row.ProgrammeStart.Valid {
		j.ProgrammeStart = ms(row.ProgrammeStart.Int64)
	}
	return j
}

// open asks the engine for the run of a recording and enters it into the table, unless the
// recording has a run already or the planner stops (K32-T-24: at most one run per recording). The
// caller holds s.begin, so no second begin of the same recording runs beside this one.
func (s *Service) open(ctx context.Context, engine Engine, id int64, job Job) (*activeRun, string) {
	s.pmu.Lock()
	busy := s.closing || s.runs[id] != nil
	s.pmu.Unlock()
	if busy {
		return nil, ""
	}
	run, reason := engine.Begin(ctx, job)
	if run == nil {
		if reason == "" {
			reason = model.RecordingNoSlot
		}
		return nil, reason
	}
	ar := &activeRun{run: run, account: job.AccountID, ended: make(chan struct{})}
	s.pmu.Lock()
	if s.closing {
		s.pmu.Unlock()
		run.Stop()
		return nil, ""
	}
	s.runs[id] = ar
	s.pmu.Unlock()
	return ar, ""
}

// drop gives a run back that was never admitted.
func (s *Service) drop(id int64, ar *activeRun) {
	ar.run.Stop()
	s.pmu.Lock()
	if s.runs[id] == ar {
		delete(s.runs, id)
	}
	s.pmu.Unlock()
	close(ar.ended)
}

func (s *Service) runOf(id int64) *activeRun {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	return s.runs[id]
}

// watch waits for the end of a run and stores the end state, unless the server stops: then the
// recording stays in the state recording and the next start resumes it.
func (s *Service) watch(id int64, ar *activeRun) {
	<-ar.run.Done()
	s.pmu.Lock()
	closing, user := s.closing, ar.user
	s.pmu.Unlock()
	if !closing {
		s.conclude(context.Background(), id, ar.run.Result(), user, false)
	}
	s.pmu.Lock()
	if s.runs[id] == ar {
		delete(s.runs, id)
	}
	s.pmu.Unlock()
	close(ar.ended)
	s.signal()
}

// admit is the admission (K32-T-39): in one transaction on the one write connection the quota is
// checked again and the state set to recording. reached reports a quota that is reached now;
// neither value is true when the recording moved on in between.
func (s *Service) admit(ctx context.Context, id, accountID int64, storeID string) (admitted, reached bool, err error) {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return false, false, fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	st, err := readSettings(ctx, q)
	if err != nil {
		return false, false, err
	}
	if st.store != storeID {
		// The folder changed to another store since the round read it (section 6.7): the recording
		// is not admitted into the old one and tries again in the next round.
		return false, false, nil
	}
	used, quota, err := usageOf(ctx, q, accountID, st)
	if err != nil {
		return false, false, err
	}
	if used >= quota {
		return false, true, nil
	}
	n, err := q.AdmitRecording(ctx, recordingq.AdmitRecordingParams{ID: id, Now: s.now().UnixMilli(),
		StoreID: sql.NullString{String: storeID, Valid: true}})
	if err != nil {
		return false, false, fmt.Errorf("recording: admit: %w", err)
	}
	if n != 1 {
		return false, false, nil
	}
	// Its row of the history begins with it (K32-T-51).
	if err := q.RecordHistory(ctx, recordingq.RecordHistoryParams{Now: s.now().UnixMilli(), ID: id}); err != nil {
		return false, false, fmt.Errorf("recording: history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, false, fmt.Errorf("recording: commit: %w", err)
	}
	return true, false, nil
}

// wait sets a recording to waiting with its wait reason (K32-T-26); a row that waits with this
// reason already is left alone.
func (s *Service) wait(ctx context.Context, row recordingq.Recording, reason string) {
	if row.State == model.RecordingWaiting && row.Reason.String == reason {
		return
	}
	if _, err := recordingq.New(s.db.Write).WaitRecording(ctx, recordingq.WaitRecordingParams{
		ID: row.ID, Reason: sql.NullString{String: reason, Valid: true}, Now: s.now().UnixMilli()}); err != nil {
		s.warn(ctx, "wait reason not stored", row.ID, err)
		return
	}
	if s.tellWait(reason) {
		s.storageProblem(ctx, reason)
	}
}

// waitTellEvery is how often waiting recordings tell the administrators about the same cause.
const waitTellEvery = time.Hour

// tellWait reports whether a recording that begins to wait for reason tells the administrators: when
// the cause differs from the one told last, else at most once an hour per cause (H-4), so a round of
// the planner with many waiting recordings sends one message.
func (s *Service) tellWait(reason string) bool {
	switch reason {
	case model.RecordingStorageUnavailable, model.RecordingDiskFull, model.RecordingWriteError:
	default:
		return false
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	now := s.now()
	if last, ok := s.waitTold[reason]; ok && reason == s.waitCause && now.Sub(last) < waitTellEvery {
		return false
	}
	if s.waitTold == nil {
		s.waitTold = map[string]time.Time{}
	}
	s.waitTold[reason], s.waitCause = now, reason
	return true
}

// fail ends a recording that never began.
func (s *Service) fail(ctx context.Context, row recordingq.Recording, reason string) {
	// The end state and the row of the history in one transaction (W-4, K32-T-51).
	var n int64
	err := s.endTx(ctx, func(q *recordingq.Queries) error {
		var err error
		n, err = q.FailRecording(ctx, recordingq.FailRecordingParams{
			ID: row.ID, Reason: sql.NullString{String: reason, Valid: true}, Now: s.now().UnixMilli()})
		if err != nil || n != 1 {
			return err
		}
		return s.recordHistory(ctx, q, row.ID)
	})
	if err != nil {
		s.warn(ctx, "end state not stored", row.ID, err)
		return
	}
	if n == 1 {
		s.log.InfoContext(ctx, "recording ended", "recording", row.ID, "account_id", row.AccountID,
			"state", model.RecordingFailed, "reason", reason)
		s.ended(ctx, row, model.RecordingFailed, reason)
		s.ruleAfterEnd(ctx, row.RuleID)
	}
}

// ruleAfterEnd applies the rule of a recording that ended other than completed (section 7.6): an
// episode that failed is planned at its next airing.
func (s *Service) ruleAfterEnd(ctx context.Context, rule sql.NullInt64) {
	if !rule.Valid {
		return
	}
	if err := s.applyRule(ctx, rule.Int64); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "recording rule not applied", "rule", rule.Int64, "err", err)
	}
}

// cancelUnbegun takes a recording without data in the state the caller saw out of the plan: a
// recording of a rule stays as the marker «abgesagt» until the end of its window, so the rule does
// not plan the airing again (section 7.1, K32-T-32); any other goes.
func (s *Service) cancelUnbegun(ctx context.Context, q *recordingq.Queries, id int64, state string) (int64, error) {
	n, err := q.MarkRecordingCancelled(ctx, recordingq.MarkRecordingCancelledParams{Now: s.now().UnixMilli(), ID: id, State: state})
	if err != nil || n == 1 {
		return n, err
	}
	return q.RemoveRecording(ctx, recordingq.RemoveRecordingParams{ID: id, State: state})
}

// endForeign closes a recording of the other mode after its window, in the database only (section
// 17.2): what never began is «Abgebrochen» without data and goes, what was copied as running is
// «Abgebrochen» with data. No engine is asked and no file is touched.
func (s *Service) endForeign(ctx context.Context, row recordingq.Recording) {
	q := recordingq.New(s.db.Write)
	var err error
	if row.State == model.RecordingRunning {
		_, err = q.CancelForeignRecording(ctx, recordingq.CancelForeignRecordingParams{ID: row.ID, Now: s.now().UnixMilli()})
	} else {
		_, err = q.RemoveRecording(ctx, recordingq.RemoveRecordingParams{ID: row.ID, State: row.State})
	}
	if err != nil {
		s.warn(ctx, "recording of the other mode not closed", row.ID, err)
	}
}

// endState is the end of a recording that ran (K32-T-21) with its reason in the order of section
// 7.1. byUser: a profile ended it; afterDowntime: the server did not run when its window ended.
// remove reports «Abgebrochen» without data, which is no recording.
func endState(res Result, byUser, afterDowntime bool) (state, reason string, remove bool) {
	byUser = byUser && res.Reason == "" // a run that ended by itself was not ended by the profile
	switch {
	case !res.Data && byUser:
		return model.RecordingCancelled, model.RecordingStoppedByUser, true
	case !res.Data:
		switch {
		case res.Reason != "":
			reason = res.Reason
		case afterDowntime:
			reason = model.RecordingMissed
		default:
			reason = model.RecordingSourceFailed
		}
		return model.RecordingFailed, reason, false
	case res.Missing <= Tolerance:
		return model.RecordingCompleted, "", false
	case byUser:
		return model.RecordingCancelled, model.RecordingStoppedByUser, false
	}
	switch {
	case res.Reason != "":
		reason = res.Reason
	case res.Late > Tolerance && res.Missing-res.Late <= Tolerance:
		reason = model.RecordingLateStart
	default:
		reason = model.RecordingGap
	}
	return model.RecordingIncomplete, reason, false
}

// conclude stores the end of a recording that ran. The change hits only a row that still runs.
func (s *Service) conclude(ctx context.Context, id int64, res Result, byUser, afterDowntime bool) {
	state, reason, remove := endState(res, byUser, afterDowntime)
	// The end state and the row of the history in one transaction (W-4, K32-T-51).
	var n int64
	err := s.endTx(ctx, func(q *recordingq.Queries) error {
		var err error
		if remove {
			n, err = s.cancelUnbegun(ctx, q, id, model.RecordingRunning)
		} else {
			n, err = q.FinishRecording(ctx, recordingq.FinishRecordingParams{
				ID: id, State: state, Reason: sql.NullString{String: reason, Valid: reason != ""}, Now: s.now().UnixMilli(),
				Bytes: max(res.Bytes, 0), DurationMs: max(res.Duration.Milliseconds(), 0), Seams: int64(max(res.Seams, 0)),
				MissingMs: max(res.Missing.Milliseconds(), 0), WholeProgramme: flag(res.Whole),
				RelPath: sql.NullString{String: res.RelPath, Valid: res.RelPath != ""}})
		}
		switch {
		case err != nil || n != 1:
			return err
		case remove:
			// No recording activity (K32-T-51): a marker «abgesagt» keeps its row, its history goes.
			return q.ForgetRecordingHistory(ctx, sql.NullInt64{Int64: id, Valid: true})
		}
		return s.recordHistory(ctx, q, id)
	})
	if err != nil {
		s.warn(ctx, "end state not stored", id, err)
		return
	}
	if n == 1 {
		s.log.InfoContext(ctx, "recording ended", "recording", id, "state", state, "reason", reason, "kept", !remove)
		row, err := recordingq.New(s.db.Write).GetRecording(ctx, id)
		if err == nil && !remove {
			s.ended(ctx, row, state, reason)
		}
		if err == nil && state != model.RecordingCompleted {
			s.ruleAfterEnd(ctx, row.RuleID)
		}
	}
}

// endTx runs the end of a recording in one transaction of the writer.
func (s *Service) endTx(ctx context.Context, f func(q *recordingq.Queries) error) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(recordingq.New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// recordHistory writes the row of the history of the recording id through q (K32-T-51).
func (s *Service) recordHistory(ctx context.Context, q *recordingq.Queries, id int64) error {
	if s.historyHook != nil {
		if err := s.historyHook(); err != nil {
			return err
		}
	}
	if err := q.RecordHistory(ctx, recordingq.RecordHistoryParams{Now: s.now().UnixMilli(), ID: id}); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// warn logs a failure of the planner: the row, never a title or a channel (rule 10, O-13).
func (s *Service) warn(ctx context.Context, what string, id int64, err error) {
	if ctx.Err() != nil {
		return
	}
	s.log.WarnContext(ctx, "recording planner: "+what, "recording", id, "err", err)
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// storageState is what a begin needs of the storage: the settings, the state of the folder and
// the free bytes of its file system (-1: unknown).
type storageState struct {
	settings settings
	state    recstore.State
	free     int64
	total    int64 // size of the file system of the folder, -1 unknown (the statistics)
}

// blocks returns the wait reason the storage gives a begin, or "".
func (st storageState) blocks() string {
	switch {
	case st.state != recstore.StateOK || st.free < 0:
		return model.RecordingStorageUnavailable
	case st.free < recstore.Reserve:
		return model.RecordingDiskFull
	}
	return ""
}

// storage runs the checks of the folder and reads the free space (sections 6.1 and 8.3). It
// writes nothing.
func (s *Service) storage(ctx context.Context) (storageState, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return storageState{}, err
	}
	out := storageState{settings: st, state: recstore.StateUnset, free: -1, total: -1}
	if !st.folder.IsSet() {
		return out, nil
	}
	env, err := s.env(ctx, st.store)
	if err != nil {
		return storageState{}, err
	}
	out.state = recstore.StateOf(st.folder, recstore.Inspect(st.folder, env))
	s.observeState(out.state)
	if out.state == recstore.StateOK {
		if free, total, err := s.space(st.folder, env); err == nil {
			out.free, out.total = free, total
		}
	}
	return out, nil
}
