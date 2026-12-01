//go:build livetest

package dvr_test

import (
	"context"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// dvwSimChannel receives channel "a" of a source simulator over HTTP-TS into a new hub until the
// test ends (test plan 2.1: the only live source of the tests).
func dvwSimChannel(t *testing.T, speed float64, synth livetest.SynthOptions) *hub.Hub {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{Speed: speed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	loop, err := livetest.ParseLoop("a", livetest.Synthetic(synth))
	if err != nil {
		t.Fatal(err)
	}
	if err := sim.AddChannel(livetest.Channel{Name: "a", Loop: loop}); err != nil {
		t.Fatal(err)
	}
	remove, err := netguard.AllowTestTarget(netip.MustParseAddrPort(sim.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(remove)
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(sim.URL("/ts/a"))
	if err != nil {
		t.Fatal(err)
	}
	c := ingest.NewClient(ingest.Config{})
	r, err := ingest.New(c, ingest.Target{URL: u}, ingest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = r.Run(ctx, h)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		h.Close(nil)
		c.Close()
	})
	return h
}

// dvwWaitStream waits until the hub has received d of stream.
func dvwWaitStream(t *testing.T, h *hub.Hub, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	start := h.Stats().Bytes
	for {
		st := h.Stats()
		if st.Bitrate > 0 && (st.Bytes-start)*8 >= st.Bitrate*int64(d/time.Second) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the simulator delivered %d bytes, want %v of stream", st.Bytes-start, d)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
