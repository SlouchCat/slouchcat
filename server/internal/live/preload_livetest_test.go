//go:build livetest

package live

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The preloading of neighbours against the simulator (concept 28 stage 3, package P4; streaming 6,
// architecture 6.3; AK-L-006 (d), -008 (a, b, d), -089, -101, -316, -335, -336, -358). The stream
// management and the simulator run ten times faster: the dwell of 2 s is 200 ms, the hold of
// 3 min 18 s (some tests set it shorter).

// preTen adds the channels 1 to n on source 1 with its switch on.
func preTen(se *sessEnv, n int, sc livetest.Channel) {
	for i := 1; i <= n; i++ {
		se.preChannel(int64(i), fmt.Sprintf("p%d", i), 1, true, sc)
	}
}

// TestPreloadNeighboursAfterDwell is AK-L-089 and AK-L-008 (a): the neighbours of the list by
// number, the direction first, the channel seen before; not before the dwell; at most 2 per
// direction and the cap of the server; never an ffmpeg for a preload.
func TestPreloadNeighboursAfterDwell(t *testing.T) {
	se := newSessEnv(t, sessOpt{transcode: true})
	preTen(se, 10, livetest.Channel{})
	se.preConfig(true, 1, 4)
	// A longer dwell, so that the create (which waits for the first segment) returns within it.
	p := se.preloader()
	k := p.k
	k.dwell = 1500 * time.Millisecond
	p.setKnobs(k)
	created := time.Now()
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 5)
	for time.Since(created) < k.dwell*8/10 {
		if got := se.preloaded(); len(got) != 0 {
			t.Fatalf("preloaded %v after %v, within the dwell of %v", got, time.Since(created), k.dwell)
		}
		time.Sleep(10 * time.Millisecond)
	}
	se.waitPreloaded(3*time.Second, 4, 6)
	k.dwell = defaultPreKnobs(sessSpeed).dwell
	p.setKnobs(k)

	// Two per direction, four in all: 1 + 4 streams.
	se.preConfig(true, 2, 4)
	se.svc.Reconcile(nil)
	se.waitPreloaded(3*time.Second, 3, 4, 6, 7)
	if n := se.liveStreams(); n != 5 {
		t.Fatalf("%d streams, want 1 + 4", n)
	}
	// Next to 6, which was preloaded: 6 keeps its stream (now a viewer), 3 goes at once (no
	// neighbour), 4 and 7 stay, 5 (seen before) and 8 load after the dwell.
	before := se.sim.ChannelStats("p6").Requests
	if err := v.tuneDir(6, model.LiveTuneNext, nil); err != nil {
		t.Fatal(err)
	}
	if got := se.preloaded(); preContains(got, 3) || preContains(got, 6) {
		t.Fatalf("after the switch: %v", got)
	}
	if v.ls.State != stateLive {
		t.Fatalf("switch to the preloaded neighbour: state %q", v.ls.State)
	}
	se.waitPreloaded(3*time.Second, 4, 5, 7, 8)
	if got := se.sim.ChannelStats("p6").Requests; got != before {
		t.Fatalf("the preloaded channel connected again (%d new)", got-before)
	}
	if n := se.liveStreams(); n > 5 {
		t.Fatalf("%d streams, more than 1 + 4", n)
	}
	// Previous: 5 first, then 7; the channel seen before (6) is a neighbour already.
	if err := v.tuneDir(5, model.LiveTunePrevious, nil); err != nil {
		t.Fatal(err)
	}
	se.waitPreloaded(3*time.Second, 3, 4, 6, 7)
	if n := se.tc.total(); n != 0 {
		t.Fatalf("%d ffmpeg processes for preloads", n)
	}
	// The cap of the server: a second session on 9 preloads nothing over 4 in all.
	se.mustCreate(se.login(se.profile("B", model.PlaybackLimits{})), 9)
	time.Sleep(3 * k.dwell)
	if got := se.preloaded(); len(got) > 4 {
		t.Fatalf("preloaded %v: over the cap of 4", got)
	}
}

func preTooFast(err error, tf **model.LiveTooFastError) bool { return errors.As(err, tf) }

func preContains(s []int64, v int64) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// TestPreloadLists: the group and the favourites as zap list, in their order, round at the ends;
// a tune without a list keeps the list named last.
func TestPreloadLists(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 10, livetest.Channel{})
	se.preConfig(true, 1, 4)
	preGroups = map[int64][]int64{7: {2, 4, 9}}
	preFavorites = []int64{8, 1, 3}
	t.Cleanup(func() { preGroups, preFavorites = map[int64][]int64{}, nil })
	_, err := se.sess.CreateSession(context.Background(), se.login(se.profile("A", model.PlaybackLimits{})),
		model.LiveSessionRequest{ChannelID: 4, ZapList: &model.LiveZapList{Kind: model.LiveZapGroup, GroupID: 7}})
	if err != nil {
		t.Fatal(err)
	}
	se.waitPreloaded(3*time.Second, 2, 9)
	login := se.login(se.profile("B", model.PlaybackLimits{}))
	w, err := se.sess.CreateSession(context.Background(), login,
		model.LiveSessionRequest{ChannelID: 8, ZapList: &model.LiveZapList{Kind: model.LiveZapFavorites}})
	if err != nil {
		t.Fatal(err)
	}
	se.waitPreloaded(3*time.Second, 1, 2, 3, 9) // 8 round to 3 and to 1
	vw := &viewer{se: se, login: login, ls: w}
	if err := vw.tuneDir(1, model.LiveTuneNext, nil); err != nil {
		t.Fatal(err)
	}
	// Still the favourites: 3 next, 8 before (and seen before).
	se.waitPreloaded(3*time.Second, 2, 3, 8, 9)
}

// TestPreloadFastZapping is AK-L-008 (b) and the throttle with preloading (SM-39): who switches
// through 20 channels faster than the dwell preloads nothing for the channels he passes and holds
// at most 2 streams afterwards; the tunes over the throttle are «zu schnell».
func TestPreloadFastZapping(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 20, livetest.Channel{})
	se.preConfig(true, 1, 4)
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 1)
	se.waitPreloaded(3*time.Second, 2, 20)
	// The tunes come one after the other, so their order is fixed (tunes that overlap are
	// TestPreloadOverlappingTunes). No dwell passes while they run, however long they take on a busy
	// machine: it is an hour until the last one is done (second review of stage 3, finding 10).
	k := se.preloader().k
	dwell := k.dwell
	k.dwell = time.Hour
	se.preloader().setKnobs(k)
	var seen atomic.Int64
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			for _, id := range se.preloaded() {
				if id != 2 && id != 20 {
					seen.Store(id)
				}
			}
		}
	})
	tooFastN := atomic.Int64{}
	for i := 2; i <= 20; i++ {
		v.se.clock.advance(time.Second)
		_, err := se.sess.Tune(context.Background(), v.login, v.ls.ID, model.LiveTuneRequest{ChannelID: int64(i), Direction: model.LiveTuneNext})
		var tf *model.LiveTooFastError
		if preTooFast(err, &tf) {
			tooFastN.Add(1)
		}
	}
	if n := se.liveStreams(); n > 2 {
		t.Errorf("%d streams right after zapping through 20, want at most 2", n)
	}
	close(stop)
	wg.Wait()
	if id := seen.Load(); id != 0 {
		t.Fatalf("a channel passed was preloaded: %d", id)
	}
	// After the dwell on 20: its neighbours 1 and 19.
	k.dwell = dwell
	se.preloader().setKnobs(k)
	se.waitPreloaded(10*time.Second, 1, 19)

	// Faster than the throttle (5 at once, then 1 a second on the session clock): «zu schnell».
	for i := range 8 {
		_, err := se.sess.Tune(context.Background(), v.login, v.ls.ID, model.LiveTuneRequest{ChannelID: int64(1 + i%3)})
		var tf *model.LiveTooFastError
		if preTooFast(err, &tf) {
			tooFastN.Add(1)
		}
	}
	if tooFastN.Load() == 0 {
		t.Fatal("no tune was throttled")
	}
}

// TestPreloadOverlappingTunes (L13, second review of stage 3, finding 10): tunes of one session that
// overlap, held at gates instead of by sleeps. An overtaken tune ends as «live_superseded», whether it
// still acquires its stream or already waits for its picture. Its stream goes, the last tune counts,
// also for the preloading: an overtaken tune that comes back later does not move it.
func TestPreloadOverlappingTunes(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 10, livetest.Channel{})
	se.preConfig(true, 1, 4)
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 1)
	tune := func(id int64) <-chan error {
		v.se.clock.advance(time.Second)
		done := make(chan error, 1)
		go func() {
			_, err := se.sess.Tune(context.Background(), v.login, v.ls.ID, model.LiveTuneRequest{ChannelID: id, Direction: model.LiveTuneNext})
			done <- err
		}()
		return done
	}
	// (a) The tune to 8 is held while it acquires its stream, the one to 4 overtakes it.
	gate := make(chan struct{})
	se.res.mu.Lock()
	before := se.res.calls[8]
	se.res.gate[8] = gate
	se.res.mu.Unlock()
	first := tune(8)
	eventually(t, 10*time.Second, "the tune to 8 acquires its stream", func() bool { return se.res.channelCalls(8) > before })
	if err := <-tune(4); err != nil {
		t.Fatalf("the tune that overtook: %v", err)
	}
	close(gate)
	if err := <-first; !errors.Is(err, model.ErrLiveSuperseded) {
		t.Fatalf("the overtaken tune: %v", err)
	}
	se.preloader().mu.Lock()
	cur := se.preloader().sessions[v.ls.ID].cur
	se.preloader().mu.Unlock()
	if cur != 4 {
		t.Fatalf("the preloading follows channel %d, the session is on 4", cur)
	}
	eventually(t, 10*time.Second, "channel 8 has no stream", func() bool { return se.preSource(8) == 0 })
	se.waitPreloaded(10*time.Second, 1, 3, 5) // 1 was seen before
	se.res.mu.Lock()
	delete(se.res.gate, 8)
	se.res.mu.Unlock()

	// (b) The tune to 8 has its stream and waits for the picture, the one to 6 overtakes it.
	if err := se.sim.SetFault("p8", livetest.Fault{FirstByte: time.Hour}); err != nil {
		t.Fatal(err)
	}
	first = tune(8)
	eventually(t, 10*time.Second, "the tune to 8 waits for the picture", func() bool { return se.holds(8) == 1 })
	if err := <-tune(6); err != nil {
		t.Fatalf("the tune that overtook: %v", err)
	}
	if err := <-first; !errors.Is(err, model.ErrLiveSuperseded) {
		t.Fatalf("the overtaken tune: %v", err)
	}
	eventually(t, 10*time.Second, "channel 8 has no stream", func() bool { return se.preSource(8) == 0 })
	if n := se.holds(6); n != 1 {
		t.Fatalf("%d viewer holds on channel 6, want 1", n)
	}
}

// TestPreloadEnds is AK-L-006 (d) and AK-L-008 (d): the preloads end after the hold without a
// switch and start again with zapUiOpen; the end of the session ends them at once; then no
// connection is left.
func TestPreloadEnds(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 5, livetest.Channel{})
	se.preConfig(true, 1, 4)
	p := se.preloader()
	k := p.k
	k.hold, k.retry = 1500*time.Millisecond, 1500*time.Millisecond
	p.setKnobs(k)
	l := baseline(t)
	created := time.Now()
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 3)
	se.waitPreloaded(3*time.Second, 2, 4)
	se.waitPreloaded(3 * time.Second)
	if d := time.Since(created); d < k.hold*9/10 {
		t.Fatalf("the preloads ended %v after the switch, before the hold of %v", d, k.hold)
	}
	if _, err := se.sess.Heartbeat(context.Background(), v.login, v.ls.ID, model.LiveHeartbeatRequest{Playing: true, ZapUIOpen: true}); err != nil {
		t.Fatal(err)
	}
	se.waitPreloaded(3*time.Second, 2, 4)
	if err := se.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
		t.Fatal(err)
	}
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("preloads after the end of the session: %v", got)
	}
	if n := se.liveStreams(); n > 1 {
		t.Fatalf("%d streams after the end, want at most the one in grace", n)
	}
	se.idle(5 * time.Second)
	l.check()
}

// TestPreloadSwitchPerSource is AK-L-358 and the switch part of AK-L-089: source A with the switch
// off preloads nothing, source B preloads; global off preloads nothing; a channel with entries of
// A and then B preloads through B, a channel only of A never; turning B's switch off ends its
// preloads at once (Reconcile).
func TestPreloadSwitchPerSource(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	for i := int64(1); i <= 4; i++ {
		se.preChannel(i, fmt.Sprintf("a%d", i), 1, false, livetest.Channel{})
		se.preChannel(10+i, fmt.Sprintf("b%d", i), 2, true, livetest.Channel{})
	}
	se.preConfig(true, 1, 4)
	k := se.preloader().k
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 2)
	time.Sleep(4 * k.dwell)
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("source with the switch off preloaded %v", got)
	}
	if n := se.sim.TCP().Open; n != 1 {
		t.Fatalf("%d connections, want only the channel seen", n)
	}
	if err := v.tuneDir(12, model.LiveTuneDirect, nil); err != nil {
		t.Fatal(err)
	}
	// 11 and 13 of B; 2 (seen before) is of A.
	se.waitPreloaded(3*time.Second, 11, 13)

	// Channel 3 gets an entry of B after its entry of A: preloaded through B.
	ea := se.entry(3, "a3", 1, 1)
	eb := se.entry(3, "b3", 2, 1)
	eb.Rank, eb.PreloadEnabled = 2, true
	se.res.setEntries(3, []Entry{ea, eb})
	se.svc.Reconcile([]int64{3}) // the catalogue after the change
	if err := v.tuneDir(4, model.LiveTuneDirect, nil); err != nil {
		t.Fatal(err)
	}
	// The list by number is 1 to 4, 11 to 14: next to 4 is 11, before it 3; 12 was seen before.
	se.waitPreloaded(3*time.Second, 3, 11, 12)
	if src := se.preSource(3); src != 2 {
		t.Fatalf("channel 3 preloaded from source %d, want 2", src)
	}

	// B's switch off: its preloads end at once.
	for i := int64(1); i <= 4; i++ {
		e := se.entry(10+i, fmt.Sprintf("b%d", i), 2, 1)
		se.res.setEntries(10+i, []Entry{e})
	}
	se.res.setEntries(3, []Entry{ea, func() Entry { e := eb; e.PreloadEnabled = false; return e }()})
	se.svc.Reconcile(nil)
	se.waitPreloaded(2 * time.Second)

	// Global off: nothing, also with the switch on again.
	e13 := se.entry(13, "b3", 2, 1)
	e13.PreloadEnabled = true
	se.res.setEntries(13, []Entry{e13})
	se.preConfig(false, 1, 4)
	se.svc.Reconcile(nil)
	if err := v.tuneDir(14, model.LiveTuneDirect, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * k.dwell)
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("global off preloaded %v", got)
	}
}

// TestPreloadPatternA is AK-L-316, the preload parts of AK-L-101 and AK-L-335: two neighbours of
// the same source run side by side next to the channel seen; when the source refuses a further
// connection (pattern A) the precautionary streams of the source end silently, its precautionary
// reception rests, the viewer runs on, nothing is locked and no attempt is repeated.
func TestPreloadPatternA(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 3})
	preTen(se, 5, livetest.Channel{Access: "acc"})
	se.preConfig(true, 1, 4)
	k := se.preloader().k
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 3)
	se.waitPreloaded(3*time.Second, 2, 4)
	eventually(t, 3*time.Second, "both preloads connected", func() bool { return se.sim.AccessStats("acc").Open == 3 })
	if st := se.sim.AccessStats("acc"); st.MaxOpen != 3 || st.Rejected != 0 {
		t.Fatalf("side by side: %+v", st)
	}
	// One place less: the next preload is refused; the source rests, its preloads end.
	se.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Max: 2})
	if err := v.tuneDir(4, model.LiveTuneNext, nil); err != nil {
		t.Fatal(err)
	}
	// 4 is the viewer's now, 3 (seen before) and 5 would be its neighbours: 3 and 5 need two
	// places beside the viewer, one is refused.
	eventually(t, 5*time.Second, "a refused preload", func() bool { return se.sim.AccessStats("acc").Rejected > 0 })
	se.waitPreloaded(3 * time.Second)
	rejected := se.sim.AccessStats("acc").Rejected
	if rt := se.runtime(1); rt == nil || rt.RestingPattern != patternRejection {
		t.Fatalf("precaution resting %+v", rt)
	}
	time.Sleep(4 * k.dwell)
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("preloads on a resting source: %v", got)
	}
	if r := se.sim.AccessStats("acc").Rejected; r != rejected {
		t.Fatalf("%d further refused attempts: the preload was repeated", r-rejected)
	}
	hb, err := v.beat(true)
	if err != nil || hb.State != stateLive {
		t.Fatalf("viewer: %+v %v", hb, err)
	}
	se.checkNoLock(t, 1)
}

// TestPreloadPatternB is the preload part of AK-L-336: a source that cuts the older connection; a
// preload displaces the viewer once, the viewer keeps the source, the preload ends and the
// source's precautionary reception rests; no loop.
func TestPreloadPatternB(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.sim.SetAccess("acc", livetest.Access{Mode: livetest.DropOlder, Max: 1})
	preTen(se, 3, livetest.Channel{Access: "acc"})
	se.preConfig(true, 1, 4)
	k := se.preloader().k
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 2)
	eventually(t, 5*time.Second, "a displacement", func() bool { return se.sim.AccessStats("acc").Evicted > 0 })
	se.waitPreloaded(3 * time.Second)
	if rt := se.runtime(1); rt == nil || rt.RestingPattern != patternDisplacement {
		t.Fatalf("precaution resting %+v", rt)
	}
	time.Sleep(4 * k.dwell)
	if a := se.sim.AccessStats("acc").Admitted; a > 4 {
		t.Fatalf("%d connections: a loop", a)
	}
	hb, err := v.beat(true)
	if err != nil || hb.State == stateFailed {
		t.Fatalf("viewer: %+v %v\n%s", hb, err, se.logs.String())
	}
}

// TestPreloadTiming: the partial times of a switch to a preloaded neighbour and to a cold channel
// (Server-Timing, AK-L-086 server part; no target value, interpretation Z-10).
func TestPreloadTiming(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 20, livetest.Channel{})
	se.preConfig(true, 1, 4)
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 2)
	if names := preTimingNames(v.ls.Timing); names[0] != model.LiveTimingAdmit || names[len(names)-1] != model.LiveTimingTotal {
		t.Fatalf("timing of the create: %v", names)
	}
	var warm, cold, warmRx, coldRx []time.Duration
	c := int64(2)
	for range 4 {
		eventually(t, 3*time.Second, "the next channel preloaded", func() bool { return preContains(se.preloaded(), c+1) })
		if err := v.tuneDir(c+1, model.LiveTuneNext, nil); err != nil { // warm: preloaded
			t.Fatal(err)
		}
		preCheckTiming(t, v.ls.Timing)
		warm, warmRx = append(warm, preTotal(v.ls.Timing)), append(warmRx, prePart(v.ls.Timing, model.LiveTimingReceive))
		// cold: three further at once, before the dwell, never preloaded
		if err := v.tuneDir(c+4, model.LiveTuneDirect, nil); err != nil {
			t.Fatal(err)
		}
		if v.ls.State == stateLive {
			preCheckTiming(t, v.ls.Timing)
		}
		cold, coldRx = append(cold, preTotal(v.ls.Timing)), append(coldRx, prePart(v.ls.Timing, model.LiveTimingReceive))
		c += 4
	}
	t.Logf("total of a switch to a preloaded neighbour %v (receive %v); to a cold channel %v (receive %v); simulator at %dx",
		warm, warmRx, cold, coldRx, sessSpeed)
}

func preTimingNames(ts []model.LiveTiming) []string {
	out := make([]string, len(ts))
	for i, x := range ts {
		out[i] = x.Name
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func preTotal(ts []model.LiveTiming) time.Duration { return prePart(ts, model.LiveTimingTotal) }

// prePart is the partial time name of ts, -1 without it.
func prePart(ts []model.LiveTiming, name string) time.Duration {
	for _, x := range ts {
		if x.Name == name {
			return x.Duration
		}
	}
	return -1
}

// preCheckTiming: a live answer has every part in order, none negative.
func preCheckTiming(t *testing.T, ts []model.LiveTiming) {
	t.Helper()
	want := []string{model.LiveTimingAdmit, model.LiveTimingReceive, model.LiveTimingParams, model.LiveTimingSegment, model.LiveTimingTotal}
	got := preTimingNames(ts)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("timing names %v, want %v", got, want)
	}
	var sum time.Duration
	for _, x := range ts[:len(ts)-1] {
		if x.Duration < 0 {
			t.Fatalf("negative part %+v", x)
		}
		sum += x.Duration
	}
	if sum > preTotal(ts) {
		t.Fatalf("parts %v over the total %v", sum, preTotal(ts))
	}
}

// TestPreloadGivesWay is the lack of room of AK-L-089 and AK-L-316: a viewer of another session
// gets the place of a preload (the admission frees preloads first); a preload frees nothing, so
// with every place taken by viewers it is dropped silently and no viewer ends.
func TestPreloadGivesWay(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 9, livetest.Channel{})
	se.preConfig(true, 1, 4)
	se.res.setConfig(func(c *model.LiveConfig) { c.MaxIngests = 3 })
	k := se.preloader().k
	a := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 5)
	se.waitPreloaded(3*time.Second, 4, 6)
	b := se.mustCreate(se.login(se.profile("B", model.PlaybackLimits{})), 9)
	if b.ls.State == stateFailed {
		t.Fatalf("viewer B: %+v", b.ls)
	}
	if got := se.preloaded(); len(got) != 1 {
		t.Fatalf("preloaded %v, want one given way", got)
	}
	// Three viewers fill the places: the preloads of all go, none comes back, no viewer ends.
	c := se.mustCreate(se.login(se.profile("C", model.PlaybackLimits{})), 2)
	se.waitPreloaded(3 * time.Second)
	time.Sleep(4 * k.dwell)
	if got := se.preloaded(); len(got) != 0 {
		t.Fatalf("preloads beside three viewers on three places: %v", got)
	}
	for _, v := range []*viewer{a, b, c} {
		if hb, err := v.beat(true); err != nil || hb.State != stateLive {
			t.Fatalf("viewer %s: %+v %v", v.ls.ID, hb, err)
		}
	}
}

// TestPreloadManySwitches is the CI part of AK-L-302 with preloading: 100 switches through 20
// channels with a dwell now and then; afterwards as many goroutines and files (± 5) as before,
// no stream and no connection left after the end of the session, no source locked.
func TestPreloadManySwitches(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	preTen(se, 20, livetest.Channel{})
	se.preConfig(true, 2, 4)
	k := se.preloader().k
	l := baseline(t)
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 1)
	for i := range 100 {
		dir, ch := model.LiveTuneNext, int64(2+i%19)
		if i%7 == 6 {
			dir = model.LiveTunePrevious
		}
		if err := v.tuneDir(ch, dir, nil); err != nil {
			t.Fatalf("switch %d: %v", i, err)
		}
		if i%10 == 9 {
			time.Sleep(2 * k.dwell)                 // the neighbours load now and then
			if _, err := v.beat(true); err != nil { // a switch a second on the session clock
				t.Fatalf("heartbeat: %v", err)
			}
		}
		if n := se.liveStreams(); n > 1+4+1 {
			t.Fatalf("switch %d: %d streams", i, n)
		}
	}
	if err := se.sess.EndSession(context.Background(), v.login, v.ls.ID); err != nil {
		t.Fatal(err)
	}
	se.idle(5 * time.Second)
	se.checkNoLock(t, 1)
	l.check()
}

// TestPreloadNoticeSourceSwitched is the session part of LS-07 and AK-L-100: the main source of a
// channel breaks, the stream goes on from the fallback, the viewer stays in his session and the
// heartbeat carries the notice source_switched while the fallback lasts.
func TestPreloadNoticeSourceSwitched(t *testing.T) {
	se := newSessEnv(t, sessOpt{})
	se.liveChannel(1, "ma", time.Second, livetest.Channel{Burst: true})
	if err := se.sim.AddChannel(livetest.Channel{Name: "mb", Burst: true, Loop: synthLoop(t, "mb",
		livetest.SynthOptions{GOP: time.Second, Duration: 4 * time.Second})}); err != nil {
		t.Fatal(err)
	}
	ea, eb := se.entry(1, "ma", 1, 1), se.entry(1, "mb", 2, 1)
	eb.Rank = 2
	se.res.setEntries(1, []Entry{ea, eb})
	v := se.mustCreate(se.login(se.profile("A", model.PlaybackLimits{})), 1)
	v.waitSegments(1, 10*time.Second)
	if hb, err := v.beat(true); err != nil || slices.Contains(hb.Notices, NoticeSourceSwitched) {
		t.Fatalf("before the break: %+v %v", hb, err)
	}
	_ = se.sim.SetFault("ma", livetest.Fault{Status: 503})
	if n := se.sim.Drop("ma"); n != 1 {
		t.Fatalf("dropped %d", n)
	}
	eventually(t, 5*time.Second, "the notice source_switched in the same tune", func() bool {
		se.clock.advance(2 * time.Second) // the heartbeat throttle on the session clock
		hb, err := v.beat(true)
		return err == nil && hb.State == stateLive && hb.Tune == v.ls.Tune && slices.Contains(hb.Notices, NoticeSourceSwitched)
	})
}
