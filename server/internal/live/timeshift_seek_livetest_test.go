//go:build livetest

package live

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// seekLiveSession (concept 28 stage 4, P6; 05 4.5, 10 6 and 12; 17 AK-L-121, AK-L-122, the seek
// part of AK-L-126) against the simulator.

// cum is the place of segment i of a list in seconds from its start.
func (l tspList) cum(i int) float64 {
	var d time.Duration
	for _, s := range l.segs[:i] {
		d += s.dur
	}
	return d.Seconds()
}

// segmentAt is the index of the segment of a list at place pos in seconds.
func (l tspList) segmentAt(pos float64) int {
	for i := range l.segs {
		if pos < l.cum(i+1)-1e-6 {
			return i
		}
	}
	return len(l.segs) - 1
}

// AK-L-121 and AK-L-122 on the direct path: a seek is a new start position in the same list, in
// the segment that holds the time, without a process; before the window it is the start of the
// list, after the live edge the newest segment; EXT-X-START names the same place.
func TestTimeshiftPlaySeekDirect(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	te.waitBuffer(v, 10*time.Second)
	l := v.waitList(10, 10*time.Second)
	target := l.segs[3].at.Add(50 * time.Millisecond)
	ls, err := v.seek(target)
	if err != nil {
		t.Fatal(err)
	}
	if ls.ID != v.ls.ID || ls.Tune != v.ls.Tune || ls.Token != v.ls.Token || ls.Timeshift == nil || !ls.Timeshift.Enabled {
		t.Errorf("answer of the seek: %+v", ls)
	}
	after, _ := v.list(false)
	if i := after.segmentAt(ls.StartPosition); after.segs[i].num != l.segs[3].num || math.Abs(after.start-ls.StartPosition) > 1e-3 {
		t.Errorf("start %.3f is in segment %d (EXT-X-START %.3f), want %d", ls.StartPosition, after.segs[i].num, after.start, l.segs[3].num)
	}
	if ls, err := v.seek(time.Unix(0, 0)); err != nil || ls.StartPosition != 0 {
		t.Errorf("before the window: %v %v", ls.StartPosition, err)
	}
	before, _ := v.list(false)
	ls, err = v.seek(time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	after, _ = v.list(false)
	if i := after.segmentAt(ls.StartPosition); after.segs[i].num < before.segs[len(before.segs)-1].num || math.Abs(ls.StartPosition-after.cum(i)) > 1e-3 {
		t.Errorf("after the live edge: start %.3f in segment %d at %.3f, newest before %d", ls.StartPosition, after.segs[i].num, after.cum(i), before.segs[len(before.segs)-1].num)
	}
}

// 12 9.3 order and AK-L-011 (seek part): another profile, an unknown session and a profile without
// «Timeshift» are the same 404; the own ended session is 410.
func TestTimeshiftPlaySeekRefused(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	pa := te.profile("A", model.PlaybackLimits{})
	a := te.mustCreate(te.timeshiftLogin(pa), 1)
	te.waitBuffer(a, 10*time.Second)
	b := te.timeshiftLogin(te.profile("B", model.PlaybackLimits{}))
	plain := te.mustCreate(te.login(te.profile("C", model.PlaybackLimits{})), 1)
	plain.waitSegments(1, 10*time.Second)
	now := time.Now()
	for name, call := range map[string]func() error{
		"other profile": func() error { _, err := te.sess.Seek(context.Background(), b, a.ls.ID, now); return err },
		"unknown": func() error {
			_, err := te.sess.Seek(context.Background(), a.login, "01J9FAKE00000000000000000X", now)
			return err
		},
		"no right": func() error {
			l := a.login
			l.Profile.CanLiveTimeshift = false
			_, err := te.sess.Seek(context.Background(), l, a.ls.ID, now)
			return err
		},
		"no buffer": func() error { _, err := plain.seek(now); return err },
	} {
		if err := call(); err != model.ErrNotFound { //nolint:errorlint // the same error, not one that wraps it
			t.Errorf("%s: %v, want the same 404", name, err)
		}
	}
	if err := te.sess.EndSession(context.Background(), a.login, a.ls.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.seek(now); !errors.Is(err, model.ErrLiveSessionGone) {
		t.Errorf("own ended session: %v", err)
	}
}

// 10 6, W-1, AK-L-121 and AK-L-126 (server part): with a transcode a seek starts ffmpeg at the
// buffer entry (a new output generation, the list holds only the new one), the tune is shifted
// while it reads behind the live edge and live after a seek to the edge; the third seek in 10 s is
// 429 with the time to wait.
func TestTimeshiftPlaySeekTranscode(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	old := v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	segs := tspWaitSegments(t, b, 8, 10*time.Second)
	starts := te.tc.startsOf(v.ls.ID)
	ls, err := v.seek(segs[1].At.Add(30 * time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if te.tc.startsOf(v.ls.ID) != starts+1 || ls.StartPosition <= 0 || ls.StartPosition >= segs[1].Duration.Seconds() {
		t.Errorf("seek: %d new runs, start %.3f", te.tc.startsOf(v.ls.ID)-starts, ls.StartPosition)
	}
	tn := te.tuneOf(v)
	tn.mu.Lock()
	src := tn.out.src
	tn.mu.Unlock()
	if src == nil {
		t.Fatal("the output does not read the buffer")
	}
	l, _, err := v.media()
	if err != nil || len(l) == 0 || l[0].gen <= old[len(old)-1].gen {
		t.Errorf("list after the seek: %+v (before %+v) %v", l, old, err)
	}
	te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == model.LiveStateShifted })
	te.clock.advance(RestartWindow + time.Second)
	if _, err := v.seek(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return hb.State == stateLive })
	if _, err := v.seek(segs[0].At); err != nil {
		t.Fatal(err)
	}
	var tf *model.LiveTooFastError
	if _, err := v.seek(segs[0].At); !errors.As(err, &tf) || tf.RetryAfter <= 0 || tf.RetryAfter > RestartWindow {
		t.Errorf("third seek in 10 s: %v", err)
	}
}

// AK-L-126 (server part), 10 4 «Ein Qualitäts- oder Spurwechsel ändert die Rückspulgrenze nicht»: a
// new output generation of the tune keeps its buffer, its rewind limit and the numbers of its list.
func TestTimeshiftPlayOutputKeepsTheLimit(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	l := v.waitList(3, 10*time.Second)
	limit := b.WindowStart()
	tn := te.tuneOf(v)
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	track := 0
	if _, err := te.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{AudioTrack: &track}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		tn.mu.Lock()
		changed := tn.out != out
		tn.mu.Unlock()
		if changed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no new output generation")
		}
	}
	hb := te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return !hb.WindowStart.IsZero() })
	after, err := v.list(false)
	if err != nil || tn.buf.buffer() != b || !b.WindowStart().Equal(limit) || !hb.WindowStart.Equal(limit) ||
		len(after.segs) == 0 || after.segs[0].num != l.segs[0].num || after.segs[0].gen != l.segs[0].gen {
		t.Errorf("after the change: buffer kept %v, limit %v (was %v, heartbeat %v), list %+v (was %+v) %v",
			tn.buf.buffer() == b, b.WindowStart(), limit, hb.WindowStart, after.segs, l.segs, err)
	}
}
