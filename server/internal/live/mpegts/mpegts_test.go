package mpegts

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// analyze feeds every packet of ts to a new analyzer and collects what it reports.
type analysis struct {
	a        *Analyzer
	pictures []Picture
	programs []Program
	pcrs     []int64
}

func analyze(t *testing.T, ts []byte) *analysis {
	t.Helper()
	r := &analysis{a: NewAnalyzer(0)}
	r.a.OnPicture = func(p Picture) { r.pictures = append(r.pictures, p) }
	r.a.OnProgram = func(p Program) { r.programs = append(r.programs, p) }
	r.a.OnPCR = func(pcr int64, _ bool) { r.pcrs = append(r.pcrs, pcr) }
	feedAll(t, r.a, ts)
	return r
}

func feedAll(t *testing.T, a *Analyzer, ts []byte) {
	t.Helper()
	if err := CheckPackets(ts); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(ts); i += PacketSize {
		if _, err := a.Feed(ts[i : i+PacketSize]); err != nil {
			t.Fatalf("packet %d: %v", i/PacketSize, err)
		}
	}
}

func (r *analysis) keyframes() []Picture {
	var out []Picture
	for _, p := range r.pictures {
		if p.Keyframe {
			out = append(out, p)
		}
	}
	return out
}

func ccErrorSum(a *Analyzer) int64 {
	var n int64
	for _, v := range a.CCErrors() {
		n += v
	}
	return n
}

func TestAlignerFindsAndRegainsBoundaries(t *testing.T) {
	ts := mpegtstest.New(mpegtstest.Config{}).Seconds(2 * time.Second)
	garbage := []byte("\x47junk\x47\x00\x47 not a stream")
	in := append(append([]byte{}, garbage...), ts[:100*PacketSize]...)
	in = append(in, ts[100*PacketSize:100*PacketSize+77]...) // half a packet
	in = append(in, 0x13, 0x47, 0x99)
	in = append(in, ts[101*PacketSize:]...)

	var a Aligner
	var out []byte
	rng := rand.New(rand.NewPCG(1, 2))
	for len(in) > 0 {
		n := min(1+rng.IntN(700), len(in))
		out = a.Align(out, in[:n])
		in = in[n:]
	}
	out = a.Flush(out)
	want := append(append([]byte{}, ts[:100*PacketSize]...), ts[101*PacketSize:]...)
	if !bytes.Equal(out, want) {
		t.Fatalf("aligned %d bytes, want %d", len(out), len(want))
	}
	if a.Resyncs != 1 {
		t.Fatalf("resyncs %d, want 1", a.Resyncs)
	}
	if a.Dropped != int64(len(garbage)+77+3) {
		t.Fatalf("dropped %d bytes, want %d", a.Dropped, len(garbage)+77+3)
	}
}

func TestAnalyzerReadsTables(t *testing.T) {
	g := mpegtstest.New(mpegtstest.Config{Audio: 2, Languages: []string{"deu", "ENG"}})
	r := analyze(t, g.Seconds(time.Second))
	p, ok := r.a.Program()
	if !ok || len(r.programs) != 1 {
		t.Fatalf("program %v, %d PMTs reported", ok, len(r.programs))
	}
	if p.PCRPID != 0x100 || len(p.Streams) != 3 {
		t.Fatalf("PMT %+v", p)
	}
	want := []Stream{
		{PID: 0x100, Type: 0x1B, Codec: CodecH264, Kind: KindVideo},
		{PID: 0x101, Type: 0x0F, Codec: CodecAAC, Kind: KindAudio, Language: "deu"},
		{PID: 0x102, Type: 0x0F, Codec: CodecAAC, Kind: KindAudio, Language: "eng"},
	}
	for i, s := range want {
		if p.Streams[i] != s {
			t.Fatalf("stream %d: %+v, want %+v", i, p.Streams[i], s)
		}
	}
	if n := ccErrorSum(r.a); n != 0 {
		t.Fatalf("%d continuity errors in a clean stream", n)
	}
	if len(r.pcrs) != 25 {
		t.Fatalf("%d PCRs, want 25", len(r.pcrs))
	}
}

// Architecture 3.2 points 2 and 3: entry points per codec, with and without the random access
// flag, open or closed, and only with parameter sets in the same picture.
func TestPicturesAreClassified(t *testing.T) {
	cases := []struct {
		name string
		cfg  mpegtstest.Config
		key  int // keyframes in 4 s
		open bool
		want VideoParams
	}{
		{"h264 idr", mpegtstest.Config{Width: 1920, Height: 1080}, 2, false, VideoParams{CodecH264, 1920, 1080, false}},
		{"h264 without flag", mpegtstest.Config{NoRAI: true}, 2, false, VideoParams{CodecH264, 1280, 720, false}},
		{"h264 recovery point", mpegtstest.Config{OpenGOP: true, NoRAI: true}, 2, true, VideoParams{CodecH264, 1280, 720, false}},
		{"h264 interlaced", mpegtstest.Config{Width: 720, Height: 576, Interlaced: true}, 2, false, VideoParams{CodecH264, 720, 576, true}},
		{"h264 without params", mpegtstest.Config{NoParams: true}, 0, false, VideoParams{}},
		{"hevc idr", mpegtstest.Config{Video: mpegtstest.HEVC, Width: 3840, Height: 2160, NoRAI: true}, 2, false, VideoParams{CodecHEVC, 3840, 2160, false}},
		{"hevc cra", mpegtstest.Config{Video: mpegtstest.HEVC, OpenGOP: true, Height: 1080, Width: 1920}, 2, true, VideoParams{CodecHEVC, 1920, 1080, false}},
		{"hevc interlaced", mpegtstest.Config{Video: mpegtstest.HEVC, Interlaced: true, Width: 1920, Height: 1080}, 2, false, VideoParams{CodecHEVC, 1920, 1080, true}},
		{"mpeg2 closed", mpegtstest.Config{Video: mpegtstest.MPEG2, Width: 720, Height: 576, Interlaced: true, NoRAI: true}, 2, false, VideoParams{CodecMPEG2Video, 720, 576, true}},
		{"mpeg2 open", mpegtstest.Config{Video: mpegtstest.MPEG2, OpenGOP: true, Width: 1920, Height: 1080}, 2, true, VideoParams{CodecMPEG2Video, 1920, 1080, false}},
		{"mpeg2 without sequence header", mpegtstest.Config{Video: mpegtstest.MPEG2, NoParams: true}, 0, false, VideoParams{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := mpegtstest.New(c.cfg)
			r := analyze(t, g.Seconds(4*time.Second))
			if len(r.pictures) != 100 {
				t.Fatalf("%d pictures, want 100", len(r.pictures))
			}
			keys := r.keyframes()
			if len(keys) != c.key {
				t.Fatalf("%d keyframes, want %d", len(keys), c.key)
			}
			for i, k := range keys {
				if k.Open != c.open || k.Params != c.want {
					t.Fatalf("keyframe %d: open %v params %+v, want %v %+v", i, k.Open, k.Params, c.open, c.want)
				}
				if k.Tables == nil || k.PATCC < 0 || k.PMTCC < 0 || !k.HasPTS {
					t.Fatalf("keyframe %d without tables or PTS: %+v", i, k)
				}
			}
			if _, pending := r.a.Pending(); pending {
				t.Fatal("the last picture is still open after its first picture element")
			}
		})
	}
}

// Architecture 3.2 point 2: start codes run across packet boundaries; every split of a picture
// gives the same result.
func TestPictureSplitAnywhere(t *testing.T) {
	for _, codec := range []string{mpegtstest.H264, mpegtstest.HEVC, mpegtstest.MPEG2} {
		g := mpegtstest.New(mpegtstest.Config{Video: codec, OpenGOP: codec == mpegtstest.H264, KeyBytes: 10, Width: 1920, Height: 1080})
		pes := g.VideoPES(true)
		var want Picture
		for split := 1; split < len(pes); split++ {
			var got []Picture
			s := newScanner(codec, false)
			s.start(0, false, func(p Picture) { got = append(got, p) })
			s.feed(pes[:split], func(p Picture) { got = append(got, p) })
			s.feed(pes[split:], func(p Picture) { got = append(got, p) })
			s.start(1, false, func(p Picture) { got = append(got, p) })
			if len(got) != 1 {
				t.Fatalf("%s split %d: %d decisions", codec, split, len(got))
			}
			if split == 1 {
				want = got[0]
				if !want.Keyframe || want.Params.Height != 1080 {
					t.Fatalf("%s: %+v", codec, want)
				}
			}
			if got[0] != want {
				t.Fatalf("%s split %d: %+v, want %+v", codec, split, got[0], want)
			}
		}
	}
}

func TestProgramWithoutVideoHasEntryPoints(t *testing.T) {
	g := mpegtstest.New(mpegtstest.Config{Video: mpegtstest.None, Audio: 1})
	r := analyze(t, g.Seconds(5*time.Second))
	keys := r.keyframes()
	if len(keys) != 5 {
		t.Fatalf("%d entry points in 5 s of audio, want 5", len(keys))
	}
	if keys[0].Params.Codec != CodecAAC || keys[0].Open {
		t.Fatalf("entry %+v", keys[0])
	}
}

// Architecture 3.2 point 1: the dropped track carries the clock; the PCRs stay.
func TestFilterKeepsClockOfDroppedTrack(t *testing.T) {
	g := mpegtstest.New(mpegtstest.Config{Audio: 2, PCROnAudio: true})
	in := g.Seconds(2 * time.Second)
	f := NewFilter(0x101)
	var out []byte
	for i := 0; i < len(in); i += PacketSize {
		out = f.Filter(out, in[i:i+PacketSize])
	}
	r := analyze(t, out)
	p, _ := r.a.Program()
	if p.PCRPID != 0x101 || len(p.Streams) != 2 || p.Streams[1].PID != 0x102 {
		t.Fatalf("filtered PMT %+v", p)
	}
	if len(r.pcrs) != 50 {
		t.Fatalf("%d PCRs after filtering, want 50", len(r.pcrs))
	}
	for i := 0; i < len(out); i += PacketSize {
		h, _ := ParseHeader(out[i:])
		if h.PID == 0x101 && h.HasPayload {
			t.Fatal("payload of the dropped track passed")
		}
	}
	if n := ccErrorSum(r.a); n != 0 {
		t.Fatalf("%d continuity errors after filtering", n)
	}
	if len(r.keyframes()) != 1 {
		t.Fatalf("%d keyframes after filtering", len(r.keyframes()))
	}
}

func TestSelectorKeepsOneProgram(t *testing.T) {
	g1 := mpegtstest.New(mpegtstest.Config{Program: 1, PMTPID: 0x1000, VideoPID: 0x100, AudioPID: 0x101})
	g2 := mpegtstest.New(mpegtstest.Config{Program: 2, PMTPID: 0x1100, VideoPID: 0x200, AudioPID: 0x201, Video: mpegtstest.MPEG2})
	// Both write their own PAT; rewrite every PAT packet to list both programs.
	pat, _ := PacketizeSection(nil, PATPID, 0, buildSection(tablePAT, 1, 0, []byte{0, 1, 0xF0, 0x00, 0, 2, 0xE0 | 0x11, 0x00}))
	var in []byte
	for range 50 {
		for _, f := range [][]byte{g1.Frame(), g2.Frame()} {
			for i := 0; i < len(f); i += PacketSize {
				if PID(f[i:]) == PATPID {
					in = append(in, pat...)
					continue
				}
				in = append(in, f[i:i+PacketSize]...)
			}
		}
	}
	s := NewSelector(2)
	var out []byte
	for i := 0; i < len(in); i += PacketSize {
		out = s.Select(out, in[i:i+PacketSize])
	}
	r := analyze(t, out)
	p, ok := r.a.Program()
	if !ok || p.Number != 2 || p.Streams[0].Codec != CodecMPEG2Video {
		t.Fatalf("selected %+v", p)
	}
	for i := 0; i < len(out); i += PacketSize {
		if pid := PID(out[i:]); pid != 0 && pid != 0x1100 && pid != 0x200 && pid != 0x201 {
			t.Fatalf("PID %#x of the other program passed", pid)
		}
	}
	if n := ccErrorSum(r.a); n != 0 {
		t.Fatalf("%d continuity errors after selection", n)
	}
	if len(r.keyframes()) != 1 {
		t.Fatalf("%d keyframes", len(r.keyframes()))
	}
}

// Architecture 3.2 point 4: inserted tables continue the counters of the stream that follows.
func TestStampedTablesContinueCounters(t *testing.T) {
	g := mpegtstest.New(mpegtstest.Config{})
	ts := g.Seconds(5 * time.Second)
	r := analyze(t, ts)
	for _, k := range r.keyframes()[1:] {
		cut := ts[k.Packet*PacketSize:]
		var out []byte
		out = StampTables(out, k.Tables.Packets, func(pid uint16) (uint8, bool) {
			switch pid {
			case PATPID:
				return uint8(k.PATCC), k.PATCC >= 0
			case k.Tables.PMTPID:
				return uint8(k.PMTCC), k.PMTCC >= 0
			}
			return 0, false
		})
		out = append(out, cut...)
		r2 := analyze(t, out)
		if n := ccErrorSum(r2.a); n != 0 {
			t.Fatalf("start at packet %d: %d continuity errors", k.Packet, n)
		}
		if ks := r2.keyframes(); len(ks) == 0 || ks[0].Packet != int64(len(k.Tables.Packets)/PacketSize) {
			t.Fatal("the stream does not start with the keyframe after the tables")
		}
	}
}

// Architecture 3.2 point 5: counter jumps at a segment edge are no packet loss; a real loss is.
func TestContinuityBoundaryAndLoss(t *testing.T) {
	a := mpegtstest.New(mpegtstest.Config{}).Seconds(time.Second)
	b := mpegtstest.New(mpegtstest.Config{StartPTS: 5_000_000}).Seconds(time.Second)
	b = b[3*PacketSize:] // the second segment starts with odd counters

	an := NewAnalyzer(0)
	feedAll(t, an, a)
	an.Boundary()
	feedAll(t, an, b)
	if n := ccErrorSum(an); n != 0 {
		t.Fatalf("%d continuity errors across a boundary", n)
	}

	an = NewAnalyzer(0)
	feedAll(t, an, a)
	feedAll(t, an, b)
	if ccErrorSum(an) == 0 {
		t.Fatal("no continuity error without a boundary")
	}

	// A lost packet in the middle of a track counts once; a duplicate does not count.
	lossy := append([]byte{}, a[:41*PacketSize]...)
	lossy = append(lossy, a[40*PacketSize:41*PacketSize]...) // duplicate of packet 40
	lossy = append(lossy, a[42*PacketSize:]...)              // packet 41 lost
	an = NewAnalyzer(0)
	feedAll(t, an, lossy)
	if n := ccErrorSum(an); n != 1 {
		t.Fatalf("%d continuity errors for one loss and one duplicate, want 1", n)
	}
}

func TestUnwrapperAcrossTheWrap(t *testing.T) {
	var u Unwrapper
	start := int64(1<<33 - 90000)
	prev := u.Unwrap(start)
	for i := int64(1); i <= 100; i++ {
		v := u.Unwrap((start + i*3600) & (1<<33 - 1))
		if v-prev != 3600 {
			t.Fatalf("step %d: %d", i, v-prev)
		}
		prev = v
	}
	if prev != start+100*3600 {
		t.Fatalf("unfolded %d", prev)
	}
	if d := u.Relative(500); d != 1<<33+500 {
		t.Fatalf("relative %d", d)
	}
	if Duration(Ticks(30*time.Hour)) != 30*time.Hour {
		t.Fatal("tick conversion loses a long duration")
	}
}

// Security 7.4: limits of the table level.
func TestTablesHostile(t *testing.T) {
	// 65 programs in one PAT.
	var body []byte
	for i := 1; i <= 65; i++ {
		body = append(body, 0, byte(i), 0xE1, byte(i))
	}
	if _, err := ParsePAT(buildSection(tablePAT, 1, 0, body)); !errors.Is(err, ErrTooMany) {
		t.Fatalf("PAT with 65 programs: %v", err)
	}
	// 65 streams in one PMT.
	body = []byte{0xE1, 0, 0xF0, 0}
	for i := range 65 {
		body = append(body, 0x0F, 0xE1, byte(i), 0xF0, 0)
	}
	if _, err := ParsePMT(buildSection(tablePMT, 1, 0, body)); !errors.Is(err, ErrTooMany) {
		t.Fatalf("PMT with 65 streams: %v", err)
	}
	// An ES info length past the section.
	if _, err := ParsePMT(buildSection(tablePMT, 1, 0, []byte{0xE1, 0, 0xF0, 0, 0x1B, 0xE1, 0, 0xF3, 0xFF})); !errors.Is(err, ErrSection) {
		t.Fatalf("ES info past the end: %v", err)
	}
	// A wrong CRC.
	sec := buildSection(tablePAT, 1, 0, []byte{0, 1, 0xF0, 0})
	sec[len(sec)-1] ^= 1
	if _, err := ParsePAT(sec); !errors.Is(err, ErrCRC) {
		t.Fatalf("bad CRC: %v", err)
	}
	// A section length of 4093 is not assembled.
	var asm sectionAssembler
	got := 0
	asm.feed([]byte{0, 0x02, 0xBF, 0xFD, 1, 2, 3}, true, func([]byte) { got++ })
	if asm.want != 0 || got != 0 {
		t.Fatal("assembler waits for a section over the limit")
	}
	// Language codes that are not three letters are dropped.
	if language([]byte("d\x00e")) != "" || language([]byte("DeU")) != "deu" {
		t.Fatal("language code not sanitized")
	}
}

func TestPESAndParamsHostile(t *testing.T) {
	if _, err := ParsePESHeader([]byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0xC0, 255, 1}); !errors.Is(err, ErrShortPacket) {
		t.Fatalf("header longer than its data: %v", err)
	}
	if _, err := ParsePESHeader([]byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0xC0, 2, 0, 0}); !errors.Is(err, ErrPES) {
		t.Fatalf("PTS and DTS in two bytes: %v", err)
	}
	if _, err := ParsePESHeader([]byte{0, 0, 1, 0xC0, 0, 3, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1}); !errors.Is(err, ErrPES) {
		t.Fatalf("packet length shorter than the header: %v", err)
	}
	// 40 leading zero bits in an Exp-Golomb code.
	sps := append([]byte{0x67, 100, 0, 40}, make([]byte, 6)...)
	if _, err := ParseH264SPS(sps); err == nil {
		t.Fatal("SPS with an endless Exp-Golomb code accepted")
	}
	// A size beyond the limit.
	if _, err := ParseMPEG2Sequence(CodecMPEG2Video, []byte{0, 0, 0, 0}, nil); err == nil {
		t.Fatal("sequence header of size 0 accepted")
	}
	// A picture without a picture element ends the scan at MaxPictureScan.
	s := newScanner(CodecH264, false)
	var got []Picture
	s.start(0, false, func(p Picture) { got = append(got, p) })
	hdr := []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0, 0}
	s.feed(hdr, nil)
	chunk := bytes.Repeat([]byte{0x55}, 64<<10)
	for range 5 {
		s.feed(chunk, func(p Picture) { got = append(got, p) })
	}
	if len(got) != 1 || got[0].Keyframe {
		t.Fatalf("endless picture: %+v", got)
	}
}

func TestPCROnlyPacket(t *testing.T) {
	var p [PacketSize]byte
	pcr := []byte{0x12, 0x34, 0x56, 0x78, 0xFE, 0x01}
	pcrOnlyPacket(p[:], 0x101, 7, pcr, true)
	h, err := ParseHeader(p[:])
	if err != nil || h.HasPayload || !h.HasPCR || !h.Discontinuity || h.CC != 7 || h.PID != 0x101 {
		t.Fatalf("%+v %v", h, err)
	}
	if !bytes.Equal(p[6:12], pcr) {
		t.Fatal("PCR bytes changed")
	}
}
