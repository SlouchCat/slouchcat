package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Live TV JSON operations of the viewers (concept 28 stage 1a, contract 1.46.0, ADR 0046): the
// channels, favourites, the channels watched last and the live sessions of the active profile,
// through the live service (Options.Live; nil answers 501). The service decides every right and
// every visibility (rule 12): without the right «Live-TV» it answers model.ErrNotFound, which is
// the same 404 as an unknown channel. No response carries an ItemRef or an address of a source.

// Page bounds of the channel list (contract listLiveChannels).
const (
	defaultLiveChannelPage = 100
	maxLiveChannelPage     = 200
	maxLiveChannelIDs      = 200
	maxLiveGroupFilter     = 50 // parameter group (contract 1.48.0)
)

// liveProblem answers a live operation's error: the live problems of 08 3.1 (liveProblemFor),
// everything else like serviceProblem.
type liveProblem struct{ serviceProblem }

func (s *server) liveProblem(ctx context.Context, err error) liveProblem {
	return liveProblem{s.problem(ctx, err)}
}

func (e liveProblem) visit(w http.ResponseWriter) error {
	e.p.mapLiveError(w, e.r, e.err)
	return nil
}

// mapLiveError writes the live problems (08 3.1) and hands every other error to mapError.
func (p problems) mapLiveError(w http.ResponseWriter, r *http.Request, err error) {
	var conflict *model.LiveConflictError
	var recConflict *model.LiveRecordingConflictError
	var ruleConflict *model.LiveRuleConflictError
	var tooFast *model.LiveTooFastError
	var capacity *model.LiveCapacityError
	switch {
	case errors.As(err, &ruleConflict): // stage 6: changed with updatedAt, rule_exists with ruleId
		body := problemBody(r, http.StatusConflict, "live_conflict", "The state of the rule does not allow this.", nil, nil)
		reason := ruleConflict.Reason
		body.Reason = &reason
		if ruleConflict.RuleID != "" {
			id := ruleConflict.RuleID
			body.RuleId = &id
		}
		if !ruleConflict.UpdatedAt.IsZero() {
			ext := map[string]int{"updatedAt": int(ruleConflict.UpdatedAt.UnixMilli())}
			body.Extensions = &ext
		}
		p.send(w, http.StatusConflict, body)
	case errors.As(err, &recConflict):
		body := problemBody(r, http.StatusConflict, "live_conflict", "The state of the recording does not allow this.", nil, nil)
		reason := recConflict.Reason
		body.Reason = &reason
		if recConflict.Reason == model.LiveConflictRecordingChanged {
			ext := map[string]int{"rev": recConflict.Rev}
			body.Extensions = &ext
		}
		p.send(w, http.StatusConflict, body)
	case errors.As(err, &conflict):
		body := problemBody(r, http.StatusConflict, "live_conflict", "The state of live TV does not allow this.", nil, nil)
		reason := conflict.Reason
		body.Reason = &reason
		switch conflict.Reason {
		case model.LiveConflictConfirmRunning, model.LiveConflictChanged:
			ext := map[string]int{"viewers": conflict.Viewers}
			body.Extensions = &ext
		case model.LiveConflictOrphansChanged: // stage 5: the number of orphan recording files now
			ext := map[string]int{"files": conflict.Files}
			body.Extensions = &ext
		}
		p.send(w, http.StatusConflict, body)
	case errors.Is(err, model.ErrLiveConflict):
		p.write(w, r, http.StatusConflict, "live_conflict", "The state of live TV does not allow this.")
	case errors.Is(err, model.ErrLiveSuperseded):
		p.write(w, r, http.StatusConflict, "live_superseded", "A newer tune of this session overtook this one.")
	case errors.Is(err, model.ErrLiveImportRunning):
		p.write(w, r, http.StatusConflict, "live_import_running", "An import of this source is running.")
	case errors.Is(err, model.ErrLiveSessionGone):
		p.write(w, r, http.StatusGone, "live_session_gone", "The live session ended; open a new one.")
	case errors.Is(err, model.ErrLiveTooFast):
		secs := 1
		if errors.As(err, &tooFast) {
			secs = max(1, int((tooFast.RetryAfter+time.Second-1)/time.Second))
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		p.write(w, r, http.StatusTooManyRequests, "live_too_fast", "Too many requests of this kind; wait and try again.")
	case errors.Is(err, model.ErrLiveNoEPG):
		p.write(w, r, http.StatusUnprocessableEntity, "live_no_epg", "The channel has no programme data.")
	case errors.Is(err, model.ErrLiveProgrammePast):
		p.write(w, r, http.StatusUnprocessableEntity, "live_programme_past", "The programme is over.")
	case errors.Is(err, model.ErrLiveEPGRebuilding):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "live_epg_rebuilding", "The programme data are being rebuilt; the channels keep playing.")
	case errors.Is(err, model.ErrLiveQuotaFull):
		p.write(w, r, http.StatusInsufficientStorage, "live_quota_full", "The recording quota of the account is used up.")
	case errors.Is(err, model.ErrLiveStorageFull):
		p.write(w, r, http.StatusInsufficientStorage, "live_storage_full", "The storage location for recordings is full.")
	case errors.Is(err, model.ErrLiveStorageUnavailable):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "live_storage_unavailable", "The storage location is not available.")
	case errors.Is(err, model.ErrLiveCapacity):
		ext := map[string]int{}
		if errors.As(err, &capacity) {
			ext["limit"] = capacity.Limit
		}
		w.Header().Set("Retry-After", "30")
		p.writeExtended(w, r, http.StatusServiceUnavailable, "live_capacity", "The server runs as much live TV as it may.", ext)
	default:
		p.mapError(w, r, err)
	}
}

// liveSession returns the session of a viewer operation, or model.ErrNotImplemented on a server
// without the live service (501).
func (s *server) liveSession(ctx context.Context) (model.Session, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return model.Session{}, errNoSession
	case s.opts.Live == nil:
		return model.Session{}, model.ErrNotImplemented
	}
	return session, nil
}

// liveLogo is the logo reference of a channel: the URL of getLiveChannelLogo in w256, with the
// content hash as v when a logo is stored.
func liveLogo(channelID int64, hash string) gen.LiveImageRef {
	u := fmt.Sprintf("%s/live/images/channel/%d/w256", BasePath, channelID)
	if hash == "" {
		return gen.LiveImageRef{Url: u}
	}
	return gen.LiveImageRef{Url: u + "?v=" + url.QueryEscape(hash), Hash: &hash}
}

func toLiveCategories(v []string) *[]gen.LiveCategory {
	if len(v) == 0 {
		return nil
	}
	out := make([]gen.LiveCategory, 0, len(v))
	for _, c := range v {
		out = append(out, gen.LiveCategory(c))
	}
	return &out
}

func fromLiveCategories(v *[]gen.LiveCategory) []string {
	if v == nil {
		return nil
	}
	out := make([]string, 0, len(*v))
	for _, c := range *v {
		out = append(out, string(c))
	}
	return out
}

func optTrue(b bool) *bool {
	if !b {
		return nil
	}
	return &b
}

// optIDs maps a list of ids that is absent as nil (a server without groups) and present, also
// empty, otherwise (contract 1.48.0 groupIds).
func optIDs(v []int64) *[]int64 {
	if v == nil {
		return nil
	}
	out := append([]int64{}, v...)
	return &out
}

func toLiveChannel(c model.LiveChannel) gen.LiveChannel {
	state := c.State
	if state == "" {
		state = string(gen.LiveChannelStateUnknown)
	}
	return gen.LiveChannel{Id: c.ID, Number: optPositive(c.Number), Name: c.Name, Country: optString(c.Country),
		Language: optString(c.Language), Categories: toLiveCategories(c.Categories), State: gen.LiveChannelState(state),
		NoAudio: optTrue(c.NoAudio), NoVideo: optTrue(c.NoVideo), Favorite: c.Favorite, Logo: liveLogo(c.ID, c.LogoHash),
		GroupIds: optIDs(c.GroupIDs), HasEpg: &c.HasEPG, Now: optLiveProgrammeBrief(c.Now), Next: optLiveProgrammeBrief(c.Next)}
}

func toLiveChannels(list []model.LiveChannel) []gen.LiveChannel {
	out := make([]gen.LiveChannel, 0, len(list))
	for _, c := range list {
		out = append(out, toLiveChannel(c))
	}
	return out
}

func toLiveFacetCounts(list []model.LiveFacetCount) []gen.LiveFacetCount {
	out := make([]gen.LiveFacetCount, 0, len(list))
	for _, c := range list {
		out = append(out, gen.LiveFacetCount{Value: c.Value, Count: c.Count})
	}
	return out
}

// toLiveGroupFacets maps the group facet (contract 1.48.0); nil leaves it out of the answer.
func toLiveGroupFacets(list []model.LiveGroupFacet) *[]gen.LiveGroupFacet {
	if list == nil {
		return nil
	}
	out := make([]gen.LiveGroupFacet, 0, len(list))
	for _, g := range list {
		out = append(out, gen.LiveGroupFacet{Id: g.ID, Name: g.Name, Count: g.Count})
	}
	return &out
}

// liveChannelQuery maps the filters of listLiveChannels and getLiveChannelFacets; group since
// contract 1.48.0.
func liveChannelQuery(q *string, country, language *[]string, category *[]gen.LiveCategory, favorites *bool, group *[]int64) model.LiveChannelQuery {
	return model.LiveChannelQuery{Q: deref(q), Countries: deref(country), Languages: deref(language),
		Categories: fromLiveCategories(category), Favorites: deref(favorites), Groups: deref(group)}
}

func toLiveTracks(list []model.LiveTrack) []gen.LiveTrack {
	out := make([]gen.LiveTrack, 0, len(list))
	for _, t := range list {
		out = append(out, gen.LiveTrack{Index: t.Index, Language: optString(t.Language), Codec: optString(t.Codec),
			Channels: optPositive(t.Channels), Label: optString(t.Label)})
	}
	return out
}

func toLiveStartError(code string) *gen.LiveStartError {
	if code == "" {
		return nil
	}
	return &gen.LiveStartError{Code: gen.LiveStartErrorCode(code)}
}

func toLiveStartingReason(r string) *gen.LiveStartingReason {
	if r == "" {
		return nil
	}
	out := gen.LiveStartingReason(r)
	return &out
}

// livePlaylistURL is the URL of getLivePlayMaster for a tune with the live token lt.
func livePlaylistURL(sessionID string, tune int, token string) string {
	return BasePath + "/live/play/" + url.PathEscape(sessionID) + "/" + strconv.Itoa(tune) + "/index.m3u8?lt=" + url.QueryEscape(token)
}

func toLiveSession(ls model.LiveSession) gen.LiveSession {
	qualities := make([]gen.LiveQuality, 0, len(ls.Qualities))
	for _, q := range ls.Qualities {
		qualities = append(qualities, gen.LiveQuality(q))
	}
	out := gen.LiveSession{Id: ls.ID, Kind: gen.LiveSessionKindLive, Tune: ls.Tune, PlaylistUrl: livePlaylistURL(ls.ID, ls.Tune, ls.Token),
		HeartbeatSeconds: gen.LiveSessionHeartbeatSeconds(ls.HeartbeatSeconds), State: gen.LiveSessionState(ls.State),
		StartingReason: toLiveStartingReason(ls.StartingReason), StartError: toLiveStartError(ls.StartError),
		Decision: gen.LiveDecision{Path: gen.LiveDecisionPath(ls.Decision.Path), Reason: optString(ls.Decision.Reason),
			Hardware: optTrue(ls.Decision.Hardware), CappedTo: optString(ls.Decision.CappedTo)},
		Tracks: gen.LiveSessionTracks{Audio: toLiveTracks(ls.Audio), Subtitles: toLiveTracks(ls.Subtitles), Qualities: qualities}}
	if ls.Decision.AudioOmitted != "" {
		a := gen.LiveDecisionAudioOmitted(ls.Decision.AudioOmitted)
		out.Decision.AudioOmitted = &a
	}
	if ls.StartPosition != 0 {
		p := float32(ls.StartPosition)
		out.StartPosition = &p
	}
	if ls.Channel != nil {
		c := toLiveChannel(*ls.Channel)
		out.Channel = &c
	}
	out.Timeshift, out.Actions = toLiveTimeshift(ls.Timeshift), toLiveSessionActions(ls.Actions)
	// Stage 5 (contract 1.52.0): the playback of a recording and the tracks a recording would not keep.
	if ls.Kind == model.LiveSessionKindRecording {
		out.Kind = gen.LiveSessionKindRecording
	}
	if ls.Recording != nil {
		r := toLiveRecordingBrief(*ls.Recording)
		out.Recording = &r
	}
	out.OutOfStreamTracks = toLiveOutOfStreamTracks(ls.OutOfStreamTracks)
	return out
}

// toLiveTimeshift maps the session buffer of a tune (stage 4, contract 1.51.0); nil stays absent
// (W-5: no timeshift).
func toLiveTimeshift(t *model.LiveTimeshift) *gen.LiveTimeshift {
	if t == nil {
		return nil
	}
	out := &gen.LiveTimeshift{Enabled: t.Enabled, WindowStart: optMs(t.WindowStart)}
	if !t.Enabled && t.Reason != "" {
		reason := gen.LiveTimeshiftReason(t.Reason)
		out.Reason = &reason
	}
	if t.MaxMinutes > 0 {
		m := gen.LiveTimeshiftMinutes(t.MaxMinutes)
		out.MaxMinutes = &m
	}
	return out
}

// toLiveSessionActions maps what the player may offer (stage 4); nil stays absent.
func toLiveSessionActions(a *model.LiveSessionActions) *gen.LiveSessionActions {
	if a == nil {
		return nil
	}
	return &gen.LiveSessionActions{Pause: &a.Pause, Record: &a.Record}
}

func toLiveHeartbeat(sessionID string, hb model.LiveHeartbeat) gen.LiveHeartbeat {
	out := gen.LiveHeartbeat{State: gen.LiveSessionState(hb.State), StartingReason: toLiveStartingReason(hb.StartingReason),
		StartError: toLiveStartError(hb.StartError), ExpiresInSeconds: hb.ExpiresInSeconds, LiveEdge: optMs(hb.LiveEdge),
		RetryInSeconds: optPositive(hb.RetryInSeconds), RemainingWatchMinutes: hb.RemainingWatchMinutes, WindowStart: optMs(hb.WindowStart)}
	if hb.Token != "" {
		u := livePlaylistURL(sessionID, hb.Tune, hb.Token)
		out.PlaylistUrl = &u
	}
	if len(hb.Notices) > 0 {
		notices := make([]gen.LiveHeartbeatNotices, 0, len(hb.Notices))
		for _, n := range hb.Notices {
			notices = append(notices, gen.LiveHeartbeatNotices(n))
		}
		out.Notices = &notices
	}
	return out
}

// fromLiveZapList maps the list a client switches through (stage 3); absent stays nil.
func fromLiveZapList(z *gen.LiveZapList) *model.LiveZapList {
	if z == nil {
		return nil
	}
	return &model.LiveZapList{Kind: string(z.Kind), GroupID: deref(z.GroupId)}
}

// liveServerTiming renders the partial times of a tune as the header Server-Timing (05 8.5):
// fixed names and milliseconds only (rule 10); nil without any, and for everybody but the main
// profile of an administrator, like the operations of the administration (ADR 0005, ADR 0014): the
// times tell whether somebody else receives the channel already (review of stage 3, S2).
func liveServerTiming(session model.Session, parts []model.LiveTiming) *string {
	if len(parts) == 0 || !session.IsAdmin() || !session.IsPrimary() {
		return nil
	}
	b := make([]byte, 0, 16*len(parts))
	for i, p := range parts {
		if i > 0 {
			b = append(b, ", "...)
		}
		b = append(b, p.Name...)
		b = append(b, ";dur="...)
		b = strconv.AppendFloat(b, float64(p.Duration.Microseconds())/1000, 'f', -1, 64)
	}
	v := string(b)
	return &v
}

func fromLiveOutput(o *gen.LiveOutputRequest) model.LiveOutput {
	if o == nil {
		return model.LiveOutput{}
	}
	out := model.LiveOutput{AudioTrack: o.AudioTrack, SubtitleTrack: o.SubtitleTrack}
	if o.Quality != nil {
		out.Quality = string(*o.Quality)
	}
	return out
}

func (s *server) GetLiveHome(ctx context.Context, _ gen.GetLiveHomeRequestObject) (gen.GetLiveHomeResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	h, err := s.opts.Live.Home(ctx, session)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.GetLiveHome200JSONResponse{Recent: toLiveChannels(h.Recent), Favorites: toLiveChannels(h.Favorites),
		EpgAvailable: &h.EPGAvailable}
	if h.EPGAvailable { // without programme data the rows of stage 2 are absent (contract 1.49.0)
		now, soon, genres := toLiveProgrammeCards(h.Now), toLiveProgrammeCards(h.Soon), toLiveGenreCounts(h.Genres)
		out.Now, out.Soon, out.Genres = &now, &soon, &genres
	}
	if c := h.Counts; c != nil { // stage 5: only with the right «Aufnahmen»
		out.Counts = &struct {
			RecordingsRunning int `json:"recordingsRunning"`
			Scheduled         int `json:"scheduled"`
			Warnings          int `json:"warnings"`
		}{RecordingsRunning: c.RecordingsRunning, Scheduled: c.Scheduled, Warnings: c.Warnings}
	}
	return out, nil
}

func (s *server) ListLiveChannels(ctx context.Context, req gen.ListLiveChannelsRequestObject) (gen.ListLiveChannelsResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveChannelPage, maxLiveChannelPage)
	if err == nil && len(deref(pr.Ids)) > maxLiveChannelIDs {
		err = (&model.ValidationError{}).Add("ids", "too_many")
	}
	if err == nil && len(deref(pr.Group)) > maxLiveGroupFilter {
		err = (&model.ValidationError{}).Add("group", "too_many")
	}
	if err != nil {
		// The right comes before the values (08 3.1, AK-L-346): without it the answer is the
		// same 404 as for every live operation, never a 422.
		if !session.LiveRights().TV {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	q := liveChannelQuery(pr.Q, pr.Country, pr.Language, pr.Category, pr.Favorites, pr.Group)
	q.IDs, q.Offset, q.Limit, q.Now = deref(pr.Ids), offset, limit, deref(pr.Now)
	if pr.Sort != nil {
		q.Sort = string(*pr.Sort)
	}
	page, err := s.opts.Live.ListChannels(ctx, session, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveChannels200JSONResponse{Items: toLiveChannels(page.Items), Total: page.Total, Offset: page.Offset}, nil
}

func (s *server) GetLiveChannelFacets(ctx context.Context, req gen.GetLiveChannelFacetsRequestObject) (gen.GetLiveChannelFacetsResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	if len(deref(pr.Group)) > maxLiveGroupFilter {
		// The right comes before the values, as in ListLiveChannels.
		err := error((&model.ValidationError{}).Add("group", "too_many"))
		if !session.LiveRights().TV {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	f, err := s.opts.Live.ChannelFacets(ctx, session, liveChannelQuery(pr.Q, pr.Country, pr.Language, pr.Category, pr.Favorites, pr.Group))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveChannelFacets200JSONResponse{Country: toLiveFacetCounts(f.Country), Language: toLiveFacetCounts(f.Language),
		Category: toLiveFacetCounts(f.Category), Group: toLiveGroupFacets(f.Group)}, nil
}

func (s *server) GetLiveChannel(ctx context.Context, req gen.GetLiveChannelRequestObject) (gen.GetLiveChannelResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.Live.Channel(ctx, session, req.ChannelId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveChannel200JSONResponse(toLiveChannel(c)), nil
}

func (s *server) ListLiveFavorites(ctx context.Context, _ gen.ListLiveFavoritesRequestObject) (gen.ListLiveFavoritesResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.Live.Favorites(ctx, session)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveFavorites200JSONResponse(toLiveChannels(list)), nil
}

func (s *server) SetLiveFavoriteOrder(ctx context.Context, req gen.SetLiveFavoriteOrderRequestObject) (gen.SetLiveFavoriteOrderResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.Live.SetFavoriteOrder(ctx, session, deref(req.Body).ChannelIds); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveFavoriteOrder204Response{}, nil
}

func (s *server) AddLiveFavorite(ctx context.Context, req gen.AddLiveFavoriteRequestObject) (gen.AddLiveFavoriteResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.Live.AddFavorite(ctx, session, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.AddLiveFavorite204Response{}, nil
}

func (s *server) RemoveLiveFavorite(ctx context.Context, req gen.RemoveLiveFavoriteRequestObject) (gen.RemoveLiveFavoriteResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.Live.RemoveFavorite(ctx, session, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.RemoveLiveFavorite204Response{}, nil
}

func (s *server) ListLiveRecentChannels(ctx context.Context, _ gen.ListLiveRecentChannelsRequestObject) (gen.ListLiveRecentChannelsResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.Live.Recent(ctx, session)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveRecentChannels200JSONResponse(toLiveChannels(list)), nil
}

func (s *server) ClearLiveRecentChannels(ctx context.Context, _ gen.ClearLiveRecentChannelsRequestObject) (gen.ClearLiveRecentChannelsResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.Live.ClearRecent(ctx, session); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ClearLiveRecentChannels204Response{}, nil
}

func (s *server) CreateLiveSession(ctx context.Context, req gen.CreateLiveSessionRequestObject) (gen.CreateLiveSessionResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	// Exactly one channel or one recording (stage 5, 08 3.4); both or neither is 422, after the
	// right «Live-TV» (08 3.1: without it the same 404 as for every live operation).
	if (b.ChannelId == nil) == (b.RecordingId == nil) {
		err := error((&model.ValidationError{}).Add("channelId", "one_of").Add("recordingId", "one_of"))
		if !session.LiveRights().TV {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	in := model.LiveSessionRequest{ChannelID: deref(b.ChannelId), RecordingID: deref(b.RecordingId),
		Capabilities: fromCapabilities(b.Capabilities), Output: fromLiveOutput(b.Output), ZapList: fromLiveZapList(b.ZapList)}
	if b.Capabilities != nil {
		in.InterlacedOK = deref(b.Capabilities.InterlacedOk)
	}
	ls, err := s.opts.Live.CreateSession(ctx, session, in)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CreateLiveSession201JSONResponse{Body: toLiveSession(ls),
		Headers: gen.CreateLiveSession201ResponseHeaders{ServerTiming: liveServerTiming(session, ls.Timing)}}, nil
}

func (s *server) TuneLiveSession(ctx context.Context, req gen.TuneLiveSessionRequestObject) (gen.TuneLiveSessionResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	in := model.LiveTuneRequest{ChannelID: b.ChannelId, Direction: model.LiveTuneDirect, ZapList: fromLiveZapList(b.ZapList)}
	if b.Direction != nil {
		in.Direction = string(*b.Direction)
	}
	ls, err := s.opts.Live.Tune(ctx, session, req.SessionId, in)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.TuneLiveSession200JSONResponse{Body: toLiveSession(ls),
		Headers: gen.TuneLiveSession200ResponseHeaders{ServerTiming: liveServerTiming(session, ls.Timing)}}, nil
}

func (s *server) HeartbeatLiveSession(ctx context.Context, req gen.HeartbeatLiveSessionRequestObject) (gen.HeartbeatLiveSessionResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	in := model.LiveHeartbeatRequest{Playing: b.Playing == nil || *b.Playing, ZapUIOpen: deref(b.ZapUiOpen)}
	if b.PositionDateTime != nil {
		in.PositionDateTime = time.UnixMilli(*b.PositionDateTime)
	}
	if b.PositionMs != nil { // stage 5: the position in a recording, for its progress
		pos := time.Duration(*b.PositionMs) * time.Millisecond
		in.Position = &pos
	}
	hb, err := s.opts.Live.Heartbeat(ctx, session, req.SessionId, in)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.HeartbeatLiveSession200JSONResponse(toLiveHeartbeat(req.SessionId, hb)), nil
}

func (s *server) SetLiveSessionOutput(ctx context.Context, req gen.SetLiveSessionOutputRequestObject) (gen.SetLiveSessionOutputResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	ls, err := s.opts.Live.SetOutput(ctx, session, req.SessionId, fromLiveOutput(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveSessionOutput200JSONResponse(toLiveSession(ls)), nil
}

// SeekLiveSession plays a live session from a time of its session buffer (stage 4, contract
// 1.51.0, «spiele ab Uhrzeit»); a server without the service answers 501.
func (s *server) SeekLiveSession(ctx context.Context, req gen.SeekLiveSessionRequestObject) (gen.SeekLiveSessionResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err == nil && s.opts.LiveSeek == nil {
		err = model.ErrNotImplemented
	}
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	ls, err := s.opts.LiveSeek.Seek(ctx, session, req.SessionId, time.UnixMilli(deref(req.Body).PositionDateTime))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SeekLiveSession200JSONResponse(toLiveSession(ls)), nil
}

func (s *server) EndLiveSession(ctx context.Context, req gen.EndLiveSessionRequestObject) (gen.EndLiveSessionResponseObject, error) {
	session, err := s.liveSession(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.Live.EndSession(ctx, session, req.SessionId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.EndLiveSession204Response{}, nil
}

func (e liveProblem) VisitGetLiveHomeResponse(w http.ResponseWriter) error      { return e.visit(w) }
func (e liveProblem) VisitListLiveChannelsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitGetLiveChannelFacetsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveChannelResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitListLiveFavoritesResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitSetLiveFavoriteOrderResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitAddLiveFavoriteResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitRemoveLiveFavoriteResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitListLiveRecentChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitClearLiveRecentChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitCreateLiveSessionResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitTuneLiveSessionResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitHeartbeatLiveSessionResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitSetLiveSessionOutputResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitEndLiveSessionResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitSeekLiveSessionResponse(w http.ResponseWriter) error { return e.visit(w) }
