package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Handlers of the setup wizard and the session (contract tags setup and auth). The strict
// interface passes no ResponseWriter, so responses that set the cookie or carry a mapped problem
// are small types with the generated Visit methods.

// serviceProblem answers a service error through problems.mapError. Each handler file adds the
// Visit methods of its operations (auth_handlers.go, admin_handlers.go, item_handlers.go).
type serviceProblem struct {
	p   problems
	r   *http.Request
	err error
}

func (e serviceProblem) visit(w http.ResponseWriter) error {
	e.p.mapError(w, e.r, e.err)
	return nil
}

func (e serviceProblem) VisitGetSetupStatusResponse(w http.ResponseWriter) error { return e.visit(w) }
func (e serviceProblem) VisitRunSetupResponse(w http.ResponseWriter) error       { return e.visit(w) }
func (e serviceProblem) VisitLoginResponse(w http.ResponseWriter) error          { return e.visit(w) }
func (e serviceProblem) VisitLogoutResponse(w http.ResponseWriter) error         { return e.visit(w) }
func (e serviceProblem) VisitGetSessionResponse(w http.ResponseWriter) error     { return e.visit(w) }

// clearSiteDataCache tells the browser to drop cached responses (images of the previous profile).
const clearSiteDataCache = `"cache"`

// dropSessionCookie removes the session cookie lines the authorize middleware may have written
// (a sliding refresh) and keeps the others, notably the device cookie.
func dropSessionCookie(h http.Header) {
	kept := h.Values("Set-Cookie")[:0:0]
	for _, c := range h.Values("Set-Cookie") {
		if !strings.HasPrefix(c, SessionCookie+"=") {
			kept = append(kept, c)
		}
	}
	h.Del("Set-Cookie")
	for _, c := range kept {
		h.Add("Set-Cookie", c)
	}
}

func (s *server) problem(ctx context.Context, err error) serviceProblem {
	return serviceProblem{p: s.p, r: requestFrom(ctx), err: err}
}

// sessionStarted answers setup (201) and login (200): it sets the session cookie and returns the
// session info. The token only travels in the cookie.
type sessionStarted struct {
	status  int
	r       *http.Request
	session model.Session
	token   string
	update  *gen.UpdateNotice // SessionInfo.updateAvailable (updateNotice)
	pending *bool             // SessionInfo.setupPending (setupPending)
	rating  *gen.RatingSystem // SessionInfo.ratingSystem (ratingSystem)
	live    *bool             // SessionInfo.liveTv (liveTV)
}

func (s sessionStarted) visit(w http.ResponseWriter) error {
	var buf bytes.Buffer
	info := toSessionInfo(s.session)
	info.UpdateAvailable, info.SetupPending, info.RatingSystem, info.LiveTv = s.update, s.pending, s.rating, s.live
	if err := json.NewEncoder(&buf).Encode(info); err != nil {
		return err
	}
	dropSessionCookie(w.Header()) // a cookie refreshed by the middleware gives way to the new one
	setSessionCookie(w, s.r, s.token, s.session.ExpiresAt)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(s.status)
	_, err := buf.WriteTo(w)
	return err
}

func (s sessionStarted) VisitRunSetupResponse(w http.ResponseWriter) error { return s.visit(w) }
func (s sessionStarted) VisitLoginResponse(w http.ResponseWriter) error    { return s.visit(w) }
func (s sessionStarted) VisitAcceptInvitationResponse(w http.ResponseWriter) error {
	return s.visit(w)
}

// sessionSwitched answers selectProfile: the session continues with the chosen profile (same
// cookie) and the browser drops its cached images.
type sessionSwitched struct {
	session model.Session
	update  *gen.UpdateNotice // SessionInfo.updateAvailable (updateNotice)
	pending *bool             // SessionInfo.setupPending (setupPending)
	rating  *gen.RatingSystem // SessionInfo.ratingSystem (ratingSystem)
	live    *bool             // SessionInfo.liveTv (liveTV)
}

func (s sessionSwitched) VisitSelectProfileResponse(w http.ResponseWriter) error {
	var buf bytes.Buffer
	info := toSessionInfo(s.session)
	info.UpdateAvailable, info.SetupPending, info.RatingSystem, info.LiveTv = s.update, s.pending, s.rating, s.live
	if err := json.NewEncoder(&buf).Encode(info); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Clear-Site-Data", clearSiteDataCache)
	w.WriteHeader(http.StatusOK)
	_, err := buf.WriteTo(w)
	return err
}

// loggedOut clears the cookie and answers 204. An app (bearer) gets neither a cookie nor
// Clear-Site-Data (concept 27 4.3).
type loggedOut struct {
	r   *http.Request
	app bool
}

func (l loggedOut) VisitLogoutResponse(w http.ResponseWriter) error {
	if !l.app {
		dropSessionCookie(w.Header()) // a cookie refreshed by the middleware must not survive the logout
		clearSessionCookie(w, l.r)
		w.Header().Set("Clear-Site-Data", clearSiteDataCache)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (e serviceProblem) VisitAppLoginResponse(w http.ResponseWriter) error { return e.visit(w) }

// AppLogin signs an Android app in (ADR 0040). The device id the app holds comes from the body or,
// without it, from DeviceHeader; the answer carries the token and the device id the server kept.
// The middleware drops every cookie of this route.
func (s *server) AppLogin(ctx context.Context, req gen.AppLoginRequestObject) (gen.AppLoginResponseObject, error) {
	body := deref(req.Body)
	device := deref(body.DeviceId)
	if device == "" {
		if r := requestFrom(ctx); r != nil {
			device = appDeviceID(r)
		}
	}
	session, token, err := s.opts.Auth.AppLogin(model.WithClientIP(ctx, s.clientAddr(ctx)), string(body.Email), deref(body.Password),
		body.DeviceName, string(body.Kind), device, userAgent(ctx))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	info := toSessionInfo(session)
	info.UpdateAvailable, info.RatingSystem, info.LiveTv = s.updateNotice(ctx, session), s.ratingSystem(ctx), s.liveTV(ctx, session)
	return appLoggedIn{body: gen.AppLogin{Token: token, DeviceId: session.DeviceID, Session: info}}, nil
}

// appLoggedIn answers appLogin with Cache-Control: no-store (the body carries the token).
type appLoggedIn struct{ body gen.AppLogin }

func (a appLoggedIn) VisitAppLoginResponse(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	return gen.AppLogin200JSONResponse(a.body).VisitAppLoginResponse(w)
}

func userAgent(ctx context.Context) string {
	if r := requestFrom(ctx); r != nil {
		return r.UserAgent()
	}
	return ""
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (s *server) GetSetupStatus(ctx context.Context, _ gen.GetSetupStatusRequestObject) (gen.GetSetupStatusResponseObject, error) {
	required, err := s.opts.Auth.SetupRequired(ctx)
	if err != nil {
		return s.problem(ctx, err), nil
	}
	out := gen.GetSetupStatus200JSONResponse{SetupRequired: required}
	// The wizard shows the transcode hardware and the inotify limit (A-1); once an account exists,
	// the state is the admin's (getSystemInfo). Why a probe failed is the owner's to learn
	// (concept 22, 3.5).
	if required && s.opts.Admin != nil {
		info, err := s.opts.Admin.SystemInfo(ctx)
		if err != nil {
			return s.problem(ctx, err), nil
		}
		sys := toSystemInfo(info)
		for i := range sys.Gpu.Candidates {
			sys.Gpu.Candidates[i].Reason = nil
		}
		out.System = &sys
	}
	return out, nil
}

func (s *server) RunSetup(ctx context.Context, req gen.RunSetupRequestObject) (gen.RunSetupResponseObject, error) {
	body := deref(req.Body)
	in := model.SetupRequest{
		Email:       string(body.Email),
		Password:    deref(body.Password),
		Language:    string(deref(body.Language)),
		TMDBKey:     deref(body.TmdbApiKey),
		ProfileName: deref(body.ProfileName),
		Accent:      string(deref(body.Accent)),
	}
	if body.Library != nil {
		lib := libraryRequest(*body.Library)
		in.Library = &lib
	}
	session, token, err := s.opts.Admin.RunSetup(model.WithClientIP(ctx, s.clientAddr(ctx)), in, userAgent(ctx))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return sessionStarted{status: http.StatusCreated, r: requestFrom(ctx), session: session, token: token,
		update: s.updateNotice(ctx, session), pending: s.setupPending(ctx, session),
		rating: s.ratingSystem(ctx), live: s.liveTV(ctx, session)}, nil
}

func (s *server) Login(ctx context.Context, req gen.LoginRequestObject) (gen.LoginResponseObject, error) {
	body := deref(req.Body)
	session, token, err := s.opts.Auth.Login(model.WithClientIP(ctx, s.clientAddr(ctx)), string(body.Email), deref(body.Password), userAgent(ctx))
	if err != nil {
		return s.problem(ctx, err), nil
	}
	return sessionStarted{status: http.StatusOK, r: requestFrom(ctx), session: session, token: token,
		update: s.updateNotice(ctx, session), pending: s.setupPending(ctx, session),
		rating: s.ratingSystem(ctx), live: s.liveTV(ctx, session)}, nil
}

func (s *server) Logout(ctx context.Context, _ gen.LogoutRequestObject) (gen.LogoutResponseObject, error) {
	session, ok := sessionFrom(ctx)
	if ok {
		// Playback first: it revokes the stream tokens and stops their HLS output; auth then
		// revokes the browser session (and, in the same transaction, any playback left).
		if s.opts.Playback != nil {
			if err := s.opts.Playback.EndSession(ctx, session.ID); err != nil {
				return s.problem(ctx, err), nil
			}
		}
		// The listen sessions of the radio end with it (concept 16, 3.7).
		if s.opts.Radio != nil {
			if err := s.opts.Radio.EndSession(ctx, session.ID, model.StoppedByLogout); err != nil {
				return s.problem(ctx, err), nil
			}
		}
		// So do the TV streams (concept 31 section 14).
		if s.opts.Live != nil {
			s.opts.Live.EndSession(ctx, session.ID)
		}
		if err := s.opts.Auth.Logout(ctx, session.ID); err != nil {
			return s.problem(ctx, err), nil
		}
	}
	return loggedOut{r: requestFrom(ctx), app: session.IsBearer()}, nil
}

func (s *server) GetSession(ctx context.Context, _ gen.GetSessionRequestObject) (gen.GetSessionResponseObject, error) {
	session, ok := sessionFrom(ctx)
	if !ok {
		// The scoped gate only lets requests with a session through.
		return nil, errors.New("getSession reached without a session")
	}
	info := toSessionInfo(session)
	info.UpdateAvailable = s.updateNotice(ctx, session)
	info.SetupPending = s.setupPending(ctx, session)
	info.RatingSystem = s.ratingSystem(ctx)
	info.Wishes = s.wishRights(ctx, session)
	info.LiveTv = s.liveTV(ctx, session)
	if s.opts.Profiles != nil {
		// The metadata languages a profile may choose (ADR 0018), for the profile page of every
		// account (the page is an account operation, so the list rides on the session).
		langs, err := s.opts.Profiles.AvailableMetadataLanguages(ctx)
		if err != nil {
			return s.problem(ctx, err), nil
		}
		info.AvailableMetadataLanguages = &langs
	}
	return gen.GetSession200JSONResponse(info), nil
}

// setupPending is SessionInfo.setupPending (concept 22, F-11): true while the guided wizard is
// open, only in the owner's sessions with the primary profile active (the wizard's operations are
// x-visibility owner); nil otherwise, without an admin service and when the setting cannot be read
// (the app then simply does not lead into the wizard).
func (s *server) setupPending(ctx context.Context, session model.Session) *bool {
	if !session.IsOwner() || !session.IsPrimary() || s.opts.Admin == nil {
		return nil
	}
	pending, err := s.opts.Admin.SetupPending(ctx)
	if err != nil {
		s.p.log.WarnContext(ctx, "read the setup wizard", "err", err)
		return nil
	}
	return &pending
}

// updateNotice is SessionInfo.updateAvailable (A-5): a newer published version, only for
// administrators; nil otherwise and without an admin service.
func (s *server) updateNotice(ctx context.Context, session model.Session) *gen.UpdateNotice {
	if !session.IsAdmin() || s.opts.Admin == nil {
		return nil
	}
	n := s.opts.Admin.UpdateAvailable(ctx)
	if n == nil {
		return nil
	}
	return &gen.UpdateNotice{Version: n.Version, Url: n.URL}
}
