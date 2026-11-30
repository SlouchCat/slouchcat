package catalog

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Fetching of the catalogue (lists, Xtream answers, logos): GET only, through a dialer that
// refuses local addresses and the server's own after DNS resolution (T-5): the default dial
// control is a netguard.Guard, as in live/ingest, one per source and rule revision with the
// source's fixed targets (SM-02, stage H), and one without targets for requests of no source
// (logos, which never use a target, security 4.9). The test build lets the simulator through
// with netguard.AllowTestTarget and netguard.MapTestTarget. Host names in a numeric notation
// (2130706433, 0x7f000001, 127.1) are refused before any lookup, on redirects too.

const (
	maxRedirects     = 5 // 04 14.9, AK-L-051
	headerTimeout    = 15 * time.Second
	defaultUserAgent = "Slouchcat"
	acceptList       = "audio/x-mpegurl, application/vnd.apple.mpegurl, application/x-mpegurl, text/plain;q=0.8, */*;q=0.5"
	acceptJSON       = "application/json"
	acceptImage      = "image/png, image/jpeg, image/gif;q=0.8"
	connectTimeout   = 15 * time.Second
)

// keepRequestHeader are the headers a request keeps for any origin (exact names, canonical).
var keepRequestHeader = []string{"User-Agent", "Accept", "Range"}

// Credentials are what a source sends to its fixed origins only (T-28): HTTP basic access,
// own request headers and an own User-Agent.
type Credentials struct {
	Username, Password string
	Header             http.Header
	UserAgent          string
}

func (c Credentials) empty() bool {
	return c.Username == "" && c.Password == "" && len(c.Header) == 0 && c.UserAgent == ""
}

// Scope is the source and rule revision a request is made for (SM-02): each source has its own
// transport with a guard of its Rules, replaced when RulesRev rises, so no source dials over a
// connection another source or an older revision opened. With EPGSourceID (stage 2) the scope is
// that EPG source instead, with transports of its own apart from the live sources (the same
// number may be a live source and an EPG source); its RulesRev counts in memory (epgdialer.go).
type Scope struct {
	SourceID, RulesRev int64
	EPGSourceID        int64
	Rules              netguard.Rules
}

// scopeKey is the owner of a transport: a live source or an EPG source.
type scopeKey struct {
	epg bool
	id  int64
}

func (s Scope) key() scopeKey {
	if s.EPGSourceID != 0 {
		return scopeKey{epg: true, id: s.EPGSourceID}
	}
	return scopeKey{id: s.SourceID}
}

// Request is one GET.
type Request struct {
	URL string
	// Scope is the source of the request; the zero Scope (a logo) gets the transport of no
	// source, which reaches public addresses only.
	Scope Scope
	// Origins receive Credentials (scheme://host:port, see origin); every other origin, after a
	// redirect too, gets only User-Agent (the default one) and Accept (04 10.5).
	Origins     []string
	Credentials Credentials
	// ETag and LastModified make the fetch conditional (07 7.3 step 1).
	ETag, LastModified string
	Accept             string
	MaxBytes           int64
	// Identity asks for the body as it is stored (Accept-Encoding: identity, after redirects
	// too): no transparent decompression, the EPG import reads the packing itself (stage 2).
	Identity bool
}

// Response is the answer of a GET. NotModified: 304, Body nil.
type Response struct {
	NotModified        bool
	Body               io.ReadCloser
	ETag, LastModified string
	ContentType        string
}

// Fetcher performs the GETs of the catalogue. Tests serve it with the simulator (build tag
// livetest) or an httptest server.
type Fetcher interface {
	Get(ctx context.Context, r Request) (*Response, error)
}

// FetchError is a failed fetch with a stable code (urls.go) and, for codeHTTPStatus, the status.
type FetchError struct {
	Code   string
	Status int
}

func (e *FetchError) Error() string { return "live fetch: " + e.Code }

// fetchCode returns the stable code of a fetch or parse error.
func fetchCode(err error) string {
	var fe *FetchError
	var pe *ParseError
	switch {
	case errors.As(err, &fe):
		return fe.Code
	case errors.As(err, &pe):
		return pe.Code
	case errors.Is(err, context.DeadlineExceeded):
		return codeTimeout
	}
	return codeUnreachable
}

// FetcherOptions configure NewHTTPFetcher.
type FetcherOptions struct {
	// Control replaces the guard as the dial control of every connection (tests with an open
	// fetcher; nil: the netguard.Guard of the request's scope).
	Control func(network, address string, c syscall.RawConn) error
	// Next runs after the guard (the target sensor of the tests); ignored with Control.
	Next func(network, address string, c syscall.RawConn) error
	// Refused reports a dial error of Control as a refused target (nil: netguard.ErrRefused).
	Refused func(error) bool
	// RootCAs replaces the system roots (tests with the simulator's certificate); the
	// certificate check is never switched off (E-28-06 (a)).
	RootCAs   *x509.CertPool
	UserAgent string // default "Slouchcat"
	// HostNetwork is network mode "host" or "own" for the requests of no source (logos): their
	// guard treats the household's IPv6 prefixes as local like the guards of the sources
	// (catalog.Options.HostNetwork; C8 and S1 of the review of stage H).
	HostNetwork bool
}

// HTTPFetcher is the Fetcher of the server.
type HTTPFetcher struct {
	o       FetcherOptions
	public  *http.Client
	refused func(error) bool
	ua      string

	mu      sync.Mutex
	sources map[scopeKey]*sourceClient
}

// sourceClient is the client of a source at one rule revision.
type sourceClient struct {
	rev    int64
	client *http.Client
	tr     *http.Transport
}

type originsKey struct{}

// NewHTTPFetcher returns the fetcher: no proxy from the environment (the guard checks the
// address it dials), at most 5 redirects, only http and https, never from https to http.
func NewHTTPFetcher(o FetcherOptions) *HTTPFetcher {
	refused := o.Refused
	if refused == nil {
		refused = func(err error) bool { return errors.Is(err, netguard.ErrRefused) }
	}
	ua := o.UserAgent
	if ua == "" {
		ua = defaultUserAgent
	}
	f := &HTTPFetcher{o: o, refused: refused, ua: ua, sources: map[scopeKey]*sourceClient{}}
	f.public, _ = f.newClient(f.publicRules())
	return f
}

// publicRules are the rules of the requests of no source: public addresses only, in network
// mode "host" or "own" with the household's IPv6 prefixes local.
func (f *HTTPFetcher) publicRules() netguard.Rules {
	return netguard.Rules{HostNetwork: f.o.HostNetwork}
}

// newClient returns a client with its own transport and a guard of rules.
func (f *HTTPFetcher) newClient(rules netguard.Rules) (*http.Client, *http.Transport) {
	d := &net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}
	dial := d.DialContext
	if f.o.Control != nil {
		d.Control = f.o.Control
	} else {
		dial = netguard.NewGuard(rules).DialContext(d, f.o.Next)
	}
	tr := &http.Transport{
		DialContext:           dial,
		TLSClientConfig:       &tls.Config{RootCAs: f.o.RootCAs, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Transport: tr, CheckRedirect: f.checkRedirect}, tr
}

// clientFor returns the client of the request's scope: the client of no source, or the one of
// the source at its rule revision, made anew (and the previous one's idle connections closed)
// when the revision rose. A request of an older revision than the current one is refused with
// codeInterrupted: the rules it was prepared with no longer hold.
func (f *HTTPFetcher) clientFor(s Scope) (*http.Client, error) {
	k := s.key()
	if k.id == 0 {
		return f.public, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cur := f.sources[k]
	switch {
	case cur != nil && cur.rev == s.RulesRev:
		return cur.client, nil
	case cur != nil && cur.rev > s.RulesRev:
		return nil, &FetchError{Code: codeInterrupted}
	case cur != nil:
		cur.tr.CloseIdleConnections()
	}
	c, tr := f.newClient(s.Rules)
	f.sources[k] = &sourceClient{rev: s.RulesRev, client: c, tr: tr}
	return c, nil
}

// Forget drops the client of a removed source and closes its idle connections.
func (f *HTTPFetcher) Forget(sourceID int64) { f.forget(scopeKey{id: sourceID}) }

// ForgetEPG drops the client of an EPG source whose targets changed or that was removed.
func (f *HTTPFetcher) ForgetEPG(epgSourceID int64) { f.forget(scopeKey{epg: true, id: epgSourceID}) }

func (f *HTTPFetcher) forget(k scopeKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cur := f.sources[k]; cur != nil {
		cur.tr.CloseIdleConnections()
		delete(f.sources, k)
	}
}

type fetchContext struct {
	origins  []string
	cred     Credentials
	accept   string
	identity bool
}

func (f *HTTPFetcher) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return &FetchError{Code: codeTooManyRedirects}
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return &FetchError{Code: codeUnsupportedScheme}
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
		return &FetchError{Code: codeRedirectDowngrade}
	}
	if numericHost(req.URL.Hostname()) {
		return &FetchError{Code: codeLocalNotAllowed}
	}
	fc, _ := req.Context().Value(originsKey{}).(fetchContext)
	f.setHeaders(req, fc)
	return nil
}

// setHeaders sets the headers of req for its origin: the credentials only for a fixed origin,
// otherwise only User-Agent and Accept (and Range, which the catalogue never sends).
func (f *HTTPFetcher) setHeaders(req *http.Request, fc fetchContext) {
	for k := range req.Header {
		if !slices.Contains(keepRequestHeader, http.CanonicalHeaderKey(k)) {
			req.Header.Del(k)
		}
	}
	req.Header.Set("User-Agent", f.ua)
	if fc.accept != "" {
		req.Header.Set("Accept", fc.accept)
	}
	if fc.identity {
		req.Header.Set("Accept-Encoding", "identity")
	}
	if !slices.Contains(fc.origins, origin(req.URL)) || fc.cred.empty() {
		return
	}
	for k, vs := range fc.cred.Header {
		req.Header.Del(k)
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if fc.cred.UserAgent != "" {
		req.Header.Set("User-Agent", fc.cred.UserAgent)
	}
	if fc.cred.Username != "" || fc.cred.Password != "" {
		req.SetBasicAuth(fc.cred.Username, fc.cred.Password)
	}
}

// Get performs the request. Errors are *FetchError with a stable code; no error text carries
// the address (netguard.Clean on the way).
func (f *HTTPFetcher) Get(ctx context.Context, r Request) (*Response, error) {
	u, err := url.Parse(r.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &FetchError{Code: codeUnsupportedScheme}
	}
	if numericHost(u.Hostname()) {
		return nil, &FetchError{Code: codeLocalNotAllowed}
	}
	client, err := f.clientFor(r.Scope)
	if err != nil {
		return nil, err
	}
	fc := fetchContext{origins: r.Origins, cred: r.Credentials, accept: r.Accept, identity: r.Identity}
	req, err := http.NewRequestWithContext(context.WithValue(ctx, originsKey{}, fc), http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &FetchError{Code: codeUnsupportedScheme}
	}
	f.setHeaders(req, fc)
	if r.ETag != "" {
		req.Header.Set("If-None-Match", r.ETag)
	}
	if r.LastModified != "" {
		req.Header.Set("If-Modified-Since", r.LastModified)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, f.classify(netguard.Clean(err))
	}
	switch {
	case resp.StatusCode == http.StatusNotModified:
		_ = resp.Body.Close()
		return &Response{NotModified: true, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		_ = resp.Body.Close()
		return nil, &FetchError{Code: codeAuthRejected, Status: resp.StatusCode}
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		_ = resp.Body.Close()
		return nil, &FetchError{Code: codeHTTPStatus, Status: resp.StatusCode}
	}
	limit := r.MaxBytes
	if limit <= 0 {
		limit = maxListBytes
	}
	if resp.ContentLength > limit {
		_ = resp.Body.Close()
		return nil, &FetchError{Code: codeTooLarge}
	}
	return &Response{
		Body:         &limitedBody{rc: resp.Body, left: limit},
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		ContentType:  resp.Header.Get("Content-Type"),
	}, nil
}

func (f *HTTPFetcher) classify(err error) error {
	var fe *FetchError
	switch {
	case errors.As(err, &fe):
		return fe
	case f.refused(err):
		return &FetchError{Code: codeLocalNotAllowed}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return &FetchError{Code: codeTimeout}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &FetchError{Code: codeTimeout}
	}
	return &FetchError{Code: codeUnreachable}
}

// limitedBody fails with too_large once more than left bytes arrive.
type limitedBody struct {
	rc   io.ReadCloser
	left int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, &FetchError{Code: codeTooLarge}
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n, &FetchError{Code: codeTooLarge}
	}
	return n, err
}

func (b *limitedBody) Close() error { return b.rc.Close() }
