package ingest

import (
	"errors"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// feeder hands the bytes of one receive to the hub (streaming 2.7): it finds the packet
// boundaries (mpegts.Aligner), keeps the one program of the channel (mpegts.Selector, all its
// tracks) and writes whole packets. Until the stream runs (tables and a first keyframe in this
// receive, deadline 2) an analyzer of its own watches the packets, so a ring that still holds
// the keyframes of an earlier connection does not count.
type feeder struct {
	h         *hub.Hub
	al        mpegts.Aligner
	sel       *mpegts.Selector
	an        *mpegts.Analyzer
	keyed     bool
	newSource bool
	wrote     bool
	onRunning func()
	pkts, out []byte
	site      string
}

func newFeeder(h *hub.Hub, program uint16, newSource bool, onRunning func(), site string) *feeder {
	f := &feeder{h: h, sel: mpegts.NewSelector(program), an: mpegts.NewAnalyzer(0), newSource: newSource,
		onRunning: onRunning, site: site}
	f.an.OnPicture = func(p mpegts.Picture) {
		if p.Keyframe {
			f.keyed = true
		}
	}
	return f
}

// running reports whether tables and a keyframe arrived in this receive.
func (f *feeder) running() bool { return f.an == nil }

// write takes the next bytes of the stream.
func (f *feeder) write(b []byte) error {
	f.pkts = f.al.Align(f.pkts[:0], b)
	return f.emit()
}

// endSegment passes the last packet of an HLS segment and tells the hub that the next segment
// need not continue the counters.
func (f *feeder) endSegment() error {
	f.pkts = f.al.Flush(f.pkts[:0])
	if err := f.emit(); err != nil {
		return err
	}
	f.h.Boundary()
	return nil
}

// discontinuity marks a jump of the source (EXT-X-DISCONTINUITY, a jump of the media sequence).
func (f *feeder) discontinuity() {
	f.al.Reset()
	if f.wrote {
		f.h.Discontinuity()
	}
}

func (f *feeder) emit() error {
	f.out = f.out[:0]
	for i := 0; i+mpegts.PacketSize <= len(f.pkts); i += mpegts.PacketSize {
		f.out = f.sel.Select(f.out, f.pkts[i:i+mpegts.PacketSize])
	}
	if len(f.out) == 0 {
		return nil
	}
	if !f.wrote {
		// A new connection: readers see a discontinuity, a new source starts a section (T-6).
		f.wrote = true
		if f.h.Stats().Bytes > 0 {
			if f.newSource {
				f.h.NewSection()
			} else {
				f.h.Discontinuity()
			}
		}
	}
	if f.an != nil {
		for i := 0; i+mpegts.PacketSize <= len(f.out); i += mpegts.PacketSize {
			_, _ = f.an.Feed(f.out[i : i+mpegts.PacketSize]) // a broken header is counted by the hub
		}
	}
	if err := f.h.Write(f.out, time.Now()); err != nil {
		var inv *hub.InvalidDataError
		if errors.As(err, &inv) {
			return &Error{Code: CodeInvalidData, Site: f.site, Stack: inv.Stack, cause: err}
		}
		return &Error{Code: CodeStopped, Site: f.site, cause: err}
	}
	if f.an != nil && f.keyed {
		if _, ok := f.an.Program(); ok {
			f.an = nil
			if f.onRunning != nil {
				f.onRunning()
			}
		}
	}
	return nil
}
