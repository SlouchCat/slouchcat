package livetest

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
)

// Upstream is a counting fake provider on a loopback httptest server: it counts TCP connections,
// requests and requests still being answered.
type Upstream struct {
	*httptest.Server
	conns    atomic.Int64
	requests atomic.Int64
	open     atomic.Int64
	// mu and closed let WaitClosed wait until open is 0: a handler of a test signals its end
	// before this wrapper counts the request down.
	mu     sync.Mutex
	closed *sync.Cond
}

// NewUpstream starts a fake provider answering with h. Close it when done.
func NewUpstream(h http.Handler) *Upstream {
	u := &Upstream{}
	u.closed = sync.NewCond(&u.mu)
	u.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.requests.Add(1)
		u.open.Add(1)
		defer func() {
			u.mu.Lock()
			if u.open.Add(-1) == 0 {
				u.closed.Broadcast()
			}
			u.mu.Unlock()
		}()
		h.ServeHTTP(w, r)
	}))
	u.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			u.conns.Add(1)
		}
	}
	u.Start()
	return u
}

// Connections is the number of TCP connections the provider accepted.
func (u *Upstream) Connections() int64 { return u.conns.Load() }

// Requests is the number of requests the provider received.
func (u *Upstream) Requests() int64 { return u.requests.Load() }

// Open is the number of requests the provider is still answering.
func (u *Upstream) Open() int64 { return u.open.Load() }

// WaitClosed waits until the provider answers no request any more. A test whose handler has
// signalled its end calls it before it reads Open: the request is counted down only after the
// handler returned.
func (u *Upstream) WaitClosed() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for u.open.Load() > 0 {
		u.closed.Wait()
	}
}
