package playback

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/slouchcat/slouchcat/server/internal/auth"
	"github.com/slouchcat/slouchcat/server/internal/library"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/paths"
	"github.com/slouchcat/slouchcat/server/internal/store/appq"
	"github.com/slouchcat/slouchcat/server/internal/trackpick"
	"github.com/slouchcat/slouchcat/server/internal/transcode"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
)

// Playback sessions (plan 5.4): every started playback has a row in playback_sessions; its stream
// token authorises the Range endpoint (direct) or the HLS endpoints. Rows expire 12 h after the
// last token request and are revoked on stop and logout; the sweep (Run) stops what they left
// running. An ended row no longer authorises anything, but it stays for endedRetention (400 days):
// the usage statistics of the administration count the playback modes of a year from these rows
// (A-8, admin_stats.sql StatsPlaybackModes), and package auth keeps a browser session as long as a
// playback session refers to it (the foreign key would delete the rows with it).

const (
	// SessionLifetime is the sliding expiry of a playback session after its last token request.
	SessionLifetime = 12 * time.Hour
	// touchInterval limits how often token requests write last_activity_at/expires_at.
	touchInterval = time.Minute
	// sweepInterval is the period of the background sweep (Run).
	sweepInterval = time.Minute
	// endedRetention keeps revoked and expired rows before the sweep deletes them: longer than the
	// longest period of the statistics (365 days).
	endedRetention = 400 * 24 * time.Hour
	// endedSweepWindow is how long after its end the sweep still looks at a row to stop what it left
	// running (the sweep runs every minute; older rows left nothing behind).
	endedSweepWindow = 24 * time.Hour
)

// ErrNoKeyframes is returned by Transcoder.Start for a remux without a keyframe index; Start then
// transcodes instead.
var ErrNoKeyframes = errors.New("remux needs a keyframe index")

// HLSRequest is what a Transcoder needs to start the HLS output of a playback session.
type HLSRequest struct {
	ID        string          // playback session id (ULID), also the transcode session id
	Path      string          // absolute path of the media file, resolved through package paths
	Probe     transcode.Probe // stored ffprobe result
	Keyframes []time.Duration // keyframe index; nil only for transcode
	Decision  Decision        // ModeRemux or ModeTranscode
	// Resume is the resume position: the encoder starts at the segment that contains it. Without
	// a position (0) it starts at StartSegment.
	Resume       time.Duration
	StartSegment int
	// BurnInPath is the absolute path of a sidecar subtitle to burn in (resolved through package
	// paths); embedded subtitles are named by Decision.BurnStream.
	BurnInPath string
	// Parts are the absolute paths of the parts of a multi-part audiobook in order (resolved
	// through package paths); the output reads them as one timeline and Probe describes the whole
	// book (transcode.ConcatProbe). Nil for every other title.
	Parts []string
}

// HLSSession is a running HLS output.
type HLSSession interface {
	model.HLSStream
	// Touch marks activity (idle timer of the encoder).
	Touch()
}

// Transcoder produces HLS output (package transcode, adapted in transcoder.go; tests use a fake).
type Transcoder interface {
	// Backend names the encoder backend of transcodes: nvenc, qsv, vaapi or software.
	Backend() string
	// Capabilities describes the transcode host (backend, GPU tonemapping): Decide offers 2160p
	// from it, and the targets of the Transcoder carry the same values.
	Capabilities() transcode.Capabilities
	// Start admits and starts the output; it returns model.ErrTranscodeBusy when the budget stays
	// exhausted and ErrNoKeyframes for a remux without a keyframe index.
	Start(ctx context.Context, req HLSRequest) (HLSSession, error)
	// Get returns the output of a playback session while the transcoder still has it.
	Get(id string) (HLSSession, bool)
	// Stop ends the output and removes its files; unknown ids are ignored.
	Stop(id string)
}

// Start decides how the client plays a visible title, starts its HLS output if needed, records the
// playback session and returns the playback description with the token URL. mediaFileID may be
// empty for the primary file. The limits of the profile are checked here (plan 3.5): a used-up
// daily watch time answers model.WatchLimitError, a profile (or guest account) running its
// maximum of streams model.StreamLimitError. A start replaces the playback of the same browser
// session and title (a track, quality or version switch): that one ends before the limits are
// counted. The start position is req.PositionMs, else the profile's position unless the title was
// completed; the HLS output starts at its segment.
func (s *Service) Start(ctx context.Context, session model.Session, itemID string, req model.PlaybackRequest) (model.PlaybackInfo, error) {
	if err := validateRequest(req); err != nil {
		return model.PlaybackInfo{}, err
	}
	if !session.HasProfile() {
		return model.PlaybackInfo{}, model.ErrNotFound // a playback session always belongs to a profile
	}
	scope := visibility.Profile(session.Profile)
	item, err := s.vis.Summary(ctx, scope, itemID)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	// A delete is about to take the title (concept 20, O-13 the other way round).
	if s.deleting.Has(item.ID) {
		return model.PlaybackInfo{}, model.ErrDeleting
	}
	in, err := s.loadInput(ctx, scope, item, req.MediaFileID)
	if item.Kind == "podcast_episode" && errors.Is(err, model.ErrNotFound) {
		// An episode without a file of its own (a podcast folder, ADR 0015) streams through the
		// server from its enclosure (M6).
		return s.startEnclosure(ctx, session, item, req)
	}
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	loc, probe := in.loc, in.probe
	tracks, err := s.vis.Tracks(ctx, scope, item.ID, loc.File.ID)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	bookChapters, err := s.bookChapters(ctx, scope, item)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	dreq, err := trackRequest(req, tracks)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	audioTitle := item.Kind == "audiobook" || item.Kind == "podcast_episode"
	var choice trackpick.Context
	var seriesID string
	if !audioTitle {
		if choice, seriesID, err = s.trackContext(ctx, scope, session.Profile, item.ID); err != nil {
			return model.PlaybackInfo{}, err
		}
	}
	// The playback a switch replaces, read before it ends: rememberForSeries keeps only what differs.
	var replaced *appq.GetLastPlaybackTracksRow
	if req.RememberForSeries && seriesID != "" {
		row, err := s.read.GetLastPlaybackTracks(ctx, appq.GetLastPlaybackTracksParams{SessionID: session.ID, ItemID: item.ID})
		switch {
		case err == nil:
			replaced = &row
		case !errors.Is(err, sql.ErrNoRows):
			return model.PlaybackInfo{}, fmt.Errorf("get last playback tracks: %w", err)
		}
	}
	// Everything that can fail without side effects is read before the replaced playback ends and
	// the output starts.
	segments, err := s.vis.Segments(ctx, scope, item.ID)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	next, err := s.vis.NextEpisode(ctx, scope, item.ID)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	previous, err := s.vis.PreviousEpisode(ctx, scope, item.ID)
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	limits := session.Profile.Effective
	watch, slot, err := s.admit(ctx, session, item.ID, limits, s.now())
	if err != nil {
		return model.PlaybackInfo{}, err
	}
	defer slot.release()
	caps := normalizeCapabilities(req.Capabilities)
	dreq.Caps, dreq.Limits, dreq.Quality, dreq.MultiPart = caps, limits, req.Quality, in.multiPart()
	dreq.QualityCap, dreq.Host = req.QualityCap, s.host()

	file := in.file()
	file.MimeType = MimeType(file.Container, file.VideoCodec, file.AudioCodec)
	file.Bitrate, file.HDR = probeDetails(probe)
	src := newSource(file, probe, limits, caps, dreq.Host)
	audioReason, subtitleReason := chooseTracks(&dreq, req, tracks, choice, audioTitle, file, probe)
	d := Decide(file, probe, dreq)
	// The file's default track: what direct play without a probe and the fallback below play.
	played := defaultAudio(probe)
	if played < 0 {
		played = trackpick.FileDefault(tracks.Audio)
	}
	if d.Mode == ModeDirect && d.AudioStream < 0 {
		d.AudioStream = played
	}
	var hls *HLSRequest
	if d.Mode != ModeDirect && in.multiPart() && (s.tc == nil || probe == nil) {
		// One file of a book alone is not the book: without HLS (or before every part is probed)
		// it cannot play.
		s.log.WarnContext(ctx, "multi-part audiobook needs hls and probed parts", "item_id", item.ID,
			"transcoder", s.tc != nil, "probed", probe != nil)
		return model.PlaybackInfo{}, model.ErrNotFound
	}
	if d.Mode != ModeDirect {
		if s.tc == nil || probe == nil {
			s.log.InfoContext(ctx, "hls unavailable, falling back to direct play", "media_file_id", file.ID,
				"transcoder", s.tc != nil, "probed", probe != nil)
			d = directFallback(d, played)
		} else if hls, d, err = s.prepare(ctx, in, src, d); err != nil {
			return model.PlaybackInfo{}, err
		}
	}
	// Direct play without a probe and the fallback play the default audio track, the fallback drops a
	// burn-in: the reasons follow what plays. Subtitles the server chose follow the language of the
	// audio that plays, as text only (review step 9, m-2).
	if dreq.AudioStream >= 0 && d.AudioStream != dreq.AudioStream {
		audioReason = trackpick.AudioFile
		if d.Mode == ModeDirect && subtitleReason != trackpick.SubtitleRequest && !audioTitle {
			dreq.Subtitle, subtitleReason = serverSubtitle(tracks, d.AudioStream, req, choice, false)
			d.SubtitleTrack, d.SubtitleDelivery = 0, ""
			if dreq.Subtitle != nil && dreq.Subtitle.Text && dreq.Delivery != model.SubtitleBurn {
				d.SubtitleTrack, d.SubtitleDelivery = dreq.Subtitle.ID, model.SubtitleText
			}
		}
	}
	if dreq.Subtitle != nil && d.SubtitleTrack == 0 {
		subtitleReason = trackpick.SubtitleOff
		if dreq.Subtitle.Forced {
			subtitleReason = trackpick.SubtitleForcedBitmap
		}
	}
	// forced_bitmap_available says a transcode could burn the forced track in; without a transcoder
	// or a probe none can (review step 9, m-10).
	if subtitleReason == trackpick.SubtitleForcedBitmap && (s.tc == nil || probe == nil) {
		subtitleReason = trackpick.SubtitleOff
	}
	var resume int64
	switch p := item.Progress; {
	case req.PositionMs != nil:
		resume = *req.PositionMs
	case p != nil && !p.Completed && p.PositionMs > 0:
		resume = p.PositionMs
	}

	id := ulid.Make().String()
	if hls != nil {
		// The output starts before the row exists, so the row records the final decision (a remux
		// may turn into a transcode, a transcode may run one rung lower); a logout during the
		// admission wait is caught below.
		hls.ID = id
		hls.Resume = time.Duration(resume) * time.Millisecond
		if _, d, err = s.startHLS(ctx, hls, src); err != nil {
			return model.PlaybackInfo{}, err
		}
	}
	now := s.now()
	backend, hardware := "", false
	if d.Mode == ModeTranscode {
		backend = s.tc.Backend()
		hardware = backend != "" && backend != "software"
	}
	device, rowDevice := s.recordDevice(ctx, session, req, caps, now)
	capsJSON, err := json.Marshal(caps)
	if err != nil {
		return model.PlaybackInfo{}, fmt.Errorf("encode capabilities: %w", err)
	}
	// Registered before the row exists, so a stop right after the insert finds it (state.go).
	s.states.add(id, session.ID, now)
	err = slot.insert(ctx, func() error {
		return s.write.InsertPlaybackSession(ctx, appq.InsertPlaybackSessionParams{
			ID: id, SessionID: session.ID, AccountID: session.Account.ID, ProfileID: session.Profile.ID,
			ItemID: item.ID, MediaFileID: file.ID, DeviceID: nullString(rowDevice), Mode: d.Mode,
			Backend: nullString(backend), Reason: nullString(d.Reason), Quality: nullString(d.Quality),
			Width: nullPositive(d.Width), Height: nullPositive(d.Height), Bitrate: nullPositive(d.Bitrate),
			Hardware: boolInt(hardware), AudioTrack: sql.NullInt64{Int64: int64(d.AudioStream), Valid: d.AudioStream >= 0},
			SubtitleTrack: sql.NullInt64{Int64: d.SubtitleTrack, Valid: d.SubtitleTrack > 0}, SubtitleDelivery: nullString(d.SubtitleDelivery),
			Capabilities: sql.NullString{String: string(capsJSON), Valid: true}, PositionMs: sql.NullInt64{Int64: resume, Valid: true},
			Now: now.UnixMilli(), ExpiresAt: now.Add(SessionLifetime).UnixMilli(),
		})
	})
	if err != nil {
		s.states.remove(id)
		s.stopOutput(id)
		return model.PlaybackInfo{}, fmt.Errorf("insert playback session: %w", err)
	}
	if err := s.recheckDeleting(context.WithoutCancel(ctx), item.ID, id); err != nil {
		return model.PlaybackInfo{}, err
	}
	if hls != nil {
		// The browser session may have ended (logout) while the output waited for admission.
		if _, err := s.read.GetPlaybackSession(ctx, appq.GetPlaybackSessionParams{ID: id, Now: s.now().UnixMilli()}); err != nil {
			s.stopOutput(id)
			return model.PlaybackInfo{}, unauthenticatedOr(err, "recheck playback session")
		}
	}
	if limits.WatchLimitMinutes > 0 {
		if err := s.recheckWatchLimit(context.WithoutCancel(ctx), session.Profile.ID, limits.WatchLimitMinutes, id); err != nil {
			return model.PlaybackInfo{}, err
		}
	}

	s.recordStart(ctx, session, item)
	if req.RememberForSeries && seriesID != "" {
		s.rememberSeries(ctx, session.Profile.ID, seriesID, tracks, d, choice.Series, changedTracks(req, file.ID, replaced))
	}

	st := url.QueryEscape(SignToken(s.key, id, item.ID))
	mediaKind := model.MediaKindVideo
	if d.Audio || item.Kind == "audiobook" || item.Kind == "podcast_episode" {
		mediaKind = model.MediaKindAudio
	}
	if bookChapters == nil {
		bookChapters = transcode.Chapters(probe, item.Kind, file.DurationMs)
		s.withChapterImages(ctx, item, loc, bookChapters)
	}
	info := model.PlaybackInfo{
		MediaKind:         mediaKind,
		Parts:             in.playbackParts(),
		Mode:              ModeDirect,
		Item:              item,
		MediaFile:         file,
		StreamURL:         "/api/v1/items/" + url.PathEscape(item.ID) + "/stream?st=" + st,
		PlaybackSessionID: id,
		ResumePositionMs:  resume,
		Tracks:            tracks,
		Selection: model.TrackSelection{AudioTrack: d.AudioStream, SubtitleTrack: d.SubtitleTrack, SubtitleDelivery: d.SubtitleDelivery,
			AudioReason: audioReason, SubtitleReason: subtitleReason},
		Qualities:       QualityOptions(d, src, originalAvailable(d, file, probe, dreq), req.Quality),
		Chapters:        bookChapters,
		WatchTime:       watch,
		Device:          device,
		Segments:        segments,
		NextEpisode:     next,
		PreviousEpisode: previous,
	}
	if mediaKind == model.MediaKindVideo {
		// The preview tiles never fail a start: without them the seek bar shows the chapter image.
		// The job is queued after the session row exists, so a setting that does not store sees the
		// open playback (concept 18, 5.2).
		s.queueTrickplay(ctx, item, loc, resume, seriesID)
		if info.Trickplay, err = s.trickplayFor(ctx, item, loc, probe, in.kf); err != nil {
			s.log.WarnContext(ctx, "trickplay state", "media_file_id", file.ID, "err", err)
			info.Trickplay = nil
		}
	}
	if d.SubtitleDelivery == model.SubtitleText {
		info.SubtitleURL = fmt.Sprintf("/api/v1/playback/sessions/%s/subtitles/%d.vtt?st=%s", id, d.SubtitleTrack, st)
	}
	if hls != nil {
		info.Mode = "hls"
		info.StreamURL = "/api/v1/playback/sessions/" + id + "/master.m3u8?st=" + st
		info.Transcoding = &model.Transcoding{
			Mode: d.Mode, Backend: backend, Hardware: hardware, Quality: d.Quality, Width: d.Width, Height: d.Height,
			Bitrate: d.Bitrate, Tonemap: d.Tonemap, Reason: d.Reason,
		}
	}
	s.log.InfoContext(ctx, "playback started", "playback_id", id, "item_id", item.ID, "media_file_id", file.ID,
		"mode", d.Mode, "backend", backend, "reason", d.Reason, "quality", d.Quality, "audio_track", d.AudioStream,
		"subtitle_track", d.SubtitleTrack, "subtitle_delivery", d.SubtitleDelivery, "audio_reason", audioReason,
		"subtitle_reason", subtitleReason)
	return info, nil
}

// trackContext reads what the track choice needs besides the request (concept 13 11.3): the
// profile's preferences, the original language and the series of the title through package
// visibility, and the languages the profile remembered for that series (profile_series_tracks).
// seriesID is empty for anything but an episode.
func (s *Service) trackContext(ctx context.Context, scope visibility.Scope, profile model.Profile, itemID string) (trackpick.Context, string, error) {
	tc, err := s.vis.TrackContext(ctx, scope, itemID)
	if err != nil {
		return trackpick.Context{}, "", err
	}
	c := trackpick.Context{Prefs: profile.Prefs, OriginalLanguage: tc.OriginalLanguage}
	if tc.SeriesID == "" {
		return c, "", nil
	}
	row, err := s.read.GetSeriesTracks(ctx, appq.GetSeriesTracksParams{ProfileID: profile.ID, SeriesID: tc.SeriesID})
	switch {
	case err == nil:
		c.Series = trackpick.FromRow(row.AudioLanguage, row.SubtitleLanguage, row.SubtitleOff)
	case !errors.Is(err, sql.ErrNoRows):
		return trackpick.Context{}, "", fmt.Errorf("get series tracks: %w", err)
	}
	return c, tc.SeriesID, nil
}

// chooseTracks fills in the tracks the request leaves to the server (concept 13 11.3, package
// trackpick) and returns why each plays: a missing audioTrack takes the audio rule, a missing
// subtitleTrack without subtitleOff the subtitle rule. Audiobooks and podcast episodes play the
// file's default track without subtitles. A forced bitmap track is chosen only when the playback
// is transcoded without it anyway (F-11). Only subtitle tracks the requested delivery can show
// take part.
func chooseTracks(dreq *Request, req model.PlaybackRequest, tracks model.TrackList, c trackpick.Context, audioTitle bool,
	file model.MediaFile, probe *transcode.Probe,
) (audioReason, subtitleReason string) {
	audioReason = trackpick.AudioRequest
	switch {
	case req.AudioTrack != nil:
	case audioTitle:
		audioReason = trackpick.AudioFile
	default:
		decodes := func(codec string) bool { return slices.Contains(dreq.Caps.Audio, codec) }
		dreq.AudioStream, audioReason = trackpick.Audio(tracks.Audio, c, decodes)
	}
	switch {
	case req.SubtitleTrack > 0 || req.SubtitleOff:
		return audioReason, trackpick.SubtitleRequest
	case audioTitle:
		return audioReason, trackpick.SubtitleOff
	}
	sub, reason := serverSubtitle(tracks, dreq.AudioStream, req, c, false)
	if reason == trackpick.SubtitleForcedBitmap && Decide(file, probe, *dreq).Mode == ModeTranscode {
		sub, reason = serverSubtitle(tracks, dreq.AudioStream, req, c, true)
	}
	dreq.Subtitle = sub
	return audioReason, reason
}

// serverSubtitle applies the subtitle rule (trackpick.Subtitle) to the subtitle tracks the
// requested delivery can show, in the language of the audio track with the stream index.
func serverSubtitle(tracks model.TrackList, audioStream int, req model.PlaybackRequest, c trackpick.Context, transcoding bool) (*model.Track, string) {
	usable := slices.DeleteFunc(slices.Clone(tracks.Subtitles), func(t model.Track) bool { return !deliverable(t, req.SubtitleDelivery) })
	var language string
	if i := slices.IndexFunc(tracks.Audio, func(t model.Track) bool { return t.Index == audioStream }); i >= 0 {
		language = tracks.Audio[i].Language
	}
	return trackpick.Subtitle(usable, language, c, transcoding)
}

// deliverable reports whether a subtitle track can be shown with the delivery the request asks
// for: the checks trackRequest answers with not_text and not_burnable.
func deliverable(t model.Track, delivery string) bool {
	if delivery == model.SubtitleText && !t.Text {
		return false
	}
	return (delivery != model.SubtitleBurn && t.Text) || burnable(t)
}

// changed is what a start with rememberForSeries chose by hand: the parts of the request that
// differ from the playback it replaces.
type changed struct{ audio, subtitle bool }

// changedTracks compares the tracks a request names with the playback it replaces (the latest of
// the browser session and title, GetLastPlaybackTracks). A switch names both tracks (the client
// carries the running one over), so only the part that differs from the replaced playback counts
// as chosen by hand: a sound switch does not remember the subtitles, a subtitle switch not the
// sound (review step 9, M-1). Without a replaced playback of the same file (the first start of
// the title in this browser session, or another version, whose stream indexes and track ids
// cannot be compared) every part the request names counts: nothing says it was carried over.
//
// Limits (final review stage 2, G1-m2; the contract stays as it is): the replaced playback is the
// latest of the browser session, not of the tab. With two tabs of one browser session on the same
// title, a switch in one tab compares with the other tab's playback when that started later, so a
// carried-over part may count as chosen by hand (or a chosen one not). After a session change
// (logout and login, another device) there is no replaced playback: every part the request names
// counts, as on the first start.
func changedTracks(req model.PlaybackRequest, fileID string, replaced *appq.GetLastPlaybackTracksRow) changed {
	c := changed{audio: req.AudioTrack != nil, subtitle: req.SubtitleTrack > 0 || req.SubtitleOff}
	if replaced == nil || replaced.MediaFileID != fileID {
		return c
	}
	if c.audio && replaced.AudioTrack.Valid && replaced.AudioTrack.Int64 == int64(*req.AudioTrack) {
		c.audio = false
	}
	// No subtitle track in the row is "off", whether by hand or by the rule.
	if req.SubtitleOff && !replaced.SubtitleTrack.Valid ||
		req.SubtitleTrack > 0 && replaced.SubtitleTrack.Valid && replaced.SubtitleTrack.Int64 == req.SubtitleTrack {
		c.subtitle = false
	}
	return c
}

// rememberSeries keeps the languages of a choice by hand during an episode for its series
// (rememberForSeries, profile_series_tracks): the language of the audio track that plays when the
// request chose the audio, the subtitle language or "off" when it chose the subtitles (changed);
// the other part keeps what was remembered before. A track without language stores an empty
// language, which counts as none. A failed write does not fail the playback.
func (s *Service) rememberSeries(ctx context.Context, profileID int64, seriesID string, tracks model.TrackList, d Decision,
	before *trackpick.Remembered, chosen changed,
) {
	if !chosen.audio && !chosen.subtitle {
		return
	}
	r := trackpick.Remembered{}
	if before != nil {
		r = *before
	}
	if chosen.audio {
		r.AudioLanguage = ""
		if i := slices.IndexFunc(tracks.Audio, func(t model.Track) bool { return t.Index == d.AudioStream }); i >= 0 {
			r.AudioLanguage = trackpick.Normalize(tracks.Audio[i].Language)
		}
	}
	if chosen.subtitle {
		r.SubtitleLanguage, r.SubtitleOff = "", d.SubtitleTrack == 0
		if i := slices.IndexFunc(tracks.Subtitles, func(t model.Track) bool { return t.ID == d.SubtitleTrack }); i >= 0 {
			r.SubtitleLanguage = trackpick.Normalize(tracks.Subtitles[i].Language)
		}
	}
	err := s.write.UpsertSeriesTracks(context.WithoutCancel(ctx), appq.UpsertSeriesTracksParams{
		ProfileID: profileID, SeriesID: seriesID, AudioLanguage: r.AudioLanguage, SubtitleLanguage: r.SubtitleLanguage,
		SubtitleOff: boolInt(r.SubtitleOff), Now: s.now().UnixMilli(),
	})
	if err != nil {
		s.log.WarnContext(ctx, "remember series tracks", "series_id", seriesID, "err", err)
	}
}

// validateRequest checks the fields of a start request that need no lookup.
func validateRequest(req model.PlaybackRequest) error {
	var verr *model.ValidationError
	if len(req.DeviceID) > maxClientIDLength {
		verr = verr.Add("deviceId", "too_long")
	}
	// auto, original and every rung of the ladder (2160p included); an original or 2160p that the
	// file or the host cannot play runs as auto or 1080p (Decide), not as an error.
	if !validQuality(req.Quality) {
		verr = verr.Add("quality", "invalid_value")
	}
	// A remembered cap (V-17) is a rung below 2160p (contract QualityCap).
	if !validQualityCap(req.QualityCap) {
		verr = verr.Add("qualityCap", "invalid_value")
	}
	if req.SubtitleOff && req.SubtitleTrack != 0 {
		verr = verr.Add("subtitleOff", "not_allowed")
	}
	switch req.SubtitleDelivery {
	case "", model.SubtitleAuto, model.SubtitleText, model.SubtitleBurn:
	default:
		verr = verr.Add("subtitleDelivery", "invalid_value")
	}
	if req.AudioTrack != nil && *req.AudioTrack < 0 {
		verr = verr.Add("audioTrack", "too_small")
	}
	if req.SubtitleTrack < 0 {
		verr = verr.Add("subtitleTrack", "too_small")
	}
	if req.PositionMs != nil && *req.PositionMs < 0 {
		verr = verr.Add("positionMs", "too_small")
	}
	if verr != nil {
		return verr
	}
	return nil
}

// trackRequest checks the wanted tracks against the tracks of the file: audioTrack must be the
// stream index of one of its audio tracks, subtitleTrack the id of one of its subtitle tracks,
// a text delivery needs a text track and a burn-in a burnable track (422 unknown_track,
// not_text, not_burnable).
func trackRequest(req model.PlaybackRequest, tracks model.TrackList) (Request, error) {
	out := Request{AudioStream: -1, Delivery: req.SubtitleDelivery}
	var verr *model.ValidationError
	if req.AudioTrack != nil {
		i := slices.IndexFunc(tracks.Audio, func(t model.Track) bool { return t.Index == *req.AudioTrack })
		if i < 0 {
			verr = verr.Add("audioTrack", "unknown_track")
		} else {
			out.AudioStream = tracks.Audio[i].Index
		}
	}
	if req.SubtitleTrack > 0 {
		i := slices.IndexFunc(tracks.Subtitles, func(t model.Track) bool { return t.ID == req.SubtitleTrack })
		switch {
		case i < 0:
			verr = verr.Add("subtitleTrack", "unknown_track")
		case req.SubtitleDelivery == model.SubtitleText && !tracks.Subtitles[i].Text:
			verr = verr.Add("subtitleDelivery", "not_text")
		case (req.SubtitleDelivery == model.SubtitleBurn || !tracks.Subtitles[i].Text) && !burnable(tracks.Subtitles[i]):
			verr = verr.Add("subtitleDelivery", "not_burnable")
		default:
			out.Subtitle = &tracks.Subtitles[i]
		}
	}
	if verr != nil {
		return Request{}, verr
	}
	return out, nil
}

// burnable reports whether a transcode can burn the subtitle track in: text tracks through libass
// (embedded or sidecar), embedded PGS and DVD bitmaps as an overlay. A VobSub sidecar (.sub) and
// other image formats cannot.
func burnable(t model.Track) bool {
	return t.Text || (t.Source != "sidecar" && transcode.BitmapSubtitleCodec(t.Codec))
}

// directFallback is the decision when HLS is not possible (no transcoder, file not probed): direct
// play of the default audio track, whose stream index defAudio reports what plays (-1 without
// audio); a text subtitle stays, a burn-in is dropped.
func directFallback(d Decision, defAudio int) Decision {
	out := Decision{Mode: ModeDirect, AudioStream: defAudio, BurnStream: -1, Width: d.Width, Height: d.Height}
	if d.SubtitleDelivery == model.SubtitleText {
		out.SubtitleTrack, out.SubtitleDelivery = d.SubtitleTrack, d.SubtitleDelivery
	}
	return out
}

// source is what the fallbacks after Decide need about the file and the client: a remux whose
// keyframe index is missing and a transcode the budget lowers are decided again from it.
type source struct {
	file    model.MediaFile
	probe   *transcode.Probe
	w, h    int
	bitrate int // bit rate of the file in bit/s (file, else probe), 0 unknown
	limits  model.PlaybackLimits
	caps    model.PlaybackCapabilities
	uhd     bool // the 2160p rung is allowed (uhdAllowed on the transcode host)
}

func newSource(file model.MediaFile, probe *transcode.Probe, limits model.PlaybackLimits, caps model.PlaybackCapabilities,
	host transcode.Capabilities,
) source {
	src := source{file: file, probe: probe, w: file.Width, h: file.Height, bitrate: int(file.Bitrate), limits: limits, caps: caps}
	v := mainVideo(probe)
	if v != nil && v.Height > 0 {
		src.w, src.h = v.Width, v.Height
	}
	if src.bitrate == 0 && probe != nil {
		src.bitrate = int(probe.Format.BitRate)
	}
	src.uhd = uhdAllowed(host, v, limits, caps)
	return src
}

// transcode turns d into a transcode on its rung (a transcode) or on the highest rung the source
// and the limits allow up to 1080p (a remux, also of original: it then plays as auto, concept 13
// 11.5 (a)), tonemapped for HDR sources; the audio as hlsAudio decides it for a transcode.
func (src source) transcode(d Decision, reason string) Decision {
	audio := strings.ToLower(src.file.AudioCodec)
	if a := audioStream(src.probe, d.AudioStream); a != nil {
		audio = strings.ToLower(a.Codec)
	}
	from := max(sourceTop(src.h), autoTop)
	if i := rungIndex(d.Quality); i >= 0 {
		from = i
	}
	out := hlsAudio(audio, audioStream(src.probe, d.AudioStream), src.caps, src.limits, true)
	return transcodeOn(d, pickRung(from, src.limits, heightCap(src.caps, src.uhd), out.rate()), reason, isHDR(mainVideo(src.probe)), out, src.w, src.h, src.limits)
}

// startHLS starts the output of req. A remux the transcoder rejects for a missing keyframe index
// (a safety net behind prepare) is transcoded instead and the index job is queued at top priority.
// An exhausted budget lowers a transcode once (lowered: 2160p to 1080p, an SDR 1080p to 720p) when
// that costs less budget (plan 3.5, budget_lowered, cost on the transcode host); other HDR and
// 4K transcodes and lower rungs answer model.ErrTranscodeBusy at once. It returns the output
// and the decision that runs.
func (s *Service) startHLS(ctx context.Context, req *HLSRequest, src source) (HLSSession, Decision, error) {
	hs, err := s.tc.Start(ctx, *req)
	if errors.Is(err, ErrNoKeyframes) && req.Decision.Mode == ModeRemux {
		s.queueKeyframes(ctx, src.file.ID)
		req.Decision = src.transcode(req.Decision, ReasonKeyframesPending)
		req.Keyframes = nil
		hs, err = s.tc.Start(ctx, *req)
	}
	if errors.Is(err, model.ErrTranscodeBusy) {
		if low, ok := lowered(req.Decision, src.w, src.h, src.limits); ok && cheaper(*req, low, s.host()) {
			s.log.InfoContext(ctx, "transcode budget exhausted, trying one rung lower", "playback_id", req.ID,
				"from", req.Decision.Quality, "to", low.Quality)
			req.Decision = low
			hs, err = s.tc.Start(ctx, *req)
		}
	}
	return hs, req.Decision, err
}

// cheaper reports whether the decision low costs less transcode budget than the decision of req
// (transcode.Cost on the transcode host): a 4K source costs the same on every rung up to 1080p,
// so lowering it only waits again; 2160p (5) to 1080p saves.
func cheaper(req HLSRequest, low Decision, host transcode.Capabilities) bool {
	lowReq := req
	lowReq.Decision = low
	return transcode.Cost(hlsSource(lowReq), hlsTarget(lowReq, host)) < transcode.Cost(hlsSource(req), hlsTarget(req, host))
}

// keyframeIndex is the stored keyframe index of a media file: the encoded blob, its source
// (media_files.keyframes_source: empty while there is none yet, library.KeyframesNone when it is
// impossible) and when it was stored (Unix ms, 0 without).
type keyframeIndex struct {
	blob   []byte
	source string
	at     int64
}

// storedProbe reads the stored probe and keyframe index of a media file; probe is nil when the
// file is not probed yet or the JSON is unreadable.
func (s *Service) storedProbe(ctx context.Context, scope visibility.Scope, loc visibility.MediaFileLocation) (*transcode.Probe, keyframeIndex, error) {
	pf, err := s.vis.MediaFileProbe(ctx, scope, loc.ItemID, loc.File.ID)
	if err != nil {
		return nil, keyframeIndex{}, err
	}
	kf := keyframeIndex{blob: pf.Keyframes, source: pf.KeyframesSource, at: pf.KeyframesAt}
	if pf.Probe == "" {
		return nil, kf, nil
	}
	var p transcode.Probe
	if err := json.Unmarshal([]byte(pf.Probe), &p); err != nil {
		s.log.WarnContext(ctx, "stored probe unreadable", "media_file_id", loc.File.ID, "err", err)
		return nil, kf, nil
	}
	return &p, kf, nil
}

// probeDetails returns the container bit rate and the HDR format of the main video stream.
func probeDetails(p *transcode.Probe) (int64, string) {
	if p == nil {
		return 0, ""
	}
	hdr := ""
	if v := mainVideo(p); v != nil {
		hdr = v.HDRFormat()
	}
	return p.Format.BitRate, hdr
}

// sourcePath resolves the absolute path of a media file through package paths.
func sourcePath(loc visibility.MediaFileLocation) (string, error) {
	return rootPath(loc.RootPath, loc.RelPath, loc.File.ID)
}

// rootPath resolves rel below a library root through package paths.
func rootPath(rootDir, rel, what string) (string, error) {
	root, err := paths.NewRoot(rootDir)
	if err != nil {
		return "", err
	}
	abs, err := paths.Resolve(root, rel)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", what, err)
	}
	return abs, nil
}

// prepare resolves the source (and a sidecar subtitle to burn in) and, for a remux, the keyframe
// index of an HLS request. A remux without index is transcoded (ensureKeyframes).
func (s *Service) prepare(ctx context.Context, in input, src source, d Decision) (*HLSRequest, Decision, error) {
	loc := in.loc
	abs, err := sourcePath(loc)
	if err != nil {
		return nil, Decision{}, err
	}
	req := &HLSRequest{Path: abs, Probe: *src.probe, Decision: d}
	if in.multiPart() {
		for _, p := range in.parts {
			pabs, err := sourcePath(p)
			if err != nil {
				return nil, Decision{}, err
			}
			req.Parts = append(req.Parts, pabs)
		}
	}
	if d.SubtitleDelivery == model.SubtitleBurn && d.BurnSidecar != "" {
		if req.BurnInPath, err = rootPath(loc.RootPath, d.BurnSidecar, "sidecar subtitle"); err != nil {
			return nil, Decision{}, err
		}
	}
	if d.Mode == ModeRemux {
		var reason string
		if req.Keyframes, reason = s.ensureKeyframes(ctx, loc.File.ID, in.kf); req.Keyframes == nil {
			req.Decision = src.transcode(d, reason)
		}
	}
	return req, req.Decision, nil
}

// ensureKeyframes looks up the keyframe index of a media file for a remux; it never reads the file,
// so a start never waits for an index (concept 14, 2.3, I-4). A stored index is returned. Without
// one it returns nil with the reason of the transcode that plays instead: keyframes_pending, and
// the index job is queued at top priority (the next start remuxes), while there is none yet;
// keyframes_unavailable, and nothing is queued, when it is impossible for this file version or
// the stored one is unreadable.
func (s *Service) ensureKeyframes(ctx context.Context, fileID string, ix keyframeIndex) ([]time.Duration, string) {
	switch ix.source {
	case "":
		s.log.InfoContext(ctx, "keyframe index not ready, transcoding instead of remuxing", "media_file_id", fileID)
		s.queueKeyframes(ctx, fileID)
		return nil, ReasonKeyframesPending
	case library.KeyframesNone:
		return nil, ReasonKeyframesUnavailable
	}
	kf, err := library.DecodeKeyframes(ix.blob)
	if err != nil || len(kf) == 0 {
		s.log.WarnContext(ctx, "keyframe index unusable", "media_file_id", fileID, "source", ix.source, "err", err)
		return nil, ReasonKeyframesUnavailable
	}
	return kf, ""
}

// queueKeyframes queues the keyframe index job of a media file at top priority.
func (s *Service) queueKeyframes(ctx context.Context, fileID string) {
	if _, err := library.QueueKeyframesForPlayback(context.WithoutCancel(ctx), s.db.Read, s.queue, fileID, s.now()); err != nil {
		s.log.WarnContext(ctx, "queue keyframe index", "media_file_id", fileID, "err", err)
	}
}

// Authorize resolves a stream token to its playback session. A missing, malformed or forged token
// and a revoked or expired session (or browser session) return model.ErrUnauthenticated. The row
// is read by primary key on every request, so a revocation applies to the next request.
func (s *Service) Authorize(ctx context.Context, token string) (model.PlaybackGrant, error) {
	id, mac, ok := parseToken(token)
	if !ok {
		return model.PlaybackGrant{}, model.ErrUnauthenticated
	}
	now := s.now()
	row, err := s.read.GetPlaybackSession(ctx, appq.GetPlaybackSessionParams{ID: id, Now: now.UnixMilli()})
	if errors.Is(err, sql.ErrNoRows) {
		// A remux ended for a changed source keeps answering 409, so the player restarts it
		// (concept 14, 6.4); the token must still be the one of that playback.
		if item, ok := s.states.sourceChanged(id); ok && hmac.Equal(mac, tokenMAC(s.key, id, item)) {
			return model.PlaybackGrant{}, model.ErrPlaybackSourceChanged
		}
		return model.PlaybackGrant{}, model.ErrUnauthenticated
	}
	if err != nil {
		return model.PlaybackGrant{}, fmt.Errorf("get playback session: %w", err)
	}
	if !hmac.Equal(mac, tokenMAC(s.key, row.ID, row.ItemID)) {
		return model.PlaybackGrant{}, model.ErrUnauthenticated
	}
	acc, err := s.read.GetAccount(ctx, row.AccountID)
	if err != nil {
		return model.PlaybackGrant{}, unauthenticatedOr(err, "get account")
	}
	prof, err := s.read.GetProfile(ctx, row.ProfileID)
	if err != nil {
		return model.PlaybackGrant{}, unauthenticatedOr(err, "get profile")
	}
	if now.Sub(time.UnixMilli(row.LastActivityAt)) >= touchInterval {
		err := s.write.TouchPlaybackSession(ctx, appq.TouchPlaybackSessionParams{
			ID: row.ID, Now: now.UnixMilli(), ExpiresAt: now.Add(SessionLifetime).UnixMilli(),
		})
		if err != nil {
			// The session stays valid until its old expiry; a failed touch must not stop playback.
			s.log.WarnContext(ctx, "touch playback session", "playback_id", row.ID, "err", err)
		}
	}
	account := model.Account{ID: acc.ID, Email: acc.Email, Role: acc.Role, IsOwner: acc.IsOwner == 1,
		MaxRating: int(acc.MaxRating), AllLibraries: acc.AllLibraries == 1, Limits: auth.AccountLimits(acc)}
	limits := auth.ProfileLimits(prof)
	g := model.PlaybackGrant{
		ID: row.ID,
		Session: model.Session{
			ID:      row.SessionID,
			Account: account,
			Profile: model.Profile{
				ID: prof.ID, AccountID: prof.AccountID, Name: prof.Name, MaxRating: int(prof.MaxRating),
				Language: prof.Language, AllLibraries: prof.AllLibraries == 1, Accent: prof.Accent.String,
				HasPin: prof.PinHash.Valid, HasOfflinePin: prof.OfflinePin.Valid, IsPrimary: prof.IsDefault == 1,
				Limits: limits, Effective: limits.Cap(account.Limits),
			},
		},
		ItemID:      row.ItemID,
		MediaFileID: row.MediaFileID,
		Mode:        row.Mode,
	}
	if row.SubtitleDelivery.String == model.SubtitleText {
		g.SubtitleTrack = row.SubtitleTrack.Int64
	}
	return g, nil
}

// HLS returns the HLS output of a grant after checking that its title is still visible to the
// profile; a title that became invisible and a direct-play grant return model.ErrNotFound. When
// the transcoder no longer has the output (a server restart, or it was stopped as idle), it is
// rebuilt from the grant and starts at segment.
func (s *Service) HLS(ctx context.Context, g model.PlaybackGrant, segment int) (model.HLSStream, error) {
	if err := s.vis.Visible(ctx, visibility.Profile(g.Session.Profile), g.ItemID); err != nil {
		return nil, err
	}
	if g.Mode == ModeDirect || s.tc == nil {
		return nil, model.ErrNotFound
	}
	hs, ok := s.tc.Get(g.ID)
	if !ok {
		var err error
		if hs, err = s.rebuild(ctx, g, segment); err != nil {
			return nil, err
		}
	}
	hs.Touch()
	return hs, nil
}

// rebuild starts the output of a valid HLS grant again, one rebuild per playback at a time. The
// decision is made again from the recorded columns (M4 design 3.7): the reported capabilities,
// the quality rung, the audio track and the subtitle track with its delivery, under the limits of
// the recorded decision (recordedLimits); a recorded transcode stays a transcode on its rung. A
// recorded remux whose file changed since the start (sourceChanged) is not rebuilt: the playback
// session ends and the request answers model.ErrPlaybackSourceChanged (concept 14, 6.4).
func (s *Service) rebuild(ctx context.Context, g model.PlaybackGrant, segment int) (HLSSession, error) {
	for {
		s.rebuildMu.Lock()
		wait, busy := s.rebuilding[g.ID]
		if !busy {
			s.rebuilding[g.ID] = make(chan struct{})
			s.rebuildMu.Unlock()
			break
		}
		s.rebuildMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if hs, ok := s.tc.Get(g.ID); ok {
			return hs, nil
		}
	}
	defer func() {
		s.rebuildMu.Lock()
		close(s.rebuilding[g.ID])
		delete(s.rebuilding, g.ID)
		s.rebuildMu.Unlock()
	}()
	if hs, ok := s.tc.Get(g.ID); ok {
		return hs, nil
	}

	scope := visibility.Profile(g.Session.Profile)
	item, err := s.vis.Summary(ctx, scope, g.ItemID)
	if err != nil {
		return nil, err
	}
	in, err := s.loadInput(ctx, scope, item, g.MediaFileID)
	if err != nil {
		return nil, err
	}
	probe := in.probe
	if probe == nil {
		return nil, model.ErrNotFound
	}
	row, err := s.read.GetPlaybackSession(ctx, appq.GetPlaybackSessionParams{ID: g.ID, Now: s.now().UnixMilli()})
	if err != nil {
		return nil, s.endedOr(g.ID, err, "get playback session")
	}
	if row.Mode == ModeRemux && sourceChanged(in.kf, row.StartedAt) {
		return nil, s.endSourceChanged(ctx, row, in.kf)
	}
	src, d, err := s.recordedDecision(ctx, scope, in, probe, row, recordedLimits(row))
	if err != nil {
		return nil, err
	}
	req, _, err := s.prepare(ctx, in, src, d)
	if err != nil {
		return nil, err
	}
	req.ID = g.ID
	req.StartSegment = segment
	hs, _, err := s.startHLS(ctx, req, src)
	if err != nil {
		return nil, err
	}
	// The playback may have been stopped while the output waited for admission.
	if _, err := s.read.GetPlaybackSession(ctx, appq.GetPlaybackSessionParams{ID: g.ID, Now: s.now().UnixMilli()}); err != nil {
		s.stopOutput(g.ID)
		return nil, unauthenticatedOr(err, "recheck playback session")
	}
	s.log.InfoContext(ctx, "hls output rebuilt", "playback_id", g.ID, "mode", req.Decision.Mode, "segment", segment)
	return hs, nil
}

// sourceChanged reports whether the file of a remux that started at startedAt (Unix ms) changed
// since: its keyframe index is gone or impossible, or newer than the start. A stored index never
// changes per file version (concept 14, I-1), so either means another file than the segments of
// the client's playlist were cut from.
func sourceChanged(ix keyframeIndex, startedAt int64) bool {
	if ix.source == "" || ix.source == library.KeyframesNone || ix.at > startedAt {
		return true
	}
	kf, err := library.DecodeKeyframes(ix.blob)
	return err != nil || len(kf) == 0
}

// endedOr is the error of a rebuild whose playback session row is gone (err from
// GetPlaybackSession): model.ErrPlaybackSourceChanged when a request before ended it for a changed
// source (a request that waited for that rebuild), else as unauthenticatedOr.
func (s *Service) endedOr(id string, err error, what string) error {
	if _, ok := s.states.sourceChanged(id); ok && errors.Is(err, sql.ErrNoRows) {
		return model.ErrPlaybackSourceChanged
	}
	return unauthenticatedOr(err, what)
}

// endSourceChanged ends a remux playback whose file changed since its start (sourceChanged): the
// row is revoked without a stopped_by (the server, not a person, ended it), its streams, output
// and subtitles go, and the result is model.ErrPlaybackSourceChanged, so the client starts a new
// playback at its position. The cause is kept in memory only (stateRegistry.stopSourceChanged), so
// later requests of the playback answer the same instead of 401. A row another stop ended
// meanwhile keeps that stop.
func (s *Service) endSourceChanged(ctx context.Context, row appq.PlaybackSession, ix keyframeIndex) error {
	now := s.now()
	rows, err := s.write.StopPlaybackSession(ctx, appq.StopPlaybackSessionParams{
		ID: row.ID, Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("end playback session: %w", err)
	}
	if len(rows) == 0 {
		return model.ErrUnauthenticated
	}
	s.states.stopSourceChanged(row.ID, row.SessionID, row.ItemID, now)
	s.end(row.ID, "")
	s.log.InfoContext(ctx, "remux source changed since the start, playback ended", "playback_id", row.ID,
		"media_file_id", row.MediaFileID, "keyframes_source", ix.source, "keyframes_at", ix.at, "started_at", row.StartedAt)
	return model.ErrPlaybackSourceChanged
}

// recordedLimits are the limits a rebuild decides with. The recorded decision already obeyed the
// limits of its start, and the client holds the master playlist of that decision (rung, size,
// BANDWIDTH, CODECS), so the profile's current limits do not apply (a changed limit applies from
// the next start): no limits, except the bandwidth limit when it capped the recorded bit rate
// below that of its rung, rebuilt from the bit rate.
func recordedLimits(row appq.PlaybackSession) model.PlaybackLimits {
	if row.Mode != ModeTranscode || !row.Bitrate.Valid {
		return model.PlaybackLimits{}
	}
	i := rungIndex(row.Quality.String)
	if i < 0 || row.Bitrate.Int64 >= int64(ladder[i].Bitrate) {
		return model.PlaybackLimits{}
	}
	return model.PlaybackLimits{MaxBitrateKbps: int((row.Bitrate.Int64 + audioBitrate) / 1000)}
}

// recordedDecision decides an HLS playback again from its row: the stored capabilities (the
// defaults for a row without), quality (a rung, auto or original: a recorded original remux stays
// an original remux, concept 13 11.5 (d)), audio track and subtitle track with its delivery on the
// transcode host. A recorded transcode stays one; a decision that turns out direct (it cannot,
// with the same input) is transcoded, because the client fetches HLS.
func (s *Service) recordedDecision(ctx context.Context, scope visibility.Scope, in input, probe *transcode.Probe,
	row appq.PlaybackSession, limits model.PlaybackLimits,
) (source, Decision, error) {
	loc := in.loc
	var reported *model.PlaybackCapabilities
	if row.Capabilities.Valid {
		var c model.PlaybackCapabilities
		if err := json.Unmarshal([]byte(row.Capabilities.String), &c); err == nil {
			reported = &c
		}
	}
	caps := normalizeCapabilities(reported)
	req := Request{Caps: caps, Limits: limits, AudioStream: -1, Quality: row.Quality.String, Delivery: row.SubtitleDelivery.String,
		ForceTranscode: row.Mode == ModeTranscode, MultiPart: in.multiPart(), Host: s.host()}
	if row.AudioTrack.Valid {
		req.AudioStream = int(row.AudioTrack.Int64)
	}
	if row.SubtitleTrack.Valid {
		tracks, err := s.vis.Tracks(ctx, scope, loc.ItemID, loc.File.ID)
		if err != nil {
			return source{}, Decision{}, err
		}
		if i := slices.IndexFunc(tracks.Subtitles, func(t model.Track) bool { return t.ID == row.SubtitleTrack.Int64 }); i >= 0 {
			req.Subtitle = &tracks.Subtitles[i]
		}
	}
	file := in.file()
	src := newSource(file, probe, limits, caps, req.Host)
	d := Decide(file, probe, req)
	if d.Mode == ModeDirect {
		d = src.transcode(d, row.Reason.String)
	}
	if d.Mode == ModeTranscode && row.Mode == ModeTranscode && row.Reason.Valid {
		d.Reason = row.Reason.String // the forced rung reads as a manual one to Decide
	}
	return src, d, nil
}

// OpenGrant opens the media file of a direct-play grant for the Range endpoint; HLS grants and
// titles that are no longer visible return model.ErrNotFound. The returned file ends the stream
// when the playback session is revoked (see grantFile).
func (s *Service) OpenGrant(ctx context.Context, g model.PlaybackGrant) (model.StreamSource, error) {
	if g.Mode != ModeDirect {
		return model.StreamSource{}, model.ErrNotFound
	}
	src, err := s.Open(ctx, g.Session.Profile, g.ItemID, g.MediaFileID)
	if err != nil {
		return model.StreamSource{}, err
	}
	src.File = s.track(ctx, g, src.File)
	return src, nil
}

// recheckDeleting closes the gap between the check of Start and the new row (review N2): a delete
// that began meanwhile holds the title, and its check for running playbacks may have missed this
// one, so the new playback ends at once and the start answers model.ErrDeleting.
func (s *Service) recheckDeleting(ctx context.Context, itemID, id string) error {
	if !s.deleting.Has(itemID) {
		return nil
	}
	if _, err := s.write.StopPlaybackSession(ctx, appq.StopPlaybackSessionParams{
		ID: id, Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, StoppedBy: nullString(model.StoppedByAdmin),
	}); err != nil {
		return fmt.Errorf("stop playback session: %w", err)
	}
	s.end(id, model.StoppedByAdmin)
	return model.ErrDeleting
}

// Stop revokes a playback session of the browser session, ends its open streams and stops its HLS
// output. A playback session of another browser session, an unknown and an already ended one
// return model.ErrNotFound.
func (s *Service) Stop(ctx context.Context, session model.Session, id string) error {
	n, err := s.write.RevokePlaybackSession(ctx, appq.RevokePlaybackSessionParams{
		ID: id, SessionID: session.ID, Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("revoke playback session: %w", err)
	}
	if n == 0 {
		return model.ErrNotFound
	}
	s.end(id, model.StoppedByClient)
	return nil
}

// EndSession revokes every playback session of a browser session (logout), ends their open
// streams and stops their HLS output.
func (s *Service) EndSession(ctx context.Context, sessionID int64) error {
	ids, err := s.write.RevokePlaybackSessionsBySession(ctx, appq.RevokePlaybackSessionsBySessionParams{
		SessionID: sessionID, Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, StoppedBy: nullString(model.StoppedByLogout),
	})
	if err != nil {
		return fmt.Errorf("revoke playback sessions: %w", err)
	}
	for _, id := range ids {
		s.end(id, model.StoppedByLogout)
	}
	return nil
}

// EndAccount revokes every playback session of an account (guest revocation, K-7), ends their
// open streams and stops their HLS output. The browser sessions are revoked by the caller; the
// stream tokens answer 401 from the next request on either way.
func (s *Service) EndAccount(ctx context.Context, accountID int64) error {
	ids, err := s.write.RevokePlaybackSessionsByAccount(ctx, appq.RevokePlaybackSessionsByAccountParams{
		AccountID: accountID, Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, StoppedBy: nullString(model.StoppedByRevoked),
	})
	if err != nil {
		return fmt.Errorf("revoke playback sessions of account: %w", err)
	}
	for _, id := range ids {
		s.end(id, model.StoppedByRevoked)
	}
	s.cancelAccount(accountID) // streams whose row was revoked earlier or is not yet written
	return nil
}

// EndProfile revokes every playback session of a profile (profile deleted), ends their open
// streams and stops their HLS output.
func (s *Service) EndProfile(ctx context.Context, profileID int64) error {
	return s.endProfile(ctx, profileID, model.StoppedByRevoked)
}

// endProfile ends the playback of a profile; stoppedBy is revoked (profile deleted) or limit (K-5).
func (s *Service) endProfile(ctx context.Context, profileID int64, stoppedBy string) error {
	ids, err := s.write.RevokePlaybackSessionsByProfile(ctx, appq.RevokePlaybackSessionsByProfileParams{
		ProfileID: profileID, Now: sql.NullInt64{Int64: s.now().UnixMilli(), Valid: true}, StoppedBy: nullString(stoppedBy),
	})
	if err != nil {
		return fmt.Errorf("revoke playback sessions of profile: %w", err)
	}
	for _, id := range ids {
		s.end(id, stoppedBy)
	}
	s.cancelProfile(profileID)
	s.hookMu.Lock()
	hook := s.onProfileEnd
	s.hookMu.Unlock()
	if hook != nil {
		if err := hook(ctx, profileID, stoppedBy); err != nil {
			s.log.WarnContext(ctx, "profile end hook", "profile_id", profileID, "err", err)
		}
	}
	if l := s.liveTV(); l != nil {
		if err := l.EndProfile(ctx, profileID, stoppedBy); err != nil {
			s.log.WarnContext(ctx, "end live sessions of profile", "profile_id", profileID, "err", err)
		}
	}
	return nil
}

// OnProfileEnd sets the hook endProfile calls after it revoked a profile's playback sessions:
// at the watch limit (limit) and when the profile is deleted (revoked). A setter, not an option,
// because the webradio service is built after the playback service (build plan m-3).
func (s *Service) OnProfileEnd(f func(ctx context.Context, profileID int64, stoppedBy string) error) {
	s.hookMu.Lock()
	s.onProfileEnd = f
	s.hookMu.Unlock()
}

// end closes the open streams of an ended playback session, stops its HLS output, removes its
// cached subtitles and marks it stopped by stoppedBy (a model.StoppedBy value) for State. Every
// stop of a running playback session goes through here.
func (s *Service) end(id, stoppedBy string) {
	s.states.stop(id, stoppedBy, s.now())
	s.cancelStreams(id)
	s.stopOutput(id)
	s.removeSubtitles(id)
}

func (s *Service) stopOutput(id string) {
	if s.tc != nil {
		s.tc.Stop(id)
	}
}

// Run sweeps ended playback sessions every minute until ctx ends (started by the server next to
// the job workers, never inside a request).
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(sweepInterval)
	defer t.Stop()
	for {
		s.sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// sweep ends what revoked and expired playback sessions left behind, including those whose
// browser session ended (a client that never sent its stop, a revoked login): open streams and
// HLS output. It deletes rows that ended more than endedRetention ago. Before that it ends the
// playback of profiles whose daily watch time is used up (sweepWatchLimits, K-5), and afterwards it
// condenses the raw progress events older than ProgressRetention (sweepCondense, condense.go).
func (s *Service) sweep(ctx context.Context) {
	now := s.now()
	s.sweepWatchLimits(ctx, now)
	ids, err := s.read.ListEndedPlaybackSessions(ctx, appq.ListEndedPlaybackSessionsParams{
		Now: now.UnixMilli(), Since: now.Add(-endedSweepWindow).UnixMilli(),
	})
	if err != nil {
		s.log.WarnContext(ctx, "list ended playback sessions", "err", err)
	}
	for _, id := range ids {
		s.states.stop(id, "", now) // expired; a revoked one keeps the reason end gave it
		s.cancelStreams(id)
		s.removeSubtitles(id)
		if s.tc == nil {
			continue
		}
		if _, running := s.tc.Get(id); running {
			s.tc.Stop(id)
		}
	}
	s.states.prune(now)
	if _, err := s.write.DeleteExpiredPlaybackSessions(ctx, now.Add(-endedRetention).UnixMilli()); err != nil {
		s.log.WarnContext(ctx, "delete ended playback sessions", "err", err)
	}
	s.sweepChapterImages(ctx, now) // chapters.go: images of the files whose playback ended
	s.sweepTrickplay(ctx, now)     // trickplay.go: temporary preview sets without playback
	s.sweepCondense(ctx, now)      // condense.go: raw progress events older than 90 days (M10)
	s.sweepSubtitles(time.Now())   // file times are wall-clock times
}

func unauthenticatedOr(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrUnauthenticated
	}
	return fmt.Errorf("%s: %w", what, err)
}
