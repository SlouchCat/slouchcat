package logging

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"
)

// fakeSecrets must never appear in log output.
var fakeSecrets = []string{
	"hunter2-FAKE", "tok_FAKE_123", "pin-FAKE-0815", "apikey-FAKE-xyz", "Bearer FAKE.jwt.value",
	"xapikey-FAKE", "s3cr3t-FAKE", "query-FAKE-key", "st-FAKE-token", "err-FAKE-key", "with-FAKE",
	"group-FAKE-pw", "url-FAKE-key", "msg-FAKE-key", "90817263", "pl-FAKE-media", "pl-FAKE-init", "pl-FAKE-seg",
	"yt-FAKE-key", "ytq-FAKE-key", "tvdb-FAKE-key", "tvdbpin-FAKE", "apikeyq-FAKE",
	"dt-FAKE-token", "dtsub-FAKE-token", "dterr-FAKE-token", "verifier-FAKE-hash",
	"auth-FAKE-feed", "token-FAKE-feed", "access-FAKE-feed", "secret-FAKE-feed", "sig-FAKE-enc", "signature-FAKE-enc",
	// M8: e-mail server, Telegram bot, backup passphrase, VAPID key and push subscription.
	"smtp-FAKE-pass", "smtpkey-FAKE-pass", "bot-FAKE-token", "BotFakeSecret_123", "BotErrSecret-456", "phrase-FAKE-backup",
	"vapid-FAKE-private", "p256dh-FAKE-key", "authsecret-FAKE", "push.example.test/FAKE-endpoint",
	// M9: the webhook token travels in the path of the receiver (I-8, plan 3.8 point 8).
	"WebhookFAKEtoken_01234567890abcdefghij", "WebhookFAKEerrtoken-01234567890abcdef",
	// The device cookie: the lockout key of AN-11 (ADR 0005); its value was logged on a cancelled write.
	"device-FAKE-cookie",
	"WebhookFAKEshouty-01234567890abcdefgh",
	// Concept 15 P-8 (ADR 0024): the shared token of the updater companion.
	"updater-FAKE-token", "updater-FAKE-bearer",
	// Concept 27 (ADR 0040): the bearer tokens of the Android apps and the device id in the header.
	"apptoken-FAKE", "devicetoken-FAKE", "Bearer app-FAKE-bearer", "devhdr-FAKE-id", "deviceid-FAKE-app",
}

func logAll(t *testing.T, format Format) string {
	t.Helper()
	var buf bytes.Buffer
	log, err := New(&buf, format, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log = log.With("token", "with-FAKE", "component", "test")

	log.Info("top-level keys",
		"password", "hunter2-FAKE",
		"Token", "tok_FAKE_123",
		"pin", "pin-FAKE-0815",
		slog.Group("profile", slog.Int("PIN", 90817263)), // numeric secret, listed in fakeSecrets; long enough not to occur in a timestamp
		"apiKey", "apikey-FAKE-xyz",
		"Authorization", "Bearer FAKE.jwt.value",
		"X-Api-Key", "xapikey-FAKE",
		"client_secret", "s3cr3t-FAKE",
		"youtube_api_key", "yt-FAKE-key",
		"tvdbApiKey", "tvdb-FAKE-key",
		"TVDB_PIN", "tvdbpin-FAKE",
		"offline_pin_verifier", "verifier-FAKE-hash",
		"user", "marco",
	)
	log.Info("nested group",
		slog.Group("request",
			slog.String("method", "GET"),
			slog.Group("auth", slog.String("Password", "group-FAKE-pw"), slog.Int("attempt", 2)),
		),
	)
	log.WithGroup("tmdb").Info("url strings",
		"url", "https://api.themoviedb.org/3/movie/1?language=de&api_key=query-FAKE-key",
		"stream", "/api/v1/items/1/hls/main.m3u8?st=st-FAKE-token&segment=3",
		"parsed", &url.URL{Scheme: "https", Host: "example.org", RawQuery: "api_key=url-FAKE-key"},
		"err", fmt.Errorf("fetch: %w", errors.New(`Get "https://x.test/?api_key=err-FAKE-key": timeout`)),
		"first", "first=kept",
		"youtube", "https://www.googleapis.com/youtube/v3/search?part=snippet&q=x&key=ytq-FAKE-key&maxResults=5",
		"other", "https://x.test/login?apikey=apikeyq-FAKE",
		// Download token of M5 (getDownloadFile, getDownloadSubtitle).
		"download", "/api/v1/downloads/01JZZZZZZZZZZZZZZZZZZZZZZZ/file?dt=dt-FAKE-token",
		"subtitle", "/api/v1/downloads/01JZZZZZZZZZZZZZZZZZZZZZZZ/subtitles/3.vtt?lang=de&dt=dtsub-FAKE-token",
		"fetch", fmt.Errorf("fetch: %w", errors.New(`Get "http://x.test/api/v1/downloads/1/file?DT=dterr-FAKE-token": EOF`)),
		// An HLS playlist quoted in an error: every line carries the stream token (plan 5.4).
		// Private podcast feeds and their enclosures (M6).
		"feed", "https://feeds.example.org/show.rss?auth=auth-FAKE-feed&format=mp3",
		"feeds", "https://x.test/rss?Token=token-FAKE-feed;access_token=access-FAKE-feed&secret=secret-FAKE-feed",
		"enclosure", fmt.Errorf("fetch: %w", errors.New(`Get "https://cdn.test/ep.mp3?sig=sig-FAKE-enc&Signature=signature-FAKE-enc&expires=99": EOF`)),
		"playlist", fmt.Errorf("parse playlist: %w", errors.New("#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4?st=pl-FAKE-init\"\nmedia.m3u8?st=pl-FAKE-media\nseg/0?st=pl-FAKE-seg\n")),
	)
	log.Warn("message with https://x.test/?api_key=msg-FAKE-key inside")
	// M8: the e-mail server, the Telegram bot (its token sits in every API path), backups and Web Push.
	log.Info("notification secrets",
		"smtp_password", "smtp-FAKE-pass",
		"SMTPPassword", "smtpkey-FAKE-pass",
		"bot_token", "bot-FAKE-token",
		"url", "https://api.telegram.org/bot123456789:BotFakeSecret_123/getMe",
		"err", fmt.Errorf("telegram: %w", errors.New(`Post "https://api.telegram.org/bot42:BotErrSecret-456/sendMessage": EOF`)),
		"passphrase", "phrase-FAKE-backup",
		"vapid_private_key", "vapid-FAKE-private",
		"device_id", "device-FAKE-cookie",
		slog.Group("subscription",
			slog.String("endpoint", "https://push.example.test/FAKE-endpoint"),
			slog.String("p256dh", "p256dh-FAKE-key"),
			slog.String("auth_secret", "authsecret-FAKE"),
			slog.String("chat_id", "4242"),
		),
		"path", "/bottom/shelf",
	)
	// M9: the token in the path of the webhook receiver; the reported file path stays readable.
	log.Info("webhook received",
		"path", "/api/v1/webhooks/WebhookFAKEtoken_01234567890abcdefghij",
		"err", fmt.Errorf("receive: %w", errors.New(`POST "/api/v1/webhooks/WebhookFAKEerrtoken-01234567890abcdef": EOF`)),
		"reported_path", "/movies/Dune (2021)",
	)
	// The updater companion: the server sends its token only as a header and never logs it; a slip
	// with the key names still is redacted.
	log.Info("updater request", "updater_token", "updater-FAKE-token", "Authorization", "Bearer updater-FAKE-bearer",
		"updater_url", "http://slouchcat-updater:8099/status")
	// Concept 27: what the Android apps send (a slip with the key names still is redacted).
	log.Info("app request", "app_token", "apptoken-FAKE", "deviceToken", "devicetoken-FAKE",
		"authorization", "Bearer app-FAKE-bearer", "X-Slouchcat-Device", "devhdr-FAKE-id", "deviceId", "deviceid-FAKE-app",
		"X-Slouchcat-Client", "mobile/1.2.3")
	// A mistyped route still carries a real token: the guard must not care about the spelling.
	log.Info("webhook 404", "path", "/api/v1/WEBHOOKS/WebhookFAKEshouty-01234567890abcdefgh")
	return buf.String()
}

func TestRedaction(t *testing.T) {
	for _, format := range []Format{FormatJSON, FormatText} {
		t.Run(string(format), func(t *testing.T) {
			out := logAll(t, format)
			t.Log("\n" + out)
			for _, secret := range fakeSecrets {
				if strings.Contains(out, secret) {
					t.Errorf("output contains secret %q", secret)
				}
			}
			for _, keep := range []string{
				"marco", "GET", "attempt", "language=de", "segment=3", "first=kept", "component",
				"api_key=" + Redacted, "st=" + Redacted, "api.themoviedb.org", "example.org",
				"key=" + Redacted, "apikey=" + Redacted, "maxResults=5", "q=x",
				"dt=" + Redacted, "lang=de", "/subtitles/3.vtt",
				"auth=" + Redacted, "format=mp3", "access_token=" + Redacted, "sig=" + Redacted, "expires=99",
				"api.telegram.org/bot" + Redacted + "/getMe", "/bot" + Redacted + "/sendMessage", "4242", "/bottom/shelf",
				"/webhooks/" + Redacted, "/movies/Dune (2021)",
			} {
				if !strings.Contains(out, keep) {
					t.Errorf("output lost non-secret %q", keep)
				}
			}
		})
	}
}

func TestIsSensitiveKey(t *testing.T) {
	for key, want := range map[string]bool{
		"password": true, "PIN": true, "offline_pin": true, "access_token": true, "api_key": true, "youtube_api_key": true, "tvdbApiKey": true, "TVDB_PIN": true,
		"apiKey": true, "X-Api-Key": true, "authorization": true, "secret": true,
		"pin_hash": true, "profile_pin": true, "pinVerifier": true, "offline_pin_verifier": true, "trakt_client_id": true, "traktClientId": true, "client_id": true, "invitation_token": true, "token_hash": true, "password_hash": true, "device_id": true, "deviceId": true, "content_hash": false,
		"user": false, "path": false, "max_tokens": false, "mapping": false, "status": false,
		"smtp_password": true, "smtpPassword": true, "bot_token": true, "botToken": true, "passphrase": true, "backup_passphrase": true,
		"vapid_private_key": true, "vapidPrivateKey": true, "p256dh": true, "auth_secret": true, "endpoint": true, "push_endpoint": true,
		"chat_id": false, "smtp_host": false, "smtp_user": false,
		"fanart_api_key": true, "fanart_client_key": true, "client-key": true, "api-key": true,
		"googlebooks_api_key": true, "SLOUCHCAT_GOOGLEBOOKS_API_KEY": true, "googleBooksApiKey": true,
		"list_url": true, "listUrl": true, "list_key": false,
	} {
		if got := isSensitiveKey(key); got != want {
			t.Errorf("isSensitiveKey(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestNewRejectsUnknownFormat(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "xml", slog.LevelInfo); err == nil {
		t.Fatal("expected an error for format xml")
	}
}

// The listen token of the radio's live routes (rt, concept 16, rule 10) never reaches the log;
// the other query values and parameters that merely end in rt stay readable.
func TestRedactRadioToken(t *testing.T) {
	var buf bytes.Buffer
	log, err := New(&buf, FormatText, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("http request", "path", "/api/v1/radio/live/01JZZZZZZZZZZZZZZZZZZZZZZZ/index.m3u8?rt=rt-FAKE-token&_HLS_skip=YES&start=4",
		"err", fmt.Errorf("live: %w", errors.New(`GET "/api/v1/radio/live/1/seg/7?RT=rterr-FAKE-token": EOF`)))
	out := buf.String()
	for _, secret := range []string{"rt-FAKE-token", "rterr-FAKE-token"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	for _, keep := range []string{"rt=" + Redacted, "_HLS_skip=YES", "start=4", "/seg/7"} {
		if !strings.Contains(out, keep) {
			t.Errorf("output lost %q: %s", keep, out)
		}
	}
}

// Concept 25 (rule 10, build plan 1.3): the key of Seerr under every name it travels by and the
// password of Seerr's user routes never reach the log; X-API-User is a user number and stays.
func TestRedactSeerrKeys(t *testing.T) {
	for _, key := range []string{"seerr.api_key", "seerrApiKey", "seerrapikey", "SLOUCHCAT_SEERR_API_KEY", "X-Api-Key",
		"newPassword", "newpassword", "new_password", "password"} {
		if !isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"X-API-User", "seerr.url", "seerr_user_id", "password_state"} {
		if isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = true, want false", key)
		}
	}
	var buf bytes.Buffer
	log, err := New(&buf, FormatJSON, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("seerr", "seerr.api_key", "seerr-FAKE-key", "seerrApiKey", "seerr-FAKE-key2", "newPassword", "seerr-FAKE-pw",
		"password", "seerr-FAKE-pw2", "X-API-User", "4242")
	out := buf.String()
	for _, secret := range []string{"seerr-FAKE-key", "seerr-FAKE-key2", "seerr-FAKE-pw", "seerr-FAKE-pw2"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "4242") {
		t.Errorf("output lost X-API-User: %s", out)
	}
}

// Concept 25 stage 4 (rule 10, build step 4.6b): the keys of Radarr and Sonarr, read from Seerr,
// never reach the log under their own names.
func TestRedactArrKeys(t *testing.T) {
	for _, key := range []string{"radarrApiKey", "radarrapikey", "radarr_api_key", "sonarrApiKey", "sonarrapikey", "sonarr.api_key"} {
		if !isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"radarr_url", "sonarr_host", "arr_title_id"} {
		if isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = true, want false", key)
		}
	}
	var buf bytes.Buffer
	log, err := New(&buf, FormatJSON, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("arr", "radarrApiKey", "radarr-FAKE-key", "sonarrApiKey", "sonarr-FAKE-key", "radarr_url", "http://192.0.2.7:7878")
	out := buf.String()
	for _, secret := range []string{"radarr-FAKE-key", "sonarr-FAKE-key"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "192.0.2.7") {
		t.Errorf("output lost the address: %s", out)
	}
}

// Concept 27 stage 1 (K26 4.6 K-8, rule 10): the secrets of the pairing never reach the log under
// their own names: the voucher, the pickup secret and its hash, the meeting point id, the packet,
// the sealed token and the app's Google token.
func TestRedactPairingKeys(t *testing.T) {
	for _, key := range []string{"voucher", "pairing_voucher", "pairingVoucher", "pickup", "pickup_secret", "pickupHash",
		"pair_id", "pairId", "meeting_point", "meetingPointId", "packet", "sealedToken", "fcm_token", "fcmToken"} {
		if !isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"account_id", "session_id", "reason", "kind"} {
		if isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = true, want false", key)
		}
	}
	var buf bytes.Buffer
	log, err := New(&buf, FormatJSON, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("pairing", "pairing_voucher", "voucher-FAKE", "pickup_secret", "pickup-FAKE", "pair_id", "pair-FAKE",
		"fcm_token", "fcm-FAKE", "account_id", 42)
	out := buf.String()
	for _, secret := range []string{"voucher-FAKE", "pickup-FAKE", "pair-FAKE", "fcm-FAKE"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, `"account_id":42`) {
		t.Errorf("output lost the account: %s", out)
	}
}

// TestRedactLiveTV is K31-S-01 (a) and rule 10 for concept 31: the login of an IPTV provider never
// reaches the log, whether it travels as query parameters, as user info before the host, in the
// path of an Xtream stream or under the attribute keys of a source address. Slouchcat's own live
// paths and the radio's stay readable. The credentials are made up.
func TestRedactLiveTV(t *testing.T) {
	var buf bytes.Buffer
	log, err := New(&buf, FormatJSON, slog.LevelDebug)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("live reception broken",
		"err", errors.New(`Get "http://iptvuser:iptv-FAKE-pass@tv.example.org:8080/get.php?username=uname-FAKE&password=pw-FAKE&type=m3u": EOF`),
		"redirect", "https://cdn.example.org/live/xuser-FAKE/xpass-FAKE/12345.ts?User=u2-FAKE&PASS=p2-FAKE&format=ts",
		"hls", "http://cdn.example.org/live/xuser2-FAKE/xpass2-FAKE/777.m3u8",
		"stream_url", "http://plain.example.org/stream-FAKE.ts",
		"sourceUrl", "http://plain.example.org/source-FAKE.ts",
		"source_address", "http://plain.example.org/address-FAKE.ts",
		"list_url", "http://plain.example.org/list-FAKE.m3u",
		"guide_url", "http://plain.example.org/xmltv-FAKE.php",
		"playlistUrl", "http://plain.example.org/playlist-FAKE.m3u8",
		"segment_url", "http://plain.example.org/segment-FAKE.ts",
		"logo_url", "http://plain.example.org/logo.png?token-FAKE",
		"own", "/api/v1/live/channels/12/stream",
		"radio", "/api/v1/radio/live/01JZZZZZZZZZZZZZZZZZZZZZZZ/index.m3u8",
		"mail", "write to support@example.org about https://example.org/a",
	)
	out := buf.String()
	for _, secret := range []string{"iptvuser", "iptv-FAKE-pass", "uname-FAKE", "pw-FAKE", "xuser-FAKE", "xpass-FAKE",
		"u2-FAKE", "p2-FAKE", "xuser2-FAKE", "xpass2-FAKE", "stream-FAKE", "source-FAKE", "address-FAKE",
		"list-FAKE", "xmltv-FAKE", "playlist-FAKE", "segment-FAKE", "token-FAKE"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	for _, keep := range []string{"://" + Redacted + "@tv.example.org:8080", "type=m3u", "format=ts", "/live/" + Redacted + "/12345.ts",
		"/live/" + Redacted + "/777.m3u8", "/api/v1/live/channels/12/stream", "/api/v1/radio/live/01JZZZZZZZZZZZZZZZZZZZZZZZ/index.m3u8",
		"support@example.org", "https://example.org/a"} {
		if !strings.Contains(out, keep) {
			t.Errorf("output lost %q: %s", keep, out)
		}
	}
	for _, key := range []string{"stream_url", "streamUrl", "source_url", "sourceAddress", "source-address",
		"guide_url", "guideUrl", "playlist_url", "segmentUrl", "logo_url"} {
		if !isSensitiveKey(key) {
			t.Errorf("isSensitiveKey(%q) = false, want true", key)
		}
	}
}

// TestRedactLiveTVForms (review finding 9): a password with an "@" goes whole, and the Xtream
// forms /movie/, /series/ and /timeshift/ (with or without an extension) lose their credentials,
// while other paths stay readable.
func TestRedactLiveTVForms(t *testing.T) {
	cases := map[string]string{
		"http://u-FAKE:p@ss-FAKE@tv.example.org/get.php":                            "http://" + Redacted + "@tv.example.org/get.php",
		"http://tv.example.org/movie/mu-FAKE/mp-FAKE/4711.mkv":                      "http://tv.example.org/movie/" + Redacted + "/4711.mkv",
		"http://tv.example.org/series/su-FAKE/sp-FAKE/815.mp4":                      "http://tv.example.org/series/" + Redacted + "/815.mp4",
		"http://tv.example.org/timeshift/tu-FAKE/tp-FAKE/120/2026-12-10:20-00/7.ts": "http://tv.example.org/timeshift/" + Redacted + "/120/2026-12-10:20-00/7.ts",
		"http://tv.example.org/live/lu-FAKE/lp-FAKE/12":                             "http://tv.example.org/live/" + Redacted + "/12",
		"https://api.themoviedb.org/3/movie/550":                                    "https://api.themoviedb.org/3/movie/550",
		"/api/v1/live/channels/12/stream":                                           "/api/v1/live/channels/12/stream",
		"write to support@example.org about https://example.org/a?b=c@d":            "write to support@example.org about https://example.org/a?b=c@d",
	}
	for in, want := range cases {
		if got := RedactString(in); got != want {
			t.Errorf("RedactString(%q) = %q, want %q", in, got, want)
		}
	}
}
