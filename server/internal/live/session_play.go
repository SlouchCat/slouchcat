package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The play routes of a tune (08 4, streaming 3.7 and 4.4) and the watch time (03 DR-12, 04 10.3):
// the token is checked first, then the session in memory; a playlist request also checks right
// and sign-in, at most 30 s old. A segment answers only inside the window of the newest three
// segments, and a segment of the run-up only until one ring length plus 5 s after the tune (the
// rewind limit is the tune, E-28-35 (a)). Every delivered, distinct segment adds its duration to
// the watch time of the profile; segment requests keep no session alive.

// quarterMs is a quarter hour in milliseconds (live_watch_time.quarter).
const quarterMs = int64(15 * time.Minute / time.Millisecond)

// AuthorizePlay implements api.LiveService. Every failure is model.ErrNotFound.
func (s *Sessions) AuthorizePlay(ctx context.Context, liveSessionID string, tuneSeq int, token string, playlist bool) (model.LiveGrant, error) {
	now := s.now()
	if _, ok := checkToken(s.key, token, liveSessionID, tuneSeq, now, s.tm.lifetime); !ok {
		return model.LiveGrant{}, model.ErrNotFound
	}
	ss, t := s.current(liveSessionID, tuneSeq)
	if t == nil {
		return model.LiveGrant{}, model.ErrNotFound
	}
	if playlist {
		if err := s.recheck(ctx, ss); err != nil {
			return model.LiveGrant{}, model.ErrNotFound
		}
	}
	return model.LiveGrant{SessionID: ss.id, Tune: t.seq, ProfileID: ss.profileID}, nil
}

// current returns the open session id and its tune seq, nil when either is gone.
func (s *Sessions) current(id string, seq int) (*liveSession, *tune) {
	s.mu.Lock()
	ss := s.sessions[id]
	s.mu.Unlock()
	if ss == nil {
		return nil, nil
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.ended || ss.cur == nil || ss.cur.seq != seq {
		return nil, nil
	}
	return ss, ss.cur
}

// recheck checks right and sign-in of the session when the last check is older than 30 s
// (04 10.3, 08 4.2); a failure ends the session (revoked or logout) and is returned. A database
// error keeps the session and is only logged.
func (s *Sessions) recheck(ctx context.Context, ss *liveSession) error {
	now := s.now()
	ss.mu.Lock()
	due := now.Sub(ss.checked) >= s.tm.recheck
	if due {
		ss.checked = now
	}
	ss.mu.Unlock()
	if !due || s.read == nil {
		return nil
	}
	by := ""
	row, err := s.read.CheckLiveLogin(ctx, liveq.CheckLiveLoginParams{Now: now.UnixMilli(), ProfileID: ss.profileID, SessionID: ss.loginID})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		by = endedByLogout
	case err != nil:
		s.log.WarnContext(ctx, "check the sign-in of a live session", "session", ss.id, "err", err)
		return nil
	case row.Valid == 0:
		by = endedByLogout
	case !model.LiveRightsOf(row.AccountTv == 1, row.ProfileTv == 1).TV, s.rights != nil && s.rights.Blocked(ss.accountID, ss.profileID):
		by = endedByRevoked
	}
	if by == "" {
		return nil
	}
	s.finish(ss, by, EndOther)
	return model.ErrLiveSessionGone
}

// Master implements api.LiveService: one variant with the codecs, size and frame rate of the
// output (streaming 4.4), pointing at the media playlist with the same token.
func (s *Sessions) Master(_ context.Context, g model.LiveGrant) ([]byte, error) {
	_, t := s.current(g.SessionID, g.Tune)
	if t == nil {
		return nil, model.ErrNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	v := spool.Variant{URI: "media.m3u8?lt=" + url.QueryEscape(t.token), Bandwidth: hub.DefaultBitrate}
	if t.haveDec {
		p, d := t.params, t.dec
		audio := ""
		if d.Audio >= 0 && d.Audio < len(p.Audio) {
			audio = p.Audio[d.Audio].Codec
		}
		v.Width, v.Height, v.Bandwidth = p.Video.Width, p.Video.Height, p.Bitrate
		video := p.Video.Codec
		if tg := d.Target; tg != nil {
			if !tg.VideoCopy {
				video, v.Width, v.Height, v.Bandwidth = "h264", tg.Width, tg.Height, int64(tg.VideoBitrate)
			}
			if !tg.AudioCopy && tg.AudioPID != 0 {
				audio = "aac"
				v.Bandwidth += int64(transcode.EncodeAudioBitrate("", max(tg.AudioChannels, 2)))
			}
		}
		if p.VideoPID == 0 {
			video = ""
		}
		v.Codecs = spool.Codecs(video, audio)
		if p.Video.FrameRateDen > 0 {
			v.FrameRate = float64(p.Video.FrameRateNum) / float64(p.Video.FrameRateDen)
		}
	}
	return spool.Master(v), nil
}

// Media implements api.LiveService: the newest three segments of the output (T-10); an empty
// list while the tune starts.
func (s *Sessions) Media(_ context.Context, g model.LiveGrant) ([]byte, error) {
	_, t := s.current(g.SessionID, g.Tune)
	if t == nil {
		return nil, model.ErrNotFound
	}
	wall := time.Now() // the arrival times of the hub are wall clock
	t.mu.Lock()
	out, token := t.out, t.token
	t.mu.Unlock()
	uri := func(seg spool.Segment) string {
		return "seg/" + strconv.Itoa(seg.Gen) + "/" + strconv.FormatInt(seg.Seq, 10) + "?lt=" + url.QueryEscape(token)
	}
	if out == nil {
		return spool.Media(spool.MediaList{Target: spool.MinTarget, Start: -1, URI: uri}), nil
	}
	segs := spool.Window(out.seg.Segments(), Window, func(seg spool.Segment) bool { return t.inWindow(seg, wall) })
	next, _, dsn := out.seg.Next()
	return spool.Media(spool.MediaList{Segments: segs, NextSeq: next, DiscSeq: dsn, Target: out.seg.Target(), Start: 0, URI: uri}), nil
}

// inWindow reports whether a segment of the run-up (begun before the tune) may still be served:
// at most one ring length plus RewindSlack after the tune (streaming 3.7).
func (t *tune) inWindow(seg spool.Segment, now time.Time) bool {
	if !seg.At.Before(t.at) {
		return true
	}
	return now.Sub(t.at) <= t.hold.Hub().Stats().Length+RewindSlack
}

// Segment implements api.LiveService: segment n of generation gen, at most two requests of a
// session at once; the channel closes when the session ends.
func (s *Sessions) Segment(ctx context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error) {
	ss, t := s.current(g.SessionID, g.Tune)
	if t == nil {
		return nil, nil, model.ErrNotFound
	}
	select {
	case ss.segSlots <- struct{}{}:
		defer func() { <-ss.segSlots }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-ss.done:
		return nil, nil, model.ErrNotFound
	}
	now := s.now()
	t.mu.Lock()
	out := t.out
	t.mu.Unlock()
	if out == nil {
		return nil, nil, model.ErrNotFound
	}
	seg, ok := out.seg.Lookup(gen, n)
	if !ok || !t.inWindow(seg, time.Now()) {
		return nil, nil, model.ErrNotFound
	}
	win := spool.Window(out.seg.Segments(), Window, nil)
	if len(win) == 0 || seg.Seq < win[0].Seq {
		return nil, nil, model.ErrNotFound // older than the window: 404 for good (T-10)
	}
	if s.overLimit(ctx, ss) {
		return nil, nil, model.ErrNotFound
	}
	data, err := out.seg.Read(seg, out.drop)
	if err != nil {
		return nil, nil, model.ErrNotFound
	}
	ss.mu.Lock()
	ss.lastSegment = now
	ss.mu.Unlock()
	s.delivered(ss, t, seg, now)
	return data, ss.done, nil
}

// delivered counts a delivered segment once into the watch time of the profile (AK-L-344), and
// with the first one of a tune writes the tune row and «Zuletzt gesehen».
func (s *Sessions) delivered(ss *liveSession, t *tune, seg spool.Segment, now time.Time) {
	k := segKey{gen: seg.Gen, seq: seg.Seq}
	t.mu.Lock()
	if _, ok := t.delivered[k]; ok {
		t.mu.Unlock()
		return
	}
	t.delivered[k] = struct{}{}
	for old := range t.delivered {
		if old.seq < seg.Seq-4*Window {
			delete(t.delivered, old)
		}
	}
	first := !t.shown
	t.shown = true
	t.mu.Unlock()
	quarter := now.UnixMilli() / quarterMs
	s.wmu.Lock()
	m := s.pending[ss.profileID]
	if m == nil {
		m = map[int64]int64{}
		s.pending[ss.profileID] = m
	}
	m[quarter] += seg.Duration.Milliseconds()
	s.wmu.Unlock()
	if !first {
		return
	}
	go func() {
		ctx := context.Background()
		if s.write != nil {
			if err := s.write.InsertLiveSessionTune(ctx, liveq.InsertLiveSessionTuneParams{SessionID: ss.id, Seq: int64(t.seq),
				ChannelID: t.channel.ID, Now: now.UnixMilli()}); err != nil {
				s.log.Warn("insert live session tune", "session", ss.id, "err", err)
			}
		}
		if err := s.channels.MarkWatched(ctx, ss.profileID, t.channel.ID); err != nil && !errors.Is(err, model.ErrNotFound) {
			s.log.Warn("mark live channel watched", "session", ss.id, "err", err)
		}
	}()
}

// overLimit checks the daily watch limit of the profile before a segment: at the limit every live
// session of the profile ends with the existing notice (watch_limit), the segment is not served.
func (s *Sessions) overLimit(ctx context.Context, ss *liveSession) bool {
	if s.playback == nil || ss.login.Profile.Effective.WatchLimitMinutes <= 0 {
		return false
	}
	wt, err := s.playback.WatchTime(ctx, ss.login.Profile, s.now())
	if err != nil || wt == nil || wt.RemainingMinutes > 0 {
		return false
	}
	go func() { _ = s.EndProfile(context.WithoutCancel(ctx), ss.profileID, model.StoppedByLimit) }()
	return true
}

// flush writes the watch time of a profile (0: of every profile) that is still in memory. A value
// stays in pending until it is written, so the daily limit never counts too little while the
// write runs (for that moment it may count it twice, the safe side of a limit).
func (s *Sessions) flush(ctx context.Context, profileID int64) {
	s.fmu.Lock()
	defer s.fmu.Unlock()
	s.wmu.Lock()
	take := map[int64]map[int64]int64{}
	for p, m := range s.pending {
		if profileID == 0 || p == profileID {
			take[p] = maps.Clone(m)
		}
	}
	s.wmu.Unlock()
	if s.write == nil {
		return
	}
	for p, m := range take {
		for q, ms := range m {
			if err := s.write.AddLiveWatchTime(ctx, liveq.AddLiveWatchTimeParams{ProfileID: p, Quarter: q, PlayedMs: ms}); err != nil {
				s.log.Warn("add live watch time", "profile_id", p, "err", err)
				continue // it stays for the next flush
			}
			s.wmu.Lock()
			if left := s.pending[p][q] - ms; left > 0 {
				s.pending[p][q] = left
			} else {
				delete(s.pending[p], q)
				if len(s.pending[p]) == 0 {
					delete(s.pending, p)
				}
			}
			s.wmu.Unlock()
		}
	}
}

// pendingIn sums the watch time of a profile still in memory in the quarter hours of [from, to).
func (s *Sessions) pendingIn(profileID int64, from, to time.Time) map[int64]int64 {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	out := map[int64]int64{}
	for q, ms := range s.pending[profileID] {
		if q*quarterMs >= from.UnixMilli() && q*quarterMs < to.UnixMilli() {
			out[q] += ms
		}
	}
	return out
}

// PlayedMs implements playback.LiveTV: the watch time of live TV of a profile in [from, to),
// the written and the one still in memory.
func (s *Sessions) PlayedMs(ctx context.Context, profileID int64, from, to time.Time) (int64, error) {
	var ms int64
	if s.read != nil {
		v, err := s.read.SumLiveWatchMs(ctx, liveq.SumLiveWatchMsParams{ProfileID: profileID, FromMs: quarterStart(from), ToMs: to.UnixMilli()})
		if err != nil {
			return 0, fmt.Errorf("sum live watch time: %w", err)
		}
		ms = v
	}
	for _, v := range s.pendingIn(profileID, time.UnixMilli(quarterStart(from)), to) {
		ms += v
	}
	return ms, nil
}

// quarterStart is the start of the quarter hour of t: a day starts on a quarter hour, so the
// quarter of its first instant counts to it.
func quarterStart(t time.Time) int64 { return t.UnixMilli() / quarterMs * quarterMs }

// PlayedByQuarter implements playback.LiveTV: the watch time per quarter hour in [from, to).
func (s *Sessions) PlayedByQuarter(ctx context.Context, profileID int64, from, to time.Time) (map[int64]int64, error) {
	out := s.pendingIn(profileID, from, to)
	if s.read == nil {
		return out, nil
	}
	rows, err := s.read.LiveWatchByQuarter(ctx, liveq.LiveWatchByQuarterParams{ProfileID: profileID, FromMs: from.UnixMilli(), ToMs: to.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("live watch time by quarter: %w", err)
	}
	for _, r := range rows {
		out[r.Quarter] += r.PlayedMs
	}
	return out, nil
}

// WatchByProfile implements admin.LiveWatch (the statistics, without a channel).
func (s *Sessions) WatchByProfile(ctx context.Context, fromMs, toMs int64) ([]model.StatProfile, error) {
	s.flush(ctx, 0)
	if s.read == nil {
		return nil, nil
	}
	rows, err := s.read.StatsLiveWatchByProfile(ctx, liveq.StatsLiveWatchByProfileParams{FromMs: fromMs, ToMs: toMs})
	if err != nil {
		return nil, fmt.Errorf("stats live watch time: %w", err)
	}
	out := make([]model.StatProfile, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.StatProfile{ProfileID: r.ProfileID, ProfileName: r.ProfileName, AccountEmail: r.AccountEmail,
			WatchedMs: r.WatchedMs, Plays: int(r.Plays)})
	}
	return out, nil
}

// WatchByQuarter implements admin.LiveWatch.
func (s *Sessions) WatchByQuarter(ctx context.Context, fromMs, toMs int64) (map[int64]int64, error) {
	s.flush(ctx, 0)
	out := map[int64]int64{}
	if s.read == nil {
		return out, nil
	}
	rows, err := s.read.StatsLiveWatchByQuarter(ctx, liveq.StatsLiveWatchByQuarterParams{FromMs: fromMs, ToMs: toMs})
	if err != nil {
		return nil, fmt.Errorf("stats live watch grid: %w", err)
	}
	for _, r := range rows {
		out[r.Quarter] += r.WatchedMs
	}
	return out, nil
}
