//go:build livetest

// Package livetest is the source simulator of live TV (concept 28, test plan 17 section 2.1,
// build step 0.7): an HTTP server on 127.0.0.1 that offers what IPTV sources offer and fails on
// command. It plays transport stream loops as endless HTTP-TS streams and as live HLS with TS
// segments (media and master playlists), answers like an Xtream panel (player_api.php,
// /live/<user>/<pass>/<id>.ts and .m3u8, get.php), serves M3U corpora (large, broken, hostile),
// logos, redirects (chains, loops, to private targets, https to http) and hostile playlists. It
// counts every request, connection and byte per path, models sources that allow only one
// connection (pattern A: refuse the next one, pattern B: drop the older one, delayed release,
// foreign use) and injects faults (cut, stall, freeze, slow, burst on connect, status codes,
// timeout, no sound, packet loss, corrupt packets, discontinuity, parameter change). Sensor
// records attempted connections to forbidden targets at the dialer, and DNS answers a name with
// changing addresses.
//
// Everything is test code behind the build tag livetest: the release binary never contains it
// (security plan SM-26). Only tests and cmd/livesim import it. No name, address or credential in
// here belongs to a real source.
package livetest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Options configure a simulator.
type Options struct {
	// Addr is the listen address, default 127.0.0.1:0 (a free port).
	Addr string
	// TLSAddr, when set, opens a second listener with HTTPS and a self-signed certificate (see
	// CertPool), for redirects from https to http.
	TLSAddr string
	// Speed runs the simulator's clock faster than real time (default 1): streams, playlists,
	// fault durations and release delays all follow it, so a test sees a minute of live TV in a
	// few seconds.
	Speed float64
	// Control serves the HTTP control API below /_sim/ (cmd/livesim turns it on).
	Control bool
}

// Sim is a running simulator.
type Sim struct {
	opts   Options
	ln     net.Listener
	tlsLn  net.Listener
	srv    *http.Server
	tlsSrv *http.Server
	pool   *x509.CertPool
	start  time.Time
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	channels map[string]*channel
	order    []string
	access   map[string]*access
	xtream   Xtream
	lists    map[string]string // M3U alias -> corpus
	paths    map[string]*PathStats
	reqs     map[string][]Request
	conns    map[*conn]struct{}
	tcp      TCPStats
	hits     map[string]int        // stateful hostile cases
	guides   map[string]guideAlias // XMLTV aliases (xmltv_serve.go)
}

// Request is one request the simulator answered, with its headers (test plan 2.1 "Anfragen mit
// Kopfzeilen").
type Request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Remote string
	TLS    bool
	At     time.Duration // simulator time
}

// PathStats counts what one path (or one channel) saw.
type PathStats struct {
	Requests int   `json:"requests"` // requests answered, each its own connection
	Open     int   `json:"open"`     // still open now
	MaxOpen  int   `json:"maxOpen"`  // most open at the same time
	Closed   int   `json:"closed"`
	Rejected int   `json:"rejected"` // answered with an error status, refused or aborted
	Evicted  int   `json:"evicted"`  // dropped by pattern B
	Bytes    int64 `json:"bytes"`    // body and head bytes sent
}

// TCPStats counts the TCP connections of both listeners.
type TCPStats struct {
	Accepted int `json:"accepted"`
	Open     int `json:"open"`
}

const maxRequests = 200 // kept per path

// Start starts a simulator.
func Start(o Options) (*Sim, error) {
	if o.Addr == "" {
		o.Addr = "127.0.0.1:0"
	}
	if o.Speed <= 0 {
		o.Speed = 1
	}
	s := &Sim{
		opts:     o,
		start:    time.Now(),
		channels: map[string]*channel{},
		access:   map[string]*access{},
		lists:    map[string]string{},
		paths:    map[string]*PathStats{},
		reqs:     map[string][]Request{},
		conns:    map[*conn]struct{}{},
		hits:     map[string]int{},
		xtream:   Xtream{User: XtreamUser, Pass: XtreamPass},
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	lc := net.ListenConfig{}
	ln, err := lc.Listen(s.ctx, "tcp", o.Addr)
	if err != nil {
		return nil, err
	}
	s.ln = ln
	s.srv = s.server()
	s.wg.Add(1)
	go func() { defer s.wg.Done(); _ = s.srv.Serve(ln) }()
	if o.TLSAddr != "" {
		cert, pool, err := selfSigned()
		if err != nil {
			_ = ln.Close()
			return nil, err
		}
		tln, err := lc.Listen(s.ctx, "tcp", o.TLSAddr)
		if err != nil {
			_ = ln.Close()
			return nil, err
		}
		s.pool = pool
		s.tlsLn = tln
		s.tlsSrv = s.server()
		s.tlsSrv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		s.wg.Add(1)
		go func() { defer s.wg.Done(); _ = s.tlsSrv.ServeTLS(tln, "", "") }()
	}
	return s, nil
}

func (s *Sim) server() *http.Server {
	return &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
		// HTTP/1.1 only: every answer takes over its connection, so a cut is a real cut.
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){},
		ConnState:    s.connState,
		BaseContext:  func(net.Listener) context.Context { return s.ctx },
	}
}

func (s *Sim) connState(_ net.Conn, st http.ConnState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch st {
	case http.StateNew:
		s.tcp.Accepted++
		s.tcp.Open++
	case http.StateClosed:
		s.tcp.Open--
	case http.StateHijacked:
		// counted down in conn.Close
	}
}

// Addr is the host:port of the HTTP listener.
func (s *Sim) Addr() string { return s.ln.Addr().String() }

// URL returns the http URL of path.
func (s *Sim) URL(path string) string { return "http://" + s.Addr() + path }

// TLSURL returns the https URL of path ("" without a TLS listener).
func (s *Sim) TLSURL(path string) string {
	if s.tlsLn == nil {
		return ""
	}
	return "https://" + s.tlsLn.Addr().String() + path
}

// CertPool trusts the certificate of the TLS listener (nil without one).
func (s *Sim) CertPool() *x509.CertPool { return s.pool }

// Now is the simulator's clock: the time since Start, times Speed.
func (s *Sim) Now() time.Duration {
	return time.Duration(float64(time.Since(s.start)) * s.opts.Speed)
}

// real converts a simulator duration into wall time.
func (s *Sim) real(d time.Duration) time.Duration { return time.Duration(float64(d) / s.opts.Speed) }

// sleep waits d of simulator time; false when ctx ended first.
func (s *Sim) sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(s.real(d))
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Close stops the simulator and cuts every connection.
func (s *Sim) Close() {
	s.cancel()
	_ = s.srv.Close()
	if s.tlsSrv != nil {
		_ = s.tlsSrv.Close()
	}
	s.mu.Lock()
	for c := range s.conns {
		_ = c.Conn.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Stats returns the counters of path.
func (s *Sim) Stats(path string) PathStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.paths[path]; p != nil {
		return *p
	}
	return PathStats{}
}

// AllStats returns the counters of every path that was asked for.
func (s *Sim) AllStats() map[string]PathStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]PathStats, len(s.paths))
	for k, v := range s.paths {
		out[k] = *v
	}
	return out
}

// ChannelStats returns the counters of a channel over all its paths (HTTP-TS, HLS, Xtream).
func (s *Sim) ChannelStats(name string) PathStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.channels[name]; ch != nil {
		return ch.stats
	}
	return PathStats{}
}

// TCP returns the TCP connection counters.
func (s *Sim) TCP() TCPStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tcp
}

// Requests returns the last requests of path, oldest first.
func (s *Sim) Requests(path string) []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs[path])
}

// ResetStats clears all counters and recorded requests (open connections stay open and count on).
func (s *Sim) ResetStats() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, p := range s.paths {
		s.paths[k] = &PathStats{Open: p.Open, MaxOpen: p.Open}
	}
	s.reqs = map[string][]Request{}
	for _, ch := range s.channels {
		ch.stats = PathStats{Open: ch.stats.Open, MaxOpen: ch.stats.Open}
	}
	for _, a := range s.access {
		a.stats = AccessStats{Open: len(a.open)}
	}
	s.tcp.Accepted = 0
	s.hits = map[string]int{}
}

// conn is one hijacked connection: every answer of the simulator takes over its connection and
// closes it when done, so the counters see connections, and a cut is a cut.
type conn struct {
	net.Conn
	s      *Sim
	path   string
	ch     *channel
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

func (c *conn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.s.mu.Lock()
	c.s.paths[c.path].Bytes += int64(n)
	if c.ch != nil {
		c.ch.stats.Bytes += int64(n)
	}
	c.s.mu.Unlock()
	return n, err
}

// Close closes the connection once; the handler still counts it as closed when it returns.
func (c *conn) Close() error {
	c.once.Do(func() {
		c.cancel()
		_ = c.Conn.Close()
	})
	return nil
}

func (s *Sim) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if s.opts.Control && strings.HasPrefix(r.URL.Path, "/_sim/") {
		s.control(w, r)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no hijack", http.StatusInternalServerError)
		return
	}
	nc, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	path := r.URL.Path
	ctx, cancel := context.WithCancel(s.ctx)
	c := &conn{Conn: nc, s: s, path: path, ctx: ctx, cancel: cancel}
	s.mu.Lock()
	p := s.paths[path]
	if p == nil {
		p = &PathStats{}
		s.paths[path] = p
	}
	p.Requests++
	p.Open++
	p.MaxOpen = max(p.MaxOpen, p.Open)
	rs := append(s.reqs[path], Request{
		Method: r.Method, Path: path, Query: r.URL.RawQuery, Header: r.Header.Clone(),
		Remote: r.RemoteAddr, TLS: r.TLS != nil, At: s.Now(),
	})
	if len(rs) > maxRequests {
		rs = rs[len(rs)-maxRequests:]
	}
	s.reqs[path] = rs
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	// The client sends nothing more after its request; a read that ends means it hung up.
	go func() {
		_, _ = io.Copy(io.Discard, rw.Reader)
		cancel()
	}()
	defer func() {
		_ = c.Close()
		s.mu.Lock()
		p.Open--
		p.Closed++
		if c.ch != nil {
			c.ch.stats.Open--
			c.ch.stats.Closed++
			delete(c.ch.conns, c)
		}
		delete(s.conns, c)
		s.tcp.Open--
		s.mu.Unlock()
	}()
	s.route(c, r)
}

// attach counts c for channel ch as well.
func (s *Sim) attach(c *conn, ch *channel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.ch = ch
	ch.stats.Requests++
	ch.stats.Open++
	ch.stats.MaxOpen = max(ch.stats.MaxOpen, ch.stats.Open)
	ch.conns[c] = struct{}{}
}

func (s *Sim) route(c *conn, r *http.Request) {
	path := r.URL.Path
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch {
	case parts[0] == "ts" && len(parts) >= 2:
		s.serveTS(c, r, parts[1], "")
	case parts[0] == "hls" && len(parts) >= 3 && parts[1] == "hostile":
		s.serveHostile(c, r, strings.TrimSuffix(parts[2], ".m3u8"))
	case parts[0] == "hls" && len(parts) == 3:
		s.serveHLS(c, r, parts[1], parts[2])
	case path == "/player_api.php":
		s.serveXtreamAPI(c, r)
	case path == "/get.php":
		s.serveXtreamM3U(c, r)
	case path == "/xmltv.php":
		s.serveXtreamXMLTV(c, r)
	case parts[0] == "epg" && len(parts) == 2:
		s.serveGuide(c, r, parts[1])
	case parts[0] == "live" && len(parts) == 4:
		s.serveXtreamStream(c, r, parts[1], parts[2], parts[3])
	case parts[0] == "m3u" && len(parts) == 2:
		s.serveM3U(c, r, strings.TrimSuffix(parts[1], ".m3u"))
	case parts[0] == "logo" && len(parts) == 2:
		s.serveLogo(c, strings.TrimSuffix(parts[1], ".png"))
	case parts[0] == "redirect":
		s.serveRedirect(c, r, parts[1:])
	case parts[0] == "status" && len(parts) == 2:
		s.serveStatus(c, parts[1])
	default:
		s.reject(c, http.StatusNotFound, "not found")
	}
}

// head writes a status line and headers; extra holds whole lines with CRLF.
func head(c *conn, code int, contentType string, length int, extra string) error {
	h := fmt.Sprintf("HTTP/1.1 %d %s\r\n", code, http.StatusText(code))
	if contentType != "" {
		h += "Content-Type: " + contentType + "\r\n"
	}
	if length >= 0 {
		h += fmt.Sprintf("Content-Length: %d\r\n", length)
	}
	h += "Connection: close\r\nCache-Control: no-cache\r\n" + extra + "\r\n"
	_, err := io.WriteString(c, h)
	return err
}

// body answers code with a whole body.
func body(c *conn, code int, contentType string, b []byte, extra string) {
	if head(c, code, contentType, len(b), extra) == nil {
		_, _ = c.Write(b)
	}
}

// reject answers an error status and counts it as rejected.
func (s *Sim) reject(c *conn, code int, msg string) {
	s.countReject(c)
	body(c, code, "text/plain; charset=utf-8", []byte(msg+"\n"), "")
}

func (s *Sim) countReject(c *conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths[c.path].Rejected++
	if c.ch != nil {
		c.ch.stats.Rejected++
	}
}

// loginPage is what a provider sends instead of a list or a stream when it wants a login.
const loginPage = `<!DOCTYPE html><html><head><title>Login</title></head><body><form method="post" action="/login">` +
	`<input name="username"><input name="password" type="password"><button>Login</button></form></body></html>`

func (s *Sim) serveStatus(c *conn, code string) {
	var n int
	if _, err := fmt.Sscanf(code, "%d", &n); err != nil || n < 200 || n > 599 {
		s.reject(c, http.StatusBadRequest, "bad status")
		return
	}
	if n >= 400 {
		s.countReject(c)
	}
	body(c, n, "text/plain; charset=utf-8", []byte(http.StatusText(n)+"\n"), "")
}

// waitClosed blocks until the client hangs up or the simulator stops (a timeout with no answer).
func waitClosed(c *conn) { <-c.ctx.Done() }

var errClosed = errors.New("livetest: connection closed")

// writeAll writes b unless the connection is gone.
func writeAll(c *conn, b []byte) error {
	if c.ctx.Err() != nil {
		return errClosed
	}
	_, err := c.Write(b)
	return err
}
