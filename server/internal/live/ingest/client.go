package ingest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Values of the client (architecture 14.1 and 14.9, security 4.1).
const (
	// maxHops bounds the redirects of one fetch together with the sublist levels above it.
	maxHops = 5
	// headerTimeout bounds the wait for the head of an answer (deadline 1 of a request).
	headerTimeout = 15 * time.Second
	// maxHeaderBytes bounds the head of an answer.
	maxHeaderBytes = 64 << 10
	dialTimeout    = 10 * time.Second
)

// Config sets up the client of one source and rule revision.
type Config struct {
	// Current reports whether the rule revision this client was made for is still the one in
	// the database (security 4.2 point 2). It is asked before every request (each HLS segment
	// is one); false ends the receive with CodeSourceChanged. nil: always current.
	Current func() bool

	// Rules are the fixed targets of the source in this rule revision and the network mode
	// (stage H, security 4.5): the guard lets a local address through only inside a target. The
	// zero value is the rule of a source without targets: public addresses only.
	Rules netguard.Rules

	// Test hooks of the package's own tests: next runs after the guard in the dialer (the
	// simulator's target sensor), resolver replaces the system resolver (DNS rebinding).
	next     func(network, address string, c syscall.RawConn) error
	resolver *net.Resolver
}

// Client is the network access of one source and rule revision (security 4.1 and 4.2): its own
// guarded dialer (netguard.Guard: public addresses and the source's fixed targets, checked at
// every connection after the name is resolved), its own HTTP transport (no pool shared with another source), no
// proxy from the environment, TLS always verified, no decompression, at most five redirects, only
// http and https, never from https to http, and on every change of origin only User-Agent and
// Accept. Close ends it: idle and running connections close and every receiver on it ends with
// CodeSourceChanged (T-29: within 5 s of a change of the source).
type Client struct {
	guard   *netguard.Guard
	tr      *http.Transport
	http    *http.Client
	current func() bool
	ctx     context.Context
	cancel  context.CancelFunc
}

// errSourceChanged is the cause of a request ended by Client.Close or a stale revision.
var errSourceChanged = errors.New("source changed")

// NewClient returns the client of a source.
func NewClient(cfg Config) *Client {
	c := &Client{guard: netguard.NewGuard(cfg.Rules), current: cfg.Current}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	d := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Resolver: cfg.resolver}
	c.tr = &http.Transport{
		Proxy:                  nil, // the guard checks the address it dials
		DialContext:            c.guard.DialContext(d, cfg.next),
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           8,
		MaxIdleConnsPerHost:    4,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  headerTimeout,
		MaxResponseHeaderBytes: maxHeaderBytes,
		DisableCompression:     true,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: rootCAs()},
	}
	c.http = &http.Client{Transport: c.tr, CheckRedirect: checkRedirect}
	return c
}

// Close ends the client: running requests are cancelled, idle connections closed. A closed
// client refuses every request with CodeSourceChanged.
func (c *Client) Close() {
	c.cancel()
	c.tr.CloseIdleConnections()
}

// fetch is the state of one fetch: the policy of its target, the hops used so far (shared with
// the sublists above it) and whether a connection was made.
type fetch struct {
	p         *policy
	hops      int
	connected atomic.Bool
}

type fetchKey struct{}

// answer is a 2xx answer of get. ctx is the context of its request; cancel ends the request
// with a cause (a stall), close releases it.
type answer struct {
	*http.Response
	ctx    context.Context
	cancel context.CancelCauseFunc
	unhook func() bool
}

func (a *answer) close() {
	_ = a.Body.Close()
	a.unhook()
	a.cancel(nil)
}

// get sends a GET for u on behalf of the target of p. hops are the levels already used above
// it (sublists). The answer is 2xx; anything else is an *Error. The caller closes the answer.
func (c *Client) get(ctx context.Context, p *policy, u *url.URL, hops int) (*answer, error) {
	site := siteOf(u)
	if c.ctx.Err() != nil || (c.current != nil && !c.current()) {
		return nil, &Error{Code: CodeSourceChanged, Site: site}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, &Error{Code: CodeUnsupportedScheme, Site: site}
	}
	if u.Hostname() == "" {
		return nil, &Error{Code: CodeInvalidTarget, Site: site}
	}
	if numericHost(u.Hostname()) {
		return nil, &Error{Code: CodeLocalNotAllowed, Site: site}
	}
	if u.User != nil {
		cp := *u
		cp.User = nil
		u = &cp
	}
	rctx, cancel := context.WithCancelCause(ctx)
	unhook := context.AfterFunc(c.ctx, func() { cancel(errSourceChanged) })
	f := &fetch{p: p, hops: hops}
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { f.connected.Store(true) }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(context.WithValue(rctx, fetchKey{}, f), trace),
		http.MethodGet, u.String(), nil)
	if err != nil {
		unhook()
		cancel(nil)
		return nil, &Error{Code: CodeInvalidTarget, Site: site}
	}
	req.Header = p.headersFor(u)
	resp, err := c.http.Do(req) //nolint:bodyclose // closed by answer.close, which every caller defers, or right below
	if err != nil {
		e := classify(rctx, err, site, f.connected.Load(), false)
		unhook()
		cancel(nil)
		return nil, e
	}
	a := &answer{Response: resp, ctx: rctx, cancel: cancel, unhook: unhook}
	if resp.StatusCode/100 != 2 {
		a.close()
		return nil, &Error{Code: statusCode(resp.StatusCode), Status: resp.StatusCode, Site: site}
	}
	return a, nil
}

// checkRedirect follows a redirect of a live fetch (security 4.6): at most maxHops together
// with the sublists, only http and https, never from https to http, never back to an address of
// the same chain, and the headers rebuilt for the new address, so a change of origin drops all
// but User-Agent, Accept and Accept-Encoding (the standard library would keep custom headers and
// set a Referer with the previous address).
func checkRedirect(req *http.Request, via []*http.Request) error {
	f, _ := req.Context().Value(fetchKey{}).(*fetch)
	if f == nil {
		return &Error{Code: CodeRedirectLimit}
	}
	site := siteOf(via[0].URL)
	f.hops++
	if f.hops > maxHops {
		return &Error{Code: CodeRedirectLimit, Site: site}
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return &Error{Code: CodeUnsupportedScheme, Site: site}
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
		return &Error{Code: CodeHTTPSDowngrade, Site: site}
	}
	req.URL.User = nil
	if numericHost(req.URL.Hostname()) {
		return &Error{Code: CodeLocalNotAllowed, Site: site}
	}
	f.connected.Store(false) // the next connection is the redirect's
	for _, v := range via {
		if v.URL.String() == req.URL.String() {
			return &Error{Code: CodeRedirectLoop, Site: site}
		}
	}
	req.Header = f.p.headersFor(req.URL) //nolint:gosec // G119: the headers are rebuilt for the new origin; secrets only for the fixed origins (T-28)
	return nil
}

// Causes of a cancelled request context, set by the receiver's deadlines.
var (
	errFirstByte = errors.New("deadline 1: no first byte")
	errRunning   = errors.New("deadline 2: no tables and keyframe")
	errStall     = errors.New("stall")
)

// classify turns an error of a request or a body read into an *Error. connected: a connection
// to the source was made; afterData: stream data had arrived.
func classify(ctx context.Context, err error, site string, connected, afterData bool) *Error {
	var ie *Error
	if errors.As(err, &ie) {
		if ie.Site == "" {
			ie.Site = site
		}
		return ie
	}
	e := &Error{Site: site, AfterData: afterData, cause: netguard.Clean(err)}
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var netErr net.Error
	var opErr *net.OpError
	var dnsErr *net.DNSError
	switch {
	case ctx.Err() != nil:
		switch cause := context.Cause(ctx); {
		case errors.Is(cause, errSourceChanged):
			e.Code = CodeSourceChanged
		case errors.Is(cause, errFirstByte):
			e.Code = CodeTimeout
		case errors.Is(cause, errRunning):
			e.Code = CodeNoPicture
		case errors.Is(cause, errStall):
			e.Code = CodeStalled
		default:
			e.Code, e.cause = CodeStopped, cause
		}
	case errors.Is(err, netguard.ErrRefused):
		e.Code = CodeLocalNotAllowed
	case errors.As(err, &certErr), errors.As(err, &unknownAuth), errors.As(err, &hostErr):
		e.Code = CodeCertificate
	case errors.As(err, &netErr) && netErr.Timeout():
		e.Code = CodeTimeout
	case errors.As(err, &opErr) && opErr.Op == "dial", errors.As(err, &dnsErr):
		e.Code = CodeUnreachable
	case afterData:
		e.Code = CodeDropped
	case connected:
		e.Code = CodeClosedEarly
	default:
		e.Code = CodeUnreachable
	}
	return e
}

// numericHost reports a host name that some resolvers read as an IPv4 address in another
// notation (2130706433, 0x7f000001, 0177.0.0.1, 127.1): the guard would see an address the
// name does not show, and no source needs such a name. It is refused like a local target
// (security 4.3; test set of 05 2.6).
func numericHost(host string) bool {
	if host == "" || strings.Contains(host, ":") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false // a canonical address, checked by the guard
	}
	parts := strings.Split(strings.TrimSuffix(host, "."), ".")
	if len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		lp := strings.ToLower(p)
		switch {
		case p == "":
			return false
		case strings.HasPrefix(lp, "0x"):
			if _, err := strconv.ParseUint(lp[2:], 16, 64); err != nil && lp != "0x" {
				return false
			}
		default:
			if _, err := strconv.ParseUint(p, 10, 64); err != nil {
				return false
			}
		}
	}
	return true
}
