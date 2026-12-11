package live

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// scrubMinLen is the shortest query value or path segment the scrubber replaces: shorter ones
// («ts», «1») would mangle every error text and carry no secret. The user name, the password and
// the values of credential-like parameters are replaced whatever their length.
const scrubMinLen = 3

// redacted stands for a removed secret.
const redacted = "[redacted]"

// credentialParams are query parameters whose values are replaced however short they are.
var credentialParams = []string{"username", "password", "user", "pass", "token", "key", "auth"}

// xtreamPrefixes start a path whose next two segments are the user name and the password
// (/live/<user>/<password>/<stream>.ts).
var xtreamPrefixes = []string{"live", "movie", "series", "timeshift"}

// urlShaped finds URL-shaped substrings; a user name shorter than scrubMinLen is replaced only
// inside them, or the word «a» of every text would go.
var urlShaped = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)

// scrubber makes error texts of one source safe to log and store (K31-S-01 b): it replaces the
// full address (as written, with the password masked as net/http prints it, and URL-encoded) by
// the source's origin, and the user name, the password, every query value and every path segment
// by [redacted], before the text leaves the reception. Secrets are replaced as whole tokens only
// (not inside a longer word); a path segment of lower-case letters only («live», «hls») is no
// secret unless it stands where an Xtream path keeps the credentials.
type scrubber struct {
	origin     string
	address    []string // spellings of the full address, longest first
	secrets    []string // longest first
	urlSecrets []string // short user names, replaced only inside URL-shaped substrings
}

// newScrubber returns the scrubber of the source at address.
func newScrubber(address string) *scrubber {
	s := &scrubber{origin: originOf(address)}
	add := func(list *[]string, v string) {
		if v == "" {
			return
		}
		for _, e := range []string{v, url.QueryEscape(v), url.PathEscape(v)} {
			if !slices.Contains(*list, e) {
				*list = append(*list, e)
			}
		}
	}
	add(&s.address, address)
	u, err := url.Parse(address)
	if err == nil {
		add(&s.address, u.Redacted())
		var userinfo []string
		if u.User != nil {
			name := u.User.Username()
			if len(name) < scrubMinLen {
				add(&s.urlSecrets, name)
			} else {
				add(&s.secrets, name)
			}
			userinfo = append(userinfo, name)
			if p, ok := u.User.Password(); ok {
				add(&s.secrets, p)
				userinfo = append(userinfo, p)
			}
		}
		for k, vs := range u.Query() {
			for _, v := range vs {
				if len(v) >= scrubMinLen || slices.Contains(credentialParams, strings.ToLower(k)) {
					add(&s.secrets, v)
				}
			}
		}
		segs := strings.Split(u.Path, "/")
		for i, seg := range segs {
			credential := slices.Contains(userinfo, seg) ||
				(i >= 2 && slices.Contains(xtreamPrefixes, segs[i-1])) ||
				(i >= 3 && slices.Contains(xtreamPrefixes, segs[i-2]))
			switch {
			case seg == "":
			case credential:
				add(&s.secrets, seg)
			case len(seg) >= scrubMinLen && !lowerOnly(seg):
				add(&s.secrets, seg)
			}
		}
		if u.RawQuery != "" {
			add(&s.secrets, u.RawQuery)
		}
		add(&s.secrets, u.EscapedPath())
	}
	byLen := func(a, b string) int { return cmp.Compare(len(b), len(a)) }
	slices.SortFunc(s.address, byLen)
	slices.SortFunc(s.secrets, byLen)
	slices.SortFunc(s.urlSecrets, byLen)
	return s
}

// lowerOnly reports whether seg consists of lower-case ASCII letters only.
func lowerOnly(seg string) bool {
	for _, r := range seg {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// alnum reports whether b is an ASCII letter or digit.
func alnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// replaceToken replaces v in msg where it stands as a whole token: the bytes around it, when v
// starts or ends with a letter or digit, are no letters or digits.
func replaceToken(msg, v, with string) string {
	var b strings.Builder
	for {
		i := strings.Index(msg, v)
		if i < 0 {
			b.WriteString(msg)
			return b.String()
		}
		end := i + len(v)
		whole := (i == 0 || !alnum(v[0]) || !alnum(msg[i-1])) &&
			(end == len(msg) || !alnum(v[len(v)-1]) || !alnum(msg[end]))
		if whole {
			b.WriteString(msg[:i])
			b.WriteString(with)
		} else {
			b.WriteString(msg[:end])
		}
		msg = msg[end:]
	}
}

// text returns msg with every known spelling of the address and its secrets replaced.
func (s *scrubber) text(msg string) string {
	for _, a := range s.address {
		msg = strings.ReplaceAll(msg, a, s.origin)
	}
	for _, v := range s.secrets {
		if v == "/" {
			continue
		}
		msg = replaceToken(msg, v, redacted)
	}
	if len(s.urlSecrets) > 0 {
		msg = urlShaped.ReplaceAllStringFunc(msg, func(m string) string {
			for _, v := range s.urlSecrets {
				m = replaceToken(m, v, redacted)
			}
			return m
		})
	}
	return msg
}

// originOf returns scheme://host[:port] of address, without user info, path and query; "" when it
// does not parse (plan B.2 origin).
func originOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
