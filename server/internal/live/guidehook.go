package live

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// The hook after the programme data (concept 32 section 7.4, K32-T-28, finding A-17): a user (the
// recordings) is told after every programme load which programme sources it stored, so it can follow
// the new programme data without a fetch or a watch of its own.

// guideHookWait bounds how long Stop waits for a running hook after cancelling its context (late in Stop,
// after the receptions ended and the background work of the service returned).
const guideHookWait = 10 * time.Second

// guideHook runs the hook in a goroutine of its own, outside the lock of the load. Calls never overlap:
// a load that ends while the hook runs leaves its sources pending, and when the hook returns it is
// called once more with every source pending since (the loads in between are merged into one call). So
// a slow or hanging hook never holds up a load, and at most one goroutine runs it.
type guideHook struct {
	mu      sync.Mutex
	f       func(ctx context.Context, sourceIDs []int64)
	ctx     context.Context
	cancel  context.CancelFunc
	pending map[int64]struct{}
	queued  bool          // a load ended since the last call began
	stopped bool          // Stop ran: no call starts any more
	done    chan struct{} // closed when the running goroutine ends; nil when none ever ran
	running bool
}

// OnGuidesLoaded sets the hook called after every programme load (LoadGuides, the job live.epg.load,
// the buttons of the administration): after a good one, after one where sources failed and after one
// that was cancelled or broke off, with the ids of the programme sources whose programmes that load
// replaced, ascending (empty when none). It runs in a goroutine of its own after the load released its
// lock; calls never overlap, and loads that end while it runs are merged into one later call with all
// their sources. It runs under no lock of the service. ctx ends late in Stop, after the receptions ended
// and the background work of the service (among it a load started by a button) returned; Stop then
// waits for a running call at most 10 seconds. A panic in the hook is caught and logged without its
// value. The hook must not start a programme load itself (LoadGuides, RefreshEpg, RefreshEpgSource):
// every load calls it again. Set it before Start; nil removes it.
func (s *Service) OnGuidesLoaded(f func(ctx context.Context, sourceIDs []int64)) {
	s.guideHook.mu.Lock()
	s.guideHook.f = f
	s.guideHook.mu.Unlock()
}

// fire notes the sources of a load that ended and starts the goroutine of the hook unless it runs. It
// never waits for the hook.
func (h *guideHook) fire(log *slog.Logger, sourceIDs []int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.f == nil || h.stopped {
		return
	}
	if h.pending == nil {
		h.pending = map[int64]struct{}{}
	}
	for _, id := range sourceIDs {
		h.pending[id] = struct{}{}
	}
	h.queued = true
	if h.running {
		return
	}
	if h.ctx == nil {
		h.ctx, h.cancel = context.WithCancel(context.Background())
	}
	h.running = true
	h.done = make(chan struct{})
	go h.run(log, h.done)
}

// run calls the hook until no load ended since its last call began.
func (h *guideHook) run(log *slog.Logger, done chan struct{}) {
	defer close(done)
	for {
		h.mu.Lock()
		if !h.queued || h.stopped {
			h.running = false
			h.mu.Unlock()
			return
		}
		ids := make([]int64, 0, len(h.pending))
		for id := range h.pending {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		h.pending, h.queued = nil, false
		f, ctx := h.f, h.ctx
		h.mu.Unlock()
		if f != nil {
			callGuideHook(ctx, log, f, ids)
		}
	}
}

// callGuideHook runs the hook once and turns a panic into a log line; the value is not logged, as it
// may hold anything.
func callGuideHook(ctx context.Context, log *slog.Logger, f func(context.Context, []int64), ids []int64) {
	defer func() {
		if r := recover(); r != nil {
			log.ErrorContext(ctx, "live guide hook panicked")
		}
	}()
	f(ctx, ids)
}

// stop ends the hook: no call starts any more, the context of a running one ends, and stop waits for it
// at most wait. It reports whether no call runs any more.
func (h *guideHook) stop(wait time.Duration) bool {
	h.mu.Lock()
	h.stopped = true
	if h.cancel != nil {
		h.cancel()
	}
	done := h.done
	h.mu.Unlock()
	if done == nil {
		return true
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// storedSources are the ids of the programme sources whose programmes a load replaced.
func storedSources(loads []*guideLoad) []int64 {
	var ids []int64
	for _, l := range loads {
		if l.stored {
			ids = append(ids, l.row.ID)
		}
	}
	return ids
}
