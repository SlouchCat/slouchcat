// Package companion is the multicast companion of live TV (concept 31 sections 8.2 and 8.3,
// K31-S-08) and its client in the server. The companion runs as `slouchcat multicast` in the
// host's network, listens on a Unix socket only, joins a multicast group on request and hands the
// open UDP socket to the server (SCM_RIGHTS); no packet flows through it. It checks every request
// itself, independently of the server: only multicast groups, never the control ranges of the
// home network (224.0.0.0/24, 239.255.255.250, ff02::/16), only ports from 1024, only interfaces of
// its own list, at most 60 joins a minute, and only a peer with the same user ID (SO_PEERCRED). It
// opens no network port, never sends data and knows no credentials and no configuration of the
// server. The package does not log; errors go back to the caller.
//
// Protocol (plan B.8): one connection per request; the request is one JSON line, the answer one
// JSON line, for a join with the socket attached as SCM_RIGHTS.
package companion

import (
	"errors"
	"net/netip"
)

// DefaultSocket is where the companion listens and the server looks for it
// (SLOUCHCAT_MULTICAST_SOCKET overrides it on both sides).
const DefaultSocket = "/run/slouchcat-multicast/multicast.sock"

// Limits of the companion.
const (
	// MaxJoinsPerMinute bounds the joins the companion makes (section 8.2).
	MaxJoinsPerMinute = 60
	// MinPort is the smallest port of a group the companion joins (section 8.2).
	MinPort = 1024
	// maxLine bounds one request or answer line.
	maxLine = 4096
)

// Operations of a request.
const (
	opJoin       = "join"
	opInterfaces = "interfaces"
)

// Codes of a refused request (Answer.Error and RefusedError.Code).
const (
	CodeBadRequest   = "bad_request"
	CodePeer         = "peer"
	CodeNotMulticast = "not_multicast"
	CodeControlRange = "control_range"
	CodePort         = "port"
	CodeSource       = "source"
	CodeInterface    = "interface"
	CodeRate         = "rate"
	CodeJoinFailed   = "join_failed"
)

// request is one request line.
type request struct {
	Op        string `json:"op"`
	Group     string `json:"group,omitempty"`
	Source    string `json:"source,omitempty"`
	Port      int    `json:"port,omitempty"`
	Interface string `json:"interface,omitempty"`
}

// answer is one answer line.
type answer struct {
	Error      string      `json:"error,omitempty"`
	Interfaces []Interface `json:"interfaces,omitempty"`
}

// Interface is an interface the companion allows, with the global IPv6 prefixes on it: the
// server treats addresses in them as local (plan B.7).
type Interface struct {
	Name     string         `json:"name"`
	Default  bool           `json:"default"`
	Prefixes []netip.Prefix `json:"prefixes,omitempty"`
}

// Join is the request to join a group.
type Join struct {
	Group  netip.Addr
	Source netip.Addr // the source of a source-specific group; invalid = any source
	Port   uint16
	// Interface is the name of the interface; "" = the companion's default.
	Interface string
}

// ErrMissing: no companion listens on the socket (problem companion_missing, section 8.5).
var ErrMissing = errors.New("multicast companion missing")

// RefusedError is a request the companion refused, with its code.
type RefusedError struct{ Code string }

func (e *RefusedError) Error() string { return "multicast companion refused: " + e.Code }

// ssdp is the group of SSDP/UPnP discovery.
var ssdp = netip.MustParseAddr("239.255.255.250")

// isSSDP reports whether g is a group of SSDP/UPnP discovery: 239.255.255.250, or the IPv6 group
// id ::c in any scope (ff02::c, ff05::c, ff08::c, ff0e::c; security review K31).
func isSSDP(g netip.Addr) bool {
	if g == ssdp {
		return true
	}
	if !g.Is6() || g.Is4In6() {
		return false
	}
	b := g.As16()
	return b[0] == 0xff && b[15] == 0x0c && [13]byte(b[2:15]) == [13]byte{}
}

// checkJoin applies the companion's own rules to j and returns the code of the first one it
// breaks, "" when it may join.
func checkJoin(j Join) string {
	g := j.Group
	switch {
	case !g.IsValid() || g.Is4In6() || !g.IsMulticast():
		return CodeNotMulticast
	case g.IsLinkLocalMulticast() || g.IsInterfaceLocalMulticast() || isSSDP(g):
		return CodeControlRange
	case j.Port < MinPort:
		return CodePort
	case j.Source.IsValid() && (j.Source.Is4() != g.Is4() || j.Source.IsMulticast() || j.Source.IsUnspecified() ||
		j.Source.IsLoopback() || j.Source.Is4In6()):
		return CodeSource
	}
	return ""
}

// parseJoin turns a request line into a Join; ok is false when it is malformed.
func parseJoin(r request) (Join, bool) {
	g, err := netip.ParseAddr(r.Group)
	if err != nil || r.Port < 1 || r.Port > 65535 {
		return Join{}, false
	}
	j := Join{Group: g, Port: uint16(r.Port), Interface: r.Interface}
	if r.Source != "" {
		s, err := netip.ParseAddr(r.Source)
		if err != nil {
			return Join{}, false
		}
		j.Source = s
	}
	return j, true
}

func (j Join) request() request {
	r := request{Op: opJoin, Group: j.Group.String(), Port: int(j.Port), Interface: j.Interface}
	if j.Source.IsValid() {
		r.Source = j.Source.String()
	}
	return r
}
