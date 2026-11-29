package netguard

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"
)

// ControlFunc is the signature of net.Dialer.Control.
type ControlFunc func(network, address string, c syscall.RawConn) error

// Ports is a range of ports, both ends included. A single port has First == Last.
type Ports struct {
	First, Last uint16
}

// Contains reports whether port lies in the range.
func (p Ports) Contains(port uint16) bool { return port >= p.First && port <= p.Last }

// Proto is what a fixed target allows (S4 of the security review of stage H): ProtoTCP the
// connections of a source's transport (list, channels, redirects, HLS), ProtoUDP the reception of
// UDP and RTP, where the port is the listening port. A target never allows the other one, so
// confirming the sender of a UDP stream opens no TCP connection to that device and port. Any
// other value, the empty one included, allows nothing.
type Proto string

// The protocols of a fixed target.
const (
	ProtoTCP Proto = "tcp"
	ProtoUDP Proto = "udp"
)

// MinUDPPort is the lowest port a UDP target listens on: the receiver never binds a privileged
// port (security 4.10).
const MinUDPPort = 1024

// Target is a fixed target of a live TV source (stage H, architecture 10.9, security 4.5): an
// address (/32 or /128) or a small network, a port or a small range of ports and the protocol it
// allows. A multicast group of a UDP source is a Target with ProtoUDP (security 4.10).
type Target struct {
	Proto  Proto
	Prefix netip.Prefix
	Ports  Ports
}

// Contains reports whether the target allows ap over the protocol p.
func (t Target) Contains(p Proto, ap netip.AddrPort) bool {
	return t.Proto == p && t.Prefix.Contains(ap.Addr().Unmap()) && t.Ports.Contains(ap.Port())
}

// Limits of a fixed target (security 4.5, assumptions stricter than architecture 14.9): the
// default is one address with one port, a network or range of ports needs a second
// confirmation and is at most 16 addresses and 16 ports.
const (
	MinBits4 = 28
	MinBits6 = 124
	MaxPorts = 16
)

// Rules are the rules of one source and rule revision.
type Rules struct {
	// Targets are the fixed targets the administrator confirmed (empty: public addresses only,
	// the rule of every source without targets and of stage 1a).
	Targets []Target
	// HostNetwork is network mode "host" or "own" (A-9, SM-11): the server sits in the
	// household's network with its own interface, so the IPv6 prefixes of its interfaces and the
	// on-link IPv6 routes count as local, and a global IPv6 address in the household's network
	// is reached only as a fixed target. False is the bridge network of a container, whose
	// interface networks are container networks (Confirmable, CheckSender).
	HostNetwork bool
}

// refreshEvery is how often a Guard reads the interfaces and routes again (SM-01): a guard lives
// for one rule revision of its source, which may be days, while an address, a prefix or a
// gateway may change under it (a new router advertisement, a DHCP lease). Interpretation of the
// build: a periodic read in Check instead of a watch of the kernel's netlink messages.
const refreshEvery = 30 * time.Second

// Guard is the dial check of one live TV source and rule revision (concept 28, architecture
// T-5 and 10.9, security 4.1, 4.4 and 4.5): it sits in net.Dialer.Control of that source's
// transport, so it sees the address every connection really dials, after the name was resolved,
// for the list, every channel, redirect, sublist, segment and key, and anew for each connection
// of a name whose answer changes (DNS rebinding, SM-05). It decides on the address and port
// only, never on a name.
//
// Never reached, whatever the targets say: the server's own addresses (read from its interfaces
// when the guard is made and again every refreshEvery; in network mode "host" the host's),
// loopback, "this network" and the unspecified address, link-local with the metadata addresses,
// the ranges that are never public nor confirmable (NAT64, Teredo, 6to4, reserved) and, over
// TCP, multicast. A public address passes. Any other local address passes only when a fixed
// target of the source contains it with its port. Check is the one place that lets a local
// address through.
//
// Unlike Clients.For and LocalHost, a Guard never decides on a lookup of its own: the package
// live never uses those two (security 4.1 point 2; checked by TestLiveUsesOnlyTheGuard).
type Guard struct {
	targets []Target
	hostNet bool
	// live: own, hostNets, ifs and gateways are read from the machine (NewGuard) and read again
	// every refreshEvery; a Guard a test builds by hand keeps its values.
	live bool

	mu       sync.Mutex
	at       time.Time
	own      []netip.Addr
	hostNets []netip.Prefix
	ifs      []Interface
	gateways []netip.Addr
}

// NewGuard returns the guard of a source and rule revision. Each source and rule revision gets
// its own guard and transport (SM-02), so no source dials over a connection another one opened.
// A target that is malformed or wider than the limits is dropped: it allows nothing.
func NewGuard(r Rules) *Guard {
	g := &Guard{hostNet: r.HostNetwork, live: true}
	for _, t := range r.Targets {
		if t, ok := normalize(t); ok && sizeReason(t) == "" {
			g.targets = append(g.targets, t)
		}
	}
	g.mu.Lock()
	g.loadLocked(time.Now())
	g.mu.Unlock()
	return g
}

// loadLocked reads the interfaces, the gateways and, in network mode "host" or "own", the
// prefixes of the household's network (HostPrefixes). A failed read leaves a list empty; a
// container's addresses are local anyway.
func (g *Guard) loadLocked(now time.Time) {
	ifs, _ := Interfaces()
	gws, _ := Gateways()
	g.at, g.ifs, g.gateways, g.own, g.hostNets = now, ifs, gws, nil, nil
	for _, ifc := range ifs {
		for _, p := range ifc.Prefixes {
			g.own = append(g.own, p.Addr())
		}
	}
	if g.hostNet {
		g.hostNets = HostPrefixes(ifs)
	}
}

// state returns the server's own addresses and the host prefixes, read again when they are
// older than refreshEvery.
func (g *Guard) state() (own []netip.Addr, hostNets []netip.Prefix) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now := time.Now(); g.live && now.Sub(g.at) >= refreshEvery {
		g.loadLocked(now)
	}
	return g.own, g.hostNets
}

func (g *Guard) network() (ifs []Interface, gateways []netip.Addr) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now := time.Now(); g.live && now.Sub(g.at) >= refreshEvery {
		g.loadLocked(now)
	}
	return g.ifs, g.gateways
}

// Check reports whether a TCP connection to ap may be made: nil for a public address that is
// none of the server's own and for a local one inside a fixed target with ProtoTCP, else an error
// that wraps ErrRefused. The error names the address, never a URL.
func (g *Guard) Check(ap netip.AddrPort) error {
	return g.check(ProtoTCP, ap)
}

// check is Check for the protocol p: only the targets of p let a local address through.
func (g *Guard) check(p Proto, ap netip.AddrPort) error {
	a := ap.Addr().Unmap()
	ap = netip.AddrPortFrom(a, ap.Port())
	if testTarget(ap) {
		// Only the test build (tag livetest) lets the source simulator on loopback through.
		return nil
	}
	own, hostNets := g.state()
	if slices.Contains(own, a) {
		return fmt.Errorf("%w: own address %s", ErrRefused, a)
	}
	if neverReason(a) != "" || a.IsMulticast() {
		return fmt.Errorf("%w: %s", ErrRefused, a)
	}
	if slices.ContainsFunc(g.targets, func(t Target) bool { return t.Contains(p, ap) }) {
		return nil
	}
	if Local(a) || slices.ContainsFunc(hostNets, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return fmt.Errorf("%w: %s", ErrRefused, a)
	}
	return nil
}

// CheckGroup reports whether the receiver of a UDP source may join the multicast group with
// its port (security 4.10): a group of ValidGroup inside a fixed target of the source with
// ProtoUDP; a target with ProtoTCP never lets a group through.
func (g *Guard) CheckGroup(group netip.AddrPort) error {
	a := group.Addr().Unmap()
	if !ValidGroup(a) {
		return fmt.Errorf("%w: group %s", ErrRefused, a)
	}
	if !slices.ContainsFunc(g.targets, func(t Target) bool { return t.Contains(ProtoUDP, group) }) {
		return fmt.Errorf("%w: group %s not confirmed", ErrRefused, a)
	}
	return nil
}

// CheckSender reports whether the receiver of a UDP or RTP unicast source may take datagrams
// from sender on the port it listens on, on the interface listen (security 4.10, S3 of the
// review of stage H): the sender with the listening port must pass the check of ProtoUDP (a fixed
// target with ProtoUDP, never an own address; a target with ProtoTCP does not count), it lies in the household's network (Local, or a host prefix in network mode "host"
// or "own"; a UDP source never sends from the internet), and it is never a gateway of the
// routing tables (in a bridge network the Docker host, else the household's router) nor an
// address in a container network: in the bridge network every network of the server's
// interfaces, in network mode "host" or "own" every network of an interface other than listen
// (docker0, the default network of the container).
func (g *Guard) CheckSender(sender netip.AddrPort, listen string) error {
	a := sender.Addr().Unmap()
	sender = netip.AddrPortFrom(a, sender.Port())
	if testTarget(sender) {
		return nil
	}
	if err := g.check(ProtoUDP, sender); err != nil {
		return err
	}
	if _, hostNets := g.state(); !Local(a) && !slices.ContainsFunc(hostNets, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return fmt.Errorf("%w: public sender %s", ErrRefused, a)
	}
	ifs, gateways := g.network()
	if slices.Contains(gateways, a) {
		return fmt.Errorf("%w: gateway %s as sender", ErrRefused, a)
	}
	for _, ifc := range ifs {
		if ifc.Loopback || (g.hostNet && ifc.Name == listen) {
			continue
		}
		for _, p := range ifc.Prefixes {
			if !p.Addr().IsLinkLocalUnicast() && p.Masked().Contains(a) {
				return fmt.Errorf("%w: %s in a container network", ErrRefused, a)
			}
		}
	}
	return nil
}

// Control is the net.Dialer.Control of the source's transport.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparsable address", ErrRefused)
	}
	return g.Check(ap)
}

// DialContext returns the DialContext of the source's transport: d (timeouts, resolver) with
// the guard as its Control, followed by next if not nil (the target sensor of the tests). In
// the test build an address that MapTestTarget mapped is dialled at its simulator, chosen only
// after the guard allowed the mapped address itself; the release build has no mapping.
func (g *Guard) DialContext(d *net.Dialer, next ControlFunc) func(ctx context.Context, network, address string) (net.Conn, error) {
	dd := *d
	dd.Control = func(network, address string, c syscall.RawConn) error {
		if err := g.Control(network, address, c); err != nil {
			return err
		}
		if next != nil {
			return next(network, address, c)
		}
		return nil
	}
	return g.testDial(&dd, next)
}

// Reason says why a target cannot be confirmed (stable codes, part of the administration's
// answer). The empty Reason is a target that may be confirmed.
type Reason string

// Reasons of Confirmable.
const (
	ReasonInvalid    Reason = "invalid"         // no address, a prefix with host bits, no or reversed ports
	ReasonLoopback   Reason = "loopback"        // 127.0.0.0/8, ::1
	ReasonUnspec     Reason = "unspecified"     // 0.0.0.0/8 ("this network"), ::
	ReasonReserved   Reason = "reserved"        // NAT64, Teredo, 6to4, IPv4-compatible and -translated, 240.0.0.0/4
	ReasonLinkLocal  Reason = "link_local"      // 169.254.0.0/16, fe80::/10, the metadata addresses
	ReasonMulticast  Reason = "multicast"       // a control group (224.0.0.0/24, ff02::/16) or partly no group
	ReasonPublic     Reason = "public"          // not in the household's network: no target needed
	ReasonTooWide    Reason = "too_wide"        // wider than /28 or /124, more than 16 ports
	ReasonOwnAddress Reason = "own_address"     // an address of the server (network mode "host": of the host)
	ReasonOwnNetwork Reason = "own_network"     // a whole network of the server's interfaces
	ReasonGateway    Reason = "gateway"         // a network or a range of ports with a gateway in it
	ReasonPrivileged Reason = "privileged_port" // a udp target below MinUDPPort
)

// Env is what Confirmable decides on besides the target: the gateways of the routing tables
// (Gateways), the server's interfaces (Interfaces) and the network mode (Rules.HostNetwork).
type Env struct {
	Gateways    []netip.Addr
	Interfaces  []Interface
	HostNetwork bool
}

// Confirmable reports whether the administrator may confirm prefix with ports as a fixed target
// over the protocol p (security 4.4 and 4.5): "" if so, else the reason. A multicast group is
// confirmable over ProtoUDP only (ReasonMulticast over ProtoTCP), a ProtoUDP target listens on a
// port from MinUDPPort (ReasonPrivileged), any other protocol is ReasonInvalid. Every address of
// the target is checked, not only its first and last. In the bridge network of a container (env.HostNetwork false) no
// target may touch a network of the server's interfaces, the gateway of the container network
// (the Docker host) included: they are container networks, never the household's (S5). In
// network mode "host" or "own" a target may lie in such a network, but never hold a whole one
// or an own address; a gateway is confirmable only as a single address with a single port.
// There the household's router is visible; in a bridge network it is not, so every IPv4 network
// with an address ending in .1 or .254 counts as one with a gateway (interpretation of the
// build, A-6). Whether a network or a range of ports has had its second confirmation is the
// caller's to check.
func Confirmable(p Proto, prefix netip.Prefix, ports Ports, env Env) Reason {
	return confirmable(Target{Proto: p, Prefix: prefix, Ports: ports}, env)
}

func confirmable(t Target, env Env) Reason {
	t, ok := normalize(t)
	if !ok {
		return ReasonInvalid
	}
	if t.Proto == ProtoUDP && t.Ports.First < MinUDPPort {
		return ReasonPrivileged
	}
	first, last := t.Prefix.Addr(), lastAddr(t.Prefix)
	if first.IsMulticast() || last.IsMulticast() {
		if t.Proto != ProtoUDP || !ValidGroup(first) || !ValidGroup(last) {
			return ReasonMulticast
		}
		return sizeReason(t)
	}
	addrs := []netip.Addr{first, last}
	if sizeReason(t) == "" { // at most 16 addresses: each one
		addrs = addrs[:0]
		for a := first; t.Prefix.Contains(a); a = a.Next() {
			addrs = append(addrs, a)
		}
	}
	for _, a := range addrs {
		if r := neverReason(a); r != "" {
			return r
		}
	}
	if slices.ContainsFunc(addrs, func(a netip.Addr) bool { return !Local(a) }) {
		return ReasonPublic
	}
	for _, ifc := range env.Interfaces {
		for _, p := range ifc.Prefixes {
			switch {
			case t.Prefix.Bits() <= p.Bits() && t.Prefix.Contains(p.Masked().Addr()):
				return ReasonOwnNetwork
			case t.Prefix.Contains(p.Addr()):
				return ReasonOwnAddress
			case !env.HostNetwork && !ifc.Loopback && !p.Addr().IsLinkLocalUnicast() && p.Masked().Overlaps(t.Prefix):
				return ReasonOwnNetwork // a container network (S5)
			}
		}
	}
	if r := sizeReason(t); r != "" {
		return r
	}
	single := t.Prefix.IsSingleIP()
	for _, gw := range env.Gateways {
		if t.Prefix.Contains(gw.Unmap()) && (!single || t.Ports.First != t.Ports.Last) {
			return ReasonGateway
		}
	}
	if first.Is4() && !single {
		for a := first; t.Prefix.Contains(a); a = a.Next() {
			if b := a.As4(); b[3] == 1 || b[3] == 254 {
				return ReasonGateway
			}
		}
	}
	return ""
}

// ValidGroup reports a multicast group a UDP source may join (security 4.10): in 224.0.0.0/4
// but not in 224.0.0.0/24 (the control groups), in ff00::/8 with a scope above link-local
// (RFC 4291 2.7: the low four bits of the second byte; reserved 0, interface-local 1 and
// link-local 2 never, whatever the flags, so ff02::/16 and the transient ff12::/16 too).
func ValidGroup(a netip.Addr) bool {
	a = a.Unmap()
	switch {
	case !a.IsMulticast():
		return false
	case a.Is4():
		return !controlGroup4.Contains(a)
	default:
		return a.As16()[1]&0x0F > 2
	}
}

var (
	controlGroup4 = netip.MustParsePrefix("224.0.0.0/24")
	thisNetwork   = netip.MustParsePrefix("0.0.0.0/8")
	// neverPrefixes are the ranges of localPrefixes that no fixed target may name besides "this
	// network" (security 4.4): the IPv6 forms that embed an IPv4 address the guard cannot see, deprecated
	// site-local and the reserved block. 100.64.0.0/10, 198.18.0.0/15 and 192.0.0.0/24 stay
	// confirmable.
	neverPrefixes = []netip.Prefix{
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("::/96"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("2001::/32"),
		netip.MustParsePrefix("::ffff:0:0:0/96"),
		netip.MustParsePrefix("fec0::/10"),
		netip.MustParsePrefix("240.0.0.0/4"),
	}
	// metadata are link-local in spirit: the cloud metadata address in unique-local space.
	metadata = netip.MustParseAddr("fd00:ec2::254")
)

// neverReason is the reason an address is never a fixed target, "" for one that may be.
func neverReason(a netip.Addr) Reason {
	a = a.Unmap()
	switch {
	case a.IsLoopback():
		return ReasonLoopback
	case a.IsUnspecified() || thisNetwork.Contains(a):
		return ReasonUnspec
	case a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a == metadata:
		return ReasonLinkLocal
	case slices.ContainsFunc(neverPrefixes, func(p netip.Prefix) bool { return p.Contains(a) }):
		return ReasonReserved
	}
	return ""
}

// normalize unmaps an IPv4-mapped prefix and checks the form of t: a known protocol, a prefix
// without host bits and a range of ports from 1 that does not run backwards.
func normalize(t Target) (Target, bool) {
	p := t.Prefix
	if (t.Proto != ProtoTCP && t.Proto != ProtoUDP) || !p.IsValid() || (p.Addr().Is4In6() && p.Bits() < 96) {
		return t, false
	}
	p = unmapPrefix(p)
	if p.Masked() != p || t.Ports.First == 0 || t.Ports.Last < t.Ports.First {
		return t, false
	}
	t.Prefix = p
	return t, true
}

// sizeReason is ReasonTooWide for a target wider than the limits.
func sizeReason(t Target) Reason {
	minBits := MinBits6
	if t.Prefix.Addr().Is4() {
		minBits = MinBits4
	}
	if t.Prefix.Bits() < minBits || int(t.Ports.Last)-int(t.Ports.First)+1 > MaxPorts {
		return ReasonTooWide
	}
	return ""
}

// lastAddr is the highest address of p.
func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}
