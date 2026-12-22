package grants

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func local(scheme, addr string, port uint16, path string) Target {
	return Target{Kind: model.LiveGrantLocal, Scheme: scheme, IP: ip(addr), Port: port, Path: path}
}

func exact(t Target) Target { t.Exact = true; return t }

func group(scheme, addr string, port uint16, iface string) Target {
	return Target{Kind: model.LiveGrantMulticast, Scheme: scheme, IP: ip(addr), Port: port, Interface: iface}
}

// fakeLookup resolves names from a table; no test asks a real resolver.
func fakeLookup(table map[string][]string) Lookup {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		addrs, ok := table[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		var out []netip.Addr
		for _, a := range addrs {
			out = append(out, ip(a))
		}
		return out, nil
	}
}

func TestParse(t *testing.T) {
	lookup := fakeLookup(map[string][]string{"tv.lan": {"::ffff:192.168.1.20"}, "tv.example.org": {"203.0.113.7"}})
	ctx := context.Background()
	for _, tc := range []struct {
		entry Entry
		want  []Target
		err   error
	}{
		{Entry{Address: "http://10.0.0.5:8080/a.ts"}, []Target{local("http", "10.0.0.5", 8080, "/a.ts")}, nil},
		{Entry{Address: "https://[::ffff:10.0.0.5]/a.ts?token=x"}, []Target{local("https", "10.0.0.5", 443, "/a.ts")}, nil},
		{Entry{Address: "http://tv.lan/live/index.m3u8", HLS: true},
			[]Target{local("http", "192.168.1.20", 80, "/live/index.m3u8"), local("http", "192.168.1.20", 80, "/live/")}, nil},
		{Entry{Address: "http://192.168.1.20"}, []Target{exact(local("http", "192.168.1.20", 80, "/"))}, nil},
		{Entry{Address: "http://192.168.1.20/tv/"}, []Target{exact(local("http", "192.168.1.20", 80, "/tv/"))}, nil},
		{Entry{Address: "http://tv.example.org/a.ts"}, nil, nil}, // public: no grant needed
		{Entry{Address: "http://203.0.113.7/a.ts"}, nil, nil},
		{Entry{Address: "udp://@239.192.0.1:5000", Interface: "eth0"}, []Target{group("udp", "239.192.0.1", 5000, "eth0")}, nil},
		{Entry{Address: "rtp://198.51.100.9@232.0.10.234:10000"},
			[]Target{{Kind: model.LiveGrantMulticast, Scheme: "rtp", IP: ip("232.0.10.234"), Port: 10000, SourceIP: ip("198.51.100.9")}}, nil},
		{Entry{Address: "udp://239.192.0.1"}, nil, ErrInvalid},           // no port
		{Entry{Address: "udp://tv.lan:5000"}, nil, ErrInvalid},           // a group is an address
		{Entry{Address: "udp://x@239.192.0.1:5000"}, nil, ErrInvalid},    // source is no address
		{Entry{Address: "file:///etc/passwd"}, nil, ErrInvalid},          // K31-S-02
		{Entry{Address: "gopher://10.0.0.5:70/1"}, nil, ErrInvalid},      // K31-S-02
		{Entry{Address: "http://10.0.0.5:0/a.ts"}, nil, ErrInvalid},      // port 0
		{Entry{Address: "http://unknown.lan/a.ts"}, nil, errors.New("")}, // lookup fails
	} {
		got, err := Parse(ctx, lookup, tc.entry)
		switch {
		case tc.err == nil && err != nil, tc.err != nil && err == nil:
			t.Errorf("%s: err %v, want %v", tc.entry.Address, err, tc.err)
		case tc.err != nil && tc.err.Error() != "" && !errors.Is(err, tc.err):
			t.Errorf("%s: err %v, want %v", tc.entry.Address, err, tc.err)
		case !slices.Equal(got, tc.want):
			t.Errorf("%s: %+v, want %+v", tc.entry.Address, got, tc.want)
		}
	}
}

// TestExact: the grant of an address that ends in "/" opens nothing below it; the folder covers it, not
// the other way round, and both needed are one target.
func TestExact(t *testing.T) {
	address, folder := exact(local("http", "10.0.0.5", 80, "/tv/")), local("http", "10.0.0.5", 80, "/tv/")
	for _, tc := range []struct {
		granted Target
		path    string
		want    Verdict
	}{{address, "/tv/", Allowed}, {address, "/tv/a.ts", Missing}, {folder, "/tv/", Allowed}, {folder, "/tv/a.ts", Allowed}} {
		if got := NewSet([]Target{tc.granted}).Match("http", ip("10.0.0.5"), 80, tc.path); got != tc.want {
			t.Errorf("%+v, %s: %v, want %v", tc.granted, tc.path, got, tc.want)
		}
	}
	for _, tc := range []struct {
		needed, own Target
		open        int
	}{{address, address, 0}, {address, folder, 0}, {folder, address, 1}, {folder, folder, 0}} {
		if got := Propose(1, []Target{tc.needed}, []Target{tc.own}, nil); len(got.Open) != tc.open {
			t.Errorf("needs %+v with %+v: %d proposals, want %d", tc.needed, tc.own, len(got.Open), tc.open)
		}
	}
	got := Collect(context.Background(), fakeLookup(nil), []Entry{{Address: "http://10.0.0.5/tv/"}, {Address: "http://10.0.0.5/tv/b.m3u8", HLS: true}})
	if len(got) != 2 || got[0].Path != "/tv/b.m3u8" || got[1].key() != folder {
		t.Errorf("collected %+v", got)
	}
}

func TestCollect(t *testing.T) {
	entries := []Entry{
		{Address: "udp://@239.192.0.1:5000", Interface: "eth0"},
		{Address: "udp://@239.192.0.2:5000", Interface: "eth0"},
		{Address: "udp://@239.192.0.1:5000", Interface: "eth0"}, // second channel on the same group
		{Address: "http://10.0.0.5:8080/a.ts"},
		{Address: "https://203.0.113.5/b.ts"},
		{Address: "not a url"},
	}
	got := Collect(context.Background(), fakeLookup(nil), entries)
	want := []Target{group("udp", "239.192.0.1", 5000, "eth0"), group("udp", "239.192.0.2", 5000, "eth0"), local("http", "10.0.0.5", 8080, "/a.ts")}
	want[0].Channels, want[1].Channels, want[2].Channels = 2, 1, 1
	if !slices.Equal(got, want) {
		t.Errorf("Collect = %+v, want %+v", got, want)
	}
}

// TestCheckForm is the form part of K31-S-08: never grantable targets, the server's own (Docker)
// network and the multicast control ranges are refused; public addresses need no grant.
func TestCheckForm(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16"), netip.MustParsePrefix("fd12:3456::/64")}
	for _, tc := range []struct {
		target Target
		want   error
	}{
		{local("http", "10.0.0.5", 8080, "/a.ts"), nil},
		{local("https", "fd00::5", 443, "/live/"), nil},
		{local("http", "127.0.0.1", 8080, "/a.ts"), ErrNeverGrantable},
		{local("http", "::ffff:127.0.0.1", 8080, "/a.ts"), ErrNeverGrantable},
		{local("http", "169.254.169.254", 80, "/latest/meta-data/"), ErrNeverGrantable},
		{local("http", "::", 80, "/"), ErrNeverGrantable},
		{local("http", "0.0.0.0", 80, "/"), ErrNeverGrantable},
		{local("http", "fe80::1", 80, "/"), ErrNeverGrantable},
		{local("http", "172.18.0.3", 8096, "/"), ErrNeverGrantable},        // Docker network of the server
		{local("http", "::ffff:172.18.0.2", 8095, "/"), ErrNeverGrantable}, // the updater companion
		{local("http", "fd12:3456::7", 80, "/"), ErrNeverGrantable},
		{local("http", "203.0.113.5", 80, "/a.ts"), ErrNotLocal},
		{local("ftp", "10.0.0.5", 21, "/a.ts"), ErrInvalid},
		{local("http", "10.0.0.5", 80, "a.ts"), ErrInvalid},
		{local("http", "239.192.0.1", 80, "/"), ErrInvalid},
		{local("http", "10.0.0.5", 0, "/"), ErrInvalid},
		{group("udp", "239.192.0.1", 5000, "eth0"), nil},
		{group("rtp", "ff05::1:3", 5000, "eth0"), nil},
		{group("udp", "224.0.0.251", 5353, "eth0"), ErrControlRange},
		{group("udp", "239.255.255.250", 1900, "eth0"), ErrControlRange},
		// IPv6 SSDP of site, organisation and global scope (security review K31, finding 8).
		{group("udp", "ff05::c", 1900, "eth0"), ErrControlRange},
		{group("udp", "ff08::c", 1900, "eth0"), ErrControlRange},
		{group("udp", "ff0e::c", 1900, "eth0"), ErrControlRange},
		{group("udp", "ff05::1:c", 5000, "eth0"), nil},
		{group("udp", "ff02::fb", 5353, "eth0"), ErrControlRange},
		{group("udp", "239.192.0.1", 80, "eth0"), ErrControlRange},
		{group("udp", "10.0.0.5", 5000, "eth0"), ErrInvalid}, // unicast
		{group("http", "239.192.0.1", 5000, "eth0"), ErrInvalid},
		{Target{Kind: "other", Scheme: "udp", IP: ip("239.1.1.1"), Port: 5000}, ErrInvalid},
	} {
		if err := Check(tc.target, own); !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
			t.Errorf("%+v: %v, want %v", tc.target, err, tc.want)
		}
	}
}

func TestOwnNetworks(t *testing.T) {
	nets, err := OwnNetworks()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(nets, func(p netip.Prefix) bool { return p.Contains(ip("127.0.0.1")) }) {
		t.Errorf("own networks %v lack the loopback network", nets)
	}
}

func TestPropose(t *testing.T) {
	g1, g2, g3 := group("udp", "239.192.0.1", 5000, "eth0"), group("udp", "239.192.1.255", 5000, "eth0"), group("udp", "239.192.2.0", 5000, "eth1")
	a, b, c := local("http", "10.0.0.5", 8080, "/a.ts"), local("http", "10.0.0.5", 8080, "/b.ts"), local("http", "10.0.0.9", 80, "/c.ts")
	needed := []Target{g1, g2, g3, a, b, c}
	for i := range needed {
		needed[i].Channels = i + 1
	}
	// The source granted a and refused c; another source granted g2 on eth0, g3 on eth0 (not
	// eth1) and the address b, which is never adopted.
	own := []Target{a, c}
	g3eth0 := g3
	g3eth0.Interface = "eth0"
	p := Propose(7, needed, own, []Target{g2, g3eth0, b})
	if !slices.Equal(p.Adopt, []Target{g2}) {
		t.Errorf("Adopt = %+v, want only %+v", p.Adopt, g2)
	}
	if len(p.Open) != 2 {
		t.Fatalf("Open = %+v, want one proposal per kind", p.Open)
	}
	m, l := p.Open[0], p.Open[1]
	if m.Kind != model.LiveGrantMulticast || m.SourceID != 7 || m.Count != 1+3 || len(m.Items) != 2 || m.Interface != "eth0" ||
		m.Summary != "239.192.0.0/22" || m.Items[1].Target != "239.192.2.0" || m.Items[1].Port != 5000 {
		t.Errorf("multicast proposal %+v", m)
	}
	if l.Kind != model.LiveGrantLocal || l.Count != 5 || len(l.Items) != 1 || l.Summary != "10.0.0.5" ||
		l.Items[0] != (model.LiveGrantTarget{Target: "10.0.0.5", Port: 8080, Scheme: "http", Path: "/b.ts", Channels: 5}) {
		t.Errorf("local proposal %+v", l)
	}
	if got := Propose(7, []Target{a, c}, own, nil); len(got.Open) != 0 || len(got.Adopt) != 0 {
		t.Errorf("all decided: %+v", got)
	}
	ssm := Target{Kind: model.LiveGrantMulticast, Scheme: "rtp", IP: ip("232.0.10.234"), Port: 10000, SourceIP: ip("198.51.100.9"), Channels: 1}
	if got := Propose(1, []Target{ssm}, nil, nil); got.Open[0].Items[0].SourceAddress != "198.51.100.9" {
		t.Errorf("source-specific item %+v", got.Open[0].Items[0])
	}
}

func TestSummary(t *testing.T) {
	for _, tc := range []struct {
		ips  []string
		want string
	}{
		{nil, ""},
		{[]string{"10.0.0.5"}, "10.0.0.5"},
		{[]string{"10.0.0.5", "10.0.0.5"}, "10.0.0.5"},
		{[]string{"239.192.0.0", "239.192.3.255"}, "239.192.0.0/22"},
		{[]string{"192.168.1.10", "192.168.2.10"}, "192.168.0.0/22"},
		{[]string{"fd00::1", "fd00::2"}, "fd00::/126"},
		{[]string{"10.0.0.5", "fd00::1"}, ""},
	} {
		var ts []Target
		for _, s := range tc.ips {
			ts = append(ts, Target{IP: ip(s)})
		}
		if got := Summary(ts); got != tc.want {
			t.Errorf("Summary(%v) = %q, want %q", tc.ips, got, tc.want)
		}
	}
}

// TestMatch is the matching part of K31-S-02: granted is http://10.0.0.5:8080/a.ts; the same
// address with another path, scheme or port is not, and a name resolving elsewhere now is
// «Adresse geändert».
func TestMatch(t *testing.T) {
	s := NewSet([]Target{
		local("http", "10.0.0.5", 8080, "/a.ts"),
		local("http", "::ffff:192.168.1.20", 80, "/live/index.m3u8"),
		local("http", "192.168.1.20", 80, "/live/"),
		group("udp", "239.192.0.1", 5000, "eth0"),
	})
	for _, tc := range []struct {
		scheme, addr string
		port         uint16
		path         string
		want         Verdict
	}{
		{"http", "10.0.0.5", 8080, "/a.ts", Allowed},
		{"http", "::ffff:10.0.0.5", 8080, "/a.ts", Allowed},
		{"http", "10.0.0.5", 8080, "/cgi/x", Missing},
		{"http", "10.0.0.5", 8080, "/a.ts/", Missing},
		{"https", "10.0.0.5", 8080, "/a.ts", Missing},
		{"http", "10.0.0.5", 8081, "/a.ts", Missing},
		{"http", "10.0.0.6", 8080, "/a.ts", AddressChanged},
		{"http", "192.168.1.20", 80, "/live/index.m3u8", Allowed},
		{"http", "192.168.1.20", 80, "/live/seg-001.ts", Allowed},
		{"http", "192.168.1.20", 80, "/live/sub/seg.ts", Missing},
		{"http", "192.168.1.20", 80, "/live/../cgi/x", Missing},
		{"http", "192.168.1.20", 80, "/live/..", Missing},
		{"http", "192.168.1.20", 80, "/live/", Allowed},
		{"http", "192.168.1.20", 80, "/other/seg.ts", Missing},
		{"http", "239.192.0.1", 5000, "/", Missing}, // a multicast grant opens no HTTP target
	} {
		if got := s.Match(tc.scheme, ip(tc.addr), tc.port, tc.path); got != tc.want {
			t.Errorf("%s://%s:%d%s = %v, want %v", tc.scheme, tc.addr, tc.port, tc.path, got, tc.want)
		}
	}
	if !s.HasLocal() || NewSet([]Target{group("udp", "239.192.0.1", 5000, "eth0")}).HasLocal() {
		t.Error("HasLocal")
	}
	if !s.Multicast(group("udp", "::ffff:239.192.0.1", 5000, "eth0")) {
		t.Error("granted group refused")
	}
	for _, g := range []Target{group("udp", "239.192.0.1", 5000, "eth1"), group("udp", "239.192.0.1", 5001, "eth0"),
		group("rtp", "239.192.0.1", 5000, "eth0"), group("udp", "239.192.0.2", 5000, "eth0")} {
		if s.Multicast(g) {
			t.Errorf("group %+v allowed", g)
		}
	}
}

// TestControl: the dial guard of a source allows a local connection only for a request whose
// scheme and path are granted, never without a request, never a never grantable address, and
// public addresses always.
func TestControl(t *testing.T) {
	s := NewSet([]Target{local("http", "10.0.0.5", 8080, "/a.ts"), local("http", "127.0.0.1", 8080, "/a.ts")})
	control := s.Control(nil)
	req := func(raw string) context.Context {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return WithRequest(context.Background(), u)
	}
	for _, tc := range []struct {
		ctx     context.Context
		address string
		ok      bool
		why     error
	}{
		{req("http://10.0.0.5:8080/a.ts"), "10.0.0.5:8080", true, nil},
		{req("http://tv.lan:8080/a.ts"), "10.0.0.5:8080", true, nil}, // resolved name, granted address
		{req("http://10.0.0.5:8080/cgi/x"), "10.0.0.5:8080", false, ErrGrantMissing},
		{req("http://tv.lan:8080/a.ts"), "10.0.0.6:8080", false, ErrAddressChanged},
		{context.Background(), "10.0.0.5:8080", false, ErrGrantMissing},
		{req("http://127.0.0.1:8080/a.ts"), "127.0.0.1:8080", false, nil}, // granted, but never grantable
		{req("http://tv.example.org/a.ts"), "203.0.113.5:80", true, nil},
	} {
		err := control(tc.ctx, "tcp", tc.address, nil)
		if tc.ok != (err == nil) || err != nil && !errors.Is(err, netguard.ErrRefused) {
			t.Errorf("%s: %v, want allowed %v", tc.address, err, tc.ok)
		}
		for _, e := range []error{ErrGrantMissing, ErrAddressChanged} {
			if errors.Is(err, e) != errors.Is(tc.why, e) {
				t.Errorf("%s: %v, want %v", tc.address, err, tc.why)
			}
		}
	}
}

// TestControlHome is plan B.7: a global IPv6 address in a prefix of the home network the companion
// reports is local, so it needs a grant like a private address; other global addresses pass.
func TestControlHome(t *testing.T) {
	home := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/48")}
	granted := local("http", "2001:db8:1::5", 80, "/a.ts")
	s := NewSet([]Target{granted})
	control := s.Control(func() []netip.Prefix { return home })
	u, _ := url.Parse("http://[2001:db8:1::5]/a.ts")
	other, _ := url.Parse("http://[2001:db8:1::5]/cgi")
	if err := control(WithRequest(context.Background(), u), "tcp", "[2001:db8:1::5]:80", nil); err != nil {
		t.Fatalf("granted: %v", err)
	}
	if err := control(WithRequest(context.Background(), other), "tcp", "[2001:db8:1::5]:80", nil); !errors.Is(err, ErrGrantMissing) {
		t.Fatalf("other path: %v", err)
	}
	if err := control(WithRequest(context.Background(), u), "tcp", "[2001:db8:2::5]:80", nil); err != nil {
		t.Fatalf("outside the home network: %v", err)
	}
	if err := Check(granted, nil, home...); err != nil {
		t.Fatalf("Check with home: %v", err)
	}
	if err := Check(granted, nil); !errors.Is(err, ErrNotLocal) {
		t.Fatalf("Check without home: %v", err)
	}
	ts, err := Parse(context.Background(), nil, Entry{Address: "http://[2001:db8:1::7]/b.ts"}, home...)
	if err != nil || len(ts) != 1 {
		t.Fatalf("Parse with home: %v %+v", err, ts)
	}
}

// TestMulticastInterface: the interface of a group comes from its grant, whatever the address says.
func TestMulticastInterface(t *testing.T) {
	g := Target{Kind: model.LiveGrantMulticast, Scheme: "udp", IP: netip.MustParseAddr("239.1.1.1"), Port: 5000, Interface: "eth0.20"}
	s := NewSet([]Target{g})
	q := g
	q.Interface = ""
	if iface, ok := s.MulticastInterface(q); !ok || iface != "eth0.20" {
		t.Fatalf("got %q %v", iface, ok)
	}
	q.Port = 5001
	if _, ok := s.MulticastInterface(q); ok {
		t.Fatal("another port matched")
	}
}

type recorder struct{ urls []*url.URL }

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := req.Context().Value(targetKey{}).(*url.URL)
	r.urls = append(r.urls, u)
	return nil, errors.New("recorded")
}

// Transport puts the URL of each request, also of a redirect, on the context the dial sees.
func TestTransport(t *testing.T) {
	rec := &recorder{}
	tr := Transport{Base: rec}
	for _, raw := range []string{"http://10.0.0.5:8080/a.ts", "http://10.0.0.5:8080/cgi/x"} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = tr.RoundTrip(req) //nolint:bodyclose // the recorder returns no response
	}
	if len(rec.urls) != 2 || rec.urls[0].Path != "/a.ts" || rec.urls[1].Path != "/cgi/x" {
		t.Errorf("urls on the context: %v", rec.urls)
	}
}

// TestPathMatches: a folder grant lets through only a file directly inside it. A rest that another
// server could read as a dot segment (a backslash, a segment that starts with "..", such as the
// decoded "/live/%2e%2e%5cadmin" or "/live/..;") is refused; its neighbours stay allowed.
func TestPathMatches(t *testing.T) {
	for _, tc := range []struct {
		grant, path string
		want        bool
	}{
		{"/live/index.m3u8", "/live/index.m3u8", true},
		{"/live/", "/live/", true},
		{"/live/", "/live/seg-1.ts", true},
		{"/live/", "/live/a..b.ts", true},
		{"/live/", "/live/.hidden", true},
		{"/live/", "/live/a;b.ts", true},
		{"/live/", "/live/sub/seg.ts", false},
		{"/live/", "/live/.", false},
		{"/live/", "/live/..", false},
		{"/live/", `/live/..\admin`, false}, // /live/%2e%2e%5cadmin decoded
		{"/live/", "/live/..;", false},
		{"/live/", "/live/..;/admin", false},
		{"/live/", "/live/...", false},
		{"/live/", `/live/seg\1.ts`, false},
		{"/live/", "/other/seg.ts", false},
		{"/live/index.m3u8", "/live/index.m3u8x", false},
	} {
		if got := pathMatches(tc.grant, tc.path); got != tc.want {
			t.Errorf("pathMatches(%q, %q) = %v, want %v", tc.grant, tc.path, got, tc.want)
		}
	}
}
