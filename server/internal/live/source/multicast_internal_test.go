package source

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// tsPacket is a TS packet of pid with payload and continuity counter cc.
func tsPacket(pid uint16, cc uint8) []byte {
	p := make([]byte, 188)
	p[0] = tsSync
	binary.BigEndian.PutUint16(p[1:3], pid)
	p[3] = 0x10 | cc&0x0F
	for i := 4; i < 188; i++ {
		p[i] = cc
	}
	return p
}

// rtp wraps payload into an RTP datagram with the given sequence number, csrc entries, an
// extension of ext 32-bit words (-1: none) and pad bytes of padding.
func rtp(seq uint16, payload []byte, csrc, ext, pad int) []byte {
	d := []byte{0x80 | byte(csrc), rtpTypeMP2T, 0, 0, 0, 0, 0, 1, 0, 0, 0, 2}
	binary.BigEndian.PutUint16(d[2:4], seq)
	d = append(d, make([]byte, 4*csrc)...)
	if ext >= 0 {
		d[0] |= 0x10
		d = append(d, 0xBE, 0xDE, byte(ext>>8), byte(ext))
		d = append(d, make([]byte, 4*ext)...)
	}
	d = append(d, payload...)
	if pad > 0 {
		d[0] |= 0x20
		d = append(d, make([]byte, pad-1)...)
		d = append(d, byte(pad))
	}
	return d
}

func TestRTP(t *testing.T) {
	ts := slices.Concat(tsPacket(256, 0), tsPacket(256, 1))
	wrongType := rtp(1, ts, 0, -1, 0)
	wrongType[1] = 96
	version1 := rtp(1, ts, 0, -1, 0)
	version1[0] = 0x40
	longExt := rtp(1, nil, 0, 0, 0)
	longExt = append(longExt[:14], 0x00, 0x09) // extension of 9 words, none present
	for _, tc := range []struct {
		name string
		d    []byte
		want []byte
		seq  uint16
		ok   bool
	}{
		{"plain", rtp(7, ts, 0, -1, 0), ts, 7, true},
		{"csrc", rtp(8, ts, 3, -1, 0), ts, 8, true},
		{"extension", rtp(9, ts, 1, 2, 0), ts, 9, true},
		{"empty extension", rtp(10, ts, 0, 0, 0), ts, 10, true},
		{"padding", rtp(11, ts, 0, -1, 4), ts, 11, true},
		{"all", rtp(65535, ts, 15, 3, 1), ts, 65535, true},
		{"payload type 96", wrongType, nil, 0, false},
		{"version 1", version1, nil, 0, false},
		{"short", []byte{0x80, rtpTypeMP2T, 0, 1}, nil, 0, false},
		{"csrc beyond the end", rtp(1, nil, 0, -1, 0)[:12:12], nil, 0, true},
		{"extension beyond the end", longExt, nil, 0, false},
		{"padding beyond the end", append(rtp(1, nil, 0, -1, 0), 0x40)[:13], nil, 0, false},
	} {
		d := tc.d
		if tc.name == "csrc beyond the end" {
			d = slices.Clone(d)
			d[0] |= 0x02 // two CSRC entries announced, none there
			tc.ok = false
		}
		if tc.name == "padding beyond the end" {
			d[0] |= 0x20
		}
		got, seq, ok := ParseRTP(d)
		if ok != tc.ok || ok && (seq != tc.seq || !bytes.Equal(got, tc.want)) {
			t.Errorf("%s: %d bytes, seq %d, ok %v; want %d bytes, seq %d, ok %v", tc.name, len(got), seq, ok, len(tc.want), tc.seq, tc.ok)
		}
	}
}

// fakeConn is a PacketConn fed by the test; ReadFrom blocks on a channel, so synctest sees the
// reader durably blocked.
type fakeConn struct {
	in     chan []byte
	closed chan struct{}
}

func newFakeConn() *fakeConn { return &fakeConn{in: make(chan []byte), closed: make(chan struct{})} }

func (c *fakeConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case d := <-c.in:
		return copy(p, d), nil, nil
	case <-c.closed:
		return 0, nil, net.ErrClosed
	}
}
func (c *fakeConn) WriteTo([]byte, net.Addr) (int, error) { return 0, errors.New("read only") }
func (c *fakeConn) Close() error                          { close(c.closed); return nil }
func (c *fakeConn) LocalAddr() net.Addr                   { return &net.UDPAddr{} }
func (c *fakeConn) SetDeadline(time.Time) error           { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error       { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error      { return nil }

func fakeMulticast(c *fakeConn) *Multicast {
	return &Multicast{open: func(context.Context) (net.PacketConn, error) { return c, nil }}
}

// TestMulticastGaps: RTP gaps by sequence (a repeat dropped, a late one passed on), raw UDP gaps
// by continuity counter; non-TS datagrams are dropped.
func TestMulticastGaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		m := fakeMulticast(c)
		s, err := m.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		p := func(cc uint8) []byte { return tsPacket(256, cc) }
		var want []byte
		send := func(d []byte, payload []byte) {
			c.in <- d
			want = append(want, payload...)
		}
		send(rtp(1, p(0), 0, -1, 0), p(0))
		send(rtp(2, p(1), 0, -1, 0), p(1))
		send(rtp(5, p(4), 0, -1, 0), p(4)) // 3 and 4 lost: 2 gaps
		send(rtp(5, p(4), 0, -1, 0), nil)  // repeated: dropped
		send(rtp(4, p(3), 0, -1, 0), p(3)) // late: passed on, not counted
		send([]byte("<html>not a stream</html>"), nil)
		got := make([]byte, len(want))
		if _, err := io.ReadFull(s, got); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("read %d bytes, %v", len(got), err)
		}
		if g := m.Gaps(); g != 2 {
			t.Errorf("RTP gaps %d, want 2", g)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		m := fakeMulticast(c)
		s, err := m.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		disc := tsPacket(256, 9)
		disc[3] = 0x30 | 9 // adaptation field and payload
		disc[4], disc[5] = 1, 0x80
		null := tsPacket(0x1FFF, 3)
		datagrams := [][]byte{
			slices.Concat(tsPacket(256, 14), tsPacket(256, 15), tsPacket(257, 0)),
			slices.Concat(tsPacket(256, 2), null, tsPacket(256, 2)), // 0 and 1 lost: 2; repeat of 2: none
			slices.Concat(disc, tsPacket(257, 1)),                   // discontinuity: none
			slices.Concat(tsPacket(257, 5)),                         // 2, 3, 4 lost: 3
		}
		var n int
		for _, d := range datagrams {
			c.in <- d
			n += len(d)
		}
		if _, err := io.ReadFull(s, make([]byte, n)); err != nil {
			t.Fatal(err)
		}
		if g := m.Gaps(); g != 5 {
			t.Errorf("CC gaps %d, want 5", g)
		}
	})
}

// TestMulticastStreamLosses: a stream reports its own gaps (the receiver's count spans all its
// streams) and the datagrams its reader dropped while Read was behind.
func TestMulticastStreamLosses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		m := fakeMulticast(c)
		first, err := m.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		p := func(cc uint8) []byte { return tsPacket(256, cc) }
		c.in <- slices.Concat(p(0), p(3)) // 1 and 2 lost
		if _, err := io.ReadFull(first, make([]byte, 2*188)); err != nil {
			t.Fatal(err)
		}
		_ = first.Close()

		c = newFakeConn()
		m.open = fakeMulticast(c).open
		s, err := m.Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		c.in <- slices.Concat(p(0), p(2)) // 1 lost
		if _, err := io.ReadFull(s, make([]byte, 2*188)); err != nil {
			t.Fatal(err)
		}
		// Read stops: the queue takes multicastQueue datagrams, the reader drops the rest.
		for i := range multicastQueue + 4 {
			c.in <- p(uint8(3 + i%16))
		}
		synctest.Wait()
		l := s.(interface{ Losses() (int64, int64) })
		if gaps, dropped := l.Losses(); gaps != 1 || dropped != 4 {
			t.Fatalf("losses %d gaps, %d dropped; want 1, 4", gaps, dropped)
		}
		if g := m.Gaps(); g != 3 {
			t.Fatalf("receiver gaps %d, want 3", g)
		}
	})
}

// TestMulticastSilence: 5 s without data since the join is «no data», 5 s after the last data is
// «stopped»; data before the 5 s keep the stream alive (synctest).
func TestMulticastSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := s.Read(make([]byte, 188)); !errors.Is(err, ErrNoMulticastData) || time.Since(start) != multicastSilence {
			t.Fatalf("Read = %v after %v, want no data after 5 s", err, time.Since(start))
		}
		_ = s.Close()
	})
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		buf := make([]byte, 188)
		for range 3 {
			time.Sleep(4900 * time.Millisecond)
			c.in <- tsPacket(256, 0)
			if _, err := io.ReadFull(s, buf); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		if _, err := s.Read(buf); !errors.Is(err, ErrMulticastStopped) || time.Since(start) != multicastSilence {
			t.Fatalf("Read = %v after %v, want stopped after 5 s", err, time.Since(start))
		}
	})
}

// TestMulticastSilenceSaysWhatArrived: the error of a silent group counts what the socket
// received since the join (every datagram, those dropped as neither MPEG-TS nor RTP of payload
// type 33 with the payload type of the first such RTP datagram, those the full queue dropped), so
// the log tells a network that delivers nothing from datagrams the receiver drops. Nothing of a
// datagram itself is kept.
func TestMulticastSilenceSaysWhatArrived(t *testing.T) {
	read := func(t *testing.T, s io.Reader) *SilenceError {
		t.Helper()
		_, err := s.Read(make([]byte, 188))
		var se *SilenceError
		if !errors.As(err, &se) || !errors.Is(err, ErrNoMulticastData) || err.Error() != ErrNoMulticastData.Error() {
			t.Fatalf("Read = %v, want a silence error wrapping no data", err)
		}
		return se
	}
	synctest.Test(t, func(t *testing.T) {
		s, err := fakeMulticast(newFakeConn()).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		if se := read(t, s); *se != (SilenceError{Err: ErrNoMulticastData, ForeignType: -1}) {
			t.Fatalf("nothing arrived: %+v", *se)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		h264 := rtp(1, tsPacket(256, 0), 0, -1, 0)
		h264[1] = 96
		other := slices.Clone(h264)
		other[1] = 97
		for _, d := range [][]byte{[]byte("<html>"), h264, other} {
			c.in <- d
		}
		if se := read(t, s); se.Datagrams != 3 || se.Foreign != 3 || se.ForeignType != 96 || se.QueueDropped != 0 {
			t.Fatalf("foreign datagrams: %+v", *se)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		for range multicastQueue + 3 { // nobody reads: the queue fills, the last three are dropped
			c.in <- []byte("x")
		}
		synctest.Wait() // the receiver has queued or dropped every datagram before the first read frees a place
		if se := read(t, s); se.Datagrams != multicastQueue+3 || se.Foreign != multicastQueue || se.ForeignType != -1 || se.QueueDropped != 3 {
			t.Fatalf("full queue: %+v", *se)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		c.in <- tsPacket(256, 0)
		if _, err := io.ReadFull(s, make([]byte, 188)); err != nil {
			t.Fatal(err)
		}
		_, err = s.Read(make([]byte, 188))
		var se *SilenceError
		if !errors.As(err, &se) || !errors.Is(err, ErrMulticastStopped) || se.Datagrams != 1 || se.Foreign != 0 {
			t.Fatalf("stopped: %v %+v", err, se)
		}
	})
}

// The stream ends with its context, on Close, and a closed receiver opens nothing.
func TestMulticastEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		c := newFakeConn()
		m := fakeMulticast(c)
		s, err := m.Open(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cancel()
		if _, err := s.Read(make([]byte, 188)); !errors.Is(err, context.Canceled) {
			t.Errorf("Read after cancel = %v", err)
		}
		_ = s.Close()
		if _, err := s.Read(make([]byte, 188)); err == nil {
			t.Error("Read after Close returned data")
		}
		m.Close()
		if _, err := m.Open(t.Context()); !errors.Is(err, ErrClosed) {
			t.Errorf("Open after Close = %v", err)
		}
	})
	joinErr := errors.New("companion refused")
	m := NewMulticast(func(context.Context) (*os.File, error) { return nil, joinErr })
	if _, err := m.Open(t.Context()); !errors.Is(err, joinErr) {
		t.Errorf("Open = %v, want the join error", err)
	}
}

// TestMulticastLoopback reads datagrams the test sends to a UDP socket on 127.0.0.1 that a fake
// join hands over as a file, like the companion's socket (plan B.9: no real group).
func TestMulticastLoopback(t *testing.T) {
	var target *net.UDPAddr
	m := NewMulticast(func(context.Context) (*os.File, error) {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return nil, err
		}
		defer func() { _ = conn.Close() }()
		target = conn.LocalAddr().(*net.UDPAddr)
		return conn.File()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s, err := m.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	sender, err := net.DialUDP("udp4", nil, target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sender.Close() }()
	raw := slices.Concat(tsPacket(256, 0), tsPacket(256, 1))
	for _, d := range [][]byte{raw, rtp(1, tsPacket(256, 2), 0, -1, 0)} {
		if _, err := sender.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	got := make([]byte, 3*188)
	if _, err := io.ReadFull(s, got); err != nil {
		t.Fatal(err)
	}
	if want := slices.Concat(raw, tsPacket(256, 2)); !bytes.Equal(got, want) {
		t.Error("payload differs")
	}
}

// TestMulticastReadTakesWaitingDatagrams: one Read returns the payload of every datagram that waits
// (as far as the buffer holds), so the reception wakes once for them, not once per datagram.
func TestMulticastReadTakesWaitingDatagrams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeConn()
		s, err := fakeMulticast(c).Open(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		for cc := range uint8(3) {
			c.in <- tsPacket(256, cc)
		}
		synctest.Wait()
		buf := make([]byte, 64<<10)
		if n, err := s.Read(buf); err != nil || n != 3*188 {
			t.Fatalf("Read = %d, %v; want the three waiting datagrams", n, err)
		}
		c.in <- slices.Concat(tsPacket(256, 3), tsPacket(256, 4))
		c.in <- tsPacket(256, 5)
		synctest.Wait()
		if n, _ := s.Read(buf[:188]); n != 188 { // a short buffer keeps the rest for the next Read
			t.Fatalf("short Read = %d", n)
		}
		if n, _ := s.Read(buf); n != 2*188 || buf[4] != 4 || buf[188+4] != 5 {
			t.Fatalf("Read after a short one = %d bytes", n)
		}
	})
}
