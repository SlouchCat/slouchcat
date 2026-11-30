package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Binary live TV endpoints of concept 28 stage 1a (CLAUDE.md rule 6, contract 1.46.0): the HLS
// of a live session, authorised by the live token lt instead of the cookie (liveAuth), the
// channel logo behind the session middleware and the upload of an M3U file. Unlike st, dt and rt
// every failure of lt answers 404 with the body of «no right» (08 4.2): the player never reads a
// live route error as «session gone», it asks the heartbeat. Without the live service the lt
// routes answer 404, the logo and the upload 501.

// livePlaylistGzipMin is the playlist size from which the playlist handlers gzip (as radio).
const livePlaylistGzipMin = 512

const mediaTypeMPEGTS = "video/mp2t"

type liveGrantKey struct{}

// liveGrantFrom returns the grant the liveAuth middleware resolved.
func liveGrantFrom(ctx context.Context) (model.LiveGrant, bool) {
	g, ok := ctx.Value(liveGrantKey{}).(model.LiveGrant)
	return g, ok
}

// liveAuth resolves the live token lt for the session and tune of the path. Every failure, a
// malformed tune and a server without the live service answer 404 not_found.
func (p problems) liveAuth(live LiveService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := chi.URLParam(r, "tune")
			tune, err := strconv.Atoi(raw)
			if live == nil || err != nil || tune < 1 || strconv.Itoa(tune) != raw {
				p.write(w, r, http.StatusNotFound, "not_found", "")
				return
			}
			playlist := strings.HasSuffix(r.URL.Path, ".m3u8")
			g, err := live.AuthorizePlay(r.Context(), chi.URLParam(r, "sessionId"), tune, r.URL.Query().Get("lt"), playlist)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				if !errors.Is(err, model.ErrNotFound) {
					p.log.ErrorContext(r.Context(), "live token check failed", "request_id", requestIDFrom(r.Context()), "err", err)
				}
				p.write(w, r, http.StatusNotFound, "not_found", "")
				return
			}
			// A delta update of the media playlist (stage 4, W-2); v2 skips date ranges too, of which
			// a live list has none.
			if skip := r.URL.Query().Get("_HLS_skip"); playlist && (skip == "YES" || skip == "v2") {
				g.Skip = true
			}
			ctx := context.WithValue(r.Context(), requestKey{}, r)
			ctx = context.WithValue(ctx, liveGrantKey{}, g)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// getLivePlayMaster serves the master playlist of a tune.
func (s *server) getLivePlayMaster(w http.ResponseWriter, r *http.Request) {
	s.serveLivePlaylist(w, r, LiveService.Master)
}

// getLivePlayMedia serves the media playlist of a tune.
func (s *server) getLivePlayMedia(w http.ResponseWriter, r *http.Request) {
	s.serveLivePlaylist(w, r, LiveService.Media)
}

func (s *server) serveLivePlaylist(w http.ResponseWriter, r *http.Request, list func(LiveService, context.Context, model.LiveGrant) ([]byte, error)) {
	g, ok := liveGrantFrom(r.Context())
	if !ok || s.opts.Live == nil {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	body, err := list(s.opts.Live, r.Context(), g)
	if err != nil {
		s.liveRouteError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", mediaTypeHLS)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Add("Vary", "Accept-Encoding")
	if len(body) > livePlaylistGzipMin && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.DefaultCompression) // the level is valid
		_, _ = zw.Write(body)                                       // writes to a bytes.Buffer never fail
		_ = zw.Close()
		body = buf.Bytes()
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if _, err := w.Write(body); err != nil {
		s.p.log.Debug("write live playlist", "err", err)
	}
}

// getLivePlaySegment serves one MPEG-TS segment with single byte ranges; the write is cut when the
// session ends while the client reads slowly. A gen or n that is no decimal number answers 404.
func (s *server) getLivePlaySegment(w http.ResponseWriter, r *http.Request) {
	g, ok := liveGrantFrom(r.Context())
	if !ok || s.opts.Live == nil {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	rawGen, rawN := chi.URLParam(r, "gen"), chi.URLParam(r, "n")
	gen, errGen := strconv.Atoi(rawGen)
	n, errN := strconv.ParseInt(rawN, 10, 64)
	if errGen != nil || errN != nil || gen < 0 || n < 0 || strconv.Itoa(gen) != rawGen || strconv.FormatInt(n, 10) != rawN {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	body, done, err := s.opts.Live.Segment(r.Context(), g, gen, n)
	if err != nil {
		s.liveRouteError(w, r, err)
		return
	}
	if done != nil {
		defer abortOnRevoke(w, done)()
	}
	h := w.Header()
	h.Set("Content-Type", mediaTypeMPEGTS)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// liveRouteError answers an error of a playlist or segment: model.ErrNotFound and a gone session
// are 404 like a bad token (the client asks the heartbeat); a location «Timeshift» that does not
// answer is 503 live_storage_unavailable with Retry-After (contract 1.51.0, the segment stays in
// the window); everything else a 500.
func (s *server) liveRouteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, context.Canceled):
	case errors.Is(err, model.ErrNotFound), errors.Is(err, model.ErrLiveSessionGone):
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
	case errors.Is(err, model.ErrLiveStorageUnavailable):
		w.Header().Set("Retry-After", strconv.Itoa(liveStorageRetrySeconds))
		w.Header().Set("Cache-Control", "no-store")
		s.p.write(w, r, http.StatusServiceUnavailable, "live_storage_unavailable",
			"The timeshift location does not answer now; try the segment again.")
	default:
		s.p.internal(w, r, err)
	}
}

// liveStorageRetrySeconds is the Retry-After of a segment whose location does not answer: a
// share that reconnects takes 15 to 60 s (10 10.1), the buffer waits 20 s for a step; 5 s lets the
// client try again soon without asking more than the heartbeat does (interpretation of the build).
const liveStorageRetrySeconds = 5

// liveLogoSizes are the sizes of a channel logo (contract LiveImageSize).
var liveLogoSizes = map[string]bool{"w96": true, "w256": true, "w512": true}

// getLiveChannelLogo serves the logo of a channel for the active profile (x-visibility scoped);
// the service answers 404 without the right, for an invisible channel and without a logo.
func (s *server) getLiveChannelLogo(w http.ResponseWriter, r *http.Request) {
	session, ok := sessionFrom(r.Context())
	if s.opts.Live == nil || !ok {
		s.p.mapError(w, r, model.ErrNotImplemented)
		return
	}
	raw, size := chi.URLParam(r, "id"), chi.URLParam(r, "size")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != raw || !liveLogoSizes[size] {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	w.Header().Add("Vary", "Accept")
	src, err := s.opts.Live.ChannelLogo(r.Context(), session, id, size, acceptsWebP(r.Header.Values("Accept")))
	if err != nil {
		s.p.mapLiveError(w, r, err)
		return
	}
	defer src.File.Close()
	w.Header().Set("Content-Type", src.MediaType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", src.ModTime, src.File)
}

// uploadLiveFile takes an M3U or XMLTV file the administrator uploads (x-visibility admin): the
// raw body, at most model.MaxLiveUploadBytes, an XMLTV file model.MaxLiveXMLTVUploadBytes
// (largeBodies). The service recognises the content and keeps
// the file 1 hour; a body over the limit answers 413 body_too_large.
func (s *server) uploadLiveFile(w http.ResponseWriter, r *http.Request) {
	if s.opts.LiveAdmin == nil {
		s.p.mapError(w, r, model.ErrNotImplemented)
		return
	}
	// Since contract 1.49.0 also an XMLTV file of at most 1 GiB (stage 2, largeBodies).
	kind := chi.URLParam(r, "kind")
	limit, tooLarge := int64(model.MaxLiveUploadBytes), "The file is larger than 200 MiB."
	switch kind {
	case "m3u":
	case "xmltv":
		limit, tooLarge = model.MaxLiveXMLTVUploadBytes, "The file is larger than 1 GiB."
	default:
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	up, err := s.opts.LiveAdmin.Upload(r.Context(), kind, io.LimitReader(r.Body, limit+1))
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr), errors.Is(err, model.ErrLiveUploadTooLarge):
		s.p.write(w, r, http.StatusRequestEntityTooLarge, "body_too_large", tooLarge)
		return
	case err != nil:
		s.p.mapLiveError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	// The contract's LiveUpload; the generator leaves out schemas only binary routes use.
	body := struct {
		UploadID string `json:"uploadId"`
		Bytes    int64  `json:"bytes"`
		SHA256   string `json:"sha256"`
	}{up.ID, up.Bytes, up.SHA256}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.p.log.Debug("write upload response", "err", err)
	}
}
