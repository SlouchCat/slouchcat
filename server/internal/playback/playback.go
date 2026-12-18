// Package playback decides how a title is played and records playback progress (plan 3.4 steps 6
// and 7, W-1, W-3, W-5). Start decides between direct play, remux and transcode from the stored
// probe and the client's capabilities (decide.go), records a playback session and returns URLs
// with the stream token (sessions.go, token.go, plan 5.4). HLS output comes from a Transcoder
// (package transcode through transcoder.go); direct play never starts ffmpeg (W-1).
//
// Every read of a title goes through the visibility package, so a title the profile may not see
// answers model.ErrNotFound for playback, streaming and progress alike. Files are opened only
// through the paths package (os.Root), relative to their library root. Progress lives in the user
// tables progress and progress_events (store/appq) and always hangs on the item, never on the
// media file, so renames and version changes keep it.
package playback

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/jobs"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
)

// maxClientIDLength caps device and media file ids stored with progress events.
const maxClientIDLength = 64

// Range of the playback speed a progress event may carry (H-3; progress.playback_rate CHECK).
const (
	minPlaybackRate = 0.5
	maxPlaybackRate = 3.0
)

// Service implements the playback service of the API.
type Service struct {
	db    *store.DB
	read  *appq.Queries
	write *appq.Queries
	vis   *visibility.Reader
	log   *slog.Logger
	now   func() time.Time
	key   []byte     // HMAC key of the stream tokens
	tc    Transcoder // nil: no HLS, every title plays directly
	queue *jobs.Queue

	// grantRecheck is how often an open direct-play stream re-reads its playback session.
	grantRecheck time.Duration

	streamsMu sync.Mutex
	streams   map[string]map[*grantFile]struct{} // open direct-play streams per playback id

	rebuildMu  sync.Mutex
	rebuilding map[string]chan struct{} // HLS outputs being rebuilt, closed when done

	states stateRegistry // running and recently stopped playback sessions (state.go)

	subs       SubtitleConverter // WebVTT conversion; zero = no text subtitles
	cacheDir   string            // converted subtitles below <cacheDir>/subtitles; empty = uncached
	subMu      sync.Mutex
	subFlights map[string]*subtitleFlight // running conversions per playback id and track
	subSlots   chan struct{}              // maxSubtitleConversions slots
	starts     startLocks                 // stream counts of starts under a stream limit
	// Test hooks, nil outside tests: a request joins a running conversion (onSubtitleJoin); a
	// conversion finds every slot taken and starts to wait (onSubtitleSlotWait).
	onSubtitleJoin, onSubtitleSlotWait func()

	// activity is the writer of the activity log (WithActivity, concept 11); nil = none.
	activity func(ctx context.Context, e model.ActivityEvent)
	// deleting holds the titles a delete works on (WithDeleting, concept 20 P-8/P-9); nil: none.
	deleting *model.DeletingSet
	// activityMu guards activityDone; activityWG counts the start events still being written
	// (WaitActivity).
	activityMu   sync.Mutex
	activityDone bool
	activityWG   sync.WaitGroup

	// onProfileEnd hears every end of a profile's playback sessions (OnProfileEnd: the webradio
	// ends its listen sessions too); nil = none. Guarded by hookMu.
	hookMu       sync.Mutex
	onProfileEnd func(ctx context.Context, profileID int64, stoppedBy string) error
	// extraStreams counts the streams outside playback that count toward the stream limits
	// (OnExtraStreams: live TV, concept 31 section 14); nil = none. Guarded by hookMu.
	extraStreams func(profileID, accountID int64) (profile, account int)

	// chapterSince is the end (Unix ms) of the last time span whose ended playbacks the sweep
	// handed to the chapter images (sweepChapterImages); 0 before the first sweep.
	chapterSince atomic.Int64
}

// Option configures New.
type Option func(*Service)

// WithClock replaces the clock used for progress timestamps (tests).
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

// WithTokenKey sets the HMAC key of the stream tokens (secrets.Keyring.Derive("stream-token")).
// Without it New draws a random key, so tokens do not survive a restart.
func WithTokenKey(key []byte) Option {
	return func(s *Service) { s.key = key }
}

// WithTranscoder enables HLS playback (remux and transcode) through t.
func WithTranscoder(t Transcoder) Option {
	return func(s *Service) { s.tc = t }
}

// New returns the playback service; log is the redacting logger. Run sweeps ended playback
// sessions in the background.
func New(db *store.DB, log *slog.Logger, opts ...Option) *Service {
	s := &Service{
		db: db, read: appq.New(db.Read), write: appq.New(db.Write), vis: visibility.New(db, log), log: log, now: time.Now,
		grantRecheck: grantRecheckInterval, streams: map[string]map[*grantFile]struct{}{}, rebuilding: map[string]chan struct{}{},
		subFlights: map[string]*subtitleFlight{}, subSlots: make(chan struct{}, maxSubtitleConversions),
	}
	for _, o := range opts {
		o(s)
	}
	s.queue = jobs.NewQueue(db.Write, func() time.Time { return s.now() })
	if len(s.key) == 0 {
		s.key = make([]byte, macLength)
		_, _ = rand.Read(s.key) // crypto/rand.Read never fails
	}
	return s
}

// WithActivity sets the writer of the activity log (admin.RecordActivity, concept 11): starts,
// newly completed titles and the administration's stops are reported to it. fn logs its own
// errors, so a failed write never aborts the playback. Call it before the service is used.
func (s *Service) WithActivity(fn func(ctx context.Context, e model.ActivityEvent)) *Service {
	s.activity = fn
	return s
}

// WithDeleting sets the titles a delete of package library works on: a start of one of them
// answers model.ErrDeleting (409 deleting), so no playback begins between the delete's last check
// for running playbacks and its commit. Call it before the service is used.
func (s *Service) WithDeleting(d *model.DeletingSet) *Service {
	s.deleting = d
	return s
}

// recordStart reports a playback start to the activity log without waiting for the write, so the
// time to the first frame does not grow; the write outlives the request (context.WithoutCancel).
func (s *Service) recordStart(ctx context.Context, session model.Session, item model.ItemSummary) {
	if s.activity == nil {
		return
	}
	e := model.ActivityEvent{
		Kind: model.ActivityPlaybackStarted, At: s.now(), AccountID: session.Account.ID, ProfileID: session.Profile.ID,
		ItemID: item.ID, Subject: item.Title,
	}
	s.activityMu.Lock()
	defer s.activityMu.Unlock()
	if s.activityDone {
		return // shutting down: the database closes after WaitActivity
	}
	s.activityWG.Go(func() { s.activity(context.WithoutCancel(ctx), e) })
}

// WaitActivity waits until the start events being written are done, or until ctx ends, and drops
// every later one. The server calls it on shutdown before the database closes; each write is
// bounded by the writer itself (admin.RecordActivity, 5 s).
func (s *Service) WaitActivity(ctx context.Context) {
	s.activityMu.Lock()
	s.activityDone = true
	s.activityMu.Unlock()
	done := make(chan struct{})
	go func() {
		s.activityWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// recordStopped reports the administration's stop of playback sessions to the activity log, one
// event per session; by is admin (stopped on the streams page) or revoked (its device forgotten).
func (s *Service) recordStopped(ctx context.Context, by string, accountID, profileID int64, itemID string) {
	if s.activity == nil {
		return
	}
	s.activity(ctx, model.ActivityEvent{
		Kind: model.ActivityPlaybackStopped, AccountID: accountID, ProfileID: profileID, ItemID: itemID,
		Detail: model.ActivityDetail{By: by},
	})
}

// MimeType returns the media type of a file for the client's canPlayType check. MP4 files with
// H.264 video and AAC audio carry a codecs parameter.
//
// Simplification for M1a: the parameter names H.264 High profile level 3.1 and AAC-LC for every
// such file instead of the exact profile and level of the stream; the exact strings follow with
// the device capability profiles in M4.
//
// Audio files (M6): MP3 is audio/mpeg, M4A and M4B (and an MP4 without video) audio/mp4 (with
// AAC-LC as the codecs parameter), FLAC audio/flac, Ogg and Opus audio/ogg.
func MimeType(container, videoCodec, audioCodec string) string {
	base := fileType(container, videoCodec)
	switch {
	case base == "video/mp4" && strings.EqualFold(videoCodec, "h264") && strings.EqualFold(audioCodec, "aac"):
		return base + `; codecs="avc1.64001F, mp4a.40.2"`
	case base == "audio/mp4" && strings.EqualFold(audioCodec, "aac"):
		return base + `; codecs="mp4a.40.2"`
	}
	return base
}

// fileType is the media type of a file: containerType, with an MP4 without video as audio/mp4.
func fileType(container, videoCodec string) string {
	base := containerType(container)
	if base == "video/mp4" && videoCodec == "" && !strings.EqualFold(container, "m4v") {
		return "audio/mp4"
	}
	return base
}

func containerType(container string) string {
	switch strings.ToLower(container) {
	case "mp4", "m4v", "mov":
		return "video/mp4"
	case "m4a", "m4b":
		return "audio/mp4"
	case "mkv":
		return "video/x-matroska"
	case "webm":
		return "video/webm"
	case "mp3":
		return "audio/mpeg"
	case "flac":
		return "audio/flac"
	case "ogg", "opus", "oga":
		return "audio/ogg"
	default:
		return "application/octet-stream"
	}
}

// Open opens a media file of a visible title for direct play. The caller closes the file. A file
// that is marked missing or no longer exists on disk returns model.ErrNotFound.
func (s *Service) Open(ctx context.Context, profile model.Profile, itemID, mediaFileID string) (model.StreamSource, error) {
	loc, err := s.vis.MediaFile(ctx, visibility.Profile(profile), itemID, mediaFileID)
	if err != nil {
		return model.StreamSource{}, err
	}
	if !loc.File.Available {
		return model.StreamSource{}, model.ErrNotFound
	}
	root, err := paths.NewRoot(loc.RootPath)
	if err != nil {
		return model.StreamSource{}, err
	}
	dir, err := paths.Open(root)
	if err != nil {
		return model.StreamSource{}, notFoundIfMissing(err)
	}
	defer dir.Close() // files opened through the root stay usable after it is closed
	f, err := dir.Open(loc.RelPath)
	if err != nil {
		return model.StreamSource{}, notFoundIfMissing(err)
	}
	info, err := f.Stat()
	if err != nil {
		return model.StreamSource{}, errors.Join(fmt.Errorf("stat media file %s: %w", loc.File.ID, err), f.Close())
	}
	if info.IsDir() {
		return model.StreamSource{}, errors.Join(model.ErrNotFound, f.Close())
	}
	return model.StreamSource{
		File:      f,
		MediaType: fileType(loc.File.Container, loc.File.VideoCodec),
		Size:      info.Size(),
		ModTime:   info.ModTime(),
		Name:      loc.File.ID,
	}, nil
}

func notFoundIfMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return model.ErrNotFound
	}
	return err
}

// Completed reports whether a position completes a title: at or beyond 90 % of the duration. The
// rule applies to every event, so a later event before the 90 % mark reopens the title (AN-10).
func Completed(positionMs, durationMs int64) bool {
	return durationMs > 0 && positionMs*10 >= durationMs*9
}

// validate checks a progress event and returns nil or a *model.ValidationError.
func validate(ev model.ProgressEvent) error {
	var verr *model.ValidationError
	switch ev.State {
	case "playing", "paused", "ended":
	default:
		verr = verr.Add("state", "invalid_value")
	}
	if ev.PositionMs < 0 {
		verr = verr.Add("positionMs", "too_small")
	}
	if ev.DurationMs <= 0 {
		verr = verr.Add("durationMs", "too_small")
	}
	if ev.PlayedMs < 0 {
		verr = verr.Add("playedMs", "too_small")
	}
	if r := ev.PlaybackRate; r != nil && (*r < minPlaybackRate || *r > maxPlaybackRate) {
		verr = verr.Add("playbackRate", "out_of_range")
	}
	if ev.Seq < 0 {
		verr = verr.Add("seq", "too_small")
	}
	if len(ev.MediaFileID) > maxClientIDLength {
		verr = verr.Add("mediaFileId", "too_long")
	}
	if len(ev.DeviceID) > maxClientIDLength {
		verr = verr.Add("deviceId", "too_long")
	}
	if ev.PlaybackSessionID != "" && !playbackID.MatchString(ev.PlaybackSessionID) {
		verr = verr.Add("playbackSessionId", "invalid_value")
	}
	if verr != nil {
		return verr
	}
	return nil
}

// Report stores a progress event of a visible title and returns the merged progress. M1a merges
// by taking the latest event; offline merging follows in M5. Every event is stored, but a late one
// does not move the merged position (see late); an exact duplicate (same playback session, device,
// media file, seq, client time, position and state) is not stored again, and the played time counts at most the
// server time since the previous event of the playback (boundPlayed). An event that names its playback session records
// the position and the activity of that session (W-6). For a profile with a daily limit (K-5) the
// answer carries the watch time of today; once it is used up, every playback session of the
// profile is revoked (stopped_by limit) and the answer says 0 minutes remain.
func (s *Service) Report(ctx context.Context, profile model.Profile, itemID string, ev model.ProgressEvent) (model.Progress, error) {
	p, err := s.report(ctx, profile, itemID, ev)
	if err != nil {
		return model.Progress{}, err
	}
	if ev.PlaybackSessionID != "" {
		now := s.now()
		_, err := s.write.RecordPlaybackPosition(ctx, appq.RecordPlaybackPositionParams{
			ID: ev.PlaybackSessionID, ProfileID: profile.ID, PositionMs: sql.NullInt64{Int64: ev.PositionMs, Valid: true},
			Now: now.UnixMilli(), ExpiresAt: now.Add(SessionLifetime).UnixMilli(),
		})
		if err != nil {
			s.log.WarnContext(ctx, "record playback position", "playback_id", ev.PlaybackSessionID, "err", err)
		}
	}
	if p.WatchTime, err = s.checkWatchLimit(ctx, profile); err != nil {
		return model.Progress{}, err
	}
	return p, nil
}

// report validates and stores the event and merges the progress.
func (s *Service) report(ctx context.Context, profile model.Profile, itemID string, ev model.ProgressEvent) (model.Progress, error) {
	if err := validate(ev); err != nil {
		return model.Progress{}, err
	}
	item, err := s.vis.Summary(ctx, visibility.Profile(profile), itemID)
	if err != nil {
		return model.Progress{}, err
	}
	now := s.now()
	position := min(ev.PositionMs, ev.DurationMs)
	completed := Completed(position, ev.DurationMs)
	tx, err := s.db.Write.BeginTx(ctx, nil)
	if err != nil {
		return model.Progress{}, fmt.Errorf("begin progress: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := appq.New(tx)
	cur, err := q.GetProgress(ctx, appq.GetProgressParams{ProfileID: profile.ID, ItemID: itemID})
	hasCur := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.Progress{}, fmt.Errorf("get progress: %w", err)
	}
	merged := model.Progress{PositionMs: position, DurationMs: ev.DurationMs, Completed: completed, UpdatedAt: time.UnixMilli(now.UnixMilli()).UTC(),
		PlaybackRate: ev.PlaybackRate}
	if hasCur {
		merged = model.Progress{PositionMs: cur.PositionMs, DurationMs: cur.DurationMs, Completed: cur.Completed == 1, UpdatedAt: time.UnixMilli(cur.UpdatedAt).UTC(),
			WatchedAt: watchedAt(cur.WatchedAt), PlaybackRate: rateOf(cur.PlaybackRate)}
	}
	dup, err := q.CountDuplicateProgressEvents(ctx, appq.CountDuplicateProgressEventsParams{
		PlaybackSessionID: nullString(ev.PlaybackSessionID), Seq: ev.Seq, ProfileID: profile.ID, ItemID: itemID,
		DeviceID: nullString(ev.DeviceID), MediaFileID: nullString(ev.MediaFileID), ClientTime: ev.ClientTime.UnixMilli(),
		PositionMs: ev.PositionMs, State: ev.State,
	})
	if err != nil {
		return model.Progress{}, fmt.Errorf("check duplicate progress event: %w", err)
	}
	if dup > 0 {
		return merged, nil // stored already; the answer is the merged progress
	}
	isLate := false
	if hasCur {
		if isLate, err = late(ctx, q, profile.ID, itemID, ev, cur, now); err != nil {
			return model.Progress{}, err
		}
	}
	played, err := boundPlayed(ctx, q, profile.ID, itemID, ev, now)
	if err != nil {
		return model.Progress{}, err
	}
	err = q.InsertProgressEvent(ctx, appq.InsertProgressEventParams{
		ProfileID:         profile.ID,
		ItemID:            itemID,
		MediaFileID:       nullString(ev.MediaFileID),
		DeviceID:          nullString(ev.DeviceID),
		PlaybackSessionID: nullString(ev.PlaybackSessionID),
		PositionMs:        ev.PositionMs,
		DurationMs:        ev.DurationMs,
		PlayedMs:          played,
		Seq:               ev.Seq,
		State:             ev.State,
		ClientTime:        ev.ClientTime.UnixMilli(),
		ServerTime:        now.UnixMilli(),
	})
	if err != nil {
		return model.Progress{}, fmt.Errorf("insert progress event: %w", err)
	}
	// Concept 20 section 6.3: every accepted event that meets the 90 % rule finishes the title
	// (watched_at), also a late one that leaves the merged position alone.
	var finished sql.NullInt64
	if completed {
		finished = sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
	}
	if isLate {
		if finished.Valid {
			if err := q.MarkProgressWatched(ctx, appq.MarkProgressWatchedParams{ProfileID: profile.ID, ItemID: itemID, At: finished.Int64}); err != nil {
				return model.Progress{}, fmt.Errorf("mark progress watched: %w", err)
			}
			merged.WatchedAt = laterWatched(merged.WatchedAt, finished.Int64)
		}
		if err := tx.Commit(); err != nil {
			return model.Progress{}, fmt.Errorf("commit progress: %w", err)
		}
		return merged, nil
	}
	err = q.UpsertProgress(ctx, appq.UpsertProgressParams{
		ProfileID:    profile.ID,
		ItemID:       itemID,
		PositionMs:   position,
		DurationMs:   ev.DurationMs,
		Completed:    boolInt(completed),
		Now:          now.UnixMilli(),
		PlaybackRate: nullRate(ev.PlaybackRate),
		WatchedAt:    finished,
	})
	if err != nil {
		return model.Progress{}, fmt.Errorf("upsert progress: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return model.Progress{}, fmt.Errorf("commit progress: %w", err)
	}
	if completed && (!hasCur || cur.Completed == 0) && s.activity != nil {
		// The title counts as seen now (90 % rule) and did not before: once per transition.
		s.activity(ctx, model.ActivityEvent{
			Kind: model.ActivityPlaybackCompleted, At: now, AccountID: profile.AccountID, ProfileID: profile.ID,
			ItemID: item.ID, Subject: item.Title,
		})
	}
	rate := ev.PlaybackRate
	if rate == nil && hasCur {
		rate = rateOf(cur.PlaybackRate)
	}
	stored := merged.WatchedAt // the stored one; nil without a row
	if finished.Valid {
		stored = laterWatched(stored, finished.Int64)
	}
	return model.Progress{PositionMs: position, DurationMs: ev.DurationMs, Completed: completed, UpdatedAt: time.UnixMilli(now.UnixMilli()).UTC(),
		WatchedAt: stored, PlaybackRate: rate}, nil
}

// watchedAt is the time of a stored watched_at, nil when the title was never finished.
func watchedAt(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

// laterWatched is the later of a stored watched_at and the time at (Unix ms) of a finishing event,
// the rule of UpsertProgress and MarkProgressWatched.
func laterWatched(stored *time.Time, at int64) *time.Time {
	if stored != nil && stored.UnixMilli() >= at {
		return stored
	}
	return watchedAt(sql.NullInt64{Int64: at, Valid: true})
}

// nullRate is the playback_rate column of an event's speed; NULL keeps the stored one.
func nullRate(r *float64) sql.NullFloat64 {
	if r == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *r, Valid: true}
}

// rateOf is the stored speed of a progress row, nil when none was set.
func rateOf(r sql.NullFloat64) *float64 {
	if !r.Valid {
		return nil
	}
	v := r.Float64
	return &v
}

// playedSlack is the tolerance of boundPlayed on the server time between two events.
const playedSlack = 10 // percent

// boundPlayed returns the played time of ev the watch time counts (K-5): at most the server time
// since the previous event of the same playback (playback session, device and media file), or
// since the start of its playback session for the first event, plus playedSlack percent. A client
// cannot use up a daily limit with one event, and events that a retry delivers late count no more
// than the time that passed. An event without a reference (no previous event, no known playback
// session) counts as reported.
func boundPlayed(ctx context.Context, q *appq.Queries, profileID int64, itemID string, ev model.ProgressEvent, now time.Time) (int64, error) {
	last, err := q.GetLastPlaybackEventTime(ctx, appq.GetLastPlaybackEventTimeParams{
		PlaybackSessionID: nullString(ev.PlaybackSessionID), ProfileID: profileID, ItemID: itemID,
		DeviceID: nullString(ev.DeviceID), MediaFileID: nullString(ev.MediaFileID),
	})
	if err != nil {
		return 0, fmt.Errorf("get last progress event: %w", err)
	}
	if last == 0 && ev.PlaybackSessionID != "" {
		started, err := q.GetPlaybackSessionStart(ctx, appq.GetPlaybackSessionStartParams{ID: ev.PlaybackSessionID, ProfileID: profileID})
		switch {
		case err == nil:
			last = started
		case !errors.Is(err, sql.ErrNoRows):
			return 0, fmt.Errorf("get playback session start: %w", err)
		}
	}
	if last == 0 {
		return ev.PlayedMs, nil
	}
	elapsed := max(now.UnixMilli()-last, 0)
	return min(ev.PlayedMs, elapsed+elapsed*playedSlack/100), nil
}

// late reports whether ev must not replace the merged progress cur: the merged position is newer
// than the server time of ev, or ev belongs to a playback of the same device and media file whose
// stored newest event has a higher or equal seq at a client time not before that of ev (a request
// that overtook another). The client restarts seq with every playback, so a lower seq with a later
// client time is a new playback and counts. Events without a device id always count.
func late(ctx context.Context, q *appq.Queries, profileID int64, itemID string, ev model.ProgressEvent, cur appq.Progress, now time.Time) (bool, error) {
	if cur.UpdatedAt > now.UnixMilli() {
		return true, nil
	}
	if ev.DeviceID == "" {
		return false, nil
	}
	last, err := q.GetLatestDeviceProgressEvent(ctx, appq.GetLatestDeviceProgressEventParams{
		ProfileID: profileID, ItemID: itemID, DeviceID: nullString(ev.DeviceID), MediaFileID: nullString(ev.MediaFileID),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get latest progress event: %w", err)
	}
	return ev.Seq <= last.Seq && ev.ClientTime.UnixMilli() <= last.ClientTime, nil
}

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
