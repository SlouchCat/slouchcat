package live

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/logging"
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
		if _, err := q.InsertLiveListChannel(ctx, liveq.InsertLiveListChannelParams{SourceID: src.ID, SourceKey: fmt.Sprintf("k%d", i),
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

// disturbedKeptWarm starts a service whose only channel is kept warm and whose source refuses
// every connection; after the hold of a start and one run of keepWarm the reception has run its
// ladder of seven attempts and the channel is disturbed. It returns the env, the log, the channel
// and its source.
func disturbedKeptWarm(t *testing.T) (*env, *syncBuffer, int64, int64) {
	e := newEnv(t, false)
	out := &syncBuffer{}
	e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	e.start()
	e.pipe.setFail(errors.New("dial tcp: connection refused"))
	ch := e.insertChannels(model.LiveSourceList, 3, 1, 1, 0)[0]
	time.Sleep(keepWarmEvery)
	settle()
	time.Sleep(20 * time.Second) // 0 + 0.5 + 1 + 2 + 5 + 10 s of waits
	settle()
	if e.opens() != len(recoveryWaits)+1 || e.s.warm(ch) {
		t.Fatalf("first attempt of the kept-warm channel: %d opens, warm %v", e.opens(), e.s.warm(ch))
	}
	return e, out, ch, e.s.cat.Load().byID[ch].sourceID
}

// keptProblem is the problem of the overview for the channel's source.
func (e *env) keptProblem(sourceID int64) string {
	e.t.Helper()
	st, err := e.s.Status(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, p := range st.Problems {
		if p.SourceID == sourceID {
			return p.Kind
		}
	}
	return ""
}

// TestKeptWarmWithoutSignalRetriedQuietly is concept 5.7 («für bereitgehaltene Sender ruhig alle
// 60 s»): a kept-warm channel whose reception ended disturbed and that nobody watches is tried
// again once per run of keepWarm with a single attempt, logged at Debug; the Warn «disturbed»
// comes once, when the state changed, and an Info when data comes back. The overview keeps the
// channel disturbed with its problem. A viewer gets the whole ladder and
// the normal lines at once, also when it joins a quiet attempt under way.
func TestKeptWarmWithoutSignalRetriedQuietly(t *testing.T) {
	t.Run("quiet", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, out, ch, src := disturbedKeptWarm(t)
			kind := e.keptProblem(src)
			if kind != string(problemUnreachable) {
				t.Fatalf("problem %q after the ladder", kind)
			}
			for run := 1; run <= 3; run++ {
				opens := e.opens()
				time.Sleep(keepWarmEvery)
				settle()
				if e.opens() != opens+1 {
					t.Fatalf("run %d: %d attempts, want one", run, e.opens()-opens)
				}
				if k := e.keptProblem(src); k != kind {
					t.Fatalf("run %d: problem %q, want %q", run, k, kind)
				}
				if st, p := e.problemOf(src); st != model.LiveStateDisturbed || p != string(problemUnreachable) {
					t.Fatalf("run %d: source %s %s", run, st, p)
				}
			}
			logged := out.String()
			if n := len(receptionLines(t, logged, "live reception disturbed")); n != 1 {
				t.Fatalf("%d Warn lines, want the one of the change", n)
			}
			if n := len(receptionLines(t, logged, "live reception broken, reconnecting")); n != len(recoveryWaits) {
				t.Fatalf("%d attempt lines, want only those of the first ladder", n)
			}
			quiet := receptionLines(t, logged, "live reception still disturbed")
			if len(quiet) != 3 || quiet[0]["level"] != "DEBUG" || quiet[0]["channel_id"] != float64(ch) || quiet[0]["problem"] != string(problemUnreachable) {
				t.Fatalf("quiet lines: %v", quiet)
			}

			// The source answers again: the next run recovers, says so once, and clears the problem.
			e.pipe.setFail(nil)
			e.feed()
			time.Sleep(keepWarmEvery)
			settle()
			if !e.s.warm(ch) {
				t.Fatal("the channel did not come back")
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
		})
	})
	t.Run("a viewer gets the ladder", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, out, ch, _ := disturbedKeptWarm(t)
			opens := e.opens()
			if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveNoSignal) {
				t.Fatalf("viewer: %v", err)
			}
			time.Sleep(20 * time.Second)
			settle()
			if e.opens() != opens+len(recoveryWaits)+1 {
				t.Fatalf("%d attempts for the viewer, want the ladder", e.opens()-opens)
			}
			if n := len(receptionLines(t, out.String(), "live reception disturbed")); n != 2 {
				t.Fatalf("%d Warn lines, want one per ladder", n)
			}
		})
	})
	t.Run("a viewer joins a quiet attempt", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, out, ch, _ := disturbedKeptWarm(t)
			e.pipe.setFail(nil)                        // connections open but stay silent (nobody feeds them)
			time.Sleep(keepWarmEvery - 19*time.Second) // a second into the next run, its attempt waits 10 s for data
			settle()
			if !e.s.warm(ch) {
				t.Fatal("no quiet attempt under way")
			}
			opens := e.opens()
			if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveNoSignal) {
				t.Fatalf("viewer: %v", err)
			}
			broken := len(receptionLines(t, out.String(), "live reception broken, reconnecting"))
			time.Sleep(30 * time.Second)
			settle()
			if e.opens() <= opens {
				t.Fatal("the attempt the viewer joined ended without the ladder")
			}
			if n := len(receptionLines(t, out.String(), "live reception broken, reconnecting")); n <= broken {
				t.Fatal("no attempt line for the viewer's ladder")
			}
			if n := len(receptionLines(t, out.String(), "live reception still disturbed")); n != 0 {
				t.Fatalf("%d quiet lines after a viewer joined", n)
			}
		})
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
// warm (no new connection); after the linger nothing is left. A login with one slot has no
// linger (7.3).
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

// TestAdjacentInSeveralGroups is D9 of package 10: a channel in two groups has neighbours in each
// of them besides those of its source; a channel next to it in no shared ring is no neighbour. Since
// package 12 (D7) a group's ring follows the order the administrator gave it.
func TestAdjacentInSeveralGroups(t *testing.T) {
	const a, b = 1, 2 // groups
	groups := map[int64][]int64{1: {a}, 2: {b}, 3: {a, b}, 4: nil, 5: {a}, 6: {b}}
	cat := &catalog{byID: map[int64]*channel{}, members: map[int64][]*channel{}}
	for id := int64(1); id <= 6; id++ {
		c := &channel{id: id, sourceID: 1, number: int(id), enabled: true, groups: groups[id],
			address: fmt.Sprintf("udp://@239.1.1.%d:1234", id)}
		cat.byID[id] = c
		cat.order = append(cat.order, c)
		for _, g := range c.groups {
			cat.members[g] = append(cat.members[g], c)
		}
	}
	for _, tc := range []struct {
		a, b int64
		want bool
	}{
		{3, 2, true},  // the source, and group b
		{3, 4, true},  // the source
		{3, 1, true},  // group a: 1, 3, 5
		{3, 5, true},  // group a
		{3, 6, true},  // group b: 2, 3, 6
		{6, 3, true},  // group b
		{1, 5, false}, // group a has 3 between them
		{2, 5, false}, // no ring has them side by side
		{4, 6, false}, // 4 is in no group
	} {
		if got := cat.adjacent(cat.byID[tc.a], cat.byID[tc.b]); got != tc.want {
			t.Errorf("adjacent(%d, %d) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}

	// The administrator orders group a as 5, 1, 3: 1 and 5 are neighbours now, 3 and 5 are not.
	cat.members[a] = []*channel{cat.byID[5], cat.byID[1], cat.byID[3]}
	for _, tc := range []struct {
		a, b int64
		want bool
	}{
		{1, 5, true}, {5, 1, true}, {1, 3, true}, {3, 1, true}, {3, 5, false}, {5, 3, false},
	} {
		if got := cat.adjacent(cat.byID[tc.a], cat.byID[tc.b]); got != tc.want {
			t.Errorf("ordered group: adjacent(%d, %d) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
