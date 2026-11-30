package hub

import (
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// statsEvery is how often (arrival time) the per-track figures are copied for Stats; the
// scalar figures follow every write.
const statsEvery = 500 * time.Millisecond

// StreamStats are the figures of one track of the PMT (streaming 9.1).
type StreamStats struct {
	mpegts.Stream
	Packets   int64     // packets with payload
	LastData  time.Time // arrival of its last packet with payload; zero when none came
	CCErrors  int64
	Scrambled bool // video or audio scrambled for at least ScrambledAfter
}

// Stats are the measurements of a hub (streaming 3.1 and 9.1). Times are stream time from the
// PCR unless named otherwise.
type Stats struct {
	Bytes   int64 // accepted since the start
	Packets int64

	Capacity      int64         // size of the ring
	Length        time.Duration // most stream time it holds
	Buffered      time.Duration // stream time in the ring now
	BufferedBytes int64

	// Bitrate is the moving average over the ring's content (bits per second); PeakBitrate the
	// highest such average over at least two seconds, the input for Reservation.
	Bitrate     int64
	PeakBitrate int64

	Keyframes   int           // entry points in the ring
	GOP         time.Duration // distance of the last two entry points
	MaxGOP      time.Duration // longest distance in the ring
	NoFastStart bool          // fewer than two entry points in the ring: a new reader starts at the newest

	Section         uint64 // current section
	Sections        int64  // sections started after the first
	Discontinuities int64

	Program     mpegts.Program // PMT in force
	HaveProgram bool
	Video       mpegts.VideoParams // parameters of the last entry point
	Streams     []StreamStats
	Scrambled   bool // some video or audio track scrambled for at least ScrambledAfter
	CCErrors    int64
	TableErrors int64

	LastArrival  time.Time // arrival of the last write
	ClockAdvance time.Time // arrival when the clock last moved forward (frozen stream)
	// Position is the stream time of the timeline now (continuous across discontinuities): the
	// monitoring measures bitrates against it, not against arrival time (streaming 9.1).
	Position time.Duration

	Readers int
	Gaps    int64 // gaps of all readers (overtaken)
}

// Stats returns the current measurements.
func (h *Hub) Stats() Stats {
	h.mu.RLock()
	defer h.mu.RUnlock()
	s := h.stats
	s.Streams = append([]StreamStats(nil), s.Streams...)
	s.Readers, s.Gaps = h.readers, h.gaps.Load()
	return s
}

// measure updates the figures; called by publish under mu, with the writer state stable.
func (h *Hub) measure() {
	s := &h.stats
	s.Bytes, s.Packets = h.head, h.head/mpegts.PacketSize
	if r := h.buf.Load(); r != nil {
		s.Capacity = r.size
	}
	s.Length = h.length
	s.BufferedBytes = h.head - h.tail
	s.Buffered, s.Bitrate = 0, 0
	if n := len(h.clocks); n > 1 {
		first, last := h.clocks[0], h.clocks[n-1]
		span := last.t - first.t
		s.Buffered = mpegts.Duration(span)
		if span >= mpegts.ClockRate {
			s.Bitrate = (last.pos - first.pos) * 8 * mpegts.ClockRate / span
			if span >= 2*mpegts.ClockRate {
				h.peak = max(h.peak, s.Bitrate)
			}
		}
	}
	s.PeakBitrate = h.peak
	s.Keyframes, s.GOP, s.MaxGOP = 0, 0, 0
	var prev *Keyframe
	for i := range h.marks {
		if h.marks[i].kinds&markKeyframe == 0 {
			continue
		}
		k := &h.marks[i].key
		s.Keyframes++
		if prev != nil {
			d := mpegts.Duration(k.Time - prev.Time)
			s.GOP = d
			s.MaxGOP = max(s.MaxGOP, d)
		}
		prev = k
	}
	s.NoFastStart = s.Keyframes < 2
	s.Section = h.firstSection
	if n := len(h.marks); n > 0 {
		s.Section = h.marks[n-1].section
	}
	s.Sections, s.Discontinuities = h.sections, h.discs
	s.Program, s.HaveProgram, s.Video = h.prog, h.haveProg, h.video
	s.ClockAdvance, s.LastArrival = h.advanced, h.arrival
	s.Position = mpegts.Duration(h.now)
	if !h.statsAt.IsZero() && h.arrival.Sub(h.statsAt) < statsEvery && len(s.Streams) == len(h.prog.Streams) {
		return
	}
	h.statsAt = h.arrival
	cc := h.an.CCErrors()
	s.CCErrors, s.TableErrors, s.Scrambled = 0, h.an.TableErrors(), false
	for _, n := range cc {
		s.CCErrors += n
	}
	s.Streams = s.Streams[:0]
	for _, st := range h.prog.Streams {
		ss := StreamStats{Stream: st, CCErrors: cc[st.PID]}
		if e := h.es[st.PID]; e != nil {
			ss.Packets, ss.LastData = e.packets, e.last
			ss.Scrambled = !e.scrambled.IsZero() && h.arrival.Sub(e.scrambled) >= ScrambledAfter
		}
		s.Scrambled = s.Scrambled || ss.Scrambled
		s.Streams = append(s.Streams, ss)
	}
}
