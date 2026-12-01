package ingest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime/debug"
	"sync"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
)

// Default deadlines (architecture 5.3 and 14.1).
const (
	// DefaultFirstByte is deadline 1: from the connection attempt to the first byte of the
	// stream (HLS: of the first segment).
	DefaultFirstByte = 15 * time.Second
	// DefaultRunning is deadline 2 without a stored GOP: from the first byte to tables and a
	// keyframe. With a stored GOP G the caller passes G + 5 s, at least 15 s, at most 45 s.
	DefaultRunning = 30 * time.Second
	// DefaultStall is the stall limit: no data (HTTP-TS) or no new segment (HLS, at least
	// 1.5 times the target duration) for this long.
	DefaultStall = 10 * time.Second
)

// readChunk is the read buffer of a stream.
const readChunk = 64 << 10

// Format is what the source delivers, decided from the first bytes of the answer, never from
// the address or the content type (streaming 2.3 "Inhalt statt Etikett").
type Format string

const (
	FormatTS  Format = "ts"
	FormatHLS Format = "hls"
)

// Options of a receive.
type Options struct {
	// FirstByte, Running and Stall are deadline 1, deadline 2 and the stall limit; zero takes
	// DefaultFirstByte, DefaultRunning and DefaultStall.
	FirstByte, Running, Stall time.Duration
	// NewSource: the source of the channel changed since the last receive into this hub; the
	// first write starts a new section instead of a discontinuity (T-6).
	NewSource bool
	// Events are called from Run's goroutine, in this order, at most once each.
	Events Events
}

// Events report the progress of one receive to the stream management (live.Service), which
// reads the patterns of architecture 5.3 from them: Connect with the attempt, FirstByte with the
// first stream byte, Running once tables and a keyframe of this receive are in the hub.
type Events struct {
	Connect   func()
	Format    func(Format)
	FirstByte func()
	Running   func()
	// Subtitles reports the languages of the subtitle lists an HLS source delivers outside the TS
	// for the variant it follows ("" for one without a language): a recording does not keep them
	// (concept 28 stage 5, U-16, E-28-44 (a)). Called before the media playlist is followed.
	Subtitles func(languages []string)
}

// Receiver receives one channel from one source into a hub (path G of T-3): HTTP-TS, HLS with
// TS segments (master and media playlists) and the live streams of Xtream panels. It holds no
// goroutine of its own.
type Receiver interface {
	// Run makes one connection (HTTP-TS) or follows one playlist (HLS) and writes the packets
	// of the channel's program into h until ctx ends, the source fails or the client is
	// closed. It always returns an *Error; CodeStopped when ctx ended. A panic below Run is
	// caught and returned as CodeInvalidData with the stack (security 6.4 point 1). Reconnects
	// and the choice of source are the caller's: each call is one attempt.
	Run(ctx context.Context, h *hub.Hub) error
	// Site is scheme, host and port of the target, for logs and the administration.
	Site() string
}

type receiver struct {
	c    *Client
	p    *policy
	o    Options
	site string
}

// New returns the receiver of t on the client of its source: for a udp or rtp address the UDP
// receiver (NewUDP with Interface, Bitrate and Program of t), else the HTTP receiver. An unusable
// target is an *Error (CodeInvalidTarget, CodeUnsupportedScheme), and no connection is made.
func New(c *Client, t Target, o Options) (Receiver, error) {
	if t.URL != nil && udpScheme(t.URL.Scheme) {
		ut, err := ParseUDPURL(t.URL)
		if err != nil {
			return nil, err
		}
		ut.Interface, ut.Bitrate, ut.Program = t.Interface, t.Bitrate, t.Program
		return NewUDP(c, ut, o)
	}
	p, err := prepare(t)
	if err != nil {
		return nil, err
	}
	if o.FirstByte <= 0 {
		o.FirstByte = DefaultFirstByte
	}
	if o.Running <= 0 {
		o.Running = DefaultRunning
	}
	if o.Stall <= 0 {
		o.Stall = DefaultStall
	}
	return &receiver{c: c, p: p, o: o, site: siteOf(p.url)}, nil
}

// NewXtream returns the receiver of an Xtream live stream: the address is built from x.Base
// only (SM-20).
func NewXtream(c *Client, x Xtream, o Options) (Receiver, error) {
	t, err := x.Target()
	if err != nil {
		return nil, err
	}
	return New(c, t, o)
}

func (r *receiver) Site() string { return r.site }

// run is the state of one Run: its context with the deadlines as causes.
type run struct {
	*receiver
	ctx       context.Context
	cancel    context.CancelCauseFunc
	f         *feeder
	firstByte *time.Timer
	running   *time.Timer
	gotByte   bool
	lastErr   error // the last failed segment
	once      struct{ connect, format, first, running sync.Once }
}

func (r *receiver) Run(ctx context.Context, h *hub.Hub) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = &Error{Code: CodeInvalidData, Site: r.site, Stack: debug.Stack()}
		}
	}()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	ru := &run{receiver: r, ctx: ctx, cancel: cancel}
	ru.f = newFeeder(h, r.p.program, r.o.NewSource, ru.onRunning, r.site)
	ru.firstByte = time.AfterFunc(r.o.FirstByte, func() { cancel(errFirstByte) })
	defer ru.firstByte.Stop()
	defer func() {
		if ru.running != nil {
			ru.running.Stop()
		}
	}()
	err = ru.start()
	if CodeOf(err) == CodeTimeout && ru.lastErr != nil {
		// Deadline 1 ran out while every segment failed: the segments' reason says more.
		return ru.lastErr
	}
	return err
}

func (ru *run) onRunning() {
	if ru.running != nil {
		ru.running.Stop()
	}
	ru.once.running.Do(func() { call(ru.o.Events.Running) })
}

// gotFirstByte stops deadline 1 and starts deadline 2.
func (ru *run) gotFirstByte() {
	if ru.gotByte {
		return
	}
	ru.gotByte = true
	ru.firstByte.Stop()
	if !ru.f.running() {
		ru.running = time.AfterFunc(ru.o.Running, func() { ru.cancel(errRunning) })
	}
	ru.once.first.Do(func() { call(ru.o.Events.FirstByte) })
}

func call(f func()) {
	if f != nil {
		f()
	}
}

// start fetches the target and decides from the first bytes what it is.
func (ru *run) start() error {
	ru.once.connect.Do(func() { call(ru.o.Events.Connect) })
	a, err := ru.c.get(ru.ctx, ru.p, ru.p.url, 0)
	if err != nil {
		return err
	}
	defer a.close()
	body := newStallReader(a.Body, ru.o.Stall, func() { a.cancel(errStall) }, true)
	defer body.stop()
	head, rerr := readHead(body)
	if len(head) == 0 && rerr != nil {
		if errors.Is(rerr, io.EOF) {
			return &Error{Code: CodeClosedEarly, Site: ru.site}
		}
		return classify(a.ctx, rerr, ru.site, true, false)
	}
	switch sniff(head) {
	case FormatTS:
		ru.once.format.Do(func() { call2(ru.o.Events.Format, FormatTS) })
		return ru.stream(a.ctx, body, head, rerr)
	case FormatHLS:
		ru.once.format.Do(func() { call2(ru.o.Events.Format, FormatHLS) })
		b, err := readPlaylist(a.ctx, body, head, rerr, ru.site)
		final := a.Request.URL
		body.stop()
		a.close()
		if err != nil {
			return err
		}
		return ru.hls(b, final)
	}
	if isFMP4(head) {
		return &Error{Code: CodeUnsupported, Site: ru.site}
	}
	return &Error{Code: CodeNotAStream, Site: ru.site}
}

func call2(f func(Format), v Format) {
	if f != nil {
		f(v)
	}
}

// stream reads an HTTP-TS stream until it ends.
func (ru *run) stream(rctx context.Context, body *stallReader, head []byte, rerr error) error {
	ru.gotFirstByte()
	if err := ru.f.write(head); err != nil {
		return err
	}
	buf := make([]byte, readChunk)
	for rerr == nil {
		var n int
		n, rerr = body.Read(buf)
		if n > 0 {
			if err := ru.f.write(buf[:n]); err != nil {
				return err
			}
		}
	}
	if errors.Is(rerr, io.EOF) {
		return &Error{Code: CodeDropped, Site: ru.site, AfterData: true}
	}
	return classify(rctx, rerr, ru.site, true, true)
}

// sniffBytes is how much of an answer is read before it is judged: four packets.
const sniffBytes = 4 * mpegts.PacketSize

// readHead reads the first bytes of an answer: at least sniffBytes, or what came before the
// answer ended. An answer that starts like a playlist is not read further here.
func readHead(r io.Reader) ([]byte, error) {
	head := make([]byte, 0, sniffBytes)
	buf := make([]byte, sniffBytes)
	for len(head) < sniffBytes {
		n, err := r.Read(buf[:sniffBytes-len(head)])
		head = append(head, buf[:n]...)
		if err != nil {
			return head, err
		}
		if bytes.HasPrefix(trimBOM(head), []byte("#EXTM3U")) {
			return head, nil
		}
	}
	return head, nil
}

func trimBOM(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	return bytes.TrimLeft(b, " \t\r\n")
}

// sniff decides from the first bytes: MPEG-TS when three sync bytes 188 bytes apart start
// within the first packet, HLS when the answer starts with #EXTM3U, else "".
func sniff(head []byte) Format {
	if bytes.HasPrefix(trimBOM(head), []byte("#EXTM3U")) {
		return FormatHLS
	}
	if tsStart(head) >= 0 {
		return FormatTS
	}
	return ""
}

// tsStart returns the offset of the first confirmed packet boundary in the first packet of b,
// -1 when there is none.
func tsStart(b []byte) int {
	for i := 0; i < mpegts.PacketSize && i+2*mpegts.PacketSize < len(b); i++ {
		if b[i] == mpegts.SyncByte && b[i+mpegts.PacketSize] == mpegts.SyncByte && b[i+2*mpegts.PacketSize] == mpegts.SyncByte {
			return i
		}
	}
	return -1
}

// isFMP4 reports an ISO BMFF box at the start (fMP4 segment or init: stage W).
func isFMP4(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	switch string(b[4:8]) {
	case "ftyp", "styp", "moof", "sidx", "moov":
		return true
	}
	return false
}

// stallReader ends the request (fire, with the cause errStall) when a read waits longer than d.
// A lazy one starts to watch with the first byte: before it, deadline 1 is the limit.
type stallReader struct {
	r     io.Reader
	d     time.Duration
	fire  func()
	timer *time.Timer
}

func newStallReader(r io.Reader, d time.Duration, fire func(), lazy bool) *stallReader {
	s := &stallReader{r: r, d: d, fire: fire}
	if !lazy {
		s.timer = time.AfterFunc(d, fire)
	}
	return s
}

func (s *stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		if s.timer == nil {
			s.timer = time.AfterFunc(s.d, s.fire)
		} else {
			s.timer.Reset(s.d)
		}
	}
	return n, err
}

func (s *stallReader) stop() {
	if s.timer != nil {
		s.timer.Stop()
	}
}
