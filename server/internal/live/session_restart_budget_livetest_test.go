//go:build livetest

package live

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The restart budget of a session (04 8.5, 10 6; addendum «Neustart-Budget» of 3 December 2026):
// at most RestartsPer restarts that the viewer causes in RestartWindow, fresh with every tune to
// another channel; handovers of ffmpeg count apart and never wait.

// A switch after two seeks starts the new channel with the whole budget: two seeks there at once,
// the third is braked as before.
func TestRestartBudgetFreshPerChannel(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	mp2 := func(name string) livetest.Channel {
		return livetest.Channel{Loop: synthLoop(t, name, livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second,
			Audio: []byte{livetest.TypeMP2Audio}})}
	}
	te.liveChannel(1, "qe", time.Second, mp2("qe"))
	te.liveChannel(2, "qf", time.Second, mp2("qf"))
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	seeks := func(n int) error {
		b := te.waitBuffer(v, 10*time.Second)
		segs := tspWaitSegments(t, b, 3, 10*time.Second)
		if v.ls.Decision.Path != PathAudioTranscode {
			t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
		}
		for i := range n {
			if _, err := v.seek(segs[i%2].At.Add(30 * time.Millisecond)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := seeks(2); err != nil {
		t.Fatalf("two seeks on channel 1: %v", err)
	}
	if err := v.tune(2); err != nil {
		t.Fatal(err)
	}
	if err := seeks(2); err != nil {
		t.Fatalf("two seeks right after the switch to channel 2: %v, want the whole budget", err)
	}
	var tf *model.LiveTooFastError
	if err := seeks(1); !errors.As(err, &tf) || tf.RetryAfter <= 0 || tf.RetryAfter > RestartWindow {
		t.Fatalf("third seek on channel 2 within 10 s: %v, want 429", err)
	}
}

// Three new sections of the source within a few seconds: each hands ffmpeg over to the next run at
// once (no wait for the 10 s), and the handovers leave the budget of the viewer untouched.
func TestHandoversAreOutsideTheRestartBudget(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	loop := func(name string, audio byte) *livetest.Loop {
		return synthLoop(t, name, livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second, Audio: []byte{audio}})
	}
	mp2, ac3 := loop("a-mp2", livetest.TypeMP2Audio), loop("a-ac3", livetest.TypeAC3)
	te.liveChannel(1, "a", time.Second, livetest.Channel{Loop: mp2})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	ss := te.tuneOf(v).ss
	for i, l := range []*livetest.Loop{ac3, mp2, ac3} {
		starts := te.tc.startsOf(v.ls.ID)
		at := time.Now()
		if err := te.sim.Switch("a", l); err != nil {
			t.Fatal(err)
		}
		for te.tc.startsOf(v.ls.ID) == starts {
			if time.Since(at) > 4*time.Second {
				t.Fatalf("new section %d: no new run within 4 s (GOP 1 s)", i+1)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	ss.mu.Lock()
	handovers, booked := ss.handovers, len(ss.restarts)
	ss.mu.Unlock()
	if handovers < 3 || booked != 0 {
		t.Fatalf("%d handovers, %d restarts booked; want 3 handovers outside the budget", handovers, booked)
	}
	now := te.sess.now()
	for i := range RestartsPer {
		if wait, ok := ss.bookRestart(now, true); !ok {
			t.Fatalf("restart %d of the viewer after the handovers: wait %v", i+1, wait)
		}
	}
	if _, ok := ss.bookRestart(now, true); ok {
		t.Fatal("a third restart of the viewer within 10 s went through: the brake is gone")
	}
}

// A source whose sections flap: HandoversPer handovers in RestartWindow go through, the next one
// ends the tune with live_source_no_picture instead of starting ffmpeg again.
func TestHandoverStormEndsTheTune(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	loop := func(name string, audio byte) *livetest.Loop {
		return synthLoop(t, name, livetest.SynthOptions{GOP: 500 * time.Millisecond, Duration: 2 * time.Second,
			Audio: []byte{audio}})
	}
	mp2, ac3 := loop("a-mp2", livetest.TypeMP2Audio), loop("a-ac3", livetest.TypeAC3)
	te.liveChannel(1, "a", time.Second, livetest.Channel{Loop: mp2})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	tn := te.tuneOf(v)
	failed := func() bool {
		tn.mu.Lock()
		defer tn.mu.Unlock()
		return tn.state == stateFailed
	}
	first := te.tc.startsOf(v.ls.ID)
	begin := time.Now()
	sections := 0
	for !failed() {
		if sections == 3*HandoversPer {
			t.Fatalf("%d new sections in %v, %d runs: the tune never ended", sections, time.Since(begin),
				te.tc.startsOf(v.ls.ID)-first)
		}
		starts := te.tc.startsOf(v.ls.ID)
		if err := te.sim.Switch("a", []*livetest.Loop{ac3, mp2}[sections%2]); err != nil {
			t.Fatal(err)
		}
		sections++
		at := time.Now()
		for te.tc.startsOf(v.ls.ID) == starts && !failed() {
			if time.Since(at) > 4*time.Second {
				t.Fatalf("new section %d: neither a new run nor the end within 4 s", sections)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	tn.mu.Lock()
	code := tn.startErr
	tn.mu.Unlock()
	if runs := te.tc.startsOf(v.ls.ID) - first; sections != HandoversPer+1 || runs != HandoversPer ||
		code != liveStartCode(CodeNoPicture) {
		t.Fatalf("ended after %d sections and %d new runs with %q; want %d sections, %d runs, %s", sections, runs,
			code, HandoversPer+1, HandoversPer, CodeNoPicture)
	}
}
