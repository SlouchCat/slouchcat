package ts

import (
	"bytes"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// bitWriter writes the fields of a test SPS.
type bitWriter struct{ bits []byte } // one 0 or 1 per bit

func (w *bitWriter) u(n int, v uint64) {
	for i := n - 1; i >= 0; i-- {
		w.bits = append(w.bits, byte(v>>i)&1)
	}
}

func (w *bitWriter) ue(v uint64) {
	n := 0
	for (v+1)>>n > 1 {
		n++
	}
	w.u(n, 0)
	w.u(n+1, v+1)
}

func (w *bitWriter) se(v int64) {
	if v > 0 {
		w.ue(uint64(2*v - 1))
		return
	}
	w.ue(uint64(-2 * v))
}

// rbsp ends the bits with the stop bit and pads them to whole bytes.
func (w *bitWriter) rbsp() []byte {
	w.u(1, 1)
	for len(w.bits)%8 != 0 {
		w.bits = append(w.bits, 0)
	}
	out := make([]byte, len(w.bits)/8)
	for i, b := range w.bits {
		out[i/8] |= b << (7 - i%8)
	}
	return out
}

// escape inserts the emulation prevention bytes (7.4.1).
func escape(rbsp []byte) []byte {
	var out []byte
	zeros := 0
	for _, x := range rbsp {
		if zeros >= 2 && x <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		if x == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, x)
	}
	return out
}

// spsFields are the fields of a test SPS; the others are fixed.
type spsFields struct {
	profile      byte
	chroma       uint64    // High profiles only
	scaling      [][]int64 // High profiles only: the deltas of each list, nil = list not present
	pocType      uint64
	pocCycle     []int64 // pic_order_cnt_type 1: offset_for_ref_frame
	offNonRef    int64   // pic_order_cnt_type 1: offset_for_non_ref_pic
	height       uint64  // pic_height_in_map_units_minus1
	frameMBSOnly uint64
}

// payload is the escaped SPS after the NAL header byte, as far as the stop bit.
func (f spsFields) payload() []byte {
	var w bitWriter
	w.ue(0) // seq_parameter_set_id
	if highProfile(f.profile) {
		w.ue(f.chroma)
		if f.chroma == 3 {
			w.u(1, 0)
		}
		w.ue(0)
		w.ue(0)
		w.u(1, 0)
		if f.scaling == nil {
			w.u(1, 0)
		} else {
			w.u(1, 1)
			for _, l := range f.scaling {
				if l == nil {
					w.u(1, 0)
					continue
				}
				w.u(1, 1)
				for _, d := range l {
					w.se(d)
				}
			}
		}
	}
	w.ue(0) // log2_max_frame_num_minus4
	w.ue(f.pocType)
	switch f.pocType {
	case 0:
		w.ue(2)
	case 1:
		w.u(1, 0)
		w.se(f.offNonRef)
		w.se(0)
		w.ue(uint64(len(f.pocCycle)))
		for _, o := range f.pocCycle {
			w.se(o)
		}
	}
	w.ue(4)   // max_num_ref_frames
	w.u(1, 0) // gaps
	w.ue(119) // pic_width_in_mbs_minus1
	w.ue(f.height)
	w.u(1, f.frameMBSOnly)
	if f.frameMBSOnly == 0 {
		w.u(1, 1) // mb_adaptive_frame_field_flag
	}
	w.u(1, 1) // direct_8x8_inference_flag
	w.u(1, 0) // frame_cropping_flag
	w.u(1, 0) // vui_parameters_present_flag
	return escape(append([]byte{f.profile, 0, 40}, w.rbsp()...))
}

// ones is a scaling list of n deltas 1 (each one bit pattern 010).
func ones(n int) []int64 {
	l := make([]int64, n)
	for i := range l {
		l[i] = 1
	}
	return l
}

func TestSPSInterlace(t *testing.T) {
	high := spsFields{profile: 100, chroma: 1, height: 67, frameMBSOnly: 1}
	with := func(f spsFields, m func(*spsFields)) spsFields { m(&f); return f }
	progressive := high.payload()
	cases := []struct {
		name string
		b    []byte // escaped, after the NAL header
		want spsScan
	}{
		{"High progressive", progressive, spsProgressive},
		{"High interlaced", with(high, func(f *spsFields) { f.height, f.frameMBSOnly = 33, 0 }).payload(), spsInterlaced},
		{"High 4:4:4 interlaced", with(high, func(f *spsFields) { f.profile, f.chroma, f.frameMBSOnly = 244, 3, 0 }).payload(), spsInterlaced},
		{"Main interlaced", spsFields{profile: 77, height: 33}.payload(), spsInterlaced},
		{"Main progressive", spsFields{profile: 77, height: 67, frameMBSOnly: 1}.payload(), spsProgressive},
		{"Baseline progressive", spsFields{profile: 66, height: 67, frameMBSOnly: 1, pocType: 2}.payload(), spsProgressive},
		{"pic_order_cnt_type 1", with(high, func(f *spsFields) { f.pocType, f.pocCycle, f.frameMBSOnly = 1, []int64{-3, 5}, 0 }).payload(), spsInterlaced},
		{"scaling matrix", with(high, func(f *spsFields) {
			// List 0: sixteen deltas; list 1: the default (first delta -8 makes nextScale 0);
			// list 6: an 8x8 list that ends early on a zero nextScale (8+1-9 = 0).
			f.scaling = [][]int64{ones(16), {-8}, nil, nil, nil, nil, {1, -9}, nil}
			f.frameMBSOnly = 0
		}).payload(), spsInterlaced},
		{"scaling matrix 4:4:4", with(high, func(f *spsFields) {
			f.profile, f.chroma = 244, 3
			f.scaling = [][]int64{nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, ones(64)}
		}).payload(), spsProgressive},
		{"scaling delta out of range", with(high, func(f *spsFields) { f.scaling = [][]int64{{200}} }).payload(), spsUnknown},
		{"truncated before the flag", progressive[:len(progressive)-2], spsShort},
		{"truncated in the header", progressive[:2], spsShort},
		{"empty", nil, spsShort},
		{"chroma_format_idc 4", with(high, func(f *spsFields) { f.chroma = 4 }).payload(), spsUnknown},
		{"pic_order_cnt_type 3", with(high, func(f *spsFields) { f.pocType = 3 }).payload(), spsUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf []byte
			if got := parseSPS(unescape(buf, tc.b)); got != tc.want {
				t.Fatalf("parseSPS = %d, want %d", got, tc.want)
			}
		})
	}

	// Emulation prevention: offset_for_non_ref_pic 2^24 is ue(2^25-1): 25 zero bits, a 1, 25 zero
	// bits. It starts at bit 13 of the RBSP, so its 1 is bit 38 (RBSP bytes 2, 3 are 00, byte 4 is
	// 02) and bytes 5 to 7 are 00 again: the escaped SPS carries 03 the parser must remove.
	t.Run("emulation prevention", func(t *testing.T) {
		f := with(high, func(f *spsFields) { f.pocType, f.offNonRef, f.frameMBSOnly = 1, 1<<24, 0 })
		b := f.payload()
		if !bytes.Contains(b, []byte{0, 0, 3}) {
			t.Fatalf("test SPS %x has no emulation prevention byte", b)
		}
		if got := parseSPS(unescape(nil, b)); got != spsInterlaced {
			t.Fatalf("parseSPS = %d, want interlaced", got)
		}
		// Without unescaping, the 03 corrupts the fields after it.
		if got := parseSPS(b); got == spsInterlaced {
			t.Fatalf("escaped bytes parsed as interlaced: the case proves nothing")
		}
	})

	// The SPS of the generators.
	t.Run("livetest pictures", func(t *testing.T) {
		for _, tc := range []struct {
			f    livetest.Frame
			want spsScan
		}{
			{livetest.H264IDR, spsShort},
			{livetest.H264IDRProgressive, spsProgressive},
			{livetest.H264IDRInterlaced, spsInterlaced},
		} {
			es := livetest.Picture(tc.f, 0)
			i := bytes.Index(es, []byte{0, 0, 0, 1, 0x67})
			end := bytes.Index(es[i+5:], []byte{0, 0, 0, 1})
			if got := parseSPS(unescape(nil, es[i+5:i+5+end])); got != tc.want {
				t.Fatalf("frame %d: parseSPS = %d, want %d", tc.f, got, tc.want)
			}
		}
	})
}

// TestSPSNeverPanics feeds short and garbage SPS bytes to the parser and to the scanner.
func TestSPSNeverPanics(t *testing.T) {
	long := spsFields{profile: 100, chroma: 1, height: 67, frameMBSOnly: 1}.payload()
	inputs := [][]byte{
		nil,
		{0},
		{100},
		{100, 0, 40},
		{100, 0, 40, 0},
		bytes.Repeat([]byte{0}, 64),
		bytes.Repeat([]byte{0xFF}, 64),
		bytes.Repeat([]byte{0x01}, 64),
		append([]byte{100, 0, 40}, bytes.Repeat([]byte{0}, 40)...),
		append([]byte{100, 0, 40, 0xFF, 0x80}, bytes.Repeat([]byte{0}, 8)...), // scaling flags without lists
		append([]byte{66, 0, 40, 0x9F}, bytes.Repeat([]byte{0}, 10)...),       // pic_order_cnt_type 1, cycle cut
		long[:5],
	}
	for i, b := range inputs {
		parseSPS(b)
		parseSPS(unescape(nil, b))
		s := rapScanner{codec: codecH264}
		s.start()
		s.feed(append([]byte{0, 0, 1, 0x67}, b...))
		s.feed([]byte{0, 0, 1, 0x65})
		if s.sps == spsShort {
			t.Fatalf("input %d: the scanner left the SPS short", i)
		}
	}
}

func TestCheckerInterlaced(t *testing.T) {
	interlaced := func(c *Checker) [2]bool { i, k := c.Interlaced(); return [2]bool{i, k} }
	stream := func(key livetest.Frame) (*Checker, *livetest.Stream) {
		s := livetest.NewStream()
		s.Key = key
		return NewChecker(), s
	}

	t.Run("interlaced", func(t *testing.T) {
		c, s := stream(livetest.H264IDRInterlaced)
		run(c, s.Tables())
		if got := interlaced(c); got != [2]bool{false, false} {
			t.Fatalf("before the SPS: %v", got)
		}
		run(c, s.Frames(2))
		if got := interlaced(c); got != [2]bool{true, true} {
			t.Fatalf("after the SPS: %v, want interlaced and known", got)
		}

		// A PMT with another video PID is a format change and forgets the SPS.
		pmt := s.PMT
		pmt.PCRPID = 0x110
		pmt.Streams = []livetest.ES{{PID: 0x110, Type: livetest.TypeH264}, {PID: livetest.AudioPID, Type: livetest.TypeAAC}}
		_, rs := run(c, s.M.PMTPackets(s.PMTPID, pmt))
		if !rs[0].FormatChange {
			t.Fatal("no format change")
		}
		if got := interlaced(c); got != [2]bool{false, false} {
			t.Fatalf("after the format change: %v, want unknown", got)
		}

		// The new stream's SPS is learned again.
		s.PMT, s.Video = pmt, 0x110
		s.Key = livetest.H264IDRProgressive
		run(c, s.Frames(s.GOP))
		if got := interlaced(c); got != [2]bool{false, true} {
			t.Fatalf("after the new SPS: %v, want progressive and known", got)
		}
	})

	t.Run("progressive", func(t *testing.T) {
		c, s := stream(livetest.H264IDRProgressive)
		run(c, s.Frames(2))
		if got := interlaced(c); got != [2]bool{false, true} {
			t.Fatalf("%v, want progressive and known", got)
		}
	})

	t.Run("SPS ends before the flag", func(t *testing.T) {
		c, s := stream(livetest.H264IDR)
		run(c, s.Frames(s.GOP+1))
		if got := interlaced(c); got != [2]bool{false, false} {
			t.Fatalf("%v, want unknown", got)
		}
	})

	t.Run("SPS longer than the scanner keeps", func(t *testing.T) {
		// Six full 4x4 scaling lists push frame_mbs_only_flag past nalHeadMax bytes.
		f := spsFields{profile: 100, chroma: 1, height: 33, frameMBSOnly: 0,
			scaling: [][]int64{ones(16), ones(16), ones(16), ones(16), ones(16), ones(16), nil, nil}}
		sps := f.payload()
		if len(sps) < nalHeadMax {
			t.Fatalf("test SPS of %d bytes fits the scanner", len(sps))
		}
		if got := parseSPS(unescape(nil, sps)); got != spsInterlaced {
			t.Fatalf("whole SPS: %d, want interlaced", got)
		}
		c, s := stream(livetest.H264IDRInterlaced)
		run(c, s.Frames(1)) // interlaced is known
		es := append(append([]byte{0, 0, 0, 1, 0x67}, sps...), 0, 0, 0, 1, 0x65, 0x88, 0x84)
		pcr := s.PCR()
		run(c, s.M.PES(s.Video, es, &pcr))
		if got := interlaced(c); got != [2]bool{false, false} {
			t.Fatalf("%v, want unknown (the later SPS replaces the earlier)", got)
		}
	})

	t.Run("HEVC", func(t *testing.T) {
		c, s := stream(livetest.HEVCIDR)
		s.PMT.Streams[0].Type = livetest.TypeHEVC
		run(c, s.Frames(2))
		if got := interlaced(c); got != [2]bool{false, false} {
			t.Fatalf("%v, want unknown", got)
		}
	})
}
