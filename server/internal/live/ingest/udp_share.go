package ingest

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// A unicast socket is shared by the receivers of its address and port (C2 of the review of
// stage H). Two channels that a source sends to the same port of the server, or the test of a
// source while its channel runs, would otherwise fail on the second bind (EADDRINUSE). One
// reader per socket hands each datagram to the receivers whose sender sent it, and a datagram
// of a sender no receiver names to every receiver as foreign (UDPStats.Foreign), without its
// content. Each receiver keeps its own rules: its guard checked its own sender, it has its own
// flood limit and its own deadlines. The socket stays bound to the interface's address, never
// to all addresses, and nothing writes on it. Interpretation of the build: sharing instead of
// refusing a second entry on a port when the targets are saved, because a target names no
// protocol (an address with its port allows HTTP as well) and a test runs beside a channel.

// shareQueue is how many datagrams a receiver may be behind its socket's reader (about 1.3 MB
// of TS); more are dropped and counted as flood.
const shareQueue = 1024

var shares = struct {
	sync.Mutex
	m map[netip.AddrPort]*share
}{m: map[netip.AddrPort]*share{}}

// share is one unicast socket and its receivers.
type share struct {
	at   netip.AddrPort
	conn *net.UDPConn
	buf  int // the receive buffer the kernel granted

	mu   sync.Mutex
	subs map[*subscription]struct{}
}

// subscription is the share of one receiver: the datagrams of its sender, in order.
type subscription struct {
	sh     *share
	sender netip.Addr
	ch     chan datagramMsg
	done   chan struct{} // closed by close
	once   sync.Once
	timer  *time.Timer
	dl     time.Time // the read deadline; only the receiver's goroutine touches it
	// dropped counts the datagrams of the sender that did not fit ch (takeDropped).
	dropped atomic.Int64
}

// datagramMsg is a datagram of the subscription's sender, or with b nil one of a sender no
// receiver of the socket names.
type datagramMsg struct {
	src netip.AddrPort
	b   []byte
}

// openShared returns the share of a receiver of sender in the socket of at, binding the socket
// when it has no receiver yet.
func openShared(ctx context.Context, at netip.AddrPort, sender netip.Addr) (socket, int, error) {
	if !at.IsValid() || at.Addr().IsUnspecified() {
		return nil, 0, errors.New("unspecified listening address")
	}
	shares.Lock()
	defer shares.Unlock()
	sh := shares.m[at]
	if sh == nil {
		network := "udp4"
		if at.Addr().Is6() {
			network = "udp6"
		}
		var lc net.ListenConfig
		pc, err := lc.ListenPacket(ctx, network, at.String())
		if err != nil {
			return nil, 0, err
		}
		conn, ok := pc.(*net.UDPConn)
		if !ok {
			_ = pc.Close()
			return nil, 0, errors.New("not a UDP socket")
		}
		if la := localAddrPort(conn); !la.IsValid() || la.Addr().IsUnspecified() {
			_ = conn.Close()
			return nil, 0, errors.New("socket bound to an unspecified address")
		}
		_ = conn.SetReadBuffer(ReceiveBuffer) // the kernel caps it; the value reached is read below
		sh = &share{at: at, conn: conn, buf: grantedBuffer(conn), subs: map[*subscription]struct{}{}}
		shares.m[at] = sh
		go sh.read()
	}
	s := &subscription{sh: sh, sender: sender.Unmap(), ch: make(chan datagramMsg, shareQueue), done: make(chan struct{}),
		timer: time.NewTimer(time.Hour)}
	s.timer.Stop()
	sh.mu.Lock()
	sh.subs[s] = struct{}{}
	sh.mu.Unlock()
	return s, sh.buf, nil
}

// read is the reader of the socket until it is closed (by the last receiver leaving).
func (sh *share) read() {
	buf := make([]byte, maxDatagram+1)
	for {
		n, src, err := sh.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // a transient error of one datagram (ICMP feedback is off for UDP reads)
		}
		a := src.Addr().Unmap()
		sh.mu.Lock()
		matched := false
		for s := range sh.subs {
			if s.sender != a {
				continue
			}
			matched = true
			select {
			case s.ch <- datagramMsg{src: src, b: append([]byte(nil), buf[:n]...)}:
			default:
				s.dropped.Add(1)
			}
		}
		if !matched {
			for s := range sh.subs {
				select {
				case s.ch <- datagramMsg{src: src}:
				default:
				}
			}
		}
		sh.mu.Unlock()
	}
}

func (s *subscription) read(b []byte) (int, netip.AddrPort, error) {
	d := time.Until(s.dl)
	if s.dl.IsZero() {
		d = time.Hour
	}
	if d <= 0 {
		return 0, netip.AddrPort{}, os.ErrDeadlineExceeded
	}
	s.timer.Reset(d)
	defer s.timer.Stop()
	select {
	case m := <-s.ch:
		return copy(b, m.b), m.src, nil
	case <-s.timer.C:
		return 0, netip.AddrPort{}, os.ErrDeadlineExceeded
	case <-s.done:
		return 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (s *subscription) deadline(t time.Time) error {
	s.dl = t
	return nil
}

func (s *subscription) local() netip.AddrPort { return localAddrPort(s.sh.conn) }

func (s *subscription) takeDropped() int64 { return s.dropped.Swap(0) }

// close leaves the socket; the last receiver closes it.
func (s *subscription) close() {
	s.once.Do(func() {
		close(s.done)
		shares.Lock()
		defer shares.Unlock()
		s.sh.mu.Lock()
		delete(s.sh.subs, s)
		last := len(s.sh.subs) == 0
		s.sh.mu.Unlock()
		if last {
			delete(shares.m, s.sh.at)
			_ = s.sh.conn.Close()
		}
	})
}
