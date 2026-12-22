package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Channel lists in guided steps (concept 34, contract 1.62.0): the tiles of a source, the channel lists,
// the draft of a source, saving and the mapping before it. The service decides and checks everything; the
// handlers only map. The logo of an entry is getAdminLiveEntryLogo (live_handlers.go).

func (e serviceProblem) VisitSearchLiveEntriesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitListLiveListSuggestionsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveSetupResponse(w http.ResponseWriter) error  { return e.visit(w) }
func (e serviceProblem) VisitSaveLiveSetupResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitListLiveListsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitSaveLiveListsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitGetLiveListMembersResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitMatchLiveEntriesResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitSetLiveGrantInterfaceResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

func (s *server) SearchLiveEntries(ctx context.Context, req gen.SearchLiveEntriesRequestObject) (gen.SearchLiveEntriesResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	page, err := s.opts.Live.SearchEntries(ctx, req.SourceId, model.LiveEntrySearch{Q: deref(b.Q), SourceGroupIDs: deref(b.SourceGroupIds),
		Theme: string(deref(b.Theme)), OnlyNew: deref(b.OnlyNew), Refs: liveRefs(b.Refs), IDsOnly: deref(b.IdsOnly),
		Offset: deref(b.Offset), Limit: deref(b.Limit)})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.SearchLiveEntries200JSONResponse{ListVersion: page.ListVersion, Total: page.Total, Matching: page.Matching,
		Entries: toLiveEntryTiles(page.Entries)}
	if page.Groups != nil {
		groups := make([]gen.LiveEntryGroup, 0, len(page.Groups))
		for _, g := range page.Groups {
			groups = append(groups, gen.LiveEntryGroup{Id: g.ID, Title: g.Title, Count: g.Count})
		}
		out.Groups = &groups
	}
	if page.Refs != nil {
		refs := make([]gen.LiveEntryRef, 0, len(page.Refs))
		for _, r := range page.Refs {
			refs = append(refs, toLiveEntryRef(r))
		}
		out.Refs = &refs
	}
	return out, nil
}

func (s *server) ListLiveListSuggestions(ctx context.Context, req gen.ListLiveListSuggestionsRequestObject) (gen.ListLiveListSuggestionsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.Live.ListSuggestions(ctx, req.SourceId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := make([]gen.LiveListSuggestion, 0, len(list))
	for _, g := range list {
		out = append(out, gen.LiveListSuggestion{Theme: gen.LiveListTheme(g.Theme), Count: g.Count, Examples: toLiveEntryTiles(g.Examples)})
	}
	return gen.ListLiveListSuggestions200JSONResponse{Suggestions: out}, nil
}

func (s *server) GetLiveSetup(ctx context.Context, req gen.GetLiveSetupRequestObject) (gen.GetLiveSetupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	setup, err := s.opts.Live.Setup(ctx, req.SourceId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.GetLiveSetup200JSONResponse{Revision: setup.Revision, Step: setup.Step, Changes: toLiveListChanges(setup.Changes),
		Mappings: make([]gen.LiveEntryMapping, 0, len(setup.Mappings))}
	if g := setup.Guide; g != nil {
		out.Guide = &gen.LiveSetupGuide{Kind: gen.LiveSetupGuideKind(g.Kind), SourceId: optID(g.SourceID)}
	}
	for _, m := range setup.Mappings {
		out.Mappings = append(out.Mappings, gen.LiveEntryMapping{Ref: toLiveEntryRef(m.Ref), EpgSourceId: optID(m.EpgSourceID),
			EpgChannelId: optString(m.EpgChannelID), EpgName: optString(m.EpgName), Pinned: trueOrNil(m.Pinned)})
	}
	return out, nil
}

func (s *server) SaveLiveSetup(ctx context.Context, req gen.SaveLiveSetupRequestObject) (gen.SaveLiveSetupResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	in := model.LiveSetup{Revision: b.Revision, Step: b.Step, Changes: fromLiveListChanges(b.Changes), Mappings: fromLiveEntryMappings(b.Mappings)}
	if g := b.Guide; g != nil {
		in.Guide = &model.LiveSetupGuideChoice{Kind: string(g.Kind), SourceID: deref(g.SourceId)}
	}
	revision, err := s.opts.Live.SaveSetup(ctx, req.SourceId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SaveLiveSetup200JSONResponse{Revision: revision}, nil
}

func (s *server) ListLiveLists(ctx context.Context, _ gen.ListLiveListsRequestObject) (gen.ListLiveListsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	lists, err := s.opts.Live.Lists(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.ListLiveLists200JSONResponse{Lists: make([]gen.LiveListOverview, 0, len(lists.Lists)), WithoutList: lists.WithoutList}
	for _, l := range lists.Lists {
		out.Lists = append(out.Lists, gen.LiveListOverview{Id: l.ID, Name: l.Name, Hidden: l.Hidden, Count: l.Count,
			First: toLiveListMembers(l.First)})
	}
	return out, nil
}

func (s *server) GetLiveListMembers(ctx context.Context, req gen.GetLiveListMembersRequestObject) (gen.GetLiveListMembersResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	members, err := s.opts.Live.ListMembers(ctx, req.GroupId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetLiveListMembers200JSONResponse{Members: toLiveListMembers(members)}, nil
}

func (s *server) SaveLiveLists(ctx context.Context, req gen.SaveLiveListsRequestObject) (gen.SaveLiveListsResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	b := req.Body
	if b.SourceId != nil && *b.SourceId < 1 {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	saved, err := s.opts.Live.SaveLists(ctx, model.LiveListsSave{SourceID: deref(b.SourceId), SetupRevision: b.SetupRevision, Changes: fromLiveListChanges(b.Changes),
		Mappings: fromLiveEntryMappings(deref(b.Mappings)), DryRun: deref(b.DryRun)})
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.SaveLiveLists200JSONResponse{Created: make([]gen.LiveListCreated, 0, len(saved.Created)), Added: saved.Added,
		Removed: saved.Removed, Removal: toLiveRemovalFacts(saved.Removal), NetworkOpen: make([]gen.LiveOpenGrant, 0, len(saved.NetworkOpen))}
	for _, c := range saved.Created {
		out.Created = append(out.Created, gen.LiveListCreated{Key: c.Key, GroupId: c.GroupID})
	}
	for _, g := range saved.NetworkOpen {
		out.NetworkOpen = append(out.NetworkOpen, gen.LiveOpenGrant{SourceId: g.SourceID, Kind: gen.LiveGrantKind(g.Kind), Count: g.Count})
	}
	return out, nil
}

func (s *server) MatchLiveEntries(ctx context.Context, req gen.MatchLiveEntriesRequestObject) (gen.MatchLiveEntriesResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	res, err := s.opts.Live.MatchEntries(ctx, fromLiveEntryRefs(req.Body.Refs), fromLiveEntryRefs(deref(req.Body.Removed)), deref(req.Body.GuideSourceId))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.MatchLiveEntries200JSONResponse{Matches: make([]gen.LiveEntryMatch, 0, len(res.Matches)), Loading: res.Loading, NeedsLoad: res.NeedsLoad}
	for _, m := range res.Matches {
		match := gen.LiveEntryMatch{Ref: toLiveEntryRef(m.Ref), Mode: gen.LiveEntryMatchMode(m.Mode), Pin: m.Pin,
			Candidates: make([]gen.LiveEpgCandidate, 0, len(m.Candidates))}
		if m.Hit != nil {
			hit := toLiveEpgCandidate(*m.Hit)
			match.Hit = &hit
		}
		for _, c := range m.Candidates {
			match.Candidates = append(match.Candidates, toLiveEpgCandidate(c))
		}
		out.Matches = append(out.Matches, match)
	}
	return out, nil
}

func (s *server) SetLiveGrantInterface(ctx context.Context, req gen.SetLiveGrantInterfaceRequestObject) (gen.SetLiveGrantInterfaceResponseObject, error) {
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	if err := s.opts.Live.SetGrantInterface(ctx, req.SourceId, req.Body.Interface); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SetLiveGrantInterface204Response{}, nil
}

func toLiveEntryRef(r model.LiveEntryRef) gen.LiveEntryRef {
	return gen.LiveEntryRef{EntryId: optID(r.EntryID), ChannelId: optID(r.ChannelID)}
}

// fromLiveEntryRefs maps references; the service checks that each names exactly one of both.
func fromLiveEntryRefs(refs []gen.LiveEntryRef) []model.LiveEntryRef {
	out := make([]model.LiveEntryRef, 0, len(refs))
	for _, r := range refs {
		out = append(out, model.LiveEntryRef{EntryID: deref(r.EntryId), ChannelID: deref(r.ChannelId)})
	}
	return out
}

// liveRefs maps an optional field of references; nil for an absent one, which is not an empty one.
func liveRefs(refs *[]gen.LiveEntryRef) []model.LiveEntryRef {
	if refs == nil {
		return nil
	}
	return fromLiveEntryRefs(*refs)
}

func fromLiveEntryMappings(list []gen.LiveEntryMapping) []model.LiveEntryMapping {
	out := make([]model.LiveEntryMapping, 0, len(list))
	for _, m := range list {
		out = append(out, model.LiveEntryMapping{Ref: model.LiveEntryRef{EntryID: deref(m.Ref.EntryId), ChannelID: deref(m.Ref.ChannelId)},
			EpgSourceID: deref(m.EpgSourceId), EpgChannelID: deref(m.EpgChannelId), EpgName: deref(m.EpgName), Pinned: deref(m.Pinned)})
	}
	return out
}

func fromLiveListChanges(c gen.LiveListChanges) model.LiveListChanges {
	out := model.LiveListChanges{DeletedGroupIDs: deref(c.DeletedGroupIds)}
	for _, l := range deref(c.Lists) {
		out.Lists = append(out.Lists, model.LiveListChange{LiveListKey: model.LiveListKey{GroupID: deref(l.GroupId), Key: deref(l.Key)},
			Name: l.Name, Hidden: l.Hidden, Add: liveRefs(l.Add), Remove: liveRefs(l.Remove), Order: liveRefs(l.Order)})
	}
	for _, k := range deref(c.ListOrder) {
		out.ListOrder = append(out.ListOrder, model.LiveListKey{GroupID: deref(k.GroupId), Key: deref(k.Key)})
	}
	return out
}

// toLiveListChanges maps the changes of a stored draft back; empty fields are absent.
func toLiveListChanges(c model.LiveListChanges) gen.LiveListChanges {
	var out gen.LiveListChanges
	refs := func(list []model.LiveEntryRef) *[]gen.LiveEntryRef {
		if len(list) == 0 {
			return nil
		}
		o := make([]gen.LiveEntryRef, 0, len(list))
		for _, r := range list {
			o = append(o, toLiveEntryRef(r))
		}
		return &o
	}
	if len(c.Lists) > 0 {
		lists := make([]gen.LiveListChange, 0, len(c.Lists))
		for _, l := range c.Lists {
			lists = append(lists, gen.LiveListChange{GroupId: optID(l.GroupID), Key: optString(l.Key), Name: l.Name, Hidden: l.Hidden,
				Add: refs(l.Add), Remove: refs(l.Remove), Order: refs(l.Order)})
		}
		out.Lists = &lists
	}
	if len(c.DeletedGroupIDs) > 0 {
		ids := append([]int64{}, c.DeletedGroupIDs...)
		out.DeletedGroupIds = &ids
	}
	if len(c.ListOrder) > 0 {
		order := make([]gen.LiveListKey, 0, len(c.ListOrder))
		for _, k := range c.ListOrder {
			order = append(order, gen.LiveListKey{GroupId: optID(k.GroupID), Key: optString(k.Key)})
		}
		out.ListOrder = &order
	}
	return out
}

func toLiveEntryQualities(list []model.LiveEntryQuality) []gen.LiveEntryQuality {
	out := make([]gen.LiveEntryQuality, 0, len(list))
	for _, q := range list {
		out = append(out, gen.LiveEntryQuality{EntryId: q.EntryID, Quality: gen.LiveQuality(q.Quality), ChannelId: optID(q.ChannelID)})
	}
	return out
}

func toLiveEntryTiles(list []model.LiveEntryTile) []gen.LiveEntryTile {
	out := make([]gen.LiveEntryTile, 0, len(list))
	for _, t := range list {
		out = append(out, gen.LiveEntryTile{Ref: toLiveEntryRef(t.Ref), ChannelId: optID(t.ChannelID), Name: t.Name,
			SourceGroupTitle: t.SourceGroupTitle, Quality: gen.LiveQuality(t.Quality), Qualities: toLiveEntryQualities(t.Qualities),
			GroupIds: append([]int64{}, t.GroupIDs...), Missing: t.Missing, New: t.New, HasLogo: t.HasLogo})
	}
	return out
}

func toLiveListMembers(list []model.LiveListMember) []gen.LiveListMember {
	out := make([]gen.LiveListMember, 0, len(list))
	for _, m := range list {
		out = append(out, gen.LiveListMember{Ref: toLiveEntryRef(m.Ref), ChannelId: m.ChannelID, Name: m.Name, Number: m.Number,
			SourceId: m.SourceID, SourceName: m.SourceName, Quality: gen.LiveQuality(m.Quality), EpgMode: gen.LiveEpgMode(m.EpgMode),
			Enabled: m.Enabled, Missing: m.Missing, HasLogo: m.HasLogo, Multicast: m.Multicast})
	}
	return out
}

func toLiveEpgCandidate(c model.LiveEpgCandidate) gen.LiveEpgCandidate {
	return gen.LiveEpgCandidate{EpgSourceId: c.EpgSourceID, EpgChannelId: c.EpgChannelID, Name: c.Name, Now: toLiveProgrammeBrief(c.Now)}
}
