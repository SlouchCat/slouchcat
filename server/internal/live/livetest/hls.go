//go:build livetest

package livetest

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const mpegURL = "application/vnd.apple.mpegurl"

// segRef is one HLS segment of a channel's timeline.
type segRef struct {
	seq      int64
	era      int
	pass     int
	seg      loopSeg
	end      time.Duration // simulator time at which it is complete
	eraFirst bool
}

// segAt resolves media sequence number seq.
func segAt(eras []era, target time.Duration, seq int64) (segRef, bool) {
	i := len(eras) - 1
	for i > 0 && eras[i].first > seq {
		i--
	}
	e := eras[i]
	if seq < e.first {
		return segRef{}, false
	}
	n := seq - e.first
	segs := e.loop.segments(target)
	pass, j := int(n/int64(len(segs))), int(n%int64(len(segs)))
	sg := segs[j]
	end := e.start + time.Duration(pass)*e.loop.duration + sg.start + sg.dur
	if i+1 < len(eras) && seq >= eras[i+1].first {
		return segRef{}, false
	}
	return segRef{seq: seq, era: i, pass: pass, seg: sg, end: end, eraFirst: n == 0 && i > 0}, true
}

// window returns the last w segments complete at t, oldest first, and the discontinuity
// sequence of the first one.
func window(eras []era, target time.Duration, w int, t time.Duration) ([]segRef, int64) {
	i := len(eras) - 1
	for i > 0 && eras[i].start > t {
		i--
	}
	last := eras[i].first + completed(eras[i], target, t) - 1
	var out []segRef
	for seq := last; seq >= SeqStart && len(out) < w; seq-- {
		r, ok := segAt(eras, target, seq)
		if !ok {
			continue // the segment cut short by a parameter change is never listed
		}
		out = append(out, r)
	}
	slices.Reverse(out)
	var disc int64
	if len(out) > 0 {
		for k := 1; k < len(eras); k++ {
			if eras[k].first < out[0].seq {
				disc++
			}
		}
	}
	return out, disc
}

func (s *Sim) serveHLS(c *conn, r *http.Request, name, file string) {
	s.mu.Lock()
	ch := s.channels[name]
	s.mu.Unlock()
	if ch == nil {
		s.reject(c, http.StatusNotFound, "no such channel")
		return
	}
	s.attach(c, ch)
	switch {
	case file == "index.m3u8":
		s.serveMediaPlaylist(c, ch)
	case file == "master.m3u8":
		s.serveMaster(c, ch)
	case strings.HasSuffix(file, ".ts"):
		seq, err := strconv.ParseInt(strings.TrimSuffix(file, ".ts"), 10, 64)
		if err != nil {
			s.reject(c, http.StatusNotFound, "no such segment")
			return
		}
		s.serveSegment(c, ch, seq)
	default:
		s.reject(c, http.StatusNotFound, "not found")
	}
	_ = r
}

// MediaPlaylist renders the media playlist of a channel as it is now.
func (s *Sim) MediaPlaylist(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return "", fmt.Errorf("livetest: no channel %q", name)
	}
	return s.mediaPlaylist(ch), nil
}

// mediaPlaylist renders the playlist; s.mu is held.
func (s *Sim) mediaPlaylist(ch *channel) string {
	t := s.Now()
	if ch.fault.FreezePlaylist {
		if ch.frozenAt == nil {
			at := t
			ch.frozenAt = &at
		}
		t = *ch.frozenAt
	} else {
		ch.frozenAt = nil
	}
	segs, disc := window(ch.eras, ch.Segment, ch.Window, t)
	target := 1
	for _, sg := range segs {
		target = max(target, int(math.Ceil(sg.seg.dur.Seconds()-0.001)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n", target)
	if len(segs) > 0 {
		fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n", segs[0].seq)
	}
	if disc > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", disc)
	}
	for _, sg := range segs {
		if sg.eraFirst {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n/hls/%s/%d.ts\n", sg.seg.dur.Seconds(), ch.Name, sg.seq)
	}
	return b.String()
}

func (s *Sim) serveMediaPlaylist(c *conn, ch *channel) {
	if !s.prelude(c, ch) {
		return
	}
	s.mu.Lock()
	pl := s.mediaPlaylist(ch)
	s.mu.Unlock()
	body(c, http.StatusOK, mpegURL, []byte(pl), "")
}

func (s *Sim) serveMaster(c *conn, ch *channel) {
	if !s.prelude(c, ch) {
		return
	}
	s.mu.Lock()
	names := append([]string{ch.Name}, ch.Variants...)
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	for _, n := range names {
		v := s.channels[n]
		if v == nil {
			continue
		}
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d\n/hls/%s/index.m3u8\n", int(v.Loop.BytesPerSecond()*8), n)
	}
	s.mu.Unlock()
	body(c, http.StatusOK, mpegURL, []byte(b.String()), "")
}

// Segment renders HLS segment seq of a channel (for tests that compare bytes).
func (s *Sim) Segment(name string, seq int64) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channels[name]
	if ch == nil {
		return nil, fmt.Errorf("livetest: no channel %q", name)
	}
	ref, ok := segAt(ch.eras, ch.Segment, seq)
	if !ok || ref.end > s.Now() {
		return nil, fmt.Errorf("livetest: segment %d not available", seq)
	}
	return renderSegment(ch.eras[ref.era], ref, ch.fault), nil
}

// renderSegment builds a segment: PAT, PMT, then the packets from the keyframe on, with
// timestamps and continuity counters of its pass.
func renderSegment(e era, ref segRef, f Fault) []byte {
	l := e.loop
	out := make([]byte, 0, (ref.seg.end-ref.seg.first+2)*PacketSize)
	out = append(out, l.pat...)
	out = append(out, l.pmt...)
	off := e.shift + int64(ref.pass)*l.dur90
	disc := map[uint16]bool{}
	if ref.eraFirst && e.disc {
		for _, es := range l.streams {
			disc[es.PID] = true
		}
	}
	count := 0
	for i := ref.seg.first; i < ref.seg.end; i++ {
		if l.skip[i] {
			continue
		}
		src := l.data[i*PacketSize : (i+1)*PacketSize]
		pid := packetPID(src)
		count++
		if f.NoAudio && slices.Contains(l.audioPIDs, pid) {
			continue
		}
		if f.Freeze {
			out = append(out, nullPacket...)
			continue
		}
		if f.LossEvery > 0 && count%f.LossEvery == 0 {
			continue
		}
		start := len(out)
		out = append(out, src...)
		p := out[start:]
		shiftTimestamps(p, off)
		if p[3]&0x10 != 0 {
			p[3] = p[3]&0xF0 | byte((int(p[3]&0x0F)+ref.pass*l.ccCount[pid])&0x0F)
		}
		if disc[pid] && setDiscontinuity(p) {
			delete(disc, pid)
		}
		if f.CorruptEvery > 0 && count%f.CorruptEvery == 0 {
			p[0] = 0x00
		}
	}
	// The copies of PAT and PMT in front count on into the next PAT and PMT of the segment.
	for k := 0; k < 2; k++ {
		pid := packetPID(out[k*PacketSize:])
		for i := 2 * PacketSize; i+PacketSize <= len(out); i += PacketSize {
			if out[i] == 0x47 && packetPID(out[i:]) == pid {
				out[k*PacketSize+3] = out[k*PacketSize+3]&0xF0 | (out[i+3]-1)&0x0F
				break
			}
		}
	}
	return out
}

func (s *Sim) serveSegment(c *conn, ch *channel, seq int64) {
	if !s.prelude(c, ch) {
		return
	}
	s.mu.Lock()
	ref, ok := segAt(ch.eras, ch.Segment, seq)
	now := s.Now()
	live := ch.eras[len(ch.eras)-1].first + completed(ch.eras[len(ch.eras)-1], ch.Segment, now)
	f := ch.fault
	var data []byte
	// Available: complete, and not older than three windows (a live source forgets).
	if ok && ref.end <= now && seq >= live-int64(3*ch.Window) {
		data = renderSegment(ch.eras[ref.era], ref, f)
	}
	s.mu.Unlock()
	if data == nil {
		s.reject(c, http.StatusNotFound, "no such segment")
		return
	}
	if head(c, http.StatusOK, "video/mp2t", len(data), "") != nil {
		return
	}
	// A stall sends half the segment and then nothing; a throttled source sends at a share of
	// the segment's rate.
	chunk := 64 * PacketSize
	rate := 0.0
	if f.Rate > 0 && f.Rate < 1 {
		rate = float64(len(data)) / ref.seg.dur.Seconds() * f.Rate
	}
	for sent := 0; sent < len(data); {
		if f.Stall && sent >= len(data)/2 {
			waitClosed(c)
			return
		}
		n := min(chunk, len(data)-sent)
		if writeAll(c, data[sent:sent+n]) != nil {
			return
		}
		sent += n
		if rate > 0 && !s.sleep(c.ctx, time.Duration(float64(n)/rate*float64(time.Second))) {
			return
		}
	}
}
