//go:build livetest

package livetest

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
)

// DNS is a tiny resolver for DNS rebinding tests (SM-05): it answers every A and AAAA question
// with the next address of its list, with TTL 0, so one name points at a public address in one
// lookup and at a private one in the next. It speaks UDP on 127.0.0.1 only.
type DNS struct {
	pc      net.PacketConn
	mu      sync.Mutex
	v4, v6  []netip.Addr
	n4, n6  int
	queries int
	done    chan struct{}
}

// StartDNS starts a resolver that rotates through answers.
func StartDNS(answers ...netip.Addr) (*DNS, error) {
	pc, err := (&net.ListenConfig{}).ListenPacket(context.Background(), "udp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	d := &DNS{pc: pc, done: make(chan struct{})}
	d.SetAnswers(answers...)
	go d.serve()
	return d, nil
}

// Addr is the host:port of the resolver.
func (d *DNS) Addr() string { return d.pc.LocalAddr().String() }

// SetAnswers replaces the rotation.
func (d *DNS) SetAnswers(answers ...netip.Addr) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.v4, d.v6, d.n4, d.n6 = nil, nil, 0, 0
	for _, a := range answers {
		if a.Unmap().Is4() {
			d.v4 = append(d.v4, a.Unmap())
		} else {
			d.v6 = append(d.v6, a)
		}
	}
}

// Queries counts the questions answered.
func (d *DNS) Queries() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.queries
}

// Resolver returns a resolver that asks only this server.
func (d *DNS) Resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var nd net.Dialer
		return nd.DialContext(ctx, "udp", d.Addr())
	}}
}

// Close stops the resolver.
func (d *DNS) Close() {
	_ = d.pc.Close()
	<-d.done
}

func (d *DNS) serve() {
	defer close(d.done)
	buf := make([]byte, 512)
	for {
		n, from, err := d.pc.ReadFrom(buf)
		if err != nil {
			return
		}
		if resp := d.answer(buf[:n]); resp != nil {
			_, _ = d.pc.WriteTo(resp, from)
		}
	}
}

// answer builds the response to one query: the question copied, and one answer for A or AAAA.
func (d *DNS) answer(q []byte) []byte {
	if len(q) < 12 || binary.BigEndian.Uint16(q[4:6]) != 1 {
		return nil
	}
	i := 12
	for i < len(q) && q[i] != 0 {
		i += int(q[i]) + 1
	}
	if i+5 > len(q) {
		return nil
	}
	qtype := binary.BigEndian.Uint16(q[i+1 : i+3])
	question := q[12 : i+5]
	d.mu.Lock()
	d.queries++
	var rdata []byte
	switch {
	case qtype == 1 && len(d.v4) > 0:
		a := d.v4[d.n4%len(d.v4)].As4()
		d.n4++
		rdata = a[:]
	case qtype == 28 && len(d.v6) > 0:
		a := d.v6[d.n6%len(d.v6)].As16()
		d.n6++
		rdata = a[:]
	}
	d.mu.Unlock()
	resp := make([]byte, 12, 12+len(question)+16+len(rdata))
	copy(resp, q[:2])
	binary.BigEndian.PutUint16(resp[2:], 0x8580) // response, authoritative, recursion desired and available
	binary.BigEndian.PutUint16(resp[4:], 1)
	resp = append(resp, question...)
	if rdata != nil {
		binary.BigEndian.PutUint16(resp[6:], 1)
		resp = append(resp, 0xC0, 0x0C) // name: pointer to the question
		resp = binary.BigEndian.AppendUint16(resp, qtype)
		resp = binary.BigEndian.AppendUint16(resp, 1) // class IN
		resp = binary.BigEndian.AppendUint32(resp, 0) // TTL 0
		resp = binary.BigEndian.AppendUint16(resp, uint16(len(rdata)&0xFF))
		resp = append(resp, rdata...)
	}
	return resp
}
