package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/ingest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// netHarness is a catalogue with injected gateways, hostnames and interfaces, a clock and a log
// that the tests read; admin is the account of an administrator.
type netHarness struct {
	*harness
	gws   []netip.Addr
	names map[string][]netip.Addr
	ifs   []netguard.Interface
	now   time.Time
	log   *syncBuffer
	admin int64
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func newNetHarness(t *testing.T, opts ...func(*harness, *Options)) *netHarness {
	t.Helper()
	n := &netHarness{gws: []netip.Addr{netip.MustParseAddr("192.168.1.1")}, now: time.UnixMilli(1_900_000_000_000), log: &syncBuffer{},
		names: map[string][]netip.Addr{
			"tvheadend.home.invalid": {netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("127.0.0.1")},
		},
		ifs: []netguard.Interface{{Name: "eth-test", Up: true, Multicast: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("172.31.255.2/30")}},
			{Name: "lo", Up: true, Loopback: true, Prefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}}},
	}
	var mu sync.Mutex
	all := append([]func(*harness, *Options){func(_ *harness, o *Options) {
		o.Gateways = func() ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			return append([]netip.Addr(nil), n.gws...), nil
		}
		o.LookupHost = func(_ context.Context, host string) ([]netip.Addr, error) {
			if a, ok := n.names[host]; ok {
				return a, nil
			}
			return nil, errors.New("no such host")
		}
		o.Interfaces = func() ([]netguard.Interface, error) { return n.ifs, nil }
		o.Now = func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return n.now
		}
		o.Logger = slog.New(slog.NewJSONHandler(n.log, nil))
	}}, opts...)
	n.harness = newHarness(t, all...)
	n.admin = 7
	n.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (?, 'admin@example.invalid', 'x', 'admin', 0, 0)`, n.admin)
	n.exec(`INSERT INTO accounts (id, email, password_hash, role, created_at, updated_at) VALUES (8, 'other@example.invalid', 'x', 'admin', 0, 0)`)
	return n
}

func (n *netHarness) advance(d time.Duration) { n.now = n.now.Add(d) }

// resolve resolves a tcp target for a new source, resolveFor one of the protocol for the source
// src (0: a new one).
func (n *netHarness) resolve(host string, prefix *int, from int, to *int) (model.LiveNetTargetResolution, error) {
	return n.resolveFor(0, model.LiveNetProtoTCP, host, prefix, from, to)
}

func (n *netHarness) resolveFor(src int64, proto, host string, prefix *int, from int, to *int) (model.LiveNetTargetResolution, error) {
	return n.svc.Resolve(n.ctx, n.admin, model.LiveNetTargetResolve{SourceID: src, Protocol: proto, Host: host, PrefixLength: prefix,
		PortFrom: from, PortTo: to})
}

// write is the entry of localTargets for candidate c of res.
func write(res model.LiveNetTargetResolution, c int, wide string) model.LiveNetTargetWrite {
	a := res.Addresses[c]
	w := model.LiveNetTargetWrite{Protocol: ptr(res.Protocol), Address: ptr(a.Address), PortFrom: ptr(a.PortFrom),
		ConfirmToken: ptr(res.ConfirmToken)}
	if a.PrefixLength != 32 && a.PrefixLength != 128 {
		w.PrefixLength = ptr(a.PrefixLength)
	}
	if a.PortTo != a.PortFrom {
		w.PortTo = ptr(a.PortTo)
	}
	if wide != "" {
		w.WideConfirm = ptr(wide)
	}
	return w
}

func firstCode(err error) string {
	var v *model.ValidationError
	if !errors.As(err, &v) || len(v.Fields) == 0 {
		return fmt.Sprint(err)
	}
	return v.Fields[0].Field + ":" + v.Fields[0].Code
}

// TestResolveNetTarget (AK-L-352 (a)-(g), resolution): one address with one port is a candidate
// without a second confirmation; a network up to /28 or a range up to 16 ports is wide; /24, 20
// ports and /64 are 422; a /28 with the gateway, loopback, link-local, public and the own
// addresses and networks of the server are refused with their reason; a hostname is resolved
// once; 10 calls a minute per administrator.
func TestResolveNetTarget(t *testing.T) {
	n := newNetHarness(t)
	res, err := n.resolve("192.168.1.20", nil, 9981, nil)
	if err != nil || res.Host != "192.168.1.20" || res.Hostname || len(res.Addresses) != 1 || len(res.Refused) != 0 || res.ConfirmToken == "" ||
		!res.ExpiresAt.Equal(n.now.Add(10*time.Minute)) {
		t.Fatalf("(a) %+v %v", res, err)
	}
	if c := res.Addresses[0]; c.Wide || c.AddressCount != 1 || c.PortCount != 1 || c.PrefixLength != 32 || c.PortTo != 9981 {
		t.Errorf("(a) candidate %+v", c)
	}
	res, err = n.resolve("192.168.1.20", ptr(28), 9981, nil)
	if err != nil || len(res.Addresses) != 1 || res.Addresses[0].Address != "192.168.1.16" || !res.Addresses[0].Wide ||
		res.Addresses[0].AddressCount != 16 {
		t.Errorf("(b) %+v %v", res, err)
	}
	if res, err = n.resolve("192.168.1.20", nil, 9981, ptr(9996)); err != nil || !res.Addresses[0].Wide || res.Addresses[0].PortCount != 16 {
		t.Errorf("16 ports %+v %v", res, err)
	}
	n.advance(time.Minute)
	for name, c := range map[string]struct {
		proto  string
		host   string
		prefix *int
		from   int
		to     *int
		want   string
	}{
		"(c) /24":            {"tcp", "192.168.1.0", ptr(24), 9981, nil, "prefixLength:too_wide"},
		"(e) 20 ports":       {"tcp", "192.168.1.20", nil, 9981, ptr(10000), "portTo:too_wide"},
		"(f) container /16":  {"tcp", "172.17.0.0", ptr(16), 9981, nil, "prefixLength:too_wide"},
		"(g) /64":            {"tcp", "fd00:1::", ptr(64), 9981, nil, "prefixLength:too_wide"},
		"ports backwards":    {"tcp", "192.168.1.20", nil, 9981, ptr(9000), "portTo:invalid"},
		"network for a name": {"tcp", "tvheadend.home.invalid", ptr(28), 9981, nil, "prefixLength:invalid"},
		"unknown name":       {"tcp", "nothing.home.invalid", nil, 9981, nil, "host:unresolvable"},
		"numeric host":       {"tcp", "0x7f000001", nil, 9981, nil, "host:invalid"},
		"url":                {"tcp", "http://192.168.1.20/", nil, 9981, nil, "host:invalid"},
		"no protocol":        {"", "192.168.1.20", nil, 9981, nil, "protocol:required"},
		"unknown protocol":   {"rtp", "192.168.1.20", nil, 9981, nil, "protocol:invalid"},
		"udp below 1024":     {"udp", "192.168.1.20", nil, 1023, nil, "portFrom:privileged_port"},
	} {
		if _, err := n.resolveFor(0, c.proto, c.host, c.prefix, c.from, c.to); firstCode(err) != c.want {
			t.Errorf("%s: %s, want %s", name, firstCode(err), c.want)
		}
		n.advance(10 * time.Second) // stay below 10 a minute
	}
	refused := map[string]string{}
	for _, c := range []struct {
		host   string
		prefix *int
	}{
		{"192.168.1.0", ptr(28)}, // (d) the gateway 192.168.1.1
		{"10.1.2.240", ptr(28)},  // .254 in a bridge network (A-6)
		{"127.0.0.1", nil}, {"169.254.169.254", nil}, {"8.8.8.8", nil}, {"0.0.0.1", nil},
		{"fe80::1", nil}, {"::1", nil}, {"224.0.0.5", nil}, // control group
		{"239.1.1.1", nil}, // a group over tcp (S4)
	} {
		res, err := n.resolve(c.host, c.prefix, 9981, nil)
		if err != nil || len(res.Addresses) != 0 || len(res.Refused) != 1 || res.ConfirmToken != "" {
			t.Errorf("%s: %+v %v", c.host, res, err)
			continue
		}
		refused[c.host] = res.Refused[0].Reason
		n.advance(10 * time.Second)
	}
	want := map[string]string{"192.168.1.0": "gateway", "10.1.2.240": "gateway", "127.0.0.1": "loopback", "169.254.169.254": "link_local",
		"8.8.8.8": "public", "0.0.0.1": "unspecified", "fe80::1": "link_local", "::1": "loopback", "224.0.0.5": "multicast",
		"239.1.1.1": "multicast"}
	if fmt.Sprint(refused) != fmt.Sprint(want) {
		t.Errorf("reasons %v, want %v", refused, want)
	}
	// (f) An address of the server's own interfaces (Options.Interfaces) is never a target, and in
	// the bridge network no address of a container network either (S5), the gateway of the
	// container network included; the networks of the interfaces as a whole are covered by the
	// tests of netguard.
	for addr, reason := range map[string]string{"172.31.255.2": "own_address", "172.31.255.1": "own_network"} {
		res, err := n.resolve(addr, nil, 9981, nil)
		if err != nil || len(res.Refused) != 1 || res.Refused[0].Reason != reason {
			t.Errorf("(f) %s: %+v %v, want %s", addr, res, err, reason)
		}
		n.advance(10 * time.Second)
	}
	// The gateway alone, with one port, is a target (04 10.9).
	if res, err := n.resolve("192.168.1.1", nil, 80, nil); err != nil || len(res.Addresses) != 1 {
		t.Errorf("gateway alone: %+v %v", res, err)
	}
	n.advance(time.Minute)
	if res, err := n.resolve("fd00:1::10", ptr(124), 9981, nil); err != nil || len(res.Addresses) != 1 || res.Addresses[0].AddressCount != 16 {
		t.Errorf("(g) /124: %+v %v", res, err)
	}
	if res, err := n.resolveFor(0, model.LiveNetProtoUDP, "239.1.1.1", nil, 5000, nil); err != nil || len(res.Addresses) != 1 ||
		res.Protocol != model.LiveNetProtoUDP {
		t.Errorf("multicast group: %+v %v", res, err)
	}
	res, err = n.resolve("TVHeadend.home.invalid.", nil, 9981, nil)
	if err != nil || res.Host != "tvheadend.home.invalid" || !res.Hostname || len(res.Addresses) != 1 || res.Addresses[0].Address != "192.168.1.20" ||
		len(res.Refused) != 1 || res.Refused[0].Reason != "loopback" {
		t.Errorf("hostname %+v %v", res, err)
	}

	// 10 a minute per administrator, counted per administrator.
	n.advance(time.Minute)
	for i := 0; i < 10; i++ {
		if _, err := n.resolve("192.168.1.20", nil, 9981, nil); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	var tf *model.LiveTooFastError
	if _, err := n.resolve("192.168.1.20", nil, 9981, nil); !errors.As(err, &tf) || tf.RetryAfter <= 0 {
		t.Errorf("11th call: %v", err)
	}
	if _, err := n.svc.Resolve(n.ctx, 8, model.LiveNetTargetResolve{Protocol: model.LiveNetProtoTCP, Host: "192.168.1.20", PortFrom: 9981}); err != nil {
		t.Errorf("another administrator: %v", err)
	}
	n.advance(time.Minute)
	if _, err := n.resolve("192.168.1.20", nil, 9981, nil); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

// TestSaveNetTargets (AK-L-352 save, AK-L-270, SM-41): a target is stored only with the token of
// its resolution, for its administrator, address and ports, within 10 minutes; a network or a
// range only with the counts as second confirmation; Confirmable is asked again; at most 16 per
// source. A change raises the rule revision, ends the receivers and writes the log: a warning
// line and an event with administrator, time, address and port, without password or address of
// the source.
func TestSaveNetTargets(t *testing.T) {
	n := newNetHarness(t)
	var changes []SourceChange
	n.svc.OnSourceChange(func(c SourceChange) { changes = append(changes, c) })
	single, _ := n.resolve("192.168.1.20", nil, 9981, nil)
	wide, _ := n.resolve("192.168.1.16", ptr(28), 9981, nil)
	named, _ := n.resolve("tvheadend.home.invalid", nil, 9982, nil)
	forSource, _ := n.resolveFor(5, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981, nil)
	base := model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Heim"), URL: ptr("https://FAKE-user-9:FAKE-pass-9@list.example.invalid/l.m3u"),
		AdminID: n.admin}
	with := func(list ...model.LiveNetTargetWrite) model.LiveSourceWrite {
		w := base
		w.LocalTargets = &list
		return w
	}
	other := single
	tail := "AA"
	if strings.HasSuffix(other.ConfirmToken, tail) {
		tail = "BB"
	}
	other.ConfirmToken = other.ConfirmToken[:len(other.ConfirmToken)-2] + tail
	for name, c := range map[string]struct {
		w    model.LiveSourceWrite
		want string
	}{
		"no token":         {with(model.LiveNetTargetWrite{Protocol: ptr("tcp"), Address: ptr("192.168.1.20"), PortFrom: ptr(9981)}), "localTargets[0]:required"},
		"no protocol":      {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.Protocol = nil; return w }()), "localTargets[0]:required"},
		"unknown protocol": {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.Protocol = ptr("rtp"); return w }()), "localTargets[0].protocol:invalid"},
		"other protocol":   {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.Protocol = ptr("udp"); return w }()), "localTargets[0].confirmToken:invalid"},
		"id and protocol":  {with(model.LiveNetTargetWrite{ID: ptr(int64(99)), Protocol: ptr("tcp")}), "localTargets[0].id:invalid"},
		"other source":     {with(write(forSource, 0, "")), "localTargets[0].confirmToken:invalid"},
		"forged token":     {with(write(other, 0, "")), "localTargets[0].confirmToken:invalid"},
		"other port":       {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.PortFrom = ptr(9982); return w }()), "localTargets[0].confirmToken:invalid"},
		"other address":    {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.Address = ptr("192.168.1.21"); return w }()), "localTargets[0].confirmToken:invalid"},
		"network as one":   {with(func() model.LiveNetTargetWrite { w := write(wide, 0, ""); w.PrefixLength = nil; return w }()), "localTargets[0].confirmToken:invalid"},
		"no second":        {with(write(wide, 0, "")), "localTargets[0].wideConfirm:required"},
		"wrong second":     {with(write(wide, 0, "14,1")), "localTargets[0].wideConfirm:required"},
		"/24":              {with(func() model.LiveNetTargetWrite { w := write(wide, 0, "256,1"); w.PrefixLength = ptr(24); return w }()), "localTargets[0].prefixLength:too_wide"},
		"20 ports":         {with(func() model.LiveNetTargetWrite { w := write(single, 0, ""); w.PortTo = ptr(10000); return w }()), "localTargets[0].portTo:too_wide"},
		"duplicate":        {with(write(single, 0, ""), write(single, 0, "")), "localTargets[1]:duplicate"},
		"unknown id":       {with(model.LiveNetTargetWrite{ID: ptr(int64(99))}), "localTargets[0].id:not_found"},
		"too many":         {with(make([]model.LiveNetTargetWrite, 17)...), "localTargets:too_many"},
		"another admin":    {func() model.LiveSourceWrite { w := with(write(single, 0, "")); w.AdminID = 8; return w }(), "localTargets[0].confirmToken:invalid"},
		"local address":    {func() model.LiveSourceWrite { w := with(); w.URL = ptr("http://192.168.1.30:9981/l.m3u"); return w }(), "url:local_not_allowed"},
		"listen interface": {func() model.LiveSourceWrite { w := with(); w.ListenInterface = ptr("eth9"); return w }(), "listenInterface:not_found"},
	} {
		if _, err := n.svc.CreateSource(n.ctx, c.w); firstCode(err) != c.want {
			t.Errorf("%s: %s, want %s", name, firstCode(err), c.want)
		}
	}
	if n.count(`SELECT count(*) FROM live_sources`) != 0 || n.count(`SELECT count(*) FROM live_net_targets`) != 0 {
		t.Fatal("a refused write was stored")
	}
	// Loopback is an interface to listen on only in the test build (A-7).
	if _, verr := n.svc.resolveListen("lo", nil); (verr == nil) != listenLoopback {
		t.Errorf("lo: %v with listenLoopback %v", verr, listenLoopback)
	}

	// The gateway appears after the resolution: asked again when saving.
	n.gws = append(n.gws, netip.MustParseAddr("192.168.1.17"))
	if _, err := n.svc.CreateSource(n.ctx, with(write(wide, 0, "16,1"))); firstCode(err) != "localTargets[0]:gateway" {
		t.Errorf("gateway since the resolution: %s", firstCode(err))
	}
	n.gws = n.gws[:1]

	w := with(write(single, 0, ""), write(wide, 0, "16,1"), write(named, 0, ""))
	w.URL = ptr("http://192.168.1.20:9981/playlist.m3u") // the list itself on a fixed target
	w.ListenInterface = ptr("eth-test")
	src, err := n.svc.CreateSource(n.ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(src.LocalTargets) != 3 || src.ListenInterface != "eth-test" {
		t.Fatalf("source %+v", src)
	}
	got := map[string]model.LiveNetTarget{}
	for _, lt := range src.LocalTargets {
		got[fmt.Sprintf("%s/%d:%d-%d", lt.Address, lt.PrefixLength, lt.PortFrom, lt.PortTo)] = lt
		if lt.Protocol != model.LiveNetProtoTCP {
			t.Errorf("protocol of %+v", lt)
		}
	}
	if a := got["192.168.1.20/32:9981-9981"]; a.Wide || a.Hostname != "" || !a.ConfirmedAt.Equal(n.now) {
		t.Errorf("single %+v", a)
	}
	if b := got["192.168.1.16/28:9981-9981"]; !b.Wide {
		t.Errorf("network %+v", b)
	}
	if c := got["192.168.1.20/32:9982-9982"]; c.Hostname != "tvheadend.home.invalid" {
		t.Errorf("hostname %+v", c)
	}
	if n.count(`SELECT count(*) FROM live_net_targets WHERE confirmed_by = ? AND confirmed_at = ?`, n.admin, n.now.UnixMilli()) != 3 ||
		n.count(`SELECT count(*) FROM live_net_targets WHERE wide_confirmed_at IS NOT NULL`) != 1 {
		t.Error("stored rows")
	}
	type ev struct {
		Kind, Detail string
	}
	events := func() []ev {
		var out []ev
		n.rows(`SELECT kind, detail FROM live_stream_events WHERE kind LIKE 'net_target_%' ORDER BY id`, func(v []any) {
			out = append(out, ev{v[0].(string), v[1].(string)})
		})
		return out
	}
	es := events()
	if len(es) != 3 || es[0].Kind != eventNetConfirmed {
		t.Fatalf("events %+v", es)
	}
	var d map[string]any
	_ = json.Unmarshal([]byte(es[1].Detail), &d)
	if d["host"] != "192.168.1.16/28" || d["port"] != float64(9981) || d["protocol"] != "tcp" || d["account_email"] != "admin@example.invalid" || d["account_id"] != float64(n.admin) {
		t.Errorf("event detail %v", d)
	}
	logged := n.log.String()
	if strings.Count(logged, `"msg":"live net target confirmed"`) != 3 || !strings.Contains(logged, `"address":"192.168.1.20"`) ||
		!strings.Contains(logged, `"port":9981`) || !strings.Contains(logged, fmt.Sprintf(`"account_id":%d`, n.admin)) {
		t.Errorf("log %s", logged)
	}
	for _, secret := range []string{"FAKE-user-9", "FAKE-pass-9", "playlist.m3u", "list.example.invalid/l.m3u"} {
		if strings.Contains(logged, secret) || strings.Contains(fmt.Sprint(es), secret) {
			t.Errorf("log carries %s", secret)
		}
	}
	if len(changes) != 0 {
		t.Errorf("a new source ended receivers: %+v", changes)
	}

	// Keep two by id, revoke one, add none: rule revision +1, receivers end, an event revoked.
	keep := []model.LiveNetTargetWrite{{ID: ptr(got["192.168.1.20/32:9981-9981"].ID)}, {ID: ptr(got["192.168.1.16/28:9981-9981"].ID)}}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &keep, AdminID: n.admin}, nil); !isConfirm(err) {
		t.Errorf("without confirm: %v", err)
	}
	rev := n.count(`SELECT rules_rev FROM live_sources WHERE id = ?`, src.ID)
	n.advance(time.Second)
	upd, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &keep, AdminID: n.admin}, ptr(0))
	if err != nil || len(upd.LocalTargets) != 2 {
		t.Fatalf("revoke: %+v %v", upd, err)
	}
	if n.count(`SELECT rules_rev FROM live_sources WHERE id = ?`, src.ID) != rev+1 || len(changes) != 1 || changes[0].RulesRev != int64(rev+1) {
		t.Errorf("rules %d, changes %+v", rev, changes)
	}
	if es = events(); len(es) != 4 || es[3].Kind != eventNetRevoked || !strings.Contains(es[3].Detail, `"port":9982`) {
		t.Errorf("revoked %+v", es)
	}
	// Unchanged list: no new revision.
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &keep, AdminID: n.admin}, nil); err != nil ||
		n.count(`SELECT rules_rev FROM live_sources WHERE id = ?`, src.ID) != rev+1 {
		t.Errorf("unchanged list: %v", err)
	}
	// The token expires after 10 minutes.
	fresh, _ := n.resolveFor(src.ID, model.LiveNetProtoTCP, "192.168.1.40", nil, 9981, nil)
	n.advance(10*time.Minute + time.Second)
	add := append(keep, write(fresh, 0, ""))
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &add, AdminID: n.admin}, ptr(0)); firstCode(err) != "localTargets[2].confirmToken:invalid" {
		t.Errorf("expired token: %s", firstCode(err))
	}
	// The listening interface is a rule too.
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{ListenInterface: ptr(""), AdminID: n.admin}, ptr(0)); err != nil ||
		n.count(`SELECT count(*) FROM live_sources WHERE listen_interface IS NULL AND rules_rev = ?`, rev+2) != 1 || len(changes) != 2 {
		t.Errorf("listen interface: %v %+v", err, changes)
	}
	rules, r, err := n.svc.SourceRules(n.ctx, src.ID)
	if err != nil || r != int64(rev+2) || len(rules.Targets) != 2 {
		t.Errorf("rules %+v %d %v", rules, r, err)
	}

	// Deleting the source revokes its targets in the log and drops its transport.
	f := &forgetFetcher{Fetcher: openFetcher()}
	n.svc.fetch = f
	if err := n.svc.DeleteSource(n.ctx, src.ID, false, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if es = events(); len(es) != 6 || es[5].Kind != eventNetRevoked || n.count(`SELECT count(*) FROM live_net_targets`) != 0 {
		t.Errorf("after delete %+v", es)
	}
	if fmt.Sprint(f.forgot) != fmt.Sprint([]int64{src.ID}) {
		t.Errorf("forgotten %v", f.forgot)
	}
}

func isConfirm(err error) bool {
	var c *model.LiveConflictError
	return errors.As(err, &c) && c.Reason == model.LiveConflictConfirmRunning
}

type forgetFetcher struct {
	Fetcher
	mu     sync.Mutex
	forgot []int64
}

func (f *forgetFetcher) Forget(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgot = append(f.forgot, id)
}

// TestImportLocalSummary (AK-L-235 summary, SM-06, 12 4.5): 500 entries on 10.0.0.1-250, ports 1
// and 2, are imported as «nicht freigegeben» without a connection and counted per /24 and port,
// without a single address; udp and rtp entries outside the targets likewise. A target that
// holds an entry makes it connectable at once, without a new import; its revocation blocks it
// again.
func TestImportLocalSummary(t *testing.T) {
	n := newNetHarness(t)
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"p%03d.invalid\",Privat %03d\nhttp://10.0.0.%d:%d/live.ts\n", i, i, i%250+1, i/250+1)
	}
	b.WriteString("#EXTINF:-1 tvg-id=\"m1.invalid\",Multicast 1\nudp://@239.1.1.1:5000\n")
	b.WriteString("#EXTINF:-1 tvg-id=\"m2.invalid\",Multicast 2\nrtp://192.168.1.50@239.1.1.2:5000\n")
	b.WriteString("#EXTINF:-1 tvg-id=\"u1.invalid\",Unicast\nudp://192.168.1.30@:5004\n")
	b.WriteString("#EXTINF:-1 tvg-id=\"u2.invalid\",Unicast ohne Absender\nudp://@:5006\n")
	b.WriteString("#EXTINF:-1 tvg-id=\"x1.invalid\",Tiefer Port\nudp://@239.1.1.3:53\n")
	var mu sync.Mutex
	requests := 0
	u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		_, _ = io.WriteString(w, b.String())
	}))
	src := n.createURLSource("Heimnetz", u+"/l.m3u")
	im := n.runImport(src.ID)
	if im.Outcome != "ok" || im.Counts["new"] != 503 || im.Counts["blockedLocal"] != 503 || im.Counts["faulty"] != 2 || requests != 1 {
		t.Fatalf("import %+v, %d requests", im, requests)
	}
	if n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`) != 503 {
		t.Error("not every local entry is blocked")
	}
	s, err := n.svc.Source(n.ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Rows per /28 (contract 1.55.0): the 14 full networks 10.0.0.16/28 to 10.0.0.224/28 with 16
	// entries per port, then 10.0.0.0/28 (.1 to .15) and 10.0.0.240/28 (.240 to .250).
	var full strings.Builder
	for net := 16; net <= 224; net += 16 {
		fmt.Fprintf(&full, "{10.0.0.%d/28 1 http 16} {10.0.0.%d/28 2 http 16} ", net, net)
	}
	want := "[" + full.String() + "{10.0.0.0/28 1 http 15} {10.0.0.0/28 2 http 15} {10.0.0.240/28 1 http 11} {10.0.0.240/28 2 http 11} " +
		"{192.168.1.16/28 5004 udp 1} {239.1.1.0/28 5000 rtp 1} {239.1.1.0/28 5000 udp 1}]"
	if fmt.Sprint(s.LocalNotAllowed) != want {
		t.Errorf("summary %v, want %s", s.LocalNotAllowed, want)
	}
	// Right after the import every channel counts as not permitted (contract 1.50.0).
	if s.NotPermitted != 503 || s.Channels != 503 {
		t.Errorf("%d of %d channels not permitted after the import, want all 503", s.NotPermitted, s.Channels)
	}
	b2, _ := json.Marshal(s)
	if bytes.Contains(b2, []byte("10.0.0.7")) {
		t.Error("the summary names an address")
	}

	// S4: a tcp target for the unicast sender 192.168.1.30:5004 unblocks no udp entry and changes
	// no summary row.
	r, err := n.resolveFor(src.ID, model.LiveNetProtoTCP, "192.168.1.30", nil, 5004, nil)
	if err != nil {
		t.Fatal(err)
	}
	wrong := []model.LiveNetTargetWrite{write(r, 0, "")}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &wrong, AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`) != 503 {
		t.Error("a tcp target unblocked a udp entry")
	}
	if s, _ = n.svc.Source(n.ctx, src.ID); fmt.Sprint(s.LocalNotAllowed) != want {
		t.Errorf("summary with a tcp target %v, want %s", s.LocalNotAllowed, want)
	}

	// Targets for 10.0.0.5:1 (tcp), the group 239.1.1.1:5000 and the unicast sender
	// 192.168.1.30:5004 (udp).
	var list []model.LiveNetTargetWrite
	for _, h := range []struct {
		proto, host string
		port        int
	}{{"tcp", "10.0.0.5", 1}, {"udp", "239.1.1.1", 5000}, {"udp", "192.168.1.30", 5004}} {
		r, err := n.resolveFor(src.ID, h.proto, h.host, nil, h.port, nil)
		if err != nil || len(r.Addresses) != 1 {
			t.Fatalf("%s: %+v %v", h.host, r, err)
		}
		list = append(list, write(r, 0, ""))
	}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &list, AdminID: n.admin, ListenInterface: ptr("eth-test")}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`) != 500 || requests != 1 {
		t.Errorf("after the targets: %d blocked, %d requests", n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`), requests)
	}
	s, _ = n.svc.Source(n.ctx, src.ID)
	want = "[" + full.String() + "{10.0.0.0/28 2 http 15} {10.0.0.0/28 1 http 14} {10.0.0.240/28 1 http 11} {10.0.0.240/28 2 http 11} " +
		"{239.1.1.0/28 5000 rtp 1}]"
	if fmt.Sprint(s.LocalNotAllowed) != want || s.NotPermitted != 500 {
		t.Errorf("summary %v, %d not permitted, want %s and 500", s.LocalNotAllowed, s.NotPermitted, want)
	}
	// The receivers get the reception of the udp entries with the rules of the source.
	ids := n.channelIDs(src.ID)
	for tvg, wantUDP := range map[string]UDPTarget{
		"m1.invalid": {Group: netip.MustParseAddr("239.1.1.1"), Port: 5000},
		"m2.invalid": {Group: netip.MustParseAddr("239.1.1.2"), Sender: netip.MustParseAddr("192.168.1.50"), Port: 5000},
		"u1.invalid": {Sender: netip.MustParseAddr("192.168.1.30"), Port: 5004},
	} {
		ts, err := n.svc.Targets(n.ctx, ids[tvg])
		if err != nil || len(ts) != 1 || ts[0].UDP == nil || *ts[0].UDP != wantUDP || ts[0].ListenInterface != "eth-test" ||
			len(ts[0].Rules.Targets) != 3 || ts[0].Scheme == "" {
			t.Errorf("%s: %+v %v", tvg, ts, err)
		}
	}
	// A second import of the same list keeps the states (the list is unchanged).
	if im := n.runImport(src.ID); im.Outcome != "unchanged" ||
		n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`) != 500 {
		t.Errorf("second import %+v", im)
	}
	// The revocation blocks them again.
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &[]model.LiveNetTargetWrite{}, AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	if n.count(`SELECT count(*) FROM live_channel_streams WHERE state = 'local_not_allowed'`) != 503 {
		t.Error("revocation did not block the entries again")
	}
}

// TestSourceTestLocalHint (12 O-10, contract testLiveSource): an address in the home network the
// administrator entered names itself in the answer, without a connection; a single udp stream is
// tested only after its group is a target, with the rules of the request.
func TestSourceTestLocalHint(t *testing.T) {
	pr := &recordingProber{}
	n := newNetHarness(t, func(_ *harness, o *Options) { o.Prober = pr })
	for raw, want := range map[string]model.LiveLocalHint{
		"http://192.168.1.20:9981/l.m3u": {Address: "192.168.1.20", Port: 9981, Scheme: "http"},
		"https://[fd00::20]/l.m3u":       {Address: "fd00::20", Port: 443, Scheme: "https"},
	} {
		res, err := n.svc.TestSource(n.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr(raw), AdminID: n.admin})
		if err != nil || res.Error != codeLocalNotAllowed || res.LocalHint == nil || *res.LocalHint != want {
			t.Errorf("%s: %+v %v", raw, res, err)
		}
		n.advance(time.Second)
	}
	res, err := n.svc.TestSource(n.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr("http://127.0.0.2/l.m3u"), AdminID: n.admin})
	if err != nil || res.Error != codeLocalNotAllowed || res.LocalHint != nil {
		t.Errorf("loopback: %+v %v", res, err)
	}
	n.advance(time.Second)
	single := model.LiveSourceWrite{Kind: ptr(kindSingle), URL: ptr("udp://@239.1.1.1:5000"), AdminID: n.admin}
	res, err = n.svc.TestSource(n.ctx, 0, single)
	if err != nil || res.Error != codeLocalNotAllowed || res.LocalHint == nil || res.LocalHint.Scheme != "udp" || res.LocalHint.Address != "239.1.1.1" || pr.calls != 0 {
		t.Errorf("udp without target: %+v %v", res, err)
	}
	n.advance(time.Second)
	// S4: a udp target for the address of an http list is no target for it: the hint stays.
	ru, _ := n.resolveFor(0, model.LiveNetProtoUDP, "192.168.1.20", nil, 9981, nil)
	res, err = n.svc.TestSource(n.ctx, 0, model.LiveSourceWrite{Kind: ptr(kindURL), URL: ptr("http://192.168.1.20:9981/l.m3u"), AdminID: n.admin,
		LocalTargets: &[]model.LiveNetTargetWrite{write(ru, 0, "")}})
	if err != nil || res.Error != codeLocalNotAllowed || res.LocalHint == nil || res.LocalHint.Address != "192.168.1.20" {
		t.Errorf("http list with a udp target: %+v %v", res, err)
	}
	n.advance(time.Second)
	rt, _ := n.resolveFor(0, model.LiveNetProtoTCP, "239.1.1.1", nil, 5000, nil)
	if len(rt.Addresses) != 0 {
		t.Errorf("a group over tcp is a candidate: %+v", rt)
	}
	n.advance(time.Second)
	r, _ := n.resolveFor(0, model.LiveNetProtoUDP, "239.1.1.1", nil, 5000, nil)
	single.LocalTargets = &[]model.LiveNetTargetWrite{write(r, 0, "")}
	single.ListenInterface = ptr("eth-test")
	if _, err := n.svc.TestSource(n.ctx, 0, single); err != nil || pr.calls != 1 {
		t.Fatalf("udp with target: %v, %d probes", err, pr.calls)
	}
	if u := pr.last.UDP; u == nil || u.Group != netip.MustParseAddr("239.1.1.1") || u.Port != 5000 || pr.last.ListenInterface != "eth-test" ||
		len(pr.last.Rules.Targets) != 1 || pr.last.Scheme != schemeUDP {
		t.Errorf("probe target %+v", pr.last)
	}
	// The probe itself refuses a group outside the rules before any socket and receives a
	// confirmed one (TestProbeUDPWithSimulator).
	if st, ok := probeUDP(Target{UDP: &UDPTarget{Group: netip.MustParseAddr("239.1.1.9"), Port: 5000}, Rules: pr.last.Rules}); ok || st.Code != codeLocalNotAllowed {
		t.Errorf("group outside the rules: %+v", st)
	}
	if st, ok := probeUDP(pr.last); !ok || st.Code != "" {
		t.Errorf("confirmed group: %+v", st)
	}
	if st, ok := probeUDP(Target{UDP: &UDPTarget{Port: 5000}, Rules: pr.last.Rules}); ok || st.Code != codeLocalNotAllowed {
		t.Errorf("unicast from anyone: %+v", st)
	}
}

type recordingProber struct {
	calls int
	last  Target
}

func (p *recordingProber) Probe(_ context.Context, t Target) (model.LiveStreamTest, error) {
	p.calls++
	p.last = t
	return model.LiveStreamTest{Reachable: true}, nil
}

// TestRuleChangeEndsRunningImport (SM-02, T-29): a list fetch that runs when the rules of its
// source change ends as interrupted and applies nothing.
func TestRuleChangeEndsRunningImport(t *testing.T) {
	n := newNetHarness(t)
	started := make(chan struct{}, 1)
	u := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1,A\nhttp://a.example.invalid/a.ts\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done() // the rest of the list never comes
	}))
	src := n.createURLSource("Langsam", u+"/l.m3u")
	done := make(chan model.LiveImport, 1)
	go func() { done <- n.runImport(src.ID) }()
	<-started
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{ListenInterface: ptr("eth-test"), AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	select {
	case im := <-done:
		if im.Outcome != "failed" || im.Error != codeInterrupted || n.count(`SELECT count(*) FROM live_channel_streams`) != 0 {
			t.Errorf("import %+v", im)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the import did not end")
	}
}

// C1 of the review of stage H: the catalogue and the receiver read udp and rtp entries with one
// parser, so every form of IPTV lists the catalogue stores (VLC and FFmpeg: an empty sender, an
// SSM sender, a unicast sender with or without a bind address, a query, an IPv6 group, an upper
// case scheme) is a UDP receiver for ingest.New, and every form it refuses is refused there too.
func TestUDPEntriesReachTheReceiver(t *testing.T) {
	accepted := []string{
		"udp://@239.1.1.1:5000", "udp://239.1.1.1:5000", "rtp://@239.1.1.1:5000", "rtp://192.168.1.50@239.1.1.2:5000",
		"udp://@239.1.1.1:5000?pkt_size=1316", "udp://@239.1.1.1:5000/?fifo_size=1000000&overrun_nonfatal=1",
		"udp://@239.1.1.1:5000/", "UDP://@239.1.1.1:5000", "udp://@[ff15::1]:5000", "udp://2001%3Adb8%3A%3A5@[ff3e::1]:5000",
		"udp://192.168.1.30@:5004", "udp://192.168.1.30@192.168.1.5:5004", "udp://192.168.1.30@:5004?localaddr=192.168.1.5",
		"rtp://fd00%3A%3A30@:5004", "udp://@[::ffff:239.1.1.1]:5000",
	}
	for _, raw := range accepted {
		pu, fault := parseEntryURL(raw)
		if fault != "" {
			t.Errorf("%s: the catalogue refuses it (%s)", raw, fault)
			continue
		}
		// As the catalogue stores the address and as the stream management hands it on.
		for _, stored := range []string{raw, pu.u.String()} {
			u, err := url.Parse(stored)
			if err != nil {
				t.Fatal(err)
			}
			r, err := ingest.New(nil, ingest.Target{URL: u, Interface: "eth0"}, ingest.Options{})
			if _, ok := r.(*ingest.UDPReceiver); err != nil || !ok {
				t.Errorf("%s (stored %s): ingest.New %T %v", raw, stored, r, err)
			}
		}
	}
	for _, raw := range []string{"udp://@:5006", "udp://@192.168.1.5:5006", "udp://@239.1.1.1:1000", "udp://@[ff12::1]:5000",
		"udp://@tv.example.invalid:5000", "udp://a:b@239.1.1.1:5000", "udp://@239.1.1.1:5000#f"} {
		_, fault := parseEntryURL(raw)
		u, _ := url.Parse(raw)
		_, err := ingest.New(nil, ingest.Target{URL: u, Interface: "eth0"}, ingest.Options{})
		if fault == "" || err == nil {
			t.Errorf("%s: catalogue fault %q, ingest.New %v: both must refuse it", raw, fault, err)
		}
	}
}

// TestUDPEntries: the forms of udp and rtp addresses (A-3, 12 4.10).
func TestUDPEntries(t *testing.T) {
	for raw, want := range map[string]string{
		"udp://@239.1.1.1:5000":               "udp://239.1.1.1:5000",
		"rtp://192.168.1.50@239.1.1.2:5000":   "rtp://239.1.1.2:5000",
		"udp://192.168.1.30@:5004":            "udp://192.168.1.30:5004",
		"udp://@[ff15::1]:5000":               "udp://[ff15::1]:5000",
		"UDP://@239.1.1.1:5000?pkt_size=1316": "udp://239.1.1.1:5000",
		"udp://192.168.1.30@192.168.1.5:5004": "udp://192.168.1.30:5004",
	} {
		pu, fault := parseEntryURL(raw)
		if fault != "" {
			t.Errorf("%s: %s", raw, fault)
			continue
		}
		e, _ := parseUDP(pu.u)
		if got := e.site(pu.u.Scheme); got != want {
			t.Errorf("%s: site %s, want %s", raw, got, want)
		}
	}
	for _, raw := range []string{"udp://@239.1.1.1:1000", "udp://@239.1.1.1", "udp://@224.0.0.5:5000", "udp://@tv.example.invalid:5000",
		"udp://a:b@239.1.1.1:5000", "udp://@239.1.1.1:5000/x", "udp://[ff15::2]@239.1.1.1:5000", "udp://@[ff02::1]:5000",
		"udp://@[ff12::1]:5000", "udp://@:5006", "udp://@192.168.1.5:5006"} {
		if _, fault := parseEntryURL(raw); fault != faultBadURL {
			t.Errorf("%s: %q, want bad_url", raw, fault)
		}
	}
	if _, fault := parseStreamURL("udp://@239.1.1.1:5000"); fault != faultUnsupportedScheme {
		t.Error("a logo takes udp")
	}
}

// S6 of the review of stage H: a confirmToken confirms each of its targets once; the same token
// cannot confirm that target for a second source, while a refused save spends nothing.
func TestConfirmTokenSingleUse(t *testing.T) {
	n := newNetHarness(t)
	res, _ := n.resolve("192.168.1.20", nil, 9981, nil)
	w := func(name string) model.LiveSourceWrite {
		list := []model.LiveNetTargetWrite{write(res, 0, "")}
		return model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr(name), URL: ptr("https://list.example.invalid/l.m3u"),
			AdminID: n.admin, LocalTargets: &list}
	}
	refused := w("Refused")
	refused.ListenInterface = ptr("eth9")
	if _, err := n.svc.CreateSource(n.ctx, refused); firstCode(err) != "listenInterface:not_found" {
		t.Fatalf("refused save: %s", firstCode(err))
	}
	if _, err := n.svc.CreateSource(n.ctx, w("A")); err != nil {
		t.Fatalf("first use after a refused save: %v", err)
	}
	if _, err := n.svc.CreateSource(n.ctx, w("B")); firstCode(err) != "localTargets[0].confirmToken:invalid" {
		t.Errorf("second use: %s", firstCode(err))
	}
	if n.count(`SELECT count(*) FROM live_net_targets`) != 1 || n.count(`SELECT count(*) FROM live_sources`) != 1 {
		t.Error("the second use stored something")
	}
	// After the expiry the spent set forgets it; the token is refused as expired anyway.
	n.advance(confirmTTL + time.Second)
	if _, err := n.svc.CreateSource(n.ctx, w("C")); firstCode(err) != "localTargets[0].confirmToken:invalid" {
		t.Errorf("expired: %s", firstCode(err))
	}
	fresh, _ := n.resolve("192.168.1.22", nil, 9981, nil)
	list := []model.LiveNetTargetWrite{write(fresh, 0, "")}
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("D"), URL: ptr("https://list.example.invalid/d.m3u"),
		AdminID: n.admin, LocalTargets: &list}); err != nil {
		t.Fatal(err)
	}
	if len(n.svc.spent) != 1 {
		t.Errorf("spent set keeps %d tokens, want only the fresh one", len(n.svc.spent))
	}
}

// C6 of the review of stage H: two saves of the targets of one source that read the same stored
// list: the second one to write gets 409 live_conflict (changed) instead of adding its targets to
// the first one's (which could exceed 16 and keep a revoked target).
func TestConcurrentTargetSaves(t *testing.T) {
	n := newNetHarness(t)
	src, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Heim"),
		URL: ptr("https://list.example.invalid/l.m3u"), AdminID: n.admin})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := n.resolveFor(src.ID, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981, nil)
	b, _ := n.resolveFor(src.ID, model.LiveNetProtoTCP, "192.168.1.21", nil, 9981, nil)
	cur, err := n.svc.loadSource(n.ctx, n.svc.read, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	listA := []model.LiveNetTargetWrite{write(a, 0, "")}
	listB := []model.LiveNetTargetWrite{write(b, 0, "")}
	// The second save checked its list against the state before the first one wrote.
	inB, err := n.svc.resolveWrite(n.ctx, model.LiveSourceWrite{LocalTargets: &listB, AdminID: n.admin}, cur)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &listA, AdminID: n.admin}, ptr(0)); err != nil {
		t.Fatal(err)
	}
	err = n.svc.inTx(n.ctx, func(q *liveq.Queries) error { return n.svc.sameTargets(n.ctx, q, src.ID, inB.curTargets) })
	var c *model.LiveConflictError
	if !errors.As(err, &c) || c.Reason != model.LiveConflictChanged {
		t.Errorf("stale list: %v", err)
	}
	// Through UpdateSource: a save whose stored list changed under it is refused, nothing written.
	n.svc.beforeSourceWrite = func() {
		n.svc.beforeSourceWrite = nil
		keep := []model.LiveNetTargetWrite{}
		if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &keep, AdminID: n.admin}, ptr(0)); err != nil {
			t.Error(err)
		}
	}
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{LocalTargets: &listB, AdminID: n.admin}, ptr(0)); !errors.As(err, &c) ||
		c.Reason != model.LiveConflictChanged {
		t.Errorf("concurrent save: %v", err)
	}
	if n.count(`SELECT count(*) FROM live_net_targets`) != 0 {
		t.Errorf("%d targets after the refused save", n.count(`SELECT count(*) FROM live_net_targets`))
	}
}

// C12 of the review of stage H: an interface that is down is no listening interface.
func TestListenInterfaceDown(t *testing.T) {
	n := newNetHarness(t)
	n.ifs = append(n.ifs, netguard.Interface{Name: "eth-down", Prefixes: []netip.Prefix{netip.MustParsePrefix("172.31.254.2/30")}})
	if _, verr := n.svc.resolveListen("eth-down", nil); verr == nil {
		t.Error("a down interface was accepted")
	}
	ifs, _ := n.svc.ListenInterfaces()
	if slices.ContainsFunc(ifs, func(i netguard.Interface) bool { return i.Name == "eth-down" }) {
		t.Errorf("offered %v", ifs)
	}
}

// C8 and S1 of the review of stage H: the fetches of no source (logos) carry the network mode.
func TestLogoFetcherHostNetwork(t *testing.T) {
	h := newHarness(t, func(_ *harness, o *Options) { o.Fetcher, o.HostNetwork = nil, true })
	f, ok := h.svc.fetch.(*HTTPFetcher)
	if !ok || !f.publicRules().HostNetwork {
		t.Errorf("default fetcher %T without the network mode", h.svc.fetch)
	}
}

// S6 of the security review of stage H: a confirmToken is bound to the source of the resolution
// (sourceId; 0 a new source). A token resolved for source A confirms the target for A only: a
// save of source B and of a new source refuse it as confirmToken invalid, and a token resolved for
// a new source does not confirm a target of an existing one. The refused saves spend nothing.
func TestConfirmTokenBoundToSource(t *testing.T) {
	n := newNetHarness(t)
	create := func(name string) model.LiveSource {
		t.Helper()
		src, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr(name),
			URL: ptr("https://list.example.invalid/" + name + ".m3u"), AdminID: n.admin})
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	a, b := create("a"), create("b")
	forA, _ := n.resolveFor(a.ID, model.LiveNetProtoTCP, "192.168.1.20", nil, 9981, nil)
	forNew, _ := n.resolve("192.168.1.20", nil, 9981, nil)
	save := func(id int64, res model.LiveNetTargetResolution) error {
		list := []model.LiveNetTargetWrite{write(res, 0, "")}
		_, err := n.svc.UpdateSource(n.ctx, id, model.LiveSourceWrite{LocalTargets: &list, AdminID: n.admin}, ptr(0))
		return err
	}
	if err := save(b.ID, forA); firstCode(err) != "localTargets[0].confirmToken:invalid" {
		t.Errorf("token of a for b: %s", firstCode(err))
	}
	list := []model.LiveNetTargetWrite{write(forA, 0, "")}
	if _, err := n.svc.CreateSource(n.ctx, model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("c"), URL: ptr("https://list.example.invalid/c.m3u"),
		AdminID: n.admin, LocalTargets: &list}); firstCode(err) != "localTargets[0].confirmToken:invalid" {
		t.Errorf("token of a for a new source: %s", firstCode(err))
	}
	if err := save(a.ID, forNew); firstCode(err) != "localTargets[0].confirmToken:invalid" {
		t.Errorf("token of a new source for a: %s", firstCode(err))
	}
	if err := save(a.ID, forA); err != nil {
		t.Fatalf("token of a for a: %v", err)
	}
	if n.count(`SELECT count(*) FROM live_net_targets WHERE source_id = ?`, a.ID) != 1 || n.count(`SELECT count(*) FROM live_net_targets`) != 1 {
		t.Error("targets after the saves")
	}
	if _, err := n.svc.Resolve(n.ctx, n.admin, model.LiveNetTargetResolve{SourceID: -1, Protocol: model.LiveNetProtoTCP, Host: "192.168.1.20",
		PortFrom: 9981}); firstCode(err) != "sourceId:invalid" {
		t.Errorf("negative source: %s", firstCode(err))
	}
}

// S-13 (seventh addendum to question 37, point 8, Z-8b; review N-1 and N-3): a new source that is
// on with a udp target and without a listening interface is refused, the same with the interface
// is stored; removing the interface of a source that is on is refused; a save that read the source
// before another save turned it off and removed its interface does not turn it on without one.
func TestInterfaceMissingWrites(t *testing.T) {
	n := newNetHarness(t)
	res, err := n.resolveFor(0, model.LiveNetProtoUDP, "239.1.1.1", nil, 5000, nil)
	if err != nil || len(res.Addresses) != 1 {
		t.Fatalf("resolve: %+v %v", res, err)
	}
	list := []model.LiveNetTargetWrite{write(res, 0, "")}
	w := model.LiveSourceWrite{Kind: ptr(kindURL), Name: ptr("Heim"), URL: ptr("https://list.example.invalid/l.m3u"),
		Enabled: ptr(true), LocalTargets: &list, AdminID: n.admin}
	wantMissing := func(step string, err error) {
		t.Helper()
		var verr *model.ValidationError
		if !errors.As(err, &verr) || !strings.Contains(fmt.Sprint(err), "enabled") || !strings.Contains(fmt.Sprint(err), "interface_missing") {
			t.Fatalf("%s: %v, want 422 enabled interface_missing", step, err)
		}
	}
	_, err = n.svc.CreateSource(n.ctx, w)
	wantMissing("a new source that is on without an interface", err)
	if c := n.count(`SELECT count(*) FROM live_sources`); c != 0 {
		t.Fatalf("%d sources after the refused create", c)
	}
	w.ListenInterface = ptr("eth-test")
	src, err := n.svc.CreateSource(n.ctx, w)
	if err != nil || !src.Enabled || src.ListenInterface != "eth-test" || len(src.LocalTargets) != 1 || src.InterfaceMissing() {
		t.Fatalf("a new source with the interface: %+v %v", src, err)
	}
	_, err = n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{ListenInterface: ptr(""), AdminID: n.admin}, ptr(0))
	wantMissing("removing the interface of a source that is on", err)
	if s, _ := n.svc.Source(n.ctx, src.ID); s.ListenInterface != "eth-test" {
		t.Fatalf("the interface after the refused removal: %q", s.ListenInterface)
	}
	// N-3: the second save was checked against the source that was on with its interface; before it
	// writes, the first one turns the source off and removes the interface.
	n.svc.beforeSourceWrite = func() {
		n.svc.beforeSourceWrite = nil
		if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{Enabled: ptr(false), ListenInterface: ptr(""), AdminID: n.admin}, ptr(0)); err != nil {
			t.Error(err)
		}
	}
	var c *model.LiveConflictError
	if _, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{Enabled: ptr(true), AdminID: n.admin}, ptr(0)); !errors.As(err, &c) ||
		c.Reason != model.LiveConflictChanged {
		t.Errorf("a stale save turning the source on: %v, want 409 changed", err)
	}
	if s, _ := n.svc.Source(n.ctx, src.ID); s.Enabled || s.ListenInterface != "" {
		t.Errorf("after the refused save: on %v, interface %q, want off without one", s.Enabled, s.ListenInterface)
	}
	// Reloaded, the save is the S-13 refusal; with the interface it turns the source on.
	_, err = n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{Enabled: ptr(true), AdminID: n.admin}, ptr(0))
	wantMissing("turning it on without an interface", err)
	if s, err := n.svc.UpdateSource(n.ctx, src.ID, model.LiveSourceWrite{Enabled: ptr(true), ListenInterface: ptr("eth-test"), AdminID: n.admin}, ptr(0)); err != nil ||
		!s.Enabled || s.InterfaceMissing() {
		t.Errorf("turning it on with the interface: %+v %v", s, err)
	}
}
