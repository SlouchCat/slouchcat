package ts

// RAP is the kind of a random access point (concept 31 section 5.4). The random_access_indicator
// of the adaptation field is only a hint and is not read.
type RAP uint8

// Kinds of random access points; RAPNone is none.
const (
	RAPNone RAP = iota
	// RAPIDR is an H.264 IDR picture or an HEVC IDR picture.
	RAPIDR
	// RAPRecovery is an H.264 I picture after a recovery point SEI.
	RAPRecovery
	// RAPIntra is an H.264 I picture alone, the fallback of sources without IDR or SEI.
	RAPIntra
	// RAPIRAP is an HEVC IRAP picture other than IDR (CRA, BLA).
	RAPIRAP
	// RAPSequence is an MPEG-2 (or MPEG-1) sequence header followed by an I picture.
	RAPSequence
)

// NoIDR reports whether the access point is no IDR picture; the administration counts those per
// channel (5.4).
func (r RAP) NoIDR() bool { return r != RAPNone && r != RAPIDR }

// nalHeadMax is how many bytes of a NAL unit (or MPEG-2 start code) the scanner collects to decide
// on it, across packet boundaries: the NAL header and the first SEI messages or slice header fields.
const nalHeadMax = 32

// codec is the video format the scanner reads.
type codec uint8

const (
	codecNone codec = iota
	codecH264
	codecHEVC
	codecMPEG2
)

func codecOf(streamType uint8) codec {
	switch streamType {
	case streamH264:
		return codecH264
	case streamHEVC:
		return codecHEVC
	case streamMPEG1Video, streamMPEG2Video:
		return codecMPEG2
	}
	return codecNone
}

// rapScanner decides, for each PES of the video PID, whether it starts with a random access point.
// It reads elementary stream bytes byte by byte, so start codes and headers that straddle packet
// boundaries are found without copying payloads. It decides on the first picture of a PES and
// skips the rest of it.
type rapScanner struct {
	codec    codec
	active   bool // scanning the current PES
	zeros    int  // zero bytes in a row (start code search)
	inHead   bool // collecting the head of a NAL unit
	head     [nalHeadMax]byte
	hn       int
	recovery bool // H.264: a recovery point SEI came before the first slice of this PES
	seq      bool // MPEG-2: a sequence header came before the first picture of this PES
}

// start begins a new PES.
func (s *rapScanner) start() {
	*s = rapScanner{codec: s.codec, active: s.codec != codecNone}
}

// stop ends the scan of the current PES without a decision.
func (s *rapScanner) stop() { s.active = false }

// verdict is what the scanner makes of the head of one unit so far.
type verdict uint8

const (
	more    verdict = iota // too few bytes yet
	skip                   // the unit decides nothing (parameter sets, SEI, delimiters): stop collecting it
	decided                // the unit decides the PES
)

// feed scans elementary stream bytes of the current PES. It returns the kind of access point and
// true once the PES is decided (RAPNone: it is not one). A unit is judged as soon as its head
// suffices, so a picture at the very end of a PES is decided in the packet that carries it.
func (s *rapScanner) feed(es []byte) (RAP, bool) {
	if !s.active {
		return RAPNone, false
	}
	for _, b := range es {
		if b == 0x01 && s.zeros >= 2 {
			if s.inHead {
				// The unit ended before its head sufficed: judge what there is.
				if k, v := s.eval(true); v == decided {
					return s.decide(k)
				}
			}
			s.inHead, s.hn, s.zeros = true, 0, 0
			continue
		}
		if b == 0 {
			s.zeros++
		} else {
			s.zeros = 0
		}
		if !s.inHead {
			continue
		}
		s.head[s.hn] = b
		s.hn++
		k, v := s.eval(s.hn == len(s.head))
		switch {
		case v == decided:
			return s.decide(k)
		case v == skip || s.hn == len(s.head):
			s.inHead = false
		}
	}
	return RAPNone, false
}

func (s *rapScanner) decide(k RAP) (RAP, bool) {
	s.active = false
	return k, true
}

// eval judges the collected head; final means no more bytes of the unit will come.
func (s *rapScanner) eval(final bool) (RAP, verdict) {
	h := s.head[:s.hn]
	switch s.codec {
	case codecH264:
		return s.evalH264(h, final)
	case codecHEVC:
		return evalHEVC(h)
	case codecMPEG2:
		return s.evalMPEG2(h, final)
	}
	return RAPNone, skip
}

func (s *rapScanner) evalH264(h []byte, final bool) (RAP, verdict) {
	if len(h) == 0 {
		return RAPNone, skip
	}
	switch h[0] & 0x1F {
	case 5: // IDR slice
		return RAPIDR, decided
	case 1, 2: // non-IDR slice, slice data partition A: both start with the slice header
		var buf [nalHeadMax]byte
		br := bitReader{b: unescape(buf[:0], h[1:])}
		_, ok := br.ue() // first_mb_in_slice
		st, ok2 := br.ue()
		if !ok || !ok2 {
			if final {
				return RAPNone, decided
			}
			return RAPNone, more
		}
		if st%5 == 2 || st%5 == 4 { // I or SI
			if s.recovery {
				return RAPRecovery, decided
			}
			return RAPIntra, decided
		}
		return RAPNone, decided
	case 3, 4: // partitions B and C carry no slice header
		return RAPNone, decided
	case 6: // SEI: look for a recovery point message (payload type 6)
		var buf [nalHeadMax]byte
		if seiHasRecoveryPoint(unescape(buf[:0], h[1:])) {
			s.recovery = true
			return RAPNone, skip
		}
		return RAPNone, more
	}
	return RAPNone, skip
}

func evalHEVC(h []byte) (RAP, verdict) {
	if len(h) == 0 {
		return RAPNone, skip
	}
	t := (h[0] >> 1) & 0x3F
	switch {
	case t == 19 || t == 20: // IDR_W_RADL, IDR_N_LP
		return RAPIDR, decided
	case t >= 16 && t <= 23: // BLA, CRA and reserved IRAP types
		return RAPIRAP, decided
	case t <= 9: // trailing, leading and sub-layer pictures
		return RAPNone, decided
	}
	return RAPNone, skip
}

func (s *rapScanner) evalMPEG2(h []byte, final bool) (RAP, verdict) {
	if len(h) == 0 {
		return RAPNone, skip
	}
	switch h[0] {
	case 0xB3: // sequence header
		s.seq = true
		return RAPNone, skip
	case 0x00: // picture start: temporal_reference (10 bits), picture_coding_type (3 bits)
		if len(h) < 3 {
			if final {
				return RAPNone, decided
			}
			return RAPNone, more
		}
		if s.seq && (h[2]>>3)&0x07 == 1 {
			return RAPSequence, decided
		}
		return RAPNone, decided
	}
	return RAPNone, skip
}

// seiHasRecoveryPoint walks the SEI messages of an unescaped SEI payload as far as it reaches.
func seiHasRecoveryPoint(b []byte) bool {
	for len(b) > 0 {
		typ := 0
		for len(b) > 0 && b[0] == 0xFF {
			typ += 255
			b = b[1:]
		}
		if len(b) == 0 {
			return false
		}
		typ += int(b[0])
		b = b[1:]
		size := 0
		for len(b) > 0 && b[0] == 0xFF {
			size += 255
			b = b[1:]
		}
		if len(b) == 0 {
			return typ == 6
		}
		size += int(b[0])
		b = b[1:]
		if typ == 6 {
			return true
		}
		if size >= len(b) {
			return false
		}
		b = b[size:]
	}
	return false
}

// unescape appends b to out without the emulation prevention bytes (0x03 after two zero bytes).
func unescape(out, b []byte) []byte {
	zeros := 0
	for _, x := range b {
		if zeros >= 2 && x == 0x03 {
			zeros = 0
			continue
		}
		if x == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, x)
	}
	return out
}

// bitReader reads Exp-Golomb codes from the start of a slice header.
type bitReader struct {
	b   []byte
	pos int // in bits
}

func (r *bitReader) bit() (uint32, bool) {
	if r.pos >= len(r.b)*8 {
		return 0, false
	}
	v := uint32(r.b[r.pos/8]>>(7-r.pos%8)) & 1
	r.pos++
	return v, true
}

// ue reads one unsigned Exp-Golomb code; false if the bytes end first or the code is longer than
// 31 bits (no valid slice header field is).
func (r *bitReader) ue() (uint32, bool) {
	lz := 0
	for {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		if b == 1 {
			break
		}
		lz++
		if lz > 31 {
			return 0, false
		}
	}
	v := uint32(0)
	for range lz {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		v = v<<1 | b
	}
	return (1<<lz - 1) + v, true
}
