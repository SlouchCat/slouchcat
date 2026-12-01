//go:build livetest

package live

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The points of the review of P5 and P6 for the playlist and the seek (concept 28 stage 4,
// review-4-session M-3, L-6, L-7, L-9, L-11) against the simulator.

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

// L-6, 10 10.3: a segment of the buffer whose location does not answer is no 404 (it is still in
// the window): the error says so, the session and the buffer go on, and once the location answers
// again the segments come.
func TestTimeshiftPlaySegmentOfAHangingLocation(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	b := te.waitBuffer(v, 10*time.Second)
	tspWaitSegments(t, b, 8, 10*time.Second)
	l := v.waitList(8, 10*time.Second)
	seg := mustLookup(t, b, l.segs[1].seq)
	// The piece of an old segment becomes a pipe without a writer: reading it hangs.
	piece := filepath.Join(te.folder(v, 1), fmt.Sprintf("%06d.ts", seg.Piece))
	fifo := piece + ".fifo"
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fifo, piece); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := v.fetch(l.segs[1])
	// The API answers it with 503 live_storage_unavailable, never 404 or 500 (review M-2).
	if errors.Is(err, model.ErrNotFound) || !errors.Is(err, timeshift.ErrNotResponding) || !errors.Is(err, model.ErrLiveStorageUnavailable) {
		t.Fatalf("segment on a hanging location after %v: %v", time.Since(start), err)
	}
	if _, err := v.fetch(l.segs[len(l.segs)-1]); !errors.Is(err, timeshift.ErrNotResponding) || !errors.Is(err, model.ErrLiveStorageUnavailable) {
		t.Errorf("another segment while a read hangs: %v", err)
	}
	if !te.sess.Alive(v.ls.ID) || b.Err() != nil {
		t.Fatalf("the session or the buffer ended: %v", b.Err())
	}
	w, err := os.OpenFile(piece, os.O_WRONLY, 0) // the hanging read gets its end
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	_ = os.Remove(piece)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		data, err := v.fetch(l.segs[len(l.segs)-1])
		if err == nil && isPAT(data) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no segment after the location answered again: %v", err)
		}
	}
}

// L-7, 03 DR-12, AK-L-344: a segment of the buffer counts once into the watch time, also when the
// viewer fetches it again or jumps back to it.
func TestTimeshiftPlayWatchTimeOncePerSegment(t *testing.T) {
	te := newTssEnv(t, sessOpt{})
	te.liveChannel(1, "x", time.Second, livetest.Channel{})
	p := te.profile("A", model.PlaybackLimits{})
	v := te.mustCreate(te.timeshiftLogin(p), 1)
	b := te.waitBuffer(v, 10*time.Second)
	l := v.waitList(6, 10*time.Second)
	now := te.clock.now()
	played := func() int64 {
		ms, err := te.sess.PlayedMs(context.Background(), p.ID, now.Add(-time.Hour), now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	base := played()
	for _, i := range []int{2, 2, 3, 2} {
		if _, err := v.fetch(l.segs[i]); err != nil {
			t.Fatal(err)
		}
	}
	want := mustLookup(t, b, l.segs[2].seq).Duration.Milliseconds() + mustLookup(t, b, l.segs[3].seq).Duration.Milliseconds()
	if got := played() - base; got != want {
		t.Errorf("watch time %d ms for two segments of %d ms", got, want)
	}
}

// L-9: a buffer that opens after the playlist listed the ring lists only segments that start after
// the newest listed one; the earlier segments of the buffer answer 404 (no part twice).
func TestTimeshiftPlayEpochBoundary(t *testing.T) {
	te, release := newTspGatedEnv(t, sessOpt{})
	te.liveChannel(1, "x", 2*time.Second, livetest.Channel{Loop: synthLoop(t, "x", livetest.SynthOptions{GOP: 2 * time.Second,
		Duration: 8 * time.Second})})
	v := te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
	v.waitSegments(3, 10*time.Second)
	release()
	var l tspList
	var ring tspSeg
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		got, err := v.list(false)
		if err == nil && len(got.segs) > 0 {
			if got.segs[0].gen >= bufferGenBase {
				l = got
				break
			}
			ring = got.segs[len(got.segs)-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("no list from the buffer (%v):\n%s", err, got.raw)
		}
	}
	tn := te.tuneOf(v)
	tn.src.mu.Lock()
	from := tn.src.from
	tn.src.mu.Unlock()
	b := tn.buf.buffer()
	var hidden []timeshift.Segment
	for _, s := range b.Segments() {
		if !s.At.After(from) {
			hidden = append(hidden, s)
		}
	}
	if len(hidden) == 0 || from.IsZero() {
		t.Fatalf("the buffer holds nothing before the end of the ring list (from %v)", from)
	}
	if l.segs[0].num != ring.num+1 || !l.segs[0].at.After(ring.at) || l.segs[0].seq != hidden[len(hidden)-1].Seq+1 {
		t.Errorf("first of the buffer %+v after the ring %+v, hidden up to %d", l.segs[0], ring, hidden[len(hidden)-1].Seq)
	}
	for _, s := range hidden {
		if _, err := v.segment(listed{gen: bufferGenBase + 1, seq: s.Seq}); !errors.Is(err, model.ErrNotFound) {
			t.Errorf("hidden segment %d: %v", s.Seq, err)
		}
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
