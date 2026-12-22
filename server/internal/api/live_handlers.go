package api

import (
	"context"
	"errors"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Live TV of concept 31 package 1 (contract 1.58.0, ADR 0059): the channels of the active profile,
// the long MPEG-TS response of a channel and the sources of the administration, through the live
// service (Options.Live; nil answers 501 on the JSON operations and 404 on the stream). No response
// carries an ItemRef or an address.
//
// Packages 2 to 8 (contract 1.59.0): the routes of the HLS of the browser and of the channel logo,
// the JSON operations of viewers and of the administration, and the mapping of the errors of the
// live service (writeLive).

func (e serviceProblem) VisitListLiveChannelsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitListLiveSourcesResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitCreateLiveSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitUpdateLiveSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitDeleteLiveSourceResponse(w http.ResponseWriter) error { return e.visit(w) }

// ListLiveChannels lists the channels the active profile may watch.
func (s *server) ListLiveChannels(ctx context.Context, _ gen.ListLiveChannelsRequestObject) (gen.ListLiveChannelsResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.Live.ListChannels(ctx, requestFrom(ctx), session)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	// «Wird aufgenommen» (concept 32 section 9.3): the recording service says which programmes of
	// the account the profile may see marked; package live knows nothing of recordings.
	marks := s.recordingMarks(ctx, session)
	var from, until time.Time // the programmes shown, for the marks of the series rules
	for _, c := range list.Channels {
		for _, p := range []*model.LiveProgrammeBrief{c.Now, c.Next} {
			if p != nil {
				if from.IsZero() || p.Start.Before(from) {
					from = p.Start
				}
				if p.End.After(until) {
					until = p.End
				}
			}
		}
	}
	rules := s.ruleMarks(ctx, session, from, until)
	brief := func(channel int64, p *model.LiveProgrammeBrief) *gen.LiveProgrammeBrief {
		out := toLiveProgrammeBrief(p)
		if out != nil {
			key := recordingMarkKey{channel, p.Start.UnixMilli()}
			out.Recording, out.SeriesRule = marks[key], rules[key]
		}
		return out
	}
	// The service decides which groups a device sees (rule 12); the handler only maps them.
	out := gen.ListLiveChannels200JSONResponse{Channels: make([]gen.LiveChannel, 0, len(list.Channels)),
		Groups: make([]gen.LiveGroup, 0, len(list.Groups))}
	for _, c := range list.Channels {
		out.Channels = append(out.Channels, gen.LiveChannel{Id: c.ID, Name: c.Name, Number: c.Number, GroupIds: append([]int64{}, c.GroupIDs...),
			Scarce: c.Scarce, Unplayable: optUnplayable(c.Unplayable), LogoVersion: optString(c.LogoVersion),
			Now: brief(c.ID, c.Now), Next: brief(c.ID, c.Next), Favorite: c.Favorite})
	}
	for _, g := range list.Groups {
		out.Groups = append(out.Groups, gen.LiveGroup{Id: g.ID, Name: g.Name, ChannelIds: append([]int64{}, g.ChannelIDs...)})
	}
	return out, nil
}

// getLiveChannelStream serves getLiveChannelStream (CLAUDE.md rule 6). The service decides
// everything (rights, slots, limits) and writes the stream itself; a refusal before the first byte
// comes back as an error. Without the service every channel is unknown.
func (s *server) getLiveChannelStream(w http.ResponseWriter, r *http.Request) {
	session, found := sessionFrom(r.Context())
	if !found {
		s.p.internal(w, r, errNoSession)
		return
	}
	raw := chi.URLParam(r, "channelId")
	id, err := strconv.ParseInt(raw, 10, 64)
	if s.opts.Live == nil || err != nil || id < 1 || strconv.FormatInt(id, 10) != raw {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	if err := s.opts.Live.ServeStream(w, r, session, id); err != nil {
		s.p.mapError(w, r, err)
	}
}

func (s *server) ListLiveSources(ctx context.Context, _ gen.ListLiveSourcesRequestObject) (gen.ListLiveSourcesResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.Live.ListSources(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := make([]gen.LiveSource, 0, len(list))
	for _, src := range list {
		out = append(out, toLiveSource(src))
	}
	return gen.ListLiveSources200JSONResponse{Sources: out}, nil
}

func (s *server) CreateLiveSource(ctx context.Context, req gen.CreateLiveSourceRequestObject) (gen.CreateLiveSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	hint := string(deref(b.GuideHint))
	if hint != "" && (!b.GuideHint.Valid() || b.Address != nil || b.Xtream != nil) {
		return s.problem(ctx, (&model.ValidationError{}).Add("guideHint", "invalid_value")), nil
	}
	if hint == "" && (b.Address == nil) == (b.Xtream == nil) {
		return s.problem(ctx, (&model.ValidationError{}).Add("address", "required")), nil
	}
	name := b.Name
	in := model.LiveSourceInput{Name: &name, Address: b.Address, AsXtream: deref(b.AsXtream),
		Xtream: toLiveXtreamInput(b.Xtream), Slots: b.Slots, LockSeconds: b.LockSeconds, SharesSlotsWith: b.SharesSlotsWith,
		GuideTimezone: b.GuideTimezone, OnlyAtHome: b.OnlyAtHome, UserAgent: b.UserAgent, TakeMissing: b.Take == nil,
		Setup: deref(b.Setup), AllowLocal: deref(b.AllowLocal), GuideHint: hint}
	if b.Take != nil {
		switch *b.Take {
		case gen.LiveSourceTakeAll:
		case gen.LiveSourceTakeChoose:
			in.Choose = true
		default:
			return s.problem(ctx, (&model.ValidationError{}).Add("take", "invalid_value")), nil
		}
	}
	if session, ok := sessionFrom(ctx); ok {
		in.AccountID = session.Account.ID // decides the grant of allowLocal
	}
	src, err := s.opts.Live.CreateSource(ctx, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.CreateLiveSource201JSONResponse(toLiveSource(src)), nil
}

func (s *server) UpdateLiveSource(ctx context.Context, req gen.UpdateLiveSourceRequestObject) (gen.UpdateLiveSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	src, err := s.opts.Live.UpdateSource(ctx, req.SourceId, model.LiveSourceInput{Name: b.Name, Address: b.Address,
		Xtream: toLiveXtreamInput(b.Xtream), Slots: b.Slots, LockSeconds: b.LockSeconds, SharesSlotsWith: b.SharesSlotsWith,
		GuideTimezone: b.GuideTimezone, OnlyAtHome: b.OnlyAtHome, UserAgent: b.UserAgent})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveSource200JSONResponse(toLiveSource(src)), nil
}

func (s *server) DeleteLiveSource(ctx context.Context, req gen.DeleteLiveSourceRequestObject) (gen.DeleteLiveSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.DeleteSource(ctx, req.SourceId, req.Params.OnlySetup != nil && *req.Params.OnlySetup); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveSource204Response{}, nil
}

// toLiveSource maps a source; the problem class only travels with the state disturbed.
func toLiveSource(src model.LiveSource) gen.LiveSource {
	out := gen.LiveSource{Id: src.ID, Kind: gen.LiveSourceKind(src.Kind), Name: src.Name, Origin: src.Origin,
		ChannelId: optID(src.ChannelID), State: gen.LiveSourceState(src.State), CreatedAt: src.CreatedAt,
		Slots: src.Slots, SlotsInUse: src.SlotsInUse, LockSeconds: src.LockSeconds, SharesSlotsWith: optID(src.SharesSlotsWith),
		ChannelCount: src.ChannelCount, LastSync: toLiveSyncState(src.LastSync), GuideTimezone: optString(src.GuideTimezone),
		OnlyAtHome: src.OnlyAtHome, UserAgent: src.UserAgent, GuideHintSourceId: optID(src.GuideHintSourceID)}
	if src.Setup {
		out.Setup = &src.Setup
	}
	if src.GuideHint != "" {
		hint := gen.LiveGuideHint(src.GuideHint)
		out.GuideHint = &hint
	}
	if src.State == model.LiveStateDisturbed && src.Problem != "" {
		p := gen.LiveSourceProblem(src.Problem)
		out.Problem = &p
	}
	if o := src.Offer; o != nil {
		out.Offer = &gen.LiveSourceOffer{Total: o.Total, Offered: o.Offered, ChosenGroups: o.ChosenGroups, MarkedGroups: o.MarkedGroups,
			Singles: o.Singles, NewGroups: o.NewGroups, NewEntries: o.NewEntries}
		v := src.ListVersion
		out.ListVersion = &v
		out.SyncReport = toLiveSyncReport(src.SyncReport)
	}
	if x := src.Xtream; x != nil {
		out.Xtream = &gen.LiveXtreamState{Status: gen.LiveXtreamStateStatus(x.Status), Username: x.Username, ExpiresAt: optTime(x.ExpiresAt),
			MaxConnections: x.MaxConnections, ActiveConnections: x.ActiveConnections, HttpOnly: x.HTTPOnly, Server: optString(x.Server)}
	}
	return out
}

// toLiveXtreamInput maps the three fields of an Xtream login; the password stays a pointer.
func toLiveXtreamInput(x *gen.LiveXtreamInput) *model.LiveXtreamInput {
	if x == nil {
		return nil
	}
	return &model.LiveXtreamInput{Server: x.Server, Username: x.Username, Password: x.Password}
}

// Binary live routes (binaryRoutes; the HLS only for the app bearer, B.33 of the build plan).
const (
	liveHLSPlaylistPath    = "/live/channels/{channelId}/hls/index.m3u8"
	liveHLSInitPath        = "/live/channels/{channelId}/hls/init/{gen}"
	liveHLSSegmentPath     = "/live/channels/{channelId}/hls/seg/{n}"
	liveLogoPath           = "/live/channels/{channelId}/logo"
	adminLiveLogoPath      = "/admin/live/channels/{channelId}/logo"
	adminLiveEntryLogoPath = "/admin/live/entries/{entryId}/logo"
	// The two upload routes of a list from a file (largeBodies).
	liveSourceFilePath       = "/admin/live/sources/file"
	liveSourceUpdateFilePath = "/admin/live/sources/{sourceId}/file"
)

// MaxLiveListBodyBytes caps the upload of an M3U list: the list plus the multipart framing and the
// name (build plan B.19). A gzip list may unpack to more; the service stops at
// model.MaxLiveListBytes after unpacking.
const MaxLiveListBodyBytes = model.MaxLiveListBytes + 1<<20

// maxLiveNameBytes caps the name part of an upload (the contract allows 100 characters).
const maxLiveNameBytes = 400

func (e serviceProblem) VisitProbeLiveSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitCreateLiveSourceFileResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitUpdateLiveSourceFileResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitRefreshLiveSourceResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitDecideLiveGrantsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitListLiveGrantsResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e serviceProblem) VisitRevokeLiveGrantResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitGetLiveMulticastResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitEnableLiveMulticastCompanionResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitDisableLiveMulticastCompanionResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitUpdateLiveChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitUpdateLiveChannelResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSetLiveChannelEpgResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitCheckLiveChannelResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitListLiveGroupsResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e serviceProblem) VisitCreateLiveGroupResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitUpdateLiveGroupResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitDeleteLiveGroupResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitListLiveGroupChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitPlaceLiveGroupChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSetLiveGroupOrderResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveSettingsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitUpdateLiveSettingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitListLiveEpgResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e serviceProblem) VisitRefreshLiveEpgResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitRefreshLiveEpgSourceResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSearchLiveEpgChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveStatusResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e serviceProblem) VisitEndLiveViewerResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e serviceProblem) VisitGetLiveGuideResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e serviceProblem) VisitPutLiveFavoriteResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitDeleteLiveFavoriteResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

// writeLive maps the errors of the live service of contract 1.59.0; false leaves err to mapError.
func (p problems) writeLive(w http.ResponseWriter, r *http.Request, err error) bool {
	var busy *model.LiveSlotsBusyError
	var probe *model.LiveProbeError
	var field *model.LiveFieldError
	var refused *model.LivePauseUnavailableError
	var inUse *model.LiveQualityInUseError
	switch {
	case errors.As(err, &refused):
		p.writeLivePause(w, r, refused)
	case errors.As(err, &busy):
		body := problemBody(r, http.StatusConflict, "live_slots_busy",
			"No reception slot is free for this channel; watch a channel that is already received, or try again later.", nil, nil)
		channels := make([]gen.LiveChannelRef, 0, len(busy.Channels))
		for _, c := range busy.Channels {
			channels = append(channels, gen.LiveChannelRef{Id: c.ID, Name: c.Name})
		}
		body.Channels = &channels
		p.send(w, http.StatusConflict, body)
	case errors.Is(err, model.ErrLiveTooManyRequests):
		w.Header().Set("Retry-After", "1")
		p.write(w, r, http.StatusTooManyRequests, "live_too_many_requests", "Too many requests of this player; wait a moment.")
	case errors.Is(err, model.ErrLiveNotPlayable):
		p.write(w, r, http.StatusUnsupportedMediaType, "live_not_playable", "This channel cannot be played on this device.")
	case errors.Is(err, model.ErrLiveConversionsBusy):
		p.write(w, r, http.StatusConflict, "live_conversions_busy", "The server converts as many channels as it may; try again later.")
	case errors.As(err, &probe):
		status := http.StatusUnprocessableEntity
		if probe.Code == model.LiveProbeNotSyncable {
			status = http.StatusConflict
		}
		p.write(w, r, status, probe.Code, "")
	case errors.As(err, &field) && field.SourceID != 0:
		// keep_warm_exceeds_slots of a bulk change: the sentence names the source and its slots.
		body := problemBody(r, http.StatusUnprocessableEntity, field.Code, "", []gen.FieldError{{Field: field.Field, Code: field.Code}}, nil)
		ext := map[string]int{"sourceId": int(field.SourceID), "slots": field.Slots}
		body.Extensions = &ext
		p.send(w, http.StatusUnprocessableEntity, body)
	case errors.As(err, &field):
		p.writeProblem(w, r, http.StatusUnprocessableEntity, field.Code, "", []gen.FieldError{{Field: field.Field, Code: field.Code}}, nil)
	case errors.Is(err, model.ErrLiveNoSourceList):
		p.write(w, r, http.StatusConflict, "no_source_list", "This source has no channel list.")
	case errors.Is(err, model.ErrLiveListChanged):
		p.write(w, r, http.StatusConflict, "live_list_changed", "The channel list changed meanwhile; check the draft again.")
	case errors.Is(err, model.ErrLiveSetupDone):
		p.write(w, r, http.StatusConflict, "live_setup_done", "This source is set up already; it has no draft.")
	case errors.Is(err, model.ErrLiveSetupChanged):
		p.write(w, r, http.StatusConflict, "live_setup_changed", "The draft was stored elsewhere meanwhile; read it again.")
	case errors.As(err, &inUse):
		body := problemBody(r, http.StatusConflict, "live_quality_in_use", "This quality is a channel of its own already.", nil, nil)
		body.Channels = &[]gen.LiveChannelRef{{Id: inUse.Channel.ID, Name: inUse.Channel.Name}}
		p.send(w, http.StatusConflict, body)
	case errors.Is(err, model.ErrLiveSelectionChanged):
		p.write(w, r, http.StatusConflict, "live_selection_changed", "The matching channels changed meanwhile; check the selection again.")
	default:
		return false
	}
	return true
}

// livePathID reads a path parameter of a binary live route; false for anything but a canonical
// positive number.
func livePathID(r *http.Request, name string) (int64, bool) {
	raw := chi.URLParam(r, name)
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id >= 1 && strconv.FormatInt(id, 10) == raw
}

// liveBinary runs a binary live handler: the session, the channel and, through serve, the
// service, which decides everything else. Without the service every channel is unknown.
func (s *server) liveBinary(w http.ResponseWriter, r *http.Request, serve func(LiveService, model.Session, int64) error) {
	session, found := sessionFrom(r.Context())
	if !found {
		s.p.internal(w, r, errNoSession)
		return
	}
	id, ok := livePathID(r, "channelId")
	if s.opts.Live == nil || !ok {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	if err := serve(s.opts.Live, session, id); err != nil {
		s.p.mapError(w, r, err)
	}
}

func (s *server) getLiveHlsPlaylist(w http.ResponseWriter, r *http.Request) {
	s.liveBinary(w, r, func(l LiveService, session model.Session, id int64) error {
		return l.ServeHLSPlaylist(w, r, session, id)
	})
}

func (s *server) getLiveHlsInit(w http.ResponseWriter, r *http.Request) {
	gen, err := strconv.Atoi(chi.URLParam(r, "gen"))
	if err != nil || gen < 0 {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	s.liveBinary(w, r, func(l LiveService, session model.Session, id int64) error {
		return l.ServeHLSInit(w, r, session, id, gen)
	})
}

func (s *server) getLiveHlsSegment(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseInt(chi.URLParam(r, "n"), 10, 64)
	if err != nil || n < 0 {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	s.liveBinary(w, r, func(l LiveService, session model.Session, id int64) error {
		return l.ServeHLSSegment(w, r, session, id, n)
	})
}

func (s *server) getLiveChannelLogo(w http.ResponseWriter, r *http.Request) {
	s.liveBinary(w, r, func(l LiveService, session model.Session, id int64) error {
		return l.ServeLogo(w, r, session, id)
	})
}

func (s *server) getAdminLiveChannelLogo(w http.ResponseWriter, r *http.Request) {
	s.liveBinary(w, r, func(l LiveService, _ model.Session, id int64) error {
		return l.ServeAdminLogo(w, r, id)
	})
}

// getAdminLiveEntryLogo serves the logo of an entry of a channel list (concept 34); the service
// fetches it when it is not in the cache.
func (s *server) getAdminLiveEntryLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := livePathID(r, "entryId")
	if s.opts.Live == nil || !ok {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	if err := s.opts.Live.ServeEntryLogo(w, r, id); err != nil {
		s.p.mapError(w, r, err)
	}
}

// GetLiveGuide answers the programme guide of the active profile.
func (s *server) GetLiveGuide(ctx context.Context, req gen.GetLiveGuideRequestObject) (gen.GetLiveGuideResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	window := model.LiveGuideWindow{From: deref(req.Params.From), Hours: deref(req.Params.Hours)}
	guide, err := s.opts.Live.GuideAnswer(ctx, requestFrom(ctx), session, window)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	list := guide.Channels
	marks := s.recordingMarks(ctx, session) // «wird aufgenommen», filtered by the recording service
	var from, until time.Time               // the programmes shown, for the marks of the series rules
	for _, c := range list {
		for _, p := range c.Programmes {
			if from.IsZero() || p.Start.Before(from) {
				from = p.Start
			}
			if p.End.After(until) {
				until = p.End
			}
		}
	}
	rules := s.ruleMarks(ctx, session, from, until) // «Serie wird aufgenommen»
	out := gen.LiveGuide{Channels: make([]gen.LiveGuideChannel, 0, len(list))}
	if !guide.DataUntil.IsZero() {
		until := guide.DataUntil.UTC()
		out.DataUntil = &until
	}
	if len(guide.Gaps) > 0 {
		gaps := make([]gen.LiveGuideGap, 0, len(guide.Gaps))
		for _, g := range guide.Gaps {
			gaps = append(gaps, gen.LiveGuideGap{Start: g.Start.UTC(), End: g.End.UTC()})
		}
		out.Gaps = &gaps
	}
	for _, c := range list {
		programmes := make([]gen.LiveProgramme, 0, len(c.Programmes))
		for _, p := range c.Programmes {
			key := recordingMarkKey{c.ChannelID, p.Start.UnixMilli()}
			programmes = append(programmes, gen.LiveProgramme{Start: p.Start.UTC(), End: p.End.UTC(), Title: p.Title,
				Subtitle: optString(p.Subtitle), Description: optString(p.Description),
				Recording: marks[key], SeriesRule: rules[key]})
		}
		out.Channels = append(out.Channels, gen.LiveGuideChannel{Id: c.ChannelID, Programmes: programmes})
	}
	return gen.GetLiveGuide200JSONResponse(out), nil
}

func (s *server) PutLiveFavorite(ctx context.Context, req gen.PutLiveFavoriteRequestObject) (gen.PutLiveFavoriteResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.PutFavorite(ctx, requestFrom(ctx), session, req.ChannelId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.PutLiveFavorite204Response{}, nil
}

func (s *server) DeleteLiveFavorite(ctx context.Context, req gen.DeleteLiveFavoriteRequestObject) (gen.DeleteLiveFavoriteResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.DeleteFavorite(ctx, requestFrom(ctx), session, req.ChannelId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveFavorite204Response{}, nil
}

func (s *server) ProbeLiveSource(ctx context.Context, req gen.ProbeLiveSourceRequestObject) (gen.ProbeLiveSourceResponseObject, error) {
	session, _ := sessionFrom(ctx)
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil || req.Body.Address == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("address", "required")), nil
	}
	probe, err := s.opts.Live.Probe(ctx, session, *req.Body.Address)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LiveProbe{Kind: gen.LiveProbeKind(probe.Kind), Channels: probe.Channels}
	if probe.Groups != nil {
		groups := append([]string{}, probe.Groups...)
		out.Groups = &groups
	}
	if probe.GrantsNeeded != nil {
		out.GrantsNeeded = &gen.LiveProbeGrants{Multicast: probe.GrantsNeeded.Multicast, Local: probe.GrantsNeeded.Local}
	}
	if probe.XtreamUsername != "" {
		out.Xtream = &gen.LiveProbeXtream{Server: probe.XtreamServer, Username: probe.XtreamUsername}
	}
	out.MulticastChannels = probe.MulticastChannels
	if probe.LocalRead {
		out.LocalRead = &probe.LocalRead
	}
	return gen.ProbeLiveSource200JSONResponse(out), nil
}

// readLiveListUpload reads the parts of a list upload in order: name, force, take (package 14.4) and
// setup (concept 34) are collected, the file part goes to use as a stream without being buffered, later parts are
// ignored. A client therefore sends them before the file (the contract names the parts).
func readLiveListUpload(body *multipart.Reader, use func(model.LiveSourceFile) error) error {
	if body == nil {
		return (&model.ValidationError{}).Add("file", "required")
	}
	var in model.LiveSourceFile
	taken := false // a take part came; createLiveSourceFile refuses a list without one
	for {
		part, err := body.NextPart()
		if errors.Is(err, io.EOF) {
			return (&model.ValidationError{}).Add("file", "required")
		}
		if err != nil {
			return (&model.ValidationError{}).Add("file", "invalid_value")
		}
		switch part.FormName() {
		case "name", "force", "take", "setup":
			raw, err := io.ReadAll(io.LimitReader(part, maxLiveNameBytes+1))
			_ = part.Close()
			if err != nil || len(raw) > maxLiveNameBytes {
				return (&model.ValidationError{}).Add(part.FormName(), "invalid_value")
			}
			switch part.FormName() {
			case "name":
				name := string(raw)
				in.Name = &name
			case "take":
				switch gen.LiveSourceTake(raw) {
				case gen.LiveSourceTakeAll:
					in.Choose = false
				case gen.LiveSourceTakeChoose:
					in.Choose = true
				default:
					return (&model.ValidationError{}).Add("take", "invalid_value")
				}
				taken = true
			case "setup":
				in.Setup = string(raw) == "true"
			default:
				in.Force = string(raw) == "true"
			}
		case "file":
			in.File, in.TakeMissing = part, !taken
			err := use(in)
			_ = part.Close()
			return err
		default:
			_ = part.Close()
		}
	}
}

func (s *server) CreateLiveSourceFile(ctx context.Context, req gen.CreateLiveSourceFileRequestObject) (gen.CreateLiveSourceFileResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	var src model.LiveSource
	err := readLiveListUpload(req.Body, func(in model.LiveSourceFile) error {
		if in.Name == nil {
			return (&model.ValidationError{}).Add("name", "required")
		}
		var err error
		src, err = s.opts.Live.CreateSourceFile(ctx, in)
		return err
	})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.CreateLiveSourceFile201JSONResponse(toLiveSource(src)), nil
}

func (s *server) UpdateLiveSourceFile(ctx context.Context, req gen.UpdateLiveSourceFileRequestObject) (gen.UpdateLiveSourceFileResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	var res model.LiveSyncResult
	err := readLiveListUpload(req.Body, func(in model.LiveSourceFile) error {
		var err error
		res, err = s.opts.Live.UpdateSourceFile(ctx, req.SourceId, in)
		return err
	})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveSourceFile200JSONResponse(toLiveSyncResult(res)), nil
}

func (s *server) RefreshLiveSource(ctx context.Context, req gen.RefreshLiveSourceRequestObject) (gen.RefreshLiveSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	var force bool
	if req.Body != nil {
		force = deref(req.Body.Force)
	}
	res, err := s.opts.Live.RefreshSource(ctx, req.SourceId, force)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.RefreshLiveSource200JSONResponse(toLiveSyncResult(res)), nil
}

func (s *server) ListLiveGrants(ctx context.Context, _ gen.ListLiveGrantsRequestObject) (gen.ListLiveGrantsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	o, err := s.opts.Live.ListGrants(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LiveGrantOverview{Proposals: make([]gen.LiveGrantProposal, 0, len(o.Proposals)), Grants: make([]gen.LiveGrant, 0, len(o.Grants))}
	for _, p := range o.Proposals {
		items := make([]gen.LiveGrantTarget, 0, len(p.Items))
		for _, t := range p.Items {
			items = append(items, gen.LiveGrantTarget{Target: t.Target, Port: t.Port, Scheme: optString(t.Scheme), Path: optString(t.Path),
				SourceAddress: optString(t.SourceAddress), Channels: t.Channels})
		}
		row := gen.LiveGrantProposal{SourceId: p.SourceID, Kind: gen.LiveGrantKind(p.Kind), Summary: p.Summary,
			Count: p.Count, Interface: optString(p.Interface), Items: items}
		if p.Draft {
			row.Draft = &p.Draft
		}
		out.Proposals = append(out.Proposals, row)
	}
	for _, g := range o.Grants {
		out.Grants = append(out.Grants, gen.LiveGrant{Id: g.ID, SourceId: g.SourceID, Kind: gen.LiveGrantKind(g.Kind), State: gen.LiveGrantState(g.State),
			Target: g.Target, Port: g.Port, Scheme: optString(g.Scheme), Path: optString(g.Path), SourceAddress: optString(g.SourceAddress),
			Interface: optString(g.Interface), DecidedBy: optString(g.DecidedBy), DecidedAt: g.DecidedAt.UTC()})
	}
	return gen.ListLiveGrants200JSONResponse(out), nil
}

func (s *server) DecideLiveGrants(ctx context.Context, req gen.DecideLiveGrantsRequestObject) (gen.DecideLiveGrantsResponseObject, error) {
	session, _ := sessionFrom(ctx)
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	d := model.LiveGrantDecision{Kind: string(req.Body.Kind), Decision: string(req.Body.Decision), Interface: deref(req.Body.Interface)}
	if err := s.opts.Live.DecideGrants(ctx, session, req.SourceId, d); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DecideLiveGrants204Response{}, nil
}

func (s *server) RevokeLiveGrant(ctx context.Context, req gen.RevokeLiveGrantRequestObject) (gen.RevokeLiveGrantResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.RevokeGrant(ctx, req.GrantId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.RevokeLiveGrant204Response{}, nil
}

func (s *server) GetLiveMulticast(ctx context.Context, _ gen.GetLiveMulticastRequestObject) (gen.GetLiveMulticastResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	m, err := s.opts.Live.Multicast(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	c := s.opts.Admin.MulticastControl(ctx)
	out := gen.LiveMulticast{
		Companion: gen.LiveMulticastCompanionMissing, Interfaces: make([]gen.LiveMulticastInterface, 0, len(m.Interfaces)),
		Configured: gen.LiveMulticastConfigured(c.Configured),
		Switch: gen.LiveMulticastSwitch{
			State: gen.LiveMulticastSwitchState(c.Switch), Code: optString(c.Code), Message: optString(c.Message),
		},
	}
	if c.Order != nil {
		o := toLiveMulticastOrder(*c.Order)
		out.Order = &o
	}
	if m.Running {
		out.Companion = gen.LiveMulticastCompanionRunning
	}
	for _, i := range m.Interfaces {
		out.Interfaces = append(out.Interfaces, gen.LiveMulticastInterface{Name: i.Name, IsDefault: i.IsDefault})
	}
	return gen.GetLiveMulticast200JSONResponse(out), nil
}

// EnableLiveMulticastCompanion and DisableLiveMulticastCompanion ask the updater companion to switch
// the multicast companion (concept 33): 202 with the order, 409, 422 with the updater's code, 503.
func (s *server) EnableLiveMulticastCompanion(ctx context.Context, _ gen.EnableLiveMulticastCompanionRequestObject) (gen.EnableLiveMulticastCompanionResponseObject, error) {
	o, err := s.opts.Admin.SwitchMulticast(ctx, true)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.EnableLiveMulticastCompanion202JSONResponse(toLiveMulticastOrder(o)), nil
}

func (s *server) DisableLiveMulticastCompanion(ctx context.Context, _ gen.DisableLiveMulticastCompanionRequestObject) (gen.DisableLiveMulticastCompanionResponseObject, error) {
	o, err := s.opts.Admin.SwitchMulticast(ctx, false)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DisableLiveMulticastCompanion202JSONResponse(toLiveMulticastOrder(o)), nil
}

func toLiveMulticastOrder(o model.LiveMulticastOrder) gen.LiveMulticastOrder {
	return gen.LiveMulticastOrder{
		Direction: gen.LiveMulticastOrderDirection(o.Direction), Phase: gen.LiveMulticastOrderPhase(o.Phase),
		StartedAt: utc(o.StartedAt), FinishedAt: utc(o.FinishedAt), Code: optString(o.Code), Message: optString(o.Message),
	}
}

func (s *server) UpdateLiveChannels(ctx context.Context, req gen.UpdateLiveChannelsRequestObject) (gen.UpdateLiveChannelsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveChannelsInput{IDs: deref(b.Ids), Enabled: b.Enabled, KeepWarm: b.KeepWarm, AddGroupID: b.AddGroupId,
		AddGroupName: b.AddGroupName, RemoveGroupID: b.RemoveGroupId, NumberFrom: b.NumberFrom, TakeOut: b.TakeOut != nil && bool(*b.TakeOut),
		DryRun: deref(b.DryRun)}
	if b.Selection != nil {
		in.Selection = &model.LiveChannelSelection{Filter: toAdminChannelFilter(b.Selection.Filter), ExceptIDs: deref(b.Selection.ExceptIds),
			Expected: b.Selection.Expected}
	}
	if b.NumberOrder != nil {
		in.NumberOrder = string(*b.NumberOrder)
	}
	if b.Epg != nil {
		in.Epg = &model.LiveChannelsEpg{Mode: string(b.Epg.Mode), SourceID: deref(b.Epg.SourceId)}
	}
	res, err := s.opts.Live.UpdateChannels(ctx, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.UpdateLiveChannels200JSONResponse{Updated: res.Updated, GroupId: optID(res.GroupID), Removal: toLiveRemovalFacts(res.Removal),
		Suggested: res.Suggested}
	if in.TakeOut {
		skipped, dropped := res.Skipped, append([]string{}, res.GroupsDropped...)
		out.Skipped, out.GroupsDropped = &skipped, &dropped
	}
	if res.LoadQueued {
		out.LoadQueued = &res.LoadQueued
	}
	if res.Watching != nil {
		watching := toLiveRemovalViewers(res.Watching)
		out.Watching, out.WatchingCount = &watching, &res.WatchingCount
	}
	if n := res.Numbers; n != nil {
		plan := gen.LiveNumberPlan{First: make([]gen.LiveNumberItem, 0, len(n.First)), Skipped: n.Skipped, ExceedsMax: n.ExceedsMax}
		for _, it := range n.First {
			plan.First = append(plan.First, toLiveNumberItem(it))
		}
		if n.Last != nil {
			last := toLiveNumberItem(*n.Last)
			plan.Last = &last
		}
		out.Numbers = &plan
	}
	return out, nil
}

func toLiveNumberItem(it model.LiveNumberItem) gen.LiveNumberItem {
	out := gen.LiveNumberItem{ChannelId: it.ChannelID, Name: it.Name, Number: it.Number}
	if it.Before > 0 {
		before := it.Before
		out.Before = &before
	}
	return out
}

// toAdminChannelFilter maps the filter of the page «Sender»; the service checks the values.
func toAdminChannelFilter(f gen.LiveAdminChannelFilter) model.LiveAdminChannelFilter {
	out := model.LiveAdminChannelFilter{Q: deref(f.Q), SourceIDs: deref(f.SourceIds), SourceGroupIDs: deref(f.SourceGroupIds),
		GroupIDs: deref(f.GroupIds), KeepWarm: deref(f.KeepWarm), Backup: deref(f.Backup), Prefixes: deref(f.Prefixes),
		Qualities: enumStrings(deref(f.Qualities)), States: enumStrings(deref(f.States)), Guide: enumStrings(deref(f.Guide)),
		Logos: enumStrings(deref(f.Logos))}
	if f.AddedSince != nil {
		out.AddedSince = *f.AddedSince
	}
	out.WithoutList = deref(f.WithoutList)
	return out
}

// enumStrings converts a list of contract enum values to strings.
func enumStrings[T ~string](v []T) []string {
	if v == nil {
		return nil
	}
	out := make([]string, len(v))
	for i, x := range v {
		out[i] = string(x)
	}
	return out
}

func (s *server) UpdateLiveChannel(ctx context.Context, req gen.UpdateLiveChannelRequestObject) (gen.UpdateLiveChannelResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	c, err := s.opts.Live.UpdateChannel(ctx, req.ChannelId, model.LiveChannelInput{Name: b.Name, Number: b.Number, GroupIDs: b.GroupIds,
		Enabled: b.Enabled, KeepWarm: b.KeepWarm, EntryID: b.EntryId})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveChannel200JSONResponse(toLiveAdminChannel(c)), nil
}

func (s *server) SetLiveChannelEpg(ctx context.Context, req gen.SetLiveChannelEpgRequestObject) (gen.SetLiveChannelEpgResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	var m model.LiveEpgMapping
	if req.Body != nil {
		m = model.LiveEpgMapping{EpgSourceID: deref(req.Body.EpgSourceId), EpgChannelID: deref(req.Body.EpgChannelId)}
	}
	c, err := s.opts.Live.SetChannelEpg(ctx, req.ChannelId, m)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SetLiveChannelEpg200JSONResponse(toLiveAdminChannel(c)), nil
}

func (s *server) CheckLiveChannel(ctx context.Context, req gen.CheckLiveChannelRequestObject) (gen.CheckLiveChannelResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	c, err := s.opts.Live.CheckChannel(ctx, req.ChannelId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.CheckLiveChannel202JSONResponse(toLiveChannelCheck(c)), nil
}

func toLiveChannelCheck(c model.LiveChannelCheck) gen.LiveChannelCheck {
	out := gen.LiveChannelCheck{Id: c.ID, ChannelId: c.ChannelID, State: gen.LiveChannelCheckState(c.State), RequestedAt: c.RequestedAt.UTC()}
	if c.Problem != "" {
		p := gen.LiveSourceProblem(c.Problem)
		out.Problem = &p
	}
	if !c.FinishedAt.IsZero() {
		at := c.FinishedAt.UTC()
		out.FinishedAt = &at
	}
	return out
}

func (s *server) ListLiveGroups(ctx context.Context, _ gen.ListLiveGroupsRequestObject) (gen.ListLiveGroupsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	groups, err := s.opts.Live.ListGroups(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.ListLiveGroups200JSONResponse{Groups: make([]gen.LiveAdminGroup, 0, len(groups))}
	for _, g := range groups {
		out.Groups = append(out.Groups, toLiveAdminGroup(g))
	}
	return out, nil
}

func (s *server) CreateLiveGroup(ctx context.Context, req gen.CreateLiveGroupRequestObject) (gen.CreateLiveGroupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	g, err := s.opts.Live.CreateGroup(ctx, req.Body.Name)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.CreateLiveGroup201JSONResponse(toLiveAdminGroup(g)), nil
}

func (s *server) UpdateLiveGroup(ctx context.Context, req gen.UpdateLiveGroupRequestObject) (gen.UpdateLiveGroupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	g, err := s.opts.Live.UpdateGroup(ctx, req.GroupId, req.Body.Name, req.Body.Hidden)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveGroup200JSONResponse(toLiveAdminGroup(g)), nil
}

func (s *server) DeleteLiveGroup(ctx context.Context, req gen.DeleteLiveGroupRequestObject) (gen.DeleteLiveGroupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.DeleteGroup(ctx, req.GroupId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveGroup204Response{}, nil
}

func (s *server) SetLiveGroupOrder(ctx context.Context, req gen.SetLiveGroupOrderRequestObject) (gen.SetLiveGroupOrderResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	if err := s.opts.Live.SetGroupOrder(ctx, req.Body.GroupIds); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SetLiveGroupOrder204Response{}, nil
}

func (s *server) ListLiveGroupChannels(ctx context.Context, req gen.ListLiveGroupChannelsRequestObject) (gen.ListLiveGroupChannelsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.Live.ListGroupChannels(ctx, req.GroupId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LiveAdminChannelList{Channels: make([]gen.LiveAdminChannel, 0, len(list))}
	for _, c := range list {
		out.Channels = append(out.Channels, toLiveAdminChannel(c))
	}
	return gen.ListLiveGroupChannels200JSONResponse(out), nil
}

func (s *server) PlaceLiveGroupChannels(ctx context.Context, req gen.PlaceLiveGroupChannelsRequestObject) (gen.PlaceLiveGroupChannelsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	in := model.LiveGroupPlace{ChannelIDs: req.Body.ChannelIds}
	if req.Body.BeforeChannelId != nil {
		in.Before = *req.Body.BeforeChannelId
	}
	if req.Body.FromGroupId != nil {
		in.From = *req.Body.FromGroupId
	}
	if err := s.opts.Live.PlaceGroupChannels(ctx, req.GroupId, in); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.PlaceLiveGroupChannels204Response{}, nil
}

func toLiveAdminGroup(g model.LiveAdminGroup) gen.LiveAdminGroup {
	return gen.LiveAdminGroup{Id: g.ID, Name: g.Name, ChannelCount: g.ChannelCount, Hidden: g.Hidden,
		OriginSourceId: optID(g.OriginSourceID), RecreatedBy: g.RecreatedBy}
}

func (s *server) GetLiveSettings(ctx context.Context, _ gen.GetLiveSettingsRequestObject) (gen.GetLiveSettingsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	st, err := s.opts.Live.Settings(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetLiveSettings200JSONResponse(toLiveSettings(st)), nil
}

func (s *server) UpdateLiveSettings(ctx context.Context, req gen.UpdateLiveSettingsRequestObject) (gen.UpdateLiveSettingsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveSettingsInput{LingerSeconds: b.LingerSeconds, MaxWarm: b.MaxWarm,
		MaxConversions: b.MaxConversions, HomeNetworks: b.HomeNetworks, PauseMinutes: b.PauseMinutes, PauseBudgetGb: b.PauseBudgetGb}
	if b.Zapping != nil {
		z := string(*b.Zapping)
		in.Zapping = &z
	}
	st, err := s.opts.Live.UpdateSettings(ctx, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveSettings200JSONResponse(toLiveSettings(st)), nil
}

func (s *server) ListLiveEpg(ctx context.Context, _ gen.ListLiveEpgRequestObject) (gen.ListLiveEpgResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	o, err := s.opts.Live.ListEpg(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	c := o.Counts
	out := gen.LiveEpgOverview{Sources: make([]gen.LiveEpgSource, 0, len(o.Sources)), Suggestions: make([]gen.LiveEpgSuggestion, 0, len(o.Suggestions)),
		Counts: gen.LiveEpgCounts{Automatic: c.Automatic, ById: c.ByID, ByName: c.ByName, Manual: c.Manual, Suggested: c.Suggested,
			None: c.None, Stale: c.Stale, Loading: c.Loading}}
	for _, src := range o.Sources {
		out.Sources = append(out.Sources, gen.LiveEpgSource{Id: src.ID, Name: src.Name, DerivedFrom: optID(src.DerivedFrom),
			LastFetch: toLiveSyncState(src.LastFetch), Channels: src.Channels, Programmes: src.Programmes,
			Load: liveEpgLoad(src.Load), Progress: optShare(src.Progress)})
	}
	for _, sug := range o.Suggestions {
		candidates := make([]gen.LiveEpgCandidate, 0, len(sug.Candidates))
		for _, cand := range sug.Candidates {
			candidates = append(candidates, toLiveEpgCandidate(cand))
		}
		out.Suggestions = append(out.Suggestions, gen.LiveEpgSuggestion{ChannelId: sug.ChannelID, ChannelName: sug.ChannelName, Number: sug.Number,
			Candidates: candidates})
	}
	return gen.ListLiveEpg200JSONResponse(out), nil
}

func (s *server) SearchLiveEpgChannels(ctx context.Context, req gen.SearchLiveEpgChannelsRequestObject) (gen.SearchLiveEpgChannelsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	hits, err := s.opts.Live.SearchEpgChannels(ctx, req.Params.Q, deref(req.Params.SourceId), deref(req.Params.Limit))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LiveEpgChannelHits{Channels: make([]gen.LiveEpgChannelHit, 0, len(hits))}
	for _, h := range hits {
		out.Channels = append(out.Channels, gen.LiveEpgChannelHit{SourceId: h.SourceID, SourceName: h.SourceName, Id: h.ID, Name: h.Name,
			Now: toLiveProgrammeBrief(h.Now)})
	}
	return gen.SearchLiveEpgChannels200JSONResponse(out), nil
}

func (s *server) RefreshLiveEpg(ctx context.Context, _ gen.RefreshLiveEpgRequestObject) (gen.RefreshLiveEpgResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.RefreshEpg(ctx); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.RefreshLiveEpg202Response{}, nil
}

func (s *server) RefreshLiveEpgSource(ctx context.Context, req gen.RefreshLiveEpgSourceRequestObject) (gen.RefreshLiveEpgSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.RefreshEpgSource(ctx, req.SourceId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.RefreshLiveEpgSource202Response{}, nil
}

func (s *server) GetLiveStatus(ctx context.Context, _ gen.GetLiveStatusRequestObject) (gen.GetLiveStatusResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	st, err := s.opts.Live.Status(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LiveStatus{OpenGrants: st.OpenGrants, Sources: make([]gen.LiveStatusSource, 0, len(st.Sources)),
		Viewers: make([]gen.LiveViewer, 0, len(st.Viewers)), Warm: make([]gen.LiveWarmChannel, 0, len(st.Warm)),
		Problems: make([]gen.LiveStatusProblem, 0, len(st.Problems))}
	for _, src := range st.Sources {
		row := gen.LiveStatusSource{Id: src.ID, Name: src.Name, Kind: gen.LiveSourceKind(src.Kind), State: gen.LiveSourceState(src.State),
			Slots: src.Slots, SlotsInUse: src.SlotsInUse}
		if src.Notice != "" {
			n := gen.LiveStatusSourceNotice(src.Notice)
			row.Notice = &n
		}
		out.Sources = append(out.Sources, row)
	}
	for _, v := range st.Viewers {
		out.Viewers = append(out.Viewers, gen.LiveViewer{Id: v.ID, ChannelId: v.ChannelID, ChannelName: v.ChannelName, ProfileName: v.ProfileName,
			Device: optString(v.Device), Since: v.Since.UTC(), Form: gen.LiveViewerForm(v.Form), LogoVersion: optString(v.LogoVersion),
			Now: toLiveProgrammeBrief(v.Now), Paused: v.Paused, BehindSeconds: v.BehindSeconds})
	}
	for _, c := range st.Warm {
		out.Warm = append(out.Warm, gen.LiveWarmChannel{ChannelId: c.ChannelID, ChannelName: c.ChannelName, Reason: gen.LiveWarmChannelReason(c.Reason)})
	}
	for _, p := range st.Problems {
		out.Problems = append(out.Problems, gen.LiveStatusProblem{Kind: p.Kind, Since: p.Since.UTC(), SourceId: optID(p.SourceID),
			Channels: p.Channels, Detail: optString(p.Detail)})
	}
	checks := make([]gen.LiveChannelCheck, 0, len(st.Checks))
	for _, c := range st.Checks {
		checks = append(checks, toLiveChannelCheck(c))
	}
	out.Checks = &checks
	return gen.GetLiveStatus200JSONResponse(out), nil
}

func (s *server) EndLiveViewer(ctx context.Context, req gen.EndLiveViewerRequestObject) (gen.EndLiveViewerResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.EndViewer(ctx, req.ViewerId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.EndLiveViewer204Response{}, nil
}

func toLiveAdminChannel(c model.LiveAdminChannel) gen.LiveAdminChannel {
	out := gen.LiveAdminChannel{Id: c.ID, SourceId: c.SourceID, SourceName: c.SourceName, OwnName: optString(c.OwnName), Name: c.Name,
		Number: c.Number, GroupIds: append([]int64{}, c.GroupIDs...), Enabled: c.Enabled, GroupHidden: c.GroupHidden, KeepWarm: c.KeepWarm, EpgMode: gen.LiveEpgMode(c.EpgMode),
		EpgSourceId: optID(c.EpgSourceID), EpgChannelId: optString(c.EpgChannelID), GenerationsPerHour: c.GenerationsPerHour,
		EntriesWithoutIdr: c.EntriesWithoutIDR, Unplayable: optUnplayable(c.Unplayable), MissingSince: optTime(c.MissingSince)}
	if c.Formats != nil {
		formats := append([]string{}, c.Formats...)
		out.Formats = &formats
	}
	out.AddedAt, out.Logo = c.AddedAt.UTC(), gen.LiveAdminChannelLogo(c.Logo)
	if c.HasSourceGroup {
		title, chosen := c.SourceGroupTitle, c.SourceGroupChosen
		out.SourceGroupTitle, out.SourceGroupChosen = &title, &chosen
	}
	out.EntryId = optID(c.EntryID)
	if c.Qualities != nil {
		qualities := toLiveEntryQualities(c.Qualities)
		out.Qualities = &qualities
	}
	return out
}

func toLiveSettings(st model.LiveSettings) gen.LiveSettings {
	return gen.LiveSettings{LingerSeconds: st.LingerSeconds, MaxWarm: st.MaxWarm, MaxConversions: st.MaxConversions,
		HomeNetworks: append([]string{}, st.HomeNetworks...), Zapping: gen.LiveZapping(st.Zapping),
		PauseMinutes: st.PauseMinutes, PauseBudgetGb: st.PauseBudgetGb, PauseStore: toLivePauseStore(st.PauseStore)}
}

func toLiveSyncResult(r model.LiveSyncResult) gen.LiveSyncResult {
	out := gen.LiveSyncResult{Added: r.Added, Changed: r.Changed, Missing: r.Missing, Report: toLiveSyncReport(r.Report)}
	if r.Refused != "" {
		refused := gen.LiveSyncResultRefused(r.Refused)
		out.Refused = &refused
	}
	return out
}

func toLiveSyncState(st *model.LiveSyncState) *gen.LiveSyncState {
	if st == nil {
		return nil
	}
	out := &gen.LiveSyncState{At: st.At.UTC(), Result: gen.LiveSyncStateResult(st.Result)}
	if st.Problem != "" {
		p := gen.LiveGuideProblem(st.Problem)
		out.Problem = &p
	}
	return out
}

func toLiveProgrammeBrief(p *model.LiveProgrammeBrief) *gen.LiveProgrammeBrief {
	if p == nil {
		return nil
	}
	return &gen.LiveProgrammeBrief{Title: p.Title, Start: p.Start.UTC(), End: p.End.UTC()}
}

func optUnplayable(reason string) *gen.LiveUnplayable {
	if reason == "" {
		return nil
	}
	u := gen.LiveUnplayable(reason)
	return &u
}

// optID is nil for 0, else a pointer to a copy.
func optID(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

// liveEpgLoad is LiveEpgSource.load: absent without a load.
func liveEpgLoad(v string) *gen.LiveEpgSourceLoad {
	if v == "" {
		return nil
	}
	l := gen.LiveEpgSourceLoad(v)
	return &l
}

// Package 14.4 (plan 20.3.6): the channel list of a source, the search of the page «Sender», the
// groups in bulk and the strip «Unterwegs». Nothing here sends outward (rule 13): every operation
// reads or writes the database of the installation, the logo folders of channels taken out
// included.

func (e serviceProblem) VisitListLiveSourceGroupsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitPreviewLiveSourceListResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitApplyLiveSourceListResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitMarkLiveSourceEntriesSeenResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitDismissLiveSyncReportResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSearchLiveAdminChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitMoveLiveGroupResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e serviceProblem) VisitUpdateLiveGroupsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitDeleteLiveGroupsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitGetLiveUnderwayResponse(w http.ResponseWriter) error  { return e.visit(w) }

// listTargetsMax bounds the targets of an apply (contract LiveListApply.targets).
const listTargetsMax = 5000

func (s *server) ListLiveSourceGroups(ctx context.Context, req gen.ListLiveSourceGroupsRequestObject) (gen.ListLiveSourceGroupsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveListGroupQuery{Steps: toListSteps(b.Steps), Offset: deref(b.Offset), Limit: deref(b.Limit)}
	if b.Filter != nil {
		in.Filter = toListGroupFilter(*b.Filter)
	}
	page, err := s.opts.Live.ListSourceGroups(ctx, req.SourceId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.ListLiveSourceGroups200JSONResponse{ListVersion: page.ListVersion, Total: page.Total, Matching: page.Matching,
		Groups: make([]gen.LiveListGroup, 0, len(page.Groups))}
	if page.Prefixes != nil {
		prefixes := maps.Clone(page.Prefixes)
		out.Prefixes = &prefixes
	}
	for _, g := range page.Groups {
		out.Groups = append(out.Groups, gen.LiveListGroup{Id: g.ID, Title: g.Title, Prefix: g.Prefix, Entries: g.Entries, Marked: g.Marked,
			Exceptions: g.Exceptions, New: g.New, IsNew: g.IsNew, Mode: gen.LiveListGroupMode(g.Mode), Changed: g.Changed,
			Suggestion: toGenTarget(g.Suggestion)})
	}
	return out, nil
}

func (s *server) PreviewLiveSourceList(ctx context.Context, req gen.PreviewLiveSourceListRequestObject) (gen.PreviewLiveSourceListResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveListQuery{Steps: toListSteps(b.Steps), Offset: deref(b.Offset), Limit: deref(b.Limit), NumberFrom: deref(b.NumberFrom)}
	if b.Filter != nil {
		in.Filter = toListFilter(*b.Filter)
	}
	page, err := s.opts.Live.PreviewSourceList(ctx, req.SourceId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.PreviewLiveSourceList200JSONResponse{ListVersion: page.ListVersion, Total: page.Total, Matching: page.Matching,
		Entries: make([]gen.LiveListEntry, 0, len(page.Entries))}
	for _, e := range page.Entries {
		entry := gen.LiveListEntry{Id: e.ID, Name: e.Name, OwnName: optString(e.OwnName), SourceGroupId: e.SourceGroupID,
			SourceGroupTitle: e.SourceGroupTitle, ChannelId: optID(e.ChannelID), Offered: e.Offered, Marked: e.Marked,
			Mark: gen.LiveListEntryMark(e.Mark), New: e.New, Missing: e.Missing, Changed: e.Changed, Prefix: e.Prefix,
			Quality: gen.LiveQuality(e.Quality), Backup: e.Backup, SourceLogo: e.SourceLogo, TvgId: e.TvgID}
		if e.Number > 0 {
			n := e.Number
			entry.Number = &n
		}
		out.Entries = append(out.Entries, entry)
	}
	if f := page.Facets; f != nil {
		out.Facets = &gen.LiveListFacets{SourceGroups: idCounts(f.SourceGroups), Prefixes: maps.Clone(f.Prefixes),
			Qualities: maps.Clone(f.Qualities), Marks: maps.Clone(f.Marks), Backup: boolCounts(f.Backup), New: boolCounts(f.New),
			Changed: boolCounts(f.Changed), SourceLogo: boolCounts(f.SourceLogo), TvgId: boolCounts(f.TvgID)}
	}
	if sm := page.Summary; sm != nil {
		sum := gen.LiveListSummary{Added: sm.Added, Removed: sm.Removed, NewlyChosen: toGroupRefs(sm.NewlyChosen),
			NewlyChosenCount: sm.NewlyChosenCount, NoLongerChosen: toGroupRefs(sm.NoLongerChosen), NoLongerChosenCount: sm.NoLongerChosenCount,
			Groups: make([]gen.LiveListApplyGroup, 0, len(sm.Groups)), GroupsCount: sm.GroupsCount, Singles: sm.Singles,
			NumberFrom: sm.NumberFrom, NumbersExceedMax: sm.NumbersExceedMax, Removal: toLiveRemovalFacts(sm.Removal)}
		if sm.NumberLast > 0 {
			last := sm.NumberLast
			sum.NumberLast = &last
		}
		for _, g := range sm.Groups {
			sum.Groups = append(sum.Groups, gen.LiveListApplyGroup{Id: g.ID, Title: g.Title, Entries: g.Entries, Marked: g.Marked,
				Exceptions: g.Exceptions, Added: g.Added, Suggestion: toGenTarget(g.Suggestion)})
		}
		out.Summary = &sum
	}
	return out, nil
}

func (s *server) ApplyLiveSourceList(ctx context.Context, req gen.ApplyLiveSourceListRequestObject) (gen.ApplyLiveSourceListResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveListApply{Steps: toListSteps(b.Steps), NumberFrom: deref(b.NumberFrom), ListVersion: b.ListVersion}
	if b.Single != nil {
		in.Single = toModelTarget(*b.Single)
	}
	if b.Targets != nil {
		if len(*b.Targets) > listTargetsMax {
			return s.problem(ctx, (&model.ValidationError{}).Add("targets", "invalid_value")), nil
		}
		in.Targets = make(map[int64]model.LiveGroupTarget, len(*b.Targets))
		for _, t := range *b.Targets {
			in.Targets[t.SourceGroupId] = toModelTarget(t.Target)
		}
	}
	res, err := s.opts.Live.ApplySourceList(ctx, req.SourceId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.ApplyLiveSourceList200JSONResponse{Added: res.Added, Removed: res.Removed, GroupsCreated: append([]string{}, res.GroupsCreated...),
		GroupsDropped: append([]string{}, res.GroupsDropped...), ListVersion: res.ListVersion}, nil
}

func (s *server) MarkLiveSourceEntriesSeen(ctx context.Context, req gen.MarkLiveSourceEntriesSeenRequestObject) (gen.MarkLiveSourceEntriesSeenResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	n, err := s.opts.Live.MarkSourceEntriesSeen(ctx, req.SourceId, model.LiveSeenInput{ListVersion: b.ListVersion, All: deref(b.All),
		Refs: liveRefs(b.Refs)})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.MarkLiveSourceEntriesSeen200JSONResponse{Updated: n}, nil
}

func (s *server) DismissLiveSyncReport(ctx context.Context, req gen.DismissLiveSyncReportRequestObject) (gen.DismissLiveSyncReportResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.DismissSyncReport(ctx, req.SourceId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DismissLiveSyncReport204Response{}, nil
}

func (s *server) SearchLiveAdminChannels(ctx context.Context, req gen.SearchLiveAdminChannelsRequestObject) (gen.SearchLiveAdminChannelsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	var in model.LiveAdminChannelQuery
	if b := req.Body; b != nil {
		in = model.LiveAdminChannelQuery{Offset: deref(b.Offset), Limit: deref(b.Limit)}
		if b.WithinIds != nil {
			in.WithinIDs = append([]int64{}, *b.WithinIds...)
		}
		if b.Filter != nil {
			in.Filter = toAdminChannelFilter(*b.Filter)
		}
		if b.Sort != nil {
			in.Sort = string(*b.Sort)
		}
	}
	page, err := s.opts.Live.SearchAdminChannels(ctx, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.SearchLiveAdminChannels200JSONResponse{Total: page.Total, Matching: page.Matching,
		Channels: make([]gen.LiveAdminChannel, 0, len(page.Channels))}
	for _, c := range page.Channels {
		out.Channels = append(out.Channels, toLiveAdminChannel(c))
	}
	if f := page.Facets; f != nil {
		out.Facets = &gen.LiveAdminChannelFacets{Sources: f.Sources, SourceGroups: f.SourceGroups, Groups: f.Groups, States: f.States,
			Guide: f.Guide, Logos: f.Logos, KeepWarm: f.KeepWarm, Prefixes: f.Prefixes, Qualities: f.Qualities, Backup: f.Backup}
	}
	if page.Outside != nil {
		outside := make([]gen.LiveOutsideCount, 0, len(page.Outside))
		for _, o := range page.Outside {
			outside = append(outside, gen.LiveOutsideCount{SourceId: o.SourceID, SourceName: o.SourceName, Entries: o.Entries})
		}
		out.Outside = &outside
	}
	if page.WithinMatching != nil {
		within := append([]int64{}, page.WithinMatching...)
		out.WithinMatching = &within
	}
	return out, nil
}

func (s *server) MoveLiveGroup(ctx context.Context, req gen.MoveLiveGroupRequestObject) (gen.MoveLiveGroupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	if err := s.opts.Live.MoveGroup(ctx, req.GroupId, req.Body.Position); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.MoveLiveGroup204Response{}, nil
}

func (s *server) UpdateLiveGroups(ctx context.Context, req gen.UpdateLiveGroupsRequestObject) (gen.UpdateLiveGroupsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	n, err := s.opts.Live.UpdateGroups(ctx, req.Body.Ids, req.Body.Hidden)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveGroups200JSONResponse{Updated: n}, nil
}

func (s *server) DeleteLiveGroups(ctx context.Context, req gen.DeleteLiveGroupsRequestObject) (gen.DeleteLiveGroupsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	res, err := s.opts.Live.DeleteGroups(ctx, req.Body.Ids, deref(req.Body.DryRun))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveGroups200JSONResponse{Deleted: res.Deleted, Channels: res.Channels, Orphans: res.Orphans,
		Recreated: append([]string{}, res.Recreated...), RecreatedCount: res.RecreatedCount, BecomeVisible: res.BecomeVisible}, nil
}

func (s *server) GetLiveUnderway(ctx context.Context, _ gen.GetLiveUnderwayRequestObject) (gen.GetLiveUnderwayResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	u, err := s.opts.Live.Underway(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.GetLiveUnderway200JSONResponse{Since: optTime(u.Since), Channels: u.Channels, LogosOutstanding: u.LogosOutstanding,
		Logos:  gen.LiveLogoCounts{Ok: u.Logos.OK, Pending: u.Logos.Pending, None: u.Logos.None, Failed: u.Logos.Failed},
		Guides: make([]gen.LiveUnderwayGuide, 0, len(u.Guides))}
	for _, g := range u.Guides {
		out.Guides = append(out.Guides, gen.LiveUnderwayGuide{SourceId: g.SourceID, Name: g.Name, State: gen.LiveUnderwayGuideState(g.State),
			Progress: optShare(g.Progress)})
	}
	return out, nil
}

// toListSteps maps the steps of a draft; the service checks kinds, modes and bounds.
func toListSteps(steps *[]gen.LiveListStep) []model.LiveListStep {
	if steps == nil {
		return nil
	}
	out := make([]model.LiveListStep, 0, len(*steps))
	for _, st := range *steps {
		m := model.LiveListStep{Kind: string(st.Kind), GroupID: deref(st.GroupId), EntryIDs: deref(st.EntryIds), ExceptIDs: deref(st.ExceptIds)}
		if st.Mode != nil {
			m.Mode = string(*st.Mode)
		}
		if st.Groups != nil {
			m.Groups = toListGroupFilter(*st.Groups)
		}
		if st.Filter != nil {
			m.Filter = toListFilter(*st.Filter)
		}
		out = append(out, m)
	}
	return out
}

func toListFilter(f gen.LiveListFilter) model.LiveChannelFilter {
	return model.LiveChannelFilter{Q: deref(f.Q), SourceGroupIDs: deref(f.SourceGroupIds), Prefixes: deref(f.Prefixes),
		Qualities: enumStrings(deref(f.Qualities)), Backup: deref(f.Backup), Marks: enumStrings(deref(f.Marks)), New: deref(f.New),
		Changed: deref(f.Changed), SourceLogo: deref(f.SourceLogo), TvgID: deref(f.TvgId)}
}

func toListGroupFilter(f gen.LiveListGroupFilter) model.LiveListGroupFilter {
	out := model.LiveListGroupFilter{Q: deref(f.Q), Prefixes: deref(f.Prefixes)}
	if f.Show != nil {
		out.Show = string(*f.Show)
	}
	return out
}

func toModelTarget(t gen.LiveGroupTarget) model.LiveGroupTarget {
	return model.LiveGroupTarget{Kind: string(t.Kind), GroupID: deref(t.GroupId), Name: deref(t.Name)}
}

func toGenTarget(t model.LiveGroupTarget) gen.LiveGroupTarget {
	return gen.LiveGroupTarget{Kind: gen.LiveGroupTargetKind(t.Kind), GroupId: optID(t.GroupID), Name: optString(t.Name)}
}

func toGroupRefs(refs []model.LiveListGroupRef) []gen.LiveListGroupRef {
	out := make([]gen.LiveListGroupRef, 0, len(refs))
	for _, r := range refs {
		out = append(out, gen.LiveListGroupRef{Id: r.ID, Title: r.Title})
	}
	return out
}

// idCounts and boolCounts write facet counts with string keys (LiveFacetCounts).
func idCounts(m map[int64]int) gen.LiveFacetCounts {
	out := make(gen.LiveFacetCounts, len(m))
	for k, v := range m {
		out[strconv.FormatInt(k, 10)] = v
	}
	return out
}

func boolCounts(m map[bool]int) gen.LiveFacetCounts {
	out := make(gen.LiveFacetCounts, len(m))
	for k, v := range m {
		out[strconv.FormatBool(k)] = v
	}
	return out
}

func toLiveRemovalViewers(v []model.LiveRemovalViewer) []gen.LiveRemovalViewer {
	out := make([]gen.LiveRemovalViewer, 0, len(v))
	for _, w := range v {
		out = append(out, gen.LiveRemovalViewer{ProfileName: w.ProfileName, ChannelName: w.ChannelName, Since: w.Since.UTC()})
	}
	return out
}

func toLiveGroupCounts(v []model.LiveGroupCount) []gen.LiveGroupCount {
	out := make([]gen.LiveGroupCount, 0, len(v))
	for _, g := range v {
		out = append(out, gen.LiveGroupCount{Id: g.ID, Name: g.Name, Channels: g.Channels})
	}
	return out
}

func toLiveRemovalFacts(f *model.LiveRemovalFacts) *gen.LiveRemovalFacts {
	if f == nil {
		return nil
	}
	out := &gen.LiveRemovalFacts{Channels: f.Channels, RecordingRules: f.RecordingRules, Recordings: f.Recordings, Watching: toLiveRemovalViewers(f.Watching), WatchingCount: f.WatchingCount,
		Numbers: f.Numbers, OwnGroups: toLiveGroupCounts(f.OwnGroups), OwnGroupsCount: f.OwnGroupsCount, KeepWarm: f.KeepWarm,
		Favorites: f.Favorites, FavoriteProfiles: f.FavoriteProfiles, DroppedGroups: append([]string{}, f.DroppedGroups...),
		DroppedGroupsCount: f.DroppedGroupsCount, Exceptions: toGroupRefs(f.Exceptions), ExceptionsCount: f.ExceptionsCount,
		KeptNames: f.KeptNames, KeptMappings: f.KeptMappings, Remaining: make([]gen.LiveRemovalRemaining, 0, len(f.Remaining))}
	if f.Numbers > 0 {
		low, high := f.NumberLow, f.NumberHigh
		out.NumberLow, out.NumberHigh = &low, &high
	}
	for _, r := range f.Remaining {
		out.Remaining = append(out.Remaining, gen.LiveRemovalRemaining{SourceId: r.SourceID, SourceName: r.SourceName, Channels: r.Channels,
			Groups: toLiveGroupCounts(r.Groups)})
	}
	return out
}

func toLiveSyncReport(r *model.LiveSyncReport) *gen.LiveSyncReport {
	if r == nil {
		return nil
	}
	part := func(p *model.LiveSyncPart) *gen.LiveSyncPart {
		if p == nil {
			return nil
		}
		out := &gen.LiveSyncPart{Channels: p.Channels, Groups: append([]string{}, p.Groups...)}
		if p.MoreGroups > 0 {
			more := p.MoreGroups
			out.MoreGroups = &more
		}
		return out
	}
	return &gen.LiveSyncReport{At: r.At.UTC(), Scheduled: r.Scheduled, NewChosen: part(r.NewChosen), NewMarked: part(r.NewMarked),
		NewOther: part(r.NewOther), NewGroups: part(r.NewGroups), Missing: part(r.Missing)}
}

// optShare is a share 0..1 of the contract (number, float32), nil when unknown.
func optShare(v *float64) *float32 {
	if v == nil {
		return nil
	}
	f := float32(*v)
	return &f
}
