package mpegts

import "errors"

// Limits of the picture scanner (architecture 3.2 point 6, security 7.4).
const (
	// MaxPictureScan is how many bytes of a picture the scanner reads at most to find its first
	// picture element; a picture without one in this span is no entry point unless flagged.
	MaxPictureScan = 256 << 10
	// MaxParameterSet is the longest parameter set (SPS, sequence header) the scanner keeps.
	MaxParameterSet = 4 << 10
	// AudioEntrySpacing is the least distance of two entry points of a program without video
	// (every audio frame could start a reader; one per second is enough).
	AudioEntrySpacing = ClockRate
)

// Picture is the classification of one access unit of the indexed track (the first video
// stream, or the first audio stream of a program without video).
type Picture struct {
	PID    uint16
	Packet int64 // index of the packet that starts its PES, counted by the Analyzer
	HasPTS bool
	PTS    int64 // 33 bits
	HasDTS bool
	DTS    int64

	// RandomAccess is the random_access_indicator of the first packet.
	RandomAccess bool
	// Keyframe: a random access point whose parameter sets come with it (streaming 3.2 points
	// 1 to 3): H.264 IDR or recovery point with SPS and PPS, HEVC IRAP with VPS, SPS and PPS,
	// MPEG-2 I picture after a sequence header; every entry of a program without video.
	Keyframe bool
	// Open: an entry point with leading pictures that cannot be decoded at the start (HEVC CRA
	// and BLA with leading pictures, MPEG-2 without closed GOP, H.264 recovery point).
	Open bool
	// Params are read from the parameter sets of a keyframe (zero when unreadable).
	Params VideoParams

	// Tables is the PAT and PMT in force at the start of the picture, with the counters of the
	// last packet on each of their PIDs before it (for StampTables).
	Tables *Tables
	PATCC  int16 // −1 when no packet was seen on the PID yet
	PMTCC  int16
}

// unit types the scanner tracks, per codec
const (
	unitNone = iota
	unitSPS
	unitPPS
	unitVPS
	unitSEI
	unitVCL
	unitSeqHeader
	unitSeqExt
	unitGOP
	unitPicture
	unitOther
)

// scanner classifies the access units of one PID. It reads each PES from its start up to the
// first picture element, with start codes across packet boundaries, and keeps nothing longer
// than MaxParameterSet.
type scanner struct {
	codec string
	audio bool

	active  bool // a picture is open and undecided
	pic     Picture
	hdr     []byte // PES header bytes collected so far
	hdrDone bool
	scanned int

	zeros    int
	hdrNeed  int // bytes of the unit header still to read after a start code
	unitHdr  [2]byte
	unitHdrN int
	unit     int
	unitRaw  int // codec-specific type
	collect  []byte
	keep     bool // collect the current unit
	keepMax  int
	keepAll  bool // a unit longer than keepMax is unreadable (parameter sets); otherwise its head is enough
	runStart int  // length of collect where the current run of zero bytes began

	sps, pps, vps, seq, gop, closedGOP, recovery bool
	spsNAL, seqHdr, seqExt                       []byte

	lastAudioPTS int64
	haveAudioPTS bool
}

func newScanner(codec string, audio bool) *scanner {
	return &scanner{codec: codec, audio: audio}
}

func (s *scanner) headerLen() int {
	if s.codec == CodecHEVC {
		return 2
	}
	return 1
}

// start opens a new picture at packet n; the previous one, if undecided, is decided first.
func (s *scanner) start(n int64, rai bool, emit func(Picture)) {
	if s.active {
		s.decide(false, emit)
	}
	*s = scanner{codec: s.codec, audio: s.audio, hdr: s.hdr[:0], collect: s.collect[:0],
		lastAudioPTS: s.lastAudioPTS, haveAudioPTS: s.haveAudioPTS, spsNAL: s.spsNAL[:0],
		seqHdr: s.seqHdr[:0], seqExt: s.seqExt[:0]}
	s.active = true
	s.pic = Picture{Packet: n, RandomAccess: rai}
}

// feed scans payload of the open picture.
func (s *scanner) feed(payload []byte, emit func(Picture)) {
	if !s.active {
		return
	}
	if !s.hdrDone {
		need := MaxPESHeader - len(s.hdr)
		take := min(need, len(payload))
		s.hdr = append(s.hdr, payload[:take]...)
		h, err := ParsePESHeader(s.hdr)
		switch {
		case errors.Is(err, ErrShortPacket) && len(s.hdr) < MaxPESHeader:
			return
		case err != nil:
			s.decide(false, emit)
			return
		}
		s.hdrDone = true
		s.pic.HasPTS, s.pic.PTS, s.pic.HasDTS, s.pic.DTS = h.HasPTS, h.PTS, h.HasDTS, h.DTS
		consumed := h.HeaderLength - (len(s.hdr) - take)
		if consumed < 0 || consumed > len(payload) {
			s.decide(false, emit)
			return
		}
		payload = payload[consumed:]
		if s.audio {
			s.decideAudio(emit)
			return
		}
	}
	s.scan(payload, emit)
}

func (s *scanner) scan(es []byte, emit func(Picture)) {
	for _, c := range es {
		if !s.active {
			return
		}
		s.scanned++
		if s.scanned > MaxPictureScan {
			s.decide(false, emit)
			return
		}
		if s.hdrNeed > 0 {
			s.unitHdr[s.unitHdrN] = c
			s.unitHdrN++
			s.hdrNeed--
			if s.hdrNeed == 0 {
				s.beginUnit(emit)
			}
			s.track(c)
			continue
		}
		if c == 0 && s.zeros == 0 {
			s.runStart = len(s.collect)
		}
		if s.keep {
			if len(s.collect) < s.keepMax {
				s.collect = append(s.collect, c)
			} else if s.unit == unitVCL || s.unit == unitPicture {
				s.decide(true, emit)
				return
			} else if s.keepAll {
				s.keep = false // too long: dropped, the parameter set stays unreadable
				s.collect = s.collect[:0]
			}
		}
		if c == 1 && s.zeros >= 2 {
			s.endUnit(emit)
			if !s.active {
				return
			}
			s.hdrNeed, s.unitHdrN = s.headerLen(), 0
			s.zeros = 0
			continue
		}
		s.track(c)
	}
}

func (s *scanner) track(c byte) {
	if c == 0 {
		s.zeros++
	} else {
		s.zeros = 0
	}
}

// endUnit closes the unit before a start code: its collected bytes end with the zero run and
// the 01 of the start code (when there was room for them), which are cut off.
func (s *scanner) endUnit(emit func(Picture)) {
	if s.keep {
		s.finishUnit(s.collect[:min(s.runStart, len(s.collect))], emit)
	}
	s.keep = false
	s.collect = s.collect[:0]
	s.unit = unitNone
}

func (s *scanner) finishUnit(b []byte, emit func(Picture)) {
	switch s.unit {
	case unitSPS:
		s.spsNAL = append(s.spsNAL[:0], b...)
	case unitSEI:
		if s.codec == CodecH264 && seiHasRecoveryPoint(b) {
			s.recovery = true
		}
	case unitSeqHeader:
		s.seqHdr = append(s.seqHdr[:0], b...)
	case unitSeqExt:
		if len(b) > 0 && b[0]>>4 == 1 {
			s.seqExt = append(s.seqExt[:0], b...)
		}
	case unitGOP:
		if len(b) >= 4 {
			s.gop, s.closedGOP = true, b[3]&0x40 != 0
		}
	case unitVCL, unitPicture:
		s.decide(true, emit)
	}
}

// beginUnit classifies the unit whose header was just read.
func (s *scanner) beginUnit(emit func(Picture)) {
	s.unit, s.keep, s.keepMax, s.keepAll = unitOther, false, 0, false
	switch s.codec {
	case CodecH264:
		t := int(s.unitHdr[0] & 0x1F)
		s.unitRaw = t
		switch {
		case t == 7:
			s.sps = true
			s.unit, s.keep, s.keepMax, s.keepAll = unitSPS, true, MaxParameterSet, true
			s.collect = append(s.collect[:0], s.unitHdr[0])
		case t == 8:
			s.pps = true
		case t == 6:
			s.unit, s.keep, s.keepMax, s.keepAll = unitSEI, true, MaxParameterSet, true
			s.collect = s.collect[:0]
		case t >= 1 && t <= 5:
			// first_mb_in_slice and slice_type need a few bytes of the slice header.
			s.unit, s.keep, s.keepMax = unitVCL, true, 8
			s.collect = s.collect[:0]
		}
	case CodecHEVC:
		t := int(s.unitHdr[0]>>1) & 0x3F
		s.unitRaw = t
		switch {
		case t == 32:
			s.vps = true
		case t == 33:
			s.sps = true
			s.unit, s.keep, s.keepMax, s.keepAll = unitSPS, true, MaxParameterSet, true
			s.collect = append(s.collect[:0], s.unitHdr[0], s.unitHdr[1])
		case t == 34:
			s.pps = true
		case t <= 31:
			s.unit = unitVCL
			s.decide(true, emit)
		}
	case CodecMPEG2Video, CodecMPEG1Video:
		t := int(s.unitHdr[0])
		s.unitRaw = t
		switch t {
		case 0xB3:
			s.seq = true
			s.unit, s.keep, s.keepMax = unitSeqHeader, true, 8
			s.collect = s.collect[:0]
		case 0xB5:
			s.unit, s.keep, s.keepMax = unitSeqExt, true, 6
			s.collect = s.collect[:0]
		case 0xB8:
			s.unit, s.keep, s.keepMax = unitGOP, true, 4
			s.collect = s.collect[:0]
		case 0x00:
			s.unit, s.keep, s.keepMax = unitPicture, true, 2
			s.collect = s.collect[:0]
		}
	default:
		s.decide(false, emit)
	}
}

// decide classifies the open picture and emits it. vcl: the first picture element was reached
// (its first bytes are in collect for H.264 and MPEG-2).
func (s *scanner) decide(vcl bool, emit func(Picture)) {
	if !s.active {
		return
	}
	s.active = false
	p := s.pic
	rap, open := false, true
	params := false
	switch s.codec {
	case CodecH264:
		params = s.sps && s.pps
		if vcl {
			switch s.unitRaw {
			case 5:
				rap, open = true, false
			case 1, 2:
				if (s.recovery || p.RandomAccess) && h264IntraSlice(s.collect) {
					rap = true
				}
			}
		}
	case CodecHEVC:
		params = s.vps && s.sps && s.pps
		if vcl && s.unitRaw >= 16 && s.unitRaw <= 23 {
			rap = true
			open = s.unitRaw != 19 && s.unitRaw != 20 && s.unitRaw != 18
		}
	case CodecMPEG2Video, CodecMPEG1Video:
		params = s.seq
		if vcl && len(s.collect) >= 2 && (s.collect[1]>>3)&0x07 == 1 {
			rap = true
			open = !s.gop || !s.closedGOP
		}
	}
	if !vcl && p.RandomAccess {
		rap = true // flagged, but no picture element within reach: trust the flag, as open
	}
	p.Keyframe = rap && params
	p.Open = open
	if p.Keyframe {
		p.Params = s.params()
	}
	emit(p)
}

func (s *scanner) params() VideoParams {
	var v VideoParams
	var err error
	switch s.codec {
	case CodecH264:
		v, err = ParseH264SPS(s.spsNAL)
	case CodecHEVC:
		v, err = ParseHEVCSPS(s.spsNAL)
	default:
		v, err = ParseMPEG2Sequence(s.codec, s.seqHdr, s.seqExt)
	}
	if err != nil {
		return VideoParams{Codec: s.codec}
	}
	return v
}

// decideAudio emits an entry point for a program without video, at most one per
// AudioEntrySpacing of presentation time.
func (s *scanner) decideAudio(emit func(Picture)) {
	s.active = false
	p := s.pic
	if !p.HasPTS {
		return
	}
	if s.haveAudioPTS {
		if d := WrapDiff(s.lastAudioPTS, p.PTS); d >= 0 && d < AudioEntrySpacing {
			return
		}
	}
	s.lastAudioPTS, s.haveAudioPTS = p.PTS, true
	p.Keyframe, p.Open, p.Params = true, false, VideoParams{Codec: s.codec}
	emit(p)
}

// h264IntraSlice reports whether the slice header in b (after the NAL header) is an I or SI
// slice.
func h264IntraSlice(b []byte) bool {
	r := &bitReader{b: rbsp(b)}
	r.ue() // first_mb_in_slice
	t := r.ue()
	return !r.err && (t%5 == 2 || t%5 == 4)
}

// seiHasRecoveryPoint reports whether an H.264 SEI payload (after the NAL header) holds a
// recovery point message (payload type 6).
func seiHasRecoveryPoint(b []byte) bool {
	b = rbsp(b)
	for len(b) > 1 {
		t, n := 0, 0
		for len(b) > 0 && b[0] == 0xFF {
			t += 255
			b = b[1:]
		}
		if len(b) == 0 {
			return false
		}
		t += int(b[0])
		b = b[1:]
		for len(b) > 0 && b[0] == 0xFF {
			n += 255
			b = b[1:]
		}
		if len(b) == 0 {
			return false
		}
		n += int(b[0])
		b = b[1:]
		if t == 6 {
			return true
		}
		if n > len(b) {
			return false
		}
		b = b[n:]
	}
	return false
}
