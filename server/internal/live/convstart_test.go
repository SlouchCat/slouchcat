package live

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// slowStartProc is an echo process that reads nothing for startDelay, as ffmpeg does while it
// starts.
type slowStartProc struct {
	*echoProc
	started bool
}

const startDelay = 1500 * time.Millisecond // below feedMargin

func (p *slowStartProc) Write(b []byte) (int, error) {
	if !p.started {
		p.started = true // Write runs on the one feeding goroutine
		time.Sleep(startDelay)
	}
	return p.echoProc.Write(b)
}

// TestConversionStartsBeforeTheRingTrims (5.5): a conversion of a channel that has been warm for
// longer than the ring holds starts at an access point the ring keeps while ffmpeg starts. From
// the oldest one, the next to go, its input fell out of the ring before the process read it, and
// the process ended before its first segment (in ffmpeg: before the first sound frame, «Neither
// number of channels nor channel layout specified»).
func TestConversionStartsBeforeTheRingTrims(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		start := func(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
			p, _ := run.start(ctx, in)
			return &slowStartProc{echoProc: p.(*echoProc)}, nil //nolint:forcetypeassert // the fake runner starts echo processes
		}
		e := newEnv(t, false, WithCompat(start))
		// About 1100 packets per second: a ring block of 512 packets is half a second of stream.
		e.picture = func(s *livetest.Stream) { s.FrameSize = 8000 }
		e.sound = livetest.TypeMP2 // the browser needs AAC: the conversion runs
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","mp2"]`, ch)
		orig := e.fetch(viewerSession(3, 3, 30), ch)
		orig.waitData(t)
		time.Sleep(12 * time.Second) // the ring is full and trims
		settle()
		conv := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		conv.waitData(t)
		time.Sleep(3 * time.Second)
		settle()
		if n := run.starts(); n != 1 {
			t.Fatalf("%d processes: the input of the first ended while it started", n)
		}
		select {
		case err := <-conv.done:
			t.Fatalf("the fetch of the conversion ended: %v", err)
		default:
		}
		conv.stop(t)
		orig.stop(t)
	})
}
