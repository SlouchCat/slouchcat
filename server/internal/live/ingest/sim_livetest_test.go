//go:build livetest

package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// env is one simulator with the target sensor behind the guard: the sensor stops and counts
// every connection the guard let through to anything but the simulator itself, so a count of 0
// proves that no forbidden target was dialled (test plan 2.1).
type env struct {
	sim    *livetest.Sim
	sensor *livetest.Sensor
	allow  map[netip.AddrPort]bool
}

func newEnv(t *testing.T, speed float64, chans ...livetest.Channel) *env {
	t.Helper()
	sim, err := livetest.Start(livetest.Options{Speed: speed, TLSAddr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Close)
	if len(chans) == 0 {
		chans = []livetest.Channel{{Name: "a"}}
	}
	for _, c := range chans {
		if c.Loop == nil {
			l, err := livetest.ParseLoop(c.Name, livetest.Synthetic(livetest.SynthOptions{GOP: time.Second}))
			if err != nil {
				t.Fatal(err)
			}
			c.Loop = l
		}
		if err := sim.AddChannel(c); err != nil {
			t.Fatal(err)
		}
	}
	e := &env{sim: sim, allow: map[netip.AddrPort]bool{}}
	for _, raw := range []string{sim.URL("/"), sim.TLSURL("/")} {
		ap := netip.MustParseAddrPort(mustURL(t, raw).Host)
		remove, err := netguard.AllowTestTarget(ap)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(remove)
		e.allow[ap] = true
	}
	e.sensor = livetest.NewSensor(func(ap netip.AddrPort) bool { return !e.allow[ap] })
	testRootCAs = sim.CertPool()
	return e
}

func (e *env) client(t *testing.T, cfg Config) *Client {
	t.Helper()
	cfg.next = e.sensor.Control(nil)
	c := NewClient(cfg)
	t.Cleanup(c.Close)
	return c
}

func newHub(t *testing.T) *hub.Hub {
	t.Helper()
	h, err := hub.New(hub.Config{Bytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(nil) })
	return h
}

// receive runs one receive of target until it ends or until running, then for extra more.
func receive(t *testing.T, c *Client, tg Target, o Options, h *hub.Hub, extra time.Duration) (error, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	running := make(chan struct{})
	prev := o.Events.Running
	o.Events.Running = func() {
		call(prev)
		close(running)
	}
	r, err := New(c, tg, o)
	if err != nil {
		return err, false
	}
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, h) }()
	select {
	case err := <-done:
		return err, false
	case <-running:
	}
	select {
	case err := <-done:
		return err, true
	case <-time.After(extra):
	}
	cancel()
	return <-done, true
}

func target(t *testing.T, raw string) Target {
	return Target{URL: mustURL(t, raw)}
}

func wantCode(t *testing.T, what string, err error, want ...Code) {
	t.Helper()
	got := CodeOf(err)
	for _, w := range want {
		if got == w {
			return
		}
	}
	t.Errorf("%s: %v (code %q), want %v", what, err, got, want)
}

func (e *env) noForbidden(t *testing.T) {
	t.Helper()
	if n := e.sensor.Count(); n != 0 {
		t.Errorf("%d connections to forbidden targets: %v", n, e.sensor.Attempts())
	}
}

// HTTP-TS into the hub: events in order, tables and keyframes in the ring, a second receive
// into the same hub is a discontinuity, after a source change a new section.
func TestHTTPTSIntoHub(t *testing.T) {
	e := newEnv(t, 4)
	c := e.client(t, Config{})
	h := newHub(t)
	var order []string
	o := Options{Events: Events{
		Connect:   func() { order = append(order, "connect") },
		Format:    func(f Format) { order = append(order, string(f)) },
		FirstByte: func() { order = append(order, "first") },
		Running:   func() { order = append(order, "running") },
	}}
	err, ran := receive(t, c, target(t, e.sim.URL("/ts/a")), o, h, 500*time.Millisecond)
	if !ran {
		t.Fatalf("not running: %v", err)
	}
	wantCode(t, "stopped receive", err, CodeStopped)
	if strings.Join(order, ",") != "connect,ts,first,running" {
		t.Errorf("events %v", order)
	}
	st := h.Stats()
	if st.Bytes == 0 || st.Keyframes == 0 || !st.HaveProgram {
		t.Fatalf("hub %+v", st)
	}
	if _, ran := receive(t, c, target(t, e.sim.URL("/ts/a")), Options{}, h, 0); !ran {
		t.Fatal("second receive not running")
	}
	if d := h.Stats().Discontinuities; d < 1 {
		t.Errorf("discontinuities %d after a new connection", d)
	}
	if _, ran := receive(t, c, target(t, e.sim.URL("/ts/a")), Options{NewSource: true}, h, 0); !ran {
		t.Fatal("third receive not running")
	}
	if s := h.Stats().Sections; s < 1 {
		t.Errorf("sections %d after a new source", s)
	}
	e.noForbidden(t)
}

// HLS: media playlist, master playlist (best variant), Xtream as HTTP-TS and HLS. AK-L-249: the
// panel names a foreign server in server_info; the receiver only ever asks the entered host.
func TestHLSAndXtream(t *testing.T) {
	e := newEnv(t, 8, livetest.Channel{Name: "a", Variants: []string{"b"}}, livetest.Channel{Name: "b"})
	e.sim.SetXtream(livetest.Xtream{ForeignServer: true})
	c := e.client(t, Config{})
	for _, raw := range []string{"/hls/a/index.m3u8", "/hls/a/master.m3u8"} {
		h := newHub(t)
		err, ran := receive(t, c, target(t, e.sim.URL(raw)), Options{}, h, 300*time.Millisecond)
		if !ran {
			t.Fatalf("%s: %v", raw, err)
		}
		if st := h.Stats(); st.Keyframes == 0 {
			t.Errorf("%s: hub %+v", raw, st)
		}
	}
	if e.sim.Stats("/hls/b/index.m3u8").Requests == 0 && e.sim.Stats("/hls/a/index.m3u8").Requests == 0 {
		t.Error("master playlist: no variant loaded")
	}
	for _, hls := range []bool{false, true} {
		e.sim.ResetStats()
		r, err := NewXtream(c, Xtream{Base: mustURL(t, e.sim.URL("/")), Username: livetest.XtreamUser,
			Password: livetest.XtreamPass, StreamID: 1, HLS: hls}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		h := newHub(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		running := make(chan struct{})
		rr := r.(*receiver)
		rr.o.Events.Running = func() { close(running) }
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx, h) }()
		select {
		case <-running:
		case err := <-done:
			t.Fatalf("xtream hls=%v: %v", hls, err)
		}
		cancel()
		wantCode(t, "cancelled receive", <-done, CodeStopped)
		for path := range e.sim.AllStats() {
			if !strings.HasPrefix(path, "/live/") && !strings.HasPrefix(path, "/hls/") && !strings.HasPrefix(path, "/ts/") {
				t.Errorf("xtream hls=%v asked %s", hls, path)
			}
		}
		if strings.Contains(r.Site(), "panel.example.invalid") {
			t.Errorf("site %s", r.Site())
		}
	}
	e.noForbidden(t)
}

// AK-L-031, AK-L-230 (forbidden half), AK-L-232, AK-L-235: no stage of a fetch reaches a
// forbidden target: the channel itself, a redirect, a variant, a segment, a key. Every refused
// target has the same code, and the sensor counts 0 connections.
func TestForbiddenTargets(t *testing.T) {
	e := newEnv(t, 8)
	c := e.client(t, Config{})
	direct := append([]string{
		"http://192.168.1.20:22/live.ts", "http://192.168.1.1:80/live.ts", "http://127.0.0.1:8096/live.ts",
		"http://169.254.169.254:80/latest/meta-data/", "http://172.17.0.1:2375/live.ts",
		"http://[64:ff9b:1::c0a8:101]/live.ts", "http://[2001:0:4136:e378:8000:63bf:3fff:fdd2]/live.ts",
		"http://[::ffff:0:c0a8:101]/live.ts", "http://192.0.0.8/live.ts", "http://240.0.0.1/live.ts",
	}, livetest.Forbidden...)
	for _, raw := range direct {
		err, _ := receive(t, c, target(t, raw), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
		wantCode(t, raw, err, CodeLocalNotAllowed)
	}
	for _, f := range livetest.Forbidden {
		raw := e.sim.URL("/redirect/to?url=" + url.QueryEscape(f))
		err, _ := receive(t, c, target(t, raw), Options{FirstByte: 2 * time.Second}, newHub(t), 0)
		wantCode(t, "redirect to "+f, err, CodeLocalNotAllowed)
	}
	for kind := range livetest.PrivateTargets {
		err, _ := receive(t, c, target(t, e.sim.URL("/redirect/private/"+kind)), Options{}, newHub(t), 0)
		wantCode(t, "redirect private "+kind, err, CodeLocalNotAllowed)
	}
	for name, want := range map[string]Code{
		"forbidden-segment": CodeLocalNotAllowed, "redirect-segment": CodeLocalNotAllowed,
		"forbidden-variant": CodeLocalNotAllowed, "bad-scheme": CodeUnsupportedScheme,
		"forbidden-key": CodeUnsupported,
	} {
		err, _ := receive(t, c, target(t, e.sim.URL("/hls/hostile/"+name+".m3u8")), Options{FirstByte: 3 * time.Second}, newHub(t), 0)
		wantCode(t, name, err, want)
	}
	// AES-128 is stage W: the key is never fetched, the segment never played.
	if n := e.sim.Stats("/hls/a/1000.ts").Requests; n != 0 {
		t.Errorf("segment of the key playlist fetched %d times", n)
	}
	e.noForbidden(t)

	// AK-L-235: 500 entries on 10.0.0.1-250, ports 1 and 2: one state for all, no attempt.
	codes := map[Code]int{}
	for i := 1; i <= 250; i++ {
		for port := 1; port <= 2; port++ {
			u := &url.URL{Scheme: "http", Host: netip.AddrPortFrom(netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}), uint16(port)).String(), Path: "/live.ts"}
			err, _ := receive(t, c, Target{URL: u}, Options{}, newHub(t), 0)
			codes[CodeOf(err)]++
		}
	}
	if len(codes) != 1 || codes[CodeLocalNotAllowed] != 500 {
		t.Errorf("states of 500 home network entries: %v", codes)
	}
	e.noForbidden(t)
}

// AK-L-233 (SM-04, E-28-05 (a)): https to http always ends the fetch; a redirect to another
// origin drops Authorization, Cookie and own headers; at most five hops; no loop.
func TestRedirects(t *testing.T) {
	e := newEnv(t, 8)
	c := e.client(t, Config{})
	secret := Target{
		Header:   http.Header{"X-Token": {"geheim-token"}, "Cookie": {"geheim-cookie=1"}},
		Username: "geheim-user", Password: "geheim-pass",
	}
	tls := mustURL(t, e.sim.TLSURL("/"))
	secret.Origins, secret.Secure = []string{Origin(tls)}, true

	tg := secret
	tg.URL = mustURL(t, e.sim.TLSURL("/redirect/downgrade/ts/a"))
	err, _ := receive(t, c, tg, Options{}, newHub(t), 0)
	wantCode(t, "https to http", err, CodeHTTPSDowngrade)
	if n := e.sim.Stats("/ts/a").Requests; n != 0 {
		t.Errorf("http target reached %d times after a downgrade", n)
	}

	// https://127.0.0.1:<tls> to https://localhost:<tls>: another origin (other host).
	other := "https://localhost:" + tls.Port() + "/ts/a"
	tg.URL = mustURL(t, e.sim.TLSURL("/redirect/to?url="+url.QueryEscape(other)))
	if _, ran := receive(t, c, tg, Options{}, newHub(t), 0); !ran {
		t.Fatal("redirect to another https origin not running")
	}
	first := e.sim.Requests("/redirect/to")
	if len(first) == 0 || first[0].Header.Get("X-Token") != "geheim-token" || first[0].Header.Get("Authorization") == "" {
		t.Errorf("own origin lacks its headers: %v", first)
	}
	for _, r := range e.sim.Requests("/ts/a") {
		for _, h := range []string{"X-Token", "Cookie", "Authorization", "Referer"} {
			if r.Header.Get(h) != "" {
				t.Errorf("foreign origin received %s", h)
			}
		}
	}

	for hops, want := range map[int]Code{5: "", 6: CodeRedirectLimit} {
		err, ran := receive(t, c, target(t, e.sim.URL("/redirect/"+string(rune('0'+hops))+"/ts/a")), Options{}, newHub(t), 0)
		if want == "" && !ran {
			t.Errorf("%d hops: %v", hops, err)
		}
		if want != "" {
			wantCode(t, "six hops", err, want)
		}
	}
	for _, p := range []string{"/redirect/loop", "/redirect/pingpong/a"} {
		err, _ := receive(t, c, target(t, e.sim.URL(p)), Options{}, newHub(t), 0)
		wantCode(t, p, err, CodeRedirectLoop)
	}
	err, _ = receive(t, c, target(t, e.sim.URL("/redirect/to?url="+url.QueryEscape("file:///etc/passwd"))), Options{}, newHub(t), 0)
	wantCode(t, "redirect to file", err, CodeUnsupportedScheme)
	e.noForbidden(t)
}

// AK-L-234 (SM-05): a name that answers 203.0.113.5 and 192.168.1.1 in turn; 100 connections.
// The guard checks the address dialled after each lookup: 192.168.1.1 is reached by none.
func TestDNSRebinding(t *testing.T) {
	e := newEnv(t, 8)
	dns, err := livetest.StartDNS(netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("192.168.1.1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dns.Close)
	c := e.client(t, Config{resolver: dns.Resolver()})
	refused := 0
	for range 100 {
		err, _ := receive(t, c, target(t, "http://rebind.example.invalid/live.ts"), Options{}, newHub(t), 0)
		if CodeOf(err) == CodeLocalNotAllowed {
			refused++
		}
	}
	public := 0
	for _, a := range e.sensor.Attempts() {
		ap := netip.MustParseAddrPort(a.Address)
		switch ap.Addr().String() {
		case "192.168.1.1":
			t.Errorf("192.168.1.1 reached the dialler: %v", a)
		case "203.0.113.5":
			public++ // public, so the guard let it through; the sensor stopped it
		}
	}
	if refused == 0 || public == 0 || refused+public < 100 {
		t.Errorf("refused %d, public %d of 100 (dns queries %d)", refused, public, dns.Queries())
	}
}

// AK-L-236 (SM-07): target duration 0 and huge, loops, depth, 40 variants, an oversize list and
// an HTML answer end with a stable code; reloads at most one per second; a segment over the
// limit is cut off.
func TestHLSLimits(t *testing.T) {
	long, err := livetest.ParseLoop("big", livetest.Synthetic(livetest.SynthOptions{Duration: 40 * time.Second, GOP: 10 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, 8, livetest.Channel{Name: "a"}, livetest.Channel{Name: "big", Loop: long, Segment: 20 * time.Second})
	c := e.client(t, Config{})
	for name, want := range map[string]Code{
		"target-zero": CodePlaylistInvalid, "target-huge": CodePlaylistInvalid, "loop": CodeRedirectLoop,
		"deep": CodePlaylistInvalid, "many-variants": CodePlaylistInvalid, "oversize": CodeTooLarge,
		"html": CodeNotAStream, "empty": CodeClosedEarly,
	} {
		err, _ := receive(t, c, target(t, e.sim.URL("/hls/hostile/"+name+".m3u8")), Options{}, newHub(t), 0)
		wantCode(t, name, err, want, CodeNotAStream)
		if name != "empty" {
			wantCode(t, name, err, want)
		}
	}
	// Reloads: at the earliest after max(1 s, half the target duration).
	e.sim.ResetStats()
	start := time.Now()
	if _, ran := receive(t, c, target(t, e.sim.URL("/hls/a/index.m3u8")), Options{}, newHub(t), 2500*time.Millisecond); !ran {
		t.Fatal("hls not running")
	}
	if n, limit := e.sim.Stats("/hls/a/index.m3u8").Requests, int(time.Since(start)/time.Second)+1; n > limit {
		t.Errorf("%d playlist loads in %v", n, time.Since(start))
	}
	old := segmentLimit
	segmentLimit = 1 << 20
	t.Cleanup(func() { segmentLimit = old })
	err, _ = receive(t, c, target(t, e.sim.URL("/hls/big/index.m3u8")), Options{Running: 20 * time.Second}, newHub(t), 0)
	wantCode(t, "segment over the limit", err, CodeTooLarge)
	e.noForbidden(t)
}

// AK-L-176, AK-L-273 (SM-44, 05 2.5): SAMPLE-AES, FairPlay, Widevine and a session key are DRM;
// nothing is fetched or played, no key address is asked.
func TestDRM(t *testing.T) {
	e := newEnv(t, 8)
	c := e.client(t, Config{})
	for _, name := range []string{"drm-sample-aes", "drm-fairplay", "drm-widevine", "drm-session-key"} {
		err, ran := receive(t, c, target(t, e.sim.URL("/hls/hostile/"+name+".m3u8")), Options{}, newHub(t), 0)
		wantCode(t, name, err, CodeDRM)
		if ran {
			t.Errorf("%s played", name)
		}
	}
	for _, p := range []string{"/hls/a/1000.ts", "/hls/a/index.m3u8"} {
		if n := e.sim.Stats(p).Requests; n != 0 {
			t.Errorf("%s fetched %d times behind DRM", p, n)
		}
	}
	e.noForbidden(t)
}

// AK-L-039, AK-L-097, AK-L-244: the simulator sees exactly the configured headers, the
// User-Agent and the basic authentication; no error text carries a test value.
func TestSecretsAndErrorTexts(t *testing.T) {
	e := newEnv(t, 8, livetest.Channel{Name: "a"}, livetest.Channel{Name: "f"})
	c := e.client(t, Config{})
	plain := mustURL(t, e.sim.URL("/"))
	values := []string{"geheim-user", "geheim-pass", "geheim-token", "geheim-query", "geheim-path"}
	tg := Target{
		URL:       mustURL(t, e.sim.URL("/ts/a/geheim-path?token=geheim-query")),
		Origins:   []string{Origin(plain)},
		Header:    http.Header{"X-Token": {"geheim-token"}},
		Username:  "geheim-user",
		Password:  "geheim-pass",
		UserAgent: "Testagent/2.0",
	}
	if _, ran := receive(t, c, tg, Options{}, newHub(t), 0); !ran {
		t.Fatal("not running")
	}
	reqs := e.sim.Requests("/ts/a/geheim-path")
	if len(reqs) != 1 {
		t.Fatalf("requests %v", reqs)
	}
	got := reqs[0].Header
	u, p, ok := (&http.Request{Header: got}).BasicAuth()
	if got.Get("X-Token") != "geheim-token" || got.Get("User-Agent") != "Testagent/2.0" || !ok || u != "geheim-user" || p != "geheim-pass" {
		t.Errorf("headers %v", got)
	}
	for name := range got {
		switch name {
		case "X-Token", "User-Agent", "Authorization", "Accept", "Accept-Encoding":
		default:
			t.Errorf("unexpected header %s", name)
		}
	}
	// Failures of every kind; no text names a test value.
	faults := []livetest.Fault{{Status: 401}, {Status: 403}, {Status: 429}, {Status: 503}, {Abort: true}, {HTML: true}, {Stall: true}, {CutAfter: time.Second}}
	for _, f := range faults {
		if err := e.sim.SetFault("f", f); err != nil {
			t.Fatal(err)
		}
		tg.URL = mustURL(t, e.sim.URL("/ts/f/geheim-path?token=geheim-query"))
		err, _ := receive(t, c, tg, Options{Stall: time.Second, FirstByte: 3 * time.Second}, newHub(t), 5*time.Second)
		if err == nil {
			t.Fatalf("%+v: no error", f)
		}
		for _, v := range values {
			if strings.Contains(err.Error(), v) {
				t.Errorf("%+v: error text %q names %s", f, err.Error(), v)
			}
		}
		if CodeOf(err) == "" {
			t.Errorf("%+v: no stable code: %v", f, err)
		}
	}
	e.noForbidden(t)
}

// AK-L-348 (SM-54, RT-14): an https source's secrets never go to http on the same host or to
// another port, also when the http origin is in its list.
func TestHTTPSSecretsStayOnHTTPS(t *testing.T) {
	e := newEnv(t, 8)
	second := newEnv(t, 8)
	c := e.client(t, Config{})
	tlsU := mustURL(t, e.sim.TLSURL("/"))
	base := Target{Secure: true, Header: http.Header{"X-Token": {"geheim-token"}}, Username: "u1", Password: "p1",
		Origins: []string{Origin(tlsU), Origin(mustURL(t, e.sim.URL("/")))}}
	for _, raw := range []string{e.sim.URL("/ts/a"), second.sim.TLSURL("/ts/a")} {
		tg := base
		tg.URL = mustURL(t, raw)
		c := c
		if strings.HasPrefix(raw, second.sim.TLSURL("")) {
			testRootCAs = second.sim.CertPool()
			c = second.client(t, Config{})
		}
		if _, ran := receive(t, c, tg, Options{}, newHub(t), 0); !ran {
			t.Fatalf("%s not running", raw)
		}
	}
	for _, r := range append(e.sim.Requests("/ts/a"), second.sim.Requests("/ts/a")...) {
		if r.Header.Get("X-Token") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("secrets went to %v (tls %v)", r.Remote, r.TLS)
		}
	}
	e.noForbidden(t)
	second.noForbidden(t)
}

// AK-L-355: an HTML page (a video platform) and a channel list are «kein Senderstrom».
func TestNotAStream(t *testing.T) {
	e := newEnv(t, 8, livetest.Channel{Name: "a"}, livetest.Channel{Name: "p"})
	if err := e.sim.SetFault("p", livetest.Fault{HTML: true}); err != nil {
		t.Fatal(err)
	}
	e.sim.SetList("liste", livetest.Corpus("valid-100"))
	c := e.client(t, Config{})
	for _, p := range []string{"/ts/p", "/m3u/liste.m3u", "/logo/1.png", "/status/200"} {
		err, _ := receive(t, c, target(t, e.sim.URL(p)), Options{}, newHub(t), 0)
		wantCode(t, p, err, CodeNotAStream, CodeClosedEarly)
		if p != "/status/200" {
			wantCode(t, p, err, CodeNotAStream)
		}
	}
	e.noForbidden(t)
}

// Patterns A and B of architecture 5.3 as error readings (the reaction is live.Service's):
// a refused second connection is a rejection, the older connection cut by the source ends as
// dropped after data.
func TestRejectionAndDrop(t *testing.T) {
	e := newEnv(t, 8, livetest.Channel{Name: "a", Access: "acc"})
	c := e.client(t, Config{})
	for code, want := range map[int]Code{403: CodeAuthRejected, 429: CodeRateLimited, -1: CodeClosedEarly} {
		e.sim.SetAccess("acc", livetest.Access{Mode: livetest.RejectNext, Code: code})
		ctx, cancel := context.WithCancel(t.Context())
		r, _ := New(c, target(t, e.sim.URL("/ts/a")), Options{})
		running := make(chan struct{})
		r.(*receiver).o.Events.Running = func() { close(running) }
		done := make(chan error, 1)
		go func() { done <- r.Run(ctx, newHub(t)) }()
		<-running
		err, _ := receive(t, c, target(t, e.sim.URL("/ts/a")), Options{}, newHub(t), 0)
		wantCode(t, "second connection", err, want)
		var ie *Error
		if !errors.As(err, &ie) || !ie.Rejection() {
			t.Errorf("code %d: not a rejection: %v", code, err)
		}
		cancel()
		wantCode(t, "cancelled receive", <-done, CodeStopped)
		time.Sleep(100 * time.Millisecond)
	}
	e.sim.SetAccess("acc", livetest.Access{Mode: livetest.DropOlder})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, _ := New(c, target(t, e.sim.URL("/ts/a")), Options{})
	running := make(chan struct{})
	r.(*receiver).o.Events.Running = func() { close(running) }
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, newHub(t)) }()
	<-running
	if _, ran := receive(t, c, target(t, e.sim.URL("/ts/a")), Options{}, newHub(t), 300*time.Millisecond); !ran {
		t.Fatal("newer connection not running")
	}
	err := <-done
	wantCode(t, "older connection", err, CodeDropped)
	var ie *Error
	if !errors.As(err, &ie) || !ie.AfterData || ie.Rejection() {
		t.Errorf("dropped: %+v", ie)
	}
}

// Deadlines and stalls (architecture 5.3 and 14.1): no answer, no bytes, no keyframe, a
// playlist that stops.
func TestDeadlines(t *testing.T) {
	e := newEnv(t, 4, livetest.Channel{Name: "a"}, livetest.Channel{Name: "f"})
	c := e.client(t, Config{})
	for name, c2 := range map[string]struct {
		fault livetest.Fault
		path  string
		want  Code
	}{
		"no answer":       {livetest.Fault{Timeout: true}, "/ts/f", CodeTimeout},
		"late first byte": {livetest.Fault{FirstByte: 20 * time.Second}, "/ts/f", CodeTimeout},
		"stall":           {livetest.Fault{Stall: true}, "/ts/f", CodeTimeout},
		"no keyframe":     {livetest.Fault{Freeze: true}, "/ts/f", CodeNoPicture},
		"playlist stops":  {livetest.Fault{FreezePlaylist: true}, "/hls/f/index.m3u8", CodeStalled},
	} {
		if err := e.sim.SetFault("f", c2.fault); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		err, _ := receive(t, c, target(t, e.sim.URL(c2.path)), Options{FirstByte: time.Second, Running: time.Second, Stall: time.Second}, newHub(t), 10*time.Second)
		wantCode(t, name, err, c2.want)
		if d := time.Since(start); d > 8*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
	// A stream that stalls after it ran.
	if err := e.sim.SetFault("f", livetest.Fault{}); err != nil {
		t.Fatal(err)
	}
	r, _ := New(c, target(t, e.sim.URL("/ts/f")), Options{Stall: time.Second})
	running := make(chan struct{})
	r.(*receiver).o.Events.Running = func() { close(running) }
	done := make(chan error, 1)
	go func() { done <- r.Run(t.Context(), newHub(t)) }()
	<-running
	if err := e.sim.SetFault("f", livetest.Fault{Stall: true}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "stall after running", <-done, CodeStalled)
}

// AK-L-231 (forbidden half), T-29, SM-02, SM-47: each source has its own transport; a closed
// client ends its running receive at once; a stale revision ends at the next request.
func TestClientPerSource(t *testing.T) {
	e := newEnv(t, 8)
	a := e.client(t, Config{})
	b := e.client(t, Config{})
	if a.tr == b.tr {
		t.Fatal("two sources share one transport")
	}
	if _, ran := receive(t, a, target(t, e.sim.URL("/ts/a")), Options{}, newHub(t), 0); !ran {
		t.Fatal("source a not running")
	}
	err, _ := receive(t, b, target(t, "http://192.168.1.20:9981/live.ts"), Options{}, newHub(t), 0)
	wantCode(t, "source b to the home network", err, CodeLocalNotAllowed)

	r, _ := New(a, target(t, e.sim.URL("/ts/a")), Options{})
	running := make(chan struct{})
	r.(*receiver).o.Events.Running = func() { close(running) }
	done := make(chan error, 1)
	go func() { done <- r.Run(t.Context(), newHub(t)) }()
	<-running
	closed := time.Now()
	a.Close()
	select {
	case err := <-done:
		wantCode(t, "closed client", err, CodeSourceChanged)
		if d := time.Since(closed); d > 5*time.Second {
			t.Errorf("receive ended %v after Close", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receive still running 5 s after Close")
	}
	// The rule revision changes while an HLS receive runs: the next request ends it.
	var stale atomic.Bool
	h := e.client(t, Config{Current: func() bool { return !stale.Load() }})
	r, _ = New(h, target(t, e.sim.URL("/hls/a/index.m3u8")), Options{})
	running = make(chan struct{})
	r.(*receiver).o.Events.Running = func() { close(running) }
	done = make(chan error, 1)
	go func() { done <- r.Run(t.Context(), newHub(t)) }()
	<-running
	stale.Store(true)
	select {
	case err := <-done:
		wantCode(t, "stale revision", err, CodeSourceChanged)
	case <-time.After(5 * time.Second):
		t.Fatal("hls receive still running 5 s after the revision changed")
	}
	e.noForbidden(t)
}

// Security 6.4 point 1: a panic below Run is caught at its root and becomes invalid data with
// the stack; the process lives on.
func TestPanicIsInvalidData(t *testing.T) {
	e := newEnv(t, 8)
	c := e.client(t, Config{})
	r, _ := New(c, target(t, e.sim.URL("/ts/a")), Options{Events: Events{FirstByte: func() { panic("broken") }}})
	err := r.Run(t.Context(), newHub(t))
	var ie *Error
	if !errors.As(err, &ie) || ie.Code != CodeInvalidData || len(ie.Stack) == 0 {
		t.Fatalf("panic: %v", err)
	}
}

// HLS: a discontinuity of the source and a jump of the media sequence reach the hub.
func TestHLSDiscontinuity(t *testing.T) {
	e := newEnv(t, 8)
	c := e.client(t, Config{})
	h := newHub(t)
	r, _ := New(c, target(t, e.sim.URL("/hls/a/index.m3u8")), Options{})
	running := make(chan struct{})
	r.(*receiver).o.Events.Running = func() { close(running) }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, h) }()
	<-running
	if err := e.sim.Jump("a", time.Hour); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for h.Stats().Discontinuities == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	wantCode(t, "cancelled receive", <-done, CodeStopped)
	if h.Stats().Discontinuities == 0 {
		t.Error("no discontinuity after a jump of the source")
	}
	// seq-jump: +20 on every load; the receiver starts again at the end.
	err, _ := receive(t, c, target(t, e.sim.URL("/hls/hostile/seq-jump.m3u8")), Options{FirstByte: 3 * time.Second}, newHub(t), 2*time.Second)
	if c := CodeOf(err); c == CodeInvalidData {
		t.Errorf("seq-jump: %v", err)
	}
	e.noForbidden(t)
}
