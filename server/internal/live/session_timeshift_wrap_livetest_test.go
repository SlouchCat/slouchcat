//go:build livetest

package live

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The input of a transcode from the session buffer takes the wrap of the source clock as
// transcode.HubInput does (04 7.5 point 1): only the program's PCR near 2³³ falling to near 0. A
// PCR of another PID (a stray clock) and a jump back of the program clock from the middle of its
// range restart no ffmpeg.
func TestBufferInputTakesOnlyTheProgramClockNearTheEndForAWrap(t *testing.T) {
	const mid = 3 << 31 // 19.9 hours: more than half the range, far from its end
	h, err := hub.New(hub.Config{Bytes: 16 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(nil)
	g := mpegtstest.New(mpegtstest.Config{StartPTS: mid})
	now := time.Now().Add(-time.Minute)
	write := func(d time.Duration) {
		for range int(d / (40 * time.Millisecond)) {
			if err := h.Write(g.Frame(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(40 * time.Millisecond)
		}
	}
	root, err := paths.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pc := &offClock{}
	pool := timeshift.NewPool(timeshift.Options{Space: &tssSpace{root: root, clock: pc, state: model.LiveStorageReady},
		Logger: slog.New(slog.DiscardHandler), Now: pc.now, PieceDuration: 2 * time.Second, Tick: 20 * time.Millisecond,
		OrphanTick: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = pool.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
		pool.Close()
	}()
	write(3 * time.Second)
	b, err := pool.Open(timeshift.Owner{Session: "01JDZ8Q4A0AAAAAAAAAAAAAAAA", Tune: 1}, h, now)
	if err != nil {
		t.Fatal(err)
	}
	write(3 * time.Second)
	stray := bytes.Repeat([]byte{0xFF}, mpegts.PacketSize) // a PCR of 0 on the audio PID
	copy(stray, []byte{mpegts.SyncByte, 0x01, 0x01, 0x20, 183, 0x10, 0, 0, 0, 0, 0x7E, 0})
	if err := h.Write(stray, now); err != nil {
		t.Fatal(err)
	}
	write(3 * time.Second)
	g.Jump(-(mid - 10*mpegts.ClockRate)) // to about 16 s: a fall of 19.9 hours
	write(5 * time.Second)
	segs := tspWaitSegments(t, b, 4, 10*time.Second) // from before the stray PCR to after the jump
	c, err := b.Open(segs[0].Entry)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	in := newBufferInput(&tune{}, &output{seg: spool.New(h, spool.Options{})}, b, c, segs[0].Entry, nil)
	rctx, rcancel := context.WithTimeout(context.Background(), time.Second)
	defer rcancel()
	read := 0
	for {
		data, err := in.Next(rctx, false)
		var ho *transcode.HandoverError
		if errors.As(err, &ho) {
			t.Fatalf("handover with %v after %d bytes, want none", ho.Reason, read)
		}
		if err != nil {
			break
		}
		read += len(data)
	}
	if read < 10*mpegts.PacketSize {
		t.Fatalf("read %d bytes from the buffer", read)
	}
}
