package live

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestLoginOf: sources with the same provider host and user share a login (5.6, build plan
// B.10); the user comes from the user info, the query or the Xtream path.
func TestLoginOf(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"http://198.51.100.7:8080/live/u1/pw-FAKE/1.ts", "http://198.51.100.7:8080/live/u1/pw-FAKE/2.ts", true},
		{"http://198.51.100.7:8080/live/u1/pw-FAKE/1.ts", "http://198.51.100.7:8080/live/u2/pw-FAKE/1.ts", false},
		{"http://user:pw-FAKE@Provider.Example:80/a.ts", "http://user@provider.example/b.ts", true},
		{"http://198.51.100.7/get.php?username=u1&password=pw-FAKE", "http://198.51.100.7/x.ts?user=u1", true},
		{"http://198.51.100.7/a.ts", "https://198.51.100.7/a.ts", false},
		{"http://198.51.100.7/a.ts", "http://198.51.100.8/a.ts", false},
		{"https://198.51.100.7/a.ts", "https://198.51.100.7:443/b.ts", true},
	} {
		ka, kb := loginOf(1, model.LiveSourceStream, tc.a, ""), loginOf(2, model.LiveSourceList, tc.b, "")
		if (ka == kb) != tc.same {
			t.Errorf("%s / %s: %q %q", tc.a, tc.b, ka, kb)
		}
	}
	if loginOf(1, model.LiveSourceList, "", "") == loginOf(2, model.LiveSourceList, "", "") {
		t.Error("two lists from files share a login")
	}
	if loginOf(1, model.LiveSourceMulticast, "udp://@239.1.1.1:1234", "") == loginOf(2, model.LiveSourceMulticast, "udp://@239.1.1.1:1234", "") {
		t.Error("two multicast sources share a login")
	}
	if loginOf(1, model.LiveSourceXtream, "http://198.51.100.7:8080", "u1") != loginOf(2, model.LiveSourceStream, "http://198.51.100.7:8080/live/u1/pw-FAKE/3.ts", "") {
		t.Error("an Xtream login and a stream of its user do not share a login")
	}
}

// TestLoginResolve: «teilt Plätze mit» follows the named source (a loop falls back to the own
// address), the capacity is the smallest the sources set or the default of the kind, an Xtream
// login stays at or below max_connections, the lock time is the longest.
func TestLoginResolve(t *testing.T) {
	srcs := map[int64]*sourceLogin{
		1: {id: 1, kind: model.LiveSourceStream, address: "http://198.51.100.7/a.ts"},
		2: {id: 2, kind: model.LiveSourceList, address: "http://198.51.100.7/list.m3u", slots: 3, lockMS: 2000},
		3: {id: 3, kind: model.LiveSourceList, sharesID: 1, slots: 5},
		4: {id: 4, kind: model.LiveSourceXtream, address: "http://198.51.100.9", xUser: "u", slots: 6, maxConn: 2},
		5: {id: 5, kind: model.LiveSourceMulticast, address: "udp://@239.1.1.1:1234"},
		6: {id: 6, kind: model.LiveSourceStream, address: "http://198.51.100.10/a.ts", sharesID: 7},
		7: {id: 7, kind: model.LiveSourceStream, address: "http://198.51.100.11/a.ts", sharesID: 6},
		8: {id: 8, kind: model.LiveSourceStream, address: "http://198.51.100.12/a.ts", sharesID: 99},
	}
	keys, specs := resolveLogins(srcs)
	if keys[1] != keys[2] || keys[3] != keys[1] {
		t.Fatalf("logins %q %q %q", keys[1], keys[2], keys[3])
	}
	if sp := specs[keys[1]]; sp.capacity != 3 || !sp.limited || sp.lockMS != 2000 || len(sp.sources) != 3 {
		t.Fatalf("shared login: %+v", sp)
	}
	if sp := specs[keys[4]]; sp.capacity != 2 {
		t.Fatalf("Xtream above max_connections: %+v", sp)
	}
	if sp := specs[keys[5]]; sp.capacity != defaultSlotsMulticast || sp.limited {
		t.Fatalf("multicast: %+v", sp)
	}
	if keys[6] == "" || keys[7] == "" || keys[8] != loginOf(8, model.LiveSourceStream, "http://198.51.100.12/a.ts", "") {
		t.Fatalf("loop or missing source: %q %q %q", keys[6], keys[7], keys[8])
	}
	if sp := specs[keys[8]]; sp.capacity != defaultSlotsHTTP {
		t.Fatalf("default: %+v", sp)
	}
}

// provider is a counting fake of a provider with a connection limit: it counts the connections
// open at once and the setups running at once, and answers 509 above its limit.
type provider struct {
	limit   int
	mu      sync.Mutex
	open    int
	maxOpen int
	setups  atomic.Int32
	maxSet  atomic.Int32
	opens   []time.Time
	refused int
}

func (p *provider) opener() opener {
	return func(ctx context.Context) (io.ReadCloser, error) {
		n := p.setups.Add(1)
		defer p.setups.Add(-1)
		for {
			m := p.maxSet.Load()
			if n <= m || p.maxSet.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond) // the time of a connection setup
		p.mu.Lock()
		defer p.mu.Unlock()
		p.opens = append(p.opens, time.Now())
		if p.limit > 0 && p.open >= p.limit {
			p.refused++
			return nil, &source.StatusError{Code: 509}
		}
		p.open++
		p.maxOpen = max(p.maxOpen, p.open)
		return &provConn{p: p}, nil
	}
}

type provConn struct {
	p    *provider
	once sync.Once
}

func (c *provConn) Read([]byte) (int, error) { return 0, io.EOF }
func (c *provConn) Close() error {
	c.once.Do(func() {
		c.p.mu.Lock()
		c.p.open--
		c.p.mu.Unlock()
	})
	return nil
}

// TestSlotsCountingProvider is K31-F-08 at the slots: zapping viewers, kept-warm channels, probes
// and two sources of one login compete for a login of two slots; the provider never sees more
// than two connections and never two setups at once, and every refusal is busy.
func TestSlotsCountingProvider(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginOf(1, model.LiveSourceList, "http://198.51.100.7/list.m3u", "")
		other := loginOf(2, model.LiveSourceStream, "http://198.51.100.7/x.ts", "") // the second source of the login
		if key != other {
			t.Fatal("two sources of one provider and user do not share a login")
		}
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 2, limited: true}})
		p := &provider{limit: 2}
		open := gated(sl, key, p.opener(), nil)
		time.Sleep(restartHold) // after the hold kept-warm channels may take slots
		var wg sync.WaitGroup
		var granted, busy atomic.Int32
		for i := range 30 {
			pp := []purpose{forViewer, forWarm, forProbe}[i%3]
			wg.Go(func() {
				time.Sleep(time.Duration(i) * 20 * time.Millisecond)
				if err := sl.acquire(key, pp); err != nil {
					if !errors.Is(err, errSlotsBusy) {
						t.Errorf("acquire: %v", err)
					}
					busy.Add(1)
					return
				}
				granted.Add(1)
				body, err := open(t.Context())
				if err == nil {
					time.Sleep(200 * time.Millisecond) // watching, then zapping on
					_ = body.Close()
				}
				sl.release(key, err == nil)
			})
		}
		wg.Wait()
		if p.maxOpen > 2 || p.maxSet.Load() > 1 || p.refused != 0 {
			t.Fatalf("provider: %d connections and %d setups at once, %d refused", p.maxOpen, p.maxSet.Load(), p.refused)
		}
		if granted.Load() == 0 || busy.Load() == 0 || sl.inUse() != 0 {
			t.Fatalf("%d granted, %d busy, %d in use", granted.Load(), busy.Load(), sl.inUse())
		}
	})
}

// TestSlotsOrderOfArrival: setups of a limited login run one at a time in the order of arrival;
// a cancelled wait leaves the queue (an abandoned setup counts as closed) and the next one runs.
// A login without a limit sets up side by side.
func TestSlotsOrderOfArrival(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginKey("198.51.100.7:80|u")
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 8, limited: true}})
		first, err := sl.setup(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		var order []int
		var mu sync.Mutex
		var wg sync.WaitGroup
		abandon, cancel := context.WithCancel(t.Context())
		for i := range 4 {
			ctx := t.Context()
			if i == 1 {
				ctx = abandon
			}
			wg.Go(func() {
				time.Sleep(time.Duration(i) * time.Millisecond)
				done, err := sl.setup(ctx, key)
				if err != nil {
					return
				}
				mu.Lock()
				order = append(order, i)
				mu.Unlock()
				time.Sleep(time.Millisecond)
				done(false)
			})
		}
		time.Sleep(10 * time.Millisecond)
		cancel()
		synctest.Wait()
		first(false)
		wg.Wait()
		if len(order) != 3 || order[0] != 0 || order[1] != 2 || order[2] != 3 {
			t.Fatalf("order %v", order)
		}
		free := loginKey("source:5")
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 8, limited: true}, free: {capacity: 8}})
		a, _ := sl.setup(t.Context(), free)
		b, err := sl.setup(t.Context(), free) // does not wait for a
		if err != nil {
			t.Fatal(err)
		}
		a(false)
		b(false)
	})
}

// TestLockTime: a provider that refuses a connection for its limit although a slot was free gives
// the login a lock time of 1 s, doubled at each further refusal, at most 30 s; it is stored, the
// next setup waits for it after the last closed connection, and a stored lock is kept.
func TestLockTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginKey("198.51.100.7:80|u")
		var stored []time.Duration
		sl.learned = func(k loginKey, d time.Duration) {
			if k == key {
				stored = append(stored, d)
			}
		}
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 1, limited: true}})
		var opens []time.Time
		refuse := func(context.Context) (io.ReadCloser, error) {
			opens = append(opens, time.Now())
			return nil, &source.StatusError{Code: 509}
		}
		open := gated(sl, key, refuse, nil)
		for range 7 {
			if _, err := open(t.Context()); !limitRefusal(err) {
				t.Fatalf("open: %v", err)
			}
		}
		want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
		for i, d := range want {
			if stored[i] != d {
				t.Fatalf("lock times %v", stored)
			}
		}
		for i := 1; i < len(opens); i++ {
			if gap := opens[i].Sub(opens[i-1]); gap != want[i-1] {
				t.Fatalf("attempt %d after %v, want %v", i, gap, want[i-1])
			}
		}
		// A stored lock time: the next connection after a closed one waits for it.
		sl2 := newSlots()
		sl2.configure(map[loginKey]*loginSpec{key: {capacity: 1, limited: true, lockMS: 3000}})
		if err := sl2.acquire(key, forViewer); err != nil {
			t.Fatal(err)
		}
		sl2.release(key, true)
		closed := time.Now()
		done, err := sl2.setup(t.Context(), key)
		if err != nil || time.Since(closed) != 3*time.Second {
			t.Fatalf("setup after %v: %v", time.Since(closed), err)
		}
		done(false)
		for _, code := range []int{429, 458, 503, 509} {
			if !limitRefusal(&source.StatusError{Code: code}) {
				t.Errorf("%d is no refusal for the limit", code)
			}
		}
		if limitRefusal(source.ErrAuthRejected) || limitRefusal(&source.StatusError{Code: 500}) {
			t.Error("a rejected login or a 500 counts as the limit")
		}
	})
}

// TestLockTimeReceptionGivesUp (5.7): a reception whose provider refuses for its limit tries once
// more after the learned lock time, then ends; its viewer gets «Empfangsplätze belegt» and the
// lock time is stored in the sources of the login.
func TestLockTimeReceptionGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		ch := e.addSource("Eins", testAddress(1)).ChannelID
		e.pipe.setFail(&source.StatusError{Code: 509})
		if err := e.refused(viewerSession(1, 1, 10), ch); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("fetch: %v, want live_slots_busy", err)
		}
		opens := e.pipe.openTimes()
		if len(opens) != 2 || opens[1].Sub(opens[0]) != lockFirst {
			t.Fatalf("attempts at %v", since(opens[0], opens))
		}
		var lock int64
		if err := e.db.Read.QueryRowContext(t.Context(), `SELECT lock_ms FROM live_sources`).Scan(&lock); err != nil || lock != 2000 {
			t.Fatalf("stored lock %d ms: %v", lock, err)
		}
	})
}

// TestSlotsTapGrace (K32-T-52): the slot itself refuses a recording for tapGrace after one was given
// back, so none slips in between the look at the grace and the taking of the slot. A viewer gets it
// at once, and a full login stays «busy» for the recording.
func TestSlotsTapGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl, key := newSlots(), srcLogin(1)
		take := func(p purpose, want error) {
			t.Helper()
			if err := sl.acquire(key, p); !errors.Is(err, want) || (want == nil && err != nil) {
				t.Fatalf("purpose %d: %v, want %v", p, err, want)
			}
		}
		take(forTap, nil)
		take(forTap, errSlotsBusy)
		sl.release(key, true)
		take(forTap, errTapGrace)
		take(forViewer, nil)
		sl.release(key, false)
		time.Sleep(tapGrace - time.Millisecond)
		take(forTap, errTapGrace)
		time.Sleep(time.Millisecond)
		take(forTap, nil)
	})
}

// TestSlotsRestartHold: right after a start no kept-warm channel of a limited login takes a slot;
// viewers and probes do, and after 60 s kept-warm channels do too (5.6). A login without a limit
// (multicast) is not held.
func TestSlotsRestartHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		limited, free := loginKey("198.51.100.7:80|u"), loginKey("source:9")
		sl.configure(map[loginKey]*loginSpec{limited: {capacity: 4, limited: true}, free: {capacity: 8}})
		if err := sl.acquire(limited, forWarm); !errors.Is(err, errRestartHold) {
			t.Fatalf("kept warm right after the start: %v", err)
		}
		for _, p := range []purpose{forViewer, forProbe} {
			if err := sl.acquire(limited, p); err != nil {
				t.Fatalf("purpose %d: %v", p, err)
			}
		}
		if err := sl.acquire(free, forWarm); err != nil {
			t.Fatalf("multicast kept warm: %v", err)
		}
		time.Sleep(restartHold)
		if err := sl.acquire(limited, forWarm); err != nil {
			t.Fatalf("kept warm after 60 s: %v", err)
		}
	})
}

// setLock stores the lock time of every source and loads the catalog again (the field of the
// source dialog, 5.6).
func (e *env) setLock(d time.Duration) {
	e.t.Helper()
	if _, err := e.db.Write.ExecContext(e.t.Context(), `UPDATE live_sources SET lock_ms = ?`, d.Milliseconds()); err != nil {
		e.t.Fatal(err)
	}
	if err := e.s.reload(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

// TestLockTimeLongerThanColdStart: on a login with one slot and a learned lock time longer than
// the cold start (5.6, 6.2), a zap waits for the lock and starts instead of answering «kein
// Signal» after coldStartWait. A lock that leaves no room for a cold start before the devices give
// up is answered at once with «Empfangsplätze belegt» and opens nothing. A fetch that left while
// its reception waited for the lock opened no connection, so the lock runs on from the last
// closed one.
func TestLockTimeLongerThanColdStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		one := e.addSource("Eins", testAddress(1)).ChannelID
		two := e.addSource("Zwei", testAddress(2)).ChannelID // the same login: one slot for both
		e.setLock(11 * time.Second)
		time.Sleep(11 * time.Second) // the lock after the probes

		// watch watches ch until data came; lead is the lock the fetch waits for first (waitData
		// alone waits 10 s).
		watch := func(ch int64, lead time.Duration) time.Time {
			t.Helper()
			f := e.fetch(viewerSession(1, 1, 10), ch)
			time.Sleep(lead)
			f.waitData(t)
			f.stop(t)
			synctest.Wait() // the reception ended and gave its slot back
			return time.Now()
		}
		closed := watch(one, 0)
		if got := e.s.slots.lockLeft(e.s.channelOf(two).login); got != 11*time.Second {
			t.Fatalf("lock left after a closed connection: %v", got)
		}
		// A device that gives up while its reception waits for the lock opens nothing.
		left := e.fetch(viewerSession(1, 1, 10), two)
		time.Sleep(4 * time.Second)
		left.cancel()
		if err := <-left.done; err != nil {
			t.Logf("the fetch that gave up ended with %v", err)
		}
		synctest.Wait()
		if got := e.s.slots.lockLeft(e.s.channelOf(two).login); got != 7*time.Second {
			t.Fatalf("lock left after a fetch that opened nothing: %v, want 7s", got)
		}
		opens := e.opens()
		watch(two, 7*time.Second) // 11 s after the closed connection, longer than coldStartWait
		if at := e.pipe.openTimes()[opens]; at.Sub(closed) != 11*time.Second {
			t.Fatalf("connection %v after the closed one, want 11s", at.Sub(closed))
		}

		// A lock of 20 s: the devices would give up before it passed.
		e.setLock(20 * time.Second)
		closed = time.Now() // watch(two) above closed its connection now
		opens = e.opens()
		if err := e.refused(viewerSession(1, 1, 10), one); !errors.Is(err, model.ErrLiveSlotsBusy) {
			t.Fatalf("fetch inside a long lock: %v, want live_slots_busy", err)
		}
		synctest.Wait()
		if time.Since(closed) != 0 || e.opens() != opens {
			t.Fatalf("refused after %v with %d new connections", time.Since(closed), e.opens()-opens)
		}
		time.Sleep(9 * time.Second) // the device asks again (5.7): 11 s of the lock are left
		watch(one, 11*time.Second)
		if at := e.pipe.openTimes()[opens]; at.Sub(closed) != 20*time.Second {
			t.Fatalf("connection %v after the closed one, want 20s", at.Sub(closed))
		}
	})
}

// TestLockStoredOutsideTheQueue: storing a learned lock time in the database does not hold the
// setups of the login that wait in the queue; they wait only for the lock time itself.
func TestLockStoredOutsideTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sl := newSlots()
		key := loginKey("198.51.100.7:80|u")
		sl.configure(map[loginKey]*loginSpec{key: {capacity: 2, limited: true}})
		storing := make(chan struct{})
		sl.learned = func(loginKey, time.Duration) { <-storing } // a slow database
		refuse := gated(sl, key, func(context.Context) (io.ReadCloser, error) {
			return nil, &source.StatusError{Code: 509}
		}, nil)
		go func() { _, _ = refuse(t.Context()) }()
		synctest.Wait()
		var next atomic.Bool
		go func() {
			done, err := sl.setup(t.Context(), key)
			if err == nil {
				next.Store(true)
				done(false)
			}
		}()
		time.Sleep(lockFirst)
		synctest.Wait()
		if !next.Load() {
			t.Error("the next setup waited for the database")
		}
		close(storing)
		synctest.Wait()
	})
}
