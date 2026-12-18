package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
)

var errGone = errors.New("connection refused")

// since returns the open times relative to t0.
func since(t0 time.Time, ts []time.Time) []time.Duration {
	out := make([]time.Duration, len(ts))
	for i, t := range ts {
		out[i] = t.Sub(t0)
	}
	return out
}

// reader reads v until it ends and reports the end.
func reader(v *viewer) chan error {
	errc := make(chan error, 1)
	go func() {
		buf := make([]byte, copyChunk)
		for {
			if _, _, err := v.read(context.Background(), buf); err != nil {
				errc <- err
				return
			}
		}
	}()
	return errc
}

// TestRecoveryShortOutage is K31-F-16 on the server: the source is gone for 5 s; the reception
// retries after 0, 0.5, 1 and 2 s, gets through at the fifth attempt (5 s later), keeps the viewer
// alive with keep-alives meanwhile and then starts a new generation; the device fetches again and
// gets the picture without anyone doing anything.
func TestRecoveryShortOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc, src, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, 2*s.GOP)
		v, _ := rc.attach()
		buf := make([]byte, copyChunk)
		for { // drain the ring
			if _, data, err := v.read(context.Background(), buf); err != nil || !data {
				break
			}
		}

		src.setFail(errGone)
		broke := time.Now()
		_ = w.Close()
		go func() {
			time.Sleep(5 * time.Second)
			src.setFail(nil)
		}()
		keepAlives := 0
		var err error
		for err == nil {
			var data bool
			_, data, err = v.read(context.Background(), buf)
			if err == nil && !data {
				keepAlives++
			}
			if err == nil {
				if st, _ := rc.status(); st != stateRecovering {
					t.Fatalf("state %s during the outage", st)
				}
			}
		}
		if !errors.Is(err, errGeneration) {
			t.Fatalf("fetch ended with %v, want a new generation", err)
		}
		want := []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 3500 * time.Millisecond, 8500 * time.Millisecond}
		if got := since(broke, src.openTimes()[1:]); !slices.Equal(got, want) {
			t.Fatalf("attempts after the break at %v, want %v", got, want)
		}
		if keepAlives != 8 {
			t.Fatalf("%d keep-alives in 8.5 s, want 8", keepAlives)
		}
		v.close() // by the server: the reception waits for the device

		w = <-src.conns
		go func() { _, _ = w.Write(s.Frames(s.GOP + 1)) }()
		v2, ok := rc.attach()
		if !ok {
			t.Fatal("the reception ended instead of waiting for the device")
		}
		defer v2.close()
		if n, data, err := v2.read(context.Background(), buf); err != nil || !data || n == 0 {
			t.Fatalf("after recovery: %d bytes data %v err %v", n, data, err)
		}
		if st, p := rc.status(); st != stateReceiving || p != problemNone {
			t.Fatalf("state %s %s after recovery", st, p)
		}
	})
}

// TestRecoveryGivesUp is K31-F-16 and K31-N-05: the source stays away; after the attempts at 0,
// 0.5, 1, 2, 5 and 10 s the source is disturbed, the fetches end, and nothing is tried any more.
func TestRecoveryGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := newPipeSource()
		ended := make(chan problem, 1)
		rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
		rc.start()
		w := <-src.conns
		s := livetest.NewStream()
		feedPaced(t, w, s, 2*s.GOP)
		v, _ := rc.attach()
		errc := reader(v)

		src.setFail(errGone)
		broke := time.Now()
		_ = w.Close()
		err := <-errc
		if classify(err) != problemUnreachable || time.Since(broke) != 18500*time.Millisecond {
			t.Fatalf("fetch ended with %v after %v", err, time.Since(broke))
		}
		if p := <-ended; p != problemUnreachable {
			t.Fatalf("problem %s", p)
		}
		time.Sleep(10 * time.Minute)
		want := []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 3500 * time.Millisecond, 8500 * time.Millisecond, 18500 * time.Millisecond}
		if got := since(broke, src.openTimes()[1:]); !slices.Equal(got, want) {
			t.Fatalf("attempts at %v, want %v and then none", got, want)
		}
		if st, p := rc.status(); st != stateDisturbed || p != problemUnreachable {
			t.Fatalf("state %s %s", st, p)
		}
		if _, ok := rc.attach(); ok {
			t.Fatal("a disturbed reception took a viewer")
		}
		v.close()
	})
}

// TestRecoveryFinal: a rejected login, a source that does not send MPEG-TS and an encrypted
// channel end the reception at the first time, without a further attempt (K31-N-05, K31-S-03,
// K31-S-14).
func TestRecoveryFinal(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T, src *pipeSource, w interface{ Write([]byte) (int, error) }, close func())
		want problem
	}{
		{"rejected login on reconnect", func(t *testing.T, src *pipeSource, w interface{ Write([]byte) (int, error) }, closeConn func()) {
			s := livetest.NewStream()
			feedPaced(t, w, s, s.GOP+1)
			src.setFail(fmt.Errorf("open: %w", source.ErrAuthRejected))
			closeConn()
		}, problemAuthRejected},
		{"HTML instead of MPEG-TS", func(_ *testing.T, _ *pipeSource, w interface{ Write([]byte) (int, error) }, _ func()) {
			_, _ = w.Write(bytes.Repeat([]byte("<!DOCTYPE html><html><body>Login</body></html>\n"), 2000))
		}, problemNotMPEGTS},
		{"JSON then end", func(_ *testing.T, _ *pipeSource, w interface{ Write([]byte) (int, error) }, closeConn func()) {
			_, _ = w.Write([]byte(`{"error":"Gone","code":410}`))
			closeConn()
		}, problemNotMPEGTS},
		{"scrambled packets", func(t *testing.T, _ *pipeSource, w interface{ Write([]byte) (int, error) }, _ func()) {
			s := livetest.NewStream()
			feedPaced(t, w, s, 3)
			_, _ = w.Write(livetest.Scrambled(s.Frames(1)[2*188:]))
		}, problemEncrypted},
		{"CA descriptor", func(t *testing.T, _ *pipeSource, w interface{ Write([]byte) (int, error) }, _ func()) {
			s := livetest.NewStream()
			s.PMT.CA = true
			_, _ = w.Write(s.Frames(1))
		}, problemEncrypted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				src := newPipeSource()
				ended := make(chan problem, 1)
				rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
				rc.start()
				w := <-src.conns
				tc.run(t, src, w, func() { _ = w.Close() })
				if p := <-ended; p != tc.want {
					t.Fatalf("problem %s, want %s", p, tc.want)
				}
				time.Sleep(10 * time.Minute)
				opens := len(src.openTimes())
				want := 1
				if tc.want == problemAuthRejected {
					want = 2 // the first connection, then the rejected attempt
				}
				if opens != want {
					t.Fatalf("%d opens, want %d", opens, want)
				}
			})
		})
	}
}

// TestRecoveryNoData: a connection silent for 10 s is broken and reconnected at once.
func TestRecoveryNoData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, src, w := startPiped(t)
		s := livetest.NewStream()
		feedPaced(t, w, s, s.GOP)
		lastData := time.Now().Add(-s.FrameDur) // feedPaced sleeps after its last write
		<-src.conns
		opens := since(lastData, src.openTimes())
		if len(opens) != 2 || opens[1] != noDataTimeout {
			t.Fatalf("opens at %v, want the second %v after the last data", opens, noDataTimeout)
		}
	})
}

// TestRecoveryStartsOverAfterHealthyRun: after a connection that ran recoveredAfter, the next
// break gets the whole sequence again; a source that breaks sooner each time runs out.
func TestRecoveryStartsOverAfterHealthyRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := newPipeSource()
		ended := make(chan problem, 1)
		rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
		rc.start()
		s := livetest.NewStream()
		// Seven connections that each run 11 s with pictures: every break starts at attempt one.
		for range 7 {
			w := <-src.conns
			feedPaced(t, w, s, 11*s.GOP)
			_ = w.Close()
		}
		select {
		case p := <-ended:
			t.Fatalf("ended with %s although every connection ran long enough", p)
		default:
		}
		// Now connections that break after 1 s: the sequence runs out.
		for {
			select {
			case w := <-src.conns:
				feedPaced(t, w, s, s.GOP)
				_ = w.Close()
				continue
			case p := <-ended:
				if p != problemUnreachable {
					t.Fatalf("problem %s", p)
				}
			}
			break
		}
		if n := len(src.openTimes()); n != 7+len(recoveryWaits) {
			t.Fatalf("%d opens, want %d", n, 7+len(recoveryWaits))
		}
	})
}

// TestRecoveryBytesWithoutPackets (review finding 2): a connection that keeps delivering bytes,
// but no packet that passes the checker, is broken after noDataTimeout like a silent one: only
// null packets, or garbage after the lock. Without the fix the watchdog was reset by every byte and
// the reception never reconnected.
func TestRecoveryBytesWithoutPackets(t *testing.T) {
	for name, junk := range map[string][]byte{
		"null packets":       livetest.Null(),
		"garbage after lock": bytes.Repeat([]byte{0xA5}, 188),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, src, w := startPiped(t)
				s := livetest.NewStream()
				feedPaced(t, w, s, s.GOP)
				lastData := time.Now().Add(-s.FrameDur)
				ctx := t.Context()
				go func() {
					tick := time.NewTicker(s.FrameDur)
					defer tick.Stop()
					for {
						if _, err := w.Write(junk); err != nil {
							return
						}
						select {
						case <-tick.C:
						case <-ctx.Done():
							return
						}
					}
				}()
				select {
				case <-src.conns:
				case <-time.After(3 * noDataTimeout):
					t.Fatalf("no reconnect within %v of bytes without a passing packet", 3*noDataTimeout)
				}
				opens := since(lastData, src.openTimes())
				if len(opens) != 2 || opens[1] != noDataTimeout {
					t.Fatalf("opens at %v, want the second %v after the last passing packet", opens, noDataTimeout)
				}
			})
		})
	}
}

// panicReader is a source whose stream panics on the first read.
type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("broken reader") }
func (panicReader) Close() error             { return nil }

// TestRecoveryPanicEndsReception (review finding 7): a panic in the reception's goroutine ends
// that reception as unreachable, gives its slot back exactly once and leaves the process running.
func TestRecoveryPanicEndsReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		if err := sl.acquire(srcLogin(1), forViewer); err != nil {
			t.Fatal(err)
		}
		ended := make(chan problem, 2)
		releases := 0
		rc := newReception(func(context.Context) (io.ReadCloser, error) { return panicReader{}, nil },
			discardLog(), noScrub, func(p problem) {
				releases++
				sl.release(srcLogin(1), true)
				ended <- p
			})
		v, ok := rc.attach() // before the start: this source ends at once, and an ended reception takes no viewer
		if !ok {
			t.Fatal("a prepared reception took no viewer")
		}
		rc.start()
		if err := v.waitStart(context.Background()); !errors.Is(err, errPanic) {
			t.Fatalf("viewer: %v", err)
		}
		<-rc.done
		if p := <-ended; p != problemUnreachable || releases != 1 || sl.inUse() != 0 {
			t.Fatalf("ended %q, %d releases, %d slots", p, releases, sl.inUse())
		}
		if st, p := rc.status(); st != stateDisturbed || p != problemUnreachable {
			t.Fatalf("status %s %s", st, p)
		}
		v.close()
	})
}

// TestStreamClockSmallStepBack (review finding 12): a PCR that steps back 200 ms (below the jump
// threshold) is no jump, and the step forward after it does not make the clock run ahead.
func TestStreamClockSmallStepBack(t *testing.T) {
	var c streamClock
	wall := time.Unix(0, 0)
	pcr := func(d time.Duration) uint64 { return livetest.PCRAt(0, d) }
	steps := []struct {
		wall, pcr time.Duration
	}{{0, 0}, {time.Second, time.Second}, {1040 * time.Millisecond, 800 * time.Millisecond}, {1080 * time.Millisecond, 1080 * time.Millisecond}}
	for _, st := range steps {
		if c.observe(wall.Add(st.wall), pcr(st.pcr), true) {
			t.Fatalf("jump at wall %v", st.wall)
		}
	}
	if c.now != 1080*time.Millisecond {
		t.Fatalf("stream clock at %v, want 1.08s", c.now)
	}
}
