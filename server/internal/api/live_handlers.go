package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Live TV of concept 31 package 1 (contract 1.58.0, ADR 0059): the channels of the active profile,
// the long MPEG-TS response of a channel and the sources of the administration, through the live
// service (Options.Live; nil answers 501 on the JSON operations and 404 on the stream). No response
// carries an ItemRef or an address.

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
	list, err := s.opts.Live.ListChannels(ctx, session)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := make([]gen.LiveChannel, 0, len(list))
	for _, c := range list {
		out = append(out, gen.LiveChannel{Id: c.ID, Name: c.Name})
	}
	return gen.ListLiveChannels200JSONResponse{Channels: out}, nil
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
	if req.Body.Address == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("address", "required")), nil
	}
	name := req.Body.Name
	src, err := s.opts.Live.CreateSource(ctx, model.LiveSourceInput{Name: &name, Address: req.Body.Address})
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
	src, err := s.opts.Live.UpdateSource(ctx, req.SourceId, model.LiveSourceInput{Name: req.Body.Name, Address: req.Body.Address})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveSource200JSONResponse(toLiveSource(src)), nil
}

func (s *server) DeleteLiveSource(ctx context.Context, req gen.DeleteLiveSourceRequestObject) (gen.DeleteLiveSourceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.Live.DeleteSource(ctx, req.SourceId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveSource204Response{}, nil
}

// toLiveSource maps a source; the problem class only travels with the state disturbed.
func toLiveSource(src model.LiveSource) gen.LiveSource {
	out := gen.LiveSource{Id: src.ID, Kind: gen.LiveSourceKind(src.Kind), Name: src.Name, Origin: src.Origin,
		ChannelId: src.ChannelID, State: gen.LiveSourceState(src.State), CreatedAt: src.CreatedAt}
	if src.State == model.LiveStateDisturbed && src.Problem != "" {
		p := gen.LiveSourceProblem(src.Problem)
		out.Problem = &p
	}
	return out
}
