package mpegts

import (
	"encoding/binary"
	"errors"
	"slices"
)

// Limits of the table level (security 7.4).
const (
	// MaxTableSection is the longest PAT or PMT section (section_length ≤ 1021, plus 3 bytes).
	MaxTableSection = 1024
	// MaxPrograms is the most programs a PAT may list.
	MaxPrograms = 64
	// MaxStreams is the most elementary streams a PMT may list.
	MaxStreams = 64
)

// Errors of the table level.
var (
	ErrSection = errors.New("mpegts: malformed section")
	ErrCRC     = errors.New("mpegts: section CRC mismatch")
	ErrTooMany = errors.New("mpegts: table lists too many entries")
)

const (
	tablePAT = 0x00
	tablePMT = 0x02
)

// sectionAssembler collects one section across packets (pointer_field, continuation without
// PUSI). It keeps at most MaxTableSection bytes.
type sectionAssembler struct {
	buf  []byte
	want int // total length of the section being assembled; 0 = idle
}

// feed adds the payload of one packet of the PID and returns the sections it completed.
func (s *sectionAssembler) feed(payload []byte, pusi bool, emit func([]byte)) {
	if pusi {
		if len(payload) == 0 {
			s.reset()
			return
		}
		ptr := int(payload[0])
		rest := payload[1:]
		if ptr > len(rest) {
			s.reset()
			return
		}
		if s.want > 0 {
			s.add(rest[:ptr], emit)
		}
		s.reset()
		s.start(rest[ptr:], emit)
		return
	}
	if s.want > 0 {
		s.add(payload, emit)
	}
}

func (s *sectionAssembler) reset() { s.buf, s.want = s.buf[:0], 0 }

// start reads sections from b, which begins at a section start; several may follow in one packet.
func (s *sectionAssembler) start(b []byte, emit func([]byte)) {
	for len(b) >= 3 && b[0] != 0xFF {
		n := int(b[1]&0x0F)<<8 | int(b[2])
		total := 3 + n
		if total > MaxTableSection || n < 9 {
			s.reset()
			return
		}
		if len(b) < total {
			s.buf = append(s.buf[:0], b...)
			s.want = total
			return
		}
		emit(b[:total])
		b = b[total:]
	}
	if len(b) > 0 && len(b) < 3 && b[0] != 0xFF {
		// The three header bytes run into the next packet: keep them with an open length.
		s.buf = append(s.buf[:0], b...)
		s.want = -1
	}
}

func (s *sectionAssembler) add(b []byte, emit func([]byte)) {
	if s.want < 0 {
		s.buf = append(s.buf, b...)
		if len(s.buf) < 3 {
			return
		}
		pending := s.buf
		s.buf = nil
		s.want = 0
		s.start(pending, emit)
		return
	}
	need := s.want - len(s.buf)
	if need > len(b) {
		s.buf = append(s.buf, b...)
		return
	}
	s.buf = append(s.buf, b[:need]...)
	emit(s.buf)
	s.reset()
}

// checkSection validates the common header and the CRC of a long section and returns its body
// (after the 8 header bytes, before the CRC).
func checkSection(sec []byte, tableID byte) ([]byte, error) {
	if len(sec) < 12 || sec[0] != tableID || sec[1]&0x80 == 0 {
		return nil, ErrSection
	}
	n := int(sec[1]&0x0F)<<8 | int(sec[2])
	if 3+n != len(sec) {
		return nil, ErrSection
	}
	if crc32MPEG(sec) != 0 {
		return nil, ErrCRC
	}
	return sec[8 : len(sec)-4], nil
}

// PATEntry is one program of a PAT.
type PATEntry struct {
	Number uint16
	PMTPID uint16
}

// PAT is a decoded program association table (program 0, the network PID, left out).
type PAT struct {
	TransportStreamID uint16
	Version           uint8
	Programs          []PATEntry
}

// ParsePAT decodes a PAT section.
func ParsePAT(sec []byte) (PAT, error) {
	var p PAT
	body, err := checkSection(sec, tablePAT)
	if err != nil {
		return p, err
	}
	if len(body)%4 != 0 {
		return p, ErrSection
	}
	p.TransportStreamID = uint16(sec[3])<<8 | uint16(sec[4])
	p.Version = (sec[5] >> 1) & 0x1F
	for i := 0; i < len(body); i += 4 {
		num := uint16(body[i])<<8 | uint16(body[i+1])
		pid := uint16(body[i+2]&0x1F)<<8 | uint16(body[i+3])
		if num == 0 {
			continue
		}
		if len(p.Programs) == MaxPrograms {
			return PAT{}, ErrTooMany
		}
		p.Programs = append(p.Programs, PATEntry{Number: num, PMTPID: pid})
	}
	return p, nil
}

// Kind is what an elementary stream carries.
type Kind uint8

// Kinds of elementary streams.
const (
	KindData Kind = iota
	KindVideo
	KindAudio
	KindSubtitle
	KindTeletext
)

func (k Kind) String() string {
	switch k {
	case KindVideo:
		return "video"
	case KindAudio:
		return "audio"
	case KindSubtitle:
		return "subtitle"
	case KindTeletext:
		return "teletext"
	}
	return "data"
}

// Codec names, the same words as PlaybackCapabilities of the contract and ffprobe.
const (
	CodecH264        = "h264"
	CodecHEVC        = "hevc"
	CodecMPEG2Video  = "mpeg2video"
	CodecMPEG1Video  = "mpeg1video"
	CodecMP2         = "mp2"
	CodecAAC         = "aac"
	CodecAACLATM     = "aac_latm"
	CodecAC3         = "ac3"
	CodecEAC3        = "eac3"
	CodecDVBSubtitle = "dvb_subtitle"
	CodecDVBTeletext = "dvb_teletext"
)

// Stream is one elementary stream of a PMT.
type Stream struct {
	PID      uint16
	Type     uint8  // stream_type
	Codec    string // one of the Codec names, "" when unknown
	Kind     Kind
	Language string // ISO 639-2 code from the language descriptor, lower-case letters only; "" if none
}

// Program is a decoded program map table.
type Program struct {
	Number            uint16
	Version           uint8
	PCRPID            uint16 // NullPID when the program has no clock
	ConditionalAccess bool   // a CA descriptor in the program or a stream loop
	Streams           []Stream
}

// SameComposition reports whether p and q have the same PIDs with the same stream types and
// codecs, in the same order. A changed version or descriptor alone does not count (streaming
// 3.3).
func (p Program) SameComposition(q Program) bool {
	return p.PCRPID == q.PCRPID && slices.EqualFunc(p.Streams, q.Streams, func(a, b Stream) bool {
		return a.PID == b.PID && a.Type == b.Type && a.Codec == b.Codec
	})
}

// Video returns the first video stream, or false.
func (p Program) Video() (Stream, bool) { return p.first(KindVideo) }

// Audio returns the first audio stream, or false.
func (p Program) Audio() (Stream, bool) { return p.first(KindAudio) }

func (p Program) first(k Kind) (Stream, bool) {
	for _, s := range p.Streams {
		if s.Kind == k {
			return s, true
		}
	}
	return Stream{}, false
}

// Kind returns the kind of the stream on pid, and whether the program lists it.
func (p Program) Kind(pid uint16) (Kind, bool) {
	for _, s := range p.Streams {
		if s.PID == pid {
			return s.Kind, true
		}
	}
	return KindData, false
}

// ParsePMT decodes a PMT section.
func ParsePMT(sec []byte) (Program, error) {
	var p Program
	body, err := checkSection(sec, tablePMT)
	if err != nil {
		return p, err
	}
	p.Number = uint16(sec[3])<<8 | uint16(sec[4])
	p.Version = (sec[5] >> 1) & 0x1F
	if len(body) < 4 {
		return Program{}, ErrSection
	}
	p.PCRPID = uint16(body[0]&0x1F)<<8 | uint16(body[1])
	infoLen := int(body[2]&0x0F)<<8 | int(body[3])
	b := body[4:]
	if infoLen > len(b) {
		return Program{}, ErrSection
	}
	walkDescriptors(b[:infoLen], func(tag byte, _ []byte) {
		if tag == descCA {
			p.ConditionalAccess = true
		}
	})
	b = b[infoLen:]
	for len(b) > 0 {
		if len(b) < 5 {
			return Program{}, ErrSection
		}
		if len(p.Streams) == MaxStreams {
			return Program{}, ErrTooMany
		}
		s := Stream{Type: b[0], PID: uint16(b[1]&0x1F)<<8 | uint16(b[2])}
		esLen := int(b[3]&0x0F)<<8 | int(b[4])
		b = b[5:]
		if esLen > len(b) {
			return Program{}, ErrSection
		}
		classify(&s, b[:esLen], &p)
		b = b[esLen:]
		p.Streams = append(p.Streams, s)
	}
	return p, nil
}

// Descriptor tags the classification reads.
const (
	descCA           = 0x09
	descLanguage     = 0x0A
	descRegistration = 0x05
	descTeletext     = 0x56
	descSubtitling   = 0x59
	descAC3          = 0x6A
	descEAC3         = 0x7A
	descAAC          = 0x7C
	descVBITeletext  = 0x46
)

// walkDescriptors calls fn for each well-formed descriptor of a loop and stops at the first
// one that runs past the loop.
func walkDescriptors(b []byte, fn func(tag byte, data []byte)) {
	for len(b) >= 2 {
		n := int(b[1])
		if 2+n > len(b) {
			return
		}
		fn(b[0], b[2:2+n])
		b = b[2+n:]
	}
}

func classify(s *Stream, desc []byte, p *Program) {
	switch s.Type {
	case 0x01:
		s.Kind, s.Codec = KindVideo, CodecMPEG1Video
	case 0x02:
		s.Kind, s.Codec = KindVideo, CodecMPEG2Video
	case 0x1B:
		s.Kind, s.Codec = KindVideo, CodecH264
	case 0x24:
		s.Kind, s.Codec = KindVideo, CodecHEVC
	case 0x03, 0x04:
		s.Kind, s.Codec = KindAudio, CodecMP2
	case 0x0F:
		s.Kind, s.Codec = KindAudio, CodecAAC
	case 0x11:
		s.Kind, s.Codec = KindAudio, CodecAACLATM
	case 0x81:
		s.Kind, s.Codec = KindAudio, CodecAC3
	case 0x87:
		s.Kind, s.Codec = KindAudio, CodecEAC3
	}
	walkDescriptors(desc, func(tag byte, d []byte) {
		switch tag {
		case descCA:
			p.ConditionalAccess = true
		case descLanguage:
			if len(d) >= 3 && s.Language == "" {
				s.Language = language(d[:3])
			}
		case descTeletext, descVBITeletext:
			if len(d) >= 3 && s.Language == "" {
				s.Language = language(d[:3])
			}
		case descSubtitling:
			if len(d) >= 3 && s.Language == "" {
				s.Language = language(d[:3])
			}
		}
		if s.Type != 0x06 || s.Codec != "" {
			return
		}
		switch tag {
		case descAC3:
			s.Kind, s.Codec = KindAudio, CodecAC3
		case descEAC3:
			s.Kind, s.Codec = KindAudio, CodecEAC3
		case descAAC:
			s.Kind, s.Codec = KindAudio, CodecAAC
		case descSubtitling:
			s.Kind, s.Codec = KindSubtitle, CodecDVBSubtitle
		case descTeletext, descVBITeletext:
			s.Kind, s.Codec = KindTeletext, CodecDVBTeletext
		case descRegistration:
			if len(d) >= 4 {
				switch string(d[:4]) {
				case "AC-3":
					s.Kind, s.Codec = KindAudio, CodecAC3
				case "EAC3":
					s.Kind, s.Codec = KindAudio, CodecEAC3
				}
			}
		}
	})
}

// language keeps a language code only when it is three ASCII letters (a source decides the
// bytes; nothing else reaches a log or a page).
func language(b []byte) string {
	var out [3]byte
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z':
			out[i] = c
		case c >= 'A' && c <= 'Z':
			out[i] = c + 'a' - 'A'
		default:
			return ""
		}
	}
	return string(out[:])
}

// BuildPAT returns a PAT section with exactly one program.
func BuildPAT(tsid uint16, version uint8, program, pmtPID uint16) []byte {
	body := []byte{byte(program >> 8), byte(program & 0xFF), 0xE0 | byte(pmtPID>>8)&0x1F, byte(pmtPID & 0xFF)}
	return buildSection(tablePAT, tsid, version, body)
}

// buildSection returns a long section (syntax indicator set, section 0 of 0) with its CRC.
func buildSection(tableID byte, ext uint16, version uint8, body []byte) []byte {
	n := 5 + len(body) + 4
	sec := make([]byte, 0, 3+n)
	sec = append(sec, tableID, 0xB0|byte(n>>8&0x0F), byte(n&0xFF), byte(ext>>8), byte(ext&0xFF), 0xC1|(version&0x1F)<<1, 0, 0)
	sec = append(sec, body...)
	c := crc32MPEG(sec)
	return binary.BigEndian.AppendUint32(sec, c)
}

// PacketizeSection appends the packets that carry sec on pid (pointer_field 0, stuffed with
// 0xFF), with continuity counters from cc on; it returns dst and the next counter.
func PacketizeSection(dst []byte, pid uint16, cc uint8, sec []byte) ([]byte, uint8) {
	first := true
	for len(sec) > 0 || first {
		var p [PacketSize]byte
		p[0] = SyncByte
		p[1] = byte(pid >> 8 & 0x1F)
		p[2] = byte(pid & 0xFF)
		p[3] = 0x10 | cc&0x0F
		i := 4
		if first {
			p[1] |= 0x40
			p[4] = 0
			i = 5
		}
		n := copy(p[i:], sec)
		sec = sec[n:]
		for j := i + n; j < PacketSize; j++ {
			p[j] = 0xFF
		}
		dst = append(dst, p[:]...)
		cc = (cc + 1) & 0x0F
		first = false
	}
	return dst, cc
}

// StampTables appends copies of the table packets in tables (whole packets on a few PIDs) and
// gives each PID's copies counters that end at last[pid], the counter of the last packet of that
// PID before the insertion point: the stream that follows then continues without a counter error
// (architecture 3.2 point 4). A PID missing from last keeps its counters.
func StampTables(dst, tables []byte, last func(pid uint16) (uint8, bool)) []byte {
	start := len(dst)
	dst = append(dst, tables...)
	out := dst[start:]
	counts := map[uint16]int{}
	for i := 0; i+PacketSize <= len(out); i += PacketSize {
		counts[PID(out[i:])]++
	}
	seen := map[uint16]int{}
	for i := 0; i+PacketSize <= len(out); i += PacketSize {
		pid := PID(out[i:])
		cc, ok := last(pid)
		if !ok {
			continue
		}
		k := counts[pid] - 1 - seen[pid] // packets of this PID still to come
		seen[pid]++
		SetCC(out[i:], uint8((int(cc)-k)&0x0F))
	}
	return dst
}
