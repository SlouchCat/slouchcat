package live

import (
	"context"
	"errors"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// seekLiveSession, «spiele ab Uhrzeit» (concept 28 stage 4, contract 1.51.0; 05 4.5, 10 6 and 12,
// W-1). Since stage 5 also in a session that plays a recording, without «Timeshift»
// (session_recording.go). The checks keep the order of 12 9.3: the right «Live-TV» and «Timeshift» of the request,
// then the own session (another profile's and an unknown one are the same 404, an own ended one
// 410), then a running buffer of its tune (none: 404 as without the right), only then the limit
// of the restarts (429 live_too_fast with Retry-After). A time before the window plays from its
// start, one after the live edge from the newest segment.
//
// On the direct path a seek is a new start position in the same playlist (the list of the buffer
// already holds the whole window); no process starts. With a transcode it starts ffmpeg again at
// the keyframe of the buffer segment that holds the time, a new output generation with a
// discontinuity (restartOutputAt, at most RestartsPer in RestartWindow), and answers once its first
// segment is there, at most restartWait. StartPosition is in seconds from the start of the
// playlist the client loads next; the same place stands in its EXT-X-START.

// Seek implements api.LiveSeekService.
func (s *Sessions) Seek(ctx context.Context, session model.Session, liveSessionID string, at time.Time) (model.LiveSession, error) {
	if s.rights.Check(session) != nil {
		return model.LiveSession{}, model.ErrNotFound
	}
	if rp := s.ownRecording(session, liveSessionID); rp != nil {
		// A recording is its own buffer: the seek needs no «Timeshift» (stage 5, 11 6.2 «Spulen»).
		pos, err := rp.seek(ctx, at)
		if err != nil {
			return model.LiveSession{}, err
		}
		ls := rp.view()
		ls.StartPosition = pos
		return ls, nil
	}
	if !session.LiveRights().Timeshift {
		return model.LiveSession{}, model.ErrNotFound
	}
	ss, err := s.own(ctx, session, liveSessionID)
	if err != nil {
		return model.LiveSession{}, err
	}
	ss.mu.Lock()
	t, right := ss.cur, ss.tsRight
	ss.mu.Unlock()
	if t == nil || t.buf == nil || !right {
		return model.LiveSession{}, model.ErrNotFound
	}
	b := t.buf.buffer()
	if b == nil {
		return model.LiveSession{}, model.ErrNotFound
	}
	pos, err := t.seekTo(ctx, b, at)
	if err != nil {
		return model.LiveSession{}, err
	}
	ls := s.view(ss, t)
	ls.StartPosition = pos
	return ls, nil
}

// ownRecording returns the playback of the open session id when it plays a recording for the
// profile of session; nil else (the checks of a live session follow).
func (s *Sessions) ownRecording(session model.Session, id string) *recPlay {
	s.mu.Lock()
	ss := s.sessions[id]
	s.mu.Unlock()
	if ss == nil || ss.profileID != session.Profile.ID {
		return nil
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.ended {
		return nil
	}
	return ss.rec
}

// seekTo moves the start point of the tune to at in buffer b and returns its place in the next
// playlist.
func (t *tune) seekTo(ctx context.Context, b *timeshift.Buffer, at time.Time) (float64, error) {
	t.mu.Lock()
	out, transcoded := t.out, t.haveDec && t.dec.Target != nil
	t.mu.Unlock()
	if !transcoded {
		l := t.listing(out, time.Now(), false)
		if l.buffer {
			t.src.mu.Lock()
			t.src.startAt = at
			t.src.mu.Unlock()
		}
		return startOffset(l.segs, at), nil
	}
	segs := b.Segments()
	if len(segs) == 0 {
		return 0, model.ErrNotFound
	}
	i := 0
	for i+1 < len(segs) && !segs[i+1].At.After(at) {
		i++
	}
	seg := segs[i]
	if err := t.restartOutputAt(seg.Entry); err != nil {
		if errors.Is(err, timeshift.ErrGone) {
			return 0, model.ErrNotFound
		}
		return 0, err
	}
	t.src.mu.Lock()
	t.src.seekBehind = i < len(segs)-Window
	t.src.mu.Unlock()
	t.mu.Lock()
	o := t.out
	t.mu.Unlock()
	if o != nil {
		tm := time.NewTimer(restartWait)
		defer tm.Stop()
		select {
		case <-o.seg.First():
		case <-o.done:
		case <-tm.C:
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-t.ctx.Done():
			return 0, model.ErrLiveSessionGone
		}
	}
	pos := 0.0
	if d := at.Sub(seg.At); d > 0 && d < seg.Duration {
		pos = d.Seconds()
	}
	if o != nil {
		if first := o.seg.Segments(); len(first) > 0 {
			t.src.mu.Lock()
			t.src.seekOut, t.src.seekFirst, t.src.seekOff = o, first[0].Seq, pos
			t.src.mu.Unlock()
		}
	}
	return pos, nil
}
