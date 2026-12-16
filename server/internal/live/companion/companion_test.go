package companion

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fakeJoiner stands in for the kernel join (plan B.9: no test joins a real group): it opens a UDP
// socket on 127.0.0.1 and remembers the joins and the address of each socket.
type fakeJoiner struct {
	mu    sync.Mutex
	joins []Join
	addrs []netip.AddrPort
}

func (f *fakeJoiner) join(j Join) (*os.File, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	file, err := conn.File()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.joins = append(f.joins, j)
	f.addrs = append(f.addrs, conn.LocalAddr().(*net.UDPAddr).AddrPort())
	return file, nil
}

func (f *fakeJoiner) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.joins) }

// first returns the first join and the address of its socket. The joiner runs in the goroutine
// that serves the connection, so the test reads its record under the lock.
func (f *fakeJoiner) first() (Join, netip.AddrPort) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.joins[0], f.addrs[0]
}

func newTestCompanion(t *testing.T) (*Companion, *fakeJoiner) {
	t.Helper()
	fj := &fakeJoiner{}
	c := &Companion{allowed: []string{"eth0", "eth1"}, uid: os.Getuid(), join: fj.join, now: time.Now,
		prefixes: func(name string) ([]netip.Prefix, error) {
			if name == "eth0" {
				return []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64")}, nil
			}
			return nil, errors.New("no addresses")
		}}
	return c, fj
}

// pairClient connects a client to c over a socketpair: every request gets a fresh pair whose
// other end c serves.
func pairClient(t *testing.T, c *Companion) *Client {
	t.Helper()
	return &Client{dial: func(context.Context) (*net.UnixConn, error) {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		conn := func(fd int) *net.UnixConn {
			f := os.NewFile(uintptr(fd), "pair")
			defer func() { _ = f.Close() }()
			fc, err := net.FileConn(f)
			if err != nil {
				t.Fatal(err)
			}
			return fc.(*net.UnixConn)
		}
		server, client := conn(fds[0]), conn(fds[1])
		go c.ServeConn(server)
		return client, nil
	}}
}

func j(group string, port uint16, iface string) Join {
	return Join{Group: netip.MustParseAddr(group), Port: port, Interface: iface}
}

// TestCompanionRefuses is the companion part of K31-S-08: unicast, mDNS, SSDP, link-local IPv6
// groups, ports below 1024 and foreign interfaces are refused, and the joiner is never asked.
func TestCompanionRefuses(t *testing.T) {
	c, fj := newTestCompanion(t)
	client := pairClient(t, c)
	ssm := j("232.0.10.234", 10000, "eth0")
	for _, tc := range []struct {
		join Join
		code string
	}{
		{j("10.0.0.5", 5000, "eth0"), CodeNotMulticast},
		{j("203.0.113.5", 5000, "eth0"), CodeNotMulticast},
		{j("::ffff:239.192.0.1", 5000, "eth0"), CodeNotMulticast},
		{j("224.0.0.251", 5353, "eth0"), CodeControlRange},
		{j("224.0.0.1", 5000, "eth0"), CodeControlRange},
		{j("239.255.255.250", 1900, "eth0"), CodeControlRange},
		// IPv6 SSDP of site, organisation and global scope (security review K31, finding 8).
		{j("ff05::c", 1900, "eth0"), CodeControlRange},
		{j("ff08::c", 1900, "eth0"), CodeControlRange},
		{j("ff0e::c", 1900, "eth0"), CodeControlRange},
		{j("ff02::fb", 5353, "eth0"), CodeControlRange},
		{j("ff01::1", 5000, "eth0"), CodeControlRange},
		{j("239.192.0.1", 80, "eth0"), CodePort},
		{j("239.192.0.1", 1023, "eth0"), CodePort},
		{j("239.192.0.1", 5000, "eth9"), CodeInterface},
		{j("239.192.0.1", 5000, "lo"), CodeInterface},
		{Join{Group: ssm.Group, Port: ssm.Port, Interface: "eth0", Source: netip.MustParseAddr("239.1.1.1")}, CodeSource},
		{Join{Group: ssm.Group, Port: ssm.Port, Interface: "eth0", Source: netip.MustParseAddr("2001:db8::1")}, CodeSource},
		{Join{Group: ssm.Group, Port: ssm.Port, Interface: "eth0", Source: netip.MustParseAddr("127.0.0.1")}, CodeSource},
	} {
		f, err := client.Join(context.Background(), tc.join)
		var re *RefusedError
		if !errors.As(err, &re) || re.Code != tc.code {
			t.Errorf("%+v: %v, want refused %s", tc.join, err, tc.code)
		}
		if f != nil {
			_ = f.Close()
			t.Errorf("%+v: a socket came with the refusal", tc.join)
		}
	}
	if n := fj.count(); n != 0 {
		t.Errorf("joiner asked %d times", n)
	}
}

// TestCompanionHandsSocket: the joined socket reaches the client over SCM_RIGHTS, and datagrams
// sent to it are read in the client's process; the companion keeps no copy.
func TestCompanionHandsSocket(t *testing.T) {
	c, fj := newTestCompanion(t)
	client := pairClient(t, c)
	want := Join{Group: netip.MustParseAddr("232.0.10.234"), Source: netip.MustParseAddr("198.51.100.9"), Port: 10000}
	f, err := client.Join(context.Background(), want)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.FilePacketConn(f)
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	want.Interface = "eth0" // the default
	joined, addr := fj.first()
	if joined != want {
		t.Errorf("joined %+v, want %+v", joined, want)
	}
	sender, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(addr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sender.Close() }()
	if _, err := sender.Write([]byte("datagram")); err != nil {
		t.Fatal(err)
	}
	_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 64)
	n, _, err := pc.ReadFrom(buf)
	if err != nil || string(buf[:n]) != "datagram" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	// The second interface is allowed as well.
	f2, err := client.Join(context.Background(), j("ff05::1:3", 5000, "eth1"))
	if err != nil {
		t.Fatal(err)
	}
	_ = f2.Close()
}

// TestClientReadsEarlyRefusal: the companion answered and closed before the client wrote its
// request (as for a foreign peer); the write fails with a broken pipe, and the client still
// returns the refusal.
func TestClientReadsEarlyRefusal(t *testing.T) {
	client := &Client{dial: func(context.Context) (*net.UnixConn, error) {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		server := os.NewFile(uintptr(fds[0]), "server")
		if _, err := server.WriteString(`{"error":"` + CodePeer + `"}` + "\n"); err != nil {
			t.Fatal(err)
		}
		_ = server.Close()
		f := os.NewFile(uintptr(fds[1]), "client")
		defer func() { _ = f.Close() }()
		fc, err := net.FileConn(f)
		if err != nil {
			return nil, err
		}
		return fc.(*net.UnixConn), nil
	}}
	_, err := client.Join(context.Background(), j("239.192.0.1", 5000, "eth0"))
	var re *RefusedError
	if !errors.As(err, &re) || re.Code != CodePeer {
		t.Fatalf("Join = %v, want refused peer", err)
	}
}

// A peer with another user ID is refused before its request is read.
func TestCompanionForeignUID(t *testing.T) {
	c, fj := newTestCompanion(t)
	c.uid = os.Getuid() + 1
	client := pairClient(t, c)
	_, err := client.Join(context.Background(), j("239.192.0.1", 5000, "eth0"))
	var re *RefusedError
	if !errors.As(err, &re) || re.Code != CodePeer {
		t.Fatalf("Join = %v, want refused peer", err)
	}
	if _, err := client.Interfaces(context.Background()); !errors.As(err, &re) || re.Code != CodePeer {
		t.Fatalf("Interfaces = %v, want refused peer", err)
	}
	if fj.count() != 0 {
		t.Error("joiner asked for a foreign peer")
	}
}

func TestCompanionRateLimit(t *testing.T) {
	c, fj := newTestCompanion(t)
	// The companion reads the clock in the goroutine that serves the connection.
	var clock sync.Mutex
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { clock.Lock(); defer clock.Unlock(); return now }
	advance := func(d time.Duration) { clock.Lock(); defer clock.Unlock(); now = now.Add(d) }
	client := pairClient(t, c)
	join := func() error {
		f, err := client.Join(context.Background(), j("239.192.0.1", 5000, "eth0"))
		if f != nil {
			_ = f.Close()
		}
		return err
	}
	for i := range MaxJoinsPerMinute {
		if err := join(); err != nil {
			t.Fatalf("join %d: %v", i, err)
		}
		advance(500 * time.Millisecond)
	}
	var re *RefusedError
	if err := join(); !errors.As(err, &re) || re.Code != CodeRate {
		t.Fatalf("join 61: %v, want refused rate", err)
	}
	advance(31 * time.Second) // the first join is a minute old
	if err := join(); err != nil {
		t.Fatalf("join after a minute: %v", err)
	}
	if fj.count() != MaxJoinsPerMinute+1 {
		t.Errorf("joiner asked %d times", fj.count())
	}
}

func TestCompanionInterfaces(t *testing.T) {
	c, _ := newTestCompanion(t)
	got, err := pairClient(t, c).Interfaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Interface{{Name: "eth0", Default: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64")}}, {Name: "eth1"}}
	if len(got) != 2 || got[0].Name != want[0].Name || !got[0].Default || !slices.Equal(got[0].Prefixes, want[0].Prefixes) ||
		got[1].Name != "eth1" || got[1].Default || got[1].Prefixes != nil {
		t.Errorf("Interfaces = %+v, want %+v", got, want)
	}
}

func TestCompanionBadRequest(t *testing.T) {
	c, _ := newTestCompanion(t)
	client := pairClient(t, c)
	for _, req := range []request{{Op: "other"}, {Op: opJoin, Group: "x", Port: 5000}, {Op: opJoin, Group: "239.1.1.1", Port: 70000},
		{Op: opJoin, Group: "239.1.1.1", Port: 5000, Source: "x"}} {
		a, f, err := client.do(context.Background(), req)
		if f != nil {
			_ = f.Close()
		}
		if err != nil || a.Error != CodeBadRequest {
			t.Errorf("%+v: %+v, %v", req, a, err)
		}
	}
}

func TestClientMissing(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewClient(filepath.Join(dir, "none.sock")).Interfaces(context.Background()); !errors.Is(err, ErrMissing) {
		t.Errorf("no socket: %v, want ErrMissing", err)
	}
	path := filepath.Join(dir, "stale.sock")
	ln, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	_ = ln.Close()
	if _, err := NewClient(path).Join(context.Background(), j("239.192.0.1", 5000, "eth0")); !errors.Is(err, ErrMissing) {
		t.Errorf("stale socket: %v, want ErrMissing", err)
	}
}

// Listen replaces a stale socket and leaves the new one to its owner (0600); Serve answers on it
// until its context ends.
func TestListenAndServe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multicast.sock")
	for range 2 {
		ln, err := Listen(path)
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("socket mode %v, %v", fi.Mode(), err)
		}
		c, _ := newTestCompanion(t)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- c.Serve(ctx, ln) }()
		if _, err := NewClient(path).Interfaces(context.Background()); err != nil {
			t.Fatal(err)
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("Serve = %v", err)
		}
	}
}

func TestDefaultRouteInterface(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	v4 := write("route", "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"+
		"eth1\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"+
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n")
	v6 := write("ipv6_route", "00000000000000000000000000000001 80 00000000000000000000000000000000 00 00000000000000000000000000000000 00000000 00000001 00000000 00200001       lo\n"+
		"00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00450003     eth2\n")
	empty := write("empty", "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\n")
	for _, tc := range []struct {
		files []string
		want  string
	}{
		{[]string{v4, v6}, "eth0"},
		{[]string{empty, v6}, "eth2"},
		{[]string{filepath.Join(dir, "missing"), v6}, "eth2"},
		{[]string{empty}, ""},
	} {
		got, err := defaultRouteInterface(tc.files)
		if got != tc.want || (tc.want == "") != (err != nil) {
			t.Errorf("%v: %q, %v, want %q", tc.files, got, err, tc.want)
		}
	}
}

func TestNewConfig(t *testing.T) {
	c, err := New(Config{Interfaces: []string{" lo ", ""}})
	if err != nil || !slices.Equal(c.allowed, []string{"lo"}) {
		t.Fatalf("New = %+v, %v", c, err)
	}
	if _, err := New(Config{Interfaces: []string{"no-such-if0"}}); err == nil {
		t.Error("unknown interface accepted")
	}
	if _, err := New(Config{RouteFiles: []string{filepath.Join(t.TempDir(), "none")}}); err == nil {
		t.Error("no default route accepted")
	}
}

func TestGlobalIPv6(t *testing.T) {
	for cidr, want := range map[string]string{
		"2001:db8:1::5/64": "2001:db8:1::/64", "2a02:168:4::1/56": "2a02:168:4::/56",
		"fd00::5/64": "", "fe80::1/64": "", "192.168.1.5/24": "", "::1/128": "",
	} {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		p, ok := globalIPv6(n)
		if got := map[bool]string{true: p.String()}[ok]; got != want {
			t.Errorf("%s: %q, want %q", cidr, got, want)
		}
	}
}
