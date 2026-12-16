package live

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// «Nur im Heimnetz» (concept 31 section 8.6, K31-S-10, plan B.29): a channel of a source with the
// switch is seen only by a device in the networks of the home network (the settings; without an
// entry the private ranges and the global IPv6 prefixes of the home, B.7, except the networks of
// the server's own interfaces and loopback). What counts is the
// address the server sees after SLOUCHCAT_TRUSTED_PROXIES; a request that comes through a proxy
// not entered there counts as away from home.

// privateNets are the networks of the home without an entry in the settings (loopback is not one:
// see atHome).
var privateNets = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"),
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
func (s *Service) atHome(r *http.Request) bool { return s.decideHome(r, true) }

// deviceAt is the address of the device of r as atHome derives it (after
// SLOUCHCAT_TRUSTED_PROXIES), the zero address when the device is unknown (it counts as away). A
// fetch, a browser or a pause keeps it from its admission, so the recheck decides with the current
// home networks (homeAddr) when its channel turns «Nur im Heimnetz» or the home networks narrow
// (security review K31). It reports no proxy to the overview: that reports only what kept a device
// from a channel «Nur im Heimnetz» at a request.
func (s *Service) deviceAt(r *http.Request) netip.Addr {
	if r == nil {
		return netip.Addr{}
	}
	addr, ok, _ := deviceAddr(r, s.o.trusted)
	if !ok {
		return netip.Addr{}
	}
	return addr
}

// decideHome is atHome; report notes a proxy fault for the overview.
func (s *Service) decideHome(r *http.Request, report bool) bool {
	if r == nil {
		return false
	}
	addr, ok, fault := deviceAddr(r, s.o.trusted)
	switch {
	case !report:
	case fault == proxyUntrusted:
		s.untrusted.saw(s.now())
	case fault == proxyNamesNoDevice:
		s.nameless.saw(s.now())
	}
	if !ok {
		return false
	}
	return s.homeAddr(addr)
}

// homeAddr reports whether a device address lies in the home network of the current settings;
// the zero address (an unknown device) does not.
func (s *Service) homeAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	nets := privateNets
	if p := s.homeNets.Load(); p != nil && len(*p) > 0 {
		nets = *p
	} else if addr.IsLoopback() || inNets(s.own, addr) {
		// Without an entry, a device in the networks of the server's own interfaces or on loopback
		// is no device of the home: it is the Docker bridge's gateway (docker-proxy for IPv6
		// clients, rootless Docker or Podman, Docker Desktop) or a process on the machine that
		// forwards any client. «im Zweifel gesperrt»: such installs enter their home networks.
		return false
	}
	return inNets(nets, addr) || inNets(s.homePrefixes(), addr)
}

// proxyFault is why deviceAddr knows no device in a way the overview reports (8.6).
type proxyFault int

const (
	proxyFine          proxyFault = iota
	proxyUntrusted                // a proxy that is not trusted (X-Forwarded-For or Forwarded)
	proxyNamesNoDevice            // a trusted peer that sent no X-Forwarded-For
)

// deviceAddr is the address of the device: the peer, or behind trusted proxies the last
// X-Forwarded-For entry that is not one of them. ok is false when the request came through a proxy
// that is not trusted (it carries X-Forwarded-For or Forwarded; fault proxyUntrusted), when a
// trusted proxy names no device in X-Forwarded-For (the proxy's own address says nothing about the
// device, and Forwarded is not read: «im Zweifel gesperrt», K31-S-10; fault proxyNamesNoDevice) or
// the chain cannot be read.
func deviceAddr(r *http.Request, trusted []netip.Prefix) (addr netip.Addr, ok bool, fault proxyFault) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false, proxyFine
	}
	peer = peer.Unmap()
	forwarded := r.Header.Values("X-Forwarded-For")
	if !inNets(trusted, peer) {
		if len(forwarded) > 0 || len(r.Header.Values("Forwarded")) > 0 {
			return netip.Addr{}, false, proxyUntrusted
		}
		return peer, true, proxyFine
	}
	if len(forwarded) == 0 {
		return netip.Addr{}, false, proxyNamesNoDevice
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, false, proxyFine
		}
		if ip = ip.Unmap(); !inNets(trusted, ip) || i == 0 {
			return ip, true, proxyFine
		}
	}
	return peer, true, proxyFine
}

// untrustedFor is how long the overview reports requests through a proxy that is not trusted, or
// from a trusted proxy that names no device, after the last one (like the counters of 5.7, one hour).
const untrustedFor = time.Hour

// proxySeen keeps when requests through a proxy that is not trusted (or from a trusted proxy that
// names no device) were seen, in memory only:
// no address and no header of a request (rule 10), only the first and the last time of the run
// of such requests that is still reported.
type proxySeen struct {
	mu          sync.Mutex
	first, last time.Time
}

func (p *proxySeen) saw(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.last.IsZero() || now.Sub(p.last) >= untrustedFor {
		p.first = now
	}
	p.last = now
}

// since returns the first time of the run that is still reported, false when there is none.
func (p *proxySeen) since(now time.Time) (time.Time, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.last.IsZero() || now.Sub(p.last) >= untrustedFor {
		return time.Time{}, false
	}
	return p.first, true
}

func inNets(nets []netip.Prefix, a netip.Addr) bool {
	for _, p := range nets {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// problemUntrustedProxy is the problem of the overview while requests through a proxy that is not
// trusted were seen (8.6); it is no problem of a source.
const problemUntrustedProxy problem = "untrusted_proxy"

// problemProxyNamesNoDevice is the problem of the overview while requests from a trusted proxy
// without X-Forwarded-For were seen (8.6): the device is unknown and counts as away from home. A
// proxy that does not set the header, or a list of trusted proxies that contains ordinary devices
// (such as `private`) while devices connect directly.
const problemProxyNamesNoDevice problem = "proxy_names_no_device"
