package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// uploadLiveChannelLogo takes an own logo of a channel (x-visibility admin, concept 28 stage 1b,
// contract 1.48.0, CLAUDE.md rule 6): the raw body, at most model.MaxLiveLogoBytes (largeBodies;
// more answers 413 body_too_large), an empty body 422 file required. The service recognises the
// format by the content, never by the name or Content-Type, checks the size before it decodes and
// stores PNG (12 SM-13). The answer is the administration view of the channel. Without the service
// the route answers 501.
func (s *server) uploadLiveChannelLogo(w http.ResponseWriter, r *http.Request) {
	if s.opts.LiveLogoUpload == nil {
		s.p.mapError(w, r, model.ErrNotImplemented)
		return
	}
	raw := chi.URLParam(r, "channelId")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != raw {
		s.p.write(w, r, http.StatusNotFound, "not_found", "")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, model.MaxLiveLogoBytes+1))
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr) || len(data) > model.MaxLiveLogoBytes:
		s.p.write(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "The file is larger than 10 MiB.")
		return
	case err != nil:
		s.p.writeValidation(w, r, (&model.ValidationError{}).Add("file", "invalid_value"))
		return
	case len(data) == 0:
		s.p.writeValidation(w, r, (&model.ValidationError{}).Add("file", "required"))
		return
	}
	c, err := s.opts.LiveLogoUpload.UploadLogo(r.Context(), id, bytes.NewReader(data))
	if err != nil {
		s.p.mapLiveError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(toAdminLiveChannel(c)); err != nil {
		s.p.log.Debug("write logo upload response", "err", err)
	}
}
