package ingest

import (
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Limits of the values of a source (security 5.2, assumptions).
const (
	maxHeaders     = 16
	maxHeaderValue = 4 << 10
	maxUserAgent   = 256
	// DefaultUserAgent goes with every request of a target without its own User-Agent.
	DefaultUserAgent = "Slouchcat"
)

// forbiddenHeaders are request headers a source may not set, also by the administrator
// (security 5.2): they would change the framing or the routing of the request. Proxy-* and
// X-Forwarded-* are refused by prefix.
var forbiddenHeaders = []string{"Host", "Content-Length", "Transfer-Encoding", "Connection", "Forwarded",
	"Te", "Trailer", "Upgrade", "Keep-Alive", "Accept-Encoding", "User-Agent"}

// Target is what a receiver connects to. The caller (live/catalog) decrypts the values just
// before the connection and drops the Target when the source changes (T-28, T-29): URL, header
// values, user and password are secrets. Nothing here is ever logged; errors carry the site only.
type Target struct {
	// URL is the stream address of the channel: http or https, since stage H also udp or rtp
	// (ParseUDPURL, received by the UDP receiver). User info in an http or https address is taken
	// as Username and Password and never sent as part of the address.
	URL *url.URL
	// Origins are the fixed origins of the source ("https://host:443", see Origin): Header,
	// Username and Password go to these and nowhere else; every other origin, after a redirect
	// too, gets only User-Agent and Accept (04 10.5, security 5.2). Empty: the secrets go nowhere
	// (the catalog fills in the origin of the source's own address).
	Origins []string
	// Secure marks a source whose own address is https: its secrets never go to an http origin,
	// also not to one in Origins (RT-14, AK-L-348).
	Secure bool
	// Header are the source's own request headers (values are secrets). Forbidden names
	// (Host, Connection, Proxy-*, X-Forwarded-*, ...) make the target invalid.
	Header http.Header
	// Username and Password are sent as HTTP basic authentication to the origins.
	Username, Password string
	// UserAgent of the source (no secret; at most 256 characters), DefaultUserAgent if empty.
	UserAgent string
	// Program selects the program of a multi-program stream (0: the first of the PAT).
	Program uint16
	// Interface and Bitrate are for a udp or rtp address only (UDPTarget): the listening
	// interface of the source and the bitrate of the channel measured before, for the flood limit.
	Interface string
	Bitrate   int64
}

// Xtream is a live stream of an Xtream panel (05 2.2, security SM-20): the stream address is
// built in memory from the host the administrator entered and the stream id of the import, never
// from a host the panel names in its answers (server_info, AK-L-249).
type Xtream struct {
	// Base is the address the administrator entered: scheme, host, port and an optional path
	// prefix; no query, no user info.
	Base               *url.URL
	Username, Password string
	StreamID           int64
	// HLS asks for the .m3u8 form instead of HTTP-TS (.ts, preferred, 05 2.2).
	HLS bool
	// Origins for Header; empty: the origin of Base.
	Origins   []string
	Header    http.Header
	UserAgent string
	Program   uint16
}

// Target returns the receiver target of the stream: Base/live/<user>/<password>/<id>.ts.
func (x Xtream) Target() (Target, error) {
	if x.Base == nil || x.Base.Hostname() == "" || x.Base.User != nil || x.Base.RawQuery != "" ||
		x.Username == "" || x.Password == "" || x.StreamID <= 0 {
		return Target{}, &Error{Code: CodeInvalidTarget, Site: siteOf(x.Base)}
	}
	ext := ".ts"
	if x.HLS {
		ext = ".m3u8"
	}
	if x.Username == "." || x.Username == ".." || x.Password == "." || x.Password == ".." {
		return Target{}, &Error{Code: CodeInvalidTarget, Site: siteOf(x.Base)}
	}
	// Each value is one escaped path element: a slash in a password stays part of it.
	base := *x.Base
	base.Fragment, base.RawFragment = "", ""
	u, err := url.Parse(strings.TrimSuffix(base.String(), "/") + "/live/" + url.PathEscape(x.Username) + "/" +
		url.PathEscape(x.Password) + "/" + strconv.FormatInt(x.StreamID, 10) + ext)
	if err != nil {
		return Target{}, &Error{Code: CodeInvalidTarget, Site: siteOf(x.Base)}
	}
	origins := x.Origins
	if len(origins) == 0 {
		origins = []string{Origin(x.Base)}
	}
	return Target{URL: u, Origins: origins, Secure: x.Base.Scheme == "https", Header: x.Header,
		UserAgent: x.UserAgent, Program: x.Program}, nil
}

// Origin returns the origin of u: lower-case scheme and host with the port, the default port
// written out ("https://cdn.example.invalid:443", "http://[2001:db8::1]:80").
func Origin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		switch scheme {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// siteOf is netguard.Site of u, "" for nil.
func siteOf(u *url.URL) string {
	if u == nil {
		return ""
	}
	return netguard.Site((&url.URL{Scheme: u.Scheme, Host: u.Host}).String())
}

// policy is the prepared form of a target: what each request may carry.
type policy struct {
	url       *url.URL
	origins   []string
	secure    bool
	header    http.Header
	user      string
	pass      string
	hasAuth   bool
	userAgent string
	program   uint16
}

// prepare checks t and returns its policy. No connection is made for an invalid target.
func prepare(t Target) (*policy, error) {
	if t.URL == nil || t.URL.Hostname() == "" {
		return nil, &Error{Code: CodeInvalidTarget}
	}
	u := *t.URL
	site := siteOf(&u)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, &Error{Code: CodeUnsupportedScheme, Site: site}
	}
	p := &policy{secure: t.Secure, user: t.Username, pass: t.Password, program: t.Program, userAgent: t.UserAgent}
	if u.User != nil {
		if p.user == "" && p.pass == "" {
			p.user = u.User.Username()
			p.pass, _ = u.User.Password()
		}
		u.User = nil
	}
	p.url = &u
	p.hasAuth = p.user != "" || p.pass != ""
	if p.userAgent == "" {
		p.userAgent = DefaultUserAgent
	}
	if len(p.userAgent) > maxUserAgent || !httpguts.ValidHeaderFieldValue(p.userAgent) {
		return nil, &Error{Code: CodeInvalidTarget, Site: site}
	}
	if len(t.Header) > maxHeaders {
		return nil, &Error{Code: CodeInvalidTarget, Site: site}
	}
	p.header = http.Header{}
	for name, values := range t.Header {
		if !validHeaderName(name) {
			return nil, &Error{Code: CodeInvalidTarget, Site: site}
		}
		for _, v := range values {
			if len(v) > maxHeaderValue || !httpguts.ValidHeaderFieldValue(v) || strings.ContainsAny(v, "\r\n\x00") {
				return nil, &Error{Code: CodeInvalidTarget, Site: site}
			}
			p.header.Add(name, v)
		}
	}
	for _, o := range t.Origins {
		ou, err := url.Parse(o)
		if err != nil || (ou.Scheme != "http" && ou.Scheme != "https") || ou.Hostname() == "" {
			return nil, &Error{Code: CodeInvalidTarget, Site: site}
		}
		p.origins = append(p.origins, Origin(ou))
	}
	return p, nil
}

// validHeaderName reports whether a source may set the header name.
func validHeaderName(name string) bool {
	return httpguts.ValidHeaderFieldName(name) && !ForbiddenHeader(name)
}

// ForbiddenHeader reports the request headers a source may not set, also not the administrator
// (security 5.2): the one list of the receivers and of the catalogue, which checks a source when
// it is written.
func ForbiddenHeader(name string) bool {
	c := http.CanonicalHeaderKey(name)
	return strings.HasPrefix(c, "Proxy-") || strings.HasPrefix(c, "X-Forwarded-") || slices.Contains(forbiddenHeaders, c)
}

// secretsFor reports whether a request to u may carry the source's headers and credentials:
// its origin is one of the fixed origins, and an https source never sends them over http.
func (p *policy) secretsFor(u *url.URL) bool {
	if p.secure && u.Scheme != "https" {
		return false
	}
	return slices.Contains(p.origins, Origin(u))
}

// headersFor returns the request headers of a request to u: User-Agent, Accept and
// Accept-Encoding identity always (no decompression in the client, so the size limits count what
// came over the wire, security 4.1 point 4), the source's headers and credentials only for its
// origins.
func (p *policy) headersFor(u *url.URL) http.Header {
	h := http.Header{}
	if p.secretsFor(u) {
		for k, v := range p.header {
			h[k] = slices.Clone(v)
		}
		if p.hasAuth {
			r := http.Request{Header: h}
			r.SetBasicAuth(p.user, p.pass)
		}
	}
	h.Set("User-Agent", p.userAgent)
	h.Set("Accept", "*/*")
	h.Set("Accept-Encoding", "identity")
	return h
}
