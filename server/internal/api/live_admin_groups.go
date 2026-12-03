package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Channel groups and bulk changes of the live administration (concept 28 stage 1b, contract
// 1.48.0, x-visibility admin, LA-08 and the BulkBar of LA-05), through Options.LiveGroups and
// Options.LiveBulk (nil answers 501). Groups order the channels for the viewers; they are no
// rights.

func toLiveGroup(g model.LiveGroup) gen.LiveGroup {
	out := gen.LiveGroup{Id: g.ID, Name: g.Name, Origin: gen.LiveGroupOriginOwn, Visible: g.Visible, Position: g.Position,
		ChannelCount: g.Channels, NameLocked: optTrue(g.NameLocked)}
	if g.SourceID > 0 {
		out.Origin, out.SourceId, out.SourceName, out.SourceKey = gen.LiveGroupOriginSource, &g.SourceID, optString(g.SourceName), optString(g.SourceKey)
	}
	return out
}

func toLiveGroups(list []model.LiveGroup) []gen.LiveGroup {
	out := make([]gen.LiveGroup, 0, len(list))
	for _, g := range list {
		out = append(out, toLiveGroup(g))
	}
	return out
}

func fromLiveGroupWrite(b *gen.LiveGroupWrite) model.LiveGroupWrite {
	w := deref(b)
	out := model.LiveGroupWrite{Name: w.Name, Visible: w.Visible}
	if w.ChannelIds != nil {
		ids := append([]int64{}, *w.ChannelIds...)
		out.ChannelIDs = &ids
	}
	return out
}

// fromLiveBulkFilter maps the filter of «Alle Treffer auswählen» to the query of the channel table.
func fromLiveBulkFilter(f gen.LiveBulkFilter) *model.AdminLiveChannelQuery {
	q := &model.AdminLiveChannelQuery{Q: deref(f.Q), SourceIDs: deref(f.Source), Group: deref(f.Group), GroupIDs: deref(f.GroupId),
		Countries: deref(f.Country), Languages: deref(f.Language), Categories: fromLiveCategories(f.Category),
		Strategies: fromLiveStrategyFilter(f.Strategy)}
	for _, st := range deref(f.Status) {
		q.Statuses = append(q.Statuses, string(st))
	}
	return q
}

// fromLiveBulkRequest maps the body of bulkUpdateLiveChannels; exactly one of ids and filter,
// otherwise a *model.ValidationError.
func fromLiveBulkRequest(b gen.LiveBulkRequest) (model.LiveBulkRequest, error) {
	switch {
	case b.Ids == nil && b.Filter == nil:
		return model.LiveBulkRequest{}, (&model.ValidationError{}).Add("ids", "required")
	case b.Ids != nil && b.Filter != nil:
		return model.LiveBulkRequest{}, (&model.ValidationError{}).Add("filter", "not_allowed")
	}
	out := model.LiveBulkRequest{Action: string(b.Action), GroupID: deref(b.GroupId), Value: deref(b.Value), ScheduleID: deref(b.ScheduleId)}
	if b.Ids != nil {
		out.IDs = append([]int64{}, *b.Ids...)
	} else {
		out.Filter = fromLiveBulkFilter(*b.Filter)
	}
	if b.Sort != nil {
		out.Sort = string(*b.Sort)
	}
	if n := b.Numbers; n != nil {
		out.NumberStart, out.NumberStep, out.NumberOverwrite = n.Start, 1, deref(n.Overwrite)
		if n.Step != nil {
			out.NumberStep = *n.Step
		}
	}
	return out, nil
}

func toLiveBulkResult(r model.LiveBulkResult) gen.LiveBulkResult {
	out := gen.LiveBulkResult{Changed: r.Changed, Errors: make([]gen.LiveBulkError, 0, len(r.Errors))}
	for _, e := range r.Errors {
		out.Errors = append(out.Errors, gen.LiveBulkError{ChannelId: e.ChannelID, Code: e.Code, OtherChannelId: optInt64(e.OtherChannelID)})
	}
	return out
}

func (s *server) ListLiveGroups(ctx context.Context, _ gen.ListLiveGroupsRequestObject) (gen.ListLiveGroupsResponseObject, error) {
	if s.opts.LiveGroups == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.LiveGroups.Groups(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveGroups200JSONResponse(toLiveGroups(list)), nil
}

func (s *server) CreateLiveGroup(ctx context.Context, req gen.CreateLiveGroupRequestObject) (gen.CreateLiveGroupResponseObject, error) {
	if s.opts.LiveGroups == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	g, err := s.opts.LiveGroups.CreateGroup(ctx, fromLiveGroupWrite(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CreateLiveGroup201JSONResponse(toLiveGroup(g)), nil
}

func (s *server) UpdateLiveGroup(ctx context.Context, req gen.UpdateLiveGroupRequestObject) (gen.UpdateLiveGroupResponseObject, error) {
	if s.opts.LiveGroups == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	g, err := s.opts.LiveGroups.UpdateGroup(ctx, req.GroupId, fromLiveGroupWrite(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveGroup200JSONResponse(toLiveGroup(g)), nil
}

func (s *server) DeleteLiveGroup(ctx context.Context, req gen.DeleteLiveGroupRequestObject) (gen.DeleteLiveGroupResponseObject, error) {
	if s.opts.LiveGroups == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.LiveGroups.DeleteGroup(ctx, req.GroupId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveGroup204Response{}, nil
}

func (s *server) SetLiveGroupOrder(ctx context.Context, req gen.SetLiveGroupOrderRequestObject) (gen.SetLiveGroupOrderResponseObject, error) {
	if s.opts.LiveGroups == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.LiveGroups.SetGroupOrder(ctx, append([]int64{}, deref(req.Body).GroupIds...))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveGroupOrder200JSONResponse(toLiveGroups(list)), nil
}

func (s *server) BulkUpdateLiveChannels(ctx context.Context, req gen.BulkUpdateLiveChannelsRequestObject) (gen.BulkUpdateLiveChannelsResponseObject, error) {
	if s.opts.LiveBulk == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	in, err := fromLiveBulkRequest(deref(req.Body))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	res, err := s.opts.LiveBulk.BulkUpdateChannels(ctx, in)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if len(res.Errors) > 0 {
		// assign_numbers and delete are all or nothing: nothing changed, every failed row is named.
		return gen.BulkUpdateLiveChannels409JSONResponse(toLiveBulkResult(res)), nil
	}
	return gen.BulkUpdateLiveChannels200JSONResponse(toLiveBulkResult(res)), nil
}

func (e liveProblem) VisitListLiveGroupsResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitCreateLiveGroupResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveGroupResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveGroupResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitSetLiveGroupOrderResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitBulkUpdateLiveChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
