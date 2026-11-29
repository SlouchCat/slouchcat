package netguard

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Interface is a network interface of the server (in a container: the container's own; in
// network mode "host": the host's). The administration offers it for listening (stage H) and
// the guard reads its addresses as the server's own.
type Interface struct {
	Name string
	// Prefixes are the interface's addresses with the length of their network
	// ("192.168.1.5/24"), IPv4 unmapped.
	Prefixes []netip.Prefix
	// Up, Loopback and Multicast are the interface's flags.
	Up, Loopback, Multicast bool
}

// Interfaces returns the interfaces of the server with their addresses. An interface whose
// addresses cannot be read is returned without them.
func Interfaces() ([]Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]Interface, 0, len(ifs))
	for _, ifc := range ifs {
		i := Interface{Name: ifc.Name, Up: ifc.Flags&net.FlagUp != 0, Loopback: ifc.Flags&net.FlagLoopback != 0,
			Multicast: ifc.Flags&net.FlagMulticast != 0}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				i.Prefixes = append(i.Prefixes, unmapPrefix(p))
			}
		}
		out = append(out, i)
	}
	return out, nil
}

func unmapPrefix(p netip.Prefix) netip.Prefix {
	if p.Addr().Is4In6() && p.Bits() >= 96 {
		return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
	}
	return p
}

// Route tables of the kernel (Gateways) and the flag RTF_GATEWAY of a route.
const (
	routeFile     = "/proc/net/route"
	ipv6RouteFile = "/proc/net/ipv6_route"
	rtfGateway    = 0x2
)

// Gateways returns the gateways of the server's routing tables, IPv4 and IPv6, each once: in a
// bridge network the gateway of the container network, in network mode "host" or an own
// network the household's router (A-6). A table that cannot be read is an error; the gateways
// of the other are still returned.
func Gateways() ([]netip.Addr, error) {
	var out []netip.Addr
	var errs []error
	for _, t := range []struct {
		path  string
		parse func(io.Reader) []netip.Addr
	}{{routeFile, parseRoute}, {ipv6RouteFile, parseIPv6Route}} {
		f, err := os.Open(t.path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, a := range t.parse(f) {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
		_ = f.Close()
	}
	return out, errors.Join(errs...)
}

// parseRoute reads /proc/net/route: Iface, Destination, Gateway, Flags, ... with the addresses
// as hexadecimal numbers in the byte order of the host (little-endian on every platform the
// image is built for).
func parseRoute(r io.Reader) []netip.Addr {
	var out []netip.Addr
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[0] == "Iface" {
			continue
		}
		gw, err1 := strconv.ParseUint(f[2], 16, 32)
		flags, err2 := strconv.ParseUint(f[3], 16, 32)
		if err1 != nil || err2 != nil || gw == 0 || flags&rtfGateway == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(gw))
		if a := netip.AddrFrom4(b); !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// parseIPv6Route reads /proc/net/ipv6_route: destination, its length, source, its length, next
// hop, metric, reference count, use, flags, interface; the addresses as 32 hexadecimal digits.
func parseIPv6Route(r io.Reader) []netip.Addr {
	var out []netip.Addr
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		hop, err1 := hex.DecodeString(f[4])
		flags, err2 := strconv.ParseUint(f[8], 16, 32)
		if err1 != nil || err2 != nil || len(hop) != 16 || flags&rtfGateway == 0 {
			continue
		}
		a := netip.AddrFrom16([16]byte(hop))
		if !a.IsUnspecified() && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
