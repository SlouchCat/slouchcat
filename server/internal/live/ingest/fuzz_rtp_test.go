package ingest

import (
	"testing"
)

// FuzzRTP feeds arbitrary datagrams to the RTP header parser, the content check and the
// sequence counter (AK-L-254, RTP part of stage H): no panic, the payload lies inside the
// datagram behind a header of at most 1 KiB, and a datagram detected as RTP carries TS packets.
func FuzzRTP(f *testing.F) {
	ts := tsPackets(7)
	f.Add(rtpDatagram(1, 7, 0, -1, 0, ts))
	f.Add(rtpDatagram(65535, 7, 15, 3, 4, ts))
	f.Add(padded(rtpDatagram(2, 7, 0, -1, 0, tsPackets(1)), 255))
	f.Add(append([]byte{0x80, 200}, make([]byte, 26)...))
	f.Add(ts)
	var seq rtpSequence
	f.Fuzz(func(t *testing.T, b []byte) {
		p, ok := parseRTP(b)
		if ok {
			if len(p.payload) > len(b) || cap(p.payload) > cap(b) {
				t.Fatalf("payload of %d bytes outside a datagram of %d", len(p.payload), len(b))
			}
			start := cap(b) - cap(p.payload)
			if start < rtpMinHeader || start > maxRTPHeader {
				t.Fatalf("header of %d bytes", start)
			}
			seq.add(p)
			if seq.lost < 0 || seq.late < 0 || seq.resyncs < 0 {
				t.Fatalf("negative counter %+v", seq)
			}
		}
		switch detectDatagram(b) {
		case FormatTS:
			if !tsPayload(b) {
				t.Fatal("TS without TS packets")
			}
		case FormatRTP:
			if !ok || !tsPayload(p.payload) {
				t.Fatal("RTP without TS packets")
			}
		}
	})
}
