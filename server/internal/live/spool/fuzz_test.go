package spool

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// FuzzSegmenter feeds arbitrary packets through a hub into the segmenter, its own analysis and its
// playlists (security 6.4, SM-25, AK-L-254; review of stage 1a, finding 3): nothing panics, every
// segment lies in the ring in order. The session guards the segmenter with recover all the same.
func FuzzSegmenter(f *testing.F) {
	for _, c := range []mpegtstest.Config{
		{KeyBytes: 400, FrameBytes: 100, AudioBytes: 50, GOP: 200 * time.Millisecond},
		{Video: mpegtstest.HEVC, OpenGOP: true, KeyBytes: 300, FrameBytes: 80, AudioBytes: 50, GOP: 120 * time.Millisecond},
		{Video: mpegtstest.None, AudioBytes: 50},
	} {
		f.Add(mpegtstest.New(c).Seconds(2*time.Second), uint8(3))
	}
	f.Fuzz(func(t *testing.T, data []byte, ops uint8) {
		n := (len(data) + mpegts.PacketSize - 1) / mpegts.PacketSize * mpegts.PacketSize
		ts := make([]byte, n)
		copy(ts, data)
		for i := 0; i < n; i += mpegts.PacketSize {
			ts[i] = mpegts.SyncByte
		}
		h, err := hub.New(hub.Config{Bytes: hub.MinBytes, Length: hub.MaxLength})
		if err != nil {
			t.Fatal(err)
		}
		defer h.Close(nil)
		r, err := h.NewReader(hub.ReaderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		s := New(h, Options{Target: time.Duration(ops%8) * time.Second, StartDisc: ops&0x40 != 0})
		buf := make([]byte, hub.BlockSize+hub.MinRead)
		now := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
		step := int(ops%7+1) * mpegts.PacketSize
		for i := 0; i < n; i += step {
			if err := h.Write(ts[i:min(i+step, n)], now); err != nil {
				var inv *hub.InvalidDataError
				if errors.As(err, &inv) {
					t.Fatalf("panic in the hub's analysis:\n%s", inv.Stack)
				}
				t.Fatal(err)
			}
			now = now.Add(10 * time.Millisecond)
			if ops&0x10 != 0 && i%(3*step) == 0 {
				h.Discontinuity()
			}
			for {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				c, err := r.Read(ctx, buf)
				if err != nil {
					break
				}
				s.chunk(c)
			}
		}
		var last int64
		for _, seg := range s.Segments() {
			if seg.End <= seg.Start || seg.Start < last {
				t.Fatalf("segment %+v after %d", seg, last)
			}
			last = seg.End
		}
		_, _, _ = s.Next()
	})
}
