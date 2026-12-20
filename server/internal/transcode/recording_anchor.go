package transcode

import (
	"errors"
	"fmt"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ts"
)

// The anchor of a run of a recording (concept 32 section 11.6, decision of the coordinator of
// 19 Dec 2026 on assumptions 1 and 2 of 19.3): ffmpeg keeps the stream's timestamps (-copyts), and
// -output_ts_offset puts the picture at the entry point exactly at the recording time of the index.
// Without -copyts ffmpeg subtracts the earliest timestamp of the input, which depends on how far
// the sound leads the picture at the entry point, so two runs gave the same segment different
// times. The anchor is read from the bytes the run is fed, before ffmpeg starts: the tables before
// the entry point name the picture's PID (so a changed table at a seam is followed, 19.3 row 6),
// and the first PES of that PID carries the PTS. The bytes come from a provider: every length is
// checked (live/ts), scrambled and broken packets are skipped, and nothing is changed.

const (
	// anchorBytes bounds what a run reads ahead for its anchor: the tables, the entry point's PES
	// header and the PES that follow it closely (the earliest timestamp, wrapBase).
	anchorBytes = 1 << 20
	// anchorAfter is how many packets after the picture's PES the anchor still looks at for an
	// earlier timestamp of another stream (sound leading the picture in the multiplex).
	anchorAfter = 2048
	// pesHeaderMax is how many bytes of a PES start the anchor keeps across packets: the fixed
	// header (9 bytes), PTS and DTS (10 bytes).
	pesHeaderMax = 19
	// ptsWrap is the modulus of the 33-bit PTS and DTS, ptsHz their clock.
	ptsWrap = 1 << 33
	ptsHz   = 90_000
	// wrapLead is how close before the wrap the first timestamp of an input makes ffmpeg's
	// demuxer count the timestamps from there on as negative (libavformat update_wrap_reference:
	// 60 s before the wrap point it subtracts the wrap instead of adding it later).
	wrapLead = 60 * ptsHz
)

// errNoAnchor: the bytes of the run name no picture with a PTS at the entry point within
// anchorBytes. The run fails; the error names no content.
var errNoAnchor = errors.New("recording: no picture with a timestamp at the entry point")

// errPictureWithoutTime is errNoAnchor when the picture's PES at the entry point carries no PTS:
// more bytes do not change it.
var errPictureWithoutTime = fmt.Errorf("%w: the picture carries none", errNoAnchor)

// recordingAnchor is what a run of a recording knows about the bytes at its entry point.
type recordingAnchor struct {
	streams []ts.ES // the program's streams after the tables before the entry point
	video   uint16  // PID of the picture, 0 without one
	// pts is the PTS of the picture at the entry point as ffmpeg's demuxer will see it (90 kHz):
	// the 33-bit value, made negative when ffmpeg counts the input from before its wrap point.
	pts int64
}

// offset is -output_ts_offset of a run whose entry point lies at the recording time at: the
// picture at the entry point lands at at + timelineOffset.
func (a recordingAnchor) offset(at time.Duration) time.Duration {
	return at + timelineOffset - time.Duration(a.pts)*time.Second/ptsHz
}

// stream returns the stream with pid.
func (a recordingAnchor) stream(pid uint16) (ts.ES, bool) {
	for _, es := range a.streams {
		if es.PID == pid {
			return es, true
		}
	}
	return ts.ES{}, false
}

// audio returns the sound the run maps: the stream with pid when the tables at the entry point
// still name it, else the first sound of the program; ok is false without sound.
func (a recordingAnchor) audio(pid uint16) (ts.ES, bool) {
	if es, ok := a.stream(pid); ok && pid != 0 && !es.Video() && es.Codec != "" {
		return es, true
	}
	for _, es := range a.streams {
		if !es.Video() && es.Codec != "" {
			return es, true
		}
	}
	return ts.ES{}, false
}

// pesStart collects the first bytes of a PES across packets.
type pesStart struct {
	buf  [pesHeaderMax]byte
	n    int
	open bool
}

// readAnchor reads the anchor from data, the bytes of a run from its entry point on (at most
// anchorBytes are looked at). It never changes data.
func readAnchor(data []byte) (recordingAnchor, error) {
	return scanAnchor(data, anchorAfter)
}

// scanAnchor is readAnchor that looks at most at PES after the picture's for an earlier
// timestamp; with after 0 it stops at the picture's PES (the time of a boundary, cutTime).
func scanAnchor(data []byte, after int) (recordingAnchor, error) {
	data = data[:min(len(data), anchorBytes)]
	c := ts.NewChecker()
	var a recordingAnchor
	starts := map[uint16]*pesStart{}
	found, seen := false, 0
	var pts, earliest int64 // earliest: the smallest timestamp seen, relative to pts (<= 0)
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		pkt := data[off : off+ts.PacketSize]
		if !c.Feed(pkt).Pass() {
			continue
		}
		if a.streams == nil {
			a.streams = c.Streams()
		}
		p, err := ts.ParsePacket(pkt)
		if err != nil || !p.HasPayload {
			continue
		}
		es, ok := a.stream(p.PID)
		if !ok || es.Codec == "" {
			continue // a table, the PCR alone, a stream without a known format
		}
		st := starts[p.PID]
		if st == nil {
			st = &pesStart{}
			starts[p.PID] = st
		}
		if p.PUSI {
			st.n, st.open = 0, true
		}
		if !st.open {
			continue
		}
		st.n += copy(st.buf[st.n:], p.Payload)
		hdr, complete := pesTimes(st.buf[:st.n])
		if !complete {
			continue
		}
		st.open = false
		if !found {
			if !es.Video() {
				continue
			}
			if !hdr.hasPTS {
				return recordingAnchor{}, errPictureWithoutTime // the entry point's picture must carry its time
			}
			found, pts, a.video = true, hdr.pts, p.PID
			earliest = min(0, wrapDelta(hdr.dts, pts))
			if after == 0 {
				break
			}
			continue
		}
		if hdr.hasPTS {
			earliest = min(earliest, wrapDelta(hdr.pts, pts), wrapDelta(hdr.dts, pts))
		}
		if seen++; seen >= after {
			break
		}
	}
	if !found {
		return recordingAnchor{}, errNoAnchor
	}
	// ffmpeg's demuxer takes its wrap reference from the first timestamp it emits: from 60 s before
	// the wrap point on, it counts that one and all later ones before the wrap as negative. The
	// earliest timestamp of the start stands in for it; the picture's keeps its distance to it.
	first := (pts + earliest + ptsWrap) % ptsWrap
	if first >= ptsWrap-wrapLead {
		first -= ptsWrap
	}
	a.pts = first - earliest
	return a, nil
}

// wrapDelta is t - ref on the 33-bit clock, the shorter way round.
func wrapDelta(t, ref int64) int64 {
	d := ((t-ref)%ptsWrap + ptsWrap) % ptsWrap
	if d > ptsWrap/2 {
		d -= ptsWrap
	}
	return d
}

// pesTimes is the PTS and DTS of a PES header.
type pesTimesOf struct {
	hasPTS   bool
	pts, dts int64
}

// pesTimes reads the timestamps of the PES whose first bytes are b. complete is false while b is
// too short to decide; a PES whose header is not valid (start code, stream id without the optional
// header, marker bits, a header length that cannot hold the flags' fields) has no timestamp.
func pesTimes(b []byte) (pesTimesOf, bool) {
	if len(b) < 9 {
		return pesTimesOf{}, false
	}
	if b[0] != 0 || b[1] != 0 || b[2] != 1 || !optionalHeader(b[3]) || b[6]&0xC0 != 0x80 {
		return pesTimesOf{}, true
	}
	flags, hlen := b[7]>>6, int(b[8])
	switch flags {
	case 0b10:
		if hlen < 5 {
			return pesTimesOf{}, true
		}
		if len(b) < 14 {
			return pesTimesOf{}, false
		}
		t, ok := timestamp(b[9:14])
		return pesTimesOf{hasPTS: ok, pts: t, dts: t}, true
	case 0b11:
		if hlen < 10 {
			return pesTimesOf{}, true
		}
		if len(b) < 19 {
			return pesTimesOf{}, false
		}
		p, ok1 := timestamp(b[9:14])
		d, ok2 := timestamp(b[14:19])
		if !ok1 || !ok2 {
			return pesTimesOf{}, true
		}
		return pesTimesOf{hasPTS: true, pts: p, dts: d}, true
	}
	return pesTimesOf{}, true // no PTS (00), or the forbidden 01
}

// optionalHeader reports whether a PES of stream id carries the optional header with timestamps
// (ISO/IEC 13818-1 table 2-21: not the program stream map, padding, private stream 2, ECM, EMM,
// directory, DSMCC and H.222.1 type E).
func optionalHeader(id byte) bool {
	switch id {
	case 0xBC, 0xBE, 0xBF, 0xF0, 0xF1, 0xF2, 0xF8, 0xFF:
		return false
	}
	return id >= 0xBD
}

// timestamp reads a 33-bit PTS or DTS with its three marker bits.
func timestamp(b []byte) (int64, bool) {
	if b[0]&0x01 == 0 || b[2]&0x01 == 0 || b[4]&0x01 == 0 {
		return 0, false
	}
	return int64(b[0]>>1&0x07)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1), true
}
