package api

import (
	"context"
	"net/http"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The TV recordings, concept 32 (contract 1.60.0). The administration (package 2 and the activity
// of package 3b): the recording folder, the quotas and what the recordings do now, without titles;
// x-visibility admin, the middleware lets only an administrator with the primary profile through.
// The viewers (package 3b): ordering, the lists, the details, cancelling and stopping, the
// storage; x-visibility scoped. The service decides every right (rule 12); a handler only maps.

func (e serviceProblem) VisitGetLiveRecordingSettingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitUpdateLiveRecordingSettingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitListLiveRecordingAccountsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSetLiveRecordingQuotaResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveRecordingActivityResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitListLiveRecordingsResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitCreateLiveRecordingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveRecordingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitStopLiveRecordingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitDeleteLiveRecordingResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitGetLiveRecordingStorageResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitListLiveRecordingRulesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitCreateLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitDeleteLiveRecordingRuleResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

// writeRecordingFolder answers a folder that fails a check of K32-S-01: 409
// recording_folder_invalid with the failed checks.
func (p problems) writeRecordingFolder(w http.ResponseWriter, r *http.Request, fe *model.RecordingFolderError) {
	body := problemBody(r, http.StatusConflict, "recording_folder_invalid",
		"The folder fails a check of the recording folder; nothing was stored.", nil, nil)
	checks := make([]gen.LiveRecordingFolderCheckName, 0, len(fe.Failed))
	for _, c := range fe.Failed {
		checks = append(checks, gen.LiveRecordingFolderCheckName(c))
	}
	body.RecordingChecks = &checks
	p.send(w, http.StatusConflict, body)
}

func (s *server) GetLiveRecordingSettings(ctx context.Context, _ gen.GetLiveRecordingSettingsRequestObject) (gen.GetLiveRecordingSettingsResponseObject, error) {
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	st, err := s.opts.Recording.Settings(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetLiveRecordingSettings200JSONResponse(toLiveRecordingSettings(st)), nil
}

func (s *server) UpdateLiveRecordingSettings(ctx context.Context, req gen.UpdateLiveRecordingSettingsRequestObject) (gen.UpdateLiveRecordingSettingsResponseObject, error) {
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	in := model.RecordingSettingsInput{QuotaDefaultGb: req.Body.QuotaDefaultGb}
	if f := req.Body.Folder; f != nil {
		in.Folder = &model.RecordingFolderInput{RootID: f.RootId}
		if f.Rel != nil {
			in.Folder.Rel = *f.Rel
		}
	}
	st, err := s.opts.Recording.UpdateSettings(ctx, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.UpdateLiveRecordingSettings200JSONResponse(toLiveRecordingSettings(st)), nil
}

func (s *server) ListLiveRecordingAccounts(ctx context.Context, _ gen.ListLiveRecordingAccountsRequestObject) (gen.ListLiveRecordingAccountsResponseObject, error) {
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	list, err := s.opts.Recording.Accounts(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := make(gen.ListLiveRecordingAccounts200JSONResponse, 0, len(list))
	for _, a := range list {
		out = append(out, toLiveRecordingAccount(a))
	}
	return out, nil
}

// Nullable fields of the quota body, by their contract names (pickUpdateNulls): quotaGb null
// returns the account to the default, a missing quotaGb is refused.
var recordingQuotaNullFields = []string{"quotaGb"}

func (s *server) SetLiveRecordingQuota(ctx context.Context, req gen.SetLiveRecordingQuotaRequestObject) (gen.SetLiveRecordingQuotaResponseObject, error) {
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	if nulls, _ := ctx.Value(pickNullsKey{}).(map[string]bool); req.Body.QuotaGb == nil && !nulls["quotaGb"] {
		return s.problem(ctx, (&model.ValidationError{}).Add("quotaGb", "required")), nil
	}
	a, err := s.opts.Recording.SetQuota(ctx, req.AccountId, req.Body.QuotaGb)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SetLiveRecordingQuota200JSONResponse(toLiveRecordingAccount(a)), nil
}

func toLiveRecordingSettings(st model.RecordingSettings) gen.LiveRecordingSettings {
	out := gen.LiveRecordingSettings{State: gen.LiveRecordingFolderState(st.State), QuotaDefaultGb: st.QuotaDefaultGb,
		UsedBytes: st.UsedBytes, UnknownFiles: &st.UnknownFiles, UnknownBytes: &st.UnknownBytes,
		Checks: make([]gen.LiveRecordingFolderCheck, 0, len(st.Checks)), Warnings: make([]gen.LiveRecordingFolderWarning, 0, len(st.Warnings))}
	if f := st.Folder; f != nil {
		out.Folder = &gen.LiveRecordingFolder{RootPath: f.RootPath, Rel: f.Rel, Path: f.Path}
		if f.RootID != "" {
			id := f.RootID
			out.Folder.RootId = &id
		}
	}
	for _, c := range st.Checks {
		out.Checks = append(out.Checks, gen.LiveRecordingFolderCheck{Check: gen.LiveRecordingFolderCheckName(c.Check),
			Result: gen.LiveRecordingFolderCheckResult(c.Result)})
	}
	for _, w := range st.Warnings {
		out.Warnings = append(out.Warnings, gen.LiveRecordingFolderWarning(w))
	}
	if st.FreeBytes >= 0 && st.TotalBytes >= 0 {
		free, total := st.FreeBytes, st.TotalBytes
		out.FreeBytes, out.TotalBytes = &free, &total
	}
	return out
}

func toLiveRecordingAccount(a model.RecordingAccount) gen.LiveRecordingAccount {
	return gen.LiveRecordingAccount{AccountId: a.ID, Email: a.Email, QuotaGb: a.QuotaGb, QuotaCustom: a.Custom,
		UsedBytes: a.UsedBytes, Recordings: a.Recordings, Rules: a.Rules}
}

func (s *server) GetLiveRecordingActivity(ctx context.Context, _ gen.GetLiveRecordingActivityRequestObject) (gen.GetLiveRecordingActivityResponseObject, error) {
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotImplemented), nil
	}
	act, err := s.opts.Recording.Activity(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	entries := func(list []model.RecordingActivityEntry) []gen.LiveRecordingActivityEntry {
		out := make([]gen.LiveRecordingActivityEntry, 0, len(list))
		for _, e := range list {
			g := gen.LiveRecordingActivityEntry{ChannelName: e.ChannelName, ChannelNumber: optInt(e.ChannelNumber),
				AccountId: e.AccountID, Email: e.Email, Start: e.Start.UTC(), End: e.End.UTC(),
				State: gen.LiveRecordingState(e.State), NotRunHere: e.NotRunHere, EndedAt: optTime(e.EndedAt)}
			g.Reason, g.WaitReason = recordingReasons(e.State, e.Reason)
			out = append(out, g)
		}
		return out
	}
	return gen.GetLiveRecordingActivity200JSONResponse{Active: entries(act.Active), Planned: entries(act.Planned),
		Problems: entries(act.Problems)}, nil
}

// The viewers. Without the service every operation answers 404, like without the TV right.

func (s *server) ListLiveRecordings(ctx context.Context, req gen.ListLiveRecordingsRequestObject) (gen.ListLiveRecordingsResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	in := model.RecordingListQuery{View: string(req.Params.View), Series: deref(req.Params.Series), Cursor: deref(req.Params.Cursor),
		Limit: deref(req.Params.Limit), Q: req.Params.Q}
	if m := req.Params.Media; m != nil {
		media := string(*m)
		in.Media = &media
	}
	list, err := s.opts.Recording.FindRecordings(ctx, requestFrom(ctx), session, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.ListLiveRecordings200JSONResponse{Items: make([]gen.LiveRecording, 0, len(list.Items)), Total: list.Total,
		NextCursor: optString(list.NextCursor)}
	for _, rec := range list.Items {
		out.Items = append(out.Items, toLiveRecording(rec))
	}
	return out, nil
}

func (s *server) CreateLiveRecording(ctx context.Context, req gen.CreateLiveRecordingRequestObject) (gen.CreateLiveRecordingResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	in := model.RecordingInput{ChannelID: req.Body.ChannelId, ProgrammeStart: req.Body.ProgrammeStart, Instant: deref(req.Body.Instant)}
	if m := req.Body.Minutes; m != nil {
		minutes := int(*m)
		in.Minutes = &minutes
	}
	rec, created, err := s.opts.Recording.Create(ctx, requestFrom(ctx), session, in)
	switch {
	case err != nil:
		return s.problem(ctx, err), nil
	case rec == nil:
		return gen.CreateLiveRecording202Response{}, nil // the order stands, the profile may not see it (O-4)
	case created:
		return gen.CreateLiveRecording201JSONResponse(toLiveRecording(*rec)), nil
	}
	return gen.CreateLiveRecording200JSONResponse(toLiveRecording(*rec)), nil
}

func (s *server) GetLiveRecording(ctx context.Context, req gen.GetLiveRecordingRequestObject) (gen.GetLiveRecordingResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	rec, err := s.opts.Recording.Recording(ctx, requestFrom(ctx), session, req.RecordingId)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetLiveRecording200JSONResponse(toLiveRecording(rec)), nil
}

func (s *server) StopLiveRecording(ctx context.Context, req gen.StopLiveRecordingRequestObject) (gen.StopLiveRecordingResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if err := s.opts.Recording.StopRecording(ctx, requestFrom(ctx), session, req.RecordingId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.StopLiveRecording204Response{}, nil
}

func (s *server) DeleteLiveRecording(ctx context.Context, req gen.DeleteLiveRecordingRequestObject) (gen.DeleteLiveRecordingResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if err := s.opts.Recording.DeleteRecording(ctx, requestFrom(ctx), session, req.RecordingId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveRecording204Response{}, nil
}

func (s *server) GetLiveRecordingStorage(ctx context.Context, _ gen.GetLiveRecordingStorageRequestObject) (gen.GetLiveRecordingStorageResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	st, err := s.opts.Recording.Storage(ctx, session)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.GetLiveRecordingStorage200JSONResponse{UsedBytes: st.UsedBytes, QuotaBytes: st.QuotaBytes, AvailableBytes: st.AvailableBytes,
		Level: gen.LiveRecordingLevel(st.Level), State: gen.LiveRecordingFolderState(st.State)}, nil
}

// recordingReasons splits the one reason of a recording by its state: what a waiting recording
// waits for, and why another one ended as it did.
func recordingReasons(state, reason string) (*gen.LiveRecordingReason, *gen.LiveRecordingWaitReason) {
	switch {
	case reason == "":
		return nil, nil
	case state == model.RecordingWaiting:
		w := gen.LiveRecordingWaitReason(reason)
		return nil, &w
	}
	r := gen.LiveRecordingReason(reason)
	return &r, nil
}

func toLiveRecording(rec model.Recording) gen.LiveRecording {
	out := gen.LiveRecording{Id: rec.ID, Kind: gen.LiveRecordingKind(rec.Kind), State: gen.LiveRecordingState(rec.State),
		ChannelId: optID(rec.ChannelID), ChannelName: rec.ChannelName, ChannelNumber: optInt(rec.ChannelNumber),
		Start: rec.Start.UTC(), End: rec.End.UTC(), WindowStart: rec.WindowStart.UTC(), WindowEnd: rec.WindowEnd.UTC(),
		StartedAt: optTime(rec.StartedAt), EndedAt: optTime(rec.EndedAt), SizeBytes: rec.SizeBytes,
		MissingSeconds: int((rec.MissingMs + 500) / 1000), Seams: rec.Seams, NotRunHere: rec.NotRunHere, CanEdit: rec.CanEdit,
		SeriesKey: optString(rec.SeriesKey), Episodes: optInt(rec.Episodes), Metadata: toLiveRecordingMetadata(rec.Meta),
		Progress: toLiveRecordingProgress(rec.Progress), CreatedByProfile: optString(rec.CreatedByProfile)}
	if rec.ProgrammeLost {
		lost := true
		out.ProgrammeLost = &lost
	}
	if rec.FileMissing {
		missing := true
		out.FileMissing = &missing
	}
	out.Reason, out.WaitReason = recordingReasons(rec.State, rec.Reason)
	if p := rec.Programme; p != nil {
		out.Programme = &gen.LiveRecordingProgramme{Start: p.Start.UTC(), End: p.End.UTC(), Title: p.Title,
			Subtitle: optString(p.Subtitle), Description: optString(p.Description), Season: optInt(p.Season), Episode: optInt(p.Episode)}
	}
	return out
}

// recordingMarks returns the marks of the guide for the session by channel and programme start
// (concept 32 section 9.3): the service filters them, the handlers of the channel list and of the
// guide only attach them. Without the service there is none. A failure costs only the marks: the
// two operations existed before the recordings and get no new error (section 13); it is logged
// without a title.
func (s *server) recordingMarks(ctx context.Context, session model.Session) map[recordingMarkKey]*gen.LiveRecordingMark {
	if s.opts.Recording == nil {
		return nil
	}
	marks, err := s.opts.Recording.Marks(ctx, requestFrom(ctx), session)
	if err != nil {
		if ctx.Err() == nil {
			s.opts.Logger.WarnContext(ctx, "recording marks not read", "err", err)
		}
		return nil
	}
	out := make(map[recordingMarkKey]*gen.LiveRecordingMark, len(marks))
	for _, m := range marks {
		out[recordingMarkKey{m.ChannelID, m.ProgrammeStart.UnixMilli()}] = &gen.LiveRecordingMark{Id: m.ID,
			State: gen.LiveRecordingMarkState(m.State), CanEdit: &m.CanEdit}
	}
	return out
}

// ruleMarks returns the marks «Serie wird aufgenommen» of the programmes between from and until
// for the session by channel and programme start (section 9.3), filtered by the service like
// recordingMarks; a failure costs only the marks.
func (s *server) ruleMarks(ctx context.Context, session model.Session, from, until time.Time) map[recordingMarkKey]*gen.LiveRecordingRuleMark {
	if s.opts.Recording == nil || !until.After(from) {
		return nil
	}
	marks, err := s.opts.Recording.RuleMarks(ctx, requestFrom(ctx), session, from, until)
	if err != nil {
		if ctx.Err() == nil {
			s.opts.Logger.WarnContext(ctx, "recording rule marks not read", "err", err)
		}
		return nil
	}
	out := make(map[recordingMarkKey]*gen.LiveRecordingRuleMark, len(marks))
	for _, m := range marks {
		out[recordingMarkKey{m.ChannelID, m.ProgrammeStart.UnixMilli()}] = &gen.LiveRecordingRuleMark{Id: m.ID, CanEdit: &m.CanEdit}
	}
	return out
}

// recordingMarkKey is a programme of the guide: its channel and its start in Unix milliseconds.
type recordingMarkKey struct {
	channel int64
	start   int64
}

// The series rules (package 3b part 2, section 7.6). Without the service every operation answers
// 404, like without the TV right.

func (s *server) ListLiveRecordingRules(ctx context.Context, _ gen.ListLiveRecordingRulesRequestObject) (gen.ListLiveRecordingRulesResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	rules, err := s.opts.Recording.Rules(ctx, requestFrom(ctx), session)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.ListLiveRecordingRules200JSONResponse{Items: make([]gen.LiveRecordingRule, 0, len(rules))}
	for _, u := range rules {
		out.Items = append(out.Items, toLiveRecordingRule(u))
	}
	return out, nil
}

func (s *server) CreateLiveRecordingRule(ctx context.Context, req gen.CreateLiveRecordingRuleRequestObject) (gen.CreateLiveRecordingRuleResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	u, created, err := s.opts.Recording.CreateRule(ctx, requestFrom(ctx), session,
		model.RecordingRuleInput{ChannelID: req.Body.ChannelId, ProgrammeStart: req.Body.ProgrammeStart})
	switch {
	case err != nil:
		return s.problem(ctx, err), nil
	case u == nil:
		return gen.CreateLiveRecordingRule202Response{}, nil // the rule stands, the profile may not see it (O-4)
	case created:
		return gen.CreateLiveRecordingRule201JSONResponse(toLiveRecordingRule(*u)), nil
	}
	return gen.CreateLiveRecordingRule200JSONResponse(toLiveRecordingRule(*u)), nil
}

func (s *server) DeleteLiveRecordingRule(ctx context.Context, req gen.DeleteLiveRecordingRuleRequestObject) (gen.DeleteLiveRecordingRuleResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if err := s.opts.Recording.DeleteRule(ctx, requestFrom(ctx), session, req.RuleId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.DeleteLiveRecordingRule204Response{}, nil
}

func toLiveRecordingRule(u model.RecordingRule) gen.LiveRecordingRule {
	out := gen.LiveRecordingRule{Id: u.ID, ChannelId: optID(u.ChannelID), ChannelName: u.ChannelName, Title: u.Title,
		CreatedAt: u.CreatedAt.UTC(), CanEdit: u.CanEdit, NotRunHere: u.NotRunHere, ChannelMissing: u.ChannelMissing,
		LimitReached: u.LimitReached, Resting: u.Resting, Recordings: u.Recordings,
		CreatedByProfile: optString(u.CreatedByProfile), SeriesKey: optString(u.SeriesKey)}
	if n := u.Next; n != nil {
		out.Next = &gen.LiveRecordingRuleNext{Id: n.ID, Start: n.Start.UTC(), State: gen.LiveRecordingRuleNextState(n.State)}
	}
	return out
}
