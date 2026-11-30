//go:build livetest

package live

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The points of the review of P5 and P6 for the playlist and the seek (concept 28 stage 4,
// review-4-session) against the simulator.

// M-3, 10 4 «Ein Qualitäts- oder Spurwechsel ändert die Rückspulgrenze nicht», AK-L-126: a change
// of the sound track from a transcode to the original lists the whole window of the buffer again,
// from its rewind limit, with numbers after the last listed one.
func TestTimeshiftPlayTranscodeToOriginalKeepsTheLimit(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "two", time.Second, livetest.Channel{Loop: synthLoop(t, "two", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeAAC, livetest.TypeMP2Audio}})})
	mp2 := 1
	v, err := te.create(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1, nil, model.LiveOutput{AudioTrack: &mp2})
	if err != nil {
		t.Fatal(err)
	}
	b := te.waitBuffer(v, 10*time.Second)
	v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	tspWaitSegments(t, b, 6, 10*time.Second)
	before, err := v.list(false)
	if err != nil || len(before.segs) == 0 || before.segs[0].gen >= bufferGenBase {
		t.Fatalf("list of the transcode: %v\n%s", err, before.raw)
	}
	last := before.segs[len(before.segs)-1]
	aac := 0
	if _, err := te.sess.SetOutput(context.Background(), v.login, v.ls.ID, model.LiveOutput{AudioTrack: &aac}); err != nil {
		t.Fatal(err)
	}
	l := v.waitList(1, 10*time.Second)
	limit := b.WindowStart()
	if !l.segs[0].at.Equal(limit.Truncate(time.Millisecond)) || l.segs[0].num <= last.num || l.disc <= before.lastDisc() {
		t.Errorf("list of the original from %v (number %d, disc %d), rewind limit %v, transcode listed up to %d (disc %d)",
			l.segs[0].at, l.segs[0].num, l.disc, limit, last.num, before.lastDisc())
	}
	if data, err := v.fetch(l.segs[0]); err != nil || !isPAT(data) {
		t.Errorf("first segment of the window after the change: %v", err)
	}
	hb := te.beatUntil(v, true, 5*time.Second, func(hb model.LiveHeartbeat) bool { return !hb.WindowStart.IsZero() })
	if !hb.WindowStart.Equal(limit) {
		t.Errorf("heartbeat windowStart %v, rewind limit %v", hb.WindowStart, limit)
	}
}

// L-11: after a seek with a transcode the playlist starts at the first segment of the new output
// until the client fetches (the output runs at most three segments ahead), and its EXT-X-START is
// the startPosition of the answer.
func TestTimeshiftPlaySeekTranscodeStartStable(t *testing.T) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "qe", time.Second, livetest.Channel{Loop: synthLoop(t, "qe", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	v.waitSegments(1, 10*time.Second)
	segs := tspWaitSegments(t, b, 8, 10*time.Second)
	ls, err := v.seek(segs[1].At.Add(30 * time.Millisecond))
	if err != nil || ls.StartPosition <= 0 {
		t.Fatalf("seek: %v %v", ls.StartPosition, err)
	}
	tn := te.tuneOf(v)
	tn.mu.Lock()
	out := tn.out
	tn.mu.Unlock()
	time.Sleep(time.Second) // the client is slow: the output must not move the list on
	first := out.seg.Segments()
	l, err := v.list(false)
	if err != nil || len(l.segs) == 0 || len(first) == 0 {
		t.Fatalf("list after the seek: %v\n%s", err, l.raw)
	}
	if l.segs[0].gen != first[0].Gen || l.segs[0].seq != first[0].Seq || len(l.segs) > aheadSegments ||
		!l.hasSt || math.Abs(l.start-ls.StartPosition) > 1e-3 {
		t.Errorf("list after the seek (start %.3f, answer %.3f):\n%s", l.start, ls.StartPosition, l.raw)
	}
}
