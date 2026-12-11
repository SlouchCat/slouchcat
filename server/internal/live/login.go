package live

import (
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// Defaults of the reception slots of a login (concept 31 section 5.6, build plan B.10).
const (
	// defaultSlotsHTTP: an HTTP or HLS login of a stream or a list without an entry.
	defaultSlotsHTTP = 1
	// defaultSlotsMulticast: a multicast source, bounded by bandwidth and memory only.
	defaultSlotsMulticast = 8
	// maxSlots is the highest number of slots the administration can enter.
	maxSlots = 64
)

// loginKey names a login («Zugang», 5.6): the reception slots belong to it, not to a source.
// Sources with the same provider host and user share it by themselves; «teilt Plätze mit» joins
// others. It lives in memory only.
type loginKey string

// loginSpec is what the catalog knows of a login: how many slots it has, whether a provider
// limits it (every kind but multicast), its lock time and the sources that share it.
type loginSpec struct {
	capacity int
	limited  bool
	lockMS   int64
	sources  []int64
}

// loginOf returns the login of a source by its address: the host in lower case with its port
// (the default port of the scheme written out) and the user from the address (user info, the
// query username or user, the user of an Xtream path), or xtreamUser for a login. A source
// without an address (a list from a file) and a multicast source have a login of their own.
func loginOf(sourceID int64, kind, address, xtreamUser string) loginKey {
	own := loginKey("source:" + strconv.FormatInt(sourceID, 10))
	if address == "" || kind == model.LiveSourceMulticast {
		return own
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return own
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	user := xtreamUser
	if user == "" {
		user = userOf(u)
	}
	return loginKey(net.JoinHostPort(host, port) + "|" + user)
}

// userOf returns the user an address names, "" when none.
func userOf(u *url.URL) string {
	if u.User != nil && u.User.Username() != "" {
		return u.User.Username()
	}
	q := u.Query()
	for _, k := range []string{"username", "user"} {
		if v := q.Get(k); v != "" {
			return v
		}
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) >= 3 && slices.Contains(xtreamPrefixes, segs[0]) {
		return segs[1]
	}
	return ""
}

// defaultSlots is the number of slots of a login whose sources set none.
func defaultSlots(kind string) int {
	if kind == model.LiveSourceMulticast {
		return defaultSlotsMulticast
	}
	return defaultSlotsHTTP
}

// sourceLogin is a source as the catalog sees it for its login.
type sourceLogin struct {
	id        int64
	kind      string
	address   string // "" for a list from a file
	xUser     string
	slots     int   // 0 = the default of the kind
	sharesID  int64 // 0 = own slots
	lockMS    int64
	maxConn   int // Xtream max_connections, 0 = not reported
	resolved  loginKey
	resolving bool
}

// resolveLogins returns the login of every source and the logins themselves: «teilt Plätze mit»
// follows the named source (a loop or a missing source falls back to the own address); the
// capacity is the smallest number of slots a source of the login sets, else the default of the
// kind of its first source; an Xtream login can only go lower than max_connections (5.6).
func resolveLogins(srcs map[int64]*sourceLogin) (map[int64]loginKey, map[loginKey]*loginSpec) {
	var resolve func(s *sourceLogin) loginKey
	resolve = func(s *sourceLogin) loginKey {
		if s.resolved != "" {
			return s.resolved
		}
		own := loginOf(s.id, s.kind, s.address, s.xUser)
		if t := srcs[s.sharesID]; s.sharesID != 0 && t != nil && !s.resolving {
			s.resolving = true
			s.resolved = resolve(t)
			s.resolving = false
			return s.resolved
		}
		s.resolved = own
		return own
	}
	keys := make(map[int64]loginKey, len(srcs))
	specs := map[loginKey]*loginSpec{}
	explicit := map[loginKey]int{}
	for id, s := range srcs {
		k := resolve(s)
		keys[id] = k
		sp := specs[k]
		if sp == nil {
			sp = &loginSpec{capacity: defaultSlots(s.kind), limited: s.kind != model.LiveSourceMulticast}
			specs[k] = sp
		}
		sp.sources = append(sp.sources, id)
		sp.lockMS = max(sp.lockMS, s.lockMS)
		for _, n := range []int{s.slots, s.maxConn} {
			if n > 0 && (explicit[k] == 0 || n < explicit[k]) {
				explicit[k] = n
			}
		}
	}
	for k, n := range explicit {
		specs[k].capacity = min(n, maxSlots)
	}
	return keys, specs
}
