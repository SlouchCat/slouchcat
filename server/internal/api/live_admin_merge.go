package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Duplicates, merge and split of the live administration (concept 28 stage 1b, contract 1.48.0,
// x-visibility admin, LA-07, LA-06, 07 7.4), through Options.LiveMerge (nil answers 501). Merging
// and splitting end the receivers of the given up stream within 5 s and need the confirmation of
// their viewers, like a source change.

// Page bounds of listLiveDuplicates.
const (
	defaultLiveDuplicatePage = 50
	maxLiveDuplicatePage     = 200
)

func fromLiveMergeRequest(b gen.LiveMergeRequest) model.LiveMergeRequest {
	out := model.LiveMergeRequest{KeepID: b.KeepId, MergeIDs: append([]int64{}, b.MergeIds...),
		UnionGroups: b.UnionGroups == nil || *b.UnionGroups}
	if b.StreamOrder != nil {
		out.StreamOrder = append([]int64{}, *b.StreamOrder...)
	}
	if t := b.Take; t != nil {
		out.TakeName, out.TakeLogo, out.TakeNumber = deref(t.Name), deref(t.Logo), deref(t.Number)
		out.TakeCountryLanguageCategories, out.TakeEPG = deref(t.CountryLanguageCategories), deref(t.Epg)
	}
	return out
}

func toLiveDuplicate(d model.LiveDuplicate) gen.LiveDuplicate {
	out := gen.LiveDuplicate{Channels: make([]gen.LiveDuplicateChannel, 0, len(d.Channels)),
		Reasons: make([]gen.LiveDuplicateReasons, 0, len(d.Reasons)), EpgId: optString(d.EPGID), KeepId: d.KeepID}
	for _, c := range d.Channels {
		out.Channels = append(out.Channels, gen.LiveDuplicateChannel{Id: c.ID, Number: optPositive(c.Number), Name: c.Name,
			SourceName: optString(c.SourceName), Enabled: c.Enabled, Favorites: c.Favorites, Logo: liveLogo(c.ID, c.LogoHash)})
	}
	for _, r := range d.Reasons {
		out.Reasons = append(out.Reasons, gen.LiveDuplicateReasons(r))
	}
	return out
}

func (s *server) ListLiveDuplicates(ctx context.Context, req gen.ListLiveDuplicatesRequestObject) (gen.ListLiveDuplicatesResponseObject, error) {
	if s.opts.LiveMerge == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	offset, limit, err := radioPage(req.Params.Offset, req.Params.Limit, defaultLiveDuplicatePage, maxLiveDuplicatePage)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	page, err := s.opts.LiveMerge.Duplicates(ctx, model.LiveDuplicateQuery{Offset: offset, Limit: limit})
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveDuplicates200JSONResponse{Items: make([]gen.LiveDuplicate, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, d := range page.Items {
		out.Items = append(out.Items, toLiveDuplicate(d))
	}
	return out, nil
}

func (s *server) DismissLiveDuplicate(ctx context.Context, req gen.DismissLiveDuplicateRequestObject) (gen.DismissLiveDuplicateResponseObject, error) {
	if s.opts.LiveMerge == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	if err := s.opts.LiveMerge.DismissDuplicate(ctx, append([]int64{}, deref(req.Body).ChannelIds...)); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DismissLiveDuplicate204Response{}, nil
}

func (s *server) PreviewLiveChannelMerge(ctx context.Context, req gen.PreviewLiveChannelMergeRequestObject) (gen.PreviewLiveChannelMergeResponseObject, error) {
	if s.opts.LiveMerge == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	p, err := s.opts.LiveMerge.PreviewMerge(ctx, fromLiveMergeRequest(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	ids := p.StreamIDs
	if ids == nil {
		ids = []int64{}
	}
	out := gen.PreviewLiveChannelMerge200JSONResponse{KeepId: p.KeepID, FavoritesMoved: p.FavoritesMoved, DuplicatesDropped: p.DuplicatesDropped,
		Running: gen.LiveRunning{Viewers: p.RunningViewers}, StreamIds: ids}
	if s.opts.LiveRecordings != nil { // stage 5: the appointments that move (08 3.8)
		out.ScheduledMoved = &p.ScheduledMoved
	}
	return out, nil
}

func (s *server) MergeLiveChannels(ctx context.Context, req gen.MergeLiveChannelsRequestObject) (gen.MergeLiveChannelsResponseObject, error) {
	if s.opts.LiveMerge == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	c, err := s.opts.LiveMerge.MergeChannels(ctx, fromLiveMergeRequest(deref(req.Body)), req.Params.Confirm)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.MergeLiveChannels200JSONResponse(toAdminLiveChannel(c)), nil
}

func (s *server) SplitLiveChannelStream(ctx context.Context, req gen.SplitLiveChannelStreamRequestObject) (gen.SplitLiveChannelStreamResponseObject, error) {
	if s.opts.LiveMerge == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	c, err := s.opts.LiveMerge.SplitStream(ctx, req.ChannelId, req.StreamId, req.Params.Confirm)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SplitLiveChannelStream201JSONResponse(toAdminLiveChannel(c)), nil
}

func (e liveProblem) VisitListLiveDuplicatesResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDismissLiveDuplicateResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitPreviewLiveChannelMergeResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitMergeLiveChannelsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitSplitLiveChannelStreamResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
