// Package ts checks MPEG transport streams for live TV (concept 31 sections 5.2 and 5.4): it cuts a
// byte stream into 188-byte packets, reads the program tables, follows the one program it forwards,
// finds the random access points of its video and marks encrypted or broken packets. It is no
// demuxer: it never reassembles audio or video and never rewrites a packet or a time stamp.
//
// The package has no I/O, no clock and no goroutines; every buffer has a named upper bound
// (K31-N-03).
package ts

import (
	"errors"
	"time"
)

// Sizes and identifiers of ISO/IEC 13818-1.
const (
	// PacketSize is the size of one transport packet.
	PacketSize = 188
	// SyncByte starts every transport packet.
	SyncByte = 0x47
	// NullPID is the PID of stuffing packets; the checker drops them and the keep-alive is one.
	NullPID = 0x1FFF
	// patPID carries the program association table.
	patPID = 0x0000
)

// PCR arithmetic: the 33-bit base runs at 90 kHz, the full clock (base*300 + extension) at 27 MHz.
const (
	pcrHz      = 27_000_000
	pcrModulus = (1 << 33) * 300 // the 27 MHz value at which the 33-bit base wraps (about 26.5 hours)
)

// ErrBadPacket is the parse error of a packet with a wrong sync byte, a reserved adaptation field
// control or an adaptation field whose lengths cannot be (K31-S-14).
var ErrBadPacket = errors.New("broken transport packet")

// Packet is the parsed header of one transport packet. Payload aliases the packet bytes.
type Packet struct {
	PID            uint16
	PUSI           bool  // payload_unit_start_indicator
	TEI            bool  // transport_error_indicator
	Scrambling     uint8 // transport_scrambling_control; anything but 0 is encrypted
	CC             uint8 // continuity_counter
	HasPayload     bool
	Discontinuity  bool // discontinuity_indicator of the adaptation field
	HasPCR         bool
	PCR            uint64 // 27 MHz units, valid with HasPCR
	Payload        []byte
	adaptationOnly bool
}

// ParsePacket parses pkt, which must be exactly PacketSize bytes. It refuses every length that
// cannot be: a reserved adaptation_field_control, an adaptation field longer than the packet, an
// adaptation-only packet whose field does not fill it, a PCR or OPCR that does not fit.
func ParsePacket(pkt []byte) (Packet, error) {
	if len(pkt) != PacketSize || pkt[0] != SyncByte {
		return Packet{}, ErrBadPacket
	}
	p := Packet{
		TEI:        pkt[1]&0x80 != 0,
		PUSI:       pkt[1]&0x40 != 0,
		PID:        uint16(pkt[1]&0x1F)<<8 | uint16(pkt[2]),
		Scrambling: pkt[3] >> 6,
		CC:         pkt[3] & 0x0F,
	}
	afc := (pkt[3] >> 4) & 0x03
	if afc == 0 {
		return Packet{}, ErrBadPacket
	}
	pos := 4
	if afc&0x02 != 0 {
		afl := int(pkt[4])
		pos = 5 + afl
		switch {
		case afc == 2 && afl != 183:
			return Packet{}, ErrBadPacket
		case afc == 3 && afl > 182:
			return Packet{}, ErrBadPacket
		}
		if afl > 0 {
			flags := pkt[5]
			p.Discontinuity = flags&0x80 != 0
			need := 1
			if flags&0x10 != 0 { // PCR
				need += 6
			}
			if flags&0x08 != 0 { // OPCR
				need += 6
			}
			if flags&0x04 != 0 { // splice countdown
				need++
			}
			if need > afl {
				return Packet{}, ErrBadPacket
			}
			if flags&0x10 != 0 {
				b := pkt[6:12]
				base := uint64(b[0])<<25 | uint64(b[1])<<17 | uint64(b[2])<<9 | uint64(b[3])<<1 | uint64(b[4])>>7
				ext := uint64(b[4]&0x01)<<8 | uint64(b[5])
				if ext >= 300 {
					return Packet{}, ErrBadPacket
				}
				p.HasPCR, p.PCR = true, base*300+ext
			}
		}
	}
	if afc&0x01 != 0 {
		p.HasPayload = true
		p.Payload = pkt[pos:]
	} else {
		p.adaptationOnly = true
	}
	return p, nil
}

// PCRDelta returns how far the stream clock moved from prev to cur. A wrap of the 33-bit base
// (every 26.5 hours) is no jump: the difference is taken modulo the wrap, as the shorter way round.
func PCRDelta(prev, cur uint64) time.Duration {
	d := int64((cur + pcrModulus - prev%pcrModulus) % pcrModulus)
	if d > pcrModulus/2 {
		d -= pcrModulus
	}
	// 27 MHz ticks to nanoseconds without overflow: d is at most pcrModulus/2 (about 1.2e15).
	return time.Duration(d/pcrHz)*time.Second + time.Duration(d%pcrHz)*time.Second/pcrHz
}

// nullPacket is a stuffing packet (PID 0x1FFF, payload only, 0xFF bytes).
var nullPacket = func() [PacketSize]byte {
	var p [PacketSize]byte
	p[0], p[1], p[2], p[3] = SyncByte, 0x1F, 0xFF, 0x10
	for i := 4; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}()

// NullPacket returns a valid stuffing packet, the keep-alive of a viewer during silence (5.4).
func NullPacket() [PacketSize]byte { return nullPacket }
