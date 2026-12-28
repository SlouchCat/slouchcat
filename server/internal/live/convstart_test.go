package live

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/logging"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// slowStartProc is an echo process that reads nothing for startDelay, as ffmpeg does while it
// starts, and then works off its backlog at writeTime a write. Without writeTime it would hand on
// the whole backlog, more than ringSpan of stream, at one instant of the bubble: whether the fetch
// of the MPEG-TS reads its first packets before the second ring trims them would then be up to the
// scheduler, and under load the fetch ended as a slow viewer (errOverrun, 5.4). The bubble's clock
// moves on only when every goroutine waits, so the fetch has read each write before the next one.
type slowStartProc struct {
	*echoProc
	started bool
}

const (
	startDelay = 1500 * time.Millisecond // below feedMargin
	// writeTime is far faster than real time: a write of the backlog carries up to copyChunk, about
	// a third of a second of stream.
	writeTime = time.Millisecond
)

func (p *slowStartProc) Write(b []byte) (int, error) {
	if !p.started {
		p.started = true // Write runs on the one feeding goroutine
		time.Sleep(startDelay)
	} else {
		time.Sleep(writeTime)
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

// exitErrProc is an echo process that ends with an error when its input closes, as ffmpeg does
// when its input stops before the first sound frame.
type exitErrProc struct{ *echoProc }

func (p exitErrProc) Close() error {
	_ = p.echoProc.Close()
	return errors.New("exit status 234")
}

// TestConversionNewGenerationIsNoCrash (5.5): a new generation of the channel restarts the
// conversion's process and counts no crash, however the process ended; more of them than
// compat.MaxRestarts within a minute leave the conversion running. Each restart logs its reason,
// and the fetch the server ended logs why at debug level.
func TestConversionNewGenerationIsNoCrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		start := func(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
			p, _ := run.start(ctx, in)
			return exitErrProc{p.(*echoProc)}, nil //nolint:forcetypeassert // the fake runner starts echo processes
		}
		e := newEnv(t, false, WithCompat(start))
		var out syncBuffer
		e.s.log = slog.New(logging.NewRedactingHandler(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
		e.sound = livetest.TypeMP2
		e.start()
		e.feed()
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","mp2"]`, ch)
		orig := e.fetch(viewerSession(3, 3, 30), ch)
		orig.waitData(t)
		conv := e.fetch(viewerSession(1, 1, 10), ch, "?", "codecs=h264,aac")
		conv.waitData(t)
		e.s.mu.Lock()
		rc := e.s.recs[ch]
		e.s.mu.Unlock()
		for range compat.MaxRestarts + 1 {
			rc.newGenerationFor("reconnect")
			time.Sleep(2 * time.Second) // the next access point, the next process
			settle()
		}
		e.s.mu.Lock()
		running, pr := len(e.s.convs), e.s.srcs[e.s.channelOf(ch).sourceID].problem
		e.s.mu.Unlock()
		if n := run.starts(); running != 1 || pr != problemNone || n != compat.MaxRestarts+2 {
			t.Fatalf("after %d new generations: %d conversions, problem %q, %d processes", compat.MaxRestarts+1, running, pr, n)
		}
		logged := out.String()
		restarts := receptionLines(t, logged, "live conversion restarted")
		if len(restarts) != compat.MaxRestarts+1 || strings.Contains(logged, "live conversion crashed") {
			t.Fatalf("%d restart lines, want %d, no crash:\n%s", len(restarts), compat.MaxRestarts+1, logged)
		}
		for _, l := range restarts {
			if l["channel_id"] != float64(ch) || l["form"] != "compatible" || l["reason"] != "reconnect" {
				t.Fatalf("restart line %v", l)
			}
		}
		forms := map[string]bool{}
		for _, l := range receptionLines(t, logged, "live fetch ended by the server") {
			if l["channel_id"] != float64(ch) || l["reason"] != "new_generation" {
				t.Fatalf("line of an ended fetch %v", l)
			}
			forms[l["form"].(string)] = true //nolint:forcetypeassert // the line names its form
		}
		if !forms["original"] || !forms["compatible"] {
			t.Fatalf("ended fetches of the forms %v, want both:\n%s", forms, logged)
		}
		orig.stop(t)
	})
}

// feedBurst feeds every connection as a provider that sends its buffer at once: burst of stream
// twenty times faster than real time, then in real time.
func feedBurst(t *testing.T, e *env, burst time.Duration) {
	ctx := t.Context()
	go func() {
		for {
			select {
			case w := <-e.pipe.conns:
				go func() {
					s := livetest.NewStream()
					s.FrameSize = 8000
					s.PMT.Streams[1].Type = livetest.TypeMP2
					for {
						if _, err := w.Write(s.Next()); err != nil {
							return
						}
						d := s.FrameDur
						if s.Time() < burst {
							d /= 20
						}
						select {
						case <-time.After(d):
						case <-ctx.Done():
							return
						}
					}
				}()
			case <-ctx.Done():
				return
			}
		}
	}()
}

// TestConversionSurvivesTheStartBurst (5.5): a browser zaps to a cold channel whose provider sends
// 12 s of stream at once: the ring is young when the conversion starts at its oldest access point,
// and the burst fills more than the ring's span while ffmpeg starts. The ring keeps what the
// conversion's input has not read yet (within its byte bound), so the input does not fall out of
// it before the process read its first sound frame, and one process serves the browser.
func TestConversionSurvivesTheStartBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		run := &fakeRunner{}
		start := func(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error) {
			p, _ := run.start(ctx, in)
			return &slowStartProc{echoProc: p.(*echoProc)}, nil //nolint:forcetypeassert // the fake runner starts echo processes
		}
		e := newEnv(t, false, WithCompat(start))
		e.start()
		feedBurst(t, e, 12*time.Second)
		ch := e.insertChannels(model.LiveSourceList, 3, 1, 1)[0]
		e.setFormats(`["h264","mp2"]`, ch)
		viewer := viewerSession(1, 1, 10)
		for i := range 4 {
			w, err := e.hlsCall(viewer, ch, "tab-1", "index.m3u8")
			if err != nil || w.Code != http.StatusOK || !segLine.MatchString(w.Body.String()) {
				t.Fatalf("playlist %d: %d %v %q", i, w.Code, err, w.Body.String())
			}
			time.Sleep(time.Second)
		}
		if n := run.starts(); n != 1 {
			t.Fatalf("%d processes: the input of the first fell out of the ring during the burst", n)
		}
	})
}
