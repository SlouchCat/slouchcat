package ts

import (
	"bytes"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// rapStream is a program with a video PID 0x100 of type typ and an audio PID 0x101.
type rapStream struct {
	m   *livetest.Muxer
	typ uint8
}

func newRAPStream(typ uint8) *rapStream { return &rapStream{m: livetest.NewMuxer(), typ: typ} }

func (s *rapStream) tables() []byte {
	pmt := livetest.PMT{Program: 1, PCRPID: 0x100, Streams: []livetest.ES{{PID: 0x100, Type: s.typ}, {PID: 0x101, Type: livetest.TypeAAC}}}
	return append(s.m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000}), s.m.PMTPackets(0x1000, pmt)...)
}

// pes returns the packets of one picture of kind f with size filler bytes in front of it.
func (s *rapStream) pes(f livetest.Frame, filler, size int) [][]byte {
	es := append(bytes.Repeat([]byte{0xAA}, filler), livetest.Picture(f, size)...)
	return packets(s.m.PES(0x100, es, nil))
}

func join(ps ...[][]byte) []byte {
	var out []byte
	for _, p := range ps {
		for _, x := range p {
			out = append(out, x...)
		}
	}
	return out
}

// without returns ps without the packets at the indexes drop (lost upstream).
func without(ps [][]byte, drop ...int) [][]byte {
	var out [][]byte
	for i, p := range ps {
		lost := false
		for _, d := range drop {
			lost = lost || d == i
		}
		if !lost {
			out = append(out, p)
		}
	}
	return out
}

// rapEnd is one end of an access unit: the packet it was reported on and the access point it
// names, both as packet indexes (every packet of these streams passes).
type rapEnd struct {
	at, rap int
	end     RAPEnd
}

func ends(rs []Result) (raps []int, out []rapEnd) {
	for i, r := range rs {
		if !r.Pass() {
			panic("a packet of the test stream was dropped")
		}
		if r.RAPEnd != RAPEndNone {
			out = append(out, rapEnd{at: i, rap: i - int(r.RAPEndBack), end: r.RAPEnd})
		}
		if r.RAP != RAPNone {
			raps = append(raps, i-int(r.RAPBack))
		}
	}
	return raps, out
}

// TestCheckerRAPEnd: the access unit of an access point ends at the first packet of the next video
// PES, damaged when packets of the video PID were lost in it (also its tail, seen on that first
// packet), intact otherwise; a gap before the decision leaves no access point, one after the unit
// or on the audio PID damages none, and a repeated packet is no gap.
func TestCheckerRAPEnd(t *testing.T) {
	kinds := []struct {
		name  string
		typ   uint8
		frame livetest.Frame
		next  livetest.Frame // a picture that is no access point
	}{
		{"H.264 IDR", livetest.TypeH264, livetest.H264IDR, livetest.H264P},
		{"H.264 recovery", livetest.TypeH264, livetest.H264Recovery, livetest.H264P},
		{"H.264 intra", livetest.TypeH264, livetest.H264Intra, livetest.H264P},
		{"HEVC IDR", livetest.TypeHEVC, livetest.HEVCIDR, livetest.HEVCTrail},
		{"HEVC CRA", livetest.TypeHEVC, livetest.HEVCCRA, livetest.HEVCTrail},
		{"MPEG-2 sequence", livetest.TypeMPEG2Video, livetest.MPEG2SeqI, livetest.MPEG2P},
	}
	for _, k := range kinds {
		t.Run(k.name, func(t *testing.T) {
			// The tables are packets 0 and 1, so the access point is packet 2.
			t.Run("gap inside after the decision", func(t *testing.T) {
				s := newRAPStream(k.typ)
				rap := s.pes(k.frame, 0, 2000) // about 11 packets
				b := join([][]byte{s.tables()}, without(rap, 4), s.pes(k.next, 0, 400))
				c := NewChecker()
				_, rs := run(c, b)
				raps, es := ends(rs)
				if len(raps) != 1 || raps[0] != 2 {
					t.Fatalf("access points %v, want [2]", raps)
				}
				// Packet 4 of the PES (6 of the stream) was lost: the gap shows on the next one,
				// which takes its place at 6.
				if len(es) != 1 || es[0] != (rapEnd{at: 6, rap: 2, end: RAPEndDamaged}) {
					t.Fatalf("ends %+v, want damaged at 6 for 2", es)
				}
				if c.VideoGaps() != 1 {
					t.Fatalf("%d video gaps, want 1", c.VideoGaps())
				}
			})
			t.Run("tail lost, seen on the next PES", func(t *testing.T) {
				s := newRAPStream(k.typ)
				rap := s.pes(k.frame, 0, 2000)
				// The next picture is an access point again: its first packet ends the damaged
				// unit and starts a new access point.
				b := join([][]byte{s.tables()}, without(rap, len(rap)-1), s.pes(k.frame, 0, 400), s.pes(k.next, 0, 400))
				_, rs := run(NewChecker(), b)
				raps, es := ends(rs)
				second := 2 + len(rap) - 1
				if len(raps) != 2 || raps[0] != 2 || raps[1] != second {
					t.Fatalf("access points %v, want [2 %d]", raps, second)
				}
				want := []rapEnd{{at: second, rap: 2, end: RAPEndDamaged}}
				if len(es) < 1 || es[0] != want[0] {
					t.Fatalf("ends %+v, want first %+v", es, want[0])
				}
				if len(es) != 2 || es[1].rap != second || es[1].end != RAPEndIntact {
					t.Fatalf("ends %+v, want the second access point intact", es)
				}
			})
			t.Run("gap in the next unit", func(t *testing.T) {
				s := newRAPStream(k.typ)
				rap := s.pes(k.frame, 0, 2000)
				next := s.pes(k.next, 0, 1000)
				b := join([][]byte{s.tables()}, rap, without(next, 2), s.pes(k.next, 0, 400))
				_, rs := run(NewChecker(), b)
				_, es := ends(rs)
				if len(es) != 1 || es[0] != (rapEnd{at: 2 + len(rap), rap: 2, end: RAPEndIntact}) {
					t.Fatalf("ends %+v, want intact at %d", es, 2+len(rap))
				}
			})
			t.Run("gap on the audio PID", func(t *testing.T) {
				s := newRAPStream(k.typ)
				rap := s.pes(k.frame, 0, 2000)
				audio := packets(s.m.AudioPES(0x101, []byte{1, 2, 3}))
				s.m.SkipCC(0x101)
				audio = append(audio, packets(s.m.AudioPES(0x101, []byte{4, 5, 6}))...)
				// The audio, with its gap, sits inside the access unit.
				b := join([][]byte{s.tables()}, rap[:3], audio, rap[3:], s.pes(k.next, 0, 400))
				_, rs := run(NewChecker(), b)
				_, es := ends(rs)
				if len(es) != 1 || es[0].end != RAPEndIntact {
					t.Fatalf("ends %+v, want one intact", es)
				}
			})
			t.Run("repeated packet", func(t *testing.T) {
				s := newRAPStream(k.typ)
				rap := s.pes(k.frame, 0, 2000)
				dup := append(append(append([][]byte{}, rap[:4]...), rap[3]), rap[4:]...)
				b := join([][]byte{s.tables()}, dup, s.pes(k.next, 0, 400))
				c := NewChecker()
				_, rs := run(c, b)
				_, es := ends(rs)
				if len(es) != 1 || es[0].end != RAPEndIntact || c.VideoGaps() != 0 {
					t.Fatalf("ends %+v, %d video gaps; want one intact, none", es, c.VideoGaps())
				}
			})
		})
	}
	t.Run("gap before the decision", func(t *testing.T) {
		s := newRAPStream(livetest.TypeH264)
		// 300 filler bytes put the slice header into the second packet; the first is kept and the
		// second lost, so the scanner stops before it decides.
		rap := s.pes(livetest.H264IDR, 300, 2000)
		b := join([][]byte{s.tables()}, without(rap, 1), s.pes(livetest.H264P, 0, 400))
		_, rs := run(NewChecker(), b)
		raps, es := ends(rs)
		if len(raps) != 0 || len(es) != 0 {
			t.Fatalf("access points %v, ends %+v; want none", raps, es)
		}
	})
}
