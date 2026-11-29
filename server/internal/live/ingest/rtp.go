package ingest

import (
	"encoding/binary"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// FormatRTP is MPEG-TS in RTP datagrams (RFC 2250 and 3550), read by the UDP receiver of
// stage H. Plain UDP datagrams with TS packets are FormatTS.
const FormatRTP Format = "rtp"

// Limits of RTP (security 7.4, table of the parsers): a datagram at most 64 KiB, the header with
// CSRC list and extension at most 1 KiB.
const (
	maxDatagram  = 64 << 10
	maxRTPHeader = 1 << 10
	rtpMinHeader = 12
	// rtpResync is the largest forward jump of the sequence number that counts as loss and the
	// largest backward one that counts as a late datagram; a larger jump either way is a restart
	// of the sender (new sequence), counted as a resync and taken.
	rtpResync = 1000
)

// rtpPacket is the parsed part of an RTP datagram the receiver needs.
type rtpPacket struct {
	seq         uint16
	ssrc        uint32
	payloadType uint8
	payload     []byte
}

// parseRTP reads the header of an RTP datagram (RFC 3550 5.1): version 2, the CSRC list, an
// extension and padding, each bounded by the datagram and by maxRTPHeader. ok is false for
// anything else, also for RTCP (payload types 72 to 76 with the marker, i.e. packet types 200 to
// 204): the receiver reads no RTCP and sends none (security 4.10).
func parseRTP(b []byte) (rtpPacket, bool) {
	if len(b) < rtpMinHeader || len(b) > maxDatagram || b[0]>>6 != 2 {
		return rtpPacket{}, false
	}
	if pt := b[1]; pt >= 200 && pt <= 204 {
		return rtpPacket{}, false // RTCP sender and receiver reports, SDES, BYE, APP
	}
	p := rtpPacket{payloadType: b[1] & 0x7F, seq: binary.BigEndian.Uint16(b[2:4]), ssrc: binary.BigEndian.Uint32(b[8:12])}
	n := rtpMinHeader + 4*int(b[0]&0x0F)
	if b[0]&0x10 != 0 { // extension: 16 bits profile, 16 bits length in 32-bit words
		if n+4 > len(b) || n+4 > maxRTPHeader {
			return rtpPacket{}, false
		}
		n += 4 + 4*int(binary.BigEndian.Uint16(b[n+2:n+4]))
	}
	if n > maxRTPHeader || n > len(b) {
		return rtpPacket{}, false
	}
	end := len(b)
	if b[0]&0x20 != 0 { // padding: the last byte counts the padding bytes, itself included
		pad := int(b[len(b)-1])
		if pad == 0 || pad > end-n {
			return rtpPacket{}, false
		}
		end -= pad
	}
	p.payload = b[n:end]
	return p, true
}

// tsPayload reports whether b is whole MPEG-TS packets: at least one, each with its sync byte.
func tsPayload(b []byte) bool {
	if len(b) == 0 || len(b)%mpegts.PacketSize != 0 {
		return false
	}
	for i := 0; i < len(b); i += mpegts.PacketSize {
		if b[i] != mpegts.SyncByte {
			return false
		}
	}
	return true
}

// detectDatagram decides from the content of one datagram what the source sends, never from
// the scheme of the entry (streaming 2.3 "Inhalt statt Etikett"): FormatTS for whole TS packets,
// FormatRTP for RTP version 2 that carries whole TS packets, "" for anything else. The two never
// overlap: the TS sync byte 0x47 has version bits 01.
func detectDatagram(b []byte) Format {
	if tsPayload(b) {
		return FormatTS
	}
	if p, ok := parseRTP(b); ok && tsPayload(p.payload) {
		return FormatRTP
	}
	return ""
}

// rtpSequence counts the gaps of an RTP stream (lost datagrams) by its sequence numbers.
type rtpSequence struct {
	started bool
	ssrc    uint32
	next    uint16
	// lost are datagrams missing in the sequence, late those that came after a later one (or
	// twice; dropped, so the TS counters stay in order), resyncs the restarts of the sequence (a
	// new SSRC or a jump of more than rtpResync forward or backward).
	lost, late, resyncs int64
}

// add takes the next datagram and reports whether it is to be used (false for a late one).
func (s *rtpSequence) add(p rtpPacket) bool {
	if !s.started || p.ssrc != s.ssrc {
		if s.started {
			s.resyncs++
		}
		s.started, s.ssrc, s.next = true, p.ssrc, p.seq+1
		return true
	}
	switch d := p.seq - s.next; {
	case d == 0:
	case d <= rtpResync:
		s.lost += int64(d)
	case d >= 0xFFFF-rtpResync: // at most rtpResync behind the last datagram (p.seq == next-1 is d 0xFFFF)
		s.late++
		return false
	default:
		s.resyncs++
	}
	s.next = p.seq + 1
	return true
}
