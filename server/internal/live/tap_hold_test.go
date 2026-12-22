package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The attempts of a reception that holds on for a recording (concept 32, K32-T-06) and the viewers
// of its login: the hold teaches the login no lock time and never stands before a viewer.

// heldCtx marks ctx as the one attempt of a hold, as reception.attemptCtx does.
func heldCtx(ctx context.Context) context.Context {
	return context.WithValue(ctx, heldAttempt{}, func() bool { return false })
}

func (c *connCount) add(n int) {
	c.mu.Lock()
	c.open += n
	c.most = max(c.most, c.open)
	c.mu.Unlock()
}

// secondSession stores login session 2 of the viewer of seedViewer, for a second fetch at the
// same time (the recheck ends the fetches of a session the database does not know).
func (e *env) secondSession() {
	e.t.Helper()
	if _, err := e.db.Write.ExecContext(e.t.Context(), `INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at)
		VALUES (2, 'h2', 1, 10, 0, 0, 4102444800000)`); err != nil {
		e.t.Fatal(err)
	}
}

// TestHeldAttemptTeachesNoLockTime: a provider that refuses the attempt of a hold for its limit
// teaches the login nothing. The lock time stays what the ladder before it learned, it does not
// start anew and nothing is stored, however often the hold tries; a setup right after such a
// refusal does not wait.
func TestHeldAttemptTeachesNoLockTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginKey("198.51.100.7:80|u")
		var stored []time.Duration
		sl.learned = func(_ loginKey, d time.Duration) { stored = append(stored, d) }
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 2, limited: true}})
		open := gated(sl, key, func(context.Context) (io.ReadCloser, error) {
			return nil, &source.StatusError{Code: 509}
		}, nil)
		for range 2 { // the ladder of a reception: it learns 1 s and 2 s
			if _, err := open(t.Context()); !limitRefusal(err) {
				t.Fatalf("open: %v", err)
			}
		}
		learned := sl.lockOf(key)
		if learned != 2*lockFirst {
			t.Fatalf("lock time %v after two refusals", learned)
		}
		for i := range 8 {
			time.Sleep(tapRetryEvery)
			at := time.Now()
			if _, err := open(heldCtx(t.Context())); !limitRefusal(err) || time.Since(at) != 0 {
				t.Fatalf("attempt %d of the hold: %v after %v", i, err, time.Since(at))
			}
			if got, left := sl.lockOf(key), sl.lockLeft(key); got != learned || left != 0 {
				t.Fatalf("after attempt %d of the hold: lock time %v, %v of it left, want %v and none", i, got, left, learned)
			}
			done, err := sl.setup(t.Context(), key)
			if err != nil || time.Since(at) != 0 {
				t.Fatalf("a setup after attempt %d of the hold waited %v: %v", i, time.Since(at), err)
			}
			done(false)
		}
		if !slices.Equal(stored, []time.Duration{lockFirst, 2 * lockFirst}) {
			t.Fatalf("lock times stored: %v, want only those of the ladder", stored)
		}
	})
}

// TestHeldAttemptGivesTheQueueUp: the attempt of a hold never stands before another setup of its
// login. It does not begin while the queue is taken; it is given up when a setup joins the queue
// while it waits for the lock time or for its connection, and the setup goes on at once. A
// connection that is up is never cut, and a stopped reception gets the error of its context.
func TestHeldAttemptGivesTheQueueUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key, free := loginKey("198.51.100.7:80|u"), loginKey("multicast")
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 4, limited: true}, free: {capacity: 4}})
		var opened atomic.Int32
		hangs := func(ctx context.Context) (io.ReadCloser, error) { // a provider that does not answer
			opened.Add(1)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		held := func(ctx context.Context, k loginKey, open opener) chan error {
			res := make(chan error, 1)
			go func() {
				_, err := sl.openHeld(ctx, k, open, nil)
				res <- err
			}()
			synctest.Wait()
			return res
		}
		// setup joins the queue as the connection of a viewer does; it must not wait.
		setup := func(when string, wait time.Duration) {
			t.Helper()
			at := time.Now()
			done, err := sl.setup(t.Context(), key)
			if err != nil || time.Since(at) != wait {
				t.Fatalf("%s: the setup of a viewer waited %v, want %v: %v", when, time.Since(at), wait, err)
			}
			done(false)
		}

		// The queue is taken: the attempt does not begin.
		done, err := sl.setup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		if err := <-held(t.Context(), key, hangs); !errors.Is(err, errTapYielded) || opened.Load() != 0 {
			t.Fatalf("with the queue taken: %v, %d connection attempts", err, opened.Load())
		}
		done(false)

		// Its connection does not come up and a viewer joins the queue.
		res := held(t.Context(), key, hangs)
		if opened.Load() != 1 || !sl.queued(key) {
			t.Fatalf("the attempt did not begin: %d connection attempts", opened.Load())
		}
		setup("while the attempt waits for its connection", 0)
		if err := <-res; !errors.Is(err, errTapYielded) {
			t.Fatalf("the attempt that gave way: %v", err)
		}

		// It waits for the lock time and a viewer joins the queue.
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 4, limited: true, lockMS: 5000}, free: {capacity: 4}})
		if err := sl.acquire(key, forViewer); err != nil {
			t.Fatal(err)
		}
		sl.release(key, true) // a connection closed: the lock time runs
		res = held(t.Context(), key, hangs)
		time.Sleep(time.Second)
		setup("while the attempt waits for the lock time", 4*time.Second) // only what is left of the lock
		if err := <-res; !errors.Is(err, errTapYielded) || opened.Load() != 1 {
			t.Fatalf("the attempt that waited for the lock: %v, %d connection attempts", err, opened.Load())
		}
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 4, limited: true}, free: {capacity: 4}})

		// A connection that is up is never cut: its context outlives every later setup.
		var streamCtx context.Context
		var up atomic.Bool
		body, err := sl.openHeld(t.Context(), key, func(ctx context.Context) (io.ReadCloser, error) {
			streamCtx = ctx
			return io.NopCloser(strings.NewReader("")), nil
		}, &up)
		if err != nil || body == nil || !up.Load() || sl.queued(key) {
			t.Fatalf("an attempt that connects: %v, opened %v, queue taken %v", err, up.Load(), sl.queued(key))
		}
		setup("after the attempt connected", 0)
		setup("after the attempt connected", 0)
		if streamCtx.Err() != nil {
			t.Fatal("a later setup ended the context of a connection that is up")
		}

		// The reception is stopped while its attempt waits: the error of its context, the queue free.
		ctx, cancel := context.WithCancel(t.Context())
		res = held(ctx, key, hangs)
		cancel()
		if err := <-res; !errors.Is(err, context.Canceled) || errors.Is(err, errTapYielded) || sl.queued(key) {
			t.Fatalf("a stopped attempt: %v, queue taken %v", err, sl.queued(key))
		}

		// An error of the source comes back as it is.
		if _, err := sl.openHeld(t.Context(), key, func(context.Context) (io.ReadCloser, error) { return nil, errGone }, nil); !errors.Is(err, errGone) || sl.queued(key) {
			t.Fatalf("a failed attempt: %v, queue taken %v", err, sl.queued(key))
		}

		// A login without a limit has no queue: the attempt only opens.
		up.Store(false)
		if _, err := sl.openHeld(t.Context(), free, func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		}, &up); err != nil || !up.Load() {
			t.Fatalf("an attempt on a login without a limit: %v, opened %v", err, up.Load())
		}
	})
}

// TestTapHoldKeepsTheLockTimeOfTheLogin (concept 32, K32-T-06 «Limit»): a recording whose provider
// refuses it for its limit holds on and tries without end. That teaches the login no more than a
// reception without a tap learns before it ends: the lock time, in the service and in the
// database, is the same after any number of rounds, and it does not run. A viewer of another
// channel of the login starts without a wait, while the recording holds on and after it gave up.
func TestTapHoldKeepsTheLockTimeOfTheLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.secondSession()
		e.start()
		e.feed()
		ref := e.insertChannels(model.LiveSourceList, 2, 1, 1)[0]
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 10)
		cat := e.s.cat.Load()
		refKey, key := cat.byID[ref].login, cat.byID[ch[0]].login
		stored := func(channelID int64) string {
			t.Helper()
			return e.text(`SELECT lock_ms FROM live_sources WHERE id = ?`, cat.byID[channelID].sourceID)
		}
		time.Sleep(restartHold)
		limit := &source.StatusError{Code: 429}

		// Without a recording: the provider refuses a viewer twice, the reception ends.
		e.pipe.setFail(limit)
		if err := e.refused(viewerSession(1, 1, 10), ref); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("a viewer at the limit of the provider: %v", err)
		}
		synctest.Wait()
		want, wantStored := e.s.slots.lockOf(refKey), stored(ref)
		if want != 2*lockFirst || wantStored != "2000" {
			t.Fatalf("lock time %v, stored %s ms after a reception without a tap", want, wantStored)
		}

		// With one: the same ladder, then one attempt per round, for five minutes.
		opens := e.opens()
		began := time.Now()
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		round := max(tapRetryEvery, lockMax)
		attempts := []time.Duration{0, lockFirst}
		for at := lockFirst + round; at <= 5*time.Minute; at += round {
			attempts = append(attempts, at)
		}
		if got := since(began, e.pipe.openTimes()[opens:]); !slices.Equal(got, attempts) {
			t.Fatalf("attempts at %v, want %v", got, attempts)
		}
		same := func(when string) {
			t.Helper()
			if got, left, db := e.s.slots.lockOf(key), e.s.slots.lockLeft(key), stored(ch[0]); got != want || left != 0 || db != wantStored {
				t.Fatalf("%s: lock time %v with %v left, stored %s ms; want %v with none left, stored %s ms", when, got, left, db, want, wantStored)
			}
		}
		same("after the rounds of the hold")
		if l.ended() != nil || e.s.slots.inUse() != 1 {
			t.Fatalf("the tap ended with %v, %d slots", l.ended(), e.s.slots.inUse())
		}

		// A viewer of another channel of the login, between two rounds: its connection opens at once.
		time.Sleep(10 * time.Second)
		e.pipe.setFail(nil)
		opens = e.opens()
		came := time.Now()
		b := e.fetch(viewerSession(1, 1, 10), ch[1])
		b.waitData(t)
		if at := e.pipe.openTimes()[opens]; !at.Equal(came) {
			t.Fatalf("the connection of the viewer opened %v after its start", at.Sub(came))
		}
		e.pipe.setFail(limit)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		same("with a viewer beside the hold")
		if !e.s.warm(ch[1]) || l.ended() != nil {
			t.Fatalf("the viewer's channel runs %v, the tap ended with %v", e.s.warm(ch[1]), l.ended())
		}

		// The recording gives up: nothing of it stays with the login.
		tap.Close()
		synctest.Wait()
		same("after the recording gave up")
		if e.s.warm(ch[0]) || e.s.slots.inUse() != 1 {
			t.Fatalf("after the tap: reception %v, %d slots", e.s.warm(ch[0]), e.s.slots.inUse())
		}
		e.pipe.setFail(nil)
		opens = e.opens()
		came = time.Now()
		a := e.fetch(viewerSession(2, 1, 10), ch[0])
		a.waitData(t)
		if at := e.pipe.openTimes()[opens]; !at.Equal(came) {
			t.Fatalf("the connection of a viewer after the recording opened %v after its start", at.Sub(came))
		}
	})
}

// TestTapHoldGivesWayToAViewerStart: the attempt of a hold whose provider does not answer holds no
// viewer up. A viewer who starts another channel of the login meanwhile opens its connection at
// once: the attempt is given up, the round failed, and the hold tries again a round later. The
// provider never sees more connections than the login has slots.
func TestTapHoldGivesWayToAViewerStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		var hang atomic.Bool
		c := &connCount{}
		e.s.openFor = func(int64) opener {
			return func(ctx context.Context) (io.ReadCloser, error) {
				c.add(1) // the provider counts a connection from its setup on
				if hang.CompareAndSwap(true, false) {
					<-ctx.Done() // it does not answer
					c.add(-1)
					return nil, ctx.Err()
				}
				body, err := e.pipe.open(ctx)
				if err != nil {
					c.add(-1)
					return nil, err
				}
				return &countedConn{ReadCloser: body, c: c}, nil
			}
		}
		e.start()
		conns := e.feedKeeping()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		time.Sleep(restartHold)
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(15 * time.Second)

		e.pipe.setFail(errGone)
		conns.breakAll()
		time.Sleep(40 * time.Second) // the ladder ended after 18.5 s; the hold tries 30 s later
		e.pipe.setFail(nil)
		hang.Store(true)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if hang.Load() {
			t.Fatal("the hold did not try")
		}

		opens := e.opens()
		came := time.Now()
		f := e.fetch(viewerSession(1, 1, 10), ch[1])
		f.waitData(t)
		if at := e.pipe.openTimes()[opens]; !at.Equal(came) {
			t.Fatalf("the connection of the viewer opened %v after its start, behind the attempt of the hold", at.Sub(came))
		}
		synctest.Wait()
		if e.opens() != opens+1 || l.ended() != nil {
			t.Fatalf("%d connections, the tap ended with %v", e.opens()-opens, l.ended())
		}

		// The round of the hold failed; the next one connects.
		time.Sleep(time.Until(came.Add(tapRetryEvery)))
		settle()
		if at := e.pipe.openTimes(); len(at) != opens+2 || at[opens+1].Sub(came) != tapRetryEvery {
			t.Fatalf("%d connections after the next round of the hold", len(at)-opens)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		l.check(t, streamRef(1000), TapSeamDisturbed)
		if n := c.highest(); n > 2 {
			t.Fatalf("%d connections at the provider at the same time, the login has two slots", n)
		}
	})
}

// TestTapHoldSkipsItsRoundForAViewer: a hold does not begin an attempt while a viewer of its login
// starts or while a connection of the login is being set up. The round is skipped, the next one
// follows a round later.
func TestTapHoldSkipsItsRoundForAViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		var hang atomic.Bool
		gate := make(chan struct{})
		e.s.openFor = func(int64) opener {
			return func(ctx context.Context) (io.ReadCloser, error) {
				if hang.CompareAndSwap(true, false) {
					select { // a provider that takes its time
					case <-gate:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return e.pipe.open(ctx)
			}
		}
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		time.Sleep(restartHold)
		e.pipe.setFail(errGone)
		began := time.Now()
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(20 * time.Second) // the ladder ended after 18.5 s; the rounds follow every 30 s
		synctest.Wait()
		opens := e.opens()
		if opens != 1+len(recoveryWaits) {
			t.Fatalf("%d attempts in the ladder", opens)
		}

		// A viewer of the login starts (its fetch has not taken its slot yet).
		started := e.s.viewerStart(e.s.channelOf(ch[1]))
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if e.opens() != opens {
			t.Fatalf("%d attempts of the hold while a viewer of the login starts", e.opens()-opens)
		}
		started()
		time.Sleep(tapRetryEvery)
		synctest.Wait()
		if at := e.pipe.openTimes(); len(at) != opens+1 || (at[opens].Sub(began)-18500*time.Millisecond)%tapRetryEvery != 0 {
			t.Fatalf("%d attempts in the round after the viewer started", len(at)-opens)
		}

		// The connection of a viewer of the login is being set up when the round comes.
		time.Sleep(25 * time.Second)
		opens = e.opens()
		hang.Store(true)
		f := e.fetch(viewerSession(1, 1, 10), ch[1])
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if hang.Load() || e.opens() != opens {
			t.Fatalf("%d attempts of the hold while a connection of the login is being set up", e.opens()-opens)
		}
		e.pipe.setFail(nil)
		close(gate)
		f.waitData(t)
		time.Sleep(tapRetryEvery + 5*time.Second)
		synctest.Wait()
		if e.opens() != opens+2 || l.size() == 0 || l.ended() != nil {
			t.Fatalf("after the viewer connected: %d connections, the tap read %d bytes and ended with %v", e.opens()-opens, l.size(), l.ended())
		}
	})
}

// TestHoldOnOfAStoppedReception: a stop can reach a reception exactly when its loop asks holdOn,
// after the last check of its context. With a tap the reception then ends as stopped, at once and
// without a wait, so the tap learns the reason of the stop and not «disturbed». Without a tap the
// answer is the error of the source, stopped or not, as it was before there were taps.
func TestHoldOnOfAStoppedReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rc := newReception(newPipeSource().open, discardLog(), noScrub, nil)
		tap := tapOf(t, rc)
		rc.stop()
		at := time.Now()
		if err := rc.holdOn(errGone, time.Minute); !errors.Is(err, errStopped) || time.Since(at) != 0 {
			t.Fatalf("a stopped reception with a tap: %v after %v, want stopped at once", err, time.Since(at))
		}
		limit := fmt.Errorf("%w: %w", errLimitRefused, &source.StatusError{Code: 509})
		if err := rc.holdOn(limit, time.Minute); !errors.Is(err, errStopped) {
			t.Fatalf("a stopped reception with a tap at the limit: %v", err)
		}
		tap.Close()

		for _, stopped := range []bool{false, true} {
			rc := newReception(newPipeSource().open, discardLog(), noScrub, nil)
			if stopped {
				rc.stop()
			}
			for _, in := range []error{errGone, limit} {
				if err := rc.holdOn(in, time.Minute); err != in || time.Since(at) != 0 { //nolint:errorlint // the very error, unchanged
					t.Fatalf("without a tap (stopped %v): %v after %v, want the error of the source at once", stopped, err, time.Since(at))
				}
			}
			rc.stop()
		}
	})
}

// TestTapStoppedWhileItHoldsOn (concept 32 section 5.5): a reception that holds on for a recording
// is stopped, while it waits for its next attempt or while that attempt waits for the provider.
// The tap ends with the reason of the stop («shutdown», «source_changed»), the stop is no problem
// in the log, the slot is free and the reception is gone.
func TestTapStoppedWhileItHoldsOn(t *testing.T) {
	stops := []struct {
		name string
		stop func(t *testing.T, e *env, ch int64)
		want TapReason
	}{
		{"the server stops", func(_ *testing.T, e *env, _ int64) { e.s.Stop() }, TapShutdown},
		{"the address of the channel changed", func(t *testing.T, e *env, ch int64) {
			if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET http_user_agent = 'Other/2.0' WHERE id = ?`, ch); err != nil {
				t.Fatal(err)
			}
			if err := e.s.reload(t.Context()); err != nil {
				t.Fatal(err)
			}
		}, TapSourceChanged},
	}
	for _, tc := range stops {
		for _, attempt := range []bool{false, true} {
			name := tc.name + " while it waits"
			if attempt {
				name = tc.name + " during its attempt"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					e := newEnv(t, false)
					out := &syncBuffer{}
					e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
					var hang atomic.Bool
					e.s.openFor = func(int64) opener {
						return func(ctx context.Context) (io.ReadCloser, error) {
							if hang.CompareAndSwap(true, false) {
								<-ctx.Done() // a provider that does not answer
								return nil, ctx.Err()
							}
							return e.pipe.open(ctx)
						}
					}
					e.start()
					conns := e.feedKeeping()
					ch := e.insertChannels(model.LiveSourceList, 2, 1, 1)[0]
					time.Sleep(restartHold)
					tap := e.openTap(ch)
					l := readTap(t, tap)
					time.Sleep(5 * time.Second)
					e.pipe.setFail(errGone)
					conns.breakAll()
					time.Sleep(30 * time.Second) // the ladder ended after 18.5 s, the hold tries 30 s later
					if attempt {
						hang.Store(true)
						time.Sleep(20 * time.Second)
					}
					synctest.Wait()
					if hang.Load() || l.ended() != nil || e.s.slots.inUse() != 1 {
						t.Fatalf("before the stop: no attempt began %v, tap ended %v, %d slots", hang.Load(), l.ended(), e.s.slots.inUse())
					}

					tc.stop(t, e, ch)
					if got := l.endReason(t); got != tc.want {
						t.Fatalf("reason %q, want %q", got, tc.want)
					}
					synctest.Wait()
					if e.s.slots.inUse() != 0 || e.s.warm(ch) {
						t.Fatalf("after the stop: %d slots, reception %v", e.s.slots.inUse(), e.s.warm(ch))
					}
					logged := out.String()
					if n := len(receptionLines(t, logged, "live reception disturbed")); n != 1 {
						t.Fatalf("%d Warn lines, want the one of the outage and none for the stop", n)
					}
					if r := receptionLines(t, logged, "live reception ended"); len(r) != 1 || r[0]["reason"] != endStopped {
						t.Fatalf("lines of the end: %v", r)
					}
				})
			})
		}
	}
}

// TestSlotSignalAfterAViewerStart (concept 32, K32-T-05): a recording is refused because a viewer
// of its login starts (K32-T-52). The start ends without a slot given back and without a
// reception left: the viewer was refused for its limit of streams. The hint comes all the same,
// the grace after the start ended, and the recording gets the free slot.
func TestSlotSignalAfterAViewerStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		time.Sleep(restartHold + time.Minute)
		hint := make(chan struct{}, 1)
		defer e.s.NotifySlots(hint)()

		// The check of the viewer's limits takes three seconds and refuses it then.
		e.watch.set(func(f *fakeWatch) {
			f.profile = 1
			f.onCount = func() { time.Sleep(3 * time.Second) }
		})
		session := viewerSession(1, 1, 10)
		session.Profile.Effective.MaxStreams = 1
		f := e.fetch(session, ch[0])
		time.Sleep(time.Second)
		e.noTap(ch[1], ErrTapNoSlot, "while a viewer of the login starts")
		var limit *model.StreamLimitError
		if err := <-f.done; !errors.As(err, &limit) {
			t.Fatalf("the viewer over its limit of streams: %v", err)
		}
		ended := time.Now()
		if e.opens() != 0 || e.s.slots.inUse() != 0 {
			t.Fatalf("the refused viewer: %d connections, %d slots", e.opens(), e.s.slots.inUse())
		}
		select {
		case <-hint:
			t.Fatal("a hint before the grace after the start")
		default:
		}
		select {
		case <-hint:
		case <-time.After(time.Minute):
			t.Fatal("no hint after the start of the viewer ended")
		}
		if d := time.Since(ended); d != tapGrace {
			t.Fatalf("the hint came %v after the start ended, want %v", d, tapGrace)
		}
		e.openTap(ch[1])
		time.Sleep(time.Minute) // the slot of the probe of this tap is none: nothing else is due
		synctest.Wait()
		select {
		case <-hint:
			t.Fatal("a hint without a cause")
		default:
		}
	})
}

// TestSlotSignalAfterTheRestartHold (concept 32, K32-T-25 and K32-T-05): a recording refused in
// the first 60 s after a start of the server gets the hint once the hold ended, the grace after
// it, once. The timer runs only while somebody listens.
func TestSlotSignalAfterTheRestartHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 1, 1)[0]
		timer := func() bool {
			e.s.tmu.Lock()
			defer e.s.tmu.Unlock()
			return e.s.holdTimer != nil
		}
		if timer() {
			t.Fatal("a timer of the hold without a listener")
		}
		first := make(chan struct{}, 1)
		stop := e.s.NotifySlots(first)
		e.noTap(ch, ErrTapNoSlot, "right after the start")
		time.Sleep(10 * time.Second)
		stop()
		if timer() {
			t.Fatal("the timer of the hold runs on after its last listener left")
		}
		time.Sleep(10 * time.Second)
		hint := make(chan struct{}, 1)
		defer e.s.NotifySlots(hint)()
		e.noTap(ch, ErrTapNoSlot, "inside the hold")

		select {
		case <-hint:
		case <-time.After(5 * time.Minute):
			t.Fatal("no hint after the hold ended")
		}
		if d := time.Since(began); d != restartHold+tapGrace {
			t.Fatalf("the hint came %v after the start, want %v", d, restartHold+tapGrace)
		}
		tap := e.openTap(ch)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		select {
		case <-hint:
			t.Fatal("a second hint for the end of the hold")
		case <-first:
			t.Fatal("a hint for a listener that left")
		default:
		}
		tap.Close()

		// A listener that comes after the hold starts no timer.
		late := make(chan struct{}, 1)
		defer e.s.NotifySlots(late)()
		e.s.tmu.Lock()
		armed := e.s.holdTimer
		e.s.tmu.Unlock()
		if armed != nil && armed.Stop() {
			t.Fatal("a timer of the hold was started after the hold")
		}
	})
}

// TestAttemptOfAHeldReception: which connection attempts of a reception are those of a hold
// (attemptCtx). None before its first hold, so its first ladder learns as ever. After it every one
// while it runs for its taps alone, a conversion that reads it included. None while a viewer
// watches, and none once its last tap is gone.
func TestAttemptOfAHeldReception(t *testing.T) {
	rc := newReception(newPipeSource().open, discardLog(), noScrub, nil)
	defer rc.stop()
	rc.linger = time.Minute
	held := func() bool { return rc.attemptCtx().Value(heldAttempt{}) != nil }
	tap := tapOf(t, rc)
	if held() {
		t.Fatal("an attempt before the first hold is one of a hold")
	}
	rc.mu.Lock()
	rc.heldErr = errGone // it held on once (holdOn)
	rc.mu.Unlock()
	if !held() {
		t.Fatal("an attempt of a reception that held on and runs for its tap alone is none of a hold")
	}
	v, ok := rc.attach()
	if !ok || held() {
		t.Fatalf("with a viewer (attached %v): the attempt is one of a hold", ok)
	}
	feed, ok := rc.attachFeed()
	if !ok || held() {
		t.Fatalf("with a viewer and a conversion (attached %v): the attempt is one of a hold", ok)
	}
	v.close()
	if !held() {
		t.Fatal("after the viewer left, read by its tap and a conversion: the attempt is none of a hold")
	}
	feed.close()
	if !held() {
		t.Fatal("after the viewer left: the attempt is none of a hold")
	}
	tap.Close()
	if held() {
		t.Fatal("without a tap: the attempt is one of a hold")
	}
}

// TestTapHoldTeachesNothingAfterItRecovered (concept 32, K32-T-06 «Limit»): a provider takes the
// connection of a recording and refuses it in turn, as one whose slot another device of the account
// takes now and then. Once the reception held on it teaches the login nothing any more, also on the
// ladder after it recovered: the lock time, in the service and in the database, stays what the
// first ladder learned, cycle after cycle, where every ladder would else add two lessons up to
// lockMax. Its attempts keep the lock time among themselves: the second one of a ladder follows
// the first after it. A viewer of another channel of the login starts without a wait, also right
// after such a refusal, while the next attempt of the hold waits its lock time.
func TestTapHoldTeachesNothingAfterItRecovered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		conns := e.feedKeeping()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 10)
		cat := e.s.cat.Load()
		key := cat.byID[ch[0]].login
		stored := func() string {
			t.Helper()
			return e.text(`SELECT lock_ms FROM live_sources WHERE id = ?`, cat.byID[ch[0]].sourceID)
		}
		time.Sleep(restartHold)
		limit := &source.StatusError{Code: 509}
		round := max(tapRetryEvery, lockMax)

		// The first ladder, as ever: the reception learns 1 s and 2 s, then it holds on.
		e.pipe.setFail(limit)
		opens := e.opens()
		began := time.Now()
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		want, wantStored := e.s.slots.lockOf(key), stored()
		if got := since(began, e.pipe.openTimes()[opens:]); !slices.Equal(got, []time.Duration{0, lockFirst}) || want != 2*lockFirst || wantStored != "2000" {
			t.Fatalf("the first ladder: attempts at %v, lock time %v, stored %s ms", got, want, wantStored)
		}
		same := func(when string) {
			t.Helper()
			if got, left, db := e.s.slots.lockOf(key), e.s.slots.lockLeft(key), stored(); got != want || left != 0 || db != wantStored {
				t.Fatalf("%s: lock time %v with %v left, stored %s ms; want %v with none left, stored %s ms", when, got, left, db, want, wantStored)
			}
		}
		// The provider takes the next attempt of the hold.
		e.pipe.setFail(nil)
		time.Sleep(time.Until(began.Add(lockFirst + round + 15*time.Second)))
		synctest.Wait()
		if e.opens() != opens+3 || l.size() == 0 || l.ended() != nil {
			t.Fatalf("%d connections, %d bytes read, the tap ended with %v", e.opens()-opens, l.size(), l.ended())
		}

		for cycle := range 3 {
			// The connection breaks and the provider refuses again: two attempts, the second one the
			// lock time after the first, then one per round.
			read := l.size()
			opens = e.opens()
			e.pipe.setFail(limit)
			broke := time.Now()
			conns.breakAll()
			time.Sleep(want + 2*round + 5*time.Second)
			synctest.Wait()
			attempts := []time.Duration{0, want, want + round, want + 2*round}
			if got := since(broke, e.pipe.openTimes()[opens:]); !slices.Equal(got, attempts) {
				t.Fatalf("cycle %d: attempts %v after the break, want %v", cycle, got, attempts)
			}
			same(fmt.Sprintf("cycle %d, after the rounds of the hold", cycle))
			if l.ended() != nil || e.s.slots.inUse() != 1 {
				t.Fatalf("cycle %d: the tap ended with %v, %d slots", cycle, l.ended(), e.s.slots.inUse())
			}
			// It takes the next attempt again.
			e.pipe.setFail(nil)
			time.Sleep(time.Until(broke.Add(want + 3*round + 15*time.Second)))
			synctest.Wait()
			if e.opens() != opens+5 || l.size() <= read || l.ended() != nil {
				t.Fatalf("cycle %d: %d connections, %d bytes more, the tap ended with %v", cycle, e.opens()-opens, l.size()-read, l.ended())
			}
			same(fmt.Sprintf("cycle %d, after the recording came back", cycle))
		}

		// Right after a refusal the next attempt of the hold waits its lock time; a viewer of the
		// login does not, and does not wait for that attempt either.
		opens = e.opens()
		e.pipe.setFail(limit)
		broke := time.Now()
		conns.breakAll()
		time.Sleep(want / 2)
		synctest.Wait()
		if n := e.opens() - opens; n != 1 {
			t.Fatalf("%d attempts within half the lock time after the break, want one", n)
		}
		e.pipe.setFail(nil)
		came := time.Now()
		b := e.fetch(viewerSession(1, 1, 10), ch[1])
		b.waitData(t)
		if at := e.pipe.openTimes(); len(at) < opens+2 || !at[opens+1].Equal(came) {
			t.Fatalf("the connection of the viewer did not open at its start, right after a refusal of the hold")
		}
		// The recording comes back behind the viewer, its lock time after the refusal.
		time.Sleep(time.Until(broke.Add(want + 5*time.Second)))
		synctest.Wait()
		if at := e.pipe.openTimes(); len(at) != opens+3 || at[opens+2].Sub(broke) != want {
			t.Fatalf("connections %v after the break, want the hold again %v after it", since(broke, at[opens:]), want)
		}
		same("with a viewer beside the recording")
		if !e.s.warm(ch[1]) || l.ended() != nil || e.s.slots.inUse() != 2 {
			t.Fatalf("the viewer's channel runs %v, the tap ended with %v, %d slots", e.s.warm(ch[1]), l.ended(), e.s.slots.inUse())
		}

		// The recording gives up: the lock time of the login is what the first ladder learned.
		tap.Close()
		synctest.Wait()
		if got, db := e.s.slots.lockOf(key), stored(); got != want || db != wantStored || e.s.warm(ch[0]) || e.s.slots.inUse() != 1 {
			t.Fatalf("after the recording gave up: lock time %v, stored %s ms, reception %v, %d slots", got, db, e.s.warm(ch[0]), e.s.slots.inUse())
		}
	})
}

// TestViewerOfAHoldAttemptLearnsAsEver (W-1): a viewer attaches to a reception that runs for its
// tap alone while an attempt of its hold waits for the provider, on the ladder after it recovered.
// The provider refuses that attempt for its limit. The viewer is then treated as on the way of the
// viewers: the refusal teaches the login its lock time (in the service and in the database), and
// the next attempt, the viewer's own, waits for it. The reception does not hold on after a second
// refusal right behind the first, which would end the stream of the viewer.
func TestViewerOfAHoldAttemptLearnsAsEver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		var hang atomic.Bool
		gate := make(chan struct{})
		e.s.openFor = func(int64) opener {
			return func(ctx context.Context) (io.ReadCloser, error) {
				if hang.CompareAndSwap(true, false) {
					select { // a provider that takes its time to answer
					case <-gate:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return e.pipe.open(ctx)
			}
		}
		e.start()
		conns := e.feedKeeping()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 10)
		cat := e.s.cat.Load()
		key := cat.byID[ch[0]].login
		stored := func() string {
			t.Helper()
			return e.text(`SELECT lock_ms FROM live_sources WHERE id = ?`, cat.byID[ch[0]].sourceID)
		}
		time.Sleep(restartHold)
		limit := &source.StatusError{Code: 509}
		round := max(tapRetryEvery, lockMax)

		// The first ladder learns 1 s and 2 s, the hold takes the connection again.
		e.pipe.setFail(limit)
		began := time.Now()
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		want := e.s.slots.lockOf(key)
		e.pipe.setFail(nil)
		time.Sleep(time.Until(began.Add(lockFirst + round + 15*time.Second)))
		synctest.Wait()
		if want != 2*lockFirst || stored() != "2000" || l.size() == 0 || l.ended() != nil {
			t.Fatalf("before the break: lock time %v, stored %s ms, %d bytes read, the tap ended with %v", want, stored(), l.size(), l.ended())
		}

		// The connection breaks; the first attempt of the ladder is one of the hold and waits for
		// the provider. A viewer of the same channel attaches meanwhile.
		e.pipe.setFail(limit)
		hang.Store(true)
		opens := e.opens()
		conns.breakAll()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if hang.Load() || e.opens() != opens || !e.s.slots.queued(key) {
			t.Fatalf("the attempt of the hold does not wait for the provider: began %v, %d connections", !hang.Load(), e.opens()-opens)
		}
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		synctest.Wait()
		select {
		case err := <-f.done:
			t.Fatalf("the viewer was refused: %v", err)
		default:
		}

		// The provider refuses it: the login learns, as from the attempt of a viewer.
		refused := time.Now()
		close(gate)
		synctest.Wait()
		if got, db := e.s.slots.lockOf(key), stored(); got != 2*want || db != "4000" || e.opens() != opens+1 {
			t.Fatalf("after the refusal: lock time %v, stored %s ms, %d connections; want %v, 4000 ms and one", got, db, e.opens()-opens, 2*want)
		}
		// The next attempt waits for that lock time; the provider takes it.
		e.pipe.setFail(nil)
		time.Sleep(2*want + 5*time.Second)
		synctest.Wait()
		if at := e.pipe.openTimes(); len(at) != opens+2 || at[opens+1].Sub(refused) != 2*want {
			t.Fatalf("connections %v after the refusal, want the next one %v after it", since(refused, at[opens:]), 2*want)
		}
		// The viewer got data of the new connection; its fetch ends with the new generation, as
		// after every reconnect (the device comes back at once), not with the hold.
		if err := <-f.done; err != nil || len(f.d.bytes()) == 0 {
			t.Fatalf("the fetch of the viewer: %v with %d bytes", err, len(f.d.bytes()))
		}
		if state, p := e.problemOf(cat.byID[ch[0]].sourceID); state != model.LiveStateReceiving || p != "" || l.ended() != nil {
			t.Fatalf("the reception is %s with problem %q, the tap ended with %v", state, p, l.ended())
		}
	})
}

// TestAttemptAfterAViewerCameBehindTheHold (H-1): the wait of a hold ended for its next attempt
// (holdOn marked it), then a viewer attaches and the tap goes before the attempt begins. The
// attempt is none of a hold and teaches the login as ever.
func TestAttemptAfterAViewerCameBehindTheHold(t *testing.T) {
	rc := newReception(newPipeSource().open, discardLog(), noScrub, nil)
	defer rc.stop()
	rc.linger = time.Minute
	tap := tapOf(t, rc)
	rc.mu.Lock()
	rc.heldErr = errGone // as holdOn leaves it for the attempt after its wait
	rc.mu.Unlock()
	v, ok := rc.attach()
	if !ok {
		t.Fatal("the viewer did not attach")
	}
	defer v.close()
	tap.Close()
	ctx := rc.attemptCtx()
	if ctx.Value(heldAttempt{}) != nil {
		t.Fatal("the attempt after a viewer came and the tap went is one of a hold")
	}
	sl := newSlots()
	key := loginKey("198.51.100.7:80|u")
	var stored []time.Duration
	sl.learned = func(_ loginKey, d time.Duration) { stored = append(stored, d) }
	sl.configure(map[loginKey]*loginSpec{key: {capacity: 2, limited: true}})
	open := gated(sl, key, func(context.Context) (io.ReadCloser, error) {
		return nil, &source.StatusError{Code: 509}
	}, nil)
	if _, err := open(ctx); !limitRefusal(err) {
		t.Fatalf("open: %v", err)
	}
	if got := sl.lockOf(key); got != lockFirst || !slices.Equal(stored, []time.Duration{lockFirst}) {
		t.Fatalf("lock time %v, stored %v; want %v learned and stored", got, stored, lockFirst)
	}
}

// TestHeldRefusalDelaysTheHoldOfAnotherReception: two receptions of the same login hold on for
// their recordings. The provider refuses the attempt of the one for its limit: the attempt of the
// other waits after it the lock time of the login (at least lockFirst), the attempts of a hold of
// a login keep it among themselves. A setup of a viewer does not wait for it.
func TestHeldRefusalDelaysTheHoldOfAnotherReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginKey("198.51.100.7:80|u")
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 2, limited: true, lockMS: 3000}})
		a := gated(sl, key, func(context.Context) (io.ReadCloser, error) {
			return nil, &source.StatusError{Code: 509}
		}, nil)
		var openedAt time.Time
		b := gated(sl, key, func(context.Context) (io.ReadCloser, error) {
			openedAt = time.Now()
			return io.NopCloser(strings.NewReader("")), nil
		}, nil)
		refused := time.Now()
		if _, err := a(heldCtx(t.Context())); !limitRefusal(err) || time.Since(refused) != 0 {
			t.Fatalf("the attempt of A: %v after %v", err, time.Since(refused))
		}
		done, err := sl.setup(t.Context(), key)
		if err != nil || time.Since(refused) != 0 {
			t.Fatalf("a setup of a viewer after the refusal of A waited %v: %v", time.Since(refused), err)
		}
		done(false)
		body, err := b(heldCtx(t.Context()))
		if err != nil {
			t.Fatalf("the attempt of B: %v", err)
		}
		_ = body.Close()
		if got := openedAt.Sub(refused); got != 3*time.Second {
			t.Fatalf("the attempt of B opened %v after the refusal of A, want the lock time of the login", got)
		}
		if got := sl.lockOf(key); got != 3*time.Second {
			t.Fatalf("lock time %v after the refusal of a hold, want it unchanged", got)
		}
	})
}

// TestNewReceptionAfterASourceChangeLearns: a reception that held on for its recording ends when
// the address of its channel changes. The tap of the recording opens a new reception: its first
// ladder learns as the first ladder of every reception does, the hold of the old one is not
// carried over.
func TestNewReceptionAfterASourceChangeLearns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 1, 10)[0]
		cat := e.s.cat.Load()
		key := cat.byID[ch].login
		stored := func() string {
			t.Helper()
			return e.text(`SELECT lock_ms FROM live_sources WHERE id = ?`, cat.byID[ch].sourceID)
		}
		time.Sleep(restartHold)
		limit := &source.StatusError{Code: 509}
		round := max(tapRetryEvery, lockMax)

		// The first ladder learns 1 s and 2 s, then the reception holds on; its rounds learn nothing.
		e.pipe.setFail(limit)
		tap := e.openTap(ch)
		l := readTap(t, tap)
		time.Sleep(lockFirst + 2*round + 5*time.Second)
		synctest.Wait()
		if got, db := e.s.slots.lockOf(key), stored(); got != 2*lockFirst || db != "2000" || l.ended() != nil {
			t.Fatalf("the held reception: lock time %v, stored %s ms, the tap ended with %v", got, db, l.ended())
		}

		// The address of the channel changes: the reception and its tap end.
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET http_user_agent = 'Other/2.0' WHERE id = ?`, ch); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := l.endReason(t); got != TapSourceChanged {
			t.Fatalf("reason %q, want %q", got, TapSourceChanged)
		}
		synctest.Wait()
		if k := e.s.cat.Load().byID[ch].login; k != key {
			t.Fatalf("the login of the channel changed with its address: %v", k)
		}

		// The new reception's first ladder learns 4 s and 8 s, as every first ladder does.
		time.Sleep(tapGrace + time.Second)
		opens := e.opens()
		began := time.Now()
		next := e.openTap(ch)
		m := readTap(t, next)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if got := since(began, e.pipe.openTimes()[opens:]); !slices.Equal(got, []time.Duration{0, 4 * lockFirst}) {
			t.Fatalf("the first ladder of the new reception: attempts at %v", got)
		}
		if got, db := e.s.slots.lockOf(key), stored(); got != 8*lockFirst || db != "8000" || m.ended() != nil {
			t.Fatalf("after the first ladder of the new reception: lock time %v, stored %s ms, the tap ended with %v", got, db, m.ended())
		}
	})
}
