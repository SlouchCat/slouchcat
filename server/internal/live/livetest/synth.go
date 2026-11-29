//go:build livetest

package livetest

import (
	"encoding/binary"
	"time"
)

// SynthOptions describes a synthetic transport stream. It carries no decodable picture or sound,
// but correct packets, PAT and PMT, PCR, PES timestamps, the random access indicator on
// keyframes and the start codes of the codec, so Go tests run without ffmpeg and without the
// files of `task testdata:live`. For a stream a player shows, use those files.
type SynthOptions struct {
	Duration time.Duration // length of the loop, default 4 s
	GOP      time.Duration // keyframe interval, default 2 s
	FPS      int           // frames per second, default 25
	Video    byte          // stream type of the picture: TypeH264 (default), TypeHEVC or TypeMPEG2Video
	Audio    []byte        // stream types of the sound tracks, default one TypeAAC
	NoAudio  bool          // no sound track in the PMT at all (Q-K)
	Bitrate  int           // picture bits per second, default 1 Mbit/s
	PTSStart time.Duration // first PTS, default 1.4 s as ffmpeg writes it
	Mark     byte          // filler byte of every payload, tells two loops apart (default 0x5A)
}

// Synthetic PIDs (the ones ffmpeg uses by default).
const (
	SynthPMTPID   = 0x1000
	SynthVideoPID = 0x0100
	SynthAudioPID = 0x0101 // the first sound track; further ones count up
)

// Synthetic builds a transport stream after o.
func Synthetic(o SynthOptions) []byte {
	if o.Duration <= 0 {
		o.Duration = 4 * time.Second
	}
	if o.GOP <= 0 {
		o.GOP = 2 * time.Second
	}
	if o.FPS <= 0 {
		o.FPS = 25
	}
	if o.Video == 0 {
		o.Video = TypeH264
	}
	if o.Audio == nil && !o.NoAudio {
		o.Audio = []byte{TypeAAC}
	}
	if o.NoAudio {
		o.Audio = nil
	}
	if o.Bitrate <= 0 {
		o.Bitrate = 1_000_000
	}
	if o.PTSStart <= 0 {
		o.PTSStart = 1400 * time.Millisecond
	}
	if o.Mark == 0 {
		o.Mark = 0x5A
	}
	w := &tsWriter{cc: map[uint16]byte{}}
	frames := int(o.Duration.Seconds() * float64(o.FPS))
	gop := max(1, int(o.GOP.Seconds()*float64(o.FPS)))
	frame90 := int64(clock90 / o.FPS)
	start90 := int64(o.PTSStart.Seconds() * clock90)
	frameBytes := o.Bitrate / 8 / o.FPS
	audioBytes := 128_000 / 8 / o.FPS
	lastTables := int64(-1 << 62)
	for f := range frames {
		pts := start90 + int64(f)*frame90
		pcr := pts - 63000 // 0.7 s mux delay
		if pcr-lastTables >= clock90/10 {
			w.psi(PIDPAT, patSection())
			w.psi(SynthPMTPID, pmtSection(o.Video, o.Audio))
			lastTables = pcr
		}
		key := f%gop == 0
		size := frameBytes
		if key {
			size *= 3
		}
		w.pes(SynthVideoPID, 0xE0, pts, videoAU(o.Video, key, size, o.Mark), pcr, key)
		for i, t := range o.Audio {
			id := byte(0xC0 + i)
			if t == TypeAC3 || t == TypeEAC3 || t == TypePrivate {
				id = 0xBD
			}
			w.pes(SynthAudioPID+uint16(i), id, pts, audioFrame(t, audioBytes, o.Mark), -1, false)
		}
	}
	return w.buf
}

type tsWriter struct {
	buf []byte
	cc  map[uint16]byte
}

// packet writes one packet with the adaptation fields af (flags byte first, nil for none) and as
// much of payload as fits; it returns the payload bytes written.
func (w *tsWriter) packet(pid uint16, pusi bool, af, payload []byte) int {
	space := 184
	if af != nil {
		space -= 1 + len(af)
	}
	n := min(len(payload), space)
	if stuff := space - n; stuff > 0 {
		switch {
		case af != nil:
			af = append(af, fill(stuff, 0xFF)...)
		case stuff == 1:
			af = []byte{} // adaptation field of length 0
		default:
			af = append([]byte{0x00}, fill(stuff-2, 0xFF)...)
		}
	}
	afc := byte(0x10)
	if af != nil {
		afc = 0x30
	}
	b1 := byte(pid >> 8 & 0x1F)
	if pusi {
		b1 |= 0x40
	}
	cc := w.cc[pid]
	w.cc[pid] = (cc + 1) & 0x0F
	w.buf = append(w.buf, 0x47, b1, byte(pid&0xFF), afc|cc)
	if af != nil {
		w.buf = append(w.buf, byte(len(af)&0xFF))
		w.buf = append(w.buf, af...)
	}
	w.buf = append(w.buf, payload[:n]...)
	return n
}

func (w *tsWriter) psi(pid uint16, sec []byte) {
	payload := append([]byte{0x00}, sec...)
	payload = append(payload, fill(184-len(payload), 0xFF)...)
	w.packet(pid, true, nil, payload)
}

// pes writes one PES packet with a PTS; the first packet carries the PCR (pcr >= 0) and the
// random access indicator.
func (w *tsWriter) pes(pid uint16, streamID byte, pts int64, es []byte, pcr int64, key bool) {
	hdr := []byte{0, 0, 1, streamID, 0, 0, 0x80, 0x80, 5, 0, 0, 0, 0, 0}
	hdr[9] = 0x20
	writeTimestamp(hdr[9:], pts)
	if streamID != 0xE0 { // bounded length for sound, 0 (unbounded) for the picture as ffmpeg does
		n := len(es) + 8
		hdr[4], hdr[5] = byte(n>>8&0xFF), byte(n&0xFF)
	}
	payload := append(hdr, es...)
	var af []byte
	if pcr >= 0 || key {
		flags := byte(0)
		if key {
			flags |= 0x40
		}
		af = []byte{flags}
		if pcr >= 0 {
			af[0] |= 0x10
			p := make([]byte, 12)
			putPCR(p, mod33(pcr), 0)
			af = append(af, p[6:12]...)
		}
	}
	n := w.packet(pid, true, af, payload)
	for payload = payload[n:]; len(payload) > 0; {
		payload = payload[w.packet(pid, false, nil, payload):]
	}
}

// videoAU is an access unit of size bytes with the start codes of the codec.
func videoAU(codec byte, key bool, size int, mark byte) []byte {
	var b []byte
	switch codec {
	case TypeHEVC:
		b = []byte{0, 0, 0, 1, 0x46, 0x01, 0x50} // AUD
		if key {
			b = append(b, 0, 0, 0, 1, 0x40, 0x01, mark, 0, 0, 0, 1, 0x42, 0x01, mark, 0, 0, 0, 1, 0x44, 0x01, mark) // VPS, SPS, PPS
			b = append(b, 0, 0, 0, 1, 0x26, 0x01)                                                                   // IDR_W_RADL
		} else {
			b = append(b, 0, 0, 0, 1, 0x02, 0x01) // TRAIL_R
		}
	case TypeMPEG2Video:
		if key {
			b = []byte{0, 0, 1, 0xB3, mark, mark, mark, mark} // sequence header
		}
		b = append(b, 0, 0, 1, 0x00, mark, mark) // picture start
	default:
		b = []byte{0, 0, 0, 1, 0x09, 0xF0} // AUD
		if key {
			b = append(b, 0, 0, 0, 1, 0x67, mark, 0, 0, 0, 1, 0x68, mark, 0, 0, 0, 1, 0x65) // SPS, PPS, IDR
		} else {
			b = append(b, 0, 0, 0, 1, 0x41)
		}
	}
	return append(b, fill(max(0, size-len(b)), mark)...)
}

func audioFrame(codec byte, size int, mark byte) []byte {
	var b []byte
	switch codec {
	case TypeAC3, TypeEAC3:
		b = []byte{0x0B, 0x77}
	case TypeMP2Audio, TypeMPEG2Audio:
		b = []byte{0xFF, 0xFD}
	default:
		b = []byte{0xFF, 0xF1}
	}
	return append(b, fill(max(0, size-len(b)), mark)...)
}

func patSection() []byte {
	s := []byte{0x00, 0xB0, 0, 0x00, 0x01, 0xC1, 0x00, 0x00, 0x00, 0x01, 0xE0 | SynthPMTPID>>8, SynthPMTPID & 0xFF}
	return finishSection(s)
}

func pmtSection(video byte, audio []byte) []byte {
	s := []byte{0x02, 0xB0, 0, 0x00, 0x01, 0xC1, 0x00, 0x00, 0xE0 | SynthVideoPID>>8, SynthVideoPID & 0xFF, 0xF0, 0x00}
	s = append(s, video, 0xE0|SynthVideoPID>>8, SynthVideoPID&0xFF, 0xF0, 0x00)
	for i, t := range audio {
		pid := SynthAudioPID + i
		s = append(s, t, 0xE0|byte(pid>>8&0x1F), byte(pid&0xFF), 0xF0, 0x00)
	}
	return finishSection(s)
}

// finishSection sets the section length and appends the CRC.
func finishSection(s []byte) []byte {
	n := len(s) - 3 + 4
	s[1] = s[1]&0xF0 | byte(n>>8&0x0F)
	s[2] = byte(n & 0xFF)
	return binary.BigEndian.AppendUint32(s, crc32MPEG(s))
}

func crc32MPEG(b []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, v := range b {
		crc ^= uint32(v) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func fill(n int, v byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = v
	}
	return b
}
