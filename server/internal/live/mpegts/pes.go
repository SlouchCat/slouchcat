package mpegts

import "errors"

// MaxPESHeader is the longest PES header: 9 fixed bytes and PES_header_data_length ≤ 255.
const MaxPESHeader = 9 + 255

// ErrPES reports a malformed PES header.
var ErrPES = errors.New("mpegts: malformed PES header")

// PESHeader is the decoded start of a PES packet.
type PESHeader struct {
	StreamID     uint8
	PacketLength int // PES_packet_length; 0 = unbounded (video)
	HasPTS       bool
	PTS          int64 // 33 bits, 90 kHz
	HasDTS       bool
	DTS          int64
	HeaderLength int // bytes before the elementary stream data
}

// Stream ids without the optional header (ISO/IEC 13818-1 table 2-22).
func plainStreamID(id uint8) bool {
	switch id {
	case 0xBC, 0xBE, 0xBF, 0xF0, 0xF1, 0xFF, 0xF2, 0xF8:
		return true
	}
	return false
}

// ParsePESHeader decodes the header at the start of b. It needs the whole header in b and
// reports ErrShortPacket when b ends inside it (the caller collects at most MaxPESHeader bytes).
func ParsePESHeader(b []byte) (PESHeader, error) {
	var h PESHeader
	if len(b) < 6 {
		return h, ErrShortPacket
	}
	if b[0] != 0 || b[1] != 0 || b[2] != 1 {
		return h, ErrPES
	}
	h.StreamID = b[3]
	h.PacketLength = int(b[4])<<8 | int(b[5])
	if plainStreamID(h.StreamID) {
		h.HeaderLength = 6
		return h, nil
	}
	if len(b) < 9 {
		return h, ErrShortPacket
	}
	if b[6]&0xC0 != 0x80 {
		return h, ErrPES
	}
	flags := b[7] >> 6
	n := int(b[8])
	h.HeaderLength = 9 + n
	if len(b) < h.HeaderLength {
		return h, ErrShortPacket
	}
	opt := b[9:h.HeaderLength]
	switch flags {
	case 2:
		if len(opt) < 5 {
			return h, ErrPES
		}
		h.HasPTS, h.PTS = true, readTimestamp(opt)
	case 3:
		if len(opt) < 10 {
			return h, ErrPES
		}
		h.HasPTS, h.PTS = true, readTimestamp(opt)
		h.HasDTS, h.DTS = true, readTimestamp(opt[5:])
	case 1:
		return h, ErrPES
	}
	if h.PacketLength != 0 && h.PacketLength+6 < h.HeaderLength {
		return h, ErrPES
	}
	return h, nil
}

func readTimestamp(b []byte) int64 {
	if len(b) < 5 {
		return 0
	}
	return int64(b[0]>>1&0x07)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
}
