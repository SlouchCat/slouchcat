package mpegts

import (
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts/mpegtstest"
)

// Fuzz targets of the TS reader (security 6.4 point 3, AK-L-254). The seeds are streams of the
// own generator, no files of others, kept small (a few frames with short pictures): the fuzzer
// minimizes every new input, and large ones stall it. CI runs each for a fixed time; locally:
// go test ./internal/live/mpegts -run '^$' -fuzz '^FuzzAnalyzer$' -fuzztime 60s -fuzzminimizetime 10s

func seedStreams() [][]byte {
	var out [][]byte
	for _, c := range []mpegtstest.Config{
		{},
		{Video: mpegtstest.HEVC, OpenGOP: true, Interlaced: true},
		{Video: mpegtstest.MPEG2, Width: 720, Height: 576, Interlaced: true, OpenGOP: true},
		{Video: mpegtstest.None},
		{OpenGOP: true, NoRAI: true, PCROnAudio: true, Audio: 2, Languages: []string{"deu", "fra"}},
		{StartPTS: 1<<33 - 9000, FPS: 50},
	} {
		c.KeyBytes, c.FrameBytes, c.AudioBytes = 500, 120, 60
		g := mpegtstest.New(c)
		out = append(out, g.Seconds(120*time.Millisecond))
	}
	return out
}

// packetsOf turns arbitrary bytes into whole packets with a sync byte each.
func packetsOf(data []byte) []byte {
	n := (len(data) + PacketSize - 1) / PacketSize * PacketSize
	b := make([]byte, n)
	copy(b, data)
	for i := 0; i < n; i += PacketSize {
		b[i] = SyncByte
	}
	return b
}

func FuzzAligner(f *testing.F) {
	for _, s := range seedStreams() {
		f.Add(s[:min(len(s), 4000)], uint16(97))
	}
	f.Add([]byte{0x47, 0x47, 0x47}, uint16(1))
	f.Fuzz(func(t *testing.T, data []byte, step uint16) {
		var a Aligner
		var out []byte
		n := int(step%1024) + 1
		for len(data) > 0 {
			k := min(n, len(data))
			out = a.Align(out, data[:k])
			data = data[k:]
			if len(a.buf) >= confirmSyncs*PacketSize {
				t.Fatalf("aligner holds %d bytes", len(a.buf))
			}
		}
		out = a.Flush(out)
		if err := CheckPackets(out); err != nil {
			t.Fatal(err)
		}
	})
}

func FuzzAnalyzer(f *testing.F) {
	for _, s := range seedStreams() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		ts := packetsOf(data)
		a := NewAnalyzer(0)
		pictures := 0
		a.OnPicture = func(p Picture) {
			pictures++
			if p.Packet < 0 || p.Packet >= a.Packets() {
				t.Fatalf("picture at packet %d of %d", p.Packet, a.Packets())
			}
		}
		sel := NewSelector(0)
		fil := NewFilter(0x101, 0x100)
		var out []byte
		for i := 0; i < len(ts); i += PacketSize {
			pkt := ts[i : i+PacketSize]
			_, _ = a.Feed(pkt)
			out = sel.Select(out[:0], pkt)
			out = fil.Filter(out, pkt)
			if err := CheckPackets(out); err != nil {
				t.Fatalf("selector or filter wrote %v", err)
			}
		}
		if tb := a.Tables(); tb != nil {
			out = StampTables(nil, tb.Packets, func(uint16) (uint8, bool) { return 3, true })
			if err := CheckPackets(out); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func FuzzSection(f *testing.F) {
	f.Add(BuildPAT(1, 0, 1, 0x1000), true)
	f.Add(buildSection(tablePMT, 1, 0, []byte{0xE1, 0, 0xF0, 0, 0x1B, 0xE1, 0, 0xF0, 0, 0x06, 0xE1, 1, 0xF0, 3, 0x59, 1, 0}), false)
	f.Fuzz(func(t *testing.T, sec []byte, pusi bool) {
		_, _ = ParsePAT(sec)
		_, _ = ParsePMT(sec)
		if out, _, ok := filterPMT(sec, map[uint16]bool{0x100: true}); ok {
			if _, err := ParsePMT(out); err != nil && !errors.Is(err, ErrTooMany) {
				t.Fatalf("filtered PMT unreadable: %v", err)
			}
		}
		var asm sectionAssembler
		for len(sec) > 0 {
			k := min(184, len(sec))
			asm.feed(sec[:k], pusi, func(s []byte) {
				if len(s) > MaxTableSection {
					t.Fatalf("section of %d bytes", len(s))
				}
			})
			sec = sec[k:]
			pusi = !pusi
		}
		if len(asm.buf) > MaxTableSection {
			t.Fatalf("assembler holds %d bytes", len(asm.buf))
		}
	})
}

func FuzzPESHeader(f *testing.F) {
	g := mpegtstest.New(mpegtstest.Config{})
	f.Add(g.VideoPES(false)[:40])
	f.Add([]byte{0, 0, 1, 0xC0, 0, 20, 0x80, 0x80, 5, 0x21, 0, 1, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := ParsePESHeader(b)
		if err == nil && h.HeaderLength > len(b) {
			t.Fatalf("header of %d bytes in %d", h.HeaderLength, len(b))
		}
	})
}

func FuzzPicture(f *testing.F) {
	for _, c := range []string{mpegtstest.H264, mpegtstest.HEVC, mpegtstest.MPEG2} {
		g := mpegtstest.New(mpegtstest.Config{Video: c, KeyBytes: 64, OpenGOP: c == mpegtstest.H264})
		f.Add(g.VideoPES(true), uint8(len(c)), uint16(33))
	}
	f.Fuzz(func(t *testing.T, pes []byte, codec uint8, split uint16) {
		codecs := []string{CodecH264, CodecHEVC, CodecMPEG2Video, CodecMPEG1Video}
		s := newScanner(codecs[int(codec)%len(codecs)], codec&0x80 != 0)
		n := 0
		emit := func(Picture) { n++ }
		s.start(0, codec&0x40 != 0, emit)
		k := min(int(split)%(len(pes)+1), len(pes))
		s.feed(pes[:k], emit)
		s.feed(pes[k:], emit)
		s.start(1, false, emit)
		if n > 1 {
			t.Fatalf("%d decisions for one picture", n)
		}
		if len(s.collect) > MaxParameterSet || len(s.spsNAL) > MaxParameterSet || len(s.hdr) > MaxPESHeader {
			t.Fatal("scanner keeps more than its limits")
		}
		_, _ = ParseH264SPS(pes)
		_, _ = ParseHEVCSPS(pes)
		if len(pes) > 4 {
			_, _ = ParseMPEG2Sequence(CodecMPEG2Video, pes[:4], pes[4:])
		}
		_ = seiHasRecoveryPoint(pes)
		_ = h264IntraSlice(pes)
	})
}
