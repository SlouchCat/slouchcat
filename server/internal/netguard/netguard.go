// Package netguard guards the server's fetches of URLs a podcast feed names: the feed itself, its
// enclosures and its cover images (M6, ADR 0007). The feed's publisher chooses those URLs, not the
// admin, so a fetch must not reach the household's own network: after DNS resolution (which covers
// redirects and DNS rebinding) the dialer refuses loopback, private (RFC 1918, unique-local),
// link-local, multicast, unspecified and other non-public addresses (Local), unless the feed URL's own host is such an address (a feed
// the household runs on its LAN on purpose; its enclosures and covers may then be local too).
//
// Feed and enclosure URLs may carry credentials in their path or query (private feeds), so fetch
// errors name only the scheme and host of a URL (Clean, CLAUDE.md rule 10). Live TV asks the grants
// of a source before it refuses a local address (RefuseLocalUnless, concept 31 section 8.4). The
// package has no database access.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"time"
)

// ErrRefused is the dial error of a guarded fetch whose address lies in the local network.
var ErrRefused = errors.New("address in the local network refused")

// localPrefixes are the ranges Local refuses beyond the standard library's classes: shared
// address space of carrier-grade NAT (also Tailscale), benchmarking, "this network", the IPv6
// prefixes that embed an IPv4 address (NAT64 with the well-known and the local-use prefix,
// IPv4-compatible, 6to4, Teredo), the discard-only prefix and deprecated site-local.
// An embedding prefix may carry a local IPv4 address the dialer cannot see, so the whole prefix
// is refused; there are no public servers a household needs on them.
var localPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("fec0::/10"),
}

// Local reports whether ip is an address a guarded fetch refuses: loopback, private (10/8,
// 172.16/12, 192.168/16, fc00::/7), link-local (169.254/16, fe80::/10), multicast, unspecified
// and the ranges of localPrefixes. A global IPv6 address of a host in the household's network
// cannot be told from any other and is not refused (ADR 0025).
func Local(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return slices.ContainsFunc(localPrefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// LocalHost reports whether the host of rawURL is, or resolves to, a local address. A feed on such
// a host is one the household runs itself; an unparsable URL or a failed lookup is not local.
func LocalHost(ctx context.Context, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return Local(ip)
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	return err == nil && slices.ContainsFunc(addrs, Local)
}

// RefuseLocal is the Control function of a guarded dialer: it sees the resolved address of every
// connection, including those of redirects, and refuses a Local one with ErrRefused. The push
// requests of package notify/push use it as well (an endpoint is chosen by a browser).
func RefuseLocal(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparsable address %q", ErrRefused, address)
	}
	if Local(ap.Addr()) {
		return fmt.Errorf("%w: %s", ErrRefused, ap.Addr())
	}
	return nil
}

// neverGrantablePrefixes are the ranges NeverGrantable refuses beyond the standard library's
// classes: "this network" and the IPv6 prefixes that embed an IPv4 address (NAT64 with the
// well-known and the local-use prefix, IPv4-compatible, 6to4, Teredo), which may carry a loopback
// or link-local address the guard cannot see.
var neverGrantablePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001::/32"),
}

// NeverGrantable reports whether ip is a local address no grant can open (concept 31 section
// 8.4): loopback (the server itself), link-local unicast and multicast (with the cloud metadata
// address 169.254.169.254), interface-local multicast, unspecified, and the ranges of
// neverGrantablePrefixes. An IPv4 address in IPv6 notation is unmapped first, so
// ::ffff:127.0.0.1 is loopback. The networks of the server's own interfaces are refused by the
// caller, which knows them.
func NeverGrantable(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsUnspecified() {
		return true
	}
	return slices.ContainsFunc(neverGrantablePrefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// RefuseLocalUnless returns the Control function of a dialer that refuses a Local address like
// RefuseLocal, unless allow grants exactly that address and port (live TV, concept 31 section
// 8.4: the grants of one source). A NeverGrantable address is refused whatever allow says; a nil
// allow grants nothing. The address handed to allow is unmapped.
func RefuseLocalUnless(allow func(netip.AddrPort) bool) func(network, address string, c syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: unparsable address %q", ErrRefused, address)
		}
		ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		if !Local(ap.Addr()) {
			return nil
		}
		if NeverGrantable(ap.Addr()) || allow == nil || !allow(ap) {
			return fmt.Errorf("%w: %s", ErrRefused, ap.Addr())
		}
		return nil
	}
}

// Clients are two HTTP clients with one policy (timeout and redirect rule of the caller): public
// refuses local addresses, local does not. Neither uses a proxy from the environment, because the
// guard checks the address it dials.
type Clients struct {
	public, local *http.Client
}

// NewClients returns the clients of one kind of fetch: base gives the overall Timeout and the
// CheckRedirect policy, headerTimeout bounds the wait for the response headers (0: none).
func NewClients(base http.Client, headerTimeout time.Duration) Clients {
	client := func(guarded bool) *http.Client {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		if guarded {
			d.Control = RefuseLocal
		}
		c := base
		c.Transport = &http.Transport{
			DialContext:           d.DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: headerTimeout,
		}
		return &c
	}
	return Clients{public: client(true), local: client(false)}
}

// FeedOriginFile is the feed origin of a podcast whose feed URL was read from a file on the
// media share (a metadata.json of an Audiobookshelf folder, ADR 0015) rather than typed by the
// administrator; such a feed never gets the unguarded client, whatever host it names.
const FeedOriginFile = "file"

// For returns the client of a fetch on behalf of the feed at feedURL: the unguarded one when the
// feed's own host is local, else the guarded one. The LAN exception exists for a feed the
// administrator subscribed to on purpose; a feed read from a file (origin FeedOriginFile) is
// always fetched guarded, so a file on the NAS cannot make the server reach into the household's
// network.
func (c Clients) For(ctx context.Context, feedURL, origin string) *http.Client {
	if origin != FeedOriginFile && LocalHost(ctx, feedURL) {
		return c.local
	}
	return c.public
}

// Site returns the scheme and host of rawURL ("https://feeds.example.org"), without user info,
// path and query; "" when it does not parse.
func Site(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Clean reduces the URL of the *url.Error in err (every error of http.Client.Do is one) to its
// scheme and host, in place, and returns err, so it can be logged and stored. Call it before the
// error is wrapped: fmt.Errorf formats the text right away. errors.Is and errors.As still reach the
// cause.
func Clean(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = Site(ue.URL)
	}
	return err
}
