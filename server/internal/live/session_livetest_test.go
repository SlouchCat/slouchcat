//go:build livetest

package live

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The live sessions of stage 1a against the simulator (concept 28, 17-test-und-abnahme 8.1; the
// AK-L of work package P8 and the end-to-end parts P7 left open: AK-L-002 «one connection»,
// AK-L-068 byte-equal segments, AK-L-072 the sound of the segment).

// AK-L-068: the direct path runs no ffmpeg; the video packets of the segments are byte for byte
// those of the ring; segments start at keyframes with PAT and PMT; the answer names «original».
func TestSessionDirectPathByteEqual(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true})
	se.liveChannel(1, "qb", time.Second, livetest.Channel{})
	p := se.profile("Wohnzimmer", model.PlaybackLimits{})
	for _, caps := range []*model.PlaybackCapabilities{nil, {Video: []string{"h264", "hevc"}, Audio: []string{"aac", "ac3"}, HLS: "mse"}} {
		v, err := se.create(se.login(p), 1, caps, model.LiveOutput{})
		if err != nil {
			t.Fatal(err)
		}
		if v.ls.Decision.Path != PathOriginal || v.ls.Tune != 1 || v.ls.Token == "" {
			t.Fatalf("answer = %+v", v.ls)
		}
		segs := v.waitSegments(2, 10*time.Second)
		_, tn := se.sess.current(v.ls.ID, 1)
		tn.mu.Lock()
		out := tn.out
		tn.mu.Unlock()
		for _, l := range segs {
			data, err := v.segment(l)
			if err != nil {
				t.Fatal(err)
			}
			seg, ok := out.seg.Lookup(l.gen, l.seq)
			if !ok {
				t.Fatalf("segment %d not in the index", l.seq)
			}
			ring := make([]byte, seg.End-seg.Start)
			for pos := seg.Start; pos < seg.End; {
				n, err := out.seg.Hub().ReadAt(pos, ring[pos-seg.Start:])
				if err != nil {
					t.Fatal(err)
				}
				pos += int64(n)
			}
			if !bytes.Equal(data[len(seg.Tables):], ring) {
				t.Errorf("segment %d is not the ring byte for byte", l.seq)
			}
			if p := mpegts.PID(data); p != mpegts.PATPID {
				t.Errorf("segment %d starts with PID %#x, not the PAT", l.seq, p)
			}
			h, err := mpegts.ParseHeader(data[len(seg.Tables):])
			if err != nil || h.PID != livetest.SynthVideoPID || !h.RandomAccess {
				t.Errorf("segment %d does not start at a keyframe: %+v %v", l.seq, h, err)
			}
		}
		if n := se.tc.total(); n != 0 {
			t.Errorf("%d ffmpeg processes on the direct path", n)
		}
		if err := se.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// AK-L-002 (the session part; the encode is AK-L-002 in package transcode): every session that
// needs a transcode gets its own process, a direct session none, two sessions with the same
// limits share nothing; the simulator sees one connection for all four; a choice in A changes
// nothing in C and D.
func TestSessionTranscodePerSession(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true})
	// Q-E: H.264 with MP2 sound: the browser needs the sound transcoded, Media3 plays it.
	se.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
		Audio: []byte{livetest.TypeMP2Audio, livetest.TypeAAC}})})
	p := se.profile("Wohnzimmer", model.PlaybackLimits{})
	limited := se.profile("Klein", model.PlaybackLimits{MaxHeight: 360})
	media3 := &model.PlaybackCapabilities{Video: []string{"h264"}, Audio: []string{"aac", "mp2"}, HLS: "mse"}
	a := se.mustCreate(se.login(p), 1)
	appLogin := se.login(p)
	appLogin.Kind = model.SessionApp
	b, err := se.create(appLogin, 1, media3, model.LiveOutput{})
	if err != nil {
		t.Fatal(err)
	}
	c := se.mustCreate(se.login(limited), 1)
	d := se.mustCreate(se.login(p), 1)
	for _, v := range []*viewer{a, b, c, d} {
		v.waitSegments(1, 10*time.Second)
	}
	if a.ls.Decision.Path != PathAudioTranscode || b.ls.Decision.Path != PathOriginal || d.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("paths: a %s b %s d %s", a.ls.Decision.Path, b.ls.Decision.Path, d.ls.Decision.Path)
	}
	for _, v := range []*viewer{a, c, d} {
		if n := se.tc.runningFor(v.ls.ID); n != 1 {
			t.Errorf("session %s runs %d processes, want 1", v.ls.ID, n)
		}
	}
	if n := se.tc.runningFor(b.ls.ID); n != 0 {
		t.Errorf("the direct session runs %d processes", n)
	}
	if n := se.tc.total(); n != 3 {
		t.Errorf("processes = %d, want 3", n)
	}
	if acc := se.sim.TCP().Accepted; acc != 1 {
		t.Errorf("connections to the simulator = %d, want 1", acc)
	}
	if h := se.holds(1); h != 4 {
		t.Errorf("holds = %d, want 4", h)
	}
	// A picks the second audio track: a new output of A only.
	cStarts, dStarts := se.tc.startsOf(c.ls.ID), se.tc.startsOf(d.ls.ID)
	two := 1
	if _, err := se.sess.SetOutput(context.Background(), a.login, a.ls.ID, model.LiveOutput{AudioTrack: &two}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "A on the AAC track runs the original", func() bool { return se.tc.runningFor(a.ls.ID) == 0 })
	if se.tc.startsOf(c.ls.ID) != cStarts || se.tc.startsOf(d.ls.ID) != dStarts {
		t.Error("the choice of A restarted C or D")
	}
	segs := a.waitSegments(1, 10*time.Second)
	data, err := a.segment(segs[len(segs)-1])
	if err != nil {
		t.Fatal(err)
	}
	if pids := pidsOf(data); pids[livetest.SynthAudioPID] != 0 || pids[livetest.SynthAudioPID+1] == 0 {
		t.Errorf("A after the choice: PIDs %v", pids)
	}
}

// synthLoop builds a synthetic loop.
func synthLoop(t *testing.T, name string, o livetest.SynthOptions) *livetest.Loop {
	t.Helper()
	l, err := livetest.ParseLoop(name, livetest.Synthetic(o))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// AK-L-072: the audio track is chosen by leaving the other PIDs out, on the direct path without
// ffmpeg; the choice of one viewer changes nothing for another.
func TestSessionAudioTrackByDroppingPIDs(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true})
	se.liveChannel(1, "qi", time.Second, livetest.Channel{Loop: synthLoop(t, "qi", livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
		Audio: []byte{livetest.TypeAAC, livetest.TypeAAC, livetest.TypeAAC}})})
	p := se.profile("Wohnzimmer", model.PlaybackLimits{})
	one, two := 1, 2
	a, err := se.create(se.login(p), 1, nil, model.LiveOutput{AudioTrack: &one})
	if err != nil {
		t.Fatal(err)
	}
	b, err := se.create(se.login(p), 1, nil, model.LiveOutput{AudioTrack: &two})
	if err != nil {
		t.Fatal(err)
	}
	fb := b.follow()
	check := func(v *viewer, want uint16) {
		t.Helper()
		segs := v.waitSegments(1, 10*time.Second)
		data, err := v.segment(segs[len(segs)-1])
		if err != nil {
			t.Fatal(err)
		}
		pids := pidsOf(data)
		for pid := uint16(livetest.SynthAudioPID); pid < livetest.SynthAudioPID+3; pid++ {
			if (pids[pid] > 0) != (pid == want) {
				t.Errorf("session %s: PID %#x has %d packets (want only %#x)", v.ls.ID, pid, pids[pid], want)
			}
		}
		if len(v.ls.Audio) != 3 || len(v.ls.Subtitles) != 0 {
			t.Errorf("tracks = %+v / %+v", v.ls.Audio, v.ls.Subtitles)
		}
	}
	check(a, livetest.SynthAudioPID+1)
	check(b, livetest.SynthAudioPID+2)
	zero := 0
	if _, err := se.sess.SetOutput(context.Background(), a.login, a.ls.ID, model.LiveOutput{AudioTrack: &zero}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "A on track 1", func() bool {
		segs, _, err := a.media()
		if err != nil || len(segs) == 0 {
			return false
		}
		data, err := a.segment(segs[len(segs)-1])
		return err == nil && pidsOf(data)[livetest.SynthAudioPID] > 0
	})
	time.Sleep(time.Second)
	seqs, errs, _ := fb.end()
	if len(errs) > 0 || len(seqs) < 3 {
		t.Errorf("B while A chose: %d segments, errors %v", len(seqs), errs)
	}
	if se.tc.total() != 0 {
		t.Error("the track choice ran ffmpeg")
	}
	three := 3
	var verr *model.ValidationError
	if _, err := se.sess.SetOutput(context.Background(), a.login, a.ls.ID, model.LiveOutput{AudioTrack: &three}); !errors.As(err, &verr) {
		t.Errorf("a track the channel has not: %v", err)
	}
}

// AK-L-001: twenty profiles watch one channel: one connection, one stream with twenty holds,
// every list has a segment within 10 s, and the first segments show the same pictures.
func TestSessionTwentyViewersOneStream(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "qb", time.Second, livetest.Channel{})
	logins := make([]model.Session, 20)
	for i := range logins {
		logins[i] = se.login(se.profile("Profil "+string(rune('A'+i)), model.PlaybackLimits{}))
	}
	run := func(parallel bool) {
		t.Helper()
		viewers := make([]*viewer, 20)
		var wg sync.WaitGroup
		var mu sync.Mutex
		var first, last time.Time
		for i := range viewers {
			fn := func() {
				at := time.Now()
				mu.Lock()
				if first.IsZero() || at.Before(first) {
					first = at
				}
				if at.After(last) {
					last = at
				}
				mu.Unlock()
				v, err := se.create(logins[i], 1, nil, model.LiveOutput{})
				mu.Lock()
				if done := time.Now(); done.After(last) {
					last = done
				}
				mu.Unlock()
				if err != nil {
					t.Errorf("viewer %d: %v", i, err)
					return
				}
				viewers[i] = v
			}
			if parallel {
				wg.Go(fn)
			} else {
				fn()
			}
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
		var firstPTS []int64
		var hubs []*hub.Hub
		for _, v := range viewers {
			segs := v.waitSegments(1, 10*time.Second)
			_, tn := se.sess.current(v.ls.ID, v.ls.Tune)
			tn.mu.Lock()
			seg, _ := tn.out.seg.Lookup(segs[0].gen, segs[0].seq)
			hubs = append(hubs, tn.out.seg.Hub())
			tn.mu.Unlock()
			firstPTS = append(firstPTS, seg.PTS)
		}
		for _, h := range hubs {
			if h != hubs[0] {
				t.Fatal("the viewers read different rings")
			}
		}
		if h := se.holds(1); h != 20 || se.streams() != 1 {
			t.Errorf("holds %d, streams %d; want 20 and 1", h, se.streams())
		}
		lo, hi := firstPTS[0], firstPTS[0]
		for _, p := range firstPTS {
			lo, hi = min(lo, p), max(hi, p)
		}
		// Within one segment (2 GOPs of 1 s) of each other, plus the stream time the simulator ran
		// while the starts were made (it runs ten times faster than the wall clock).
		allow := 2*mpegts.ClockRate + int64(last.Sub(first).Seconds()*sessSpeed*mpegts.ClockRate) + mpegts.ClockRate/2
		if hi-lo > allow {
			t.Errorf("first segments spread over %d ticks (allowed %d): not the same pictures", hi-lo, allow)
		}
		for _, v := range viewers {
			if err := se.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(true)
	run(false) // the stream is in grace between the runs, so still one connection
	if tcp := se.sim.TCP(); tcp.Accepted != 1 {
		t.Errorf("connections = %d, want 1", tcp.Accepted)
	}
}

// AK-L-003: switching of one viewer does not touch the others on the channel: their media
// sequence rises without a jump, no error, one connection to the channel all the time.
func TestSessionSwitchingDoesNotDisturbOthers(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	se.liveChannel(2, "y", time.Second, livetest.Channel{})
	se.liveChannel(3, "z", time.Second, livetest.Channel{})
	p := se.profile("A", model.PlaybackLimits{})
	q := se.profile("C", model.PlaybackLimits{})
	a, b := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(p), 1)
	a.waitSegments(1, 10*time.Second)
	b.waitSegments(1, 10*time.Second)
	fa, fb := a.follow(), b.follow()
	c := se.mustCreate(se.login(q), 2)
	before := se.sim.ChannelStats("x").Requests
	for i := range 10 {
		time.Sleep(1050 * time.Millisecond) // one a second (04 8.5)
		if err := c.tune(int64(1 + (i+1)%3)); err != nil {
			t.Fatalf("switch %d: %v", i, err)
		}
	}
	for _, f := range []*follower{fa, fb} {
		seqs, errs, maxWait := f.end()
		if len(errs) > 0 {
			t.Errorf("errors: %v", errs)
		}
		if len(seqs) < 20 {
			t.Errorf("only %d segments in 10 s", len(seqs))
		}
		// 1.5 times the target duration of 2 s stream time, at ten times the speed.
		if limit := 3 * time.Second / sessSpeed * 2; maxWait > limit {
			t.Errorf("largest gap between two segments %v > %v", maxWait, limit)
		}
	}
	if got := se.sim.ChannelStats("x").Requests; got != before {
		t.Errorf("channel x had %d new connections", got-before)
	}
}

// AK-L-004: a viewer who stops and one who goes away leave the others alone: holds 3, 2, 1, the
// connection stays open, the remaining viewer sees no gap.
func TestSessionLeavingViewersLeaveTheStream(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	p := se.profile("A", model.PlaybackLimits{})
	v1, v2, v3 := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(p), 1), se.mustCreate(se.login(p), 1)
	v3.waitSegments(1, 10*time.Second)
	f3 := v3.follow()
	if h := se.holds(1); h != 3 {
		t.Fatalf("holds = %d", h)
	}
	if err := se.sess.EndSession(context.Background(), v1.login, v1.ls.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "two holds", func() bool { return se.holds(1) == 2 })
	// v2 sends no heartbeat any more: after 60 s it ends; v3 sends its heartbeat.
	se.clock.advance(HeartbeatTimeout - 5*time.Second)
	if _, err := v3.beat(true); err != nil {
		t.Fatal(err)
	}
	se.clock.advance(10 * time.Second)
	eventually(t, 2*time.Second, "one hold", func() bool { return se.holds(1) == 1 })
	eventually(t, 2*time.Second, "v2 ended by expired", func() bool { return se.endedBy(v2.ls.ID) == endedByExpired })
	time.Sleep(500 * time.Millisecond)
	seqs, errs, _ := f3.end()
	if len(errs) > 0 || len(seqs) < 3 {
		t.Errorf("v3: %d segments, errors %v", len(seqs), errs)
	}
	if tcp := se.sim.TCP(); tcp.Accepted != 1 || tcp.Open != 1 {
		t.Errorf("connections %+v", tcp)
	}
	if st := se.state(1); st != StateRunning {
		t.Errorf("stream state %q", st)
	}
	if err := se.sess.EndSession(context.Background(), v3.login, v3.ls.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "grace after the last viewer", func() bool { return se.state(1) == StateGrace })
}

// AK-L-028, AK-L-264: every bad token is the same 404; a client that only fetches segments loses
// its session after 60 s; a token lives 12 hours, from 11 hours on the heartbeat hands out a new
// one; segment requests prolong nothing.
func TestSessionTokens(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "x", time.Second, livetest.Channel{})
	se.liveChannel(2, "y", time.Second, livetest.Channel{})
	p := se.profile("A", model.PlaybackLimits{})
	v, w := se.mustCreate(se.login(p), 1), se.mustCreate(se.login(p), 1)
	v.waitSegments(1, 10*time.Second)
	ctx := context.Background()
	check := func(name, id string, tune int, token string) {
		t.Helper()
		for _, pl := range []bool{true, false} {
			if _, err := se.sess.AuthorizePlay(ctx, id, tune, token, pl); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("%s (playlist %v): %v", name, pl, err)
			}
		}
	}
	forged := []byte(v.ls.Token)
	forged[len(forged)-2] ^= 1
	expired, _ := signToken(se.sess.key, v.ls.ID, 1, se.clock.now().Add(-TokenLifetime-time.Second))
	foreignKey, _ := signToken([]byte("another-key-of-another-server!!!"), v.ls.ID, 1, se.clock.now())
	check("no token", v.ls.ID, 1, "")
	check("forged", v.ls.ID, 1, string(forged))
	check("expired", v.ls.ID, 1, expired)
	check("another key", v.ls.ID, 1, foreignKey)
	check("token of another session", v.ls.ID, 1, w.ls.Token)
	check("another tune in the path", v.ls.ID, 2, v.ls.Token)
	old := v.ls
	if err := v.tune(2); err != nil {
		t.Fatal(err)
	}
	check("token of the previous tune", old.ID, old.Tune, old.Token)
	if _, err := v.grant(true); err != nil {
		t.Fatalf("current token: %v", err)
	}
	// After logout the next playlist request (check at most 30 s old) answers 404.
	se.exec(`UPDATE sessions SET revoked_at = 1 WHERE id = ?`, w.login.ID)
	se.clock.advance(RecheckAge + time.Second)
	check("after logout", w.ls.ID, w.ls.Tune, w.ls.Token)
	se.waitEndedBy(w.ls.ID, endedByLogout)
	// Segments only, no heartbeat: the session ends 60 s after the last heartbeat.
	segs := v.waitSegments(1, 10*time.Second)
	if _, err := v.beat(true); err != nil {
		t.Fatal(err)
	}
	se.clock.advance(HeartbeatTimeout - 2*time.Second)
	if _, err := v.segment(segs[len(segs)-1]); err != nil {
		t.Fatalf("segment before the timeout: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if !se.sess.Alive(v.ls.ID) {
		t.Fatal("the session ended before 60 s")
	}
	se.clock.advance(4 * time.Second)
	eventually(t, 2*time.Second, "end 60 s after the heartbeat", func() bool { return !se.sess.Alive(v.ls.ID) })
	if _, err := v.beat(true); !errors.Is(err, model.ErrLiveSessionGone) {
		t.Errorf("heartbeat after the end: %v", err)
	}

	// 12 hours: the heartbeat renews the token from 11 hours on.
	u := se.mustCreate(se.login(p), 1)
	keepAlive := func(d time.Duration) (token string) {
		for step := time.Duration(0); step < d; step += 50 * time.Second {
			se.clock.advance(50 * time.Second)
			hb, err := u.beat(true)
			if err != nil {
				t.Fatalf("heartbeat: %v", err)
			}
			if hb.Token != "" {
				token = hb.Token
			}
			// a segment now and then keeps the session from ending as idle
			if segs, _, err := u.media(); err == nil && len(segs) > 0 {
				_, _ = u.segment(segs[len(segs)-1])
			}
		}
		return token
	}
	se.sess.mu.Lock()
	se.sess.tm.idle = 24 * time.Hour // the idle end is not what this part tests
	se.sess.mu.Unlock()
	if tok := keepAlive(TokenRenewAfter - 100*time.Second); tok != "" {
		t.Fatal("a new token before 11 hours")
	}
	tok := keepAlive(150 * time.Second)
	if tok == "" || tok == u.ls.Token {
		t.Fatalf("no new token after 11 hours: %q", tok)
	}
	hb := model.LiveHeartbeat{Token: tok}
	if _, err := se.sess.AuthorizePlay(ctx, u.ls.ID, u.ls.Tune, hb.Token, true); err != nil {
		t.Errorf("new token: %v", err)
	}
}
