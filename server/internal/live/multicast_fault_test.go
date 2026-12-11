package live

import (
	"context"
	"io"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// groupBehaviour is what a fake group does after the join.
type groupBehaviour int

const (
	groupSilent   groupBehaviour = iota // nothing ever arrives
	groupDelivers                       // MPEG-TS without end
	groupStops                          // MPEG-TS for stopAfter, then nothing
	groupGarbage                        // datagrams that are not MPEG-TS
)

const stopAfter = 2 * time.Second

// fakeGroups is the receiver seam of these tests (Service.testMulticast): the group of a join
// behaves as set, with the 5 s silence of source.Multicast, all in bubble time.
type fakeGroups struct {
	mu    sync.Mutex
	by    map[string]groupBehaviour
	joins int
	first map[string]time.Time // the first join of a group: a group stops once
}

func (g *fakeGroups) receiver(j companion.Join) receiver {
	return &fakeGroup{g: g, group: j.Group.String()}
}

type fakeGroup struct {
	g     *fakeGroups
	group string
}

func (f *fakeGroup) CloseIdle() {}
func (f *fakeGroup) Close()     {}

func (f *fakeGroup) Open(ctx context.Context) (io.ReadCloser, error) {
	f.g.mu.Lock()
	b := f.g.by[f.group]
	f.g.joins++
	if _, ok := f.g.first[f.group]; !ok {
		f.g.first[f.group] = time.Now()
	}
	begin := f.g.first[f.group]
	f.g.mu.Unlock()
	pr, pw := io.Pipe()
	go func() {
		const silence = 5 * time.Second // source.Multicast
		st := livetest.NewStream()
		switch b {
		case groupDelivers, groupStops:
			if _, err := pw.Write(st.Tables()); err != nil {
				return
			}
			for b == groupDelivers || time.Since(begin) < stopAfter {
				if _, err := pw.Write(st.Next()); err != nil {
					return
				}
				select {
				case <-ctx.Done():
					pw.CloseWithError(ctx.Err())
					return
				case <-time.After(st.FrameDur):
				}
			}
			select {
			case <-ctx.Done():
				pw.CloseWithError(ctx.Err())
			case <-time.After(silence):
				pw.CloseWithError(source.ErrMulticastStopped)
			}
		case groupGarbage:
			junk := make([]byte, 7*livetest.PacketSize)
			for i := range junk {
				junk[i] = 0x55
			}
			for range 20 {
				if _, err := pw.Write(junk); err != nil {
					return
				}
			}
			pw.CloseWithError(io.EOF)
		default:
			select {
			case <-ctx.Done():
				pw.CloseWithError(ctx.Err())
			case <-time.After(silence):
				pw.CloseWithError(source.ErrNoMulticastData)
			}
		}
	}()
	return pr, nil
}

// faultEnv is a service whose multicast receivers are fake groups.
func faultEnv(t *testing.T, by map[string]groupBehaviour) (*env, *fakeGroups) {
	e := newEnv(t, true)
	g := &fakeGroups{by: by, first: map[string]time.Time{}}
	e.s.testMulticast = g.receiver
	e.s.o.companion = newFakeCompanion()
	e.start()
	return e, g
}

func (e *env) problemOf(sourceID int64) (string, string) {
	e.t.Helper()
	src, err := e.s.getSource(e.t.Context(), sourceID)
	if err != nil {
		e.t.Fatal(err)
	}
	return src.State, src.Problem
}

// TestMulticastFault is K31-F-33 and the fault images of 8.5. After «Freigeben» the server
// receives one channel of the source without a viewer; 5 s after the join the source names what is
// wrong: a group without data, a group that delivered and stopped, data that is no MPEG-TS, and,
// when one group of a source delivers and another does not, «Einzelne Gruppen liefern nicht». Data
// that arrives ends the fault. Nothing in the code sends a command to a router, firewall or host:
// the only calls are the joins of the companion.
func TestMulticastFault(t *testing.T) {
	t.Run("no data", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, g := faultEnv(t, map[string]groupBehaviour{"239.1.1.1": groupSilent})
			src := e.addSource("TV7", "udp://@239.1.1.1:5000")
			e.grant(src.ID, model.LiveGrantMulticast) // starts the check
			time.Sleep(4 * time.Second)
			synctest.Wait()
			if st, _ := e.problemOf(src.ID); st != model.LiveStateReceiving {
				t.Fatalf("before 5 s: %s", st)
			}
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateDisturbed || p != model.LiveProblemNoMulticastData {
				t.Fatalf("after 5 s: %s %s", st, p)
			}
			g.mu.Lock()
			joins := g.joins
			g.mu.Unlock()
			if joins == 0 {
				t.Fatal("the check did not join")
			}
			time.Sleep(time.Minute) // the check ends with its fault
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateDisturbed || p != model.LiveProblemNoMulticastData {
				t.Fatalf("after the check: %s %s", st, p)
			}
		})
	})
	t.Run("stops", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, _ := faultEnv(t, map[string]groupBehaviour{"239.1.1.1": groupStops})
			src := e.addSource("TV7", "udp://@239.1.1.1:5000")
			e.grant(src.ID, model.LiveGrantMulticast)
			time.Sleep(time.Second)
			synctest.Wait()
			if st, _ := e.problemOf(src.ID); st != model.LiveStateReceiving {
				t.Fatalf("while delivering: %s", st)
			}
			time.Sleep(stopAfter + 5*time.Second)
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateDisturbed || p != model.LiveProblemMulticastStopped {
				t.Fatalf("after it stopped: %s %s", st, p)
			}
		})
	})
	t.Run("not MPEG-TS", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, _ := faultEnv(t, map[string]groupBehaviour{"239.1.1.1": groupGarbage})
			src := e.addSource("TV7", "udp://@239.1.1.1:5000")
			e.grant(src.ID, model.LiveGrantMulticast)
			time.Sleep(time.Second)
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateDisturbed || p != model.LiveProblemNotMPEGTS {
				t.Fatalf("garbage: %s %s", st, p)
			}
		})
	})
	t.Run("some groups", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e, _ := faultEnv(t, map[string]groupBehaviour{"239.192.0.0": groupSilent, "239.192.0.1": groupDelivers})
			e.seedViewer()
			a := e.answer()
			a.set(listAddress, multicastList(0, 2))
			slots := 4 // a list has one slot by default; the viewer would take it from the check
			src := e.createList("TV7", listAddress, model.LiveSourceInput{Slots: &slots})
			e.grant(src.ID, model.LiveGrantMulticast) // checks the first channel, the silent one
			var second int64
			for _, c := range e.s.cat.Load().bySource[src.ID] {
				if c.name == "Gruppe 1" {
					second = c.id
				}
			}
			f := e.fetch(viewerSession(1, 1, 10), second)
			f.waitData(t)
			time.Sleep(6 * time.Second)
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateDisturbed || p != model.LiveProblemSomeGroupsSilent {
				t.Fatalf("one of two groups silent: %s %s", st, p)
			}
			f.stop(t)
		})
	})
	t.Run("data ends the fault", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			by := map[string]groupBehaviour{"239.1.1.1": groupSilent}
			e, g := faultEnv(t, by)
			src := e.addSource("TV7", "udp://@239.1.1.1:5000")
			e.grant(src.ID, model.LiveGrantMulticast)
			time.Sleep(6 * time.Second)
			synctest.Wait()
			if _, p := e.problemOf(src.ID); p != model.LiveProblemNoMulticastData {
				t.Fatalf("silent: %s", p)
			}
			g.mu.Lock()
			by["239.1.1.1"] = groupDelivers // the administrator fixed the router
			g.mu.Unlock()
			time.Sleep(6 * time.Second) // the attempt under way ends silent, the next one joins again
			synctest.Wait()
			if st, p := e.problemOf(src.ID); st != model.LiveStateReceiving || p != "" {
				t.Fatalf("after the fix: %s %s", st, p)
			}
		})
	})
}

// TestMulticastState is getLiveMulticast: the companion with its interfaces, or not running when
// it is missing or does not answer.
func TestMulticastState(t *testing.T) {
	e := newEnv(t, false)
	if m, err := e.s.Multicast(t.Context()); err != nil || m.Running || len(m.Interfaces) != 0 {
		t.Fatalf("without companion: %+v %v", m, err)
	}
	fc := newFakeCompanion()
	fc.ifaces = append(fc.ifaces, companion.Interface{Name: "vlan20"})
	e.s.o.companion = fc
	m, err := e.s.Multicast(t.Context())
	if err != nil || !m.Running || len(m.Interfaces) != 2 || m.Interfaces[0] != (model.LiveMulticastInterface{Name: "eth0", IsDefault: true}) ||
		m.Interfaces[1].Name != "vlan20" || m.Interfaces[1].IsDefault {
		t.Fatalf("running: %+v %v", m, err)
	}
	fc.err = companion.ErrMissing
	if m, err := e.s.Multicast(t.Context()); err != nil || m.Running {
		t.Fatalf("not answering: %+v %v", m, err)
	}
}
