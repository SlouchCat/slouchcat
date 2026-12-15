package live

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/logging"
)

// TestRingOpenAndDamagedAccessPoints: an open access point is no start point; an intact end makes
// it one, a damaged end removes it, and an older intact one stays the start point.
func TestRingOpenAndDamagedAccessPoints(t *testing.T) {
	r := newRing()
	r.appendLocked(make([]byte, ts.PacketSize), 0)
	r.markRAPLocked(0, ts.RAPIDR, true)
	if _, ok := r.startLocked(); ok {
		t.Fatal("an open access point is a start point")
	}
	r.appendLocked(make([]byte, ts.PacketSize), 10*time.Millisecond)
	if r.endRAPLocked(1, false) {
		t.Fatal("an intact access point was removed")
	}
	if sp, ok := r.startLocked(); !ok || sp != 0 {
		t.Fatalf("start %d %v, want 0 after the intact end", sp, ok)
	}
	// A second access point, open and then damaged, with enough lead to be the youngest choice.
	r.appendLocked(make([]byte, ts.PacketSize), 20*time.Millisecond)
	r.markRAPLocked(0, ts.RAPIDR, true)
	r.appendLocked(make([]byte, ts.PacketSize), 2*time.Second)
	if sp, ok := r.startLocked(); !ok || sp != 0 {
		t.Fatalf("start %d %v, want 0 while the newer one is open", sp, ok)
	}
	if !r.endRAPLocked(1, true) {
		t.Fatal("the damaged access point was not removed")
	}
	if len(r.raps) != 1 {
		t.Fatalf("%d access points, want 1", len(r.raps))
	}
	if sp, ok := r.startLocked(); !ok || sp != 0 {
		t.Fatalf("start %d %v, want the older intact one", sp, ok)
	}
	// An end that names no open entry changes nothing.
	if r.endRAPLocked(0, true) || len(r.raps) != 1 {
		t.Fatal("an end without an open access point removed one")
	}
}

// lossyBody is a connection that reports the losses of a multicast stream.
type lossyBody struct {
	*io.PipeReader
	gaps, dropped int64
}

func (b lossyBody) Losses() (int64, int64) { return b.gaps, b.dropped }

// damagedFirstPicture returns the next picture of s (a GOP start: tables, IDR, audio) without one
// packet in the middle of its video PES, and how many packets it has.
func damagedFirstPicture(s *livetest.Stream) ([]byte, int) {
	b := s.Next()
	const lost = 6 // PAT, PMT, then the video PES of about a dozen packets
	b = slices.Delete(b, lost*ts.PacketSize, (lost+1)*ts.PacketSize)
	return b, len(b) / ts.PacketSize
}

// TestDamagedAccessPointIsNoStart: when packets of the first IDR picture of a cold reception were
// lost, neither a viewer nor a conversion (from the oldest entry point) starts at it; both start at
// the next intact one. The line «live reception ended» counts the video gap and the dropped access
// point, and for a multicast stream what its connection lost.
func TestDamagedAccessPointIsNoStart(t *testing.T) {
	for _, multicast := range []bool{false, true} {
		t.Run(map[bool]string{false: "http", true: "multicast"}[multicast], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conns := make(chan *io.PipeWriter, 4)
				open := func(context.Context) (io.ReadCloser, error) {
					pr, pw := io.Pipe()
					conns <- pw
					if multicast {
						return lossyBody{PipeReader: pr, gaps: 3, dropped: 5}, nil
					}
					return pr, nil
				}
				var out syncBuffer
				log := slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
				rc := newReception(open, log, noScrub, nil)
				v, _ := rc.attach()
				conv, _ := rc.attachFeed()
				conv.oldest = true
				rc.start()
				w := <-conns
				starts := make(chan error, 2)
				go func() { starts <- v.waitStart(context.Background()) }()
				go func() { starts <- conv.waitStart(context.Background()) }()

				s := livetest.NewStream()
				first, n := damagedFirstPicture(s)
				if _, err := w.Write(first); err != nil {
					t.Fatal(err)
				}
				fed := n
				for range s.GOP - 1 {
					fed += len(feedPaced(t, w, s, 1)) / ts.PacketSize
				}
				synctest.Wait()
				if v.started || conv.started {
					t.Fatal("a fetch started at the damaged access point")
				}
				// The next GOP: its IDR (after PAT and PMT) is the start point once its unit ended.
				feedPaced(t, w, s, 2)
				for range 2 {
					if err := <-starts; err != nil {
						t.Fatal(err)
					}
				}
				want := uint64(fed + 2)
				if v.pos != want || conv.pos != want {
					t.Fatalf("viewer at %d, conversion at %d; want %d", v.pos, conv.pos, want)
				}
				v.close()
				conv.close()
				rc.stop()
				<-rc.done

				lines := receptionLines(t, out.String(), "live reception ended")
				if len(lines) != 1 {
					t.Fatalf("%d lines «live reception ended»:\n%s", len(lines), out.String())
				}
				l := lines[0]
				if l["video_gaps"] != float64(1) || l["damaged_raps"] != float64(1) {
					t.Fatalf("video_gaps %v, damaged_raps %v; want 1, 1", l["video_gaps"], l["damaged_raps"])
				}
				if multicast {
					if l["source_gaps"] != float64(3) || l["queue_dropped"] != float64(5) {
						t.Fatalf("source_gaps %v, queue_dropped %v; want 3, 5", l["source_gaps"], l["queue_dropped"])
					}
				} else if _, ok := l["source_gaps"]; ok {
					t.Fatal("a reception without a multicast stream logs source_gaps")
				}
				if len(receptionLines(t, out.String(), "live access point dropped as damaged")) != 1 {
					t.Fatalf("want one Debug line per dropped access point:\n%s", out.String())
				}
			})
		})
	}
}

// TestDamagedAccessPointOlderStays: with an intact access point before the damaged one, a new
// viewer starts at the intact one, even when the damaged one has the lead to be the youngest choice.
func TestDamagedAccessPointOlderStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, _, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, s.GOP) // the first GOP, intact: its IDR is packet 2
		second, _ := damagedFirstPicture(s)
		if _, err := w.Write(second); err != nil {
			t.Fatal(err)
		}
		feedPaced(t, w, s, 20) // 800 ms behind the damaged one: more than startLead
		synctest.Wait()
		v, _ := rc.attach()
		defer v.close()
		if err := v.waitStart(context.Background()); err != nil {
			t.Fatal(err)
		}
		if v.pos != 2 {
			t.Fatalf("viewer at %d, want the intact access point 2", v.pos)
		}
	})
}
