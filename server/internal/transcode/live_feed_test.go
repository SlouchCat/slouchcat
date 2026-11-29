package transcode

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// The feeder at the ring (HubInput) without ffmpeg: handover at a source keyframe after a wrap
// of the 33-bit clock (AK-L-091 server part, AK-L-320), at the renewal (24-hour rule) and at a
// new section (AK-L-079 run part); the dropped tracks never reach ffmpeg (AK-L-072 input part).

type feedRig struct {
	t   *testing.T
	h   *hub.Hub
	g   *mpegtstest.Generator
	now time.Time
}

func newFeedRig(t *testing.T, cfg mpegtstest.Config) *feedRig {
	t.Helper()
	h, err := hub.New(hub.Config{Bytes: 32 << 20, Length: hub.MaxLength})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	return &feedRig{t: t, h: h, g: mpegtstest.New(cfg), now: time.Unix(1_800_000_000, 0)}
}

func (r *feedRig) seconds(d time.Duration) {
	r.t.Helper()
	for range int(d * time.Duration(r.g.Config().FPS) / time.Second) {
		if err := r.h.Write(r.g.Frame(), r.now); err != nil {
			r.t.Fatal(err)
		}
		r.now = r.now.Add(time.Second / time.Duration(r.g.Config().FPS))
	}
}

func (r *feedRig) input(drop ...uint16) *HubInput {
	r.t.Helper()
	rd, err := r.h.NewReader(hub.ReaderOptions{})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(rd.Close)
	return NewHubInput(rd, drop...)
}

// untilHandover reads until the input hands over (cut from the given call on) and returns the
// packets read before the handover and its reason.
func untilHandover(t *testing.T, in *HubInput, cutAfter int) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var all []byte
	for i := 0; ; i++ {
		data, err := in.Next(ctx, i >= cutAfter)
		var h *HandoverError
		switch {
		case errors.As(err, &h):
			return all, h.Reason
		case err != nil:
			return all, err
		}
		all = append(all, data...)
	}
}

// pids counts the packets per PID.
func pids(b []byte) map[uint16]int {
	n := map[uint16]int{}
	for i := 0; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
		n[mpegts.PID(b[i:])]++
	}
	return n
}

// startsWithTablesThenKeyframe checks the first packets of a resumed run: PAT, PMT, then the
// keyframe of the video PID with its random access indicator.
func startsWithTablesThenKeyframe(t *testing.T, b []byte, pmtPID, videoPID uint16) {
	t.Helper()
	if len(b) < 3*mpegts.PacketSize || mpegts.PID(b) != mpegts.PATPID || mpegts.PID(b[mpegts.PacketSize:]) != pmtPID {
		t.Fatalf("resumed run does not start with PAT and PMT: %v", pids(b[:min(len(b), 3*mpegts.PacketSize)]))
	}
	for i := 2 * mpegts.PacketSize; i+mpegts.PacketSize <= len(b); i += mpegts.PacketSize {
		h, err := mpegts.ParseHeader(b[i:])
		if err != nil || h.PID != videoPID {
			continue
		}
		if !h.PUSI || !h.RandomAccess {
			t.Fatalf("first video packet of the resumed run is no keyframe: %+v", h)
		}
		return
	}
	t.Fatal("no video in the resumed run")
}

func TestHubInputHandsOverAtTheFirstKeyframeAfterTheWrap(t *testing.T) {
	r := newFeedRig(t, mpegtstest.Config{StartPTS: 1<<33 - 5*mpegts.ClockRate})
	in := r.input()
	r.seconds(10 * time.Second) // crosses the wrap after 5 s
	before, reason := untilHandover(t, in, 1<<30)
	if !errors.Is(reason, ErrSourceWrap) {
		t.Fatalf("handover reason %v, want ErrSourceWrap", reason)
	}
	// The run fed the packets up to the wrap and the GOP after it, never the next keyframe.
	var last int64
	for i := 0; i+mpegts.PacketSize <= len(before); i += mpegts.PacketSize {
		if h, err := mpegts.ParseHeader(before[i:]); err == nil && h.HasPCR {
			last = h.PCR
		}
	}
	if last > 3*mpegts.ClockRate {
		t.Fatalf("run fed up to PCR %d after the wrap, want at most to the next keyframe", last)
	}
	cfg := r.g.Config()
	ctx := context.Background()
	next, err := in.Next(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	startsWithTablesThenKeyframe(t, next, cfg.PMTPID, cfg.VideoPID)
	// The next run reads on and hands over no more (one wrap).
	if _, reason := untilHandover(t, in, 1<<30); !errors.Is(reason, context.DeadlineExceeded) {
		t.Fatalf("second run handed over with %v", reason)
	}
}

func TestHubInputRenewsAtTheNextKeyframe(t *testing.T) {
	r := newFeedRig(t, mpegtstest.Config{})
	in := r.input()
	r.seconds(8 * time.Second)
	_, reason := untilHandover(t, in, 3)
	if !errors.Is(reason, ErrRunRenewal) {
		t.Fatalf("handover reason %v, want ErrRunRenewal", reason)
	}
	next, err := in.Next(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	startsWithTablesThenKeyframe(t, next, r.g.Config().PMTPID, r.g.Config().VideoPID)
}

func TestHubInputHandsOverAtANewSection(t *testing.T) {
	r := newFeedRig(t, mpegtstest.Config{})
	in := r.input()
	r.seconds(4 * time.Second)
	r.g.SetSize(1920, 1080)
	r.seconds(4 * time.Second)
	if _, reason := untilHandover(t, in, 1<<30); !errors.Is(reason, ErrNewSection) {
		t.Fatalf("handover reason %v, want ErrNewSection", reason)
	}
}

func TestHubInputDropsTheTracksTheSessionDoesNotTake(t *testing.T) {
	r := newFeedRig(t, mpegtstest.Config{Audio: 3, Languages: []string{"deu", "eng", "fra"}})
	in := r.input(0x101, 0x103) // session takes the second audio track (eng)
	r.seconds(4 * time.Second)
	all, _ := untilHandover(t, in, 1<<30)
	n := pids(all)
	if n[0x101] != 0 || n[0x103] != 0 || n[0x102] == 0 || n[0x100] == 0 {
		t.Fatalf("packets per PID %v: want video and 0x102 only", n)
	}
	an := mpegts.NewAnalyzer(0)
	for i := 0; i+mpegts.PacketSize <= len(all); i += mpegts.PacketSize {
		_, _ = an.Feed(all[i : i+mpegts.PacketSize])
	}
	p, ok := an.Program()
	if !ok {
		t.Fatal("no PMT in the feed")
	}
	var audio []string
	for _, s := range p.Streams {
		if s.Kind == mpegts.KindAudio {
			audio = append(audio, s.Language)
		}
	}
	if len(audio) != 1 || audio[0] != "eng" {
		t.Fatalf("PMT of the feed lists audio %v, want [eng]", audio)
	}
}
