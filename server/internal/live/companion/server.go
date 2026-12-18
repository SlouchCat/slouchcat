package companion

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Joiner opens a UDP socket bound to the group and port, joins the group on the interface and
// returns the socket as a file the companion hands on and then closes.
type Joiner func(j Join) (*os.File, error)

// Config configures the companion.
type Config struct {
	// Interfaces are the interfaces the companion allows (SLOUCHCAT_MULTICAST_INTERFACES); empty
	// = the one with the default route.
	Interfaces []string
	// RouteFiles are the routing tables read for the default route; empty = /proc/net/route and
	// /proc/net/ipv6_route.
	RouteFiles []string
}

// Companion serves the requests of the server.
type Companion struct {
	allowed []string // allowed interface names; allowed[0] is the default
	uid     int      // the user ID a peer must have
	join    Joiner
	now     func() time.Time
	// prefixes returns the global IPv6 prefixes of an interface.
	prefixes func(name string) ([]netip.Prefix, error)

	mu    sync.Mutex
	joins []time.Time // times of the joins of the last minute
}

// New returns the companion with its allowed interfaces: those of cfg, each of which must exist,
// or else the interface with the default route.
func New(cfg Config) (*Companion, error) {
	allowed := slices.DeleteFunc(slices.Clone(cfg.Interfaces), func(s string) bool { return strings.TrimSpace(s) == "" })
	for i, name := range allowed {
		allowed[i] = strings.TrimSpace(name)
		if _, err := net.InterfaceByName(allowed[i]); err != nil {
			return nil, fmt.Errorf("interface %q: %w", allowed[i], err)
		}
	}
	if len(allowed) == 0 {
		files := cfg.RouteFiles
		if len(files) == 0 {
			files = []string{"/proc/net/route", "/proc/net/ipv6_route"}
		}
		name, err := defaultRouteInterface(files)
		if err != nil {
			return nil, err
		}
		allowed = []string{name}
	}
	return &Companion{allowed: allowed, uid: os.Getuid(), join: joinGroup, now: time.Now, prefixes: globalIPv6Prefixes}, nil
}

// Listen removes a stale socket at path, listens there and makes the socket readable and
// writable by its owner only (mode 0600). The folder of the socket is the bind mount shared with
// the server, owned by the server's user.
func Listen(path string) (*net.UnixListener, error) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSocket != 0 {
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("remove stale socket: %w", err)
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("socket mode: %w", err)
	}
	return ln, nil
}

// Serve answers the connections of ln until ctx ends; then it closes ln.
func (c *Companion) Serve(ctx context.Context, ln *net.UnixListener) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			continue
		}
		wg.Go(func() { c.ServeConn(conn) })
	}
}

// requestTimeout bounds one connection: a request line and the answer.
const requestTimeout = 5 * time.Second

// ServeConn answers the one request of conn and closes it.
func (c *Companion) ServeConn(conn *net.UnixConn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(requestTimeout))
	if !c.peerAllowed(conn) {
		_ = writeAnswer(conn, answer{Error: CodePeer}, nil)
		return
	}
	line, err := bufio.NewReaderSize(conn, maxLine).ReadSlice('\n')
	if err != nil {
		_ = writeAnswer(conn, answer{Error: CodeBadRequest}, nil)
		return
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		_ = writeAnswer(conn, answer{Error: CodeBadRequest}, nil)
		return
	}
	switch req.Op {
	case opInterfaces:
		_ = writeAnswer(conn, answer{Interfaces: c.interfaces()}, nil)
	case opJoin:
		f, code := c.handleJoin(req)
		if f != nil {
			defer func() { _ = f.Close() }()
		}
		_ = writeAnswer(conn, answer{Error: code}, f)
	default:
		_ = writeAnswer(conn, answer{Error: CodeBadRequest}, nil)
	}
}

// peerAllowed checks the user ID of the peer (SO_PEERCRED): only the server's own user.
func (c *Companion) peerAllowed(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || credErr != nil {
		return false
	}
	return int(cred.Uid) == c.uid
}

// handleJoin checks and makes one join; the file is the joined socket when the code is "".
func (c *Companion) handleJoin(req request) (*os.File, string) {
	j, ok := parseJoin(req)
	if !ok {
		return nil, CodeBadRequest
	}
	if code := checkJoin(j); code != "" {
		return nil, code
	}
	if j.Interface == "" {
		j.Interface = c.allowed[0]
	}
	if !slices.Contains(c.allowed, j.Interface) {
		return nil, CodeInterface
	}
	if !c.takeJoin() {
		return nil, CodeRate
	}
	f, err := c.join(j)
	if err != nil {
		return nil, CodeJoinFailed
	}
	return f, ""
}

// takeJoin counts a join against MaxJoinsPerMinute; false when the minute is full.
func (c *Companion) takeJoin() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.joins = slices.DeleteFunc(c.joins, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	if len(c.joins) >= MaxJoinsPerMinute {
		return false
	}
	c.joins = append(c.joins, now)
	return true
}

// interfaces lists the allowed interfaces with their global IPv6 prefixes; an interface whose
// addresses cannot be read is listed without prefixes.
func (c *Companion) interfaces() []Interface {
	out := make([]Interface, 0, len(c.allowed))
	for i, name := range c.allowed {
		p, _ := c.prefixes(name)
		out = append(out, Interface{Name: name, Default: i == 0, Prefixes: p})
	}
	return out
}

// writeAnswer writes a as one line, with f attached as SCM_RIGHTS when it is not nil.
func writeAnswer(conn *net.UnixConn, a answer, f *os.File) error {
	b, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("encode answer: %w", err)
	}
	b = append(b, '\n')
	var oob []byte
	if f != nil {
		oob = unix.UnixRights(int(f.Fd()))
	}
	if _, _, err := conn.WriteMsgUnix(b, oob, nil); err != nil {
		return fmt.Errorf("write answer: %w", err)
	}
	return nil
}

// globalIPv6Prefixes returns the global IPv6 prefixes of the interface name (no unique-local,
// link-local or IPv4 addresses).
func globalIPv6Prefixes(name string) ([]netip.Prefix, error) {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("interface %q: %w", name, err)
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil, fmt.Errorf("addresses of %q: %w", name, err)
	}
	var out []netip.Prefix
	for _, a := range addrs {
		if p, ok := globalIPv6(a); ok && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// globalIPv6 returns the masked prefix of a when it is a global IPv6 unicast address.
func globalIPv6(a net.Addr) (netip.Prefix, bool) {
	n, ok := a.(*net.IPNet)
	if !ok {
		return netip.Prefix{}, false
	}
	ip, ok := netip.AddrFromSlice(n.IP)
	if !ok || !ip.Is6() || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return netip.Prefix{}, false
	}
	bits, _ := n.Mask.Size()
	p, err := ip.Prefix(bits)
	return p, err == nil
}

// defaultRouteInterface returns the interface of the first default route in the routing tables
// of /proc (IPv4 first: destination and mask 0; then IPv6: destination :: with length 0).
func defaultRouteInterface(files []string) (string, error) {
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // G304: the fixed routing tables of /proc
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			switch {
			case len(f) >= 8 && f[1] == "00000000" && f[7] == "00000000" && f[0] != "Iface":
				return f[0], nil // /proc/net/route: Iface Destination Gateway Flags RefCnt Use Metric Mask
			case len(f) == 10 && f[0] == strings.Repeat("0", 32) && f[1] == "00" && f[9] != "lo":
				return f[9], nil // /proc/net/ipv6_route: dest len src len next metric ref use flags iface
			}
		}
	}
	return "", errors.New("no interface with a default route; set SLOUCHCAT_MULTICAST_INTERFACES")
}
