package ingest

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// tsPackets returns n TS packets of stuffing.
func tsPackets(n int) []byte {
	p := make([]byte, mpegts.PacketSize)
	p[0], p[1], p[2], p[3] = mpegts.SyncByte, 0x1F, 0xFF, 0x10
	return bytes.Repeat(p, n)
}

// rtpDatagram builds an RTP datagram: version 2, payload type, sequence, SSRC, csrc CSRC
// entries, an extension of ext words when ext >= 0, padding of pad bytes.
func rtpDatagram(seq uint16, ssrc uint32, csrc, ext, pad int, payload []byte) []byte {
	b := make([]byte, 12, 12+4*csrc+4+4*max(ext, 0)+len(payload)+pad)
	b[0] = 0x80 | byte(csrc&0x0F)
	b[1] = 33
	binary.BigEndian.PutUint16(b[2:], seq)
	binary.BigEndian.PutUint32(b[8:], ssrc)
	b = append(b, make([]byte, 4*csrc)...)
	if ext >= 0 {
		b[0] |= 0x10
		b = append(b, 0xBE, 0xDE, byte(ext>>8), byte(ext))
		b = append(b, make([]byte, 4*ext)...)
	}
	b = append(b, payload...)
	if pad > 0 {
		b[0] |= 0x20
		b = append(b, make([]byte, pad-1)...)
		b = append(b, byte(pad))
	}
	return b
}

// padded sets the padding flag of d and its last byte to n.
func padded(d []byte, n byte) []byte {
	d[0] |= 0x20
	d[len(d)-1] = n
	return d
}

// RTP (security 7.4): version 2 only, CSRC list, extension and padding inside the datagram,
// header at most 1 KiB, RTCP refused; the payload is what is left.
func TestParseRTP(t *testing.T) {
	ts := tsPackets(7)
	for name, c := range map[string]struct {
		b  []byte
		ok bool
	}{
		"plain":            {rtpDatagram(1, 7, 0, -1, 0, ts), true},
		"csrc":             {rtpDatagram(1, 7, 15, -1, 0, ts), true},
		"extension":        {rtpDatagram(1, 7, 2, 3, 0, ts), true},
		"padding":          {rtpDatagram(1, 7, 0, -1, 4, ts), true},
		"header 1 KiB":     {rtpDatagram(1, 7, 15, 236, 0, ts), true},  // 12+60+4+944 = 1020
		"header over 1KiB": {rtpDatagram(1, 7, 15, 238, 0, ts), false}, // 1028
		"extension beyond": {rtpDatagram(1, 7, 0, 3, 0, nil)[:20], false},
		"padding zero":     {padded(rtpDatagram(1, 7, 0, -1, 0, ts), 0), false},
		"padding beyond":   {padded(rtpDatagram(1, 7, 0, -1, 0, tsPackets(1)), 255), false},
		"short":            {make([]byte, 11), false},
		"version 1":        {append([]byte{0x40}, rtpDatagram(1, 7, 0, -1, 0, ts)[1:]...), false},
		"ts itself":        {ts, false},
		"rtcp sr":          {append([]byte{0x80, 200}, make([]byte, 26)...), false},
		"rtcp bye":         {append([]byte{0x81, 203}, make([]byte, 6)...), false},
		"over 64 KiB":      {rtpDatagram(1, 7, 0, -1, 0, make([]byte, maxDatagram)), false},
	} {
		p, ok := parseRTP(c.b)
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v", name, ok, c.ok)
			continue
		}
		if ok && !bytes.Equal(p.payload, ts) {
			t.Errorf("%s: payload of %d bytes, want the %d TS bytes", name, len(p.payload), len(ts))
		}
	}
	p, _ := parseRTP(rtpDatagram(0xABCD, 0x1234, 0, -1, 0, ts))
	if p.seq != 0xABCD || p.ssrc != 0x1234 || p.payloadType != 33 {
		t.Errorf("header %+v", p)
	}
}

// The content decides (streaming 2.3): TS packets, RTP with TS packets, nothing else.
func TestDetectDatagram(t *testing.T) {
	ts := tsPackets(7)
	for name, c := range map[string]struct {
		b    []byte
		want Format
	}{
		"ts":                  {ts, FormatTS},
		"one ts packet":       {tsPackets(1), FormatTS},
		"rtp ts":              {rtpDatagram(1, 1, 0, 2, 0, ts), FormatRTP},
		"rtp not ts":          {rtpDatagram(1, 1, 0, -1, 0, []byte("h264 nal units")), ""},
		"ts torn":             {ts[:len(ts)-1], ""},
		"ts sync lost":        {append(tsPackets(1), make([]byte, 188)...), ""},
		"text":                {[]byte("GET / HTTP/1.1\r\n\r\n"), ""},
		"empty":               {nil, ""},
		"rtcp":                {append([]byte{0x80, 201}, make([]byte, 30)...), ""},
		"rtp ts with padding": {rtpDatagram(9, 1, 1, -1, 3, ts), FormatRTP},
	} {
		if got := detectDatagram(c.b); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Gaps of the sequence are lost datagrams; late ones are dropped; a new SSRC or a big jump is a
// restart, not loss; the wrap at 65535 is no gap.
func TestRTPSequence(t *testing.T) {
	var s rtpSequence
	feed := func(seq uint16, ssrc uint32) bool { return s.add(rtpPacket{seq: seq, ssrc: ssrc}) }
	for _, seq := range []uint16{65533, 65534, 65535, 0, 1} {
		if !feed(seq, 1) {
			t.Fatalf("seq %d dropped", seq)
		}
	}
	if s.lost != 0 {
		t.Fatalf("wrap counted as loss: %+v", s)
	}
	feed(4, 1) // 2 and 3 missing
	if s.lost != 2 {
		t.Errorf("lost %d, want 2", s.lost)
	}
	if feed(3, 1) || s.late != 1 {
		t.Errorf("late datagram used: %+v", s)
	}
	if feed(4, 1) || s.late != 2 {
		t.Errorf("duplicate used: %+v", s)
	}
	feed(5+rtpResync+1, 1) // next is 5
	if s.lost != 2 || s.resyncs != 1 {
		t.Errorf("jump over the resync limit: %+v", s)
	}
	feed(100, 2)
	feed(101, 2)
	if s.lost != 2 || s.resyncs != 2 {
		t.Errorf("new SSRC: %+v", s)
	}
	// C3 of the review of stage H: a sender that restarts with a lower sequence number (same
	// SSRC) is a resync, not an endless run of late datagrams; a small step back stays late.
	last := uint16(101)
	back := last - rtpResync - 2
	if !feed(back, 2) || s.resyncs != 3 || s.late != 2 {
		t.Errorf("backward jump over the resync limit: %+v", s)
	}
	if !feed(back+1, 2) || s.lost != 2 {
		t.Errorf("after the backward resync: %+v", s)
	}
	if feed(back+1-rtpResync, 2) || s.late != 3 {
		t.Errorf("a step back of exactly rtpResync: %+v", s)
	}
}
