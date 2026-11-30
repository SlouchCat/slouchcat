package storage

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
)

// stepTimeout bounds one step on the file system of a location. A hanging network share never
// returns from a system call; a sleeping hard disk needs 5 to 15 seconds (10 10.1), so the bound
// lies above that.
const stepTimeout = 20 * time.Second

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

// step runs fn on the folder path and returns its result. It waits at most stepTimeout for an
// earlier step and as long for fn, then it returns timeshift.ErrNotResponding. A system call that
// hangs cannot be ended, so its goroutine stays, but it keeps the slot: until it returns every
// further step on the folder is refused at once, and no second one hangs. ctx ends when the caller
// gives up; fn checks it before it writes, so nothing is written late. fn never runs another step
// on the same folder.
func step[T any](m *Manager, path string, fn func(ctx context.Context) (T, error)) (T, error) {
	var zero T
	hangs := fmt.Errorf("live storage: %w", timeshift.ErrNotResponding)
	w := m.worker(path)
	if w.stuck(m.stepTimeout) {
		return zero, hangs
	}
	wait := time.NewTimer(m.stepTimeout)
	defer wait.Stop()
	select {
	case w.slot <- struct{}{}:
	case <-wait.C:
		return zero, hangs
	}
	w.since.Store(time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := fn(ctx)
		w.since.Store(0)
		<-w.slot
		done <- result{v, err}
	}()
	run := time.NewTimer(m.stepTimeout)
	defer run.Stop()
	select {
	case r := <-done:
		return r.v, r.err
	case <-run.C:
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

func hangs(err error) bool { return errors.Is(err, timeshift.ErrNotResponding) }
