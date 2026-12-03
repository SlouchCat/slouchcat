package live

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// A tune of a live session (T-9, 04 5.3 and 9, streaming 4.4 and 5): the hold on the stream of
// its channel, the decision of its path and its output. The output is the segmenter over the ring
// of the channel (direct path, T-12) or over the small output ring of the session's own ffmpeg
// (T-13); a new section of the stream, a changed output (SetOutput) or a longer segment start a
// new output generation with a discontinuity, the media sequence keeps rising. The first output
// must deliver its first segment within deadline 3, all of it within 90 s (04 5.3); a start that
// fails gives the hold back and the session stays (start_failed).

// LiveStartError codes (contract) besides the codes of the holds.
const (
	startTimeout  = "live_start_timeout"
	transcodeBusy = "transcode_busy"
)

// Tune states (LiveSessionState) and starting reasons (LiveStartingReason).
const (
	stateStarting     = "starting"
	stateLive         = "live"
	stateFailed       = "start_failed"
	stateReconnecting = "reconnecting"

	reasonConnecting       = "connecting"
	reasonWaitingPicture   = "waiting_picture"
	reasonWaitingTranscode = "waiting_transcode"
	reasonFirstSegment     = "first_segment"
)

// errRedecide ends an output whose stream started a new section the running path cannot follow.
var errRedecide = errors.New("live: decide again")

// errHandoverStorm ends an output whose ffmpeg handed over more than HandoversPer times in
// RestartWindow; the tune fails with live_source_no_picture.
var errHandoverStorm = errors.New("live: ffmpeg hands over too often")

type segKey struct {
	gen int
	seq int64
}

type tune struct {
	s       *Sessions
	ss      *liveSession
	seq     int
	channel model.LiveChannel
	at      time.Time
	hold    *Hold
	ctx     context.Context
	cancel  context.CancelFunc
	poke    chan bool // a new section (false) or a changed output (true)
	done    chan struct{}
	settled chan struct{} // closed with the first segment or the failure of the start
	// buf is the session buffer of the tune (stage 4); nil without a pool of buffers.
	buf *tsSession
	// src numbers the playlist over the ring and the buffers of the tune (session_play.go, P6).
	src bufferSource
	ctl chan struct{} // wakes the run loop for a restart at a buffer entry or a park

	mu         sync.Mutex
	token      string
	issued     time.Time
	params     ChannelParams
	haveParams bool
	dec        Decision
	haveDec    bool
	out        *output
	state      string
	reason     string
	startErr   string
	isSettled  bool
	shown      bool
	delivered  map[segKey]struct{}
	beatGaps   int64 // Gaps of the ffmpeg input at the last heartbeat (notice transcode_too_slow)
	// The transcode with a session buffer (session_timeshift.go): from is the entry the next output
	// reads the buffer from (nil: the ring), restart asks for that output, parked stops the
	// transcode until a seek or playing again, installed is closed when the next output runs.
	from      *timeshift.Entry
	outSince  time.Time // when the output in use started (sessions clock): parking counts from it
	restart   bool
	parked    bool
	installed chan struct{}
	// restartID numbers the restart requests (restartOutputAt); answered is the newest one the
	// installed output took up (review R-1: a seek waits for its own output, not for one that
	// started before it).
	restartID int64
	answered  int64
	// The marks of the partial times of the answer (Server-Timing, streaming 8.5), monotonic: the
	// request came, the hold was admitted, the stream ran, the path was decided, the first
	// segment was cut. Zero: not yet.
	tStart, tAdmit, tReady, tParams, tSegment time.Time
}

type output struct {
	seg *spool.Segmenter
	in  *hub.Reader  // the reader that feeds ffmpeg from the ring; nil on the direct path
	src *bufferInput // the input of ffmpeg from the session buffer; nil else
	// from is the buffer entry src starts at; basePTS the PTS of the first segment of the output
	// (under mu, haveBase once known): the place of the viewer in the buffer (viewerAt).
	from     timeshift.Entry
	answers  int64 // the newest restart request it took up (tune.restartID)
	basePTS  int64
	haveBase bool
	drop     []uint16 // dropped on reading a segment (direct path)
	dec      Decision
	cancel   context.CancelFunc
	done     chan struct{}
	mu       sync.Mutex
	err      error
}

func (o *output) setErr(err error) {
	o.mu.Lock()
	if o.err == nil {
		o.err = err
	}
	o.mu.Unlock()
}

func (o *output) failure() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.err
}

// stop ends the output and waits for its goroutines (an ffmpeg ends within 2 s).
func (o *output) stop() {
	o.cancel()
	<-o.done
}

// tune switches the session to channel ch: the old tune ends (no grace: switching is no leaving,
// T-17), the new one takes a hold and starts; the answer waits up to 3 s for the first segment.
// dir is the direction of the switch for the preloading; start is when the request came (the
// partial times of the answer); right is the effective right «Timeshift» of the request (stage 4:
// a right that comes during the session holds from the next tune, 10 5).
func (s *Sessions) tune(ctx context.Context, ss *liveSession, ch model.LiveChannel, dir string, start time.Time, right bool) (model.LiveSession, error) {
	ss.mu.Lock()
	if ss.ended {
		ss.mu.Unlock()
		return model.LiveSession{}, model.ErrLiveSessionGone
	}
	if ss.superseded != nil {
		close(ss.superseded) // the waiting answer of the previous tune ends with 409
	}
	sup := make(chan struct{})
	ss.superseded = sup
	ss.seq++
	seq := ss.seq
	old := ss.cur
	if old == nil || old.channel.ID != ch.ID {
		// Another channel starts with the whole restart budget: the seeks of the one before do not
		// brake it (addendum «Neustart-Budget» of 3 December 2026).
		ss.restarts = nil
	}
	if old != nil && old.channel.ID != ch.ID {
		// Another channel: the old hold goes first, so a source with a single connection is free
		// for the new one (05 5.1 row 3).
		ss.cur = nil
	} else {
		old = nil
	}
	ss.mu.Unlock()
	now := s.now()
	if old != nil {
		old.halt(EndOther)
		go s.retire(ss, old, now)
	}
	hold, err := s.streams.Acquire(ctx, ch.ID, ss.id)
	admitted := time.Now()
	s.zapped(ss, seq, ch.ID, dir)
	if err != nil {
		if errors.Is(err, ErrShuttingDown) {
			err = &model.LiveCapacityError{}
		}
		return model.LiveSession{}, err
	}
	tok, _ := signToken(s.key, ss.id, seq, now)
	tctx, cancel := context.WithCancel(context.Background())
	// at is the wall clock like the arrival times of the hub (the rewind limit, streaming 3.7).
	t := &tune{s: s, ss: ss, seq: seq, channel: ch, at: time.Now(), hold: hold, ctx: tctx, cancel: cancel,
		poke: make(chan bool, 1), done: make(chan struct{}), settled: make(chan struct{}), token: tok,
		issued: time.Unix(now.Unix(), 0), state: stateStarting, reason: reasonConnecting, delivered: map[segKey]struct{}{},
		tStart: start, tAdmit: admitted, ctl: make(chan struct{}, 1), installed: make(chan struct{})}
	if pool := s.timeshiftPool(); pool != nil {
		t.buf = newTsSession(t, pool, right)
	}
	ss.mu.Lock()
	if ss.closed || ss.seq != seq {
		closed := ss.closed
		ss.mu.Unlock()
		cancel()
		hold.Release(EndOther)
		if closed {
			return model.LiveSession{}, model.ErrLiveSessionGone
		}
		return model.LiveSession{}, model.ErrLiveSuperseded
	}
	prev := ss.cur
	ss.cur = t
	ss.lastSegment = now // the idle time counts from the tune
	ss.tsRight = right
	ss.mu.Unlock()
	if prev != nil { // the same channel again: the new hold joined the stream before the old one went
		prev.halt(EndOther)
		go s.retire(ss, prev, now)
	}
	if s.write != nil {
		if err := s.write.SetLiveSessionTune(context.WithoutCancel(ctx), liveq.SetLiveSessionTuneParams{
			ChannelID: nullInt(ch.ID), TuneSeq: int64(seq), Now: now.UnixMilli(), ID: ss.id}); err != nil {
			s.log.Warn("set live session tune", "session", ss.id, "err", err)
		}
	}
	go t.run()
	wait := time.NewTimer(s.tm.tuneWait)
	defer wait.Stop()
	select {
	case <-t.settled:
		if t.buf != nil && t.status().state != stateFailed {
			t.buf.waitDecided(min(bufferWait, time.Until(start.Add(s.tm.tuneWait))))
		}
	case <-wait.C:
	case <-sup:
		return model.LiveSession{}, model.ErrLiveSuperseded
	case <-ctx.Done():
		return model.LiveSession{}, ctx.Err()
	}
	ss.mu.Lock()
	if ss.superseded == sup {
		ss.superseded = nil
	}
	ss.mu.Unlock()
	ls := s.view(ss, t)
	ls.Timing = t.timing(time.Now())
	return ls, nil
}

// zapped reports the switch of a session to the preloading of the stream management (after the
// hold of the new channel, so that its preload can go).
func (s *Sessions) zapped(ss *liveSession, seq int, channelID int64, dir string) {
	zp, ok := s.streams.(zapper)
	if !ok {
		return
	}
	ss.mu.Lock()
	ended, list := ss.ended, ss.zapList
	ss.mu.Unlock()
	if ended {
		return
	}
	l, _ := s.channels.(zapLister)
	zp.zapped(zap{session: ss.id, seq: seq, channel: channelID, dir: dir, list: newZapList(l, ss.login, list)})
}

// timing returns the partial times of the tune up to now (Server-Timing, 05 8.5): admit (rights,
// the old tune, the admission and the hold), receive (until the stream ran: tables and a first
// keyframe; next to nothing for a channel received already or preloaded), params (until the path
// was decided), segment (until the first segment) and total; a part not reached yet is left out.
func (t *tune) timing(now time.Time) []model.LiveTiming {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []model.LiveTiming{{Name: model.LiveTimingAdmit, Duration: t.tAdmit.Sub(t.tStart)}}
	if !t.tReady.IsZero() {
		out = append(out, model.LiveTiming{Name: model.LiveTimingReceive, Duration: t.tReady.Sub(t.tAdmit)})
		if !t.tParams.IsZero() {
			out = append(out, model.LiveTiming{Name: model.LiveTimingParams, Duration: t.tParams.Sub(t.tReady)})
			if !t.tSegment.IsZero() {
				out = append(out, model.LiveTiming{Name: model.LiveTimingSegment, Duration: t.tSegment.Sub(t.tParams)})
			}
		}
	}
	return append(out, model.LiveTiming{Name: model.LiveTimingTotal, Duration: now.Sub(t.tStart)})
}

// mark sets a mark of the partial times once.
func (t *tune) mark(at *time.Time) {
	t.mu.Lock()
	if at.IsZero() {
		*at = time.Now()
	}
	t.mu.Unlock()
}

// halt cancels the tune and lets go of its hold; its goroutine ends on its own. Its session buffer
// goes at once (10 2: switching, the end of the session).
func (t *tune) halt(e End) {
	t.cancel()
	if t.buf != nil {
		t.buf.stop()
	}
	t.hold.Release(e)
}

// stop halts the tune and waits for its goroutine.
func (t *tune) stop(e End) {
	t.halt(e)
	<-t.done
}

// retire waits for a halted tune and closes its row.
func (s *Sessions) retire(ss *liveSession, t *tune, now time.Time) {
	<-t.done
	s.endTuneRow(ss, t, now)
}

func (s *Sessions) endTuneRow(ss *liveSession, t *tune, now time.Time) {
	t.mu.Lock()
	shown := t.shown
	t.mu.Unlock()
	if !shown || s.write == nil {
		return
	}
	if err := s.write.EndLiveSessionTune(context.Background(), liveq.EndLiveSessionTuneParams{Now: now.UnixMilli(),
		SessionID: ss.id, Seq: int64(t.seq)}); err != nil {
		s.log.Warn("end live session tune", "session", ss.id, "err", err)
	}
}

// run is the goroutine of a tune. A programming error ends this tune only (T-27).
func (t *tune) run() {
	defer close(t.done)
	defer func() {
		if v := recover(); v != nil {
			t.s.log.Error("live tune panicked", "session", t.ss.id, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			t.fail(CodeNoPicture)
		}
	}()
	start, cancel := context.WithTimeout(t.ctx, t.s.tm.startTotal)
	defer cancel()
	if !t.waitStream(start) {
		return
	}
	t.mark(&t.tReady)
	t.setReason(reasonFirstSegment)
	if t.buf != nil {
		t.buf.open(t.at) // beside the tune: live does not wait for the disk
	}
	first := true
	for t.ctx.Err() == nil {
		dec := t.decide()
		t.mark(&t.tParams)
		// Only the first output is bound to the 90 s of the start; a later one (SetOutput, a new
		// section) waits for its units and buffers as long as the tune lasts.
		octx := t.ctx
		if first {
			octx = start
		}
		out, code := t.startOutput(octx, dec)
		if code != "" {
			t.fail(code)
			return
		}
		t.mu.Lock()
		t.out, t.outSince, t.answered = out, t.s.now(), out.answers
		close(t.installed)
		t.installed = make(chan struct{})
		t.mu.Unlock()
		if first {
			first = false
			deadline := time.NewTimer(SegmentDeadline(t.paramsSegment(), dec.Target != nil))
			select {
			case <-out.seg.First():
				deadline.Stop()
				t.setLive()
			case <-deadline.C:
				out.stop()
				if t.ctx.Err() == nil {
					t.fail(startTimeout)
				}
				return
			case <-start.Done():
				deadline.Stop()
				out.stop()
				if t.ctx.Err() == nil {
					t.fail(startTimeout)
				}
				return
			case <-t.hold.Done():
				deadline.Stop()
				out.stop()
				t.holdEnded(t.hold.Err())
				return
			case <-out.done:
				deadline.Stop()
				if t.ctx.Err() == nil {
					t.fail(outputCode(out.failure()))
				}
				return
			}
		}
		next := false
		for !next {
			select {
			case <-t.ctx.Done():
				out.stop()
				return
			case <-t.hold.Done():
				out.stop()
				t.holdEnded(t.hold.Err())
				return
			case <-out.done:
				if t.ctx.Err() != nil {
					return
				}
				select {
				case <-t.hold.Done(): // the stream ended: its reason counts, not the output's
					t.holdEnded(t.hold.Err())
					return
				default:
				}
				if err := out.failure(); !errors.Is(err, errRedecide) && !errors.Is(err, errBufferLeft) {
					t.fail(outputCode(err))
					return
				}
				next = true
			case <-t.ctl:
				switch restart, parked := t.control(); {
				case restart:
					out.stop()
					next = true
				case parked:
					out.stop()
					if !t.waitParked() {
						return
					}
					next = true
				}
			case force := <-t.poke:
				if !force && sameDecision(t.decide(), out.dec) {
					continue
				}
				if out.src != nil {
					t.mu.Lock()
					none := t.from == nil
					t.mu.Unlock()
					if none {
						t.holdPlace(false) // a new output generation stays where the viewer is (10 6)
					}
				}
				out.stop()
				next = true
			}
		}
	}
}

// waitStream waits until the stream of the hold runs. A stream that has not had its first byte
// within deadline 1 (15 s) fails the start with live_source_unreachable, even while the stream
// management tries again on its ladder (AK-L-317 (c)); the whole start may last 90 s. It reports
// whether the stream runs.
func (t *tune) waitStream(start context.Context) bool {
	first := time.NewTimer(t.s.tm.firstByte)
	defer first.Stop()
	for {
		select {
		case <-t.hold.Ready():
			return true
		case <-t.hold.Done():
			t.holdEnded(t.hold.Err())
			return false
		case <-first.C:
			if t.hold.Status().Reason == "connecting" {
				if t.ctx.Err() == nil {
					t.fail(CodeUnreachable)
				}
				return false
			}
		case <-start.Done():
			if t.ctx.Err() == nil {
				t.fail(startTimeout)
			}
			return false
		}
	}
}

// outputCode is the start error of an output that ended on its own.
func outputCode(err error) string {
	var ce *transcode.ContainmentError
	switch {
	case errors.As(err, &ce), errors.Is(err, transcode.ErrBusy):
		return transcodeBusy
	case errors.Is(err, model.ErrLiveCapacity):
		return CodeCapacity
	}
	return CodeNoPicture
}

func sameDecision(a, b Decision) bool {
	if a.Path != b.Path || a.Playable != b.Playable || !slices.Equal(a.Drop, b.Drop) || (a.Target == nil) != (b.Target == nil) {
		return false
	}
	return a.Target == nil || *a.Target == *b.Target
}

// holdEnded handles the end of the hold by the server: the administration and the shutdown end
// the session, everything else ends the tune with a start error (the session may tune again).
func (t *tune) holdEnded(err error) {
	switch code := holdCode(err); code {
	case CodeEndedNow:
		go t.s.finish(t.ss, endedByChannel, EndOther)
	case CodeStopped:
		go t.s.finish(t.ss, endedByAdmin, EndOther)
	case CodeShutdown:
		go t.s.finish(t.ss, endedByShutdown, EndOther)
	case CodeOwnerGone:
		go t.s.finish(t.ss, endedByExpired, EndOther)
	default:
		t.fail(code)
	}
}

// liveStartCode maps the code of an ended hold to a LiveStartError code.
func liveStartCode(code string) string {
	switch code {
	case CodeNoPicture, CodeInvalidData:
		return CodeNoPicture
	case CodeRejected, CodeCapacity, CodeNotPermitted, startTimeout, transcodeBusy:
		return code
	}
	return CodeUnreachable
}

// fail ends the start or the playback of the tune with a start error: the hold and the transcode
// reservation go back (04 9), the session stays and may tune again. The reservation goes back only
// while the tune is the session's current one: an old tune never frees what the new one holds.
func (t *tune) fail(code string) {
	t.mu.Lock()
	t.state, t.startErr, t.reason = stateFailed, liveStartCode(code), ""
	if !t.isSettled {
		t.isSettled = true
		close(t.settled)
	}
	t.mu.Unlock()
	if t.buf != nil {
		t.buf.stop()
	}
	t.hold.Release(EndOther)
	t.s.releaseTranscode(t)
	t.s.log.Info("live tune failed", "session", t.ss.id, "tune", t.seq, "channel_id", t.channel.ID, "code", code)
}

func (t *tune) setReason(r string) {
	t.mu.Lock()
	if t.state == stateStarting {
		t.reason = r
	}
	t.mu.Unlock()
}

func (t *tune) setLive() {
	t.mu.Lock()
	t.state, t.reason = stateLive, ""
	if t.tSegment.IsZero() {
		t.tSegment = time.Now()
	}
	if !t.isSettled {
		t.isSettled = true
		close(t.settled)
	}
	t.mu.Unlock()
}

// redecide starts a new output generation (SetOutput).
func (t *tune) redecide() {
	select {
	case t.poke <- true:
	default:
		// A poke waits already; make sure it forces a new output.
		select {
		case <-t.poke:
		default:
		}
		select {
		case t.poke <- true:
		default:
		}
	}
}

// section asks the tune to decide again after a new section of the stream.
func (t *tune) section() {
	select {
	case t.poke <- false:
	default:
	}
}

// path is the path of the tune ("" before its decision).
func (t *tune) path() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.haveDec {
		return ""
	}
	return t.dec.Path
}

func (t *tune) paramsSegment() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.params.Segment
}

// channelParams reads the parameters of the stream from the tables and the index of its hub.
func channelParams(h *hub.Hub) (ChannelParams, bool) {
	st := h.Stats()
	if !st.HaveProgram {
		return ChannelParams{}, false
	}
	p := ChannelParams{Video: transcode.LiveVideo{Codec: st.Video.Codec, Width: st.Video.Width, Height: st.Video.Height,
		Interlaced: st.Video.Interlaced}, Bitrate: st.Bitrate, Segment: max(st.MaxGOP, st.GOP)}
	for _, es := range st.Program.Streams {
		switch es.Kind {
		case mpegts.KindVideo:
			if p.VideoPID == 0 {
				p.VideoPID = es.PID
				if p.Video.Codec == "" {
					p.Video.Codec = es.Codec
				}
			}
		case mpegts.KindAudio:
			p.Audio = append(p.Audio, ChannelAudio{PID: es.PID, Codec: es.Codec, Language: es.Language})
		case mpegts.KindSubtitle, mpegts.KindTeletext:
			p.Subtitles = append(p.Subtitles, ChannelSubtitle{PID: es.PID, Codec: es.Codec, Language: es.Language})
		}
	}
	return p, true
}

// decide reads the parameters of the stream and decides the path of the tune (T-14).
func (t *tune) decide() Decision {
	p, d := t.plan()
	t.mu.Lock()
	t.params, t.haveParams, t.dec, t.haveDec = p, true, d, true
	t.mu.Unlock()
	return d
}

// plan reads the parameters of the stream and returns the decision of the tune without keeping it.
func (t *tune) plan() (ChannelParams, Decision) {
	var p ChannelParams
	ok := false
	for i := 0; i < 40 && !ok && t.ctx.Err() == nil; i++ { // the figures of the hub follow within 0.5 s
		if p, ok = channelParams(t.hold.Hub()); !ok {
			time.Sleep(50 * time.Millisecond)
		}
	}
	ss := t.ss
	ss.mu.Lock()
	out := ss.output
	ss.mu.Unlock()
	req := DecideRequest{Channel: p, Caps: ss.caps, InterlacedOK: ss.interlaced, Player: ss.player,
		Limits: ss.login.Profile.Effective, Quality: out.Quality, AudioTrack: out.AudioTrack, SubtitleTrack: out.SubtitleTrack,
		SessionBuffer: t.buf != nil && t.buf.usable(), Transcode: Host{Available: t.s.tc != nil && t.s.budget != nil && t.s.tc.Available(), Caps: t.s.host}}
	var d Decision
	if p.VideoPID == 0 {
		// A channel without picture plays its sound as it comes (no video to decide on).
		d = Decision{Path: PathOriginal, Playable: true, Audio: -1, Subtitle: -1}
		if len(p.Audio) > 0 {
			d.Audio = 0
			if a := out.AudioTrack; a != nil && *a >= 0 && *a < len(p.Audio) {
				d.Audio = *a
			}
		}
		d.Drop = dropList(p, d, effectiveCaps(req))
	} else {
		d = Decide(req)
	}
	return p, d
}

// validOutput checks the tracks of a SetOutput against the stream (422 on field audioTrack or
// subtitleTrack).
func (t *tune) validOutput(o model.LiveOutput) error {
	t.mu.Lock()
	p, ok := t.params, t.haveParams
	t.mu.Unlock()
	if !ok {
		return nil
	}
	v := &model.ValidationError{}
	if a := o.AudioTrack; a != nil && (*a < 0 || *a >= len(p.Audio)) {
		v = v.Add("audioTrack", "invalid_value")
	}
	if st := o.SubtitleTrack; st != nil && *st != -1 && (*st < 0 || *st >= len(p.Subtitles)) {
		v = v.Add("subtitleTrack", "invalid_value")
	}
	if len(v.Fields) > 0 {
		return v
	}
	return nil
}

// startOutput starts the output of a decision. It returns a start error code instead when the
// path cannot run (no containment, no units, no buffer).
func (t *tune) startOutput(ctx context.Context, d Decision) (*output, string) {
	s := t.s
	seq, gen, dsn, disc := int64(0), 0, int64(0), false
	t.mu.Lock()
	if prev := t.out; prev != nil {
		seq, gen, dsn = prev.seg.Next()
		disc = true
	}
	target := t.params.Segment
	from := t.from                 // a transcode reads the session buffer from here (restartOutputAt)
	t.from, t.restart = nil, false // this output answers a restart that waits
	answers := t.restartID
	t.mu.Unlock()
	if !d.Playable {
		return nil, transcodeBusy
	}
	octx, cancel := context.WithCancel(t.ctx)
	out := &output{dec: d, cancel: cancel, done: make(chan struct{}), answers: answers}
	opts := spool.Options{Target: target, FirstSeq: seq, Gen: gen, DiscSeq: dsn, StartDisc: disc, OnSection: t.section}
	if d.Target == nil {
		s.releaseTranscode(t)
		r, err := t.hold.Hub().NewReader(hub.ReaderOptions{})
		if err != nil {
			cancel()
			return nil, CodeUnreachable
		}
		out.drop, out.seg = d.Drop, spool.New(t.hold.Hub(), opts)
		go func() {
			defer close(out.done)
			defer r.Close()
			t.guard(out, func() error { return out.seg.Run(octx, r) })
		}()
		return out, ""
	}
	t.setReason(reasonWaitingTranscode)
	if code := s.reserveTranscode(ctx, t, d.Cost); code != "" {
		cancel()
		return nil, code
	}
	outHub, err := hub.New(hub.Config{Bytes: TranscodeOutputBytes, Length: hub.MaxLength})
	if err != nil {
		cancel()
		return nil, CodeCapacity
	}
	var input pumpInput
	if b := t.bufferAt(from); b != nil {
		if c, err := b.Open(*from); err == nil {
			out.src, out.from = newBufferInput(t, out, b, c, *from, d.Drop), *from
			input = out.src
		}
	}
	if input == nil {
		in, err := t.hold.Hub().NewReader(hub.ReaderOptions{MaxGaps: 3})
		if err != nil {
			cancel()
			outHub.Close(nil)
			return nil, CodeUnreachable
		}
		out.in, input = in, transcode.NewHubInput(in, d.Drop...)
	}
	closeInput := func() {
		if out.in != nil {
			out.in.Close()
		}
		if out.src != nil {
			out.src.close()
		}
	}
	or, err := outHub.NewReader(hub.ReaderOptions{})
	if err != nil {
		cancel()
		closeInput()
		outHub.Close(nil)
		return nil, CodeCapacity
	}
	opts.Target = spool.MinDuration // the 2-second grid of the encode
	opts.OnSection = nil            // the input hands a new section over itself
	out.seg = spool.New(outHub, opts)
	if out.src != nil {
		go out.noteBase()
	}
	t.setReason(reasonFirstSegment)
	var wg sync.WaitGroup
	wg.Go(func() {
		// The pump's error is the output's; the segmenter only counts when it panics.
		t.guard(out, func() error { _ = out.seg.Run(octx, or); return nil })
	})
	wg.Go(func() {
		t.guard(out, func() error { return t.pump(octx, input, *d.Target, outHub) })
		outHub.Close(nil) // the segmenter ends with the output ring
	})
	go func() {
		wg.Wait()
		or.Close()
		closeInput()
		close(out.done)
	}()
	return out, ""
}

// guard runs one goroutine of an output (the segmenter, the pump). A panic, a broken packet in
// the segmenter's own analysis or a programming error, ends this output with an InvalidDataError
// and its stack in the log; the server and the other sessions run on (architecture 10.8, SM-25).
func (t *tune) guard(out *output, fn func() error) {
	defer func() {
		if v := recover(); v != nil {
			stack := debug.Stack()
			t.s.log.Error("live output panicked", "session", t.ss.id, "tune", t.seq, "panic", fmt.Sprint(v), "stack", string(stack))
			out.setErr(&hub.InvalidDataError{Stack: stack})
			out.cancel() // the other goroutine of the output ends with it
		}
	}()
	out.setErr(fn())
}

// pump runs the session's ffmpeg on the input and writes its TS into the output ring. A handover
// at a source keyframe (clock wrap, renewal before 24 hours) starts the next run at once with the
// same input and a discontinuity in the output; a new section decides again and runs on when the
// path stays a transcode. Handovers are outside the restart budget of the session (addendum
// «Neustart-Budget» of 3 December 2026), but more than HandoversPer in RestartWindow end the tune.
// A run that copies the video and fails before its first output tries once more with the full
// analysis (tryFullProbe).
func (t *tune) pump(ctx context.Context, in pumpInput, target transcode.LiveTarget, out *hub.Hub) error {
	var al mpegts.Aligner
	var recent []time.Time // the handovers of this output in the last RestartWindow
	buf := make([]byte, 64<<10)
	var pkts []byte
	for run := 0; ; run++ {
		p, err := t.s.tc.Start(t.ss.id, target, in)
		if err != nil {
			return err
		}
		stopped := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				p.Stop()
			case <-stopped:
			}
		}()
		var werr error
		wrote := false
		bi, fromBuffer := in.(*bufferInput)
		if fromBuffer {
			bi.rebase() // a new run starts its clock anew
		}
		for {
			n, err := p.Read(buf)
			if n > 0 {
				wrote = true
				if pkts = al.Align(pkts[:0], buf[:n]); len(pkts) > 0 {
					at := t.s.now()
					if fromBuffer {
						at = bi.stamp(pkts) // the time of the buffer (10 3.2, 11)
					}
					werr = out.Write(pkts, at)
				}
			}
			if werr != nil {
				p.Stop() // the output ring is gone: a live ffmpeg never ends by itself
				break
			}
			if err != nil {
				break
			}
		}
		runErr := p.Wait()
		close(stopped)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if werr != nil {
			return werr
		}
		if fromBuffer {
			if err := bi.left(); err != nil {
				return err // the next output reads the ring or the start of the window
			}
		}
		reason := p.Reason()
		if tryFullProbe(target, reason, wrote, runErr) {
			target.FullProbe = true
			in.Again()
			t.s.log.Info("live ffmpeg tries again with the full analysis", "session", t.ss.id, "tune", t.seq, "err", runErr)
			continue
		}
		switch {
		case errors.Is(reason, transcode.ErrNewSection):
			d := t.decide()
			if d.Target == nil || !d.Playable {
				return errRedecide
			}
			if code := t.s.reserveTranscode(ctx, t, d.Cost); code != "" {
				return transcode.ErrBusy
			}
			in.SetDrop(d.Drop...)
			target = *d.Target
		case errors.Is(reason, transcode.ErrSourceWrap), errors.Is(reason, transcode.ErrRunRenewal):
		default:
			if reason == nil {
				reason = errors.New("live ffmpeg ended")
			}
			return reason
		}
		now := t.s.now()
		recent = slices.DeleteFunc(recent, func(at time.Time) bool { return now.Sub(at) >= RestartWindow })
		if len(recent) >= HandoversPer {
			t.s.log.Warn("live ffmpeg hands over too often", "session", t.ss.id, "tune", t.seq, "reason", reason,
				"handovers", len(recent)+1)
			return errHandoverStorm
		}
		recent = append(recent, now)
		n := t.ss.handover()
		t.s.log.Info("live ffmpeg handed over", "session", t.ss.id, "tune", t.seq, "reason", reason, "handovers", n)
		al.Reset()
		out.Discontinuity()
	}
}

// tryFullProbe reports whether a run that copies the video and analyzed little, and that failed
// before its first output, gets one more try with the full analysis: a sound track that starts
// late is not in the first 32 KiB (05 5.1 row 7).
func tryFullProbe(t transcode.LiveTarget, reason error, wrote bool, runErr error) bool {
	var ce *transcode.ContainmentError
	return runErr != nil && reason == nil && !wrote && t.VideoCopy && !t.FullProbe && !errors.As(runErr, &ce)
}

// reserveTranscode gives the session of tune t cost units (the reservation belongs to the session
// and is only rebooked on a tune, T-13) and the buffers of one transcode in the byte budget. It
// returns a start error code when either is not to be had. Only the session's current tune books:
// a tune that was replaced meanwhile gives back what it took and leaves the session's own.
func (s *Sessions) reserveTranscode(ctx context.Context, t *tune, cost float64) string {
	ss := t.ss
	ss.mu.Lock()
	if ss.closed || ss.cur != t {
		ss.mu.Unlock()
		return CodeCapacity
	}
	res, buf := ss.res, ss.resBuf
	ss.mu.Unlock()
	if s.budget == nil {
		return transcodeBusy
	}
	newRes, newBuf := false, false
	if res == nil {
		r, err := s.budget.ReserveLive(ctx, ss.id, cost)
		if err != nil {
			return transcodeBusy
		}
		res, newRes = r, true
	} else if err := res.Rebook(ctx, cost); err != nil {
		return transcodeBusy
	}
	if buf == nil {
		b, err := s.streams.ReserveBuffer(ctx)
		if err != nil {
			if newRes {
				res.Release()
			}
			return CodeCapacity
		}
		buf, newBuf = b, true
	}
	ss.mu.Lock()
	if ss.closed || ss.cur != t {
		ss.mu.Unlock()
		if newRes {
			res.Release()
		}
		if newBuf {
			buf()
		}
		return CodeCapacity
	}
	ss.res, ss.resBuf = res, buf
	ss.mu.Unlock()
	return ""
}

// releaseTranscode gives the units and buffers of the session of tune t back (a direct path, a
// failed start), while t is the session's current tune.
func (s *Sessions) releaseTranscode(t *tune) {
	ss := t.ss
	ss.mu.Lock()
	if ss.cur != t {
		ss.mu.Unlock()
		return
	}
	res, buf := ss.res, ss.resBuf
	ss.res, ss.resBuf = nil, nil
	ss.mu.Unlock()
	if res != nil {
		res.Release()
	}
	if buf != nil {
		buf()
	}
}

// view is the LiveSession answer of a session and its tune.
func (s *Sessions) view(ss *liveSession, t *tune) model.LiveSession {
	ls := model.LiveSession{ID: ss.id, HeartbeatSeconds: int(HeartbeatInterval / time.Second), State: stateStarting,
		Audio: []model.LiveTrack{}, Subtitles: []model.LiveTrack{}, Qualities: []string{model.QualityAuto}}
	if t == nil {
		return ls
	}
	ch := t.channel
	ls.Channel = &ch
	ls.Tune = t.seq
	if t.buf != nil {
		ls.Timeshift, ls.Actions = t.buf.view(int(s.maxShift() / time.Minute))
	}
	st := t.status()
	ls.State, ls.StartingReason, ls.StartError = st.state, st.reason, st.startErr
	t.mu.Lock()
	defer t.mu.Unlock()
	ls.Token = t.token
	if !t.haveDec {
		ls.Decision = model.LiveDecision{Path: PathOriginal}
		return ls
	}
	d := t.dec
	ls.Decision = model.LiveDecision{Path: d.Path, Reason: d.Reason, Hardware: d.Hardware, CappedTo: d.CappedTo, AudioOmitted: d.AudioOmitted}
	if !d.Playable {
		ls.Decision.Reason = d.Refusal
	}
	for i, a := range t.params.Audio {
		ls.Audio = append(ls.Audio, model.LiveTrack{Index: i, Language: a.Language, Codec: a.Codec, Channels: a.Channels})
	}
	if ss.player == PlayerMedia3 && ss.caps != nil && slices.Contains(ss.caps.Subtitles, mpegts.CodecDVBSubtitle) {
		for i, sub := range t.params.Subtitles {
			if sub.Codec == mpegts.CodecDVBSubtitle {
				ls.Subtitles = append(ls.Subtitles, model.LiveTrack{Index: i, Language: sub.Language, Codec: sub.Codec})
			}
		}
	}
	if s.tc != nil && s.budget != nil && s.tc.Available() {
		for _, r := range transcode.Rungs(t.params.Video.Height) {
			if slices.Contains([]string{model.Quality1080, model.Quality720, model.Quality480, model.Quality360}, r.Quality) {
				ls.Qualities = append(ls.Qualities, r.Quality)
			}
		}
	}
	return ls
}

type tuneStatus struct{ state, reason, startErr string }

// status is the state of the tune for the session and its heartbeat.
func (t *tune) status() tuneStatus {
	t.mu.Lock()
	state, reason, startErr := t.state, t.reason, t.startErr
	t.mu.Unlock()
	switch state {
	case stateFailed:
		return tuneStatus{state: state, startErr: startErr}
	case stateLive:
		if t.hold.Status().State == stateReconnecting {
			return tuneStatus{state: stateReconnecting}
		}
		return tuneStatus{state: stateLive}
	}
	if reason == reasonConnecting || reason == reasonWaitingPicture {
		switch hs := t.hold.Status(); hs.Reason {
		case "waiting_keyframe":
			reason = reasonWaitingPicture
		case "connecting":
			reason = reasonConnecting
		default:
			if hs.State == "live" {
				reason = reasonFirstSegment
			}
		}
	}
	return tuneStatus{state: stateStarting, reason: reason}
}

// holdCode is the code of the *StreamError with which a hold ended, "" for another error.
func holdCode(err error) string {
	var se *StreamError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}
