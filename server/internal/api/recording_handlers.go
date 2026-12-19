package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The administration of the TV recordings, concept 32 package 2 (contract 1.60.0): the recording
// folder and the quotas. x-visibility admin: the middleware lets only an administrator with the
// primary profile through.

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
	return gen.LiveRecordingAccount{AccountId: a.ID, Email: a.Email, QuotaGb: a.QuotaGb, QuotaCustom: a.Custom}
}
