package live

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// «Nur im Heimnetz» (concept 31 section 8.6, K31-S-10, plan B.29): a channel of a source with the
// switch is seen only by a device in the networks of the home network (the settings; without an
// entry the private ranges and the global IPv6 prefixes of the home, B.7). What counts is the
// address the server sees after SLOUCHCAT_TRUSTED_PROXIES; a request that comes through a proxy
// not entered there counts as away from home.

// privateNets are the networks of the home without an entry in the settings.
var privateNets = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"),
}

// WithTrustedProxies sets the networks whose X-Forwarded-For the server believes (config
// SLOUCHCAT_TRUSTED_PROXIES).
func WithTrustedProxies(p []netip.Prefix) Option { return func(o *options) { o.trusted = p } }

// setHomeNets keeps the networks of the home network of the settings; invalid entries are
// skipped (the settings check them).
func (s *Service) setHomeNets(nets []string) {
	out := make([]netip.Prefix, 0, len(nets))
	for _, n := range nets {
		if p, err := netip.ParsePrefix(n); err == nil {
			out = append(out, p.Masked())
		}
	}
	s.homeNets.Store(&out)
}

// atHome reports whether the request comes from a device in the home network. It is the one place
// that decides it for every viewer operation; without a request the device counts as away
// («im Zweifel gesperrt», K31-S-10).
func (s *Service) atHome(r *http.Request) bool {
	if r == nil {
		return false
	}
	addr, ok := deviceAddr(r, s.o.trusted)
	if !ok {
		return false
	}
	nets := privateNets
	if p := s.homeNets.Load(); p != nil && len(*p) > 0 {
		nets = *p
	}
	return inNets(nets, addr) || inNets(s.homePrefixes(), addr)
}

// deviceAddr is the address of the device: the peer, or behind trusted proxies the last
// X-Forwarded-For entry that is not one of them. False when the request came through a proxy
// that is not trusted (it carries X-Forwarded-For or Forwarded) or the chain cannot be read.
func deviceAddr(r *http.Request, trusted []netip.Prefix) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	peer = peer.Unmap()
	forwarded := r.Header.Values("X-Forwarded-For")
	if !inNets(trusted, peer) {
		if len(forwarded) > 0 || len(r.Header.Values("Forwarded")) > 0 {
			return netip.Addr{}, false
		}
		return peer, true
	}
	if len(forwarded) == 0 {
		return peer, true
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, false
		}
		if ip = ip.Unmap(); !inNets(trusted, ip) || i == 0 {
			return ip, true
		}
	}
	return peer, true
}

func inNets(nets []netip.Prefix, a netip.Addr) bool {
	for _, p := range nets {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
