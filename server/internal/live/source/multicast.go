package source

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Limits of the multicast receiver (concept 31 sections 5.3, 8.3 and 5.7).
const (
	// multicastSilence: a joined group that delivers nothing for this long is a problem.
	multicastSilence = 5 * time.Second
	// multicastReadBuffer is the fixed receive buffer of a socket. When the reader falls behind,
	// the kernel drops datagrams and the gap counter sees it; nothing piles up.
	multicastReadBuffer = 4 << 20
	// multicastQueue is how many datagrams wait for Read before the reader drops new ones.
	multicastQueue = 256
	// maxDatagram is the largest UDP payload.
	maxDatagram = 65535
	// rtpTypeMP2T is the RTP payload type of MPEG-TS (RFC 3551).
	rtpTypeMP2T = 33
)

// Errors of the multicast receiver.
var (
	// ErrNoMulticastData: the group delivered nothing since the join (no_multicast_data).
	ErrNoMulticastData = errors.New("multicast group delivers no data")
	// ErrMulticastStopped: the group delivered and then stopped (multicast_stopped).
	ErrMulticastStopped = errors.New("multicast group stopped delivering")
)

// SilenceError is the error of a group that delivered nothing usable for multicastSilence. It
// wraps ErrNoMulticastData or ErrMulticastStopped and says what the socket received since the
// join, in counts only: never an address, a group, a port or a byte of a datagram (K31-S-01). It
// tells a network that delivers nothing (no datagram) from datagrams the receiver drops.
type SilenceError struct {
	Err error // ErrNoMulticastData or ErrMulticastStopped
	// Datagrams counts every successful read from the socket.
	Datagrams int64
	// Foreign counts the datagrams dropped as neither MPEG-TS nor RTP with payload type 33.
	Foreign int64
	// ForeignType is the RTP payload type of the first dropped RTP datagram, -1 when none was RTP.
	ForeignType int
	// QueueDropped counts the datagrams the reader dropped because Read fell behind.
	QueueDropped int64
}

func (e *SilenceError) Error() string { return e.Err.Error() }
func (e *SilenceError) Unwrap() error { return e.Err }

// MulticastJoin joins the group of a channel and returns the joined UDP socket; in production the
// Join of the companion client.
type MulticastJoin func(ctx context.Context) (*os.File, error)

// Multicast receives one multicast group over a socket the companion joined (section 8.2): the
// server reads it itself, strips the RTP header (12 bytes, CSRC list, extension, padding; payload
// type 33) and counts the gaps (RTP sequence, else the continuity counters of the TS packets).
// Raw UDP datagrams start with the TS sync byte 0x47, RTP ones with version 2, so both kinds are
// told apart per datagram; anything else is dropped.
type Multicast struct {
	open func(ctx context.Context) (net.PacketConn, error)
	gaps atomic.Int64

	mu     sync.Mutex
	closed bool
}

// NewMulticast returns the receiver that joins with join.
func NewMulticast(join MulticastJoin) *Multicast {
	return &Multicast{open: func(ctx context.Context) (net.PacketConn, error) {
		f, err := join(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		pc, err := net.FilePacketConn(f)
		if err != nil {
			return nil, fmt.Errorf("multicast socket: %w", err)
		}
		return pc, nil
	}}
}

// Gaps is the number of datagrams (RTP) or TS packets (raw UDP) lost so far, over all
// connections of the receiver.
func (m *Multicast) Gaps() int64 { return m.gaps.Load() }

// CloseIdle does nothing: a multicast receiver keeps no idle connection (each Open is its own
// joined socket, closed with its stream).
func (m *Multicast) CloseIdle() {}

// Close ends the receiver: Open fails from now on. Open streams end when their reader closes them.
func (m *Multicast) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
}

// Open joins the group and returns the stream of its MPEG-TS. Read returns ErrNoMulticastData or
// ErrMulticastStopped (as a *SilenceError) after multicastSilence without data, and the error of
// ctx when it ends.
func (m *Multicast) Open(ctx context.Context) (io.ReadCloser, error) {
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	pc, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	if uc, ok := pc.(*net.UDPConn); ok {
		_ = uc.SetReadBuffer(multicastReadBuffer)
	}
	s := &multicastStream{ctx: ctx, conn: pc, gaps: &m.gaps, data: make(chan []byte, multicastQueue),
		done: make(chan struct{}), timer: time.NewTimer(multicastSilence), cc: map[uint16]uint8{}, foreignType: -1}
	go s.read()
	return s, nil
}

// multicastStream is one joined socket: its reader goroutine queues datagrams, Read hands out
// their TS payload.
type multicastStream struct {
	ctx  context.Context
	conn net.PacketConn
	gaps *atomic.Int64
	data chan []byte   // datagrams; closed when the reader ends
	done chan struct{} // closed by Close
	err  error         // the reader's error, written before data closes

	timer    *time.Timer
	rest     []byte // payload not yet returned by Read
	received bool

	// What the socket received (SilenceError): datagrams and queueDropped are counted by the
	// reader, foreign and foreignType by Read.
	datagrams    atomic.Int64
	queueDropped atomic.Int64
	foreign      int64
	foreignType  int

	// Gap state, used by Read only; lost counts the gaps of this stream alone (gaps those of the
	// receiver).
	rtpSeen bool
	rtpSeq  uint16
	cc      map[uint16]uint8
	lost    int64

	closeOnce sync.Once
}

// read queues every datagram until the socket fails or closes; a full queue drops the datagram.
func (s *multicastStream) read() {
	defer close(s.data)
	buf := make([]byte, maxDatagram)
	for {
		n, _, err := s.conn.ReadFrom(buf)
		if err != nil {
			s.err = err
			return
		}
		s.datagrams.Add(1)
		select {
		case s.data <- append([]byte(nil), buf[:n]...):
		case <-s.done:
			return
		default: // Read is behind: drop it like the kernel would; the gap counter sees it
			s.queueDropped.Add(1)
		}
	}
}

func (s *multicastStream) Read(p []byte) (int, error) {
	for len(s.rest) == 0 {
		select {
		case d, ok := <-s.data:
			if !ok {
				return 0, s.readErr()
			}
			if payload := s.payload(d); len(payload) > 0 {
				s.rest = payload
				s.received = true
				s.timer.Reset(multicastSilence)
			}
		case <-s.timer.C:
			if s.received {
				return 0, s.silence(ErrMulticastStopped)
			}
			return 0, s.silence(ErrNoMulticastData)
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		case <-s.done:
			return 0, ErrClosed
		}
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	// Datagrams that wait already go into the same Read, so the ring and its viewers wake once per
	// read, not once per datagram; Read never waits for them.
	for n < len(p) && len(s.rest) == 0 {
		select {
		case d, ok := <-s.data:
			if !ok {
				return n, nil // the end comes with the next Read
			}
			if payload := s.payload(d); len(payload) > 0 {
				s.received = true
				s.timer.Reset(multicastSilence)
				k := copy(p[n:], payload)
				n += k
				s.rest = payload[k:]
			}
		default:
			return n, nil
		}
	}
	return n, nil
}

func (s *multicastStream) readErr() error {
	select {
	case <-s.done:
		return ErrClosed
	default:
	}
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	return fmt.Errorf("multicast socket: %w", s.err)
}

// silence returns err with what the socket received since the join.
func (s *multicastStream) silence(err error) error {
	return &SilenceError{Err: err, Datagrams: s.datagrams.Load(), Foreign: s.foreign, ForeignType: s.foreignType,
		QueueDropped: s.queueDropped.Load()}
}

// Losses returns what this stream lost so far: the datagrams (RTP) or TS packets (raw UDP)
// missing by its gap counter, and the datagrams its reader dropped because Read fell behind. Call
// it from the goroutine that calls Read.
func (s *multicastStream) Losses() (gaps, queueDropped int64) {
	return s.lost, s.queueDropped.Load()
}

// Close closes the socket, which leaves the group.
func (s *multicastStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.done)
		s.timer.Stop()
		_ = s.conn.Close()
	})
	return nil
}

// payload returns the TS of one datagram and counts its gaps: an RTP datagram without its
// header, a raw one as it is, nil for anything else and for a repeated RTP datagram.
func (s *multicastStream) payload(d []byte) []byte {
	if len(d) > 0 && d[0] == tsSync {
		s.countCC(d)
		return d
	}
	ts, seq, ok := ParseRTP(d)
	if !ok {
		s.foreign++
		if s.foreignType < 0 && len(d) >= 2 && d[0]>>6 == 2 {
			s.foreignType = int(d[1] & 0x7F)
		}
		return nil
	}
	if s.rtpSeen {
		switch diff := seq - (s.rtpSeq + 1); {
		case diff == 0xFFFF: // the same datagram again
			return nil
		case diff < 0x8000:
			s.gaps.Add(int64(diff))
			s.lost += int64(diff)
		default: // late, reordered: passed on, not counted
			return ts
		}
	}
	s.rtpSeen, s.rtpSeq = true, seq
	return ts
}

// tsSync is the sync byte of a TS packet.
const tsSync = 0x47

// countCC counts the TS packets missing between two packets with payload of a PID by their
// continuity counter; a repeated packet, one with the discontinuity indicator and the null PID
// are not counted.
func (s *multicastStream) countCC(d []byte) {
	for ; len(d) >= 188; d = d[188:] {
		if d[0] != tsSync {
			return
		}
		pid := binary.BigEndian.Uint16(d[1:3]) & 0x1FFF
		afc := d[3] >> 4 & 0x3
		if pid == 0x1FFF || afc&0x1 == 0 {
			continue
		}
		cc := d[3] & 0x0F
		discontinuity := afc&0x2 != 0 && d[4] > 0 && d[5]&0x80 != 0
		if last, ok := s.cc[pid]; ok && !discontinuity && cc != last {
			if missing := (cc - last - 1) & 0x0F; missing > 0 {
				s.gaps.Add(int64(missing))
				s.lost += int64(missing)
			}
		}
		s.cc[pid] = cc
	}
}

// ParseRTP returns the payload and sequence number of an RTP datagram carrying MPEG-TS (version
// 2, payload type 33): without the 12-byte header, the CSRC list, a header extension and the
// padding. ok is false for anything else or a truncated datagram.
func ParseRTP(d []byte) (payload []byte, seq uint16, ok bool) {
	if len(d) < 12 || d[0]>>6 != 2 || d[1]&0x7F != rtpTypeMP2T {
		return nil, 0, false
	}
	seq = binary.BigEndian.Uint16(d[2:4])
	end := len(d)
	if d[0]&0x20 != 0 { // padding: its length is the last byte
		pad := int(d[end-1])
		if pad == 0 || pad > end-12 {
			return nil, 0, false
		}
		end -= pad
	}
	off := 12 + 4*int(d[0]&0x0F)
	if d[0]&0x10 != 0 { // header extension: profile, length in 32-bit words, the words
		if off+4 > end {
			return nil, 0, false
		}
		off += 4 + 4*int(binary.BigEndian.Uint16(d[off+2:off+4]))
	}
	if off > end {
		return nil, 0, false
	}
	return d[off:end], seq, true
}
