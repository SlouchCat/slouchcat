package live

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/companion"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// fakeCompanion stands in for the multicast companion (build plan B.9): a join opens a UDP socket
// on 127.0.0.1 and hands it over like the companion's SCM_RIGHTS; the test sends datagrams to it.
// No real group is joined.
type fakeCompanion struct {
	mu     sync.Mutex
	joins  []companion.Join
	addrs  chan *net.UDPAddr
	ifaces []companion.Interface
	err    error
}

func newFakeCompanion() *fakeCompanion {
	return &fakeCompanion{addrs: make(chan *net.UDPAddr, 8), ifaces: []companion.Interface{{Name: "eth0", Default: true}}}
}

func (f *fakeCompanion) Join(_ context.Context, j companion.Join) (*os.File, error) {
	f.mu.Lock()
	f.joins = append(f.joins, j)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	file, err := c.File()
	if err != nil {
		return nil, err
	}
	f.addrs <- c.LocalAddr().(*net.UDPAddr)
	return file, nil
}

func (f *fakeCompanion) Interfaces(context.Context) ([]companion.Interface, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.ifaces, nil
}

func (f *fakeCompanion) joined() []companion.Join {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]companion.Join(nil), f.joins...)
}

// sendTS sends a synthetic channel as raw UDP datagrams of seven TS packets to addr until ctx ends.
func sendTS(ctx context.Context, t *testing.T, addr *net.UDPAddr) {
	c, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = c.Close() }()
	st := livetest.NewStream()
	buf := st.Tables()
	tick := time.NewTicker(st.FrameDur)
	defer tick.Stop()
	for {
		buf = append(buf, st.Next()...)
		for len(buf) >= 7*livetest.PacketSize {
			_, _ = c.Write(buf[:7*livetest.PacketSize])
			buf = buf[7*livetest.PacketSize:]
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// TestMulticastSource is K31-F-30 and F-11: a udp:// address is a multicast source with its one
// channel, eight slots and «Nur im Heimnetz» on; the companion joins the group (with the source of a
// source-specific group), and the device gets the same HTTP fetch of MPEG-TS as for every other
// source. In sandbox mode without slots it plays as well (5.11 point 4: no provider limit).
func TestMulticastSource(t *testing.T) {
	t.Run("normal", func(t *testing.T) { testMulticastSource(t, false) })
	t.Run("sandbox", func(t *testing.T) { testMulticastSource(t, true) })
}

func testMulticastSource(t *testing.T, sandbox bool) {
	fc := newFakeCompanion()
	e := newEnv(t, true, WithMulticast(fc), WithSandbox(sandbox))
	e.start()
	src := e.addSource("TV7", "udp://198.51.100.9@239.1.1.1:5000")
	if src.Kind != model.LiveSourceMulticast || src.ChannelID == 0 || src.Slots != defaultSlotsMulticast || !src.OnlyAtHome ||
		src.Origin != "udp://239.1.1.1:5000" {
		t.Fatalf("created %+v", src)
	}
	e.grant(src.ID, model.LiveGrantMulticast)
	f := e.fetch(viewerSession(1, 1, 10), src.ChannelID)
	var addr *net.UDPAddr
	select {
	case addr = <-fc.addrs:
	case err := <-f.done:
		t.Fatalf("fetch ended before the join: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no join")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go sendTS(ctx, t, addr)
	f.waitData(t)
	if got := f.d.Header().Get("Content-Type"); got != "video/mp2t" {
		t.Fatalf("Content-Type %q", got)
	}
	f.stop(t)
	want := companion.Join{Group: netip.MustParseAddr("239.1.1.1"), Source: netip.MustParseAddr("198.51.100.9"), Port: 5000, Interface: "eth0"}
	if j := fc.joined(); len(j) == 0 || j[0] != want {
		t.Fatalf("joins %+v, want %+v", j, want)
	}
}

// TestMulticastAddresses: only a group the companion would join is stored (section 8.2): unicast,
// the control ranges of the home network and ports below 1024 are field errors, not sources.
func TestMulticastAddresses(t *testing.T) {
	e := newEnv(t, false, WithMulticast(newFakeCompanion()))
	e.start()
	name := "M"
	for _, address := range []string{"udp://198.51.100.1:5000", "udp://@224.0.0.251:5353", "udp://@239.255.255.250:1900",
		"udp://@239.1.1.1:80", "rtp://@239.1.1.1", "udp://@239.1.1.1:5000/path", "udp://224.0.0.1@239.1.1.1:5000"} {
		_, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address})
		var verr *model.ValidationError
		if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0].Field != "address" || verr.Fields[0].Code != model.LiveAddressInvalid {
			t.Errorf("create %q: %v", address, err)
		}
	}
	if list, _ := e.s.ListSources(t.Context()); len(list) != 0 {
		t.Fatalf("a refused address was stored: %+v", list)
	}
	off := false
	address := "rtp://@239.1.1.2:5004"
	src, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address, OnlyAtHome: &off})
	if err != nil || src.OnlyAtHome || src.Kind != model.LiveSourceMulticast {
		t.Fatalf("rtp: %v %+v", err, src)
	}
	moved := "udp://@239.1.1.3:5006"
	if upd, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Address: &moved}); err != nil || upd.Origin != "udp://239.1.1.3:5006" {
		t.Fatalf("update: %v %+v", err, upd)
	}
	bad := "http://198.51.100.7/a.ts"
	if _, err := e.s.UpdateSource(t.Context(), src.ID, model.LiveSourceInput{Address: &bad}); err == nil {
		t.Fatal("a multicast source took an http address")
	}
}

// TestMulticastCompanionMissing is the first fault of section 8.5: without a companion the viewer
// gets «kein Signal» and the source names the cause «Begleiter fehlt», nothing else.
func TestMulticastCompanionMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEnv(t, true)
		e.start()
		src := e.addSource("TV7", "udp://@239.1.1.1:5000")
		e.grant(src.ID, model.LiveGrantMulticast)
		if err := e.refused(viewerSession(1, 1, 10), src.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
			t.Fatalf("fetch: %v", err)
		}
		time.Sleep(time.Minute) // the recovery attempts run out
		synctest.Wait()
		got, err := e.s.getSource(t.Context(), src.ID)
		if err != nil || got.State != model.LiveStateDisturbed || got.Problem != model.LiveProblemCompanionMissing {
			t.Fatalf("source %v %+v", err, got)
		}
	})
}

// grant grants the open proposal of the kind for the source, as an administrator without an
// account row.
func (e *env) grant(sourceID int64, kind string) {
	e.t.Helper()
	if err := e.s.DecideGrants(e.t.Context(), model.Session{}, sourceID, model.LiveGrantDecision{Kind: kind, Decision: "grant"}); err != nil {
		e.t.Fatalf("grant %s of source %d: %v", kind, sourceID, err)
	}
}
