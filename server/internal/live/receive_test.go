package live

import (
	"context"
	"errors"
	"net/http"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// allowUpstream is the dial guard of the tests: the fake provider's loopback address passes,
// everything else local is refused as in production.
func allowUpstream(u *livetest.Upstream) source.Option {
	a := u.Listener.Addr().String()
	return source.WithDialControl(func(network, address string, c syscall.RawConn) error {
		if address == a {
			return nil
		}
		return netguard.RefuseLocal(network, address, c)
	})
}

// streamingUpstream is a fake provider that sends a synthetic channel at eight times real time
// until the client leaves; handlerDone gets a value when a request is answered.
func streamingUpstream(t *testing.T) (*livetest.Upstream, chan struct{}) {
	t.Helper()
	handlerDone := make(chan struct{}, 16)
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { handlerDone <- struct{}{} }()
		s := livetest.NewStream()
		rc := http.NewResponseController(w)
		w.Header().Set("Content-Type", "video/mp2t")
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := w.Write(s.Next()); err != nil {
				return
			}
			_ = rc.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
			}
		}
	}))
	t.Cleanup(u.Close)
	return u, handlerDone
}

const testAddressPath = "/live/user42/secretpw/7.ts?token=tok123"

// startReceive starts a reception of u through the slots of sl.
func startReceive(t *testing.T, u *livetest.Upstream, sl *slots, sourceID int64) (*reception, chan problem, error) {
	t.Helper()
	rc, ended, err := prepareReceive(t, u, sl, sourceID)
	if err == nil {
		rc.start() // these receptions keep running until a test stops them: viewers may come later
	}
	return rc, ended, err
}

// prepareReceive is startReceive without the start: a test attaches its viewer first when the
// reception may end at once (a refused login), so attach cannot find it ending already.
func prepareReceive(t *testing.T, u *livetest.Upstream, sl *slots, sourceID int64) (*reception, chan problem, error) {
	t.Helper()
	address := u.URL + testAddressPath
	src, err := source.NewHTTP(address, allowUpstream(u))
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan problem, 1)
	rc, err := prepare(sl, srcLogin(sourceID), forViewer, src, nil, newScrubber(address), discardLog(), func(p problem) { ended <- p })
	return rc, ended, err
}

// watch attaches a viewer and reads its first data.
func watch(t *testing.T, rc *reception) *viewer {
	t.Helper()
	v, ok := rc.attach()
	if !ok {
		t.Fatal("reception ended")
	}
	buf := make([]byte, copyChunk)
	if n, data, err := v.read(context.Background(), buf); err != nil || !data || n == 0 {
		t.Fatalf("first read: %d bytes data %v err %v", n, data, err)
	}
	return v
}

// TestReceiveOneConnectionForManyViewers is K31-F-12: two and five viewers of a channel share one
// connection to the provider. When the last one leaves, the reception, its connection and its
// slot are gone (K31-N-06).
func TestReceiveOneConnectionForManyViewers(t *testing.T) {
	for _, n := range []int{2, 5} {
		u, handlerDone := streamingUpstream(t)
		sl := newSlots()
		rc, ended, err := startReceive(t, u, sl, 1)
		if err != nil {
			t.Fatal(err)
		}
		var vs []*viewer
		for range n {
			vs = append(vs, watch(t, rc))
		}
		if u.Connections() != 1 || u.Requests() != 1 {
			t.Fatalf("%d viewers: %d connections, %d requests at the provider", n, u.Connections(), u.Requests())
		}
		for _, v := range vs {
			v.close()
		}
		if p := <-ended; p != problemNone {
			t.Fatalf("ended with %s", p)
		}
		<-handlerDone
		<-rc.done
		u.WaitClosed() // the handler signals before the provider counts its request down
		if sl.inUse() != 0 || u.Open() != 0 {
			t.Fatalf("after the last viewer: %d slots, %d open requests", sl.inUse(), u.Open())
		}
	}
}

// TestReceiveReleasesEverything is K31-N-06: whether the viewer leaves, its fetch is aborted or
// the source fails, the counters of viewers, receptions, connections and slots go back to zero.
func TestReceiveReleasesEverything(t *testing.T) {
	cases := []struct {
		name     string
		upstream func(t *testing.T) (*livetest.Upstream, chan struct{})
		// first: the viewer is attached before the reception starts and handed to end.
		first bool
		end   func(t *testing.T, rc *reception, v *viewer)
		want  problem
	}{
		{"viewer leaves", streamingUpstream, false, func(t *testing.T, rc *reception, _ *viewer) { watch(t, rc).close() }, problemNone},
		{"fetch aborted", streamingUpstream, false, func(t *testing.T, rc *reception, _ *viewer) {
			v := watch(t, rc)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, _, err := v.read(ctx, make([]byte, copyChunk)); !errors.Is(err, context.Canceled) {
				t.Fatalf("aborted read: %v", err)
			}
			v.close()
		}, problemNone},
		{"source rejects the login", func(t *testing.T) (*livetest.Upstream, chan struct{}) {
			done := make(chan struct{}, 16)
			u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				done <- struct{}{}
			}))
			t.Cleanup(u.Close)
			return u, done
		}, true, func(t *testing.T, _ *reception, v *viewer) {
			if err := v.waitStart(context.Background()); classify(err) != problemAuthRejected {
				t.Fatalf("WaitStart: %v", err)
			}
			v.close()
		}, problemAuthRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, handlerDone := tc.upstream(t)
			sl := newSlots()
			rc, ended, err := prepareReceive(t, u, sl, 1)
			if err != nil {
				t.Fatal(err)
			}
			var v *viewer
			if tc.first {
				// The refused login may end the reception before a later attach could find it.
				if v, _ = rc.attach(); v == nil {
					t.Fatal("attach before the start")
				}
			}
			rc.start()
			tc.end(t, rc, v)
			if p := <-ended; p != tc.want {
				t.Fatalf("ended with %q, want %q", p, tc.want)
			}
			<-handlerDone
			<-rc.done
			u.WaitClosed() // the handler signals before the provider counts its request down
			rc.mu.Lock()
			viewers := rc.viewers
			rc.mu.Unlock()
			if viewers != 0 || sl.inUse() != 0 || u.Open() != 0 || u.Requests() != 1 {
				t.Fatalf("%d viewers, %d slots, %d open and %d requests at the provider",
					viewers, sl.inUse(), u.Open(), u.Requests())
			}
		})
	}
}

// TestReceiveNoStreamFromHTMLSource is K31-S-03: a source that answers with a web page gives no
// stream; nothing of the page reaches a viewer, and there is no second attempt.
func TestReceiveNoStreamFromHTMLSource(t *testing.T) {
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		for range 2000 {
			_, _ = w.Write([]byte("<html><body><form>Login</form></body></html>\n"))
		}
	}))
	defer u.Close()
	sl := newSlots()
	rc, ended, err := startReceive(t, u, sl, 1)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := rc.attach()
	defer v.close()
	if n, _, err := v.read(context.Background(), make([]byte, copyChunk)); n != 0 || classify(err) != problemNotMPEGTS {
		t.Fatalf("viewer got %d bytes, err %v", n, err)
	}
	if p := <-ended; p != problemNotMPEGTS || u.Requests() != 1 {
		t.Fatalf("problem %s after %d requests", p, u.Requests())
	}
}

// TestSlots: one reception per HTTP login by default (5.6).
func TestSlots(t *testing.T) {
	type step struct {
		acquire, release int64
		want             error
	}
	cases := []struct {
		name  string
		steps []step
	}{
		{"one per source", []step{
			{acquire: 1}, {acquire: 1, want: errSlotsBusy}, {acquire: 2}, {release: 1}, {acquire: 1},
		}},
		{"release of a free source changes nothing", []step{{release: 7}, {acquire: 7}, {acquire: 7, want: errSlotsBusy}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newSlots()
			for i, st := range tc.steps {
				if st.release != 0 {
					s.release(srcLogin(st.release), true)
					continue
				}
				if err := s.acquire(srcLogin(st.acquire), forViewer); !errors.Is(err, st.want) || (st.want == nil && err != nil) {
					t.Fatalf("step %d: acquire(%d) = %v, want %v", i, st.acquire, err, st.want)
				}
			}
		})
	}
}

// TestSlotsRefusedOpenNothing: a reception refused for want of a slot never reaches the provider.
func TestSlotsRefusedOpenNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		sl   *slots
		want error
	}{
		{"source busy", func() *slots { s := newSlots(); _ = s.acquire(srcLogin(1), forViewer); return s }(), errSlotsBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, _ := streamingUpstream(t)
			if _, _, err := startReceive(t, u, tc.sl, 1); !errors.Is(err, tc.want) {
				t.Fatalf("receive: %v, want %v", err, tc.want)
			}
			if u.Connections() != 0 {
				t.Fatalf("%d connections at the provider", u.Connections())
			}
		})
	}
}

// TestReceiveRejoinAfterServerEnd: after the server ended the last fetch (new generation, slow
// viewer) the reception waits rejoinWait for the device; when it does not come, the reception ends.
// When the last viewer leaves on its own, the reception ends at once.
func TestReceiveRejoinAfterServerEnd(t *testing.T) {
	for _, tc := range []struct {
		name     string
		byServer bool
		rejoinIn time.Duration // 0: no rejoin
		endsAt   time.Duration // -1: keeps running
	}{
		{"viewer leaves", false, 0, 0},
		{"server ended, device returns", true, time.Second, -1},
		{"server ended, device stays away", true, 0, rejoinWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rc, _, w := startPiped(t)
				s := livetest.NewStream()
				feedPaced(t, w, s, s.GOP+1)
				v, _ := rc.attach()
				v.byServer = tc.byServer
				left := time.Now()
				v.close()
				if tc.rejoinIn > 0 {
					time.Sleep(tc.rejoinIn)
					v2, ok := rc.attach()
					if !ok {
						t.Fatal("reception ended before the device came back")
					}
					defer v2.close()
					// Long past rejoinWait the reception still receives and the device gets data.
					fed := feedPaced(t, w, s, 5*s.GOP)
					synctest.Wait()
					if st, p := rc.status(); st != stateReceiving || p != problemNone {
						t.Fatalf("status %s %s after the device came back", st, p)
					}
					buf := make([]byte, copyChunk)
					if err := v2.waitStart(context.Background()); err != nil {
						t.Fatal(err)
					}
					n, data, err := v2.read(context.Background(), buf)
					if err != nil || !data || n == 0 || len(fed) == 0 {
						t.Fatalf("the returned device reads %d bytes, data %v: %v", n, data, err)
					}
				}
				synctest.Wait()
				select {
				case <-rc.done:
					if tc.endsAt < 0 || time.Since(left) != tc.endsAt {
						t.Fatalf("ended %v after the last viewer left, want %v", time.Since(left), tc.endsAt)
					}
				default:
					if tc.endsAt >= 0 {
						<-rc.done
						if time.Since(left) != tc.endsAt {
							t.Fatalf("ended %v after the last viewer left, want %v", time.Since(left), tc.endsAt)
						}
					}
				}
			})
		})
	}
}

// TestFirstViewerBeforeTheStart (CI run 48651833715): a reception that ends at once, here with a
// login the provider rejects at the first connection, is ending before a viewer can attach to it.
// The service therefore attaches the first viewer to the prepared reception and starts it
// afterwards: that viewer sees the end as an error, the slot is free again.
func TestFirstViewerBeforeTheStart(t *testing.T) {
	const address = "http://198.51.100.7:8080" + testAddressPath
	src, err := source.NewHTTP(address)
	if err != nil {
		t.Fatal(err)
	}
	pipe := newPipeSource()
	pipe.setFail(source.ErrAuthRejected)
	sl := newSlots()
	ended := make(chan problem, 1)
	rc, err := prepare(sl, srcLogin(1), forViewer, src, pipe.open, newScrubber(address), discardLog(), func(p problem) { ended <- p })
	if err != nil {
		t.Fatal(err)
	}
	v, ok := rc.attach()
	if !ok {
		t.Fatal("a prepared reception took no viewer")
	}
	rc.start()
	if p := <-ended; p != problemAuthRejected {
		t.Fatalf("ended with %q, want %q", p, problemAuthRejected)
	}
	if _, ok := rc.attach(); ok {
		t.Fatal("a reception that ended took a viewer")
	}
	if err := v.waitStart(t.Context()); !errors.Is(err, source.ErrAuthRejected) {
		t.Fatalf("the first viewer got %v, want the end of the reception", err)
	}
	v.close()
	v.close()
	if err := sl.check(srcLogin(1)); err != nil {
		t.Fatalf("the slot is still taken: %v", err)
	}
	if len(pipe.openTimes()) != 1 {
		t.Fatalf("%d connections, want 1", len(pipe.openTimes()))
	}
}
