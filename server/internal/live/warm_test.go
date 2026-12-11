package live

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// insertChannels stores a source of kind with slots (0: the default) and n channels numbered
// first, first+1, …; keep lists the indexes of channels kept warm. It returns the channel ids.
func (e *env) insertChannels(kind string, slots, n, first int, keep ...int) []int64 {
	e.t.Helper()
	ctx := e.t.Context()
	q := liveq.New(e.db.Write)
	address := fmt.Sprintf("http://198.51.100.%d/liste.m3u", first)
	if kind == model.LiveSourceMulticast {
		address = fmt.Sprintf("udp://@239.1.1.%d:1234", first)
	}
	enc, err := e.s.keys.Encrypt(address)
	if err != nil {
		e.t.Fatal(err)
	}
	src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: kind, Name: kind, Origin: originOf(address),
		AddressEnc: sql.NullString{String: enc, Valid: true}, Slots: sql.NullInt64{Int64: int64(slots), Valid: slots > 0},
		DisabledGroups: "[]", Now: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	kept := map[int]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	var ids []int64
	for i := range n {
		url := fmt.Sprintf("udp://@239.2.%d.%d:1234", first, i)
		if kind != model.LiveSourceMulticast {
			url = fmt.Sprintf("http://198.51.100.%d/live/%d.ts", first, i)
		}
		cu, err := e.s.keys.Encrypt(url)
		if err != nil {
			e.t.Fatal(err)
		}
		if err := q.InsertLiveListChannel(ctx, liveq.InsertLiveListChannelParams{SourceID: src.ID, SourceKey: fmt.Sprintf("k%d", i),
			Name: fmt.Sprintf("Sender %d", first+i), Number: sql.NullInt64{Int64: int64(first + i), Valid: true},
			StreamUrlEnc: cu, Enabled: 1, Now: 1}); err != nil {
			e.t.Fatal(err)
		}
		var id int64
		if err := e.db.Read.QueryRow(`SELECT id FROM live_channels WHERE source_id = ? AND source_key = ?`, src.ID, fmt.Sprintf("k%d", i)).Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		if kept[i] {
			if _, err := e.db.Write.Exec(`UPDATE live_channels SET keep_warm = 1 WHERE id = ?`, id); err != nil {
				e.t.Fatal(err)
			}
		}
		ids = append(ids, id)
	}
	if err := e.s.reload(ctx); err != nil {
		e.t.Fatal(err)
	}
	return ids
}

// settle lets the receptions of the bubble reach their next wait.
func settle() {
	time.Sleep(10 * time.Millisecond)
	synctest.Wait()
}

func (e *env) warmSet(ids ...int64) string {
	var out []int64
	for _, id := range ids {
		if e.s.warm(id) {
			out = append(out, id)
		}
	}
	return fmt.Sprint(out)
}

// TestKeepWarm is K31-F-20: a kept-warm channel is received without a viewer, on a limited login
// after the hold that follows a start, and a viewer joins it from its start buffer without a new
// connection. A login keeps at most its slots minus one warm, a login with one slot none (7.3).
func TestKeepWarm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 3, 1, 0, 1, 2)
		single := e.insertChannels(model.LiveSourceList, 1, 1, 50, 0)
		settle()
		if e.opens() != 0 || e.s.slots.inUse() != 0 {
			t.Fatalf("kept warm during the hold after a start: %d opens", e.opens())
		}
		time.Sleep(keepWarmEvery)
		settle()
		if got := e.warmSet(ch[0], ch[1], ch[2], single[0]); got != fmt.Sprint(ch[:2]) {
			t.Fatalf("warm %s, want %v (slots minus one, nothing on a single slot)", got, ch[:2])
		}
		opens := e.opens()
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		if e.opens() != opens {
			t.Fatal("a viewer of a kept-warm channel opened a connection")
		}
		f.stop(t)
		settle()
		if !e.s.warm(ch[0]) {
			t.Fatal("a kept-warm channel ended with its viewer")
		}
		// Switched off: it lingers, then ends.
		if _, err := e.db.Write.Exec(`UPDATE live_channels SET keep_warm = 0 WHERE id = ?`, ch[0]); err != nil {
			t.Fatal(err)
		}
		if err := e.s.reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(lingerDefault + time.Second)
		settle()
		if e.s.warm(ch[0]) || !e.s.warm(ch[1]) {
			t.Fatalf("after switching off: warm %s", e.warmSet(ch...))
		}
	})
}

// TestKeepWarmGivesWay is K31-F-21: login with 3 slots, 2 kept-warm channels, a viewer on a
// third; a second viewer on a fourth: one kept-warm channel (the oldest) ends, the second viewer
// gets its picture, the first stays undisturbed. Lingering gives way before keeping warm.
func TestKeepWarmGivesWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.s.setWarm(lingerDefault, maxWarmDefault)
		ch := e.insertChannels(model.LiveSourceList, 3, 5, 1, 0, 1)
		time.Sleep(keepWarmEvery)
		settle()
		first := e.fetch(viewerSession(1, 1, 10), ch[2])
		first.waitData(t)
		second := e.fetch(viewerSession(2, 2, 20), ch[3])
		second.waitData(t)
		if e.s.slots.inUse() != 3 || e.warmSet(ch[0], ch[1]) != fmt.Sprint(ch[1:2]) {
			t.Fatalf("slots %d, warm %s", e.s.slots.inUse(), e.warmSet(ch...))
		}
		select {
		case err := <-first.done:
			t.Fatalf("the first viewer ended: %v", err)
		default:
		}
		// The second viewer leaves: its channel lingers. A third viewer takes that slot, not the
		// one of the kept-warm channel.
		second.stop(t)
		settle()
		if !e.s.warm(ch[3]) {
			t.Fatal("no linger")
		}
		third := e.fetch(viewerSession(3, 3, 30), ch[4])
		third.waitData(t)
		if e.warmSet(ch...) != fmt.Sprint([]int64{ch[1], ch[2], ch[4]}) {
			t.Fatalf("warm %s", e.warmSet(ch...))
		}
		// The last kept-warm channel gives way to a fourth viewer; with all slots watched nothing
		// gives way and a fifth viewer is refused.
		fourth := e.fetch(viewerSession(4, 4, 40), ch[0])
		fourth.waitData(t)
		if err := e.refused(viewerSession(5, 5, 50), ch[3]); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("all slots watched: %v", err)
		}
	})
}

// TestLinger is K31-F-23: switching back and forth between two channels, the switch back is
// warm (no new connection); after the linger nothing is left. A login with one slot and sandbox
// mode have no linger (7.3, B.11).
func TestLinger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		a := e.fetch(viewerSession(1, 1, 10), ch[0])
		a.waitData(t)
		a.stop(t)
		b := e.fetch(viewerSession(1, 1, 10), ch[1])
		b.waitData(t)
		b.stop(t)
		opens := e.opens()
		a = e.fetch(viewerSession(1, 1, 10), ch[0])
		a.waitData(t)
		if e.opens() != opens {
			t.Fatal("the switch back was cold")
		}
		a.stop(t)
		time.Sleep(lingerDefault + time.Second)
		settle()
		if e.s.slots.inUse() != 0 || e.warmSet(ch...) != "[]" {
			t.Fatalf("after the linger: %d slots, warm %s", e.s.slots.inUse(), e.warmSet(ch...))
		}
		one := e.insertChannels(model.LiveSourceList, 1, 1, 60)
		f := e.fetch(viewerSession(1, 1, 10), one[0])
		f.waitData(t)
		f.stop(t)
		settle()
		if e.s.warm(one[0]) {
			t.Fatal("a login with one slot lingers")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false, WithSandbox(true), WithSandboxLiveSlots(4))
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 1, 1, 0)
		time.Sleep(keepWarmEvery)
		settle()
		if e.opens() != 0 {
			t.Fatal("kept warm in sandbox mode")
		}
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		f.stop(t)
		settle()
		if e.s.warm(ch[0]) {
			t.Fatal("linger in sandbox mode")
		}
	})
}

// TestNeighbours is K31-F-24: a viewer on channel 5 of a multicast source: 4 and 6 are warm at
// once; a channel of another source or not next to it is not; they linger after the viewer moved
// on, then end. A login with a limit never gets neighbours.
func TestNeighbours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		mc := e.insertChannels(model.LiveSourceMulticast, 0, 5, 3) // numbers 3 to 7
		other := e.insertChannels(model.LiveSourceMulticast, 0, 1, 8)
		cat := e.s.cat.Load()
		five := cat.byID[mc[2]]
		release := e.s.holdNeighbours(five, mc[3], mc[1], mc[0], other[0])
		settle()
		if got := e.warmSet(append(mc, other...)...); got != fmt.Sprint([]int64{mc[1], mc[3]}) {
			t.Fatalf("neighbours warm %s", got)
		}
		release()
		release()
		settle()
		if !e.s.warm(mc[1]) || !e.s.warm(mc[3]) {
			t.Fatal("neighbours did not linger")
		}
		time.Sleep(lingerDefault + time.Second)
		settle()
		if e.warmSet(mc...) != "[]" || e.s.slots.inUse() != 0 {
			t.Fatalf("after the linger: warm %s", e.warmSet(mc...))
		}
		http := e.insertChannels(model.LiveSourceList, 4, 3, 20)
		e.s.holdNeighbours(e.s.cat.Load().byID[http[1]], http[0], http[2])
		settle()
		if e.opens() != 2 || e.warmSet(http...) != "[]" {
			t.Fatalf("neighbours on a limited login: %d opens in total, want 2", e.opens())
		}
	})
}

// TestWarmLimit is K31-N-10: the warm channels without a viewer stay within the limit; a lower
// limit ends the oldest at once, neighbours before lingering before kept warm.
func TestWarmLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		e.s.setWarm(lingerDefault, 2)
		kept := e.insertChannels(model.LiveSourceMulticast, 0, 4, 1, 0, 1, 2, 3)
		settle()
		if got := e.warmSet(kept...); got != fmt.Sprint(kept[:2]) {
			t.Fatalf("kept warm %s, want two", got)
		}
		f := e.fetch(viewerSession(1, 1, 10), kept[3])
		f.waitData(t)
		f.stop(t) // lingers: three without a viewer, one too many; the lingering one ends
		settle()
		if got := e.warmSet(kept...); got != fmt.Sprint(kept[:2]) {
			t.Fatalf("after the viewer left: warm %s", got)
		}
		e.s.setWarm(lingerDefault, 1)
		settle()
		if got := e.warmSet(kept...); got != fmt.Sprint(kept[1:2]) {
			t.Fatalf("lower limit: warm %s, want the newer", got)
		}
	})
}
