package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"runtime"
	"slices"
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
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The tap of a recording in the service (concept 32 section 5): slots, displacement, the grace of
// a switching viewer, the hint «Platz verfügbar», the permanent retry and the reasons of an end.

// openTap opens the tap of a recording on the channel; the test closes it at its end.
func (e *env) openTap(channelID int64) *Tap {
	e.t.Helper()
	tap, err := e.s.OpenTap(e.t.Context(), channelID)
	if err != nil {
		e.t.Fatalf("tap of channel %d: %v", channelID, err)
	}
	e.t.Cleanup(tap.Close)
	return tap
}

// noTap opens a tap that must be refused with want.
func (e *env) noTap(channelID int64, want error, when string) {
	e.t.Helper()
	tap, err := e.s.OpenTap(e.t.Context(), channelID)
	if err == nil {
		tap.Close()
	}
	if !errors.Is(err, want) {
		e.t.Fatalf("%s: tap of channel %d: %v, want %v", when, channelID, err, want)
	}
}

// streamRef is what feedStream sends on every connection in its first n pictures.
func streamRef(n int) []byte {
	s := livetest.NewStream()
	var out []byte
	for range n {
		out = append(out, s.Next()...)
	}
	return out
}

// keptConns are the connections of the pipe source that feedKeeping feeds.
type keptConns struct {
	mu sync.Mutex
	w  []*io.PipeWriter
}

// feedKeeping is e.feed that keeps the write ends, so a test can break the connections.
func (e *env) feedKeeping() *keptConns {
	k := &keptConns{}
	ctx := e.t.Context()
	go func() {
		for {
			select {
			case w := <-e.pipe.conns:
				k.mu.Lock()
				k.w = append(k.w, w)
				k.mu.Unlock()
				go feedStream(ctx, w, e.sound, e.picture)
			case <-ctx.Done():
				return
			}
		}
	}()
	return k
}

// breakAll ends every connection, as a provider that goes away.
func (k *keptConns) breakAll() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, w := range k.w {
		_ = w.Close()
	}
	k.w = nil
}

// connCount counts the connections to the provider that are open at the same time.
type connCount struct {
	mu         sync.Mutex
	open, most int
}

type countedConn struct {
	io.ReadCloser
	c    *connCount
	once sync.Once
}

func (c *countedConn) Close() error {
	c.once.Do(func() {
		c.c.mu.Lock()
		c.c.open--
		c.c.mu.Unlock()
	})
	return c.ReadCloser.Close()
}

// countConns counts the open connections of every source of e; call it before the first channel.
func (e *env) countConns() *connCount {
	c := &connCount{}
	e.s.openFor = func(int64) opener {
		return func(ctx context.Context) (io.ReadCloser, error) {
			body, err := e.pipe.open(ctx)
			if err != nil {
				return nil, err
			}
			c.mu.Lock()
			c.open++
			c.most = max(c.most, c.open)
			c.mu.Unlock()
			return &countedConn{ReadCloser: body, c: c}, nil
		}
	}
	return c
}

func (c *connCount) highest() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.most
}

// endReason waits for the end of the tap and returns its reason.
func (l *tapLog) endReason(t *testing.T) TapReason {
	t.Helper()
	<-l.done
	var end *TapEndError
	if !errors.As(l.ended(), &end) {
		t.Fatalf("the tap ended with %v, want the end of its reception", l.ended())
	}
	return end.Reason
}

// TestTapJoinsARunningReception is concept 32 section 5.1 (K32-T-01, K32-T-53): the tap of a
// recording on a channel a viewer watches joins its reception, without a second connection and
// without a second slot. The viewer and the tap end independently: the reception outlives its
// viewer for as long as the tap holds it, with no linger running out meanwhile, and it outlives
// the tap for as long as the viewer watches; then the linger of the existing rule follows.
func TestTapJoinsARunningReception(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		time.Sleep(restartHold)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if e.opens() != 1 || e.s.slots.inUse() != 1 || l.size() == 0 {
			t.Fatalf("a viewer and a tap: %d connections, %d slots, %d bytes read", e.opens(), e.s.slots.inUse(), l.size())
		}

		// The viewer leaves: the tap holds the reception, far beyond the linger.
		f.stop(t)
		time.Sleep(lingerDefault + 30*time.Second)
		synctest.Wait()
		n := l.size()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if l.size() <= n || l.ended() != nil || e.opens() != 1 || e.s.slots.inUse() != 1 {
			t.Fatalf("after the viewer left: %d bytes more, end %v, %d connections, %d slots",
				l.size()-n, l.ended(), e.opens(), e.s.slots.inUse())
		}

		// A viewer comes back without a new connection; then the tap ends and the viewer watches on.
		f = e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		tap.Close()
		<-l.done
		if !errors.Is(l.ended(), ErrTapClosed) {
			t.Fatalf("the tap ended with %v", l.ended())
		}
		l.check(t, streamRef(4000)) // no seam and no gap in all that time
		got := len(f.d.bytes())
		time.Sleep(5 * time.Second)
		if len(f.d.bytes()) <= got || e.opens() != 1 {
			t.Fatalf("after the tap ended: %d bytes more for the viewer, %d connections", len(f.d.bytes())-got, e.opens())
		}

		// The viewer leaves a reception without a tap: it lingers as ever.
		f.stop(t)
		settle()
		if !e.s.warm(ch[0]) {
			t.Fatal("no linger after the last viewer")
		}
		time.Sleep(lingerDefault + time.Second)
		settle()
		if e.s.warm(ch[0]) || e.s.slots.inUse() != 0 {
			t.Fatalf("after the linger: running %v, %d slots", e.s.warm(ch[0]), e.s.slots.inUse())
		}
	})
}

// TestTapAloneLeavesNoLinger is concept 32 section 5.1 (K32-T-02, A-28): the tap is no viewer, so
// nobody's watch time or stream limit is asked for it. A reception that ran for a recording alone
// ends with its tap at once and gives its slot back; it does not linger and takes no place among
// the warm channels.
func TestTapAloneLeavesNoLinger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		time.Sleep(restartHold)
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if e.opens() != 1 || e.s.slots.inUse() != 1 || l.size() == 0 {
			t.Fatalf("a tap alone: %d connections, %d slots, %d bytes read", e.opens(), e.s.slots.inUse(), l.size())
		}
		e.s.mu.Lock()
		idle := e.s.idleCountLocked()
		e.s.mu.Unlock()
		if idle != 0 {
			t.Fatalf("the reception of a recording counts among the %d without a viewer", idle)
		}
		e.s.vmu.Lock()
		watchers := len(e.s.viewers)
		e.s.vmu.Unlock()
		if w, c := e.watch.calls(); watchers != 0 || w != 0 || c != 0 {
			t.Fatalf("a recording counts as a viewer: %d watchers, %d watch time and %d stream limit calls", watchers, w, c)
		}
		tap.Close()
		synctest.Wait()
		if e.s.warm(ch[0]) || e.s.slots.inUse() != 0 {
			t.Fatalf("after the tap: running %v, %d slots", e.s.warm(ch[0]), e.s.slots.inUse())
		}
		l.check(t, streamRef(400))
	})
}

// TestStatusNamesARecording is the overview of the administration (concept 32 section 5.1,
// K32-T-02; contract 1.60.0): a channel that only a recording holds stands among the channels
// received without a viewer with the reason «recording», and the tap is no viewer. While a viewer
// watches the channel it is not listed; after the tap the linger of the viewer shows as ever.
func TestStatusNamesARecording(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		time.Sleep(restartHold)
		tap := e.openTap(ch[0])
		status := func(when string, viewers int, warm ...model.LiveWarmChannel) {
			t.Helper()
			settle()
			st, err := e.s.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(st.Viewers) != viewers || !slices.Equal(st.Warm, warm) || st.Sources[0].SlotsInUse != 1 {
				t.Fatalf("%s: %d viewers, without a viewer %+v, %d slots; want %d viewers, %+v, 1 slot",
					when, len(st.Viewers), st.Warm, st.Sources[0].SlotsInUse, viewers, warm)
			}
		}
		recording := model.LiveWarmChannel{ChannelID: ch[0], ChannelName: "Sender 1", Reason: "recording"}
		status("a recording alone", 0, recording)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		status("a recording and a viewer", 1)
		f.stop(t)
		status("the viewer left", 0, recording)
		tap.Close()
		status("the recording ended", 0, model.LiveWarmChannel{ChannelID: ch[0], ChannelName: "Sender 1", Reason: "linger"})
	})
}

// TestTapKeepsItsSlotAgainstAViewer is concept 32 section 5.2 (K32-T-53, A-20) on a login with one
// slot: while a recording runs on channel A, a viewer of channel B gets «Empfangsplätze belegt»
// with A to watch instead, and the recording goes on without a gap. That holds while the source of
// A is disturbed: the reception keeps its slot through the ladder and while it holds on, the
// viewer is still refused, and when the source answers again the recording goes on with a seam.
func TestTapKeepsItsSlotAgainstAViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		conns := e.feedKeeping()
		count := e.countConns()
		ch := e.insertChannels(model.LiveSourceList, 1, 2, 1)
		time.Sleep(restartHold)
		tap := e.openTap(ch[0])
		l := readTap(t, tap)
		time.Sleep(5 * time.Second)
		busy := func(when string) {
			t.Helper()
			var be *model.LiveSlotsBusyError
			if err := e.refused(viewerSession(1, 1, 10), ch[1]); !errors.As(err, &be) || len(be.Channels) != 1 || be.Channels[0].ID != ch[0] {
				t.Fatalf("%s: the viewer of the other channel got %v, want live_slots_busy with the recorded channel", when, err)
			}
			if e.s.slots.inUse() != 1 || !e.s.warm(ch[0]) || l.ended() != nil {
				t.Fatalf("%s: %d slots, reception %v, tap ended %v", when, e.s.slots.inUse(), e.s.warm(ch[0]), l.ended())
			}
		}
		busy("while the recording runs")
		time.Sleep(5 * time.Second)
		synctest.Wait()
		l.check(t, streamRef(2000))
		if e.opens() != 1 {
			t.Fatalf("%d connections, want the one of the recording", e.opens())
		}

		e.pipe.setFail(errGone)
		conns.breakAll()
		time.Sleep(5 * time.Second)
		busy("while the reception recovers")
		time.Sleep(30 * time.Second)
		busy("while the reception holds on")
		e.pipe.setFail(nil)
		time.Sleep(tapRetryEvery + 10*time.Second)
		synctest.Wait()
		busy("after the source came back")
		l.check(t, streamRef(2000), TapSeamDisturbed)
		if count.highest() != 1 {
			t.Fatalf("%d connections at the same time on a login with one slot", count.highest())
		}
	})
}

// TestTapTakesNoSlotOfAViewerOrARecording is concept 32 section 5.2 (K32-T-04): on a login with
// one slot a viewer watches A; a recording of B gets «kein Platz» and the viewer is not displaced.
// The slot the viewer gives back is the recording's only after the grace of K32-T-52. A second
// recording of another channel gets «kein Platz» too (a recording never gives way to a recording);
// one of the same channel joins.
func TestTapTakesNoSlotOfAViewerOrARecording(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 1, 3, 1)
		time.Sleep(restartHold)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		e.noTap(ch[1], ErrTapNoSlot, "a viewer holds the only slot")
		got := len(f.d.bytes())
		time.Sleep(5 * time.Second)
		select {
		case err := <-f.done:
			t.Fatalf("the viewer ended: %v", err)
		default:
		}
		if len(f.d.bytes()) <= got || e.opens() != 1 {
			t.Fatalf("the viewer got %d bytes more over %d connections", len(f.d.bytes())-got, e.opens())
		}

		// The viewer leaves; a login with one slot has no linger, the slot is back at once.
		f.stop(t)
		synctest.Wait()
		if e.s.slots.inUse() != 0 {
			t.Fatalf("%d slots after the viewer left", e.s.slots.inUse())
		}
		e.noTap(ch[1], ErrTapNoSlot, "right after the slot was given back")
		time.Sleep(tapGrace - time.Millisecond)
		e.noTap(ch[1], ErrTapNoSlot, "a millisecond before the end of the grace")
		time.Sleep(time.Millisecond)
		tap := e.openTap(ch[1])
		l := readTap(t, tap)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if e.opens() != 2 || l.size() == 0 {
			t.Fatalf("the recording after the grace: %d connections, %d bytes", e.opens(), l.size())
		}

		e.noTap(ch[2], ErrTapNoSlot, "a recording holds the only slot")
		second := e.openTap(ch[1])
		synctest.Wait()
		if e.opens() != 2 || e.s.slots.inUse() != 1 || l.ended() != nil {
			t.Fatalf("a second recording of the channel: %d connections, %d slots, first ended %v", e.opens(), e.s.slots.inUse(), l.ended())
		}
		// The first to end leaves the reception to the second.
		tap.Close()
		synctest.Wait()
		if !e.s.warm(ch[1]) {
			t.Fatal("the reception ended with the first of two recordings")
		}
		second.Close()
		synctest.Wait()
		if e.s.warm(ch[1]) || e.s.slots.inUse() != 0 {
			t.Fatal("the reception ran on after its last recording")
		}
	})
}

// TestTapWaitsWhileAViewerSwitchesChannels is the grace of concept 32 (K32-T-52, A-17) on a login
// with one slot: a viewer switches from A to C and gives its slot back for a moment, while a
// recording of B tries all the time to get one. The viewer gets C; the recording gets «kein Platz»
// every time, and never are two connections open.
func TestTapWaitsWhileAViewerSwitchesChannels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		count := e.countConns()
		ch := e.insertChannels(model.LiveSourceList, 1, 3, 1)
		time.Sleep(restartHold)
		a := e.fetch(viewerSession(1, 1, 10), ch[0])
		a.waitData(t)

		var attempts, taken, other atomic.Int64
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				tap, err := e.s.OpenTap(context.Background(), ch[1])
				attempts.Add(1)
				switch {
				case err == nil:
					taken.Add(1)
					tap.Close()
				case !errors.Is(err, ErrTapNoSlot):
					other.Add(1)
				}
				// Side by side with the switch at first, then once per millisecond.
				if i < 2000 {
					runtime.Gosched()
				} else {
					time.Sleep(time.Millisecond)
				}
			}
		}()
		c := e.fetch(viewerSession(1, 1, 10), ch[2]) // the same player: its fetch of A ends
		c.waitData(t)
		if err := <-a.done; err != nil {
			t.Fatalf("the fetch the viewer left ended with %v", err)
		}
		time.Sleep(5 * time.Second)
		close(stop)
		<-stopped
		select {
		case err := <-c.done:
			t.Fatalf("the viewer lost the channel it switched to: %v", err)
		default:
		}
		if taken.Load() != 0 || other.Load() != 0 || attempts.Load() < 2000 {
			t.Fatalf("%d attempts of the recording: %d got the slot, %d other errors", attempts.Load(), taken.Load(), other.Load())
		}
		if count.highest() != 1 || e.opens() != 2 {
			t.Fatalf("%d connections at the same time, %d in all, want 1 and 2", count.highest(), e.opens())
		}
	})
}

// TestTapDisplacesReceptionsWithoutAViewer is concept 32 section 5.2 (K32-T-04): for a recording
// the receptions without a viewer give way in the existing order, neighbours, then lingering, then
// kept warm; with every slot held by a recording the next gets «kein Platz». Inside the grace of
// K32-T-52 nothing gives way: neither a reception that is without a viewer for less than the grace
// nor any, right after a slot of the login was given back.
func TestTapDisplacesReceptionsWithoutAViewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		count := e.countConns()
		ch := e.insertChannels(model.LiveSourceMulticast, 3, 7, 1, 0) // three slots, channel 0 kept warm
		settle()
		f := e.fetch(viewerSession(1, 1, 10), ch[1])
		f.waitData(t)
		e.s.holdNeighbours(e.s.cat.Load().byID[ch[2]], ch[3])
		settle()
		f.stop(t) // channel 1 lingers
		settle()
		running := func(want ...int64) {
			t.Helper()
			settle()
			if got := e.warmSet(ch...); got != fmt.Sprint(want) || e.s.slots.inUse() != 3 {
				t.Fatalf("receptions %s on %d slots, want %v on 3", got, e.s.slots.inUse(), want)
			}
		}
		running(ch[0], ch[1], ch[3])
		e.noTap(ch[4], ErrTapNoSlot, "the receptions without a viewer are younger than the grace")
		running(ch[0], ch[1], ch[3])
		time.Sleep(tapGrace)

		// The neighbour gives way first, then the lingering channel, then the one kept warm.
		first := e.openTap(ch[4])
		running(ch[0], ch[1], ch[4])
		e.noTap(ch[5], ErrTapNoSlot, "a slot was given back less than the grace ago")
		running(ch[0], ch[1], ch[4])
		time.Sleep(tapGrace)
		second := e.openTap(ch[5])
		running(ch[0], ch[4], ch[5])
		time.Sleep(tapGrace)
		third := e.openTap(ch[6])
		running(ch[4], ch[5], ch[6])
		time.Sleep(tapGrace)
		e.noTap(ch[1], ErrTapNoSlot, "recordings hold every slot")
		running(ch[4], ch[5], ch[6])
		if err := e.refused(viewerSession(1, 1, 10), ch[1]); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("a viewer with every slot held by a recording: %v", err)
		}
		if count.highest() > 3 {
			t.Fatalf("%d connections at the same time on a login with three slots", count.highest())
		}
		for _, tap := range []*Tap{first, second, third} {
			if _, err := tap.Read(t.Context(), make([]byte, copyChunk)); err != nil {
				t.Fatalf("a recording that took a slot: %v", err)
			}
		}
	})
}

// TestSlotSignal is concept 32 section 5.3 (K32-T-05): the hint «Platz verfügbar» comes when a
// reception lost its last viewer, when a slot was given back and when the number of slots of a
// login changed, the grace after its cause, so the recording that tries then is not refused for
// the grace. It never blocks: a listener that does not read loses the hint and holds nobody up.
func TestSlotSignal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.seedViewer()
		if _, err := e.db.Write.ExecContext(t.Context(), `INSERT INTO sessions (id, token_hash, account_id, profile_id, created_at, last_seen_at, expires_at)
			VALUES (2, 'h2', 1, 10, 0, 0, 4102444800000)`); err != nil {
			t.Fatal(err)
		}
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 4, 1)
		src := e.s.cat.Load().byID[ch[0]].sourceID
		time.Sleep(restartHold)
		deaf := make(chan struct{}) // nobody reads it
		defer e.s.NotifySlots(deaf)()
		hint := make(chan struct{}, 1)
		stop := e.s.NotifySlots(hint)
		none := func(when string) {
			t.Helper()
			synctest.Wait()
			select {
			case <-hint:
				t.Fatalf("a hint %s", when)
			default:
			}
		}
		after := func(cause string, began time.Time) {
			t.Helper()
			<-hint
			if d := time.Since(began); d != tapGrace {
				t.Fatalf("the hint for %s came after %v, want %v", cause, d, tapGrace)
			}
		}

		a := e.fetch(viewerSession(1, 1, 10), ch[0])
		a.waitData(t)
		b := e.fetch(viewerSession(2, 1, 10), ch[1])
		b.waitData(t)
		time.Sleep(time.Minute)
		none("while both slots are watched")
		e.noTap(ch[2], ErrTapNoSlot, "both slots are watched")

		// A reception lost its last viewer: it lingers and keeps its slot, and gives way after the
		// grace, when the hint comes.
		began := time.Now()
		b.stop(t)
		e.noTap(ch[2], ErrTapNoSlot, "the last viewer left just now")
		after("a reception without a viewer", began)
		tap := e.openTap(ch[2])
		if e.s.warm(ch[1]) || e.s.slots.inUse() != 2 {
			t.Fatalf("after the hint: lingering channel running %v, %d slots", e.s.warm(ch[1]), e.s.slots.inUse())
		}
		time.Sleep(time.Minute) // the slot of the reception that gave way was given back, and taken
		synctest.Wait()
		select {
		case <-hint:
		default:
		}

		// A slot was given back.
		began = time.Now()
		tap.Close()
		after("a slot given back", began)
		tap = e.openTap(ch[2])
		time.Sleep(time.Minute)
		none("without a cause")

		// The number of slots of the login changed.
		began = time.Now()
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_sources SET slots = 3 WHERE id = ?`, src); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		after("more slots", began)
		third := e.openTap(ch[3])
		if e.s.slots.inUse() != 3 {
			t.Fatalf("%d slots in use of three", e.s.slots.inUse())
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		none("after a reload that changed no slots")

		// A listener that left gets nothing more.
		stop()
		third.Close()
		tap.Close()
		time.Sleep(time.Minute)
		none("after the listener left")
	})
}

// TestTapWaitsForAFetchOfTheAdministration is concept 32 section 5.2 (A-25): a fetch of a list or
// of Xtream takes a slot of the login (lists.go, xtream.go); while it holds the last one, the
// recording gets «kein Platz», and the slot afterwards, announced by the hint.
func TestTapWaitsForAFetchOfTheAdministration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 1, 1, 1)[0]
		time.Sleep(restartHold)
		hint := make(chan struct{}, 1)
		defer e.s.NotifySlots(hint)()
		key := e.s.cat.Load().byID[ch].login
		if err := e.s.slots.acquire(key, forProbe); err != nil {
			t.Fatal(err)
		}
		e.noTap(ch, ErrTapNoSlot, "a fetch holds the only slot")
		time.Sleep(10 * time.Second)
		e.noTap(ch, ErrTapNoSlot, "a fetch holds the only slot")
		if e.opens() != 0 {
			t.Fatalf("%d connections opened for a recording without a slot", e.opens())
		}
		e.s.slots.release(key, true)
		<-hint
		tap := e.openTap(ch)
		l := readTap(t, tap)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if e.opens() != 1 || l.size() == 0 {
			t.Fatalf("after the fetch: %d connections, %d bytes", e.opens(), l.size())
		}
	})
}

// TestTapWaitsAfterAStartOfTheServer is concept 32 (K32-T-25): in the first 60 s after a start a
// recording opens no connection of a limited login, as a kept-warm channel (5.6); it joins a
// reception a viewer started, and a login without a limit is not held.
func TestTapWaitsAfterAStartOfTheServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		e := newEnv(t, false)
		e.seedViewer()
		e.start()
		e.feed()
		list := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		group := e.insertChannels(model.LiveSourceMulticast, 0, 1, 10)
		e.noTap(list[0], ErrTapNoSlot, "right after the start")
		e.openTap(group[0])
		f := e.fetch(viewerSession(1, 1, 10), list[1])
		f.waitData(t)
		opens := e.opens()
		e.openTap(list[1])
		if e.opens() != opens {
			t.Fatal("the recording that joined a viewer opened a connection")
		}
		time.Sleep(time.Until(began.Add(restartHold - time.Millisecond)))
		e.noTap(list[0], ErrTapNoSlot, "a millisecond before the end of the hold")
		if e.opens() != opens {
			t.Fatalf("%d connections opened inside the hold", e.opens()-opens)
		}
		time.Sleep(time.Millisecond)
		e.openTap(list[0])
		settle()
		if e.opens() != opens+1 {
			t.Fatalf("%d connections after the hold, want one", e.opens()-opens)
		}
	})
}

// TestTapHoldsOnWhenItsSourceStaysAway is the permanent retry of concept 32 (K32-T-06, A-9): the
// source of a recording stays away. After the ladder the reception does not end: it keeps its slot
// and tries once every 30 s, never the ladder again; the Warn «disturbed» comes once, every further
// attempt is a Debug line, the overview shows the problem. When the source answers, the next
// attempt connects, an Info says so, the problem is gone and the recording goes on with a seam.
func TestTapHoldsOnWhenItsSourceStaysAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		out := &syncBuffer{}
		e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
		e.start()
		conns := e.feedKeeping()
		ch := e.insertChannels(model.LiveSourceList, 2, 1, 1)[0]
		src := e.s.cat.Load().byID[ch].sourceID
		time.Sleep(restartHold)
		tap := e.openTap(ch)
		l := readTap(t, tap)
		time.Sleep(15 * time.Second)

		e.pipe.setFail(errGone)
		broke := time.Now()
		conns.breakAll()
		const watched = 10 * time.Minute
		time.Sleep(watched)
		synctest.Wait()
		want := []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 3500 * time.Millisecond, 8500 * time.Millisecond, 18500 * time.Millisecond}
		for at := want[len(want)-1] + tapRetryEvery; at <= watched; at += tapRetryEvery {
			want = append(want, at)
		}
		if got := since(broke, e.pipe.openTimes()[1:]); !slices.Equal(got, want) {
			t.Fatalf("attempts at %v, want the ladder and then one every %v: %v", got, tapRetryEvery, want)
		}
		if l.ended() != nil || !e.s.warm(ch) || e.s.slots.inUse() != 1 {
			t.Fatalf("while the source is away: tap ended %v, reception %v, %d slots", l.ended(), e.s.warm(ch), e.s.slots.inUse())
		}
		if k := e.keptProblem(src); k != string(problemUnreachable) {
			t.Fatalf("problem %q in the overview", k)
		}
		if st, p := e.problemOf(src); st != model.LiveStateDisturbed || p != string(problemUnreachable) {
			t.Fatalf("source %s %s", st, p)
		}
		logged := out.String()
		if n := len(receptionLines(t, logged, "live reception disturbed")); n != 1 {
			t.Fatalf("%d Warn lines, want the one of the change", n)
		}
		if n := len(receptionLines(t, logged, "live reception broken, reconnecting")); n != len(recoveryWaits) {
			t.Fatalf("%d attempt lines, want only those of the ladder", n)
		}
		quiet := receptionLines(t, logged, "live reception still disturbed")
		if len(quiet) != len(want)-len(recoveryWaits) || quiet[0]["level"] != "DEBUG" || quiet[0]["channel_id"] != float64(ch) ||
			quiet[0]["problem"] != string(problemUnreachable) {
			t.Fatalf("%d quiet lines, want %d: %v", len(quiet), len(want)-len(recoveryWaits), quiet)
		}
		if n := len(receptionLines(t, logged, "live reception ended")); n != 0 {
			t.Fatalf("the reception ended %d times", n)
		}

		// The source answers again: the next attempt gets through.
		opens := e.opens()
		e.pipe.setFail(nil)
		time.Sleep(tapRetryEvery + 5*time.Second)
		synctest.Wait()
		if e.opens() != opens+1 {
			t.Fatalf("%d attempts after the source came back, want one", e.opens()-opens)
		}
		if k := e.keptProblem(src); k != "" {
			t.Fatalf("problem %q after the recovery", k)
		}
		if st, _ := e.problemOf(src); st != model.LiveStateReceiving {
			t.Fatalf("source %s after the recovery", st)
		}
		if r := receptionLines(t, out.String(), "live reception recovered"); len(r) != 1 || r[0]["level"] != "INFO" || r[0]["channel_id"] != float64(ch) {
			t.Fatalf("recovered lines: %v", r)
		}
		l.check(t, streamRef(1000), TapSeamDisturbed)

		// A new outage starts with the ladder again.
		opens = e.opens()
		e.pipe.setFail(errGone)
		conns.breakAll()
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if e.opens() != opens+len(recoveryWaits) {
			t.Fatalf("%d attempts in the first 20 s of a new outage, want the ladder", e.opens()-opens)
		}
		if n := len(receptionLines(t, out.String(), "live reception disturbed")); n != 2 {
			t.Fatalf("%d Warn lines after a second outage, want one per outage", n)
		}

		// The recording gives up: the reception ends disturbed, as it would have without a tap.
		tap.Close()
		synctest.Wait()
		if e.s.warm(ch) || e.s.slots.inUse() != 0 {
			t.Fatalf("after the tap: reception %v, %d slots", e.s.warm(ch), e.s.slots.inUse())
		}
		opens = e.opens()
		time.Sleep(10 * time.Minute)
		if e.opens() != opens {
			t.Fatalf("%d attempts after the recording gave up", e.opens()-opens)
		}
		if k := e.keptProblem(src); k != string(problemUnreachable) {
			t.Fatalf("problem %q after the reception ended disturbed", k)
		}
	})
}

// TestTapHoldsOnAtTheLimitOfTheProvider is concept 32 (K32-T-06, «Limit»): a provider that refuses
// the connection for its limit twice in a row ends a reception; with a tap it keeps its slot and
// tries once after the highest lock time, again and again. When the provider lets it in, the
// recording starts, and a tap that was reading reports the seam «limit».
func TestTapHoldsOnAtTheLimitOfTheProvider(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := newPipeSource()
		src.setFail(&source.StatusError{Code: 509})
		ended := make(chan problem, 1)
		rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
		tap := tapOf(t, rc)
		l := readTap(t, tap)
		began := time.Now()
		rc.start()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		wait := max(tapRetryEvery, lockMax)
		want := []time.Duration{0, 0}
		for at := wait; at <= 5*time.Minute; at += wait {
			want = append(want, at)
		}
		if got := since(began, src.openTimes()); !slices.Equal(got, want) {
			t.Fatalf("attempts at %v, want two and then one every %v: %v", got, wait, want)
		}
		select {
		case p := <-ended:
			t.Fatalf("the reception ended with %s although a tap holds it", p)
		default:
		}
		if st, p := rc.status(); st != stateDisturbed || p != problemHTTPStatus {
			t.Fatalf("state %s %s", st, p)
		}
		if _, _, ok := rc.yieldRank(); ok {
			t.Fatal("a reception that holds on for a recording gives way")
		}

		src.setFail(nil)
		w := <-src.conns
		if d := time.Since(began); d%wait != 0 {
			t.Fatalf("the connection came after %v, not at an attempt", d)
		}
		s := livetest.NewStream()
		fed, _ := feedFrames(t, w, s, 3*s.GOP, nil, nil)
		synctest.Wait()
		l.check(t, fed)
		if _, _, seams := l.snap(); len(seams) != 0 {
			t.Fatalf("seams %v before the first data", seams)
		}

		// Refused again after it delivered: the tap that reads reports the seam of the limit.
		src.setFail(&source.StatusError{Code: 509})
		_ = w.Close()
		time.Sleep(time.Minute)
		src.setFail(nil)
		w = <-src.conns
		s = livetest.NewStream()
		again, _ := feedFrames(t, w, s, 3*s.GOP, nil, nil)
		synctest.Wait()
		l.check(t, append(fed, again...), TapSeamLimit)

		tap.Close()
		rc.stop()
		<-rc.done
	})
}

// TestTapHoldOnGivesAViewerTheLadder is concept 32 section 5.4: a viewer who comes while the
// reception of a recording holds on gets what a viewer of a source without a signal gets today: an
// attempt at once and the whole ladder, and «kein Signal» when no start point came in time. The
// reception goes on holding its slot for the recording; a conversion finds no input meanwhile.
func TestTapHoldOnGivesAViewerTheLadder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := newPipeSource()
		ended := make(chan problem, 1)
		rc := newReception(src.open, discardLog(), noScrub, func(p problem) { ended <- p })
		rc.start()
		w := <-src.conns
		tap := tapOf(t, rc)
		l := readTap(t, tap)
		s := livetest.NewStream()
		fed, _ := feedFrames(t, w, s, 3*s.GOP, nil, nil)
		src.setFail(errGone)
		_ = w.Close()
		time.Sleep(25 * time.Second) // the ladder is over, the reception holds on
		synctest.Wait()
		opens := len(src.openTimes())
		if opens != 1+len(recoveryWaits) {
			t.Fatalf("%d connections before the viewer", opens)
		}
		if _, ok := rc.attachFeed(); ok {
			t.Fatal("a conversion got the input of a reception that holds on")
		}

		v, ok := rc.attach()
		if !ok {
			t.Fatal("the reception that holds on took no viewer")
		}
		came := time.Now()
		if err := <-reader(v); !errors.Is(err, errNoSignal) || time.Since(came) != coldStartWait {
			t.Fatalf("the viewer ended with %v after %v, want no signal after %v", err, time.Since(came), coldStartWait)
		}
		v.close()
		time.Sleep(20 * time.Second)
		synctest.Wait()
		want := []time.Duration{0, 0, 500 * time.Millisecond, 1500 * time.Millisecond, 3500 * time.Millisecond, 8500 * time.Millisecond, 18500 * time.Millisecond}
		if got := since(came, src.openTimes()[opens:]); !slices.Equal(got, want) {
			t.Fatalf("attempts for the viewer at %v, want %v", got, want)
		}
		select {
		case p := <-ended:
			t.Fatalf("the reception ended with %s although a tap holds it", p)
		default:
		}

		// A viewer who comes when the source is back gets the picture, and the recording goes on.
		time.Sleep(10 * time.Second)
		src.setFail(nil)
		v, ok = rc.attach()
		if !ok {
			t.Fatal("the reception that holds on took no viewer")
		}
		w = <-src.conns
		s = livetest.NewStream()
		again, _ := feedFrames(t, w, s, 3*s.GOP, nil, nil)
		buf := make([]byte, copyChunk)
		if n, data, err := v.read(t.Context(), buf); err != nil || !data || n == 0 {
			t.Fatalf("the viewer after the source came back: %d bytes, data %v, err %v", n, data, err)
		}
		v.close()
		synctest.Wait()
		l.check(t, append(fed, again...), TapSeamDisturbed)
		tap.Close()
		rc.stop()
		<-rc.done
	})
}

// TestTapEndsWithItsReason is concept 32 section 5.5 (A-10): the tap learns why its reception
// ended as a fixed value, and the slot is free again.
func TestTapEndsWithItsReason(t *testing.T) {
	for _, tc := range []struct {
		name  string
		end   func(t *testing.T, e *env, conns *keptConns, ch, src int64)
		want  TapReason
		after error // what a new tap gets, nil: it opens (after the grace)
	}{
		{"the server stops", func(_ *testing.T, e *env, _ *keptConns, _, _ int64) {
			e.s.Stop()
		}, TapShutdown, ErrTapNotReady},
		{"the address of the channel changed", func(t *testing.T, e *env, _ *keptConns, ch, _ int64) {
			if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET http_user_agent = 'Other/2.0' WHERE id = ?`, ch); err != nil {
				t.Fatal(err)
			}
			if err := e.s.reload(t.Context()); err != nil {
				t.Fatal(err)
			}
		}, TapSourceChanged, nil},
		{"the channel is switched off", func(t *testing.T, e *env, _ *keptConns, ch, _ int64) {
			if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET enabled = 0 WHERE id = ?`, ch); err != nil {
				t.Fatal(err)
			}
			if err := e.s.reload(t.Context()); err != nil {
				t.Fatal(err)
			}
		}, TapChannelGone, ErrTapChannelGone},
		{"the source is deleted", func(t *testing.T, e *env, _ *keptConns, _, src int64) {
			if err := e.s.DeleteSource(t.Context(), src, false); err != nil {
				t.Fatal(err)
			}
		}, TapChannelGone, ErrTapChannelGone},
		{"the login is rejected", func(_ *testing.T, e *env, conns *keptConns, _, _ int64) {
			e.pipe.setFail(fmt.Errorf("open: %w", source.ErrAuthRejected))
			conns.breakAll()
		}, TapFinal, ErrTapRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, false)
				e.start()
				conns := e.feedKeeping()
				ch := e.insertChannels(model.LiveSourceList, 2, 1, 1)[0]
				src := e.s.cat.Load().byID[ch].sourceID
				time.Sleep(restartHold)
				tap := e.openTap(ch)
				l := readTap(t, tap)
				time.Sleep(5 * time.Second)
				synctest.Wait()
				if l.size() == 0 {
					t.Fatal("the tap read nothing")
				}
				tc.end(t, e, conns, ch, src)
				if got := l.endReason(t); got != tc.want {
					t.Fatalf("reason %q, want %q", got, tc.want)
				}
				synctest.Wait()
				if e.s.slots.inUse() != 0 || e.s.warm(ch) {
					t.Fatalf("after the end: %d slots, reception %v", e.s.slots.inUse(), e.s.warm(ch))
				}
				var end *TapEndError
				if _, err := tap.Read(t.Context(), make([]byte, copyChunk)); !errors.As(err, &end) || end.Reason != tc.want {
					t.Fatalf("a second read after the end: %v", err)
				}
				tap.Close()
				opens := e.opens()
				time.Sleep(tapGrace)
				if tc.after != nil {
					e.noTap(ch, tc.after, "after the end")
					if e.opens() != opens {
						t.Fatalf("%d connections opened for a tap that was refused", e.opens()-opens)
					}
					return
				}
				e.pipe.setFail(nil)
				again := readTap(t, e.openTap(ch))
				time.Sleep(5 * time.Second)
				synctest.Wait()
				if again.size() == 0 || e.opens() != opens+1 {
					t.Fatalf("a new tap: %d bytes over %d new connections", again.size(), e.opens()-opens)
				}
			})
		})
	}
}

// TestTapOpensNoConnectionForAChannelItCannotReceive is concept 32 section 5.1 (A-12): a tap of a
// channel that does not exist, is switched off, is not playable or whose source was refused for
// good opens no connection and takes no slot; before the service runs and after it stopped the
// answer says so and nothing about the channel.
func TestTapOpensNoConnectionForAChannelItCannotReceive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		if _, err := e.s.OpenTap(t.Context(), 1); !errors.Is(err, ErrTapNotReady) {
			t.Fatalf("before the start: %v", err)
		}
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1)
		time.Sleep(restartHold)
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET enabled = 0 WHERE id = ?`, ch[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.Write.ExecContext(t.Context(), `UPDATE live_channels SET unplayable = 'drm' WHERE id = ?`, ch[1]); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		e.noTap(ch[2]+1000, ErrTapChannelGone, "a channel that does not exist")
		e.noTap(ch[0], ErrTapChannelGone, "a channel that is switched off")
		e.noTap(ch[1], ErrTapRefused, "a channel that is not playable")
		if e.opens() != 0 || e.s.slots.inUse() != 0 {
			t.Fatalf("%d connections, %d slots for taps that were refused", e.opens(), e.s.slots.inUse())
		}

		// The source refuses the login: the first tap ends with «final», the next opens nothing.
		e.pipe.setFail(fmt.Errorf("open: %w", source.ErrAuthRejected))
		if got := readTap(t, e.openTap(ch[2])).endReason(t); got != TapFinal {
			t.Fatalf("reason %q of a rejected login", got)
		}
		synctest.Wait()
		e.noTap(ch[2], ErrTapRefused, "a source that refused the login")
		if e.opens() != 1 || e.s.slots.inUse() != 0 {
			t.Fatalf("%d connections, %d slots after the refusal, want the one attempt", e.opens(), e.s.slots.inUse())
		}

		e.s.Stop()
		e.noTap(ch[2], ErrTapNotReady, "after the stop")
	})
}

// pastWaits puts the start of the server a minute back and forgets when slots were given back last
// (the probe of a new source takes one): a test in real time cannot wait for the hold of a limited
// login (K32-T-25, TestTapWaitsAfterAStartOfTheServer) and for the grace (K32-T-52,
// TestTapTakesNoSlotOfAViewerOrARecording).
func (e *env) pastWaits() {
	e.s.slots.mu.Lock()
	e.s.slots.started = time.Now().Add(-restartHold)
	for _, l := range e.s.slots.logins {
		l.freedAt = time.Time{}
	}
	e.s.slots.mu.Unlock()
}

// TestTapOnEverySourceKind: the tap reads a channel of every kind of source through its real
// receiver (an HTTP stream, an HLS playlist, an Xtream login, a multicast group): whole packets
// from a start point on, with the tables, over the one connection of the reception. Its end gives
// the slot back, unless the reception is not the recording's alone: then it runs on without the
// hold of the tap.
func TestTapOnEverySourceKind(t *testing.T) {
	read := func(t *testing.T, e *env, channelID int64, alone bool) {
		t.Helper()
		tap, err := e.s.OpenTap(t.Context(), channelID)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer tap.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		buf := make([]byte, copyChunk)
		for total := 0; total < 100*ts.PacketSize; {
			run, err := tap.Read(ctx, buf)
			if err != nil {
				t.Fatalf("read after %d bytes: %v", total, err)
			}
			if len(run.Data) == 0 || len(run.Data)%ts.PacketSize != 0 {
				t.Fatalf("a run of %d bytes", len(run.Data))
			}
			if total == 0 && (len(run.Starts) == 0 || run.Starts[0].Offset != 0 || !videoStart(run.Data) || len(run.Tables) == 0 || run.Seam != TapSeamNone) {
				t.Fatalf("first run: starts %v, %d bytes of tables, seam %q", run.Starts, len(run.Tables), run.Seam)
			}
			total += len(run.Data)
		}
		if n := e.s.slots.inUse(); n != 1 {
			t.Fatalf("%d slots in use for one recording", n)
		}
		tap.Close()
		for range 1000 {
			e.s.mu.Lock()
			idle := e.s.idleCountLocked()
			e.s.mu.Unlock()
			if (alone && e.s.slots.inUse() == 0 && !e.s.warm(channelID)) || (!alone && idle == 1) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("the reception, its slot or the hold of the tap stayed after the tap")
	}

	t.Run("http stream", func(t *testing.T) {
		u, _ := streamingUpstream(t)
		e, srcs := httpEnv(t, u)
		e.pastWaits()
		read(t, e, srcs[0].ChannelID, true)
		if requests(u) != 1 {
			t.Fatalf("%d requests at the provider for one recording", requests(u))
		}
	})
	t.Run("hls", func(t *testing.T) {
		// A live playlist that moves on: every reload lists the next segments of one stream.
		var mu sync.Mutex
		st := livetest.NewStream()
		segments := map[int][]byte{}
		began := time.Now()
		u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if strings.HasSuffix(r.URL.Path, ".m3u8") {
				first := int(time.Since(began) / time.Second)
				list := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:" + strconv.Itoa(first) + "\n"
				for i := first; i < first+3; i++ {
					list += "#EXTINF:1.0,\ns" + strconv.Itoa(i) + ".ts\n"
				}
				_, _ = w.Write([]byte(list))
				return
			}
			n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path.Base(r.URL.Path), "s"), ".ts"))
			for i := len(segments); i <= n; i++ { // in order, so the stream goes on across segments
				segments[i] = st.Frames(st.GOP)
			}
			_, _ = w.Write(segments[n])
		}))
		t.Cleanup(u.Close)
		e, r := grantEnv(t)
		r.set("198.51.100.8:80", "198.51.100.8:80", u)
		src := e.addSource("HLS", "http://198.51.100.8/tv/a.m3u8")
		e.pastWaits()
		read(t, e, src.ChannelID, true)
	})
	t.Run("xtream", func(t *testing.T) {
		e, _, _ := panelEnv(t)
		src := e.createXtream("Panel")
		e.pastWaits()
		read(t, e, e.channelsOf(src.ID)["Eins"].id, true)
	})
	t.Run("multicast", func(t *testing.T) {
		fc := newFakeCompanion()
		e := newEnv(t, true, WithMulticast(fc))
		e.start()
		src := e.addSource("TV7", "udp://198.51.100.9@239.1.1.1:5000")
		e.grant(src.ID, model.LiveGrantMulticast)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			var addr *net.UDPAddr
			select {
			case addr = <-fc.addrs:
			case <-ctx.Done():
				return
			}
			sendTS(ctx, t, addr)
		}()
		// The grant started the check of the source (checkMulticast): the tap joins that reception,
		// which is held for the check and runs on after the tap.
		read(t, e, src.ChannelID, false)
		if j := fc.joined(); len(j) != 1 {
			t.Fatalf("%d joins for one recording", len(j))
		}
	})
}
