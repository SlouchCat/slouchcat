package live

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The hook after the programme data (concept 32 package 3a, K32-T-28, finding A-17).

const (
	secondGuideHost = "198.51.100.22:80"
	secondGuideURL  = "http://198.51.100.22/epg.xml"
	// hookTimeout bounds how long a test waits for a call of the hook that must come.
	hookTimeout = 10 * time.Second
)

// hookRecorder is a hook that sends every call's sources on calls and counts the calls running at once.
type hookRecorder struct {
	calls   chan []int64
	running atomic.Int32
	most    atomic.Int32
	// block, if not nil, is waited for in each call (or the end of its context).
	block chan struct{}
	// panics makes the first call panic after it sent its sources.
	panics atomic.Bool
}

func newHookRecorder() *hookRecorder { return &hookRecorder{calls: make(chan []int64, 16)} }

func (h *hookRecorder) hook(ctx context.Context, ids []int64) {
	n := h.running.Add(1)
	defer h.running.Add(-1)
	for {
		m := h.most.Load()
		if n <= m || h.most.CompareAndSwap(m, n) {
			break
		}
	}
	h.calls <- ids
	if h.panics.Swap(false) {
		panic("the hook broke")
	}
	if h.block != nil {
		select {
		case <-h.block:
		case <-ctx.Done():
		}
	}
}

// next returns the sources of the next call.
func (h *hookRecorder) next(t *testing.T) []int64 {
	t.Helper()
	select {
	case ids := <-h.calls:
		return ids
	case <-time.After(hookTimeout):
		t.Fatal("the hook was not called")
		return nil
	}
}

// none checks that no call came.
func (h *hookRecorder) none(t *testing.T) {
	t.Helper()
	select {
	case ids := <-h.calls:
		t.Fatalf("an unexpected call with %v", ids)
	case <-time.After(100 * time.Millisecond):
	}
}

// hookEnv is episodeEnv with a second programme source at secondGuideURL whose only channel drei.de
// the channel «Drei» of a second list follows; it returns the fake of the second and the ids of both
// programme sources by creation.
func hookEnv(t *testing.T) (*env, *episodeGuide, [2]int64) {
	t.Helper()
	e, r, _, start := episodeEnv(t)
	second := &episodeGuide{}
	u := livetest.NewUpstream(second)
	t.Cleanup(u.Close)
	r.set(secondGuideHost, secondGuideHost, u)
	f := func(t time.Time) string { return t.UTC().Format("20060102150405 +0000") }
	body := `<?xml version="1.0" encoding="UTF-8"?><tv><channel id="drei.de"><display-name>Drei</display-name></channel>` +
		`<programme start="` + f(start) + `" stop="` + f(start.Add(time.Hour)) + `" channel="drei.de"><title>Drei am Mittag</title></programme></tv>`
	second.set(body, 0)
	a := e.answer()
	a.set(secondGuideURL, body)
	if src := e.createList("Programm 2", secondGuideURL, model.LiveSourceInput{}); src.Kind != model.LiveSourceGuide {
		t.Fatalf("second programme source: %+v", src)
	}
	a.set(listAddress2, "#EXTM3U\n#EXTINF:-1 tvg-id=\"drei.de\",Drei\nhttp://198.51.100.7/3.ts\n")
	e.createList("Liste 2", listAddress2, model.LiveSourceInput{})
	var ids [2]int64
	rows, err := e.db.Read.Query(`SELECT id FROM live_sources WHERE kind = 'guide' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for i := 0; rows.Next(); i++ {
		if i > 1 {
			t.Fatal("more than two programme sources")
		}
		if err := rows.Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return e, second, ids
}

const listAddress2 = "http://198.51.100.9/liste2.m3u"

// TestGuideHookAfterEveryLoad: the hook is called after a good load with both sources, after a load in
// which one of two sources fails with the other, and after a load that is cancelled after the first
// source's programmes were stored, with that source (A-17: also the early ways out).
func TestGuideHookAfterEveryLoad(t *testing.T) {
	e, second, src := hookEnv(t)
	ctx := t.Context()
	h := newHookRecorder()
	e.s.OnGuidesLoaded(h.hook)

	if err := e.s.LoadGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); !slices.Equal(got, src[:]) {
		t.Fatalf("after a good load: %v, want %v", got, src)
	}
	var n int
	if err := e.db.Read.QueryRow(`SELECT count(*) FROM live_programmes WHERE title = 'Drei am Mittag'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("programme of the second source: %d (%v)", n, err)
	}

	second.set("", http.StatusInternalServerError)
	if err := e.s.LoadGuides(ctx, true); err == nil {
		t.Fatal("the load with a failing source did not fail")
	}
	if got := h.next(t); !slices.Equal(got, src[:1]) {
		t.Fatalf("after a load where the second source failed: %v, want %v", got, src[:1])
	}

	// Cancelled while the second source's programmes are stored: the write transactions of a load are
	// the mapping, then one per followed channel; the third after the mapping's read cancels.
	second.mu.Lock()
	second.status = 0
	second.mu.Unlock()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	arm := func(f func()) { e.s.txBegin.Store(&f) }
	e.s.mapRead = func() {
		e.s.mapRead = nil
		arm(func() { // the mapping
			arm(func() { // the channel eins.de of the first source
				arm(cancel) // the channel drei.de of the second source
			})
		})
	}
	if err := e.s.LoadGuides(cctx, true); err == nil {
		t.Fatal("the cancelled load did not fail")
	}
	if got := h.next(t); !slices.Equal(got, src[:1]) {
		t.Fatalf("after a cancelled load: %v, want %v", got, src[:1])
	}

	// Cancelled before anything is read: the hook still comes, without sources.
	done, stop := context.WithCancel(ctx)
	stop()
	if err := e.s.LoadGuides(done, true); err == nil {
		t.Fatal("the load with an ended context did not fail")
	}
	if got := h.next(t); len(got) != 0 {
		t.Fatalf("after a load that read nothing: %v", got)
	}
	if m := h.most.Load(); m != 1 {
		t.Fatalf("%d calls at once", m)
	}
}

// TestGuideHookDoesNotHoldTheLoad: a hook that blocks holds up no load; loads that end meanwhile are
// merged into one call after it returns; calls never overlap; a panic is caught and the next load
// calls the hook again.
func TestGuideHookDoesNotHoldTheLoad(t *testing.T) {
	e, _, src := hookEnv(t)
	ctx := t.Context()
	h := newHookRecorder()
	h.block = make(chan struct{})
	e.s.OnGuidesLoaded(h.hook)

	if err := e.s.LoadGuides(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); !slices.Equal(got, src[:]) {
		t.Fatalf("first call: %v", got)
	}
	// The hook blocks; two more loads end anyway, one of each source alone: the next call has the
	// sources of both (merged, not the last load's alone).
	if err := e.s.loadGuides(ctx, true, src[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.s.loadGuides(ctx, true, src[1]); err != nil {
		t.Fatal(err)
	}
	h.none(t)
	close(h.block)
	if got := h.next(t); !slices.Equal(got, src[:]) {
		t.Fatalf("merged call: %v, want %v", got, src)
	}
	h.none(t)
	if m := h.most.Load(); m != 1 {
		t.Fatalf("%d calls at once", m)
	}

	h.panics.Store(true)
	if err := e.s.loadGuides(ctx, true, src[0]); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); !slices.Equal(got, src[:1]) {
		t.Fatalf("panicking call: %v", got)
	}
	if err := e.s.loadGuides(ctx, true, src[1]); err != nil {
		t.Fatal(err)
	}
	if got := h.next(t); !slices.Equal(got, src[1:]) {
		t.Fatalf("call after the panic: %v", got)
	}
}

// TestGuideHookStop: stop ends the context of a running call and waits for it; for a call that ignores
// its context it waits at most the given time. After stop no call starts.
func TestGuideHookStop(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	synctest.Test(t, func(t *testing.T) {
		var h guideHook
		ended := make(chan struct{})
		h.f = func(ctx context.Context, _ []int64) {
			<-ctx.Done()
			close(ended)
		}
		h.fire(log, []int64{1})
		synctest.Wait()
		if !h.stop(guideHookWait) {
			t.Fatal("a call that ends with its context still runs")
		}
		<-ended
		calls := 0
		h.f = func(context.Context, []int64) { calls++ }
		h.fire(log, []int64{2})
		synctest.Wait()
		if calls != 0 {
			t.Fatal("a call started after stop")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		var h guideHook
		block := make(chan struct{})
		h.f = func(context.Context, []int64) { <-block }
		h.fire(log, []int64{1})
		synctest.Wait()
		begin := time.Now()
		if h.stop(guideHookWait) {
			t.Fatal("stop reported a hanging call as ended")
		}
		if waited := time.Since(begin); waited != guideHookWait {
			t.Fatalf("stop waited %v, want %v", waited, guideHookWait)
		}
		close(block)
	})
	// A service without a hook stops as before.
	var h guideHook
	if !h.stop(guideHookWait) {
		t.Fatal("stop without a hook")
	}
}

// TestGuideHookPanicNotLogged: a panic in the hook leaves only the fixed message in the log, neither the
// panic's value nor a stack.
func TestGuideHookPanicNotLogged(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	var h guideHook
	called := make(chan struct{})
	h.f = func(context.Context, []int64) {
		defer close(called)
		panic("secret-panic-value")
	}
	h.fire(log, []int64{1})
	select {
	case <-called:
	case <-time.After(hookTimeout):
		t.Fatal("the hook was not called")
	}
	if !h.stop(hookTimeout) { // waits for the goroutine, which logs before it ends
		t.Fatal("the panicking call did not end")
	}
	out := buf.String()
	if !strings.Contains(out, "live guide hook panicked") {
		t.Fatalf("no log line: %q", out)
	}
	for _, leak := range []string{"secret-panic-value", "goroutine", "guidehook", ".go:"} {
		if strings.Contains(out, leak) {
			t.Fatalf("the log holds %q: %q", leak, out)
		}
	}
}
