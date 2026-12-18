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

// WithPictureConversion allows the variant of the form «Kompatibel» whose picture is encoded anew
// (package 9, 21.3). Set it only when the backend can encode (transcode.LiveCanEncode); without it
// only the picture-copying variant runs, and a device that needs the other gets
// model.ErrLiveNotPlayable.
func WithPictureConversion(on bool) Option { return func(o *options) { o.encode = on } }

// picture is the variant of a conversion «Kompatibel» (package 9, decisions of 15 December 2026):
// the picture copied, or decoded, deinterlaced and encoded anew as H.264. Each running variant is
// a conversion of its own and counts once against the limit of conversions.
type picture int

const (
	pictureCopied picture = iota
	pictureEncoded
)

// String is the value of the log attribute picture.
func (p picture) String() string {
	if p == pictureEncoded {
		return "encoded"
	}
	return "copied"
}

// convKey names a conversion: its channel and its variant.
type convKey struct {
	ch  int64
	pic picture
}

// less orders keys by channel, then variant (the tie of convVictimLocked).
func (k convKey) less(o convKey) bool { return k.ch < o.ch || (k.ch == o.ch && k.pic < o.pic) }

// canEncode reports whether the server runs the variant with the picture encoded anew.
func (s *Service) canEncode() bool { return s.o.compat != nil && s.o.encode }

// conversion is the form «Kompatibel» of one channel in one variant (5.5, plan B.22): the process of package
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
// in the variant pic for a viewer: a server without the process, or without the encoding variant,
// cannot convert (415), and a new conversion beyond the limit is refused (409
// live_conversions_busy, plan B.24) unless a conversion without a viewer gives way or one is
// ending (attachCompat). Both variants share the one limit.
func (s *Service) convertible(ch *channel, pic picture) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.convertibleLocked(ch, pic, true)
}

// convertibleLocked is convertible; with forViewer false (a neighbour, holdConversions) only a
// free place counts, nothing gives way.
func (s *Service) convertibleLocked(ch *channel, pic picture, forViewer bool) error {
	switch {
	case s.o.compat == nil, pic == pictureEncoded && !s.o.encode:
		return model.ErrLiveNotPlayable
	case s.convs[convKey{ch.id, pic}] != nil || len(s.convs) < s.maxConv:
		return nil
	case forViewer && (s.convVictimLocked() != nil || s.convEndingLocked() != nil):
		return nil
	}
	return model.ErrLiveConversionsBusy
}

// convVictimLocked returns the conversion without a viewer that gives way first to a viewer, in
// the order of 7.2 as for receptions (victimLocked): held as a neighbour before lingering, the
// oldest first, at the same time the lower channel id (then the copying variant). A conversion
// with a viewer never gives way.
func (s *Service) convVictimLocked() *conversion {
	var id convKey
	var best *conversion
	bestRank, bestSince := 0, time.Time{}
	for key, cv := range s.convs {
		rank, since, ok := cv.rc.yieldRank()
		if !ok {
			continue
		}
		older := since.Before(bestSince) || (since.Equal(bestSince) && key.less(id))
		if best == nil || rank < bestRank || (rank == bestRank && older) {
			id, best, bestRank, bestSince = key, cv, rank, since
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

// attachCompat joins the conversion of the channel in the variant pic or starts it, and returns a
// viewer of its second reception. A conversion that is ending is waited for, then a new one starts. At the limit
// a conversion without a viewer gives way to the viewer (7.2) and is waited for, so that never more
// than the limit of processes run.
func (s *Service) attachCompat(ctx context.Context, ch *channel, pic picture) (*viewer, *conversion, error) {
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
		if cv := s.convs[convKey{ch.id, pic}]; cv != nil {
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
		if err := s.convertibleLocked(ch, pic, true); err != nil {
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
		cv := s.startConversionLocked(ch, pic)
		v, _ := cv.rc.attach() // nothing ends a reception that does not run yet
		cv.rc.start()
		s.mu.Unlock()
		return v, cv, nil
	}
}

// startConversionLocked registers and starts the conversion of a channel in the variant pic; the
// caller attaches its viewer and then starts the second reception.
func (s *Service) startConversionLocked(ch *channel, pic picture) *conversion {
	key := convKey{ch.id, pic}
	in := transcode.LiveCompatInput{Video: pictureOf(s.formatsLocked(ch)), Encode: pic == pictureEncoded}
	start := s.o.compat
	cv := &conversion{gone: make(chan struct{})}
	cv.c = compat.New(func(ctx context.Context) (compat.Process, error) { return start(ctx, in) }, s.conversionInput(ch.id), s.now)
	sc := s.receiverLocked(ch).sc
	// The lines of the conversion and of its second reception name the channel, the form and the
	// variant (never an address, K31-S-01).
	log := s.log.With("channel_id", ch.id, "form", "compatible", "picture", pic.String())
	cv.c.OnCrash(func(err error) {
		// ffmpeg reads only pipes, so its error output names no address; it still goes through
		// the scrubber of the source (K31-S-01).
		log.Warn("live conversion crashed", "err", sc.text(err.Error()))
	})
	cv.c.OnNewGeneration(func(err error) {
		log.Info("live conversion restarted", "reason", generationReason(err))
	})
	cv.rc = newReception(nil, log, sc.text, func(pr problem) {
		s.mu.Lock()
		if s.convs[key] == cv {
			delete(s.convs, key)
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
	s.convs[key] = cv
	log.Info("live conversion started")
	cv.c.Start()
	return cv
}

// neighbourPick decides the variant of a neighbour's conversion for the viewer that holds it, on
// the same information as for the viewer's own channel (the neighbour's formats and the interlace
// of its reception): pic with hold true holds that variant, hold false none; wait true means it
// cannot be decided before the neighbour's reception reached its first access point.
type neighbourPick func(formats []string, sc scan) (pic picture, hold, wait bool)

// holdConversions keeps the conversions of the neighbours a viewer of the form «Kompatibel» holds
// warm (5.5 «Nachbarn», only multicast channels, see holdNeighbours) running, each in the variant
// pick gives for this viewer (decision «Vorladen» of 15 December 2026), within the limit of
// conversions: zapping in the browser need not start a process at every step. A neighbour starts
// only in a free place and pushes nothing out; it is held without a viewer (reception.hold), so it
// gives way to a viewer first (7.2). A neighbour whose variant waits for the first access point
// of its reception is decided by a goroutine once it has one (holdWhenKnown), never guessed; such
// neighbours take a free place in the order they reach it. The returned function gives them back
// and ends the waiting.
func (s *Service) holdConversions(ch *channel, ids []int64, pick neighbourPick) func() {
	if !isMulticastAddress(ch.address) {
		return func() {}
	}
	h := &convHolds{done: make(chan struct{})}
	s.mu.Lock()
	for _, id := range ids {
		n, rc := s.channelOf(id), s.recs[id]
		if n == nil || rc == nil {
			s.log.Debug("live neighbour conversion not held", "channel_id", id, "reason", "not_warm")
			continue
		}
		if s.holdConversionLocked(n, rc, pick, h) {
			go s.holdWhenKnown(n, rc, pick, h)
		}
	}
	s.mu.Unlock()
	return h.release
}

// holdConversionLocked holds the conversion of neighbour n (reception rc) in the variant pick
// gives, starting it in a free place; true when the variant must wait for the first access point.
func (s *Service) holdConversionLocked(n *channel, rc *reception, pick neighbourPick, h *convHolds) bool {
	pic, hold, wait := pick(s.mediaLocked(n, rc))
	switch {
	case wait:
		return true
	case !hold, h.isReleased():
		return false // a picture the viewer gets no conversion of (11.4): by design, not a fault
	}
	cv, fresh := s.convs[convKey{n.id, pic}], false
	if cv == nil {
		if s.convertibleLocked(n, pic, false) != nil {
			s.log.Debug("live neighbour conversion not held", "channel_id", n.id, "picture", pic.String(), "reason", "conversions_busy")
			return false
		}
		cv, fresh = s.startConversionLocked(n, pic), true
	}
	if cv.rc.hold() && !h.add(cv.rc) {
		// Given back meanwhile. A second reception has no onIdle, so unhold takes no lock of the
		// service.
		cv.rc.unhold()
	}
	if fresh {
		cv.rc.start()
	}
	return false
}

// holdWhenKnown decides the variant of neighbour n once its reception rc published its first
// access point (or the formats that make waiting needless), then holds it as holdConversionLocked
// does. It ends when the hold is given back, the reception ends or the service stops.
func (s *Service) holdWhenKnown(n *channel, rc *reception, pick neighbourPick, h *convHolds) {
	for {
		rc.ring.mu.RLock()
		ended, changed := rc.ring.ended, rc.ring.changed
		rc.ring.mu.RUnlock()
		if ended {
			return
		}
		s.mu.Lock()
		if s.stopped || s.recs[n.id] != rc {
			s.mu.Unlock()
			return
		}
		later := s.holdConversionLocked(n, rc, pick, h)
		s.mu.Unlock()
		if !later {
			return
		}
		select {
		case <-changed:
		case <-h.done:
			return
		}
	}
}

// convHolds are the neighbour conversions one viewer holds (holdConversions).
type convHolds struct {
	done chan struct{} // closed by release: the waiting decisions end

	mu       sync.Mutex
	held     []*reception
	released bool
}

// add records a hold; false when the holds were given back already (the caller gives it back).
func (h *convHolds) add(rc *reception) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released {
		return false
	}
	h.held = append(h.held, rc)
	return true
}

func (h *convHolds) isReleased() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.released
}

// release gives every hold back, once.
func (h *convHolds) release() {
	h.mu.Lock()
	if h.released {
		h.mu.Unlock()
		return
	}
	h.released = true
	held := h.held
	h.held = nil
	h.mu.Unlock()
	close(h.done)
	for _, rc := range held {
		rc.unhold()
	}
}

// stopConversionLocked ends the conversions of a channel in both variants, those that run.
func (s *Service) stopConversionLocked(id int64) {
	for _, pic := range []picture{pictureCopied, pictureEncoded} {
		if cv := s.convs[convKey{id, pic}]; cv != nil {
			cv.rc.stop()
		}
	}
}

// conversionInput opens the input of a conversion process: a viewer of the original reception
// from the oldest entry point of its ring (5.5). It never starts a reception; without one the
// conversion ends with compat.ErrInputEnded (its second reception ends as stopped, the source
// keeps the problem of the original).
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
			return nil, compat.ErrInputEnded
		}
		v.oldest = true
		rctx, cancel := context.WithCancel(ctx)
		return &ringInput{v: v, ctx: rctx, cancel: cancel}, nil
	}
}

// newGenerationError is the end of a conversion's input at a new generation of its channel, with
// the reason the ring recorded ("" when not known).
type newGenerationError struct{ reason string }

func (e *newGenerationError) Error() string { return compat.ErrNewGeneration.Error() + ": " + e.reason }
func (e *newGenerationError) Unwrap() error { return compat.ErrNewGeneration }

// generationReason returns the reason of a new generation for the log, "new_generation" when not
// known.
func generationReason(err error) string {
	var ge *newGenerationError
	if errors.As(err, &ge) && ge.reason != "" {
		return ge.reason
	}
	return "new_generation"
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
		if errors.Is(err, errGeneration) {
			in.v.r.mu.RLock()
			reason := in.v.r.genReason
			in.v.r.mu.RUnlock()
			return 0, &newGenerationError{reason: reason} // no crash (5.5)
		}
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
