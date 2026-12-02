//go:build livetest

package live

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The session buffers of the live sessions (concept 28 stage 4, P5; 17 AK-L-009 session part,
// AK-L-010 cases, AK-L-029 timeshift part, AK-L-120, AK-L-125) against the simulator.

// AK-L-010 (switch, stop) and AK-L-125 (without the right): a tune with the right gets its own
// buffer; switching deletes the old folder within 2 s and starts a new one; a profile without the
// right gets no folder and no pause; the end of the session deletes the buffer.
func TestTimeshiftSessionBufferPerTune(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	te.liveChannel(2, "y", time.Second, livetest.Channel{})
	a := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	te.waitBuffer(a, 10*time.Second)
	first := te.folder(a, 1)
	te.waitFiles(first, 5*time.Second)
	if fi, err := os.Stat(first); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("buffer folder: %v %v", fi, err)
	}
	hb := te.beatUntil(a, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return !hb.WindowStart.IsZero() })
	if hb.State != stateLive || hb.WindowStart.Before(te.tuneOf(a).at.Add(-time.Second)) {
		t.Fatalf("heartbeat = %+v, tune at %v", hb, te.tuneOf(a).at)
	}
	if err := a.tune(2); err != nil {
		t.Fatal(err)
	}
	if took := te.waitGone(first, 2*time.Second); took > 2*time.Second {
		t.Fatalf("old buffer gone after %v", took)
	}
	te.waitBuffer(a, 10*time.Second)
	if a.ls.Timeshift == nil || !a.ls.Timeshift.Enabled || a.ls.Actions == nil || !a.ls.Actions.Pause ||
		a.ls.Timeshift.MaxMinutes != timeshift.DefaultMaxMinutes || a.ls.Timeshift.WindowStart.IsZero() {
		t.Errorf("answer of the tune: timeshift %+v actions %+v", a.ls.Timeshift, a.ls.Actions)
	}
	second := te.folder(a, 2)
	te.waitFiles(second, 5*time.Second)

	// Without the right: no folder, no pause, the reason.
	b := te.mustCreate(te.login(te.profile("B", model.PlaybackLimits{})), 1)
	b.waitSegments(1, 10*time.Second)
	if b.ls.Timeshift == nil || b.ls.Timeshift.Enabled || b.ls.Timeshift.Reason != model.LiveTimeshiftNoRight || b.ls.Actions.Pause {
		t.Errorf("without the right: timeshift %+v actions %+v", b.ls.Timeshift, b.ls.Actions)
	}
	if hb, err := b.beat(true); err != nil || !hb.WindowStart.IsZero() {
		t.Errorf("heartbeat without the right: %+v %v", hb, err)
	}
	if n := files(te.folder(b, 1)); n != -1 {
		t.Errorf("a folder without the right (%d files)", n)
	}
	if err := te.sess.EndSession(context.Background(), a.login, a.ls.ID); err != nil {
		t.Fatal(err)
	}
	te.waitGone(second, 2*time.Second)
}

// AK-L-010 (60 s without heartbeat, sign-out, revocation of «Live-TV»): the end of the session
// deletes its buffer within 2 s.
func TestTimeshiftSessionEndsDeleteTheBuffer(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})
	for _, c := range []struct {
		name string
		end  func(v *viewer)
	}{
		{"heartbeat", func(*viewer) { te.clock.advance(HeartbeatTimeout + time.Second) }},
		{"logout", func(v *viewer) { te.sess.EndLogin(v.login.ID) }},
		{"revoked", func(v *viewer) { te.rights.Revoked(context.Background(), v.login.Account.ID, v.login.Profile.ID) }},
	} {
		v := te.mustCreate(te.timeshiftLogin(p), 1)
		te.waitBuffer(v, 10*time.Second)
		dir := te.folder(v, 1)
		te.waitFiles(dir, 5*time.Second)
		c.end(v)
		te.waitGone(dir, 2*time.Second)
		if te.sess.Alive(v.ls.ID) {
			t.Errorf("%s: the session still runs", c.name)
		}
	}
}

// AK-L-120 (session part): with a buffer a reported pause does not end the session, the writer
// goes on, the stream keeps its viewer hold, the heartbeat says paused; the session ends only after
// the longest time shift plus 15 minutes without a segment.
func TestTimeshiftSessionPause(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	before := b.Bytes()
	hb := te.beatUntil(v, false, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStatePaused })
	if hb.WindowStart.IsZero() {
		t.Errorf("paused heartbeat without windowStart: %+v", hb)
	}
	viewer, ok := te.sess.Viewer(v.ls.ID)
	if !ok || !viewer.Shifted {
		t.Errorf("viewer of the ingest = %+v, want shifted", viewer)
	}
	// 15 minutes paused, without a segment, with heartbeats: the session stays.
	for range 19 {
		te.clock.advance(50 * time.Second)
		if _, err := v.beat(false); err != nil {
			t.Fatalf("heartbeat in the pause: %v", err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !te.sess.Alive(v.ls.ID) {
		t.Fatalf("the paused session ended (%s)", te.endedBy(v.ls.ID))
	}
	if after := b.Bytes(); after <= before {
		t.Errorf("the buffer did not grow in the pause: %d then %d bytes", before, after)
	}
	if n := te.holds(1); n != 1 {
		t.Errorf("viewer holds in the pause = %d, want 1", n)
	}
	// Up to the longest time shift (60 min) plus 15 minutes: ends idle.
	for te.sess.Alive(v.ls.ID) {
		if time.Until(te.clock.now()) > time.Duration(timeshift.DefaultMaxMinutes+16)*time.Minute {
			t.Fatal("the session did not end after the longest time shift plus 15 minutes")
		}
		te.clock.advance(50 * time.Second)
		_, _ = v.beat(false)
		time.Sleep(30 * time.Millisecond)
	}
	if off := time.Until(te.clock.now()); off < time.Duration(timeshift.DefaultMaxMinutes+15)*time.Minute {
		t.Errorf("ended after %v, before the longest time shift plus 15 minutes", off)
	}
	te.waitEndedBy(v.ls.ID, endedByIdle)
	te.waitGone(te.folder(v, 1), 2*time.Second)
}

// AK-L-029 timeshift part, AK-L-125 (revocation): only «Timeshift» taken away deletes the buffer
// within 10 s (here 2 s), the session plays on from the ring without a window; the right that
// comes back holds from the next tune. The heartbeat with a request that lacks the right does it
// as well, without the hook.
func TestTimeshiftSessionRevokeTimeshiftOnly(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	te.liveChannel(2, "y", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	te.waitBuffer(v, 10*time.Second)
	dir := te.folder(v, 1)
	te.waitFiles(dir, 5*time.Second)
	start := time.Now()
	te.rights.TimeshiftRevoked(context.Background(), p.AccountID, p.ID)
	te.waitGone(dir, 2*time.Second)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("buffer gone after %v", took)
	}
	if !te.sess.Alive(v.ls.ID) {
		t.Fatal("the session ended with «Timeshift» only")
	}
	hb, err := v.beat(true)
	if err != nil || !hb.WindowStart.IsZero() || hb.State != stateLive {
		t.Fatalf("heartbeat after the revocation: %+v %v", hb, err)
	}
	v.waitSegments(1, 5*time.Second) // live from the ring
	// The next tune without the right: no buffer.
	v.login.Account.CanLiveTimeshift = false
	if err := v.tune(2); err != nil {
		t.Fatal(err)
	}
	if v.ls.Timeshift == nil || v.ls.Timeshift.Enabled || v.ls.Timeshift.Reason != model.LiveTimeshiftNoRight {
		t.Errorf("tune after the revocation: %+v", v.ls.Timeshift)
	}

	// The heartbeat alone: the request's session lacks the right.
	w := te.mustCreate(te.timeshiftLogin(p), 1)
	te.waitBuffer(w, 10*time.Second)
	wdir := te.folder(w, 1)
	w.login.Profile.CanLiveTimeshift = false
	te.clock.advance(2 * time.Second)
	if _, err := w.beat(true); err != nil {
		t.Fatal(err)
	}
	te.waitGone(wdir, 2*time.Second)
	if !te.sess.Alive(w.ls.ID) {
		t.Fatal("the heartbeat without «Timeshift» ended the session")
	}
}

// Marco's decision of 30 November 2026 (10 10.3, 04 9): a buffer that ends on its own (the
// location goes missing) leaves the session playing from the ring, the heartbeat says
// timeshift_unavailable and names no window; once the location is in order for 60 s the tune gets a
// new buffer from that moment.
func TestTimeshiftSessionBufferEndsOnItsOwn(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	te.space.set(model.LiveStorageMissing)
	select {
	case <-b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the buffer did not end with its location")
	}
	hb := te.beatUntil(v, false, 5*time.Second, func(hb model.LiveHeartbeat) bool {
		return hasNotice(hb, model.LiveNoticeTimeshiftUnavailable)
	})
	if !hb.WindowStart.IsZero() || hb.State != stateLive {
		t.Errorf("heartbeat after the end: %+v", hb)
	}
	if !te.sess.Alive(v.ls.ID) {
		t.Fatal("the session ended with its buffer")
	}
	v.waitSegments(1, 5*time.Second)
	tn := te.tuneOf(v)
	if r, _ := tn.buf.view(60); r.Enabled || r.Reason != model.LiveTimeshiftStorageMissing {
		t.Errorf("timeshift after the end = %+v", r)
	}
	te.space.set(model.LiveStorageReady)
	te.pc.advance(timeshift.RecoverAfter + time.Second)
	recovered := time.Now()
	nb := te.waitBuffer(v, 5*time.Second)
	if nb == b || nb.WindowStart().Before(recovered.Add(-time.Second)) {
		t.Errorf("new buffer %p (old %p) from %v, recovered at %v", nb, b, nb.WindowStart(), recovered)
	}
	te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return !hb.WindowStart.IsZero() })
}

// AK-L-009 (session part): two profiles on one channel with their own buffers; the pause and the
// switch of A change nothing in B, whose folder and segments go on.
func TestTimeshiftSessionBuffersApart(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	te.liveChannel(2, "y", time.Second, livetest.Channel{})
	a := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	ba := te.waitBuffer(a, 10*time.Second)
	time.Sleep(time.Second) // B tunes 10 s later in stream time (speed 10)
	b := te.mustCreate(te.timeshiftLogin(te.profile("B", model.PlaybackLimits{})), 1)
	bb := te.waitBuffer(b, 10*time.Second)
	if ba == bb || te.folder(a, 1) == te.folder(b, 1) {
		t.Fatal("A and B share a buffer")
	}
	if !bb.WindowStart().After(ba.WindowStart()) {
		t.Errorf("B starts at %v, not after A at %v", bb.WindowStart(), ba.WindowStart())
	}
	follow := b.follow()
	te.beatUntil(a, false, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStatePaused })
	if err := a.tune(2); err != nil {
		t.Fatal(err)
	}
	te.waitGone(te.folder(a, 1), 2*time.Second)
	time.Sleep(500 * time.Millisecond)
	seqs, errs, _ := follow.end()
	if len(errs) > 0 || len(seqs) < 2 {
		t.Errorf("B: %d segments, errors %v", len(seqs), errs)
	}
	if n := files(te.folder(b, 1)); n < 1 || bb.Err() != nil {
		t.Errorf("B's buffer after A switched: %d files, err %v", n, bb.Err())
	}
}

// 16 313, AK-L-125: a channel with segments over 10 s plays on the original path with a buffer;
// without the right, on a host with containment, it needs the transcode (long_segment). Without
// containment see TestSessionLongSegmentsDirectWithoutContainment.
func TestTimeshiftSessionLongSegmentsOriginal(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "long", 12*time.Second, livetest.Channel{Loop: synthLoop(t, "long",
		livetest.SynthOptions{GOP: 12 * time.Second, Duration: 48 * time.Second})})
	p := te.profile("A", model.PlaybackLimits{})
	// The decision once the hub knows the length of the pictures groups (two of them).
	path := func(v *viewer) (string, string) {
		tn := te.tuneOf(v)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if pr, ok := channelParams(tn.hold.Hub()); ok && pr.Segment >= 12*time.Second {
				d := tn.decide()
				return d.Path, d.Reason
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the hub did not learn the long segments")
		return "", ""
	}
	with := te.mustCreate(te.timeshiftLogin(p), 1)
	if p, r := path(with); p != PathOriginal {
		t.Errorf("with a buffer: %s (%s), want original", p, r)
	}
	without := te.mustCreate(te.login(p), 1)
	if p, r := path(without); p != PathVideoTranscode || r != ReasonLongSegment {
		t.Errorf("without the right: %s (%s)", p, r)
	}
}

// AK-L-338 after point 9 of the seventh addendum to question 37: without containment and without
// a session buffer, a channel with segments over 10 s plays on the original path from the ring
// (no refusal, no live ffmpeg, E-28-04 (b)). The ring keeps its length of T-7 (30 s), so the list
// names only the complete segments it still holds (never three of 12 s), each with a margin of half
// a target duration before the ring drops it (review M-2): a segment fetched 2.5 s of stream time
// after the list was read still answers, the close case a list without the margin fails; once a
// segment was listed, every list names at least one (hub.NewestHeld holds for 12 s).
func TestSessionLongSegmentsDirectWithoutContainment(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "long", 12*time.Second, livetest.Channel{Loop: synthLoop(t, "long",
		livetest.SynthOptions{GOP: 12 * time.Second, Duration: 48 * time.Second})})
	// The segment stored by an earlier probe sizes the ring (T-7).
	te.res.mu.Lock()
	te.res.chans[1].entries[0].Segment = 12 * time.Second
	te.res.mu.Unlock()
	v := te.mustCreate(te.login(te.profile("A", model.PlaybackLimits{})), 1)
	tn := te.tuneOf(v)
	if l := tn.hold.Hub().Stats().Length; l != hub.MaxLength {
		t.Fatalf("ring of %v, want %v", l, hub.MaxLength)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if pr, ok := channelParams(tn.hold.Hub()); ok && pr.Segment >= 12*time.Second {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hub did not learn the long segments")
		}
	}
	if d := tn.decide(); d.Path != PathOriginal || d.Reason != "" || !d.Playable || d.Target != nil {
		t.Fatalf("without containment: %+v, want the original", d)
	}
	safe := hub.SafeSegments(12 * time.Second)
	most, reads, empty := 0, 0, 0
	beat := time.Now()
	// 8 s at ten times the speed: about six segments of 12 s pass.
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if time.Since(beat) > 2*time.Second {
			beat = time.Now()
			if _, err := v.beat(true); err != nil {
				t.Fatal(err)
			}
		}
		segs, list, err := v.media()
		if err != nil {
			t.Fatal(err)
		}
		if len(segs) > safe+1 {
			t.Fatalf("%d segments listed, the ring holds at most %d complete ones:\n%s", len(segs), safe+1, list)
		}
		if most > 0 && len(segs) == 0 {
			empty++ // the newest complete segment must stay listed (hub.NewestHeld)
		}
		most = max(most, len(segs))
		// The player fetches a moment later: 2.5 s of stream time, less than the margin of 6 s.
		time.Sleep(2500 * time.Millisecond / sessSpeed)
		for _, l := range segs {
			if _, err := v.segment(l); err != nil {
				t.Fatalf("listed segment %d/%d does not answer 2.5 s later: %v\n%s", l.gen, l.seq, err, list)
			}
			reads++
		}
	}
	if most < 1 || reads == 0 || empty > 0 {
		t.Errorf("at most %d segments listed, %d read, %d empty lists after the first segment", most, reads, empty)
	}
}

// 10 6, W-1: the transcode of a tune with a buffer starts again at a buffer entry (a new output
// generation, at most two in 10 s, then 429), and after 60 s without a segment request its process
// ends while the reservation stays; playing again starts it.
func TestTimeshiftSessionTranscodeFromTheBuffer(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	// MP2 sound: the browser needs it transcoded (audio_transcode).
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	tn := te.tuneOf(v)
	starts := te.tc.startsOf(v.ls.ID)
	tn.mu.Lock()
	gen := tn.out.seg.Segments()
	tn.mu.Unlock()
	seg := b.Segments()[0]
	if err := tn.restartOutputAt(seg.Entry); err != nil {
		t.Fatal(err)
	}
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	if out.src == nil || out.in != nil {
		t.Fatal("the new output does not read the buffer")
	}
	for deadline := time.Now().Add(5 * time.Second); te.tc.startsOf(v.ls.ID) <= starts; {
		if time.Now().After(deadline) {
			t.Fatal("no new ffmpeg run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	segs := v.waitSegments(1, 10*time.Second)
	if len(gen) > 0 && segs[len(segs)-1].gen <= gen[0].Gen {
		t.Errorf("no new output generation: %+v", segs)
	}
	// The throttle: without requests the output runs at most three segments ahead.
	time.Sleep(time.Second)
	if n := tn.ahead(out); n > aheadSegments {
		t.Errorf("%d segments ahead of the client", n)
	}
	if err := tn.restartOutputAt(seg.Entry); err != nil {
		t.Fatal(err)
	}
	var tf *model.LiveTooFastError
	if err := tn.restartOutputAt(seg.Entry); !errors.As(err, &tf) || tf.RetryAfter <= 0 {
		t.Fatalf("third restart in 10 s: %v", err)
	}
	// 60 s without a segment request: the process ends, the reservation stays.
	te.clock.advance(PauseTimeout + time.Second)
	if _, err := v.beat(false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for te.tc.runningFor(v.ls.ID) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the transcode still runs after 60 s without a request")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ss, _ := te.sess.current(v.ls.ID, tn.seq)
	if ss == nil {
		t.Fatal("the session ended with the parked transcode")
	}
	ss.mu.Lock()
	res := ss.res
	ss.mu.Unlock()
	if res == nil {
		t.Fatal("the reservation went with the parked transcode")
	}
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for te.tc.runningFor(v.ls.ID) != 1 {
		if time.Now().After(deadline) {
			t.Fatal("playing again did not start the transcode")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // many sweeps: the old last request does not park it again
	if n := te.tc.runningFor(v.ls.ID); n != 1 {
		t.Errorf("%d transcodes after playing again, want 1", n)
	}
}

// A buffer that ended on its own names no window in the next heartbeat, also before the goroutine
// that watches it saw the end (review of P6: windowStart beside timeshift_unavailable).
func TestTimeshiftSessionEndedBufferNamesNoWindow(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	te.waitBuffer(v, 10*time.Second)
	tn := te.tuneOf(v)
	// A session buffer of its own, without the watching goroutine.
	b, err := te.pool.Open(timeshift.Owner{Session: v.ls.ID, Tune: 99}, tn.hold.Hub(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ts := &tsSession{t: tn, pool: te.pool, decided: make(chan struct{}), buf: b}
	te.space.set(model.LiveStorageMissing)
	select {
	case <-b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the buffer did not end with its location")
	}
	ws, notices := ts.beat()
	if !ws.IsZero() || len(notices) == 0 || notices[0] != model.LiveNoticeTimeshiftUnavailable {
		t.Fatalf("heartbeat of an ended buffer: windowStart %v, notices %v", ws, notices)
	}
	if v, _ := ts.view(60); v.Enabled || v.Reason != model.LiveTimeshiftStorageMissing {
		t.Fatalf("view of an ended buffer: %+v", v)
	}
}

// 10 6 «Qualitäts- oder Tonspurwechsel: neue Ausgabe-Generation an der aktuellen Stelle»: a viewer
// behind the live edge keeps its place when it changes the output; with a transcode the new output
// reads the buffer from there, on the direct path the answer names the place in the playlist.
func TestTimeshiftSessionOutputKeepsThePlace(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	te.liveChannel(2, "x", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})

	// The transcode: seek back, fetch from the new output, change the output.
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for len(b.Segments()) < 8 {
		time.Sleep(20 * time.Millisecond)
	}
	tn := te.tuneOf(v)
	back := b.Segments()[1]
	if err := tn.restartOutputAt(back.Entry); err != nil {
		t.Fatal(err)
	}
	for _, l := range v.waitSegments(2, 10*time.Second)[:2] {
		if _, err := v.segment(l); err != nil {
			t.Fatal(err)
		}
	}
	te.clock.advance(RestartWindow)
	tn.mu.Lock()
	old := tn.out
	tn.mu.Unlock()
	ls, err := te.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{Quality: model.QualityAuto})
	if err != nil {
		t.Fatal(err)
	}
	var out *output
	for deadline := time.Now().Add(5 * time.Second); ; {
		tn.mu.Lock()
		out = tn.out
		tn.mu.Unlock()
		if out != nil && out != old {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no new output generation")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if out.src == nil {
		t.Fatal("the new output reads the ring, not the buffer at the place of the viewer")
	}
	// The viewer stays behind the live edge: the heartbeat says shifted.
	te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStateShifted })
	if ls.StartPosition < 0 {
		t.Errorf("startPosition %v", ls.StartPosition)
	}

	// The direct path: fetch an old segment of the buffer, change the sound track.
	w := te.mustCreate(te.timeshiftLogin(p), 2)
	wb := te.waitBuffer(w, 10*time.Second)
	for len(wb.Segments()) < 8 {
		time.Sleep(20 * time.Millisecond)
	}
	segs, _, err := w.media()
	if err != nil || len(segs) < 6 {
		t.Fatalf("buffer playlist: %d segments, %v", len(segs), err)
	}
	if _, err := w.segment(segs[2]); err != nil {
		t.Fatal(err)
	}
	ls, err = te.sess.SetOutput(context.Background(), w.login, w.ls.ID, model.LiveOutput{Quality: model.QualityAuto})
	if err != nil {
		t.Fatal(err)
	}
	if ls.StartPosition <= 0 {
		t.Errorf("startPosition on the direct path = %v, want the place of the third segment", ls.StartPosition)
	}
}

// Review H-1 (10 13 «Ruht --> Ohne», 10 5): a session paused for longer than the pause period with
// a buffer does not end when the buffer goes; its pause counts from then, and the heartbeat says
// timeshift_unavailable without a window.
func TestTimeshiftSessionPausedLosesTheBuffer(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	te.waitBuffer(v, 10*time.Second)
	te.beatUntil(v, false, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStatePaused })
	for range 2 {
		te.clock.advance(50 * time.Second)
		if _, err := v.beat(false); err != nil {
			t.Fatal(err)
		}
	}
	te.rights.TimeshiftRevoked(context.Background(), p.AccountID, p.ID)
	time.Sleep(200 * time.Millisecond) // many sweeps
	if !te.sess.Alive(v.ls.ID) {
		t.Fatalf("the paused session ended with its buffer (%s)", te.endedBy(v.ls.ID))
	}
	te.clock.advance(2 * time.Second)
	hb, err := v.beat(false)
	if err != nil || !hb.WindowStart.IsZero() || !hasNotice(hb, model.LiveNoticeTimeshiftUnavailable) {
		t.Fatalf("heartbeat after the loss: %+v %v", hb, err)
	}
	te.clock.advance(PauseTimeout + time.Second)
	_, _ = v.beat(false)
	te.waitEndedBy(v.ls.ID, endedByPaused)
}

// Review H-2 (10 3.2, 11): after a seek with a transcode the program date-time of the new output is
// the time of the buffer at the place, not the time of the encode.
func TestTimeshiftSessionTranscodeKeepsTheBufferTime(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for len(b.Segments()) < 40 { // 4 s of arrival at the speed of the simulator
		time.Sleep(20 * time.Millisecond)
	}
	tn := te.tuneOf(v)
	back := b.Segments()[2]
	if err := tn.restartOutputAt(back.Entry); err != nil {
		t.Fatal(err)
	}
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	select {
	case <-out.seg.First():
	case <-time.After(5 * time.Second):
		t.Fatal("the new output has no segment")
	}
	first := out.seg.Segments()[0]
	if d := first.At.Sub(back.At); d < -500*time.Millisecond || d > 500*time.Millisecond+back.Duration {
		t.Errorf("first segment of the new output at %v, the place in the buffer at %v (%v apart)", first.At, back.At, d)
	}
}

// Review M-4 (10 6 «Umwandlung, Pause»): a pause of a transcode that reads the ring moves it onto
// the buffer at the place of the viewer, and that is no seek: two seeks stay possible.
func TestTimeshiftSessionPauseHoldsThePlace(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	segs := v.waitSegments(1, 10*time.Second)
	if _, err := v.segment(segs[len(segs)-1]); err != nil {
		t.Fatal(err)
	}
	tn := te.tuneOf(v)
	tn.mu.Lock()
	old := tn.out
	tn.mu.Unlock()
	if old.src != nil {
		t.Fatal("the transcode reads the buffer before the pause")
	}
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(false); err != nil {
		t.Fatal(err)
	}
	var out *output
	for deadline := time.Now().Add(5 * time.Second); ; {
		tn.mu.Lock()
		out = tn.out
		tn.mu.Unlock()
		if out != old && out != nil && out.src != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the paused transcode still reads the ring")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bs := b.Segments(); out.from.At.After(bs[len(bs)-1].At) {
		t.Errorf("the pause holds %v, after the live edge %v", out.from.At, bs[len(bs)-1].At)
	}
	e := b.Segments()[0].Entry
	for i := range 2 {
		if err := tn.restartOutputAt(e); err != nil {
			t.Fatalf("seek %d after the pause: %v", i+1, err)
		}
	}
}

// Review M-5: the right «Timeshift» that goes while the buffer is being opened leaves no buffer.
func TestTimeshiftSessionRevokeWhileOpening(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	slow := &tssSlowPool{Pool: te.pool, release: make(chan struct{}), waiting: make(chan struct{}, 1)}
	te.sess.WithTimeshift(slow)
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	select {
	case <-slow.waiting:
	case <-time.After(10 * time.Second):
		t.Fatal("the buffer was not opened")
	}
	v.login.Profile.CanLiveTimeshift = false
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	close(slow.release)
	time.Sleep(500 * time.Millisecond)
	tn := te.tuneOf(v)
	if b := tn.buf.buffer(); b != nil {
		t.Fatal("a buffer opened after the right went")
	}
	if n := files(te.folder(v, 1)); n > 0 {
		t.Errorf("%d pieces after the right went", n)
	}
}

// Review L-8: taking «Timeshift» from a channel with long segments sends it back to the transcode.
func TestTimeshiftSessionRevokeLongSegments(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "long", 12*time.Second, livetest.Channel{Loop: synthLoop(t, "long",
		livetest.SynthOptions{GOP: 12 * time.Second, Duration: 48 * time.Second})})
	p := te.profile("A", model.PlaybackLimits{})
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	te.waitBuffer(v, 20*time.Second)
	tn := te.tuneOf(v)
	for deadline := time.Now().Add(20 * time.Second); ; {
		if pr, ok := channelParams(tn.hold.Hub()); ok && pr.Segment >= 12*time.Second {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hub did not learn the long segments")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tn.section() // decide with the known segments
	for deadline := time.Now().Add(10 * time.Second); len(tn.poke) > 0 || tn.path() != PathOriginal; {
		if time.Now().After(deadline) {
			t.Fatalf("with the buffer: %s, want original", tn.path())
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // the run loop took the poke
	te.rights.TimeshiftRevoked(context.Background(), p.AccountID, p.ID)
	for deadline := time.Now().Add(10 * time.Second); ; {
		tn.mu.Lock()
		path, reason := tn.dec.Path, tn.dec.Reason
		tn.mu.Unlock()
		if path == PathVideoTranscode && reason == ReasonLongSegment {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the revocation: %s (%s), want video_transcode (long_segment)", path, reason)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Review L-10 (04 8.5, 10 6): one count of the restarts of ffmpeg per session; a parked transcode
// that plays again and is sought at once starts ffmpeg once.
func TestTimeshiftSessionOneRestartCount(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	v.waitSegments(1, 10*time.Second)
	for len(b.Segments()) < 8 {
		time.Sleep(20 * time.Millisecond)
	}
	// A place behind the live edge, after the run-up (piece 0 goes).
	place := func() timeshift.Entry { s := b.Segments(); return s[len(s)-5].Entry }
	tn := te.tuneOf(v)
	if _, err := te.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{Quality: model.QualityAuto}); err != nil {
		t.Fatal(err)
	}
	if err := tn.restartOutputAt(place()); err != nil {
		t.Fatal(err)
	}
	var tf *model.LiveTooFastError
	if err := tn.restartOutputAt(place()); !errors.As(err, &tf) {
		t.Fatalf("the third restart of the session in 10 s: %v", err)
	}
	// Parked, then playing and a seek at once: one start.
	te.clock.advance(PauseTimeout + time.Second)
	if _, err := v.beat(false); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); te.tc.runningFor(v.ls.ID) != 0; {
		if time.Now().After(deadline) {
			t.Fatal("not parked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	before := te.startsSettled(v.ls.ID, 100*time.Millisecond)
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	if err := tn.restartOutputAt(place()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond) // beyond the grace for a seek
	if n := te.startsSettled(v.ls.ID, 200*time.Millisecond) - before; n != 1 {
		t.Errorf("%d starts of ffmpeg for playing again and a seek, want 1", n)
	}
}

// Review M-3 (10 4, 10 6): a change of the output from the transcode to the direct path keeps the
// place of a viewer behind the live edge: the answer names it in the playlist of the whole window.
func TestTimeshiftSessionTranscodeToOriginalKeepsThePlace(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio, livetest.TypeAAC}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for len(b.Segments()) < 12 {
		time.Sleep(20 * time.Millisecond)
	}
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	tn := te.tuneOf(v)
	segs := b.Segments()
	back := segs[len(segs)-8]
	if err := tn.restartOutputAt(back.Entry); err != nil {
		t.Fatal(err)
	}
	if _, err := v.segment(v.waitSegments(1, 10*time.Second)[0]); err != nil {
		t.Fatal(err)
	}
	te.clock.advance(RestartWindow)
	aac := 1
	ls, err := te.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{AudioTrack: &aac})
	if err != nil {
		t.Fatal(err)
	}
	segs = b.Segments()
	window := bufferSegments(segs, 0)
	want := startOffset(window, back.At)
	live := startOffset(window, segs[len(segs)-1].At)
	if ls.StartPosition < want-0.5 || ls.StartPosition >= live {
		t.Errorf("startPosition %v: the place is at %v, the live edge at %v", ls.StartPosition, want, live)
	}
}

// Review N-4 (H-1 for a missing location): a session paused for longer than the pause period does
// not end when its location goes missing and the buffer ends on its own; its pause counts anew.
func TestTimeshiftSessionPausedLocationMissing(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	te.beatUntil(v, false, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStatePaused })
	for range 3 {
		te.clock.advance(30 * time.Second)
		if _, err := v.beat(false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	te.space.set(model.LiveStorageMissing)
	select {
	case <-b.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the buffer did not end with its location")
	}
	time.Sleep(500 * time.Millisecond) // many sweeps
	if !te.sess.Alive(v.ls.ID) {
		t.Fatalf("the paused session ended with its location (%s)", te.endedBy(v.ls.ID))
	}
	te.clock.advance(2 * time.Second)
	if hb, err := v.beat(false); err != nil || !hb.WindowStart.IsZero() || !hasNotice(hb, model.LiveNoticeTimeshiftUnavailable) {
		t.Fatalf("heartbeat after the loss: %+v %v", hb, err)
	}
	te.clock.advance(PauseTimeout + time.Second)
	_, _ = v.beat(false)
	te.waitEndedBy(v.ls.ID, endedByPaused)
}

// tssParked is a transcode session that sought behind the live edge, fetched one segment there and
// was parked after the pause period; back is the place of the seek.
func tssParked(t *testing.T, te *tssEnv) (*viewer, *tune, *timeshift.Buffer, timeshift.Segment) {
	t.Helper()
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for len(b.Segments()) < 16 {
		time.Sleep(20 * time.Millisecond)
	}
	tn := te.tuneOf(v)
	segs := b.Segments()
	back := segs[len(segs)-10]
	if err := tn.restartOutputAt(back.Entry); err != nil {
		t.Fatal(err)
	}
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	select {
	case <-out.seg.First():
	case <-time.After(5 * time.Second):
		t.Fatal("the output after the seek has no segment")
	}
	first := out.seg.Segments()[0]
	if _, err := v.segment(listed{gen: first.Gen, seq: first.Seq}); err != nil {
		t.Fatalf("fetch at the place of the seek: %v", err)
	}
	te.clock.advance(PauseTimeout + time.Second)
	if _, err := v.beat(false); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); te.tc.runningFor(v.ls.ID) != 0; {
		if time.Now().After(deadline) {
			t.Fatal("not parked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	te.clock.advance(RestartWindow) // the seek above leaves the restart count
	return v, tn, b, back
}

// Review N-3 (L-10): a parked transcode that plays again and is sought within the grace starts
// ffmpeg once, at the place of the seek.
func TestTimeshiftSessionUnparkThenSeek(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	v, tn, b, _ := tssParked(t, te)
	before := te.startsSettled(v.ls.ID, 100*time.Millisecond)
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // the client seeks a moment later, inside the grace
	segs := b.Segments()
	target := segs[len(segs)-6]
	if err := tn.restartOutputAt(target.Entry); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond) // beyond the grace
	if n := te.startsSettled(v.ls.ID, 200*time.Millisecond) - before; n != 1 {
		t.Errorf("%d starts of ffmpeg for playing again and a seek, want 1", n)
	}
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	if out.src == nil || out.from.Piece != target.Piece || out.from.Offset != target.Offset {
		t.Errorf("the run reads the buffer %v from %v, want the seek at %v", out.src != nil, out.from.At, target.At)
	}
}

// Review N-3: without a seek a parked transcode that plays again starts after the grace, at the
// place where the viewer paused, not at the live edge.
func TestTimeshiftSessionUnparkWithoutSeek(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	v, tn, b, back := tssParked(t, te)
	before := te.startsSettled(v.ls.ID, 100*time.Millisecond)
	te.clock.advance(2 * time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if n := te.tc.startsOf(v.ls.ID) - before; n != 0 {
		t.Fatalf("ffmpeg started %d times inside the grace for a seek", n)
	}
	for deadline := time.Now().Add(5 * time.Second); te.tc.runningFor(v.ls.ID) != 1; {
		if time.Now().After(deadline) {
			t.Fatal("playing again did not start the transcode after the grace")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	segs := b.Segments()
	if out.src == nil || out.from.At.Before(back.At) || !out.from.At.Before(segs[len(segs)-Window].At) {
		t.Errorf("the run reads the buffer %v from %v: the pause was at %v, the live edge at %v", out.src != nil, out.from.At,
			back.At, segs[len(segs)-1].At)
	}
}

// Review N-2 (10 6): a new output generation of a transcode that reads the buffer (a new decision,
// a forced restart without a place of its own) stays where the viewer is, and the playlist lists it.
func TestTimeshiftSessionRedecideKeepsThePlace(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	for len(b.Segments()) < 16 {
		time.Sleep(20 * time.Millisecond)
	}
	tn := te.tuneOf(v)
	segs := b.Segments()
	back := segs[len(segs)-10]
	if err := tn.restartOutputAt(back.Entry); err != nil {
		t.Fatal(err)
	}
	l := v.waitSegments(1, 10*time.Second)
	if _, err := v.segment(l[0]); err != nil {
		t.Fatalf("fetch at the place of the seek: %v", err)
	}
	tn.mu.Lock()
	old := tn.out
	tn.mu.Unlock()
	tn.redecide()
	var out *output
	for deadline := time.Now().Add(5 * time.Second); ; {
		tn.mu.Lock()
		out = tn.out
		tn.mu.Unlock()
		if out != old {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no new output generation")
		}
		time.Sleep(10 * time.Millisecond)
	}
	segs = b.Segments()
	if out.src == nil || out.from.At.Before(back.At) || !out.from.At.Before(segs[len(segs)-Window].At) {
		t.Fatalf("the new generation reads the buffer %v from %v: the viewer was at %v, the live edge at %v", out.src != nil,
			out.from.At, back.At, segs[len(segs)-1].At)
	}
	select {
	case <-out.seg.First():
	case <-time.After(5 * time.Second):
		t.Fatal("the new generation has no segment")
	}
	gen := out.seg.Segments()[0].Gen
	for deadline := time.Now().Add(5 * time.Second); ; {
		list, raw, err := v.media()
		if err == nil && len(list) > 0 && list[len(list)-1].gen == gen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the playlist does not list generation %d: %v\n%s", gen, err, raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Review R-1: a seek waits for the output that took its request up, not for one that started
// before it and closes the signal of the installed output on its way.
func TestTimeshiftSessionSeekWaitsForItsOutput(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	v.waitSegments(1, 10*time.Second)
	for len(b.Segments()) < 12 {
		time.Sleep(20 * time.Millisecond)
	}
	tn := te.tuneOf(v)
	tn.mu.Lock()
	old := tn.out
	tn.mu.Unlock()
	segs := b.Segments()
	done := make(chan *output, 1)
	go func() {
		if err := tn.restartOutputAt(segs[len(segs)-8].Entry); err != nil {
			t.Error(err)
		}
		tn.mu.Lock()
		done <- tn.out
		tn.mu.Unlock()
	}()
	// The output that starts before the seek: it closes the signal while the seek waits.
	for {
		tn.mu.Lock()
		asked, moved := tn.from != nil, tn.out != old
		if asked && !moved {
			close(tn.installed)
			tn.installed = make(chan struct{})
		}
		tn.mu.Unlock()
		if asked || moved {
			break
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case out := <-done:
		if out == old || out.src == nil {
			t.Fatalf("the seek answered with the output before it (reads the buffer: %v)", out.src != nil)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the seek did not answer")
	}
}
