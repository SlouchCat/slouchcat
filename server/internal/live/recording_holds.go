package live

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/dvr"
	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The stream management of the recordings (concept 28 stage 5, 11-dvr.md 3.3, 3.3a, 3.4, 12; T-2,
// T-17, T-19): the hold «Aufnahme», the reservation before the start and the byte budget of the
// writers. Package dvr sees them as dvr.Streams and dvr.Budget.
//
// A recording is a consumer («Abnehmer») like a viewer: its hold starts the stream at once and
// without staggering, it frees what a viewer frees (04 8.2 steps 0 to 5: grace, precaution, a durable
// channel without a consumer, the last started first, which is deferred), and its stream is never
// freed for anything. Several recordings of a channel hang on the one stream (T-2), each with its
// own reader at the ring. When its last hold goes after the end of a recording the stream rests at
// once, without grace (T-17).
//
// The hold of a recording outlives its stream: when the stream ends (its ladder ran out, the source
// rejects a further connection, the administrator ended it in LA-12), the recording reports an
// outage, waits on the extended ladder of a durable hold (60 s, then 5 min, from the first hour on
// 15 min; 04 5.3, 11 3.3) and holds the channel anew, at once after LA-12 «Beenden» and, while it
// waits for a place or for the one connection of its source, also each time another stream ends
// («erst freigeben, dann verbinden», 11 3.3a). Only «sofort beenden» of a disabled channel (T-29)
// and the shutdown end it from the server's side. A disabled channel does not end it (T-29): it
// runs to its end and may hold its channel anew.
//
// Interpretations of the build session: Z-5 (the reservation starts 2 minutes before the start of
// writing, the planner calls Reserve then) and Z-6 (in single-stream operation of a source the
// reservation, and a recording that waits for the one connection of its source, refuse a new
// stream of another channel of that source that has no recording: the viewer gets «Quelle lehnt
// eine weitere Verbindung ab»; nothing running ends for it).

// recKnobs are the waits of the extended ladder of a recording whose stream ended (04 5.3: 60 s,
// then every 5 minutes, from the first hour on every 15 minutes); the tests set them shorter.
type recKnobs struct {
	first, every, late, hour time.Duration
}

func defaultRecKnobs() recKnobs {
	return recKnobs{first: time.Minute, every: 5 * time.Minute, late: 15 * time.Minute, hour: time.Hour}
}

// recWait is the wait before attempt n (0-based) of the extended ladder, since the stream first
// ended. Called without Service.mu.
func (s *Service) recWait(n int, since time.Duration) time.Duration {
	s.mu.Lock()
	k := s.rk
	s.mu.Unlock()
	var d time.Duration
	switch {
	case n == 0:
		d = k.first
	case since < k.hour:
		d = k.every
	default:
		d = k.late
	}
	if s.k.scale > 1 {
		d = time.Duration(float64(d) / s.k.scale)
	}
	return d
}

// reservation keeps the place of a recording on its channel (Reserve, from 2 minutes before the
// start of writing until its hold is set, E-28-40 (a)), or, with slot false, the one connection of
// its source for a recording that waits for it in single-stream operation (11 3.3a).
type reservation struct {
	channelID int64
	sourceID  int64 // the source of the first usable entry; 0: unknown
	ring      int64 // the ring the stream would reserve
	slot      bool  // counts as a receiver and its ring in the admission
}

// reservedLocked returns the receivers and ring bytes the reservations of recordings keep, except
// for the channel except (the recording's own request) and for channels that are received anyway.
func (s *Service) reservedLocked(except int64) (n int, ring int64) {
	seen := map[int64]bool{}
	for _, r := range s.reserved {
		if !r.slot || r.channelID == except || seen[r.channelID] {
			continue
		}
		if st := s.streams[r.channelID]; st != nil && !st.ending {
			continue
		}
		seen[r.channelID] = true
		n++
		ring += r.ring
	}
	return n, ring
}

// reservedSourceLocked reports whether a recording keeps the one connection of the source in
// single-stream operation against st (interpretation Z-6): a reservation or a waiting recording on
// another channel of the source that is not received, and st carries no recording itself.
func (s *Service) reservedSourceLocked(src *source, st *stream) bool {
	if st.recordingsLocked() > 0 {
		return false
	}
	for _, r := range s.reserved {
		if r.sourceID != src.id || r.channelID == st.channelID {
			continue
		}
		if o := s.streams[r.channelID]; o == nil || o.ending {
			return true
		}
	}
	return false
}

// RecordingStreams returns the stream management for the recordings (dvr.Streams).
func (s *Service) RecordingStreams() dvr.Streams { return recordingStreams{s: s} }

// RecordingBudget returns the byte budget of the writers of the recordings (dvr.Budget).
func (s *Service) RecordingBudget() dvr.Budget { return recordingBudget{s: s} }

type recordingStreams struct{ s *Service }

// Hold sets the hold «Aufnahme» of the recording on the channel (11 3.3): sofort, without
// staggering, at the level of a viewer. A second Hold of the same recording returns the one it has.
// It refuses with dvr.ErrChannelUnavailable for a channel that is unknown, not visible or without a
// usable entry (K-4), with dvr.ErrServerBusy when the highest number of recordings
// (dvr_max_concurrent, E-28-49 (B)) runs or nothing may give way for the place (T-19, 3.3a), and with
// dvr.ErrClosed while the server shuts down.
func (rs recordingStreams) Hold(ctx context.Context, recordingID string, channelID int64) (dvr.Stream, error) {
	s := rs.s
	cfg, err := s.config(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := s.res.Entries(ctx, channelID)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return nil, fmt.Errorf("live: channel %d: %w", channelID, dvr.ErrChannelUnavailable)
	case err != nil:
		return nil, err
	case usableSource(entries) == 0:
		return nil, fmt.Errorf("live: channel %d without a usable entry: %w", channelID, dvr.ErrChannelUnavailable)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, fmt.Errorf("live: %w: %w", ErrShuttingDown, dvr.ErrClosed)
	}
	if r := s.recs[recordingID]; r != nil {
		s.mu.Unlock()
		return r, nil
	}
	if max := maxConcurrent(cfg); max > 0 && len(s.recs) >= max {
		s.mu.Unlock()
		return nil, fmt.Errorf("live: %d recordings run: %w", max, dvr.ErrServerBusy)
	}
	r := &recordingStream{s: s, id: recordingID, channelID: channelID, events: make(chan dvr.Event, 16),
		done: make(chan struct{}), quit: make(chan struct{}), changed: make(chan struct{}),
		sourceID: usableSource(entries)}
	s.recs[recordingID] = r // counts for the highest number while it takes its place
	s.mu.Unlock()

	h, err := s.acquireWith(ctx, channelID, holdRecording, recordingID, levelViewer, false)
	if err != nil {
		s.mu.Lock()
		if s.recs[recordingID] == r {
			delete(s.recs, recordingID)
		}
		s.mu.Unlock()
		var ce *model.LiveCapacityError
		switch {
		case errors.As(err, &ce):
			return nil, fmt.Errorf("live: channel %d: %w", channelID, dvr.ErrServerBusy)
		case errors.Is(err, model.ErrNotFound):
			return nil, fmt.Errorf("live: channel %d: %w", channelID, dvr.ErrChannelUnavailable)
		case errors.Is(err, ErrShuttingDown):
			return nil, fmt.Errorf("live: %w: %w", err, dvr.ErrClosed)
		}
		return nil, err
	}
	s.mu.Lock()
	r.hold = h
	delete(s.reserved, recordingID)
	s.mu.Unlock()
	s.log.Info("live recording hold", "recording_id", recordingID, "channel_id", channelID)
	go r.run()
	return r, nil
}

// maxConcurrent is the highest number of recordings at once, 0 without one.
func maxConcurrent(cfg model.LiveConfig) int {
	if cfg.Recordings == nil {
		return 0
	}
	return cfg.Recordings.MaxConcurrent
}

// usableSource is the source of the first usable entry, 0 without one.
func usableSource(entries []Entry) int64 {
	for _, e := range entries {
		if e.Skip == "" {
			return e.SourceID
		}
	}
	return 0
}

// Reserve keeps the place of the recording on the channel until release is called or its hold is
// set (E-28-40 (a), interpretations Z-5 and Z-6): the planner calls it 2 minutes before the start of
// writing. Until then nothing else takes the place (a receiver under the cap and the ring of the
// channel), and in single-stream operation of its source no other channel of the source gets the one
// connection. Nothing that runs ends for it; at its start the recording frees what a viewer frees.
func (rs recordingStreams) Reserve(recordingID string, channelID int64) func() {
	s := rs.s
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	entries, err := s.res.Entries(ctx, channelID)
	cancel()
	if err != nil {
		s.log.Warn("live recording reservation", "recording_id", recordingID, "channel_id", channelID, "err", err)
	}
	_, ring := ringFor(entries)
	res := &reservation{channelID: channelID, sourceID: usableSource(entries), ring: ring, slot: true}
	s.mu.Lock()
	if r := s.recs[recordingID]; r == nil || r.hold == nil {
		s.reserved[recordingID] = res
	}
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.reserved[recordingID] == res {
				delete(s.reserved, recordingID)
			}
		})
	}
}

// recordingStream is the hold «Aufnahme» of one recording (dvr.Stream). It keeps the channel across
// the ends of its stream; hold is nil while it waits for a new one.
type recordingStream struct {
	s         *Service
	id        string
	channelID int64
	events    chan dvr.Event
	done      chan struct{} // the hold ended from the server's side
	quit      chan struct{} // released or ended: the goroutine returns
	quitOnce  sync.Once

	// under Service.mu
	hold      *Hold
	changed   chan struct{} // closed and replaced when hold changes
	end       dvr.Reason
	ended     bool
	released  bool
	down      bool      // an outage was reported and no data came since
	downSince time.Time // when the outage began
	rejected  bool      // the last stream ended because the source refused the connection
	lastCap   bool      // the last attempt to hold the channel anew was refused by the caps
	sourceID  int64     // the source of the stream, the last one known
	params    dvr.StreamParams
}

func (r *recordingStream) signalLocked() {
	close(r.changed)
	r.changed = make(chan struct{})
}

func (r *recordingStream) stopLocked() { r.quitOnce.Do(func() { close(r.quit) }) }

// finishLocked ends the hold from the server's side with reason (dvr.Stream.End).
func (r *recordingStream) finishLocked(reason dvr.Reason) {
	if r.ended {
		return
	}
	s := r.s
	r.ended, r.end = true, reason
	if h := r.hold; h != nil && !h.gone {
		h.gone = true
		h.err = &StreamError{Code: CodeEndedNow}
		close(h.done)
		s.dropHoldLocked(h, EndOther)
	}
	r.hold = nil
	r.signalLocked()
	close(r.done)
	r.stopLocked()
	if s.recs[r.id] == r {
		delete(s.recs, r.id)
	}
	delete(s.reserved, r.id)
}

// outageLocked reports an outage of the stream at at for reason, once until data comes again.
func (r *recordingStream) outageLocked(reason dvr.Reason, at time.Time) {
	if r.down || r.ended || r.released {
		return
	}
	r.down, r.downSince = true, at
	r.send(dvr.Event{Kind: dvr.EventOutage, At: at, Reason: reason})
}

// send passes an event to the writer; one that finds the channel full is dropped (dvr.Stream).
func (r *recordingStream) send(e dvr.Event) {
	select {
	case r.events <- e:
	default:
		r.s.log.Warn("live recording event dropped", "recording_id", r.id, "kind", int(e.Kind))
	}
}

// run keeps the hold: it waits for the end of the stream and holds the channel anew.
func (r *recordingStream) run() {
	s := r.s
	attempts, first := 0, time.Time{}
	for {
		s.mu.Lock()
		h := r.hold
		s.mu.Unlock()
		if h != nil {
			select {
			case <-h.Done():
			case <-r.quit:
				return
			}
			now := s.now()
			code := codeOfErr(h.Err())
			s.mu.Lock()
			if r.ended || r.released {
				s.mu.Unlock()
				return
			}
			switch code {
			case CodeShutdown:
				r.finishLocked("")
				s.mu.Unlock()
				return
			case CodeEndedNow:
				r.finishLocked(dvr.GapChannelDisabled)
				s.mu.Unlock()
				return
			}
			reason := dvr.GapSourceUnreachable
			if code == CodeStopped {
				reason = dvr.GapStoppedByAdmin
			}
			r.outageLocked(reason, now)
			if !r.downSince.Equal(first) {
				// A new outage (data came since the last one): the extended ladder starts again.
				attempts, first = 0, r.downSince
			}
			r.hold = nil
			r.rejected = code == CodeRejected
			if r.rejected && r.sourceID != 0 {
				// It waits for the one connection of its source (11 3.3a, Z-6).
				s.reserved[r.id] = &reservation{channelID: r.channelID, sourceID: r.sourceID}
			}
			r.signalLocked()
			s.mu.Unlock()
			if code == CodeStopped && r.rehold() {
				continue // LA-12 «Beenden»: the stream reconnects at once
			}
		}
		if !r.pause(s.recWait(attempts, s.now().Sub(first))) {
			return
		}
		attempts++
		r.rehold()
	}
}

// pause waits d before the next attempt, or less when another stream ended while the recording
// waits for a place or for its source; false when the hold ended.
func (r *recordingStream) pause(d time.Duration) bool {
	s := r.s
	s.mu.Lock()
	ended := s.streamEnded
	if !r.rejected && !r.lastCap {
		ended = nil
	}
	s.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ended:
	case <-r.quit:
		return false
	}
	return true
}

// rehold holds the channel anew; true when it has a hold again.
func (r *recordingStream) rehold() bool {
	s := r.s
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	go func() {
		select {
		case <-r.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	h, err := s.acquireWith(ctx, r.channelID, holdRecording, r.id, levelViewer, true)
	s.mu.Lock()
	defer s.mu.Unlock()
	var ce *model.LiveCapacityError
	r.lastCap = errors.As(err, &ce)
	switch {
	case err != nil:
		if errors.Is(err, ErrShuttingDown) {
			r.finishLocked("")
		} else if ctx.Err() == nil && !r.lastCap {
			s.log.Warn("live recording hold again", "recording_id", r.id, "channel_id", r.channelID, "err", err)
		}
		return false
	case r.ended || r.released:
		h.gone = true
		s.dropHoldLocked(h, EndOther)
		return false
	}
	r.hold = h
	r.rejected = false
	if res := s.reserved[r.id]; res != nil && !res.slot {
		delete(s.reserved, r.id)
	}
	r.signalLocked()
	return true
}

// Reader implements dvr.Stream: a reader at the ring of the stream; while there is none, it waits.
func (r *recordingStream) Reader(ctx context.Context) (*hub.Reader, error) {
	s := r.s
	for {
		s.mu.Lock()
		if r.ended || r.released {
			s.mu.Unlock()
			return nil, dvr.ErrClosed
		}
		h, ch := r.hold, r.changed
		s.mu.Unlock()
		if h != nil {
			if rd, err := h.Hub().NewReader(hub.ReaderOptions{}); err == nil {
				return rd, nil
			}
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Params implements dvr.Stream: the entry in use, the parameters and the bitrate measured at the
// ring, and the tracks of the source outside the TS (U-16). Without a stream the last ones known.
func (r *recordingStream) Params() dvr.StreamParams {
	s := r.s
	s.mu.Lock()
	h := r.hold
	if h == nil {
		p := r.params
		s.mu.Unlock()
		return p
	}
	st := h.st
	p := dvr.StreamParams{StreamID: st.cur.StreamID, Bitrate: int64(st.cur.BitrateKbps) * 1000,
		OutOfStream: slices.Clone(st.outOfStream)}
	s.mu.Unlock()
	stats := st.hub.Stats()
	p.Stream = paramsOf(stats)
	if stats.Bitrate > 0 {
		p.Bitrate = stats.Bitrate
	}
	s.mu.Lock()
	r.params = p
	s.mu.Unlock()
	return p
}

// Events implements dvr.Stream.
func (r *recordingStream) Events() <-chan dvr.Event { return r.events }

// Done implements dvr.Stream.
func (r *recordingStream) Done() <-chan struct{} { return r.done }

// End implements dvr.Stream.
func (r *recordingStream) End() dvr.Reason {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.end
}

// Rejected reports whether the last stream of the recording ended because its source refused a
// further connection (pattern A after three attempts, or single-stream operation): a recording that
// got no data at all then failed with dvr.FailSourceRejected (11 3.3a), which no gap reason says.
func (r *recordingStream) Rejected() bool {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.rejected
}

// Release implements dvr.Stream: the hold goes at once, without grace (T-17).
func (r *recordingStream) Release() {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.released {
		return
	}
	r.released = true
	if h := r.hold; h != nil && !h.gone {
		h.gone = true
		s.dropHoldLocked(h, EndOther)
	}
	r.hold = nil
	r.signalLocked()
	r.stopLocked()
	if s.recs[r.id] == r {
		delete(s.recs, r.id)
	}
	delete(s.reserved, r.id)
}

// recordingsOfLocked returns the recordings that hold st.
func (s *Service) recordingsOfLocked(st *stream) []*recordingStream {
	var out []*recordingStream
	for h := range st.holds {
		if h.kind != holdRecording {
			continue
		}
		if r := s.recs[h.owner]; r != nil && r.hold == h {
			out = append(out, r)
		}
	}
	return out
}

// recOutageLocked reports an outage of st at at to its recordings (11 13.3).
func (s *Service) recOutageLocked(st *stream, reason dvr.Reason, at time.Time) {
	for _, r := range s.recordingsOfLocked(st) {
		r.outageLocked(reason, at)
	}
}

// recRunningLocked notes that st runs again: its recordings get data, the next outage is reported.
func (s *Service) recRunningLocked(st *stream) {
	for _, r := range s.recordingsOfLocked(st) {
		r.down, r.downSince = false, time.Time{}
		r.sourceID = st.cur.SourceID
	}
}

// recSwitchedLocked reports to the recordings of st that it runs on another entry from at: their
// next keyframe starts a new part (11 5.5, AK-L-024).
func (s *Service) recSwitchedLocked(st *stream, at time.Time) {
	for _, r := range s.recordingsOfLocked(st) {
		r.send(dvr.Event{Kind: dvr.EventSwitched, At: at})
		r.down, r.downSince = true, at
		r.sourceID = st.cur.SourceID
	}
}

// outageReason maps the end of an attempt of a stream to the reason of a gap: encrypted, an
// interruption of a stream that ran, otherwise unreachable.
func outageReason(code ingest.Code, ran bool) dvr.Reason {
	switch {
	case code == ingest.CodeDRM:
		return dvr.GapSourceEncrypted
	case ran:
		return dvr.GapSourceInterrupted
	}
	return dvr.GapSourceUnreachable
}

// endRecordingsLocked ends every recording of the channel with reason («sofort beenden», T-29) and
// returns how many.
func (s *Service) endRecordingsLocked(channelID int64, reason dvr.Reason) int {
	n := 0
	for _, r := range s.recs {
		if r.channelID == channelID && !r.ended && !r.released {
			r.finishLocked(reason)
			n++
		}
	}
	return n
}

// ChannelRecordings counts the running recordings of the channel, also those that wait for their
// stream (LiveRunning.recordings before «sofort beenden», T-29).
func (s *Service) ChannelRecordings(channelID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.recs {
		if r.channelID == channelID {
			n++
		}
	}
	return n
}

// SourceRecordings counts the running recordings on streams of the source and those that wait for
// a stream of it (LiveRunning.recordings before a source is removed or changed, 11 12).
func (s *Service) SourceRecordings(sourceID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.recs {
		switch h := r.hold; {
		case h != nil && h.st.cur.SourceID == sourceID:
			n++
		case h == nil && r.sourceID == sourceID:
			n++
		}
	}
	return n
}

// OutOfStreamTracks returns the tracks the source of the running stream of the channel delivers
// outside the TS (U-16, E-28-44 (a)), which a recording does not keep: the player (LiveSession) and
// the channel administration (LA-06) say so. nil when there are none or the channel is not received.
func (s *Service) OutOfStreamTracks(channelID int64) []model.LiveOutOfStreamTrack {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.streams[channelID]
	if st == nil || st.ending || len(st.outOfStream) == 0 {
		return nil
	}
	out := make([]model.LiveOutOfStreamTrack, 0, len(st.outOfStream))
	for _, tr := range st.outOfStream {
		out = append(out, model.LiveOutOfStreamTrack{Kind: tr.Kind, Language: tr.Language})
	}
	return out
}

// Recordings counts the recordings that hold a channel now (the overview and the update warning
// read it beside the database).
func (s *Service) Recordings() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.recs)
}

// RecordingBudgetLow reports the hint «Byte-Budget knapp: Aufnahmen ohne Reserve» (13 8.2, 04 8.1,
// attention recording_budget_low): beside the rings and the buffers not even the least parts of the
// running writers fit into the byte budget. No recording fails for it.
func (s *Service) RecordingBudgetLow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recMin == 0 {
		return false
	}
	_, rings := s.usageLocked()
	return rings+s.buffers+s.recMin > s.limits.budget
}

type recordingBudget struct{ s *Service }

// Join implements dvr.Budget: the least part of a writer (dvr.MinBacklog) is kept beside the rings
// until leave; neither a transcode nor a session buffer takes it (11 5.3). It never refuses.
func (b recordingBudget) Join() func() {
	s := b.s
	s.mu.Lock()
	s.recMin += dvr.MinBacklog
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.recMin -= dvr.MinBacklog
			s.mu.Unlock()
		})
	}
}

// TakeBacklog implements dvr.Budget: bytes beyond the least part come from the rest of the budget
// like the backlog of a session buffer.
func (b recordingBudget) TakeBacklog(n int64) bool { return b.s.TakeBacklog(n) }

// GiveBacklog implements dvr.Budget.
func (b recordingBudget) GiveBacklog(n int64) { b.s.GiveBacklog(n) }

// Interface checks.
var (
	_ dvr.Streams = recordingStreams{}
	_ dvr.Stream  = (*recordingStream)(nil)
	_ dvr.Budget  = recordingBudget{}
)
