package mpegts

import (
	"errors"
	"math"
)

// VideoParams are the picture parameters read from the parameter sets of an entry point: what
// starts a new section when it changes (streaming 3.4). Zero Width and Height mean the
// parameter set could not be read.
type VideoParams struct {
	Codec      string
	Width      int
	Height     int
	Interlaced bool
}

// Known reports whether the size was read.
func (v VideoParams) Known() bool { return v.Width > 0 && v.Height > 0 }

// ErrParams reports a parameter set that could not be read.
var ErrParams = errors.New("mpegts: malformed parameter set")

// maxDimension bounds a decoded size; larger values are treated as unreadable.
const maxDimension = 16384

// bitReader reads bits from an RBSP (emulation prevention bytes removed).
type bitReader struct {
	b   []byte
	pos int // bit position
	err bool
}

func (r *bitReader) u(n int) uint32 {
	var v uint32
	for range n {
		if r.pos >= len(r.b)*8 {
			r.err = true
			return 0
		}
		v = v<<1 | uint32(r.b[r.pos/8]>>(7-r.pos%8)&1)
		r.pos++
	}
	return v
}

func (r *bitReader) flag() bool { return r.u(1) == 1 }

func (r *bitReader) skip(n int) {
	r.pos += n
	if r.pos > len(r.b)*8 {
		r.err = true
	}
}

// ue reads an unsigned Exp-Golomb value; more than 31 leading zeros is an error.
func (r *bitReader) ue() uint32 {
	zeros := 0
	for !r.err && r.u(1) == 0 {
		zeros++
		if zeros > 31 {
			r.err = true
			return 0
		}
	}
	if r.err {
		return 0
	}
	return (1<<zeros - 1) + r.u(zeros)
}

func (r *bitReader) se() int32 {
	v := r.ue()
	if v&1 == 1 {
		return int32(min((v+1)/2, math.MaxInt32))
	}
	return -int32(min(v/2, math.MaxInt32))
}

// rbsp removes the emulation prevention bytes (00 00 03) of a NAL unit payload.
func rbsp(nal []byte) []byte {
	out := make([]byte, 0, len(nal))
	zeros := 0
	for _, c := range nal {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// ParseH264SPS reads size and scan type from an H.264 sequence parameter set (the NAL unit with
// its one-byte header).
func ParseH264SPS(nal []byte) (VideoParams, error) {
	v := VideoParams{Codec: CodecH264}
	if len(nal) < 4 || nal[0]&0x1F != 7 {
		return v, ErrParams
	}
	r := &bitReader{b: rbsp(nal[1:])}
	profile := r.u(8)
	r.skip(16) // constraint flags, level
	r.ue()     // seq_parameter_set_id
	chroma := uint32(1)
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chroma = r.ue()
		if chroma > 3 {
			return v, ErrParams
		}
		if chroma == 3 {
			r.skip(1) // separate_colour_plane_flag
		}
		r.ue() // bit_depth_luma_minus8
		r.ue() // bit_depth_chroma_minus8
		r.skip(1)
		if r.flag() { // seq_scaling_matrix_present_flag
			lists := 8
			if chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if !r.flag() {
					continue
				}
				size := 16
				if i >= 6 {
					size = 64
				}
				last, next := int32(8), int32(8)
				for range size {
					if next != 0 {
						next = (last + r.se() + 256) % 256
					}
					if next != 0 {
						last = next
					}
					if r.err {
						return v, ErrParams
					}
				}
			}
		}
	}
	r.ue()          // log2_max_frame_num_minus4
	switch r.ue() { // pic_order_cnt_type
	case 0:
		r.ue()
	case 1:
		r.skip(1)
		r.se()
		r.se()
		n := r.ue()
		if n > 255 {
			return v, ErrParams
		}
		for range n {
			r.se()
		}
	}
	r.ue()    // max_num_ref_frames
	r.skip(1) // gaps_in_frame_num_value_allowed_flag
	wMbs := r.ue() + 1
	hMap := r.ue() + 1
	frameMbsOnly := r.flag()
	if !frameMbsOnly {
		r.skip(1) // mb_adaptive_frame_field_flag
	}
	r.skip(1) // direct_8x8_inference_flag
	var cl, cr, ct, cb uint32
	if r.flag() {
		cl, cr, ct, cb = r.ue(), r.ue(), r.ue(), r.ue()
	}
	if r.err || wMbs > maxDimension/16 || hMap > maxDimension/16 {
		return v, ErrParams
	}
	fieldFactor := uint32(2)
	if frameMbsOnly {
		fieldFactor = 1
	}
	cropX, cropY := uint32(1), fieldFactor
	switch chroma {
	case 1:
		cropX, cropY = 2, 2*fieldFactor
	case 2:
		cropX, cropY = 2, fieldFactor
	}
	w := int64(wMbs)*16 - int64(cropX)*(int64(cl)+int64(cr))
	h := int64(hMap)*16*int64(fieldFactor) - int64(cropY)*(int64(ct)+int64(cb))
	if w <= 0 || h <= 0 || w > maxDimension || h > maxDimension {
		return v, ErrParams
	}
	v.Width, v.Height, v.Interlaced = int(w), int(h), !frameMbsOnly
	return v, nil
}

// ParseHEVCSPS reads the size from an HEVC sequence parameter set (the NAL unit with its
// two-byte header); interlaced is the source flag of the general profile (interlaced and not
// progressive).
func ParseHEVCSPS(nal []byte) (VideoParams, error) {
	v := VideoParams{Codec: CodecHEVC}
	if len(nal) < 4 || (nal[0]>>1)&0x3F != 33 {
		return v, ErrParams
	}
	r := &bitReader{b: rbsp(nal[2:])}
	r.skip(4) // sps_video_parameter_set_id
	sub := int(r.u(3))
	r.skip(1)
	// profile_tier_level(1, sub): general part 88 bits plus general_level_idc; bits 40 and 41
	// are general_progressive_source_flag and general_interlaced_source_flag.
	r.skip(40)
	progressive, interlaced := r.flag(), r.flag()
	r.skip(54)
	profilePresent := make([]bool, sub)
	levelPresent := make([]bool, sub)
	for i := range sub {
		profilePresent[i] = r.flag()
		levelPresent[i] = r.flag()
	}
	if sub > 0 {
		r.skip(2 * (8 - sub))
	}
	for i := range sub {
		if profilePresent[i] {
			r.skip(88)
		}
		if levelPresent[i] {
			r.skip(8)
		}
	}
	r.ue() // sps_seq_parameter_set_id
	chroma := r.ue()
	if chroma > 3 {
		return v, ErrParams
	}
	if chroma == 3 {
		r.skip(1)
	}
	w, h := r.ue(), r.ue()
	var cl, cr, ct, cb uint32
	if r.flag() {
		cl, cr, ct, cb = r.ue(), r.ue(), r.ue(), r.ue()
	}
	if r.err {
		return v, ErrParams
	}
	subW, subH := int64(1), int64(1)
	switch chroma {
	case 1:
		subW, subH = 2, 2
	case 2:
		subW = 2
	}
	ww := int64(w) - subW*(int64(cl)+int64(cr))
	hh := int64(h) - subH*(int64(ct)+int64(cb))
	if ww <= 0 || hh <= 0 || ww > maxDimension || hh > maxDimension {
		return v, ErrParams
	}
	v.Width, v.Height, v.Interlaced = int(ww), int(hh), interlaced && !progressive
	return v, nil
}

// ParseMPEG2Sequence reads size and scan type from an MPEG-1 or MPEG-2 sequence header (the four
// bytes after the start code 00 00 01 B3) and an optional sequence extension (the bytes after
// 00 00 01 B5, nil when absent: MPEG-1, progressive).
func ParseMPEG2Sequence(codec string, seq, ext []byte) (VideoParams, error) {
	v := VideoParams{Codec: codec}
	if len(seq) < 4 {
		return v, ErrParams
	}
	w := int(seq[0])<<4 | int(seq[1]>>4)
	h := int(seq[1]&0x0F)<<8 | int(seq[2])
	if len(ext) >= 3 && ext[0]>>4 == 1 {
		v.Interlaced = ext[1]&0x08 == 0
		w |= int(ext[1]&0x01)<<13 | int(ext[2]>>7)<<12
		h |= int(ext[2]>>5&0x03) << 12
	}
	if w <= 0 || h <= 0 || w > maxDimension || h > maxDimension {
		return v, ErrParams
	}
	v.Width, v.Height = w, h
	return v, nil
}
