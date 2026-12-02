package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The private recordings of the viewers (concept 28 stage 5, contract 1.52.0, 08 2.4, 3.5, 11-dvr.md,
// ADR 0053) through Options.LiveRecordings; a nil service answers 501. The service decides every
// right and every ownership (rule 12, RT-12): without them model.ErrNotFound, the same 404 as an
// unknown recording. Values that only the request shape decides (a page out of range) answer 422
// after the right, never before it. No answer carries a source, an address or another profile's
// progress.

// Page bounds of listLiveRecordings and listProfileLiveRecordings, and the most ids of
// deleteLiveRecordings (08 3.5).
const (
	defaultLiveRecordingPage = 50
	maxLiveRecordingPage     = 100
	maxLiveRecordingDeletes  = 200
)

// liveRecordings returns the session and the recording service, or model.ErrNotImplemented on a
// server without it (501).
func (s *server) liveRecordings(ctx context.Context) (model.Session, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return model.Session{}, errNoSession
	case s.opts.LiveRecordings == nil:
		return model.Session{}, model.ErrNotImplemented
	}
	return session, nil
}

// liveRecordingRight is the right a request needs before its values are checked: «Aufnahmen», or
// for the primary profile asking for another profile the page LS-14 (A-12).
func liveRecordingRight(session model.Session, profileID int64) bool {
	r := session.LiveRights()
	if profileID != 0 {
		return r.ProfileRecordings
	}
	return r.Recordings
}

func toLiveOutOfStreamTracks(list []model.LiveOutOfStreamTrack) *[]gen.LiveOutOfStreamTrack {
	if len(list) == 0 {
		return nil
	}
	out := make([]gen.LiveOutOfStreamTrack, 0, len(list))
	for _, t := range list {
		out = append(out, gen.LiveOutOfStreamTrack{Kind: gen.LiveOutOfStreamTrackKind(t.Kind), Language: optString(t.Language)})
	}
	return &out
}

func toLiveWarningKinds(list []string) *[]gen.LiveWarningKind {
	if len(list) == 0 {
		return nil
	}
	out := make([]gen.LiveWarningKind, 0, len(list))
	for _, k := range list {
		out = append(out, gen.LiveWarningKind(k))
	}
	return &out
}

func toLiveRecordingBrief(r model.LiveRecordingBrief) gen.LiveRecordingBrief {
	a := r.Actions
	out := gen.LiveRecordingBrief{Id: r.ID, Kind: gen.LiveRecordingKind(r.Kind), State: gen.LiveRecordingState(r.State), Rev: r.Rev,
		CreatedAt: r.CreatedAt.UnixMilli(), Title: r.Title, Subtitle: optString(r.Subtitle), ChannelId: optInt64(r.ChannelID),
		ChannelName: r.ChannelName, ChannelNumber: optPositive(r.ChannelNumber), Start: r.Start.UnixMilli(), End: optMs(r.End),
		PreMinutes: &r.PreMinutes, PostMinutes: &r.PostMinutes, UntilStopped: optTrue(r.UntilStopped), Bytes: &r.Bytes,
		ExpectedBytes: r.ExpectedBytes, Warnings: toLiveWarningKinds(r.Warnings), AdjustedFrom: optMs(r.AdjustedFrom),
		Image: liveProgrammeImage(r.ImageKey), FilesMissing: optTrue(r.FilesMissing),
		OutOfStreamTracks: toLiveOutOfStreamTracks(r.OutOfStreamTracks),
		Actions: gen.LiveRecordingActions{Play: a.Play, Resume: a.Resume, Delete: a.Delete, Stop: a.Stop, Extend: a.Extend, Edit: a.Edit,
			Retention: a.Retention},
		Retention: gen.LiveRecordingRetention{Mode: gen.LiveRecordingRetentionMode(r.Retention.Mode), DeleteAt: optMs(r.Retention.DeleteAt),
			KeepLast: optPositive(r.Retention.KeepLast)},
		RuleId: optString(r.RuleID), RuleName: optString(r.RuleName), EpisodeReliable: r.EpisodeReliable,
		ProgrammeRef: optString(r.ProgrammeRef)}
	if r.RuleKind != "" { // stage 6 (contract 1.53.0)
		k := gen.LiveRuleKind(r.RuleKind)
		out.RuleKind = &k
	}
	if r.Retention.Days > 0 {
		d := gen.LiveRecordingRetentionDays(r.Retention.Days)
		out.Retention.Days = &d
	}
	if p := r.Progress; p != nil {
		out.Progress = &struct {
			PositionMs int64 `json:"positionMs"`
			Watched    bool  `json:"watched"`
		}{PositionMs: p.Position.Milliseconds(), Watched: p.Watched}
	}
	if r.FailReason != "" {
		v := gen.LiveRecordingBriefFailReason(r.FailReason)
		out.FailReason = &v
	}
	if r.CancelReason != "" {
		v := gen.LiveRecordingBriefCancelReason(r.CancelReason)
		out.CancelReason = &v
	}
	if r.MatchState != "" {
		v := gen.LiveRecordingBriefMatchState(r.MatchState)
		out.MatchState = &v
	}
	return out
}

func toLiveRecordingBriefs(list []model.LiveRecordingBrief) []gen.LiveRecordingBrief {
	out := make([]gen.LiveRecordingBrief, 0, len(list))
	for _, r := range list {
		out = append(out, toLiveRecordingBrief(r))
	}
	return out
}

// toLiveRecording maps the detail: the brief part through JSON (gen.LiveRecording flattens the
// allOf with its own enum types, the wire form is the same), then the detail fields.
func toLiveRecording(r model.LiveRecording) (gen.LiveRecording, error) {
	var out gen.LiveRecording
	b, err := json.Marshal(toLiveRecordingBrief(r.LiveRecordingBrief))
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		return gen.LiveRecording{}, err
	}
	out.Description = optString(r.Description)
	out.Gaps = make([]gen.LiveRecordingGap, 0, len(r.Gaps))
	for _, g := range r.Gaps {
		out.Gaps = append(out.Gaps, gen.LiveRecordingGap{From: g.From.UnixMilli(), To: optMs(g.To), Reason: gen.LiveRecordingGapReason(g.Reason)})
	}
	if len(r.Audio) > 0 || len(r.Subtitles) > 0 {
		audio, subs := toLiveTracks(r.Audio), toLiveTracks(r.Subtitles)
		out.Tracks = &struct {
			Audio     *[]gen.LiveTrack `json:"audio,omitempty"`
			Subtitles *[]gen.LiveTrack `json:"subtitles,omitempty"`
		}{Audio: &audio, Subtitles: &subs}
	}
	if len(r.SourceSwitches) > 0 {
		sw := make([]int64, 0, len(r.SourceSwitches))
		for _, t := range r.SourceSwitches {
			sw = append(sw, t.UnixMilli())
		}
		out.SourceSwitches = &sw
	}
	if len(r.Candidates) > 0 {
		c := toLiveProgrammeBriefs(r.Candidates)
		out.Candidates = &c
	}
	if o := r.OwnedBy; o != nil {
		out.OwnedByOtherProfile = &struct {
			ProfileId   int64  `json:"profileId"`
			ProfileName string `json:"profileName"`
		}{ProfileId: o.ProfileID, ProfileName: o.ProfileName}
	}
	return out, nil
}

func toLiveWarnings(list []model.LiveWarning) []gen.LiveWarning {
	out := make([]gen.LiveWarning, 0, len(list))
	for _, w := range list {
		gw := gen.LiveWarning{Kind: gen.LiveWarningKind(w.Kind), Severity: gen.LiveWarningSeverity(w.Severity), FreeBytes: w.FreeBytes,
			NeededBytes: w.NeededBytes, OtherRecordingId: optString(w.OtherRecordingID)}
		if len(w.RecordingIDs) > 0 {
			ids := w.RecordingIDs
			gw.RecordingIds = &ids
		}
		out = append(out, gw)
	}
	return out
}

// fromLiveRecordingCreate maps a create or preview request; the shape is checked by the service
// after the right (model.LiveRecordingCreate.Validate).
func fromLiveRecordingCreate(b gen.LiveRecordingCreate) model.LiveRecordingCreate {
	out := model.LiveRecordingCreate{Kind: string(b.Kind), ChannelID: deref(b.ChannelId), ProgrammeRef: deref(b.ProgrammeRef),
		Name: deref(b.Name), PreMinutes: b.PreMinutes, PostMinutes: b.PostMinutes}
	if b.Until != nil {
		out.Until = string(*b.Until)
	}
	if b.Start != nil {
		out.Start = time.UnixMilli(*b.Start)
	}
	if b.End != nil {
		out.End = time.UnixMilli(*b.End)
	}
	if b.RetentionDays != nil {
		d := int(*b.RetentionDays)
		out.RetentionDays = &d
	}
	return out
}

func fromLiveRecordingUpdate(b gen.LiveRecordingUpdate) model.LiveRecordingUpdate {
	out := model.LiveRecordingUpdate{PreMinutes: b.PreMinutes, PostMinutes: b.PostMinutes, ChannelID: b.ChannelId, Rev: b.Rev,
		Keep: b.Keep, ExtendToProgrammeEnd: deref(b.ExtendToProgrammeEnd), ChooseCandidate: deref(b.ChooseCandidate)}
	if b.Start != nil {
		t := time.UnixMilli(*b.Start)
		out.Start = &t
	}
	if b.End != nil {
		t := time.UnixMilli(*b.End)
		out.End = &t
	}
	if b.RetentionDays != nil {
		d := int(*b.RetentionDays)
		out.RetentionDays = &d
	}
	for _, k := range deref(b.Acknowledge) {
		out.Acknowledge = append(out.Acknowledge, string(k))
	}
	return out
}

func (s *server) ListLiveRecordings(ctx context.Context, req gen.ListLiveRecordingsRequestObject) (gen.ListLiveRecordingsResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	pr := req.Params
	offset, limit, err := radioPage(pr.Offset, pr.Limit, defaultLiveRecordingPage, maxLiveRecordingPage)
	if err != nil {
		if !liveRecordingRight(session, deref(pr.ProfileId)) {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	q := model.LiveRecordingQuery{View: model.LiveRecViewLibrary, ProfileID: deref(pr.ProfileId), Q: deref(pr.Q), Sort: model.LiveRecSorts[0],
		Offset: offset, Limit: limit}
	if pr.View != nil {
		q.View = string(*pr.View)
	}
	if pr.Sort != nil {
		q.Sort = string(*pr.Sort)
	}
	for _, st := range deref(pr.State) {
		q.States = append(q.States, string(st))
	}
	for _, k := range deref(pr.Kind) {
		q.Kinds = append(q.Kinds, string(k))
	}
	q.RuleID = deref(pr.RuleId) // stage 6: one own rule
	page, err := s.opts.LiveRecordings.Recordings(ctx, session, q)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveRecordings200JSONResponse{Items: toLiveRecordingBriefs(page.Items), Total: page.Total, Offset: page.Offset}
	c := page.Counts
	out.Counts.All, out.Counts.Recording, out.Counts.Completed, out.Counts.Incomplete, out.Counts.Failed =
		c.All, c.Recording, c.Completed, c.Incomplete, c.Failed
	if len(page.Series) > 0 { // stage 6: the stacks of LS-08
		series := make([]gen.LiveRecordingSeries, 0, len(page.Series))
		for _, sr := range page.Series {
			series = append(series, gen.LiveRecordingSeries{RuleId: sr.RuleID, Title: sr.Title, Count: sr.Count, Bytes: &sr.Bytes,
				LatestStart: optMs(sr.LatestStart), NewCount: sr.NewCount, IncompleteCount: &sr.IncompleteCount,
				KeepLast: optPositive(sr.KeepLast), ChannelId: optInt64(sr.ChannelID), ChannelName: optString(sr.ChannelName),
				ChannelNumber: optPositive(sr.ChannelNumber), Image: liveProgrammeImage(sr.ImageKey)})
			if sr.ChannelID != 0 { // the logo as LiveChannel.logo has it
				logo := liveLogo(sr.ChannelID, sr.LogoHash)
				series[len(series)-1].ChannelLogo = &logo
			}
		}
		out.Series = &series
	}
	return out, nil
}

func (s *server) GetLiveRecordingUsage(ctx context.Context, req gen.GetLiveRecordingUsageRequestObject) (gen.GetLiveRecordingUsageResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	u, err := s.opts.LiveRecordings.Usage(ctx, session, deref(req.Params.ProfileId))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.GetLiveRecordingUsage200JSONResponse{QuotaBytes: u.QuotaBytes, OwnBytes: u.OwnBytes, OtherProfilesBytes: u.OtherProfilesBytes,
		FreeBytes: u.FreeBytes, ScheduledBytes: u.ScheduledBytes}, nil
}

func (s *server) PreviewLiveRecording(ctx context.Context, req gen.PreviewLiveRecordingRequestObject) (gen.PreviewLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	p, err := s.opts.LiveRecordings.Preview(ctx, session, fromLiveRecordingCreate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.PreviewLiveRecording200JSONResponse{Start: p.Start.UnixMilli(), End: p.End.UnixMilli(), StartsNow: optTrue(p.StartsNow),
		ExpectedBytes: p.ExpectedBytes, Warnings: toLiveWarnings(p.Warnings)}
	out.Defaults.PreMinutes, out.Defaults.PostMinutes = p.Defaults.PreMinutes, p.Defaults.PostMinutes
	out.Defaults.RetentionDays = gen.LiveRetentionSuggestion(p.Defaults.RetentionDays)
	return out, nil
}

func (s *server) CreateLiveRecording(ctx context.Context, req gen.CreateLiveRecordingRequestObject) (gen.CreateLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := s.opts.LiveRecordings.Create(ctx, session, fromLiveRecordingCreate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := toLiveRecording(c.Recording)
	if err != nil {
		return nil, err
	}
	body := gen.LiveRecordingCreated{Recording: r, Warnings: toLiveWarnings(c.Warnings)}
	if !c.Created { // the same recording existed already (RD-10)
		return gen.CreateLiveRecording200JSONResponse(body), nil
	}
	return gen.CreateLiveRecording201JSONResponse(body), nil
}

func (s *server) DeleteLiveRecordings(ctx context.Context, req gen.DeleteLiveRecordingsRequestObject) (gen.DeleteLiveRecordingsResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	ids := deref(req.Body).Ids
	if len(ids) == 0 || len(ids) > maxLiveRecordingDeletes {
		err := error((&model.ValidationError{}).Add("ids", "invalid_value"))
		if !liveRecordingRight(session, 0) {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	d, err := s.opts.LiveRecordings.DeleteMany(ctx, session, ids)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.DeleteLiveRecordings200JSONResponse{Deleted: d.Deleted}
	out.Skipped = make([]struct {
		Id     string                                 `json:"id"`
		Reason gen.LiveRecordingsDeletedSkippedReason `json:"reason"`
	}, 0, len(d.Skipped))
	for _, sk := range d.Skipped {
		out.Skipped = append(out.Skipped, struct {
			Id     string                                 `json:"id"`
			Reason gen.LiveRecordingsDeletedSkippedReason `json:"reason"`
		}{Id: sk.ID, Reason: gen.LiveRecordingsDeletedSkippedReason(sk.Reason)})
	}
	return out, nil
}

func (s *server) GetLiveRecording(ctx context.Context, req gen.GetLiveRecordingRequestObject) (gen.GetLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveRecordings.Recording(ctx, session, req.RecordingId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out, err := toLiveRecording(r)
	if err != nil {
		return nil, err
	}
	return gen.GetLiveRecording200JSONResponse(out), nil
}

func (s *server) UpdateLiveRecording(ctx context.Context, req gen.UpdateLiveRecordingRequestObject) (gen.UpdateLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveRecordings.Update(ctx, session, req.RecordingId, fromLiveRecordingUpdate(deref(req.Body)))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out, err := toLiveRecording(r)
	if err != nil {
		return nil, err
	}
	return gen.UpdateLiveRecording200JSONResponse(out), nil
}

func (s *server) DeleteLiveRecording(ctx context.Context, req gen.DeleteLiveRecordingRequestObject) (gen.DeleteLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	// skip (contract 1.53.0) is not handed on: an appointment of a rule is left out with or without
	// it (interpretation Z-7), every other row is deleted as before.
	if err := s.opts.LiveRecordings.Delete(ctx, session, req.RecordingId); err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveRecording204Response{}, nil
}

func (s *server) StopLiveRecording(ctx context.Context, req gen.StopLiveRecordingRequestObject) (gen.StopLiveRecordingResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	r, err := s.opts.LiveRecordings.Stop(ctx, session, req.RecordingId)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out, err := toLiveRecording(r)
	if err != nil {
		return nil, err
	}
	return gen.StopLiveRecording200JSONResponse(out), nil
}

func (s *server) ListLiveRecordingWarnings(ctx context.Context, _ gen.ListLiveRecordingWarningsRequestObject) (gen.ListLiveRecordingWarningsResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := s.opts.LiveRecordings.Warnings(ctx, session)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListLiveRecordingWarnings200JSONResponse{Items: make([]gen.LiveRecordingWarnings, 0, len(list)), Total: len(list)}
	for _, w := range list {
		out.Items = append(out.Items, gen.LiveRecordingWarnings{Recording: toLiveRecordingBrief(w.Recording), Warnings: toLiveWarnings(w.Warnings)})
	}
	return out, nil
}

func (s *server) ListProfileLiveRecordings(ctx context.Context, req gen.ListProfileLiveRecordingsRequestObject) (gen.ListProfileLiveRecordingsResponseObject, error) {
	session, err := s.liveRecordings(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	offset, limit, err := radioPage(req.Params.Offset, req.Params.Limit, defaultLiveRecordingPage, maxLiveRecordingPage)
	if err != nil {
		if !session.LiveRights().ProfileRecordings {
			err = model.ErrNotFound
		}
		return s.liveProblem(ctx, err), nil
	}
	list, total, err := s.opts.LiveRecordings.ProfileRecordings(ctx, session, offset, limit)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := gen.ListProfileLiveRecordings200JSONResponse{Items: make([]gen.LiveProfileRecordings, 0, len(list)), Total: total, Offset: offset}
	for _, p := range list {
		item := gen.LiveProfileRecordings{ProfileId: p.ProfileID, Name: p.Name, Count: p.Count, Bytes: p.Bytes, Scheduled: p.Scheduled,
			Rules: p.Rules}
		if p.Accent != "" {
			a := gen.Accent(p.Accent)
			item.Accent = &a
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// GetProfileLiveUsage answers the number and the size of a profile's recordings for the dialog
// that deletes it (x-visibility account, DR-04); the service checks the primary profile and the
// account.
func (s *server) GetProfileLiveUsage(ctx context.Context, req gen.GetProfileLiveUsageRequestObject) (gen.GetProfileLiveUsageResponseObject, error) {
	session, ok := sessionFrom(ctx)
	switch {
	case !ok:
		return s.problem(ctx, errNoSession), nil
	case s.opts.ProfileLiveUsage == nil:
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	u, err := s.opts.ProfileLiveUsage.ProfileLiveUsage(ctx, session, req.Id)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetProfileLiveUsage200JSONResponse{Recordings: u.Recordings, Bytes: u.Bytes}, nil
}

func (e liveProblem) VisitListLiveRecordingsResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitGetLiveRecordingUsageResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitPreviewLiveRecordingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitCreateLiveRecordingResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveRecordingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitGetLiveRecordingResponse(w http.ResponseWriter) error    { return e.visit(w) }
func (e liveProblem) VisitUpdateLiveRecordingResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitDeleteLiveRecordingResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitStopLiveRecordingResponse(w http.ResponseWriter) error   { return e.visit(w) }
func (e liveProblem) VisitListLiveRecordingWarningsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitListProfileLiveRecordingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetProfileLiveUsageResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
