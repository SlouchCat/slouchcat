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
	recovery bool    // H.264: a recovery point SEI came before the first slice of this PES
	seq      bool    // MPEG-2: a sequence header came before the first picture of this PES
	sps      spsScan // H.264: what the last SPS of this PES said; the checker takes it after feed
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
	case 7: // SPS: frame_mbs_only_flag says whether the pictures may be coded as fields
		var buf [nalHeadMax]byte
		r := parseSPS(unescape(buf[:0], h[1:]))
		if r == spsShort {
			if !final {
				return RAPNone, more
			}
			r = spsUnknown
		}
		s.sps = r
		return RAPNone, skip
	}
	return RAPNone, skip
}

// spsScan is what an H.264 SPS says about the picture structure.
type spsScan uint8

const (
	spsNone        spsScan = iota // no SPS seen
	spsProgressive                // frame_mbs_only_flag 1: frames only
	spsInterlaced                 // frame_mbs_only_flag 0: field pictures or MBAFF are possible
	spsUnknown                    // the SPS is invalid or ends before the flag
	spsShort                      // the bytes end before the flag; more may come
)

// highProfile reports whether an SPS of this profile_idc carries chroma_format_idc and the fields
// after it (ITU-T H.264 7.3.2.1.1).
func highProfile(p byte) bool {
	switch p {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		return true
	}
	return false
}

// parseSPS reads an unescaped SPS payload (after the NAL header byte) as far as frame_mbs_only_flag
// (ITU-T H.264 7.3.2.1.1). Scaling lists are skipped.
func parseSPS(b []byte) spsScan {
	if len(b) < 3 {
		return spsShort
	}
	r := bitReader{b: b[3:]} // after profile_idc, the constraint flags and level_idc
	short := false
	ue := func() uint32 {
		v, ok := r.ue()
		short = short || !ok
		return v
	}
	se := func() int64 {
		k := int64(ue())
		if k%2 == 1 {
			return (k + 1) / 2
		}
		return -k / 2
	}
	bit := func() uint32 {
		v, ok := r.bit()
		short = short || !ok
		return v
	}
	if ue() > 31 { // seq_parameter_set_id
		return spsUnknown
	}
	if highProfile(b[0]) {
		chroma := ue()
		if chroma > 3 {
			return spsUnknown
		}
		if chroma == 3 {
			bit() // separate_colour_plane_flag
		}
		ue()            // bit_depth_luma_minus8
		ue()            // bit_depth_chroma_minus8
		bit()           // qpprime_y_zero_transform_bypass_flag
		if bit() == 1 { // seq_scaling_matrix_present_flag
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if short {
					return spsShort
				}
				if bit() == 0 { // seq_scaling_list_present_flag
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				// scaling_list (7.3.2.1.1.1): only the deltas are read.
				last, next := int64(8), int64(8)
				for range size {
					if next != 0 {
						d := se()
						if short {
							return spsShort
						}
						if d < -128 || d > 127 {
							return spsUnknown
						}
						next = (last + d + 256) % 256
					}
					if next != 0 {
						last = next
					}
				}
			}
		}
	}
	ue()          // log2_max_frame_num_minus4
	switch ue() { // pic_order_cnt_type
	case 0:
		ue() // log2_max_pic_order_cnt_lsb_minus4
	case 1:
		bit() // delta_pic_order_always_zero_flag
		se()  // offset_for_non_ref_pic
		se()  // offset_for_top_to_bottom_field
		n := ue()
		if n > 255 {
			return spsUnknown
		}
		for range n {
			if short {
				return spsShort
			}
			se() // offset_for_ref_frame
		}
	case 2:
	default:
		if !short {
			return spsUnknown
		}
	}
	ue()  // max_num_ref_frames
	bit() // gaps_in_frame_num_value_allowed_flag
	ue()  // pic_width_in_mbs_minus1
	ue()  // pic_height_in_map_units_minus1
	frameMBSOnly := bit()
	switch {
	case short:
		return spsShort
	case frameMBSOnly == 0:
		return spsInterlaced
	}
	return spsProgressive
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

// bitReader reads Exp-Golomb codes from the start of a slice header or an SPS.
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
