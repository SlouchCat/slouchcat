package mpegts

import "encoding/binary"

// Selector keeps one program of a stream (streaming 2.7 point 2): the PAT is rewritten to that
// program alone, its PMT is passed on in canonical packets, and every PID the PMT lists (all
// tracks, subtitles, teletext, data) and its PCR PID pass unchanged; everything else is dropped.
// Rewritten tables keep their own continuity counter per PID (architecture 3.2 point 4). Before
// the program's PMT is known nothing passes. Not safe for concurrent use.
type Selector struct {
	program uint16 // wanted; 0 = first

	patAsm sectionAssembler
	pmtAsm sectionAssembler
	tsid   uint16
	patVer uint8
	number uint16
	pmtPID uint16
	pmtSec []byte
	prog   Program
	ok     bool
	keep   map[uint16]bool
	patCC  uint8
	pmtCC  uint8
}

// NewSelector keeps the program with the given number (0 = the first of the PAT).
func NewSelector(program uint16) *Selector { return &Selector{program: program} }

// Program returns the PMT of the kept program once known.
func (s *Selector) Program() (Program, bool) { return s.prog, s.ok }

// Select appends to dst what pkt (one packet) contributes to the output and returns dst.
func (s *Selector) Select(dst, pkt []byte) []byte {
	h, err := ParseHeader(pkt)
	if err != nil || h.TEI {
		return dst
	}
	payload := Payload(pkt, h)
	switch {
	case h.PID == PATPID:
		s.patAsm.feed(payload, h.PUSI, func(sec []byte) {
			s.onPAT(sec)
			if s.ok {
				dst, s.patCC = PacketizeSection(dst, PATPID, s.patCC, BuildPAT(s.tsid, s.patVer, s.number, s.pmtPID))
			}
		})
		return dst
	case s.number != 0 && h.PID == s.pmtPID:
		s.pmtAsm.feed(payload, h.PUSI, func(sec []byte) {
			known := s.ok
			if !s.onPMT(sec) {
				return
			}
			if !known {
				// The first PMT of the program: the reduced PAT goes first, not ten frames later.
				dst, s.patCC = PacketizeSection(dst, PATPID, s.patCC, BuildPAT(s.tsid, s.patVer, s.number, s.pmtPID))
			}
			dst, s.pmtCC = PacketizeSection(dst, s.pmtPID, s.pmtCC, s.pmtSec)
		})
		return dst
	}
	if s.ok && s.keep[h.PID] {
		dst = append(dst, pkt[:PacketSize]...)
	}
	return dst
}

func (s *Selector) onPAT(sec []byte) {
	pat, err := ParsePAT(sec)
	if err != nil {
		return
	}
	for _, e := range pat.Programs {
		if s.program == 0 || e.Number == s.program {
			s.tsid, s.patVer = pat.TransportStreamID, pat.Version
			if e.Number != s.number || e.PMTPID != s.pmtPID {
				s.number, s.pmtPID, s.ok = e.Number, e.PMTPID, false
				s.pmtAsm.reset()
			}
			return
		}
	}
}

// onPMT reports whether sec is the PMT of the kept program.
func (s *Selector) onPMT(sec []byte) bool {
	p, err := ParsePMT(sec)
	if err != nil || p.Number != s.number {
		return false
	}
	s.pmtSec = append(s.pmtSec[:0], sec...)
	s.prog, s.ok = p, true
	s.keep = map[uint16]bool{}
	for _, st := range p.Streams {
		s.keep[st.PID] = true
	}
	if p.PCRPID != NullPID {
		s.keep[p.PCRPID] = true
	}
	return true
}

// Filter drops tracks from a single-program stream (a session that takes one audio track of
// several): the PMT is rewritten without them, with its own continuity counter. When a dropped
// track carries the reference clock, its PCRs stay on the same PID in packets with an
// adaptation field only, and the PMT keeps naming that PID (architecture 3.2 point 1). Not safe
// for concurrent use.
type Filter struct {
	drop   map[uint16]bool
	pmtPID uint16
	asm    sectionAssembler
	pmtCC  uint8
	pcrPID uint16
	known  bool
}

// NewFilter drops the elementary streams on the given PIDs.
func NewFilter(drop ...uint16) *Filter {
	f := &Filter{drop: map[uint16]bool{}, pcrPID: NullPID}
	for _, p := range drop {
		f.drop[p] = true
	}
	return f
}

// Filter appends to dst what pkt (one packet) contributes and returns dst.
func (f *Filter) Filter(dst, pkt []byte) []byte {
	h, err := ParseHeader(pkt)
	if err != nil {
		return dst
	}
	switch {
	case h.PID == PATPID:
		if pat, ok := f.patOf(pkt, h); ok && len(pat.Programs) > 0 {
			if f.pmtPID != pat.Programs[0].PMTPID {
				f.pmtPID = pat.Programs[0].PMTPID
				f.asm.reset()
			}
		}
		return append(dst, pkt[:PacketSize]...)
	case f.pmtPID != 0 && h.PID == f.pmtPID:
		f.asm.feed(Payload(pkt, h), h.PUSI, func(sec []byte) {
			out, pcr, ok := filterPMT(sec, f.drop)
			if !ok {
				return
			}
			f.pcrPID, f.known = pcr, true
			dst, f.pmtCC = PacketizeSection(dst, f.pmtPID, f.pmtCC, out)
		})
		return dst
	}
	if !f.drop[h.PID] {
		return append(dst, pkt[:PacketSize]...)
	}
	if f.known && h.PID == f.pcrPID && h.HasPCR {
		var p [PacketSize]byte
		pcrOnlyPacket(p[:], h.PID, h.CC, pkt[6:12], h.Discontinuity)
		dst = append(dst, p[:]...)
	}
	return dst
}

// patOf reads a PAT that fits in one packet (the usual case; a longer one keeps the last PMT PID).
func (f *Filter) patOf(pkt []byte, h Header) (PAT, bool) {
	var pat PAT
	var ok bool
	var asm sectionAssembler
	asm.feed(Payload(pkt, h), h.PUSI, func(sec []byte) {
		if p, err := ParsePAT(sec); err == nil {
			pat, ok = p, true
		}
	})
	return pat, ok
}

// filterPMT rebuilds a PMT section without the streams in drop; descriptors of the kept streams
// and of the program stay as they were. It returns the section and the PCR PID.
func filterPMT(sec []byte, drop map[uint16]bool) ([]byte, uint16, bool) {
	body, err := checkSection(sec, tablePMT)
	if err != nil || len(body) < 4 {
		return nil, 0, false
	}
	pcr := uint16(body[0]&0x1F)<<8 | uint16(body[1])
	infoLen := int(body[2]&0x0F)<<8 | int(body[3])
	if 4+infoLen > len(body) {
		return nil, 0, false
	}
	out := append([]byte{}, sec[:8]...)
	out = append(out, body[:4+infoLen]...)
	b := body[4+infoLen:]
	for len(b) >= 5 {
		pid := uint16(b[1]&0x1F)<<8 | uint16(b[2])
		n := 5 + (int(b[3]&0x0F)<<8 | int(b[4]))
		if n > len(b) {
			return nil, 0, false
		}
		if !drop[pid] {
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	l := len(out) - 3 + 4
	out[1] = out[1]&0xF0 | byte(l>>8&0x0F)
	out[2] = byte(l & 0xFF)
	c := crc32MPEG(out)
	return binary.BigEndian.AppendUint32(out, c), pcr, true
}
