package storage

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// stepTimeout bounds one step on the file system of a location. A hanging network share never
// returns from a system call; a sleeping hard disk needs 5 to 15 seconds (10 10.1), so the bound
// lies above that. A step that runs longer makes the location «not responding» (shown at once).
const stepTimeout = 20 * time.Second

// hangLimit is how long a step may run before the location counts as missing and its buffers end.
// A network share that reconnects takes 15 to 60 seconds (10 10.1) and costs a gap in the buffers
// then, not the buffers (10 10.3); the bound lies above that, like the write limit of a buffer
// (interpretation of the build session, no value of the concept).
const hangLimit = 75 * time.Second

// worker runs the steps on one folder, one at a time.
type worker struct {
	slot  chan struct{} // holds a token while a step runs
	since atomic.Int64  // when that step started (Unix nanoseconds); 0 = none runs
}

// stuck reports whether a step has been running for longer than limit.
func (w *worker) stuck(limit time.Duration) bool {
	since := w.since.Load()
	return since != 0 && time.Since(time.Unix(0, since)) >= limit
}

func (m *Manager) worker(path string) *worker {
	m.workersMu.Lock()
	defer m.workersMu.Unlock()
	w := m.workers[path]
	if w == nil {
		w = &worker{slot: make(chan struct{}, 1)}
		m.workers[path] = w
	}
	return w
}

// notResponding reports whether a step on the folder path hangs.
func (m *Manager) notResponding(path string) bool { return m.worker(path).stuck(m.stepTimeout) }

// hanging makes the location in use with the id missing once a step on its folder path has run
// for hangLimit; before that it only does not respond (O-2).
func (m *Manager) hanging(id int64, path string) {
	if m.worker(path).stuck(m.hangLimit) {
		m.found(id, HealthMissing, 0, 0)
	}
}

// step runs fn on the folder path and returns its result. It waits for the steps before it as long
// as they make progress: only the run of one step counts, not the queue, so a busy disk is no
// failure (review H3). A step that runs stepTimeout makes the caller give up with
// timeshift.ErrNotResponding. A system call that hangs cannot be ended, so its goroutine stays, but
// it keeps the slot: until it returns every further step on the folder is refused at once, and no
// second one hangs. ctx ends when the caller gives up; fn checks it before it writes, so nothing
// is written late. fn never runs another step on the same folder.
func step[T any](m *Manager, path string, fn func(ctx context.Context) (T, error)) (T, error) {
	return stepOwned(m, path, fn, nil)
}

// stepOwned is step for a result that holds something to release (an open root): when the caller
// gave up before it took the result, discard gets it (review N-3). discard may be nil.
func stepOwned[T any](m *Manager, path string, fn func(ctx context.Context) (T, error), discard func(T)) (T, error) {
	var zero T
	hangs := fmt.Errorf("live storage: %w", m.role.notResponding)
	w := m.worker(path)
	for got := false; !got; {
		if w.stuck(m.stepTimeout) {
			return zero, hangs
		}
		wait := m.stepTimeout // between two steps: look again
		if since := w.since.Load(); since != 0 {
			wait = max(m.stepTimeout-time.Since(time.Unix(0, since)), time.Millisecond)
		}
		t := time.NewTimer(wait)
		select {
		case w.slot <- struct{}{}:
			got = true
		case <-t.C:
		}
		t.Stop()
	}
	w.since.Store(time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	var handOff sync.Mutex // orders the hand-over of the result against the caller giving up
	gone := false
	go func() {
		v, err := fn(ctx)
		w.since.Store(0)
		<-w.slot
		handOff.Lock()
		defer handOff.Unlock()
		if gone {
			if discard != nil && err == nil {
				discard(v)
			}
			return
		}
		done <- result{v, err}
	}()
	run := time.NewTimer(m.stepTimeout)
	defer run.Stop()
	select {
	case r := <-done:
		return r.v, r.err
	case <-run.C:
		handOff.Lock()
		defer handOff.Unlock()
		gone = true
		select {
		case r := <-done: // it came at the same moment: nobody takes it
			if discard != nil && r.err == nil {
				discard(r.v)
			}
		default:
		}
		return zero, hangs
	}
}

// Do runs fn as one step on the file system of p (timeshift.Space).
func (m *Manager) Do(p timeshift.Place, fn func() error) error {
	_, err := step(m, p.Root.Dir(), func(context.Context) (struct{}, error) { return struct{}{}, fn() })
	return err
}

// free is the free and the total space of the volume of path, as a step on path.
func (m *Manager) free(path string) (free, total uint64, err error) {
	type space struct{ free, total uint64 }
	s, err := step(m, path, func(context.Context) (space, error) {
		f, t, err := m.o.Free(path)
		return space{f, t}, err
	})
	return s.free, s.total, err
}

func hangs(err error) bool {
	return errors.Is(err, timeshift.ErrNotResponding) || errors.Is(err, errRecordingsNotResponding)
}
