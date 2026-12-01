//go:build livetest

package live

import (
	"context"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// The stream management of the recordings against the simulator (stage 5, P6).

// rcsSimHold sets the hold «Aufnahme» of recording n on the channel of the simulator environment.
func rcsSimHold(t *testing.T, e *env, n int, channelID int64) *recordingStream {
	t.Helper()
	st, err := e.svc.RecordingStreams().Hold(t.Context(), rcsID(n), channelID)
	if err != nil {
		t.Fatalf("hold of recording %d: %v", n, err)
	}
	return st.(*recordingStream)
}

// rcsRead reads from the reader of a recording until n bytes came, and reports whether a chunk
// after the first started a new section (a new part of the writer).
func rcsRead(t *testing.T, rd *hub.Reader, n int) (section bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	buf := make([]byte, 64<<10)
	for got := 0; got < n; {
		c, err := rd.Read(ctx, buf)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got += len(c.Data)
		section = section || c.NewSection && !c.Start
	}
	return section
}

// TestRecordingStreamSharesTheStream is the stream part of AK-L-013 and AK-L-081: (a) a recording of
// a channel that runs makes no further connection; (b) on a resting channel the recording makes
// one, which two viewers and a second recording share; each recording has its own reader at the
// ring; (c) when the recordings end the viewers keep the stream, and when the last consumer is a
// recording that ends, the stream rests at once, without grace.
func TestRecordingStreamSharesTheStream(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	e.channel(2, "b", 2, burst, time.Second)

	v := e.acquire(1, "s1")
	readSome(t, v, 50_000)
	a := rcsSimHold(t, e, 1, 1)
	ra, err := a.Reader(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rcsRead(t, ra, 100_000)
	ra.Close()
	if n := e.sim.TCP().Accepted; n != 1 {
		t.Fatalf("(a) connections %d, want 1", n)
	}
	a.Release()
	v.Release(EndOther)
	e.idle(2 * time.Second)

	b := rcsSimHold(t, e, 2, 2)
	c := rcsSimHold(t, e, 3, 2)
	rb, err := b.Reader(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rc, err := c.Reader(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rb == rc {
		t.Fatal("two recordings share one reader")
	}
	v1, v2 := e.acquire(2, "s1"), e.acquire(2, "s2")
	rcsRead(t, rb, 100_000)
	rcsRead(t, rc, 100_000)
	if n := e.sim.TCP().Accepted; n != 2 {
		t.Fatalf("(b) connections %d, want 2 in all", n)
	}
	rb.Close()
	rc.Close()
	b.Release()
	c.Release()
	readSome(t, v1, 50_000)
	if e.state(2) != StateRunning {
		t.Fatalf("(c) the viewers lost the stream: %q", e.state(2))
	}
	v1.Release(EndByViewer)
	d := rcsSimHold(t, e, 4, 2)
	v2.Release(EndByViewer)
	start := time.Now()
	d.Release()
	e.idle(2 * time.Second)
	if took, grace := time.Since(start), 30*time.Second/speed; took >= grace {
		t.Fatalf("the stream rested after %v, the grace is %v", took, grace)
	}
}

// TestRecordingStreamFallback is the recording part of AK-L-024 (a) and 11 13.3: the source of rank 1
// breaks off while a viewer and a recording hold the channel; the recording gets the gap from the
// break, then the switch to rank 2, whose data start a new part (a new section); its hold never
// ends, and the parameters name the entry of rank 2.
func TestRecordingStreamFallback(t *testing.T) {
	obs := &monObs{}
	e := newEnv(t, speed, monWith(speed, obs, nil))
	e.monTwo(1, "a", "b", 1, 2)
	v := e.acquire(1, "s1")
	r := rcsSimHold(t, e, 1, 1)
	rd, err := r.Reader(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	rcsRead(t, rd, 100_000)
	if p := r.Params(); p.StreamID != 11 || p.Stream == nil {
		t.Fatalf("parameters on rank 1: %+v", p)
	}
	_ = e.sim.SetFault("a", livetest.Fault{Status: 503})
	if n := e.sim.Drop("a"); n != 1 {
		t.Fatalf("dropped %d", n)
	}
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventOutage || ev.Reason != dvr.GapSourceInterrupted {
		t.Fatalf("first event %+v, want the outage", ev)
	}
	if ev := rcsEvent(t, r); ev.Kind != dvr.EventSwitched {
		t.Fatalf("second event %+v, want the switch", ev)
	}
	eventually(t, 5*time.Second, "running on rank 2", func() bool { return e.rank(1) == 2 && e.state(1) == StateRunning })
	if !rcsRead(t, rd, 400_000) {
		t.Fatal("no new section after the switch")
	}
	if p := r.Params(); p.StreamID != 12 {
		t.Fatalf("parameters after the switch: %+v", p)
	}
	select {
	case <-r.Done():
		t.Fatal("the hold of the recording ended")
	default:
	}
	if v.Err() != nil {
		t.Fatalf("the viewer ended: %v", v.Err())
	}
	r.Release()
}
