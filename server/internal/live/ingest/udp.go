package ingest

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/slouchcat/slouchcat/server/internal/live/hub"
	"github.com/slouchcat/slouchcat/server/internal/live/mpegts"
	"github.com/slouchcat/slouchcat/server/internal/netguard"
)

// Values of the UDP receiver (security 4.10, streaming 2.3, architecture T-29; assumptions).
const (
	// FloodCeiling is the fixed upper limit of a UDP source in bytes per second (50 Mbit/s).
	FloodCeiling = 50_000_000 / 8
	// tick is how often the receiver looks at the rule revision and its deadlines (T-29: «jede
	// Sekunde»), also while datagrams flow.
	tick = time.Second
)

// UDPTarget is a UDP or RTP source of stage H: a multicast group or a unicast port on the
// chosen interface of the source. Which of UDP and RTP it is, the content decides (FormatTS or
// FormatRTP), not the scheme of the entry.
type UDPTarget struct {
	// Group is the multicast group; the zero Addr for a unicast source.
	Group netip.Addr
	// Sender is the sender the entry names (udp://sender@group:port): for a group the source of
	// the source-specific join (SSM; zero: any sender of the group), for unicast the one sender
	// accepted, which a unicast source always names (A-3: its fixed target is the sender).
	Sender netip.Addr
	// Port is the port of the group or the listening port, at least MinUDPPort.
	Port uint16
	// Interface is the name of the source's listening interface (live_sources.listen_interface).
	Interface string
	// Bitrate is the measured bitrate of the channel in bits per second, for the flood limit
	// (twice of it, at most FloodCeiling). Zero: the receiver takes the first peak bitrate the
	// hub reports and holds it for the rest of the receive.
	Bitrate int64
	// Program selects the program of a multi-program stream (0: the first of the PAT).
	Program uint16
}

// ParseUDPURL reads the entry of a UDP or RTP channel (A-3) in the forms of VLC and FFmpeg that
// IPTV lists use. It is the one parser of these entries: the catalogue accepts exactly what it
// accepts (catalog.parseUDP), so every entry the catalogue stores reaches the receiver.
//
//   - a group: udp://[sender@]group:port or rtp://[sender@]group:port, the empty sender of
//     udp://@group:port meaning none (any-source), a named one the source of an SSM join;
//   - unicast: udp://sender@:port or udp://sender@bind:port (VLC), the bind address ignored,
//     as the socket binds to the address of the source's listening interface;
//   - an IPv6 address in brackets, an IPv6 sender percent-encoded
//     (udp://2001%3Adb8%3A%3A5@[ff3e::1]:5000);
//   - a query (pkt_size=1316, fifo_size, overrun_nonfatal, localaddr, ...) is ignored: those are
//     options of the sockets of VLC and FFmpeg, the receiver sizes its own.
//
// Refused: a name instead of an address, a group outside netguard.ValidGroup, unicast without a
// sender (no fixed target can allow it), a sender that is a group or unspecified, sender and
// group of different families, a password, a path, a fragment and a port under MinUDPPort.
func ParseUDPURL(u *url.URL) (UDPTarget, error) {
	site := udpSite(u)
	if u == nil {
		return UDPTarget{}, &Error{Code: CodeInvalidTarget}
	}
	if !udpScheme(u.Scheme) {
		return UDPTarget{}, &Error{Code: CodeUnsupportedScheme, Site: site}
	}
	bad := &Error{Code: CodeInvalidTarget, Site: site}
	if u.Opaque != "" || (u.Path != "" && u.Path != "/") || u.Fragment != "" {
		return UDPTarget{}, bad
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port < MinUDPPort {
		return UDPTarget{}, bad
	}
	t := UDPTarget{Port: uint16(port)}
	if h := u.Hostname(); h != "" {
		a, err := netip.ParseAddr(h)
		if err != nil || a.Zone() != "" {
			return UDPTarget{}, bad
		}
		if a = a.Unmap(); a.IsMulticast() {
			if !netguard.ValidGroup(a) {
				return UDPTarget{}, bad
			}
			t.Group = a
		}
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			return UDPTarget{}, bad
		}
		if name := u.User.Username(); name != "" {
			s, err := netip.ParseAddr(name)
			if err != nil || s.Zone() != "" || s.Unmap().IsMulticast() || s.IsUnspecified() {
				return UDPTarget{}, bad
			}
			t.Sender = s.Unmap()
		}
	}
	switch {
	case !t.Group.IsValid() && !t.Sender.IsValid():
		return UDPTarget{}, bad // unicast from any sender: never a fixed target (C11)
	case t.Group.IsValid() && t.Sender.IsValid() && t.Group.Is4() != t.Sender.Is4():
		return UDPTarget{}, bad
	}
	return t, nil
}

// udpScheme reports udp and rtp, in any case (a scheme is case-insensitive, RFC 3986 3.1).
func udpScheme(scheme string) bool {
	return strings.EqualFold(scheme, "udp") || strings.EqualFold(scheme, "rtp")
}

func udpSite(u *url.URL) string {
	if u == nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host
}

// UDPStats are the counters of one UDP receive, for the diagnosis of the administration (LA-12,
// R-H5). Dropped datagrams never reach the hub.
type UDPStats struct {
	// Listen is the address and port the socket is bound to: the interface's address, or the
	// group; never 0.0.0.0 or ::.
	Listen netip.AddrPort
	// ReceiveBuffer is the receive buffer the kernel granted of the ReceiveBuffer asked for.
	ReceiveBuffer int
	// Format is what the datagrams turned out to be (FormatTS, FormatRTP; "" until known).
	Format Format
	// Datagrams and Bytes were accepted and went to the hub.
	Datagrams, Bytes int64
	// Foreign datagrams came from a sender that is not allowed (not the named sender; for a
	// unicast socket shared by several receivers, a sender none of them names); dropped.
	Foreign int64
	// Flood datagrams and FloodBytes were over the flood limit, or did not fit the queue of a
	// shared unicast socket while the receiver was behind; dropped.
	Flood, FloodBytes int64
	// Invalid datagrams were neither of the stream's format (TS packets, RTP with TS packets)
	// nor valid RTP; dropped.
	Invalid int64
	// RTPLost are the datagrams missing in the RTP sequence, RTPLate the ones that came out of
	// order or twice (dropped), RTPResyncs the restarts of the sequence.
	RTPLost, RTPLate, RTPResyncs int64
	// Limit is the flood limit in force, in bytes per second.
	Limit int64
}

// UDPReceiver receives one channel from a UDP or RTP source into a hub (path G of T-3, stage
// H). It implements Receiver; Stats gives its counters to the stream management.
//
// The rules it keeps (security 4.10, SM-10): the socket binds to the address of the source's
// interface (a group: to the group, joined on that interface only), never to all addresses, on
// a port of at least MinUDPPort; a group is joined only when it lies in a fixed target of the
// source (netguard.Guard.CheckGroup), with the sender of the entry only (SSM) when it names one;
// a unicast source listens only for the sender of its entry, and only while that sender with the
// listening port is a fixed target and neither a gateway nor in a container network
// (netguard.Guard.CheckSender, asked at the start and every second); everything above twice the
// bitrate of the channel and above FloodCeiling is dropped and counted; the receiver never
// writes on the socket. Every second it asks Config.Current, and Client.Close ends it at once
// (T-29). The sender filter keeps out strays, not an attacker in the same network (R-2).
// Receivers of one listening address and port share one socket (udp_share.go), each gets the
// datagrams of its own sender.
type UDPReceiver struct {
	c    *Client
	t    UDPTarget
	o    Options
	site string

	mu    sync.Mutex
	stats UDPStats
}

// NewUDP returns the receiver of t on the client of its source. An unusable target is an *Error
// (CodeInvalidTarget), and no socket is opened.
func NewUDP(c *Client, t UDPTarget, o Options) (*UDPReceiver, error) {
	t.Group, t.Sender = t.Group.Unmap(), t.Sender.Unmap()
	site := "udp://" + netip.AddrPortFrom(t.Group, t.Port).String()
	if !t.Group.IsValid() {
		site = "udp://:" + strconv.Itoa(int(t.Port))
	}
	if t.Port < MinUDPPort || t.Interface == "" || (t.Group.IsValid() && !t.Group.IsMulticast()) ||
		(!t.Group.IsValid() && !t.Sender.IsValid()) ||
		(t.Sender.IsValid() && (t.Sender.IsMulticast() || t.Sender.IsUnspecified())) || t.Bitrate < 0 {
		return nil, &Error{Code: CodeInvalidTarget, Site: site}
	}
	if o.FirstByte <= 0 {
		o.FirstByte = DefaultStall // no datagram for 10 s from the start is a stall as well
	}
	if o.Running <= 0 {
		o.Running = DefaultRunning
	}
	if o.Stall <= 0 {
		o.Stall = DefaultStall
	}
	return &UDPReceiver{c: c, t: t, o: o, site: site}, nil
}

// Site is the scheme with the group and port ("udp://239.0.0.1:5000"), or the listening port of
// a unicast source ("udp://:5000"; the sender is no part of it).
func (r *UDPReceiver) Site() string { return r.site }

// Stats returns the counters of the current or last receive.
func (r *UDPReceiver) Stats() UDPStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

func (r *UDPReceiver) update(f func(*UDPStats)) {
	r.mu.Lock()
	f(&r.stats)
	r.mu.Unlock()
}

// Run opens the socket, receives until ctx ends, the source fails, the rule revision is no
// longer current or the client is closed, and closes the socket. It always returns an *Error;
// CodeStopped when ctx ended, CodeSourceChanged for T-29, CodeLocalNotAllowed for a group
// outside the fixed targets or a unicast sender CheckSender refuses (no socket is opened),
// CodePortInUse when another socket holds the listening address and port, CodeTimeout without a datagram of the stream
// within deadline 1 (CodeNotAStream when only other datagrams came), CodeNoPicture without
// tables and a keyframe within deadline 2, CodeStalled after the stall limit without a
// datagram. A panic below Run is CodeInvalidData with the stack (security 6.4).
func (r *UDPReceiver) Run(ctx context.Context, h *hub.Hub) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = &Error{Code: CodeInvalidData, Site: r.site, Stack: debug.Stack()}
		}
	}()
	if r.c.ctx.Err() != nil || (r.c.current != nil && !r.c.current()) {
		return &Error{Code: CodeSourceChanged, Site: r.site}
	}
	if err := r.checkRules(); err != nil {
		return err
	}
	ifi, err := chooseInterface(r.t.Interface, r.t.Group.IsValid())
	if err != nil {
		return &Error{Code: CodeInvalidTarget, Site: r.site, cause: err}
	}
	call(r.o.Events.Connect)
	sock, buf, err := openSocket(ctx, r.t, ifi)
	if errors.Is(err, syscall.EADDRINUSE) {
		return &Error{Code: CodePortInUse, Site: r.site, cause: err}
	}
	if err != nil {
		return &Error{Code: CodeUnreachable, Site: r.site, cause: netguard.Clean(err)}
	}
	defer sock.close()
	rctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(r.c.ctx, func() { cancel(errSourceChanged) })
	defer stop()
	closeOnEnd := context.AfterFunc(rctx, sock.close) // ends a waiting read at once
	defer closeOnEnd()
	r.mu.Lock()
	r.stats = UDPStats{Listen: sock.local(), ReceiveBuffer: buf}
	r.mu.Unlock()
	u := &udpRun{UDPReceiver: r, ctx: rctx, h: h, sock: sock, start: time.Now()}
	u.f = newFeeder(h, r.t.Program, r.o.NewSource, u.onRunning, r.site)
	u.limit = newFloodLimit(r.t.Bitrate, u.start)
	r.update(func(s *UDPStats) { s.Limit = int64(u.limit.rate) })
	return u.loop()
}

// checkRules asks the guard of the source: a group must lie in a fixed target (CheckGroup), a
// unicast sender with the listening port as well, and be neither a gateway nor in a container
// network (CheckSender).
func (r *UDPReceiver) checkRules() *Error {
	var err error
	if r.t.Group.IsValid() {
		err = r.c.guard.CheckGroup(netip.AddrPortFrom(r.t.Group, r.t.Port))
	} else {
		err = r.c.guard.CheckSender(netip.AddrPortFrom(r.t.Sender, r.t.Port), r.t.Interface)
	}
	if err != nil {
		return &Error{Code: CodeLocalNotAllowed, Site: r.site, cause: err}
	}
	return nil
}

// udpRun is the state of one Run; only its goroutine touches it.
type udpRun struct {
	*UDPReceiver
	ctx      context.Context
	h        *hub.Hub
	sock     socket
	f        *feeder
	limit    *floodLimit
	seq      rtpSequence
	format   Format
	start    time.Time
	first    time.Time // the first datagram of the stream
	last     time.Time // the last one
	running  bool
	measured bool // the flood limit holds a measured bitrate
	invalid  bool // a datagram of another kind came before the stream
}

func (u *udpRun) onRunning() {
	if !u.running {
		u.running = true
		call(u.o.Events.Running)
	}
}

func (u *udpRun) loop() error {
	buf := make([]byte, maxDatagram+1)
	next := u.start.Add(tick)
	if err := u.sock.deadline(next); err != nil {
		return &Error{Code: CodeUnreachable, Site: u.site, cause: err}
	}
	for {
		n, src, rerr := u.sock.read(buf)
		now := time.Now()
		if rerr == nil {
			if err := u.datagram(buf[:n], src, now); err != nil {
				return err
			}
		} else if !isTimeout(rerr) {
			return u.ended(rerr)
		}
		if now.Before(next) {
			continue
		}
		if d := u.sock.takeDropped(); d > 0 {
			u.update(func(s *UDPStats) { s.Flood += d })
		}
		if err := u.tick(now); err != nil {
			return err
		}
		next = now.Add(tick)
		if err := u.sock.deadline(next); err != nil {
			return u.ended(err)
		}
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// ended maps a failed read: the receive ended by its context, the client or the rule revision.
func (u *udpRun) ended(err error) error {
	if u.ctx.Err() != nil {
		if errors.Is(context.Cause(u.ctx), errSourceChanged) {
			return &Error{Code: CodeSourceChanged, Site: u.site, AfterData: !u.first.IsZero()}
		}
		return &Error{Code: CodeStopped, Site: u.site, AfterData: !u.first.IsZero(), cause: context.Cause(u.ctx)}
	}
	return &Error{Code: CodeDropped, Site: u.site, AfterData: !u.first.IsZero(), cause: err}
}

// tick runs once a second: the rule revision (T-29), deadline 1, deadline 2, the stall limit and
// the measured bitrate of the flood limit.
func (u *udpRun) tick(now time.Time) error {
	if u.c.ctx.Err() != nil || (u.c.current != nil && !u.c.current()) {
		return &Error{Code: CodeSourceChanged, Site: u.site, AfterData: !u.first.IsZero()}
	}
	if u.ctx.Err() != nil {
		return u.ended(u.ctx.Err())
	}
	if !u.t.Group.IsValid() {
		// The guard reads interfaces and gateways again (netguard.refreshEvery): a sender that
		// became a gateway or moved into a container network is refused from then on.
		if e := u.checkRules(); e != nil {
			e.AfterData = !u.first.IsZero()
			return e
		}
	}
	switch {
	case u.first.IsZero():
		if now.Sub(u.start) >= u.o.FirstByte {
			if u.invalid {
				return &Error{Code: CodeNotAStream, Site: u.site}
			}
			return &Error{Code: CodeTimeout, Site: u.site}
		}
		return nil
	case !u.running && now.Sub(u.first) >= u.o.Running:
		return &Error{Code: CodeNoPicture, Site: u.site, AfterData: true}
	case now.Sub(u.last) >= u.o.Stall:
		return &Error{Code: CodeStalled, Site: u.site, AfterData: true}
	}
	if !u.measured && u.t.Bitrate == 0 && u.running {
		if peak := u.h.Stats().PeakBitrate; peak > 0 {
			u.measured = true
			u.limit.setBitrate(peak, now)
			u.update(func(s *UDPStats) { s.Limit = int64(u.limit.rate) })
		}
	}
	return nil
}

// datagram takes one datagram: sender, flood limit, format, RTP sequence, then the hub.
func (u *udpRun) datagram(b []byte, src netip.AddrPort, now time.Time) error {
	if !u.allowed(src) {
		u.update(func(s *UDPStats) { s.Foreign++ })
		return nil
	}
	if len(b) > maxDatagram || !u.limit.allow(len(b), now) {
		u.update(func(s *UDPStats) { s.Flood++; s.FloodBytes += int64(len(b)) })
		return nil
	}
	if u.format == "" {
		u.format = detectDatagram(b)
		if u.format == "" {
			u.invalid = true
			u.update(func(s *UDPStats) { s.Invalid++ })
			return nil
		}
		f := u.format
		u.update(func(s *UDPStats) { s.Format = f })
		call2(u.o.Events.Format, f)
	}
	payload := b
	switch u.format {
	case FormatTS:
		if !tsPayload(b) {
			u.update(func(s *UDPStats) { s.Invalid++ })
			return nil
		}
	case FormatRTP:
		p, ok := parseRTP(b)
		if !ok || !tsPayload(p.payload) {
			u.update(func(s *UDPStats) { s.Invalid++ })
			return nil
		}
		use := u.seq.add(p)
		lost, late, resyncs := u.seq.lost, u.seq.late, u.seq.resyncs
		u.update(func(s *UDPStats) { s.RTPLost, s.RTPLate, s.RTPResyncs = lost, late, resyncs })
		if !use {
			return nil
		}
		payload = p.payload
	}
	if u.first.IsZero() {
		u.first = now
		call(u.o.Events.FirstByte)
	}
	u.last = now
	u.update(func(s *UDPStats) { s.Datagrams++; s.Bytes += int64(len(payload)) })
	return u.f.write(payload)
}

// allowed reports whether a datagram from src may be used. A group: from the named sender only,
// else from any (the group itself is the fixed target). Unicast: from the sender of the entry
// only, which checkRules found in a fixed target (A-3).
func (u *udpRun) allowed(src netip.AddrPort) bool {
	a := src.Addr().Unmap()
	if u.t.Sender.IsValid() {
		return a == u.t.Sender
	}
	return u.t.Group.IsValid()
}

// floodLimit is a token bucket in bytes: rate per second, at most one second of it saved. A
// datagram costs at least one TS packet, so tiny datagrams count as well.
type floodLimit struct {
	rate, tokens float64
	last         time.Time
}

func newFloodLimit(bitrate int64, now time.Time) *floodLimit {
	l := &floodLimit{last: now}
	l.setBitrate(bitrate, now)
	l.tokens = l.rate
	return l
}

// setBitrate sets the limit to twice bitrate (bits per second), at most FloodCeiling; zero or
// less leaves FloodCeiling.
func (l *floodLimit) setBitrate(bitrate int64, now time.Time) {
	l.refill(now)
	l.rate = FloodCeiling
	if bitrate > 0 {
		l.rate = min(float64(FloodCeiling), 2*float64(bitrate)/8)
	}
	l.tokens = min(l.tokens, l.rate)
}

func (l *floodLimit) refill(now time.Time) {
	if d := now.Sub(l.last); d > 0 {
		l.tokens = min(l.rate, l.tokens+l.rate*d.Seconds())
		l.last = now
	}
}

// allow takes n bytes from the bucket, or reports false and takes nothing.
func (l *floodLimit) allow(n int, now time.Time) bool {
	l.refill(now)
	cost := float64(max(n, mpegts.PacketSize))
	if cost > l.tokens {
		return false
	}
	l.tokens -= cost
	return true
}
