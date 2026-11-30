//go:build livetest

package live

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
)

// The session buffers of the live sessions against the simulator (concept 28 stage 4, P5): the
// sessions of sessEnv with a real timeshift.Pool on a folder of the test, a location that the test
// makes missing or full, and a clock of the pool the test moves forward (the 60 s of RecoverAfter).

// tssSpace is the storage location «Timeshift» of the tests: one folder, always in order unless
// the test says otherwise.
type tssSpace struct {
	root  paths.Root
	clock *offClock
	mu    sync.Mutex
	state string // model.LiveStorage…
	since time.Time
}

func (s *tssSpace) Place() (timeshift.Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == model.LiveStorageMissing {
		return timeshift.Place{}, timeshift.ErrStorageMissing
	}
	return timeshift.Place{ID: 1, Root: s.root}, nil
}

func (s *tssSpace) Room(timeshift.Place, int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.state {
	case model.LiveStorageMissing:
		return 0, timeshift.ErrStorageMissing
	case model.LiveStorageFull:
		return -1, timeshift.ErrStorageFull
	}
	return 1 << 40, nil
}

func (s *tssSpace) Volume(timeshift.Place) int64                       { return 1 }
func (s *tssSpace) Do(_ timeshift.Place, fn func() error) error        { return fn() }
func (s *tssSpace) DoChecked(_ timeshift.Place, fn func() error) error { return fn() }
func (s *tssSpace) Earlier(context.Context) []timeshift.Place          { return nil }
func (s *tssSpace) Cleaned(context.Context, timeshift.Place)           {}
func (s *tssSpace) Failed(timeshift.Place, error)                      {}
func (s *tssSpace) FactoryCap(timeshift.Place) int64                   { return 0 }

func (s *tssSpace) Health() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.since
}

func (s *tssSpace) set(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.since = state, s.clock.now()
}

// tssEnv is sessEnv with a pool of session buffers.
type tssEnv struct {
	*sessEnv
	space *tssSpace
	pool  *timeshift.Pool
	pc    *offClock // the clock of the pool
	dir   string
}

func newTssEnv(t *testing.T, o sessOpt) *tssEnv {
	t.Helper()
	se := newSessEnv(t, o)
	dir := t.TempDir()
	root, err := paths.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	pc := &offClock{}
	sp := &tssSpace{root: root, clock: pc, state: model.LiveStorageReady}
	pool := timeshift.NewPool(timeshift.Options{Space: sp, Budget: se.svc, Logger: slog.New(slog.DiscardHandler), Now: pc.now,
		Alive: se.sess.BufferAlive, OnRecover: se.sess.RecoverBuffers, PieceDuration: 2 * time.Second,
		Tick: 20 * time.Millisecond, OrphanTick: time.Hour})
	se.sess.WithTimeshift(pool)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = pool.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		pool.Close()
	})
	return &tssEnv{sessEnv: se, space: sp, pool: pool, pc: pc, dir: dir}
}

// timeshiftLogin signs a profile in with the right «Timeshift» on account and profile.
func (te *tssEnv) timeshiftLogin(p model.Profile) model.Session {
	te.exec(`UPDATE accounts SET can_live_timeshift = 1 WHERE id = ?`, p.AccountID)
	te.exec(`UPDATE profiles SET can_live_timeshift = 1 WHERE id = ?`, p.ID)
	l := te.login(p)
	l.Account.CanLiveTimeshift, l.Profile.CanLiveTimeshift = true, true
	return l
}

// folder is the folder of the buffer of tune seq of a session.
func (te *tssEnv) folder(v *viewer, seq int) string {
	return filepath.Join(te.dir, timeshift.Owner{Session: v.ls.ID, Tune: seq}.Dir())
}

// files counts the pieces in a buffer folder; -1 when the folder is missing.
func files(dir string) int {
	list, err := os.ReadDir(dir)
	if err != nil {
		return -1
	}
	return len(list)
}

// waitFiles waits until the folder holds at least one piece.
func (te *tssEnv) waitFiles(dir string, within time.Duration) {
	te.t.Helper()
	deadline := time.Now().Add(within)
	for files(dir) < 1 {
		if time.Now().After(deadline) {
			te.t.Fatalf("no piece in %s within %v", filepath.Base(dir), within)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitGone waits until the folder is gone and returns how long it took.
func (te *tssEnv) waitGone(dir string, within time.Duration) time.Duration {
	te.t.Helper()
	start := time.Now()
	for files(dir) >= 0 {
		if time.Since(start) > within {
			te.t.Fatalf("folder %s still there after %v (%d files)", filepath.Base(dir), within, files(dir))
		}
		time.Sleep(5 * time.Millisecond)
	}
	return time.Since(start)
}

// tuneOf returns the current tune of a session.
func (te *tssEnv) tuneOf(v *viewer) *tune {
	te.t.Helper()
	_, t := te.sess.current(v.ls.ID, v.ls.Tune)
	if t == nil {
		te.t.Fatalf("session %s has no tune %d", v.ls.ID, v.ls.Tune)
	}
	return t
}

// waitBuffer waits until the tune of the session has a buffer with a complete segment.
func (te *tssEnv) waitBuffer(v *viewer, within time.Duration) *timeshift.Buffer {
	te.t.Helper()
	t := te.tuneOf(v)
	deadline := time.Now().Add(within)
	for {
		if t.buf != nil {
			if b := t.buf.buffer(); b != nil && len(b.Segments()) > 0 {
				return b
			}
		}
		if time.Now().After(deadline) {
			te.t.Fatalf("session %s: no buffer with a segment within %v", v.ls.ID, within)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// beatUntil sends heartbeats until cond holds for one of them and returns it.
func (te *tssEnv) beatUntil(v *viewer, playing bool, within time.Duration, cond func(model.LiveHeartbeat) bool) model.LiveHeartbeat {
	te.t.Helper()
	deadline := time.Now().Add(within)
	for {
		te.clock.advance(2 * time.Second) // the heartbeat throttle
		hb, err := v.beat(playing)
		if err == nil && cond(hb) {
			return hb
		}
		if time.Now().After(deadline) {
			te.t.Fatalf("session %s: heartbeat %+v (%v) within %v", v.ls.ID, hb, err, within)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hasNotice(hb model.LiveHeartbeat, n string) bool {
	for _, x := range hb.Notices {
		if x == n {
			return true
		}
	}
	return false
}

// tssSlowPool is the pool whose Open waits until the test lets it go (a disk that spins up).
type tssSlowPool struct {
	*timeshift.Pool
	release chan struct{}
	waiting chan struct{}
}

func (p *tssSlowPool) Open(o timeshift.Owner, h *hub.Hub, at time.Time) (*timeshift.Buffer, error) {
	select {
	case p.waiting <- struct{}{}:
	default:
	}
	<-p.release
	return p.Pool.Open(o, h, at)
}

// startsSettled waits until the starts of ffmpeg of a session stay the same for quiet and
// returns their number.
func (te *tssEnv) startsSettled(id string, quiet time.Duration) int {
	n := te.tc.startsOf(id)
	for {
		time.Sleep(quiet)
		m := te.tc.startsOf(id)
		if m == n {
			return n
		}
		n = m
	}
}
