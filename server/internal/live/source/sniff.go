package source

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"
)

// Limits of telling an answer apart.
const (
	// sniffMax is how many bytes at most are looked at to tell an HLS playlist: a byte order mark
	// and leading white space beyond it make the answer no playlist.
	sniffMax = 1024
	// sniffTimeout bounds the wait for those bytes; a source that sends a few bytes and then
	// nothing is no source (the reception watches for silence only once Open returned).
	sniffTimeout = 10 * time.Second
)

// errSniffSilent: the source sent too few bytes to tell what it answers, then nothing.
var errSniffSilent = errors.New("source: the first bytes of the answer did not arrive")

// Detecting receives an http or https address whose path does not tell that it is an HLS
// playlist (concept 31 section 20.2): the first answer decides. An answer that starts with
// #EXTM3U (after an optional UTF-8 byte order mark and white space) is a playlist, and the address
// is received through the HLS receiver from then on, for the life of this receiver; every other
// answer is handed on with every byte, MPEG-TS at one request per connection as before. Both
// receivers use the same guarded client (the dial guard, the grants and the redirect rule of the
// source, K31-S-02).
type Detecting struct {
	http *HTTP
	hls  *HLS
	// playlist: the address answered with an HLS playlist once.
	playlist atomic.Bool
}

// NewDetecting returns the receiver of h's address; the HLS receiver it switches to uses h's
// client, repack and opts.
func NewDetecting(h *HTTP, repack StartRepack, opts ...HLSOption) (*Detecting, error) {
	hl, err := NewHLS(h.address, h.Client(), repack, opts...)
	if err != nil {
		return nil, err
	}
	return &Detecting{http: h, hls: hl}, nil
}

// Open connects and returns the stream: the HLS stream once the address answered with a
// playlist, else the body of the HTTP answer, every byte of it.
func (d *Detecting) Open(ctx context.Context) (io.ReadCloser, error) {
	if d.playlist.Load() {
		return d.hls.Open(ctx)
	}
	body, err := d.http.Open(ctx)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(body, sniffMax)
	var silent atomic.Bool
	timer := time.AfterFunc(sniffTimeout, func() {
		silent.Store(true)
		_ = body.Close()
	})
	isPlaylist := sniffPlaylist(br)
	timer.Stop()
	if silent.Load() {
		_ = body.Close()
		return nil, errSniffSilent
	}
	if !isPlaylist {
		return sniffed{Reader: br, Closer: body}, nil
	}
	_ = body.Close()
	d.playlist.Store(true)
	return d.hls.Open(ctx)
}

// CloseIdle closes the idle connections of the transport, at the end of a reception.
func (d *Detecting) CloseIdle() { d.http.CloseIdle() }

// Close ends both receivers: Open fails from now on (K31-S-12).
func (d *Detecting) Close() {
	d.hls.Close()
	d.http.Close()
}

// sniffed is an answer after its first bytes were looked at: Read yields them again.
type sniffed struct {
	io.Reader
	io.Closer
}

// sniffPlaylist peeks into r until it can tell whether the answer is an HLS playlist; the bytes
// stay in r. MPEG-TS decides at its first byte (0x47), so a stream is not held up.
func sniffPlaylist(r *bufio.Reader) bool {
	for n := 1; n <= sniffMax; n++ {
		b, err := r.Peek(n)
		switch playlistVerdict(b) {
		case verdictYes:
			return true
		case verdictNo:
			return false
		}
		if err != nil {
			return false
		}
	}
	return false
}

type verdict int

const (
	verdictOpen verdict = iota // more bytes are needed
	verdictYes
	verdictNo
)

var (
	utf8BOM    = []byte("\xef\xbb\xbf")
	extM3U     = []byte("#EXTM3U")
	whiteSpace = " \t\r\n"
)

// playlistVerdict tells from the first bytes b whether the answer starts with #EXTM3U after an
// optional byte order mark and white space.
func playlistVerdict(b []byte) verdict {
	if len(b) < len(utf8BOM) && bytes.HasPrefix(utf8BOM, b) {
		return verdictOpen
	}
	b = bytes.TrimPrefix(b, utf8BOM)
	b = bytes.TrimLeft(b, whiteSpace)
	switch {
	case len(b) == 0:
		return verdictOpen
	case bytes.HasPrefix(b, extM3U):
		return verdictYes
	case len(b) < len(extM3U) && bytes.HasPrefix(extM3U, b):
		return verdictOpen
	}
	return verdictNo
}
