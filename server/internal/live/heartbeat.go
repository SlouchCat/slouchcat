package live

import (
	"context"
	"errors"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// The heartbeat and the ends of a session over time (architecture T-21, T-23, 8.5, 10.3 and
// 14.4; 08 3.4): only the heartbeat, every 10 s, keeps a session alive; it reports «playing» or
// «paused» and the position, which decide nothing but the pause of a session without session
// buffer. The sweep ends a session 60 s without heartbeat, 60 s after a reported pause in which it
// fetched no segment (there is nothing to buffer; not for a recording, which is its own buffer, stage
// 5 Z-10), 15 minutes without a segment request, and when
// the token of its tune ran out (12 hours, not renewed for a channel that is no longer visible,
// T-29).

// Notices of a heartbeat (LiveHeartbeat.notices).
const (
	noticeTooSlow = "transcode_too_slow"
	noticeRetryIn = "retry_in"
	// noticeAudioOmitted: the channel plays without its sound, which needs a transcode the server
	// cannot run without containment (LiveDecision.audioOmitted).
	noticeAudioOmitted = "audio_needs_transcode"
)

// Heartbeat implements api.LiveService.
func (s *Sessions) Heartbeat(ctx context.Context, session model.Session, liveSessionID string, hb model.LiveHeartbeatRequest) (model.LiveHeartbeat, error) {
	ss, err := s.own(ctx, session, liveSessionID)
	if err != nil {
		return model.LiveHeartbeat{}, s.heartbeatErr(ctx, session, err)
	}
	if err := s.rights.Check(session); err != nil {
		// The right went away while the session ran: it ends, the client hears 410 (08 3.4).
		s.finish(ss, endedByRevoked, EndOther)
		return model.LiveHeartbeat{}, model.ErrLiveSessionGone
	}
	if !ss.beatLimit.Allow() {
		return model.LiveHeartbeat{}, tooFast()
	}
	now := s.now()
	ss.mu.Lock()
	ss.heartbeat = now
	switch {
	case hb.Playing:
		ss.playing, ss.pausedSince = true, time.Time{}
	case ss.playing || ss.pausedSince.IsZero():
		ss.playing, ss.pausedSince = false, now
	}
	if !hb.PositionDateTime.IsZero() {
		ss.position = hb.PositionDateTime
	}
	t, rp := ss.cur, ss.rec
	ss.mu.Unlock()
	if t != nil && t.buf != nil && !session.LiveRights().Timeshift {
		// Only «Timeshift» went: the buffer goes, the playback stays (a heartbeat is at most 10 s
		// away, the hook of auth comes first).
		s.dropTimeshift(func(o *liveSession) bool { return o == ss })
	}
	if err := s.recheck(ctx, ss); err != nil {
		return model.LiveHeartbeat{}, err
	}
	if rp != nil && !rp.checkAccess(ctx, session, now) {
		// The recording is gone or no longer the profile's to play (11 6.2: the heartbeat checks the
		// access rule too, a VOD list is loaded once).
		s.finish(ss, endedByRevoked, EndOther)
		return model.LiveHeartbeat{}, model.ErrLiveSessionGone
	}
	if ended, by := ss.endState(); ended {
		return model.LiveHeartbeat{}, goneErr(by)
	}
	if hb.ZapUIOpen {
		// The channel list or the zap overlay is open: the preloading starts again (05 6).
		if zp, ok := s.streams.(zapper); ok {
			zp.zapUIOpen(ss.id)
		}
	}
	out := model.LiveHeartbeat{State: stateStarting, ExpiresInSeconds: int(HeartbeatTimeout / time.Second)}
	if rp != nil {
		rp.beat(ctx, hb, now, &out)
	}
	if t != nil {
		st := t.status()
		out.State, out.StartingReason, out.StartError, out.Tune = st.state, st.reason, st.startErr, t.seq
		var bufEdge time.Time
		if t.buf != nil {
			// The rewind limit while a buffer runs, the notices of the buffer (shortened, ended),
			// and paused or shifted beside live (10 13).
			ws, notices := t.buf.beat()
			out.WindowStart, out.Notices = ws, append(out.Notices, notices...)
			if b := t.buf.buffer(); b != nil {
				if segs := b.Segments(); len(segs) > 0 {
					bufEdge = segs[len(segs)-1].End()
				}
				if st.state == stateLive {
					if shifted := t.timeshiftState(now, hb.Playing); shifted != "" {
						out.State = shifted
					}
				}
			}
			if hb.Playing {
				t.unpark() // a transcode parked in the pause runs again
			} else {
				t.pauseOnBuffer() // a transcode from the ring keeps the place of the pause
			}
		}
		t.mu.Lock()
		if o := t.out; o != nil {
			if segs := o.seg.Segments(); len(segs) > 0 && bufEdge.IsZero() {
				last := segs[len(segs)-1]
				out.LiveEdge = last.At.Add(last.Duration)
			}
			// The feeder of ffmpeg was overtaken since the last heartbeat: the transcode does not
			// keep up with the source (14 LS-07 «Umwandlung zu langsam»).
			if o.in != nil {
				if g := o.in.Gaps(); g > t.beatGaps {
					t.beatGaps = g
					out.Notices = append(out.Notices, noticeTooSlow)
				}
			}
		}
		if t.haveDec && t.dec.AudioOmitted != "" {
			out.Notices = append(out.Notices, noticeAudioOmitted) // «Ton dieses Senders braucht Umwandlung»
		}
		renew := now.Sub(t.issued) >= s.tm.renewAfter
		t.mu.Unlock()
		if !bufEdge.IsZero() {
			out.LiveEdge = bufEdge // the newest complete segment of the buffer
		}
		// The stream of the tune runs on a fallback source (LS-07 «Ersatzquelle»); the client
		// shows its toast once per session and the sign in the info while the notice lasts.
		if t.hold.OnFallback() {
			out.Notices = append(out.Notices, NoticeSourceSwitched)
		}
		if st.state == stateReconnecting {
			// «Nächster Versuch in 20 s» (08 3.4): the wait of the stream's ladder.
			if hs := t.hold.Status(); hs.RetryIn > 0 {
				out.RetryInSeconds = int((hs.RetryIn + time.Second - 1) / time.Second)
				out.Notices = append(out.Notices, noticeRetryIn)
			}
		}
		if renew && st.state != stateFailed {
			s.renew(ctx, session, ss, t, now, &out)
		}
	}
	if s.playback != nil && session.Profile.Effective.WatchLimitMinutes > 0 {
		if wt, err := s.playback.WatchTime(ctx, session.Profile, now); err == nil && wt != nil {
			if wt.RemainingMinutes == 0 {
				s.endWhere(func(o *liveSession) bool { return o.profileID == ss.profileID }, endedByWatchLimit, EndOther)
				return model.LiveHeartbeat{}, &model.WatchLimitError{LimitMinutes: wt.LimitMinutes, UsedMinutes: wt.UsedMinutes}
			}
			rem := wt.RemainingMinutes
			out.RemainingWatchMinutes = &rem
		}
	}
	return out, nil
}

// heartbeatErr is the answer of a heartbeat for a session that is not open: 404 for an unknown or
// foreign one (without the right too), else 410 or the daily limit.
func (s *Sessions) heartbeatErr(_ context.Context, session model.Session, err error) error {
	if errors.Is(err, model.ErrNotFound) || s.rights.Check(session) != nil {
		return model.ErrNotFound
	}
	return err
}

// renew hands out a new token for the tune once it is 11 hours old, only while the channel is
// still visible to the profile (T-29); otherwise the tune ends when its token runs out.
func (s *Sessions) renew(ctx context.Context, session model.Session, ss *liveSession, t *tune, now time.Time, out *model.LiveHeartbeat) {
	if _, err := s.channels.Channel(ctx, session, t.channel.ID); err != nil {
		return
	}
	tok, ok := signToken(s.key, ss.id, t.seq, now)
	if !ok {
		return
	}
	t.mu.Lock()
	t.token, t.issued = tok, time.Unix(now.Unix(), 0)
	t.mu.Unlock()
	out.Token = tok
}

// Run does the background work of the sessions until ctx ends: at the start every open row of
// the last process ends (restart); then the sweep every second, the watch time every 10 s, the
// orphaned ffmpeg once a minute and the rows older than 14 days once an hour. When ctx ends every
// session ends (shutdown).
func (s *Sessions) Run(ctx context.Context) error {
	if s.write != nil {
		now := s.now().UnixMilli()
		if _, err := s.write.EndOpenLiveSessions(ctx, now); err != nil {
			s.log.WarnContext(ctx, "end open live sessions", "err", err)
		}
		if err := s.write.EndOpenLiveSessionTunes(ctx, now); err != nil {
			s.log.WarnContext(ctx, "end open live session tunes", "err", err)
		}
	}
	tick := time.NewTicker(s.tm.sweep)
	defer tick.Stop()
	var flushed, reconciled, pruned time.Time
	for {
		select {
		case <-ctx.Done():
			s.Shutdown()
			s.flush(context.WithoutCancel(ctx), 0)
			return nil
		case <-tick.C:
		}
		now := s.now()
		s.sweep(ctx, now)
		if now.Sub(flushed) >= s.tm.flush {
			flushed = now
			s.flush(ctx, 0)
		}
		if s.tc != nil && now.Sub(reconciled) >= s.tm.reconcile {
			reconciled = now
			s.tc.Reconcile(s.Alive)
		}
		if s.write != nil && now.Sub(pruned) >= time.Hour {
			pruned = now
			if _, err := s.write.PruneLiveSessions(ctx, now.Add(-sessionRetention).UnixMilli()); err != nil {
				s.log.WarnContext(ctx, "prune live sessions", "err", err)
			}
		}
	}
}

// sweep ends what the timeouts end and touches the rows of the running sessions.
func (s *Sessions) sweep(ctx context.Context, now time.Time) {
	type end struct {
		ss   *liveSession
		by   string
		kind End
	}
	var ends []end
	var touch []string
	s.mu.Lock()
	for id, g := range s.gone {
		if now.Sub(g.at) > endedKeep {
			delete(s.gone, id)
		}
	}
	list := make([]*liveSession, 0, len(s.sessions))
	for _, ss := range s.sessions {
		list = append(list, ss)
	}
	s.mu.Unlock()
	// With a session buffer a session that fetches nothing ends after the longest time shift plus
	// 15 minutes (04 10.3, RT-11), and a reported pause does not end it; its transcode ends after
	// the pause period without a segment request, the reservation stays (10 6).
	var shift time.Duration
	type parking struct {
		t    *tune
		last time.Time
	}
	var park []parking
	for _, ss := range list {
		ss.mu.Lock()
		buffered := ss.cur != nil && ss.cur.buf != nil && ss.cur.buf.buffer() != nil
		idle := now.Sub(ss.lastSegment)
		if buffered && idle > s.tm.pause {
			park = append(park, parking{t: ss.cur, last: ss.lastSegment})
		}
		ss.mu.Unlock()
		if buffered && idle > s.tm.idle && shift == 0 {
			shift = s.maxShift()
		}
	}
	for _, p := range park {
		p.t.park(now, p.last, s.tm.pause)
	}
	for _, ss := range list {
		ss.mu.Lock()
		buffered := ss.cur != nil && ss.cur.buf != nil && ss.cur.buf.buffer() != nil
		rp := ss.rec
		idle := s.tm.idle
		if buffered {
			idle += shift
		}
		by, kind := "", EndByViewer // the viewer left: the stream stays in grace
		switch {
		case ss.ended:
			by = ss.endedBy // detached, its end is under way
		case now.Sub(ss.heartbeat) > s.tm.heartbeat:
			by = endedByExpired
		case !buffered && ss.recording == "" && !ss.playing && !ss.pausedSince.IsZero() && now.Sub(latest(ss.pausedSince, ss.lastSegment)) > s.tm.pause:
			// A reported pause without session buffer: nothing to buffer, the session ends after
			// 60 s; a client that fetches segments while it reports a pause is watching
			// (AK-L-344), its watch time counts and its session stays.
			by = endedByPaused
		case now.Sub(ss.lastSegment) > idle:
			by = endedByIdle
		case ss.cur != nil && ss.cur.expired(now, s.tm.lifetime):
			by, kind = endedByExpired, EndOther
		}
		ss.mu.Unlock()
		if by == "" && rp != nil && rp.expired(now, s.tm.lifetime) {
			by, kind = endedByExpired, EndOther
		}
		ss.mu.Lock()
		if by == "" && now.Sub(ss.touched) >= s.tm.touch {
			ss.touched = now
			touch = append(touch, ss.id)
		}
		ss.mu.Unlock()
		if by != "" {
			ends = append(ends, end{ss: ss, by: by, kind: kind})
		}
	}
	for _, e := range ends {
		s.finish(e.ss, e.by, e.kind)
	}
	if s.write == nil {
		return
	}
	for _, id := range touch {
		if err := s.write.TouchLiveSession(ctx, liveq.TouchLiveSessionParams{Now: now.UnixMilli(), ID: id}); err != nil {
			s.log.WarnContext(ctx, "touch live session", "session", id, "err", err)
		}
	}
}

// expired reports whether the newest token of the tune ran out.
func (t *tune) expired(now time.Time, lifetime time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !now.Before(t.issued.Add(lifetime))
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
