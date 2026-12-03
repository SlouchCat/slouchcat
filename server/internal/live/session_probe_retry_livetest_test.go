//go:build livetest

package live

import (
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// A run that copies the video analyzes 32 KiB; a sound track that starts later is not in it and
// ffmpeg ends without output (05 5.1 row 7). The pump tries such a run once more with the full
// analysis, with the tables of the stream first.

// probeEnv tunes channel 1 (MP2 sound: the video is copied, the sound converted).
func probeEnv(t *testing.T, fail int) (*tssEnv, *viewer) {
	te := newTssEnv(t, sessOpt{transcode: true})
	te.liveChannel(1, "a", time.Second, livetest.Channel{Loop: synthLoop(t, "a", livetest.SynthOptions{GOP: time.Second,
		Duration: 4 * time.Second, Audio: []byte{livetest.TypeMP2Audio}})})
	te.tc.mu.Lock()
	te.tc.failCopy = fail
	te.tc.mu.Unlock()
	return te, te.mustCreate(te.timeshiftLogin(te.profile("A", model.PlaybackLimits{})), 1)
}

// runs returns the targets of the runs of v and the PID of the first packet each run read.
func (te *tssEnv) runs(v *viewer) ([]transcode.LiveTarget, []uint16) {
	te.tc.mu.Lock()
	defer te.tc.mu.Unlock()
	return append([]transcode.LiveTarget(nil), te.tc.targets[v.ls.ID]...), append([]uint16(nil), te.tc.firsts[v.ls.ID]...)
}

func TestCopyRunTriesAgainWithTheFullProbe(t *testing.T) {
	te, v := probeEnv(t, failSmall)
	v.waitSegments(1, 10*time.Second)
	if v.ls.Decision.Path != PathAudioTranscode {
		t.Fatalf("path %s, want audio_transcode", v.ls.Decision.Path)
	}
	targets, firsts := te.runs(v)
	if len(targets) != 2 || targets[0].FullProbe || !targets[1].FullProbe || !targets[1].VideoCopy {
		t.Fatalf("runs %+v, want a failed one with the small analysis and one with the full", targets)
	}
	if len(firsts) != 2 || firsts[1] != 0 {
		t.Fatalf("first PIDs of the runs %#x, want the second to start with the PAT", firsts)
	}
}

// The same from the session buffer: a seek starts an output at a buffer entry.
func TestCopyRunFromTheBufferTriesAgainWithTheFullProbe(t *testing.T) {
	te, v := probeEnv(t, 0)
	b := te.waitBuffer(v, 10*time.Second)
	segs := tspWaitSegments(t, b, 3, 10*time.Second)
	te.tc.mu.Lock()
	te.tc.failCopy = failSmall
	te.tc.mu.Unlock()
	before, _ := te.runs(v)
	if _, err := v.seek(segs[0].At.Add(30 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "two runs after the seek", func() bool {
		targets, _ := te.runs(v)
		return len(targets) >= len(before)+2
	})
	targets, firsts := te.runs(v)
	n := len(before)
	if targets[n].FullProbe || !targets[n+1].FullProbe {
		t.Fatalf("runs after the seek %+v, want the small analysis, then the full", targets[n:])
	}
	if firsts[n+1] != 0 {
		t.Fatalf("the second try starts with PID %#x, want the PAT", firsts[n+1])
	}
}

// Only one more try: a run that fails also with the full analysis ends the output.
func TestCopyRunTriesAgainOnlyOnce(t *testing.T) {
	te, v := probeEnv(t, failAll)
	eventually(t, 5*time.Second, "two runs", func() bool { return te.tc.startsOf(v.ls.ID) >= 2 })
	time.Sleep(time.Second)
	if targets, _ := te.runs(v); len(targets) != 2 {
		t.Fatalf("%d runs, want the failed one and one more try", len(targets))
	}
}
