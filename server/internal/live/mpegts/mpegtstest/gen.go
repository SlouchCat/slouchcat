// Package mpegtstest writes synthetic MPEG-TS streams for the tests of the live packages: one
// program with a video track (H.264, HEVC or MPEG-2, keyframes at a fixed GOP length, closed or
// open) and AAC audio tracks, PAT and PMT, PCR, timestamps from any start value (also just before
// the 33-bit wrap), jumps and changes of size. No real media and no files of others: every byte is
// made here. It shares no code with package mpegts, so the tests check the parser against an
// independent writer. Import it only from _test.go files.
package mpegtstest

import "time"

// Video codecs of the generator.
const (
	H264  = "h264"
	HEVC  = "hevc"
	MPEG2 = "mpeg2video"
	None  = "none"
)

// Config describes a stream. The zero value of a field takes the default in parentheses.
type Config struct {
	Video      string        // codec ("" = H264); None for a program without video
	Width      int           // (1280)
	Height     int           // (720)
	Interlaced bool          // field coding (H.264, MPEG-2) or the interlaced source flag (HEVC)
	FPS        int           // frames per second (25)
	GOP        time.Duration // distance of keyframes (2 s)
	OpenGOP    bool          // keyframes are open entry points (H.264 recovery point, HEVC CRA, MPEG-2 without closed GOP)
	NoParams   bool          // keyframes without parameter sets in the same picture
	NoRAI      bool          // do not set random_access_indicator on keyframes
	KeyBytes   int           // size of a keyframe's picture data (20000)
	FrameBytes int           // size of another picture's data (4000)
	Audio      int           // number of AAC tracks (1); −1 for none
	AudioBytes int           // size of one audio frame (400)
	Program    uint16        // program number (1)
	TSID       uint16        // transport stream id (1)
	PMTPID     uint16        // (0x1000)
	VideoPID   uint16        // (0x100)
	AudioPID   uint16        // first audio PID (0x101), the others follow
	PCROnAudio bool          // the PCR rides on the first audio PID instead of the video PID
	StartPTS   int64         // PTS of the first frame, 33 bits (900000)
	Languages  []string      // language codes of the audio tracks
}

// lo is the low byte of v (bit fields are packed from wider values everywhere here).
func lo[T ~int | ~int64 | ~uint16 | ~uint32 | ~uint64 | ~uint8](v T) byte { return byte(v & 0xFF) }

// Generator writes the stream frame by frame. Not safe for concurrent use.
type Generator struct {
	cfg    Config
	frame  int64 // frames written
	pts    int64 // PTS of the next frame, unbounded; written modulo 2³³
	cc     map[uint16]uint8
	sinceK int // frames since the last keyframe
	gopN   int
	// Version of the PMT; bump it with SetPMTVersion.
	pmtVersion uint8
	extra      []streamEntry
	scrambled  bool
}

type streamEntry struct {
	typ  byte
	pid  uint16
	desc []byte
}

// New returns a generator for cfg.
func New(cfg Config) *Generator {
	if cfg.Video == "" {
		cfg.Video = H264
	}
	def := func(v *int, d int) {
		if *v == 0 {
			*v = d
		}
	}
	def(&cfg.Width, 1280)
	def(&cfg.Height, 720)
	def(&cfg.FPS, 25)
	def(&cfg.KeyBytes, 20000)
	def(&cfg.FrameBytes, 4000)
	def(&cfg.AudioBytes, 400)
	if cfg.Audio == 0 {
		cfg.Audio = 1
	}
	if cfg.Audio < 0 {
		cfg.Audio = 0
	}
	if cfg.GOP == 0 {
		cfg.GOP = 2 * time.Second
	}
	if cfg.Program == 0 {
		cfg.Program = 1
	}
	if cfg.TSID == 0 {
		cfg.TSID = 1
	}
	if cfg.PMTPID == 0 {
		cfg.PMTPID = 0x1000
	}
	if cfg.VideoPID == 0 {
		cfg.VideoPID = 0x100
	}
	if cfg.AudioPID == 0 {
		cfg.AudioPID = 0x101
	}
	if cfg.StartPTS == 0 {
		cfg.StartPTS = 900000
	}
	g := &Generator{cfg: cfg, pts: cfg.StartPTS, cc: map[uint16]uint8{}}
	g.gopN = max(int(cfg.GOP*time.Duration(cfg.FPS)/time.Second), 1)
	return g
}

// Config returns the configuration with its defaults.
func (g *Generator) Config() Config { return g.cfg }

// FrameTicks is the duration of one frame in 90-kHz ticks.
func (g *Generator) FrameTicks() int64 { return int64(90000 / g.cfg.FPS) }

// PTS returns the PTS (unbounded) of the next frame.
func (g *Generator) PTS() int64 { return g.pts }

// Frames returns how many frames were written.
func (g *Generator) Frames() int64 { return g.frame }

// Jump moves the timestamps of the following frames by d ticks (a discontinuity of the source).
func (g *Generator) Jump(d int64) { g.pts += d }

// SetSize changes the picture size from the next keyframe on, and forces one.
func (g *Generator) SetSize(w, h int) {
	g.cfg.Width, g.cfg.Height = w, h
	g.sinceK = 0
}

// AddStream adds an elementary stream to the PMT (a new audio track mid-stream) and bumps its
// version.
func (g *Generator) AddStream(streamType byte, pid uint16) {
	g.extra = append(g.extra, streamEntry{typ: streamType, pid: pid})
	g.pmtVersion = (g.pmtVersion + 1) & 0x1F
}

// SetOpenGOP switches the following keyframes between open and closed entry points.
func (g *Generator) SetOpenGOP(open bool) { g.cfg.OpenGOP = open }

// SetFrameBytes changes the size of the following pictures (a change of bitrate).
func (g *Generator) SetFrameBytes(key, other int) { g.cfg.KeyBytes, g.cfg.FrameBytes = key, other }

// SetScrambled marks the following video and audio packets as scrambled
// (transport_scrambling_control 10).
func (g *Generator) SetScrambled(on bool) { g.scrambled = on }

// SetPMTVersion bumps the PMT version without changing its composition.
func (g *Generator) SetPMTVersion(v uint8) { g.pmtVersion = v & 0x1F }

// Seconds writes d worth of frames.
func (g *Generator) Seconds(d time.Duration) []byte {
	var out []byte
	n := int(d * time.Duration(g.cfg.FPS) / time.Second)
	for range n {
		out = append(out, g.Frame()...)
	}
	return out
}

// Frame writes the packets of one frame period: PAT and PMT before every keyframe and at least
// every 10 frames, the video picture (with PCR on its first packet), one audio frame per track.
func (g *Generator) Frame() []byte {
	var out []byte
	key := g.cfg.Video != None && g.sinceK == 0
	if key || g.frame%10 == 0 {
		out = g.tables(out)
	}
	pts := g.pts & (1<<33 - 1)
	dts := (g.pts - g.FrameTicks()) & (1<<33 - 1)
	pcr := (g.pts - 2*g.FrameTicks() - 9000) & (1<<33 - 1)
	if g.cfg.Video != None {
		es := g.picture(key)
		pcrHere := !g.cfg.PCROnAudio
		out = g.pes(out, g.cfg.VideoPID, 0xE0, es, pts, dts, true, pcrHere, pcr, key && !g.cfg.NoRAI)
	}
	for i := range g.cfg.Audio {
		pcrHere := i == 0 && (g.cfg.PCROnAudio || g.cfg.Video == None)
		out = g.pes(out, g.cfg.AudioPID+uint16(i), 0xC0, g.adts(), pts, 0, false, pcrHere, pcr, false)
	}
	g.frame++
	g.pts += g.FrameTicks()
	g.sinceK++
	if g.sinceK >= g.gopN {
		g.sinceK = 0
	}
	return out
}

// VideoPES returns one video PES packet (header and picture) as the generator would write it,
// for tests that feed a scanner directly. It does not advance the stream.
func (g *Generator) VideoPES(key bool) []byte {
	pts := g.pts & (1<<33 - 1)
	hdr := make([]byte, 19)
	copy(hdr, []byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0xC0, 10})
	putTS(hdr[9:], 3, pts)
	putTS(hdr[14:], 1, (g.pts-g.FrameTicks())&(1<<33-1))
	return append(hdr, g.picture(key)...)
}

// ---- tables

func (g *Generator) tables(out []byte) []byte {
	pat := section(0x00, g.cfg.TSID, 0, []byte{lo(g.cfg.Program >> 8), lo(g.cfg.Program), 0xE0 | lo(g.cfg.PMTPID>>8), lo(g.cfg.PMTPID)})
	out = g.psi(out, 0, pat)
	pcrPID := g.cfg.VideoPID
	if g.cfg.PCROnAudio || g.cfg.Video == None {
		pcrPID = g.cfg.AudioPID
	}
	body := []byte{0xE0 | lo(pcrPID>>8), lo(pcrPID), 0xF0, 0}
	if g.cfg.Video != None {
		t := map[string]byte{H264: 0x1B, HEVC: 0x24, MPEG2: 0x02}[g.cfg.Video]
		body = append(body, t, 0xE0|lo(g.cfg.VideoPID>>8), lo(g.cfg.VideoPID), 0xF0, 0)
	}
	for i := range g.cfg.Audio {
		pid := g.cfg.AudioPID + uint16(i)
		var desc []byte
		if i < len(g.cfg.Languages) {
			desc = append([]byte{0x0A, 4}, []byte(g.cfg.Languages[i])...)
			desc = append(desc, 0)
		}
		body = append(body, 0x0F, 0xE0|lo(pid>>8), lo(pid), 0xF0|lo(len(desc)>>8), lo(len(desc)))
		body = append(body, desc...)
	}
	for _, e := range g.extra {
		body = append(body, e.typ, 0xE0|lo(e.pid>>8), lo(e.pid), 0xF0|lo(len(e.desc)>>8), lo(len(e.desc)))
		body = append(body, e.desc...)
	}
	return g.psi(out, g.cfg.PMTPID, section(0x02, g.cfg.Program, g.pmtVersion, body))
}

func section(table byte, ext uint16, version uint8, body []byte) []byte {
	n := 5 + len(body) + 4
	s := []byte{table, 0xB0 | lo(n>>8), lo(n), lo(ext >> 8), lo(ext), 0xC1 | version<<1, 0, 0}
	s = append(s, body...)
	c := CRC(s)
	return append(s, lo(c>>24), lo(c>>16), lo(c>>8), lo(c))
}

// CRC is the CRC-32 of MPEG-2 sections, written out here a second time on purpose.
func CRC(b []byte) uint32 {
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

func (g *Generator) psi(out []byte, pid uint16, sec []byte) []byte {
	payload := append([]byte{0}, sec...)
	first := true
	for len(payload) > 0 {
		var p [188]byte
		p[0] = 0x47
		p[1] = lo(pid >> 8)
		if first {
			p[1] |= 0x40
		}
		p[2] = lo(pid)
		p[3] = 0x10 | g.nextCC(pid)
		n := copy(p[4:], payload)
		payload = payload[n:]
		for i := 4 + n; i < 188; i++ {
			p[i] = 0xFF
		}
		out = append(out, p[:]...)
		first = false
	}
	return out
}

func (g *Generator) nextCC(pid uint16) uint8 {
	c := g.cc[pid]
	g.cc[pid] = (c + 1) & 0x0F
	return c
}

// ---- PES

func putTS(b []byte, marker byte, ts int64) {
	b[0] = marker<<4 | lo(ts>>29)&0x0E | 1
	b[1] = lo(ts >> 22)
	b[2] = lo(ts>>14) | 1
	b[3] = lo(ts >> 7)
	b[4] = lo(ts<<1) | 1
}

func (g *Generator) pes(out []byte, pid uint16, sid byte, es []byte, pts, dts int64, video, pcrHere bool, pcr int64, rai bool) []byte {
	var hdr []byte
	if video {
		hdr = make([]byte, 19)
		copy(hdr, []byte{0, 0, 1, sid, 0, 0, 0x80, 0xC0, 10})
		putTS(hdr[9:], 3, pts)
		putTS(hdr[14:], 1, dts)
	} else {
		hdr = make([]byte, 14)
		n := 8 + len(es)
		copy(hdr, []byte{0, 0, 1, sid, lo(n >> 8), lo(n), 0x80, 0x80, 5})
		putTS(hdr[9:], 2, pts)
	}
	payload := append(hdr, es...)
	first := true
	for len(payload) > 0 {
		var p [188]byte
		p[0] = 0x47
		p[1] = lo(pid >> 8)
		if first {
			p[1] |= 0x40
		}
		p[2] = lo(pid)
		var af []byte
		if first && (pcrHere || rai) {
			flags := lo(0)
			if rai {
				flags |= 0x40
			}
			af = []byte{flags}
			if pcrHere {
				af[0] |= 0x10
				af = append(af, lo(pcr>>25), lo(pcr>>17), lo(pcr>>9), lo(pcr>>1), lo(pcr<<7)|0x7E, 0)
			}
		}
		room := 184
		if af != nil {
			room -= 1 + len(af)
		}
		if len(payload) < room {
			// stuff through the adaptation field
			if af == nil {
				af = []byte{}
				room--
			}
			pad := room - len(payload)
			if len(af) == 0 && pad > 0 {
				af = append(af, 0)
				pad--
			}
			for range pad {
				af = append(af, 0xFF)
			}
		}
		i := 4
		if af != nil {
			p[3] = 0x30 | g.nextCC(pid)
			p[4] = lo(len(af))
			copy(p[5:], af)
			i = 5 + len(af)
		} else {
			p[3] = 0x10 | g.nextCC(pid)
		}
		n := copy(p[i:], payload)
		payload = payload[n:]
		if g.scrambled {
			p[3] |= 0x80
		}
		out = append(out, p[:]...)
		first = false
	}
	return out
}

func (g *Generator) adts() []byte {
	n := g.cfg.AudioBytes
	b := []byte{0xFF, 0xF1, 0x50, 0x80 | lo(n>>11&3), lo(n >> 3), lo(n<<5) | 0x1F, 0xFC}
	for len(b) < n {
		b = append(b, 0x5A)
	}
	return b
}

// ---- video elementary streams

func filler(b []byte, n int) []byte {
	for range n {
		b = append(b, 0x55)
	}
	return b
}

func (g *Generator) picture(key bool) []byte {
	size := g.cfg.FrameBytes
	if key {
		size = g.cfg.KeyBytes
	}
	params := key && !g.cfg.NoParams
	switch g.cfg.Video {
	case HEVC:
		b := []byte{0, 0, 0, 1, 0x46, 0x01, 0x50}
		if params {
			b = append(b, 0, 0, 0, 1, 0x40, 0x01, 0x0C, 0x01, 0xFF, 0xFF)
			b = append(b, 0, 0, 0, 1)
			b = append(b, nal(append([]byte{0x42, 0x01}, g.hevcSPS()...))...)
			b = append(b, 0, 0, 0, 1, 0x44, 0x01, 0xC1, 0x72)
		}
		t := lo(1) // TRAIL_R
		if key {
			t = 19 // IDR_W_RADL
			if g.cfg.OpenGOP {
				t = 21 // CRA
			}
		}
		b = append(b, 0, 0, 1, t<<1, 0x01, 0xAF)
		return filler(b, size)
	case MPEG2:
		var b []byte
		if params {
			w, h := g.cfg.Width, g.cfg.Height
			b = append(b, 0, 0, 1, 0xB3, lo(w>>4), lo(w<<4)|lo(h>>8&0x0F), lo(h), 0x13, 0xFF, 0xFF, 0xE0, 0x18)
			prog := lo(0x08)
			if g.cfg.Interlaced {
				prog = 0
			}
			b = append(b, 0, 0, 1, 0xB5, 0x14, 0x82|prog, 0x01, 0x0A, 0x00, 0x00)
		}
		if key {
			closed := lo(0x40)
			if g.cfg.OpenGOP {
				closed = 0
			}
			b = append(b, 0, 0, 1, 0xB8, 0x00, 0x08, 0x00, closed)
		}
		ptype := lo(2) // P
		if key {
			ptype = 1
		}
		b = append(b, 0, 0, 1, 0x00, 0x00, ptype<<3|0x07, 0xFF, 0xF8)
		b = append(b, 0, 0, 1, 0x01, 0x12)
		return filler(b, size)
	default:
		b := []byte{0, 0, 0, 1, 0x09, 0xF0}
		if params {
			b = append(b, 0, 0, 0, 1)
			b = append(b, nal(append([]byte{0x67}, g.h264SPS()...))...)
			b = append(b, 0, 0, 0, 1, 0x68, 0xCE, 0x3C, 0x80)
		}
		switch {
		case key && g.cfg.OpenGOP:
			// SEI recovery point (payload type 6, size 2), then a non-IDR I slice.
			b = append(b, 0, 0, 1, 0x06, 0x06, 0x02, 0x80, 0x10, 0x80)
			b = append(b, 0, 0, 1, 0x41, 0x88, 0x84)
		case key:
			// IDR, first_mb_in_slice 0, slice_type 7 (I): bits 1 0001000 1...
			b = append(b, 0, 0, 1, 0x65, 0x88, 0x84)
		default:
			// slice_type 5 (P): bits 1 00110 ...
			b = append(b, 0, 0, 1, 0x41, 0x9A, 0x02)
		}
		return filler(b, size)
	}
}

// nal inserts emulation prevention bytes into a NAL unit.
func nal(b []byte) []byte {
	out := make([]byte, 0, len(b)+8)
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c <= 3 {
			out = append(out, 3)
			zeros = 0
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

type bitWriter struct {
	b    []byte
	nbit int
}

func (w *bitWriter) u(n int, v uint64) {
	for i := n - 1; i >= 0; i-- {
		if w.nbit%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>uint(i)&1 == 1 {
			w.b[len(w.b)-1] |= 1 << (7 - uint(w.nbit%8))
		}
		w.nbit++
	}
}

func (w *bitWriter) ue(v uint64) {
	v++
	n := 0
	for x := v; x > 1; x >>= 1 {
		n++
	}
	w.u(n, 0)
	w.u(n+1, v)
}

func (w *bitWriter) trailing() []byte {
	w.u(1, 1)
	for w.nbit%8 != 0 {
		w.u(1, 0)
	}
	return w.b
}

// h264SPS writes a High-profile SPS (without the NAL header) for the configured size.
func (g *Generator) h264SPS() []byte {
	w := &bitWriter{}
	w.u(8, 100) // profile_idc High
	w.u(8, 0)
	w.u(8, 40)
	w.ue(0) // sps id
	w.ue(1) // chroma 4:2:0
	w.ue(0)
	w.ue(0)
	w.u(1, 0)
	w.u(1, 0) // no scaling matrix
	w.ue(0)   // log2_max_frame_num_minus4
	w.ue(0)   // poc type 0
	w.ue(0)
	w.ue(2) // max_num_ref_frames
	w.u(1, 0)
	field := 1
	if g.cfg.Interlaced {
		field = 2
	}
	wm := (g.cfg.Width + 15) / 16
	hm := (g.cfg.Height + 16*field - 1) / (16 * field)
	w.ue(uint64(max(wm-1, 0)))
	w.ue(uint64(max(hm-1, 0)))
	if g.cfg.Interlaced {
		w.u(1, 0)
		w.u(1, 0)
	} else {
		w.u(1, 1)
	}
	w.u(1, 1) // direct_8x8
	cropR := (wm*16 - g.cfg.Width) / 2
	cropB := (hm*16*field - g.cfg.Height) / (2 * field)
	if cropR > 0 || cropB > 0 {
		w.u(1, 1)
		w.ue(0)
		w.ue(uint64(max(cropR, 0)))
		w.ue(0)
		w.ue(uint64(max(cropB, 0)))
	} else {
		w.u(1, 0)
	}
	w.u(1, 0) // no VUI
	return w.trailing()
}

// hevcSPS writes the start of an HEVC SPS (without the NAL header) up to the conformance window.
func (g *Generator) hevcSPS() []byte {
	w := &bitWriter{}
	w.u(4, 0)
	w.u(3, 0)
	w.u(1, 1)
	// profile_tier_level: space 0, tier 0, profile 1 (Main), compatibility flags
	w.u(8, 1)
	w.u(32, 0x60000000)
	prog, inter := uint64(1), uint64(0)
	if g.cfg.Interlaced {
		prog, inter = 0, 1
	}
	w.u(1, prog)
	w.u(1, inter)
	w.u(1, 0)
	w.u(1, 1)
	w.u(44, 0)
	w.u(8, 120) // level 4
	w.ue(0)     // sps id
	w.ue(1)     // chroma 4:2:0
	pw := (g.cfg.Width + 7) / 8 * 8
	ph := (g.cfg.Height + 7) / 8 * 8
	w.ue(uint64(max(pw, 0)))
	w.ue(uint64(max(ph, 0)))
	if pw != g.cfg.Width || ph != g.cfg.Height {
		w.u(1, 1)
		w.ue(0)
		w.ue(uint64(max((pw-g.cfg.Width)/2, 0)))
		w.ue(0)
		w.ue(uint64(max((ph-g.cfg.Height)/2, 0)))
	} else {
		w.u(1, 0)
	}
	w.ue(0) // bit depth luma
	w.ue(0)
	return w.trailing()
}
