package dvr_test

import (
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/dvr/dvrtest"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// gop is the GOP of the generator in these tests (2 s, its default).
const gop = 2 * time.Second

// within reports whether got lies in [want, want+slack].
func within(got, want time.Time, slack time.Duration) bool {
	return !got.Before(want) && !got.After(want.Add(slack))
}

// AK-L-079 (recording part), T-6: a jump of the source's clock is a discontinuity in the same
// part, with its record in the index and a discontinuity in the playlist; no gap.
func TestDvrWriterDiscontinuitySamePart(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(10 * time.Second)
	r.g.Jump(mpegts.Ticks(time.Hour)) // an advertisement with its own clock
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	if res.Parts != 1 || res.Gaps != 0 {
		t.Fatalf("result %+v, want one part and no gap", res)
	}
	var discs int
	for _, e := range r.index(dvwRecA, 1) {
		if e.Kind == dvr.EntryDiscontinuity {
			discs++
		}
	}
	if discs != 1 {
		t.Fatalf("%d discontinuities in the index, want 1", discs)
	}
	l := r.list(dvwRecA)
	var marked int
	for _, s := range l.Segments {
		if s.Discontinuity {
			marked++
		}
		if s.Duration <= 0 || s.Duration > time.Minute {
			t.Fatalf("segment %+v: its time runs across the jump", s)
		}
	}
	if marked != 1 {
		t.Fatalf("%d segments with a discontinuity, want 1", marked)
	}
}

// AK-L-079, AK-L-027 (e): changed picture parameters start a new part, without a gap and
// without an end of the recording.
func TestDvrWriterNewSectionNewPart(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(8 * time.Second)
	r.g.SetSize(1920, 1080)
	r.write(8 * time.Second)
	r.settle(w)
	res := r.stop(w)
	if res.Parts != 2 || res.Gaps != 0 || len(r.gaps(dvwRecA)) != 0 {
		t.Fatalf("result %+v, gaps %+v: want two parts, no gap", res, r.gaps(dvwRecA))
	}
	parts := r.parts(dvwRecA)
	if len(parts) != 2 || parts[0].State != dvr.PartClosed || parts[1].State != dvr.PartClosed ||
		parts[1].StartedAt < parts[0].EndedAt.Int64 {
		t.Fatalf("parts %+v", parts)
	}
	for seq := 1; seq <= 2; seq++ {
		if b := r.partFile(dvwRecA, seq); mpegts.PID(b) != mpegts.PATPID {
			t.Fatalf("part %d starts without the tables", seq)
		}
	}
	l := r.list(dvwRecA)
	var marked int
	for _, s := range l.Segments {
		if s.Discontinuity {
			marked++
			if s.Part != 2 {
				t.Fatalf("the discontinuity is at part %d", s.Part)
			}
		}
	}
	if marked != 1 {
		t.Fatalf("%d discontinuities in the list, want one at the part boundary", marked)
	}
}

// AK-L-027 (a), LTV-020.12: the source breaks off for 12 s and the same source comes back: a gap
// «Quelle unterbrochen» with its time, the same part with a discontinuity.
func TestDvrWriterOutageGap(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(10 * time.Second)
	r.settle(w)
	cut := r.now
	r.st.Send(dvr.Event{Kind: dvr.EventOutage, At: cut, Reason: dvr.GapSourceInterrupted})
	// The gap row and the state are two statements: wait for both.
	dvwWait(t, "the gap to open", func() bool {
		return len(r.gaps(dvwRecA)) == 1 && r.state(dvwRecA) == dvr.StateRecordingGap
	})
	r.pass(12 * time.Second)
	r.g.Jump(mpegts.Ticks(12 * time.Second))
	back := r.now
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts != 1 || len(g) != 1 || g[0].reason != string(dvr.GapSourceInterrupted) || !g[0].from.Equal(cut) ||
		!within(g[0].to, back, gop+time.Second) || g[0].after != 1 {
		t.Fatalf("result %+v, gaps %+v; cut %v, back %v", res, g, cut, back)
	}
	if s := r.state(dvwRecA); s != dvr.StateRecording {
		t.Fatalf("state %s after the outage", s)
	}
}

// AK-L-027 (f), LTV-020.14: a switch to a fallback starts a new part; the time without data is a
// gap «Quelle gewechselt».
func TestDvrWriterSwitchNewPart(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(8 * time.Second)
	r.settle(w)
	at := r.now
	r.st.Send(dvr.Event{Kind: dvr.EventSwitched, At: at})
	dvwWait(t, "the gap to open", func() bool { return len(r.gaps(dvwRecA)) == 1 })
	r.pass(3 * time.Second)
	r.g.Jump(mpegts.Ticks(3 * time.Second))
	back := r.now
	r.write(8 * time.Second)
	r.settle(w)
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts != 2 || len(g) != 1 || g[0].reason != string(dvr.GapSourceSwitched) || !g[0].from.Equal(at) ||
		!within(g[0].to, back, gop+time.Second) {
		t.Fatalf("result %+v, gaps %+v", res, g)
	}
}

// AK-L-027 (b), 11 5.4: the disk is full: the part ends, a gap «Speicher voll», no new part until
// the reserve is free again (checked every 30 s), then a new part; nothing anywhere else.
func TestDvrWriterStorageFullGap(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	other := t.TempDir()
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.space.SetFull(1, true)
	r.write(11 * time.Second) // the next sync (every 10 s) finds the reserve reached
	r.settle(w)
	g := r.gaps(dvwRecA)
	if len(g) != 1 || g[0].reason != string(dvr.GapStorageFull) || !g[0].running {
		t.Fatalf("gaps %+v, want a running gap storage_full", g)
	}
	if p := r.parts(dvwRecA); len(p) != 1 || p[0].State != dvr.PartClosed || p[0].Bytes == 0 {
		t.Fatalf("parts %+v, want the part closed with its stand", p)
	}
	r.write(20 * time.Second)
	r.settle(w)
	if p := r.parts(dvwRecA); len(p) != 1 {
		t.Fatalf("a new part on a full disk: %+v", p)
	}
	r.space.SetFull(1, false)
	r.write(15 * time.Second) // the next check (every 30 s) finds room
	r.settle(w)
	res := r.stop(w)
	g = r.gaps(dvwRecA)
	if res.Parts != 2 || len(g) != 1 || g[0].running || g[0].to.Before(g[0].from.Add(20*time.Second)) {
		t.Fatalf("result %+v, gaps %+v", res, g)
	}
	if files := dvwFiles(t, other); len(files) != 0 {
		t.Fatalf("files elsewhere: %v", files)
	}
	if len(dvwFiles(t, r.dir)) != 4 {
		t.Fatalf("files %v, want two parts with their indexes", dvwFiles(t, r.dir))
	}
}

// AK-L-032 (writer part), T-25: the location is missing (marker gone, share away): a gap «Speicher
// fehlt», never a file anywhere else; it resumes with a new part once it is back.
func TestDvrWriterStorageMissingNeverElsewhere(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	r.space.SetMissing(1, true)
	r.write(40 * time.Second)
	r.settle(w)
	g := r.gaps(dvwRecA)
	if len(g) != 1 || g[0].reason != string(dvr.GapStorageMissing) || !g[0].running {
		t.Fatalf("gaps %+v", g)
	}
	if n := len(dvwFiles(t, r.dir)); n != 2 {
		t.Fatalf("%d files while the location is missing, want the first part only", n)
	}
	r.space.SetMissing(1, false)
	r.write(35 * time.Second) // the next check (every 30 s) finds it
	r.settle(w)
	res := r.stop(w)
	if res.Parts != 2 || r.gaps(dvwRecA)[0].running {
		t.Fatalf("result %+v, gaps %+v", res, r.gaps(dvwRecA))
	}
}

// 11 5.3, 5.4, T-8: a disk that stalls lets the backlog run full: the ring is never held up, the
// part ends, a gap «Datenträger zu langsam», and a new part once the writer keeps up.
func TestDvrWriterSlowDiskGap(t *testing.T) {
	var (
		mu    sync.Mutex
		stall chan struct{}
	)
	r := newDvwRig(t, mpegtstest.Config{}, func(o *dvr.Options) { o.MaxBacklog = 256 << 10 })
	r.rec.SetProbe(func(op, _ string) {
		mu.Lock()
		ch := stall
		mu.Unlock()
		if ch != nil && op == "sync" {
			<-ch
		}
	})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	mu.Lock()
	stall = make(chan struct{})
	mu.Unlock()
	r.write(40 * time.Second) // the sync stalls; the backlog of 256 KiB runs full
	dvwWait(t, "the feed to drop", func() bool {
		buf := make([]byte, 1<<20)
		_, err := r.h.ReadAt(w.Fed(), buf)
		return err != nil
	})
	mu.Lock()
	close(stall)
	stall = nil
	mu.Unlock()
	r.settle(w) // the writer catches up; the feed waits for the next keyframe
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts < 2 || len(g) != 1 || g[0].reason != string(dvr.GapDiskTooSlow) || g[0].running {
		t.Fatalf("result %+v, gaps %+v", res, g)
	}
	if taken, _, _ := r.budget.Taken(); taken != 0 {
		t.Fatalf("%d bytes of the budget still taken", taken)
	}
}

// AK-L-027 (d), LTV-020.11: a few lost packets are no gap: the part counts data errors.
func TestDvrWriterDataErrorsNoGap(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(5 * time.Second)
	f := r.g.Frame()
	f = append(f[:mpegts.PacketSize*3:mpegts.PacketSize*3], f[mpegts.PacketSize*4:]...) // one video packet lost
	r.frame(f)
	r.write(5 * time.Second)
	r.settle(w)
	res := r.stop(w)
	p := r.parts(dvwRecA)
	if res.Parts != 1 || res.Gaps != 0 || len(p) != 1 || p[0].DataErrors < 1 {
		t.Fatalf("result %+v, parts %+v", res, p)
	}
}

// LTV-020.18, 11 5.5: the 33-bit time wraps: the packets stay, the index has a record «Überlauf»,
// the playlist a discontinuity there, and every segment a positive length.
func TestDvrWriterWrap(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{StartPTS: 1<<33 - mpegts.Ticks(12*time.Second)}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(20 * time.Second)
	r.settle(w)
	res := r.stop(w)
	var wraps int
	for _, e := range r.index(dvwRecA, 1) {
		if e.Kind == dvr.EntryWrap {
			wraps++
		}
	}
	if res.Parts != 1 || wraps != 1 {
		t.Fatalf("result %+v, %d wrap records", res, wraps)
	}
	var marked int
	for _, s := range r.list(dvwRecA).Segments {
		if s.Duration <= 0 || s.Duration > 10*time.Second {
			t.Fatalf("segment %+v", s)
		}
		if s.Discontinuity {
			marked++
		}
	}
	if marked != 1 {
		t.Fatalf("%d discontinuities in the list, want one at the wrap", marked)
	}
}

// 11 3.3, 3.7: the first keyframe comes after the start of writing: the time in between is a gap
// with the reason of the job; the state moves from waiting to recording.
func TestDvrWriterGapBeforeFirstKeyframe(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.st = dvrtest.NewStream(nil, dvr.StreamParams{})
	from := r.now
	w := r.start(dvwRecA, func(j *dvr.Job) { j.From = from })
	r.pass(5 * time.Second)
	if s := r.state(dvwRecA); s != dvr.StateWaiting {
		t.Fatalf("state %s without data", s)
	}
	r.st.SetHub(r.h)
	first := r.now
	r.write(6 * time.Second)
	r.settle(w)
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts != 1 || len(g) != 1 || g[0].reason != string(dvr.GapSourceUnreachable) || !g[0].from.Equal(from) ||
		!within(g[0].to, first, gop+time.Second) || g[0].after != 0 {
		t.Fatalf("result %+v, gaps %+v", res, g)
	}
	if s := r.state(dvwRecA); s != dvr.StateRecording {
		t.Fatalf("state %s", s)
	}
}

// A recording that never gets data: Stop leaves a gap over the whole time, and Result names its
// reason for the planner (fail reason).
func TestDvrWriterNoDataResult(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.st = dvrtest.NewStream(nil, dvr.StreamParams{})
	from := r.now
	w := r.start(dvwRecA, func(j *dvr.Job) { j.From = from })
	r.pass(time.Minute)
	res := r.stop(w)
	g := r.gaps(dvwRecA)
	if res.Parts != 0 || res.Reason != dvr.GapSourceUnreachable || len(g) != 1 || !g[0].to.Equal(r.now) {
		t.Fatalf("result %+v, gaps %+v", res, g)
	}
	if files := dvwFiles(t, r.dir); len(files) != 0 {
		t.Fatalf("files %v without data", files)
	}
}

// T-29: «sofort beenden» ends the hold: the part is closed, a gap «channel_disabled» runs until the
// planner stops the writer at the planned end.
func TestDvrWriterHoldEnded(t *testing.T) {
	r := newDvwRig(t, mpegtstest.Config{}, nil)
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(6 * time.Second)
	r.settle(w)
	r.st.EndHold(dvr.GapChannelDisabled)
	select {
	case <-w.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the writer did not end with its hold")
	}
	if p := r.parts(dvwRecA); len(p) != 1 || p[0].State != dvr.PartClosed {
		t.Fatalf("parts %+v", p)
	}
	end := r.now.Add(30 * time.Minute)
	res, err := w.Stop(t.Context(), end)
	g := r.gaps(dvwRecA)
	if err != nil || res.Reason != dvr.GapChannelDisabled || len(g) != 1 || !g[0].to.Equal(end) {
		t.Fatalf("result %+v %v, gaps %+v", res, err, g)
	}
}

// 11 5.4: a write call that does not return: the part is «hängt» after HungAfter; once the call
// returns, the part is closed, the recording has a gap and goes on in a new part.
func TestDvrWriterHungPart(t *testing.T) {
	var (
		mu    sync.Mutex
		stall chan struct{}
		in    = make(chan struct{}, 1)
	)
	r := newDvwRig(t, mpegtstest.Config{}, func(o *dvr.Options) { o.MaxBacklog = 256 << 10 })
	r.rec.SetProbe(func(op, _ string) {
		mu.Lock()
		ch := stall
		mu.Unlock()
		if ch != nil && op == "sync" {
			in <- struct{}{}
			<-ch
		}
	})
	r.write(3 * time.Second)
	w := r.start(dvwRecA, nil)
	r.write(4 * time.Second)
	r.settle(w)
	mu.Lock()
	stall = make(chan struct{})
	mu.Unlock()
	r.write(11 * time.Second) // the next sync (every 10 s) hangs
	<-in
	r.pass(dvr.HungAfter + time.Second)
	if p := r.parts(dvwRecA); len(p) != 1 || p[0].State != dvr.PartHung {
		t.Fatalf("parts %+v, want the one part hung", p)
	}
	mu.Lock()
	close(stall)
	stall = nil
	mu.Unlock()
	r.settle(w)
	r.g.Jump(mpegts.Ticks(dvr.HungAfter + time.Second))
	r.write(10 * time.Second)
	r.settle(w)
	res := r.stop(w)
	p := r.parts(dvwRecA)
	g := r.gaps(dvwRecA)
	if res.Parts != 2 || len(p) != 2 || p[0].State != dvr.PartClosed || len(g) != 1 || g[0].reason != string(dvr.GapDiskTooSlow) {
		t.Fatalf("result %+v, parts %+v, gaps %+v", res, p, g)
	}
}
