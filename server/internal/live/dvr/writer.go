package dvr

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// HungAfter is how long a write call on a part may take before the part counts as «hängt» (11
// 5.4): by then the backlog of BacklogTime has run full and the recording has a gap anyway.
// Interpretation of the build session: the paper names no number.
const HungAfter = BacklogTime

// dbTimeout bounds one statement of a writer.
const dbTimeout = 10 * time.Second

// Options configure a Recorder.
type Options struct {
	DB     *store.DB
	Space  Space
	Budget Budget // nil: every writer has its least part only
	Clock  Clock  // nil: SystemClock
	Logger *slog.Logger
	// Test values only: 0 takes the constant.
	SyncEvery    time.Duration
	StorageRetry time.Duration
	HungAfter    time.Duration
	MaxBacklog   int64 // the backlog of every writer, also below MinBacklog
	RecoverLimit time.Duration
}

// Recorder runs the writers of the recordings and reads their parts. Its methods may be called
// from any goroutine.
type Recorder struct {
	o           Options
	read, write *liveq.Queries

	mu      sync.Mutex
	writers map[string]*Writer
	closing bool

	probe func(op, recordingID string) // tests: runs before every file step of a writer
}

// NewRecorder returns a recorder.
func NewRecorder(o Options) *Recorder {
	if o.Clock == nil {
		o.Clock = SystemClock()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Budget == nil {
		o.Budget = noBudget{}
	}
	if o.SyncEvery <= 0 {
		o.SyncEvery = SyncEvery
	}
	if o.StorageRetry <= 0 {
		o.StorageRetry = StorageRetry
	}
	if o.HungAfter <= 0 {
		o.HungAfter = HungAfter
	}
	return &Recorder{o: o, read: liveq.New(o.DB.Read), write: liveq.New(o.DB.Write), writers: map[string]*Writer{}}
}

type noBudget struct{}

func (noBudget) Join() func()           { return func() {} }
func (noBudget) TakeBacklog(int64) bool { return false }
func (noBudget) GiveBacklog(int64)      {}

// Running reports whether a writer of the recording runs.
func (r *Recorder) Running(recordingID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.writers[recordingID]
	return ok
}

// Writers is the number of running writers.
func (r *Recorder) Writers() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.writers)
}

func (r *Recorder) writer(recordingID string) *Writer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writers[recordingID]
}

// Start starts the writer of a recording on the hold j.Stream: its reader at the ring, its
// backlog and its parts at the location (j.PlaceID, or the one in use). The error wraps
// ErrStorageMissing when there is no such location, ErrClosed while the recorder shuts down.
func (r *Recorder) Start(ctx context.Context, j Job) (*Writer, error) {
	if !IsRecordingDir(j.RecordingID) || j.Stream == nil {
		return nil, fmt.Errorf("dvr: invalid job for %q", j.RecordingID)
	}
	var (
		place Place
		err   error
	)
	if j.PlaceID != 0 {
		place, err = r.o.Space.Lookup(j.PlaceID)
		if errors.Is(err, ErrStorageMissing) {
			// The location may come back: the writer starts in a gap and checks it again.
			place, err = Place{ID: j.PlaceID}, nil
		}
	} else {
		place, err = r.o.Space.Place()
	}
	if err != nil {
		return nil, err
	}
	nextPart, err := r.read.DvwNextPart(ctx, j.RecordingID)
	if err != nil {
		return nil, err
	}
	nextGap, err := r.read.DvwNextGap(ctx, j.RecordingID)
	if err != nil {
		return nil, err
	}
	w := &Writer{r: r, id: j.RecordingID, st: j.Stream, place: place, from: j.From, fromReason: j.FromReason,
		nextPart: int(nextPart), lastPart: int(nextPart) - 1, nextGap: int(nextGap), changed: make(chan struct{}), done: make(chan struct{}),
		finished: make(chan struct{})}
	if w.fromReason == "" {
		w.fromReason = GapSourceUnreachable
	}
	if g, err := r.read.DvwRunningGap(ctx, j.RecordingID); err == nil {
		w.gap = &runningGap{seq: int(g.Seq), at: time.UnixMilli(g.StartedAt), reason: Reason(g.Reason)}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	w.q = newQueue(r.o.Budget)
	if r.o.MaxBacklog > 0 {
		w.q.setLimit(r.o.MaxBacklog)
	}
	w.leave = r.o.Budget.Join()
	w.ctx, w.cancel = context.WithCancel(context.Background())
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		w.leave()
		w.cancel()
		return nil, ErrClosed
	}
	if _, ok := r.writers[j.RecordingID]; ok {
		r.mu.Unlock()
		w.leave()
		w.cancel()
		return nil, fmt.Errorf("dvr: recording %s already has a writer", j.RecordingID)
	}
	r.writers[j.RecordingID] = w
	r.mu.Unlock()
	if place.Root.Dir() == "" {
		w.down.Store(true)
		w.q.push(item{kind: itemDown, at: r.o.Clock.Now(), reason: GapStorageMissing})
	}
	f := &feed{w: w, an: mpegts.NewAnalyzer(0)}
	go f.run()
	go w.events()
	go w.run()
	return w, nil
}

// Writer writes one recording.
type Writer struct {
	r      *Recorder
	id     string
	st     Stream
	place  Place
	q      *queue
	leave  func()
	ctx    context.Context
	cancel context.CancelFunc

	from       time.Time
	fromReason Reason

	fed      atomic.Int64 // the stream position up to which the feed read the ring
	down     atomic.Bool  // the location failed: the feed drops until it is in order again
	switched atomic.Bool  // the source changed: the next keyframe starts a new part
	renew    atomic.Bool  // the writer gave the part up: the next keyframe starts a new part

	// writer goroutine state
	nextPart, nextGap int
	lastPart          int // the part written last (live_recording_gaps.after_part); 0: none yet
	gap               *runningGap
	cur               *openPart
	block             []byte
	parts, gaps       int
	bytes             int64 // saved stands of the closed parts
	lastGap           Reason
	retry             func() bool
	syncTimer         func() bool
	lastSeen          time.Time // when the last data came to the writer
	lastKeyAt         time.Time // arrival of the last keyframe written

	mu       sync.Mutex
	live     *livePart // the part being written as the readers see it
	changed  chan struct{}
	ended    bool
	result   Result
	done     chan struct{} // the hold ended by itself
	finished chan struct{} // the writer goroutine returned
	stopOnce sync.Once
}

type runningGap struct {
	seq    int
	at     time.Time
	reason Reason
}

// openPart is the part the writer goroutine writes.
type openPart struct {
	seq    int
	files  partFiles
	x      *indexer
	size   int64 // bytes written to the file
	saved  int64 // bytes synced and saved
	start  time.Time
	idxBuf []byte
}

// livePart is what readers of a running recording see of the part being written: the index so
// far and the bytes in the file (also before fdatasync, 11 6.2).
type livePart struct {
	seq     int
	tables  []byte
	entries []entry
	size    int64
	storage int64
}

// ID is the recording.
func (w *Writer) ID() string { return w.id }

// Done is closed when the hold of the writer ended from the server's side (Stream.Done): the part
// is closed and a gap with Stream.End runs. The planner stops the writer at the end it chooses.
func (w *Writer) Done() <-chan struct{} { return w.done }

// Stop ends the writer at end: the part is closed (flush, fdatasync, index), a running gap ends
// at end, and the saved stand goes to the database. It waits for the writer goroutine; ctx bounds
// the wait (a write call that hangs is not waited for).
func (w *Writer) Stop(ctx context.Context, end time.Time) (Result, error) {
	reply := make(chan Result, 1)
	w.stopOnce.Do(func() {
		w.q.push(item{kind: itemStop, at: end, reply: reply})
	})
	select {
	case res := <-reply:
		<-w.finished
		return res, nil
	case <-w.finished:
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.result, nil
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// changedLocked wakes the readers of the running recording.
func (w *Writer) changedLocked() {
	close(w.changed)
	w.changed = make(chan struct{})
}

// events forwards the events of the stream to the writer goroutine.
func (w *Writer) events() {
	for {
		select {
		case <-w.ctx.Done():
			return
		case e := <-w.st.Events():
			switch e.Kind {
			case EventOutage:
				w.q.push(item{kind: itemOutage, at: e.At, reason: e.Reason})
			case EventSwitched:
				w.switched.Store(true)
				w.q.push(item{kind: itemSwitched, at: e.At})
			}
		}
	}
}

// --- the writer goroutine ----------------------------------------------------------------------

func (w *Writer) run() {
	defer close(w.finished)
	defer w.leave()
	defer w.cancel()
	defer func() {
		w.r.mu.Lock()
		if w.r.writers[w.id] == w {
			delete(w.r.writers, w.id)
		}
		w.r.mu.Unlock()
		w.q.discard()
		w.mu.Lock()
		w.ended = true
		w.changedLocked()
		w.mu.Unlock()
	}()
	for {
		it, ok := w.q.take()
		if !ok {
			return
		}
		last := w.handle(it)
		w.q.release(it)
		if last {
			return
		}
	}
}

// handle takes one item; true ends the writer.
func (w *Writer) handle(it item) bool {
	now := w.r.o.Clock.Now()
	switch it.kind {
	case itemPart:
		w.closePart()
		if !w.down.Load() {
			w.startPart(it)
		}
	case itemData:
		w.data(it)
	case itemOutage:
		w.openGap(it.at, it.reason)
		if w.lastKeyAt.After(it.at) { // the data came back before the event did
			w.closeGap(w.lastKeyAt)
		}
	case itemSwitched:
		w.closeGap(it.at)
		w.openGap(it.at, GapSourceSwitched)
	case itemSlow:
		w.closePart()
		w.openGap(it.at, GapDiskTooSlow)
	case itemDown:
		w.closePart()
		w.closeGap(it.at)
		w.openGap(it.at, it.reason)
		w.armRetry()
	case itemRetry:
		w.checkPlace()
	case itemSync:
		w.sync(now)
	case itemEnded:
		w.closePart()
		if it.reason != "" {
			w.closeGap(it.at)
			w.openGap(it.at, it.reason)
		}
		close(w.done)
	case itemStop:
		w.closePart()
		if w.parts == 0 && w.gap == nil && !w.from.IsZero() && it.at.After(w.from) {
			w.openGap(w.from, w.fromReason) // no data at all from the start of writing
		}
		w.closeGap(it.at)
		w.finish()
		it.reply <- w.result
		return true
	case itemShutdown:
		w.closePart()
		w.finish()
		it.reply <- w.result
		return true
	}
	return false
}

func (w *Writer) finish() {
	w.cancel()
	w.stopTimers()
	w.mu.Lock()
	w.result = Result{Parts: w.parts, Bytes: w.bytes, Gaps: w.gaps, Reason: w.lastGap}
	w.mu.Unlock()
}

func (w *Writer) stopTimers() {
	if w.retry != nil {
		w.retry()
		w.retry = nil
	}
	if w.syncTimer != nil {
		w.syncTimer()
		w.syncTimer = nil
	}
}

// startPart opens the next part at the place: room, the folder opened by the location, the
// files, the row; the gap that ran ends at the arrival of its first keyframe.
func (w *Writer) startPart(it item) {
	limit := backlogLimit(it.params.Bitrate)
	if w.r.o.MaxBacklog > 0 {
		limit = w.r.o.MaxBacklog
	}
	w.q.setLimit(limit)
	if err := w.r.o.Space.Room(w.place, limit); err != nil {
		w.storageDown(it.at, err)
		return
	}
	params, err := json.Marshal(PartParams{Stream: it.params.Stream, OutOfStream: it.params.OutOfStream})
	if err != nil {
		params = nil
	}
	var (
		seq int
		pf  partFiles
	)
	for {
		if w.nextPart > MaxPart {
			w.storageDown(it.at, fmt.Errorf("dvr: recording %s has %d parts: %w", w.id, MaxPart, ErrStorageFull))
			return
		}
		seq = w.nextPart
		w.nextPart++
		// The row comes before the files, so no file of a part lies there without its row: a
		// crash in between leaves an open row without a file, which the start marks missing.
		ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
		err := w.r.write.DvwInsertPart(ctx, liveq.DvwInsertPartParams{RecordingID: w.id, Seq: int64(seq),
			StorageID: w.place.ID, StreamID: nullInt(it.params.StreamID), StartedAt: it.at.UnixMilli(),
			Params: sql.NullString{String: string(params), Valid: params != nil}})
		cancel()
		if err != nil {
			// No row, no file: the part is given up, the next keyframe tries again.
			w.r.o.Logger.Warn("live recording part", "recording_id", w.id, "seq", seq, "err", err)
			w.renew.Store(true)
			return
		}
		err = w.stepOn("create", seq, func() error {
			root, err := w.r.o.Space.OpenRoot(w.place)
			if err != nil {
				return err
			}
			defer root.Close()
			pf, err = createPart(root, w.id, seq)
			return err
		})
		if err == nil {
			err = w.stepOn("syncdir", seq, func() error {
				root, err := w.r.o.Space.OpenRoot(w.place)
				if err != nil {
					return err
				}
				defer root.Close()
				return syncDir(root, w.id)
			})
		}
		if err == nil {
			break
		}
		pf.close()
		w.dropRow(seq)
		switch {
		case errors.Is(err, fs.ErrExist):
			// A file of this number without its row, left by a crash before the row came
			// first: it says nothing about the location, the part takes the next number.
			w.r.o.Logger.Warn("live recording part taken", "recording_id", w.id, "seq", seq)
			continue
		case errors.Is(err, errHung):
			return // stepOn opened the gap; the feed starts a new part
		}
		w.failed(it.at, err)
		return
	}
	if w.parts == 0 && w.gap == nil && !w.from.IsZero() && it.at.After(w.from) {
		w.openGap(w.from, w.fromReason) // no keyframe at the start of writing (11 3.3, 3.7)
	}
	p := &openPart{seq: seq, files: pf, x: newIndexer(it.at), start: it.at}
	w.cur, w.parts, w.lastPart = p, w.parts+1, seq
	w.closeGap(it.at)
	w.state(liveq.DvwWritingParams{ID: w.id, Now: w.r.o.Clock.Now().UnixMilli()})
	w.mu.Lock()
	w.live = &livePart{seq: p.seq, tables: append([]byte(nil), it.data...), storage: w.place.ID}
	w.mu.Unlock()
	w.lastSeen, w.lastKeyAt = it.at, it.at
	w.append(it.data)
	w.armSync()
}

// dropRow marks the row of a part that got no data «missing» with 0 bytes: the playlist and the
// start leave it out.
func (w *Writer) dropRow(seq int) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := w.r.write.DvwMissingPart(ctx, liveq.DvwMissingPartParams{RecordingID: w.id, Seq: int64(seq)}); err != nil {
		w.r.o.Logger.Warn("live recording part", "recording_id", w.id, "seq", seq, "err", err)
	}
}

// data writes bytes of the part.
func (w *Writer) data(it item) {
	p := w.cur
	if p == nil {
		if !w.down.Load() {
			w.renew.Store(true) // the part ended under the feed (a hung call): a new one at the next keyframe
		}
		return
	}
	w.lastSeen = it.seen
	if it.brk {
		p.x.brk()
	}
	if it.key {
		p.x.hint(p.size+int64(len(w.block)), it.at)
		w.lastKeyAt = it.at
		if w.gap != nil {
			w.closeGap(it.at) // the source delivers again in the same part
			w.state(liveq.DvwWritingParams{ID: w.id, Now: w.r.o.Clock.Now().UnixMilli()})
		}
	}
	w.append(it.data)
}

// append adds bytes to the block and writes full blocks.
func (w *Writer) append(data []byte) {
	p := w.cur
	for len(data) > 0 && w.cur == p {
		n := min(len(data), BlockSize-len(w.block))
		p.x.feed(data[:n])
		w.block = append(w.block, data[:n]...)
		data = data[n:]
		if len(w.block) == BlockSize {
			w.flush()
		}
	}
}

// flush writes the block and the index records it completes; readers see them at once.
func (w *Writer) flush() bool {
	p := w.cur
	if p == nil || len(w.block) == 0 {
		return p != nil
	}
	err := w.step("write", func() error {
		_, err := p.files.ts.Write(w.block)
		return err
	})
	if err == nil {
		p.size += int64(len(w.block))
		err = w.writeIndex(p, p.x.take())
	}
	w.block = w.block[:0]
	if err != nil {
		w.failed(w.lastSeen, err)
		return false
	}
	w.mu.Lock()
	if w.live != nil && w.live.seq == p.seq {
		w.live.size = p.size
	}
	w.changedLocked()
	w.mu.Unlock()
	return true
}

// writeIndex appends the records to the index file and to the part readers see.
func (w *Writer) writeIndex(p *openPart, entries []entry) error {
	if len(entries) == 0 {
		return nil
	}
	p.idxBuf = p.idxBuf[:0]
	for _, e := range entries {
		p.idxBuf = appendRecord(p.idxBuf, e)
	}
	err := w.step("index", func() error {
		_, err := p.files.idx.Write(p.idxBuf)
		return err
	})
	if err != nil {
		return err
	}
	w.mu.Lock()
	if w.live != nil && w.live.seq == p.seq {
		w.live.entries = append(w.live.entries, entries...)
	}
	w.mu.Unlock()
	return nil
}

// sync writes the block, runs fdatasync on the part and its index and saves the stand in the
// database afterwards, outside any transaction (11 5.3); then it checks the reserve.
func (w *Writer) sync(now time.Time) {
	w.syncTimer = nil
	p := w.cur
	if p == nil || !w.flush() {
		return
	}
	err := w.step("sync", func() error { return errors.Join(datasync(p.files.ts), datasync(p.files.idx)) })
	if err != nil {
		w.failed(now, err)
		return
	}
	p.saved = p.size
	w.save(p)
	if err := w.r.o.Space.Room(w.place, 0); err != nil {
		w.storageDown(now, err)
		return
	}
	w.armSync()
}

func (w *Writer) save(p *openPart) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	last, ok := p.x.lastPTS()
	first, fok := p.x.firstPTS()
	if err := w.r.write.DvwSavePart(ctx, liveq.DvwSavePartParams{Bytes: p.saved, FirstPts: sql.NullInt64{Int64: first, Valid: fok},
		LastPts: sql.NullInt64{Int64: last, Valid: ok}, DataErrors: p.x.dataErrors(), RecordingID: w.id,
		Seq: int64(p.seq)}); err != nil {
		w.r.o.Logger.Warn("live recording save", "recording_id", w.id, "seq", p.seq, "err", err)
	}
	if err := w.r.write.DvwRecordingBytes(ctx, w.id); err != nil {
		w.r.o.Logger.Warn("live recording bytes", "recording_id", w.id, "err", err)
	}
}

// closePart ends the part being written: the block, the last index records and the end record,
// fdatasync, close; the row gets its final stand and the arrival of its last picture as its end. A
// part that failed keeps its last saved stand.
func (w *Writer) closePart() {
	p := w.cur
	if p == nil {
		return
	}
	end := p.x.endAt()
	if w.syncTimer != nil {
		w.syncTimer()
		w.syncTimer = nil
	}
	ok := w.flush() && w.cur == p
	if ok {
		err := w.writeIndex(p, p.x.end())
		if err == nil {
			err = w.step("sync", func() error { return errors.Join(datasync(p.files.ts), datasync(p.files.idx)) })
		}
		if err == nil {
			p.saved = p.size
		} else {
			w.failed(end, err)
		}
	}
	w.release(p, end)
}

// release closes the files of p and its row with the saved stand.
func (w *Writer) release(p *openPart, end time.Time) {
	if w.cur != p {
		return
	}
	w.cur = nil
	w.block = w.block[:0]
	_ = w.step("close", func() error { p.files.close(); return nil })
	if end.Before(p.start) {
		end = p.start
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	last, ok := p.x.lastPTS()
	first, fok := p.x.firstPTS()
	if err := w.r.write.DvwClosePart(ctx, liveq.DvwClosePartParams{EndedAt: sql.NullInt64{Int64: end.UnixMilli(), Valid: true},
		Bytes: p.saved, FirstPts: sql.NullInt64{Int64: first, Valid: fok}, LastPts: sql.NullInt64{Int64: last, Valid: ok},
		DataErrors:  p.x.dataErrors(),
		RecordingID: w.id, Seq: int64(p.seq)}); err != nil {
		w.r.o.Logger.Warn("live recording close", "recording_id", w.id, "seq", p.seq, "err", err)
	}
	if err := w.r.write.DvwRecordingBytes(ctx, w.id); err != nil {
		w.r.o.Logger.Warn("live recording bytes", "recording_id", w.id, "err", err)
	}
	w.bytes += p.saved
	w.mu.Lock()
	w.live = nil
	w.changedLocked()
	w.mu.Unlock()
}

// failed turns a write error into a state of the location (never a program error, 11 5.3): the
// part ends with its saved stand, the recording gets a gap and checks the location again.
func (w *Writer) failed(at time.Time, err error) {
	if errors.Is(err, errHung) {
		return // the call came back after the part was given up; the feed starts a new one
	}
	w.r.o.Space.Failed(w.place, err)
	w.storageDown(at, err)
}

// storageDown ends the part and opens the gap of the location; the feed drops until checkPlace
// finds the location in order.
func (w *Writer) storageDown(at time.Time, err error) {
	w.r.o.Logger.Warn("live recording storage", "recording_id", w.id, "location_id", w.place.ID, "err", err)
	w.down.Store(true)
	if p := w.cur; p != nil {
		w.release(p, p.x.endAt())
	}
	w.closeGap(at)
	w.openGap(at, gapOf(err))
	w.armRetry()
}

// checkPlace looks at the location again after StorageRetry, in a gap for a full disk every
// StorageFullRetry; once it is in order, the feed
// starts a new part at the next keyframe (11 5.4, 5.6). It is never another place (T-25).
func (w *Writer) checkPlace() {
	w.retry = nil
	if !w.down.Load() {
		return
	}
	if w.place.Root.Dir() == "" { // the location was missing at the start
		p, err := w.r.o.Space.Lookup(w.place.ID)
		if err != nil {
			w.armRetry()
			return
		}
		w.place = p
	}
	err := w.r.o.Space.Room(w.place, MinBacklog)
	if err == nil {
		var root interface{ Close() error }
		root, err = w.r.o.Space.OpenRoot(w.place)
		if err == nil {
			_ = root.Close()
		}
	}
	if err != nil {
		if w.gap != nil && w.gap.reason != gapOf(err) {
			at := w.r.o.Clock.Now()
			w.closeGap(at)
			w.openGap(at, gapOf(err))
		}
		w.armRetry()
		return
	}
	w.down.Store(false)
}

func (w *Writer) armRetry() {
	if w.retry != nil {
		return
	}
	every := w.r.o.StorageRetry
	if w.gap != nil && w.gap.reason == GapStorageFull {
		every = min(every, StorageFullRetry) // the gap ends soon after the room is free (AK-L-027 (b))
	}
	w.retry = w.r.o.Clock.AfterFunc(every, func() { w.q.push(item{kind: itemRetry}) })
}

func (w *Writer) armSync() {
	if w.syncTimer != nil {
		return
	}
	w.syncTimer = w.r.o.Clock.AfterFunc(w.r.o.SyncEvery, func() { w.q.push(item{kind: itemSync}) })
}

// openGap starts a gap at at for reason, unless one runs; the recording is «läuft mit Lücke».
func (w *Writer) openGap(at time.Time, reason Reason) {
	if w.gap != nil {
		return
	}
	after := sql.NullInt64{Int64: int64(w.lastPart), Valid: w.lastPart > 0}
	g := &runningGap{seq: w.nextGap, at: at, reason: reason}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := w.r.write.DvwOpenGap(ctx, liveq.DvwOpenGapParams{RecordingID: w.id, Seq: int64(g.seq),
		StartedAt: at.UnixMilli(), Reason: string(reason), AfterPart: after}); err != nil {
		w.r.o.Logger.Warn("live recording gap", "recording_id", w.id, "reason", reason, "err", err)
		return
	}
	if err := w.r.write.DvwInGap(ctx, liveq.DvwInGapParams{ID: w.id, Now: w.r.o.Clock.Now().UnixMilli()}); err != nil {
		w.r.o.Logger.Warn("live recording state", "recording_id", w.id, "err", err)
	}
	w.gap, w.nextGap, w.gaps, w.lastGap = g, w.nextGap+1, w.gaps+1, reason
}

// closeGap ends the gap that runs at at.
func (w *Writer) closeGap(at time.Time) {
	g := w.gap
	if g == nil {
		return
	}
	w.gap = nil
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := w.r.write.DvwCloseGap(ctx, liveq.DvwCloseGapParams{EndedAt: at.UnixMilli(), RecordingID: w.id,
		Seq: int64(g.seq)}); err != nil {
		w.r.o.Logger.Warn("live recording gap", "recording_id", w.id, "err", err)
	}
}

func (w *Writer) state(arg liveq.DvwWritingParams) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := w.r.write.DvwWriting(ctx, arg); err != nil {
		w.r.o.Logger.Warn("live recording state", "recording_id", w.id, "err", err)
	}
}

// errHung: a write call on the part came back after HungAfter; the part was given up.
var errHung = errors.New("dvr: part hung")

// step runs fn, one call on the files of the part being written; stepOn names the part.
func (w *Writer) step(op string, fn func() error) error {
	seq := 0
	if w.cur != nil {
		seq = w.cur.seq
	}
	return w.stepOn(op, seq, fn)
}

// stepOn runs fn, one call on the files of part seq (0: none). When it takes longer than
// HungAfter, the part counts as «hängt» (11 5.4): its row says so, and once the call returns the
// part is given up and stepOn returns errHung: the part being written is closed, a gap
// «disk_too_slow» runs and the feed starts a new part. The goroutine cannot be ended in between;
// the feed drops meanwhile.
func (w *Writer) stepOn(op string, seq int, fn func() error) error {
	var (
		stop func() bool
		hung atomic.Bool
	)
	if seq != 0 {
		stop = w.r.o.Clock.AfterFunc(w.r.o.HungAfter, func() {
			hung.Store(true)
			ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
			defer cancel()
			if err := w.r.write.DvwHungPart(ctx, liveq.DvwHungPartParams{RecordingID: w.id, Seq: int64(seq)}); err != nil {
				w.r.o.Logger.Warn("live recording hung", "recording_id", w.id, "err", err)
			}
		})
	}
	if w.r.probe != nil {
		w.r.probe(op, w.id)
	}
	err := fn()
	if stop != nil {
		stop()
	}
	if !hung.Load() || op == "close" {
		return err
	}
	w.r.o.Logger.Warn("live recording part hung", "recording_id", w.id, "seq", seq, "op", op)
	end := w.lastSeen
	if p := w.cur; p != nil && p.seq == seq {
		end = p.x.endAt()
		w.release(p, end)
	}
	w.openGap(end, GapDiskTooSlow)
	w.renew.Store(true)
	return errHung
}

// backlogLimit is the backlog of a writer: 60 s at the bitrate, at least the least part, at most
// MaxBacklog (11 5.3).
func backlogLimit(bitrate int64) int64 {
	if bitrate <= 0 {
		return MaxBacklog
	}
	return min(MaxBacklog, max(MinBacklog, bitrate/8*int64(BacklogTime/time.Second)))
}

func nullInt(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: v != 0} }

// Shutdown closes the parts of every writer in parallel (12: the goal is below 3 s); the
// recordings stay «recording», and the start continues them with a gap «server_not_running». ctx
// bounds the wait.
func (r *Recorder) Shutdown(ctx context.Context) {
	r.mu.Lock()
	r.closing = true
	ws := make([]*Writer, 0, len(r.writers))
	for _, w := range r.writers {
		ws = append(ws, w)
	}
	r.mu.Unlock()
	for _, w := range ws {
		w.stopOnce.Do(func() { w.q.push(item{kind: itemShutdown, reply: make(chan Result, 1)}) })
	}
	for _, w := range ws {
		select {
		case <-w.finished:
		case <-ctx.Done():
			r.o.Logger.Warn("live recording shutdown", "recording_id", w.id, "err", ctx.Err())
			return
		}
	}
}

// --- the feed --------------------------------------------------------------------------------

// feed reads the ring with the writer's own reader and hands parts and bytes to the writer
// goroutine. It never waits for the disk: a full backlog drops data up to the next keyframe, and
// the recording gets a gap «disk_too_slow» (T-8).
type feed struct {
	w        *Writer
	an       *mpegts.Analyzer
	inPart   bool
	dropping bool
}

func (f *feed) run() {
	w := f.w
	// The reader at the ring does not see the end of the hold: ctx ends with it.
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go func() {
		select {
		case <-w.st.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	buf := make([]byte, hub.BlockSize+hub.MinRead)
	for {
		rd, err := w.st.Reader(ctx)
		if err != nil {
			if w.ctx.Err() == nil {
				w.q.push(item{kind: itemEnded, at: w.r.o.Clock.Now(), reason: w.st.End()})
			}
			return
		}
		f.inPart = false // a new reader starts a new part (a new ring after an end of the source)
		f.an = mpegts.NewAnalyzer(0)
		for {
			c, err := rd.Read(ctx, buf)
			if err != nil {
				break
			}
			f.chunk(c)
		}
		rd.Close()
		if w.ctx.Err() != nil {
			return
		}
		// The hold ended (or the ring closed): Reader says which on the next round.
	}
}

func (f *feed) chunk(c hub.Chunk) {
	w := f.w
	tables, data := c.Data[:c.Tables], c.Data[c.Tables:]
	defer w.fed.Store(c.Pos + int64(len(data)))
	defer func() {
		for i := 0; i+mpegts.PacketSize <= len(c.Data); i += mpegts.PacketSize {
			_, _ = f.an.Feed(c.Data[i : i+mpegts.PacketSize])
		}
	}()
	now := w.r.o.Clock.Now()
	if c.Gap && f.inPart { // overtaken: the writer did not keep up
		w.q.push(item{kind: itemSlow, at: now})
		f.inPart = false
	}
	if c.NewSection && !c.Start || w.switched.Swap(false) || w.renew.Swap(false) {
		f.inPart = false
	}
	if w.down.Load() {
		f.inPart = false
		return
	}
	if !f.inPart {
		k := c.Keyframe
		if k == nil || f.dropping && w.q.size() > w.q.limitNow()/2 {
			return
		}
		tb := append([]byte(nil), tables...)
		if len(tb) == 0 {
			if t := f.an.Tables(); t != nil {
				tb = mpegts.StampTables(nil, t.Packets, f.an.LastCC)
			}
		}
		if len(tb) == 0 {
			return // no tables yet: wait for the next keyframe
		}
		if !w.q.push(item{kind: itemPart, at: k.Arrival, data: tb, params: w.st.Params(), seen: now}) {
			f.drop(now)
			return
		}
		f.inPart, f.dropping = true, false
		if !w.q.push(item{kind: itemData, data: append([]byte(nil), data...), key: true, at: k.Arrival, seen: now}) {
			f.drop(now)
		}
		return
	}
	it := item{kind: itemData, data: append([]byte(nil), data...), brk: c.Discontinuity, seen: now}
	if c.Keyframe != nil {
		it.key, it.at = true, c.Keyframe.Arrival
	}
	if !w.q.push(it) {
		f.drop(now)
	}
}

// drop gives up the part after a full backlog: a gap «disk_too_slow» until a new part starts once
// half the backlog is free.
func (f *feed) drop(now time.Time) {
	if f.inPart {
		f.w.q.push(item{kind: itemSlow, at: now})
	}
	f.inPart, f.dropping = false, true
}

// --- the backlog -----------------------------------------------------------------------------

type itemKind uint8

const (
	itemPart     itemKind = iota + 1 // a new part starts at the keyframe arriving at at; data: its tables
	itemData                         // bytes of the part; key: they start at a keyframe arriving at at; brk: a discontinuity before them
	itemOutage                       // the source stopped at at for reason
	itemSwitched                     // the source changed at at
	itemSlow                         // the feed dropped data from at
	itemDown                         // the location is missing from at (the writer started without it)
	itemEnded                        // the hold ended at at for reason
	itemSync                         // the clock: fdatasync and save
	itemRetry                        // the clock: check the location again
	itemStop                         // the end of writing at at
	itemShutdown                     // the server shuts down
)

type item struct {
	kind   itemKind
	data   []byte
	at     time.Time
	seen   time.Time
	reason Reason
	key    bool
	brk    bool
	params StreamParams
	reply  chan Result
}

// queue is the backlog between the feed and the writer goroutine. Data counts against the limit
// of the writer; the bytes beyond its least part (MinBacklog) count against the byte budget too.
// Items without data are always taken.
type queue struct {
	mu     sync.Mutex
	items  []item
	busy   int // items pushed and not released
	bytes  int64
	limit  int64
	over   int64 // taken from the budget
	closed bool
	wake   chan struct{}
	budget Budget
}

func newQueue(b Budget) *queue {
	return &queue{wake: make(chan struct{}, 1), budget: b, limit: MaxBacklog}
}

func (q *queue) setLimit(n int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.limit = n
}

func (q *queue) limitNow() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.limit
}

// push adds it; false when it holds data that does not fit the backlog or the budget, or the
// queue is closed.
func (q *queue) push(it item) bool {
	n := int64(len(it.data))
	q.mu.Lock()
	if q.closed || n > 0 && q.bytes+n > q.limit {
		q.mu.Unlock()
		return false
	}
	if over := max(q.bytes+n-MinBacklog, 0) - q.over; over > 0 {
		if !q.budget.TakeBacklog(over) {
			q.mu.Unlock()
			return false
		}
		q.over += over
	}
	q.items = append(q.items, it)
	q.bytes += n
	q.busy++
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}

func (q *queue) size() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes
}

// take returns the next item, waiting for one; false once the queue is discarded.
func (q *queue) take() (item, bool) {
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return item{}, false
		}
		if len(q.items) > 0 {
			it := q.items[0]
			q.items[0] = item{}
			q.items = q.items[1:]
			q.mu.Unlock()
			return it, true
		}
		q.mu.Unlock()
		<-q.wake
	}
}

// release gives back the bytes of an item the writer is done with.
func (q *queue) release(it item) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.bytes -= int64(len(it.data))
	q.busy--
	q.giveLocked()
}

// idle reports that every item pushed was handled.
func (q *queue) idle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.busy == 0
}

func (q *queue) giveLocked() {
	if back := q.over - max(q.bytes-MinBacklog, 0); back > 0 {
		q.over -= back
		q.budget.GiveBacklog(back)
	}
}

// discard drops what waits and gives every byte back; nothing is taken any more.
func (q *queue) discard() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, it := range q.items {
		q.bytes -= int64(len(it.data))
	}
	q.busy -= len(q.items)
	q.items, q.closed = nil, true
	q.giveLocked()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}
