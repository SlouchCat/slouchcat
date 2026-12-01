package spool

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// The values of streaming 4.4 and architecture 14.5.
const (
	// MinDuration is the least length of a segment: consecutive GOPs are joined until a segment
	// lasts at least this long. With a transcode ffmpeg sets a keyframe every 2 s, so its segments
	// follow the 2-second grid.
	MinDuration = 2 * time.Second
	// MinTarget is the least target duration of a playlist in seconds.
	MinTarget = 2
	// DefaultKeep is how many complete segments the index keeps for lookups (the playlist shows
	// fewer; a segment outside the window answers 404 anyway).
	DefaultKeep = 8
)

// ErrGone is returned for a segment that is no longer in its hub (overwritten, the hub closed).
var ErrGone = errors.New("spool: segment gone")

// Segment is a complete segment of an output.
type Segment struct {
	Seq      int64 // media sequence number, rising over the generations of one tune
	Gen      int   // output generation (segment path seg/{gen}/{n})
	DiscSeq  int64 // discontinuity sequence number of the segment (its own discontinuity included)
	Start    int64 // hub position of its first packet
	End      int64 // hub position after its last packet
	Tables   []byte
	Duration time.Duration
	PTS      int64     // PTS of its keyframe on the hub's timeline (90 kHz)
	At       time.Time // arrival of its keyframe in the hub (EXT-X-PROGRAM-DATE-TIME)
	// Discontinuity: the segment follows a discontinuity, a gap, a new section or generation.
	Discontinuity bool
	Section       uint64
}

// Options configure a Segmenter.
type Options struct {
	// MinDuration is the least length of a segment; 0 is MinDuration.
	MinDuration time.Duration
	// Target is the stored longest segment duration of the channel (streaming 4.4): the target
	// duration of the first generation is it rounded up, at least MinTarget seconds.
	Target time.Duration
	// FirstSeq, Gen and DiscSeq continue a previous output of the same tune (Next), so media and
	// discontinuity sequences keep rising; StartDisc gives the first segment a discontinuity.
	FirstSeq  int64
	Gen       int
	DiscSeq   int64
	StartDisc bool
	// Keep is how many complete segments the index keeps; 0 is DefaultKeep.
	Keep int
	// OnSection is told (from the goroutine of Run) when the stream starts a new section: the
	// session decides its path again (T-6).
	OnSection func()
}

type openSeg struct {
	start   int64
	end     int64 // set once closing
	closing bool  // a discontinuity ended it; it completes at the next keyframe
	pts     int64
	at      time.Time
	tables  []byte
	disc    bool
	section uint64
}

// Segmenter cuts the segments of one output from a hub reader. Run feeds it from one goroutine;
// every other method may be called from anywhere.
type Segmenter struct {
	h    *hub.Hub
	o    Options
	an   *mpegts.Analyzer
	disc bool // the next segment starts after a discontinuity

	// runMu guards open and lastEnd: Run changes them, Finish completes the open segment.
	runMu   sync.Mutex
	open    *openSeg
	lastEnd int64

	mu       sync.Mutex
	segs     []Segment
	next     int64
	gen      int
	target   int
	discSeq  int64
	done     bool // a segment completed in this segmenter
	first    chan struct{}
	changed  chan struct{}
	err      error
	finished chan struct{}
}

// New returns a segmenter over h.
func New(h *hub.Hub, o Options) *Segmenter {
	if o.MinDuration <= 0 {
		o.MinDuration = MinDuration
	}
	if o.Keep <= 0 {
		o.Keep = DefaultKeep
	}
	return &Segmenter{h: h, o: o, an: mpegts.NewAnalyzer(0), next: o.FirstSeq, gen: o.Gen, discSeq: o.DiscSeq,
		target: TargetSeconds(o.Target), first: make(chan struct{}), changed: make(chan struct{}),
		finished: make(chan struct{})}
}

// TargetSeconds is the target duration of a playlist for a longest segment d: d rounded up,
// at least MinTarget.
func TargetSeconds(d time.Duration) int {
	return max(MinTarget, int(math.Ceil(d.Seconds())))
}

// Hub is the hub the segments lie in.
func (s *Segmenter) Hub() *hub.Hub { return s.h }

// Run reads r until ctx ends or the hub closes and returns why. The reader stays the caller's.
func (s *Segmenter) Run(ctx context.Context, r *hub.Reader) (err error) {
	defer func() {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.finished)
	}()
	buf := make([]byte, hub.BlockSize+hub.MinRead)
	for {
		c, err := r.Read(ctx, buf)
		if err != nil {
			return err
		}
		s.runMu.Lock()
		section := s.chunk(c)
		s.runMu.Unlock()
		if section && s.o.OnSection != nil {
			s.o.OnSection()
		}
	}
}

// Drained is the stream position up to which Run has read the hub.
func (s *Segmenter) Drained() int64 {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	return s.lastEnd
}

// Finish completes the open segment at the end of what Run read, lasting until end (the end of the
// last picture in the time of EXT-X-PROGRAM-DATE-TIME): the tail of an output whose input came to
// its end (the playback of a recording, stage 5), which no next keyframe closes. Call it once Run
// read everything (Drained) and before the hub closes; a segment of no time is left out.
func (s *Segmenter) Finish(end time.Time) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	o := s.open
	if o == nil {
		return
	}
	s.open = nil
	stop := s.lastEnd
	if o.closing {
		stop = o.end
	}
	s.complete(o, stop, end.Sub(o.at))
}

// Finished is closed when Run returned; Err then says why.
func (s *Segmenter) Finished() <-chan struct{} { return s.finished }

// Err is the error Run returned, nil while it runs.
func (s *Segmenter) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// chunk takes one chunk of the reader; it reports whether the chunk started a new section.
func (s *Segmenter) chunk(c hub.Chunk) bool {
	tables, data := c.Data[:c.Tables], c.Data[c.Tables:]
	section := false
	switch {
	case c.Start:
		s.disc = s.o.StartDisc
	case c.Gap || c.Discontinuity || c.NewSection:
		if s.open != nil && !s.open.closing {
			s.open.closing, s.open.end = true, s.lastEnd
		}
		s.disc = true
		section = c.NewSection
	}
	if k := c.Keyframe; k != nil {
		if o := s.open; o != nil && (o.closing || time.Duration((k.Time-o.pts)*int64(time.Second)/mpegts.ClockRate) >= s.o.MinDuration) {
			end := c.Pos
			if o.closing {
				end = o.end
			}
			s.complete(o, end, time.Duration((k.Time-o.pts)*int64(time.Second)/mpegts.ClockRate))
			s.open = nil
		}
		if s.open == nil {
			var tb []byte
			if len(tables) > 0 {
				tb = append([]byte(nil), tables...)
			} else if t := s.an.Tables(); t != nil {
				tb = mpegts.StampTables(nil, t.Packets, s.an.LastCC)
			}
			s.open = &openSeg{start: c.Pos, pts: k.Time, at: k.Arrival, tables: tb, disc: s.disc, section: c.Section}
			s.disc = false
		}
	}
	for i := 0; i+mpegts.PacketSize <= len(tables); i += mpegts.PacketSize {
		_, _ = s.an.Feed(tables[i : i+mpegts.PacketSize]) // a broken packet is counted and skipped
	}
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		_, _ = s.an.Feed(data[i : i+mpegts.PacketSize])
	}
	s.lastEnd = c.Pos + int64(len(data))
	return section
}

// complete enters the open segment o, ending at end, into the index.
func (s *Segmenter) complete(o *openSeg, end int64, d time.Duration) {
	if end <= o.start || d <= 0 {
		return // nothing between the keyframe and the discontinuity
	}
	seg := Segment{Start: o.start, End: end, Tables: o.tables, Duration: d, PTS: o.pts, At: o.at,
		Discontinuity: o.disc, Section: o.section}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := int(math.Round(d.Seconds())); r > s.target {
		// RFC 8216: no segment may exceed the target duration, and the target duration of a
		// playlist never changes. A longer segment starts a new generation with a larger one.
		if s.done {
			s.gen++
			seg.Discontinuity = true
		}
		s.target = TargetSeconds(d)
	}
	if seg.Discontinuity {
		s.discSeq++
	}
	seg.Seq, seg.Gen, seg.DiscSeq = s.next, s.gen, s.discSeq
	s.next++
	s.segs = append(s.segs, seg)
	if len(s.segs) > s.o.Keep {
		s.segs = append(s.segs[:0:0], s.segs[len(s.segs)-s.o.Keep:]...)
	}
	if !s.done {
		s.done = true
		close(s.first)
	}
	close(s.changed)
	s.changed = make(chan struct{})
}

// First is closed when the first segment is complete.
func (s *Segmenter) First() <-chan struct{} { return s.first }

// Changed is closed when the next segment completes (a new channel after each).
func (s *Segmenter) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Segments returns the complete segments of the index, oldest first.
func (s *Segmenter) Segments() []Segment {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Segment(nil), s.segs...)
}

// Target returns the target duration of the current generation in seconds.
func (s *Segmenter) Target() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.target
}

// Next returns the values a following output of the same tune continues with: the next media
// sequence number, the next generation and the discontinuity sequence so far.
func (s *Segmenter) Next() (seq int64, gen int, discSeq int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next, s.gen + 1, s.discSeq
}

// Lookup finds segment seq of generation gen in the index.
func (s *Segmenter) Lookup(gen int, seq int64) (Segment, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seg := range s.segs {
		if seg.Seq == seq && seg.Gen == gen {
			return seg, true
		}
	}
	return Segment{}, false
}

// Read copies the segment out of its hub: the tables first, then the packets of the ring, both
// without the elementary streams on drop. Without drop the packets of the ring stay byte for byte
// as they are (T-12). ErrGone when the hub has overwritten or dropped the range.
func (s *Segmenter) Read(seg Segment, drop []uint16) ([]byte, error) {
	size := int(seg.End - seg.Start)
	raw := make([]byte, 0, len(seg.Tables)+size)
	raw = append(raw, seg.Tables...)
	raw = raw[:len(seg.Tables)+size]
	for pos := seg.Start; pos < seg.End; {
		n, err := s.h.ReadAt(pos, raw[len(seg.Tables)+int(pos-seg.Start):])
		if err != nil {
			return nil, ErrGone
		}
		pos += int64(n)
	}
	if len(drop) == 0 {
		return raw, nil
	}
	f := mpegts.NewFilter(drop...)
	out := make([]byte, 0, len(raw))
	for i := 0; i+mpegts.PacketSize <= len(raw); i += mpegts.PacketSize {
		out = f.Filter(out, raw[i:i+mpegts.PacketSize])
	}
	return out, nil
}
