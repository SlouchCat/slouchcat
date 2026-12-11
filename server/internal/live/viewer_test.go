package live

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// serveResult is the end of one Serve.
type serveResult struct {
	err error
	at  time.Time
}

func serve(v *viewer, d *device) chan serveResult {
	ch := make(chan serveResult, 1)
	go func() {
		err := v.serve(context.Background(), d, nil)
		ch <- serveResult{err, time.Now()}
	}()
	return ch
}

// checkContiguous verifies that got is a table prefix (a PAT and the PMT of livetest.Stream)
// followed by an unbroken run of fed that reaches its end.
func checkContiguous(t *testing.T, name string, got, fed []byte) {
	t.Helper()
	for i, pid := range []uint16{0, 0x1000} {
		p, err := ts.ParsePacket(got[i*ts.PacketSize : (i+1)*ts.PacketSize])
		if err != nil || p.PID != pid {
			t.Fatalf("%s: table prefix packet %d has PID %#x (%v)", name, i, p.PID, err)
		}
	}
	body := got[2*ts.PacketSize:]
	if len(body) < 10*ts.PacketSize {
		t.Fatalf("%s: only %d bytes", name, len(body))
	}
	i := bytes.Index(fed, body[:10*ts.PacketSize])
	if i < 0 || i%ts.PacketSize != 0 {
		t.Fatalf("%s: start not found in the fed stream", name)
	}
	if !bytes.Equal(body, fed[i:]) {
		t.Fatalf("%s: got %d bytes from offset %d, want all %d to the end without a gap", name, len(body), i, len(fed)-i)
	}
}

// TestViewerHangingDoesNotBrakeOthers is K31-N-04: one device takes nothing; the reception goes
// on in real time, the other viewers get every packet, and the hanging one is cut off at the
// write deadline.
func TestViewerHangingDoesNotBrakeOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		fed := feedPaced(t, w, s, 2*s.GOP)

		var devs []*device
		var ends []chan serveResult
		for i := range 3 {
			v, ok := rc.attach()
			if !ok {
				t.Fatal("attach")
			}
			d := &device{hang: i == 2}
			devs = append(devs, d)
			ends = append(ends, serve(v, d))
		}
		began := time.Now()
		synctest.Wait()
		before := []int{len(devs[0].bytes()), len(devs[1].bytes())}
		// Half the write deadline: the hanging device is still held, the others keep receiving.
		half := int(writeDeadline/time.Second) / 2 * s.GOP
		fed = append(fed, feedPaced(t, w, s, half)...)
		synctest.Wait()
		if span := devs[2].deadlineSpan(); span != writeDeadline {
			t.Fatalf("the hanging device got a deadline %v ahead, want %v", span, writeDeadline)
		}
		select {
		case r := <-ends[2]:
			t.Fatalf("the hanging viewer ended early: %v", r.err)
		default:
		}
		for i := range 2 {
			if n := len(devs[i].bytes()); n <= before[i] {
				t.Fatalf("fast viewer %d got nothing while the other hangs (%d bytes)", i, n)
			}
		}
		fed = append(fed, feedPaced(t, w, s, 20*s.GOP-half)...) // 20 s of stream in all
		if took := time.Since(began); took != 20*time.Second {
			t.Fatalf("feeding 20 s of stream took %v: the reception waited", took)
		}
		synctest.Wait()

		select {
		case r := <-ends[2]:
			if !errors.Is(r.err, os.ErrDeadlineExceeded) || r.at.Sub(began) != writeDeadline {
				t.Fatalf("hanging viewer: %v after %v, want the deadline after %v", r.err, r.at.Sub(began), writeDeadline)
			}
		default:
			t.Fatal("the hanging viewer is still served")
		}
		for i := range 2 {
			checkContiguous(t, "fast viewer", devs[i].bytes(), fed)
		}
	})
}

// TestViewerOvertakenEnds: a viewer that stops reading is overtaken by the ring and its next read
// ends the fetch (5.4).
func TestViewerOvertakenEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, 2*s.GOP)
		v, _ := rc.attach()
		buf := make([]byte, copyChunk)
		if _, _, err := v.read(context.Background(), buf); err != nil {
			t.Fatal(err)
		}
		feedPaced(t, w, s, 12*s.GOP) // more than ringSpan without reading
		_, _, err := v.read(context.Background(), buf)
		if !errors.Is(err, errOverrun) {
			t.Fatalf("read after falling out: %v, want errOverrun", err)
		}
		v.close()
	})
}

// TestKeepAliveEverySecond: while the source is silent every viewer gets one stuffing packet per
// second, and data again when the source resumes.
func TestKeepAliveEverySecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, 2*s.GOP)
		v, _ := rc.attach()
		defer v.close()
		buf := make([]byte, copyChunk)
		for { // drain what the ring holds
			n, data, err := v.read(context.Background(), buf)
			if err != nil {
				t.Fatal(err)
			}
			if !data {
				if n != ts.PacketSize {
					t.Fatalf("keep-alive of %d bytes", n)
				}
				break
			}
		}
		silent := time.Now()
		null := ts.NullPacket()
		for i := 1; i <= 5; i++ {
			n, data, err := v.read(context.Background(), buf)
			if err != nil || data || !bytes.Equal(buf[:n], null[:]) {
				t.Fatalf("read %d in silence: %d bytes data %v err %v", i, n, data, err)
			}
			if got := time.Since(silent); got != time.Duration(i)*keepAliveEvery {
				t.Fatalf("keep-alive %d after %v", i, got)
			}
		}
		go func() { _, _ = w.Write(s.Next()) }()
		if _, data, err := v.read(context.Background(), buf); err != nil || !data {
			t.Fatalf("after silence: data %v err %v", data, err)
		}
	})
}

// TestViewerColdStartWait: without a start point a new viewer waits coldStartWait, then gets
// errNoSignal.
func TestViewerColdStartWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		s.Key = livetest.H264P // no access point at all
		go func() { _, _ = w.Write(s.Frames(5)) }()
		v, _ := rc.attach()
		defer v.close()
		began := time.Now()
		if err := v.waitStart(context.Background()); !errors.Is(err, errNoSignal) || time.Since(began) != coldStartWait {
			t.Fatalf("WaitStart: %v after %v", err, time.Since(began))
		}
	})
}

// TestViewerRefusesWriterWithoutDeadline: a writer that cannot take a write deadline would let a
// hanging device hold the fetch; Serve refuses it.
func TestViewerRefusesWriterWithoutDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, s.GOP+1)
		v, _ := rc.attach()
		defer v.close()
		if err := v.serve(context.Background(), plainWriter{}, nil); !errors.Is(err, errNoDeadline) {
			t.Fatalf("Serve: %v", err)
		}
	})
}

// plainWriter is a response writer without write deadline and flush.
type plainWriter struct{}

func (plainWriter) Header() http.Header         { return http.Header{} }
func (plainWriter) WriteHeader(int)             {}
func (plainWriter) Write(p []byte) (int, error) { return len(p), nil }
