package live

import (
	"cmp"
	"net/url"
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

// scrubber makes error texts of one source safe to log and store (K31-S-01 b): it replaces the
// full address (as written, with the password masked as net/http prints it, and URL-encoded) by
// the source's origin, and the user name, the password, every query value and every path segment
// by [redacted], before the text leaves the reception.
type scrubber struct {
	origin  string
	address []string // spellings of the full address, longest first
	secrets []string // longest first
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
		if u.User != nil {
			add(&s.secrets, u.User.Username())
			if p, ok := u.User.Password(); ok {
				add(&s.secrets, p)
			}
		}
		for k, vs := range u.Query() {
			for _, v := range vs {
				if len(v) >= scrubMinLen || slices.Contains(credentialParams, strings.ToLower(k)) {
					add(&s.secrets, v)
				}
			}
		}
		for seg := range strings.SplitSeq(u.Path, "/") {
			if len(seg) >= scrubMinLen {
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
	return s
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
		msg = strings.ReplaceAll(msg, v, redacted)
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
