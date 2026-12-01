package main

import (
	"context"
	"errors"
	"sync"
)

// The piece of the wiring of stage 5 (concept 28, ADR 0053) that is no service of its own: the
// folders of the location «Aufnahmen» for the library, which is built before live TV.

// liveRecordingRoots answers the folders of the locations «Aufnahmen» for the library
// (library.WithLiveRecordingRoots, AK-L-148). The library is built before live TV, so newLiveTV sets
// the function of the location; until then the database is not served, and a start that failed
// before refuses every folder rather than none.
type liveRecordingRoots struct {
	mu    sync.RWMutex
	roots func(ctx context.Context) ([]string, error)
}

func (r *liveRecordingRoots) set(fn func(ctx context.Context) ([]string, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roots = fn
}

// errRecordingRootsUnknown refuses a library root while the locations «Aufnahmen» are not known.
var errRecordingRootsUnknown = errors.New("the locations of the live recordings are not known yet")

func (r *liveRecordingRoots) Roots(ctx context.Context) ([]string, error) {
	r.mu.RLock()
	fn := r.roots
	r.mu.RUnlock()
	if fn == nil {
		return nil, errRecordingRootsUnknown
	}
	return fn(ctx)
}
