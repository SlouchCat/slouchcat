package transcode

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// The anchor reads bytes of a provider: these tests feed it valid starts, garbage, cut and
// scrambled packets, PES without a timestamp and the wrong PID. It never panics, never changes its
// input, and finds a picture's time only where one is.

// pesHeader is a PES header of stream id with the flags' timestamps (pts, dts < 0: absent).
func pesHeader(id byte, pts, dts int64) []byte {
	ts := func(prefix byte, t int64) []byte {
		return []byte{prefix<<4 | byte(t>>29&0x0E) | 1, byte(t >> 22), byte(t>>14&0xFE) | 1, byte(t >> 7), byte(t<<1) | 1}
	}
	switch {
	case pts < 0:
		return []byte{0, 0, 1, id, 0, 0, 0x80, 0x00, 0}
	case dts < 0:
		return append([]byte{0, 0, 1, id, 0, 0, 0x80, 0x80, 5}, ts(0b0010, pts)...)
	}
	return append(append([]byte{0, 0, 1, id, 0, 0, 0x80, 0xC0, 10}, ts(0b0011, pts)...), ts(0b0001, dts)...)
}

// muxPES returns the packets of a PES with the header hdr and payload size n on pid.
func muxPES(m *livetest.Muxer, pid uint16, hdr []byte, n int) []byte {
	// livetest's PES adds a header without timestamps: build the packets with ours instead, by
	// handing PES a payload that starts after its 9-byte header and patching that header.
	pkts := m.PES(pid, append(hdr[9:], bytes.Repeat([]byte{0xAB}, n)...), nil)
	// The first packet's payload begins with livetest's header; put ours in its place.
	start := payloadStart(pkts[:188])
	copy(pkts[start:start+9], hdr[:9])
	return pkts
}

// payloadStart is where the payload of a packet begins.
func payloadStart(p []byte) int {
	if p[3]&0x20 != 0 {
		return 5 + int(p[4])
	}
	return 4
}

const (
	videoPID = livetest.VideoPID
	audioPID = livetest.AudioPID
)

// start builds tables, a sound PES with audioPTS (< 0: none) and the picture's PES.
func start(audioPTS, pts, dts int64) []byte {
	s := livetest.NewStream()
	out := s.Tables()
	if audioPTS >= 0 {
		out = append(out, muxPES(s.M, audioPID, pesHeader(0xC0, audioPTS, -1), 400)...)
	}
	out = append(out, muxPES(s.M, videoPID, pesHeader(0xE0, pts, dts), 3000)...)
	return append(out, muxPES(s.M, audioPID, pesHeader(0xC0, max(audioPTS, 0)+1920, -1), 400)...)
}

func TestReadAnchor(t *testing.T) {
	const second = ptsHz
	cases := []struct {
		name    string
		data    []byte
		pts     int64
		wantErr bool
	}{
		{"picture with PTS and DTS", start(-1, 10*second, 10*second-3600), 10 * second, false},
		{"sound leads the picture", start(10*second-24000, 10*second, 10*second-3600), 10 * second, false},
		{"picture with PTS only", start(-1, 5*second, -1), 5 * second, false},
		// From 60 s before the wrap point on ffmpeg counts negative: the anchor follows it.
		{"in the last minute before the wrap", start(-1, ptsWrap-2*second, -1), -2 * second, false},
		{"sound before the wrap point, picture after it", start(ptsWrap-second/2, second/4, -1), second / 4, false},
		{"long before the wrap", start(-1, ptsWrap-120*second, -1), ptsWrap - 120*second, false},
		{"picture without PTS", start(-1, -1, -1), 0, true},
		{"no tables", start(-1, 10*second, -1)[2*188:], 0, true},
		{"empty", nil, 0, true},
		{"garbage", bytes.Repeat([]byte{0x47, 0xFF, 0x00, 0x12}, 4096), 0, true},
		{"picture's packet cut", start(-1, 10*second, -1)[:2*188+10], 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := bytes.Clone(c.data)
			a, err := readAnchor(in)
			if !bytes.Equal(in, c.data) {
				t.Fatal("readAnchor changed its input")
			}
			if c.wantErr {
				if !errors.Is(err, errNoAnchor) {
					t.Fatalf("got %+v, %v; want errNoAnchor", a, err)
				}
				return
			}
			if err != nil || a.pts != c.pts || a.video != videoPID {
				t.Fatalf("got %+v, %v; want PTS %d on PID %d", a, err, c.pts, videoPID)
			}
			if es, ok := a.audio(audioPID); !ok || es.PID != audioPID {
				t.Errorf("sound %+v %v", es, ok)
			}
		})
	}
}

// TestReadAnchorSkipsBrokenPackets: a scrambled picture, a packet of a PID the tables do not name
// and a lost sync byte before the real picture are skipped; the anchor is the real picture's.
func TestReadAnchorSkipsBrokenPackets(t *testing.T) {
	s := livetest.NewStream()
	data := s.Tables()
	data = append(data, livetest.Scrambled(muxPES(s.M, videoPID, pesHeader(0xE0, 1*ptsHz, -1), 300))...)
	data = append(data, muxPES(s.M, 0x777, pesHeader(0xE0, 2*ptsHz, -1), 300)...)
	lost := muxPES(s.M, videoPID, pesHeader(0xE0, 3*ptsHz, -1), 100)
	lost[0] = 0x00
	data = append(data, lost...)
	data = append(data, muxPES(s.M, videoPID, pesHeader(0xE0, 4*ptsHz, -1), 300)...)
	a, err := readAnchor(data)
	if err != nil || a.pts != 4*ptsHz {
		t.Fatalf("got %+v, %v; want the picture at 4 s", a, err)
	}
}

// TestReadAnchorHeaderAcrossPackets: a PES header split over two packets is put together.
func TestReadAnchorHeaderAcrossPackets(t *testing.T) {
	s := livetest.NewStream()
	data := s.Tables()
	hdr := pesHeader(0xE0, 7*ptsHz, 7*ptsHz-3600)
	// A first packet whose adaptation field leaves room for 12 bytes of payload: the header's
	// DTS goes on in the next packet.
	p := make([]byte, 188)
	p[0], p[1], p[2], p[3] = 0x47, 0x40|byte(videoPID>>8), byte(videoPID&0xFF), 0x30
	p[4] = 188 - 5 - 12
	p[5] = 0
	for i := 6; i < 5+int(p[4]); i++ {
		p[i] = 0xFF
	}
	copy(p[188-12:], hdr[:12])
	q := make([]byte, 188)
	q[0], q[1], q[2], q[3] = 0x47, byte(videoPID>>8), byte(videoPID&0xFF), 0x11
	copy(q[4:], hdr[12:])
	data = append(append(data, p...), q...)
	a, err := readAnchor(data)
	if err != nil || a.pts != 7*ptsHz {
		t.Fatalf("got %+v, %v", a, err)
	}
}

func TestPESTimes(t *testing.T) {
	for _, c := range []struct {
		name     string
		b        []byte
		has      bool
		complete bool
	}{
		{"short", []byte{0, 0, 1}, false, false},
		{"no start code", append([]byte{1}, pesHeader(0xE0, 5, -1)[1:]...), false, true},
		{"padding stream", pesHeader(0xBE, 5, -1), false, true},
		{"flags 01", func() []byte { b := pesHeader(0xE0, 5, -1); b[7] = 0x40; return b }(), false, true},
		{"header too short for the PTS", func() []byte { b := pesHeader(0xE0, 5, -1); b[8] = 4; return b }(), false, true},
		{"header too short for the DTS", func() []byte { b := pesHeader(0xE0, 5, 4); b[8] = 9; return b }(), false, true},
		{"PTS cut", pesHeader(0xE0, 5, -1)[:12], false, false},
		{"marker bit missing", func() []byte { b := pesHeader(0xE0, 5, -1); b[11] &^= 1; return b }(), false, true},
		{"PTS", pesHeader(0xE0, ptsWrap-1, -1), true, true},
		{"PTS and DTS", pesHeader(0xE0, 9000, 5400), true, true},
	} {
		got, complete := pesTimes(c.b)
		if got.hasPTS != c.has || complete != c.complete {
			t.Errorf("%s: %+v complete %v", c.name, got, complete)
		}
	}
	if got, _ := pesTimes(pesHeader(0xE0, ptsWrap-1, 5400)); got.pts != ptsWrap-1 || got.dts != 5400 {
		t.Errorf("timestamps %+v", got)
	}
}

func TestRunOffset(t *testing.T) {
	sec := sectionAnchor{pts: 100 * ptsHz, at: 60 * time.Second}
	own := recordingAnchor{pts: 104*ptsHz + 900} // 4.01 s after the section's first entry point
	// The index says 4 s: within the drift, the section's anchor holds and the run keeps the 10 ms.
	if got, want := runOffset(own, 64*time.Second, sec, true), 70*time.Second-100*time.Second; got != want {
		t.Errorf("offset %v, want %v", got, want)
	}
	// 10 s by the index: a jump of the stream's time; the run anchors on its own entry point.
	if got, want := runOffset(own, 70*time.Second, sec, true), own.offset(70*time.Second); got != want {
		t.Errorf("offset %v, want %v", got, want)
	}
	if got, want := runOffset(own, 64*time.Second, sectionAnchor{}, false), own.offset(64*time.Second); got != want {
		t.Errorf("offset %v, want %v", got, want)
	}
	// Across the wrap: the section's anchor lies 1 s before it, the run's entry point 3 s after it,
	// 4 s later by the index: the picture at 3 s lands at 4 s + timelineOffset.
	wrapSec := sectionAnchor{pts: ptsWrap - ptsHz, at: 0}
	if got, want := runOffset(recordingAnchor{pts: 3 * ptsHz}, 4*time.Second, wrapSec, true), timelineOffset+time.Second; got != want {
		t.Errorf("offset across the wrap %v, want %v", got, want)
	}
}

// FuzzReadAnchor: whatever the bytes, readAnchor and the boundary's scan (scanAnchor with after 0,
// the way of cutTime) neither panic nor change them, and an anchor they find names a picture of
// the tables.
func FuzzReadAnchor(f *testing.F) {
	f.Add(start(-1, 10*ptsHz, 10*ptsHz-3600))
	f.Add(start(ptsWrap-ptsHz/2, ptsHz/4, -1))
	f.Add(start(-1, -1, -1))
	f.Add(start(-1, 10*ptsHz, -1)[:2*188+10])
	f.Add(bytes.Repeat([]byte{0x47, 0x41, 0x00, 0x30, 0xB7}, 400))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, after := range []int{anchorAfter, 0} {
			in := bytes.Clone(data)
			a, err := scanAnchor(in, after)
			if !bytes.Equal(in, data) {
				t.Fatalf("scanAnchor(%d) changed its input", after)
			}
			if err != nil {
				if !errors.Is(err, errNoAnchor) || a.video != 0 {
					t.Fatalf("after %d: error %v with %+v", after, err, a)
				}
				continue
			}
			if es, ok := a.stream(a.video); !ok || !es.Video() {
				t.Fatalf("after %d: anchor on PID %d, not a picture of the tables %+v", after, a.video, a.streams)
			}
			if a.pts < -wrapLead || a.pts >= ptsWrap {
				t.Fatalf("after %d: PTS %d out of range", after, a.pts)
			}
		}
	})
}

// TestSPSInterlaced (H-4): the probe of a recording reads the SPS of its H.264 picture as the live
// reception does: frame_mbs_only_flag 0 is interlaced, 1 progressive, no SPS unknown (false).
func TestSPSInterlaced(t *testing.T) {
	for _, c := range []struct {
		name string
		key  livetest.Frame
		want bool
	}{
		{"interlaced", livetest.H264IDRInterlaced, true},
		{"progressive", livetest.H264IDRProgressive, false},
		{"no SPS read", livetest.H264IDR, false},
	} {
		s := livetest.NewStream()
		s.Key = c.key
		if got := spsInterlaced(s.Frames(30)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
