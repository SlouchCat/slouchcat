package live

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The tests of the stream management of the recordings (stage 5, P6). Helpers carry the prefix rcs.

// rcsID returns a recording id of 26 characters.
func rcsID(n int) string { return "01JRCSTEST000000000000000" + string(rune('A'+n)) }

// rcsEnv is a reception environment (rcpNew) whose recordings wait only milliseconds on their
// extended ladder.
func rcsEnv(t *testing.T, n, maxIngests int) *rcpEnv {
	t.Helper()
	e := rcpNew(t, n, maxIngests)
	e.s.rk = recKnobs{first: 5 * time.Millisecond, every: 5 * time.Millisecond, late: 5 * time.Millisecond, hour: time.Hour}
	return e
}

// rcsHold sets the hold «Aufnahme» of recording n on the channel.
func rcsHold(t *testing.T, e *rcpEnv, n int, channelID int64) *recordingStream {
	t.Helper()
	st, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(n), channelID)
	if err != nil {
		t.Fatalf("hold of recording %d on channel %d: %v", n, channelID, err)
	}
	return st.(*recordingStream)
}

// rcsEvent waits for the next event of a recording.
func rcsEvent(t *testing.T, r *recordingStream) dvr.Event {
	t.Helper()
	select {
	case ev := <-r.Events():
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event of the recording within 5 s")
	}
	return dvr.Event{}
}

// rcsAlive reports whether every channel has a stream that does not end.
func rcsAlive(e *rcpEnv, ids ...int64) bool {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	for _, id := range ids {
		if st := e.s.streams[id]; st == nil || st.ending {
			return false
		}
	}
	return true
}

// TestRecordingStreamConsumer: the hold «Aufnahme» is a consumer (11 3.3a, closes Z-4 of stage 3):
// it ranks with the viewers, shows as reason «recording» and as a number only (RD-06), keeps the
// stream when the last viewer leaves (AK-L-004 (c)), and when it goes the stream rests at once,
// without grace (AK-L-315 «Ende einer Aufnahme», T-17).
func TestRecordingStreamConsumer(t *testing.T) {
	e := rcsEnv(t, 2, 8)
	v := e.s.mustAcquire(t, 1, "s1")
	r := rcsHold(t, e, 1, 1)
	e.settle()
	e.s.mu.Lock()
	st := e.s.streams[1]
	step, consumers, reasons := st.stepLocked(), st.consumersLocked(), st.reasonsLocked()
	e.s.mu.Unlock()
	if step != stepConsumer || consumers != 2 || !slices.Equal(reasons, []string{ReasonViewer, ReasonRecording}) {
		t.Fatalf("step %d, consumers %d, reasons %v", step, consumers, reasons)
	}
	ins, err := e.s.Ingests(t.Context(), model.LiveIngestQuery{})
	if err != nil || len(ins) != 1 || ins[0].Viewers != 1 || ins[0].Recordings != 1 || len(ins[0].ViewersDetail) != 0 {
		t.Fatalf("ingests %+v %v", ins, err)
	}
	if n := e.s.ChannelRecordings(1); n != 1 {
		t.Fatalf("channel recordings %d", n)
	}
	if n := e.s.SourceRecordings(1); n != 1 {
		t.Fatalf("source recordings %d", n)
	}

	v.Release(EndByViewer)
	e.tick(time.Minute) // longer than the grace
	if !rcsAlive(e, 1) {
		t.Fatal("the stream ended with the last viewer although a recording holds it")
	}
	e.s.mu.Lock()
	grace := e.s.streams[1].state == StateGrace
	e.s.mu.Unlock()
	if grace {
		t.Fatal("grace while a recording holds the stream")
	}
	r.Release()
	r.Release() // idempotent
	e.gone(1)
	if n := e.s.Recordings(); n != 0 {
		t.Fatalf("recordings after the release: %d", n)
	}
	if _, err := r.Reader(t.Context()); !errors.Is(err, dvr.ErrClosed) {
		t.Fatalf("reader after the release: %v", err)
	}
}

// mustAcquire takes a viewer hold.
func (s *Service) mustAcquire(t *testing.T, id int64, owner string) *Hold {
	t.Helper()
	h, err := s.Acquire(t.Context(), id, owner)
	if err != nil {
		t.Fatalf("acquire %d: %v", id, err)
	}
	return h
}

// TestRecordingStreamFreesDurable is the recording part of AK-L-359 (b) and AK-L-066: at the cap a
// recording that starts frees what a viewer frees, here a durable channel without a consumer, the
// last started, which is deferred and comes back by itself; it starts at once.
func TestRecordingStreamFreesDurable(t *testing.T) {
	e := rcsEnv(t, 5, 4)
	for id := int64(1); id <= 4; id++ {
		e.store.strategy(id, StrategyPermanent, 0)
	}
	e.ticks(3)
	e.settle()
	if got := len(e.running()); got != 4 {
		t.Fatalf("durable channels running: %d", got)
	}
	r := rcsHold(t, e, 1, 5)
	e.settle()
	if !rcsAlive(e, 5) || !rcsAlive(e, 1, 2) {
		t.Fatalf("running %v", e.running())
	}
	yielded := 0
	for _, id := range []int64{3, 4} {
		if d := e.deferral(id); d != nil && d.Cause == DeferYielded {
			yielded++
		}
	}
	if yielded != 1 {
		t.Fatalf("deferred channels %v, want one of 3 and 4 «yielded»", e.s.Deferrals())
	}
	if e.alerts.outages != nil {
		t.Fatalf("outage reports %v", e.alerts.outages)
	}
	r.Release()
}

// TestRecordingStreamNeverFreesConsumers is the recording part of AK-L-360 and AK-L-136: when every
// place is taken by consumers (durable channels with a viewer, a recording, a viewer), a further
// recording fails «Server ausgelastet» and a further viewer gets «ausgelastet»; nothing that runs
// ends, and a stream a recording holds is never freed for a viewer.
func TestRecordingStreamNeverFreesConsumers(t *testing.T) {
	e := rcsEnv(t, 6, 4)
	e.store.strategy(1, StrategyPermanent, 0)
	e.store.strategy(2, StrategyPermanent, 0)
	e.ticks(2)
	e.settle()
	e.s.mustAcquire(t, 1, "s1")
	e.s.mustAcquire(t, 2, "s2")
	rcsHold(t, e, 1, 3)
	e.s.mustAcquire(t, 4, "s4")
	e.settle()

	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(2), 5); !errors.Is(err, dvr.ErrServerBusy) {
		t.Fatalf("further recording: %v, want server busy", err)
	}
	if dvr.FailReasonOf(errors.New("x")) != dvr.FailSourceUnreachable {
		t.Fatal("fail reason of another error")
	}
	_, err := e.s.Acquire(t.Context(), 6, "s6")
	var ce *model.LiveCapacityError
	if !errors.As(err, &ce) {
		t.Fatalf("further viewer: %v, want capacity", err)
	}
	e.ticks(2)
	if !rcsAlive(e, 1, 2, 3, 4) {
		t.Fatalf("something running ended: %v", e.running())
	}
	if n := e.s.Recordings(); n != 1 {
		t.Fatalf("recordings %d after the refused one", n)
	}
}

// TestRecordingStreamHighestNumber (E-28-49 (B), dvr_max_concurrent): with the highest number 1 the
// next recording fails «Server ausgelastet», the running one never ends; after it the next starts.
func TestRecordingStreamHighestNumber(t *testing.T) {
	e := rcsEnv(t, 2, 8)
	e.res.setConfig(func(c *model.LiveConfig) { c.Recordings = &model.LiveRecordingConfig{MaxConcurrent: 1} })
	a := rcsHold(t, e, 1, 1)
	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(2), 2); !errors.Is(err, dvr.ErrServerBusy) ||
		dvr.FailReasonOf(err) != dvr.FailServerBusy {
		t.Fatalf("second recording: %v", err)
	}
	if again := rcsHold(t, e, 1, 1); again != a {
		t.Fatal("a second hold of the same recording is another")
	}
	select {
	case <-a.Done():
		t.Fatal("the running recording ended")
	default:
	}
	a.Release()
	b := rcsHold(t, e, 2, 2)
	b.Release()
}

// TestRecordingStreamChannelDisabled is the stream part of AK-L-147 and AK-L-313: a disabled
// channel ends nothing that runs, takes nothing new (no recording, no viewer), a recording on it
// holds the channel anew after LA-12 «Beenden» (gap stopped_by_admin), and «sofort beenden» ends
// it within 1 s with the reason channel_disabled, also the viewers.
func TestRecordingStreamChannelDisabled(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	v := e.s.mustAcquire(t, 1, "s1")
	r := rcsHold(t, e, 1, 1)
	e.settle()
	e.res.setVisible(1, false)
	e.s.ChannelChanged(1, false)
	if !rcsAlive(e, 1) {
		t.Fatal("disabling ended the stream")
	}
	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(2), 1); !errors.Is(err, dvr.ErrChannelUnavailable) {
		t.Fatalf("new recording on a disabled channel: %v", err)
	}
	if _, err := e.s.Acquire(t.Context(), 1, "s2"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("new viewer on a disabled channel: %v", err)
	}

	// LA-12 «Beenden»: the recording reports the gap and holds the disabled channel anew at once.
	if err := e.s.StopIngest(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventOutage || ev.Reason != dvr.GapStoppedByAdmin {
		t.Fatalf("event %+v, want outage stopped_by_admin", ev)
	}
	rcpEventually(t, "the recording holds its channel anew", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		st := e.s.streams[1]
		return st != nil && !st.ending && st.recordingsLocked() == 1 && st.isReady()
	})
	select {
	case <-v.Done(): // the viewer ended with the stop of the administrator
	default:
		t.Fatal("the viewer survived the stop")
	}

	v2, err := e.s.acquireWith(t.Context(), 1, holdViewer, "s3", levelViewer, true)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.s.ChannelRecordings(1); n != 1 {
		t.Fatalf("recordings of the channel %d", n)
	}
	one := 1
	start := time.Now()
	if n, err := e.s.EndChannelNow(t.Context(), 1, &one); err != nil || n != 1 {
		t.Fatalf("end now: %d %v", n, err)
	}
	select {
	case <-r.Done():
	case <-time.After(time.Second):
		t.Fatal("the recording did not end within 1 s")
	}
	if time.Since(start) > time.Second || r.End() != dvr.GapChannelDisabled {
		t.Fatalf("end %q after %v", r.End(), time.Since(start))
	}
	<-v2.Done()
	if _, err := r.Reader(t.Context()); !errors.Is(err, dvr.ErrClosed) {
		t.Fatalf("reader after the end: %v", err)
	}
	if n := e.s.ChannelRecordings(1); n != 0 {
		t.Fatalf("recordings after the end: %d", n)
	}
	e.gone(1)
}

// TestRecordingStreamWaitsAndReturns (11 3.3, 13.3): a recording whose stream fails keeps its hold,
// reports one outage, waits on the extended ladder and holds the channel anew until the source
// delivers; then the next break is reported again. Without a usable entry it never starts.
func TestRecordingStreamWaitsAndReturns(t *testing.T) {
	e := rcsEnv(t, 2, 8)
	r := rcsHold(t, e, 1, 1)
	e.settle()
	e.setMode(1, "reject")
	if err := e.s.ReconnectIngest(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventOutage || ev.Reason != dvr.GapSourceUnreachable {
		t.Fatalf("event %+v, want outage source_unreachable", ev)
	}
	rcpEventually(t, "several streams after each other", func() bool { return e.connects.Load() >= 6 })
	select {
	case ev := <-r.Events():
		t.Fatalf("a second outage event while it waits: %+v", ev)
	case <-r.Done():
		t.Fatal("the hold ended")
	default:
	}
	e.setMode(1, "")
	rcpEventually(t, "the stream runs again", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		st := e.s.streams[1]
		return st != nil && st.isReady() && st.recordingsLocked() == 1 && !r.down
	})
	if err := e.s.StopIngest(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventOutage || ev.Reason != dvr.GapStoppedByAdmin {
		t.Fatalf("event %+v after the return", ev)
	}
	r.Release()

	e.res.setEntries(2, []Entry{{StreamID: 2, SourceID: 2, Skip: "access_missing"}})
	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(2), 2); !errors.Is(err, dvr.ErrChannelUnavailable) {
		t.Fatalf("hold without a usable entry: %v", err)
	}
	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(3), 99); !errors.Is(err, dvr.ErrChannelUnavailable) {
		t.Fatalf("hold on an unknown channel: %v", err)
	}
}

// TestRecordingStreamReservation (E-28-40 (a), interpretation Z-5): from the reservation on the place
// of the recording is not taken by a viewer of another channel; the recording takes it; released,
// the place is free again.
func TestRecordingStreamReservation(t *testing.T) {
	e := rcsEnv(t, 3, 1)
	release := e.s.RecordingStreams().Reserve(rcsID(1), 1)
	_, err := e.s.Acquire(t.Context(), 2, "s2")
	var ce *model.LiveCapacityError
	if !errors.As(err, &ce) {
		t.Fatalf("viewer beside the reservation: %v, want capacity", err)
	}
	r := rcsHold(t, e, 1, 1)
	release() // after the hold: nothing left to release
	e.s.mu.Lock()
	left := len(e.s.reserved)
	e.s.mu.Unlock()
	if left != 0 {
		t.Fatalf("reservations after the hold: %d", left)
	}
	r.Release()
	e.gone(1)

	release = e.s.RecordingStreams().Reserve(rcsID(2), 3)
	release()
	release()
	h := e.s.mustAcquire(t, 2, "s2")
	h.Release(EndOther)
}

// TestRecordingStreamSingleStream (11 3.3a, interpretation Z-6): in single-stream operation of a
// source the reservation of a recording refuses a new stream of another channel of the source
// («Quelle lehnt eine weitere Verbindung ab»), a running viewer is never displaced, the recording
// gets the connection; a recording that waits for it is not overtaken by a viewer.
func TestRecordingStreamSingleStream(t *testing.T) {
	e := rcsEnv(t, 3, 8)
	for id := int64(1); id <= 3; id++ {
		e.res.chans[id].entries[0].SourceID = 1
	}
	e.s.mu.Lock()
	e.s.sourceLocked(1).singleUntil = e.now().Add(time.Hour)
	e.s.mu.Unlock()

	release := e.s.RecordingStreams().Reserve(rcsID(1), 1)
	v, err := e.s.Acquire(t.Context(), 2, "s2")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-v.Done():
		if code := codeOfErr(v.Err()); code != CodeRejected {
			t.Fatalf("viewer beside the reservation: %s", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the viewer of another channel of the source got the connection")
	}
	release()

	// A running viewer keeps the one connection; the reservation displaces nobody.
	v = e.s.mustAcquire(t, 2, "s2")
	e.settle()
	release = e.s.RecordingStreams().Reserve(rcsID(1), 1)
	e.ticks(2)
	if !rcsAlive(e, 2) {
		t.Fatal("the reservation displaced a running viewer")
	}
	release()
	v.Release(EndOther)
	e.gone(2)

	r := rcsHold(t, e, 1, 1)
	e.settle()
	if !rcsAlive(e, 1) {
		t.Fatal("the recording did not get the connection")
	}
	r.Release()
}

// TestRecordingStreamBudget (11 5.3, 04 8.1, 13 8.2): each running writer keeps its least part of
// 16 MiB in the byte budget, which neither a transcode nor a session buffer takes; Join never
// refuses, and when not even the least parts fit the hint «Byte-Budget knapp» is on.
func TestRecordingStreamBudget(t *testing.T) {
	s, res := offline(t, 1, nil)
	res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 64 })
	if _, err := s.config(t.Context()); err != nil {
		t.Fatal(err)
	}
	b := s.RecordingBudget()
	var leaves []func()
	for range 3 {
		leaves = append(leaves, b.Join())
	}
	if _, err := s.ReserveBuffer(t.Context()); !errors.Is(err, model.ErrLiveCapacity) {
		t.Fatalf("transcode buffer in the least parts: %v", err)
	}
	if s.TakeBacklog(16<<20+1) || b.TakeBacklog(16<<20+1) {
		t.Fatal("backlog in the least parts")
	}
	if !b.TakeBacklog(1 << 20) {
		t.Fatal("backlog in the rest refused")
	}
	b.GiveBacklog(1 << 20)
	if s.RecordingBudgetLow() {
		t.Fatal("budget low with three least parts in 64 MiB")
	}
	leaves = append(leaves, b.Join(), b.Join())
	if !s.RecordingBudgetLow() {
		t.Fatal("no hint with five least parts in 64 MiB")
	}
	for _, l := range leaves {
		l()
		l()
	}
	if s.RecordingBudgetLow() || s.recMin != 0 {
		t.Fatalf("least parts after leaving: %d", s.recMin)
	}
	rel, err := s.ReserveBuffer(t.Context())
	if err != nil {
		t.Fatalf("transcode buffer without recordings: %v", err)
	}
	rel()
}

// TestRecordingStreamOutOfStreamTracks (U-16, AK-L-370 detection): the subtitle lists an HLS source
// delivers outside the TS are in the parameters of the recording; a new attempt forgets them.
func TestRecordingStreamOutOfStreamTracks(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	inner := e.s.newRec
	var subtitles atomic.Bool
	subtitles.Store(true)
	e.s.newRec = func(c *ingest.Client, tg ingest.Target, o ingest.Options) (ingest.Receiver, error) {
		if subtitles.Load() {
			o.Events.Subtitles([]string{"de", ""})
		}
		return inner(c, tg, o)
	}
	r := rcsHold(t, e, 1, 1)
	e.settle()
	want := []dvr.Track{{Kind: "subtitles", Language: "de"}, {Kind: "subtitles"}}
	if p := r.Params(); !slices.Equal(p.OutOfStream, want) || p.StreamID != 1 {
		t.Fatalf("params %+v", p)
	}
	if got := e.s.OutOfStreamTracks(1); !slices.Equal(got, []model.LiveOutOfStreamTrack{{Kind: "subtitles", Language: "de"},
		{Kind: "subtitles"}}) {
		t.Fatalf("tracks of the channel %+v", got)
	}
	subtitles.Store(false)
	if err := e.s.ReconnectIngest(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	rcpEventually(t, "the tracks of the new attempt", func() bool { return len(r.Params().OutOfStream) == 0 })
	if got := e.s.OutOfStreamTracks(1); got != nil {
		t.Fatalf("tracks after the new attempt %+v", got)
	}
	r.Release()
}

// TestRecordingStreamShutdown (AK-L-274, 11 12): the shutdown has the writers close their parts
// before the streams end; the recording ends with an empty reason (it stays «recording» for the
// start), and no new hold is taken.
func TestRecordingStreamShutdown(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	r := rcsHold(t, e, 1, 1)
	e.settle()
	var order []string
	rec := rcsRecorder(func(context.Context) {
		e.s.mu.Lock()
		alive := e.s.streams[1] != nil && !e.s.streams[1].ending
		e.s.mu.Unlock()
		if alive {
			order = append(order, "parts closed while the stream ran")
		}
	})
	e.s.SetRecorder(rec)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := e.s.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if len(order) != 1 {
		t.Fatalf("order %v", order)
	}
	select {
	case <-r.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the recording did not end at the shutdown")
	}
	if r.End() != "" {
		t.Fatalf("end reason at the shutdown %q", r.End())
	}
	if _, err := e.s.RecordingStreams().Hold(t.Context(), rcsID(2), 1); !errors.Is(err, dvr.ErrClosed) {
		t.Fatalf("hold after the shutdown: %v", err)
	}
}

type rcsRecorder func(context.Context)

func (f rcsRecorder) Shutdown(ctx context.Context) { f(ctx) }

// TestRecordingStreamReader: the reader of a recording reads the ring of its stream and waits
// while there is none.
func TestRecordingStreamReader(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	r := rcsHold(t, e, 1, 1)
	rd, err := r.Reader(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rd.Close()
	e.s.mu.Lock()
	h := r.hold
	e.s.mu.Unlock()
	h.Hub().Close(nil)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Reader(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("reader on a closed ring: %v, want to wait", err)
	}
	r.Release()
}

// rcsBreaker receives like the receiver of the environment and breaks once when told, after it ran
// (the source drops the connection).
type rcsBreaker struct {
	ingest.Receiver
	brk   chan struct{}
	once  *atomic.Bool // the break is used up
	inner ingest.Receiver
}

func (b rcsBreaker) Run(ctx context.Context, h *hub.Hub) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- b.inner.Run(ctx, h) }()
	brk := b.brk
	if b.once.Load() {
		brk = nil
	}
	select {
	case <-brk:
		b.once.Store(true)
		cancel()
		if err := <-done; ingest.CodeOf(err) != ingest.CodeStopped {
			return err
		}
		return &ingest.Error{Code: ingest.CodeDropped, AfterData: true}
	case err := <-done:
		return err
	}
}

// TestRecordingStreamBreakAndEndNow (11 13.3, T-29): a stream that ran and breaks reports the gap
// «source_interrupted» at the break, while it reconnects on its ladder, and data that comes again
// ends it; «sofort beenden» also ends a recording that waits for its stream.
func TestRecordingStreamBreakAndEndNow(t *testing.T) {
	e := rcsEnv(t, 1, 8)
	inner := e.s.newRec
	brk := make(chan struct{})
	var once atomic.Bool
	e.s.newRec = func(c *ingest.Client, tg ingest.Target, o ingest.Options) (ingest.Receiver, error) {
		in, err := inner(c, tg, o)
		return rcsBreaker{Receiver: in, brk: brk, once: &once, inner: in}, err
	}
	r := rcsHold(t, e, 1, 1)
	e.settle()
	close(brk)
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventOutage || ev.Reason != dvr.GapSourceInterrupted {
		t.Fatalf("event %+v, want outage source_interrupted", ev)
	}
	rcpEventually(t, "data again on the same stream", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		return r.hold != nil && r.hold.st.isReady() && !r.down
	})

	e.s.mu.Lock()
	e.s.rk = recKnobs{first: time.Hour, every: time.Hour, late: time.Hour, hour: time.Hour}
	e.s.mu.Unlock()
	e.setMode(1, "reject")
	if err := e.s.StopIngest(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	rcpEventually(t, "the recording waits for its stream", func() bool {
		e.s.mu.Lock()
		defer e.s.mu.Unlock()
		return r.hold == nil && e.s.streams[1] == nil
	})
	e.res.setVisible(1, false)
	e.s.ChannelChanged(1, false)
	zero := 0
	if _, err := e.s.EndChannelNow(t.Context(), 1, &zero); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	case <-time.After(time.Second):
		t.Fatal("a waiting recording did not end with «sofort beenden»")
	}
	if r.End() != dvr.GapChannelDisabled || e.s.Recordings() != 0 {
		t.Fatalf("end %q, recordings %d", r.End(), e.s.Recordings())
	}
}

// TestRecordingStreamStartFirst is the recording part of AK-L-065 (11 3.7, 04 5.3): recordings that
// continue after a start hold their channels before the reception clock runs, all at once without
// the staggering of two starts a second; the durable channels start beside them, and the one that
// finds no place is deferred, never a recording.
func TestRecordingStreamStartFirst(t *testing.T) {
	e := rcsEnv(t, 7, 6)
	e.res.setConfig(func(c *model.LiveConfig) { c.EffectiveRingBudgetMB = 512 }) // the cap of 6 decides
	for id := int64(1); id <= 4; id++ {
		e.store.strategy(id, StrategyPermanent, 0)
	}
	var recs []*recordingStream
	for n, id := range []int64{5, 6, 7} {
		recs = append(recs, rcsHold(t, e, n, id))
	}
	if got := len(e.running()); got != 3 {
		t.Fatalf("streams before the first tick: %d, want the three recordings at once", got)
	}
	e.ticks(4)
	e.settle()
	if !rcsAlive(e, 5, 6, 7) {
		t.Fatalf("a recording lost its place: %v", e.running())
	}
	durable, deferred := 0, 0
	for id := int64(1); id <= 4; id++ {
		if rcsAlive(e, id) {
			durable++
		}
		if e.deferral(id) != nil {
			deferred++
		}
	}
	if durable != 3 || deferred != 1 {
		t.Fatalf("durable running %d, deferred %d, want 3 and 1", durable, deferred)
	}
	for _, r := range recs {
		r.Release()
	}
}
