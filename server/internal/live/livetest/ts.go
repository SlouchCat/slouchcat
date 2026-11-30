//go:build livetest

package livetest

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"
)

// PacketSize is the size of an MPEG transport stream packet.
const PacketSize = 188

// Packet identifiers and stream types the simulator knows (ISO/IEC 13818-1).
const (
	PIDPAT  = 0x0000
	PIDNull = 0x1FFF

	TypeMPEG2Video = 0x02
	TypeMP2Audio   = 0x03 // MPEG-1 layer II, as ffmpeg writes MP2
	TypeMPEG2Audio = 0x04
	TypeAAC        = 0x0F
	TypeH264       = 0x1B
	TypeHEVC       = 0x24
	TypeAC3        = 0x81
	TypeEAC3       = 0x87
	TypePrivate    = 0x06 // DVB subtitles, AC-3 as private data
)

const (
	clock90 = 90000          // PTS, DTS and the PCR base run at 90 kHz
	wrap33  = int64(1) << 33 // PTS, DTS and the PCR base wrap at 2^33
)

// Loop is one indexed transport stream the simulator plays as an endless stream: every packet has
// an availability time within one pass (from the PCR), the keyframes are known, and each pass
// moves the timestamps on by the loop's duration, so the stream never jumps back in time (test
// plan 2.2).
type Loop struct {
	Name string

	data      []byte
	times     []time.Duration // per packet: when it is due within one pass
	keyframes []int           // packets on the video PID that start a keyframe
	duration  time.Duration
	dur90     int64
	ref90     int64 // PCR base of the first PCR

	pat, pmt []byte // the first PAT and PMT packet, put in front of segments and bursts
	// pmtNoAudio is the PMT without the sound tracks, one version on (Fault.StripAudio).
	pmtNoAudio []byte
	pmtPID     uint16
	pcrPID     uint16
	videoPID   uint16
	audioPIDs  []uint16
	streams    []ES
	ccCount    map[uint16]int // packets with payload per PID in one pass (without skipped ones)
	skip       []bool         // packets left out: the tail of a track that would overlap the next pass

	segMu sync.Mutex
	segs  map[time.Duration][]loopSeg
}

// ES is one elementary stream the PMT of a loop lists.
type ES struct {
	PID  uint16
	Type byte
}

type loopSeg struct {
	first, end int           // packet range [first, end)
	start      time.Duration // availability of packet first
	dur        time.Duration
}

// ParseLoop indexes a transport stream. data must start with a sync byte; a trailing partial
// packet is dropped. The stream needs a PAT, a PMT and at least two PCRs.
func ParseLoop(name string, data []byte) (*Loop, error) {
	data = data[:len(data)/PacketSize*PacketSize]
	n := len(data) / PacketSize
	if n == 0 {
		return nil, errors.New("livetest: no complete transport stream packet")
	}
	l := &Loop{Name: name, data: data, ccCount: map[uint16]int{}, segs: map[time.Duration][]loopSeg{}}
	type pcrAt struct {
		idx int
		pcr int64 // 27 MHz
	}
	var pcrs []pcrAt
	type pesAt struct {
		idx int
		pts int64
	}
	pes := map[uint16][]pesAt{} // PES starts with a PTS, per PID, in packet order
	for i := range n {
		p := data[i*PacketSize : (i+1)*PacketSize]
		if p[0] != 0x47 {
			return nil, fmt.Errorf("livetest: packet %d has no sync byte", i)
		}
		pid := packetPID(p)
		pusi := p[1]&0x40 != 0
		payload := packetPayload(p)
		switch {
		case pid == PIDPAT && pusi && l.pat == nil:
			if pmt, ok := parsePAT(payload); ok {
				l.pat, l.pmtPID = slices.Clone(p), pmt
			}
		case l.pat != nil && pid == l.pmtPID && pusi && l.pmt == nil:
			if pcr, es, ok := parsePMT(payload); ok {
				l.pmt, l.pcrPID, l.streams = slices.Clone(p), pcr, es
				for _, e := range es {
					switch {
					case isVideo(e.Type) && l.videoPID == 0:
						l.videoPID = e.PID
					case isAudio(e.Type):
						l.audioPIDs = append(l.audioPIDs, e.PID)
					}
				}
			}
		}
		if l.pmt == nil {
			continue
		}
		if pid == l.pcrPID {
			if pcr, ok := packetPCR(p); ok {
				pcrs = append(pcrs, pcrAt{i, pcr})
			}
		}
		if pusi {
			if t, ok := pesPTS(payload); ok {
				pes[pid] = append(pes[pid], pesAt{i, t})
			}
		}
		if pid == l.videoPID && pusi && (randomAccess(p) || keyframePayload(payload)) {
			l.keyframes = append(l.keyframes, i)
		}
	}
	if l.pmt == nil {
		return nil, errors.New("livetest: no PAT and PMT")
	}
	if len(pcrs) < 2 {
		return nil, errors.New("livetest: fewer than two PCRs")
	}
	l.ref90 = pcrs[0].pcr / 300
	// One pass lasts as long as the picture: from its first PTS to the end of its last frame
	// (without a picture: as long as the longest track). Another track that runs longer (an AAC
	// frame does not fit a 25 fps loop, and ffmpeg puts several frames into one PES) loses the PES
	// at its end that would overlap the next pass: its timestamps would go back there.
	type span struct{ first, frame int64 }
	spans := map[uint16]span{}
	for pid, ps := range pes {
		if len(ps) < 2 {
			continue
		}
		ts := make([]int64, len(ps))
		for i, x := range ps {
			ts[i] = x.pts
		}
		slices.Sort(ts)
		frame := int64(0)
		for i := 1; i < len(ts); i++ {
			if d := ts[i] - ts[i-1]; d > 0 && (frame == 0 || d < frame) {
				frame = d
			}
		}
		spans[pid] = span{ts[0], frame}
		if l.videoPID == 0 || pid == l.videoPID {
			l.dur90 = max(l.dur90, ts[len(ts)-1]-ts[0]+frame)
		}
	}
	l.skip = make([]bool, n)
	if l.dur90 > 0 {
		for pid, ps := range pes {
			sp, ok := spans[pid]
			if !ok || pid == l.videoPID {
				continue
			}
			for _, x := range ps {
				if x.pts+sp.frame > sp.first+l.dur90 {
					for i := x.idx; i < n; i++ {
						if packetPID(data[i*PacketSize:]) == pid {
							l.skip[i] = true
						}
					}
					break
				}
			}
		}
	}
	for i := range n {
		if p := data[i*PacketSize:]; !l.skip[i] && p[3]&0x10 != 0 {
			l.ccCount[packetPID(p)]++
		}
	}
	if l.dur90 == 0 { // no PTS: the PCR span, stretched by one PCR interval
		span := (pcrs[len(pcrs)-1].pcr - pcrs[0].pcr) / 300
		l.dur90 = span + span/int64(len(pcrs)-1)
	}
	l.duration = time.Duration(l.dur90) * time.Second / clock90
	// Availability per packet: linear between two PCRs, extrapolated at both ends, never
	// decreasing and always within the pass.
	l.times = make([]time.Duration, n)
	j := 0
	for i := range n {
		for j+2 < len(pcrs) && pcrs[j+1].idx <= i {
			j++
		}
		a, b := pcrs[j], pcrs[j+1]
		pcr := a.pcr + (b.pcr-a.pcr)*int64(i-a.idx)/int64(b.idx-a.idx)
		t := time.Duration(pcr-pcrs[0].pcr) * time.Second / 27_000_000
		t = min(max(t, 0), l.duration-time.Millisecond)
		if i > 0 {
			t = max(t, l.times[i-1])
		}
		l.times[i] = t
	}
	if len(l.keyframes) == 0 {
		l.keyframes = []int{0}
	}
	l.pmtNoAudio = stripAudio(l.pmt, l.pmtPID)
	return l, nil
}

// stripAudio returns the PMT packet pmt without its sound tracks and with the next version
// number, as one packet with payload on pid (its continuity counter is set when it is sent).
func stripAudio(pmt []byte, pid uint16) []byte {
	s := section(packetPayload(pmt))
	if len(s) < 16 {
		return slices.Clone(pmt)
	}
	body := s[:len(s)-4] // without the CRC
	i := 12 + (int(body[10]&0x0F)<<8 | int(body[11]))
	out := slices.Clone(body[:min(i, len(body))])
	for i+5 <= len(body) {
		n := 5 + (int(body[i+3]&0x0F)<<8 | int(body[i+4]))
		if !isAudio(body[i]) {
			out = append(out, body[i:min(i+n, len(body))]...)
		}
		i += n
	}
	version := (out[5]>>1 + 1) & 0x1F
	out[5] = out[5]&0xC1 | version<<1
	sec := finishSection(out)
	p := []byte{0x47, 0x40 | byte(pid>>8&0x1F), byte(pid & 0xFF), 0x10, 0x00}
	p = append(p, sec...)
	return append(p, fill(PacketSize-len(p), 0xFF)...)
}

// Duration is the length of one pass of the loop.
func (l *Loop) Duration() time.Duration { return l.duration }

// Packets is the number of packets of one pass.
func (l *Loop) Packets() int { return len(l.times) }

// Keyframes returns the availability times of the keyframes within one pass.
func (l *Loop) Keyframes() []time.Duration {
	out := make([]time.Duration, len(l.keyframes))
	for i, k := range l.keyframes {
		out[i] = l.times[k]
	}
	return out
}

// Streams returns the elementary streams of the loop's PMT.
func (l *Loop) Streams() []ES { return slices.Clone(l.streams) }

// VideoPID is the PID of the picture (0 without one).
func (l *Loop) VideoPID() uint16 { return l.videoPID }

// AudioPIDs are the PIDs of the sound tracks the PMT announces.
func (l *Loop) AudioPIDs() []uint16 { return slices.Clone(l.audioPIDs) }

// BytesPerSecond is the mean data rate of the loop.
func (l *Loop) BytesPerSecond() float64 { return float64(len(l.data)) / l.duration.Seconds() }

// keyframeAtOrBefore returns the last keyframe packet due at or before t, or -1.
func (l *Loop) keyframeAtOrBefore(t time.Duration) int {
	i := sort.Search(len(l.keyframes), func(i int) bool { return l.times[l.keyframes[i]] > t })
	if i == 0 {
		return -1
	}
	return l.keyframes[i-1]
}

// packetAtOrAfter returns the first packet due at or after t (Packets() if none).
func (l *Loop) packetAtOrAfter(t time.Duration) int {
	return sort.Search(len(l.times), func(i int) bool { return l.times[i] >= t })
}

// segments cuts one pass into HLS segments of at least target length (less half a frame at 25
// fps), each starting at a keyframe; the last one runs to the first keyframe of the next pass.
func (l *Loop) segments(target time.Duration) []loopSeg {
	l.segMu.Lock()
	defer l.segMu.Unlock()
	if s, ok := l.segs[target]; ok {
		return s
	}
	const halfFrame = 20 * time.Millisecond
	var cuts []int
	for _, k := range l.keyframes {
		if len(cuts) == 0 || l.times[k]-l.times[cuts[len(cuts)-1]] >= target-halfFrame {
			cuts = append(cuts, k)
		}
	}
	// A last cut too close to the end of the pass would make a short segment: merge it.
	if len(cuts) > 1 && l.duration+l.times[cuts[0]]-l.times[cuts[len(cuts)-1]] < target/2 {
		cuts = cuts[:len(cuts)-1]
	}
	segs := make([]loopSeg, len(cuts))
	for i, c := range cuts {
		end, endT := len(l.times), l.duration+l.times[cuts[0]]
		if i+1 < len(cuts) {
			end, endT = cuts[i+1], l.times[cuts[i+1]]
		}
		segs[i] = loopSeg{first: c, end: end, start: l.times[c], dur: endT - l.times[c]}
	}
	l.segs[target] = segs
	return segs
}

func packetPID(p []byte) uint16 { return uint16(p[1]&0x1F)<<8 | uint16(p[2]) }

// packetPayload returns the payload of a packet (nil without one).
func packetPayload(p []byte) []byte {
	switch p[3] >> 4 & 0x3 {
	case 1:
		return p[4:]
	case 3:
		off := 5 + int(p[4])
		if off >= PacketSize {
			return nil
		}
		return p[off:]
	}
	return nil
}

func hasAdaptation(p []byte) bool { return p[3]&0x20 != 0 && p[4] > 0 }

func randomAccess(p []byte) bool { return hasAdaptation(p) && p[5]&0x40 != 0 }

func packetPCR(p []byte) (int64, bool) {
	if !hasAdaptation(p) || p[4] < 7 || p[5]&0x10 == 0 {
		return 0, false
	}
	b := p[6:12]
	base := int64(b[0])<<25 | int64(b[1])<<17 | int64(b[2])<<9 | int64(b[3])<<1 | int64(b[4])>>7
	ext := int64(b[4]&1)<<8 | int64(b[5])
	return base*300 + ext, true
}

func putPCR(p []byte, base, ext int64) {
	b := p[6:12]
	b[0] = byte(base >> 25 & 0xFF)
	b[1] = byte(base >> 17 & 0xFF)
	b[2] = byte(base >> 9 & 0xFF)
	b[3] = byte(base >> 1 & 0xFF)
	b[4] = byte(base&1)<<7 | 0x7E | byte(ext>>8&1)
	b[5] = byte(ext & 0xFF)
}

// section returns the PSI section of a payload that starts one (after the pointer field).
func section(payload []byte) []byte {
	if len(payload) < 1 || int(payload[0])+1 >= len(payload) {
		return nil
	}
	s := payload[1+int(payload[0]):]
	if len(s) < 3 {
		return nil
	}
	n := int(s[1]&0x0F)<<8 | int(s[2])
	if 3+n > len(s) {
		return nil
	}
	return s[:3+n]
}

func parsePAT(payload []byte) (uint16, bool) {
	s := section(payload)
	if len(s) < 12 || s[0] != 0x00 {
		return 0, false
	}
	for i := 8; i+4 <= len(s)-4; i += 4 {
		if prog := uint16(s[i])<<8 | uint16(s[i+1]); prog != 0 {
			return uint16(s[i+2]&0x1F)<<8 | uint16(s[i+3]), true
		}
	}
	return 0, false
}

func parsePMT(payload []byte) (uint16, []ES, bool) {
	s := section(payload)
	if len(s) < 16 || s[0] != 0x02 {
		return 0, nil, false
	}
	pcr := uint16(s[8]&0x1F)<<8 | uint16(s[9])
	i := 12 + (int(s[10]&0x0F)<<8 | int(s[11]))
	var es []ES
	for i+5 <= len(s)-4 {
		es = append(es, ES{PID: uint16(s[i+1]&0x1F)<<8 | uint16(s[i+2]), Type: s[i]})
		i += 5 + (int(s[i+3]&0x0F)<<8 | int(s[i+4]))
	}
	return pcr, es, true
}

func isVideo(t byte) bool { return t == 0x01 || t == TypeMPEG2Video || t == TypeH264 || t == TypeHEVC }

func isAudio(t byte) bool {
	switch t {
	case TypeMP2Audio, TypeMPEG2Audio, TypeAAC, TypeAC3, TypeEAC3, 0x11:
		return true
	}
	return false
}

// pesHeader returns the offset of the flags of the optional PES header, or -1 when the payload
// starts no PES packet that has one.
func pesHeader(payload []byte) int {
	if len(payload) < 9 || payload[0] != 0 || payload[1] != 0 || payload[2] != 1 {
		return -1
	}
	switch payload[3] {
	case 0xBC, 0xBE, 0xBF, 0xF0, 0xF1, 0xF2, 0xF8, 0xFF:
		return -1
	}
	return 6
}

func pesPTS(payload []byte) (int64, bool) {
	h := pesHeader(payload)
	if h < 0 || payload[h+1]&0x80 == 0 || len(payload) < h+8 {
		return 0, false
	}
	return readTimestamp(payload[h+3:]), true
}

func readTimestamp(b []byte) int64 {
	return int64(b[0]>>1&0x07)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
}

func writeTimestamp(b []byte, ts int64) {
	b[0] = b[0]&0xF0 | byte(ts>>29&0x0E) | 1
	b[1] = byte(ts >> 22 & 0xFF)
	b[2] = byte(ts>>14&0xFF) | 1
	b[3] = byte(ts >> 7 & 0xFF)
	b[4] = byte(ts<<1&0xFE) | 1
}

// keyframePayload looks for a keyframe in the first packet of a video PES: an IDR or IRAP NAL
// unit (H.264, HEVC) or an MPEG-2 sequence header. It is the fallback for streams without the
// random access indicator.
func keyframePayload(payload []byte) bool {
	h := pesHeader(payload)
	if h < 0 || len(payload) < h+3 {
		return false
	}
	start := h + 3 + int(payload[h+2])
	if start >= len(payload) {
		return false
	}
	es := payload[start:]
	for i := 0; i+4 < len(es); i++ {
		if es[i] != 0 || es[i+1] != 0 || es[i+2] != 1 {
			continue
		}
		b := es[i+3]
		if b == 0xB3 || b&0x1F == 5 || (b>>1&0x3F >= 16 && b>>1&0x3F <= 21) {
			return true
		}
	}
	return false
}

// shiftTimestamps moves the PCR and the PES timestamps of a packet copy by off (90 kHz), wrapping
// at 2^33.
func shiftTimestamps(p []byte, off int64) {
	if off == 0 {
		return
	}
	if pcr, ok := packetPCR(p); ok {
		putPCR(p, mod33(pcr/300+off), pcr%300)
	}
	if p[1]&0x40 == 0 {
		return
	}
	payload := packetPayload(p)
	h := pesHeader(payload)
	if h < 0 {
		return
	}
	flags := payload[h+1] >> 6
	if flags&0x2 != 0 && len(payload) >= h+8 {
		writeTimestamp(payload[h+3:], mod33(readTimestamp(payload[h+3:])+off))
	}
	if flags == 0x3 && len(payload) >= h+13 {
		writeTimestamp(payload[h+8:], mod33(readTimestamp(payload[h+8:])+off))
	}
}

func mod33(v int64) int64 { return (v%wrap33 + wrap33) % wrap33 }

// setDiscontinuity sets the discontinuity indicator of a packet that has an adaptation field.
func setDiscontinuity(p []byte) bool {
	if !hasAdaptation(p) {
		return false
	}
	p[5] |= 0x80
	return true
}

// nullPacket is a stuffing packet: bytes flow, but no clock and no data.
var nullPacket = func() []byte {
	p := make([]byte, PacketSize)
	p[0], p[1], p[2], p[3] = 0x47, PIDNull>>8, PIDNull&0xFF, 0x10
	for i := 4; i < PacketSize; i++ {
		p[i] = 0xFF
	}
	return p
}()
