//go:build livetest

package live

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/catalog"
)

// TestReceiverEndedOnMerge is the stream part of AK-L-057 and interpretation B-9 (T-2: never two
// receivers for one channel): the receiver of a channel merged into another one ends within 5 s
// with every hold on it («Sender nicht verfügbar»), and the simulator sees no open connection.
func TestReceiverEndedOnMerge(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "a", 1, burst, time.Second)
	h := e.acquire(1, "s1")
	if n := e.svc.StreamViewers(1, 11); n != 1 || e.svc.StreamViewers(1, 99) != 0 {
		t.Fatalf("stream viewers %d", n)
	}
	e.res.setEntries(1, nil) // the entries went to the channel that stays
	t0 := time.Now()
	e.svc.ReceiverEnded(catalog.ReceiverEnd{ChannelID: 1})
	if c := waitHoldEnd(t, h, 5*time.Second); c != CodeUnavailable {
		t.Fatalf("hold ended with %q", c)
	}
	eventually(t, 5*time.Second, "no connection to the source", func() bool { return e.sim.ChannelStats("a").Open == 0 })
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("after %v", d)
	}
}

// TestReceiverEndedOnSplit: after a split the receiver of the old channel ends on the split entry
// within 5 s and connects again with its next entry; its hold stays. A split of an entry it does
// not run on changes nothing.
func TestReceiverEndedOnSplit(t *testing.T) {
	e := newEnv(t, speed)
	e.channel(1, "b", 1, burst, time.Second)
	e.channel(2, "c", 2, burst, time.Second)
	first, second := e.entry(1, "b", 1, 1), e.entry(1, "c", 2, 1) // stream ids 11 and 12
	second.Rank = 2
	e.res.setEntries(1, []Entry{first, second})
	h := e.acquire(1, "s1")
	if e.svc.StreamViewers(1, 11) != 1 || e.svc.StreamViewers(1, 12) != 0 {
		t.Fatal("viewers on the wrong entry")
	}
	requests := len(e.sim.Requests("/ts/b"))
	// ReceiverEnded decides under the lock of the service before it returns: a kick of the
	// connection or a new ladder shows at once in the wrapped cancel and the flag, no sleep needed.
	var kicks atomic.Int32
	e.svc.mu.Lock()
	st := e.svc.streams[1]
	if st == nil || st.connCancel == nil {
		e.svc.mu.Unlock()
		t.Fatal("no connection of channel 1")
	}
	orig := st.connCancel
	st.connCancel = func(cause error) { kicks.Add(1); orig(cause) }
	e.svc.mu.Unlock()
	e.svc.ReceiverEnded(catalog.ReceiverEnd{ChannelID: 1, StreamID: 12})
	e.svc.mu.Lock()
	same, reset := e.svc.streams[1] == st, st.resetLadder
	e.svc.mu.Unlock()
	if kicks.Load() != 0 || reset || !same || len(e.sim.Requests("/ts/b")) != requests || e.sim.ChannelStats("b").Open != 1 {
		t.Fatalf("a split of another entry touched the receiver: %d kicks, ladder reset %v, same stream %v", kicks.Load(), reset, same)
	}

	e.res.setEntries(1, []Entry{second}) // entry 11 is a channel of its own now
	t0 := time.Now()
	e.svc.ReceiverEnded(catalog.ReceiverEnd{ChannelID: 1, StreamID: 11})
	eventually(t, 5*time.Second, "the next entry", func() bool {
		return e.sim.ChannelStats("b").Open == 0 && e.sim.ChannelStats("c").Open == 1
	})
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("after %v", d)
	}
	if h.Err() != nil {
		t.Fatalf("the hold ended: %v", h.Err())
	}
	if e.svc.StreamViewers(1, 12) != 1 {
		t.Error("the viewer is not on the next entry")
	}
}
