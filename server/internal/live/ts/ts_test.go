package ts

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// packets cuts b into packets (b is grid-aligned).
func packets(b []byte) [][]byte {
	var out [][]byte
	for i := 0; i+PacketSize <= len(b); i += PacketSize {
		out = append(out, b[i:i+PacketSize])
	}
	return out
}

// run feeds every packet of b to c and returns the passed bytes and the results.
func run(c *Checker, b []byte) ([]byte, []Result) {
	var out []byte
	var rs []Result
	for _, p := range packets(b) {
		r := c.Feed(p)
		rs = append(rs, r)
		if r.Pass() {
			out = append(out, p...)
		}
	}
	return out, rs
}

func TestAlignerLocksOnThreeSyncs(t *testing.T) {
	s := livetest.NewStream()
	stream := s.Frames(5)
	cases := []struct {
		name    string
		in      []byte
		want    []byte
		wantErr error
	}{
		{"clean", stream, stream, nil},
		{"garbage before the grid", append([]byte("GGG garbage with G\x47 inside"), stream...), stream, nil},
		{"html", bytes.Repeat([]byte("<html><body>GGGG</body></html>\n"), 4000), nil, ErrNotMPEGTS},
		{"json", bytes.Repeat([]byte(`{"G":"G","x":[1,2,3]}`), 4000), nil, ErrNotMPEGTS},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, chunk := range []int{1, 7, 188, 1000, 1 << 20} {
				var a Aligner
				var got []byte
				var err error
				for i := 0; i < len(tc.in) && err == nil; i += chunk {
					err = a.Feed(tc.in[i:min(i+chunk, len(tc.in))], func(p []byte) { got = append(got, p...) })
				}
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("chunk %d: err %v, want %v", chunk, err, tc.wantErr)
				}
				if tc.wantErr == nil && !bytes.Equal(got, tc.want) {
					t.Fatalf("chunk %d: got %d bytes, want %d", chunk, len(got), len(tc.want))
				}
			}
		})
	}
}

func TestAlignerRelocksAfterLostSync(t *testing.T) {
	s := livetest.NewStream()
	a1, a2 := s.Frames(3), s.Frames(3)
	in := append(append(append([]byte{}, a1...), []byte{0x00, 0x47, 0x11}...), a2...)
	var a Aligner
	var got []byte
	if err := a.Feed(in, func(p []byte) { got = append(got, p...) }); err != nil {
		t.Fatal(err)
	}
	if want := append(append([]byte{}, a1...), a2...); !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes, want %d", len(got), len(want))
	}
}

// TestCheckerDropsBrokenAndMarksEncrypted is the table test of K31-S-14: broken packets never pass,
// encrypted programs are marked, nothing panics.
func TestCheckerDropsBrokenAndMarksEncrypted(t *testing.T) {
	good := func() (*livetest.Stream, []byte) {
		s := livetest.NewStream()
		return s, s.Frames(2)
	}
	mutate := func(f func(p []byte)) []byte {
		_, b := good()
		p := append([]byte(nil), b[len(b)-PacketSize:]...)
		f(p)
		return p
	}
	cases := []struct {
		name      string
		pkt       func() []byte
		drop      Drop
		encrypted bool
	}{
		{"wrong sync byte", func() []byte { return mutate(func(p []byte) { p[0] = 0x48 }) }, DropBroken, false},
		{"reserved adaptation field control", func() []byte {
			return mutate(func(p []byte) { p[3] &^= 0x30 })
		}, DropBroken, false},
		{"adaptation field longer than the packet", func() []byte {
			return mutate(func(p []byte) { p[3] |= 0x30; p[4] = 184 })
		}, DropBroken, false},
		{"adaptation-only field too short", func() []byte {
			return mutate(func(p []byte) { p[3] = p[3]&0xCF | 0x20; p[4] = 100 })
		}, DropBroken, false},
		{"PCR flag in a too short field", func() []byte {
			return mutate(func(p []byte) { p[3] |= 0x30; p[4] = 3; p[5] = 0x10 })
		}, DropBroken, false},
		{"transport error", func() []byte { return mutate(func(p []byte) { p[1] |= 0x80 }) }, DropTransportError, false},
		{"stuffing", livetest.Null, DropNull, false},
		{"unknown PID", func() []byte { return mutate(func(p []byte) { p[1], p[2] = p[1]&0xE0|0x02, 0x22 }) }, DropOtherPID, false},
		{"scrambled payload", func() []byte {
			_, b := good()
			return livetest.Scrambled(b[len(b)-PacketSize:])
		}, DropScrambled, true},
		{"scrambled PAT", func() []byte {
			return livetest.Scrambled(livetest.NewMuxer().PAT(livetest.Program{Number: 1, PMTPID: 0x1000}))
		}, DropBroken, false},
		{"pointer field beyond the payload", func() []byte {
			p := livetest.NewMuxer().PAT(livetest.Program{Number: 1, PMTPID: 0x1000})
			p[4] = 200
			return p
		}, DropBroken, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewChecker()
			_, b := good()
			if _, rs := run(c, b); rs[0].Drop != DropNone {
				t.Fatalf("setup: first packet dropped: %v", rs[0].Drop)
			}
			r := c.Feed(tc.pkt())
			if r.Drop != tc.drop || r.Encrypted != tc.encrypted {
				t.Fatalf("got drop %v encrypted %v, want %v %v", r.Drop, r.Encrypted, tc.drop, tc.encrypted)
			}
		})
	}
}

func TestCheckerMarksCADescriptor(t *testing.T) {
	for _, tc := range []struct {
		name string
		pmt  func(*livetest.PMT)
	}{
		{"on the program", func(p *livetest.PMT) { p.CA = true }},
		{"on a stream", func(p *livetest.PMT) { p.Streams[1].CA = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := livetest.NewStream()
			tc.pmt(&s.PMT)
			c := NewChecker()
			_, rs := run(c, s.Frames(1))
			if !rs[len(rs)-1].Encrypted {
				t.Fatal("CA descriptor not marked")
			}
		})
	}
}

// TestCheckerNeverPanics feeds garbage of every kind on the program's PIDs.
func TestCheckerNeverPanics(t *testing.T) {
	s := livetest.NewStream()
	c := NewChecker()
	run(c, s.Frames(2))
	seed := uint32(1)
	for range 20000 {
		p := make([]byte, PacketSize)
		for i := range p {
			seed = seed*1664525 + 1013904223
			p[i] = byte(seed >> 24)
		}
		p[0] = SyncByte
		pids := []uint16{0, 0x1000, livetest.VideoPID, livetest.AudioPID}
		pid := pids[int(seed)%len(pids)]
		p[1] = p[1]&0xE0 | byte(pid>>8)
		p[2] = byte(pid)
		c.Feed(p)
	}
}

func TestCheckerPassesOnlyTheFirstProgram(t *testing.T) {
	m := livetest.NewMuxer()
	var b []byte
	b = append(b, m.PAT(livetest.Program{Number: 0, PMTPID: 0x10}, livetest.Program{Number: 7, PMTPID: 0x200}, livetest.Program{Number: 8, PMTPID: 0x300})...)
	b = append(b, m.PMTPackets(0x200, livetest.PMT{Program: 7, PCRPID: 0x210, Streams: []livetest.ES{{PID: 0x210, Type: livetest.TypeH264}}})...)
	b = append(b, m.PMTPackets(0x300, livetest.PMT{Program: 8, PCRPID: 0x310, Streams: []livetest.ES{{PID: 0x310, Type: livetest.TypeH264}}})...)
	pcr := uint64(0)
	b = append(b, m.PES(0x210, livetest.Picture(livetest.H264IDR, 10), &pcr)...)
	b = append(b, m.PES(0x310, livetest.Picture(livetest.H264IDR, 10), &pcr)...)
	b = append(b, livetest.Null()...)
	c := NewChecker()
	_, rs := run(c, b)
	want := []Drop{DropNone, DropNone, DropOtherPID, DropNone, DropOtherPID, DropNull}
	for i, r := range rs {
		if r.Drop != want[i] {
			t.Fatalf("packet %d: drop %v, want %v", i, r.Drop, want[i])
		}
	}
	if rs[3].RAP != RAPIDR || !rs[3].HasPCR {
		t.Fatalf("program packet: RAP %v PCR %v", rs[3].RAP, rs[3].HasPCR)
	}
	if !rs[1].TablesChanged || len(c.Tables()) != 2*PacketSize {
		t.Fatalf("tables: changed %v, %d bytes", rs[1].TablesChanged, len(c.Tables()))
	}
}

// TestCheckerRandomAccessPoints: IDR, recovery point and I picture alone are access points;
// repeated parameter sets and P pictures are not (5.4).
func TestCheckerRandomAccessPoints(t *testing.T) {
	cases := []struct {
		name  string
		typ   uint8
		frame livetest.Frame
		want  RAP
	}{
		{"H.264 IDR", livetest.TypeH264, livetest.H264IDR, RAPIDR},
		{"H.264 I with recovery point", livetest.TypeH264, livetest.H264Recovery, RAPRecovery},
		{"H.264 I alone", livetest.TypeH264, livetest.H264Intra, RAPIntra},
		{"H.264 I with escaped header", livetest.TypeH264, livetest.H264EscapedIntra, RAPIntra},
		{"H.264 P", livetest.TypeH264, livetest.H264P, RAPNone},
		{"H.264 parameter sets alone", livetest.TypeH264, livetest.H264ParamSets, RAPNone},
		{"HEVC IDR", livetest.TypeHEVC, livetest.HEVCIDR, RAPIDR},
		{"HEVC CRA", livetest.TypeHEVC, livetest.HEVCCRA, RAPIRAP},
		{"HEVC trailing", livetest.TypeHEVC, livetest.HEVCTrail, RAPNone},
		{"HEVC parameter sets alone", livetest.TypeHEVC, livetest.HEVCParamSets, RAPNone},
		{"MPEG-2 sequence and I", livetest.TypeMPEG2Video, livetest.MPEG2SeqI, RAPSequence},
		{"MPEG-2 I without sequence header", livetest.TypeMPEG2Video, livetest.MPEG2I, RAPNone},
		{"MPEG-2 P", livetest.TypeMPEG2Video, livetest.MPEG2P, RAPNone},
	}
	for _, tc := range cases {
		for _, size := range []int{0, 170, 600} { // the picture header in the first packet or across two
			t.Run(fmt.Sprintf("%s/%d", tc.name, size), func(t *testing.T) {
				m := livetest.NewMuxer()
				pmt := livetest.PMT{Program: 1, PCRPID: 0x100, Streams: []livetest.ES{{PID: 0x100, Type: tc.typ}}}
				b := append(m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000}), m.PMTPackets(0x1000, pmt)...)
				// size filler bytes in front of the picture move its headers into later packets.
				es := append(bytes.Repeat([]byte{0xAA}, size), livetest.Picture(tc.frame, 400)...)
				b = append(b, m.PES(0x100, es, nil)...)
				_, rs := run(NewChecker(), b)
				got, at := RAPNone, uint64(0)
				for i, r := range rs {
					if r.RAP != RAPNone {
						got, at = r.RAP, uint64(i)-r.RAPBack
					}
				}
				if got != tc.want {
					t.Fatalf("RAP %v, want %v", got, tc.want)
				}
				// The access point is the first packet of the PES (packet 2, after PAT and PMT).
				if got != RAPNone && at != 2 {
					t.Fatalf("RAP points at packet %d, want 2", at)
				}
			})
		}
	}
}

// TestCheckerRAPBackAcrossPackets: a picture whose slice header is in the second packet of the PES
// is decided there and points back one passed packet, audio between them counted.
func TestCheckerRAPBackAcrossPackets(t *testing.T) {
	m := livetest.NewMuxer()
	pmt := livetest.PMT{Program: 1, PCRPID: 0x100, Streams: []livetest.ES{{PID: 0x100, Type: livetest.TypeH264}, {PID: 0x101, Type: livetest.TypeAAC}}}
	b := append(m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000}), m.PMTPackets(0x1000, pmt)...)
	es := append(bytes.Repeat([]byte{0xAA}, 300), livetest.Picture(livetest.H264IDR, 10)...)
	video := m.PES(0x100, es, nil)
	b = append(b, video[:PacketSize]...)
	b = append(b, m.AudioPES(0x101, []byte{1, 2, 3})...)
	b = append(b, video[PacketSize:]...)
	_, rs := run(NewChecker(), b)
	for i, r := range rs {
		if r.RAP != RAPNone {
			if i != 4 || r.RAPBack != 2 {
				t.Fatalf("RAP at packet %d back %d, want packet 4 back 2", i, r.RAPBack)
			}
			return
		}
	}
	t.Fatal("no RAP")
}

// TestCheckerFormatChange: another PID or another type is a format change, a new PMT version of the
// same streams is not (5.7).
func TestCheckerFormatChange(t *testing.T) {
	base := func() livetest.PMT {
		return livetest.PMT{Program: 1, PCRPID: 0x100, Streams: []livetest.ES{{PID: 0x100, Type: livetest.TypeH264}, {PID: 0x101, Type: livetest.TypeAAC}}}
	}
	cases := []struct {
		name string
		next func(livetest.PMT) livetest.PMT
		want bool
	}{
		{"same", func(p livetest.PMT) livetest.PMT { return p }, false},
		{"new version only", func(p livetest.PMT) livetest.PMT { p.Version = 3; return p }, false},
		{"other video PID", func(p livetest.PMT) livetest.PMT {
			p.Streams = []livetest.ES{{PID: 0x110, Type: livetest.TypeH264}, {PID: 0x101, Type: livetest.TypeAAC}}
			return p
		}, true},
		{"other video type", func(p livetest.PMT) livetest.PMT {
			p.Streams = []livetest.ES{{PID: 0x100, Type: livetest.TypeHEVC}, {PID: 0x101, Type: livetest.TypeAAC}}
			p.Version = 1
			return p
		}, true},
		{"audio stream added", func(p livetest.PMT) livetest.PMT {
			p.Streams = append(p.Streams, livetest.ES{PID: 0x102, Type: livetest.TypeAAC})
			return p
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := livetest.NewMuxer()
			c := NewChecker()
			run(c, append(m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000}), m.PMTPackets(0x1000, base())...))
			_, rs := run(c, m.PMTPackets(0x1000, tc.next(base())))
			if rs[0].FormatChange != tc.want {
				t.Fatalf("FormatChange %v, want %v", rs[0].FormatChange, tc.want)
			}
		})
	}
}

func TestCheckerRejectsBadCRC(t *testing.T) {
	m := livetest.NewMuxer()
	pat := m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000})
	pat[4+1+15] ^= 0xFF // last CRC byte: header, pointer field, 16-byte section
	c := NewChecker()
	run(c, pat)
	if c.pmtPID != 0 {
		t.Fatal("PAT with a bad CRC was used")
	}
}

func TestCheckerMarksGap(t *testing.T) {
	s := livetest.NewStream()
	c := NewChecker()
	run(c, s.Frames(1))
	s.M.SkipCC(livetest.AudioPID)
	_, rs := run(c, s.Frames(1))
	gaps := 0
	for _, r := range rs {
		if r.Gap {
			gaps++
		}
	}
	if gaps != 1 {
		t.Fatalf("%d gaps, want 1", gaps)
	}
}

func TestPCRDelta(t *testing.T) {
	const wrap = (1 << 33) * 300
	cases := []struct {
		name      string
		prev, cur uint64
		want      time.Duration
	}{
		{"forward", 0, 27_000_000, time.Second},
		{"backward", 27_000_000, 0, -time.Second},
		{"overflow of 2^33 is no jump", wrap - 13_500_000, 13_500_000, time.Second},
		{"backward over the wrap", 13_500_000, wrap - 13_500_000, -time.Second},
		{"40 ms", 1_000_000, 1_000_000 + 1_080_000, 40 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := PCRDelta(tc.prev, tc.cur); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParsePacketPCR(t *testing.T) {
	m := livetest.NewMuxer()
	for _, pcr := range []uint64{0, 1, 299, 300, 27_000_000 * 3600, (1<<33)*300 - 1} {
		p, err := ParsePacket(m.PCRPacket(0x100, pcr))
		if err != nil || !p.HasPCR || p.PCR != pcr {
			t.Fatalf("pcr %d: got %d %v %v", pcr, p.PCR, p.HasPCR, err)
		}
	}
}

func TestNullPacketIsValidStuffing(t *testing.T) {
	n := NullPacket()
	p, err := ParsePacket(n[:])
	if err != nil || p.PID != NullPID {
		t.Fatalf("%v %v", p.PID, err)
	}
	if r := NewChecker().Feed(n[:]); r.Drop != DropNull {
		t.Fatalf("drop %v", r.Drop)
	}
}

// TestCheckerStream: a clean synthetic channel passes whole, with one access point per GOP.
func TestCheckerStream(t *testing.T) {
	s := livetest.NewStream()
	in := s.Frames(3 * s.GOP)
	out, rs := run(NewChecker(), in)
	if !bytes.Equal(out, in) {
		t.Fatalf("passed %d of %d bytes", len(out), len(in))
	}
	raps, pcrs := 0, 0
	for _, r := range rs {
		if r.RAP == RAPIDR {
			raps++
		}
		if r.HasPCR {
			pcrs++
		}
	}
	if raps != 3 || pcrs != 3*s.GOP {
		t.Fatalf("%d access points, %d PCRs", raps, pcrs)
	}
}

// TestPATOnlyFirstSection (review finding 15): only a PAT section with section_number 0 is taken.
func TestPATOnlyFirstSection(t *testing.T) {
	pkt := livetest.NewMuxer().PAT(livetest.Program{Number: 1, PMTPID: 0x1000})
	n := 3 + (int(pkt[6]&0x0F)<<8 | int(pkt[7]))
	sec := append([]byte{}, pkt[5:5+n]...)
	if _, pid, ok := parsePAT(sec); !ok || pid != 0x1000 {
		t.Fatalf("section 0: %#x %v", pid, ok)
	}
	sec[6] = 1
	crc := livetest.CRC32(sec[:n-4])
	sec[n-4], sec[n-3], sec[n-2], sec[n-1] = byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc)
	if _, _, ok := parsePAT(sec); ok {
		t.Fatal("a PAT with section_number 1 was taken")
	}
}

// TestFormatsFromPMT: the formats of the program (plan B.23) follow from the stream types of its
// PMT, AC-3 and E-AC-3 of DVB from their descriptors on private data; the picture comes first,
// each format once, unknown streams are left out, and nothing before the PMT.
func TestFormatsFromPMT(t *testing.T) {
	es := func(pid uint16, typ uint8, desc ...byte) livetest.ES {
		return livetest.ES{PID: pid, Type: typ, Desc: desc}
	}
	for _, tc := range []struct {
		name    string
		streams []livetest.ES
		want    string
	}{
		{"h264 aac", []livetest.ES{es(0x100, livetest.TypeH264), es(0x101, livetest.TypeAAC)}, "h264,aac"},
		{"sound before picture", []livetest.ES{es(0x101, livetest.TypeMP2), es(0x100, livetest.TypeMPEG2Video)}, "mpeg2,mp2"},
		{"atsc ac3 and two mp2", []livetest.ES{es(0x100, livetest.TypeHEVC), es(0x101, livetest.TypeAC3),
			es(0x102, livetest.TypeMP2), es(0x103, livetest.TypeMP2)}, "hevc,ac3,mp2"},
		{"dvb ac3 and eac3", []livetest.ES{es(0x100, livetest.TypeH264), es(0x101, livetest.TypePrivate, 0x6A, 1, 0),
			es(0x102, livetest.TypePrivate, 0x7A, 1, 0)}, "h264,ac3,eac3"},
		{"teletext only", []livetest.ES{es(0x100, livetest.TypeH264), es(0x105, livetest.TypePrivate, 0x56, 0)}, "h264"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := livetest.NewMuxer()
			c := NewChecker()
			if c.Formats() != nil {
				t.Fatal("formats before the PMT")
			}
			pmt := livetest.PMT{Program: 1, PCRPID: 0x100, Streams: tc.streams}
			_, rs := run(c, append(m.PAT(livetest.Program{Number: 1, PMTPID: 0x1000}), m.PMTPackets(0x1000, pmt)...))
			if !rs[len(rs)-1].TablesChanged {
				t.Fatal("no table change")
			}
			if got := fmt.Sprint(c.Formats()); got != "["+strings.ReplaceAll(tc.want, ",", " ")+"]" {
				t.Fatalf("formats %s, want %s", got, tc.want)
			}
		})
	}
}
