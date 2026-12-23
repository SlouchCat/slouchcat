// Package grants decides which local targets a live TV source may reach (concept 31 section 8.4,
// K31-S-02, K31-S-08). It collects the targets of a source that netguard would refuse, bundles them
// into one proposal per kind (multicast groups and addresses in the home network apart), checks a
// target an administrator wants to grant, and matches every connection of a reception exactly
// against the grants of its source: scheme, IP, port and path (for HLS the playlist and the folder of
// its segments). The package keeps no state and has no database access: package live stores the
// grants and hands them in. It does not log; it returns errors.
package grants

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Errors of a target an administrator may not grant (the form refuses it, K31-S-08).
var (
	// ErrNeverGrantable: loopback, link-local, unspecified, or a network of the server's own
	// interfaces (the Docker network with the updater companion).
	ErrNeverGrantable = errors.New("target can never be granted")
	// ErrNotLocal: a public address needs no grant.
	ErrNotLocal = errors.New("target is not local")
	// ErrInvalid: the target is no multicast group with port and scheme udp or rtp, or no
	// address with scheme http or https and a path.
	ErrInvalid = errors.New("target invalid")
	// ErrControlRange: a multicast group of the home network's control traffic (224.0.0.0/24,
	// 239.255.255.250, ff02::/16) or a port below 1024 (section 8.2).
	ErrControlRange = errors.New("multicast target in a control range")
)

// Errors of the dial guard of Control (wrapping netguard.ErrRefused).
var (
	// ErrGrantMissing: a local target the source has no grant for (problem grant_missing).
	ErrGrantMissing = errors.New("no network grant for the target")
	// ErrAddressChanged: a grant names the scheme, port and path on another address, so the name
	// resolves differently now (problem address_changed, section 8.4).
	ErrAddressChanged = errors.New("granted name resolves to another address")
)

// isLocal reports whether ip needs a grant: netguard.Local, or in one of home, the global IPv6
// prefixes of the home network the multicast companion reports (plan B.7).
func isLocal(ip netip.Addr, home []netip.Prefix) bool {
	ip = ip.Unmap()
	return netguard.Local(ip) || slices.ContainsFunc(home, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// minMulticastPort is the smallest port of a grantable multicast group (section 8.2).
const minMulticastPort = 1024

// ssdp is the group of SSDP/UPnP discovery, never a TV group.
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

// Target is one local target a source needs, or one that is granted.
type Target struct {
	Kind      string     // model.LiveGrantMulticast or model.LiveGrantLocal
	Scheme    string     // udp, rtp (multicast); http, https (local)
	IP        netip.Addr // unmapped
	Port      uint16
	Path      string     // local only: the exact path, or a folder ending in "/" (HLS segments)
	Exact     bool       // local only: a Path ending in "/" is that address itself, not the folder
	SourceIP  netip.Addr // multicast only: the source of a source-specific group; invalid = any
	Interface string     // multicast only
	Channels  int        // channels of the source that need it (proposals only)
}

// key identifies a target without its channel count.
func (t Target) key() Target { t.Channels = 0; return t }

// Folder is t as the folder its path names; a grant of the folder covers an exact t.
func (t Target) Folder() Target { t.Exact = false; return t }

// Entry is one address of a source: the stream of a channel.
type Entry struct {
	Address   string
	HLS       bool   // the address is an HLS playlist: its segment folder is needed as well
	Interface string // the interface multicast groups are joined on ("" = the default)
}

// Lookup resolves a host name; LookupNetIP of net.DefaultResolver in production.
type Lookup func(ctx context.Context, host string) ([]netip.Addr, error)

// DefaultLookup resolves with the system resolver.
func DefaultLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Parse returns the targets an address needs when its host is local: one multicast group for
// udp:// and rtp:// (source-specific as udp://source@group:port), the exact path and, for HLS,
// the folder of the playlist for http(s). A host name is resolved with lookup (at the time of the
// grant, section 8.4); a public address needs nothing and returns no target. An address in one of
// home counts as local (plan B.7). Unparsable addresses and other schemes return ErrInvalid.
func Parse(ctx context.Context, lookup Lookup, e Entry, home ...netip.Prefix) ([]Target, error) {
	u, err := url.Parse(e.Address)
	if err != nil || u.Host == "" {
		return nil, ErrInvalid
	}
	switch u.Scheme {
	case "udp", "rtp":
		return parseMulticast(u, e.Interface)
	case "http", "https":
	default:
		return nil, ErrInvalid
	}
	port, err := portOf(u)
	if err != nil {
		return nil, err
	}
	addrs, err := resolve(ctx, lookup, u.Hostname())
	if err != nil {
		return nil, err
	}
	var out []Target
	for _, ip := range addrs {
		if !isLocal(ip, home) {
			continue
		}
		t := Target{Kind: model.LiveGrantLocal, Scheme: u.Scheme, IP: ip, Port: port, Path: pathOf(u)}
		t.Exact = strings.HasSuffix(t.Path, "/")
		out = append(out, t)
		if e.HLS {
			t.Path, t.Exact = folder(t.Path), false
			out = append(out, t)
		}
	}
	return out, nil
}

func parseMulticast(u *url.URL, iface string) ([]Target, error) {
	group, err := netip.ParseAddr(u.Hostname())
	if err != nil || u.Port() == "" || u.Path != "" && u.Path != "/" {
		return nil, ErrInvalid
	}
	port, err := portOf(u)
	if err != nil {
		return nil, err
	}
	t := Target{Kind: model.LiveGrantMulticast, Scheme: u.Scheme, IP: group.Unmap(), Port: port, Interface: iface}
	if src := u.User.Username(); src != "" {
		ip, err := netip.ParseAddr(src)
		if err != nil {
			return nil, ErrInvalid
		}
		t.SourceIP = ip.Unmap()
	}
	return []Target{t}, nil
}

func resolve(ctx context.Context, lookup Lookup, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	addrs, err := lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve: %w", err)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.Unmap())
	}
	return out, nil
}

// portOf returns the port of u, the default of http and https when it names none.
func portOf(u *url.URL) (uint16, error) {
	p := u.Port()
	switch {
	case p == "" && u.Scheme == "http":
		return 80, nil
	case p == "" && u.Scheme == "https":
		return 443, nil
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return 0, ErrInvalid
	}
	return uint16(n), nil
}

// pathOf is the decoded path of u, "/" when it is empty.
func pathOf(u *url.URL) string {
	if u.Path == "" {
		return "/"
	}
	return u.Path
}

// folder is the prefix of path up to its last "/".
func folder(path string) string { return path[:strings.LastIndexByte(path, '/')+1] }

// Collect returns the targets the entries of a source need, each once with the number of entries
// that need it, in the order of their first appearance; an address that is also a folder needed counts
// with the folder, which covers it. Entries that do not parse or do not
// resolve are left out: package live reports those channels by their own reason.
func Collect(ctx context.Context, lookup Lookup, entries []Entry, home ...netip.Prefix) []Target {
	var out []Target
	index := map[Target]int{}
	for _, e := range entries {
		targets, err := Parse(ctx, lookup, e, home...)
		if err != nil {
			continue
		}
		for _, t := range targets {
			if i, ok := index[t]; ok {
				out[i].Channels++
				continue
			}
			index[t] = len(out)
			t.Channels = 1
			out = append(out, t)
		}
	}
	return slices.DeleteFunc(out, func(t Target) bool {
		if !t.Exact {
			return false
		}
		t.Channels, t.Exact = 0, false
		_, covered := index[t]
		return covered
	})
}

// Check tells whether an administrator may grant t: kind, scheme and port fit, a local target is
// local but never grantable nor in one of own (the networks of the server's interfaces), a
// multicast group is no control group and its port is 1024 or above. An address in one of home
// counts as local (plan B.7).
func Check(t Target, own []netip.Prefix, home ...netip.Prefix) error {
	ip := t.IP.Unmap()
	if !ip.IsValid() || t.Port == 0 {
		return ErrInvalid
	}
	switch t.Kind {
	case model.LiveGrantMulticast:
		if t.Scheme != "udp" && t.Scheme != "rtp" || !ip.IsMulticast() || t.Path != "" {
			return ErrInvalid
		}
		if t.SourceIP.IsValid() && (t.SourceIP.IsMulticast() || t.SourceIP.IsUnspecified()) {
			return ErrInvalid
		}
		if ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || isSSDP(ip) || t.Port < minMulticastPort {
			return ErrControlRange
		}
		return nil
	case model.LiveGrantLocal:
		if t.Scheme != "http" && t.Scheme != "https" || !strings.HasPrefix(t.Path, "/") || ip.IsMulticast() {
			return ErrInvalid
		}
		if netguard.NeverGrantable(ip) || slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(ip) }) {
			return ErrNeverGrantable
		}
		if !isLocal(ip, home) {
			return ErrNotLocal
		}
		return nil
	}
	return ErrInvalid
}

// OwnNetworks returns the networks of the interfaces of the server's container, read once at the
// start: the Docker network of the server with the updater companion is never grantable.
func OwnNetworks() ([]netip.Prefix, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("interface addresses: %w", err)
	}
	var out []netip.Prefix
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		bits, _ := n.Mask.Size()
		ip = ip.Unmap()
		if ip.Is4() && bits > 32 {
			bits -= 96
		}
		if p, err := ip.Prefix(bits); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// Proposal is what package live shows and stores after collecting the targets of a source.
type Proposal struct {
	// Open are the proposals, at most one per kind: the targets neither granted nor refused.
	Open []model.LiveGrantProposal
	// Adopt are multicast targets another source has granted on the same interface; the source
	// takes them over without a question (section 8.4). Addresses in the home network are never
	// adopted, they come in a pre-filled proposal.
	Adopt []Target
}

// Propose compares the needed targets of source with its own decided grants (granted and
// refused) and the granted multicast targets of the other sources.
func Propose(source int64, needed, own, others []Target) Proposal {
	decided := map[Target]bool{}
	for _, t := range own {
		decided[t.key()] = true
	}
	foreign := map[Target]bool{}
	for _, t := range others {
		if t.Kind == model.LiveGrantMulticast {
			foreign[t.key()] = true
		}
	}
	var p Proposal
	open := map[string][]Target{}
	for _, t := range needed {
		switch k := t.key(); {
		case decided[k], k.Exact && decided[k.Folder()]:
		case foreign[k]:
			p.Adopt = append(p.Adopt, k)
		default:
			open[t.Kind] = append(open[t.Kind], t)
		}
	}
	for _, kind := range []string{model.LiveGrantMulticast, model.LiveGrantLocal} {
		ts := open[kind]
		if len(ts) == 0 {
			continue
		}
		prop := model.LiveGrantProposal{SourceID: source, Kind: kind, Summary: Summary(ts)}
		for _, t := range ts {
			prop.Count += t.Channels
			if prop.Interface == "" {
				prop.Interface = t.Interface
			}
			item := model.LiveGrantTarget{Target: t.IP.String(), Port: int(t.Port), Scheme: t.Scheme, Path: t.Path, Channels: t.Channels}
			if t.SourceIP.IsValid() {
				item.SourceAddress = t.SourceIP.String()
			}
			prop.Items = append(prop.Items, item)
		}
		p.Open = append(p.Open, prop)
	}
	return p
}

// Summary is the display range of targets: the smallest prefix that covers all their addresses,
// one address as it is, "" for a mix of IPv4 and IPv6. It is display only, never a grant (section
// 8.4); ports and paths stand in the items.
func Summary(ts []Target) string {
	if len(ts) == 0 {
		return ""
	}
	first := ts[0].IP
	bits := first.BitLen()
	for _, t := range ts[1:] {
		if t.IP.BitLen() != first.BitLen() {
			return ""
		}
		for bits > 0 && !netip.PrefixFrom(first, bits).Masked().Contains(t.IP) {
			bits--
		}
	}
	if bits == first.BitLen() {
		return first.String()
	}
	return netip.PrefixFrom(first, bits).Masked().String()
}

// Verdict is the result of matching a target against the grants of its source.
type Verdict int

// Verdicts of Set.Match.
const (
	// Allowed: a grant matches exactly.
	Allowed Verdict = iota
	// Missing: no grant names it (model.LiveProblemGrantMissing).
	Missing
	// AddressChanged: a grant names the same scheme, port and path on another address, so the
	// name of the address resolves differently now (model.LiveProblemAddressChanged).
	AddressChanged
)

// Set is the granted targets of one source, matched exactly.
type Set struct {
	multicast map[Target]bool
	local     []Target
}

// NewSet returns the set of granted; targets of another state must not be passed.
func NewSet(granted []Target) *Set {
	s := &Set{multicast: map[Target]bool{}}
	for _, t := range granted {
		t = t.key()
		t.IP = t.IP.Unmap()
		switch t.Kind {
		case model.LiveGrantMulticast:
			t.SourceIP = t.SourceIP.Unmap()
			s.multicast[t] = true
		case model.LiveGrantLocal:
			s.local = append(s.local, t)
		}
	}
	return s
}

// HasLocal reports whether the set grants an address in the home network. A transport of such a
// source keeps no idle connections (DisableKeepAlives), so a connection opened for one granted
// path is never reused for another path (plan B.5).
func (s *Set) HasLocal() bool { return len(s.local) > 0 }

// Multicast reports whether the group t (kind multicast) is granted with its port, scheme,
// source and interface.
func (s *Set) Multicast(t Target) bool {
	k := t.key()
	k.Kind = model.LiveGrantMulticast
	k.IP, k.SourceIP = k.IP.Unmap(), k.SourceIP.Unmap()
	k.Path = ""
	return s.multicast[k]
}

// MulticastInterface returns the interface of the grant of the group t (kind multicast): the one
// granted with its scheme, port and source, whatever interface t names. ok is false when the group
// has no grant.
func (s *Set) MulticastInterface(t Target) (iface string, ok bool) {
	k := t.key()
	k.Kind, k.Path = model.LiveGrantMulticast, ""
	k.IP, k.SourceIP = k.IP.Unmap(), k.SourceIP.Unmap()
	best, found := "", false
	for g := range s.multicast {
		iface := g.Interface
		if g.Interface = k.Interface; g != k {
			continue
		}
		// One group granted on two interfaces: the smaller name, the same every time.
		if !found || iface < best {
			best, found = iface, true
		}
	}
	return best, found
}

// Match matches a connection to ip and port for a request of scheme and path: Allowed when a
// local grant names exactly that scheme, IP and port and either exactly that path or, unless it is
// Exact, the folder that directly contains it.
func (s *Set) Match(scheme string, ip netip.Addr, port uint16, path string) Verdict {
	ip = ip.Unmap()
	v := Missing
	for _, g := range s.local {
		if g.Scheme != scheme || g.Port != port || (g.Path != path && (g.Exact || !pathMatches(g.Path, path))) {
			continue
		}
		if g.IP == ip {
			return Allowed
		}
		v = AddressChanged
	}
	return v
}

// pathMatches: grant is the exact path, or a folder (ending in "/") of which path is a file
// directly inside, never "." and never a name another server could read as a dot segment: one
// that starts with ".." ("..;" for a servlet container) or holds a backslash ("..\" on Windows).
func pathMatches(grant, path string) bool {
	if grant == path {
		return true
	}
	if !strings.HasSuffix(grant, "/") || !strings.HasPrefix(path, grant) {
		return false
	}
	rest := path[len(grant):]
	return rest != "" && rest != "." && !strings.HasPrefix(rest, "..") && !strings.ContainsAny(rest, `/\`)
}

// targetKey carries the URL of the request a connection is dialled for.
type targetKey struct{}

// WithRequest returns ctx carrying the scheme and path of u for the dial guard of Control.
func WithRequest(ctx context.Context, u *url.URL) context.Context {
	return context.WithValue(ctx, targetKey{}, u)
}

// Transport sets the URL of every request, redirects included, on its context, so the dial guard
// sees the scheme and path of the connection it checks. Wrap the transport of a source with it.
type Transport struct{ Base http.RoundTripper }

// RoundTrip implements http.RoundTripper.
func (t Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.Base.RoundTrip(req.WithContext(WithRequest(req.Context(), req.URL)))
}

// Control returns the ControlContext of the dialer of a source: netguard.RefuseLocalUnless with
// the grants of s for the request on the context. A connection without a request on the context
// gets no local target. home, if not nil, returns the global IPv6 prefixes of the home network at
// the time of the dial; an address in them is local as well (plan B.7). A refused target the
// source could be granted is ErrGrantMissing, or ErrAddressChanged when a grant names it on
// another address; both wrap netguard.ErrRefused.
func (s *Set) Control(home func() []netip.Prefix) func(ctx context.Context, network, address string, c syscall.RawConn) error {
	return func(ctx context.Context, network, address string, c syscall.RawConn) error {
		u, _ := ctx.Value(targetKey{}).(*url.URL)
		verdict := Missing
		allow := func(ap netip.AddrPort) bool {
			if u != nil {
				verdict = s.Match(u.Scheme, ap.Addr(), ap.Port(), pathOf(u))
			}
			return verdict == Allowed
		}
		err := netguard.RefuseLocalUnless(allow)(network, address, c)
		if err == nil && home != nil {
			if ap, perr := netip.ParseAddrPort(address); perr == nil && isLocal(ap.Addr(), home()) && !allow(netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())) {
				err = fmt.Errorf("%w: %s", netguard.ErrRefused, ap.Addr().Unmap())
			}
		}
		if err == nil {
			return nil
		}
		ap, perr := netip.ParseAddrPort(address)
		switch {
		case perr != nil || netguard.NeverGrantable(ap.Addr().Unmap()):
			return err
		case verdict == AddressChanged:
			return fmt.Errorf("%w: %w", ErrAddressChanged, err)
		}
		return fmt.Errorf("%w: %w", ErrGrantMissing, err)
	}
}
