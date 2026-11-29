package mpegts

import "errors"

const (
	// PacketSize is the size of one TS packet.
	PacketSize = 188
	// SyncByte starts every packet.
	SyncByte = 0x47
	// PATPID carries the program association table.
	PATPID uint16 = 0x0000
	// NullPID carries stuffing packets.
	NullPID uint16 = 0x1FFF
	// MaxPID is the highest PID (13 bits).
	MaxPID uint16 = 0x1FFF
)

// Errors of the packet level. They are stable: callers map them to the error code «source
// delivers invalid data».
var (
	ErrShortPacket = errors.New("mpegts: packet shorter than 188 bytes")
	ErrSync        = errors.New("mpegts: packet does not start with the sync byte")
	ErrAdaptation  = errors.New("mpegts: adaptation field longer than the packet")
)

// Header is the decoded header of one packet with its adaptation field.
type Header struct {
	PID                  uint16
	TEI                  bool  // transport error indicator
	PUSI                 bool  // payload unit start indicator
	Scrambling           uint8 // transport_scrambling_control, 0 = clear
	HasAdaptation        bool
	HasPayload           bool
	CC                   uint8 // continuity counter
	Discontinuity        bool  // discontinuity_indicator of the adaptation field
	RandomAccess         bool  // random_access_indicator of the adaptation field
	HasPCR               bool
	PCR                  int64 // program clock reference base, 90 kHz (33 bits); the extension is dropped
	PayloadOffset        int   // start of the payload in the packet; PacketSize when there is none
	AdaptationFieldBytes int   // adaptation_field_length as read (0 when absent)
}

// ParseHeader decodes the header of pkt (at least 188 bytes; only the first 188 count).
func ParseHeader(pkt []byte) (Header, error) {
	var h Header
	if len(pkt) < PacketSize {
		return h, ErrShortPacket
	}
	if pkt[0] != SyncByte {
		return h, ErrSync
	}
	h.TEI = pkt[1]&0x80 != 0
	h.PUSI = pkt[1]&0x40 != 0
	h.PID = uint16(pkt[1]&0x1F)<<8 | uint16(pkt[2])
	h.Scrambling = pkt[3] >> 6
	afc := (pkt[3] >> 4) & 0x3
	h.HasAdaptation = afc&0x2 != 0
	h.HasPayload = afc&0x1 != 0
	h.CC = pkt[3] & 0x0F
	off := 4
	if h.HasAdaptation {
		n := int(pkt[4])
		h.AdaptationFieldBytes = n
		if n > PacketSize-5 {
			return h, ErrAdaptation
		}
		if n > 0 {
			flags := pkt[5]
			h.Discontinuity = flags&0x80 != 0
			h.RandomAccess = flags&0x40 != 0
			if flags&0x10 != 0 && n >= 7 {
				h.HasPCR = true
				h.PCR = int64(pkt[6])<<25 | int64(pkt[7])<<17 | int64(pkt[8])<<9 | int64(pkt[9])<<1 | int64(pkt[10]>>7)
			}
		}
		off = 5 + n
	}
	h.PayloadOffset = off
	if !h.HasPayload {
		h.PayloadOffset = PacketSize
	}
	return h, nil
}

// PID returns the PID of a packet without decoding the rest; pkt must hold at least 3 bytes.
func PID(pkt []byte) uint16 { return uint16(pkt[1]&0x1F)<<8 | uint16(pkt[2]) }

// SetCC overwrites the continuity counter of a packet.
func SetCC(pkt []byte, cc uint8) { pkt[3] = pkt[3]&0xF0 | cc&0x0F }

// Payload returns the payload of a packet decoded into h, or nil.
func Payload(pkt []byte, h Header) []byte {
	if !h.HasPayload || h.PayloadOffset >= PacketSize {
		return nil
	}
	return pkt[h.PayloadOffset:PacketSize]
}

// CheckPackets reports whether b holds whole packets, each starting with the sync byte.
func CheckPackets(b []byte) error {
	if len(b)%PacketSize != 0 {
		return ErrShortPacket
	}
	for i := 0; i < len(b); i += PacketSize {
		if b[i] != SyncByte {
			return ErrSync
		}
	}
	return nil
}

// AppendNull appends one null packet.
func AppendNull(dst []byte) []byte {
	var p [PacketSize]byte
	p[0], p[1], p[2], p[3] = SyncByte, 0x1F, 0xFF, 0x10
	for i := 4; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return append(dst, p[:]...)
}

// pcrOnlyPacket writes into p (188 bytes) a packet of pid with an adaptation field that carries
// only the six PCR bytes pcr (copied unchanged, extension included) and the discontinuity
// indicator, no payload. Its counter is cc: packets without payload do not advance it
// (ISO/IEC 13818-1 2.4.3.3).
func pcrOnlyPacket(p []byte, pid uint16, cc uint8, pcr []byte, disc bool) {
	p[0] = SyncByte
	p[1] = byte(pid >> 8 & 0x1F)
	p[2] = byte(pid & 0xFF)
	p[3] = 0x20 | cc&0x0F
	p[4] = PacketSize - 5
	p[5] = 0x10
	if disc {
		p[5] |= 0x80
	}
	copy(p[6:12], pcr)
	for i := 12; i < PacketSize; i++ {
		p[i] = 0xFF
	}
}
