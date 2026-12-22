package recording

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
)

// The writer (concept 32 package 4b, sections 5.4, 5.5 and 6.3 to 6.5): the Engine of the planner.
// A run holds the tap of its recording and has two goroutines (K32-T-09): the reader copies the
// runs of the tap into a buffer of fixed size and never waits for the disk; the writer appends
// them to aufnahme.ts, the tables before every entry point, the entries to the index after the
// data, forces both onto the disk every 5 s and keeps the summary in the database at most every
// 10 s. A buffer that runs over costs this one recording broadcast time (a seam), never the
// reception, a viewer or another recording. Files are written only through recstore.Account (the
// marker is checked before), class marked in internal/sandboxguard/sites.txt.

// The constants of the writer. None of them is a setting.
const (
	// spoolSize is the buffer between the reader and the writer of one recording (K32-T-09); it
	// never grows.
	spoolSize = 16 << 20
	// readMax is the largest run the reader takes from the tap at once.
	readMax = 1 << 20
	// spoolSegments bounds the runs waiting in the buffer.
	spoolSegments = 1 << 16
	// syncEvery: the data is forced onto the disk this often and at the end (section 6.5).
	syncEvery = 5 * time.Second
	// checkEvery: the summary in the database, the free space and the state of the folder this
	// often (K32-T-15, K32-T-40).
	checkEvery = 10 * time.Second
	// reopenAfter is the earliest new open after a reception ended disturbed or refused for the
	// limit of the provider (section 5.4).
	reopenAfter = 30 * time.Second
	// stopGrace is how long a stopped run waits for its writer to close the file and the index;
	// then it ends anyway (K32-T-10: a hanging disk never delays the end).
	stopGrace = 5 * time.Second
	// dbWait bounds every call of the database of a run, so its end never waits for a database
	// that does not answer.
	dbWait = 2 * time.Second
)

// Seams of the writer beside the seams of the tap (live.TapSeam).
const (
	seamSpool  = "spool"  // the buffer of the writer ran over
	seamReopen = "reopen" // the tap was opened anew after its reception ended
)

// TapReader is the tap of one recording (*live.Tap).
type TapReader interface {
	Read(ctx context.Context, p []byte) (live.TapRun, error)
	Close()
}

// Taps is the TV service as the writer needs it: the tap of a channel and the hint «Platz
// verfügbar» (section 5.3).
type Taps interface {
	OpenTap(ctx context.Context, channelID int64) (TapReader, error)
	NotifySlots(c chan<- struct{}) (stop func())
}

// LiveTaps returns the taps of the TV service.
func LiveTaps(s *live.Service) Taps { return liveTaps{s} }

type liveTaps struct{ s *live.Service }

func (l liveTaps) OpenTap(ctx context.Context, channelID int64) (TapReader, error) {
	t, err := l.s.OpenTap(ctx, channelID)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (l liveTaps) NotifySlots(c chan<- struct{}) func() { return l.s.NotifySlots(c) }

// sink is the open file and index of a recording (*recstore.Recording).
type sink interface {
	Write(p []byte) error
	Append(e recstore.IndexEntry) error
	Sync() error
	Close() error
	Size() int64
}

// Writer is the engine that records.
type Writer struct {
	svc   *Service
	taps  Taps
	spool int           // spoolSize; tests make it smaller
	grace time.Duration // stopGrace
	// wrap, when set, wraps the files of every run (tests: a full, failing or hanging disk).
	wrap func(sink) sink
	// trap, when set (tests), runs at the named places: "disk" before a read of the folder of a
	// recording, "ending" when the reader and the writer of a run ended, "finish" before the end of a run is computed, "hint" at a hint «Platz verfügbar»,
	// "summary" before the summary is stored.
	trap func(where string)

	hmu  sync.Mutex
	hint chan struct{} // closed at the next hint «Platz verfügbar»
}

func (w *Writer) at(where string) {
	if w.trap != nil {
		w.trap(where)
	}
}

func newWriter(s *Service, taps Taps) *Writer {
	return &Writer{svc: s, taps: taps, spool: spoolSize, grace: stopGrace}
}

// StartRecording starts the planner with the writer on the taps of the TV service (concept 32
// section 7.3): after the TV service has started and loaded its channels, and before its first
// tap it registers for the hint «Platz verfügbar», which wakes the planner and every run that waits
// to open its tap again. Stop stops both.
func (s *Service) StartRecording(taps Taps) { s.startWith(newWriter(s, taps)) }

func (s *Service) startWith(w *Writer) {
	s.pmu.Lock()
	if s.engine != nil || s.unhint != nil {
		s.pmu.Unlock()
		return
	}
	hint, quit := make(chan struct{}, 1), make(chan struct{})
	stop := w.taps.NotifySlots(hint)
	s.unhint = func() {
		stop()
		close(quit)
	}
	s.pmu.Unlock()
	go func() {
		// A panic here would end the server (K32-T-10): the hints end, the planner's own round
		// and the retry of every run go on.
		defer func() {
			if p := recover(); p != nil {
				s.log.Error("recording writer crashed", "in", "hint", "panic", fmt.Sprintf("%T", p))
			}
		}()
		for {
			select {
			case <-hint:
				w.at("hint")
				w.notify()
				s.SlotAvailable()
			case <-quit:
				return
			}
		}
	}()
	s.Start(w)
}

// hinted returns a channel that is closed at the next hint.
func (w *Writer) hinted() <-chan struct{} {
	w.hmu.Lock()
	defer w.hmu.Unlock()
	if w.hint == nil {
		w.hint = make(chan struct{})
	}
	return w.hint
}

func (w *Writer) notify() {
	w.hmu.Lock()
	defer w.hmu.Unlock()
	if w.hint != nil {
		close(w.hint)
		w.hint = nil
	}
}

// tapRefusal is the reason of the planner for an error of OpenTap: the channel is gone or the source
// refused for good (the recording ends), or there is no slot now (it waits and tries again; also
// while the TV service has not loaded its channels, which sends no hint, so the planner's own
// round tries again).
func tapRefusal(err error) string {
	switch {
	case errors.Is(err, live.ErrTapChannelGone):
		return model.RecordingChannelGone
	case errors.Is(err, live.ErrTapRefused):
		return model.RecordingSourceRefused
	}
	return model.RecordingNoSlot
}

// Begin checks the folder of the store of the job and the reserve, then opens the tap of the
// recording (K32-T-26, check 4); nothing is created in the folder yet. Without the folder or the
// reserve no connection to the provider is opened.
func (w *Writer) Begin(ctx context.Context, job Job) (Run, string) {
	if !recstore.ValidKey(job.RecordingID) {
		return nil, model.RecordingStorageUnavailable
	}
	st, err := w.svc.storage(ctx)
	if err != nil || st.settings.store != job.StoreID {
		return nil, model.RecordingStorageUnavailable
	}
	if reason := st.blocks(); reason != "" {
		return nil, reason
	}
	return w.begin(ctx, job)
}

// begin opens the tap of the recording and makes its run.
func (w *Writer) begin(ctx context.Context, job Job) (Run, string) {
	tap, err := w.taps.OpenTap(ctx, job.ChannelID)
	if err != nil {
		return nil, tapRefusal(err)
	}
	rctx, cancel := context.WithCancel(context.Background())
	return &run{w: w, job: job, tap: tap, tapAt: w.svc.now(), ctx: rctx, cancel: cancel, stop: make(chan struct{}),
		done: make(chan struct{}), readerDone: make(chan struct{}), writerDone: make(chan struct{}),
		report: make(chan struct{}, 1), reportQuit: make(chan struct{}), reportDone: make(chan struct{})}, ""
}

// Settle reports what is on disk of a recording without a run; it takes no tap and writes nothing
// into the recording (the account folder may be created, see onDisk). Without its folder, or when
// the disk does not answer within stopGrace, it reports the summary of the database with the
// reason storage_unavailable.
func (w *Writer) Settle(ctx context.Context, job Job) Result {
	a, row, rowOK := w.air(ctx, job)
	t, rel, err := w.onDiskWithin(job, w.grace)
	if err != nil {
		w.svc.log.WarnContext(ctx, "recording writer: the recording was not read", "recording", job.id, "err", errClass(err))
		return fromRow(a, row, rowOK)
	}
	res := t.result(a, true)
	res.RelPath = rel
	return res
}

// fromRow is the Result from the summary in the row, for a recording whose disk cannot be read.
// A folder in the row means data too (the server may have stopped before the first summary). The
// missing time is counted conservatively, from the row's own figures and never from the time of
// its last change (another change of the row would make it smaller): every part of the broadcast
// time the summary does not show as recorded is missing, at least the missing time it names.
func fromRow(a airTimes, row recordingq.Recording, rowOK bool) Result {
	res := Result{Reason: model.RecordingStorageUnavailable}
	if rowOK {
		_, relErr := recstore.CleanRel(row.RelPath.String)
		res.Data = row.Bytes > 0 || (row.RelPath.String != "" && relErr == nil)
		res.Bytes, res.Seams = row.Bytes, int(row.Seams)
		res.Duration = time.Duration(row.DurationMs) * time.Millisecond
		res.Missing = max(a.end.Sub(a.start)-res.Duration, time.Duration(row.MissingMs)*time.Millisecond, 0)
		res.RelPath = row.RelPath.String
	}
	return res
}

// errClass names the class of an error for the log: the errno of the system, never the error
// text, which carries the path with the account key and the key of the recording.
func errClass(err error) string {
	var errno syscall.Errno
	switch {
	case errors.As(err, &errno):
		return errno.Error()
	case errors.Is(err, recstore.ErrNotUsable):
		return "not usable"
	case errors.Is(err, errDiskTimeout):
		return "no answer"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "error"
}

// errDiskTimeout: the disk did not answer within its time.
var errDiskTimeout = errors.New("recording writer: the disk did not answer")

// onDiskWithin is onDisk within d: a disk that does not answer is errDiskTimeout, and the read is
// left behind (its goroutine ends when the disk answers).
func (w *Writer) onDiskWithin(job Job, d time.Duration) (tally, string, error) {
	type answer struct {
		t   tally
		rel string
		err error
	}
	c := make(chan answer, 1)
	go func() {
		var a answer
		defer func() {
			if p := recover(); p != nil {
				w.svc.log.Error("recording writer crashed", "recording", job.id, "in", "disk", "panic", fmt.Sprintf("%T", p))
				a = answer{err: errors.New("recording writer: the read of the disk crashed")}
			}
			c <- a
		}()
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		a.t, a.rel, a.err = w.onDisk(ctx, job)
	}()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case a := <-c:
		return a.t, a.rel, a.err
	case <-t.C:
		return tally{}, "", errDiskTimeout
	}
}

// air is the broadcast time of the recording as its row says now: the follow of section 7.4 may
// have moved its end since the job was made. Without the row the job's times hold.
func (w *Writer) air(ctx context.Context, job Job) (airTimes, recordingq.Recording, bool) {
	a := airTimes{start: job.AirStart, end: job.AirEnd, programme: job.ProgrammeStart, instant: job.instant}
	row, err := recordingq.New(w.svc.db.Read).GetRecording(ctx, job.id)
	if err != nil {
		return a, row, false
	}
	a.start, a.end = ms(row.AirStart), ms(row.AirEnd)
	if row.ProgrammeStart.Valid {
		a.programme = ms(row.ProgrammeStart.Int64)
	}
	return a, row, true
}

// place is the recording folder with the store of the job and the folder key of its account.
func (w *Writer) place(ctx context.Context, job Job) (recstore.Folder, recstore.Env, string, error) {
	st, err := w.svc.settings(ctx)
	if err != nil {
		return recstore.Folder{}, recstore.Env{}, "", err
	}
	if !st.folder.IsSet() || st.store != job.StoreID {
		return recstore.Folder{}, recstore.Env{}, "", fmt.Errorf("%w: the folder of the store is not set", recstore.ErrNotUsable)
	}
	env, err := w.svc.env(ctx, st.store)
	if err != nil {
		return recstore.Folder{}, recstore.Env{}, "", err
	}
	key, err := w.svc.AccountKey(ctx, job.AccountID)
	if err != nil {
		return recstore.Folder{}, recstore.Env{}, "", err
	}
	return st.folder, env, key, nil
}

// onDisk reads the index and the file of a recording; nothing on disk is no error. It writes nothing
// into the recording; OpenAccount creates the account folder when it is missing, only behind the
// marker check (so never in a folder of the other mode).
func (w *Writer) onDisk(ctx context.Context, job Job) (tally, string, error) {
	folder, env, key, err := w.place(ctx, job)
	if err != nil {
		return tally{}, "", err
	}
	w.at("disk")
	acct, err := recstore.OpenAccount(folder, env, key)
	if err != nil {
		return tally{}, "", err
	}
	defer acct.Close()
	entries, size, err := acct.ReadRecording(job.RecordingID)
	if errors.Is(err, fs.ErrNotExist) {
		return tally{}, "", nil
	}
	if err != nil {
		return tally{}, "", err
	}
	return tallyOf(entries, size), path.Join(recstore.AccountsDir, key, job.RecordingID), nil
}

// progress stores the summary of a running recording (K32-T-15); a row that no longer runs is left.
func (w *Writer) progress(job Job, res Result) {
	w.at("summary")
	ctx, cancel := context.WithTimeout(context.Background(), dbWait)
	defer cancel()
	if _, err := recordingq.New(w.svc.db.Write).UpdateRecordingProgress(ctx, recordingq.UpdateRecordingProgressParams{
		ID: job.id, Now: w.svc.now().UnixMilli(), Bytes: max(res.Bytes, 0), DurationMs: max(res.Duration.Milliseconds(), 0),
		Seams: int64(max(res.Seams, 0)), MissingMs: max(res.Missing.Milliseconds(), 0),
		RelPath: sql.NullString{String: res.RelPath, Valid: res.RelPath != ""}}); err != nil {
		w.svc.log.Warn("recording writer: summary not stored", "recording", job.id, "err", err)
	}
}

// --- the measure of a recording (K32-T-16, K32-T-20) -------------------------------------------

// airTimes is what the missing time is measured against.
type airTimes struct {
	start, end, programme time.Time
	instant               bool
}

// gapAt is a seam: data is missing for d before end, the arrival of the entry point after it.
type gapAt struct {
	end time.Time
	d   time.Duration
}

// tally is what a recording holds: its entry points, the arrival of its first entry point and of
// its last data, its seams and the recording time.
type tally struct {
	entries     int
	first, last time.Time
	// excuse is the way from the first open of the tap to the first entry point: the gap of the
	// first entry (K32-T-20). Only an instant recording is measured with it.
	excuse   time.Duration
	gaps     []gapAt
	seams    int
	duration time.Duration
	bytes    int64
}

func (t *tally) add(e recstore.IndexEntry) {
	if t.entries == 0 {
		t.first = e.Received
		if !e.Seam {
			t.excuse = e.Gap
		}
	}
	t.entries++
	if e.Seam {
		t.seams++
		t.gaps = append(t.gaps, gapAt{end: e.Received, d: e.Gap})
	}
	t.duration = max(t.duration, e.Time)
	if e.Received.After(t.last) {
		t.last = e.Received
	}
}

// tallyOf is the tally of a recording on disk: its last data is known only as the arrival of its
// last entry point.
func tallyOf(entries []recstore.IndexEntry, size int64) tally {
	var t tally
	for _, e := range entries {
		t.add(e)
	}
	t.bytes = size
	return t
}

func (t tally) clone() tally {
	t.gaps = slices.Clone(t.gaps)
	return t
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// overlap is the length of [a1, a2] within [b1, b2].
func overlap(a1, a2, b1, b2 time.Time) time.Duration {
	return max(minTime(a2, b2).Sub(maxTime(a1, b1)), 0)
}

// missing measures the broadcast time from begin to end that the recording does not hold: before
// its first entry point (late), after its last data, and in every seam; what lies outside [begin,
// end] (the lead and the lag) does not count. Before the end (ended false) it measures up to the
// last data.
func (t tally) missing(begin, end time.Time, ended bool) (missing, late time.Duration) {
	if !ended {
		end = minTime(end, t.last)
	}
	if !end.After(begin) {
		return 0, 0
	}
	late = overlap(begin, t.first, begin, end)
	missing = end.Sub(begin) - overlap(t.first, t.last, begin, end)
	lo, hi := maxTime(begin, t.first), minTime(end, t.last)
	for _, g := range t.gaps {
		missing += overlap(g.end.Add(-g.d), g.end, lo, hi)
	}
	return missing, late
}

// result is the Result of the tally against the broadcast time a. An instant recording is excused
// only the way from the first open of its tap to its first entry point (K32-T-20, A-10): the time
// it waited for a slot before counts as missing (late_start); «ganze Sendung» from the start of
// the programme.
func (t tally) result(a airTimes, ended bool) Result {
	res := Result{Data: t.entries > 0, Bytes: t.bytes, Duration: t.duration, Seams: t.seams}
	if !res.Data {
		if ended {
			res.Missing = max(a.end.Sub(a.start), 0)
			res.Late = res.Missing
		}
		return res
	}
	begin := a.start
	if a.instant {
		begin = maxTime(a.start, minTime(t.first, a.start.Add(t.excuse)))
	}
	res.Missing, res.Late = t.missing(begin, a.end, ended)
	if ended && !a.programme.IsZero() {
		whole, _ := t.missing(a.programme, a.end, true)
		res.Whole = whole <= Tolerance
	}
	return res
}

// --- the buffer between the reader and the writer (K32-T-09) ----------------------------------

// segment is one run of the tap in the buffer.
type segment struct {
	off, n int   // the data: buf[off : off+n]
	end    int64 // the position the buffer is free up to once the segment is written
	starts []live.TapStart
	tables []byte
	seam   string
	gen    uint64
	at     time.Duration
	recv   time.Time
}

// spool is the buffer of fixed size of one run: the reader puts, the writer pops and releases.
// Positions count every byte ever put; the data of a segment is contiguous in buf.
type spool struct {
	mu     sync.Mutex
	buf    []byte
	w, r   int64
	segs   []segment
	closed bool
	ready  chan struct{}
}

func newSpool(size int) *spool { return &spool{buf: make([]byte, size), ready: make(chan struct{}, 1)} }

func (s *spool) signal() {
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

// put copies a run into the buffer; false when it does not fit (the buffer ran over). It never
// waits for the writer.
func (s *spool) put(data []byte, starts []live.TapStart, tables []byte, seam string, gen uint64, at time.Duration, recv time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	size := int64(len(s.buf))
	n := int64(len(data))
	if s.closed || n > size || len(s.segs) >= spoolSegments {
		return false
	}
	if n == 0 {
		return true
	}
	pos := s.w
	start := pos % size
	if start+n > size {
		pos += size - start // the rest up to the end of buf stays unused
		start = 0
	}
	if pos+n-s.r > size {
		return false
	}
	copy(s.buf[start:], data)
	s.w = pos + n
	s.segs = append(s.segs, segment{off: int(start), n: int(n), end: s.w, starts: slices.Clone(starts),
		tables: slices.Clone(tables), seam: seam, gen: gen, at: at, recv: recv})
	s.signal()
	return true
}

// pop takes the oldest segment and its data; the data stays valid until release. closed reports a
// buffer that is closed and empty.
func (s *spool) pop() (seg segment, data []byte, ok, closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.segs) == 0 {
		return segment{}, nil, false, s.closed
	}
	seg = s.segs[0]
	s.segs = s.segs[1:]
	return seg, s.buf[seg.off : seg.off+seg.n], true, false
}

func (s *spool) release(seg segment) {
	s.mu.Lock()
	s.r = seg.end
	s.mu.Unlock()
}

// close ends the input; the writer writes what is in the buffer.
func (s *spool) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.signal()
}

// --- one run -------------------------------------------------------------------------------------

// endError is a failure of the writer with the reason the recording ends with.
type endError struct {
	reason string
	err    error
}

func (e *endError) Error() string { return e.reason + ": " + e.err.Error() }
func (e *endError) Unwrap() error { return e.err }

// failed is the reason of a failed write: a full disk, or another write error.
func failed(err error) error {
	var ee *endError
	if errors.As(err, &ee) {
		return err
	}
	if errors.Is(err, syscall.ENOSPC) {
		return &endError{model.RecordingDiskFull, err}
	}
	return &endError{model.RecordingWriteError, err}
}

// run is the Run of the writer.
type run struct {
	w      *Writer
	job    Job
	ctx    context.Context // ends with Stop and when the writer fails
	cancel context.CancelFunc

	stop                   chan struct{}
	stopOnce               sync.Once
	done                   chan struct{}
	readerDone, writerDone chan struct{}
	sp                     *spool

	// tapAt is when Begin opened the first tap (the excuse of an instant recording).
	tapAt time.Time
	// abandoned is set when the run ended without its writer (it hung): from then on the writer
	// writes nothing, it only closes (section 6.5: the state alone says whether it is finished).
	abandoned atomic.Bool
	// report wakes the goroutine of the summary (H-6): the writer never waits for the database.
	report                 chan struct{}
	reportQuit, reportDone chan struct{}
	quitOnce, doneOnce     sync.Once

	mu      sync.Mutex
	tap     TapReader // nil once closed
	started bool
	reason  string // why the run ended by itself; the first reason wins
	t       tally
	rel     string
	opened  bool
	res     Result
}

// Write starts the reader, the writer and the end of the run; once, and not after Stop.
func (r *run) Write() {
	r.mu.Lock()
	select {
	case <-r.stop:
		r.mu.Unlock()
		return
	default:
	}
	if r.started {
		r.mu.Unlock()
		return
	}
	r.started = true
	r.sp = newSpool(r.w.spool)
	r.mu.Unlock()
	go r.read()
	go r.write()
	go r.reports()
	go r.finish()
}

// reports stores the summary of the run whenever the writer asks for it (signal), the newest state
// wins; it ends with reportQuit.
func (r *run) reports() {
	defer close(r.reportDone)
	defer func() {
		if p := recover(); p != nil {
			r.w.svc.log.Error("recording writer crashed", "recording", r.job.id, "in", "summary", "panic", fmt.Sprintf("%T", p))
		}
	}()
	for {
		select {
		case <-r.report:
			r.w.progress(r.job, r.snapshot(false))
		case <-r.reportQuit:
			return
		}
	}
}

// signal asks for the summary without waiting.
func (r *run) signal() {
	select {
	case r.report <- struct{}{}:
	default:
	}
}

// quitReports ends the goroutine of the summary; finish calls it on every way out, a panic too.
func (r *run) quitReports() { r.quitOnce.Do(func() { close(r.reportQuit) }) }

// closeDone closes done once.
func (r *run) closeDone() { r.doneOnce.Do(func() { close(r.done) }) }

// Stop closes the tap at once (its slot is free) and lets the writer close the file and the index;
// Done follows within stopGrace also when the writer hangs.
func (r *run) Stop() {
	r.stopOnce.Do(func() {
		close(r.stop)
		r.cancel()
		r.closeTap()
		r.mu.Lock()
		started := r.started
		r.mu.Unlock()
		if !started {
			r.closeDone() // never written: no file, nothing to wait for
		}
	})
}

func (r *run) Done() <-chan struct{} { return r.done }

func (r *run) Result() Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.res
}

func (r *run) closeTap() {
	r.mu.Lock()
	t := r.tap
	r.tap = nil
	r.mu.Unlock()
	if t != nil {
		t.Close()
	}
}

// setTap keeps a tap opened anew; false after Stop.
func (r *run) setTap(t TapReader) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.stop:
		return false
	default:
	}
	r.tap = t
	return true
}

func (r *run) currentTap() TapReader {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tap
}

// end notes why the run ends by itself; the first reason wins.
func (r *run) end(reason string) {
	r.mu.Lock()
	if r.reason == "" {
		r.reason = reason
	}
	r.mu.Unlock()
}

// halt stops the reading after a failure of the writer; the tap is given back at once.
func (r *run) halt() {
	r.cancel()
	r.closeTap()
}

// crash catches a panic of the reader or the writer: it ends this recording only (K32-T-10).
func (r *run) crash(where string, p any) {
	// The type of the value only: a panic value may carry a path or other data of the recording.
	r.w.svc.log.Error("recording writer crashed", "recording", r.job.id, "in", where, "panic", fmt.Sprintf("%T", p))
	r.end(model.RecordingWriteError)
	r.halt()
}

// read is the goroutine at the tap: it copies every run into the buffer and never waits for the
// disk. A run that does not fit is lost; the next one that fits begins at an entry point with a
// seam. After the end of a reception it opens the tap again where section 5.4 says so.
func (r *run) read() {
	defer close(r.readerDone)
	defer r.sp.close()
	defer r.closeTap()
	defer func() {
		if p := recover(); p != nil {
			r.crash("reader", p)
		}
	}()
	size := max(min(readMax, r.w.spool/4)/recstore.PacketSize, 1) * recstore.PacketSize
	buf := make([]byte, size)
	tap := r.currentTap()
	seam, lost := "", false
	var tables []byte // the tables of a lost run, for the next one that fits
	for tap != nil {
		run, err := tap.Read(r.ctx, buf)
		if err != nil {
			var end *live.TapEndError
			if !errors.As(err, &end) {
				return // closed or stopped
			}
			wait, again := r.afterEnd(end.Reason)
			if !again {
				return
			}
			tap, seam, lost = r.reopen(wait), seamReopen, false
			continue
		}
		recv := r.w.svc.now()
		if run.Seam != live.TapSeamNone {
			seam = string(run.Seam)
		}
		data, starts := run.Data, run.Starts
		if run.Tables != nil {
			tables = append(tables[:0], run.Tables...)
		}
		if lost {
			if len(starts) == 0 {
				continue
			}
			cut := starts[0].Offset
			data, starts = data[cut:], slices.Clone(starts)
			for i := range starts {
				starts[i].Offset -= cut
			}
			if seam == "" {
				seam = seamSpool
			}
		}
		var tab []byte
		if run.Tables != nil || lost {
			tab = tables
		}
		if !r.sp.put(data, starts, tab, seam, run.Generation, run.At, recv) {
			lost = true
			if seam == "" {
				seam = seamSpool
			}
			continue
		}
		seam, lost = "", false
	}
}

// afterEnd decides what follows the end of the reception with reason (section 5.4): how long to
// wait before the tap is opened again, or false when the run reads no more.
func (r *run) afterEnd(reason live.TapReason) (time.Duration, bool) {
	switch reason {
	case live.TapShutdown:
		// The server stops: the writer closes the file and the index, the recording stays
		// running, and the run ends with Stop (K32-T-25).
		r.closeTap()
		r.sp.close()
		select {
		case <-r.stop:
		case <-r.ctx.Done(): // the writer failed
		}
		return 0, false
	case live.TapChannelGone:
		r.end(model.RecordingChannelGone)
		return 0, false
	case live.TapFinal:
		r.end(model.RecordingSourceRefused)
		return 0, false
	case live.TapSourceChanged:
		return 0, true // at once; inside the grace the tap answers «kein Platz», then the hint
	}
	return reopenAfter, true // disturbed, limit
}

// reopen opens the tap again after first, then at the hint «Platz verfügbar» or every 10 s, until
// it is open, the channel is gone or refused for good, or Stop comes (the planner stops the run at
// the end of the window, so there is no attempt after it). The tap learns nothing from these
// attempts that it would not learn from a viewer's (K32-T-56).
func (r *run) reopen(first time.Duration) TapReader {
	r.closeTap()
	wait, hinted := first, false
	for {
		if wait > 0 {
			var hint <-chan struct{}
			if hinted {
				hint = r.w.hinted()
			}
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-hint:
				t.Stop()
			case <-r.stop:
				t.Stop()
				return nil
			case <-r.ctx.Done(): // the writer failed: no new connection (K32-T-53)
				t.Stop()
				return nil
			}
		}
		if r.ctx.Err() != nil {
			return nil
		}
		tap, err := r.w.taps.OpenTap(r.ctx, r.job.ChannelID)
		if err == nil {
			if r.setTap(tap) {
				return tap
			}
			tap.Close()
			return nil
		}
		if r.ctx.Err() != nil {
			return nil
		}
		if reason := tapRefusal(err); reason != model.RecordingNoSlot {
			r.end(reason)
			return nil
		}
		wait, hinted = retryInterval, true
	}
}

// fileWriter is the state of the writer goroutine.
type fileWriter struct {
	r      *run
	f      sink
	folder recstore.Folder
	env    recstore.Env
	tables []byte
	// The next entry point follows a seam with this gap, or new tables. restart: the first data
	// after a restart of the server is a seam as well (its segment carries none).
	restart       bool
	seam          bool
	gap           time.Duration
	tablesChanged bool
	// prev is the last data written: its generation, the stream time it reaches and its arrival.
	prev struct {
		valid bool
		gen   uint64
		at    time.Duration
		recv  time.Time
	}
	// The section: its recording time at its start, the stream time of its first entry point and
	// the recording time of the last entry.
	section       bool
	base, firstAt time.Duration
	lastTime      time.Duration
}

// write is the goroutine at the disk.
func (r *run) write() {
	defer close(r.writerDone)
	fw := &fileWriter{r: r}
	defer fw.close()
	defer func() {
		if p := recover(); p != nil {
			r.crash("writer", p)
		}
	}()
	tick := time.NewTicker(syncEvery)
	defer tick.Stop()
	lastSync, lastCheck := r.w.svc.now(), r.w.svc.now()
	for {
		seg, data, ok, closed := r.sp.pop()
		if ok {
			err := fw.put(seg, data)
			r.sp.release(seg)
			if errors.Is(err, errAbandoned) {
				return
			}
			if err != nil {
				fw.fail(err)
				return
			}
		} else if closed {
			break
		}
		if now := r.w.svc.now(); fw.f != nil && now.Sub(lastSync) >= syncEvery {
			lastSync = now
			if r.abandoned.Load() {
				return
			}
			if err := fw.f.Sync(); err != nil {
				fw.fail(failed(err))
				return
			}
			if now.Sub(lastCheck) >= checkEvery {
				lastCheck = now
				if err := fw.check(); err != nil {
					fw.fail(err)
					return
				}
				r.signal()
			}
		}
		if !ok {
			select {
			case <-r.sp.ready:
			case <-tick.C:
			}
		}
	}
	if fw.f != nil && !r.abandoned.Load() {
		if err := fw.f.Sync(); err != nil {
			fw.fail(failed(err))
		}
	}
}

// errAbandoned: the run ended without the writer, which writes nothing more.
var errAbandoned = errors.New("recording writer: the run was abandoned")

// fail ends the run with the reason of err and stops the reading.
func (fw *fileWriter) fail(err error) {
	reason := model.RecordingWriteError
	var ee *endError
	if errors.As(err, &ee) {
		reason = ee.reason
	}
	// Only the class of the error: its text names the files with the account key and the key of
	// the recording.
	fw.r.w.svc.log.Warn("recording writer: the recording ends", "recording", fw.r.job.id, "reason", reason, "err", errClass(err))
	fw.r.end(reason)
	fw.r.halt()
}

func (fw *fileWriter) close() {
	if fw.f != nil {
		if err := fw.f.Close(); err != nil {
			fw.r.w.svc.log.Warn("recording writer: the files were not closed", "recording", fw.r.job.id, "err", errClass(err))
		}
	}
}

// open opens the files of the recording at its first data: the folder of its store must be ok and
// carry its marker (recstore.OpenAccount). A recording that ran before continues its file with a
// seam (section 6.5).
func (fw *fileWriter) open() error {
	r := fw.r
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	folder, env, key, err := r.w.place(ctx, r.job)
	if err != nil {
		return &endError{model.RecordingStorageUnavailable, err}
	}
	acct, err := recstore.OpenAccount(folder, env, key)
	if err != nil {
		return &endError{model.RecordingStorageUnavailable, err}
	}
	defer acct.Close()
	rec, entries, err := acct.OpenRecording(r.job.RecordingID)
	switch {
	case errors.Is(err, recstore.ErrNotUsable):
		return &endError{model.RecordingStorageUnavailable, err}
	case err != nil:
		return failed(err)
	}
	fw.f, fw.folder, fw.env = sink(rec), folder, env
	if r.w.wrap != nil {
		fw.f = r.w.wrap(fw.f)
	}
	t := tallyOf(entries, rec.Size())
	if len(entries) > 0 || rec.Size() > 0 {
		// The server stopped in between: the next entry point follows a seam whose gap runs from the
		// last entry point on disk (K32-T-25). The data after that entry point holds recording time
		// the index does not name; the new section begins after it, so its times are greater than
		// every time before (estimated from the bytes, at least a millisecond).
		fw.restart = true
		fw.prev.recv = t.last
		t.duration += tailTime(entries, rec.Size())
		fw.lastTime = t.duration
	}
	r.mu.Lock()
	r.t, r.rel, r.opened = t, path.Join(recstore.AccountsDir, key, r.job.RecordingID), true
	r.mu.Unlock()
	r.signal()
	return nil
}

// tailTime estimates the recording time of the bytes after the last entry point from the bytes per
// recording time of the entries before; at least a millisecond.
func tailTime(entries []recstore.IndexEntry, size int64) time.Duration {
	n := len(entries)
	if n < 2 {
		return time.Millisecond
	}
	first, last := entries[0], entries[n-1]
	if last.Offset <= first.Offset || last.Time <= first.Time || size <= last.Offset {
		return time.Millisecond
	}
	d := float64(last.Time-first.Time) * float64(size-last.Offset) / float64(last.Offset-first.Offset)
	return max(time.Duration(d), time.Millisecond)
}

// gapBefore is the gap of the seam before seg (K32-T-16): within one generation the stream time the
// seam skipped, else the time in which nothing arrived. Both are a little too large (H-1): the
// stream time of a run is that of its ring block, not of its data end, and the arrival of a run
// lags its data by the distance between two reads (a few 100 ms at most).
func (fw *fileWriter) gapBefore(seg segment) time.Duration {
	if fw.prev.valid && fw.prev.gen == seg.gen && (seg.seam == string(live.TapSeamOverrun) || seg.seam == seamSpool) {
		at := seg.at
		if len(seg.starts) > 0 {
			at = seg.starts[0].At
		}
		return max(at-fw.prev.at, 0)
	}
	if fw.prev.recv.IsZero() {
		return 0
	}
	return max(seg.recv.Sub(fw.prev.recv), 0)
}

// put writes one segment: the tables before every entry point (K32-T-14), the data, then the
// entries (the index never points at bytes that are not written).
func (fw *fileWriter) put(seg segment, data []byte) error {
	if fw.r.abandoned.Load() {
		return errAbandoned
	}
	if fw.f == nil {
		if err := fw.open(); err != nil {
			return err
		}
	}
	write := func(b []byte) error {
		if len(b) == 0 {
			return nil
		}
		if fw.r.abandoned.Load() {
			return errAbandoned
		}
		if err := fw.f.Write(b); err != nil {
			return failed(err)
		}
		return nil
	}
	if seg.seam != "" || fw.restart {
		fw.gap += fw.gapBefore(seg)
		fw.seam, fw.section, fw.restart = true, false, false
	}
	starts := seg.starts
	if seg.tables != nil {
		fw.tables, fw.tablesChanged = append(fw.tables[:0], seg.tables...), true
		if len(starts) == 0 || starts[0].Offset > 0 {
			if err := write(fw.tables); err != nil { // the new tables hold from here on
				return err
			}
		}
	}
	r := fw.r
	r.mu.Lock()
	duration, had := r.t.duration, r.t.entries
	r.mu.Unlock()
	var entries []recstore.IndexEntry
	p := 0
	for _, st := range starts {
		if err := write(data[p:st.Offset]); err != nil {
			return err
		}
		p = st.Offset
		if !fw.section {
			fw.section, fw.base, fw.firstAt = true, duration, st.At
		}
		off := fw.f.Size()
		if err := write(fw.tables); err != nil {
			return err
		}
		fw.lastTime = max(fw.lastTime, fw.base+st.At-fw.firstAt)
		e := recstore.IndexEntry{Offset: off, Received: seg.recv.UTC(), Time: fw.lastTime,
			Kind: uint8(st.Kind), Seam: fw.seam, Gap: fw.gap, Tables: fw.tablesChanged}
		if had == 0 && len(entries) == 0 {
			// The first entry point of the recording: nothing lies before it, so no seam; its gap is
			// the way from the open of the tap to it (the excuse of K32-T-20).
			e.Seam, e.Gap = false, max(seg.recv.Sub(fw.r.tapAt), 0)
		}
		entries = append(entries, e)
		fw.seam, fw.gap, fw.tablesChanged = false, 0, false
	}
	if err := write(data[p:]); err != nil {
		return err
	}
	for _, e := range entries {
		if fw.r.abandoned.Load() {
			return errAbandoned
		}
		if err := fw.f.Append(e); err != nil {
			return failed(err)
		}
	}
	end := seg.at
	if n := len(starts); n > 0 {
		end = max(end, starts[n-1].At)
	}
	r.mu.Lock()
	for _, e := range entries {
		r.t.add(e)
	}
	if fw.section {
		r.t.duration = max(r.t.duration, fw.base+end-fw.firstAt)
	}
	if r.t.entries > 0 {
		r.t.last = maxTime(r.t.last, seg.recv.UTC())
	}
	r.t.bytes = fw.f.Size()
	r.mu.Unlock()
	fw.prev.valid, fw.prev.gen, fw.prev.at, fw.prev.recv = true, seg.gen, end, seg.recv.UTC()
	return nil
}

// check is the check of the folder and the disk during the recording (section 8.3).
func (fw *fileWriter) check() error {
	if st := recstore.StateOf(fw.folder, recstore.Inspect(fw.folder, fw.env)); st != recstore.StateOK {
		return &endError{model.RecordingStorageUnavailable, fmt.Errorf("the folder is %s", st)}
	}
	free, _, err := fw.r.w.svc.space(fw.folder, fw.env)
	if err != nil {
		return &endError{model.RecordingStorageUnavailable, err}
	}
	if free < recstore.Reserve {
		return &endError{model.RecordingDiskFull, errors.New("less free than the reserve")}
	}
	return nil
}

// snapshot is the Result so far (ended false) or at the end, from what the run holds in memory
// and the times of the row (read within dbWait).
func (r *run) snapshot(ended bool) Result {
	r.mu.Lock()
	t, rel := r.t.clone(), r.rel
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), dbWait)
	defer cancel()
	a, _, _ := r.w.air(ctx, r.job)
	res := t.result(a, ended)
	res.RelPath = rel
	return res
}

// waitEnds waits for the reader and the writer, after Stop at most stopGrace; false when it gave up.
func (r *run) waitEnds() bool {
	pending := []chan struct{}{r.readerDone, r.writerDone}
	stop := r.stop
	var timeout <-chan time.Time
	for len(pending) > 0 {
		select {
		case <-pending[0]:
			pending = pending[1:]
		case <-stop:
			stop = nil
			t := time.NewTimer(r.w.grace)
			defer t.Stop()
			timeout = t.C
		case <-timeout:
			return false
		}
	}
	return true
}

// finish ends the run: when the reader and the writer have ended, or stopGrace after Stop. The tap
// is closed on every way, and Done comes on every way: after the grace the run is abandoned (its
// writer writes nothing more), the disk is not touched again, and every call of the database has
// its time (dbWait). A panic here ends only this recording, with write_error (K32-T-10).
func (r *run) finish() {
	defer r.quitReports()
	defer func() {
		if p := recover(); p != nil {
			r.w.svc.log.Error("recording writer crashed", "recording", r.job.id, "in", "finish", "panic", fmt.Sprintf("%T", p))
			r.abandoned.Store(true)
			r.closeTap()
			a := airTimes{start: r.job.AirStart, end: r.job.AirEnd, programme: r.job.ProgrammeStart, instant: r.job.instant}
			r.mu.Lock()
			res := r.t.clone().result(a, true)
			res.RelPath, res.Reason = r.rel, model.RecordingWriteError
			r.res = res
			r.mu.Unlock()
			r.closeDone()
		}
	}()
	gaveUp := !r.waitEnds()
	if gaveUp {
		r.abandoned.Store(true)
		r.w.svc.log.Warn("recording writer: the writer did not end in time", "recording", r.job.id)
	}
	r.w.at("ending")
	r.closeTap()
	r.quitReports()
	t := time.NewTimer(2 * dbWait)
	select {
	case <-r.reportDone:
	case <-t.C:
	}
	t.Stop()
	r.w.at("finish")
	r.mu.Lock()
	opened, reason := r.opened, r.reason
	r.mu.Unlock()
	var res Result
	switch {
	case !opened && r.job.Resume:
		// Nothing new was written: what is on disk from before the restart, if the disk answers;
		// else the summary of the row.
		var err error
		var tl tally
		var rel string
		if gaveUp {
			err = errDiskTimeout
		} else {
			tl, rel, err = r.w.onDiskWithin(r.job, r.w.grace)
		}
		if err != nil {
			ctx, cancel := context.WithTimeout(context.Background(), dbWait)
			a, row, rowOK := r.w.air(ctx, r.job)
			cancel()
			res = fromRow(a, row, rowOK)
			if reason != "" {
				res.Reason = reason
			}
			break
		}
		r.mu.Lock()
		r.t, r.rel = tl, rel
		r.mu.Unlock()
		res = r.snapshot(true)
		res.Reason = reason
	default:
		if opened {
			r.w.progress(r.job, r.snapshot(false))
		}
		res = r.snapshot(true)
		res.Reason = reason
	}
	r.mu.Lock()
	r.res = res
	r.mu.Unlock()
	r.closeDone()
}
