package api

import (
	"context"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The series and recurring recordings of the viewers (concept 28 stage 6, contract 1.53.0, 08 2.5,
// 3.6, 11-dvr.md 2.1, 2.4, 3.5, 8.2) through Options.LiveRules; a nil service answers 501. The
// service decides every right and every ownership (rule 12, RT-12): without them model.ErrNotFound,
// the same 404 as an unknown rule. Values that only the request shape decides (a page out of range)
// answer 422 after the right, never before it. A rule never carries a search word, a person or a
// free title (AK-L-178).

// liveRules returns the session, or model.ErrNotImplemented on a server without the rules (501).
func (s *server) liveRules(ctx context.Context) (model.Session, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return model.Session{}, errNoSession
	case s.opts.LiveRules == nil:
		return model.Session{}, model.ErrNotImplemented
	}
	return session, nil
}

// liveRuleRight is the right a request needs before its values are checked: «Aufnahmen», or for
// the primary profile asking for another profile LS-14 with its own «Live-TV» (08 3.6: A-12 is for
// recordings only).
func liveRuleRight(session model.Session, profileID int64) bool {
	r := session.LiveRights()
	if profileID != 0 {
		return r.ProfileRecordings && r.TV
	}
	return r.Recordings
}

func toLiveRuleEpisode(e *model.LiveRuleEpisode) *gen.LiveRuleEpisode {
	if e == nil {
		return nil
	}
	return &gen.LiveRuleEpisode{Label: e.Label, Reliable: e.Reliable}
}

func toLiveRuleSkipped(list []model.LiveRuleSkipped) []gen.LiveRuleSkipped {
	out := make([]gen.LiveRuleSkipped, 0, len(list))
	for _, sk := range list {
		out = append(out, gen.LiveRuleSkipped{Programme: toLiveProgrammeBrief(sk.Programme), ChannelId: optInt64(sk.ChannelID),
			ChannelName: sk.ChannelName, Episode: toLiveRuleEpisode(sk.Episode), Reason: gen.LiveRuleSkippedReason(sk.Reason)})
	}
	return out
}

func toLiveRule(r model.LiveRule) gen.LiveRule {
	out := gen.LiveRule{Id: r.ID, Kind: gen.LiveRuleKind(r.Kind), Name: r.Name, State: gen.LiveRuleState(r.State),
		UpdatedAt: r.UpdatedAt.UnixMilli(), Actions: gen.LiveRuleActions{Edit: r.Actions.Edit, Delete: r.Actions.Delete,
			ClearEpisodes: r.Actions.ClearEpisodes},
		ChannelId: optInt64(r.ChannelID), ChannelName: optString(r.ChannelName), AllChannels: r.AllChannels,
		StartLocal: optString(r.StartLocal), DurationMinutes: optPositive(r.DurationMinutes), WindowFrom: optString(r.WindowFrom),
		WindowTo: optString(r.WindowTo), FirstRunOnly: optTrue(r.FirstRunOnly), MatchOnscreen: optTrue(r.MatchOnscreen),
		MatchSubtitle: optTrue(r.MatchSubtitle), PreMinutes: r.PreMinutes, PostMinutes: r.PostMinutes, KeepLast: optPositive(r.KeepLast),
		Tz: r.TZ, EpisodesDetectable: r.EpisodesDetectable, FirstRunDetectable: r.FirstRunDetectable, LimitReached: r.LimitReached}
	if r.AllChannels { // «alle Sender» names no channel
		out.ChannelId, out.ChannelName = nil, nil
	}
	if len(r.Weekdays) > 0 {
		days := r.Weekdays
		out.Weekdays = &days
	}
	if r.RetentionDays > 0 {
		d := gen.LiveRuleRetentionDays(r.RetentionDays)
		out.RetentionDays = &d
	}
	out.Counts.Scheduled, out.Counts.Recordings, out.Counts.Bytes = r.Counts.Scheduled, r.Counts.Recordings, r.Counts.Bytes
	if r.Next != nil {
		next := toLiveRecordingBrief(*r.Next)
		out.Next = &next
	}
	if r.Upcoming != nil { // set by getLiveRecordingRule only
		up := toLiveRecordingBriefs(r.Upcoming)
		out.Upcoming = &up
	}
	if r.Skipped != nil {
		sk := toLiveRuleSkipped(r.Skipped)
		out.Skipped = &sk
	}
	if o := r.OwnedBy; o != nil {
		out.OwnedByOtherProfile = &struct {
			ProfileId   int64  `json:"profileId"`
			ProfileName string `json:"profileName"`
		}{ProfileId: o.ProfileID, ProfileName: o.ProfileName}
	}
	return out
}

// fromLiveRuleCreate maps a create or preview request; the shape is checked by the service after
// the right (model.LiveRuleCreate.Validate).
func fromLiveRuleCreate(b gen.LiveRuleCreate) model.LiveRuleCreate {
	out := model.LiveRuleCreate{Kind: string(b.Kind), ProgrammeRef: deref(b.ProgrammeRef), AllChannels: deref(b.AllChannels),
		MatchOnscreen: deref(b.MatchOnscreen), MatchSubtitle: deref(b.MatchSubtitle), ChannelID: deref(b.ChannelId),
		Weekdays: deref(b.Weekdays), WindowFrom: deref(b.WindowFrom), WindowTo: deref(b.WindowTo), FirstRunOnly: deref(b.FirstRunOnly),
		StartLocal: deref(b.StartLocal), DurationMinutes: deref(b.DurationMinutes), Name: deref(b.Name), PreMinutes: b.PreMinutes,
		PostMinutes: b.PostMinutes, KeepLast: b.KeepLast}
	if b.RetentionDays != nil {
		d := int(*b.RetentionDays)
		out.RetentionDays = &d
	}
	return out
}

func fromLiveRuleUpdate(b gen.LiveRuleUpdate) model.LiveRuleUpdate {
	out := model.LiveRuleUpdate{ProgrammeRef: deref(b.ProgrammeRef), Name: b.Name, AllChannels: b.AllChannels, ChannelID: b.ChannelId,
		Weekdays: b.Weekdays, StartLocal: b.StartLocal, DurationMinutes: b.DurationMinutes, WindowFrom: b.WindowFrom, WindowTo: b.WindowTo,
		FirstRunOnly: b.FirstRunOnly, MatchOnscreen: b.MatchOnscreen, MatchSubtitle: b.MatchSubtitle, PreMinutes: b.PreMinutes,
		PostMinutes: b.PostMinutes, KeepLast: b.KeepLast}
	if b.Kind != nil {
		out.Kind = string(*b.Kind)
	}
	if b.RetentionDays != nil {
		d := int(*b.RetentionDays)
		out.RetentionDays = &d
	}
	if b.UpdatedAt != nil {
		t := time.UnixMilli(*b.UpdatedAt)
		out.UpdatedAt = &t
	}
	return out
}

func (s *server) ListLiveRecordingRules(ctx context.Context, req gen.ListLiveRecordingRulesRequestObject) (gen.ListLiveRecordingRulesResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	q := model.LiveRuleQuery{ProfileID: deref(pr.ProfileId)}
	if pr.Kind != nil {
		q.Kind = string(*pr.Kind)
	}
	q.Offset, q.Limit, err = radioPage(pr.Offset, pr.Limit, defaultLiveRecordingPage, maxLiveRecordingPage)
	if err == nil {
		err = q.Validate()
	}
	if err != nil {
		if !liveRuleRight(session, q.ProfileID) {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	page, err := s.opts.LiveRules.Rules(ctx, session, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveRecordingRules200JSONResponse{Items: make([]gen.LiveRule, 0, len(page.Items)), Total: page.Total, Offset: page.Offset}
	for _, r := range page.Items {
		out.Items = append(out.Items, toLiveRule(r))
	}
	return out, nil
}

func (s *server) PreviewLiveRecordingRule(ctx context.Context, req gen.PreviewLiveRecordingRuleRequestObject) (gen.PreviewLiveRecordingRuleResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	p, err := s.opts.LiveRules.Preview(ctx, session, deref(req.Params.RuleId), fromLiveRuleCreate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.PreviewLiveRecordingRule200JSONResponse{Upcoming: make([]gen.LiveRulePreviewItem, 0, len(p.Upcoming)),
		Skipped: toLiveRuleSkipped(p.Skipped), EpisodesDetectable: p.EpisodesDetectable, FirstRunDetectable: p.FirstRunDetectable,
		LimitReached: p.LimitReached, Warnings: toLiveWarnings(p.Warnings), DropsOnKeepLast: p.DropsOnKeepLast}
	for _, it := range p.Upcoming {
		out.Upcoming = append(out.Upcoming, gen.LiveRulePreviewItem{Start: it.Start.UnixMilli(), End: it.End.UnixMilli(),
			ChannelId: optInt64(it.ChannelID), ChannelName: it.ChannelName, Title: it.Title, Subtitle: optString(it.Subtitle),
			Episode: toLiveRuleEpisode(it.Episode), ExpectedBytes: it.ExpectedBytes})
	}
	out.Channels = make([]struct {
		Id   int64  `json:"id"`
		Name string `json:"name"`
	}, 0, len(p.Channels))
	for _, c := range p.Channels {
		out.Channels = append(out.Channels, struct {
			Id   int64  `json:"id"`
			Name string `json:"name"`
		}{Id: c.ID, Name: c.Name})
	}
	return out, nil
}

func (s *server) CreateLiveRecordingRule(ctx context.Context, req gen.CreateLiveRecordingRuleRequestObject) (gen.CreateLiveRecordingRuleResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveRules.Create(ctx, session, fromLiveRuleCreate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if !c.Created { // the same rule existed already (RD-10)
		return gen.CreateLiveRecordingRule200JSONResponse(toLiveRule(c.Rule)), nil
	}
	return gen.CreateLiveRecordingRule201JSONResponse(toLiveRule(c.Rule)), nil
}

func (s *server) GetLiveRecordingRule(ctx context.Context, req gen.GetLiveRecordingRuleRequestObject) (gen.GetLiveRecordingRuleResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveRules.Rule(ctx, session, req.RuleId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveRecordingRule200JSONResponse(toLiveRule(r)), nil
}

func (s *server) UpdateLiveRecordingRule(ctx context.Context, req gen.UpdateLiveRecordingRuleRequestObject) (gen.UpdateLiveRecordingRuleResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveRules.Update(ctx, session, req.RuleId, fromLiveRuleUpdate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.UpdateLiveRecordingRule200JSONResponse(toLiveRule(r)), nil
}

func (s *server) DeleteLiveRecordingRule(ctx context.Context, req gen.DeleteLiveRecordingRuleRequestObject) (gen.DeleteLiveRecordingRuleResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	mode := model.LiveRuleKeepRecordings
	if req.Params.Recordings != nil {
		mode = string(*req.Params.Recordings)
	}
	if mode != model.LiveRuleKeepRecordings && mode != model.LiveRuleDeleteRecordings {
		// The order of AK-L-346: the right, then the object (only an own rule), then the value.
		err := error((&model.ValidationError{}).Add("recordings", "invalid_value"))
		if !liveRuleRight(session, 0) {
			err = model.ErrNotFound
		} else if r, rerr := s.opts.LiveRules.Rule(ctx, session, req.RuleId); rerr != nil {
			err = rerr
		} else if r.OwnedBy != nil {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveRules.Delete(ctx, session, req.RuleId, mode == model.LiveRuleDeleteRecordings); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveRecordingRule204Response{}, nil
}

func (s *server) ClearLiveRuleEpisodes(ctx context.Context, req gen.ClearLiveRuleEpisodesRequestObject) (gen.ClearLiveRuleEpisodesResponseObject, error) {
	session, err := s.liveRules(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	if err := s.opts.LiveRules.ClearEpisodes(ctx, session, req.RuleId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ClearLiveRuleEpisodes204Response{}, nil
}

func (e liveProblem) VisitListLiveRecordingRulesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitPreviewLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitCreateLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitUpdateLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitDeleteLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitClearLiveRuleEpisodesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
