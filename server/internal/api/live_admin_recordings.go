package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The recordings in the administration of live TV (concept 28 stage 5, contract 1.52.0, x-visibility
// admin, LA-01, LA-12, LA-14, LA-16, LA-27): the orphan files of the location «Aufnahmen» through
// Options.LiveRecordingStorage (nil answers 501) and the recording parts of the settings, the
// overview, the receivers and the running numbers. A recording appears here only as a number or a
// sum: never with an account and a channel together, never with a title (RD-06, SM-45).

// toLiveStorageRoleOpt maps the storage role of an attention entry; empty stays absent.
func toLiveStorageRoleOpt(role string) *gen.LiveStorageRole {
	if role == "" {
		return nil
	}
	r := gen.LiveStorageRole(role)
	return &r
}

// toLiveOverviewRecordings maps the recording numbers, the write queues and the health of the
// location «Aufnahmen» of the overview; what the service does not report stays absent.
func toLiveOverviewRecordings(o model.LiveOverview, out *gen.LiveOverview) {
	if r := o.Recordings; r != nil {
		out.Recordings = &struct {
			Running   int `json:"running"`
			Scheduled int `json:"scheduled"`
		}{Running: r.Running, Scheduled: r.Scheduled}
	}
	if o.RecordingBytes != nil {
		if out.Resources == nil {
			out.Resources = &gen.LiveResources{}
		}
		out.Resources.RecordingBytes = o.RecordingBytes
	}
	if o.RecordingStorageBytes != nil && o.RecordingStorageLimitBytes != nil {
		if out.Resources == nil {
			out.Resources = &gen.LiveResources{}
		}
		out.Resources.RecordingStorageBytes, out.Resources.RecordingStorageLimitBytes = o.RecordingStorageBytes, o.RecordingStorageLimitBytes
	}
	if o.RecordingStorage != "" {
		h := gen.LiveStorageHealth(o.RecordingStorage)
		out.RecordingStorage = &h
	}
}

// toLiveIngestRecordings maps the recordings of a receiver: one only as recordingsActive, the number
// from 2 on (SM-45).
func toLiveIngestRecordings(n int) (*bool, *int) {
	switch {
	case n <= 0:
		return nil, nil
	case n == 1:
		return optTrue(true), nil
	}
	return optTrue(true), &n
}

// toLiveRunning maps what runs on a source or a channel; nil without a reported number of viewers.
// At a channel one running recording is recordingsActive only, the number comes from two on (SM-45,
// as toLiveIngestRecordings); a source keeps the number (11 12).
func toLiveRunning(viewers, recordings *int, channel bool) *gen.LiveRunning {
	if viewers == nil {
		return nil
	}
	out := &gen.LiveRunning{Viewers: *viewers}
	switch {
	case recordings == nil:
	case channel:
		out.RecordingsActive, out.Recordings = toLiveIngestRecordings(*recordings)
	default:
		out.Recordings, out.RecordingsActive = recordings, optTrue(*recordings > 0)
	}
	return out
}

// toLiveRecordingConfig maps the recording section of the settings; a service without stage 5 leaves
// it out.
func toLiveRecordingConfig(c *model.LiveRecordingConfig) *gen.LiveRecordingConfig {
	if c == nil {
		return nil
	}
	return &gen.LiveRecordingConfig{PreMinutes: c.PreMinutes, PostMinutes: c.PostMinutes,
		RetentionSuggestionDays: gen.LiveRetentionSuggestion(c.RetentionSuggestionDays), InstantMaxHours: c.InstantMaxHours,
		FollowEpg: c.FollowEPG, WarmupSeconds: c.WarmupSeconds, MaxConcurrent: c.MaxConcurrent, DefaultQuotaBytes: c.DefaultQuotaBytes,
		ServerTimeZone: optString(c.ServerTimeZone)}
}

// fromLiveRecordingConfigUpdate maps the recording section of updateLiveConfig; nil stays unchanged.
func fromLiveRecordingConfigUpdate(r *gen.LiveRecordingConfigUpdate) *model.LiveRecordingConfigUpdate {
	if r == nil {
		return nil
	}
	out := &model.LiveRecordingConfigUpdate{PreMinutes: r.PreMinutes, PostMinutes: r.PostMinutes, InstantMaxHours: r.InstantMaxHours,
		WarmupSeconds: r.WarmupSeconds, MaxConcurrent: r.MaxConcurrent, FollowEPG: r.FollowEpg, DefaultQuotaBytes: r.DefaultQuotaBytes}
	if r.RetentionSuggestionDays != nil {
		d := int(*r.RetentionSuggestionDays)
		out.RetentionSuggestionDays = &d
	}
	return out
}

// DeleteLiveOrphanRecordingFiles deletes the files of the location «Aufnahmen» without a
// recording, only with their number to confirm (E-28-45 (A)).
func (s *server) DeleteLiveOrphanRecordingFiles(ctx context.Context, req gen.DeleteLiveOrphanRecordingFilesRequestObject) (gen.DeleteLiveOrphanRecordingFilesResponseObject, error) {
	if s.opts.LiveRecordingStorage == nil {
		return s.liveProblem(ctx, model.ErrNotImplemented), nil
	}
	if req.Params.Confirm < 0 {
		return s.liveProblem(ctx, (&model.ValidationError{}).Add("confirm", "invalid_value")), nil
	}
	d, err := s.opts.LiveRecordingStorage.DeleteOrphanRecordingFiles(ctx, req.Params.Confirm)
	if err != nil {
		return s.liveProblem(ctx, err), nil
	}
	return gen.DeleteLiveOrphanRecordingFiles200JSONResponse{Files: d.Files, Bytes: d.Bytes}, nil
}

// liveUpdateGuard refuses an update while live recordings run or start within 15 minutes, unless
// the administrator confirmed it (E-28-48 (a), 04 14.8); nil without the service.
func (s *server) liveUpdateGuard(ctx context.Context, confirmed bool) error {
	a := s.opts.LiveRecordingAdmin
	if a == nil || confirmed {
		return nil
	}
	impact, err := a.UpdateImpact(ctx)
	switch {
	case err != nil:
		return err
	case impact.Running > 0 || impact.StartingWithin15Min > 0:
		return &liveRecordingsRunningError{impact: impact}
	}
	return nil
}

// liveRecordingsRunningError is model.ErrLiveRecordingsRunning with the numbers for the extensions.
type liveRecordingsRunningError struct{ impact model.LiveUpdateImpact }

func (e *liveRecordingsRunningError) Error() string { return model.ErrLiveRecordingsRunning.Error() }
func (e *liveRecordingsRunningError) Unwrap() error { return model.ErrLiveRecordingsRunning }

// liveRecordingsRunningProblem answers installUpdate while recordings run (409
// live_recordings_running with extensions running and startingWithin15Min).
type liveRecordingsRunningProblem struct {
	serviceProblem
	impact model.LiveUpdateImpact
}

func (e liveRecordingsRunningProblem) VisitInstallUpdateResponse(w http.ResponseWriter) error {
	e.p.writeExtended(w, e.r, http.StatusConflict, "live_recordings_running",
		"Live recordings run or start within 15 minutes; confirm to install the update.",
		map[string]int{"running": e.impact.Running, "startingWithin15Min": e.impact.StartingWithin15Min})
	return nil
}

func (e liveProblem) VisitDeleteLiveOrphanRecordingFilesResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
