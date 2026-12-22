package api

import (
	"context"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The metadata of the TV recordings, concept 32 package 5a (contract 1.60.0, sections 10.3 to
// 10.5): the correction by hand and the images. x-visibility scoped; the service decides every
// right in the order of section 9.6 (rule 12), a handler only maps. Without the service every
// operation answers 404, like without the TV right.

// recordingImagePath is getLiveRecordingImage (binary, CLAUDE.md rule 6).
const recordingImagePath = "/live/recordings/{recordingId}/images/{kind}/{size}"

// recordingImageCache: the browser asks again on every use (304 by the ETag), so the visibility of
// the recording is checked each time; an image of a recording that went or that the profile may no
// longer see is not shown from the cache (review of package 5a, H-12).
const recordingImageCache = "private, no-cache"

// recordingIDPattern is the pattern of LiveRecordingID.
var recordingIDPattern = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

func (e serviceProblem) VisitSearchLiveRecordingMatchResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitSetLiveRecordingMatchResponse(w http.ResponseWriter) error {
	return e.visit(w)
}
func (e serviceProblem) VisitClearLiveRecordingMatchResponse(w http.ResponseWriter) error {
	return e.visit(w)
}

func (s *server) SearchLiveRecordingMatch(ctx context.Context, req gen.SearchLiveRecordingMatchRequestObject) (gen.SearchLiveRecordingMatchResponseObject, error) {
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
	in := model.RecordingMatchQuery{Query: req.Body.Query, Year: deref(req.Body.Year)}
	if req.Body.Media != nil {
		in.Media = string(*req.Body.Media)
	}
	hits, err := s.opts.Recording.SearchMatch(ctx, requestFrom(ctx), session, req.RecordingId, in)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.SearchLiveRecordingMatch200JSONResponse{Items: make([]gen.LiveRecordingMatchHit, 0, len(hits))}
	for _, h := range hits {
		out.Items = append(out.Items, gen.LiveRecordingMatchHit{Media: gen.LiveRecordingMatchHitMedia(h.Media), TmdbId: h.TMDBID,
			Title: h.Title, OriginalTitle: optString(h.OriginalTitle), Year: optInt(h.Year), MinAge: h.MinAge})
	}
	return out, nil
}

func (s *server) SetLiveRecordingMatch(ctx context.Context, req gen.SetLiveRecordingMatchRequestObject) (gen.SetLiveRecordingMatchResponseObject, error) {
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
	in := model.RecordingMatchInput{Media: string(req.Body.Media), TMDBID: req.Body.TmdbId, Season: deref(req.Body.Season),
		Episode: deref(req.Body.Episode)}
	if err := s.opts.Recording.SetMatch(ctx, requestFrom(ctx), session, req.RecordingId, in); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.SetLiveRecordingMatch204Response{}, nil
}

func (s *server) ClearLiveRecordingMatch(ctx context.Context, req gen.ClearLiveRecordingMatchRequestObject) (gen.ClearLiveRecordingMatchResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Recording == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if err := s.opts.Recording.ClearMatch(ctx, requestFrom(ctx), session, req.RecordingId); err != nil {
		return s.problem(ctx, err), nil
	}
	return gen.ClearLiveRecordingMatch204Response{}, nil
}

// getLiveRecordingImage serves an image of a recording the profile sees (binary endpoint,
// CLAUDE.md rule 6): the service checks the visibility and a request of another site.
func (s *server) getLiveRecordingImage(w http.ResponseWriter, r *http.Request) {
	session, ok := sessionFrom(r.Context())
	if !ok || s.opts.Recording == nil {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	id := chi.URLParam(r, "recordingId")
	if !recordingIDPattern.MatchString(id) {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	w.Header().Add("Vary", "Accept")
	src, err := s.opts.Recording.RecordingImage(r.Context(), r, session, id, chi.URLParam(r, "kind"), chi.URLParam(r, "size"),
		acceptsWebP(r.Header.Values("Accept")))
	s.serveImageCached(w, r, src, err, recordingImageCache)
}

// toLiveRecordingMetadata maps what the match found; nil without a match (none).
func toLiveRecordingMetadata(m model.RecordingMeta) *gen.LiveRecordingMetadata {
	if m.Match == "" || m.Match == model.RecordingMatchNone {
		return nil
	}
	out := &gen.LiveRecordingMetadata{Match: gen.LiveRecordingMetadataMatch(m.Match)}
	if m.Match == model.RecordingMatchManualNone {
		return out
	}
	if m.Media != "" {
		media := gen.LiveRecordingMetadataMedia(m.Media)
		out.Media = &media
	}
	out.TmdbId, out.TvdbId, out.ImdbId = optID(m.TMDBID), optID(m.TVDBID), optString(m.IMDBID)
	out.Title, out.OriginalTitle, out.Overview = optString(m.Title), optString(m.OriginalTitle), optString(m.Overview)
	out.Year, out.MinAge = optInt(m.Year), m.MinAge
	out.Genres, out.Cast = optStrings(m.Genres), optStrings(m.Cast)
	out.Season, out.Episode = optInt(m.Season), optInt(m.Episode)
	out.EpisodeTitle, out.EpisodeOverview = optString(m.EpisodeTitle), optString(m.EpisodeOverview)
	if len(m.Images) > 0 {
		images := make([]gen.LiveRecordingImageKind, 0, len(m.Images))
		for _, k := range m.Images {
			images = append(images, gen.LiveRecordingImageKind(k))
		}
		out.Images = &images
	}
	return out
}
