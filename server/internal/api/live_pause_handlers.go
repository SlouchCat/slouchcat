package api

import (
	"context"
	"net/http"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// The pause of live TV over the server (concept 31 package 11, contract setLivePause).

func (e serviceProblem) VisitSetLivePauseResponse(w http.ResponseWriter) error { return e.visit(w) }

// SetLivePause pauses, continues or leaves the pause of the player's stream on the channel. The
// service finds the player in the request (X-Slouchcat-Player) and checks the rights (404).
func (s *server) SetLivePause(ctx context.Context, req gen.SetLivePauseRequestObject) (gen.SetLivePauseResponseObject, error) {
	session, found := sessionFrom(ctx)
	if !found {
		return nil, errNoSession
	}
	if s.opts.Live == nil {
		return s.problem(ctx, model.ErrNotFound), nil
	}
	if req.Body == nil {
		return s.problem(ctx, (&model.ValidationError{}).Add("body", "required")), nil
	}
	p, err := s.opts.Live.SetPause(ctx, requestFrom(ctx), session, req.ChannelId, string(req.Body.State))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.LivePause{State: gen.LivePauseState(p.State), BehindSeconds: p.BehindSeconds, StoredSeconds: p.StoredSeconds}
	if p.End != "" {
		end := gen.LivePauseEnd(p.End)
		out.End = &end
	}
	return gen.SetLivePause200JSONResponse(out), nil
}

// writeLivePause maps a refused pause: 409 live_pause_unavailable with its reason.
func (p problems) writeLivePause(w http.ResponseWriter, r *http.Request, refused *model.LivePauseUnavailableError) {
	body := problemBody(r, http.StatusConflict, "live_pause_unavailable", "The pause is not possible now; the picture plays on.", nil, nil)
	reason := gen.ProblemReason(refused.Reason)
	body.Reason = &reason
	p.send(w, http.StatusConflict, body)
}

// toLivePauseStore is the pause store of the settings.
func toLivePauseStore(st model.LivePauseStore) gen.LivePauseStore {
	out := gen.LivePauseStore{Dir: st.Dir, State: gen.LivePauseStoreState(st.State), UsedBytes: st.UsedBytes, Active: st.Active}
	if st.FreeBytes >= 0 {
		free := st.FreeBytes
		out.FreeBytes = &free
	}
	return out
}
