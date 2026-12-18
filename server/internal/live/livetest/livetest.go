// Package livetest makes synthetic MPEG transport streams and a counting fake provider for the
// tests of live TV (concept 31, build plan D.1 and D.9). Every stream is made up here; no real
// source, no recording and no credentials are involved. Import it only from _test.go files.
//
// The package does not import internal/live/ts, so the tests of ts can use it as an independent
// oracle (its CRC and packet layout are written again here).
package livetest

import (
	"encoding/binary"
	"time"
)

// Packet layout.
const (
	PacketSize = 188
	syncByte   = 0x47
	nullPID    = 0x1FFF
)

// Stream types.
const (
	TypeMPEG2Video = 0x02
	TypeMP2        = 0x04
	TypePrivate    = 0x06
	TypeAC3        = 0x81
	TypeAAC        = 0x0F
	TypeH264       = 0x1B
	TypeHEVC       = 0x24
)

// Program is one entry of a PAT.
type Program struct {
	Number uint16
	PMTPID uint16
}

// ES is one elementary stream of a PMT.
type ES struct {
	PID  uint16
	Type uint8
	CA   bool   // a CA descriptor on this stream
	Desc []byte // further descriptors of this stream (an AC-3 descriptor of DVB, say)
}

// PMT describes a program map table.
type PMT struct {
	Program uint16
	PCRPID  uint16
	Version uint8
	CA      bool // a CA descriptor on the program
	Streams []ES
}

// Muxer writes transport packets and keeps the continuity counter of every PID.
type Muxer struct {
	cc map[uint16]uint8
}

// NewMuxer returns a muxer whose counters all start at 0.
func NewMuxer() *Muxer { return &Muxer{cc: map[uint16]uint8{}} }

func (m *Muxer) next(pid uint16) uint8 {
	c := m.cc[pid]
	m.cc[pid] = (c + 1) & 0x0F
	return c
}

// SkipCC makes the next packet of pid skip one continuity counter value (a lost packet).
func (m *Muxer) SkipCC(pid uint16) { m.next(pid) }

// header writes the 4-byte header; afc is the adaptation_field_control.
func (m *Muxer) header(p []byte, pid uint16, pusi bool, afc uint8, withPayload bool) {
	p[0] = syncByte
	binary.BigEndian.PutUint16(p[1:3], pid&0x1FFF)
	if pusi {
		p[1] |= 0x40
	}
	cc := uint8(0)
	if withPayload {
		cc = m.next(pid)
	} else {
		cc = m.cc[pid]
	}
	p[3] = afc<<4 | cc
}

// section wraps a PSI section body (from table_id_extension on) into one packet with pointer field.
func (m *Muxer) section(pid uint16, tableID uint8, ext uint16, version uint8, body []byte) []byte {
	sec := binary.BigEndian.AppendUint16([]byte{tableID, 0, 0}, ext)
	sec = append(sec, 0xC1|version<<1, 0, 0)
	sec = append(sec, body...)
	binary.BigEndian.PutUint16(sec[1:3], 0xB000|uint16(len(sec)-3+4)&0x0FFF) //nolint:gosec // G115: a test section is far below 4096 bytes
	sec = binary.BigEndian.AppendUint32(sec, CRC32(sec))
	// Pointer field, section, then 0xFF to the end of the packet (the usual stuffing of tables).
	data := append([]byte{0}, sec...)
	if r := len(data) % (PacketSize - 4); r != 0 {
		data = append(data, fill(PacketSize-4-r)...)
	}
	return m.payloadPackets(pid, data, nil)
}

// PAT returns the packets of a PAT naming programs.
func (m *Muxer) PAT(programs ...Program) []byte {
	var body []byte
	for _, p := range programs {
		body = binary.BigEndian.AppendUint16(body, p.Number)
		body = binary.BigEndian.AppendUint16(body, 0xE000|p.PMTPID)
	}
	return m.section(0, 0x00, 1, 0, body)
}

// PMTPackets returns the packets of a PMT on pid.
func (m *Muxer) PMTPackets(pid uint16, t PMT) []byte {
	ca := func(on bool) []byte {
		if !on {
			return nil
		}
		return []byte{0x09, 4, 0x0B, 0x00, 0xE1, 0x00} // CA_system_id 0x0B00, CA_PID 0x100
	}
	pinfo := ca(t.CA)
	u16 := func(b []byte, v int) []byte { return binary.BigEndian.AppendUint16(b, uint16(v)) } //nolint:gosec // G115: PIDs and descriptor lengths of tests fit
	body := u16(nil, 0xE000|int(t.PCRPID))
	body = u16(body, 0xF000|len(pinfo))
	body = append(body, pinfo...)
	for _, es := range t.Streams {
		d := append(ca(es.CA), es.Desc...)
		body = u16(append(body, es.Type), 0xE000|int(es.PID))
		body = u16(body, 0xF000|len(d))
		body = append(body, d...)
	}
	return m.section(pid, 0x02, t.Program, t.Version, body)
}

// payloadPackets splits data into packets of pid; the first has PUSI set and, if pcr is not nil,
// an adaptation field with the PCR (27 MHz). The last packet is padded with stuffing in its
// adaptation field.
func (m *Muxer) payloadPackets(pid uint16, data []byte, pcr *uint64) []byte {
	var out []byte
	for first := true; first || len(data) > 0; first = false {
		p := make([]byte, PacketSize)
		var af []byte
		if first && pcr != nil {
			af = pcrField(*pcr)
		}
		if af == nil && len(data) >= PacketSize-4 {
			m.header(p, pid, first, 1, true)
			copy(p[4:], data[:PacketSize-4])
			data = data[PacketSize-4:]
			out = append(out, p...)
			continue
		}
		n := min(PacketSize-5-len(af), len(data))
		afl := PacketSize - 5 - n
		m.header(p, pid, first, 3, true)
		p[4] = byte(afl) //nolint:gosec // G115: afl is at most 183
		if afl > 0 {
			if af == nil {
				af = []byte{0x00}
			}
			copy(p[5:], af)
			copy(p[5+len(af):5+afl], fill(afl-len(af)))
		}
		copy(p[5+afl:], data[:n])
		data = data[n:]
		out = append(out, p...)
	}
	return out
}

func fill(n int) []byte {
	b := make([]byte, max(n, 0))
	for i := range b {
		b[i] = 0xFF
	}
	return b
}

// pcrField returns the adaptation field body (flags and PCR) of a PCR.
func pcrField(pcr uint64) []byte {
	base, ext := pcr/300%(1<<33), pcr%300
	// 33 bits base, 6 reserved bits (1), 9 bits extension: 48 bits after the flags byte.
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], base<<15|0x3F<<9|ext)
	return append([]byte{0x10}, b[2:]...)
}

// PCRPacket returns an adaptation-only packet of pid carrying pcr.
func (m *Muxer) PCRPacket(pid uint16, pcr uint64) []byte {
	p := make([]byte, PacketSize)
	m.header(p, pid, false, 2, false)
	p[4] = 183
	copy(p[5:], pcrField(pcr))
	for i := 5 + 7; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}

// PES returns the packets of one video PES on pid carrying es; pcr (27 MHz) goes into the first
// packet when not nil.
func (m *Muxer) PES(pid uint16, es []byte, pcr *uint64) []byte {
	hdr := []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0x00, 0x00}
	return m.payloadPackets(pid, append(hdr, es...), pcr)
}

// AudioPES returns the packets of one audio PES (stream_id 0xC0) on pid.
func (m *Muxer) AudioPES(pid uint16, es []byte) []byte {
	hdr := []byte{0, 0, 1, 0xC0, 0, 0, 0x80, 0x00, 0x00}
	return m.payloadPackets(pid, append(hdr, es...), nil)
}

// Null returns a stuffing packet.
func Null() []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = syncByte, 0x1F, 0xFF, 0x10
	for i := 4; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}

// Scrambled returns a copy of the packets in b with transport_scrambling_control set to 0b10.
func Scrambled(b []byte) []byte {
	out := append([]byte(nil), b...)
	for i := 0; i+PacketSize <= len(out); i += PacketSize {
		out[i+3] = out[i+3]&0x3F | 0x80
	}
	return out
}

// CRC32 is CRC-32/MPEG-2.
func CRC32(b []byte) uint32 {
	c := uint32(0xFFFFFFFF)
	for _, x := range b {
		c ^= uint32(x) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
	}
	return c
}

// PCRAt returns the 27 MHz PCR of a stream time d after base (d may be negative), modulo the wrap of
// the 33-bit base.
func PCRAt(base uint64, d time.Duration) uint64 {
	const modulus = (1 << 33) * 300
	v := (int64(base%modulus) + d.Nanoseconds()*27/1000) % modulus
	if v < 0 {
		v += modulus
	}
	return uint64(v) //nolint:gosec // G115: v is in [0, modulus)
}
