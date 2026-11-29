package catalog

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Stable error codes of imports, tests and fetches (live_sources.import_error and
// live_source_imports.error allow [a-z0-9_] only). They name no address.
const (
	codeNotAPlaylist      = "not_a_playlist"
	codeHLSManifest       = "hls_manifest_not_list"
	codeTooLarge          = "too_large"
	codeLineTooLong       = "line_too_long"
	codeTooManyEntries    = "too_many_entries"
	codeTruncated         = "truncated"
	codeListIncomplete    = "list_incomplete"
	codeUnreachable       = "unreachable"
	codeTimeout           = "timeout"
	codeAuthRejected      = "auth_rejected"
	codeLocalNotAllowed   = "local_not_allowed"
	codeUnsupportedScheme = "unsupported_scheme"
	codeRedirectDowngrade = "redirect_downgrade"
	codeTooManyRedirects  = "too_many_redirects"
	codeHTTPStatus        = "http_status"
	codeInvalidResponse   = "invalid_response"
	codeTooDeep           = "too_deep"
	codeAccessMissing     = "access_missing"
	codeInterrupted       = "interrupted"
	codeFileMissing       = "file_missing"
)

// Codes of faulty entries (LA-04: line and reason, never the content).
const (
	faultURLMissing        = "url_missing"
	faultUnsupportedScheme = "unsupported_scheme"
	faultBadURL            = "bad_url"
	faultNameMissing       = "name_missing"
)

// secretQueryNames are the query parameters that carry credentials (04 10.4): a fingerprint
// leaves them out, so a new token does not make a new channel.
var secretQueryNames = []string{"lt", "username", "user", "password", "pass", "passwd", "pwd"}

// secretQuerySuffixes are the endings of parameter names that carry credentials (04 10.4).
var secretQuerySuffixes = []string{"token", "key", "secret", "sig", "auth"}

func secretQueryName(name string) bool {
	n := strings.ToLower(name)
	for _, s := range secretQueryNames {
		if n == s {
			return true
		}
	}
	for _, s := range secretQuerySuffixes {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

// defaultPort is the port of a scheme without an explicit one.
func defaultPort(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// origin returns the origin of u (scheme://host:port, always with the port, host in lower case):
// the unit credentials and headers are bound to (T-28, RT-14).
func origin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		port = defaultPort(scheme)
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

// site returns scheme, host and port of u for display and logs (the port only when given).
func site(u *url.URL) string {
	return strings.ToLower(netguard.Site((&url.URL{Scheme: u.Scheme, Host: u.Host}).String()))
}

// parseOrigin reads an origin the administrator typed ("https://cdn.example.invalid" or with a
// port); a path, a query or user info is refused.
func parseOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || !validPort(u.Port()) {
		return "", false
	}
	return origin(u), true
}

func validPort(p string) bool {
	if p == "" {
		return true
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

// parsedURL is an address of a source or an entry, checked: scheme http or https, a host, a valid
// port.
type parsedURL struct {
	u *url.URL
}

// parseStreamURL checks an address. The code is "" for a usable one. local is decided later by
// the service (Options.LocalTarget).
func parseStreamURL(raw string) (parsedURL, string) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return parsedURL{}, faultBadURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return parsedURL{}, faultUnsupportedScheme
	}
	if u.Hostname() == "" || !validPort(u.Port()) || u.Opaque != "" {
		return parsedURL{}, faultBadURL
	}
	return parsedURL{u: u}, ""
}

// Schemes of UDP reception (stage H, 05 2.3, 12 4.10).
const (
	schemeUDP = "udp"
	schemeRTP = "rtp"
	// minListenPort: a UDP or RTP source listens on a port from 1024 (12 4.10).
	minListenPort = 1024
)

func udpScheme(scheme string) bool { return scheme == schemeUDP || scheme == schemeRTP }

// udpEntry is the address of a udp or rtp entry (stage H, interpretation A-3) in the form of VLC
// and FFmpeg: udp://[sender@]group:port for a multicast group (with the sender of a
// source-specific join, SSM), udp://sender@[bind]:port for a unicast stream from one sender. The
// empty sender of udp://@group:port means none; a bind address in the entry is ignored, the
// socket binds to the address of the source's listening interface. The fixed target of the entry
// is its group with the port, or for unicast its sender with the port.
type udpEntry struct {
	group  netip.Addr // the multicast group; invalid for unicast
	sender netip.Addr // the SSM sender of a group or the unicast sender; invalid: none
	port   uint16
}

// addr is the address a fixed target must hold: the group, or the sender of a unicast stream
// (invalid for a unicast entry without a sender, which no target can allow).
func (e udpEntry) addr() netip.Addr {
	if e.group.IsValid() {
		return e.group
	}
	return e.sender
}

// site is scheme://address:port of the entry (the group or the sender), no secret: the summary
// rows and the new evaluation of local_not_allowed read it (12 4.5).
func (e udpEntry) site(scheme string) string {
	if a := e.addr(); a.IsValid() {
		return scheme + "://" + netip.AddrPortFrom(a, e.port).String()
	}
	return scheme + "://:" + strconv.Itoa(int(e.port))
}

// normalized is the form of the fingerprint: sender, group and port.
func (e udpEntry) normalized(scheme string) string {
	sender := ""
	if e.sender.IsValid() {
		sender = e.sender.String()
	}
	group := ""
	if e.group.IsValid() {
		group = e.group.String()
	}
	return scheme + "://" + sender + "@" + net.JoinHostPort(group, strconv.Itoa(int(e.port)))
}

// parseUDP reads a udp or rtp address; ok false for a name instead of an address, a group outside
// netguard.ValidGroup, a sender of another family, a password, a path or a port below 1024.
func parseUDP(u *url.URL) (udpEntry, bool) {
	var e udpEntry
	n, err := strconv.Atoi(u.Port())
	if err != nil || n < minListenPort || n > 65535 || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return e, false
	}
	e.port = uint16(n)
	if h := u.Hostname(); h != "" {
		a, err := netip.ParseAddr(h)
		if err != nil || a.Zone() != "" {
			return e, false
		}
		a = a.Unmap()
		if a.IsMulticast() {
			if !netguard.ValidGroup(a) {
				return e, false
			}
			e.group = a
		}
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			return e, false
		}
		if name := u.User.Username(); name != "" {
			a, err := netip.ParseAddr(name)
			if err != nil || a.Zone() != "" || a.IsMulticast() {
				return e, false
			}
			e.sender = a.Unmap()
			if e.group.IsValid() && e.group.Is4() != e.sender.Is4() {
				return e, false
			}
		}
	}
	return e, true
}

// parseEntryURL checks the address of an entry or a single stream: http and https as
// parseStreamURL, since stage H also udp and rtp (parseUDP). Logos stay http and https only.
func parseEntryURL(raw string) (parsedURL, string) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return parsedURL{}, faultBadURL
	}
	if scheme := strings.ToLower(u.Scheme); udpScheme(scheme) {
		u.Scheme = scheme
		if _, ok := parseUDP(u); !ok {
			return parsedURL{}, faultBadURL
		}
		return parsedURL{u: u}, ""
	}
	return parseStreamURL(raw)
}

// LocalHost is the default of Options.LocalTarget: an IP address of netguard.Local or the name
// localhost. A name that resolves to such an address is caught by the dial control.
func LocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || numericHost(h) {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && netguard.Local(ip)
}

// numericHost reports a host name some resolvers read as an IPv4 address in another notation
// (2130706433, 0x7f000001, 0177.0.0.1, 127.1): the guard would see an address the name does not
// show. Refused like a local target, as in live/ingest (security 4.3).
func numericHost(host string) bool {
	if host == "" || strings.Contains(host, ":") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false // a canonical address, checked by the guard
	}
	parts := strings.Split(strings.TrimSuffix(host, "."), ".")
	if len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		lp := strings.ToLower(p)
		switch {
		case p == "":
			return false
		case strings.HasPrefix(lp, "0x"):
			if _, err := strconv.ParseUint(lp[2:], 16, 64); err != nil && lp != "0x" {
				return false
			}
		default:
			if _, err := strconv.ParseUint(p, 10, 64); err != nil {
				return false
			}
		}
	}
	return true
}

// splitCredentials removes user:password@ from an address (04 10.5, 12 5.2): Go would otherwise
// send them as Authorization itself, after redirects too.
func splitCredentials(u *url.URL) (user, pass string, had bool) {
	if u.User == nil {
		return "", "", false
	}
	user = u.User.Username()
	pass, _ = u.User.Password()
	u.User = nil
	return user, pass, true
}

// vodPath reports an Xtream path of a film or a series episode: the import leaves them out (rule
// 11, AK-L-177).
func vodPath(p string) bool {
	return strings.Contains(p, "/movie/") || strings.Contains(p, "/series/")
}

// normalizeForFingerprint is the address without credentials (07 6.2): host in lower case, no
// default port, no user info, no query parameter with a secret name, the remaining ones sorted,
// Xtream paths reduced to the stream id.
func normalizeForFingerprint(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if p := u.Port(); p != "" && p != defaultPort(scheme) {
		host = net.JoinHostPort(host, p)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	path := u.EscapedPath()
	if id, ok := xtreamPathID(path); ok {
		path = "/live/" + id
	}
	q := u.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		if !secretQueryName(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(scheme + "://" + host + path)
	for i, k := range keys {
		vs := append([]string(nil), q[k]...)
		sort.Strings(vs)
		for j, v := range vs {
			if i == 0 && j == 0 {
				b.WriteByte('?')
			} else {
				b.WriteByte('&')
			}
			b.WriteString(url.QueryEscape(k) + "=" + url.QueryEscape(v))
		}
	}
	return b.String()
}

// xtreamPathID reads the stream id of /live/<user>/<pass>/<id>[.<ext>].
func xtreamPathID(p string) (string, bool) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) != 4 || parts[0] != "live" {
		return "", false
	}
	id := parts[3]
	if i := strings.IndexByte(id, '.'); i >= 0 {
		id = id[:i]
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return "", false
	}
	return id, true
}

// fingerprint is url_fp: HMAC-SHA256 with the key «live-url-fp» over the normalised address.
func fingerprint(key []byte, normalized string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(normalized))
	return hex.EncodeToString(m.Sum(nil))
}

// nameNorm folds a name for comparing and sorting: lower case, letters and digits only, single
// spaces. "SRF 1 HD" and "srf 1 hd" are the same.
func nameNorm(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

// nameKey is the key of stage 3 (07 7.1): normalised name and group.
func nameKey(name, group string) string { return nameNorm(name) + "|" + nameNorm(group) }

// cleanText removes control characters except tab, replaces invalid UTF-8 and trims (12 7.3).
func cleanText(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	clean := strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(clean)
}

// truncateRunes cuts s to at most n runes.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
