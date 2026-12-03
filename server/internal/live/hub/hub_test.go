package hub

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

var t0 = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// feeder writes a generator's frames into a hub with arrival times in real-time steps.
type feeder struct {
	t    *testing.T
	h    *Hub
	g    *mpegtstest.Generator
	now  time.Time
	all  []byte // every byte written, when keep is set
	keep bool
}

func newFeeder(t *testing.T, h *Hub, cfg mpegtstest.Config) *feeder {
	return &feeder{t: t, h: h, g: mpegtstest.New(cfg), now: t0}
}

func (f *feeder) frames(n int) {
	f.t.Helper()
	for range n {
		b := f.g.Frame()
		if f.keep {
			f.all = append(f.all, b...)
		}
		if err := f.h.Write(b, f.now); err != nil {
			f.t.Fatal(err)
		}
		f.now = f.now.Add(time.Second / time.Duration(f.g.Config().FPS))
	}
}

func (f *feeder) seconds(d time.Duration) {
	f.t.Helper()
	f.frames(int(d * time.Duration(f.g.Config().FPS) / time.Second))
}

func newHub(t *testing.T, cfg Config) *Hub {
	t.Helper()
	h, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	return h
}

func readChunk(t *testing.T, r *Reader) Chunk {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := r.Read(ctx, make([]byte, BlockSize+MinRead))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// drain reads until no data is ready.
func drain(t *testing.T, r *Reader) []Chunk {
	t.Helper()
	var out []Chunk
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		buf := make([]byte, BlockSize+MinRead)
		c, err := r.Read(ctx, buf)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
}

func ccErrors(t *testing.T, ts []byte) (int64, []mpegts.Picture) {
	t.Helper()
	a := mpegts.NewAnalyzer(0)
	var pics []mpegts.Picture
	a.OnPicture = func(p mpegts.Picture) { pics = append(pics, p) }
	for i := 0; i < len(ts); i += mpegts.PacketSize {
		if _, err := a.Feed(ts[i : i+mpegts.PacketSize]); err != nil {
			t.Fatal(err)
		}
	}
	var n int64
	for _, v := range a.CCErrors() {
		n += v
	}
	return n, pics
}

func secondsOf(ticks int64) float64 { return float64(ticks) / mpegts.ClockRate }

// firstKey is the timeline value of the generator's first keyframe: the timeline starts at the
// first PCR, which the generator sends 0.18 s before the PTS of its frame.
const firstKey = 2*3600 + 9000

func keySeconds(k *Keyframe) float64 { return secondsOf(k.Time - firstKey) }

// AK-L-338, AK-L-074, AK-L-087: the ring length is no setting and follows the segment duration.
func TestRingLengthAndReservation(t *testing.T) {
	for _, c := range []struct {
		seg, length time.Duration
		safe        int
		direct      bool
	}{
		{2 * time.Second, 15 * time.Second, 6, true},
		{4 * time.Second, 16 * time.Second, 3, true},
		{6 * time.Second, 24 * time.Second, 3, true},
		{7500 * time.Millisecond, 30 * time.Second, 3, true},
		{8 * time.Second, 30 * time.Second, 2, true},
		{10 * time.Second, 30 * time.Second, 2, true},
		{12 * time.Second, 30 * time.Second, 1, false},
		{time.Hour, 30 * time.Second, 0, false},
	} {
		if got := RingLength(c.seg); got != c.length {
			t.Errorf("segment %v: ring %v, want %v", c.seg, got, c.length)
		}
		if got := SafeSegments(c.seg); got != c.safe {
			t.Errorf("segment %v: %d safe segments, want %d", c.seg, got, c.safe)
		}
		if DirectFromRing(c.seg) != c.direct {
			t.Errorf("segment %v: direct %v", c.seg, !c.direct)
		}
	}
	// The newest complete segment stays in the ring with half a target duration to spare (point 9
	// of the seventh addendum to question 37): up to 12 s, not above.
	for seg, want := range map[time.Duration]bool{0: false, 2 * time.Second: true, 10 * time.Second: true,
		12 * time.Second: true, 12*time.Second + time.Millisecond: false, 15 * time.Second: false, time.Hour: false} {
		if NewestHeld(seg) != want {
			t.Errorf("segment %v: newest held %v, want %v", seg, !want, want)
		}
	}
	if HeldMargin(12*time.Second) != 6*time.Second {
		t.Errorf("margin %v", HeldMargin(12*time.Second))
	}
	// 8 Mbit/s × 15 s × 1.03 = 15.45 MB (architecture 14.3).
	if got := Reservation(0, 15*time.Second); got < 15_449_800 || got > 15_450_000 || got%mpegts.PacketSize != 0 {
		t.Errorf("default reservation %d", got)
	}
	if Reservation(8_000_000, 30*time.Second) != Reservation(8_000_000, time.Hour) {
		t.Error("a reservation reaches past 30 s")
	}
	if Reservation(100_000_000, 30*time.Second) > MaxBytes {
		t.Error("a reservation exceeds 96 MiB")
	}
	res := Reservation(8_000_000, 15*time.Second)
	if NeedsResize(9_500_000, 15*time.Second, res) || !NeedsResize(9_700_000, 15*time.Second, res) {
		t.Error("re-reservation not at 20 % above")
	}
	h := newHub(t, Config{Bytes: 1 << 40, Length: time.Hour})
	if s := h.Stats(); s.Capacity > MaxBytes || s.Length != MaxLength {
		t.Errorf("config not clamped: %d bytes, %v", s.Capacity, s.Length)
	}
}

// AK-L-087: a new reader starts at the last complete GOP, with the tables, counters intact.
func TestReaderStartsAtLastCompleteGOP(t *testing.T) {
	h := newHub(t, Config{Bytes: 16 << 20})
	f := newFeeder(t, h, mpegtstest.Config{})
	f.keep = true
	f.seconds(9 * time.Second) // keyframes at 0, 2, 4, 6, 8 s
	r, err := h.NewReader(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	chunks := drain(t, r)
	first := chunks[0]
	if !first.Start || first.Tables == 0 || first.Keyframe == nil || r.NoFastStart() {
		t.Fatalf("first chunk %+v", first)
	}
	if got := keySeconds(first.Keyframe); got < 5.99 || got > 6.01 {
		t.Fatalf("start at %.2f s, want 6 (the last complete GOP)", got)
	}
	var out []byte
	next := first.Pos
	for _, c := range chunks {
		if len(c.Data)-c.Tables > BlockSize {
			t.Fatalf("chunk of %d bytes", len(c.Data))
		}
		out = append(out, c.Data...)
		next = c.Pos + int64(len(c.Data)-c.Tables)
	}
	if !bytes.Equal(out[first.Tables:], f.all[first.Pos:]) {
		t.Fatal("reader data differs from the stream")
	}
	n, pics := ccErrors(t, out)
	if n != 0 || len(pics) == 0 || !pics[0].Keyframe {
		t.Fatalf("%d continuity errors, first picture %+v", n, pics[0])
	}
	// The reader moves on with the stream.
	f.seconds(time.Second)
	if c := readChunk(t, r); c.Start || c.Gap || c.Tables != 0 || c.Pos != next {
		t.Fatalf("follow-up chunk at %d, want %d: %+v", c.Pos, next, c)
	}
}

// A GOP of 1 s at about 10 Mbit/s (like an interlaced HD channel) lies far over one block between
// two marks: every chunk still holds whole packets and starts at one, so the consumers that parse
// it packet by packet (the feeder, the segmenter, timeshift and recording) stay in step.
func TestReaderChunksStayPacketAlignedOverLongGOPs(t *testing.T) {
	h := newHub(t, Config{Bytes: 32 << 20})
	f := newFeeder(t, h, mpegtstest.Config{GOP: time.Second, KeyBytes: 150000, FrameBytes: 45000})
	f.keep = true
	f.seconds(5 * time.Second)
	r, err := h.NewReader(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	chunks := drain(t, r)
	var out []byte
	long := 0
	for i, c := range chunks {
		data := c.Data[c.Tables:]
		if len(data)%mpegts.PacketSize != 0 || len(data) == 0 || data[0] != mpegts.SyncByte {
			t.Fatalf("chunk %d at %d: %d bytes, first byte %#x; want whole packets", i, c.Pos, len(data), data[0])
		}
		if c.Keyframe == nil {
			long++ // a chunk cut by the block size, not by a mark
		}
		out = append(out, c.Data...)
	}
	if long == 0 {
		t.Fatal("no chunk inside a GOP: the stream does not exceed one block between marks")
	}
	first := chunks[0]
	if !bytes.Equal(out[first.Tables:], f.all[first.Pos:]) {
		t.Fatal("reader data differs from the stream")
	}
	if n, _ := ccErrors(t, out); n != 0 {
		t.Fatalf("%d continuity errors", n)
	}
}

// Streaming 3.2 point 4: a closed entry point is preferred when one starts a complete GOP.
func TestReaderPrefersClosedEntryPoint(t *testing.T) {
	h := newHub(t, Config{Bytes: 16 << 20})
	f := newFeeder(t, h, mpegtstest.Config{})
	f.seconds(time.Second) // closed IDR at 0
	f.g.SetOpenGOP(true)
	f.seconds(8 * time.Second) // open at 2, 4, 6, 8
	r, _ := h.NewReader(ReaderOptions{})
	defer r.Close()
	c := readChunk(t, r)
	if c.Keyframe == nil || c.Keyframe.Open || keySeconds(c.Keyframe) != 0 {
		t.Fatalf("start %+v, want the closed entry point at 0 s", c.Keyframe)
	}

	h2 := newHub(t, Config{Bytes: 16 << 20})
	f2 := newFeeder(t, h2, mpegtstest.Config{OpenGOP: true})
	f2.seconds(9 * time.Second)
	r2, _ := h2.NewReader(ReaderOptions{})
	defer r2.Close()
	if c := readChunk(t, r2); c.Keyframe == nil || !c.Keyframe.Open || keySeconds(c.Keyframe) != 6 {
		t.Fatalf("all open: start %+v, want the last complete GOP", c.Keyframe)
	}
}

// AK-L-338: with GOPs longer than the ring, a reader starts at the newest entry point without
// fast start; with none yet it waits for the next one.
func TestReaderWithoutCompleteGOP(t *testing.T) {
	h := newHub(t, Config{Bytes: Reservation(2_000_000, MaxLength), Length: MaxLength})
	f := newFeeder(t, h, mpegtstest.Config{GOP: 40 * time.Second, KeyBytes: 20000, FrameBytes: 8000})
	f.seconds(45 * time.Second) // keyframes at 0 and 40 s; the ring holds 30 s
	if s := h.Stats(); s.Keyframes != 1 || !s.NoFastStart {
		t.Fatalf("stats %+v", s)
	}
	r, _ := h.NewReader(ReaderOptions{})
	defer r.Close()
	if c := readChunk(t, r); !r.NoFastStart() || c.Keyframe == nil || keySeconds(c.Keyframe) != 40 {
		t.Fatalf("start %+v", c.Keyframe)
	}

	h3 := newHub(t, Config{Bytes: 16 << 20})
	f3 := newFeeder(t, h3, mpegtstest.Config{GOP: 4 * time.Second})
	f3.g.Frame() // not written: the stream starts in the middle of a GOP
	r3, _ := h3.NewReader(ReaderOptions{})
	defer r3.Close()
	got := make(chan Chunk, 1)
	go func() {
		c, err := r3.Read(context.Background(), make([]byte, BlockSize))
		if err == nil {
			got <- c
		}
		close(got)
	}()
	f3.seconds(5 * time.Second)
	c, ok := <-got
	if !ok || c.Keyframe == nil || !c.Start || c.Tables == 0 {
		t.Fatalf("waiting reader got %+v", c)
	}
}

// AK-L-338, AK-L-074: for GOPs of 1 to 12 s the ring holds the safe number of complete
// segments, never more than its length of stream time, and never more than its bytes.
func TestRingHoldsSegmentsAndLimits(t *testing.T) {
	for _, gop := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 6 * time.Second, 8 * time.Second, 10 * time.Second, 12 * time.Second} {
		seg := max(gop, 2*time.Second)
		length := RingLength(seg)
		// About 1 Mbit/s; the reservation follows the measured peak, TS overhead included.
		cfg := mpegtstest.Config{GOP: gop, KeyBytes: 5000, FrameBytes: 4600, AudioBytes: 100}
		probe := newHub(t, Config{Bytes: MaxBytes, Length: length})
		newFeeder(t, probe, cfg).seconds(length + 5*time.Second)
		bitrate := probe.Stats().PeakBitrate
		h := newHub(t, Config{Bytes: Reservation(bitrate, length), Length: length})
		f := newFeeder(t, h, cfg)
		f.seconds(70 * time.Second)
		s := h.Stats()
		if s.Buffered > length+time.Second || s.BufferedBytes > s.Capacity {
			t.Fatalf("GOP %v: %v and %d bytes in a ring of %v and %d bytes", gop, s.Buffered, s.BufferedBytes, length, s.Capacity)
		}
		complete := s.Keyframes - 1
		perSeg := int(seg / gop)
		if complete/perSeg < SafeSegments(seg) {
			t.Fatalf("GOP %v: %d complete GOPs, want %d segments of %v (%+v)", gop, complete, SafeSegments(seg), seg, s)
		}
		if s.Bitrate < bitrate*8/10 || s.Bitrate > bitrate*13/10 {
			t.Fatalf("GOP %v: bitrate %d", gop, s.Bitrate)
		}
		if s.MaxGOP < gop-50*time.Millisecond || s.MaxGOP > gop+50*time.Millisecond {
			t.Fatalf("GOP %v measured as %v", gop, s.MaxGOP)
		}
	}
	// A low bitrate in a large ring: the time limit holds, not the bytes.
	h := newHub(t, Config{Bytes: MaxBytes})
	f := newFeeder(t, h, mpegtstest.Config{KeyBytes: 2000, FrameBytes: 500})
	f.seconds(60 * time.Second)
	if s := h.Stats(); s.Buffered > MinLength+time.Second || s.Buffered < MinLength-time.Second {
		t.Fatalf("buffered %v in a 15-s ring", s.Buffered)
	}
}

// AK-L-338: the bitrate rises by 30 %: the reservation asks for more, the ring is reserved anew
// with its content, and a reader goes on without a gap.
func TestResizeOnHigherBitrate(t *testing.T) {
	length := RingLength(2 * time.Second)
	reserved := Reservation(1_000_000, length)
	h := newHub(t, Config{Bytes: reserved, Length: length})
	f := newFeeder(t, h, mpegtstest.Config{KeyBytes: 4800, FrameBytes: 4400, AudioBytes: 100})
	f.keep = true
	f.seconds(20 * time.Second)
	r, _ := h.NewReader(ReaderOptions{})
	defer r.Close()
	drain(t, r)
	if NeedsResize(h.Stats().PeakBitrate, length, reserved) {
		t.Fatalf("resize asked for before the bitrate rose (peak %d)", h.Stats().PeakBitrate)
	}
	f.g.SetFrameBytes(4800*13/10, 4400*13/10)
	for range 20 {
		f.seconds(time.Second)
		for _, c := range drain(t, r) {
			if c.Gap {
				t.Fatal("reader overtaken before the resize")
			}
		}
	}
	peak := h.Stats().PeakBitrate
	if !NeedsResize(peak, length, reserved) {
		t.Fatalf("peak %d does not ask for a new reservation", peak)
	}
	before := h.Stats().BufferedBytes
	if err := h.Resize(Reservation(peak, length), 0); err != nil {
		t.Fatal(err)
	}
	if s := h.Stats(); s.Capacity <= reserved || s.BufferedBytes < before {
		t.Fatalf("after resize: %d bytes, %d buffered (before %d)", s.Capacity, s.BufferedBytes, before)
	}
	f.seconds(time.Second)
	for _, c := range drain(t, r) {
		if c.Gap {
			t.Fatal("reader lost data in the resize")
		}
		if !bytes.Equal(c.Data[c.Tables:], f.all[c.Pos:c.Pos+int64(len(c.Data)-c.Tables)]) {
			t.Fatal("data differs after the resize")
		}
	}
	r2, _ := h.NewReader(ReaderOptions{})
	defer r2.Close()
	if c := readChunk(t, r2); c.Keyframe == nil {
		t.Fatal("no start after the resize")
	}
}

// AK-L-073 (hub part), T-8: slow and absent readers cannot hold the writer; a healthy reader
// loses nothing; the slow one is overtaken, gets a gap and continues at an entry point.
func TestSlowReadersDoNotHoldTheWriter(t *testing.T) {
	length := RingLength(2 * time.Second)
	h := newHub(t, Config{Bytes: Reservation(2_000_000, length), Length: length})
	f := newFeeder(t, h, mpegtstest.Config{KeyBytes: 12000, FrameBytes: 9000, AudioBytes: 200})
	f.keep = true
	f.seconds(3 * time.Second)

	healthy, _ := h.NewReader(ReaderOptions{})
	slow, _ := h.NewReader(ReaderOptions{})
	idle, _ := h.NewReader(ReaderOptions{}) // never reads
	defer healthy.Close()
	defer slow.Close()
	defer idle.Close()
	tooSlow, _ := h.NewReader(ReaderOptions{MaxGaps: 1, GapWindow: time.Hour})

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var healthyOut []Chunk
	var slowOut []Chunk
	var tooSlowErr error
	var healthyAt atomic.Int64 // where the healthy reader stands
	healthyAt.Store(int64(len(f.all)))
	wg.Add(3)
	go func() {
		defer wg.Done()
		for {
			c, err := healthy.Read(ctx, make([]byte, 64<<10))
			if err != nil {
				return
			}
			healthyOut = append(healthyOut, c)
			healthyAt.Store(c.Pos + int64(len(c.Data)-c.Tables))
		}
	}()
	go func() {
		defer wg.Done()
		for {
			c, err := slow.Read(ctx, make([]byte, 64<<10))
			if err != nil {
				return
			}
			slowOut = append(slowOut, c)
			time.Sleep(20 * time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for {
			if _, err := tooSlow.Read(ctx, make([]byte, MinRead)); err != nil {
				tooSlowErr = err
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()

	// A healthy reader is one that keeps up: the writer waits while it is more than a quarter of
	// the ring behind (under -race and load the scheduler alone could leave it behind; review of
	// stage 1a, finding 16). The slow readers are not waited for. How long a write takes is
	// BenchmarkWriteWithSlowReaders.
	quarter := h.Stats().Capacity / 4
	for range 60 * 25 {
		b := f.g.Frame()
		f.all = append(f.all, b...)
		if err := h.Write(b, f.now); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(40 * time.Millisecond)
		for deadline := time.Now().Add(5 * time.Second); int64(len(f.all))-healthyAt.Load() > quarter; {
			if time.Now().After(deadline) {
				t.Fatal("the healthy reader stopped reading")
			}
			time.Sleep(100 * time.Microsecond)
		}
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	wg.Wait()

	pos := healthyOut[0].Pos
	for _, c := range healthyOut {
		if c.Gap || c.Pos != pos {
			t.Fatalf("healthy reader: gap at %d", c.Pos)
		}
		if !bytes.Equal(c.Data[c.Tables:], f.all[c.Pos:c.Pos+int64(len(c.Data)-c.Tables)]) {
			t.Fatal("healthy reader: data differs")
		}
		pos = c.Pos + int64(len(c.Data)-c.Tables)
	}
	gaps := 0
	for i, c := range slowOut {
		if !bytes.Equal(c.Data[c.Tables:], f.all[c.Pos:c.Pos+int64(len(c.Data)-c.Tables)]) {
			t.Fatalf("slow reader: chunk %d differs", i)
		}
		if c.Gap {
			gaps++
			if c.Keyframe == nil || c.Tables == 0 {
				t.Fatalf("slow reader: gap without an entry point and tables: %+v", c)
			}
		}
	}
	if gaps == 0 {
		t.Fatal("slow reader was never overtaken")
	}
	if !errors.Is(tooSlowErr, ErrTooSlow) {
		t.Fatalf("reader over its gap limit: %v", tooSlowErr)
	}
	if s := h.Stats(); s.Gaps < int64(gaps) || s.Readers != 4 {
		t.Fatalf("stats: %d gaps, %d readers", s.Gaps, s.Readers)
	}
}

// AK-L-079 (TS part), T-6: a new section only with changed tracks, codecs or picture parameters
// and a change of source; a jump of the clock is a discontinuity in the same section; the
// timeline stays continuous.
func TestSectionsAndDiscontinuities(t *testing.T) {
	h := newHub(t, Config{Bytes: 32 << 20, Length: MaxLength})
	f := newFeeder(t, h, mpegtstest.Config{})
	f.seconds(4 * time.Second)
	r, _ := h.NewReader(ReaderOptions{})
	defer r.Close()
	drain(t, r)

	type step struct {
		name       string
		do         func()
		disc, sect bool
	}
	steps := []step{
		{"jump forward", func() { f.g.Jump(10 * mpegts.ClockRate) }, true, false},
		{"jump back", func() { f.g.Jump(-20 * mpegts.ClockRate) }, true, false},
		{"pmt version only", func() { f.g.SetPMTVersion(7) }, false, false},
		{"new audio track", func() { f.g.AddStream(0x0F, 0x105) }, false, true},
		{"new size", func() { f.g.SetSize(1920, 1080) }, false, true},
		{"new source", func() { h.NewSection() }, true, true},
		{"signalled discontinuity", func() { h.Discontinuity() }, true, false},
		{"nothing", func() {}, false, false},
	}
	lastTime := int64(-1)
	section := h.Stats().Section
	for _, s := range steps {
		before := h.Stats()
		s.do()
		f.seconds(2 * time.Second)
		after := h.Stats()
		if got := after.Discontinuities > before.Discontinuities; got != s.disc {
			t.Errorf("%s: discontinuity %v, want %v", s.name, got, s.disc)
		}
		if got := after.Section != before.Section; got != s.sect {
			t.Errorf("%s: new section %v, want %v", s.name, got, s.sect)
		}
		var sawDisc, sawSect bool
		for _, c := range drain(t, r) {
			sawDisc = sawDisc || c.Discontinuity
			sawSect = sawSect || c.NewSection
			if c.Keyframe != nil {
				if lastTime >= 0 && (c.Keyframe.Time <= lastTime || c.Keyframe.Time-lastTime > 2*mpegts.ClockRate+9000) {
					t.Errorf("%s: keyframe time %.2f after %.2f", s.name, secondsOf(c.Keyframe.Time), secondsOf(lastTime))
				}
				lastTime = c.Keyframe.Time
			}
			section = c.Section
		}
		if sawDisc != s.disc || sawSect != s.sect {
			t.Errorf("%s: reader saw discontinuity %v, section %v", s.name, sawDisc, sawSect)
		}
	}
	if section != h.Stats().Section || h.Stats().Sections != 3 {
		t.Errorf("sections: reader %d, hub %d (%d started)", section, h.Stats().Section, h.Stats().Sections)
	}
	if v := h.Stats().Video; v.Width != 1920 || v.Height != 1080 {
		t.Errorf("video params %+v", v)
	}
	if n := len(h.Stats().Program.Streams); n != 3 {
		t.Errorf("%d streams after the new track", n)
	}
}

// AK-L-091 (server part): timestamps across the 33-bit wrap unfold to a continuous timeline.
func TestTimelineAcrossTheWrap(t *testing.T) {
	h := newHub(t, Config{Bytes: 32 << 20})
	f := newFeeder(t, h, mpegtstest.Config{StartPTS: 1<<33 - 3*mpegts.ClockRate})
	f.seconds(10 * time.Second)
	s := h.Stats()
	if s.Discontinuities != 0 {
		t.Fatalf("%d discontinuities at the wrap", s.Discontinuities)
	}
	if s.Buffered < 9*time.Second || s.Buffered > 10*time.Second {
		t.Fatalf("buffered %v across the wrap", s.Buffered)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var times []int64
	for _, m := range h.marks {
		if m.kinds&markKeyframe != 0 {
			times = append(times, m.key.Time)
		}
	}
	for i := 1; i < len(times); i++ {
		if times[i]-times[i-1] != 2*mpegts.ClockRate {
			t.Fatalf("keyframe step %.3f s across the wrap", secondsOf(times[i]-times[i-1]))
		}
	}
	if len(times) != 5 {
		t.Fatalf("%d keyframes", len(times))
	}
}

func TestReadAt(t *testing.T) {
	length := RingLength(2 * time.Second)
	h := newHub(t, Config{Bytes: Reservation(1_000_000, length), Length: length})
	f := newFeeder(t, h, mpegtstest.Config{KeyBytes: 5000, FrameBytes: 4600})
	f.keep = true
	f.seconds(5 * time.Second)
	r, _ := h.NewReader(ReaderOptions{})
	defer r.Close()
	c := readChunk(t, r)
	buf := make([]byte, 1<<20)
	n, err := h.ReadAt(c.Pos, buf)
	if err != nil || n != BlockSize || !bytes.Equal(buf[:n], f.all[c.Pos:c.Pos+int64(n)]) {
		t.Fatalf("read at %d: %d %v", c.Pos, n, err)
	}
	if _, err := h.ReadAt(int64(len(f.all))+mpegts.PacketSize, buf); !errors.Is(err, ErrNotReady) {
		t.Fatalf("read ahead: %v", err)
	}
	f.seconds(30 * time.Second)
	if _, err := h.ReadAt(c.Pos, buf); !errors.Is(err, ErrOverwritten) {
		t.Fatalf("read of an overwritten position: %v", err)
	}
	if r.Gaps() != 0 {
		t.Fatalf("gaps before the reader was overtaken: %d", r.Gaps())
	}
	if c := readChunk(t, r); !c.Gap || c.Keyframe == nil {
		t.Fatalf("overtaken reader: %+v", c)
	}
	// Gaps counts it for the heartbeat of a live session («Umwandlung zu langsam»).
	if r.Gaps() != 1 {
		t.Errorf("gaps after one overtake: %d", r.Gaps())
	}
}

func TestCloseEndsReadersWithReason(t *testing.T) {
	h, err := New(Config{Bytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	f := newFeeder(t, h, mpegtstest.Config{})
	f.seconds(time.Second)
	r, _ := h.NewReader(ReaderOptions{})
	drain(t, r)
	done := make(chan error, 1)
	go func() {
		_, err := r.Read(context.Background(), make([]byte, MinRead))
		done <- err
	}()
	reason := errors.New("source removed")
	time.Sleep(10 * time.Millisecond)
	h.Close(reason)
	if err := <-done; !errors.Is(err, ErrClosed) || !errors.Is(err, reason) {
		t.Fatalf("blocked reader: %v", err)
	}
	if err := h.Write(f.g.Frame(), f.now); !errors.Is(err, ErrClosed) {
		t.Fatalf("write after close: %v", err)
	}
	if _, err := h.ReadAt(0, make([]byte, 188)); !errors.Is(err, ErrClosed) {
		t.Fatalf("read at after close: %v", err)
	}
	if _, err := h.NewReader(ReaderOptions{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("new reader after close: %v", err)
	}
	h.Close(nil) // twice is harmless
}

// Architecture 3.2 point 5: scrambling counts on video and audio only after 5 s.
func TestScrambledAfterFiveSeconds(t *testing.T) {
	h := newHub(t, Config{Bytes: 16 << 20})
	f := newFeeder(t, h, mpegtstest.Config{})
	f.seconds(2 * time.Second)
	f.g.SetScrambled(true)
	f.seconds(4 * time.Second)
	if h.Stats().Scrambled {
		t.Fatal("scrambled after 4 s")
	}
	f.seconds(2 * time.Second)
	if !h.Stats().Scrambled {
		t.Fatal("not scrambled after 6 s")
	}
	f.g.SetScrambled(false)
	f.seconds(time.Second)
	if h.Stats().Scrambled {
		t.Fatal("still scrambled after clear packets")
	}
}

// Security 6.4 point 1: a programming error in the analysis becomes «invalid data», not a crash.
func TestPanicInAnalysisBecomesInvalidData(t *testing.T) {
	h := newHub(t, Config{Bytes: 4 << 20})
	f := newFeeder(t, h, mpegtstest.Config{})
	f.seconds(3 * time.Second)
	h.an.OnPicture = func(mpegts.Picture) { panic("index out of range") }
	err := h.Write(f.g.Frame(), f.now)
	var inv *InvalidDataError
	if !errors.As(err, &inv) || len(inv.Stack) == 0 {
		t.Fatalf("write: %v", err)
	}
	if err := h.Write(f.g.Frame(), f.now); !errors.As(err, &inv) {
		t.Fatalf("write after the error: %v", err)
	}
	r, err := h.NewReader(ReaderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if c := readChunk(t, r); c.Keyframe == nil {
		t.Fatal("ring unreadable after the error")
	}
}

func TestWriteRejectsUnalignedData(t *testing.T) {
	h := newHub(t, Config{Bytes: 4 << 20})
	if err := h.Write(make([]byte, 100), t0); !errors.Is(err, mpegts.ErrShortPacket) {
		t.Fatalf("100 bytes: %v", err)
	}
	if err := h.Write(make([]byte, 188), t0); !errors.Is(err, mpegts.ErrSync) {
		t.Fatalf("no sync byte: %v", err)
	}
}

// A write that overwrites the bytes while ReadAt copies them makes the copy fail with
// ErrOverwritten instead of handing back the new bytes as the old ones (the check after the copy,
// T-8; review of stage 1a, findings 2 and 15).
func TestReadAtSeesAWriteDuringItsCopy(t *testing.T) {
	h := newHub(t, Config{Bytes: MinBytes})
	g := mpegtstest.New(mpegtstest.Config{KeyBytes: 3000, FrameBytes: 1500})
	now := t0
	write := func() {
		if err := h.Write(g.Frame(), now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(40 * time.Millisecond)
	}
	size := h.Stats().Capacity
	for h.claimed.Load() < 2*size {
		write()
	}
	h.mu.RLock()
	pos := h.tail
	h.mu.RUnlock()
	buf := make([]byte, 4096)
	if _, err := h.ReadAt(pos, buf); err != nil {
		t.Fatalf("ReadAt at the tail without a write: %v", err)
	}
	afterCopy = func() {
		afterCopy = nil
		for h.claimed.Load()-size <= pos+int64(len(buf)) {
			write()
		}
	}
	defer func() { afterCopy = nil }()
	if _, err := h.ReadAt(pos, buf); !errors.Is(err, ErrOverwritten) {
		t.Fatalf("ReadAt overwritten during its copy: %v, want ErrOverwritten", err)
	}
}

// stampedFrames returns n frames of g as one stream and the end of each frame in it. Every packet
// that carries only payload has its own stream position in its last 8 bytes, as base-128 digits
// with the high bit set (never a start code 00 00 01): two places of the stream never hold the same
// bytes, so a reader that got overwritten bytes cannot pass the comparison by chance.
func stampedFrames(g *mpegtstest.Generator, n int) (all []byte, ends []int) {
	for range n {
		all = append(all, g.Frame()...)
		ends = append(ends, len(all))
	}
	for i := 0; i+mpegts.PacketSize <= len(all); i += mpegts.PacketSize {
		pkt := all[i : i+mpegts.PacketSize]
		if pkt[1]&0x40 != 0 || pkt[3]&0x30 != 0x10 {
			continue // a payload start or an adaptation field: the analysis reads these
		}
		v := uint64(i)
		for j := mpegts.PacketSize - 1; j >= mpegts.PacketSize-8; j-- {
			pkt[j] = 0x80 | byte(v&0x7F)
			v >>= 7
		}
	}
	return all, ends
}

// Many readers, a writer, a resize and the close at once (run with -race). Every chunk a reader
// gets and every ReadAt that succeeds holds exactly the bytes written at its position (the
// seqlock of copyAt, T-8; review of stage 1a, finding 15).
func TestConcurrentReadersResizeClose(t *testing.T) {
	h, err := New(Config{Bytes: MinBytes})
	if err != nil {
		t.Fatal(err)
	}
	all, ends := stampedFrames(mpegtstest.New(mpegtstest.Config{KeyBytes: 3000, FrameBytes: 1500}), 4000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	var checked atomic.Int64
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := h.NewReader(ReaderOptions{})
			if err != nil {
				return
			}
			defer r.Close()
			buf := make([]byte, MinRead+i*4096)
			at := make([]byte, 4096)
			for {
				c, err := r.Read(ctx, buf)
				if err != nil {
					if !errors.Is(err, ErrClosed) && !errors.Is(err, context.Canceled) {
						t.Errorf("reader: %v", err)
					}
					return
				}
				if err := mpegts.CheckPackets(c.Data); err != nil {
					t.Errorf("reader got %v", err)
					return
				}
				data := c.Data[c.Tables:]
				if !bytes.Equal(data, all[c.Pos:c.Pos+int64(len(data))]) {
					t.Errorf("reader got other bytes than were written at %d", c.Pos)
					return
				}
				if n, err := h.ReadAt(c.Pos, at); err == nil {
					if !bytes.Equal(at[:n], all[c.Pos:c.Pos+int64(n)]) {
						t.Errorf("ReadAt at %d gave other bytes than were written", c.Pos)
						return
					}
					checked.Add(1)
				}
				_ = h.Stats()
				if i%2 == 1 {
					time.Sleep(100 * time.Microsecond) // falls behind to the tail the writer overwrites
				}
			}
		}()
	}
	now := t0
	prev := 0
	for i, end := range ends {
		if err := h.Write(all[prev:end], now); err != nil {
			t.Fatal(err)
		}
		prev = end
		now = now.Add(40 * time.Millisecond)
		if i == 1500 {
			if err := h.Resize(2*MinBytes, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.Close(nil)
	wg.Wait()
	if checked.Load() == 0 {
		t.Error("no ReadAt was compared")
	}
}

// BenchmarkWriteWithSlowReaders is the time limit of AK-L-073 (hub part): one frame of 9 KB is
// written in at most 1 ms at the 99th percentile while a slow and an idle reader hang on the ring.
// A benchmark, not a test: on a loaded machine or under -race the figure says nothing about the
// writer (review of stage 1a, finding 16). Run: go test -bench WriteWithSlowReaders ./internal/live/hub
func BenchmarkWriteWithSlowReaders(b *testing.B) {
	length := RingLength(2 * time.Second)
	h, err := New(Config{Bytes: Reservation(2_000_000, length), Length: length})
	if err != nil {
		b.Fatal(err)
	}
	defer h.Close(nil)
	g := mpegtstest.New(mpegtstest.Config{KeyBytes: 12000, FrameBytes: 9000, AudioBytes: 200})
	frames := make([][]byte, 250)
	for i := range frames {
		frames[i] = g.Frame()
	}
	slow, _ := h.NewReader(ReaderOptions{})
	idle, _ := h.NewReader(ReaderOptions{}) // never reads
	defer slow.Close()
	defer idle.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for {
			if _, err := slow.Read(ctx, make([]byte, 64<<10)); err != nil && ctx.Err() != nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	durations := make([]time.Duration, 0, b.N)
	now := t0
	for i := 0; b.Loop(); i++ {
		start := time.Now()
		if err := h.Write(frames[i%len(frames)], now); err != nil {
			b.Fatal(err)
		}
		durations = append(durations, time.Since(start))
		now = now.Add(40 * time.Millisecond)
	}
	slices.Sort(durations)
	p99 := durations[len(durations)*99/100]
	b.ReportMetric(float64(p99.Nanoseconds()), "p99-ns/frame")
	if !raceEnabled && p99 > time.Millisecond {
		b.Errorf("write p99 %v, want ≤ 1 ms", p99)
	}
}
