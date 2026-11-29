//go:build livetest

package live

import (
	"context"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Outputs after the start and the end of many sessions at once, against the simulator (findings
// 1 and 13 of the review of stage 1a).

// qeChannel is Q-E: H.264 with MP2 sound first and AAC second; the browser needs the MP2 track
// transcoded and plays the AAC track as it comes.
func qeChannel(t *testing.T, se *sessEnv) {
	t.Helper()
	se.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
		Audio: []byte{livetest.TypeMP2Audio, livetest.TypeAAC}})})
}

// The 90 s of the start bind the first output only: a changed output that needs a transcode after
// the start window still gets its units and buffers and plays (before, every later output ran on
// the expired start context and failed with live_capacity).
func TestSessionLaterOutputAfterTheStartWindow(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true, timing: func(tm *sessionTiming) { tm.startTotal = 1500 * time.Millisecond }})
	qeChannel(t, se)
	a := se.mustCreate(se.login(se.profile("Wohnzimmer", model.PlaybackLimits{})), 1)
	a.waitSegments(1, 10*time.Second)
	if a.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want %s", a.ls.Decision.Path, PathAudioTranscode)
	}
	aac, mp2 := 1, 0
	if _, err := se.sess.SetOutput(context.Background(), a.login, a.ls.ID, model.LiveOutput{AudioTrack: &aac}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the AAC track plays without ffmpeg", func() bool { return se.tc.runningFor(a.ls.ID) == 0 })
	time.Sleep(se.tm.startTotal) // the start window of the tune is over
	if _, err := se.sess.SetOutput(context.Background(), a.login, a.ls.ID, model.LiveOutput{AudioTrack: &mp2}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the MP2 track is transcoded again", func() bool { return se.tc.runningFor(a.ls.ID) == 1 })
	time.Sleep(200 * time.Millisecond)
	hb, err := a.beat(true)
	if err != nil {
		t.Fatal(err)
	}
	if hb.State != stateLive || hb.StartError != "" {
		t.Fatalf("after the later output: state %s, start error %q", hb.State, hb.StartError)
	}
}

// The shutdown ends the sessions together, not one after the other: each end may wait for its
// ffmpeg (up to 2 s), and twenty sessions would otherwise take 40 s.
func TestSessionShutdownEndsSessionsTogether(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true})
	qeChannel(t, se)
	p := se.profile("Wohnzimmer", model.PlaybackLimits{})
	var vs []*viewer
	for range 4 {
		vs = append(vs, se.mustCreate(se.login(p), 1))
	}
	for _, v := range vs {
		v.waitSegments(1, 10*time.Second)
	}
	if n := se.tc.total(); n != 4 {
		t.Fatalf("%d processes, want 4", n)
	}
	const delay = 400 * time.Millisecond
	se.tc.mu.Lock()
	se.tc.stopDelay = delay
	se.tc.mu.Unlock()
	t0 := time.Now()
	se.sess.Shutdown()
	if d := time.Since(t0); d >= 2*delay {
		t.Errorf("the shutdown of four sessions took %v: one after the other (each stop takes %v)", d, delay)
	}
	eventually(t, 5*time.Second, "no process left", func() bool { return se.tc.total() == 0 })
}
