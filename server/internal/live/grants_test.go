package live

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/grants"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
	"github.com/slouchcat/slouchcat/server/internal/store/liveq"
)

// routes is the test route of the HTTP receivers (source.WithTestDialer): the address a connection
// is dialled for maps to the address the dial guard sees and the fake provider it reaches. A name
// may map to a different address on each connection (DNS that changes).
type routes struct {
	mu  sync.Mutex
	by  map[string][]route
	hit map[string]int
}

type route struct{ seen, dial string }

func newRoutes() *routes { return &routes{by: map[string][]route{}, hit: map[string]int{}} }

// set routes address to the upstream, seen as seen; several calls make a sequence, the last one
// repeats.
func (r *routes) set(address, seen string, u *livetest.Upstream) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.by[address] = append(r.by[address], route{seen: seen, dial: u.Listener.Addr().String()})
}

func (r *routes) route(address string) (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rs := r.by[address]
	if len(rs) == 0 {
		return address, "127.0.0.1:1" // nothing listens there
	}
	n := min(r.hit[address], len(rs)-1)
	r.hit[address]++
	return rs[n].seen, rs[n].dial
}

// pathCounter is a fake provider that answers MPEG-TS on every path and counts the requests per
// path; redirects maps a path to the Location it answers instead.
type pathCounter struct {
	mu        sync.Mutex
	paths     map[string]int
	redirects map[string]string
}

func newPathCounter(t *testing.T) (*pathCounter, *livetest.Upstream) {
	pc := &pathCounter{paths: map[string]int{}, redirects: map[string]string{}}
	u := livetest.NewUpstream(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pc.mu.Lock()
		pc.paths[r.URL.Path]++
		loc := pc.redirects[r.URL.Path]
		pc.mu.Unlock()
		if loc != "" {
			http.Redirect(w, r, loc, http.StatusFound)
			return
		}
		s := livetest.NewStream()
		rc := http.NewResponseController(w)
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write(s.Tables())
		for {
			if _, err := w.Write(s.Next()); err != nil {
				return
			}
			_ = rc.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}))
	t.Cleanup(u.Close)
	return pc, u
}

func (pc *pathCounter) count(path string) int {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	return pc.paths[path]
}

// grantEnv is a service with real HTTP receivers behind the test route.
func grantEnv(t *testing.T, opts ...Option) (*env, *routes) {
	e := newEnv(t, true, opts...)
	r := newRoutes()
	e.s.testRoute = r.route
	e.start()
	return e, r
}

// sourceProblem waits until the source is disturbed and returns its problem.
func sourceProblem(t *testing.T, e *env, id int64) string {
	t.Helper()
	for range 400 {
		src, err := e.s.getSource(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if src.State == model.LiveStateDisturbed {
			return src.Problem
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("source not disturbed")
	return ""
}

// openChannel opens the receiver of a channel once, as a reception does, and closes the stream.
func openChannel(t *testing.T, e *env, channelID int64) error {
	t.Helper()
	c := e.s.channelOf(channelID)
	if c == nil {
		t.Fatalf("channel %d unknown", channelID)
	}
	e.s.mu.Lock()
	rt := e.s.receiverLocked(c)
	e.s.mu.Unlock()
	if rt.src == nil {
		return errNoReceiver
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	body, err := rt.src.Open(ctx)
	if err == nil {
		_ = body.Close()
	}
	return err
}

// TestSSRF is K31-S-02 for package 2, every row of its test: a redirect to 127.0.0.1, to a private
// address and to 169.254.169.254; a name that resolves first public and then private; file:// and
// gopher:// in a list; and http://10.0.0.5:8080/a.ts granted while a list entry or a redirect
// points to http://10.0.0.5:8080/cgi/x. Every one is refused by the receiver of the channel and
// the target counts no request. (HLS segments are checked by the same guard with package 5.)
func TestSSRF(t *testing.T) {
	e, r := grantEnv(t)
	target, tu := newPathCounter(t) // the local targets
	pub, pu := newPathCounter(t)    // a public provider that redirects

	pub.redirects["/to-loopback.ts"] = "http://127.0.0.1:8081/x.ts"
	pub.redirects["/to-private.ts"] = "http://10.0.0.9:8080/x.ts"
	pub.redirects["/to-metadata.ts"] = "http://169.254.169.254/latest/meta-data"
	r.set("203.0.113.10:80", "203.0.113.10:80", pu)
	for _, a := range []string{"127.0.0.1:8081", "10.0.0.9:8080", "169.254.169.254:80"} {
		r.set(a, a, tu)
	}
	for _, path := range []string{"/to-loopback.ts", "/to-private.ts", "/to-metadata.ts"} {
		src := e.addSource("R"+path, "http://203.0.113.10"+path)
		if err := openChannel(t, e, src.ChannelID); !errors.Is(err, netguard.ErrRefused) {
			t.Errorf("%s: %v", path, err)
		}
		if pub.count(path) != 1 {
			t.Errorf("%s: %d requests at the public provider", path, pub.count(path))
		}
	}
	if n := target.count("/x.ts") + target.count("/latest/meta-data"); n != 0 {
		t.Fatalf("redirects: the targets saw %d requests (paths %v)", n, target.paths)
	}

	// A name that resolves public at the first connection and private at the next (DNS rebinding).
	r.set("tv.example:8080", "203.0.113.20:8080", pu)
	r.set("tv.example:8080", "10.0.0.7:8080", tu)
	rebind := e.addSource("Rebind", "http://tv.example:8080/rebind.ts")
	if err := openChannel(t, e, rebind.ChannelID); err != nil {
		t.Fatalf("rebinding, public: %v", err)
	}
	if err := openChannel(t, e, rebind.ChannelID); !errors.Is(err, grants.ErrGrantMissing) {
		t.Fatalf("rebinding, private: %v", err)
	}
	if target.count("/rebind.ts") != 0 || pub.count("/rebind.ts") != 1 {
		t.Fatalf("rebinding: target %d, public %d", target.count("/rebind.ts"), pub.count("/rebind.ts"))
	}

	// A list with file://, gopher:// and two paths on a home address, of which one is granted.
	a := e.answer()
	a.set(listAddress, "#EXTM3U\n"+
		"#EXTINF:-1,File\nfile:///etc/passwd\n"+
		"#EXTINF:-1,Gopher\ngopher://10.0.0.5:70/1x\n"+
		"#EXTINF:-1,Granted\nhttp://10.0.0.5:8080/a.ts\n"+
		"#EXTINF:-1,Other path\nhttp://10.0.0.5:8080/cgi/x\n")
	list := e.createList("Liste", listAddress, model.LiveSourceInput{})
	r.set("10.0.0.5:8080", "10.0.0.5:8080", tu)
	r.set("10.0.0.5:70", "10.0.0.5:70", tu)
	ov, err := e.s.ListGrants(t.Context())
	if err != nil || len(ov.Proposals) != 1 || ov.Proposals[0].Kind != model.LiveGrantLocal || len(ov.Proposals[0].Items) != 2 {
		t.Fatalf("proposals %v %+v", err, ov.Proposals)
	}
	grantOnly(t, e, list.ID, "http", "10.0.0.5", 8080, "/a.ts")
	byName := map[string]int64{}
	for _, c := range e.s.cat.Load().bySource[list.ID] {
		byName[c.name] = c.id
	}
	for _, name := range []string{"File", "Gopher"} {
		if err := openChannel(t, e, byName[name]); !errors.Is(err, errNoReceiver) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := openChannel(t, e, byName["Other path"]); !errors.Is(err, grants.ErrGrantMissing) {
		t.Errorf("other path: %v", err)
	}
	if err := openChannel(t, e, byName["Granted"]); err != nil {
		t.Fatalf("granted path: %v", err)
	}
	// The granted path redirects to another path of the same address.
	target.mu.Lock()
	target.redirects["/a.ts"] = "/cgi/x"
	target.mu.Unlock()
	if err := openChannel(t, e, byName["Granted"]); !errors.Is(err, grants.ErrGrantMissing) {
		t.Fatalf("redirect to /cgi/x: %v", err)
	}
	if target.count("/cgi/x") != 0 || target.count("/1x") != 0 || target.count("/a.ts") != 2 {
		t.Fatalf("target paths %v", target.paths)
	}
}

// grantOnly stores one granted target of a source directly, as one target of a decided proposal.
func grantOnly(t *testing.T, e *env, sourceID int64, scheme, ip string, port int, path string) {
	t.Helper()
	if _, err := e.db.Write.ExecContext(t.Context(), `INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, decided_at)
		VALUES (?, 'local', 'granted', ?, ?, ?, ?, 1)`, sourceID, ip, port, scheme, path); err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// multicastList is a list of n multicast groups from 239.192.0.0 upwards, port 5000.
func multicastList(from, n int) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := from; i < from+n; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"g%d\",Gruppe %d\nudp://@239.192.%d.%d:5000\n", i, i, i/256, i%256)
	}
	return b.String()
}

// TestGrantProposals is K31-F-31, F-32 and K31-S-08: 300 groups of a list are one multicast
// proposal next to a separate proposal for an address in the home network; granted groups stay
// granted at the next sync, and only the three new groups are proposed once they are offered; another source takes the
// granted groups over without a question but gets its own proposal for the home address; a refused
// target is not proposed again until the refusal is revoked; every grant names who decided it.
func TestGrantProposals(t *testing.T) {
	e, _ := grantEnv(t)
	e.seedViewer()
	admin := model.Session{ID: 1, Account: model.Account{ID: 1}}
	a := e.answer()
	a.set(listAddress, multicastList(0, 300)+"#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n")
	slots := 2 // the check after the multicast grant holds one (8.5), the sync takes the other
	src := e.createList("TV7", listAddress, model.LiveSourceInput{Slots: &slots})
	ov, err := e.s.ListGrants(t.Context())
	if err != nil || len(ov.Proposals) != 2 || len(ov.Grants) != 0 {
		t.Fatalf("proposals: %v %+v", err, ov)
	}
	mc, home := ov.Proposals[0], ov.Proposals[1]
	if mc.Kind != model.LiveGrantMulticast || mc.Count != 300 || len(mc.Items) != 300 || mc.Summary != "239.192.0.0/23" || mc.SourceID != src.ID {
		t.Fatalf("multicast proposal %+v", mc)
	}
	if home.Kind != model.LiveGrantLocal || len(home.Items) != 1 || home.Items[0].Target != "10.0.0.5" || home.Items[0].Port != 8080 ||
		home.Items[0].Path != "/a.ts" || home.Items[0].Scheme != "http" {
		t.Fatalf("home proposal %+v", home)
	}
	if err := e.s.DecideGrants(t.Context(), admin, src.ID, model.LiveGrantDecision{Kind: model.LiveGrantMulticast, Decision: "grant"}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DecideGrants(t.Context(), admin, src.ID, model.LiveGrantDecision{Kind: model.LiveGrantMulticast, Decision: "grant"}); !hasField(err, "kind", "no_proposal") {
		t.Fatalf("second decision: %v", err)
	}
	if ov, _ = e.s.ListGrants(t.Context()); len(ov.Proposals) != 1 || len(ov.Grants) != 300 || ov.Grants[0].DecidedBy != "a@b.c" ||
		ov.Grants[0].DecidedAt.IsZero() {
		t.Fatalf("after the grant: %d proposals, %d grants %+v", len(ov.Proposals), len(ov.Grants), ov.Grants[0])
	}

	// F-32: three new groups at the next sync.
	a.set(listAddress, multicastList(0, 303)+"#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n")
	if _, err := e.s.RefreshSource(t.Context(), src.ID, false); err != nil {
		t.Fatal(err)
	}
	// The sync brings them into the channel list only (concept 34, W-2); nothing to grant yet.
	if ov, _ = e.s.ListGrants(t.Context()); len(ov.Proposals) != 1 || ov.Proposals[0].Kind != model.LiveGrantLocal {
		t.Fatalf("after the sync %+v", ov.Proposals)
	}
	e.offerNew(src.ID)
	ov, _ = e.s.ListGrants(t.Context())
	if len(ov.Proposals) != 2 || ov.Proposals[0].Count != 3 || ov.Proposals[0].Items[0].Target != "239.192.1.44" {
		t.Fatalf("after the sync %+v", ov.Proposals)
	}

	// A second source with the same groups adopts them; the home address it proposes again.
	second := "http://198.51.100.9/zweite.m3u"
	a.set(second, multicastList(0, 300)+"#EXTINF:-1,Heim\nhttp://10.0.0.5:8080/a.ts\n")
	other := e.createList("Zweite", second, model.LiveSourceInput{})
	ov, _ = e.s.ListGrants(t.Context())
	var otherKinds []string
	for _, p := range ov.Proposals {
		if p.SourceID == other.ID {
			otherKinds = append(otherKinds, p.Kind)
		}
	}
	if strings.Join(otherKinds, ",") != model.LiveGrantLocal {
		t.Fatalf("the second source proposes %v", otherKinds)
	}

	// Refused stays refused; revoking the refusal proposes it again.
	if err := e.s.DecideGrants(t.Context(), admin, other.ID, model.LiveGrantDecision{Kind: model.LiveGrantLocal, Decision: "refuse"}); err != nil {
		t.Fatal(err)
	}
	ov, _ = e.s.ListGrants(t.Context())
	var refused int64
	for _, g := range ov.Grants {
		if g.SourceID == other.ID && g.State == model.LiveGrantRefused {
			refused = g.ID
		}
	}
	for _, p := range ov.Proposals {
		if p.SourceID == other.ID {
			t.Fatalf("a refused target is proposed again: %+v", p)
		}
	}
	if refused == 0 {
		t.Fatal("no refused grant")
	}
	if err := e.s.RevokeGrant(t.Context(), refused); err != nil {
		t.Fatal(err)
	}
	if err := e.s.RevokeGrant(t.Context(), refused); !isNotFound(err) {
		t.Fatalf("revoke twice: %v", err)
	}
	if err := e.s.DecideGrants(t.Context(), admin, 999, model.LiveGrantDecision{Kind: model.LiveGrantLocal, Decision: "grant"}); !isNotFound(err) {
		t.Fatalf("unknown source: %v", err)
	}
	if err := e.s.DecideGrants(t.Context(), admin, other.ID, model.LiveGrantDecision{Kind: "all", Decision: "maybe"}); !hasField(err, "kind", "invalid_value") {
		t.Fatalf("invalid decision: %v", err)
	}
}

// hasField reports a validation error with the field and code.
func hasField(err error, field, code string) bool {
	var verr *model.ValidationError
	if !errors.As(err, &verr) {
		return false
	}
	for _, f := range verr.Fields {
		if f.Field == field && f.Code == code {
			return true
		}
	}
	return false
}

// TestGrantNeverGrantable is K31-S-08 for the form: loopback, IPv4 in IPv6, the metadata address
// and the networks of the server's own interfaces (the Docker network) are no source and never in
// a proposal; a multicast group needs a known interface of the companion.
func TestGrantNeverGrantable(t *testing.T) {
	// The companion is set before Start: the background loop asks it for the home prefixes.
	e, _ := grantEnv(t, WithMulticast(newFakeCompanion()))
	e.s.own = []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16")}
	name := "N"
	for _, address := range []string{"http://127.0.0.1/a.ts", "http://[::ffff:127.0.0.1]/a.ts", "http://169.254.169.254/latest",
		"http://172.18.0.3:8096/api", "http://[::1]:8096/a.ts"} {
		_, err := e.s.CreateSource(t.Context(), model.LiveSourceInput{Name: &name, Address: &address})
		if !hasField(err, "address", model.LiveAddressLocal) {
			t.Errorf("%s: %v", address, err)
		}
	}
	a := e.answer()
	a.set(listAddress, "#EXTM3U\n#EXTINF:-1,Updater\nhttp://172.18.0.4:8080/install\n#EXTINF:-1,Meta\nhttp://169.254.169.254/x\n")
	e.createList("L", listAddress, model.LiveSourceInput{})
	if ov, err := e.s.ListGrants(t.Context()); err != nil || len(ov.Proposals) != 0 {
		t.Fatalf("never grantable targets proposed: %v %+v", err, ov.Proposals)
	}
	src := e.addSource("M", "udp://@239.1.1.1:5000")
	if err := e.s.DecideGrants(t.Context(), model.Session{}, src.ID, model.LiveGrantDecision{Kind: model.LiveGrantMulticast,
		Decision: "grant", Interface: "wlan9"}); !hasField(err, "interface", "unknown_interface") {
		t.Fatalf("unknown interface: %v", err)
	}
}

// TestTransportPerSource is K31-S-12 with grants: source A with a grant for a home address holds a
// connection open; source B with the same address and no grant of its own is refused without a
// connection; revoking A's grant ends its reception, and nothing is reused afterwards.
func TestTransportPerSource(t *testing.T) {
	e, r := grantEnv(t)
	home, hu := newPathCounter(t)
	r.set("10.0.0.5:8080", "10.0.0.5:8080", hu)
	viewer := viewerSession(1, 1, 10)
	srcA := e.addSource("A", "http://10.0.0.5:8080/a.ts")
	srcB := e.addSource("B", "http://b@10.0.0.5:8080/a.ts") // the same target; another user, so its own slot
	if srcA.Kind != model.LiveSourceStream || hu.Requests() != 0 {
		t.Fatalf("a home address was fetched before its grant: %+v, %d requests", srcA, hu.Requests())
	}
	e.grant(srcA.ID, model.LiveGrantLocal)
	fa := e.fetch(viewer, srcA.ChannelID)
	fa.waitData(t)
	conns := hu.Connections()
	if err := e.refused(viewerSession(2, 2, 20), srcB.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("B: %v", err)
	}
	if p := sourceProblem(t, e, srcB.ID); p != model.LiveProblemGrantMissing {
		t.Fatalf("B problem %q", p)
	}
	if home.count("/a.ts") != 1 || hu.Connections() != conns {
		t.Fatalf("B reached the address: %d requests, %d connections", home.count("/a.ts"), hu.Connections())
	}

	ov, err := e.s.ListGrants(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, g := range ov.Grants {
		if g.SourceID == srcA.ID {
			id = g.ID
		}
	}
	if err := e.s.RevokeGrant(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-fa.done:
		if err != nil {
			t.Fatalf("A ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the revoke did not end the reception")
	}
	if err := e.refused(viewer, srcA.ChannelID); !errors.Is(err, model.ErrLiveNoSignal) {
		t.Fatalf("A after the revoke: %v", err)
	}
	if home.count("/a.ts") != 1 {
		t.Fatalf("%d requests after the revoke", home.count("/a.ts"))
	}
}

// TestLogoHomePrefix (security review K31, finding 5): a logo address a list names in a global
// IPv6 prefix of the home network is refused like a local address, before any request; one outside
// the prefixes is fetched.
func TestLogoHomePrefix(t *testing.T) {
	e, r := grantEnv(t)
	u := livetest.NewUpstream(http.NotFoundHandler())
	t.Cleanup(u.Close)
	pfx := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/48")}
	e.s.home.Store(&pfx)
	fetch := func(address string) error {
		hostPort := strings.TrimSuffix(strings.TrimPrefix(address, "http://"), "/logo.png")
		r.set(hostPort, hostPort, u)
		enc, err := e.s.keys.Encrypt(address)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.s.fetchLogo(t.Context(), liveq.ListLiveLogosDueRow{ID: 1, LogoUrlEnc: sql.NullString{String: enc, Valid: true},
			SourceKind: model.LiveSourceList})
		return err
	}
	if err := fetch("http://[2001:db8:1::5]:8080/logo.png"); !errors.Is(err, netguard.ErrRefused) || u.Requests() != 0 {
		t.Fatalf("logo in the home prefix: %v, %d requests", err, u.Requests())
	}
	if err := fetch("http://[2001:db8:9::5]:8080/logo.png"); err == nil || u.Requests() != 1 {
		t.Fatalf("logo outside the home prefixes: %v, %d requests", err, u.Requests())
	}
}

// TestLookupFailureResolvedOnce: a host name that does not resolve is asked once per proposal, not
// once per channel. A list of thousands of channels on one host that the resolver cannot answer
// would otherwise wait for the resolver once per channel, inside the request that added the source.
func TestLookupFailureResolvedOnce(t *testing.T) {
	e := listFixture(t)
	var mu sync.Mutex
	asked := map[string]int{}
	e.s.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		mu.Lock()
		defer mu.Unlock()
		asked[host]++
		return nil, errors.New("no such host")
	}
	if err := e.s.reloadAdopting(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.ListGrants(t.Context()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// reloadAdopting and ListGrants each resolve once: the address of the list and its five
	// channels share the host liste.example.
	if asked["liste.example"] != 2 {
		t.Fatalf("asked %v", asked)
	}
}
