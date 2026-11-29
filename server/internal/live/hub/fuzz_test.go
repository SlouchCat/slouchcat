package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// FuzzHub writes arbitrary packets into a hub with a reader attached (security 6.4, AK-L-254):
// no panic reaches the writer's recover (an InvalidDataError fails the target), the reader only
// ever gets whole packets. Seeds from the own generator, kept small.
func FuzzHub(f *testing.F) {
	for _, c := range []mpegtstest.Config{
		{KeyBytes: 400, FrameBytes: 100, AudioBytes: 50, GOP: 200 * time.Millisecond},
		{Video: mpegtstest.HEVC, OpenGOP: true, KeyBytes: 300, FrameBytes: 80, AudioBytes: 50, GOP: 120 * time.Millisecond},
		{Video: mpegtstest.None, AudioBytes: 50},
		{StartPTS: 1<<33 - 4000, KeyBytes: 300, FrameBytes: 80, AudioBytes: 50, GOP: 80 * time.Millisecond},
	} {
		f.Add(mpegtstest.New(c).Seconds(240*time.Millisecond), uint8(3))
	}
	f.Fuzz(func(t *testing.T, data []byte, ops uint8) {
		n := (len(data) + mpegts.PacketSize - 1) / mpegts.PacketSize * mpegts.PacketSize
		ts := make([]byte, n)
		copy(ts, data)
		for i := 0; i < n; i += mpegts.PacketSize {
			ts[i] = mpegts.SyncByte
		}
		h, err := New(Config{Bytes: MinBytes})
		if err != nil {
			t.Fatal(err)
		}
		defer h.Close(nil)
		r, err := h.NewReader(ReaderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		buf := make([]byte, MinRead+4*mpegts.PacketSize)
		now := t0
		step := int(ops%7+1) * mpegts.PacketSize
		for i := 0; i < n; i += step {
			end := min(i+step, n)
			if err := h.Write(ts[i:end], now); err != nil {
				var inv *InvalidDataError
				if errors.As(err, &inv) {
					t.Fatalf("panic in the analysis:\n%s", inv.Stack)
				}
				t.Fatal(err)
			}
			now = now.Add(10 * time.Millisecond)
			switch {
			case ops&0x10 != 0 && i%(3*step) == 0:
				h.Discontinuity()
			case ops&0x20 != 0 && i%(5*step) == 0:
				h.Boundary()
			}
			for {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				c, err := r.Read(ctx, buf)
				if err != nil {
					break
				}
				if err := mpegts.CheckPackets(c.Data); err != nil {
					t.Fatal(err)
				}
			}
		}
		_ = h.Stats()
	})
}
