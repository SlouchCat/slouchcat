package ts

import "slices"

// PSI limits.
const (
	// psiMaxSection is the largest PAT or PMT section (3 header bytes plus a section_length of at
	// most 1021).
	psiMaxSection = 1024
	// psiMinSection is the smallest long-form section: 8 header bytes and the CRC.
	psiMinSection = 12
	// psiMaxPackets bounds the packets of one section the checker keeps for the table prefix of a
	// new viewer: a section of psiMaxSection bytes spans at most this many packets.
	psiMaxPackets = (psiMaxSection+1+PacketSize-4-1)/(PacketSize-4) + 1
)

// Table ids and descriptor tags.
const (
	tablePAT     = 0x00
	tablePMT     = 0x02
	descriptorCA = 0x09
	// DVB carries AC-3 and E-AC-3 as private data (stream type 0x06) with one of these descriptors.
	descriptorAC3  = 0x6A
	descriptorEAC3 = 0x7A
)

// Stream types of the video formats whose random access points the checker finds.
const (
	streamMPEG1Video = 0x01
	streamMPEG2Video = 0x02
	streamH264       = 0x1B
	streamHEVC       = 0x24
)

// crcTable is the table of CRC-32/MPEG-2 (polynomial 0x04C11DB7, not reflected).
var crcTable = func() [256]uint32 {
	var t [256]uint32
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

// crc32MPEG returns the CRC-32/MPEG-2 of b; over a whole section including its CRC it is 0.
func crc32MPEG(b []byte) uint32 {
	c := uint32(0xFFFFFFFF)
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^x]
	}
	return c
}

// section assembles the sections of one PID over packet boundaries and keeps the packets that
// carried the section being assembled.
type section struct {
	buf    [psiMaxSection]byte
	n      int
	active bool
	pkts   [psiMaxPackets][PacketSize]byte
	np     int
	broken bool // the current section exceeded a bound; skip until the next start
}

// reset drops the section being assembled.
func (s *section) reset() { s.n, s.active, s.np, s.broken = 0, false, 0, false }

// feed adds the payload of one packet of the PID; done is called for every complete section with
// the section bytes and the packets that carried it. It returns false for a packet whose pointer
// field cannot be.
func (s *section) feed(pkt []byte, payload []byte, pusi bool, done func(sec []byte, pkts [][PacketSize]byte)) bool {
	if pusi {
		if len(payload) < 1 || 1+int(payload[0]) > len(payload) {
			s.reset()
			return false
		}
		p := int(payload[0])
		if s.active && !s.broken {
			s.keep(pkt)
			s.add(payload[1:1+p], done)
		}
		s.reset()
		s.keep(pkt)
		rest := payload[1+p:]
		for len(rest) > 0 && rest[0] != 0xFF {
			s.active = true
			rest = s.add(rest, done)
			if s.active {
				break
			}
			s.np = 0
			s.keep(pkt)
		}
		return true
	}
	if s.active && !s.broken {
		s.keep(pkt)
		s.add(payload, done)
	}
	return true
}

func (s *section) keep(pkt []byte) {
	if s.np == len(s.pkts) {
		s.broken = true
		return
	}
	copy(s.pkts[s.np][:], pkt)
	s.np++
}

// add appends b to the section; at its end it calls done and returns the bytes after the section.
func (s *section) add(b []byte, done func(sec []byte, pkts [][PacketSize]byte)) []byte {
	for len(b) > 0 && s.active && !s.broken {
		need := 3
		if s.n >= 3 {
			need = 3 + (int(s.buf[1]&0x0F)<<8 | int(s.buf[2]))
			if need > psiMaxSection || need < psiMinSection {
				s.broken = true
				return nil
			}
		}
		k := min(need-s.n, len(b))
		copy(s.buf[s.n:], b[:k])
		s.n += k
		b = b[k:]
		if s.n == need && s.n > 3 {
			done(s.buf[:s.n], s.pkts[:s.np])
			s.n, s.active = 0, false
			return b
		}
	}
	return b
}

// sectionOK checks the frame of a long-form PSI section: syntax indicator, a length that leaves room
// for the header and the CRC, current_next_indicator and the CRC itself.
func sectionOK(sec []byte, table byte) bool {
	return len(sec) >= psiMinSection && sec[0] == table && sec[1]&0x80 != 0 && sec[5]&0x01 != 0 && crc32MPEG(sec) == 0
}

// parsePAT returns the program number and PMT PID of the first program other than 0 (the network
// PID), with true; false if sec is no valid PAT, is not its first section (section_number 0) or
// names no such program.
func parsePAT(sec []byte) (program, pmtPID uint16, ok bool) {
	if !sectionOK(sec, tablePAT) || sec[6] != 0 {
		return 0, 0, false
	}
	body := sec[8 : len(sec)-4]
	for ; len(body) >= 4; body = body[4:] {
		num := uint16(body[0])<<8 | uint16(body[1])
		if num != 0 {
			return num, uint16(body[2]&0x1F)<<8 | uint16(body[3]), true
		}
	}
	return 0, 0, false
}

// ES is one elementary stream of the program.
type ES struct {
	PID        uint16
	StreamType uint8
	// Codec is the format name of the contract (LiveCodecs: h264, hevc, mpeg2, aac, ac3, eac3,
	// mp2), "" for any other stream.
	Codec string
}

// Video reports whether the stream is a picture whose access points the checker finds (H.264,
// HEVC, MPEG-1 and MPEG-2 video).
func (e ES) Video() bool { return codecOf(e.StreamType) != codecNone }

// Stream types of the sound formats (ISO/IEC 13818-1, ATSC A/52).
const (
	streamMPEG1Audio = 0x03
	streamMPEG2Audio = 0x04
	streamPrivate    = 0x06
	streamAACADTS    = 0x0F
	streamAACLATM    = 0x11
	streamAC3        = 0x81
	streamEAC3       = 0x87
)

// codecName names the format of a stream from its type and, for private data, its descriptors.
func codecName(streamType uint8, d []byte) string {
	switch streamType {
	case streamH264:
		return "h264"
	case streamHEVC:
		return "hevc"
	case streamMPEG1Video, streamMPEG2Video:
		return "mpeg2"
	case streamMPEG1Audio, streamMPEG2Audio:
		return "mp2"
	case streamAACADTS, streamAACLATM:
		return "aac"
	case streamAC3:
		return "ac3"
	case streamEAC3:
		return "eac3"
	case streamPrivate:
		switch {
		case hasDescriptor(d, descriptorAC3):
			return "ac3"
		case hasDescriptor(d, descriptorEAC3):
			return "eac3"
		}
	}
	return ""
}

// pmt is a parsed program map table.
type pmt struct {
	pcrPID  uint16
	streams []ES // in table order
	ca      bool // a CA descriptor on the program or on a stream (conditional access)
}

// parsePMT parses the PMT of program; false if sec is no valid PMT of it or a length inside does
// not fit.
func parsePMT(sec []byte, program uint16) (pmt, bool) {
	if !sectionOK(sec, tablePMT) || uint16(sec[3])<<8|uint16(sec[4]) != program {
		return pmt{}, false
	}
	m := pmt{pcrPID: uint16(sec[8]&0x1F)<<8 | uint16(sec[9])}
	end := len(sec) - 4
	pil := int(sec[10]&0x0F)<<8 | int(sec[11])
	if 12+pil > end {
		return pmt{}, false
	}
	if hasCA(sec[12 : 12+pil]) {
		m.ca = true
	}
	for i := 12 + pil; i < end; {
		if i+5 > end {
			return pmt{}, false
		}
		es := ES{StreamType: sec[i], PID: uint16(sec[i+1]&0x1F)<<8 | uint16(sec[i+2])}
		eil := int(sec[i+3]&0x0F)<<8 | int(sec[i+4])
		if i+5+eil > end {
			return pmt{}, false
		}
		if hasCA(sec[i+5 : i+5+eil]) {
			m.ca = true
		}
		es.Codec = codecName(es.StreamType, sec[i+5:i+5+eil])
		m.streams = append(m.streams, es)
		i += 5 + eil
	}
	return m, true
}

// hasCA reports whether the descriptor loop d holds a CA descriptor.
func hasCA(d []byte) bool { return hasDescriptor(d, descriptorCA) }

// hasDescriptor reports whether the descriptor loop d holds a descriptor with tag.
func hasDescriptor(d []byte, tag byte) bool {
	for len(d) >= 2 {
		if d[0] == tag {
			return true
		}
		l := int(d[1])
		if 2+l > len(d) {
			return false
		}
		d = d[2+l:]
	}
	return false
}

// sameStreams reports whether a and b name the same elementary streams (PID and type), in any
// order.
func sameStreams(a, b []ES) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(e ES) uint32 { return uint32(e.PID)<<8 | uint32(e.StreamType) }
	ka := make([]uint32, len(a))
	kb := make([]uint32, len(b))
	for i := range a {
		ka[i], kb[i] = key(a[i]), key(b[i])
	}
	slices.Sort(ka)
	slices.Sort(kb)
	return slices.Equal(ka, kb)
}
