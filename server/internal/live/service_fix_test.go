package live

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/live/ts"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestServiceAuthRejectedNotRetried (review finding 1, K31-N-05): after a source rejected the
// login, the next fetches (the device fetches again and again) get no signal without a new
// connection, until the source is saved again, also with an unchanged address.
func TestServiceAuthRejectedNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		// Every fetch falls on a tick of the recheck (ten minutes, recheckEvery): without a stored
		// session it could end the fetch with 404 before the refusal.
		e.seedViewer()
		e.start()
		src := e.addSource("Eins", testAddress(1))
		e.pipe.setFail(source.ErrAuthRejected)
		for i := range 10 {
			if err := e.refused(viewerSession(1, 1, 10), src.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
				t.Fatalf("fetch %d: %v", i+1, err)
			}
			synctest.Wait()
			time.Sleep(10 * time.Minute)
		}
		if e.opens() != 1 {
			t.Fatalf("%d connections for ten fetches after 403, want 1", e.opens())
		}
		name := src.Name
		if _, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Name: &name}); err != nil {
			t.Fatal(err)
		}
		if err := e.refused(viewerSession(1, 1, 10), src.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatalf("after saving: %v", err)
		}
		if e.opens() != 2 {
			t.Fatalf("%d connections after saving the source, want 2", e.opens())
		}
	})
}

// TestServiceNotMPEGTSRetryAfterAMinute (review finding 1): a source that delivered no MPEG-TS
// (or an encrypted programme) gets no new connection for finalRetryAfter, then one attempt.
func TestServiceNotMPEGTSRetryAfterAMinute(t *testing.T) {
	for _, cause := range []error{fmt.Errorf("%w: html", ts.ErrNotMPEGTS), errEncrypted} {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t, false)
			e.start()
			ch := e.addSource("Eins", testAddress(1)).ChannelID
			e.pipe.setFail(cause)
			if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveNoSignal) {
				t.Fatalf("%v: %v", cause, err)
			}
			synctest.Wait()
			time.Sleep(finalRetryAfter - time.Second)
			if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveNoSignal) || e.opens() != 1 {
				t.Fatalf("%v within a minute: %v, %d connections", cause, err, e.opens())
			}
			time.Sleep(2 * time.Second)
			if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveNoSignal) || e.opens() != 2 {
				t.Fatalf("%v after a minute: %v, %d connections, want 2", cause, err, e.opens())
			}
		})
	}
}

// TestServiceReloadStaleSnapshotCannotWin (review finding 3): a reload that read the catalog
// before a change cannot apply its older snapshot after the reload of the change.
func TestServiceReloadStaleSnapshotCannotWin(t *testing.T) {
	e := newEnv(t, false)
	e.start()
	src := e.addSource("Alt", testAddress(1))
	read, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	e.s.reloadRead = func() {
		// Only the first reload stops here; a sync.Once would hold the second one as well.
		if first.CompareAndSwap(false, true) {
			close(read)
			<-release
		}
	}
	staleDone := make(chan error, 1)
	go func() { staleDone <- e.s.reload(context.Background()) }()
	<-read // the first reload holds the old snapshot
	updated := make(chan error, 1)
	go func() {
		name := "Neu"
		_, err := e.s.UpdateSource(context.Background(), src.ID, model.LiveSourceInput{Name: &name})
		updated <- err
	}()
	// Without the reload lock the update finishes here and the stale reload applies after it.
	select {
	case err := <-updated:
		updated <- err
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	if err := <-staleDone; err != nil {
		t.Fatal(err)
	}
	if err := <-updated; err != nil {
		t.Fatal(err)
	}
	if c := e.s.channelOf(src.ChannelID); c == nil || c.name != "Neu" {
		t.Fatalf("catalog holds %+v after both reloads, want the new name", c)
	}
}

// TestStreamContextErrors (review finding 5): when the fetch's context ends during the limits or
// the attach, the device leaving answers nothing (nil) and an end by the service answers 404; a
// raw context error never reaches the api.
func TestStreamContextErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		limited := viewerSession(1, 1, 10)
		limited.Profile.Effective.MaxStreams = 2

		e.watch.set(func(f *fakeWatch) { f.onCount = func() { e.s.EndSession(context.Background(), 1) } })
		if err := e.refused(limited, ch); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("ended by the service: %v, want not found", err)
		}

		var f *fetch
		gate := make(chan struct{})
		e.watch.set(func(w *fakeWatch) {
			w.onCount = func() {
				<-gate
				f.cancel()
			}
		})
		f = e.fetch(limited, ch)
		close(gate)
		if err := <-f.done; err != nil {
			t.Fatalf("device left: %v, want nil", err)
		}
		if e.opens() != 0 {
			t.Fatalf("%d connections", e.opens())
		}
	})
}

// TestStreamFetchesPerSession (review finding 6): a session runs at most maxFetchesPerSession
// fetches; a further one ends the session's oldest cleanly. Another session is not touched.
func TestStreamFetchesPerSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		other := e.fetch(viewerSession(2, 2, 20), ch)
		other.waitData(t)
		var fs []*fetch
		for i := range maxFetchesPerSession + 1 { // players of their own: a player runs one request
			f := e.fetch(viewerSession(1, 1, 10), ch, playerHeader, "p"+strconv.Itoa(i))
			f.waitData(t)
			fs = append(fs, f)
		}
		select {
		case err := <-fs[0].done:
			if err != nil {
				t.Fatalf("the oldest fetch ended with %v, want a clean end", err)
			}
		case <-time.After(time.Second):
			t.Fatal("the oldest fetch runs on")
		}
		synctest.Wait()
		for i, f := range append(fs[1:], other) {
			select {
			case err := <-f.done:
				t.Fatalf("fetch %d ended: %v", i, err)
			default:
			}
		}
		if p, _ := e.s.ActiveStreams(10, 1); p != maxFetchesPerSession {
			t.Fatalf("%d fetches of the session run, want %d", p, maxFetchesPerSession)
		}
	})
}

// syncBuffer is a log sink for one test.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestStreamDebugLogScrubbed (review finding 11): when a fetch ends with an error of the reception
// that carries text of the other side, the debug log gets it only through the scrubber.
func TestStreamDebugLogScrubbed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		var out syncBuffer
		e.s.log = slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))
		e.start()
		address := testAddress(1)
		ch := e.addSource("Eins", address).ChannelID
		f := e.fetch(viewerSession(1, 1, 10), ch)
		w := <-e.pipe.conns
		s := livetest.NewStream()
		feedPaced(t, w, s, 2*s.GOP)
		f.waitData(t)
		e.pipe.setFail(fmt.Errorf("%w: Get %q: 403", source.ErrAuthRejected, address))
		_ = w.Close()
		if err := <-f.done; err != nil {
			t.Fatal(err)
		}
		logged := out.String()
		if !strings.Contains(logged, "live fetch ended") {
			t.Fatalf("no debug line: %s", logged)
		}
		for _, secret := range []string{"pw-FAKE", "iptvuser", "tok-FAKE"} {
			if strings.Contains(logged, secret) {
				t.Fatalf("log holds %q: %s", secret, logged)
			}
		}
	})
}

// TestServiceStopRefusesNewFetch (review finding 13): a fetch admitted after Stop gets 404 and
// starts no reception.
func TestServiceStopRefusesNewFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		e.s.Stop()
		if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("after Stop: %v", err)
		}
		if e.opens() != 0 || e.s.warm(ch) {
			t.Fatal("a reception started after Stop")
		}
	})
}

// TestWatchTimeFlushRetries (review finding 14): credits that could not be written are kept and
// written by the next flush.
func TestWatchTimeFlushRetries(t *testing.T) {
	e := newEnv(t, false)
	now := time.Now()
	e.s.now = func() time.Time { return now }
	w := &watcher{profile: model.Profile{ID: 10}}
	e.s.credit(w)
	now = now.Add(800 * time.Millisecond)
	e.s.credit(w)
	e.s.flush(t.Context()) // profile 10 does not exist yet: the write fails
	if len(e.s.credits) == 0 {
		t.Fatal("the failed credits were dropped")
	}
	e.seedViewer()
	e.s.flush(t.Context())
	var played int64
	if err := e.db.Read.QueryRowContext(t.Context(), `SELECT COALESCE(SUM(played_ms), 0) FROM live_watch_time WHERE profile_id = 10`).Scan(&played); err != nil {
		t.Fatal(err)
	}
	if played != 800 || len(e.s.credits) != 0 {
		t.Fatalf("%d ms written, %d credits left", played, len(e.s.credits))
	}
}

// TestServiceStopTwiceConcurrently (addition to review finding 13): Stop is idempotent and safe to
// call concurrently (the HTTP server's shutdown hook and the deferred call of main). With running
// fetches both calls return, the fetches end, and the last flush runs once.
func TestServiceStopTwiceConcurrently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		f1 := e.fetch(viewerSession(1, 1, 10), ch)
		f2 := e.fetch(viewerSession(2, 2, 20), ch)
		f1.waitData(t)
		f2.waitData(t)
		var flushes atomic.Int32
		e.s.stopFlush = func(ctx context.Context) {
			flushes.Add(1)
			e.s.flush(ctx)
		}
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(e.s.Stop)
		}
		wg.Wait()
		for _, f := range []*fetch{f1, f2} {
			if err := <-f.done; err != nil {
				t.Fatalf("fetch ended with %v", err)
			}
		}
		e.s.Stop()
		if n := flushes.Load(); n != 1 {
			t.Fatalf("%d last flushes, want 1", n)
		}
		e.s.mu.Lock()
		recs := len(e.s.recs)
		e.s.mu.Unlock()
		if recs != 0 {
			t.Fatalf("%d receptions left", recs)
		}
	})
}
