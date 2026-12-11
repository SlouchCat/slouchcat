// Package source receives live TV streams (concept 31 section 5.3). Package 1 knows one kind: a
// single HTTP or HTTPS address that delivers MPEG-TS. Every source has its own transport
// (K31-S-12), every connection and every redirect goes through the dial guard of netguard
// (K31-S-02), and no redirect carries a Referer (K31-S-01 c).
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Limits of the HTTP receiver.
const (
	// maxRedirects is how many redirects one connection follows (10.2, K31-S-02).
	maxRedirects = 5
	// dialTimeout, tlsTimeout and headerTimeout bound the steps up to the first byte; the stream
	// itself has no overall timeout (the reception watches for silence).
	dialTimeout   = 10 * time.Second
	tlsTimeout    = 10 * time.Second
	headerTimeout = 10 * time.Second
	// idleTimeout closes a connection the transport keeps for reuse.
	idleTimeout = 90 * time.Second
)

// Errors of the receiver.
var (
	// ErrAuthRejected: the source answered 401 or 403. It is final: no new attempt (5.7, K31-N-05).
	ErrAuthRejected = errors.New("source rejected the login")
	// ErrScheme: the address is no http or https address.
	ErrScheme = errors.New("source address scheme not supported")
	// ErrClosed: the source was removed or changed; its receiver opens nothing any more.
	ErrClosed = errors.New("source closed")
)

// StatusError is an HTTP status other than 2xx, 401 and 403.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return "source answered HTTP " + strconv.Itoa(e.Code) }

// DialControl is the Control function of a dialer: it sees the resolved address of every
// connection and refuses one by returning an error.
type DialControl func(network, address string, c syscall.RawConn) error

// Option configures an HTTP receiver.
type Option func(*HTTP)

// WithUserAgent sets the User-Agent of every request (plan A.3 no. 13).
func WithUserAgent(ua string) Option { return func(h *HTTP) { h.userAgent = ua } }

// WithReferrer sets the Referer of the first request, the http-referrer of a list entry (section
// 9.2); a redirect never carries it (K31-S-01 c).
func WithReferrer(ref string) Option { return func(h *HTTP) { h.referrer = ref } }

// WithDialControl replaces netguard.RefuseLocal as the dial guard. Only tests use it, to reach a
// fake provider on loopback.
func WithDialControl(c DialControl) Option { return func(h *HTTP) { h.control = c } }

// HTTP receives one HTTP or HTTPS address through its own transport.
type HTTP struct {
	address   string
	userAgent string
	referrer  string
	control   DialControl
	transport *http.Transport
	client    *http.Client

	mu     sync.Mutex
	closed bool
}

// NewHTTP returns the receiver of address. Only http and https are accepted; the address is
// checked again at every connection and redirect by the dial guard.
func NewHTTP(address string, opts ...Option) (*HTTP, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%w: unparsable address", ErrScheme)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrScheme
	}
	h := &HTTP{address: address, control: netguard.RefuseLocal}
	for _, o := range opts {
		o(h)
	}
	d := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Control: h.control}
	h.transport = &http.Transport{
		Proxy:                 nil, // the guard checks the address it dials, so never a proxy
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   1,
		IdleConnTimeout:       idleTimeout,
		TLSHandshakeTimeout:   tlsTimeout,
		ResponseHeaderTimeout: headerTimeout,
	}
	h.client = &http.Client{Transport: h.transport, CheckRedirect: checkRedirect}
	return h, nil
}

// checkRedirect follows at most maxRedirects redirects, only to http and https, and drops the
// Referer the client set from the previous address (K31-S-01 c). The dial guard checks the
// address of each one.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("source: more than %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return ErrScheme
	}
	req.Header.Del("Referer")
	return nil
}

// errRedirectTarget replaces the error text of a Location header the client could not use.
var errRedirectTarget = errors.New("redirect target unusable")

// Open connects and returns the stream. Errors name the address only by scheme and host
// (netguard.Clean); 401 and 403 are ErrAuthRejected, other statuses a *StatusError.
func (h *HTTP) Open(ctx context.Context) (io.ReadCloser, error) {
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.address, nil)
	if err != nil {
		return nil, netguard.Clean(err)
	}
	if h.userAgent != "" {
		req.Header.Set("User-Agent", h.userAgent)
	}
	if h.referrer != "" {
		req.Header.Set("Referer", h.referrer)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil && strings.Contains(ue.Err.Error(), "Location header") {
			// net/http quotes the raw Location value, which can carry credentials of the target.
			ue.Err = errRedirectTarget
		}
		return nil, netguard.Clean(err)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return resp.Body, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		_ = resp.Body.Close()
		return nil, ErrAuthRejected
	}
	_ = resp.Body.Close()
	return nil, &StatusError{Code: resp.StatusCode}
}

// Close ends the receiver: idle connections of its transport are closed and never reused, and
// Open fails from now on (K31-S-12). Streams already open end when their reader closes them.
func (h *HTTP) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.transport.CloseIdleConnections()
}

// CloseIdle closes the idle connections of the transport, at the end of a reception.
func (h *HTTP) CloseIdle() { h.transport.CloseIdleConnections() }
