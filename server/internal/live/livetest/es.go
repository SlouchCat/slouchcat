package livetest

import "time"

// Frame is a kind of synthetic video picture.
type Frame int

// Picture kinds of the generators.
const (
	// H264IDR: SPS, PPS and an IDR slice. The SPS ends before frame_mbs_only_flag, so whether the
	// picture is interlaced stays unknown.
	H264IDR Frame = iota
	// H264Recovery: SEI with buffering period and recovery point, then an I slice (no IDR).
	H264Recovery
	// H264Intra: an I slice alone (no IDR, no SEI).
	H264Intra
	// H264P: a P slice.
	H264P
	// H264ParamSets: SPS and PPS repeated, no slice: no access point (5.4).
	H264ParamSets
	// H264EscapedIntra: an I slice whose header needs an emulation prevention byte.
	H264EscapedIntra
	// HEVCIDR, HEVCCRA, HEVCTrail, HEVCParamSets: HEVC pictures (VPS/SPS/PPS before the IRAP ones).
	HEVCIDR
	HEVCCRA
	HEVCTrail
	HEVCParamSets
	// MPEG2SeqI: sequence header, GOP header, I picture. MPEG2I: I picture without sequence
	// header. MPEG2P: P picture.
	MPEG2SeqI
	MPEG2I
	MPEG2P
	// H264IDRProgressive and H264IDRInterlaced: like H264IDR with a complete SPS of a High profile
	// 1920x1088 picture, frame_mbs_only_flag 1 (frames only) or 0 (MBAFF, interlaced).
	H264IDRProgressive
	H264IDRInterlaced
)

var startCode = []byte{0, 0, 0, 1}

func nal(b ...byte) []byte { return append(append([]byte(nil), startCode...), b...) }

// body is filler picture data without start code emulation.
func body(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 0xAA
	}
	return b
}

// Picture returns the elementary stream bytes of one picture of kind f, padded with size bytes of data.
func Picture(f Frame, size int) []byte {
	var out []byte
	add := func(b []byte) { out = append(out, b...) }
	sps := nal(0x67, 0x64, 0x00, 0x28, 0xAC, 0xD9, 0x40)
	// profile_idc 100 (High), constraints 0, level_idc 40, then the bits: seq_parameter_set_id 0
	// (1), chroma_format_idc 1 (010), bit depths 0 and 0 (1 1), qpprime 0, no scaling matrix (0),
	// log2_max_frame_num_minus4 0 (1), pic_order_cnt_type 0 (1), log2_max_pic_order_cnt_lsb_minus4 2
	// (011), max_num_ref_frames 4 (00101), gaps 0, pic_width_in_mbs_minus1 119 (0000001111000),
	// then pic_height_in_map_units_minus1, frame_mbs_only_flag and the rest. H264IDR's SPS is the
	// first seven of these bytes.
	// Progressive: height 67 (0000001000100), frame_mbs_only_flag 1, direct_8x8_inference 1, no
	// cropping, no VUI, stop bit.
	spsProgressive := nal(0x67, 0x64, 0x00, 0x28, 0xAC, 0xD9, 0x40, 0x78, 0x02, 0x26, 0x40)
	// Interlaced: height 33 map units of two macroblock rows (00000100010), frame_mbs_only_flag 0,
	// mb_adaptive_frame_field_flag 1, direct_8x8_inference 1, no cropping, no VUI, stop bit.
	spsInterlaced := nal(0x67, 0x64, 0x00, 0x28, 0xAC, 0xD9, 0x40, 0x78, 0x04, 0x4C, 0x80)
	pps := nal(0x68, 0xEE, 0x3C, 0x80)
	aud := nal(0x09, 0xF0)
	switch f {
	case H264IDR, H264IDRProgressive, H264IDRInterlaced:
		add(aud)
		switch f {
		case H264IDRProgressive:
			add(spsProgressive)
		case H264IDRInterlaced:
			add(spsInterlaced)
		default:
			add(sps)
		}
		add(pps)
		add(nal(0x65, 0x88, 0x84)) // first_mb 0, slice_type 7 (I)
	case H264Recovery:
		add(aud)
		// SEI: buffering_period (type 0, size 2), recovery_point (type 6, size 1), trailing bits.
		add(nal(0x06, 0x00, 0x02, 0xC0, 0x40, 0x06, 0x01, 0x84, 0x80))
		add(nal(0x41, 0x88, 0x84)) // non-IDR slice, slice_type 7 (I)
	case H264Intra:
		add(aud)
		add(nal(0x41, 0x88, 0x84))
	case H264P:
		add(aud)
		add(nal(0x41, 0x98, 0x84)) // slice_type 5 (P)
	case H264ParamSets:
		add(aud)
		add(sps)
		add(pps)
	case H264EscapedIntra:
		add(aud)
		// first_mb_in_slice with 22 leading zero bits: the bytes 00 00 02 need the 03 before 02.
		// After unescaping: 00 00 02 00 00 00 88: first_mb_in_slice with 22 leading zeros, then
		// slice_type 7 (0001000).
		add(nal(0x41, 0x00, 0x00, 0x03, 0x02, 0x00, 0x00, 0x03, 0x00, 0x88, 0x80))
	case HEVCIDR, HEVCCRA, HEVCTrail, HEVCParamSets:
		add(nal(35<<1, 0x01, 0x50)) // AUD
		if f != HEVCTrail {
			add(nal(32<<1, 0x01, 0x0C)) // VPS
			add(nal(33<<1, 0x01, 0x01)) // SPS
			add(nal(34<<1, 0x01, 0xC1)) // PPS
		}
		switch f {
		case HEVCIDR:
			add(nal(19<<1, 0x01, 0xAF))
		case HEVCCRA:
			add(nal(21<<1, 0x01, 0xAF))
		case HEVCTrail:
			add(nal(1<<1, 0x01, 0xAF))
		}
	case MPEG2SeqI, MPEG2I, MPEG2P:
		if f == MPEG2SeqI {
			add([]byte{0, 0, 1, 0xB3, 0x2D, 0x02, 0x40, 0x33, 0xFF, 0xFF, 0xE0, 0x18})
			add([]byte{0, 0, 1, 0xB8, 0x00, 0x08, 0x00, 0x40})
		}
		typ := byte(1)
		if f == MPEG2P {
			typ = 2
		}
		add([]byte{0, 0, 1, 0x00, 0x00, typ<<3 | 0x07, 0xFF, 0xF8})
		add([]byte{0, 0, 1, 0x01, 0x12})
	}
	add(body(size))
	return out
}

// Stream generates a continuous synthetic channel: one program (number 1, PMT on PMTPID) with an
// H.264 video PID carrying the PCR and an AAC audio PID, one picture per FrameDur, an IDR picture
// every GOP pictures and the PAT and PMT before each.
type Stream struct {
	M         *Muxer
	PMTPID    uint16
	Video     uint16 // PID of the video PES (and of the PCR); change PMT along with it
	Audio     uint16
	PMT       PMT
	FrameDur  time.Duration
	GOP       int
	FrameSize int    // video bytes per picture
	PCRBase   uint64 // 27 MHz PCR at stream time 0
	// Key is the picture kind at the start of a GOP (H264IDR by default).
	Key Frame
	n   int
	t   time.Duration
}

// Video and audio PIDs of a Stream.
const (
	VideoPID = 0x100
	AudioPID = 0x101
)

// NewStream returns a stream with 40 ms pictures, a GOP of 25 (1 s) and 2000 bytes per picture.
func NewStream() *Stream {
	return &Stream{
		M:      NewMuxer(),
		PMTPID: 0x1000,
		Video:  VideoPID,
		Audio:  AudioPID,
		PMT: PMT{Program: 1, PCRPID: VideoPID, Streams: []ES{
			{PID: VideoPID, Type: TypeH264}, {PID: AudioPID, Type: TypeAAC},
		}},
		FrameDur:  40 * time.Millisecond,
		GOP:       25,
		FrameSize: 2000,
		Key:       H264IDR,
	}
}

// Tables returns a PAT and the PMT.
func (s *Stream) Tables() []byte {
	return append(s.M.PAT(Program{Number: s.PMT.Program, PMTPID: s.PMTPID}), s.M.PMTPackets(s.PMTPID, s.PMT)...)
}

// Time is the stream time of the next picture.
func (s *Stream) Time() time.Duration { return s.t }

// PCR is the PCR of the next picture.
func (s *Stream) PCR() uint64 { return PCRAt(s.PCRBase, s.t) }

// Jump moves the stream clock by d without the time passing (a PCR discontinuity).
func (s *Stream) Jump(d time.Duration) { s.t += d }

// Next returns the packets of the next picture (with the tables first at a GOP start) and moves the
// stream clock by FrameDur.
func (s *Stream) Next() []byte {
	var out []byte
	kind := H264P
	if s.n%s.GOP == 0 {
		out = append(out, s.Tables()...)
		kind = s.Key
	}
	pcr := s.PCR()
	out = append(out, s.M.PES(s.Video, Picture(kind, s.FrameSize), &pcr)...)
	out = append(out, s.M.AudioPES(s.Audio, body(200))...)
	s.n++
	s.t += s.FrameDur
	return out
}

// Frames returns the packets of the next n pictures.
func (s *Stream) Frames(n int) []byte {
	var out []byte
	for range n {
		out = append(out, s.Next()...)
	}
	return out
}
