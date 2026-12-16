package live

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// TestPlayerNewestWins is K31-F-22: per player only the newest request runs; the older one ends
// cleanly, so a player never has more than one fetch open (while switching briefly the ending and
// the new one). Without the header the session is one player; another player of the session runs
// beside it.
func TestPlayerNewestWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 2, 1)
		viewer := viewerSession(1, 1, 10)
		a := e.fetch(viewer, ch[0])
		a.waitData(t)
		b := e.fetch(viewer, ch[1])
		b.waitData(t)
		if err := <-a.done; err != nil {
			t.Fatalf("the older request ended with %v", err)
		}
		other := e.fetch(viewer, ch[0], playerHeader, "tv-2")
		other.waitData(t)
		bad := e.fetch(viewer, ch[0], playerHeader, "nicht gültig") // counts as absent: the session
		bad.waitData(t)
		if err := <-b.done; err != nil {
			t.Fatalf("the request without a valid header did not replace the session's: %v", err)
		}
		synctest.Wait()
		if p, _ := e.s.ActiveStreams(10, 1); p != 2 {
			t.Fatalf("%d fetches run, want 2 (one per player)", p)
		}
	})
}

// TestSwitchTenInTwoSeconds is K31-F-13: 10 switches of one player within 2 s: at the end the last
// channel runs, the server has one viewer and no reception of a skipped channel holds a slot, on a
// login with one slot (every switch cold, 7.3) and with three (the slots are never exceeded).
func TestSwitchTenInTwoSeconds(t *testing.T) {
	for _, slots := range []int{1, 3} {
		t.Run(fmt.Sprint(slots), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := newEnv(t, false)
				e.start()
				e.feed()
				ch := e.insertChannels(model.LiveSourceList, slots, 10, 1)
				viewer := viewerSession(1, 1, 10)
				var fs []*fetch
				for _, id := range ch {
					fs = append(fs, e.fetch(viewer, id, playerHeader, "tv"))
					time.Sleep(200 * time.Millisecond)
					if _, used := e.s.slots.usage(e.s.cat.Load().byID[id].login); used > slots {
						t.Fatalf("%d slots in use, the login has %d", used, slots)
					}
				}
				last := fs[len(fs)-1]
				last.waitData(t)
				for i, f := range fs[:len(fs)-1] {
					select {
					case err := <-f.done: // ended streaming (nil) or replaced before its admission
						if err != nil && !isNotFound(err) {
							t.Fatalf("request %d ended with %v", i, err)
						}
					case <-time.After(time.Second):
						t.Fatalf("request %d runs on", i)
					}
				}
				synctest.Wait()
				if p, _ := e.s.ActiveStreams(10, 1); p != 1 {
					t.Fatalf("%d viewers, want 1", p)
				}
				if slots == 1 && (e.s.slots.inUse() != 1 || e.warmSet(ch...) != fmt.Sprint(ch[9:])) {
					t.Fatalf("slots %d, warm %s", e.s.slots.inUse(), e.warmSet(ch...))
				}
				last.stop(t)
				time.Sleep(lingerDefault + time.Second)
				synctest.Wait()
				if e.s.slots.inUse() != 0 || e.warmSet(ch...) != "[]" {
					t.Fatalf("after the end: slots %d, warm %s", e.s.slots.inUse(), e.warmSet(ch...))
				}
			})
		})
	}
}

// TestTooManyRequests is K31-S-07: player A asks 50 times a second; from the 21st request within
// 10 s it gets 429 live_too_many_requests; device B gets its channel all the same; after the
// window A may ask again.
func TestTooManyRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 2, 2, 1)
		other := e.insertChannels(model.LiveSourceList, 1, 1, 40)
		a := viewerSession(1, 1, 10)
		refused := 0
		for i := range 50 {
			f := e.fetch(a, ch[i%2], playerHeader, "a")
			time.Sleep(20 * time.Millisecond)
			select {
			case err := <-f.done:
				if errors.Is(err, model.ErrLiveTooManyRequests) {
					refused++
				}
			default:
			}
		}
		if refused != 30 {
			t.Fatalf("%d requests refused, want 30", refused)
		}
		b := e.fetch(viewerSession(2, 2, 20), other[0])
		b.waitData(t)
		time.Sleep(playerWindow)
		f := e.fetch(a, ch[0], playerHeader, "a")
		f.waitData(t)
	})
}

// TestTooManyRequestsRotatingPlayer (security review K31, finding 4): a session that names a new
// player for every request is bounded over all its players; maxFetchesPerSession players at their
// own limit each still pass, and another session (a second device of the household) is not
// counted with it.
func TestTooManyRequestsRotatingPlayer(t *testing.T) {
	var p players
	now := time.Unix(1_000_000, 0)
	for i := range sessionBurst {
		if err := p.allow(playerKey{sessionID: 1, player: "p" + strconv.Itoa(i%maxFetchesPerSession)}, now); err != nil {
			t.Fatalf("request %d of %d players at their limit: %v", i+1, maxFetchesPerSession, err)
		}
	}
	var q players
	for i := range sessionBurst {
		if err := q.allow(playerKey{sessionID: 1, player: "r" + strconv.Itoa(i)}, now); err != nil {
			t.Fatalf("rotating request %d: %v", i+1, err)
		}
	}
	if err := q.allow(playerKey{sessionID: 1, player: "fresh"}, now); !errors.Is(err, model.ErrLiveTooManyRequests) {
		t.Fatalf("request %d of a rotating session: %v", sessionBurst+1, err)
	}
	if err := q.allow(playerKey{sessionID: 2, player: "r0"}, now); err != nil {
		t.Fatalf("another session: %v", err)
	}
	if err := q.allow(playerKey{sessionID: 1, player: "fresh"}, now.Add(playerWindow)); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

// TestPlayerSlotsBusy: a refusal for want of a slot names the channels of the login that run, for
// the viewer to watch instead (409 live_slots_busy with channels, 5.6).
func TestPlayerSlotsBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 1, 2, 1)
		f := e.fetch(viewerSession(1, 1, 10), ch[0])
		f.waitData(t)
		var busy *model.LiveSlotsBusyError
		err := e.refused(viewerSession(2, 2, 20), ch[1])
		if !errors.As(err, &busy) || len(busy.Channels) != 1 || busy.Channels[0].ID != ch[0] || busy.Channels[0].Name != "Sender 1" {
			t.Fatalf("busy: %v %+v", err, busy)
		}
	})
}

// TestPlayerNeighbours: prev and next of the request keep the neighbours of a multicast channel
// warm while it is watched (7.2 point 4), then they linger.
func TestPlayerNeighbours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, false)
		e.start()
		e.feed()
		mc := e.insertChannels(model.LiveSourceMulticast, 0, 3, 4)
		f := e.fetch(viewerSession(1, 1, 10), mc[1], "?", fmt.Sprintf("prev=%d&next=%d", mc[0], mc[2]))
		f.waitData(t)
		settle()
		if e.warmSet(mc...) != fmt.Sprint(mc) {
			t.Fatalf("warm %s", e.warmSet(mc...))
		}
		f.stop(t)
		time.Sleep(lingerDefault + time.Second)
		settle()
		if e.warmSet(mc...) != "[]" {
			t.Fatalf("after the linger: warm %s", e.warmSet(mc...))
		}
	})
}
