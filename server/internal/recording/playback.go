package recording

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/playback"
	recstore "github.com/slouchcat/slouchcat/server/internal/recording/store"
	"github.com/slouchcat/slouchcat/server/internal/store/recordingq"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
)

// The playback of the recordings (concept 32 section 11, package 5b): a session service of its own,
// because the library's playback hangs on items (W-8). Package 5b delivers the form Original: an
// HLS playlist the server builds from the index, whose segments are pieces of the recording's file
// between two entry points, without ffmpeg and without a reception. The sessions live in memory; a
// restart ends them, and the client begins a new playback (11.5).
const (
	// segmentSpan is the length a segment of the form Original reaches before the next entry point
	// closes it (K32-T-46: about four seconds).
	segmentSpan = 4 * time.Second
	// targetDuration is EXT-X-TARGETDURATION, fixed (a growing playlist must not change it, A-21).
	targetDuration = 10
	// playIdle ends a session without any request, like the library's window of an active playback.
	playIdle = playback.ActiveWindow
	// reportWithin is the duty to report (K32-S-22): without a report for longer no segment.
	reportWithin = 60 * time.Second
	// playedSlack is the tolerance of the bound on the played time, as in the library (boundPlayed).
	playedSlack = 10 // percent
	// quarterMs is a quarter hour of recording_watch_time.quarter.
	quarterMs = 900_000
	// maxPlaysPerLogin bounds the playbacks one login keeps in memory (S-2): a ninth start ends the
	// oldest one.
	maxPlaysPerLogin = 8
	// maxProbes bounds the probes of recordings running at once (S-3); probeRetry is how long a
	// failed probe of a recording is not tried again.
	maxProbes  = 2
	probeRetry = 5 * time.Minute
)

// Converter is the library's transcoder as the form Wandlung uses it (package 5c, section 11.6): a
// transcode session per playback, with the budget and the hardware of the library. The server hands
// it ManagerConverter of its transcode.Manager.
type Converter interface {
	Capabilities() transcode.Capabilities
	StartRecording(ctx context.Context, id string, probe transcode.Probe, plan transcode.Plan, feed transcode.Feeder, ended bool, start int) (Conversion, error)
	Stop(id string)
}

// Conversion is the transcode session of one playback in the form Wandlung (*transcode.Session).
type Conversion interface {
	Extend(segs []transcode.RecordingSegment, ended bool) error
	Sections() int
	RecordingPlaylist(initURL func(section int) string, segmentURL func(i int) string) []byte
	OpenSectionInit(ctx context.Context, section int) (io.ReadSeekCloser, error)
	OpenSegment(ctx context.Context, i int) (io.ReadSeekCloser, error)
}

// ManagerConverter is the Converter of a transcode.Manager.
func ManagerConverter(m *transcode.Manager) Converter { return managerConverter{m} }

type managerConverter struct{ m *transcode.Manager }

func (c managerConverter) Capabilities() transcode.Capabilities { return c.m.Capabilities() }

func (c managerConverter) StartRecording(ctx context.Context, id string, probe transcode.Probe, plan transcode.Plan, feed transcode.Feeder,
	ended bool, start int) (Conversion, error) {
	sess, err := c.m.StartRecording(ctx, id, probe, plan, feed, ended, start, nil)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

func (c managerConverter) Stop(id string) { c.m.Stop(id) }

// WithConverter sets the transcoder of the form Wandlung; without one a device that needs it gets
// no playback (409 recording_not_playable).
func WithConverter(c Converter) Option { return func(s *Service) { s.conv = c } }

// Playback is the library's playback as the recordings need it: the stream admission under its start
// lock (K32-S-07, AdmitStream) and the watch time of a profile (K-5). *playback.Service is one.
type Playback interface {
	AdmitStream(ctx context.Context, session model.Session, now time.Time, admit func(profile, account int) error) error
	WatchTime(ctx context.Context, profile model.Profile, now time.Time) (*model.WatchTime, error)
}

// Prober probes the start of a recording over the pipe (transcode.Runner.ProbeRecording).
type Prober func(ctx context.Context, workRoot string, data []byte) (transcode.Probe, error)

// UsePlayback sets the library's playback (stream limits and watch time). The server calls it once,
// before the first request; without it the recordings count no stream and no watch limit (tests).
func (s *Service) UsePlayback(p Playback) { s.pb = p }

// WithProber sets the probe of the recordings (transcode.Runner.ProbeRecording); without one a
// recording that has no probe yet cannot be played.
func WithProber(p Prober) Option { return func(s *Service) { s.prober = p } }

// piece is one segment of the form Original: the bytes from one entry point up to the next entry
// point that closes it, and the recording time it covers.
type piece struct {
	start, end int64
	at, dur    time.Duration
	seam       bool // a seam lies before it: EXT-X-DISCONTINUITY
}

// pieces cuts the entries of a recording that may still grow into segments (cutter.add without
// the end).
func pieces(entries []recstore.IndexEntry) []piece {
	var c cutter
	return c.add(entries, false)
}

// cutter cuts the index into segments (K32-T-46), entry by entry as the index grows. A segment
// begins at an entry point and ends at the first later entry point that lies segmentSpan or more
// after it, or that carries a seam (the boundary at every seam is forced); an entry point that would
// make it longer than targetDuration closes it at the entry point before, when there is one (W-6:
// only a single gap above targetDuration makes a longer segment, assumption 19.3). A segment that
// would end at an entry point right before a seam of the same time takes the seam's entry point as
// its end (H-4: no segment of no length; never across a seam), so a segment closes only once the
// entry after its end is known, or the recording ended. Each cut depends only on the entries up to
// one after it, so the numbers of the segments never change while the index grows: a growing
// recording gives the segments the whole index gives. While the recording runs the bytes after
// the last closed segment are not delivered; finish adds them once it ended (W-1).
type cutter struct {
	first recstore.IndexEntry   // the first entry of the recording (the estimate of the tail)
	seen  bool                  // first is set
	open  []recstore.IndexEntry // the entries from the start of the open segment on
}

// add takes the next entries of the index and returns the segments they close; final: the recording
// has ended and no entry follows.
func (c *cutter) add(entries []recstore.IndexEntry, final bool) []piece {
	if len(entries) > 0 && !c.seen {
		c.first, c.seen = entries[0], true
	}
	c.open = append(c.open, entries...)
	var out []piece
	for len(c.open) >= 2 {
		k := closeAt(c.open)
		if k < 0 {
			break
		}
		if !c.open[k].Seam {
			switch {
			case k+1 < len(c.open):
				if next := c.open[k+1]; next.Seam && next.Time == c.open[k].Time {
					k++
				}
			case !final:
				return out
			}
		}
		out = append(out, cut(c.open[0], c.open[k].Offset, c.open[k].Time))
		// A cursor, no copy (R-2): the cut entries stay in the array until the next growth of it
		// copies only the open ones, so a start costs time and memory linear in the entries.
		c.open = c.open[k:]
	}
	return out
}

// closeAt returns the entry that ends the segment beginning at open[0], or -1 while none does.
func closeAt(open []recstore.IndexEntry) int {
	start := open[0].Time
	for i := 1; i < len(open); i++ {
		e := open[i]
		switch {
		case e.Seam:
			return i
		case e.Time-start > targetDuration*time.Second && i > 1:
			return i - 1
		case e.Time-start >= segmentSpan:
			return i
		}
	}
	return -1
}

// cut is the segment from the entry s to the byte end at the recording time end: at least a
// millisecond long (H-4).
func cut(s recstore.IndexEntry, end int64, at time.Duration) piece {
	return piece{start: s.Offset, end: end, at: s.Time, dur: max(at-s.Time, time.Millisecond), seam: s.Seam}
}

// finish returns the last segments of an ended recording (W-1): from the start of the open segment
// to the end of the data, size bytes in whole packets. Its time ends at the duration of the row when
// that lies after the last entry, else at the estimate of the bytes after the last entry point
// (tailTime). A tail longer than targetDuration is split at its last entry point.
func (c *cutter) finish(size int64, duration time.Duration) []piece {
	if len(c.open) == 0 || size <= c.open[0].Offset {
		return nil
	}
	s, last := c.open[0], c.open[len(c.open)-1]
	end := last.Time + tailTime([]recstore.IndexEntry{c.first, last}, size)
	if duration > last.Time {
		end = duration
	}
	c.open = nil
	if end-s.Time > targetDuration*time.Second && last.Offset > s.Offset {
		return []piece{cut(s, last.Offset, last.Time), cut(last, size, end)}
	}
	return []piece{cut(s, size, end)}
}

// playSession is one playback of a recording (in memory).
type playSession struct {
	login, account, profile int64 // the login session, account and profile that began it
	recording               int64 // row id
	publicID                string
	key                     string // the folder key of the account
	storeID                 string
	last                    time.Time     // the last request (idle)
	reported                time.Time     // the last report, or the start (K32-S-22)
	credited                time.Time     // the last accepted report, or the start (the bound of the played time)
	seq                     int64         // the sequence number of the last accepted report
	begun                   uint64        // the order of the start among all playbacks (playSeq)
	admitted                bool          // the stream limits let it in (guarded by plmu, R-6)
	pieces                  []piece       // the segments known so far
	ended                   bool          // the recording has its end state: the playlist has its end
	duration                time.Duration // the duration of the row (the end of the last segment)
	complete                bool          // ended and its last segment is known: the index is not read again
	form                    string        // model.RecordingFormOriginal or model.RecordingFormConversion
	// conv is the transcode session of the form Wandlung (nil for Original and once it ended),
	// convID its id (random, not the playback's), handed the segments it knows and convEnded
	// whether it knows the end; guarded by plmu, Extend is called under readMu.
	conv      Conversion
	convID    string
	handed    int
	convEnded bool
	// readMu serializes readPieces; cut, read and tail are guarded by it.
	readMu sync.Mutex
	cut    cutter
	read   int                 // the entries of the index read so far
	tail   recstore.IndexEntry // the last of them
}

// available is the recording time the known segments cover.
func (p *playSession) available() time.Duration {
	if n := len(p.pieces); n > 0 {
		return p.pieces[n-1].at + p.pieces[n-1].dur - p.pieces[0].at
	}
	return 0
}

// bitrate is the bit rate of the recording in bit/s: the bytes of the known segments by the time
// they cover, else the bytes and the duration of the row; 0 when neither is known. The recording
// time leaves out the gaps (it goes on across a seam without them), so a gap does not lower it.
func (p *playSession) bitrate(row recordingq.Recording) int64 {
	if n := len(p.pieces); n > 0 {
		if d := p.available(); d > 0 {
			return bitsPerSecond(p.pieces[n-1].end-p.pieces[0].start, d)
		}
	}
	if row.DurationMs > 0 && row.Bytes > 0 {
		return bitsPerSecond(row.Bytes, time.Duration(row.DurationMs)*time.Millisecond)
	}
	return 0
}

// bitsPerSecond is bytes over d in bit/s, in floating point: bytes·8·10⁹ would leave int64 from
// about 1.15 GB on (R-1). Never negative.
func bitsPerSecond(bytes int64, d time.Duration) int64 {
	if bytes <= 0 || d <= 0 {
		return 0
	}
	return int64(min(float64(bytes)*8/d.Seconds(), math.MaxInt64/2))
}

// finalState reports whether a recording state is final (the playlist ends, «gesehen» counts).
func finalState(state string) bool {
	switch state {
	case model.RecordingCompleted, model.RecordingIncomplete, model.RecordingFailed, model.RecordingCancelled:
		return true
	}
	return false
}

// newSessionID is a random id of 128 bits: no counter, nothing to guess (section 13).
func newSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24)
	return hex.EncodeToString(b)
}

// ActiveStreams counts the playbacks of recordings a profile and its account run now: the hook of
// the stream limits of the library and of live TV (K32-S-07). It only touches memory: an idle
// playback is removed on the way (S-2).
func (s *Service) ActiveStreams(profileID, accountID int64) (profile, account int) {
	now := s.now()
	s.plmu.Lock()
	defer s.plmu.Unlock()
	s.sweepIdle(now)
	for _, p := range s.plays {
		if p.account == accountID {
			account++
			if p.profile == profileID {
				profile++
			}
		}
	}
	return profile, account
}

// StartPlayback answers startLiveRecordingPlayback (section 11): the checks of 9.6 (the TV right,
// account, place and age rule as 404), the watch limit (403), a recording with at least one segment
// of data (409 recording_not_playable), the form (playback.DecideRecording; the form Wandlung is
// ErrConversionPending until 5c) and the stream limits of the library, live TV and the recordings
// together under the library's start lock (409 stream_limit_reached). It opens no reception and
// writes nothing into the recording.
func (s *Service) StartPlayback(ctx context.Context, r *http.Request, session model.Session, publicID string, in model.RecordingPlayInput) (model.RecordingPlayback, error) {
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		return model.RecordingPlayback{}, err
	}
	row, err := s.visible(ctx, sc, publicID)
	if err != nil {
		return model.RecordingPlayback{}, err
	}
	now := s.now()
	if err := s.watchLimit(ctx, session, now); err != nil {
		return model.RecordingPlayback{}, err
	}
	switch {
	case row.State == model.RecordingPlanned || row.State == model.RecordingWaiting, !row.StoreID.Valid, row.FileMissing != 0:
		return model.RecordingPlayback{}, model.ErrRecordingNotPlayable
	}
	key, err := accountKeyIn(ctx, recordingq.New(s.db.Read), row.AccountID)
	if err != nil {
		return model.RecordingPlayback{}, model.ErrRecordingNotPlayable
	}
	ps := &playSession{login: session.ID, account: sc.account, profile: sc.profile, recording: row.ID, publicID: row.PublicID,
		key: key, storeID: row.StoreID.String, last: now, reported: now, credited: now, ended: finalState(row.State),
		duration: time.Duration(row.DurationMs) * time.Millisecond}
	if err := s.readPieces(ctx, ps); err != nil {
		return model.RecordingPlayback{}, err
	}
	if len(ps.pieces) == 0 {
		return model.RecordingPlayback{}, model.ErrRecordingNotPlayable
	}
	probe, err := s.probeOf(ctx, row, ps)
	if err != nil {
		return model.RecordingPlayback{}, err
	}
	// W-4: ffprobe tells no bit rate of a transport stream over the pipe; the bit rate of the
	// recording is measured from its index (or, without one, from the bytes and the duration of the
	// row), the higher of it and the probe's counts. Without any the bit-rate limit of the profile
	// counts as not met.
	probe.Format.BitRate = max(probe.Format.BitRate, ps.bitrate(row))
	var host transcode.Capabilities
	if s.conv != nil {
		host = s.conv.Capabilities()
	}
	d := playback.DecideRecordingFor(probe, in.Capabilities, session.Profile.Effective, host, session.Profile.Prefs)
	ps.form = model.RecordingFormOriginal
	var plan transcode.Plan
	if d.Mode != playback.ModeDirect {
		// The form Wandlung (11.6): the plan of the transcoder from the segments of the index.
		if s.conv == nil {
			return model.RecordingPlayback{}, model.ErrRecordingNotPlayable
		}
		ps.form = model.RecordingFormConversion
		plan, err = transcode.NewRecordingPlan(probe, playback.RecordingTarget(d, host), conversionSegments(ps.pieces, ps.pieces[0].at))
		if err != nil {
			s.log.WarnContext(ctx, "recording conversion not planned", "recording", row.ID, "err", errClass(err))
			return model.RecordingPlayback{}, model.ErrRecordingNotPlayable
		}
		ps.handed, ps.convEnded = len(plan.Segments), ps.complete
	}
	id := newSessionID()
	// The starts of recordings with a stream limit pass one at a time per key of the library's start
	// lock (the account with an account limit, else the profile), from their registration to their
	// admission (R-6): no start counts another that is not admitted yet, so concurrent starts at a
	// limit of one admit exactly one, and a second start of the same login is not registered while
	// the first one is counted.
	unlock, err := s.lockStart(ctx, session)
	if err != nil {
		return model.RecordingPlayback{}, err
	}
	defer unlock()
	// The playback registers before it counts, like a TV fetch (H-6, K32-S-07): a TV start counts it
	// from here on, and the library's count under its start lock includes it, so a TV start and this
	// one never both take the last stream. Refused, it goes again.
	s.plmu.Lock()
	if s.playClosed {
		s.plmu.Unlock()
		return model.RecordingPlayback{}, model.ErrNotFound
	}
	s.playSeq++
	ps.begun = s.playSeq
	s.plays[id] = ps
	s.plmu.Unlock()
	// Until it is admitted the playback goes again on every way out, a panic included (P-1): a
	// registered playback that is never admitted would count as a stream until it idles out.
	defer func() {
		s.plmu.Lock()
		if !ps.admitted && s.plays[id] == ps {
			delete(s.plays, id)
		}
		s.plmu.Unlock()
	}()
	// register runs under the library's start lock: a playback of the same login and recording is
	// replaced (W-2, like the library's endReplaced), so a restart of the same recording does not
	// count against itself; it ends only when the new one is admitted. The counts of the library
	// include this playback itself.
	register := func(profile, account int) error {
		s.plmu.Lock()
		defer s.plmu.Unlock()
		if s.playClosed || s.plays[id] != ps {
			return model.ErrNotFound
		}
		s.sweepIdle(now)
		var replaced []string
		for pid, p := range s.plays {
			if pid != id && p.admitted && p.login == ps.login && p.recording == ps.recording {
				replaced = append(replaced, pid)
			}
		}
		if s.pb != nil {
			profile, account = profile-len(replaced)-1, account-len(replaced)-1
		}
		if m := session.Profile.Effective.MaxStreams; m > 0 && profile >= m {
			return &model.StreamLimitError{MaxStreams: m, ActiveStreams: profile}
		}
		if m := session.Account.Limits.MaxStreams; m > 0 && account >= m {
			return &model.StreamLimitError{MaxStreams: m, ActiveStreams: account}
		}
		for _, pid := range replaced {
			s.removeLocked(pid)
		}
		ps.admitted = true
		s.capLogin(ps.login)
		return nil
	}
	if s.pb != nil {
		err = s.pb.AdmitStream(ctx, session, now, register)
	} else {
		err = register(0, 0)
	}
	if err != nil {
		return model.RecordingPlayback{}, err
	}
	out := model.RecordingPlayback{Form: ps.form, SessionID: id, AvailableMs: ps.available().Milliseconds(), Growing: !ps.ended}
	prog, err := recordingq.New(s.db.Read).GetRecordingProgress(ctx, recordingq.GetRecordingProgressParams{ProfileID: sc.profile, RecordingID: row.ID})
	switch {
	case err == nil:
		out.PositionMs = min(prog.PositionMs, out.AvailableMs)
	case !errors.Is(err, sql.ErrNoRows):
		s.dropPlay(id)
		return model.RecordingPlayback{}, fmt.Errorf("recording: progress: %w", err)
	}
	// The form Wandlung takes the budget of the transcoder after the stream limits, under the same
	// start lock, at the segment of the position. Refused, the playback is gone again: it never
	// counts as a stream without its transcode session (no phantom stream).
	if ps.form == model.RecordingFormConversion {
		if err := s.startConversion(ctx, id, ps, probe, plan, segmentOf(ps.pieces, time.Duration(out.PositionMs)*time.Millisecond)); err != nil {
			s.dropPlay(id)
			return model.RecordingPlayback{}, err
		}
	}
	s.log.InfoContext(ctx, "recording playback started", "recording", row.ID, "profile_id", sc.profile, "form", out.Form)
	return out, nil
}

// startKey is the key under which the starts of recordings pass one at a time (lockStart): the
// key of the library's start lock.
type startKey struct {
	account bool
	id      int64
}

// lockStart waits until no other start of a recording with the same key is between its
// registration and its admission, and takes the key (R-6); a session without a stream limit, or a
// service without the library, takes none. The returned function gives the key back.
func (s *Service) lockStart(ctx context.Context, session model.Session) (func(), error) {
	profileMax, accountMax := session.Profile.Effective.MaxStreams, session.Account.Limits.MaxStreams
	if s.pb == nil || (profileMax <= 0 && accountMax <= 0) {
		return func() {}, nil
	}
	key := startKey{id: session.Profile.ID}
	if accountMax > 0 {
		key = startKey{account: true, id: session.Account.ID}
	}
	for {
		s.startMu.Lock()
		busy, ok := s.starting[key]
		if !ok {
			done := make(chan struct{})
			s.starting[key] = done
			s.startMu.Unlock()
			return func() {
				s.startMu.Lock()
				delete(s.starting, key)
				s.startMu.Unlock()
				close(done)
			}, nil
		}
		s.startMu.Unlock()
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// watchLimit is 403 watch_limit_reached once the profile used its daily watch time (K-5).
func (s *Service) watchLimit(ctx context.Context, session model.Session, now time.Time) error {
	if s.pb == nil {
		return nil
	}
	wt, err := s.pb.WatchTime(ctx, session.Profile, now)
	if err != nil {
		return err
	}
	if wt != nil && wt.RemainingMinutes == 0 {
		return &model.WatchLimitError{LimitMinutes: wt.LimitMinutes, UsedMinutes: wt.UsedMinutes}
	}
	return nil
}

// readPieces reads the index of the recording of ps on from where the last read stopped (H-8) and
// appends the segments it closes; the known segments never change. Once the recording ended its last
// segments follow (W-1) and the index is not read again. A folder that cannot be read is not playable
// now; nothing is logged with a path.
func (s *Service) readPieces(ctx context.Context, ps *playSession) error {
	ps.readMu.Lock()
	defer ps.readMu.Unlock()
	s.plmu.Lock()
	complete, ended, duration := ps.complete, ps.ended, ps.duration
	s.plmu.Unlock()
	if complete {
		return nil
	}
	rd, err := s.openReader(ctx, ps)
	if err != nil {
		return err
	}
	defer rd.Close()
	entries, size, read, err := rd.IndexAfter(ps.publicID, ps.read, ps.tail)
	if err != nil {
		s.log.WarnContext(ctx, "recording index not read for the playback", "recording", ps.recording, "err", errClass(err))
		return model.ErrRecordingNotPlayable
	}
	s.indexReads.Add(1)
	s.indexBytes.Add(int64(read))
	if len(entries) > 0 {
		ps.read, ps.tail = ps.read+len(entries), entries[len(entries)-1]
	}
	add := ps.cut.add(entries, ended)
	if ended {
		add = append(add, ps.cut.finish(size, duration)...)
	}
	s.plmu.Lock()
	ps.pieces = append(ps.pieces, add...)
	ps.complete = ended
	conv, from, pieces := ps.conv, ps.handed, ps.pieces
	tell := conv != nil && (len(pieces) > from || ended && !ps.convEnded)
	s.plmu.Unlock()
	// The transcode session grows with the index (11.3): the segments it does not know yet, and
	// the end once the recording has it. readMu keeps the calls in order; what it was handed
	// counts only once Extend took it. A transcode session that does not take them can never
	// deliver the rest nor end its playlist: the playback ends (W-3).
	if !tell {
		return nil
	}
	err = conv.Extend(conversionSegments(pieces[from:], pieces[0].at), ended)
	s.plmu.Lock()
	defer s.plmu.Unlock()
	if err == nil {
		if ps.conv == conv {
			ps.handed, ps.convEnded = len(pieces), ended
		}
		return nil
	}
	s.log.WarnContext(ctx, "recording conversion not extended, playback ended", "recording", ps.recording, "err", errClass(err))
	for id, p := range s.plays {
		if p == ps {
			s.removeLocked(id)
		}
	}
	return model.ErrNotFound
}

// conversionSegments are the segments of pieces for the transcoder, their times counted from base
// (the first segment of the recording).
func conversionSegments(pieces []piece, base time.Duration) []transcode.RecordingSegment {
	out := make([]transcode.RecordingSegment, len(pieces))
	for i, p := range pieces {
		out[i] = transcode.RecordingSegment{Offset: p.start, End: p.end, At: p.at - base, Duration: p.dur, Seam: p.seam}
	}
	return out
}

// segmentOf is the segment that holds the recording time pos (from the first segment on), the last
// one beyond the end.
func segmentOf(pieces []piece, pos time.Duration) int {
	base := pieces[0].at
	for i, p := range pieces {
		if pos < p.at-base+p.dur {
			return i
		}
	}
	return len(pieces) - 1
}

// startConversion starts the transcode session of the playback id in the form Wandlung at segment
// start. Stop waits for a start under way. The transcode session gets an id of its own: the id of
// the playback names no file, no process and no log line of the transcoder.
func (s *Service) startConversion(ctx context.Context, id string, ps *playSession, probe transcode.Probe, plan transcode.Plan, start int) error {
	wctx, done, ok := s.beginPlayWork(ctx)
	if !ok {
		return model.ErrNotFound
	}
	defer done()
	s.plmu.Lock()
	ended := ps.convEnded
	s.plmu.Unlock()
	cid := newSessionID()
	conv, err := s.conv.StartRecording(wctx, cid, probe, plan, s.feeder(ps), ended, start)
	switch {
	case errors.Is(err, transcode.ErrBusy):
		return model.ErrTranscodeBusy
	case err != nil && ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		s.log.WarnContext(ctx, "recording conversion not started", "recording", ps.recording, "err", errClass(err))
		return model.ErrRecordingNotPlayable
	}
	s.plmu.Lock()
	if s.playClosed || s.plays[id] != ps {
		s.plmu.Unlock()
		s.conv.Stop(cid)
		return model.ErrNotFound
	}
	ps.conv, ps.convID = conv, cid
	s.plmu.Unlock()
	return nil
}

// feeder hands the transcoder the bytes of the recording of ps (K32-S-16): only through the store's
// reader (recstore.OpenReader, Section), never a path. The reader closes with the section.
func (s *Service) feeder(ps *playSession) transcode.Feeder {
	return func(ctx context.Context, off, n int64) (transcode.FeedReader, error) {
		rd, err := s.openReader(ctx, ps)
		if err != nil {
			return nil, err
		}
		sec, err := rd.Section(ps.publicID, off, n)
		if err != nil {
			_ = rd.Close()
			s.log.WarnContext(ctx, "recording file not read for the conversion", "recording", ps.recording, "err", errClass(err))
			return nil, model.ErrRecordingNotPlayable
		}
		return &fedSection{SectionReader: sec, rd: rd}, nil
	}
}

// fedSection is a section of the file with the reader it came from.
type fedSection struct {
	recstore.SectionReader
	rd   *recstore.Reader
	once sync.Once
}

func (f *fedSection) Close() error {
	var err error
	f.once.Do(func() {
		err = f.SectionReader.Close()
		_ = f.rd.Close()
	})
	return err
}

// openReader opens the account folder of ps for reading (recstore.OpenReader): only in the store the
// recording was written into, in the state ok or readonly.
func (s *Service) openReader(ctx context.Context, ps *playSession) (*recstore.Reader, error) {
	st, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.folder.IsSet() || st.store != ps.storeID {
		return nil, model.ErrRecordingNotPlayable
	}
	env, err := s.env(ctx, st.store)
	if err != nil {
		return nil, err
	}
	rd, err := recstore.OpenReader(st.folder, env, ps.key)
	if err != nil {
		s.log.WarnContext(ctx, "recording folder not read for the playback", "recording", ps.recording, "err", errClass(err))
		return nil, model.ErrRecordingNotPlayable
	}
	return rd, nil
}

// probeCall is the probe of one recording while it runs; done closes when p and err are set.
type probeCall struct {
	done chan struct{}
	p    transcode.Probe
	err  error
	// deleted: the recording was deleted while the probe ran, its failure is not remembered (P-3);
	// guarded by probeMu.
	deleted bool
}

// probeOf returns the probe of the recording; the first playback makes it (section 11.2) from the
// first bytes from the first entry on, over the pipe, and stores it once, without a file name. Per
// recording one probe runs (a second start waits for its result, starts of other recordings do
// not), at most maxProbes at once, and a failed probe is not tried again for probeRetry (S-3).
func (s *Service) probeOf(ctx context.Context, row recordingq.Recording, ps *playSession) (transcode.Probe, error) {
	if p, ok := parseProbe(row.Probe); ok {
		return p, nil
	}
	s.probeMu.Lock()
	if at, ok := s.probeFailed[row.ID]; ok {
		if s.now().Sub(at) < probeRetry {
			s.probeMu.Unlock()
			return transcode.Probe{}, model.ErrRecordingNotPlayable
		}
		delete(s.probeFailed, row.ID)
	}
	if c, ok := s.probing[row.ID]; ok {
		s.probeMu.Unlock()
		if s.probeWaits != nil {
			s.probeWaits()
		}
		select {
		case <-c.done:
			return c.p, c.err
		case <-ctx.Done():
			return transcode.Probe{}, ctx.Err()
		}
	}
	c := &probeCall{done: make(chan struct{})}
	s.probing[row.ID] = c
	s.probeMu.Unlock()
	// The probe runs with a context of the service (R-8): it ends with Stop (playCtx) and with the
	// time of the prober, not with the request that began it, so a start that waits for it does not
	// inherit the cancel of another client. Each start only stops waiting when its own request ends.
	wctx, done, ok := s.beginPlayWork(context.WithoutCancel(ctx))
	if !ok {
		s.probeDone(row.ID, c, false, model.ErrNotFound)
	} else {
		go func() {
			defer done()
			var failed bool
			c.p, failed, c.err = s.probe(wctx, row, ps)
			s.probeDone(row.ID, c, failed, c.err)
		}()
	}
	select {
	case <-c.done:
		return c.p, c.err
	case <-ctx.Done():
		return transcode.Probe{}, ctx.Err()
	}
}

// probeDone ends the probe call c of a recording: a failed probe is remembered for probeRetry, unless
// the recording was deleted meanwhile, and remembered failures that have expired are swept on the
// way (R-4, no timer).
func (s *Service) probeDone(recordingID int64, c *probeCall, failed bool, err error) {
	now := s.now()
	s.probeMu.Lock()
	delete(s.probing, recordingID)
	if failed && !c.deleted {
		for id, at := range s.probeFailed {
			if now.Sub(at) >= probeRetry {
				delete(s.probeFailed, id)
			}
		}
		s.probeFailed[recordingID] = now
	}
	s.probeMu.Unlock()
	c.err = err
	close(c.done)
}

// parseProbe reads a stored probe.
func parseProbe(raw sql.NullString) (transcode.Probe, bool) {
	var p transcode.Probe
	return p, raw.Valid && json.Unmarshal([]byte(raw.String), &p) == nil
}

// probe makes and stores the probe of one recording; failed is true when the prober failed (not
// the request), so the recording is not probed again for probeRetry.
func (s *Service) probe(ctx context.Context, row recordingq.Recording, ps *playSession) (transcode.Probe, bool, error) {
	again, err := recordingq.New(s.db.Read).GetRecording(ctx, row.ID)
	if err != nil {
		return transcode.Probe{}, false, fmt.Errorf("recording: %w", err)
	}
	if p, ok := parseProbe(again.Probe); ok {
		return p, false, nil
	}
	if s.prober == nil {
		return transcode.Probe{}, false, model.ErrRecordingNotPlayable
	}
	select {
	case s.probeSlots <- struct{}{}:
		defer func() { <-s.probeSlots }()
	case <-ctx.Done():
		return transcode.Probe{}, false, ctx.Err()
	}
	s.plmu.Lock()
	first, last := ps.pieces[0].start, ps.pieces[len(ps.pieces)-1].end
	s.plmu.Unlock()
	data, err := s.readBytes(ctx, ps, first, min(last-first, int64(transcode.RecordingProbeBytes)))
	if err != nil {
		return transcode.Probe{}, false, err
	}
	p, err := s.prober(ctx, s.cache, data)
	if err != nil {
		s.log.WarnContext(ctx, "recording not probed", "recording", row.ID, "err", errClass(err))
		return transcode.Probe{}, ctx.Err() == nil, model.ErrRecordingNotPlayable
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return transcode.Probe{}, false, fmt.Errorf("recording: probe: %w", err)
	}
	if _, err := recordingq.New(s.db.Write).SetRecordingProbe(ctx, recordingq.SetRecordingProbeParams{
		Probe: sql.NullString{String: string(raw), Valid: true}, ID: row.ID}); err != nil {
		return transcode.Probe{}, false, fmt.Errorf("recording: store probe: %w", err)
	}
	return p, false, nil
}

// readBytes reads n bytes of the file of ps from off on.
func (s *Service) readBytes(ctx context.Context, ps *playSession, off, n int64) ([]byte, error) {
	rd, err := s.openReader(ctx, ps)
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	sec, err := rd.Section(ps.publicID, off, n)
	if err != nil {
		s.log.WarnContext(ctx, "recording file not read for the playback", "recording", ps.recording, "err", errClass(err))
		return nil, model.ErrRecordingNotPlayable
	}
	defer sec.Close()
	data, err := io.ReadAll(sec)
	if err != nil {
		return nil, model.ErrRecordingNotPlayable
	}
	return data, nil
}

// session returns the playback id of the session's login and profile, after the checks of 9.6 on
// this request: the TV right, the account, the place and the age rule, and a request of another
// site. Everything else is model.ErrNotFound (a foreign or ended session, another profile, another
// account, an idle one). A recording the profile no longer sees ends its playback.
func (s *Service) session(ctx context.Context, r *http.Request, session model.Session, id string) (*playSession, recordingq.Recording, error) {
	now := s.now()
	s.plmu.Lock()
	ps, ok := s.plays[id]
	switch {
	case !ok:
	case ps.login != session.ID || ps.profile != session.Profile.ID || ps.account != session.Account.ID:
		ok = false
	case now.Sub(ps.last) > playIdle:
		s.removeLocked(id)
		ok = false
	}
	s.plmu.Unlock()
	if !ok {
		return nil, recordingq.Recording{}, model.ErrNotFound
	}
	if r != nil && live.CrossSite(r, session) {
		return nil, recordingq.Recording{}, model.ErrNotFound
	}
	sc, err := s.scopeOf(ctx, r, session)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			s.dropPlay(id)
		}
		return nil, recordingq.Recording{}, err
	}
	row, err := s.visible(ctx, sc, ps.publicID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			s.dropPlay(id)
		}
		return nil, recordingq.Recording{}, err
	}
	s.plmu.Lock()
	ps.last = now
	ps.ended = finalState(row.State)
	ps.duration = time.Duration(row.DurationMs) * time.Millisecond
	s.plmu.Unlock()
	return ps, row, nil
}

// sweepIdle removes the playbacks without a request for longer than playIdle (S-2). plmu is held.
func (s *Service) sweepIdle(now time.Time) {
	for id, p := range s.plays {
		if now.Sub(p.last) > playIdle {
			s.removeLocked(id)
		}
	}
}

// capLogin ends the oldest playbacks of a login beyond maxPlaysPerLogin (S-2). plmu is held.
func (s *Service) capLogin(login int64) {
	for {
		n, oldest, at := 0, "", uint64(0)
		for id, p := range s.plays {
			if p.login != login || !p.admitted {
				continue // a start that is not admitted yet is never pushed out (R-6)
			}
			n++
			if oldest == "" || p.begun < at {
				oldest, at = id, p.begun
			}
		}
		if n <= maxPlaysPerLogin {
			return
		}
		s.removeLocked(oldest)
	}
}

// dropPlay ends one playback.
func (s *Service) dropPlay(id string) {
	s.plmu.Lock()
	s.removeLocked(id)
	s.plmu.Unlock()
}

// removeLocked ends the playback id at every place a playback ends (an end, a login, profile or
// account that ends, a deletion, a recording no longer seen, idle, the cap of a login, Stop): its
// transcode session stops with it, in the background and counted in playWork, so Stop waits for
// it within its one deadline. plmu is held.
func (s *Service) removeLocked(id string) {
	ps, ok := s.plays[id]
	if !ok {
		return
	}
	delete(s.plays, id)
	if ps.convID == "" {
		return
	}
	cid := ps.convID
	ps.conv, ps.convID = nil, ""
	s.playWork.Add(1)
	go func() {
		defer s.playWork.Done()
		s.conv.Stop(cid)
	}()
}

// ServePlaylist answers getLiveRecordingPlaylist (K32-T-46, K32-T-48): the segments of the form
// Original as an HLS playlist of the type EVENT, a discontinuity at every seam, fixed numbers, the
// fixed target duration and the end once the recording has its end state.
func (s *Service) ServePlaylist(w http.ResponseWriter, r *http.Request, session model.Session, id string) error {
	ps, _, err := s.session(r.Context(), r, session, id)
	if err != nil {
		return err
	}
	if err := s.readPieces(r.Context(), ps); err != nil {
		return err
	}
	s.plmu.Lock()
	list, ended, form, conv := ps.pieces, ps.ended, ps.form, ps.conv
	s.plmu.Unlock()
	var body string
	switch {
	case form != model.RecordingFormConversion:
		body = playlist(list, ended)
	case conv == nil:
		return model.ErrNotFound // ended meanwhile
	default:
		// The form Wandlung (11.6): fMP4 segments of the transcoder, a head per section (init/k)
		// and a discontinuity at every seam; the end once the transcoder knows it.
		body = string(conv.RecordingPlaylist(func(k int) string { return "init/" + strconv.Itoa(k) },
			func(i int) string { return "seg/" + strconv.Itoa(i) }))
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, err = io.WriteString(w, body)
	return err
}

// playlist writes the playlist of the segments: segment n is seg/n.
func playlist(list []piece, ended bool) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", targetDuration)
	b.WriteString("#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-START:TIME-OFFSET=0\n")
	for n, p := range list {
		if p.seam && n > 0 {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXTINF:%s,\nseg/%d\n", strconv.FormatFloat(p.dur.Seconds(), 'f', 3, 64), n)
	}
	if ended {
		b.WriteString("#EXT-X-ENDLIST\n")
	}
	return b.String()
}

// ServeSegment answers getLiveRecordingSegment: exactly the bytes of segment n as the index names
// them; a segment beyond the index is model.ErrNotFound, a file that cannot be read here
// model.ErrRecordingNotPlayable. Without a report for more than 60 s the
// playback gets no segment (K32-S-22, 409 progress_required) until a report comes.
func (s *Service) ServeSegment(w http.ResponseWriter, r *http.Request, session model.Session, id string, n int64) error {
	ps, _, err := s.session(r.Context(), r, session, id)
	if err != nil {
		return err
	}
	s.plmu.Lock()
	late, known := s.now().Sub(ps.reported) > reportWithin, int64(len(ps.pieces))
	s.plmu.Unlock()
	if late {
		return model.ErrProgressRequired
	}
	if n >= known {
		if err := s.readPieces(r.Context(), ps); err != nil {
			return err
		}
	}
	s.plmu.Lock()
	if n < 0 || n >= int64(len(ps.pieces)) {
		s.plmu.Unlock()
		return model.ErrNotFound
	}
	p, form, conv := ps.pieces[n], ps.form, ps.conv
	s.plmu.Unlock()
	if form == model.RecordingFormConversion {
		return s.serveConverted(w, r, ps, conv, func(ctx context.Context) (io.ReadSeekCloser, error) { return conv.OpenSegment(ctx, int(n)) })
	}
	// The recording is visible and the segment exists: a file that cannot be read here is 409
	// recording_not_playable, as for the playlist (H-3), not 404.
	rd, err := s.openReader(r.Context(), ps)
	if err != nil {
		return err
	}
	defer rd.Close()
	sec, err := rd.Section(ps.publicID, p.start, p.end-p.start)
	if err != nil {
		s.log.WarnContext(r.Context(), "recording segment not read", "recording", ps.recording, "err", errClass(err))
		return model.ErrRecordingNotPlayable
	}
	defer sec.Close()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Content-Length", strconv.FormatInt(p.end-p.start, 10))
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.Copy(w, sec); err != nil {
		s.log.InfoContext(r.Context(), "recording segment not delivered", "recording", ps.recording, "err", errClass(err))
	}
	return nil
}

// ServeInit answers getLiveRecordingInit (package 5c): the head (init segment) of section k of the
// form Wandlung, checked like a segment, with the duty to report. A playback of the form Original
// and a section the plan does not have yet are model.ErrNotFound.
func (s *Service) ServeInit(w http.ResponseWriter, r *http.Request, session model.Session, id string, k int64) error {
	ps, _, err := s.session(r.Context(), r, session, id)
	if err != nil {
		return err
	}
	s.plmu.Lock()
	late, form, conv := s.now().Sub(ps.reported) > reportWithin, ps.form, ps.conv
	s.plmu.Unlock()
	if form != model.RecordingFormConversion || conv == nil {
		return model.ErrNotFound
	}
	if late {
		return model.ErrProgressRequired
	}
	if k < 0 || k >= int64(conv.Sections()) {
		if err := s.readPieces(r.Context(), ps); err != nil {
			return err
		}
		if k < 0 || k >= int64(conv.Sections()) {
			return model.ErrNotFound
		}
	}
	return s.serveConverted(w, r, ps, conv, func(ctx context.Context) (io.ReadSeekCloser, error) { return conv.OpenSectionInit(ctx, int(k)) })
}

// serveConverted delivers a file of the transcode session of the form Wandlung: a segment or a
// head that does not exist (or a session that ended) is model.ErrNotFound, a request a newer one
// replaced model.ErrSegmentRestarted, a run that failed 409 recording_not_playable without its
// error text (the log names only its class).
func (s *Service) serveConverted(w http.ResponseWriter, r *http.Request, ps *playSession, conv Conversion,
	open func(context.Context) (io.ReadSeekCloser, error)) error {
	if conv == nil {
		return model.ErrNotFound
	}
	f, err := open(r.Context())
	switch {
	case errors.Is(err, transcode.ErrNoSegment) || errors.Is(err, transcode.ErrClosed):
		return model.ErrNotFound
	case errors.Is(err, transcode.ErrRestarted):
		return model.ErrSegmentRestarted
	case err != nil && r.Context().Err() != nil:
		return r.Context().Err()
	case err != nil:
		s.log.WarnContext(r.Context(), "recording conversion failed", "recording", ps.recording, "err", errClass(err))
		return model.ErrRecordingNotPlayable
	}
	defer f.Close()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

// ReportProgress answers reportLiveRecordingProgress (K32-T-49, K32-T-50): it stores the position
// and credits the played time, bounded by the time since the last accepted report of this playback
// (or its start) plus 10 %, in one transaction to the quarter hours of the profile, to the sum in
// the history row of the recording and to the progress. A report whose sequence number is not
// above the last accepted one counts nothing (repeated or late) and does not renew the duty to
// report. Every report checks the daily watch time: once it is used up the playbacks of the profile
// end and the answer is 403 watch_limit_reached.
func (s *Service) ReportProgress(ctx context.Context, r *http.Request, session model.Session, id string, in model.RecordingProgressReport) error {
	var verr *model.ValidationError
	switch in.State {
	case "playing", "paused", "ended":
	default:
		verr = verr.Add("state", "invalid_value")
	}
	if in.Seq < 1 {
		verr = verr.Add("seq", "too_small")
	}
	if in.PositionMs < 0 {
		verr = verr.Add("positionMs", "too_small")
	}
	if in.PlayedMs < 0 {
		verr = verr.Add("playedMs", "too_small")
	}
	ps, row, err := s.session(ctx, r, session, id)
	if err != nil {
		return err
	}
	if verr != nil {
		return verr
	}
	now := s.now()
	s.plmu.Lock()
	// Only an accepted report renews the duty to report (S-1): a repeated or late one credits
	// nothing and keeps the time of the last accepted one, but the daily limit is checked below.
	accepted := in.Seq > ps.seq
	var played, duration int64
	if accepted {
		elapsed := max(now.Sub(ps.credited).Milliseconds(), 0)
		played = min(in.PlayedMs, elapsed+elapsed*playedSlack/100)
		ps.seq, ps.credited, ps.reported = in.Seq, now, now
		duration = ps.available().Milliseconds()
	}
	s.plmu.Unlock()
	if accepted {
		position := min(in.PositionMs, duration)
		completed := finalState(row.State) && playback.Completed(position, duration)
		_, done, ok := s.beginPlayWork(ctx)
		if !ok {
			return model.ErrNotFound
		}
		err := s.credit(ctx, session.Profile.ID, row.ID, now, played, position, duration, completed)
		done()
		if err != nil {
			// The profile or the recording went between the check and the write (a deletion): the
			// playback ends and the report finds nothing (H-9).
			if foreignKeyViolation(err) {
				s.endWhere(func(p *playSession) bool { return p == ps })
				s.log.InfoContext(ctx, "recording playback ended, its profile or recording is gone", "recording", row.ID,
					"error_class", "foreign key")
				return model.ErrNotFound
			}
			return err
		}
	}
	if s.pb == nil {
		return nil
	}
	if err := s.watchLimit(ctx, session, now); err != nil {
		var wl *model.WatchLimitError
		if errors.As(err, &wl) {
			s.EndProfilePlayback(ctx, session.Profile.ID)
			s.log.InfoContext(ctx, "watch-time limit reached, recording playback ended", "profile_id", session.Profile.ID,
				"limit_minutes", wl.LimitMinutes, "used_minutes", wl.UsedMinutes)
		}
		return err
	}
	return nil
}

// credit writes one report in one transaction: the played time per quarter hour backwards from now
// (each quarter at most 15 minutes), its sum in the history row and the progress of the profile with
// the marks of the library (completed follows the report, the check mark stays, W-3).
func (s *Service) credit(ctx context.Context, profileID, recordingID int64, now time.Time, played, position, duration int64, completed bool) error {
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("recording: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := recordingq.New(tx)
	at := now.UnixMilli()
	for rest, end := played, at; rest > 0; {
		quarter := (end - 1) / quarterMs
		part := min(rest, end-quarter*quarterMs)
		if err := q.AddRecordingWatchTime(ctx, recordingq.AddRecordingWatchTimeParams{ProfileID: profileID, Quarter: quarter, PlayedMs: part}); err != nil {
			return fmt.Errorf("recording: watch time: %w", err)
		}
		rest, end = rest-part, quarter*quarterMs
	}
	if played > 0 {
		if _, err := q.AddRecordingHistoryPlayed(ctx, recordingq.AddRecordingHistoryPlayedParams{PlayedMs: played, Now: at,
			RecordingID: sql.NullInt64{Int64: recordingID, Valid: true}}); err != nil {
			return fmt.Errorf("recording: history: %w", err)
		}
	}
	if err := q.SetRecordingProgress(ctx, recordingq.SetRecordingProgressParams{ProfileID: profileID, RecordingID: recordingID,
		PositionMs: position, DurationMs: duration, Completed: flag(completed), WatchedAt: sql.NullInt64{Int64: at, Valid: completed}, Now: at}); err != nil {
		return fmt.Errorf("recording: progress: %w", err)
	}
	if s.creditHook != nil {
		if err := s.creditHook(); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("recording: commit: %w", err)
	}
	return nil
}

// EndPlayback answers endLiveRecordingPlayback: the playback of the session's login and profile
// ends; any other id is model.ErrNotFound.
func (s *Service) EndPlayback(ctx context.Context, session model.Session, id string) error {
	s.plmu.Lock()
	defer s.plmu.Unlock()
	ps, ok := s.plays[id]
	if !ok || ps.login != session.ID || ps.profile != session.Profile.ID || ps.account != session.Account.ID {
		return model.ErrNotFound
	}
	s.removeLocked(id)
	return nil
}

// endWhere ends every playback match selects.
func (s *Service) endWhere(match func(*playSession) bool) {
	s.plmu.Lock()
	defer s.plmu.Unlock()
	for id, ps := range s.plays {
		if match(ps) {
			s.removeLocked(id)
		}
	}
}

// EndLoginPlayback ends the playbacks of a login session (a logout, a profile switch, a device
// signed out, a session revoked).
func (s *Service) EndLoginPlayback(_ context.Context, sessionID int64) {
	s.endWhere(func(ps *playSession) bool { return ps.login == sessionID })
}

// EndProfilePlayback ends the playbacks of a profile (the daily limit, its TV right switched off,
// its deletion).
func (s *Service) EndProfilePlayback(_ context.Context, profileID int64) {
	s.endWhere(func(ps *playSession) bool { return ps.profile == profileID })
}

// EndAccountPlayback ends the playbacks of an account (its TV right taken away, its deletion).
func (s *Service) EndAccountPlayback(_ context.Context, accountID int64) {
	s.endWhere(func(ps *playSession) bool { return ps.account == accountID })
}

// endRecordingPlayback ends the playbacks of a recording (it is deleted: before its files go) and
// forgets a failed probe of it (R-4).
func (s *Service) endRecordingPlayback(recordingID int64) {
	s.endWhere(func(ps *playSession) bool { return ps.recording == recordingID })
	s.probeMu.Lock()
	delete(s.probeFailed, recordingID)
	if c, ok := s.probing[recordingID]; ok {
		c.deleted = true // a probe still running does not remember its failure (P-3)
	}
	s.probeMu.Unlock()
}

// RecheckPlayback ends the playbacks of a recording whose profile may no longer see it (the age
// rating changed, 5a's signal OnAgeRatingChanged). It takes no lock of the match (ageMu).
func (s *Service) RecheckPlayback(ctx context.Context, recordingID int64) {
	s.plmu.Lock()
	var check []*playSession
	for _, ps := range s.plays {
		if ps.recording == recordingID {
			check = append(check, ps)
		}
	}
	s.plmu.Unlock()
	q := recordingq.New(s.db.Read)
	for _, ps := range check {
		n, err := q.RecordingVisibleToProfile(ctx, recordingq.RecordingVisibleToProfileParams{ProfileID: ps.profile, RecordingID: recordingID})
		if err != nil {
			s.log.WarnContext(ctx, "recording playback not checked", "recording", recordingID, "error_class", errClass(err))
			continue
		}
		if n == 0 {
			s.endWhere(func(p *playSession) bool { return p == ps })
		}
	}
}

// stopPlayback ends every playback, takes no new one and cancels the probes and the starts of
// conversions under way (Stop); the transcode sessions stop in playWork.
func (s *Service) stopPlayback() {
	s.plmu.Lock()
	s.playClosed = true
	for id := range s.plays {
		s.removeLocked(id)
	}
	s.plmu.Unlock()
	s.playCancel()
}

// beginPlayWork begins a piece of the playback that writes to the database (a probe, the credit of
// a report): Stop waits for done, and the returned context also ends with Stop (H-7). ok is false
// once Stop has begun; then nothing is written.
func (s *Service) beginPlayWork(ctx context.Context) (context.Context, func(), bool) {
	s.plmu.Lock()
	defer s.plmu.Unlock()
	if s.playClosed {
		return nil, nil, false
	}
	s.playWork.Add(1)
	wctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(s.playCtx, cancel)
	return wctx, func() {
		unhook()
		cancel()
		s.playWork.Done()
	}, true
}

// waitPlayWork waits until stopBy for the probes and credits of the playback under way (Stop).
func (s *Service) waitPlayWork(stopBy time.Time) {
	ended := make(chan struct{})
	go func() {
		s.playWork.Wait()
		close(ended)
	}()
	limit := time.NewTimer(time.Until(stopBy))
	defer limit.Stop()
	select {
	case <-ended:
	case <-limit.C:
		s.log.Warn("recording playback: the stop did not end in time")
	}
}
