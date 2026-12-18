package live

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
)

// TestGeneration: another PID or format, a PCR jump against the wall clock and a new connection
// start a new generation, which ends every fetch; a new PMT version, small PCR steps back, the
// PCR wrap and a stalled source do not (5.7).
func TestGeneration(t *testing.T) {
	const wrap = (1 << 33) * 300
	type env struct {
		s   *livetest.Stream
		src *pipeSource
		w   *io.PipeWriter
	}
	cases := []struct {
		name   string
		setup  func(e *env)
		event  func(e *env)
		newGen bool
		start  bool // a new viewer starts in the new generation
	}{
		{name: "video PID changes", event: func(e *env) {
			e.s.Video, e.s.PMT.PCRPID, e.s.PMT.Streams[0].PID = 0x110, 0x110, 0x110
		}, newGen: true, start: true},
		{name: "video format changes", event: func(e *env) {
			e.s.PMT.Streams[0].Type = livetest.TypeHEVC
		}, newGen: true},
		{name: "audio stream added", event: func(e *env) {
			e.s.PMT.Streams = append(e.s.PMT.Streams, livetest.ES{PID: 0x102, Type: livetest.TypeAAC})
		}, newGen: true, start: true},
		{name: "PMT version only", event: func(e *env) { e.s.PMT.Version = 5 }},
		{name: "PCR jumps ahead", event: func(e *env) { e.s.Jump(5 * time.Second) }, newGen: true, start: true},
		{name: "PCR jumps back", event: func(e *env) { e.s.Jump(-3 * time.Second) }, newGen: true, start: true},
		{name: "PCR steps back a little", event: func(e *env) { e.s.Jump(-500 * time.Millisecond) }},
		{name: "PCR wraps at 2^33", setup: func(e *env) { e.s.PCRBase = wrap - 3*27_000_000 }, event: func(*env) {}},
		{name: "source stalls 3 s", event: func(*env) { time.Sleep(3 * time.Second) }},
		{name: "reconnect", event: func(e *env) {
			_ = e.w.Close()
			e.w = <-e.src.conns
		}, newGen: true, start: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rc, src, w := startPiped(t)
				e := &env{s: livetest.NewStream(), src: src, w: w}
				e.s.PCRBase = 100 * 27_000_000 // room for a jump back
				if tc.setup != nil {
					tc.setup(e)
				}
				feedPaced(t, e.w, e.s, 2*e.s.GOP)
				v, _ := rc.attach()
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
				synctest.Wait()
				tc.event(e)
				feedPaced(t, e.w, e.s, 2*e.s.GOP)
				synctest.Wait()

				var ended error
				select {
				case ended = <-errc:
				default:
				}
				if tc.newGen != errors.Is(ended, errGeneration) || (!tc.newGen && ended != nil) {
					t.Fatalf("fetch ended with %v, want a new generation: %v", ended, tc.newGen)
				}
				wantGen := uint64(1)
				if tc.newGen {
					wantGen = 2
				}
				rc.ring.mu.RLock()
				gen := rc.ring.gen
				rc.ring.mu.RUnlock()
				if gen != wantGen {
					t.Fatalf("generation %d, want %d", gen, wantGen)
				}
				if !tc.newGen {
					return // the reader still runs; the cleanup stops the reception and ends it
				}
				v.close()
				if tc.start {
					v2, ok := rc.attach()
					if !ok {
						t.Fatal("reception ended")
					}
					defer v2.close()
					began := time.Now()
					if err := v2.waitStart(context.Background()); err != nil || time.Since(began) != 0 {
						t.Fatalf("new viewer: %v after %v", err, time.Since(began))
					}
				}
			})
		})
	}
}

// TestLimitRefusalsInARow (5.7): two refusals for the limit end a reception only in a row; a
// connection between them starts the count anew, so two single refusals hours apart do not end
// a running channel with «Empfangsplätze belegt».
func TestLimitRefusalsInARow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := livetest.NewStream()
		data := append(st.Tables(), st.Frames(3)...)
		opens := 0
		ended := make(chan problem, 1)
		rc := newReception(func(ctx context.Context) (io.ReadCloser, error) {
			opens++
			switch opens {
			case 1, 3:
				return nil, &source.StatusError{Code: 509}
			case 2:
				return io.NopCloser(bytes.NewReader(data)), nil // delivers, then breaks
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}, discardLog(), noScrub, func(p problem) { ended <- p })
		rc.start()
		synctest.Wait()
		if opens != 4 {
			t.Fatalf("%d opens, err %v: the refusal after a connection ended the reception", opens, rc.endErr())
		}
		rc.stop()
		if p := <-ended; p != problemNone {
			t.Fatalf("ended with %q", p)
		}
	})
}

// TestLingerWithOnlyConversions (7.2): when the last viewer of a reception leaves and only the
// input of a conversion reads on, the linger starts then, not again when the conversion goes: the
// slot of the source is held one linger, not two. A conversion that opens its input anew meanwhile
// (a new generation) does not start the linger over.
func TestLingerWithOnlyConversions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc := newReception(func(ctx context.Context) (io.ReadCloser, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, discardLog(), noScrub, nil)
		rc.linger = 10 * time.Second
		v, _ := rc.attach()
		feed, _ := rc.attachFeed()
		v.close()
		time.Sleep(5 * time.Second)
		feed.close()
		feed, _ = rc.attachFeed() // the conversion's next process
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if rc.isEnding() {
			t.Fatal("ended before the linger")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if !rc.isEnding() {
			t.Fatal("runs on for the conversion after the linger since the last viewer")
		}
		feed.close()
	})
}
