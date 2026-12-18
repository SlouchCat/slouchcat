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

// insertListEntries stores a list read from an address with slots (0: the default) and one
// channel per address, numbered from 1; keep lists the indexes of channels kept warm. It returns
// the channel ids and the source id.
func (e *env) insertListEntries(slots int, addresses []string, keep ...int) ([]int64, int64) {
	e.t.Helper()
	ctx := e.t.Context()
	q := liveq.New(e.db.Write)
	enc, err := e.s.keys.Encrypt("http://198.51.100.8/operator.m3u")
	if err != nil {
		e.t.Fatal(err)
	}
	src, err := q.InsertLiveSourceFull(ctx, liveq.InsertLiveSourceFullParams{Kind: model.LiveSourceList, Name: "list",
		Origin: originOf("http://198.51.100.8/operator.m3u"), AddressEnc: sql.NullString{String: enc, Valid: true},
		Slots: sql.NullInt64{Int64: int64(slots), Valid: slots > 0}, Now: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	kept := map[int]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	var ids []int64
	for i, address := range addresses {
		cu, err := e.s.keys.Encrypt(address)
		if err != nil {
			e.t.Fatal(err)
		}
		key := fmt.Sprintf("e%d", i)
		if _, err := q.InsertLiveListChannel(ctx, liveq.InsertLiveListChannelParams{SourceID: src.ID, SourceKey: key,
			Name: fmt.Sprintf("Sender %d", i+1), Number: sql.NullInt64{Int64: int64(i + 1), Valid: true},
			StreamUrlEnc: cu, Enabled: 1, Now: 1}); err != nil {
			e.t.Fatal(err)
		}
		var id int64
		if err := e.db.Read.QueryRow(`SELECT id FROM live_channels WHERE source_id = ? AND source_key = ?`, src.ID, key).Scan(&id); err != nil {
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
	return ids, src.ID
}

// groups returns n multicast group addresses from 239.4.0.first.
func groups(n, first int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("udp://@239.4.0.%d:1234", first+i))
	}
	return out
}

// streams returns n HTTP stream addresses of the provider of the list.
func streams(n, first int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("http://198.51.100.8/live/%d.ts", first+i))
	}
	return out
}

// statusSlots returns the slots of the source in the overview and how many are taken.
func (e *env) statusSlots(sourceID int64) (int, int) {
	e.t.Helper()
	st, err := e.s.Status(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range st.Sources {
		if s.ID == sourceID {
			return s.Slots, s.SlotsInUse
		}
	}
	e.t.Fatalf("source %d not in the overview", sourceID)
	return 0, 0
}

// TestMulticastListLoginIsNotLimited (5.6, 7.2, 20.2 «Empfangsplätze»): the multicast channels of
// a list (the shape of a real multicast installation) are a multicast login: 8 slots without an
// entered number, no hold after a start (kept-warm channels and neighbours start at once), setups
// side by side; the overview shows that login, and keeping warm allows slots minus one.
func TestMulticastListLoginIsNotLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch, srcID := e.insertListEntries(0, groups(10, 1), 0, 1)
		cat := e.s.cat.Load()
		login := cat.byID[ch[0]].login
		if sp := cat.logins[login]; sp == nil || sp.limited || sp.capacity != defaultSlotsMulticast || login == cat.sourceLogin[srcID] {
			t.Fatalf("login of the multicast channels %q: %+v", login, sp)
		}
		settle()
		if got := e.warmSet(ch[:2]...); got != sortedIDs(ch[0], ch[1]) {
			t.Fatalf("kept warm right after a start: %s", got)
		}
		release := e.s.holdNeighbours(cat.byID[ch[5]], ch[6], ch[4])
		defer release()
		settle()
		if got := e.warmSet(ch[4], ch[6]); got != sortedIDs(ch[4], ch[6]) {
			t.Fatalf("neighbours right after a start: %s", got)
		}
		a, err := e.s.slots.setup(t.Context(), login)
		if err != nil {
			t.Fatal(err)
		}
		b, err := e.s.slots.setup(t.Context(), login) // does not wait for a
		if err != nil {
			t.Fatal(err)
		}
		a(false)
		b(false)
		if slots, inUse := e.statusSlots(srcID); slots != defaultSlotsMulticast || inUse != 4 {
			t.Fatalf("overview: %d of %d slots taken, want 4 of %d", inUse, slots, defaultSlotsMulticast)
		}
		seven, _, _ := e.s.mayKeepWarm(ch[:7])
		eight, _, _ := e.s.mayKeepWarm(ch[:8])
		if !seven || eight {
			t.Fatal("keeping warm is not bounded by slots minus one of the multicast login")
		}
	})
}

// TestMulticastListExplicitSlotsBound: «Plätze» = 7 on a multicast list bounds what is open at
// once: six channels kept warm and a viewer fill it; a second viewer pushes a kept-warm channel
// out, never an eighth group.
func TestMulticastListExplicitSlotsBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch, srcID := e.insertListEntries(7, groups(10, 1), 0, 1, 2, 3, 4, 5, 6)
		login := e.s.cat.Load().byID[ch[0]].login
		if sp := e.s.cat.Load().logins[login]; sp.limited || sp.capacity != 7 {
			t.Fatalf("login: %+v", sp)
		}
		settle()
		if got := e.warmSet(ch...); got != fmt.Sprint(ch[:6]) {
			t.Fatalf("kept warm %s, want six (slots minus one)", got)
		}
		one := e.fetch(viewerSession(1, 1, 10), ch[8])
		one.waitData(t)
		two := e.fetch(viewerSession(2, 2, 20), ch[9])
		two.waitData(t)
		settle()
		if _, inUse := e.s.slots.usage(login); inUse != 7 || e.opens() != 8 {
			t.Fatalf("%d slots taken after %d opens, want 7 after 8", inUse, e.opens())
		}
		if got := e.warmSet(ch[:6]...); got != fmt.Sprint(ch[1:6]) {
			t.Fatalf("kept warm %s, want the oldest given way", got)
		}
		if slots, inUse := e.statusSlots(srcID); slots != 7 || inUse != 7 {
			t.Fatalf("overview: %d of %d", inUse, slots)
		}
		one.stop(t)
		two.stop(t)
	})
}

// TestMixedListKeepsProviderLogin: in a list with multicast groups and HTTP streams, the HTTP
// channels keep the provider login (limited, one slot, the hold after a start, setups one at a
// time); only the multicast channels are a multicast login.
func TestMixedListKeepsProviderLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch, srcID := e.insertListEntries(0, append(groups(3, 1), streams(3, 1)...), 0, 3)
		cat := e.s.cat.Load()
		mc, http := cat.byID[ch[0]].login, cat.byID[ch[3]].login
		if http != cat.sourceLogin[srcID] || mc == http {
			t.Fatalf("logins: multicast %q, HTTP %q, source %q", mc, http, cat.sourceLogin[srcID])
		}
		if sp := cat.logins[http]; !sp.limited || sp.capacity != defaultSlotsHTTP || sp.pool != "" {
			t.Fatalf("provider login: %+v", sp)
		}
		if sp := cat.logins[mc]; sp.limited || sp.capacity != defaultSlotsMulticast || sp.pool != "" {
			t.Fatalf("multicast login: %+v", sp)
		}
		settle()
		if got := e.warmSet(ch[0], ch[3]); got != sortedIDs(ch[0]) {
			t.Fatalf("kept warm %s: the multicast one at once, none on a provider login with one slot", got)
		}
		if err := e.s.slots.acquire(http, forWarm); !errors.Is(err, errRestartHold) {
			t.Fatalf("provider login right after a start: %v", err)
		}
		first, err := e.s.slots.setup(t.Context(), http)
		if err != nil {
			t.Fatal(err)
		}
		second := make(chan struct{})
		go func() {
			if done, err := e.s.slots.setup(t.Context(), http); err == nil {
				done(false)
			}
			close(second)
		}()
		synctest.Wait()
		select {
		case <-second:
			t.Fatal("two setups of the provider login at once")
		default:
		}
		first(false)
		<-second
		time.Sleep(restartHold)
		if err := e.s.slots.acquire(http, forWarm); err != nil {
			t.Fatalf("provider login after the hold: %v", err)
		}
		e.s.slots.release(http, true)
	})
}

// TestMixedListExplicitSlotsBoundBoth: the number of slots of a mixed list bounds its multicast
// groups and its provider connections together (the stricter reading of 5.6, one number per
// source): with 2, a viewer of a group and one of a stream fill it and a third viewer is refused.
func TestMixedListExplicitSlotsBoundBoth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch, srcID := e.insertListEntries(2, append(groups(2, 1), streams(2, 1)...))
		cat := e.s.cat.Load()
		mc, http := cat.byID[ch[0]].login, cat.byID[ch[2]].login
		if sp := cat.logins[mc]; sp.limited || sp.capacity != 2 || sp.pool != http {
			t.Fatalf("multicast login: %+v", sp)
		}
		one := e.fetch(viewerSession(1, 1, 10), ch[0])
		one.waitData(t)
		two := e.fetch(viewerSession(2, 2, 20), ch[2])
		two.waitData(t)
		if err := e.refused(viewerSession(3, 3, 30), ch[1]); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("third viewer: %v", err)
		}
		if slots, inUse := e.statusSlots(srcID); slots != 2 || inUse != 2 {
			t.Fatalf("overview: %d of %d", inUse, slots)
		}
		one.stop(t)
		two.stop(t)
	})
}
