package transcode

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// HubInput is the LiveInput of a session without session buffer: the feeder at the ring
// (architecture T-8, T-13). It reads a hub.Reader, drops the tracks the session does not take
// (other audio tracks, subtitles, teletext: ffmpeg sees no more of the source than it needs), and
// hands over at a source keyframe when the source clock wrapped (04 7.5 point 1), when the run
// must renew (point 2) or when the stream starts a new section (T-6). The next run then begins
// with the tables of the stream and that keyframe.
type HubInput struct {
	r      *hub.Reader
	filter *mpegts.Filter
	an     *mpegts.Analyzer
	buf    []byte
	out    []byte

	pending []byte // a chunk kept for the next run (starts at an entry point), nil = none
	resume  bool   // the next Next starts a run: tables first, then pending
	wrapped bool   // the source clock wrapped: hand over at the next entry point
	clock   SourceClock
}

// pcrWrapEdge is how close to the ends of the 33-bit range the program clock must be on both
// sides of a wrap: the last PCR at most this far below 2³³, the next one below it (ten minutes).
const pcrWrapEdge = 10 * 60 * mpegts.ClockRate

// SourceClock follows the PCR of the program's PCR PID and notices a wrap of the 33-bit source
// clock (04 7.5 point 1): the last PCR near 2³³, the next one near 0. A PCR of another PID, or any
// other fall (a jump of the source, which the hub marks as a discontinuity), is no wrap.
type SourceClock struct {
	last int64
	have bool
}

// Wrapped takes the header of the packet the analyzer an was just fed and reports whether the
// clock wrapped before it.
func (c *SourceClock) Wrapped(an *mpegts.Analyzer, h mpegts.Header) bool {
	p, ok := an.Program()
	if !ok || !h.HasPCR || h.PID != p.PCRPID {
		return false
	}
	wrapped := c.have && c.last >= 1<<33-pcrWrapEdge && h.PCR < pcrWrapEdge
	c.last, c.have = h.PCR, true
	return wrapped
}

// NewHubInput reads r and drops the elementary streams on drop. The reader stays the caller's.
func NewHubInput(r *hub.Reader, drop ...uint16) *HubInput {
	return &HubInput{r: r, filter: mpegts.NewFilter(drop...), an: mpegts.NewAnalyzer(0),
		buf: make([]byte, hub.BlockSize+hub.MinRead)}
}

// SetDrop replaces the dropped streams (after a new section, before the next run).
func (h *HubInput) SetDrop(drop ...uint16) { h.filter = mpegts.NewFilter(drop...) }

// Again starts the next run with the tables of the stream and reads on from there: the second try
// of a run that ended before its first output. A run that copies the video drops the picture up to
// the next keyframe.
func (h *HubInput) Again() { h.resume = true }

// Next implements LiveInput.
func (h *HubInput) Next(ctx context.Context, cut bool) ([]byte, error) {
	h.out = h.out[:0]
	var data []byte
	if h.resume {
		h.resume = false
		if t := h.an.Tables(); t != nil {
			h.out = h.filterPackets(h.out, t.Packets)
		}
		data, h.pending = h.pending, nil
	} else {
		c, err := h.r.Read(ctx, h.buf)
		if err != nil {
			return nil, err
		}
		if !c.Start {
			var reason error
			switch {
			case c.NewSection:
				reason = ErrNewSection
			case c.Keyframe != nil && h.wrapped:
				reason = ErrSourceWrap
			case c.Keyframe != nil && cut:
				reason = ErrRunRenewal
			}
			if reason != nil {
				h.pending = append(h.pending[:0:0], c.Data...)
				h.resume, h.wrapped = true, false
				return nil, &HandoverError{Reason: reason}
			}
		}
		data = c.Data
	}
	for i := 0; i+mpegts.PacketSize <= len(data); i += mpegts.PacketSize {
		pkt := data[i : i+mpegts.PacketSize]
		if hd, err := h.an.Feed(pkt); err == nil && h.clock.Wrapped(h.an, hd) {
			h.wrapped = true
		}
		h.out = h.filter.Filter(h.out, pkt)
	}
	return h.out, nil
}

func (h *HubInput) filterPackets(dst, pkts []byte) []byte {
	for i := 0; i+mpegts.PacketSize <= len(pkts); i += mpegts.PacketSize {
		dst = h.filter.Filter(dst, pkts[i:i+mpegts.PacketSize])
	}
	return dst
}
