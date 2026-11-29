// Package logging provides the only logger Slouchcat uses: log/slog behind a handler that redacts
// secrets (plan section 3.8, point 4; CLAUDE.md rule 10).
//
// Redaction happens in two ways:
//
//   - Attributes whose key names a secret (see sensitiveKeys) get the value "[redacted]", at any
//     depth of nested groups and for attributes added with Logger.With.
//
//   - Query parameters that carry secrets (api_key, apikey, key, st, dt, the live token lt, the
//     credentials of IPTV sources, every name ending in token, key, pass, …) are masked inside
//     every string value, inside error messages and inside the log message itself, so a logged URL
//     keeps its shape.
//
//   - Invitation tokens in URL paths (/invitations/<token>, /invite/<token>), webhook tokens in the
//     path of the receiver (/webhooks/<token>, M9), Telegram bot tokens in API paths
//     (/bot<id>:<secret>/…), the user part of a URL (scheme://user:pass@host) and the credentials
//     in Xtream paths (/live/<user>/<pass>/…, host/<user>/<pass>/<id>.ts) are masked in every string
//     value.
//
//   - Composite values (http.Header, url.Values, []string, map[string]string, map[string][]string)
//     are redacted element by element; an *http.Request is logged as its method and site only.
//
// A new key name that can carry a secret belongs in sensitiveKeys and in the test.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Redacted replaces every secret value.
const Redacted = "[redacted]"

// Format selects the output encoding of the logger.
type Format string

// Supported formats.
const (
	FormatJSON Format = "json"
	FormatText Format = "text"
)

// sensitiveKeys are attribute key suffixes that carry secrets. Keys are compared after lower-casing
// and removing '-' and '_', so "apiKey", "api_key", "X-Api-Key" and "tmdb_api_key" all match.
//
// M8 adds the e-mail server password (smtp_password), the Telegram bot token (bot_token), backup
// passphrases, the VAPID private key and the parts of a push subscription: its keys (p256dh,
// auth_secret) and its endpoint, a capability URL of the push service. M11 adds the address of
// the spotlight user list (list_url): it can carry a Trakt user name (plan 8.4). Concept 10 adds
// the personal key of Fanart.tv (client_key, also as query parameter); the keys go as headers,
// so this is a second line of defence. Concept 15 P-8 (ADR 0024): the token of the updater
// companion (updater_token, authorization) is covered by "token" and "authorization". Concept 25
// adds the key of Seerr (seerr.api_key, SLOUCHCAT_SEERR_API_KEY) and the body field newPassword of
// Seerr's password route; "apikey" and "password" already cover them, rule 10 wants them listed.
// Stage 4 of concept 25 adds the keys of Radarr and Sonarr that Slouchcat reads from Seerr
// (radarrApiKey, sonarrApiKey); they are held in memory only. Concept 27 (ADR 0040) adds the
// bearer tokens of the Android apps (app_token, device_token; "token" covers them too) and the
// device id an app names in the header X-Slouchcat-Device ("deviceid" covers device_id). Stage 1 of
// concept 27 (K26 4.6 K-8) adds the pairing: the voucher (pairing_voucher), the pickup secret of
// the pairing relay and its hash (pickup_secret, pickup_hash; "secret" covers the first), the
// meeting point id (pair_id, meeting_point_id), the sealed packet and token (packet,
// sealed_token) and the Google token of the app (fcm_token; "token" covers it too). Stage 0 of
// concept 28 (live TV, 12 5.4) adds the attributes that carry the addresses and headers of IPTV
// sources (cookie, set_cookie, username, source_url, stream_url, epg_url, playlist_url,
// manifest_url, segment_url, key_url, source_headers, headers, xtream_user); live_token,
// relay_secret, proxy_secret and xtream_password are covered by "token", "secret" and "password".
// Neither "lt" nor "url" is a suffix: they would hit default, result, alt and every address.
var sensitiveKeys = []string{"password", "pin", "token", "apikey", "authorization", "secret", "pinhash", "tokenhash", "passwordhash",
	"youtubeapikey", "tvdbapikey", "tvdbpin", "verifier", "clientid",
	"smtppassword", "bottoken", "passphrase", "vapidprivatekey", "p256dh", "authsecret", "endpoint",
	"listurl", "deviceid", "clientkey",
	"seerrapikey", "newpassword", "radarrapikey", "sonarrapikey",
	"apptoken", "devicetoken", "slouchcatdevice",
	"voucher", "pickup", "pickupsecret", "pickuphash", "pairid", "meetingpoint", "meetingpointid", "packet",
	"sealedtoken", "fcmtoken",
	"cookie", "setcookie", "username", "sourceurl", "streamurl", "epgurl", "playlisturl", "manifesturl",
	"segmenturl", "keyurl", "sourceheaders", "headers", "xtreamuser", "cookies"}

// sensitiveQuery matches the value of the query parameters api_key, apikey, key (YouTube Data API),
// st (stream token), dt (download token, M5), rt (radio listen token, concept 16) and the credentials of private podcast feeds and their
// enclosures (M6): auth, token, access_token, secret, sig and signature. Concept 28 (12 5.4) adds the
// live token (lt), the credentials of Xtream (get.php, player_api.php, xmltv.php) and of other IPTV
// sources (username, user, password, pass, passwd, pwd, u, p, auth_token, api_token, access_key,
// hash, jwt, session, sid) and every name that ends in token, key, pass, pwd, secret, sig,
// signature or auth (x_auth, stream_key). u and p also hit harmless values such as page numbers;
// redacting too much is harmless.
var sensitiveQuery = regexp.MustCompile(`(?i)((?:^|[?&;])(?:api_key|apikey|key|client_key|st|dt|rt|auth|token|access_token|secret|sig|signature|` +
	`lt|username|user|password|pass|passwd|pwd|u|p|auth_token|api_token|access_key|hash|jwt|session|sid|` +
	`[a-z0-9_.-]*(?:token|key|pass|pwd|secret|sig|signature|auth))=)[^&;#\s"']*`)

// New returns a logger that writes to w in the given format and level, with redaction applied.
func New(w io.Writer, format Format, level slog.Leveler) (*slog.Logger, error) {
	opts := &slog.HandlerOptions{Level: level}
	switch format {
	case FormatJSON:
		return slog.New(NewRedactingHandler(slog.NewJSONHandler(w, opts))), nil
	case FormatText:
		return slog.New(NewRedactingHandler(slog.NewTextHandler(w, opts))), nil
	default:
		return nil, fmt.Errorf("unknown log format %q", format)
	}
}

// RedactingHandler wraps another slog.Handler and removes secrets before records reach it.
type RedactingHandler struct {
	inner slog.Handler
}

// NewRedactingHandler wraps inner.
func NewRedactingHandler(inner slog.Handler) *RedactingHandler {
	return &RedactingHandler{inner: inner}
}

// Enabled reports whether the wrapped handler handles records at level.
func (h *RedactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

// Handle redacts the message and all attributes of r and passes the copy on.
func (h *RedactingHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, RedactString(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(redactAttr(a))
		return true
	})
	return h.inner.Handle(ctx, out)
}

// WithAttrs redacts attrs once and adds them to the wrapped handler.
func (h *RedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = redactAttr(a)
	}
	return &RedactingHandler{inner: h.inner.WithAttrs(clean)}
}

// WithGroup opens a group on the wrapped handler.
func (h *RedactingHandler) WithGroup(name string) slog.Handler {
	return &RedactingHandler{inner: h.inner.WithGroup(name)}
}

// sensitivePath matches the invitation token in a URL path: /invitations/<token>[/accept] of the
// API and /invite/<token> of the web app.
var sensitivePath = regexp.MustCompile(`(?i)(/(?:invitations|invite)/)[A-Za-z0-9_-]{16,}`)

// webhookPath matches the token in the path of the webhook receiver, /webhooks/<token> (M9, I-8);
// it is the whole authorisation of that route and must never reach a log (plan 3.8 point 8). The
// reported file path stays visible.
var webhookPath = regexp.MustCompile(`(?i)(/webhooks/)[A-Za-z0-9_-]{16,}`)

// botPath matches the token in a Telegram bot API path, /bot<bot id>:<secret>/<method> (M8); the
// URL of every bot request carries it.
var botPath = regexp.MustCompile(`(?i)(/bot)[0-9]+:[A-Za-z0-9_-]+`)

// userInfo matches the user part of a URL, scheme://user:pass@host (concept 28, 12 5.4). It runs to
// the last '@' before the path, query or fragment: IPTV passwords often hold a raw '@'
// (http://u:p@ss@host/), and the part after the first one is still the password.
var userInfo = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/?#\s]*@`)

// xtreamPath matches user and password in the stream paths of an Xtream source,
// /live|movie|series|timeshift/<user>/<pass>/… (12 5.4). Unlike the pattern of 12 5.4 it only
// matches as the first segment of a path (after the host, at the start of the value or after a
// space, quote, '=' or '('): Slouchcat's own route /api/v1/radio/live/<id>/seg/<n> and TMDB's
// /3/movie/<id>/… are no Xtream paths, and the instance of a problem answer is built from the
// redacted path.
var xtreamPath = regexp.MustCompile(`(?i)(://[^/\s"']+|^|[\s"'=(])/(live|movie|series|timeshift)/[^/\s]+/[^/\s]+/`)

// xtreamShort matches the short form of an Xtream stream address, host/<user>/<pass>/<id>[.ts|.m3u8],
// only in values recognised as an address (after scheme://host). M3U lists carry it without an
// extension too, so the extension is optional; the price is known and accepted (12 5.4: rather
// too much): an API address of the same shape, TMDB's /3/movie/550 or TVDB's /v4/series/81189,
// loses its first two segments in a log line.
var xtreamShort = regexp.MustCompile(`(?i)(://[^/\s]+)/[^/\s]+/[^/\s]+/(\d+)(\.(ts|m3u8))?\b`)

// RedactString masks the values of secret query parameters and the secrets that travel in a URL
// path (invitation, webhook, Telegram bot, user part, Xtream credentials) in s. The substitute
// path of the live relay (http://127.0.0.1:<port>/<random>/…, concept 28 path W) is no secret
// and needs no pattern.
func RedactString(s string) string {
	// The guards only skip work; they must not decide. They are therefore as case-insensitive as
	// the patterns behind them, or a mistyped /WEBHOOKS/<token> would pass through in the clear.
	lower := strings.ToLower(s)
	if strings.Contains(lower, "/invit") {
		s = sensitivePath.ReplaceAllString(s, "${1}"+Redacted)
	}
	if strings.Contains(lower, "/bot") {
		s = botPath.ReplaceAllString(s, "${1}"+Redacted)
	}
	if strings.Contains(lower, "/webhooks/") {
		s = webhookPath.ReplaceAllString(s, "${1}"+Redacted)
	}
	if strings.Contains(s, "://") {
		if strings.Contains(s, "@") {
			s = userInfo.ReplaceAllString(s, "${1}"+Redacted+"@")
		}
		s = xtreamShort.ReplaceAllString(s, "${1}/"+Redacted+"/"+Redacted+"/${2}${3}")
	}
	if strings.Contains(lower, "/live/") || strings.Contains(lower, "/movie/") || strings.Contains(lower, "/series/") ||
		strings.Contains(lower, "/timeshift/") {
		s = xtreamPath.ReplaceAllString(s, "${1}/${2}/"+Redacted+"/"+Redacted+"/")
	}
	if strings.Contains(s, "=") {
		s = sensitiveQuery.ReplaceAllString(s, "${1}"+Redacted)
	}
	return redactEncoded(s)
}

// redactEncoded covers an address nested in another one, percent-encoded
// (?url=http%3A%2F%2Fh%2Fget.php%3Fusername%3Dx or a user part with %40): the patterns run once
// more on the decoded text, and if that hides anything, the log gets the decoded, redacted text.
func redactEncoded(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	decoded, err := url.QueryUnescape(s)
	if err != nil || decoded == s {
		return s
	}
	if redacted := RedactString(decoded); redacted != decoded {
		return redacted
	}
	return s
}

func redactAttr(a slog.Attr) slog.Attr {
	if isSensitiveKey(a.Key) {
		return slog.String(a.Key, Redacted)
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, RedactString(v.String()))
	case slog.KindGroup:
		members := v.Group()
		clean := make([]slog.Attr, len(members))
		for i, m := range members {
			clean[i] = redactAttr(m)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(clean...)}
	case slog.KindAny:
		return slog.Attr{Key: a.Key, Value: redactAny(v)}
	default:
		return slog.Attr{Key: a.Key, Value: v}
	}
}

// redactAny covers the values that commonly embed URLs: errors (net/http includes the request
// URL in its errors) and *url.URL, and the composite values that carry headers, query values and
// argument lists (concept 28, 12 5.4). Other values pass unchanged.
func redactAny(v slog.Value) slog.Value {
	switch x := v.Any().(type) {
	case error:
		msg := x.Error()
		if clean := RedactString(msg); clean != msg {
			return slog.AnyValue(errors.New(clean))
		}
	case *url.URL:
		return slog.StringValue(RedactString(x.String()))
	case *http.Request:
		// Method and site only: path, query and headers of a request to a source are secrets.
		if x.URL == nil {
			return slog.StringValue(x.Method)
		}
		return slog.StringValue(strings.TrimSpace(x.Method + " " + netguard.Site(x.URL.String())))
	case http.Header:
		return slog.AnyValue(http.Header(redactMulti(x, isSensitiveKey)))
	case url.Values:
		return slog.AnyValue(url.Values(redactMulti(x, isSensitiveParam)))
	case map[string][]string:
		return slog.AnyValue(redactMulti(x, isSensitiveKey))
	case map[string]string:
		clean := make(map[string]string, len(x))
		for k, val := range x {
			clean[k] = redactValue(k, val, isSensitiveKey)
		}
		return slog.AnyValue(clean)
	case []string:
		return slog.AnyValue(redactArgs(x))
	}
	return v
}

// redactMulti copies m with every value of a secret name replaced and the others passed through
// RedactString.
func redactMulti(m map[string][]string, secret func(string) bool) map[string][]string {
	clean := make(map[string][]string, len(m))
	for k, vals := range m {
		out := make([]string, len(vals))
		for i, val := range vals {
			out[i] = redactValue(k, val, secret)
		}
		clean[k] = out
	}
	return clean
}

func redactValue(key, val string, secret func(string) bool) string {
	if secret(key) {
		return Redacted
	}
	return RedactString(val)
}

// redactArgs copies an argument list: the value after a flag that names a secret (-headers,
// -password), the value of a header line with a secret name ("Cookie: …") and every secret in the
// other elements are replaced.
func redactArgs(args []string) []string {
	clean := make([]string, len(args))
	for i, arg := range args {
		if i > 0 && strings.HasPrefix(args[i-1], "-") && isSensitiveKey(strings.TrimLeft(args[i-1], "-")) {
			clean[i] = Redacted
			continue
		}
		if name, _, ok := strings.Cut(arg, ":"); ok && name != "" && !strings.ContainsAny(name, " /") && isSensitiveKey(name) {
			clean[i] = name + ": " + Redacted
			continue
		}
		clean[i] = RedactString(arg)
	}
	return clean
}

// isSensitiveParam reports whether a query parameter name carries a secret: by the key rule or by
// the parameter list of sensitiveQuery (u, p, lt, …).
func isSensitiveParam(name string) bool {
	return isSensitiveKey(name) || sensitiveQuery.MatchString("&"+name+"=")
}

func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
	for _, s := range sensitiveKeys {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}
