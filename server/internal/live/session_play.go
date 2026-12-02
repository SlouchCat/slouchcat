package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/live/spool"
	"github.com/slouchcat/slouchcat/server/internal/live/timeshift"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The play routes of a tune (08 4, streaming 3.7 and 4.4) and the watch time (03 DR-12, 04 10.3):
// the token is checked first, then the session in memory; a playlist request also checks right
// and sign-in, at most 30 s old. Without a session buffer a segment answers only inside the window
// of the newest three segments, and a segment of the run-up only until one ring length plus 5 s
// after the tune (the rewind limit is the tune, E-28-35 (a)). Every delivered, distinct segment
// adds its duration to the watch time of the profile; segment requests keep no session alive.
//
// With a session buffer (stage 4, 10 11, 05 4.4) the direct path lists the segments of the buffer
// from the rewind limit to the live edge, byte ranges of its pieces with PAT and PMT before them
// (piece 0 only until the first segment of piece 1 is complete, 10 4), with delta updates and the
// start point in EXT-X-START. A transcode lists what it produced, as without a buffer; a jump
// back is seekLiveSession (session_seek.go). The media sequence of a tune never falls: when the list
// changes its source (the ring while a buffer opens, the buffer, the ring again after the buffer
// ended, a new buffer after the location recovered) the next source goes on after the last listed
// number with a discontinuity, and lists nothing that starts before the end of what was listed
// (bufferSource). Every segment outside the window of its own tune is the same 404.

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
		return s.authorizeRecording(ctx, liveSessionID, tuneSeq, token, playlist)
	}
	if playlist {
		if err := s.recheck(ctx, ss); err != nil {
			return model.LiveGrant{}, model.ErrNotFound
		}
	}
	return model.LiveGrant{SessionID: ss.id, Tune: t.seq, ProfileID: ss.profileID}, nil
}

// authorizeRecording authorises the play routes of a session that plays a recording: the token of
// its playback, and for a playlist the recheck of right and sign-in. Every failure is 404.
func (s *Sessions) authorizeRecording(ctx context.Context, id string, seq int, token string, playlist bool) (model.LiveGrant, error) {
	ss, rp := s.currentRec(id, seq)
	if rp == nil {
		return model.LiveGrant{}, model.ErrNotFound
	}
	if playlist {
		if err := s.recheck(ctx, ss); err != nil {
			return model.LiveGrant{}, model.ErrNotFound
		}
	}
	return model.LiveGrant{SessionID: ss.id, Tune: seq, ProfileID: ss.profileID}, nil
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
// (04 10.3, 08 4.2); a failure ends the session (revoked or logout) and is returned. When only
// «Timeshift» went (a change without the hook of auth, 12 9.2) the buffer goes and the session
// plays on from the ring. A database error keeps the session and is only logged.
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
		if !model.LiveTimeshiftOf(true, true, row.AccountTimeshift == 1, row.ProfileTimeshift == 1) {
			s.dropTimeshift(func(o *liveSession) bool { return o == ss && o.tsRight })
		}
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
		if _, rp := s.currentRec(g.SessionID, g.Tune); rp != nil {
			return rp.master(), nil
		}
		return nil, model.ErrNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return spool.Master(variantOf(t.params, t.dec, t.haveDec, "media.m3u8?lt="+url.QueryEscape(t.token))), nil
}

// variantOf is the one variant of a master playlist: the codecs, size and frame rate of the output
// of decision d over the parameters p (with have false only the address and a default bandwidth).
func variantOf(p ChannelParams, d Decision, have bool, uri string) spool.Variant {
	v := spool.Variant{URI: uri, Bandwidth: hub.DefaultBitrate}
	if !have {
		return v
	}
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
	return v
}

// Media implements api.LiveService: the newest three segments of the output that its hub still
// holds (T-10, output.held), with a session buffer on the direct path its window (bufferSource);
// an empty list while the tune starts.
func (s *Sessions) Media(ctx context.Context, g model.LiveGrant) ([]byte, error) {
	_, t := s.current(g.SessionID, g.Tune)
	if t == nil {
		if _, rp := s.currentRec(g.SessionID, g.Tune); rp != nil {
			return rp.media(ctx, g.Skip)
		}
		return nil, model.ErrNotFound
	}
	wall := time.Now() // the arrival times of the hub are wall clock
	t.mu.Lock()
	out, token := t.out, t.token
	t.mu.Unlock()
	if t.buf != nil {
		return t.listing(out, wall, true).media(token, g.Skip), nil
	}
	uri := func(seg spool.Segment) string {
		return "seg/" + strconv.Itoa(seg.Gen) + "/" + strconv.FormatInt(seg.Seq, 10) + "?lt=" + url.QueryEscape(token)
	}
	if out == nil {
		return spool.Media(spool.MediaList{Target: spool.MinTarget, Start: -1, URI: uri}), nil
	}
	held := out.held()
	segs := spool.Window(out.seg.Segments(), Window, func(seg spool.Segment) bool { return t.inWindow(seg, wall) && held(seg) })
	next, _, dsn := out.seg.Next()
	return spool.Media(spool.MediaList{Segments: segs, NextSeq: next, DiscSeq: dsn, Target: out.seg.Target(), Start: 0, URI: uri}), nil
}

// held returns whether the hub of the output holds a segment with a margin: the stream time of
// hub.HeldMargin (half a target duration) before its start must still be in the ring, so a player
// that fetches the list gets the segment before the ring drops it (review M-2). A ring of at most
// 30 s holds only one or two complete segments over 10 s; the list names none the ring has dropped
// or is about to drop. The newest complete segment stays listed while hub.NewestHeld holds (up to
// 12 s), the limit of the direct path without containment in Decide (seventh addendum to question
// 37, point 9). Without a measured bitrate the margin is the start alone.
func (o *output) held() func(spool.Segment) bool {
	h := o.seg.Hub()
	margin := int64(float64(h.Stats().Bitrate) / 8 * hub.HeldMargin(time.Duration(o.seg.Target())*time.Second).Seconds())
	margin -= margin % mpegts.PacketSize
	var probe [mpegts.PacketSize]byte
	return func(seg spool.Segment) bool {
		_, err := h.ReadAt(max(seg.Start-margin, 0), probe[:])
		return err == nil
	}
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
// session at once; the channel closes when the session ends. A generation from bufferGenBase on
// addresses a segment of the session buffer.
func (s *Sessions) Segment(ctx context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error) {
	ss, t := s.current(g.SessionID, g.Tune)
	if t == nil {
		return s.recordingSegment(ctx, g, gen, n)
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
	if gen >= bufferGenBase {
		return s.bufferSegment(ctx, ss, t, gen, n, now)
	}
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
	s.delivered(ss, t, seg, now, 0)
	return data, ss.done, nil
}

// recordingSegment serves a segment of a session that plays a recording (at most two requests of
// a session at once, the daily watch limit first).
func (s *Sessions) recordingSegment(ctx context.Context, g model.LiveGrant, gen int, n int64) ([]byte, <-chan struct{}, error) {
	ss, rp := s.currentRec(g.SessionID, g.Tune)
	if rp == nil {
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
	if s.overLimit(ctx, ss) {
		return nil, nil, model.ErrNotFound
	}
	data, err := rp.segment(ctx, gen, n, s.now())
	if err != nil {
		return nil, nil, err
	}
	return data, ss.done, nil
}

// bufferSegment serves segment n of the session buffer of generation gen: only of the buffer the
// playlist lists now, only inside its window. A location that does not answer is no 404 (the
// segment is still in the window, 10 10.3): the error goes on, the client tries again.
func (s *Sessions) bufferSegment(ctx context.Context, ss *liveSession, t *tune, gen int, n int64, now time.Time) ([]byte, <-chan struct{}, error) {
	b, from, ok := t.src.buffer(gen)
	if !ok {
		return nil, nil, model.ErrNotFound
	}
	seg, ok := b.Lookup(n)
	if !ok || (!from.IsZero() && !seg.At.After(from)) {
		return nil, nil, model.ErrNotFound
	}
	if s.overLimit(ctx, ss) {
		return nil, nil, model.ErrNotFound
	}
	data, err := b.Read(seg)
	switch {
	case errors.Is(err, timeshift.ErrNotResponding):
		return nil, nil, fmt.Errorf("read a segment of the session buffer: %w: %w", model.ErrLiveStorageUnavailable, err)
	case err != nil:
		return nil, nil, model.ErrNotFound
	}
	ss.mu.Lock()
	ss.lastSegment = now
	ss.mu.Unlock()
	floor := n
	if segs := b.Segments(); len(segs) > 0 {
		floor = segs[0].Seq
	}
	t.src.fetched(b, seg)
	s.delivered(ss, t, spool.Segment{Seq: n, Gen: gen, Duration: seg.Duration}, now, floor)
	return data, ss.done, nil
}

// delivered counts a delivered segment once into the watch time of the profile (AK-L-344), and
// with the first one of a tune writes the tune row and «Zuletzt gesehen». A segment of a session
// buffer counts once while it is in the window (floor: its first number), also when the viewer
// fetches it again after a jump back.
func (s *Sessions) delivered(ss *liveSession, t *tune, seg spool.Segment, now time.Time, floor int64) {
	k := segKey{gen: seg.Gen, seq: seg.Seq}
	t.mu.Lock()
	if _, ok := t.delivered[k]; ok {
		t.mu.Unlock()
		return
	}
	t.delivered[k] = struct{}{}
	for old := range t.delivered {
		switch {
		case old.gen >= bufferGenBase && seg.Gen >= bufferGenBase:
			if old.gen != seg.Gen || old.seq < floor {
				delete(t.delivered, old)
			}
		case old.gen < bufferGenBase && seg.Gen < bufferGenBase:
			if old.seq < seg.Seq-4*Window {
				delete(t.delivered, old)
			}
		}
	}
	first := !t.shown
	t.shown = true
	t.mu.Unlock()
	s.addWatch(ss.profileID, now, seg.Duration)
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

// addWatch adds the duration of a delivered segment to the watch time of the profile in memory.
func (s *Sessions) addWatch(profileID int64, now time.Time, d time.Duration) {
	quarter := now.UnixMilli() / quarterMs
	s.wmu.Lock()
	defer s.wmu.Unlock()
	m := s.pending[profileID]
	if m == nil {
		m = map[int64]int64{}
		s.pending[profileID] = m
	}
	m[quarter] += d.Milliseconds()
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

// bufferGenBase is the first generation of the segment addresses of a session buffer: the k-th
// buffer of a tune has bufferGenBase+k (seg/{gen}/{n}, n its number in the buffer). The output
// generations of a tune count from 0 and never get near it (at most two restarts in 10 seconds).
const bufferGenBase = 1 << 30

// skipUntil is the least CAN-SKIP-UNTIL of the list of a session buffer: at least six target
// durations (RFC 8216bis 4.4.3.8), like the radio's 36 seconds.
const skipUntil = 36 * time.Second

// bufferSource numbers the playlist of a tune with a session buffer over its sources (10 11; the
// expectation of the clients: the media sequence only rises, a change of the source is a
// discontinuity). An epoch lists one source: the output (the ring on the direct path, or the
// transcode) or one buffer. A new epoch goes on after the last listed number and discontinuity and
// lists only segments that start after the newest listed one (the sources cut at the keyframes of
// the same ring, so a segment of the new source that begins there is the one that follows), so a
// player gets no part twice.
// It also keeps what the viewer fetched for the state shifted and the start point.
type bufferSource struct {
	mu sync.Mutex
	// The epoch: buf is the listed buffer (k its number in the tune), nil the output. from hides the
	// segments that start at or before it. A new output epoch waits (pending) for its first segment after
	// from before it fixes its offsets: list number = number in the source + seqOff, the
	// discontinuity sequence likewise with discOff.
	buf     *timeshift.Buffer
	k       int
	from    time.Time
	pending bool
	seqOff  int64
	discOff int64
	// What the player was given last: the number, discontinuity sequence and start of the newest
	// listed segment.
	listed   bool
	lastSeq  int64
	lastDisc int64
	lastAt   time.Time
	// The viewer: the number of the segment of buf it fetched last (-1 none), the start point of
	// the list (EXT-X-START: the last seek or fetched segment, zero = the start of the window), and
	// whether a transcode reads the buffer behind the live edge since a seek.
	fetchedSeq int64
	startAt    time.Time
	seekBehind bool
	// The output the list showed last and the output request (quality, tracks) when it first did:
	// a change of the request from a transcode to the direct path lists the whole window of the
	// buffer again (10 4: the rewind limit stays), a change of the path without one (a new section)
	// goes on after the last listed segment.
	lastOut *output
	outSig  string
	// The output a seek started with a transcode, the number of its first segment and the place of
	// the seek in it: EXT-X-START while that segment leads the list.
	seekOut   *output
	seekFirst int64
	seekOff   float64
}

// listing is one playlist of a tune with a session buffer, in list numbers.
type listing struct {
	segs   []spool.Segment
	off    int64 // list number less offset = the number in the address
	next   int64 // the header of an empty list
	disc   int64
	target int
	start  float64
	buffer bool
}

// media writes the playlist with the addresses of the token lt.
func (l listing) media(token string, skip bool) []byte {
	uri := func(seg spool.Segment) string {
		return "seg/" + strconv.Itoa(seg.Gen) + "/" + strconv.FormatInt(seg.Seq-l.off, 10) + "?lt=" + url.QueryEscape(token)
	}
	ml := spool.MediaList{Segments: l.segs, NextSeq: l.next, DiscSeq: l.disc, Target: l.target, Start: l.start, URI: uri}
	if l.buffer {
		ml.SkipUntil, ml.Skip = max(skipUntil, 6*time.Duration(max(l.target, spool.MinTarget))*time.Second), skip
	}
	if len(l.segs) == 0 {
		ml.Start = -1
	}
	return spool.Media(ml)
}

// listing returns the playlist of the tune: on the direct path from its running buffer once it has
// a segment after the last listed one, else from the output. record notes what was listed (the
// playlist request); a seek computes without it.
func (t *tune) listing(out *output, wall time.Time, record bool) listing {
	var b *timeshift.Buffer
	k := 0
	if out != nil && out.dec.Target == nil {
		b, k = t.buf.current()
	}
	sig := t.outputSig()
	src := &t.src
	src.mu.Lock()
	defer src.mu.Unlock()
	l, ok := listing{}, false
	if b != nil {
		l, ok = src.fromBuffer(b, k, sig)
	}
	if !ok {
		l = src.fromOutput(t, out, wall, sig)
	}
	if record && len(l.segs) > 0 {
		last := l.segs[len(l.segs)-1]
		src.listed, src.lastSeq, src.lastDisc, src.lastAt = true, last.Seq, last.DiscSeq, last.At
	}
	return l
}

// after returns the segments that start after from; all for a zero from.
func (src *bufferSource) after(segs []spool.Segment, from time.Time) []spool.Segment {
	i := 0
	for !from.IsZero() && i < len(segs) && !segs[i].At.After(from) {
		i++
	}
	return segs[i:]
}

// open fixes the offsets of an epoch whose first segment is first (under mu).
func (src *bufferSource) open(first spool.Segment) {
	src.pending = false
	src.seqOff, src.discOff = 0, 0
	if src.listed {
		src.seqOff, src.discOff = src.lastSeq+1-first.Seq, src.lastDisc+1-first.DiscSeq
	}
}

// renumber maps the segments of the epoch to list numbers (under mu).
func (src *bufferSource) renumber(segs []spool.Segment) []spool.Segment {
	for i := range segs {
		segs[i].Seq += src.seqOff
		segs[i].DiscSeq += src.discOff
	}
	if len(segs) > 0 && src.listed && segs[0].Seq == src.lastSeq+1 && segs[0].DiscSeq == src.lastDisc+1 {
		segs[0].Discontinuity = true // the first of a new epoch
	}
	return segs
}

// fromBuffer lists buffer b, the k-th of the tune (under mu); ok is false while a new buffer has
// no segment after the last listed one (the output lists on until then). After a transcode whose
// output request the viewer changed (SetOutput) it lists the whole window: the client loads the
// list anew at the startPosition of that answer, and the rewind limit stays (10 4, review M-3).
func (src *bufferSource) fromBuffer(b *timeshift.Buffer, k int, sig string) (listing, bool) {
	from := src.from
	if src.buf != b {
		from = time.Time{}
		changed := src.lastOut != nil && src.lastOut.dec.Target != nil && sig != src.outSig
		if src.listed && !changed {
			from = src.lastAt
		}
	}
	segs := src.after(bufferSegments(b.Segments(), k), from)
	if src.buf != b {
		if len(segs) == 0 {
			return listing{}, false
		}
		if from.IsZero() && src.listed && src.startAt.IsZero() {
			src.startAt = segs[len(segs)-1].At // the whole window after a transcode from live: start at live
		}
		src.buf, src.k, src.from, src.fetchedSeq = b, k, from, -1
		src.lastOut, src.seekOut = nil, nil
		src.open(segs[0])
	}
	l := listing{segs: src.renumber(segs), off: src.seqOff, target: b.Target(), buffer: true}
	l.start = startOffset(l.segs, src.startAt)
	return l, true
}

// fromOutput lists the output (under mu): the newest three held segments as without a buffer, after
// the end of a buffer epoch only those after the last listed one.
func (src *bufferSource) fromOutput(t *tune, out *output, wall time.Time, sig string) listing {
	if src.buf != nil {
		src.buf, src.k, src.pending, src.seekBehind = nil, 0, true, false
		src.from = time.Time{}
		if src.listed {
			src.from = src.lastAt
		}
	}
	l := listing{target: spool.MinTarget, next: src.lastSeq + 1, disc: src.lastDisc}
	if !src.listed {
		l.next, l.disc = 0, 0
	}
	if out == nil {
		return l
	}
	if out != src.lastOut {
		src.lastOut, src.outSig = out, sig
		if out.dec.Target != nil {
			// The place a transcode starts at, for a later change to the direct path when SetOutput
			// names none: its entry in the buffer, or live from the ring.
			src.startAt = time.Time{}
			if out.src != nil {
				src.startAt = out.from.At
				// A transcode from the buffer starts at the place of a seek or of SetOutput, in
				// buffer time before the newest listed segment: its new generation is listed
				// whole, after the last listed number with a discontinuity (review N-1).
				src.from = time.Time{}
			}
		}
	}
	held := out.held()
	segs := src.after(spool.Window(out.seg.Segments(), Window, func(seg spool.Segment) bool { return t.inWindow(seg, wall) && held(seg) }), src.from)
	l.target = out.seg.Target()
	if src.pending {
		if len(segs) == 0 {
			return l
		}
		src.open(segs[0])
	}
	if out != src.seekOut {
		src.seekOut = nil
	} else if len(segs) > 0 && segs[0].Seq == src.seekFirst {
		l.start = src.seekOff
	}
	next, _, dsn := out.seg.Next()
	l.segs, l.off, l.next, l.disc = src.renumber(segs), src.seqOff, next+src.seqOff, dsn+src.discOff
	return l
}

// buffer returns the listed buffer when gen addresses it, and the start of its epoch.
func (src *bufferSource) buffer(gen int) (*timeshift.Buffer, time.Time, bool) {
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.buf == nil || gen != bufferGenBase+src.k {
		return nil, time.Time{}, false
	}
	return src.buf, src.from, true
}

// fetched notes a delivered segment of buffer b: the position of the viewer.
func (src *bufferSource) fetched(b *timeshift.Buffer, seg timeshift.Segment) {
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.buf == b {
		src.fetchedSeq, src.startAt = seg.Seq, seg.At
	}
}

// bufferSegments are the segments of the k-th buffer of a tune as segments of a playlist.
func bufferSegments(segs []timeshift.Segment, k int) []spool.Segment {
	out := make([]spool.Segment, len(segs))
	for i, sg := range segs {
		out[i] = spool.Segment{Seq: sg.Seq, Gen: bufferGenBase + k, DiscSeq: sg.DiscSeq, Duration: sg.Duration, PTS: sg.PTS,
			At: sg.At, Discontinuity: sg.Discontinuity, Section: sg.Section}
	}
	return out
}

// startOffset is the place of at in a list in seconds from its start: the start of the list for a
// zero at or one before the list, inside the segment that holds it, at the start of the newest
// segment for one after the live edge.
func startOffset(segs []spool.Segment, at time.Time) float64 {
	if at.IsZero() || len(segs) == 0 || at.Before(segs[0].At) {
		return 0
	}
	var off time.Duration
	for i, sg := range segs {
		if i == len(segs)-1 {
			if end := sg.At.Add(sg.Duration); at.Before(end) {
				off += min(at.Sub(sg.At), sg.Duration)
			}
			break
		}
		if at.Before(segs[i+1].At) {
			off += min(at.Sub(sg.At), sg.Duration)
			break
		}
		off += sg.Duration
	}
	return off.Seconds()
}

// shiftState is model.LiveStateShifted when the viewer is behind the live edge of the buffer (10
// 13 «Anfrage hinter der Live-Kante»), "" for live: on the direct path the segment it fetched last
// is not among the newest Window of the buffer; with a transcode its output reads the buffer since
// a seek behind them. The paused state comes from the heartbeat (timeshiftState).
func (t *tune) shiftState(time.Time) string {
	if t.buf == nil {
		return ""
	}
	b := t.buf.buffer()
	if b == nil {
		return ""
	}
	t.mu.Lock()
	out := t.out
	t.mu.Unlock()
	src := &t.src
	src.mu.Lock()
	seq, behind, listed := src.fetchedSeq, src.seekBehind, src.buf == b
	src.mu.Unlock()
	if out != nil && out.src != nil {
		if behind {
			return model.LiveStateShifted
		}
		return ""
	}
	if !listed || seq < 0 {
		return ""
	}
	if segs := b.Segments(); len(segs) >= Window && seq < segs[len(segs)-Window].Seq {
		return model.LiveStateShifted
	}
	return ""
}

// outputSig is the output request of the session (quality and tracks) as one value.
func (t *tune) outputSig() string {
	t.ss.mu.Lock()
	o := t.ss.output
	t.ss.mu.Unlock()
	a, sub := "-", "-"
	if o.AudioTrack != nil {
		a = strconv.Itoa(*o.AudioTrack)
	}
	if o.SubtitleTrack != nil {
		sub = strconv.Itoa(*o.SubtitleTrack)
	}
	return o.Quality + "/" + a + "/" + sub
}
