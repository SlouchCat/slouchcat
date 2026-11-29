package ingest

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Origin is scheme, host and port with the default port written out; it matches the form of
// the catalog (live/catalog origin).
func TestOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"https://CDN.example.invalid/a.ts":     "https://cdn.example.invalid:443",
		"http://cdn.example.invalid/a.ts":      "http://cdn.example.invalid:80",
		"https://cdn.example.invalid:8443/x":   "https://cdn.example.invalid:8443",
		"http://[2001:db8::1]/x":               "http://[2001:db8::1]:80",
		"http://u:p@cdn.example.invalid:81/?q": "http://cdn.example.invalid:81",
	} {
		if got := Origin(mustURL(t, in)); got != want {
			t.Errorf("Origin(%s) = %s, want %s", in, got, want)
		}
	}
}

// AK-L-244, AK-L-348 (T-28, SM-15, SM-54): the source's headers and credentials go only to its
// fixed origins, compared by scheme, host and port; an https source never sends them over
// http, also not to an http origin in its list; every other origin gets User-Agent and Accept.
func TestHeadersOnlyToFixedOrigins(t *testing.T) {
	p, err := prepare(Target{
		URL:      mustURL(t, "https://anbieter.example.invalid/list.m3u"),
		Origins:  []string{"https://anbieter.example.invalid", "http://anbieter.example.invalid"},
		Secure:   true,
		Header:   http.Header{"X-Token": {"geheim-token"}, "Cookie": {"geheim-cookie"}},
		Username: "geheim-user", Password: "geheim-pass", UserAgent: "Testagent/1",
	})
	if err != nil {
		t.Fatal(err)
	}
	for raw, secrets := range map[string]bool{
		"https://anbieter.example.invalid/1.ts":                                 true,
		"https://anbieter.example.invalid:443/1.ts":                             true,
		"https://ANBIETER.example.invalid/1.ts":                                 true,
		"http://anbieter.example.invalid/1.ts":                                  false, // https source, http origin
		"https://anbieter.example.invalid:8443/2.ts":                            false, // other port
		"https://abcdefghijklmnopqrstuvwxyzabcdefghijklmn.cdn.example.invalid/": false,
		"https://fremd.example.invalid/1.ts":                                    false,
	} {
		h := p.headersFor(mustURL(t, raw))
		got := h.Get("X-Token") != "" || h.Get("Cookie") != "" || h.Get("Authorization") != ""
		if got != secrets {
			t.Errorf("%s: secrets sent %v, want %v (%v)", raw, got, secrets, h)
		}
		if h.Get("User-Agent") != "Testagent/1" || h.Get("Accept") == "" || h.Get("Accept-Encoding") != "identity" {
			t.Errorf("%s: base headers %v", raw, h)
		}
		if !secrets && len(h) != 3 {
			t.Errorf("%s: foreign origin gets %v, want User-Agent, Accept, Accept-Encoding only", raw, h)
		}
	}
	// No origins at all: the secrets go nowhere.
	p, err = prepare(Target{URL: mustURL(t, "http://a.example.invalid/x"), Header: http.Header{"X-Token": {"v"}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.headersFor(p.url).Get("X-Token") != "" {
		t.Error("secrets sent without fixed origins")
	}
}

// AK-L-244: user info in an address becomes credentials and never part of the address; a
// forbidden or malformed header makes the target invalid without a connection.
func TestPrepare(t *testing.T) {
	p, err := prepare(Target{URL: mustURL(t, "http://benutzer:passwort@a.example.invalid/live.ts"),
		Origins: []string{"http://a.example.invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.url.User != nil || strings.Contains(p.url.String(), "passwort") {
		t.Errorf("user info kept in %s", p.url.Redacted())
	}
	if u, pw, ok := (&http.Request{Header: p.headersFor(p.url)}).BasicAuth(); !ok || u != "benutzer" || pw != "passwort" {
		t.Errorf("basic auth %q %q %v", u, pw, ok)
	}
	for name, tg := range map[string]Target{
		"host header":      {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"Host": {"b"}}},
		"proxy header":     {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"Proxy-Authorization": {"b"}}},
		"forwarded header": {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"X-Forwarded-For": {"1.2.3.4"}}},
		"connection":       {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"Connection": {"close"}}},
		"crlf in value":    {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"X-A": {"a\r\nHost: b"}}},
		"bad name":         {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"X A": {"a"}}},
		"long value":       {URL: mustURL(t, "http://a.example.invalid/"), Header: http.Header{"X-A": {strings.Repeat("a", 5000)}}},
		"bad agent":        {URL: mustURL(t, "http://a.example.invalid/"), UserAgent: "a\nb"},
		"no host":          {URL: mustURL(t, "http:///x")},
		"bad origin":       {URL: mustURL(t, "http://a.example.invalid/"), Origins: []string{"ftp://a.example.invalid"}},
	} {
		if _, err := prepare(tg); CodeOf(err) != CodeInvalidTarget {
			t.Errorf("%s: %v, want invalid_target", name, err)
		}
	}
	// AK-L-031, AK-L-355: only http and https, since stage H udp and rtp for the UDP receiver (a
	// udp or rtp target without its listening interface is invalid); every other scheme is
	// refused before any connection.
	for _, raw := range []string{"file:///etc/passwd", "data:video/mp2t;base64,R0E=", "rtp://239.0.0.1:5000",
		"udp://239.0.0.1:1234", "ftp://f.example.invalid/x.ts", "concat:http://a.example.invalid/x", "subfile:x",
		"rtsp://a.example.invalid/x", "gopher://g.example.invalid/"} {
		u, err := url.Parse(raw)
		if err != nil {
			continue // not even an address
		}
		if _, err := New(nil, Target{URL: u}, Options{}); CodeOf(err) != CodeUnsupportedScheme && CodeOf(err) != CodeInvalidTarget {
			t.Errorf("New(%s) = %v, want unsupported_scheme", raw, err)
		}
	}
}

// SM-20, AK-L-249: the Xtream stream address comes from the entered host only, with every value
// one escaped path element.
func TestXtreamTarget(t *testing.T) {
	x := Xtream{Base: mustURL(t, "https://panel.example.invalid:8443/"), Username: "us/er", Password: "p?w#d", StreamID: 42}
	tg, err := x.Target()
	if err != nil {
		t.Fatal(err)
	}
	if got := tg.URL.String(); got != "https://panel.example.invalid:8443/live/us%2Fer/p%3Fw%23d/42.ts" {
		t.Errorf("stream address %s", got)
	}
	if tg.URL.Host != "panel.example.invalid:8443" || !tg.Secure || len(tg.Origins) != 1 || tg.Origins[0] != "https://panel.example.invalid:8443" {
		t.Errorf("target %+v", tg)
	}
	x.HLS = true
	if tg, _ := x.Target(); !strings.HasSuffix(tg.URL.Path, "/42.m3u8") {
		t.Errorf("hls address %s", tg.URL.Path)
	}
	for _, bad := range []Xtream{
		{Base: mustURL(t, "http://panel.example.invalid/?x=1"), Username: "u", Password: "p", StreamID: 1},
		{Base: mustURL(t, "http://a:b@panel.example.invalid/"), Username: "u", Password: "p", StreamID: 1},
		{Base: mustURL(t, "http://panel.example.invalid/"), Username: "..", Password: "p", StreamID: 1},
		{Base: mustURL(t, "http://panel.example.invalid/"), Username: "u", Password: "p", StreamID: 0},
		{Username: "u", Password: "p", StreamID: 1},
	} {
		if _, err := bad.Target(); CodeOf(err) != CodeInvalidTarget {
			t.Errorf("Target(%+v) = %v", bad, err)
		}
	}
}

// Streaming 2.5, AK-L-176, AK-L-273: the DRM rule of HLS keys.
func TestKeyVerdict(t *testing.T) {
	for line, want := range map[string]Code{
		`METHOD=NONE`: "",
		``:            "",
		`METHOD=AES-128,URI="https://k.example.invalid/k"`:                                   CodeUnsupported,
		`METHOD=AES-128,URI="key.bin",KEYFORMAT="identity"`:                                  CodeUnsupported,
		`METHOD=SAMPLE-AES,URI="https://k.example.invalid/k"`:                                CodeDRM,
		`METHOD=SAMPLE-AES,URI="skd://k",KEYFORMAT="com.apple.streamingkeydelivery"`:         CodeDRM,
		`METHOD=SAMPLE-AES-CTR,URI="data:text/plain;base64,AAAA",KEYFORMAT="urn:uuid:edef8"`: CodeDRM,
		`METHOD=SAMPLE-AES-CENC,URI="https://k.example.invalid/k"`:                           CodeDRM,
		`METHOD=SAMPLE-AES,URI="https://k.example.invalid/k",KEYFORMAT="identity"`:           CodeDRM,
		`METHOD=AES-128,URI="https://k.example.invalid/k",KEYFORMAT="com.widevine"`:          CodeDRM,
		`METHOD=AES-128,URI="skd://k"`:                                                       CodeDRM,
		`METHOD=AES-128,URI="data:,x"`:                                                       CodeDRM,
		`METHOD=SOMETHING-NEW,URI="https://k.example.invalid/k"`:                             CodeDRM,
	} {
		if got := keyVerdict(attrs(line)); got != want {
			t.Errorf("keyVerdict(%s) = %q, want %q", line, got, want)
		}
	}
	if got := keysVerdict([]map[string]string{attrs(`METHOD=AES-128,URI="k"`), attrs(`METHOD=SAMPLE-AES,URI="k"`)}); got != CodeDRM {
		t.Errorf("DRM must win over unsupported: %q", got)
	}
}

func TestParsePlaylist(t *testing.T) {
	pl, code := parsePlaylist([]byte("\xef\xbb\xbf#EXTM3U\r\n#EXT-X-TARGETDURATION:4\r\n#EXT-X-MEDIA-SEQUENCE:7\r\n#EXTINF:4,\r\na.ts\r\n#EXT-X-DISCONTINUITY\r\n#EXTINF:4,\r\nb.ts\r\n#EXT-X-ENDLIST\r\n"))
	if code != "" || pl.master || pl.target != 4*time.Second || len(pl.segments) != 2 || pl.segments[1].seq != 8 ||
		!pl.segments[1].disc || pl.segments[0].disc || !pl.ended || pl.last() != 8 {
		t.Fatalf("media playlist %+v %q", pl, code)
	}
	pl, code = parsePlaylist([]byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",URI=\"a.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=100,AUDIO=\"aud\"\nlo.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=900\nhi.m3u8\n"))
	if code != "" || !pl.master || len(pl.variants) != 2 || pl.variants[1].bandwidth != 900 || !pl.audioURIs["aud"] {
		t.Fatalf("master playlist %+v %q", pl, code)
	}
	var many strings.Builder
	many.WriteString("#EXTM3U\n")
	for range 33 {
		many.WriteString("#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n")
	}
	for name, c := range map[string]struct {
		body string
		want Code
	}{
		"html":          {"<html><body>login</body></html>", CodeNotAStream},
		"empty":         {"", CodeNotAStream},
		"many variants": {many.String(), CodePlaylistInvalid},
		"long line":     {"#EXTM3U\n#EXTINF:2," + strings.Repeat("x", 70<<10) + "\n", CodePlaylistInvalid},
		"too large":     {"#EXTM3U\n" + strings.Repeat("#EXT-X-PROGRAM-DATE-TIME:x\n", 50000), CodeTooLarge},
		"bad sequence":  {"#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:-4\n", CodePlaylistInvalid},
		"bad target":    {"#EXTM3U\n#EXT-X-TARGETDURATION:abc\n", CodePlaylistInvalid},
	} {
		if _, code := parsePlaylist([]byte(c.body)); code != c.want {
			t.Errorf("%s: %q, want %q", name, code, c.want)
		}
	}
	for name, c := range map[string]struct {
		body string
		want Code
	}{
		"target zero": {"#EXTM3U\n#EXT-X-TARGETDURATION:0\n", CodePlaylistInvalid},
		"target huge": {"#EXTM3U\n#EXT-X-TARGETDURATION:3600\n", CodePlaylistInvalid},
		"no target":   {"#EXTM3U\n#EXTINF:2,\na.ts\n", CodePlaylistInvalid},
		"fmp4":        {"#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MAP:URI=\"init.mp4\"\n", CodeUnsupported},
		"drm":         {"#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\"\n", CodeDRM},
	} {
		pl, code := parsePlaylist([]byte(c.body))
		if code != "" {
			t.Fatalf("%s: parse %q", name, code)
		}
		if err := checkMedia(pl, ""); CodeOf(err) != c.want {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestSniff(t *testing.T) {
	ts := make([]byte, 4*188)
	for i := 5; i < len(ts); i += 188 {
		ts[i] = 0x47
	}
	for name, c := range map[string]struct {
		b    []byte
		want Format
	}{
		"ts after garbage": {ts, FormatTS},
		"hls":              {[]byte("\xef\xbb\xbf  #EXTM3U\n"), FormatHLS},
		"html":             {[]byte("<!doctype html><html>"), ""},
		"one sync":         {[]byte("G and nothing"), ""},
	} {
		if got := sniff(c.b); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if !isFMP4([]byte("\x00\x00\x00\x18ftypiso6")) || isFMP4(ts) {
		t.Error("isFMP4")
	}
}

// AK-L-097 (security 5.3): the text of an error has the code, the status and the site, and
// nothing of the cause.
func TestErrorText(t *testing.T) {
	cause := errors.New("dial tcp: GET https://user:pass@a.example.invalid/live/user/pass/1.ts?token=geheim: X-Token geheim")
	e := &Error{Code: CodeAuthRejected, Status: 403, Site: "https://a.example.invalid", cause: cause}
	if got := e.Error(); got != "live ingest: auth_rejected (HTTP 403) at https://a.example.invalid" {
		t.Errorf("text %q", got)
	}
	if !errors.Is(e, cause) || !e.Rejection() {
		t.Error("cause or rejection lost")
	}
	for _, c := range []Code{CodeDropped, CodeUnreachable, CodeDRM} {
		if (&Error{Code: c}).Rejection() {
			t.Errorf("%s is no rejection", c)
		}
	}
	if CodeOf(errors.New("x")) != "" || CodeOf(e) != CodeAuthRejected {
		t.Error("CodeOf")
	}
	for status, want := range map[int]Code{401: CodeAuthRejected, 403: CodeAuthRejected, 429: CodeRateLimited, 404: CodeUnreachable, 503: CodeUnreachable} {
		if got := statusCode(status); got != want {
			t.Errorf("statusCode(%d) = %s", status, got)
		}
	}
}

// AK-L-355 (b), E-28-61 (a): no extractor or downloader of video platforms in the image, the
// contract or the deployment.
func TestNoPlatformExtractor(t *testing.T) {
	re := regexp.MustCompile(`(?i)yt-dlp|youtube-dl|streamlink|you-get`)
	for _, f := range []string{"../../../../deploy/Dockerfile", "../../../../deploy/compose.yaml", "../../../../api/openapi.yaml"} {
		b, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			t.Fatal(err)
		}
		if loc := re.FindIndex(b); loc != nil {
			t.Errorf("%s names a platform extractor: %q", f, b[loc[0]:loc[1]])
		}
	}
}

func FuzzParsePlaylist(f *testing.F) {
	f.Add([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:2,\na.ts\n"))
	f.Add([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,AUDIO=\"a\"\nv.m3u8\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\"\n"))
	f.Add([]byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\",IV=0x00\n#EXT-X-MAP:URI=\"\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		pl, code := parsePlaylist(b)
		if code == "" {
			_ = checkMedia(pl, "")
			_ = keysVerdict(pl.sessionKeys)
			if len(pl.variants) > maxVariants || len(pl.segments) > maxSegments {
				t.Fatalf("limits passed: %d variants, %d segments", len(pl.variants), len(pl.segments))
			}
		}
	})
}
