package live

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The session buffer of a tune (concept 28 stage 4, 10-timeshift.md 2, 6, 9, 10.3 and 13;
// architecture 9 and 10.3). A tune with the effective right «Timeshift» opens its own buffer in
// the pool (package timeshift) as soon as its stream runs; the pool fills it from the tune's own
// reader at the ring. Opening takes steps on the disk, so it runs beside the tune: live plays from
// the ring meanwhile and never waits for the disk. The buffer goes at once with the tune (switch,
// end of the session, failed start), when only «Timeshift» is taken away, and ends on its own when
// the location fails or the pool ends it for room (Marco, 30 November 2026): the session then plays
// on from the ring without time shift, a paused or shifted viewer jumps to the live edge, and the
// heartbeat says timeshift_unavailable. Once the location is in order for 60 seconds the pool calls
// RecoverBuffers and every running tune with the right gets a new buffer from that moment.
//
// The transcode (10 6, fallback 05 4.5, W-1): ffmpeg reads the ring as in stage 1a; restartOutputAt
// starts a new output generation that reads the buffer from an entry on (a cursor), at most two in
// 10 seconds, and feeds ffmpeg only three segments ahead of what the client fetched. After 60
// seconds without a segment request the transcode of a tune with a buffer ends and the
// reservation stays; a seek or a heartbeat that reports playing again starts it anew. The
// direct path needs no process: the playlist and the segments come from the buffer (P6).

// TimeshiftPool is the pool of session buffers (timeshift.Pool).
type TimeshiftPool interface {
	// Open starts the buffer of owner on hub h; at is the key press, the rewind limit.
	Open(owner timeshift.Owner, h *hub.Hub, at time.Time) (*timeshift.Buffer, error)
	// Stats are the sums and settings; the sessions take the longest time shift from them.
	Stats() timeshift.Stats
}

// Values of the session buffer in the sessions.
const (
	// bufferWait is how long the answer of a tune waits for the decision on the buffer once the
	// first segment is there: the steps on a healthy disk take milliseconds, a hanging share is not
	// waited for (the heartbeat brings windowStart later).
	bufferWait = 500 * time.Millisecond
	// aheadSegments is how far a transcode that reads the buffer runs ahead of the segments the
	// client fetched (10 6: «plus drei Segmente Vorlauf»).
	aheadSegments = 3
	// aheadPoll is how often a throttled input looks again.
	aheadPoll = 50 * time.Millisecond
	// restartWait bounds how long restartOutputAt waits for the new output.
	restartWait = 5 * time.Second
	// unparkGrace is how long a parked transcode that should play again waits for a seek.
	unparkGrace = 2 * time.Second
)

// errBufferLeft ends a transcode output that read the session buffer and cannot read on (the buffer
// ended, the location does not answer, its piece was dropped): the tune starts the next output from
// the ring, or from the start of the window when only the piece under it was dropped.
var errBufferLeft = errors.New("live: the session buffer ended under the transcode")

// WithTimeshift gives the sessions the pool of session buffers and returns them; call it before
// Run. Without a pool no tune gets a buffer and LiveSession.timeshift stays absent (W-5).
func (s *Sessions) WithTimeshift(p TimeshiftPool) *Sessions {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pool = p
	return s
}

func (s *Sessions) timeshiftPool() TimeshiftPool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pool
}

// maxShift is the longest time shift of the settings; 0 without a pool. Never call it under a lock
// of the sessions: the pool asks BufferAlive under its own.
func (s *Sessions) maxShift() time.Duration {
	p := s.timeshiftPool()
	if p == nil {
		return 0
	}
	m := p.Stats().MaxMinutes
	if m <= 0 {
		m = timeshift.DefaultMaxMinutes
	}
	return time.Duration(m) * time.Minute
}

// BufferAlive implements timeshift.Options.Alive: the tune of owner still runs. It takes only the
// locks of the sessions, never one of a buffer.
func (s *Sessions) BufferAlive(o timeshift.Owner) bool {
	s.mu.Lock()
	ss := s.sessions[o.Session]
	s.mu.Unlock()
	if ss == nil {
		return false
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return !ss.ended && ss.cur != nil && ss.cur.seq == o.Tune
}

// RecoverBuffers implements timeshift.Options.OnRecover: the location is in order again, every
// running tune with the right and without a buffer gets a new one from now (04 9, 10 10.3).
func (s *Sessions) RecoverBuffers() {
	for _, t := range s.tunesWhere(func(ss *liveSession) bool { return ss.tsRight }) {
		if t.buf == nil {
			continue
		}
		if st := t.status().state; st != stateLive && st != stateReconnecting {
			continue
		}
		t.buf.open(time.Now())
	}
}

// tunesWhere returns the current tunes of the open sessions for which match holds (under ss.mu).
func (s *Sessions) tunesWhere(match func(*liveSession) bool) []*tune {
	s.mu.Lock()
	list := make([]*liveSession, 0, len(s.sessions))
	for _, ss := range s.sessions {
		list = append(list, ss)
	}
	s.mu.Unlock()
	var out []*tune
	for _, ss := range list {
		ss.mu.Lock()
		if !ss.ended && ss.cur != nil && match(ss) {
			out = append(out, ss.cur)
		}
		ss.mu.Unlock()
	}
	return out
}

// dropTimeshift takes the right «Timeshift» from the sessions for which match holds: their buffers
// go at once, playback goes on from the ring (04 9 «Entzug nur des Rechts Timeshift», AK-L-029).
func (s *Sessions) dropTimeshift(match func(*liveSession) bool) {
	for _, t := range s.tunesWhere(func(ss *liveSession) bool {
		if !match(ss) {
			return false
		}
		ss.tsRight = false
		return true
	}) {
		if t.buf != nil && t.buf.drop(timeshift.ReasonNoRight) {
			t.s.log.Info("live session buffer revoked", "session", t.ss.id, "tune", t.seq)
		}
	}
}

// tsSession is the session buffer of one tune: the buffer while it runs, why there is none, and
// the notices for the next heartbeat. Its lock comes after the locks of session and tune; nothing
// under it calls the pool.
type tsSession struct {
	t    *tune
	pool TimeshiftPool

	mu      sync.Mutex
	buf     *timeshift.Buffer
	opening bool
	decided chan struct{} // closed once the first opening decided
	reason  timeshift.Reason
	buffers int // buffers the tune had; the playlist counts on over them (P6)
	notices []string
	stopped bool
}

func newTsSession(t *tune, pool TimeshiftPool, right bool) *tsSession {
	ts := &tsSession{t: t, pool: pool, decided: make(chan struct{})}
	if !right {
		ts.reason = timeshift.ReasonNoRight
		close(ts.decided)
	}
	return ts
}

// open opens a buffer from at in a goroutine of its own, unless the tune has one, opens one, has
// no right or ended.
func (ts *tsSession) open(at time.Time) {
	ts.mu.Lock()
	if ts.stopped || ts.buf != nil || ts.opening || ts.reason == timeshift.ReasonNoRight {
		ts.mu.Unlock()
		return
	}
	ts.opening = true
	ts.mu.Unlock()
	t := ts.t
	go func() {
		b, err := ts.pool.Open(timeshift.Owner{Session: t.ss.id, Tune: t.seq}, t.hold.Hub(), at)
		ts.mu.Lock()
		ts.opening = false
		late := ts.stopped || ts.reason == timeshift.ReasonNoRight
		switch {
		case err != nil:
			ts.reason = timeshift.ReasonOf(err)
		case late:
		default:
			ts.buf, ts.reason = b, timeshift.ReasonNone
			ts.buffers++
		}
		ts.decideLocked()
		ts.mu.Unlock()
		switch {
		case err != nil:
			t.s.log.Info("live session buffer not opened", "session", t.ss.id, "tune", t.seq, "reason", string(timeshift.ReasonOf(err)))
			t.section() // a channel with long segments needs the transcode without a buffer
		case late:
			b.Close()
		default:
			go ts.watch(b)
		}
	}()
}

func (ts *tsSession) decideLocked() {
	select {
	case <-ts.decided:
	default:
		close(ts.decided)
	}
}

// watch waits for the end of buffer b. When it ended on its own (storage), the tune plays on from
// the ring: its notices (timeshift_unavailable) go to the next heartbeat and the path is decided
// again.
func (ts *tsSession) watch(b *timeshift.Buffer) {
	<-b.Done()
	ts.retire(b)
}

// reap retires the buffer of the tune when it ended and watch has not seen it yet.
func (ts *tsSession) reap() {
	ts.mu.Lock()
	b := ts.buf
	ts.mu.Unlock()
	if b == nil {
		return
	}
	select {
	case <-b.Done():
		ts.retire(b)
	default:
	}
}

// retire takes the ended buffer b out of the tune once: its reason and notices stay for the next
// heartbeat, and the path is decided again.
func (ts *tsSession) retire(b *timeshift.Buffer) {
	ts.mu.Lock()
	mine := ts.buf == b
	ts.mu.Unlock()
	if !mine {
		return
	}
	ts.pauseAnew() // before the buffer goes: the sweep must not see a pause without one
	ts.mu.Lock()
	mine = ts.buf == b
	if mine {
		ts.buf = nil
		if err := b.Err(); err != nil {
			ts.reason = timeshift.ReasonOf(err)
		}
		for _, n := range b.Notices() {
			ts.notices = append(ts.notices, string(n))
		}
	}
	ts.mu.Unlock()
	if mine {
		ts.t.s.log.Info("live session buffer ended", "session", ts.t.ss.id, "tune", ts.t.seq, "reason", string(timeshift.ReasonOf(b.Err())))
		ts.t.section() // long segments need the transcode without a buffer
	}
}

// pauseAnew lets a paused session count its pause from now when its buffer goes (10 5: «endet nach
// 60 Sekunden», not at once for a pause it began with a buffer; 10 13 «Ruht --> Ohne»). It runs
// before the buffer leaves the tune and under no lock of the buffer.
func (ts *tsSession) pauseAnew() {
	ss := ts.t.ss
	now := ts.t.s.now()
	ss.mu.Lock()
	if !ss.playing {
		ss.pausedSince = now
	}
	ss.mu.Unlock()
}

// drop ends the buffer for reason and reports whether there was one or one was opening.
func (ts *tsSession) drop(reason timeshift.Reason) bool {
	ts.mu.Lock()
	had := ts.buf != nil
	ts.mu.Unlock()
	if had {
		ts.pauseAnew()
	}
	ts.mu.Lock()
	b, opening := ts.buf, ts.opening
	ts.buf, ts.reason = nil, reason
	if b != nil {
		// The player learns it as from an end on its own (04 9: a shifted or paused viewer jumps to
		// the live edge).
		ts.notices = append(ts.notices, model.LiveNoticeTimeshiftUnavailable)
	}
	ts.decideLocked()
	ts.mu.Unlock()
	if b != nil {
		b.Close() // the files go in a goroutine of the pool
		ts.t.section()
	}
	return b != nil || opening
}

// stop ends the buffer with the tune; nothing opens any more.
func (ts *tsSession) stop() {
	ts.mu.Lock()
	ts.stopped = true
	b := ts.buf
	ts.buf = nil
	ts.decideLocked()
	ts.mu.Unlock()
	if b != nil {
		b.Close()
	}
}

// buffer is the running buffer, nil without one.
func (ts *tsSession) buffer() *timeshift.Buffer {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.buf
}

// current is the running buffer (nil without one) and how many buffers the tune had: a new buffer
// after a failed location numbers its segments from 0 again, the playlist counts on over them (P6).
func (ts *tsSession) current() (*timeshift.Buffer, int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.buf, ts.buffers
}

// usable reports whether the tune has a buffer or opens one (the decision of a channel with long
// segments, decide.go).
func (ts *tsSession) usable() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.buf != nil || ts.opening
}

// waitDecided waits at most d for the decision on the first buffer while it is being opened.
func (ts *tsSession) waitDecided(d time.Duration) {
	ts.mu.Lock()
	opening, ch := ts.opening, ts.decided
	ts.mu.Unlock()
	if !opening || d <= 0 {
		return
	}
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-ch:
	case <-tm.C:
	}
}

// beat returns the rewind limit (zero without a buffer) and the notices since the last heartbeat.
// A buffer that ended counts as gone at once, also before watch saw it end.
func (ts *tsSession) beat() (time.Time, []string) {
	ts.reap()
	ts.mu.Lock()
	b, out := ts.buf, ts.notices
	ts.notices = nil
	ts.mu.Unlock()
	if b == nil {
		return time.Time{}, out
	}
	for _, n := range b.Notices() {
		out = append(out, string(n))
	}
	return b.WindowStart(), out
}

// view is LiveSession.timeshift and actions: enabled only with a running buffer. While the first
// buffer is still being opened, enabled is false without a reason; the heartbeat brings windowStart
// once it runs.
func (ts *tsSession) view(maxMinutes int) (*model.LiveTimeshift, *model.LiveSessionActions) {
	ts.reap()
	ts.mu.Lock()
	b, reason := ts.buf, ts.reason
	ts.mu.Unlock()
	v := &model.LiveTimeshift{Enabled: b != nil, Reason: string(reason), MaxMinutes: maxMinutes}
	if b != nil {
		v.Reason, v.WindowStart = "", b.WindowStart()
	}
	return v, &model.LiveSessionActions{Pause: b != nil}
}

// timeshiftState is the state of a tune with a buffer beside live: paused while the heartbeat
// reports a pause, shifted while the player is behind the live edge (shiftState), "" else.
func (t *tune) timeshiftState(now time.Time, playing bool) string {
	if t.buf == nil || t.buf.buffer() == nil {
		return ""
	}
	if !playing {
		return model.LiveStatePaused
	}
	return t.shiftState(now)
}

// restartOutputAt starts the transcode of the tune again with the session buffer from entry e as
// its input: a new output generation with a discontinuity (fallback 05 4.5, W-1), at most
// RestartsPer in RestartWindow (else a *model.LiveTooFastError). It returns once the new output
// runs, at most restartWait. Without a buffer it reports timeshift.ErrGone; on the direct path
// there is nothing to restart (the playlist comes from the buffer) and it returns nil.
func (t *tune) restartOutputAt(e timeshift.Entry) error {
	if t.buf == nil || t.buf.buffer() == nil {
		return timeshift.ErrGone
	}
	now := t.s.now()
	t.mu.Lock()
	if !t.haveDec || t.dec.Target == nil {
		t.mu.Unlock()
		return nil
	}
	t.mu.Unlock()
	if wait, ok := t.ss.bookRestart(now, true); !ok {
		return &model.LiveTooFastError{RetryAfter: wait}
	}
	t.mu.Lock()
	ec := e
	t.from, t.restart, t.parked = &ec, true, false
	t.restartID++
	id := t.restartID
	t.mu.Unlock()
	t.wake()
	tm := time.NewTimer(restartWait)
	defer tm.Stop()
	for {
		t.mu.Lock()
		done, installed := t.answered >= id, t.installed
		t.mu.Unlock()
		if done {
			return nil
		}
		select {
		case <-installed: // an output started: is it the one of this request?
		case <-t.ctx.Done():
			return model.ErrLiveSessionGone
		case <-tm.C:
			return nil
		}
	}
}

// wake tells the run loop of the tune to look at restart and parked.
func (t *tune) wake() {
	select {
	case t.ctl <- struct{}{}:
	default:
	}
}

// park ends the transcode of a tune with a buffer that fetched no segment for the pause period,
// counted from the last segment or the start of its output (10 6 «nach 60 Sekunden ohne
// Segmentanfrage»); the reservation stays.
func (t *tune) park(now, lastSegment time.Time, pause time.Duration) {
	t.mu.Lock()
	o := t.out
	run := o != nil && o.dec.Target != nil && !t.parked && now.Sub(latest(lastSegment, t.outSince)) > pause
	if run {
		select {
		case <-o.done:
			run = false
		default:
		}
	}
	if run {
		t.parked = true
	}
	t.mu.Unlock()
	if run {
		t.s.log.Info("live transcode parked", "session", t.ss.id, "tune", t.seq)
		t.wake()
	}
}

// unpark starts a parked transcode again (from the ring unless a seek named an entry).
func (t *tune) unpark() {
	t.mu.Lock()
	was := t.parked
	t.parked = false
	t.mu.Unlock()
	if was {
		t.wake()
	}
}

// control takes the request of the run loop: a restart (seek) or a park.
func (t *tune) control() (restart, parked bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	restart, parked = t.restart, t.parked
	t.restart = false
	return restart, parked
}

// waitParked waits while the transcode is parked; false when the tune ended meanwhile.
func (t *tune) waitParked() bool {
	for {
		select {
		case <-t.ctx.Done():
			return false
		case <-t.hold.Done():
			t.holdEnded(t.hold.Err())
			return false
		case <-t.ctl:
		}
		restart, parked := t.control()
		if restart {
			return true
		}
		if !parked {
			// Playing again: a seek of the client usually follows at once and starts the output at
			// its place; wait for it briefly, so that ffmpeg does not start twice (review L-10).
			return t.graceForSeek()
		}
	}
}

// graceForSeek waits up to unparkGrace for a seek after a parked transcode should play again;
// without one the output starts where the viewer paused (holdPlace).
func (t *tune) graceForSeek() bool {
	tm := time.NewTimer(unparkGrace)
	defer tm.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return false
		case <-t.hold.Done():
			t.holdEnded(t.hold.Err())
			return false
		case <-tm.C:
			t.holdPlace(false)
			return true
		case <-t.ctl:
			if restart, _ := t.control(); restart {
				return true
			}
		}
	}
}

// holdPlace makes the next transcode output read the buffer at the place of the viewer (behind:
// only when it is behind the live edge) and reports whether it did. Nothing is counted: it is no
// seek of the client.
func (t *tune) holdPlace(behind bool) bool {
	e := t.placeEntry(behind)
	if e == nil {
		return false
	}
	t.mu.Lock()
	t.from = e
	t.mu.Unlock()
	return true
}

// placeEntry is the buffer entry at the place of the viewer (behind: only when it is behind the
// live edge); nil without one.
func (t *tune) placeEntry(behind bool) *timeshift.Entry {
	if t.buf == nil {
		return nil
	}
	b := t.buf.buffer()
	if b == nil {
		return nil
	}
	segs := b.Segments()
	i, _, ok := t.viewerPlace(b, segs)
	if !ok || behind && i >= len(segs)-Window {
		return nil
	}
	ec := segs[i].Entry
	return &ec
}

// pauseOnBuffer moves a transcode that reads the ring onto the buffer at the place of a viewer who
// paused (10 6 «Umwandlung, Pause»: ffmpeg gets only what the client fetches): the output ring
// would overwrite the place within seconds. Nothing is counted. Entry and request are set together
// under one lock, so an output that starts meanwhile takes both or neither (review N-5).
func (t *tune) pauseOnBuffer() {
	t.mu.Lock()
	o := t.out
	ring := o != nil && o.dec.Target != nil && o.in != nil && !t.parked && !t.restart
	t.mu.Unlock()
	if !ring {
		return
	}
	e := t.placeEntry(false)
	if e == nil {
		return
	}
	t.mu.Lock()
	if t.out != o || t.parked || t.restart {
		t.mu.Unlock()
		return
	}
	t.from, t.restart = e, true
	t.mu.Unlock()
	t.s.log.Info("live transcode holds the place of the pause", "session", t.ss.id, "tune", t.seq)
	t.wake()
}

// stamp is the program date-time of output packets of a run that reads the buffer: the time of its
// entry plus the media time of the output clock (PCR) since the run began (10 3.2, 11: the time
// of the buffer, also after a transcode).
func (in *bufferInput) stamp(pkts []byte) time.Time {
	for i := 0; i+mpegts.PacketSize <= len(pkts); i += mpegts.PacketSize {
		h, err := mpegts.ParseHeader(pkts[i : i+mpegts.PacketSize])
		if err != nil || !h.HasPCR {
			continue
		}
		if !in.havePCR0 {
			in.pcr0, in.havePCR0 = h.PCR, true
		}
		d := h.PCR - in.pcr0
		if d < 0 {
			d += 1 << 33 // the 33-bit clock wrapped
		}
		in.lastStamp = in.base.Add(time.Duration(d * int64(time.Second) / 90_000))
	}
	if in.lastStamp.IsZero() {
		return in.base
	}
	return in.lastStamp
}

// rebase starts the clock of stamp again for a new run (a handover restarts the output clock).
func (in *bufferInput) rebase() {
	if !in.lastStamp.IsZero() {
		in.base = in.lastStamp
	}
	in.havePCR0 = false
}

// ahead counts the segments of output o after the last one the client fetched.
func (t *tune) ahead(o *output) int {
	segs := o.seg.Segments()
	if len(segs) == 0 {
		return 0
	}
	gen := segs[len(segs)-1].Gen
	t.mu.Lock()
	last := int64(-1)
	for k := range t.delivered {
		if k.gen == gen && k.seq > last {
			last = k.seq
		}
	}
	t.mu.Unlock()
	n := 0
	for _, sg := range segs {
		if sg.Gen == gen && sg.Seq > last {
			n++
		}
	}
	return n
}

// pumpInput is the input of a transcode: the ring (transcode.HubInput) or the buffer (bufferInput).
type pumpInput interface {
	transcode.LiveInput
	SetDrop(drop ...uint16)
	// Again starts the next run with the tables of the stream and reads on (tryFullProbe).
	Again()
}

// bufferInput is the LiveInput of a transcode that reads the session buffer from an entry on: the
// tracks it drops, the handovers of transcode.HubInput (a new section, a wrap of the source clock,
// the renewal of a run) at the entries of the buffer, and the throttle to aheadSegments segments
// beyond what the client fetched. When the cursor cannot read on, left says why.
type bufferInput struct {
	t       *tune
	out     *output
	b       *timeshift.Buffer
	c       *timeshift.Cursor
	filter  *mpegts.Filter
	an      *mpegts.Analyzer // the program, for its PCR PID
	buf     []byte
	data    []byte
	pending []byte
	resume  bool
	again   bool // the next chunk gets the tables of the stream before it (Again)
	wrapped bool
	clock   transcode.SourceClock
	mu      sync.Mutex
	err     error
	// the clock of stamp: base is the time of the entry (then of the last stamp at a new run),
	// pcr0 the first output clock of the run.
	base      time.Time
	pcr0      int64
	havePCR0  bool
	lastStamp time.Time
}

func newBufferInput(t *tune, out *output, b *timeshift.Buffer, c *timeshift.Cursor, from timeshift.Entry, drop []uint16) *bufferInput {
	return &bufferInput{t: t, out: out, b: b, c: c, filter: mpegts.NewFilter(drop...), an: mpegts.NewAnalyzer(0),
		buf: make([]byte, hub.BlockSize+hub.MinRead), base: from.At}
}

// SetDrop implements pumpInput.
func (in *bufferInput) SetDrop(drop ...uint16) { in.filter = mpegts.NewFilter(drop...) }

// Again implements pumpInput. A run that copies the video drops the picture up to the next
// keyframe.
func (in *bufferInput) Again() { in.again = true }

// Next implements transcode.LiveInput.
func (in *bufferInput) Next(ctx context.Context, cut bool) ([]byte, error) {
	var data []byte
	if in.resume {
		in.resume = false
		data, in.pending = in.pending, nil // it starts at an entry, with its tables
	} else {
		if err := in.throttle(ctx); err != nil {
			return nil, err
		}
		ch, err := in.c.Read(ctx, in.buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			return nil, in.fail(err)
		}
		var reason error
		switch {
		case ch.NewSection:
			reason = transcode.ErrNewSection
		case ch.Entry != nil && in.wrapped:
			reason = transcode.ErrSourceWrap
		case ch.Entry != nil && cut:
			reason = transcode.ErrRunRenewal
		}
		if reason != nil {
			in.pending = append(in.pending[:0:0], ch.Data...)
			in.resume, in.wrapped = true, false
			return nil, &transcode.HandoverError{Reason: reason}
		}
		data = ch.Data
	}
	in.data = in.data[:0]
	if tb := in.an.Tables(); in.again && tb != nil {
		for i := 0; i+mpegts.PacketSize <= len(tb.Packets); i += mpegts.PacketSize {
			in.data = in.filter.Filter(in.data, tb.Packets[i:i+mpegts.PacketSize])
		}
	}
	in.again = false
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		pkt := data[i : i+mpegts.PacketSize]
		if h, err := in.an.Feed(pkt); err == nil && in.clock.Wrapped(in.an, h) {
			in.wrapped = true
		}
		in.data = in.filter.Filter(in.data, pkt)
	}
	return in.data, nil
}

// throttle waits while the output runs aheadSegments ahead of the client.
func (in *bufferInput) throttle(ctx context.Context) error {
	for in.t.ahead(in.out) >= aheadSegments {
		tm := time.NewTimer(aheadPoll)
		select {
		case <-ctx.Done():
			tm.Stop()
			return ctx.Err()
		case <-tm.C:
		}
	}
	return nil
}

// fail notes why the cursor cannot read on. A dropped piece under it (a pause longer than the
// window) starts the next output at the start of the window (10 3.3); the end of the buffer, a
// location that does not answer, starts it from the ring.
func (in *bufferInput) fail(err error) error {
	t := in.t
	var from *timeshift.Entry
	if errors.Is(err, timeshift.ErrGone) {
		if segs := in.b.Segments(); len(segs) > 0 {
			e := segs[0].Entry
			from = &e
		}
	}
	t.mu.Lock()
	t.from = from
	t.mu.Unlock()
	in.mu.Lock()
	if in.err == nil {
		in.err = errors.Join(errBufferLeft, err)
	}
	e := in.err
	in.mu.Unlock()
	t.s.log.Info("live transcode left the session buffer", "session", t.ss.id, "tune", t.seq, "window_start", from != nil, "err", err)
	return e
}

// left is why the cursor stopped, nil while it reads.
func (in *bufferInput) left() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.err
}

// close ends the cursor.
func (in *bufferInput) close() { in.c.Close() }

// bufferAt is the running buffer when a transcode is to read it from entry from; nil else.
func (t *tune) bufferAt(from *timeshift.Entry) *timeshift.Buffer {
	if from == nil || t.buf == nil {
		return nil
	}
	return t.buf.buffer()
}

// noteBase keeps the PTS of the first segment of an output that reads the buffer.
func (o *output) noteBase() {
	select {
	case <-o.seg.First():
	case <-o.done:
		return
	}
	if segs := o.seg.Segments(); len(segs) > 0 {
		o.mu.Lock()
		o.basePTS, o.haveBase = segs[0].PTS, true
		o.mu.Unlock()
	}
}

// viewerPlace is where the viewer is in buffer b: the index of the buffer segment and the media
// time into it. On the direct path that is the buffer segment it fetched last (or its seek); with a
// transcode that reads the buffer, the entry of the output plus the media time (PTS) up to the
// output segment it fetched last; with a transcode from the ring, the arrival of that segment. ok
// is false when it fetched nothing.
func (t *tune) viewerPlace(b *timeshift.Buffer, segs []timeshift.Segment) (int, time.Duration, bool) {
	if len(segs) == 0 {
		return 0, 0, false
	}
	t.mu.Lock()
	o := t.out
	var last *spool.Segment
	if o != nil {
		if os := o.seg.Segments(); len(os) > 0 {
			gen := os[len(os)-1].Gen
			for i := range os {
				if _, ok := t.delivered[segKey{gen: gen, seq: os[i].Seq}]; ok && os[i].Gen == gen {
					last = &os[i]
				}
			}
		}
	}
	t.mu.Unlock()
	byTime := func(at time.Time) (int, time.Duration, bool) {
		if at.IsZero() {
			return 0, 0, false
		}
		i := 0
		for i+1 < len(segs) && !segs[i+1].At.After(at) {
			i++
		}
		return i, max(0, min(at.Sub(segs[i].At), segs[i].Duration)), true
	}
	switch {
	case o == nil:
		return 0, 0, false
	case o.dec.Target == nil:
		src := &t.src
		src.mu.Lock()
		at, mine := src.startAt, src.buf == b
		src.mu.Unlock()
		if !mine {
			return 0, 0, false
		}
		return byTime(at)
	case o.src != nil:
		o.mu.Lock()
		base, have := o.basePTS, o.haveBase
		o.mu.Unlock()
		target := o.from.PTS
		if last != nil && have && last.PTS > base {
			target += last.PTS - base
		}
		i := 0
		for i+1 < len(segs) && segs[i+1].PTS <= target {
			i++
		}
		if target < segs[i].PTS {
			return i, 0, true
		}
		return i, min(time.Duration((target-segs[i].PTS)*int64(time.Second)/90_000), segs[i].Duration), true
	case last != nil:
		return byTime(last.At)
	}
	return 0, 0, false
}

// keepPlace prepares a new output generation of SetOutput (10 6 «an der aktuellen Stelle»): when
// the viewer is behind the live edge of the buffer, a transcode starts at the keyframe of the buffer
// segment that holds its place, and the direct path keeps that place as the start point of the
// playlist. From a transcode to the direct path the playlist lists the whole window again, so the
// place (at live: the newest segment) becomes its start point. It returns the place in seconds from
// the start of the playlist the client loads next; 0 at live on the same path, without a buffer.
func (t *tune) keepPlace() float64 {
	if t.buf == nil {
		return 0
	}
	b := t.buf.buffer()
	if b == nil {
		return 0
	}
	segs := b.Segments()
	if len(segs) == 0 {
		return 0
	}
	i, off, ok := t.viewerPlace(b, segs)
	live := !ok || i >= len(segs)-Window
	_, d := t.plan()
	t.mu.Lock()
	out := t.out
	t.mu.Unlock()
	if d.Target == nil && out != nil && out.dec.Target != nil {
		// From a transcode to the direct path the playlist lists the whole window of the buffer again
		// from the rewind limit (P6, review M-3): 0 is its start, so live is the newest segment.
		at := segs[len(segs)-1].At
		if !live {
			at = segs[i].At.Add(off)
		}
		t.src.mu.Lock()
		t.src.startAt = at
		t.src.mu.Unlock()
		return startOffset(bufferSegments(segs, 0), at)
	}
	if live {
		return 0 // at live: the new output starts at the live edge as without a buffer
	}
	seg := segs[i]
	if d.Target != nil {
		ec := seg.Entry
		t.mu.Lock()
		t.from = &ec
		t.mu.Unlock()
		t.src.mu.Lock()
		t.src.seekBehind = true
		t.src.mu.Unlock()
		if off > 0 && off < seg.Duration {
			return off.Seconds()
		}
		return 0
	}
	if out == nil {
		return 0
	}
	at := seg.At.Add(off)
	t.src.mu.Lock()
	t.src.startAt = at
	t.src.mu.Unlock()
	return startOffset(t.listing(out, time.Now(), false).segs, at)
}
