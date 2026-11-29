//go:build livetest

package live

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Switching, start times, the ends of a session and the limits shared with file playback
// (concept 28 stage 1a; AK-L-076, -080, -090, -168, -268, -317, -318, -330, -344, -351).

// AK-L-090, AK-L-268: switching to a running channel joins its stream; more than one a second
// with a burst of five is «too fast»; after 20 switches in 10 s at most two receivers run; a
// second profile tunes at once.
func TestSessionSwitchThrottle(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	for i := int64(1); i <= 20; i++ {
		se.liveChannel(i, "c"+itoa(i), time.Second, livetest.Channel{Burst: true})
	}
	p, q := se.profile("A", model.PlaybackLimits{}), se.profile("B", model.PlaybackLimits{})
	other := se.mustCreate(se.login(q), 1) // channel 1 runs for B
	other.waitSegments(1, 10*time.Second)
	acceptedBefore := se.sim.TCP().Accepted
	v := se.mustCreate(se.login(p), 1) // joins the running stream
	if got := se.sim.TCP().Accepted; got != acceptedBefore {
		t.Errorf("tuning a running channel opened %d connections", got-acceptedBefore)
	}
	ok, fast := 0, 0
	start := time.Now()
	for i := int64(2); i <= 20 && time.Since(start) < 10*time.Second; i++ {
		err := v.tune(i)
		var tf *model.LiveTooFastError
		switch {
		case err == nil:
			ok++
		case errors.As(err, &tf) && tf.RetryAfter > 0:
			fast++
			time.Sleep(tf.RetryAfter / 2)
		default:
			t.Fatalf("tune %d: %v", i, err)
		}
	}
	if fast == 0 || ok < 5 {
		t.Errorf("tunes %d, too fast %d: the throttle did not bite", ok, fast)
	}
	// Running receivers: the channel of B, the current one of A (no grace when switching).
	eventually(t, 3*time.Second, "at most two receivers", func() bool { return se.streams() <= 2 })
	t0 := time.Now()
	w := se.mustCreate(se.login(q), 20)
	if d := time.Since(t0); d > time.Second+se.tm.tuneWait {
		t.Errorf("the second profile waited %v", d)
	}
	w.waitSegments(1, 10*time.Second)
}

// AK-L-317: the answer of a tune carries the first segment when it comes within 3 s, otherwise
// it answers «starting» after at most 3 s and the picture follows; without a first byte the start
// fails after 15 s with a stable code and gives its hold back; the wait blocks no other tune.
func TestSessionStartTimes(t *testing.T) {
	// The answer waits 3 s and deadline 1 is 15 s, both at the simulator's speed.
	se := newSessEnv(t, sessOpt{timing: func(tm *sessionTiming) { tm.tuneWait = TuneWait / sessSpeed * 2 }})
	se.liveChannel(1, "fast", time.Second, livetest.Channel{Burst: true})
	se.liveChannel(2, "slow", time.Second, livetest.Channel{})
	se.liveChannel(3, "never", time.Second, livetest.Channel{})
	se.liveChannel(4, "other", time.Second, livetest.Channel{})
	if err := se.sim.SetFault("slow", livetest.Fault{FirstByte: 9 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if err := se.sim.SetFault("never", livetest.Fault{Timeout: true}); err != nil {
		t.Fatal(err)
	}
	p, q := se.profile("A", model.PlaybackLimits{}), se.profile("B", model.PlaybackLimits{})
	a := se.mustCreate(se.login(p), 1)
	if a.ls.State != stateLive {
		t.Errorf("(a) state %q, want live", a.ls.State)
	}
	t0 := time.Now()
	b := se.mustCreate(se.login(p), 2)
	if d := time.Since(t0); d > se.tm.tuneWait+500*time.Millisecond || b.ls.State != stateStarting {
		t.Errorf("(b) answer after %v with state %q", d, b.ls.State)
	}
	eventually(t, 10*time.Second, "(b) the picture follows", func() bool {
		hb, err := b.beat(true)
		return err == nil && hb.State == stateLive
	})
	var c *viewer
	var wg sync.WaitGroup
	wg.Go(func() { c = se.mustCreate(se.login(p), 3) })
	time.Sleep(50 * time.Millisecond)
	t1 := time.Now()
	d := se.mustCreate(se.login(q), 4)
	if el := time.Since(t1); el > time.Second+se.tm.tuneWait || d.ls.State != stateLive {
		t.Errorf("another tune waited %v (state %q)", el, d.ls.State)
	}
	wg.Wait()
	// Deadline 1 is 15 s of the stream management, scaled by the simulator's speed.
	eventually(t, 15*time.Second/sessSpeed+5*time.Second, "(c) the start fails", func() bool {
		se.clock.advance(time.Millisecond)
		hb, err := c.beat(true)
		return err == nil && hb.State == stateFailed && hb.StartError == CodeUnreachable
	})
	if h := se.holds(3); h != 0 {
		t.Errorf("(c) holds after the failed start: %d", h)
	}
	if err := c.tune(1); err != nil {
		t.Errorf("(c) the session may tune again: %v", err)
	}
}

// AK-L-318, AK-L-344: the watch time counts every delivered, distinct segment with its duration,
// whatever the client reports: a client that reports «paused» but fetches segments counts, a
// client that reports «playing» and fetches nothing does not, a segment fetched twice counts once.
func TestSessionWatchTimeCountsDeliveredSegments(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	p, q := se.profile("Pause", model.PlaybackLimits{}), se.profile("Spielt", model.PlaybackLimits{})
	a, b := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(q), 1)
	b.waitSegments(1, 10*time.Second)
	if _, err := b.beat(true); err != nil {
		t.Fatal(err)
	}
	var fetched int
	seen := map[int64]bool{}
	deadline := time.Now().Add(4 * time.Second) // 40 s of stream time
	beat := time.Now()
	for time.Now().Before(deadline) {
		if time.Since(beat) > 2*time.Second {
			beat = time.Now()
			if _, err := a.beat(false); err != nil { // «paused», while it fetches
				t.Fatal(err)
			}
			if _, err := b.beat(true); err != nil {
				t.Fatal(err)
			}
			se.clock.advance(25 * time.Second) // more than 60 s of reported pause in all
		}
		segs, _, err := a.media()
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range segs {
			if seen[l.seq] {
				continue
			}
			if _, err := a.segment(l); err != nil {
				t.Fatalf("segment %d: %v", l.seq, err)
			}
			if _, err := a.segment(l); err != nil { // the same again (a player's retry)
				t.Fatalf("segment %d again: %v", l.seq, err)
			}
			seen[l.seq] = true
			fetched++
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !se.sess.Alive(a.ls.ID) {
		t.Fatal("a client that fetches segments while it reports a pause lost its session")
	}
	ctx := context.Background()
	day := time.Now().Add(-time.Hour)
	got, err := se.sess.PlayedMs(ctx, p.ID, day, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(fetched) * 2000; got < want-100 || got > want+100 {
		t.Errorf("paused client: %d ms for %d segments of 2 s (fetched twice each)", got, fetched)
	}
	if fetched < 15 {
		t.Errorf("only %d segments in 40 s of stream", fetched)
	}
	idle, err := se.sess.PlayedMs(ctx, q.ID, day, time.Now().Add(time.Hour))
	if err != nil || idle > 2000 {
		t.Errorf("client without fetches: %d ms (%v); at most one segment", idle, err)
	}
	// Written by the flush, the same sum comes from the database.
	se.sess.flush(ctx, 0)
	if got2, _ := se.sess.PlayedMs(ctx, p.ID, day, time.Now().Add(time.Hour)); got2 != got {
		t.Errorf("after the flush %d ms, before %d", got2, got)
	}
	stats, err := se.sess.WatchByProfile(ctx, day.UnixMilli(), time.Now().Add(time.Hour).UnixMilli())
	if err != nil || len(stats) != 1 || stats[0].ProfileID != p.ID || stats[0].WatchedMs != got || stats[0].Plays != 1 {
		t.Errorf("statistics = %+v, %v", stats, err)
	}
}

// AK-L-076, AK-L-168, AK-L-318: at the daily limit the playback ends with the existing notice,
// counted from the delivered segments; the next start is refused like a film.
func TestSessionWatchLimitEndsPlayback(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	kid := se.profile("Kind", model.PlaybackLimits{WatchLimitMinutes: 1})
	v := se.mustCreate(se.login(kid), 1)
	// Watch until the session ends: the heartbeat or the playlist fails at the limit.
	deadline := time.Now().Add(15 * time.Second)
	beat := time.Time{}
watch:
	for time.Now().Before(deadline) {
		if time.Since(beat) > 2*time.Second {
			beat = time.Now()
			if _, err := v.beat(true); err != nil {
				break watch
			}
		}
		segs, _, err := v.media()
		if err != nil {
			break watch
		}
		for _, l := range segs {
			if _, err := v.segment(l); err != nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	eventually(t, 5*time.Second, "the session ends at the limit", func() bool { return !se.sess.Alive(v.ls.ID) })
	se.waitEndedBy(v.ls.ID, endedByWatchLimit)
	if _, err := v.beat(true); !errors.Is(err, model.ErrWatchLimit) {
		t.Errorf("heartbeat after the limit: %v", err)
	}
	if _, err := se.create(se.login(kid), 1, nil, model.LiveOutput{}); !errors.Is(err, model.ErrWatchLimit) {
		t.Errorf("start after the limit: %v", err)
	}
	used, _ := se.sess.PlayedMs(context.Background(), kid.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if used < 60_000 || used > 64_000 {
		t.Errorf("watched %d ms at a limit of one minute (± one segment)", used)
	}
}

// AK-L-076, AK-L-080, AK-L-330: a profile on two devices has two sessions with their own holds;
// the stream limit of the profile counts live sessions; a new session of the same device ends the
// open one under the start lock before the limit counts.
func TestSessionDevicesAndStreamLimit(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	se.liveChannel(2, "y", time.Second, livetest.Channel{})
	two := se.profile("Zwei", model.PlaybackLimits{MaxStreams: 2})
	tv, phone := se.login(two), se.login(two)
	a, b := se.mustCreate(tv, 1), se.mustCreate(phone, 1)
	if a.ls.ID == b.ls.ID || se.holds(1) != 2 || se.streams() != 1 {
		t.Fatalf("two devices on one channel: holds %d, streams %d", se.holds(1), se.streams())
	}
	if err := b.tune(2); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "one hold each", func() bool { return se.holds(1) == 1 && se.holds(2) == 1 })
	var sl *model.StreamLimitError
	if _, err := se.create(se.login(two), 1, nil, model.LiveOutput{}); !errors.As(err, &sl) || sl.MaxStreams != 2 {
		t.Fatalf("third stream of the profile: %v", err)
	}
	// The same device again: the old session ends first and the new one is admitted at once.
	c, err := se.create(tv, 2, nil, model.LiveOutput{})
	if err != nil {
		t.Fatalf("new session of the same device: %v", err)
	}
	se.waitEndedBy(a.ls.ID, endedByClient)
	if _, err := a.beat(true); !errors.Is(err, model.ErrLiveSessionGone) {
		t.Errorf("heartbeat of the replaced session: %v", err)
	}
	if p, acc := se.sess.ActiveStreams(two.ID, two.AccountID); p != 2 || acc != 2 {
		t.Errorf("active streams %d %d", p, acc)
	}
	_ = c
}

// AK-L-351, AK-L-268: (a) a session that fetches no segment ends after 15 minutes and frees its
// receiver; (c) a reported pause without session buffer ends it after 60 s; (e) the token is not
// renewed for a channel that was disabled, and the playback ends when it runs out after 12
// hours; the device comes from the sign-in.
func TestSessionEndsOverTime(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	se.liveChannel(2, "y", time.Second, livetest.Channel{})
	se.liveChannel(3, "z", time.Second, livetest.Channel{})
	p := se.profile("A", model.PlaybackLimits{})
	a, b := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(p), 2)
	if dev := se.sess.ActiveSessions(); len(dev) != 2 || dev[0].DeviceID == "" {
		t.Fatalf("sessions = %+v", dev)
	}
	// (a) heartbeats «playing», no segment: ends after 15 minutes.
	for range 17 { // 850 s: not yet 15 minutes
		se.clock.advance(50 * time.Second)
		if _, err := a.beat(true); err != nil {
			t.Fatalf("(a) heartbeat: %v", err)
		}
		if _, err := b.beat(false); err != nil && !errors.Is(err, model.ErrLiveSessionGone) {
			t.Fatalf("(c) heartbeat: %v", err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !se.sess.Alive(a.ls.ID) {
		t.Fatal("(a) ended before 15 minutes")
	}
	se.clock.advance(55 * time.Second)
	eventually(t, 2*time.Second, "(a) idle end", func() bool { return !se.sess.Alive(a.ls.ID) })
	se.waitEndedBy(a.ls.ID, endedByIdle)
	// (c) b reported a pause and fetched nothing: it ended 60 s after the pause.
	se.waitEndedBy(b.ls.ID, endedByPaused)
	eventually(t, 3*time.Second, "(a) the receiver goes after grace", func() bool { return se.holds(1) == 0 })

	// (e) the channel is disabled while it plays: the token is not renewed and ends after 12 h.
	se.sess.mu.Lock()
	se.sess.tm.idle = 24 * time.Hour
	se.sess.mu.Unlock()
	v := se.mustCreate(se.login(p), 3)
	se.res.mu.Lock()
	se.res.chans[3].ch.Visible = false
	se.res.mu.Unlock()
	se.svc.ChannelChanged(3, false)
	for step := time.Duration(0); step < TokenLifetime-time.Minute; step += 50 * time.Second {
		se.clock.advance(50 * time.Second)
		hb, err := v.beat(true)
		if err != nil {
			t.Fatalf("(e) heartbeat at %v: %v", step, err)
		}
		if hb.Token != "" {
			t.Fatal("(e) the token of a disabled channel was renewed")
		}
	}
	if !se.sess.Alive(v.ls.ID) {
		t.Fatal("(e) the playback ended before its token ran out")
	}
	se.clock.advance(2 * time.Minute)
	if _, err := v.beat(true); err != nil && !errors.Is(err, model.ErrLiveSessionGone) {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "(e) the end with the token", func() bool { return !se.sess.Alive(v.ls.ID) })
	se.waitEndedBy(v.ls.ID, endedByExpired)
}

// AK-L-168 and T-29: a live playback is listed among the sessions of the profile and can be ended
// from there; taking the right away ends it within 10 s; a client's own end is idempotent.
func TestSessionEndedByAdministrationAndRevocation(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	p, q := se.profile("A", model.PlaybackLimits{}), se.profile("B", model.PlaybackLimits{})
	a, b := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(q), 1)
	list := se.sess.ActiveSessions()
	if len(list) != 2 || list[0].ChannelID != 1 || list[0].Path != PathOriginal {
		t.Fatalf("active = %+v", list)
	}
	t0 := time.Now()
	if err := se.sess.StopSession(context.Background(), a.ls.ID); err != nil {
		t.Fatal(err)
	}
	if se.sess.Alive(a.ls.ID) || time.Since(t0) > 10*time.Second || se.endedBy(a.ls.ID) != endedByAdmin {
		t.Errorf("stop by the administration: alive %v, ended by %q", se.sess.Alive(a.ls.ID), se.endedBy(a.ls.ID))
	}
	if err := se.sess.StopSession(context.Background(), a.ls.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("second stop: %v", err)
	}
	if err := se.sess.EndSession(context.Background(), a.login, a.ls.ID); err != nil {
		t.Errorf("the client's end of an ended session: %v", err)
	}
	t1 := time.Now()
	se.rights.Revoked(context.Background(), q.AccountID, q.ID)
	if se.sess.Alive(b.ls.ID) || time.Since(t1) > 10*time.Second || se.endedBy(b.ls.ID) != endedByRevoked {
		t.Errorf("revocation: alive %v, ended by %q", se.sess.Alive(b.ls.ID), se.endedBy(b.ls.ID))
	}
	// Another profile's session id is «not found», never «gone» (RT-12).
	if _, err := se.sess.Heartbeat(context.Background(), a.login, b.ls.ID, model.LiveHeartbeatRequest{Playing: true}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("heartbeat on another profile's session: %v", err)
	}
	noRight := a.login
	noRight.Profile.CanLiveTV = false
	if _, err := se.sess.CreateSession(context.Background(), noRight, model.LiveSessionRequest{ChannelID: 1}); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("create without the right: %v", err)
	}
}
