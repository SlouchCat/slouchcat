// Package logging provides the only logger Slouchcat uses: log/slog behind a handler that redacts
// secrets (plan section 3.8, point 4; CLAUDE.md rule 10).
//
// Redaction happens in two ways:
//
//   - Attributes whose key names a secret (see sensitiveKeys) get the value "[redacted]", at any
//     depth of nested groups and for attributes added with Logger.With.
//
//   - Query parameters that carry secrets (api_key, apikey, key, st, dt) are masked inside every
//     string value, inside error messages and inside the log message itself, so a logged URL keeps
//     its shape.
//
//   - User info before the host of a URL (scheme://user:pass@host) and the credentials in the path
//     of an Xtream stream (/live/<user>/<password>/<id>.ts, concept 31) are masked in every string
//     value.
//
//   - Invitation tokens in URL paths (/invitations/<token>, /invite/<token>), webhook tokens in the
//     path of the receiver (/webhooks/<token>, M9) and Telegram bot tokens in API paths
//     (/bot<id>:<secret>/…) are masked in every string value.
//
// A new key name that can carry a secret belongs in sensitiveKeys and in the test.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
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
// sealed_token) and the Google token of the app (fcm_token; "token" covers it too). Concept 31
// (K31-S-01 a) adds the addresses of live TV sources, which can carry user and password
// (stream_url, source_url, source_address); packages 5 and 6 add the programme address of a login
// (guide_url, xmltv.php with user and password), the playlist and segment addresses of an HLS
// source (playlist_url, segment_url) and the logo address of a list (logo_url), whose query can
// carry a token.
var sensitiveKeys = []string{"password", "pin", "token", "apikey", "authorization", "secret", "pinhash", "tokenhash", "passwordhash",
	"youtubeapikey", "tvdbapikey", "tvdbpin", "verifier", "clientid",
	"smtppassword", "bottoken", "passphrase", "vapidprivatekey", "p256dh", "authsecret", "endpoint",
	"listurl", "deviceid", "clientkey",
	"seerrapikey", "newpassword", "radarrapikey", "sonarrapikey",
	"apptoken", "devicetoken", "slouchcatdevice",
	"voucher", "pickup", "pickupsecret", "pickuphash", "pairid", "meetingpoint", "meetingpointid", "packet",
	"sealedtoken", "fcmtoken",
	"streamurl", "sourceurl", "sourceaddress", "listurl", "guideurl", "playlisturl", "segmenturl", "logourl"}

// sensitiveQuery matches the value of the query parameters api_key, apikey, key (YouTube Data API),
// st (stream token), dt (download token, M5), rt (radio listen token, concept 16) and the credentials of private podcast feeds and their
// enclosures (M6): auth, token, access_token, secret, sig and signature; the login of IPTV providers
// (concept 31, K31-S-01 a): username, password, user and pass.
var sensitiveQuery = regexp.MustCompile(`(?i)((?:^|[?&;])(?:api_key|apikey|key|client_key|st|dt|rt|auth|token|access_token|secret|sig|signature|username|password|user|pass)=)[^&;#\s"']*`)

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

// userInfo matches the user info before the host of a URL, scheme://user[:password]@ (concept 31,
// K31-S-01 a). It runs greedy to the last "@" before the path, so a password with an "@" goes
// whole; the character class stops at a slash, "?", "#", space or quote, so a later "@" in a path,
// a query or a sentence is not taken for one.
var userInfo = regexp.MustCompile(`(://)[^/?#\s"'<>]*@`)

// xtreamPath matches the credentials in the path of an Xtream stream,
// /live|movie|series|timeshift/<user>/<password>/<id>[.ext] (concept 31, K31-S-01 a). It is narrow
// on purpose: only these prefixes, a numeric id after the two segments, so Slouchcat's own
// /api/v1/live/channels/12/stream and /3/movie/550 do not match. The radio's own
// /radio/live/<id>/seg/7 is captured in group 1 and left alone.
var xtreamPath = regexp.MustCompile(`(/radio)?(/(?:live|movie|series|timeshift)/)[^/\s"']+/[^/\s"']+/(\d+(?:\.[A-Za-z0-9]+)?)\b`)

// xtreamPrefixes are the guards of xtreamPath.
var xtreamPrefixes = []string{"/live/", "/movie/", "/series/", "/timeshift/"}

// redactXtream replaces the credentials of every Xtream path in s.
func redactXtream(s string) string {
	return xtreamPath.ReplaceAllStringFunc(s, func(m string) string {
		g := xtreamPath.FindStringSubmatch(m)
		if g[1] != "" {
			return m
		}
		return g[2] + Redacted + "/" + g[3]
	})
}

// RedactString masks the values of secret query parameters, the tokens that travel in a URL path
// (invitation, webhook, Telegram bot), the user info of a URL and the credentials of an Xtream
// stream path in s.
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
	if strings.Contains(s, "@") && strings.Contains(s, "://") {
		s = userInfo.ReplaceAllString(s, "${1}"+Redacted+"@")
	}
	if slices.ContainsFunc(xtreamPrefixes, func(p string) bool { return strings.Contains(lower, p) }) {
		s = redactXtream(s)
	}
	if !strings.Contains(s, "=") {
		return s
	}
	return sensitiveQuery.ReplaceAllString(s, "${1}"+Redacted)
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
// URL in its errors) and *url.URL. Other values pass unchanged.
func redactAny(v slog.Value) slog.Value {
	switch x := v.Any().(type) {
	case error:
		msg := x.Error()
		if clean := RedactString(msg); clean != msg {
			return slog.AnyValue(errors.New(clean))
		}
	case *url.URL:
		return slog.StringValue(RedactString(x.String()))
	}
	return v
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
