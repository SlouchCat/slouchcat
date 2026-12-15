package live

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// peakRunner is a fakeRunner that records the most conversion processes that ran at the same
// time.
type peakRunner struct {
	fakeRunner
	peak int
}

func (p *peakRunner) start(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
	p.mu.Lock()
	n := 1
	for _, proc := range p.procs {
		select {
		case <-proc.ended:
		default:
			n++
		}
	}
	p.peak = max(p.peak, n)
	p.mu.Unlock()
	return p.fakeRunner.start(ctx, in)
}

func (p *peakRunner) maxAtOnce() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.peak
}

// convSet lists the channels with a running conversion, sorted; a channel with both variants
// running is listed twice.
func (e *env) convSet() string {
	e.s.mu.Lock()
	ids := make([]int64, 0, len(e.s.convs))
	for key := range e.s.convs {
		ids = append(ids, key.ch)
	}
	e.s.mu.Unlock()
	slices.Sort(ids)
	return fmt.Sprint(ids)
}

func (e *env) setMaxConversions(n int) {
	e.t.Helper()
	if _, err := e.s.UpdateSettings(e.t.Context(), model.LiveSettingsInput{MaxConversions: &n}); err != nil {
		e.t.Fatal(err)
	}
}

func sortedIDs(ids ...int64) string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return fmt.Sprint(ids)
}

// TestConversionYieldsToViewer is the finding of the acceptance: zapping in the browser through
// more channels of a multicast source than the limit of conversions, every channel plays. The
// conversions the browser left (lingering) and those it held as neighbours give way to the viewer,
// the oldest first, never more than the limit of processes run at once. Zapping downwards, the
// conversion that gives way is the older one with the higher channel id: the age decides, not the
// id.
func TestConversionYieldsToViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		e.setMaxConversions(2)
		ch := e.insertChannels(model.LiveSourceMulticast, 0, 6, 1)
		viewer := viewerSession(1, 1, 10)
		for i := len(ch) - 1; i >= 0; i-- {
			if _, err := e.hlsCall(viewer, ch[i], "tab", "index.m3u8"); err != nil {
				t.Fatalf("channel %d: %v (conversions %s)", i+1, err, e.convSet())
			}
			settle()
			// The channel watched and the one before (held as neighbour or left); the conversion
			// left before that gave way.
			want := sortedIDs(ch[i], ch[min(i+1, len(ch)-1)])
			if i == len(ch)-1 {
				want = sortedIDs(ch[i], ch[i-1]) // the first: its neighbour in the free place
			}
			if got := e.convSet(); got != want {
				t.Fatalf("after channel %d: conversions %s, want %s", i+1, got, want)
			}
		}
		if p := run.maxAtOnce(); p > 2 {
			t.Fatalf("%d processes at once, limit 2", p)
		}
	})
}

// TestConversionYieldOrder is the order of 7.2 for conversions: a conversion held as a neighbour
// gives way before a lingering one, even when the lingering one is older and has the lower channel
// id; of two held at the same time the lower channel id first; a lingering one before nothing.
func TestConversionYieldOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		e.setMaxConversions(4)
		x := e.insertChannels(model.LiveSourceList, 3, 1, 90)[0]
		m := e.insertChannels(model.LiveSourceMulticast, 0, 6, 1)
		var live []func()
		play := func(session int64, id int64) {
			t.Helper()
			s := viewerSession(session, session, session*10)
			player := fmt.Sprint("p", session)
			if _, err := e.hlsCall(s, id, player, "index.m3u8"); err != nil {
				t.Fatalf("session %d on %d: %v (conversions %s)", session, id, err, e.convSet())
			}
			live = append(live, func() {
				if _, err := e.hlsCall(s, id, player, "index.m3u8"); err != nil {
					t.Fatalf("reload of session %d: %v", session, err)
				}
			})
			settle()
		}
		reload := func() { // the players that watch keep fetching their playlist
			for _, f := range live {
				f()
			}
		}

		play(1, x) // a list channel: no neighbours
		live = nil
		e.s.EndSession(t.Context(), 1)
		settle() // x lingers
		play(2, m[1])
		if got := e.convSet(); got != sortedIDs(x, m[0], m[1], m[2]) {
			t.Fatalf("with the neighbours: %s", got)
		}
		play(3, m[4]) // m[0] and m[2] held since the same time: the lower id gives way
		reload()
		if got := e.convSet(); got != sortedIDs(x, m[1], m[2], m[4]) {
			t.Fatalf("first to give way: %s, want the held m[0]", got)
		}
		play(4, m[5]) // the held one before the older lingering one
		reload()
		if got := e.convSet(); got != sortedIDs(x, m[1], m[4], m[5]) {
			t.Fatalf("second to give way: %s, want the held m[2]", got)
		}
		play(5, m[3]) // the lingering one last
		reload()
		if got := e.convSet(); got != sortedIDs(m[1], m[3], m[4], m[5]) {
			t.Fatalf("third to give way: %s, want the lingering x", got)
		}
		if p := run.maxAtOnce(); p > 4 {
			t.Fatalf("%d processes at once, limit 4", p)
		}
	})
}

// TestConversionsBusyOnlyWithViewers: when every conversion has a viewer, a viewer of a further
// channel gets 409 live_conversions_busy before any reception starts, and nothing ends.
func TestConversionsBusyOnlyWithViewers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		e.setMaxConversions(2)
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1)
		a, b := viewerSession(1, 1, 10), viewerSession(2, 2, 20)
		if _, err := e.hlsCall(a, ch[0], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.hlsCall(b, ch[1], "b", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		settle()
		opens, starts := e.opens(), run.starts()
		if _, err := e.hlsCall(viewerSession(3, 3, 30), ch[2], "c", "index.m3u8"); !errors.Is(err, model.ErrLiveConversionsBusy) {
			t.Fatalf("all conversions watched: %v, want live_conversions_busy", err)
		}
		settle()
		if e.opens() != opens || run.starts() != starts || e.convSet() != sortedIDs(ch[0], ch[1]) {
			t.Fatalf("refused viewer: %d connections, %d processes, conversions %s", e.opens()-opens, run.starts()-starts, e.convSet())
		}
		for i, p := range run.procs {
			if p.isClosed() {
				t.Fatalf("process %d of a watched conversion ended", i+1)
			}
		}
		for _, v := range []struct {
			s  model.Session
			id int64
			p  string
		}{{a, ch[0], "a"}, {b, ch[1], "b"}} {
			if _, err := e.hlsCall(v.s, v.id, v.p, "index.m3u8"); err != nil {
				t.Fatalf("a watching browser after the refusal: %v", err)
			}
		}
	})
}

// TestConversionNeighbourHoldNeverPushesOut: the neighbours of a browser start a conversion only
// in a free place; a full set of conversions without a viewer gives way to the viewer, not to its
// neighbours.
func TestConversionNeighbourHoldNeverPushesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		e.setMaxConversions(2)
		list := e.insertChannels(model.LiveSourceList, 3, 2, 90)
		m := e.insertChannels(model.LiveSourceMulticast, 0, 3, 1)
		for i, id := range list { // two lingering conversions fill the places
			s := viewerSession(int64(i+1), int64(i+1), int64(i+1)*10)
			if _, err := e.hlsCall(s, id, "p", "index.m3u8"); err != nil {
				t.Fatal(err)
			}
			e.s.EndSession(t.Context(), s.ID)
			settle()
		}
		if _, err := e.hlsCall(viewerSession(5, 5, 50), m[1], "p", "index.m3u8"); err != nil {
			t.Fatalf("viewer at the limit: %v", err)
		}
		settle()
		if got := e.convSet(); got != sortedIDs(list[1], m[1]) {
			t.Fatalf("conversions %s, want the newer lingering one and the viewer's, no neighbour", got)
		}
		if p := run.maxAtOnce(); p > 2 {
			t.Fatalf("%d processes at once, limit 2", p)
		}
	})
}

// TestConversionReceptionGivesWay (K31-F-21 with the form «Kompatibel»): the original reception
// of a conversion that only lingers is read only by the conversion's process. It is without a
// viewer (7.2) and gives way to a viewer who needs its slot, together with its conversion; the
// source shows no fault of the conversion, and the other viewer stays undisturbed.
func TestConversionReceptionGivesWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &peakRunner{}
		e := newEnv(t, false, WithCompat(run.start))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 3, 1)
		a := viewerSession(1, 1, 10)
		if _, err := e.hlsCall(a, ch[0], "a", "index.m3u8"); err != nil {
			t.Fatal(err)
		}
		e.s.EndSession(t.Context(), a.ID)
		settle()
		if e.convSet() != sortedIDs(ch[0]) || !e.s.warm(ch[0]) {
			t.Fatalf("after the browser left: conversions %s, warm %s", e.convSet(), e.warmSet(ch...))
		}
		e.s.mu.Lock()
		rank, _, idle := e.s.recs[ch[0]].yieldRank()
		e.s.mu.Unlock()
		if !idle || rank != 1 {
			t.Fatalf("the reception read only by the lingering conversion: rank %d, without viewer %v; want lingering", rank, idle)
		}
		b := e.fetch(viewerSession(2, 2, 20), ch[1])
		b.waitData(t)
		c := e.fetch(viewerSession(3, 3, 30), ch[2]) // both slots taken: the lingering one gives way
		c.waitData(t)
		settle()
		if e.convSet() != "[]" || e.warmSet(ch...) != sortedIDs(ch[1], ch[2]) || e.s.slots.inUse() != 2 {
			t.Fatalf("conversions %s, warm %s, slots %d", e.convSet(), e.warmSet(ch...), e.s.slots.inUse())
		}
		if !run.last().isClosed() {
			t.Fatal("the process of the conversion runs on without its reception")
		}
		select {
		case err := <-b.done:
			t.Fatalf("the other viewer ended: %v", err)
		default:
		}
		e.s.mu.Lock()
		pr := e.s.sourceRTLocked(e.s.cat.Load().byID[ch[0]].sourceID).problem
		e.s.mu.Unlock()
		if pr != problemNone {
			t.Fatalf("source problem %q after giving way", pr)
		}
	})
}
