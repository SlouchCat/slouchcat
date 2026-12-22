package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/oapi-codegen/runtime/types"

	"github.com/slouchcat/slouchcat/server/internal/api/gen"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/wishes"
)

// Session cookie and CSRF header (plan 3.8 point 7, contract description).
const (
	SessionCookie     = "slouchcat_session"
	DeviceCookie      = "slouchcat_device"
	CSRFHeader        = "X-Requested-With"
	CSRFHeaderValue   = "Slouchcat"
	sessionCookieDays = 30
	deviceCookieDays  = 400
)

var deviceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type sessionKey struct{}

type requestKey struct{}

// requestFrom returns the HTTP request stored by the authorize middleware, so strict handlers can
// read request properties (TLS, user agent) that the generated interface does not pass on.
func requestFrom(ctx context.Context) *http.Request {
	r, _ := ctx.Value(requestKey{}).(*http.Request)
	return r
}

// sessionFrom returns the session of the request, if the middleware resolved one.
func sessionFrom(ctx context.Context) (model.Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(model.Session)
	return s, ok
}

// visibilityOf maps "METHOD pattern" (pattern as chi reports it, with the base path) to the
// x-visibility marker of the contract. Every route the generated server registers is covered;
// a route without a marker fails closed (401) in the middleware.
func visibilityOf(spec *openapi3.T, base string) map[string]string {
	out := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			vis, _ := op.Extensions["x-visibility"].(string)
			out[method+" "+base+path] = vis
		}
	}
	return out
}

// clientsOf maps "METHOD pattern" to the x-clients list of the contract: the bearer kinds (app, tv)
// that may call the operation (ADR 0040). An operation without the list admits no bearer session.
func clientsOf(spec *openapi3.T, base string) map[string][]string {
	out := map[string][]string{}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			list, _ := op.Extensions["x-clients"].([]any)
			for _, c := range list {
				if name, ok := c.(string); ok {
					out[method+" "+base+path] = append(out[method+" "+base+path], name)
				}
			}
		}
	}
	return out
}

// Headers of the Android apps (ADR 0040).
const (
	// DeviceHeader names the device of a request without a session (checkOfflineRevocations,
	// appLogin); with a bearer session the device comes from the session.
	DeviceHeader = "X-Slouchcat-Device"
	// ClientHeader names the app and its version, mobile/1.2.3 or tv/1.2.3 (clientTooOld).
	ClientHeader = "X-Slouchcat-Client"
)

// Names in x-clients of the bearer kinds of session.
const (
	clientApp = "app"
	clientTV  = "tv"
)

// clientOf is the x-clients name of a bearer session's kind; "" for a browser session.
func clientOf(kind string) string {
	switch kind {
	case model.SessionApp:
		return clientApp
	case model.SessionDevice:
		return clientTV
	default:
		return ""
	}
}

// requestAuth is what the session middleware learnt about the caller.
type requestAuth struct {
	session  model.Session
	token    string
	extended bool // a browser session whose expiry moved (the cookie is renewed)
	ok       bool // a session of the right carrier
	// app marks a request of an Android app: it carries Authorization or X-Slouchcat-Device, or it is
	// appLogin. Such a request never gets a cookie, and a 401 clears none.
	app bool
	// conflict: the session cookie and Authorization came together (refused on every route).
	conflict bool
}

// resolveRequest finds the session of a request. A bearer token (Authorization) counts only for an
// app or device session, the cookie only for a browser session (concept 27 4.1): the kind is
// stored with the session, the server never derives it from the carrier.
//
// Only the scheme Bearer enters the bearer way. Any other Authorization (Basic of a reverse proxy
// in front of the web app) counts as no header: the browser keeps its cookie (code review M-1).
func resolveRequest(ctx context.Context, auth AuthService, r *http.Request, appRoute bool) requestAuth {
	scheme, token, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	hasBearer := strings.EqualFold(scheme, "Bearer")
	token = strings.TrimSpace(token) // RFC 6750: 1*SP after the scheme
	_, hasDevice := r.Header[DeviceHeader]
	out := requestAuth{app: hasBearer || hasDevice || appRoute}
	if !hasBearer {
		out.session, out.token, out.extended, out.ok = resolveSession(ctx, auth, r)
		return out
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		out.conflict = true
		return out
	}
	if auth == nil || token == "" {
		return out
	}
	s, _, err := auth.Resolve(model.WithCarrier(ctx, true), token)
	if err != nil || !s.IsBearer() {
		return out // a browser token as bearer is refused like an unknown one
	}
	out.session, out.token, out.ok = s, token, true
	return out
}

// appDeviceID is the device id an app names in DeviceHeader; "" when absent or malformed.
func appDeviceID(r *http.Request) string {
	if id := r.Header.Get(DeviceHeader); deviceIDPattern.MatchString(id) {
		return id
	}
	return ""
}

// noCookies is the ResponseWriter of an app request: it drops every Set-Cookie a handler or a
// middleware further in writes (concept 27 4.3: a bearer request never gets a cookie).
type noCookies struct {
	http.ResponseWriter
	wrote bool
}

func (w *noCookies) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		w.Header().Del("Set-Cookie")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *noCookies) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Flush passes on to the wrapped writer when it can flush.
func (w *noCookies) Flush() {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// dropUnwritten removes Set-Cookie when nothing was written yet (the headers still go out).
func (w *noCookies) dropUnwritten() {
	if !w.wrote {
		w.Header().Del("Set-Cookie")
	}
}

// Unwrap lets http.ResponseController reach the wrapped writer.
func (w *noCookies) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// clientVersion is a parsed ClientHeader: the app ("mobile" or "tv") and its version.
type clientVersion struct {
	app   string
	parts [3]int
}

// parseClient reads ClientHeader; ok is false for an absent or malformed value, which the server
// ignores (only the Android apps send it).
func parseClient(v string) (clientVersion, bool) {
	app, version, found := strings.Cut(strings.TrimSpace(v), "/")
	if !found || app == "" {
		return clientVersion{}, false
	}
	version, _, _ = strings.Cut(version, "-") // a build suffix such as 1.2.3-dev does not count
	version, _, _ = strings.Cut(version, "+")
	fields := strings.Split(version, ".")
	if len(fields) != 3 {
		return clientVersion{}, false
	}
	out := clientVersion{app: app}
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return clientVersion{}, false
		}
		out.parts[i] = n
	}
	return out, true
}

// less reports whether c is older than the version min ("1.2.3").
func (c clientVersion) less(min string) bool {
	m, ok := parseClient(c.app + "/" + min)
	if !ok {
		return false
	}
	for i := range c.parts {
		if c.parts[i] != m.parts[i] {
			return c.parts[i] < m.parts[i]
		}
	}
	return false
}

// DefaultMinClientVersions is the least version of each app the server accepts (concept 27 11.5):
// an older app gets 426 app_too_old. Today every version passes.
var DefaultMinClientVersions = map[string]string{"mobile": "0.0.0", "tv": "0.0.0"}

// clientTooOld reports whether the request names an app older than min allows.
func clientTooOld(r *http.Request, min map[string]string) bool {
	c, ok := parseClient(r.Header.Get(ClientHeader))
	if !ok {
		return false
	}
	least, known := min[c.app]
	return known && c.less(least)
}

// healthRoute is getHealth: an app too old for the server still reads contractVersion there.
const healthRoute = http.MethodGet + " " + BasePath + "/healthz"

// tooOldExempt are the routes an app older than the server accepts may still call (code review
// m-1): getHealth (contractVersion), checkOfflineRevocations (a revoked download must stop playing
// offline) and logout (the app can still sign out).
var tooOldExempt = map[string]bool{
	healthRoute: true,
	http.MethodPost + " " + BasePath + "/offline/revocations": true,
	http.MethodPost + " " + BasePath + "/auth/logout":         true,
}

// csrfOK accepts safe methods and state-changing requests that carry the custom header. Browsers
// never add it to cross-site form posts, so together with SameSite=Lax the cookie cannot be
// replayed from another origin. Checked after routing, so unknown routes still answer 404/405.
func csrfOK(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return r.Header.Get(CSRFHeader) == CSRFHeaderValue
	}
}

// authorize runs after routing (chi knows the pattern) and enforces the x-visibility of the
// operation: public passes; account needs a session (profile optional); scoped needs a session with
// an active profile (403 profile_required without); admin needs an administrator with the primary
// profile active (403 forbidden otherwise); owner needs the owner with the primary profile active
// (403 owner_required otherwise, ADR 0014). It stores the session in the context for the handlers. The
// cookie is read for every operation, so a public operation can still see who is logged in. A
// request without a valid device cookie gets one (PIN locks count per profile and device); with a
// session, the cookie follows the session's device and is renewed whenever the session is.
//
// Android apps (ADR 0040) send Authorization: Bearer with the token of an app or device session.
// Such a request never gets a cookie; the device comes from the session, or from DeviceHeader
// without one. A bearer session may call an account or scoped operation only when its x-clients
// (clients) names the session's kind, and never an admin or owner operation (403
// client_not_allowed). An app older than minClients allows gets 426 app_too_old on every route but
// the routes of tooOldExempt.
func (p problems) authorize(auth AuthService, visibility map[string]string, clients map[string][]string, minClients map[string]string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pattern := chi.RouteContext(r.Context()).RoutePattern()
			route := r.Method + " " + pattern
			if !tooOldExempt[route] && clientTooOld(r, minClients) {
				p.write(w, r, http.StatusUpgradeRequired, "app_too_old", "This app is older than the server accepts; update the app.")
				return
			}
			if !csrfOK(r) && !csrfExemptRoutes[route] {
				p.write(w, r, http.StatusForbidden, "csrf_header_missing",
					"State-changing requests need the header "+CSRFHeader+": "+CSRFHeaderValue+".")
				return
			}
			ctx := context.WithValue(r.Context(), requestKey{}, r)
			ra := resolveRequest(ctx, auth, r, appRoutes[route])
			session, hasSession := ra.session, ra.ok
			if ra.app {
				nc := &noCookies{ResponseWriter: w}
				// A handler that writes nothing leaves the headers to net/http, which sends them after
				// the handler returned: drop a cookie set on the way there too (code review m-9).
				defer nc.dropUnwritten()
				w = nc
			}
			if ra.conflict {
				p.write(w, r, http.StatusUnauthorized, "unauthenticated", "Send either the session cookie or a bearer token, not both.")
				return
			}
			switch {
			case hasSession && ra.app:
				ctx = model.WithDeviceID(ctx, session.DeviceID)
			case ra.app:
				ctx = model.WithDeviceID(ctx, appDeviceID(r))
			default:
				ctx = model.WithDeviceID(ctx, ensureDeviceCookie(w, r, session.DeviceID, ra.extended))
			}
			if hasSession {
				ctx = context.WithValue(ctx, sessionKey{}, session)
			}
			if ra.extended && !ra.app {
				// Sliding expiry: the browser keeps the cookie as long as the server keeps the session.
				setSessionCookie(w, r, ra.token, session.ExpiresAt)
			}
			r = r.WithContext(ctx)
			vis, known := visibility[route]
			switch {
			case known && vis == "public":
			case !known || vis == "system" || !validVisibility[vis]:
				p.log.WarnContext(ctx, "route without usable x-visibility", "method", r.Method, "pattern", pattern, "visibility", vis)
				p.write(w, r, http.StatusUnauthorized, "unauthenticated", "")
				return
			case !hasSession:
				if !ra.app {
					clearSessionCookie(w, r)
				}
				p.write(w, r, http.StatusUnauthorized, "unauthenticated", "A valid session is required.")
				return
			case session.IsBearer() && !slices.Contains(clients[route], clientOf(session.Kind)):
				// admin and owner operations carry no x-clients, so they land here for every bearer kind.
				p.write(w, r, http.StatusForbidden, "client_not_allowed", "This kind of session may not call this operation.")
				return
			case vis == "admin" && (!session.IsAdmin() || !session.IsPrimary()):
				p.write(w, r, http.StatusForbidden, "forbidden", "Only an administrator with the primary profile may do this.")
				return
			case vis == "owner" && (!session.IsOwner() || !session.IsPrimary()):
				// An administrator that is not the owner lands here: only the owner appoints.
				p.write(w, r, http.StatusForbidden, "owner_required", "Only the owner with the primary profile may do this.")
				return
			case vis == "scoped" && !session.HasProfile():
				p.write(w, r, http.StatusForbidden, "profile_required", "Choose a profile first.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// validVisibility lists the x-visibility values the middleware enforces; any other value fails
// closed.
var validVisibility = map[string]bool{"public": true, "account": true, "scoped": true, "admin": true, "owner": true}

// ensureDeviceCookie returns the device id of the request and keeps the device cookie in step with
// it. The device of the request's session (sessionDevice, empty without a session) wins over the
// cookie, which is rewritten to it: the downloads of a device and the revocation list that
// checkOfflineRevocations reads by the cookie hang on the session's device (K-7), also when the
// cookie expired or was dropped while the sliding session lived on. Without either, the id is fresh
// (128 random bits as 32 hex characters). renew (the session was extended) sets the cookie again
// with a fresh MaxAge, so it lives as long as the session.
func ensureDeviceCookie(w http.ResponseWriter, r *http.Request, sessionDevice string, renew bool) string {
	cookie := ""
	if c, err := r.Cookie(DeviceCookie); err == nil && deviceIDPattern.MatchString(c.Value) {
		cookie = c.Value
	}
	id := cookie
	if deviceIDPattern.MatchString(sessionDevice) {
		id = sessionDevice
	}
	if id == "" {
		var b [16]byte
		_, _ = rand.Read(b[:]) // crypto/rand.Read never fails
		id = hex.EncodeToString(b[:])
	}
	if id == cookie && !renew {
		return id
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure depends on the transport, see setSessionCookie
		Name:     DeviceCookie,
		Value:    id,
		Path:     "/",
		MaxAge:   deviceCookieDays * 24 * 3600,
		HttpOnly: true,
		Secure:   isTLS(r),
		SameSite: http.SameSiteLaxMode,
	})
	return id
}

// resolveSession returns the browser session of the cookie with its token and whether Resolve
// extended it. The token of an app or device session in the cookie counts as no session (concept 27
// 4.1: it would get a sliding expiry and a Set-Cookie).
func resolveSession(ctx context.Context, auth AuthService, r *http.Request) (session model.Session, token string, extended, ok bool) {
	if auth == nil {
		return model.Session{}, "", false, false
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return model.Session{}, "", false, false
	}
	s, extended, err := auth.Resolve(model.WithCarrier(ctx, false), c.Value)
	if err != nil || s.IsBearer() {
		return model.Session{}, "", false, false
	}
	return s, c.Value, extended, true
}

// appRoutes are the public operations only the Android apps call (appLogin, redeemPairingVoucher,
// proveServer): their answers never set a cookie, also without an app header.
var appRoutes = map[string]bool{
	http.MethodPost + " " + BasePath + "/auth/app-login":      true,
	http.MethodPost + " " + BasePath + "/auth/pairing/redeem": true,
	http.MethodPost + " " + BasePath + "/server/prove":        true,
}

// clientIP is the address the attempt limits count. Without trusted proxies it is the host of
// RemoteAddr and X-Forwarded-For is ignored (anyone could set it). When RemoteAddr is a trusted
// proxy, the address is the last X-Forwarded-For entry that is not itself a trusted proxy (the
// client as the nearest proxy saw it), or the first entry when every hop is trusted.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	if r == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remote, err := netip.ParseAddr(host)
	if err != nil || len(trusted) == 0 || !inPrefixes(trusted, remote.Unmap()) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return remote.Unmap().String() // a malformed chain is not believed
		}
		if ip = ip.Unmap(); !inPrefixes(trusted, ip) || i == 0 {
			return ip.String()
		}
	}
	return remote.Unmap().String()
}

func inPrefixes(prefixes []netip.Prefix, ip netip.Addr) bool {
	for _, p := range prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// clientAddr is clientIP of the request in ctx with the configured trusted proxies.
func (s *server) clientAddr(ctx context.Context) string {
	return clientIP(requestFrom(ctx), s.opts.TrustedProxies)
}

// setSessionCookie writes the session cookie. Secure is set when the request arrived over TLS,
// directly or through a reverse proxy (X-Forwarded-Proto), so plain-HTTP LAN use keeps working.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure depends on the transport, plain HTTP in the LAN is a supported setup (K-8 adds HTTPS via Caddy)
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   isTLS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: see setSessionCookie
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: isTLS(r), SameSite: http.SameSiteLaxMode,
	})
}

func isTLS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// sessionExpiry is the sliding lifetime of a browser session.
func sessionExpiry(now time.Time) time.Time { return now.Add(sessionCookieDays * 24 * time.Hour) }

// toSessionInfo maps a session to the contract type; the profile is absent until one is chosen.
// toRatingSystem maps a rating country with its steps (concept 22 section 4.11).
func toRatingSystem(rs model.RatingSystem) gen.RatingSystem {
	out := gen.RatingSystem{Country: rs.Country, Steps: make([]gen.RatingStep, 0, len(rs.Steps))}
	if rs.Name != "" {
		name := rs.Name
		out.Name = &name
	}
	for _, st := range rs.Steps {
		step := gen.RatingStep{Age: st.Age}
		if st.Label != "" {
			label := st.Label
			step.Label = &label
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}

// ratingSystem is SessionInfo.ratingSystem; nil without a profile service and when the rating
// country cannot be read (the app then prints every age as «ab N»).
func (s *server) ratingSystem(ctx context.Context) *gen.RatingSystem {
	if s.opts.Profiles == nil {
		return nil
	}
	rs, err := s.opts.Profiles.RatingSystem(ctx)
	if err != nil {
		s.p.log.WarnContext(ctx, "read the rating country", "err", err)
		return nil
	}
	out := toRatingSystem(rs)
	return &out
}

// liveTV is SessionInfo.liveTv (contract 1.58.0, concept 31 section 14): the live service decides
// from the rights the session carries, its in-memory catalog and the place of the request's device
// (rule 12). False without the service, absent without an active profile.
func (s *server) liveTV(ctx context.Context, session model.Session) *bool {
	if !session.HasProfile() {
		return nil
	}
	on := s.opts.Live != nil && s.opts.Live.Enabled(requestFrom(ctx), session)
	return &on
}

func toSessionInfo(s model.Session) gen.SessionInfo {
	info := gen.SessionInfo{Account: toAccount(s.Account)}
	if s.HasProfile() {
		p := toProfile(s.Profile)
		info.Profile = &p
	}
	return info
}

func toAccount(a model.Account) gen.Account {
	role := gen.AccountRoleUser
	if a.Role == model.RoleAdmin {
		role = gen.AccountRoleAdmin
	}
	return gen.Account{
		Id: a.ID, Email: types.Email(a.Email), Role: role, IsOwner: a.IsOwner, MaxRating: a.MaxRating,
		AllLibraries: a.AllLibraries, LibraryIds: nonNil(a.LibraryIDs), LiveTv: &a.LiveTV,
	}
}

func toProfile(p model.Profile) gen.Profile {
	out := gen.Profile{
		Id: p.ID, Name: p.Name, MaxRating: p.MaxRating, Language: gen.Language(p.Language),
		AllLibraries: p.AllLibraries, LibraryIds: nonNil(p.LibraryIDs), HasPin: p.HasPin, HasOfflinePin: p.HasOfflinePin,
		IsPrimary: p.IsPrimary, Limits: toPlaybackLimits(p.Limits), EffectiveLimits: toEffectiveLimits(p.Effective),
		CanRequest: &p.CanRequest, LiveTv: &p.LiveTV,
		AudioLanguages: nonNilStrings(p.Prefs.AudioLanguages), SubtitleMode: gen.SubtitleMode(p.Prefs.SubtitleMode),
		SubtitleLanguages: nonNilStrings(p.Prefs.SubtitleLanguages),
	}
	if p.Accent != "" {
		a := gen.Accent(p.Accent)
		out.Accent = &a
	}
	if p.MetadataLanguage != "" {
		m := p.MetadataLanguage
		out.MetadataLanguage = &m
	}
	return out
}

func toProfileSummary(p model.Profile) gen.ProfileSummary {
	out := gen.ProfileSummary{Id: p.ID, Name: p.Name, HasPin: p.HasPin, IsPrimary: p.IsPrimary}
	if p.Accent != "" {
		a := gen.Accent(p.Accent)
		out.Accent = &a
	}
	return out
}

func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// mapError turns a service error into a problem response. Handlers call it for every error they
// do not handle themselves.
func (p problems) mapError(w http.ResponseWriter, r *http.Request, err error) {
	// Live TV of contract 1.59.0 (live_handlers.go), after the refusals that must win.
	if !errors.Is(err, model.ErrSandbox) && !errors.Is(err, model.ErrNotFound) && p.writeLive(w, r, err) {
		return
	}
	var verr *model.ValidationError
	var folder *model.RecordingFolderError
	switch {
	// First: a refusal of sandbox mode may wrap a Seerr or wish error and must never read as one.
	case errors.Is(err, model.ErrSandbox):
		p.write(w, r, http.StatusConflict, "sandbox", "The server runs in sandbox mode: this action is switched off.")
	case errors.Is(err, model.ErrNotFound):
		p.write(w, r, http.StatusNotFound, "not_found", "")
	case errors.As(err, &folder):
		p.writeRecordingFolder(w, r, folder)
	// The recordings of the viewers (concept 32 section 13.1).
	case errors.Is(err, model.ErrRecordingNotYours):
		p.write(w, r, http.StatusForbidden, "recording_not_yours", "Only the profile that ordered the recording and the primary profile may change it.")
	case errors.Is(err, model.ErrProgrammeChanged):
		p.write(w, r, http.StatusConflict, "programme_changed", "No future programme of the channel starts at this time; load the guide again.")
	case errors.Is(err, model.ErrRecordingQuota):
		p.write(w, r, http.StatusConflict, "recording_quota_reached", "The account has reached its recording quota.")
	case errors.Is(err, model.ErrRecordingStorage):
		p.write(w, r, http.StatusConflict, "recording_storage_unavailable", "The recording folder is not set or cannot take a recording now.")
	case errors.Is(err, model.ErrRecordingNotPlayable):
		p.write(w, r, http.StatusConflict, "recording_not_playable", "The recording has no playable data yet, or its file cannot be read here.")
	case errors.Is(err, model.ErrProgressRequired):
		p.write(w, r, http.StatusConflict, "progress_required", "Report the progress of the playback first.")
	case errors.Is(err, model.ErrRecordingActive):
		p.write(w, r, http.StatusConflict, "recording_active", "A recording is planned or runs: this does not change now.")
	case errors.Is(err, model.ErrProgrammeTooLong):
		p.write(w, r, http.StatusUnprocessableEntity, "programme_too_long", "A recording is at most 12 hours long.")
	case errors.Is(err, model.ErrWebhookToken):
		p.write(w, r, http.StatusUnauthorized, "invalid_webhook_token", "No integration uses this address.")
	case errors.Is(err, model.ErrWebhookPathOutside):
		p.write(w, r, http.StatusUnprocessableEntity, "path_outside_roots",
			"The reported path lies under no library root. Slouchcat maps and resolves absolute "+
				"paths in the shape its own server uses, so check the path mapping of the integration.")
	case errors.Is(err, model.ErrWebhookRateLimited):
		w.Header().Set("Retry-After", "1")
		p.write(w, r, http.StatusTooManyRequests, "too_many_requests", "This integration sends too fast.")
	case errors.Is(err, model.ErrInvalidCredentials):
		p.write(w, r, http.StatusUnauthorized, "invalid_credentials", "Unknown e-mail or wrong password.")
	case errors.Is(err, model.ErrTooManyAttempts):
		w.Header().Set("Retry-After", "60")
		p.write(w, r, http.StatusTooManyRequests, "too_many_attempts", "Too many attempts; wait a minute and try again.")
	case errors.Is(err, model.ErrPinLocked):
		var locked *model.PinLockedError
		secs := 1
		if errors.As(err, &locked) {
			secs = max(1, int((locked.RetryAfter+time.Second-1)/time.Second))
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		p.writeProblem(w, r, http.StatusTooManyRequests, "pin_locked", "Too many wrong PINs; the profile is locked on this device.", nil, &secs)
	case errors.Is(err, model.ErrPinRequired):
		p.write(w, r, http.StatusForbidden, "pin_required", "This profile is protected by a PIN.")
	case errors.Is(err, model.ErrPinInvalid):
		p.write(w, r, http.StatusForbidden, "pin_invalid", "The PIN is wrong.")
	case errors.Is(err, model.ErrPrimaryProfileRequired):
		p.write(w, r, http.StatusForbidden, "primary_profile_required", "Only the account's primary profile may do this.")
	case errors.Is(err, model.ErrPrimaryProfile):
		p.write(w, r, http.StatusConflict, "primary_profile", "The primary profile of an account cannot be deleted.")
	case errors.Is(err, model.ErrOwnerProtected):
		p.write(w, r, http.StatusConflict, "owner_protected", "The owner cannot be demoted or deleted.")
	case errors.Is(err, model.ErrLastAdmin):
		p.write(w, r, http.StatusConflict, "last_admin", "The server would be left without an administrator.")
	case errors.Is(err, model.ErrAdminLimitsFixed):
		p.write(w, r, http.StatusConflict, "admin_limits_fixed",
			"An administrator always sees every library up to FSK 18; take the role away first.")
	case errors.Is(err, model.ErrAppSessionRequired):
		p.write(w, r, http.StatusForbidden, "app_session_required", "Only the phone app may pair a TV.")
	case errors.Is(err, model.ErrVoucherInvalid):
		p.write(w, r, http.StatusGone, "voucher_invalid", "The pairing code is unknown, expired or already used; show a new code.")
	case errors.Is(err, model.ErrInvitationGone):
		p.write(w, r, http.StatusGone, "invitation_gone", "The invitation link was used, has expired or was revoked.")
	case errors.Is(err, model.ErrSetupDone):
		p.write(w, r, http.StatusConflict, "setup_done", "The setup wizard already ran.")
	case errors.Is(err, model.ErrLibraryRequired):
		p.write(w, r, http.StatusUnprocessableEntity, "library_required", "The setup needs at least one library.")
	case errors.Is(err, model.ErrLibraryPathInvalid):
		p.write(w, r, http.StatusUnprocessableEntity, "library_path_invalid", "The library path must be an absolute, readable directory on the server.")
	case errors.Is(err, model.ErrScanRunning):
		w.Header().Set("Retry-After", "30")
		var sr *model.ScanRunningError
		if errors.As(err, &sr) && sr.Library != "" {
			p.write(w, r, http.StatusConflict, "scan_running", fmt.Sprintf("A scan of the library %q is running; try again when it has finished.", sr.Library))
			break
		}
		p.write(w, r, http.StatusConflict, "scan_running", "A scan of this library is running; it holds the folders it started with.")
	case errors.Is(err, model.ErrConfirmMismatch):
		p.write(w, r, http.StatusUnprocessableEntity, "confirm_mismatch", "The typed confirmation does not repeat what is about to be removed.")
	case errors.Is(err, model.ErrStale):
		p.write(w, r, http.StatusConflict, "stale", "The library changed since the form loaded it; load it again. Nothing was saved.")
	case errors.Is(err, model.ErrRootUnlisted):
		p.write(w, r, http.StatusConflict, "root_unlisted", "A folder of the library is neither kept nor removed by the request. Nothing was saved.")
	case errors.Is(err, model.ErrChanged):
		p.write(w, r, http.StatusConflict, "changed", "The files of the title changed since the preview; check it again.")
	case errors.Is(err, model.ErrDeleting):
		p.write(w, r, http.StatusConflict, "deleting", "It is being deleted right now.")
	case errors.Is(err, model.ErrNotDeletable):
		p.write(w, r, http.StatusUnprocessableEntity, "not_deletable", "This title has no delete: an extra, or a podcast episode that is only a reference from its feed.")
	case errors.Is(err, model.ErrFilesNotDeletable):
		detail := "A file of the title cannot be deleted; nothing was deleted."
		var fe *model.FilesNotDeletableError
		if errors.As(err, &fe) && fe.Reason != "" {
			detail = fmt.Sprintf("A file of the title cannot be deleted (%s); nothing was deleted.", fe.Reason)
		}
		p.write(w, r, http.StatusUnprocessableEntity, "files_not_deletable", detail)
	case errors.Is(err, model.ErrPlaying):
		var pe *model.PlayingError
		body := problemBody(r, http.StatusConflict, "playing", "A profile plays a title of what is about to be deleted; nothing was deleted.", nil, nil)
		if errors.As(err, &pe) && len(pe.Profiles) > 0 {
			names := append([]string{}, pe.Profiles...)
			body.PlayingProfiles = &names
		}
		p.send(w, http.StatusConflict, body)
	case errors.Is(err, model.ErrTMDBKeyInvalid):
		p.write(w, r, http.StatusUnprocessableEntity, "tmdb_key_invalid", "TMDB rejected the key.")
	case errors.Is(err, model.ErrUnauthenticated):
		p.write(w, r, http.StatusUnauthorized, "unauthenticated", "The stream token is missing, invalid, revoked or expired.")
	case errors.Is(err, model.ErrWatchLimit):
		ext := map[string]int{}
		var wl *model.WatchLimitError
		if errors.As(err, &wl) {
			ext["limitMinutes"], ext["usedMinutes"] = wl.LimitMinutes, wl.UsedMinutes
		}
		p.writeExtended(w, r, http.StatusForbidden, "watch_limit_reached", "The profile's daily watch time is used up.", ext)
	case errors.Is(err, model.ErrStreamLimit):
		ext := map[string]int{}
		var sl *model.StreamLimitError
		if errors.As(err, &sl) {
			ext["maxStreams"], ext["activeStreams"] = sl.MaxStreams, sl.ActiveStreams
		}
		p.writeExtended(w, r, http.StatusConflict, "stream_limit_reached", "The profile already runs as many streams as it may.", ext)
	case errors.Is(err, model.ErrLiveSlotsBusy):
		p.write(w, r, http.StatusConflict, "live_slots_busy", "No reception slot is free for this channel; watch a channel that is already received, or try again later.")
	case errors.Is(err, model.ErrLiveNoSignal):
		p.write(w, r, http.StatusServiceUnavailable, "live_no_signal", "The channel delivers no picture right now.")
	case errors.Is(err, model.ErrRadioCapacity):
		ext := map[string]int{}
		var rc *model.RadioCapacityError
		if errors.As(err, &rc) {
			ext["running"], ext["max"] = rc.Running, rc.Max
		}
		p.writeExtended(w, r, http.StatusConflict, "radio_capacity", "The server runs as many radio relays as it may.", ext)
	case errors.Is(err, model.ErrRadioUnreachable):
		p.write(w, r, http.StatusBadGateway, "radio_unreachable", "No stream of the station answered.")
	case errors.Is(err, model.ErrRadioNotAudio):
		p.write(w, r, http.StatusUnprocessableEntity, "radio_not_audio", "The stream does not deliver audio.")
	case errors.Is(err, model.ErrRadioOfferConflict):
		p.write(w, r, http.StatusConflict, "offer_conflict", "The radio offer changed meanwhile; compute the draft again on the new version.")
	case errors.Is(err, model.ErrRadioCatalogLoading):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "radio_catalog_loading", "The radio catalog is being loaded; try again shortly.")
	case errors.Is(err, model.ErrPathNotBrowsable):
		p.write(w, r, http.StatusNotFound, "path_not_browsable", "No such folder below a browsable root.")
	case errors.Is(err, model.ErrPathUnreachable):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "path_unreachable", "The file system did not answer; the mount may be gone.")
	case errors.Is(err, model.ErrBrowseBusy):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "browse_busy", "Too many folder listings are running; try again later.")
	case errors.Is(err, model.ErrTranscodeBusy):
		w.Header().Set("Retry-After", "30")
		p.write(w, r, http.StatusServiceUnavailable, "transcode_busy", "The server is busy transcoding; try again later.")
	case errors.Is(err, model.ErrSegmentRestarted):
		w.Header().Set("Retry-After", "1")
		p.write(w, r, http.StatusServiceUnavailable, "segment_restarted", "A newer seek restarted the encoder; retry the segment.")
	case errors.Is(err, model.ErrPlaybackSourceChanged):
		p.write(w, r, http.StatusConflict, "playback_source_changed", "The file changed since the playback started; start it again.")
	case errors.Is(err, model.ErrProviderNotConfigured):
		p.write(w, r, http.StatusUnprocessableEntity, "provider_not_configured", "The metadata provider has no key configured.")
	case errors.Is(err, model.ErrDeviceRequired):
		p.write(w, r, http.StatusConflict, "device_required", "The session has no device; sign in again in this browser.")
	case errors.Is(err, model.ErrNotDownloadable):
		p.write(w, r, http.StatusUnprocessableEntity, "not_downloadable", "Only movies, episodes, seasons, audiobooks and podcast episodes can be downloaded.")
	case errors.Is(err, model.ErrDownloadNotReady):
		p.write(w, r, http.StatusConflict, "download_not_ready", "The server is still preparing the download.")
	case errors.Is(err, model.ErrDownloadEvicted):
		p.write(w, r, http.StatusGone, "download_evicted", "The server removed its prepared copy; the next sync prepares it again.")
	case errors.Is(err, model.ErrNotListable):
		p.write(w, r, http.StatusUnprocessableEntity, "not_listable", "Seasons and extras cannot be put on the watchlist.")
	case errors.Is(err, model.ErrNotEditable):
		p.write(w, r, http.StatusUnprocessableEntity, "not_editable", "Collections from TMDB cannot be changed.")
	case errors.Is(err, model.ErrNotImplemented):
		p.write(w, r, http.StatusNotImplemented, "not_implemented", "Not implemented yet.")
	case errors.Is(err, model.ErrFeedExists):
		p.write(w, r, http.StatusConflict, "feed_exists", "The library already subscribes to this feed.")
	case errors.Is(err, model.ErrFeedUnreachable):
		p.write(w, r, http.StatusUnprocessableEntity, "feed_unreachable", "The feed could not be fetched.")
	case errors.Is(err, model.ErrFeedInvalid):
		p.write(w, r, http.StatusUnprocessableEntity, "feed_invalid", "The URL does not deliver an RSS podcast feed.")
	case errors.Is(err, model.ErrRootNotWritable):
		p.write(w, r, http.StatusUnprocessableEntity, "root_not_writable", "The podcast folder fails the folder check; episodes cannot be stored there.")
	case errors.Is(err, model.ErrRootRequired):
		p.write(w, r, http.StatusUnprocessableEntity, "root_required", "The podcast library has no podcast folder to store episodes in.")
	case errors.Is(err, model.ErrRatingBelowDefault):
		p.write(w, r, http.StatusUnprocessableEntity, "rating_below_library_default", "A title of an audio library may only be rated stricter than the library default.")
	case errors.Is(err, model.ErrEnclosureUnavailable):
		p.write(w, r, http.StatusBadGateway, "enclosure_unavailable", "The podcast host did not deliver the episode.")
	case errors.As(err, new(*model.WishNotAllowedError)):
		p.write(w, r, http.StatusForbidden, "wish_not_allowed", "The profile may not request this.")
	case errors.Is(err, errTMDBDown):
		p.write(w, r, http.StatusServiceUnavailable, "tmdb_unreachable", "TMDB did not answer; try again later.")
	case errors.Is(err, model.ErrWishNotRetryable):
		p.write(w, r, http.StatusConflict, "wish_not_retryable", "Only a failed wish of an existing account can be retried, and only while no other open wish holds the title.")
	case errors.Is(err, model.ErrSeerrUnreachable):
		p.write(w, r, http.StatusServiceUnavailable, "seerr_unreachable", "Seerr did not answer; try again later.")
	case errors.Is(err, model.ErrSeerrFailed):
		p.write(w, r, http.StatusBadGateway, "seerr_failed", "Seerr answered with an error.")
	case errors.Is(err, model.ErrWishNotPending):
		p.write(w, r, http.StatusConflict, "wish_not_pending", "The wish does not wait for an approval in Seerr any more.")
	case errors.Is(err, wishes.ErrDiscoverUnreachable):
		p.write(w, r, http.StatusServiceUnavailable, "seerr_unreachable", "Seerr did not answer and nothing is cached; try again later.")
	case errors.Is(err, wishes.ErrTagNameTaken):
		p.write(w, r, http.StatusConflict, "tag_name_taken", "Another profile has this tag name.")
	case errors.Is(err, model.ErrWishNotWithdrawable):
		p.write(w, r, http.StatusConflict, "wish_not_withdrawable", "The wish is past the approval and cannot be withdrawn.")
	case errors.Is(err, model.ErrTMDBUnreachable):
		p.write(w, r, http.StatusUnprocessableEntity, "tmdb_unreachable", "TMDB did not answer; try again or leave the key empty.")
	case errors.Is(err, model.ErrEnvWins), errors.Is(err, model.ErrSendFailed), errors.Is(err, model.ErrEmailSendFailed):
		p.writeDetailed(w, r, err)
	case errors.Is(err, model.ErrPassphraseRequired):
		p.write(w, r, http.StatusUnprocessableEntity, "passphrase_required", "A backup with secrets needs a passphrase.")
	case errors.Is(err, model.ErrPassphraseTooShort):
		p.write(w, r, http.StatusUnprocessableEntity, "passphrase_too_short", "The passphrase needs at least 12 characters.")
	case errors.Is(err, model.ErrPassphraseWrong):
		p.write(w, r, http.StatusUnprocessableEntity, "passphrase_wrong", "The passphrase does not open the backup.")
	case errors.Is(err, model.ErrBackupInvalid):
		p.write(w, r, http.StatusUnprocessableEntity, "backup_invalid", "The file is not an intact Slouchcat backup.")
	case errors.Is(err, model.ErrRestartPending):
		p.write(w, r, http.StatusConflict, "restart_pending", "A restart or a restore is already scheduled; the server restarts shortly.")
	case errors.Is(err, model.ErrBackupBusy):
		p.write(w, r, http.StatusConflict, "backup_busy", "A backup or a restore is running; try again once it is done.")
	case errors.Is(err, model.ErrBackupNewerThanServer):
		p.write(w, r, http.StatusUnprocessableEntity, "backup_newer_than_server", "The backup comes from a newer server version.")
	case errors.Is(err, model.ErrEmailNotConfigured):
		p.write(w, r, http.StatusUnprocessableEntity, "email_not_configured", "No e-mail server is configured.")
	case errors.Is(err, model.ErrTelegramTokenInvalid):
		p.write(w, r, http.StatusUnprocessableEntity, "telegram_token_invalid", "Telegram rejected the bot token.")
	case errors.Is(err, model.ErrTelegramUnreachable):
		p.write(w, r, http.StatusUnprocessableEntity, "telegram_unreachable", "Telegram did not answer; try again.")
	case errors.Is(err, model.ErrEmailTaken):
		p.write(w, r, http.StatusConflict, "email_taken", "Another account uses this e-mail.")
	case errors.Is(err, model.ErrRankTaken):
		p.write(w, r, http.StatusConflict, "rank_taken", "Another entry of the list already holds this place.")
	case errors.Is(err, model.ErrRefreshTooSoon):
		p.write(w, r, http.StatusTooManyRequests, "too_many_requests", "The list was fetched less than a minute ago; wait and try again.")
	case errors.Is(err, model.ErrJobNotFailed):
		p.write(w, r, http.StatusConflict, "job_not_failed", "Only a failed job can be queued again.")
	case errors.Is(err, model.ErrJobTypeNotRunnable):
		p.write(w, r, http.StatusConflict, "job_type_not_runnable", "This job type has no manual run; its runs come from events.")
	case errors.Is(err, model.ErrJobTypePaused):
		p.write(w, r, http.StatusConflict, "job_type_paused", "The job type is paused; resume it first.")
	case errors.Is(err, model.ErrJobTypeNotScheduled):
		p.write(w, r, http.StatusConflict, "job_type_not_scheduled", "This job type has no schedule.")
	case errors.Is(err, model.ErrJobTypeNotWindowable):
		p.write(w, r, http.StatusConflict, "job_type_not_windowable", "This job type has no time window of its own.")
	case errors.Is(err, model.ErrUpdateCheckDisabled):
		p.write(w, r, http.StatusUnprocessableEntity, "update_check_disabled", "The update check is switched off.")
	case errors.Is(err, model.ErrUpdateRunning):
		p.write(w, r, http.StatusConflict, "update_running", "An update is already being installed.")
	case errors.Is(err, model.ErrUpdaterUnavailable):
		p.write(w, r, http.StatusServiceUnavailable, "updater_unavailable", "The updater companion is not set up, does not answer or refused the server's token.")
	case errors.Is(err, model.ErrUpdaterOutdated):
		p.write(w, r, http.StatusServiceUnavailable, "updater_outdated", "The updater companion is from an older release and cannot switch the multicast companion.")
	case errors.Is(err, model.ErrCompanionSwitching):
		p.write(w, r, http.StatusConflict, "companion_switching", "The multicast companion is being switched on or off, or was less than a minute ago.")
	case errors.Is(err, model.ErrUpdateRefused):
		var refused *model.UpdateRefusedError
		code, detail := "update_refused", "The updater refused the order."
		if errors.As(err, &refused) {
			code = refused.Code
			if refused.Message != "" {
				detail = refused.Message
			}
		}
		p.write(w, r, http.StatusUnprocessableEntity, code, detail)
	case errors.Is(err, model.ErrChannelUnavailable):
		p.write(w, r, http.StatusUnprocessableEntity, "channel_unavailable", "The server has this channel not configured.")
	case errors.Is(err, model.ErrChannelDisabled):
		p.write(w, r, http.StatusUnprocessableEntity, "channel_disabled", "The channel is switched off, not linked or without subscription.")
	case errors.Is(err, model.ErrEventNotAllowed):
		p.write(w, r, http.StatusUnprocessableEntity, "event_not_allowed", "Only the main account receives the event errors.")
	case errors.Is(err, model.ErrPushUnavailable):
		p.write(w, r, http.StatusNotFound, "push_unavailable", "Web Push is not set up on this server.")
	case errors.Is(err, model.ErrAnnouncementPublished):
		p.write(w, r, http.StatusConflict, "announcement_published", "A published announcement cannot be changed.")
	case errors.Is(err, model.ErrSeerrNotConfigured):
		p.write(w, r, http.StatusUnprocessableEntity, "seerr_not_configured", "Seerr has no address or no api key.")
	case errors.Is(err, model.ErrSeerrKeyRequired):
		p.write(w, r, http.StatusUnprocessableEntity, "seerr_key_required", "An address on another host needs the api key again.")
	case errors.Is(err, model.ErrSeerrNotTested):
		p.write(w, r, http.StatusConflict, "seerr_not_tested", "Wishes go on only after a successful test of the saved connection to Seerr.")
	case errors.Is(err, model.ErrSeerrUserTaken):
		p.write(w, r, http.StatusConflict, "seerr_user_taken", "The Seerr user belongs to another account, is the shared user or is gone from Seerr.")
	case errors.Is(err, model.ErrPasswordNotSyncable):
		p.write(w, r, http.StatusConflict, "password_not_syncable", "The Seerr user is an administrator or signs in through Plex, Jellyfin or Emby; its password stays in Seerr.")
	case errors.Is(err, model.ErrProvisionDisabled):
		p.write(w, r, http.StatusConflict, "provision_disabled", "Opening accounts in Seerr is switched off.")
	case errors.Is(err, model.ErrInstanceUnchanged):
		p.write(w, r, http.StatusConflict, "instance_unchanged", "No other Seerr instance waits for a decision.")
	case errors.Is(err, model.ErrInstanceChanged):
		p.write(w, r, http.StatusConflict, "seerr_instance_changed", "Another Seerr instance answers; confirm or reset the mapping first.")
	case errors.As(err, &verr):
		p.writeValidation(w, r, verr)
	case errors.Is(err, context.Canceled):
		// client went away; nothing to send
	default:
		p.internal(w, r, err)
	}
}

// writeDetailed answers the M8 problems that carry a detail: env_wins names the field that comes
// from the environment in errors, send_failed and email_send_failed say why the sending failed
// (the services keep secrets out of that detail).
func (p problems) writeDetailed(w http.ResponseWriter, r *http.Request, err error) {
	var env *model.EnvWinsError
	var send *model.SendError
	detail := ""
	if errors.As(err, &send) {
		detail = send.Detail
	}
	switch {
	case errors.Is(err, model.ErrEnvWins):
		var fields []gen.FieldError
		if errors.As(err, &env) {
			fields = []gen.FieldError{{Field: env.Field, Code: "env_wins"}}
		}
		p.writeProblem(w, r, http.StatusUnprocessableEntity, "env_wins", "The value is set through the environment.", fields, nil)
	case errors.Is(err, model.ErrEmailSendFailed):
		p.write(w, r, http.StatusBadGateway, "email_send_failed", detail)
	default:
		p.write(w, r, http.StatusBadGateway, "send_failed", detail)
	}
}

func (p problems) writeValidation(w http.ResponseWriter, r *http.Request, verr *model.ValidationError) {
	fields := make([]gen.FieldError, 0, len(verr.Fields))
	for _, f := range verr.Fields {
		fields = append(fields, gen.FieldError{Field: f.Field, Code: f.Code})
	}
	p.writeProblem(w, r, http.StatusUnprocessableEntity, "validation_failed", "One or more fields are invalid.", fields, nil)
}
