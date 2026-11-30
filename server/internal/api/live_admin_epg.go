package api

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The EPG administration (concept 28 stage 2, contract 1.49.0, x-visibility admin, LA-10, LA-11):
// EPG sources with their imports and the mapping of channels to EPG channels, through
// Options.LiveEPGSources and Options.LiveEPGMappings (nil answers 501). No response names the
// address of an EPG source (T-28); the service returns none.

// Bounds of the contract (listLiveEpgMappings, searchLiveEpgChannels).
const (
	defaultLiveEPGMappingPage = 100
	maxLiveEPGMappingPage     = 500
	defaultLiveEPGChannelHits = 20
	maxLiveEPGChannelHits     = 50
)

func (s *server) liveEPGSources() error {
	if s.opts.LiveEPGSources == nil {
		return model.ErrNotImplemented
	}
	return nil
}

func (s *server) liveEPGMappings() error {
	if s.opts.LiveEPGMappings == nil {
		return model.ErrNotImplemented
	}
	return nil
}

func toLiveEPGProgrammePreviews(list []model.LiveEPGProgrammePreview) []gen.LiveEpgProgrammePreview {
	out := make([]gen.LiveEpgProgrammePreview, 0, len(list))
	for _, p := range list {
		out = append(out, gen.LiveEpgProgrammePreview{Title: p.Title, Start: p.Start.UnixMilli(), Stop: optMs(p.Stop)})
	}
	return out
}

func toLiveEPGSource(src model.LiveEPGSource) gen.LiveEpgSource {
	out := gen.LiveEpgSource{Id: src.ID, Kind: gen.LiveEpgSourceKind(src.Kind), Name: src.Name, Position: src.Position, Enabled: src.Enabled,
		Site: optString(src.Site), InputSourceId: optInt64(src.InputSourceID), InputSourceName: optString(src.InputSourceName),
		FileMissing: optTrue(src.FileMissing), NaiveTimeZone: src.NaiveTZ, ShiftMinutes: src.ShiftMinutes,
		PreferredLanguage: optString(src.PreferredLanguage), EveryMinutes: src.EveryMinutes, State: gen.LiveEpgSourceState(src.State),
		StateReason: optString(src.StateReason), LastSuccessAt: optMs(src.LastSuccessAt), LastAttemptAt: optMs(src.LastAttemptAt),
		NextFetchAt: optMs(src.NextFetchAt), Stale: optTrue(src.Stale), Until: optMs(src.Until), LocalTargets: toLiveNetTargets(src.LocalTargets)}
	out.Counts.Channels, out.Counts.Programmes, out.Counts.Mapped = src.Channels, src.Programmes, src.Mapped
	if out.NaiveTimeZone == "" {
		out.NaiveTimeZone = "UTC"
	}
	return out
}

func toLiveEPGSources(list []model.LiveEPGSource) []gen.LiveEpgSource {
	out := make([]gen.LiveEpgSource, 0, len(list))
	for _, src := range list {
		out = append(out, toLiveEPGSource(src))
	}
	return out
}

// fromLiveEPGSourceWrite maps the body of createLiveEpgSource, updateLiveEpgSource and
// testLiveEpgSource; adminID is the calling administrator, to whom a confirmToken of a fixed
// target is bound.
func fromLiveEPGSourceWrite(b gen.LiveEpgSourceWrite, adminID int64) model.LiveEPGSourceWrite {
	out := model.LiveEPGSourceWrite{Name: b.Name, Enabled: b.Enabled, URL: b.Url, OfferSourceID: b.OfferSourceId, UploadID: b.UploadId,
		InputSourceID: b.InputSourceId, NaiveTZ: b.NaiveTimeZone, ShiftMinutes: b.ShiftMinutes, PreferredLanguage: b.PreferredLanguage,
		EveryMinutes: b.EveryMinutes, LocalTargets: fromLiveNetTargetWrites(b.LocalTargets), AdminID: adminID}
	if b.Kind != nil {
		kind := string(*b.Kind)
		out.Kind = &kind
	}
	return out
}

func toLiveEPGSourceTest(t model.LiveEPGSourceTest) gen.LiveEpgSourceTest {
	out := gen.LiveEpgSourceTest{Result: gen.LiveEpgSourceTestResult(t.Result), ErrorOffset: t.ErrorOffset, Truncated: optTrue(t.Truncated),
		From: optMs(t.From), To: optMs(t.To), Offsets: optStrings(t.Offsets), LocalHint: toLiveLocalHint(t.LocalHint)}
	if t.Error != "" {
		e := gen.LiveEpgSourceTestError(t.Error)
		out.Error = &e
	}
	if t.Compression != "" {
		c := gen.LiveEpgSourceTestCompression(t.Compression)
		out.Compression, out.BytesRead = &c, &t.BytesRead
		out.Channels, out.Programmes = &t.Channels, &t.Programmes
	}
	if len(t.NowSamples) > 0 {
		samples := make([]struct {
			DisplayName string                       `json:"displayName"`
			Now         *gen.LiveEpgProgrammePreview `json:"now,omitempty"`
			XmltvId     string                       `json:"xmltvId"`
		}, 0, len(t.NowSamples))
		for _, smp := range t.NowSamples {
			var now *gen.LiveEpgProgrammePreview
			if smp.Now != nil {
				now = &toLiveEPGProgrammePreviews([]model.LiveEPGProgrammePreview{*smp.Now})[0]
			}
			samples = append(samples, struct {
				DisplayName string                       `json:"displayName"`
				Now         *gen.LiveEpgProgrammePreview `json:"now,omitempty"`
				XmltvId     string                       `json:"xmltvId"`
			}{DisplayName: smp.DisplayName, Now: now, XmltvId: smp.XMLTVID})
		}
		out.NowSamples = &samples
	}
	return out
}

func toLiveEPGImport(im model.LiveEPGImport) gen.LiveEpgImport {
	out := gen.LiveEpgImport{Id: im.ID, EpgSourceId: im.EPGSourceID, Outcome: gen.LiveEpgImportOutcome(im.Outcome),
		StartedAt: im.StartedAt.UnixMilli(), FinishedAt: optMs(im.FinishedAt), BytesPacked: im.BytesPacked, BytesUnpacked: im.BytesUnpacked,
		ChannelsSeen: im.ChannelsSeen, ProgrammesKept: im.ProgrammesKept, Counters: map[string]int{}, Error: optString(im.Error),
		ErrorOffset: im.ErrorOffset}
	for k, v := range im.Counters {
		out.Counters[k] = v
	}
	if h := im.Held; h != nil {
		out.HeldReason = &struct {
			After  *int                            `json:"after,omitempty"`
			Before *int                            `json:"before,omitempty"`
			Kind   gen.LiveEpgImportHeldReasonKind `json:"kind"`
		}{After: h.After, Before: h.Before, Kind: gen.LiveEpgImportHeldReasonKind(h.Kind)}
	}
	return out
}

func toLiveEPGSuggestions(list []model.LiveEPGSuggestion) *[]gen.LiveEpgSuggestion {
	if len(list) == 0 {
		return nil
	}
	out := make([]gen.LiveEpgSuggestion, 0, len(list))
	for _, sg := range list {
		out = append(out, gen.LiveEpgSuggestion{EpgSourceId: sg.EPGSourceID, SourceName: sg.SourceName, XmltvId: sg.XMLTVID,
			DisplayName: sg.DisplayName, Rank: sg.Rank})
	}
	return &out
}

func optLiveEPGPreviews(list []model.LiveEPGProgrammePreview) *[]gen.LiveEpgProgrammePreview {
	if len(list) == 0 {
		return nil
	}
	out := toLiveEPGProgrammePreviews(list)
	return &out
}

// toLiveEPGMappingState maps the mapping of a channel (AdminLiveChannel.epg); nil without one.
func toLiveEPGMappingState(m *model.LiveEPGMappingState) *gen.LiveEpgMappingState {
	if m == nil {
		return nil
	}
	out := &gen.LiveEpgMappingState{Mode: gen.LiveEpgMappingMode(m.Mode), EpgSourceId: optInt64(m.EPGSourceID),
		SourceName: optString(m.SourceName), XmltvId: optString(m.XMLTVID), DisplayName: optString(m.DisplayName),
		OrphanedSince: optMs(m.OrphanedSince), Until: optMs(m.Until), Preview: optLiveEPGPreviews(m.Preview),
		Suggestions: toLiveEPGSuggestions(m.Suggestions)}
	if m.Reason != "" {
		r := gen.LiveEpgMappingStateReason(m.Reason)
		out.Reason = &r
	}
	if m.ShiftMinutes != 0 || m.ShiftOrigin != "" {
		out.ShiftMinutes = &m.ShiftMinutes
	}
	if m.ShiftOrigin != "" {
		o := gen.LiveEpgMappingStateShiftOrigin(m.ShiftOrigin)
		out.ShiftOrigin = &o
	}
	return out
}

func toLiveEPGMapping(m model.LiveEPGMapping) gen.LiveEpgMapping {
	st := toLiveEPGMappingState(&m.LiveEPGMappingState)
	logo := liveLogo(m.ChannelID, m.LogoHash)
	out := gen.LiveEpgMapping{ChannelId: m.ChannelID, ChannelNumber: optPositive(m.ChannelNumber), ChannelName: m.ChannelName,
		Enabled: m.Enabled, Logo: &logo, Mode: st.Mode, EpgSourceId: st.EpgSourceId, SourceName: st.SourceName, XmltvId: st.XmltvId,
		DisplayName: st.DisplayName, ShiftMinutes: st.ShiftMinutes, OrphanedSince: st.OrphanedSince, Until: st.Until,
		Preview: st.Preview, Suggestions: st.Suggestions}
	if st.Reason != nil {
		r := gen.LiveEpgMappingReason(*st.Reason)
		out.Reason = &r
	}
	if st.ShiftOrigin != nil {
		o := gen.LiveEpgMappingShiftOrigin(*st.ShiftOrigin)
		out.ShiftOrigin = &o
	}
	return out
}

func (s *server) ListLiveEpgSources(ctx context.Context, _ gen.ListLiveEpgSourcesRequestObject) (gen.ListLiveEpgSourcesResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveEPGSources.EPGSources(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ListLiveEpgSources200JSONResponse(toLiveEPGSources(list)), nil
}

func (s *server) TestLiveEpgSource(ctx context.Context, req gen.TestLiveEpgSourceRequestObject) (gen.TestLiveEpgSourceResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	w := fromLiveEPGSourceWrite(gen.LiveEpgSourceWrite{Kind: b.Kind, Name: b.Name, Enabled: b.Enabled, Url: b.Url,
		OfferSourceId: b.OfferSourceId, UploadId: b.UploadId, InputSourceId: b.InputSourceId, NaiveTimeZone: b.NaiveTimeZone,
		ShiftMinutes: b.ShiftMinutes, PreferredLanguage: b.PreferredLanguage, EveryMinutes: b.EveryMinutes,
		LocalTargets: b.LocalTargets}, adminAccountID(ctx))
	t, err := s.opts.LiveEPGSources.TestEPGSource(ctx, deref(b.EpgSourceId), w)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.TestLiveEpgSource200JSONResponse(toLiveEPGSourceTest(t)), nil
}

func (s *server) CreateLiveEpgSource(ctx context.Context, req gen.CreateLiveEpgSourceRequestObject) (gen.CreateLiveEpgSourceResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	src, err := s.opts.LiveEPGSources.CreateEPGSource(ctx, fromLiveEPGSourceWrite(deref(req.Body), adminAccountID(ctx)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CreateLiveEpgSource201JSONResponse(toLiveEPGSource(src)), nil
}

func (s *server) UpdateLiveEpgSource(ctx context.Context, req gen.UpdateLiveEpgSourceRequestObject) (gen.UpdateLiveEpgSourceResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	src, err := s.opts.LiveEPGSources.UpdateEPGSource(ctx, req.EpgSourceId, fromLiveEPGSourceWrite(deref(req.Body), adminAccountID(ctx)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveEpgSource200JSONResponse(toLiveEPGSource(src)), nil
}

func (s *server) DeleteLiveEpgSource(ctx context.Context, req gen.DeleteLiveEpgSourceRequestObject) (gen.DeleteLiveEpgSourceResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveEPGSources.DeleteEPGSource(ctx, req.EpgSourceId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveEpgSource204Response{}, nil
}

func (s *server) RefreshLiveEpgSource(ctx context.Context, req gen.RefreshLiveEpgSourceRequestObject) (gen.RefreshLiveEpgSourceResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	job, err := s.opts.LiveEPGSources.RefreshEPGSource(ctx, req.EpgSourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.RefreshLiveEpgSource202JSONResponse{JobId: job}, nil
}

func (s *server) AcceptHeldLiveEpgImport(ctx context.Context, req gen.AcceptHeldLiveEpgImportRequestObject) (gen.AcceptHeldLiveEpgImportResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	job, err := s.opts.LiveEPGSources.AcceptHeldEPGImport(ctx, req.EpgSourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.AcceptHeldLiveEpgImport202JSONResponse{JobId: job}, nil
}

func (s *server) SetLiveEpgSourceOrder(ctx context.Context, req gen.SetLiveEpgSourceOrderRequestObject) (gen.SetLiveEpgSourceOrderResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveEPGSources.SetEPGSourceOrder(ctx, append([]int64{}, deref(req.Body).EpgSourceIds...))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveEpgSourceOrder200JSONResponse(toLiveEPGSources(list)), nil
}

func (s *server) ListLiveEpgImports(ctx context.Context, req gen.ListLiveEpgImportsRequestObject) (gen.ListLiveEpgImportsResponseObject, error) {
	if err := s.liveEPGSources(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveEPGSources.EPGImports(ctx, req.EpgSourceId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.ListLiveEpgImports200JSONResponse, 0, len(list))
	for _, im := range list {
		out = append(out, toLiveEPGImport(im))
	}
	return out, nil
}

func (s *server) ListLiveEpgMappings(ctx context.Context, req gen.ListLiveEpgMappingsRequestObject) (gen.ListLiveEpgMappingsResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	offset, limit, err := radioPage(req.Params.Offset, req.Params.Limit, defaultLiveEPGMappingPage, maxLiveEPGMappingPage)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	q := model.LiveEPGMappingQuery{Q: deref(req.Params.Q), Offset: offset, Limit: limit}
	for _, m := range deref(req.Params.Mode) {
		q.Modes = append(q.Modes, string(m))
	}
	page, err := s.opts.LiveEPGMappings.EPGMappings(ctx, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveEpgMappings200JSONResponse{Items: make([]gen.LiveEpgMapping, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, m := range page.Items {
		out.Items = append(out.Items, toLiveEPGMapping(m))
	}
	c := page.Counts
	out.Counts.All, out.Counts.Auto, out.Counts.Suggested, out.Counts.Manual = c.All, c.Auto, c.Suggested, c.Manual
	out.Counts.Missing, out.Counts.None, out.Counts.Orphaned = c.Missing, c.None, c.Orphaned
	return out, nil
}

func (s *server) SetLiveEpgMapping(ctx context.Context, req gen.SetLiveEpgMappingRequestObject) (gen.SetLiveEpgMappingResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	m, err := s.opts.LiveEPGMappings.SetEPGMapping(ctx, req.ChannelId, model.LiveEPGMappingWrite{Mode: string(b.Mode),
		EPGSourceID: b.EpgSourceId, XMLTVID: b.XmltvId, ShiftMinutes: b.ShiftMinutes})
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveEpgMapping200JSONResponse(toLiveEPGMapping(m)), nil
}

func (s *server) RemoveLiveEpgMapping(ctx context.Context, req gen.RemoveLiveEpgMappingRequestObject) (gen.RemoveLiveEpgMappingResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveEPGMappings.RemoveEPGMapping(ctx, req.ChannelId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.RemoveLiveEpgMapping204Response{}, nil
}

func (s *server) AcceptLiveEpgSuggestions(ctx context.Context, req gen.AcceptLiveEpgSuggestionsRequestObject) (gen.AcceptLiveEpgSuggestionsResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	b := deref(req.Body)
	a := model.LiveEPGSuggestionAccept{ChannelIDs: append([]int64(nil), deref(b.ChannelIds)...)}
	if b.AllRank != nil {
		a.AllRank = int(*b.AllRank)
	}
	if (len(a.ChannelIDs) > 0) == (a.AllRank != 0) {
		return s.liveProblem(ctx, (&model.ValidationError{}).Add("channelIds", "exactly_one")), nil
	}
	n, err := s.opts.LiveEPGMappings.AcceptEPGSuggestions(ctx, a)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.AcceptLiveEpgSuggestions200JSONResponse{Accepted: n}, nil
}

func (s *server) RunLiveEpgAutoMapping(ctx context.Context, _ gen.RunLiveEpgAutoMappingRequestObject) (gen.RunLiveEpgAutoMappingResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveEPGMappings.RunEPGAutoMapping(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.RunLiveEpgAutoMapping200JSONResponse{Mapped: r.Mapped, Remaining: r.Remaining}, nil
}

func (s *server) SearchLiveEpgChannels(ctx context.Context, req gen.SearchLiveEpgChannelsRequestObject) (gen.SearchLiveEpgChannelsResponseObject, error) {
	if err := s.liveEPGMappings(); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	_, limit, err := radioPage(nil, req.Params.Limit, defaultLiveEPGChannelHits, maxLiveEPGChannelHits)
	q := strings.TrimSpace(req.Params.Q)
	if n := utf8.RuneCountInString(q); err == nil && (n < minLiveSearchQ || n > maxLiveSearchQ) {
		err = (&model.ValidationError{}).Add("q", "invalid_value")
	}
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveEPGMappings.SearchEPGChannels(ctx, q, limit)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.SearchLiveEpgChannels200JSONResponse, 0, len(list))
	for _, c := range list {
		out = append(out, gen.LiveEpgChannel{EpgSourceId: c.EPGSourceID, SourceName: c.SourceName, XmltvId: c.XMLTVID,
			DisplayName: c.DisplayName, Next: toLiveEPGProgrammePreviews(c.Next)})
	}
	return out, nil
}

func (e liveProblem) VisitListLiveEpgSourcesResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitTestLiveEpgSourceResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitCreateLiveEpgSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveEpgSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveEpgSourceResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitRefreshLiveEpgSourceResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitAcceptHeldLiveEpgImportResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitSetLiveEpgSourceOrderResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitListLiveEpgImportsResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e liveProblem) VisitListLiveEpgMappingsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitSetLiveEpgMappingResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitRemoveLiveEpgMappingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitAcceptLiveEpgSuggestionsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitRunLiveEpgAutoMappingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitSearchLiveEpgChannelsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
