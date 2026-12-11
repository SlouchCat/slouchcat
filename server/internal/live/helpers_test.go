package live

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/livetest"
)

// pipeSource is the opener seam of the tests (build plan D.9): every successful open is a pipe
// whose write end the test gets from conns. No socket is involved, so it works inside a
// synctest bubble.
type pipeSource struct {
	mu    sync.Mutex
	opens []time.Time
	fail  error
	conns chan *io.PipeWriter
}

func newPipeSource() *pipeSource { return &pipeSource{conns: make(chan *io.PipeWriter, 16)} }

func (p *pipeSource) open(context.Context) (io.ReadCloser, error) {
	p.mu.Lock()
	p.opens = append(p.opens, time.Now())
	err := p.fail
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	p.conns <- pw
	return pr, nil
}

func (p *pipeSource) setFail(err error) {
	p.mu.Lock()
	p.fail = err
	p.mu.Unlock()
}

func (p *pipeSource) openTimes() []time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]time.Time(nil), p.opens...)
}

// srcLogin is the own login of source id (a list from a file has one).
func srcLogin(id int64) loginKey { return loginOf(id, "list", "", "") }

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func noScrub(s string) string { return s }

// startPiped starts a reception on a pipe source and returns the write end of its first
// connection.
func startPiped(t *testing.T) (*reception, *pipeSource, *io.PipeWriter) {
	t.Helper()
	src := newPipeSource()
	rc := newReception(src.open, discardLog(), noScrub, nil)
	rc.start()
	t.Cleanup(func() { rc.stop(); <-rc.done })
	return rc, src, <-src.conns
}

// feedPaced writes n pictures of s to w, one per FrameDur of (bubble) time.
func feedPaced(t *testing.T, w io.Writer, s *livetest.Stream, n int) []byte {
	t.Helper()
	var all []byte
	for range n {
		b := s.Next()
		if _, err := w.Write(b); err != nil {
			t.Fatalf("feed: %v", err)
		}
		all = append(all, b...)
		time.Sleep(s.FrameDur)
	}
	return all
}

// device is the response writer of a fetch in the tests: it supports the write deadline and
// flush of http.ResponseController and can hang like a device that reads nothing.
type device struct {
	mu       sync.Mutex
	header   http.Header
	data     []byte
	hang     bool
	deadline time.Time
	setAt    time.Time // when the deadline was set last
	status   int
}

func (d *device) Header() http.Header {
	if d.header == nil {
		d.header = http.Header{}
	}
	return d.header
}

func (d *device) WriteHeader(code int) {
	d.mu.Lock()
	d.status = code
	d.mu.Unlock()
}

func (d *device) statusCode() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status
}

func (d *device) Write(p []byte) (int, error) {
	d.mu.Lock()
	hang, deadline := d.hang, d.deadline
	d.mu.Unlock()
	if hang {
		time.Sleep(time.Until(deadline))
		return 0, os.ErrDeadlineExceeded
	}
	d.mu.Lock()
	d.data = append(d.data, p...)
	d.mu.Unlock()
	return len(p), nil
}

func (d *device) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	d.deadline, d.setAt = t, time.Now()
	d.mu.Unlock()
	return nil
}

func (d *device) FlushError() error { return nil }

func (d *device) bytes() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.data...)
}

// deadlineSpan returns how far ahead the last write deadline was set.
func (d *device) deadlineSpan() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.deadline.Sub(d.setAt)
}
