package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The storage location «Timeshift» of the administration (concept 28 stage 4, contract 1.51.0,
// x-visibility admin, LA-16, 10 10) through Options.LiveStorage; a nil service answers 501. The
// API knows only the role timeshift (W-6): every other role is 404 before the service is asked. In
// sandbox mode the service refuses another folder than the one below the cache with
// model.ErrSandbox (409 sandbox, W-3). The timeshift parts of the settings, the overview and the
// viewers of a receiver are mapped here too.

// liveStorage returns the storage service of a role (nil = timeshift): since stage 5 (contract
// 1.52.0) recordings goes to Options.LiveRecordingStorage. model.ErrNotFound for another role
// (startbuffer, E-28-10 (b)), model.ErrNotImplemented on a server without the service.
func (s *server) liveStorage(role *gen.LiveStorageRole) (LiveStorageService, error) {
	switch {
	case role != nil && *role == gen.LiveStorageRoleRecordings:
		if s.opts.LiveRecordingStorage == nil {
			return nil, model.ErrNotImplemented
		}
		return s.opts.LiveRecordingStorage, nil
	case role != nil && *role != gen.LiveStorageRoleTimeshift:
		return nil, model.ErrNotFound
	case s.opts.LiveStorage == nil:
		return nil, model.ErrNotImplemented
	}
	return s.opts.LiveStorage, nil
}

func toLiveStorageLocation(l model.LiveStorageLocation) gen.LiveStorageLocation {
	out := gen.LiveStorageLocation{Role: gen.LiveStorageRole(l.Role), Path: l.Path, Status: toLiveStorageStatus(l.Status), FsType: optString(l.FSType),
		Health: gen.LiveStorageHealth(l.Health), HealthSince: optMs(l.HealthSince), LastCheck: optMs(l.LastCheck),
		FreeBytes: l.FreeBytes, TotalBytes: optInt64(l.TotalBytes), UsedBytes: l.UsedBytes, ReserveBytes: l.ReserveBytes,
		CapBytes: l.CapBytes, Buffers: l.Buffers, CapReached: optTrue(l.CapReached), NotResponding: optTrue(l.NotResponding)}
	if r := l.Reserve; r != nil {
		out.Reserve = &gen.LiveStorageReserve{Bytes: r.Bytes, Pct: r.Pct}
	}
	return out
}

func toLiveStorage(st model.LiveStorage) gen.LiveStorage {
	out := gen.LiveStorage{Locations: make([]gen.LiveStorageLocation, 0, len(st.Locations)),
		Orphans: gen.LiveStorageOrphans{TimeshiftBytes: st.Orphans.TimeshiftBytes, TimeshiftBuffers: st.Orphans.TimeshiftBuffers,
			LastCleanup: optMs(st.Orphans.LastCleanup)}}
	for _, l := range st.Locations {
		out.Locations = append(out.Locations, toLiveStorageLocation(l))
	}
	return out
}

// toLiveStorageStatus maps the status of a location (stage 5); active stays absent.
func toLiveStorageStatus(status string) *gen.LiveStorageLocationStatus {
	if status != model.LiveStorageReadOnly {
		return nil
	}
	st := gen.LiveStorageLocationStatusReadOnly
	return &st
}

// addLiveRecordingStorage adds the locations «Aufnahmen», their orphan files and the use per account
// (stage 5) to the answer of getLiveStorage.
func addLiveRecordingStorage(st model.LiveStorage, out *gen.LiveStorage) {
	for _, l := range st.Locations {
		out.Locations = append(out.Locations, toLiveStorageLocation(l))
	}
	files, bytes := st.Orphans.RecordingFiles, st.Orphans.RecordingBytes
	out.Orphans.RecordingFiles, out.Orphans.RecordingBytes = &files, &bytes
	accounts := make([]gen.LiveStorageAccount, 0, len(st.Accounts))
	for _, a := range st.Accounts {
		accounts = append(accounts, gen.LiveStorageAccount{AccountId: a.AccountID, Email: a.Email, QuotaBytes: a.QuotaBytes,
			UsedBytes: a.UsedBytes, Recordings: a.Recordings, Forecast7dBytes: a.Forecast7dBytes, State: gen.LiveStorageAccountState(a.State)})
	}
	out.Accounts = &accounts
}

func toLiveStorageValidation(v model.LiveStorageValidation) gen.LiveStorageValidation {
	out := gen.LiveStorageValidation{Ok: v.OK, Checks: make([]gen.LiveStorageCheck, 0, len(v.Checks))}
	for _, c := range v.Checks {
		out.Checks = append(out.Checks, gen.LiveStorageCheck{Name: gen.LiveStorageCheckName(c.Name), Ok: c.OK, Warning: optTrue(c.Warning),
			Code: optString(c.Code), FsType: optString(c.FSType), FreeBytes: c.FreeBytes, ReserveBytes: c.ReserveBytes})
	}
	if r := v.Renewal; r != nil {
		out.Renewal = &gen.LiveStorageRenewal{Reason: gen.LiveStorageRenewalReason(r.Reason), FsType: optString(r.FSType),
			PreviousFsType: optString(r.PreviousFSType), Confirmation: r.Confirmation}
	}
	return out
}

// toLiveTimeshiftConfig maps the timeshift section of the settings; a service without stage 4
// (TimeshiftMaxMinutes 0) leaves it out.
func toLiveTimeshiftConfig(c model.LiveConfig) *gen.LiveTimeshiftConfig {
	if c.TimeshiftMaxMinutes == 0 {
		return nil
	}
	return &gen.LiveTimeshiftConfig{MaxMinutes: gen.LiveTimeshiftMinutes(c.TimeshiftMaxMinutes), CapBytes: c.TimeshiftCapBytes,
		EffectiveCapBytes: &c.EffectiveTimeshiftCapBytes}
}

// fromLiveTimeshiftConfigUpdate takes the timeshift section of updateLiveConfig into out.
func fromLiveTimeshiftConfigUpdate(t *gen.LiveTimeshiftConfigUpdate, out *model.LiveConfigUpdate) {
	if t == nil {
		return
	}
	if t.MaxMinutes != nil {
		m := int(*t.MaxMinutes)
		out.TimeshiftMaxMinutes = &m
	}
	out.TimeshiftCapBytes = t.CapBytes
}

// toLiveOverviewTimeshift maps the buffer sums and the health of the location «Timeshift» of the
// overview (LA-01); what the service does not report stays absent.
func toLiveOverviewTimeshift(o model.LiveOverview, out *gen.LiveOverview) {
	if o.TimeshiftBytes != nil || o.TimeshiftBuffers != nil {
		if out.Resources == nil {
			out.Resources = &gen.LiveResources{}
		}
		out.Resources.TimeshiftBytes, out.Resources.TimeshiftBuffers = o.TimeshiftBytes, o.TimeshiftBuffers
	}
	if o.TimeshiftStorage != "" {
		h := gen.LiveStorageHealth(o.TimeshiftStorage)
		out.TimeshiftStorage = &h
	}
}

func (s *server) GetLiveStorage(ctx context.Context, _ gen.GetLiveStorageRequestObject) (gen.GetLiveStorageResponseObject, error) {
	svc, err := s.liveStorage(nil)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	st, err := svc.Storage(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := toLiveStorage(st)
	if rec := s.opts.LiveRecordingStorage; rec != nil {
		rst, err := rec.Storage(ctx)
		if err != nil {
			return s.liveProblem(ctx, err), nil
		}
		addLiveRecordingStorage(rst, &out)
	}
	return gen.GetLiveStorage200JSONResponse(out), nil
}

func (s *server) ListLiveStorageCandidates(ctx context.Context, req gen.ListLiveStorageCandidatesRequestObject) (gen.ListLiveStorageCandidatesResponseObject, error) {
	svc, err := s.liveStorage(req.Params.Role)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	list, err := svc.Candidates(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	out := make(gen.ListLiveStorageCandidates200JSONResponse, 0, len(list))
	for _, c := range list {
		out = append(out, gen.LiveStorageCandidate{Path: c.Path, FsType: optString(c.FSType), FreeBytes: c.FreeBytes,
			TotalBytes: optInt64(c.TotalBytes), Current: c.Current, NotResponding: optTrue(c.NotResponding)})
	}
	return out, nil
}

func (s *server) ValidateLiveStorageLocation(ctx context.Context, req gen.ValidateLiveStorageLocationRequestObject) (gen.ValidateLiveStorageLocationResponseObject, error) {
	svc, err := s.liveStorage(&req.Role)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	v, err := svc.Validate(ctx, deref(req.Body).Path)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.ValidateLiveStorageLocation200JSONResponse(toLiveStorageValidation(v)), nil
}

func (s *server) SetLiveStorageLocation(ctx context.Context, req gen.SetLiveStorageLocationRequestObject) (gen.SetLiveStorageLocationResponseObject, error) {
	svc, err := s.liveStorage(&req.Role)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	body := deref(req.Body)
	l, err := svc.SetLocation(ctx, body.Path, deref(body.Confirmation))
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.SetLiveStorageLocation200JSONResponse(toLiveStorageLocation(l)), nil
}

func (s *server) UpdateLiveStorageLocation(ctx context.Context, req gen.UpdateLiveStorageLocationRequestObject) (gen.UpdateLiveStorageLocationResponseObject, error) {
	svc, err := s.liveStorage(&req.Role)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	body := deref(req.Body)
	// Since stage 5 the cap «insgesamt höchstens» of the role recordings; the cap of the session
	// buffers is LiveConfig.timeshift.capBytes.
	if body.CapBytes != nil && req.Role != gen.LiveStorageRoleRecordings {
		return s.liveProblem(ctx, (&model.ValidationError{}).Add("capBytes", "not_allowed")), nil
	}
	var u model.LiveStorageReserveUpdate
	if r := body.Reserve; r != nil {
		u.Bytes, u.Pct = r.Bytes, r.Pct
	}
	var l model.LiveStorageLocation
	if body.CapBytes != nil {
		if l, err = s.opts.LiveRecordingStorage.SetCap(ctx, *body.CapBytes); err != nil {
			return s.liveProblem(ctx, err), nil
		}
	}
	if body.CapBytes == nil || body.Reserve != nil {
		if l, err = svc.SetReserve(ctx, u); err != nil {
			return s.liveProblem(ctx, err), nil
		}
	}
	return gen.UpdateLiveStorageLocation200JSONResponse(toLiveStorageLocation(l)), nil
}

func (s *server) CheckLiveStorageLocation(ctx context.Context, req gen.CheckLiveStorageLocationRequestObject) (gen.CheckLiveStorageLocationResponseObject, error) {
	svc, err := s.liveStorage(&req.Role)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	l, err := svc.Check(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CheckLiveStorageLocation200JSONResponse(toLiveStorageLocation(l)), nil
}

func (s *server) CleanupLiveStorage(ctx context.Context, _ gen.CleanupLiveStorageRequestObject) (gen.CleanupLiveStorageResponseObject, error) {
	svc, err := s.liveStorage(nil)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	c, err := svc.Cleanup(ctx)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.CleanupLiveStorage200JSONResponse{Buffers: c.Buffers, Bytes: c.Bytes, At: c.At.UnixMilli(),
		NotResponding: optTrue(c.NotResponding)}, nil
}

func (e liveProblem) VisitGetLiveStorageResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e liveProblem) VisitListLiveStorageCandidatesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitValidateLiveStorageLocationResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitSetLiveStorageLocationResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitUpdateLiveStorageLocationResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitCheckLiveStorageLocationResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e liveProblem) VisitCleanupLiveStorageResponse(w http.ResponseWriter) error { return e.visit(w) }
