package api

import (
	"context"
	"net/http"
	"regexp"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The playback of the TV recordings, concept 32 packages 5b and 5c (contract 1.60.0, section 11):
// the forms Original and Wandlung. x-visibility scoped; the service decides every right in the order of section 9.6 and
// checks the session on every request (rule 12), a handler only maps. Without the service every
// operation answers 404, like without the TV right.

// recordingPlaylistPath, recordingSegmentPath and recordingInitPath are getLiveRecordingPlaylist,
// getLiveRecordingSegment and getLiveRecordingInit (binary, CLAUDE.md rule 6; the head of a section
// of the form conversion since package 5c).
const (
	recordingPlaylistPath = "/live/recordings/sessions/{sessionId}/index.m3u8"
	recordingSegmentPath  = "/live/recordings/sessions/{sessionId}/seg/{n}"
	recordingInitPath     = "/live/recordings/sessions/{sessionId}/init/{section}"
)

// recordingSessionPattern is the pattern of LiveRecordingSessionID.
var recordingSessionPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (e serviceProblem) VisitStartLiveRecordingPlaybackResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitReportLiveRecordingProgressResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitEndLiveRecordingPlaybackResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

func (s *server) StartLiveRecordingPlayback(ctx context.Context, req gen.StartLiveRecordingPlaybackRequestObject) (gen.StartLiveRecordingPlaybackResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	var in model.RecordingPlayInput
	if req.Body != nil {
		in.Capabilities = fromCapabilities(req.Body.Capabilities)
	}
	out, err := s.opts.Recording.StartPlayback(ctx, requestFrom(ctx), session, req.RecordingId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.StartLiveRecordingPlayback200JSONResponse{Form: gen.LiveRecordingPlaybackForm(out.Form), SessionId: out.SessionID,
		PlaylistUrl: BasePath + "/live/recordings/sessions/" + out.SessionID + "/index.m3u8",
		PositionMs:  out.PositionMs, AvailableMs: out.AvailableMs, Growing: out.Growing}, nil
}

func (s *server) ReportLiveRecordingProgress(ctx context.Context, req gen.ReportLiveRecordingProgressRequestObject) (gen.ReportLiveRecordingProgressResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil || !recordingSessionPattern.MatchString(req.SessionId) {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	in := model.RecordingProgressReport{Seq: req.Body.Seq, PositionMs: req.Body.PositionMs, PlayedMs: req.Body.PlayedMs,
		State: string(req.Body.State)}
	if err := s.opts.Recording.ReportProgress(ctx, requestFrom(ctx), session, req.SessionId, in); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.ReportLiveRecordingProgress204Response{}, nil
}

func (s *server) EndLiveRecordingPlayback(ctx context.Context, req gen.EndLiveRecordingPlaybackRequestObject) (gen.EndLiveRecordingPlaybackResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil || !recordingSessionPattern.MatchString(req.SessionId) {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if err := s.opts.Recording.EndPlayback(ctx, session, req.SessionId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.EndLiveRecordingPlayback204Response{}, nil
}

// recordingBinary checks the session parameter and hands the request to serve; it writes what serve
// returns as a problem.
func (s *server) recordingBinary(w http.ResponseWriter, r *http.Request, serve func(RecordingService, model.Session, string) error) {
	session, found := sessionFrom(r.Context())
	if !found {
		s.p.internal(w, r, errNoSession)
		return
	}
	id := chi.URLParam(r, "sessionId")
	if s.opts.Recording == nil || !recordingSessionPattern.MatchString(id) {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	if err := serve(s.opts.Recording, session, id); err != nil {
		s.p.mapError(w, r, err)
	}
}

func (s *server) getLiveRecordingPlaylist(w http.ResponseWriter, r *http.Request) {
	s.recordingBinary(w, r, func(rs RecordingService, session model.Session, id string) error {
		return rs.ServePlaylist(w, r, session, id)
	})
}

func (s *server) getLiveRecordingSegment(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseInt(chi.URLParam(r, "n"), 10, 64)
	if err != nil || n < 0 {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	s.recordingBinary(w, r, func(rs RecordingService, session model.Session, id string) error {
		return rs.ServeSegment(w, r, session, id, n)
	})
}

func (s *server) getLiveRecordingInit(w http.ResponseWriter, r *http.Request) {
	k, err := strconv.ParseInt(chi.URLParam(r, "section"), 10, 64)
	if err != nil || k < 0 {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	s.recordingBinary(w, r, func(rs RecordingService, session model.Session, id string) error {
		return rs.ServeInit(w, r, session, id, k)
	})
}

// toLiveRecordingProgress maps the progress of the profile as the library's Progress (W-3); nil
// without one.
func toLiveRecordingProgress(p *model.RecordingProgress) *gen.Progress {
	if p == nil {
		return nil
	}
	out := toProgress(model.Progress{PositionMs: p.PositionMs, DurationMs: p.DurationMs, Completed: p.Completed,
		UpdatedAt: p.UpdatedAt, WatchedAt: p.WatchedAt})
	return &out
}
