package live

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/compat"
	"github.com/slouchcat/slouchcat/server/internal/live/source"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// problemConversionFailed: the conversion «Kompatibel» crashed more often than it may restart
// (5.5, «Wandlung gestört»).
const problemConversionFailed problem = "conversion_failed"

// CompatStarter starts the conversion process of a channel: transcode.Runner.StartLiveCompat in
// production, a fake runner in the tests (plan K1-12).
type CompatStarter func(ctx context.Context, in transcode.LiveCompatInput) (compat.Process, error)

// WithCompat sets how the form «Kompatibel» starts its process; without it the server cannot
// convert, and a device that needs the form gets model.ErrLiveNotPlayable.
func WithCompat(start CompatStarter) Option { return func(o *options) { o.compat = start } }

// conversion is the form «Kompatibel» of one channel (5.5, plan B.22): the process of package
// compat, fed from the ring of the original reception from its oldest entry point, and the second
// reception that its MPEG-TS with AAC feeds, with a ring of its own under the rules of the original
// (viewers, linger, generations). It lives from the first viewer of the form to the end of the
// linger of the second reception.
type conversion struct {
	c    *compat.Conversion
	rc   *reception
	gone chan struct{} // closed when the conversion ended
}

// convertible checks before any reception starts that the channel can get the form «Kompatibel»
// for a viewer: a server without the process cannot convert (415), and a new conversion beyond
// the limit is refused (409 live_conversions_busy, plan B.24) unless a conversion without a viewer
// gives way or one is ending (attachCompat).
func (s *Service) convertible(ch *channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.convertibleLocked(ch, true)
}

// convertibleLocked is convertible; with forViewer false (a neighbour, holdConversions) only a
// free place counts, nothing gives way.
func (s *Service) convertibleLocked(ch *channel, forViewer bool) error {
	switch {
	case s.o.compat == nil:
		return model.ErrLiveNotPlayable
	case s.convs[ch.id] != nil || len(s.convs) < s.maxConv:
		return nil
	case forViewer && (s.convVictimLocked() != nil || s.convEndingLocked() != nil):
		return nil
	}
	return model.ErrLiveConversionsBusy
}

// convVictimLocked returns the conversion without a viewer that gives way first to a viewer, in
// the order of 7.2 as for receptions (victimLocked): held as a neighbour before lingering, the
// oldest first, at the same time the lower channel id. A conversion with a viewer never gives way.
func (s *Service) convVictimLocked() *conversion {
	var id int64
	var best *conversion
	bestRank, bestSince := 0, time.Time{}
	for chID, cv := range s.convs {
		rank, since, ok := cv.rc.yieldRank()
		if !ok {
			continue
		}
		older := since.Before(bestSince) || (since.Equal(bestSince) && chID < id)
		if best == nil || rank < bestRank || (rank == bestRank && older) {
			id, best, bestRank, bestSince = chID, cv, rank, since
		}
	}
	return best
}

// convEndingLocked returns a conversion that was stopped and has not ended yet: its place becomes
// free.
func (s *Service) convEndingLocked() *conversion {
	for _, cv := range s.convs {
		if cv.rc.isEnding() {
			return cv
		}
	}
	return nil
}

// attachCompat joins the conversion of the channel or starts it, and returns a viewer of its
// second reception. A conversion that is ending is waited for, then a new one starts. At the limit
// a conversion without a viewer gives way to the viewer (7.2) and is waited for, so that never more
// than the limit of processes run.
func (s *Service) attachCompat(ctx context.Context, ch *channel) (*viewer, *conversion, error) {
	wait := func(gone chan struct{}) error {
		select {
		case <-gone:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	for {
		s.mu.Lock()
		if s.stopped || s.channelOf(ch.id) == nil {
			s.mu.Unlock()
			return nil, nil, model.ErrNotFound
		}
		if cv := s.convs[ch.id]; cv != nil {
			if v, ok := cv.rc.attach(); ok {
				s.mu.Unlock()
				return v, cv, nil
			}
			gone := cv.gone
			s.mu.Unlock()
			if err := wait(gone); err != nil {
				return nil, nil, err
			}
			continue
		}
		if err := s.convertibleLocked(ch, true); err != nil {
			s.mu.Unlock()
			return nil, nil, err
		}
		if len(s.convs) >= s.maxConv {
			cv := s.convVictimLocked()
			if cv != nil {
				cv.rc.stopFor(endGaveWay)
			} else {
				cv = s.convEndingLocked() // convertibleLocked found one of the two
			}
			gone := cv.gone
			s.mu.Unlock()
			if err := wait(gone); err != nil {
				return nil, nil, err
			}
			continue
		}
		cv := s.startConversionLocked(ch)
		v, _ := cv.rc.attach() // nothing ends a reception that does not run yet
		cv.rc.start()
		s.mu.Unlock()
		return v, cv, nil
	}
}

// startConversionLocked registers and starts the conversion of a channel; the caller attaches its
// viewer and then starts the second reception.
func (s *Service) startConversionLocked(ch *channel) *conversion {
	in := transcode.LiveCompatInput{Video: pictureOf(s.formatsLocked(ch))}
	start := s.o.compat
	cv := &conversion{gone: make(chan struct{})}
	cv.c = compat.New(func(ctx context.Context) (compat.Process, error) { return start(ctx, in) }, s.conversionInput(ch.id), s.now)
	sc := s.receiverLocked(ch).sc
	cv.c.OnCrash(func(err error) {
		// ffmpeg reads only pipes, so its error output names no address; it still goes through
		// the scrubber of the source (K31-S-01).
		s.log.Warn("live conversion crashed", "channel_id", ch.id, "err", sc.text(err.Error()))
	})
	// The second reception's log lines name the channel and the form.
	cv.rc = newReception(nil, s.log.With("channel_id", ch.id, "form", "compatible"), sc.text, func(pr problem) {
		s.mu.Lock()
		if s.convs[ch.id] == cv {
			delete(s.convs, ch.id)
		}
		if pr != problemNone {
			// Only the form ends; the source and its original viewers are not disturbed (K31-S-11).
			src := s.sourceRTLocked(ch.sourceID)
			src.problem, src.problemAt = problemConversionFailed, s.now()
		}
		s.mu.Unlock()
		cv.c.Close()
		close(cv.gone)
	})
	cv.rc.open = cv.open
	cv.rc.linger = s.lingerLocked(ch)
	s.convs[ch.id] = cv
	cv.c.Start()
	return cv
}

// holdConversions keeps the conversions of the neighbours a viewer of the form «Kompatibel» holds
// warm (5.5 «Nachbarn», only multicast channels, see holdNeighbours) running, within the limit of
// conversions: zapping in the browser need not start a process at every step. A neighbour starts
// only in a free place and pushes nothing out; it is held without a viewer (reception.hold), so it
// gives way to a viewer first (7.2). The returned function gives them back.
func (s *Service) holdConversions(ch *channel, ids []int64) func() {
	if !isMulticastAddress(ch.address) {
		return func() {}
	}
	var held []*reception
	s.mu.Lock()
	for _, id := range ids {
		n := s.channelOf(id)
		if n == nil || s.recs[id] == nil {
			s.log.Debug("live neighbour conversion not held", "channel_id", id, "reason", "not_warm")
			continue
		}
		if pictureOf(s.formatsLocked(n)) == "mpeg2" {
			continue // no browser decodes it (11.4): by design, not a fault
		}
		cv, fresh := s.convs[id], false
		if cv == nil {
			if s.convertibleLocked(n, false) != nil {
				s.log.Debug("live neighbour conversion not held", "channel_id", id, "reason", "conversions_busy")
				continue
			}
			cv, fresh = s.startConversionLocked(n), true
		}
		if cv.rc.hold() {
			held = append(held, cv.rc)
		}
		if fresh {
			cv.rc.start()
		}
	}
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			for _, rc := range held {
				rc.unhold()
			}
		})
	}
}

// stopConversionLocked ends the conversion of a channel, if it runs.
func (s *Service) stopConversionLocked(id int64) *reception {
	cv := s.convs[id]
	if cv == nil {
		return nil
	}
	cv.rc.stop()
	return cv.rc
}

// conversionInput opens the input of a conversion process: a viewer of the original reception
// from the oldest entry point of its ring (5.5). It never starts a reception; without one the
// process cannot start (and counts as a crash of the conversion).
func (s *Service) conversionInput(id int64) compat.Input {
	return func(ctx context.Context) (io.ReadCloser, error) {
		s.mu.Lock()
		rc := s.recs[id]
		var v *viewer
		ok := false
		if rc != nil {
			v, ok = rc.attachFeed()
		}
		s.mu.Unlock()
		if !ok {
			return nil, errStopped
		}
		v.oldest = true
		rctx, cancel := context.WithCancel(ctx)
		return &ringInput{v: v, ctx: rctx, cancel: cancel}, nil
	}
}

// ringInput reads the channel data of a viewer (no keep-alive packets) for a conversion process.
// Close ends a Read that waits.
type ringInput struct {
	v      *viewer
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	buf    []byte
	rest   []byte
	closed bool
}

func (in *ringInput) Read(p []byte) (int, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return 0, io.ErrClosedPipe
	}
	for len(in.rest) == 0 {
		if in.buf == nil {
			in.buf = make([]byte, copyChunk)
		}
		n, data, err := in.v.read(in.ctx, in.buf)
		if err != nil {
			return 0, err
		}
		if data {
			in.rest = in.buf[:n]
		}
	}
	n := copy(p, in.rest)
	in.rest = in.rest[n:]
	return n, nil
}

func (in *ringInput) Close() error {
	in.cancel()
	in.mu.Lock()
	defer in.mu.Unlock()
	if !in.closed {
		in.closed = true
		in.v.close()
	}
	return nil
}

// open is the opener of the second reception: the MPEG-TS of the conversion's running process. A
// process that ends (a new generation or a restart after a crash) is followed by the next one on
// the same connection, with a new generation of the ring (5.5: the fetches of this form end); a
// conversion that is disturbed ends the reception (problemConversionFailed).
func (cv *conversion) open(ctx context.Context) (io.ReadCloser, error) {
	cur, err := cv.c.OpenTS(ctx)
	if err != nil {
		return nil, err
	}
	sctx, cancel := context.WithCancel(ctx)
	return &convStream{c: cv.c, seam: cv.rc.newGeneration, ctx: sctx, cancel: cancel, cur: cur}, nil
}

// convStream is one connection of the second reception. Close ends a Read that waits.
type convStream struct {
	c      *compat.Conversion
	seam   func()
	ctx    context.Context
	cancel context.CancelFunc

	mu  sync.Mutex
	cur io.ReadCloser // nil once closed
}

func (st *convStream) Read(p []byte) (int, error) {
	for {
		st.mu.Lock()
		cur := st.cur
		st.mu.Unlock()
		if cur == nil {
			return 0, compat.ErrClosed
		}
		n, err := cur.Read(p)
		if n > 0 || err == nil {
			return n, nil
		}
		if !errors.Is(err, compat.ErrGeneration) && !errors.Is(err, compat.ErrSlow) {
			return 0, err
		}
		_ = cur.Close()
		st.seam()
		next, err := st.c.OpenTS(st.ctx)
		st.mu.Lock()
		closed := st.cur == nil
		if !closed && err == nil {
			st.cur = next
		}
		st.mu.Unlock()
		switch {
		case err != nil:
			return 0, err
		case closed:
			_ = next.Close()
			return 0, compat.ErrClosed
		}
	}
}

func (st *convStream) Close() error {
	st.cancel()
	st.mu.Lock()
	cur := st.cur
	st.cur = nil
	st.mu.Unlock()
	if cur != nil {
		return cur.Close()
	}
	return nil
}

// WithRepack sets how an HLS source in fMP4 starts its repack «HLS-fMP4 → TS» (5.3): a closure
// over transcode.Runner.StartLiveRepack. Without it such a source ends as unsupported.
func WithRepack(start source.StartRepack) Option { return func(o *options) { o.repack = start } }
